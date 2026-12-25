package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A page of sections opened on the first row of its first list, wherever down
// the page that was, so a page led by the facts that sum it up opened with them
// scrolled off the top.

// factsOf are n lines of facts, "fact 1" to "fact n".
func factsOf(n int) view.KeyValue {
	var kv view.KeyValue
	for i := range n {
		kv.Pairs = append(kv.Pairs, view.Pair{Key: fmt.Sprintf("fact %d", i+1), Value: "said"})
	}
	return kv
}

// ledPage is a page of sections led by n facts, with a list of five rows and one
// of two under them.
func ledPage(n int) view.Sections {
	return view.Sections{Items: []view.Section{
		{ID: "summary", Title: "Summary", View: factsOf(n)},
		{ID: "a", Title: "Runs", View: rowsOf(5)},
		{ID: "b", Title: "Jobs", View: rowsOf(2)},
	}}
}

// openedAt is capability id of reg with v as its answer, on a terminal of w by h.
func openedAt(t *testing.T, reg *registry.Registry, id string, v view.View, w, h int) Model {
	t.Helper()
	sized, _ := New(reg, config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: w, Height: h})
	return answer(t, sized.(Model), id, v)
}

func opensLed(t *testing.T, facts int) Model {
	t.Helper()
	page := ledPage(facts)
	return openedAt(t, homeRegistry(t, func() view.View { return page }, &ran{}), "demo.home", page, 80, 24)
}

func atItsTop(t *testing.T, m Model, when string) {
	t.Helper()
	if m.viewport.YOffset() != 0 {
		t.Fatalf("%s the pane is at line %d, not at the top of the page:\n%s", when, m.viewport.YOffset(), plain(m.resultView()))
	}
}

func rowOnPane(t *testing.T, m Model, when string) {
	t.Helper()
	if !m.rowShown() {
		t.Fatalf("%s the cursor's row is not on the pane:\n%s", when, plain(m.resultView()))
	}
}

func TestAPageOfSectionsOpensAtItsTop(t *testing.T) {
	m := opensLed(t, 30)
	atItsTop(t, m, "opened,")
	if lines := paneLines(m); !strings.Contains(strings.Join(lines, "\n"), "fact 1 ") {
		t.Errorf("the page opens without its first fact:\n%s", strings.Join(lines, "\n"))
	}
	if at, _ := m.cursorIn(m.result.view); at.section != "a" || at.row != 0 {
		t.Errorf("the cursor is on %s row %d, want the first row of the first list", at.section, at.row)
	}

	m = send(t, m, "down")
	rowOnPane(t, m, "after down,")
	if at, _ := m.cursorIn(m.result.view); at.section != "a" || at.row != 1 {
		t.Errorf("down goes to %s row %d, want the second row", at.section, at.row)
	}
	m = send(t, m, "up")
	rowOnPane(t, m, "back on the first row,")
}

// Every way to move the cursor brings the pane to it, and not the arrows alone.
func TestTheFirstMoveOfTheCursorBringsThePaneToIt(t *testing.T) {
	for name, move := range map[string]func(Model) Model{
		"end":         func(m Model) Model { return send(t, m, "end") },
		"a sort":      func(m Model) Model { return m.sortResult(tableOrder{section: "a", column: "ID", desc: true}) },
		"a filter":    func(m Model) Model { return filterRows(t, m, "x") },
		"its columns": func(m Model) Model { return m.chooseColumns("a", []string{"ID"}, []string{"ID", "Name"}) },
		"the record":  func(m Model) Model { return send(t, send(t, m, "space"), "esc") },
		"its own key": func(m Model) Model { return send(t, m, "enter") },
	} {
		t.Run(name, func(t *testing.T) {
			rowOnPane(t, move(opensLed(t, 30)), "after "+name+",")
		})
	}
}

func TestAPageWhoseListIsAtItsTopOpensAsItDid(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "a", Title: "Runs", View: rowsOf(5)},
		{ID: "summary", Title: "Summary", View: factsOf(30)},
	}}
	m := openedAt(t, homeRegistry(t, func() view.View { return page }, &ran{}), "demo.home", page, 80, 24)
	atItsTop(t, m, "opened,")
	rowOnPane(t, m, "opened,")
	m = send(t, m, "down")
	atItsTop(t, m, "a row down,")
	if at, _ := m.cursorIn(m.result.view); at.row != 1 {
		t.Errorf("down goes to row %d, want the second", at.row)
	}
}

// The bar under the pane is one line or two, and the pane drawn again for either
// is still the page nobody has moved in.
func TestAPageStaysAtItsTopUntilTheCursorMoves(t *testing.T) {
	m := opensLed(t, 30)
	for _, size := range [][2]int{{80, 20}, {44, 24}, {160, 24}, {80, 24}} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = next.(Model)
		atItsTop(t, m, fmt.Sprintf("at %dx%d,", size[0], size[1]))
	}
	atItsTop(t, send(t, m, "W"), "with its values wrapped,")
}

// One of these pages just fits the pane it is drawn in, which is at both ends of
// it, until its bar takes a second line from the pane.
func TestAPageAsTallAsItsPaneOpensAtItsTop(t *testing.T) {
	for facts := range 30 {
		page := ledPage(facts)
		m := openedAt(t, homeRegistry(t, func() view.View { return page }, &ran{}), "demo.home", page, 44, 24)
		atItsTop(t, m, fmt.Sprintf("with %d facts,", facts))
	}
}

// The pager turns the page from its top, and what reads the answer again leaves
// the pane where the pager put it.
func TestAPageReadByItsPagerIsReadOnFromThereAfterARefresh(t *testing.T) {
	m := opensLed(t, 60)
	m = send(t, m, "pgdown")
	at := m.viewport.YOffset()
	if at == 0 || m.rowShown() {
		t.Fatalf("a page down is at line %d with the list on the pane %v, so this proves nothing", at, m.rowShown())
	}
	m = answer(t, m, "demo.home", ledPage(60))
	if got := m.viewport.YOffset(); got != at {
		t.Errorf("a refresh moved the pane from line %d to %d", at, got)
	}
	rowOnPane(t, send(t, m, "down"), "after down,")
}

func TestARefreshKeepsTheRowTheReaderMovedTo(t *testing.T) {
	m := send(t, opensLed(t, 30), "end")
	m = answer(t, m, "demo.home", ledPage(30))
	standsOn(t, m, "b", 0, "2")
	rowOnPane(t, m, "refreshed,")
}

// Back from what a row opened, the page is where it was left: on the row for a
// reader who had gone to it.
func TestAPageIsComeBackToWhereItWasLeft(t *testing.T) {
	m := send(t, opensLed(t, 30), "end")
	m = answer(t, m, "demo.run.show", view.Text{Body: "run"})
	m = answer(t, m, "demo.home", ledPage(30))
	standsOn(t, m, "b", 0, "2")
	rowOnPane(t, m, "back,")

	paged := send(t, opensLed(t, 60), "pgdown")
	at := paged.viewport.YOffset()
	paged = answer(t, paged, "demo.run.show", view.Text{Body: "run"})
	paged = answer(t, paged, "demo.home", ledPage(60))
	if got := paged.viewport.YOffset(); got != at {
		t.Errorf("back on a page left at line %d, the pane is at %d", at, got)
	}
}

// Closed and opened again, a page starts where a page starts, wherever it was
// left.
func TestATileOpenedAgainOpensItsPageAtTheTop(t *testing.T) {
	page := ledPage(60)
	reg := homeRegistry(t, func() view.View { return page }, &ran{})
	m := openedAt(t, reg, "demo.home", page, 80, 24)
	c, _ := reg.Capability("demo.home")
	m.tiles = append(m.tiles, tile{cap: c})
	m = send(t, send(t, m, "end"), "pgdown")
	next, _ := m.openTile(len(m.tiles) - 1)
	m = answer(t, next.(Model), "demo.home", page)
	atItsTop(t, m, "opened again,")
	if at, _ := m.cursorIn(m.result.view); at.section != "a" || at.row != 0 {
		t.Errorf("the cursor is on %s row %d, want the first row of the first list", at.section, at.row)
	}
}

// The pane keeps a line under the row it brings the cursor to, which says where to stop
// and not what is on the screen. A page that opens with its first row on the last line
// of the pane draws that row highlighted, and a key pressed on it said that the row was
// back on the screen and to press again.
func TestAKeyActsOnARowOnThePanesLastLine(t *testing.T) {
	open := plugin.Action{Key: "o", Label: "open", Target: "demo.run.show", Source: plugin.ActionRow, Bare: true, Section: "a"}
	o := tea.KeyPressMsg{Code: 'o', Text: "o"}
	onLast, below := 0, 0
	for facts := range 30 {
		var got ran
		page := ledPage(facts)
		m := openedAt(t, homeRegistry(t, func() view.View { return page }, &got, open), "demo.home", page, 80, 24)
		span, _ := m.rowSpan(m.resultOptions())
		first := pressRun(t, m, o)
		switch last := m.viewport.YOffset() + m.viewport.Height() - 1; span.first {
		case last:
			onLast++
			if got.run["id"] != 1 {
				t.Errorf("o on a row on the last line of the pane ran %v and said %q:\n%s", got.run, first.flash, plain(m.resultView()))
			}
		case last + 1:
			below++
			if got.run != nil || !strings.Contains(first.flash, "back on screen now — press o again") {
				t.Errorf("o on a row under the pane ran %v and said %q", got.run, first.flash)
			}
			rowOnPane(t, first, "after o,")
			if pressRun(t, first, o); got.run["id"] != 1 {
				t.Errorf("the second o ran %v", got.run)
			}
		}
	}
	if onLast == 0 || below == 0 {
		t.Fatalf("no page has its first row on the last line of the pane (%d) or on the one under it (%d)", onLast, below)
	}
}

// Nor is a row on the screen under the heading that the pane holds over its top.
func TestAKeyDoesNotActOnARowUnderThePinnedHeading(t *testing.T) {
	open := plugin.Action{Key: "o", Label: "open", Target: "demo.run.show", Source: plugin.ActionRow, Bare: true, Section: "a"}
	var got ran
	page := view.Sections{Items: []view.Section{
		{ID: "a", Title: "Runs", View: rowsOf(9)},
		{ID: "summary", Title: "Summary", View: factsOf(60)},
	}}
	m := openedAt(t, homeRegistry(t, func() view.View { return page }, &got, open), "demo.home", page, 80, 24)
	span, _ := m.rowSpan(m.resultOptions())
	m.viewport.SetYOffset(span.first)
	if len(m.pinnedAt(span.first)) == 0 {
		t.Fatal("no heading is pinned over the row, so this proves nothing")
	}
	if after := pressRun(t, m, tea.KeyPressMsg{Code: 'o', Text: "o"}); got.run != nil || !strings.Contains(after.flash, "back on screen now") {
		t.Errorf("o on a row under the heading ran %v and said %q", got.run, after.flash)
	}
}
