package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// unitBoard is a TUI on the answer of site.unit.list given values, with staging on: a list
// whose rows R restarts and P purges the logs of, each once it was asked about. ran is the
// calls that were made.
func unitBoard(t *testing.T, ran *[]string, values map[string]any) Model {
	t.Helper()
	host := plugin.Field{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true}
	namespace := plugin.Field{Name: "namespace", Type: plugin.String, Help: "where"}
	did := func(what string) plugin.Handler {
		return func(_ context.Context, req plugin.Request) (view.View, error) {
			*ran = append(*ran, fmt.Sprintf("%s %s/%s at %s grace %d", what, req.String("namespace"),
				req.String("unit"), req.String("host"), req.Int("grace")))
			return view.Text{Body: what + " " + req.String("unit")}, nil
		}
	}
	p := plugin.Plugin{Name: "site", Summary: "sites", Capabilities: []plugin.Capability{
		{ID: "site.unit.list", Summary: "units", Safety: plugin.Read, Inputs: []plugin.Field{host, namespace},
			Actions: []plugin.Action{
				{Key: "R", Label: "restart", Target: "site.unit.restart", Source: plugin.ActionRow, Confirm: true},
				{Key: "P", Label: "purge logs", Target: "site.log.purge", Confirm: true},
				{Key: "a", Label: "add", Target: "site.unit.restart"},
			},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Table{Columns: []view.Column{{Name: "Unit"}, {Name: "State"}},
					Rows: [][]string{{"web-1", "up"}, {"api-1", "up"}, {"", "gone"}}, Total: 3}, nil
			}},
		{ID: "site.unit.restart", Summary: "restart", Safety: plugin.Write, Flash: true,
			Inputs: []plugin.Field{{Name: "unit", Type: plugin.String, Help: "u", Required: true, Positional: true},
				host, namespace, {Name: "grace", Type: plugin.Int, Help: "seconds", Default: 10}},
			Run: did("restart")},
		{ID: "site.log.purge", Summary: "purge", Safety: plugin.Write, Flash: true, Inputs: []plugin.Field{host},
			Run: did("purge")},
	}}
	m := pinnedModel(t, config.Config{Profiles: map[string]config.Profile{
		"prod":    {Plugins: map[string]config.Connection{"site": conn(map[string]any{"host": "prod.internal"})}},
		"staging": {Plugins: map[string]config.Connection{"site": conn(map[string]any{"host": "staging.internal"})}},
	}}, config.Dashboard{Tiles: []config.Tile{{ID: "site.unit.list"}}}, p)
	switchTo(t, "staging")
	m = tickedOver(t, sent(t, m, tea.WindowSizeMsg{Width: 120, Height: 30}))
	list, _ := m.reg.Capability("site.unit.list")
	m.current, m.lastValues = list, values
	m = delivered(t, m, m.startRun(list, values, false))
	if m.mode != modeResult || !m.walked() {
		t.Fatalf("mode %v with %v, want the list", m.mode, m.result.err)
	}
	return m
}

// footLine is the last rows of the screen, on one line.
func footLine(m Model) string { return strings.Join(strings.Fields(plain(m.footerFor(m.mode))), " ") }

// The one press is a question and the second is the act, on the record that was named and
// where the line said: nothing on the way there runs.
func TestAKeyThatAsksRunsOnEnterAndNotBefore(t *testing.T) {
	var ran []string
	m := pressing(t, unitBoard(t, &ran, nil), "down")
	m = pressing(t, m, "R")
	if len(ran) != 0 || m.mode != modeResult || m.current.ID != "site.unit.list" {
		t.Fatalf("the question ran %q and left mode %v on %s", ran, m.mode, m.current.ID)
	}
	if got := footLine(m); got != "enter restart api-1 on staging · e other inputs · esc cancel" {
		t.Errorf("the footer asks %q", got)
	}
	m = pressing(t, m, "enter")
	if want := []string{"restart /api-1 at staging.internal grace 10"}; !slices.Equal(ran, want) {
		t.Fatalf("enter ran %q, want %q", ran, want)
	}
	if m.mode != modeResult || m.current.ID != "site.unit.list" || !strings.Contains(m.flash, "restart api-1") {
		t.Errorf("it came back to mode %v on %s saying %q, want the list and what was done", m.mode, m.current.ID, m.flash)
	}
}

// Every key that is not the answer is a no, and does nothing else: a key that also moved
// the cursor, or ran the action of its own, would make the safe answer do something.
func TestAnyOtherKeyIsANo(t *testing.T) {
	for _, key := range []string{"esc", "down", "R", "P", "A", "y", "q", "?"} {
		var ran []string
		m := pressing(t, pressing(t, unitBoard(t, &ran, nil), "R"), key)
		if len(ran) != 0 || m.armed != nil || m.mode != modeResult || m.row != 0 || m.help {
			t.Errorf("%s ran %q, armed %v, mode %v, row %d", key, ran, m.armed != nil, m.mode, m.row)
		}
		if m.flashBad != "nothing ran" {
			t.Errorf("%s said %q", key, m.flashBad)
		}
	}
}

// What goes along from the page is read by nobody before a key that runs at once runs. The
// line is where it is read.
func TestTheLineSaysEverythingTheCallGoesOutWith(t *testing.T) {
	var ran []string
	m := pressing(t, unitBoard(t, &ran, map[string]any{"namespace": "shop"}), "R")
	if got := footLine(m); !strings.HasPrefix(got, "enter restart web-1 on staging (namespace shop) · e ") {
		t.Errorf("the footer asks %q", got)
	}
	pressing(t, m, "enter")
	if want := []string{"restart shop/web-1 at staging.internal grace 10"}; !slices.Equal(ran, want) {
		t.Errorf("enter ran %q, want %q", ran, want)
	}
	c := plugin.Capability{Inputs: []plugin.Field{{Name: "unit", Type: plugin.String, Positional: true},
		{Name: "to", Type: plugin.String, Positional: true}, {Name: "token", Type: plugin.Secret},
		{Name: "force", Type: plugin.Bool}, {Name: "quiet", Type: plugin.Bool}, {Name: "note", Type: plugin.String},
		{Name: "tags", Type: plugin.StringSlice}, {Name: "grace", Type: plugin.Int}}}
	line := m.lineFor(capAction{label: "move"}, c, map[string]any{"unit": "web 1\x1b[2J", "to": "b", "token": "hunter2", "force": true,
		"quiet": false, "note": "", "tags": []string{"x", "y"}, "grace": 5})
	if want := `move "web 1\u001b[2J" (to b, with a token, force, tags x, y, grace 5)`; line.said != want {
		t.Errorf("the line is %q, want %q", line.said, want)
	}
	if !strings.HasPrefix(line.said, line.whole) || strings.Contains(line.whole, "(") {
		t.Errorf("what is never cut is %q", line.whole)
	}
}

// `rta use` in another terminal between the question and the answer: the line said
// staging, so a yes to it is no yes to prod.
func TestAYesIsToWhatTheLineSaid(t *testing.T) {
	for name, tc := range map[string]struct {
		then func(*testing.T)
		why  string
		at   string
		line string
	}{
		"another environment on": {func(t *testing.T) { switchTo(t, "prod") }, "it would go to prod now", "prod.internal", "web-1 on prod · e"},
		"switched off":           {func(t *testing.T) { switchTo(t, "") }, "it would go to base now", "localhost", "web-1 · e"},
		"its connection edited": {func(t *testing.T) { editProfile(t, "staging", moveHost("moved.internal")) },
			"its connection was edited", "moved.internal", "web-1 on staging · e"},
	} {
		t.Run(name, func(t *testing.T) {
			var ran []string
			m := pressing(t, unitBoard(t, &ran, nil), "R")
			tc.then(t)
			m = pressing(t, m, "enter")
			if len(ran) != 0 || m.armed == nil {
				t.Fatalf("enter ran %q, and asks again: %v", ran, m.armed != nil)
			}
			if !strings.Contains(m.flashBad, "nothing ran") || !strings.Contains(m.flashBad, tc.why) {
				t.Errorf("it says %q, want %q", m.flashBad, tc.why)
			}
			if got := footLine(m); !strings.Contains(got, tc.line) {
				t.Errorf("the footer asks %q, want %q in it", got, tc.line)
			}
			pressing(t, m, "enter")
			if want := []string{"restart /web-1 at " + tc.at + " grace 10"}; !slices.Equal(ran, want) {
				t.Errorf("the second enter ran %q, want %q", ran, want)
			}
		})
	}
}

// The boxes the line has nothing of are one key away, on the same record.
func TestTheOtherInputsAreOneKeyAway(t *testing.T) {
	var ran []string
	m := pressing(t, pressing(t, unitBoard(t, &ran, nil), "R"), "e")
	if m.mode != modeForm || m.form == nil || m.current.ID != "site.unit.restart" || len(ran) != 0 {
		t.Fatalf("mode %v on %s, ran %q, want the form", m.mode, m.current.ID, ran)
	}
	if got := m.form.values()["unit"]; got != "web-1" {
		t.Errorf("the form is about %v", got)
	}
	if _, asks := m.form.bindings["grace"]; !asks {
		t.Error("the form has no box for grace")
	}
}

// A call to another machine is signed, and the passphrase that signs it is a box: the key
// opens the form, where a line would send the call without one.
func TestAKeyThatAsksOpensTheFormForACallToAnotherMachine(t *testing.T) {
	m := remoteStoreModel(t)
	m.current, _ = m.reg.Capability("store.list")
	m.lastValues = map[string]any{"server": "prod", "bucket": "mine"}
	rm := mustCap(t, m.reg, "store.rm")
	rm.Safety = plugin.Write
	next, _ := m.runAction(capAction{key: "x", label: "remove", cap: rm, src: srcRow, from: m.current.ID, bare: true, confirm: true},
		rowCursor{table: view.Table{Columns: []view.Column{{Name: "Name"}}, Rows: [][]string{{"one"}}}})
	if got := next.(Model); got.armed != nil || got.form == nil || got.form.values()["server"] != "prod" {
		t.Errorf("mode %v, asked %v, want the form of the call to prod", got.mode, got.armed != nil)
	}
}

// A row that names no record has nothing to ask about.
func TestAKeyThatAsksIsRefusedOnARowWithNoName(t *testing.T) {
	var ran []string
	m := pressing(t, pressing(t, unitBoard(t, &ran, nil), "down"), "down")
	if m = pressing(t, m, "R"); m.armed != nil || m.mode != modeResult || !strings.Contains(m.flashBad, "no Unit to restart") {
		t.Errorf("armed %v, mode %v, said %q", m.armed != nil, m.mode, m.flashBad)
	}
}

// A tile pinned to prod is about prod whatever is switched on, and so is what its key asks.
func TestAKeyThatAsksOnAPinnedTileSaysWhereTheTileIs(t *testing.T) {
	var ran []string
	m := pressing(t, unitBoard(t, &ran, nil), "esc")
	m.selected = slices.IndexFunc(m.tiles, func(tl tile) bool { return tl.cap.ID == "site.unit.list" })
	m.tiles[m.selected].profile = "prod"
	m = pressing(t, m, "P")
	if got := footLine(m); !strings.HasPrefix(got, "enter purge logs on prod · ") {
		t.Errorf("the footer asks %q", got)
	}
	if pressing(t, m, "enter"); !slices.Equal(ran, []string{"purge / at prod.internal grace 0"}) {
		t.Errorf("enter ran %q", ran)
	}
}

// A tile offers the keys that read no row, and one that asks asks there too.
func TestAKeyOnATileAsksOverTheTiles(t *testing.T) {
	var ran []string
	m := pressing(t, unitBoard(t, &ran, nil), "esc")
	m.selected = slices.IndexFunc(m.tiles, func(tl tile) bool { return tl.cap.ID == "site.unit.list" })
	// What was open before the dashboard is left as it was, since a no does nothing.
	m.current = mustCap(t, m.reg, "site.log.purge")
	m = pressing(t, m, "P")
	if m.mode != modeDashboard || len(ran) != 0 || m.current.ID != "site.log.purge" {
		t.Fatalf("mode %v on %s, ran %q", m.mode, m.current.ID, ran)
	}
	if got := footLine(m); !strings.HasPrefix(got, "enter purge logs on staging · e other inputs · esc") {
		t.Errorf("the footer asks %q", got)
	}
	if no := pressing(t, m, "esc"); no.mode != modeDashboard || no.armed != nil || len(ran) != 0 {
		t.Errorf("esc left mode %v and ran %q", no.mode, ran)
	}
	switchTo(t, "prod")
	m = pressing(t, m, "enter")
	if len(ran) != 0 || m.mode != modeDashboard || !strings.Contains(footLine(m), "purge logs on prod") {
		t.Fatalf("enter ran %q on mode %v asking %q", ran, m.mode, footLine(m))
	}
	m = pressing(t, m, "enter")
	if want := []string{"purge / at prod.internal grace 0"}; !slices.Equal(ran, want) || m.mode != modeDashboard {
		t.Errorf("enter ran %q and left mode %v, want %q", ran, m.mode, want)
	}
}
