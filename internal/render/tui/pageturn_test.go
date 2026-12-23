package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// aBook is a model on the first of three pages, each longer than the pane.
func aBook(t *testing.T) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	c := plugin.Capability{ID: "demo.page", Summary: "a page of a book", Safety: plugin.Read, Idempotent: true,
		Inputs: []plugin.Field{{Name: "page", Type: plugin.Int, Default: 1, Min: 1, Help: "which"}},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			n := req.Int("page")
			if n > 3 {
				return nil, view.Errorf("demo.page.none", "the book has 3 pages").WithInput("page")
			}
			return aPage(n), nil
		}}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}); err != nil {
		t.Fatal(err)
	}
	m := sent(t, New(reg, config.Dashboard{}, nil), tea.WindowSizeMsg{Width: 90, Height: 24})
	m.current, m.lastValues = c, map[string]any{}
	return sent(t, m, resultMsg{cap: c, view: aPage(1)})
}

func aPage(n int) view.Text {
	return view.Text{Body: fmt.Sprintf("page %d begins", n) + strings.Repeat("\na line", 60)}
}

func reads(t *testing.T, m Model, n int) {
	t.Helper()
	if body := plain(m.viewport.View()); m.mode != modeResult || !strings.Contains(body, fmt.Sprintf("page %d begins", n)) {
		t.Fatalf("on mode %v, not at the top of page %d:\n%s", m.mode, n, body)
	}
}

func TestThePagesOfAnAnswerAreTurned(t *testing.T) {
	m := aBook(t)
	if keys := plainFooter(m); !strings.Contains(keys, "[ ] page") {
		t.Fatalf("the bar does not offer the next page:\n%s", keys)
	}
	m = pump(t, send(t, m, "pgdown"), pressFor("]"))
	reads(t, m, 2)
	m = pump(t, m, pressFor(">"))
	reads(t, m, 3)
	if got := m.lastValues["page"]; got != 3 {
		t.Errorf("run again it would be page %v", got)
	}
	m = pump(t, send(t, m, "pgdown"), pressFor("["))
	reads(t, m, 2)
	m = pump(t, m, pressFor("<"))
	reads(t, m, 1)
	if m.flash != "" {
		t.Errorf("still says %q", m.flash)
	}
}

// How many pages there are is known by asking for one too many, and the page being read
// is not what that costs.
func TestTheLastPageStaysWhenThereIsNoNext(t *testing.T) {
	m := pump(t, pump(t, aBook(t), pressFor("]")), pressFor("]"))
	m = pump(t, m, pressFor("]"))
	reads(t, m, 3)
	if m.flash != "the book has 3 pages" || m.flashBad == "" || m.lastValues["page"] != 3 {
		t.Errorf("says %q, bad %q, on page %v", m.flash, m.flashBad, m.lastValues["page"])
	}
	reads(t, pump(t, m, pressFor("[")), 2)

	first := aBook(t)
	next, cmd := first.Update(pressFor("["))
	if m = next.(Model); cmd != nil || m.flash != "this is the first page" {
		t.Errorf("before the first page it says %q and runs %v", m.flash, cmd != nil)
	}
	reads(t, m, 1)
}

// Any other failure is the answer, as it is to any run.
func TestATurnThatFailsSaysSoOnThePage(t *testing.T) {
	m := aBook(t)
	m.current.Run = func(context.Context, plugin.Request) (view.View, error) {
		return nil, view.Errorf("demo.gone", "the library is closed")
	}
	m = pump(t, m, pressFor("]"))
	if m.result.err == nil || !strings.Contains(plain(m.viewport.View()), "the library is closed") || m.lastValues["page"] != 2 {
		t.Errorf("on page %v, and failed with %v:\n%s", m.lastValues["page"], m.result.err, plain(m.viewport.View()))
	}
}

// While the next page is on its way the one being read stays, and is still what the keys
// act on. A key pressed again turns one more, and only the last page asked for is shown.
func TestAPageIsReadUntilTheNextIsHere(t *testing.T) {
	m := aBook(t)
	next, one := m.Update(pressFor("]"))
	m = next.(Model)
	reads(t, m, 1)
	if m.flash != "turning to page 2" || m.lastValues["page"] != nil {
		t.Errorf("says %q, on page %v", m.flash, m.lastValues["page"])
	}
	next, two := m.Update(pressFor("]"))
	m = next.(Model)
	if m.flash != "turning to page 3" {
		t.Errorf("says %q", m.flash)
	}
	m = arrived(t, m, one)
	reads(t, m, 1)
	m = arrived(t, m, two)
	reads(t, m, 3)

	for name, key := range map[string]string{"left": "esc", "being edited": "e"} {
		next, cmd := m.Update(pressFor("["))
		gone := send(t, next.(Model), key)
		if gone.mode == modeResult {
			t.Fatalf("%s: still on the page", name)
		}
		if after := arrived(t, gone, cmd); after.mode != gone.mode || after.turning.run != 0 {
			t.Errorf("%s: the page that came put mode %v in place of %v", name, after.mode, gone.mode)
		}
	}
}

// Another page of a list is read from its first row, and not from the one that happens to
// be where the cursor was.
func TestAnotherPageOfAListOpensOnItsFirstRow(t *testing.T) {
	m := aBook(t)
	list := func(n int) view.Table {
		rows := view.Table{Columns: []view.Column{{Name: "Name"}}}
		for i := range 40 {
			rows.Rows = append(rows.Rows, []string{fmt.Sprintf("row %d of page %d", i+1, n)})
		}
		return rows
	}
	m.current.Run = func(_ context.Context, req plugin.Request) (view.View, error) { return list(req.Int("page")), nil }
	m = sent(t, m, resultMsg{cap: m.current, view: list(1)})
	m = send(t, send(t, send(t, m, "down"), "down"), "end")
	m = pump(t, m, pressFor("]"))
	if row := m.row; row != 0 || !strings.Contains(plain(m.viewport.View()), "row 1 of page 2") {
		t.Errorf("on row %d of\n%s", row, plain(m.viewport.View()))
	}
}

// A turn nobody waited for is not where the next one counts from.
func TestATurnThatWasLeftBehindIsForgotten(t *testing.T) {
	m := pump(t, aBook(t), pressFor("]"))
	next, _ := m.Update(pressFor("]"))
	m = pump(t, next.(Model), pressFor("r"))
	reads(t, m, 2)
	next, _ = m.Update(pressFor("["))
	if got := next.(Model).flash; got != "turning to page 1" {
		t.Errorf("from page 2 it says %q", got)
	}
}

func TestOnlyAnAnswerWithPagesIsTurned(t *testing.T) {
	m, _ := moreModel(t)
	if strings.Contains(plainFooter(m), "[ ]") {
		t.Errorf("a list with no pages offers the next:\n%s", plainFooter(m))
	}
	for _, key := range []string{"[", "]"} {
		if after := send(t, m, key); after.View().Content != m.View().Content {
			t.Errorf("%s does something to it", key)
		}
	}
}

// arrived is m once the run cmd started has answered, whatever else cmd is made of.
func arrived(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			m = arrived(t, m, c)
		}
	case resultMsg:
		return sent(t, m, msg)
	}
	return m
}
