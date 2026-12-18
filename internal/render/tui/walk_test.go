package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func rowsOf(n int) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "ID"}, {Name: "Name"}}}
	for i := range n {
		t.Rows = append(t.Rows, []string{string(rune('1' + i)), "x"})
	}
	t.Total = n
	return t
}

func sectionKeys(tables []rowCursor) []string {
	var out []string
	for _, t := range tables {
		out = append(out, t.section)
	}
	return out
}

func TestAResultTableIsWalkedAsToday(t *testing.T) {
	got := walkedTables(rowsOf(2), nil)
	if len(got) != 1 || got[0].at != -1 || got[0].section != "" || len(got[0].table.Rows) != 2 {
		t.Fatalf("a table result walked as %+v, want itself at -1", got)
	}
}

// A page with one table is the grant roster's shape, walked before any action
// named a section, and it stays walked whatever its actions name.
func TestAPageWithOneTableIsWalkedWhateverIsNamed(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "summary", Title: "Summary", View: view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "ok"}}}},
		{ID: "list", Title: "List", View: rowsOf(2)},
	}}
	got := walkedTables(page, nil)
	if len(got) != 1 || got[0].section != "list" || got[0].title != "List" || got[0].at != 1 {
		t.Fatalf("a page of one table walked as %+v, want its list at 1", got)
	}
}

func TestAPageOfSeveralTablesWalksOnlyTheNamedOnesInPageOrder(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "a", Title: "A", View: rowsOf(1)},
		{ID: "b", Title: "B", View: rowsOf(1)},
		{ID: "c", Title: "C", View: rowsOf(1)},
	}}
	got := sectionKeys(walkedTables(page, map[string]bool{"c": true, "a": true}))
	if len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Fatalf("walked %v, want [a c]", got)
	}
}

// fs.usage's detail page is two tables and names neither: it was not walked
// before a section could be named, and it is not now.
func TestAPageOfSeveralTablesNamingNoneIsNotWalked(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "a", Title: "A", View: rowsOf(1)},
		{ID: "b", Title: "B", View: rowsOf(1)},
	}}
	if got := walkedTables(page, nil); len(got) != 0 {
		t.Fatalf("walked %v, want none", sectionKeys(got))
	}
}

func TestTheFlatIndexCrossesTables(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "a", Title: "A", View: rowsOf(2)},
		{ID: "gap", Title: "Gap", View: rowsOf(0)},
		{ID: "c", Title: "C", View: rowsOf(3)},
	}}
	tables := walkedTables(page, map[string]bool{"a": true, "gap": true, "c": true})
	if n := walkedRowCount(tables); n != 5 {
		t.Fatalf("walkedRowCount = %d, want 5", n)
	}
	if at, ok := cursorAt(tables, 2); !ok || at.section != "c" || at.row != 0 {
		t.Errorf("cursorAt(2) = %+v %v, want c's row 0", at, ok)
	}
	if at, ok := cursorAt(tables, 1); !ok || at.section != "a" || at.row != 1 {
		t.Errorf("cursorAt(1) = %+v %v, want a's row 1", at, ok)
	}
	if _, ok := cursorAt(tables, 5); ok {
		t.Error("cursorAt(5) found a row past the last")
	}
	if i := flatIndex(tables, "c", 1); i != 3 {
		t.Errorf("flatIndex(c, 1) = %d, want 3", i)
	}
}

// homePage is a morning page: facts, a list of two pull requests, a list
// with nothing in it, a list no action names, and a list of one run.
func homePage() view.Sections {
	return view.Sections{Items: []view.Section{
		{ID: "summary", Title: "Summary", View: view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "ok"}}}},
		{ID: "a", Title: "A", View: view.Table{Columns: []view.Column{{Name: "Repo"}, {Name: "#"}, {Name: "Title"}},
			Rows: [][]string{{"acme/api", "412", "bump"}, {"acme/web", "9", "fix"}}, Total: 2}},
		{ID: "gap", Title: "Gap", View: view.Table{Columns: []view.Column{{Name: "#"}}, Empty: "nothing"}},
		{ID: "skip", Title: "Skip", View: rowsOf(2)},
		{ID: "b", Title: "B", View: view.Table{Columns: []view.Column{{Name: "ID"}, {Name: "Name"}},
			Rows: [][]string{{"7", "release"}}, Total: 1}},
	}}
}

// ran records the inputs each show capability ran with.
type ran struct{ item, run map[string]any }

// homeRegistry declares demo.home, whose enter opens an item from list a, a
// run from list b and an item from the empty list; and demo.plain, whose one
// action names no list.
func homeRegistry(t *testing.T, page func() view.View, got *ran, extra ...plugin.Action) *registry.Registry {
	t.Helper()
	reg := registry.New()
	answer := func(context.Context, plugin.Request) (view.View, error) { return page(), nil }
	actions := append([]plugin.Action{
		{Key: "enter", Label: "show", Target: "demo.item.show", Source: plugin.ActionRow, Bare: true, Section: "a",
			Seed: map[string]string{"number": "#"}},
		{Key: "enter", Label: "open", Target: "demo.run.show", Source: plugin.ActionRow, Bare: true, Section: "b"},
		{Key: "enter", Label: "show", Target: "demo.item.show", Source: plugin.ActionRow, Bare: true, Section: "gap",
			Seed: map[string]string{"number": "#"}},
	}, extra...)
	err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{
		{ID: "demo.home", Summary: "home", Safety: plugin.Read, Idempotent: true, Actions: actions,
			Inputs: []plugin.Field{{Name: "repo", Type: plugin.String, Help: "r"}}, Run: answer},
		// An action, and none naming a section: a capability with none is a
		// leaf, never walked whatever its page holds.
		{ID: "demo.plain", Summary: "plain", Safety: plugin.Read, Idempotent: true, Run: answer,
			Actions: []plugin.Action{{Key: "a", Label: "add", Target: "demo.item.show", Source: plugin.ActionSelf}}},
		{ID: "demo.item.show", Summary: "item", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{{Name: "number", Type: plugin.Int, Positional: true, Required: true, Help: "n"},
				{Name: "repo", Type: plugin.String, Help: "r"}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				got.item = map[string]any{"number": req.Int("number"), "repo": req.String("repo")}
				return view.Text{Body: "item"}, nil
			}},
		{ID: "demo.run.show", Summary: "run", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{{Name: "id", Type: plugin.Int, Positional: true, Required: true, Help: "i"}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				got.run = map[string]any{"id": req.Int("id")}
				return view.Text{Body: "run"}, nil
			}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// homeResult opens capability id of reg on screen with v as its answer.
func homeResult(t *testing.T, reg *registry.Registry, id string, v view.View) Model {
	t.Helper()
	m := New(reg, config.Dashboard{}, nil)
	sized, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	c, _ := reg.Capability(id)
	shown, _ := sized.(Model).Update(resultMsg{cap: c, view: v})
	return shown.(Model)
}

func pressAll(t *testing.T, m Model, keys ...tea.KeyPressMsg) Model {
	t.Helper()
	for _, k := range keys {
		next, _ := m.Update(k)
		m = next.(Model)
	}
	return m
}

var (
	keyUp   = tea.KeyPressMsg{Code: tea.KeyUp}
	keyHome = tea.KeyPressMsg{Code: tea.KeyHome}
	keyEnd  = tea.KeyPressMsg{Code: tea.KeyEnd}
)

func TestAPageOfSeveralListsIsWalkedThroughTheNamedOnes(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.home", homePage())
	if !m.interactive() {
		t.Fatal("a page of several named lists is not walked")
	}
	m = pressAll(t, m, keyDown, keyDown)
	if at, ok := m.cursorIn(m.result.view); !ok || at.section != "b" || at.row != 0 {
		t.Fatalf("two steps down stand on %+v, want b's first row past the empty list and the unnamed one", at)
	}
	if at, _ := m.cursorIn(pressAll(t, m, keyDown).result.view); at.section != "b" {
		t.Errorf("a step past the last row left b for %q", at.section)
	}
	if at, _ := pressAll(t, m, keyUp).cursorIn(m.result.view); at.section != "a" || at.row != 1 {
		t.Errorf("a step up from b stands on %+v, want a's second row", at)
	}
}

func TestOnlyTheCursorsListIsHighlighted(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.home", homePage())
	m = pressAll(t, m, keyDown, keyDown)
	if got := m.resultOptions().Highlight; got != (cli.RowMark{Section: "b", Row: 1}) {
		t.Errorf("the highlight is %+v, want b's first row", got)
	}
}

func TestTheMetaLineNamesTheListTheCursorIsIn(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.home", homePage())
	m = pressAll(t, m, keyDown, keyDown)
	if meta := m.resultMeta(); !strings.Contains(meta, "B 1/1") || strings.Contains(meta, "row ") {
		t.Errorf("the meta line says %q, want the list the cursor is in counted", meta)
	}
	one := homeResult(t, homeRegistry(t, func() view.View { return rowsOf(2) }, &ran{}), "demo.plain", rowsOf(2))
	if meta := one.resultMeta(); !strings.Contains(meta, "row 1/2") {
		t.Errorf("a single list's meta line says %q, want row 1/2", meta)
	}
}

// The forge's morning page has seven sections, and their titles alone fill a
// line of 120 columns: the line gives up the titles before the list the cursor
// is in, which is the one part of it that says where the cursor is.
func TestTheMetaLineKeepsTheCursorsListWhenTheTitlesDoNotFit(t *testing.T) {
	page := homePage()
	for i, title := range []string{"Summary", "Waiting on your review", "Assigned to you", "Failing on main", "Open incidents"} {
		page.Items[i].Title = title
	}
	page.Items = append(page.Items,
		view.Section{ID: "issues", Title: "Recent issues", View: rowsOf(1)},
		view.Section{ID: "repository", Title: "Repository", View: view.KeyValue{Pairs: []view.Pair{{Key: "visibility", Value: "public"}}}})
	m := homeResult(t, homeRegistry(t, func() view.View { return page }, &ran{}), "demo.home", page)
	if meta := plain(m.resultMeta()); !strings.Contains(meta, "Waiting on your review 1/2") {
		t.Errorf("the meta line says %q, want the list the cursor is in counted", meta)
	}
}

func TestHomeAndEndGoToTheFirstAndLastWalkedRow(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.home", homePage())
	m = pressAll(t, m, keyEnd)
	if at, _ := m.cursorIn(m.result.view); at.section != "b" || at.row != 0 {
		t.Errorf("end stands on %s row %d, want b row 0, its last", at.section, at.row)
	}
	m = pressAll(t, m, keyHome)
	if at, _ := m.cursorIn(m.result.view); at.section != "a" || at.row != 0 {
		t.Errorf("home stands on %s row %d, want a row 0", at.section, at.row)
	}
}

func TestAPageOfSeveralTablesNoActionNamesStaysUnwalked(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.plain", homePage())
	if m.interactive() {
		t.Error("a page of several tables that no action names became a list to walk")
	}
}

func TestAPageWithOneListMarksTheRowOfThatList(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "summary", Title: "Summary", View: view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "ok"}}}},
		{ID: "roster", Title: "Roster", View: rowsOf(2)},
	}}
	m := homeResult(t, homeRegistry(t, func() view.View { return page }, &ran{}), "demo.plain", page)
	m = pressAll(t, m, keyDown)
	if got := m.resultOptions().Highlight; got != (cli.RowMark{Section: "roster", Row: 2}) {
		t.Errorf("the highlight is %+v, want the roster's second row", got)
	}
	if meta := m.resultMeta(); !strings.Contains(meta, "row 2/2") {
		t.Errorf("a page of one list says %q, want row 2/2", meta)
	}
}
