package tui

import (
	"context"
	"slices"
	"strconv"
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
	got := walkedTables(rowsOf(2))
	if len(got) != 1 || got[0].at != -1 || got[0].section != "" || len(got[0].table.Rows) != 2 {
		t.Fatalf("a table result walked as %+v, want itself at -1", got)
	}
}

// A page with one table is the grant roster's shape: its list is walked, and
// what is said around it is not.
func TestAPageWithOneTableIsWalked(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "summary", Title: "Summary", View: view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "ok"}}}},
		{ID: "list", Title: "List", View: rowsOf(2)},
	}}
	got := walkedTables(page)
	if len(got) != 1 || got[0].section != "list" || got[0].title != "List" || got[0].at != 1 {
		t.Fatalf("a page of one table walked as %+v, want its list at 1", got)
	}
}

// Every table a page holds as its own section is walked, in page order: the
// first of each key, which is the one a render marks under it, and never one
// of a page nested in it, which another capability's own page walks.
func TestAPageWalksEachOfItsOwnTablesInPageOrder(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "a", Title: "A", View: rowsOf(1)},
		{ID: "b", Title: "B", View: rowsOf(1)},
		{ID: "a", Title: "A again", View: rowsOf(3)},
		{ID: "nested", Title: "Nested", View: view.Sections{Items: []view.Section{{ID: "c", Title: "C", View: rowsOf(2)}}}},
		{ID: "c", Title: "C", View: rowsOf(1)},
	}}
	got := walkedTables(page)
	if keys := sectionKeys(got); !slices.Equal(keys, []string{"a", "b", "c"}) {
		t.Fatalf("walked %v, want [a b c]", keys)
	}
	if got[0].at != 0 || len(got[0].table.Rows) != 1 || got[2].at != 4 {
		t.Errorf("walked %+v, want a's first table at 0 and c at 4", got)
	}
}

func TestTheFlatIndexCrossesTables(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "a", Title: "A", View: rowsOf(2)},
		{ID: "gap", Title: "Gap", View: rowsOf(0)},
		{ID: "c", Title: "C", View: rowsOf(3)},
	}}
	tables := walkedTables(page)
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

// bellPage is homePage with list a's ID returned with a BEL, which the copy a
// render draws drops (textclean.Terminal): the page holds list a under the key
// its action names as drawn, and under another as returned.
func bellPage() view.Sections {
	page := homePage()
	page.Items[1].ID = "a\a"
	return page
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

// Every list of the page is walked, the one no action names among them: a
// cursor is the way into a row as well as the way to act on one.
func TestAPageOfSeveralListsIsWalkedInPageOrder(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.home", homePage())
	if !m.walked() {
		t.Fatal("a page of several lists is not walked")
	}
	m = pressAll(t, m, keyDown, keyDown)
	if at, ok := m.cursorIn(m.result.view); !ok || at.section != "skip" || at.row != 0 {
		t.Fatalf("two steps down stand on %+v, want the unnamed list's first row past the empty one", at)
	}
	m = pressAll(t, m, keyDown, keyDown)
	if at, ok := m.cursorIn(m.result.view); !ok || at.section != "b" || at.row != 0 {
		t.Fatalf("four steps down stand on %+v, want b's first row", at)
	}
	if at, _ := m.cursorIn(pressAll(t, m, keyDown).result.view); at.section != "b" {
		t.Errorf("a step past the last row left b for %q", at.section)
	}
	if at, _ := pressAll(t, m, keyUp).cursorIn(m.result.view); at.section != "skip" || at.row != 1 {
		t.Errorf("a step up from b stands on %+v, want the unnamed list's second row", at)
	}
}

func TestOnlyTheCursorsListIsHighlighted(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.home", homePage())
	m = pressAll(t, m, keyEnd)
	if got := m.resultOptions().Highlight; got != (cli.RowMark{Section: "b", Row: 1}) {
		t.Errorf("the highlight is %+v, want b's first row", got)
	}
}

func TestTheMetaLineNamesTheListTheCursorIsIn(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.home", homePage())
	m = pressAll(t, m, keyEnd)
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

// A list is walked under the key the render draws it with, the one a mark is
// compared with. Walked as returned, list a of bellPage was out of the walk an
// action reads and in the one the highlight reads: end went to a row of the
// drawn page that was not its last, and enter on list a opened list b's run.
func TestAListIsWalkedUnderTheKeyItIsDrawnWith(t *testing.T) {
	got := &ran{}
	m := homeResult(t, homeRegistry(t, func() view.View { return bellPage() }, got), "demo.home", bellPage())
	if mark := pressAll(t, m, keyEnd).resultOptions().Highlight; mark != (cli.RowMark{Section: "b", Row: 1}) {
		t.Errorf("end highlights %+v, want b's row, the last", mark)
	}
	pressRun(t, m, keyEnter)
	if got.item["number"] != 412 || got.run != nil {
		t.Errorf("enter on list a's first row ran item %v and run %v, want item 412", got.item, got.run)
	}
}

// A page whose actions name none of its lists is walked through all of them
// as one whose actions name some is.
func TestAPageOfSeveralTablesNoActionNamesIsWalked(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.plain", homePage())
	if !m.walked() {
		t.Fatal("a page of several tables that no action names has no cursor")
	}
	standsOn(t, pressAll(t, m, keyEnd), "b", 0, "7")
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

// answer lands v as capability id's answer on m, as a refresh or a re-run does.
func answer(t *testing.T, m Model, id string, v view.View) Model {
	t.Helper()
	c, _ := m.reg.Capability(id)
	next, _ := m.Update(resultMsg{cap: c, view: v})
	return next.(Model)
}

// pageWith is page with section id's view replaced by v, or dropped for nil.
func pageWith(page view.Sections, id string, v view.View) view.Sections {
	var out view.Sections
	for _, it := range page.Items {
		if it.ID == id {
			if v == nil {
				continue
			}
			it.View = v
		}
		out.Items = append(out.Items, it)
	}
	return out
}

// standsOn fails t unless the cursor of m is on the row of section whose
// column col reads cell.
func standsOn(t *testing.T, m Model, section string, col int, cell string) {
	t.Helper()
	at, ok := m.cursorIn(m.result.view)
	if !ok || at.heading || at.section != section || at.table.Rows[at.row][col] != cell {
		var row []string
		if ok && !at.heading {
			row = at.table.Rows[at.row]
		}
		t.Fatalf("the cursor stands on %s row %d %q (ok %v), want the row of %s reading %q", at.section, at.row, row, ok, section, cell)
	}
}

func TestARefreshKeepsTheCursorOnItsRowInItsSection(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.home", homePage())
	m = pressAll(t, m, keyEnd)
	standsOn(t, m, "b", 0, "7")
	grown := pageWith(homePage(), "a", view.Table{Columns: []view.Column{{Name: "Repo"}, {Name: "#"}, {Name: "Title"}},
		Rows: [][]string{{"acme/api", "413", "new"}, {"acme/api", "412", "bump"}, {"acme/web", "9", "fix"}}, Total: 3})
	standsOn(t, answer(t, m, "demo.home", grown), "b", 0, "7")
}

func TestARefreshThatEmptiedTheCursorsListMovesToTheNextRow(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.home", homePage())
	m = pressAll(t, m, keyDown)
	standsOn(t, m, "a", 1, "9")
	emptied := pageWith(homePage(), "a", view.Table{Columns: []view.Column{{Name: "Repo"}, {Name: "#"}, {Name: "Title"}}, Empty: "none"})
	m = answer(t, m, "demo.home", emptied)
	standsOn(t, m, "skip", 0, "1")
	bare := view.Sections{Items: homePage().Items[:1]}
	m = answer(t, m, "demo.home", bare)
	if m.walked() {
		t.Error("a page with no list left is still walked")
	}
	if got := m.resultOptions().Highlight; got != (cli.RowMark{}) {
		t.Errorf("a page with no list left highlights %+v", got)
	}
}

// threeRuns is list b of homePage holding three runs.
func threeRuns() view.Table {
	return view.Table{Columns: []view.Column{{Name: "ID"}, {Name: "Name"}},
		Rows: [][]string{{"7", "release"}, {"8", "lint"}, {"9", "test"}}, Total: 3}
}

// A refresh that dropped the list the cursor was in goes to the first row of
// the next list still on the page. Kept at its index over every list, the
// cursor went to the second run, a row of the next list nobody had reached.
func TestARefreshThatDroppedTheCursorsListGoesToTheNextList(t *testing.T) {
	page := pageWith(pageWith(homePage(), "b", threeRuns()), "skip", nil)
	m := homeResult(t, homeRegistry(t, func() view.View { return page }, &ran{}), "demo.home", page)
	m = pressAll(t, m, keyDown)
	standsOn(t, m, "a", 1, "9")
	standsOn(t, answer(t, m, "demo.home", pageWith(page, "a", nil)), "b", 0, "7")
}

// A row that went is replaced by the row that took its place in its own list,
// whatever the lists above it did. Placed by its index over every list, it was
// replaced a row higher when a list above grew by one.
func TestARowThatWentIsReplacedByTheOneThatTookItsPlaceInItsList(t *testing.T) {
	page := pageWith(homePage(), "b", threeRuns())
	m := homeResult(t, homeRegistry(t, func() view.View { return page }, &ran{}), "demo.home", page)
	m = pressAll(t, m, keyDown, keyDown, keyDown, keyDown, keyDown)
	standsOn(t, m, "b", 0, "8")
	runs := threeRuns()
	runs.Rows = slices.Delete(runs.Rows, 1, 2)
	grown := pageWith(pageWith(page, "b", runs), "a", view.Table{Columns: []view.Column{{Name: "Repo"}, {Name: "#"}, {Name: "Title"}},
		Rows: [][]string{{"acme/api", "413", "new"}, {"acme/api", "412", "bump"}, {"acme/web", "9", "fix"}}, Total: 3})
	standsOn(t, answer(t, m, "demo.home", grown), "b", 0, "9")
}

func TestSortingTheCursorsListKeepsItOnItsRow(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.home", homePage())
	standsOn(t, m, "a", 1, "412")
	m = m.sortResult(tableOrder{section: "a", column: "Title", desc: true})
	standsOn(t, m, "a", 1, "412")
	if at, _ := m.cursorIn(m.result.view); at.row != 1 {
		t.Errorf("the sorted list has the cursor on row %d, want 1 where 412 went", at.row)
	}
	standsOn(t, m.sortResult(tableOrder{}), "a", 1, "412")
}

func TestSortingAnotherListLeavesTheCursorWhereItIs(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.home", homePage())
	m = pressAll(t, m, keyEnd)
	m = m.sortResult(tableOrder{section: "a", column: "Title", desc: true})
	standsOn(t, m, "b", 0, "7")
	standsOn(t, m.sortResult(tableOrder{}), "b", 0, "7")
}

// S on a page of several lists sorts the list the cursor is in, the one whose
// rows the highlight, the keys and the count are about: the menu offers that
// list's columns, under its title, and not another list's.
func TestSOnAPageOfListsSortsTheListTheCursorIsIn(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.home", homePage())
	var labels []string
	for _, o := range m.sortOptions() {
		labels = append(labels, o.label)
	}
	if !slices.Contains(labels, "as returned") || !slices.Contains(labels, "A › Title — A to Z") {
		t.Errorf("on list a, S offers %q, want as returned and list a's columns", labels)
	}
	for _, label := range labels {
		if strings.HasPrefix(label, "Skip ›") {
			t.Errorf("on list a, S offers another list's order %q", label)
		}
	}
}

func TestBackFromARowOfAPageOfListsTheCursorIsOnThatRow(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{}), "demo.home", homePage())
	m = pressAll(t, m, keyEnd)
	m = answer(t, m, "demo.run.show", view.Text{Body: "run"})
	standsOn(t, answer(t, m, "demo.home", homePage()), "b", 0, "7")
}

func TestALogStillOpensOnItsLastRow(t *testing.T) {
	log := rowsOf(3)
	log.Tail = true
	m := homeResult(t, homeRegistry(t, func() view.View { return log }, &ran{}), "demo.plain", log)
	if at, ok := m.cursorIn(m.result.view); !ok || at.row != 2 {
		t.Errorf("a log opens on %+v, want its last row", at)
	}
}

// footerLabels counts the footer's entries of m by label.
func footerLabels(m Model) map[string]int {
	out := map[string]int{}
	for _, it := range m.resultFooterItems() {
		out[it.label]++
	}
	return out
}

// pressRun presses k on m and runs whatever the press started.
func pressRun(t *testing.T, m Model, k tea.KeyPressMsg) Model {
	t.Helper()
	next, cmd := m.Update(k)
	drain(t, cmd)
	return next.(Model)
}

func TestTheKeysOfARowAreItsOwnLists(t *testing.T) {
	got := &ran{}
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, got), "demo.home", homePage())
	if labels := footerLabels(m); labels["show"] != 1 || labels["open"] != 0 {
		t.Errorf("on list a the footer offers %v, want show once and no open", labels)
	}
	pressRun(t, m, keyEnter)
	if got.item["number"] != 412 || got.run != nil {
		t.Errorf("enter on a's first row ran item %v and run %v, want item 412", got.item, got.run)
	}
	*got = ran{}
	m = pressAll(t, m, keyEnd)
	if labels := footerLabels(m); labels["open"] != 1 || labels["show"] != 0 {
		t.Errorf("on list b the footer offers %v, want open once and no show", labels)
	}
	pressRun(t, m, keyEnter)
	if got.run["id"] != 7 || got.item != nil {
		t.Errorf("enter on b's row ran run %v and item %v, want run 7", got.run, got.item)
	}
}

func TestARowSeedsTheRepositoryItNames(t *testing.T) {
	got := &ran{}
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, got), "demo.home", homePage())
	m.lastValues = map[string]any{"repo": "x/y"}
	pressRun(t, m, keyEnter)
	if got.item["repo"] != "acme/api" {
		t.Errorf("enter on a row of acme/api ran with repo %v, want the row's", got.item["repo"])
	}
}

func TestAnUnsectionedRowActionIsNotOfferedAcrossSeveralLists(t *testing.T) {
	got := &ran{}
	extra := plugin.Action{Key: "x", Label: "remove", Target: "demo.item.show", Source: plugin.ActionRow, Bare: true}
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, got, extra), "demo.home", homePage())
	if labels := footerLabels(m); labels["remove"] != 0 {
		t.Errorf("a row action naming no list is offered on a page of several: %v", labels)
	}
	if m = pressRun(t, m, tea.KeyPressMsg{Code: 'x', Text: "x"}); got.item != nil || m.mode != modeResult {
		t.Errorf("x ran %v (mode %v), want nothing", got.item, m.mode)
	}
}

// Nor on a page holding several tables of which one list is walked: which
// table the action's columns are is as much a guess there, made by which lists
// the page's other actions happen to name.
func TestAnUnsectionedRowActionIsNotOfferedOnAPageOfSeveralTables(t *testing.T) {
	got := &ran{}
	extra := plugin.Action{Key: "x", Label: "remove", Target: "demo.item.show", Source: plugin.ActionRow, Bare: true}
	home := homePage()
	page := view.Sections{Items: []view.Section{home.Items[0], home.Items[1], home.Items[3]}}
	m := homeResult(t, homeRegistry(t, func() view.View { return page }, got, extra), "demo.home", page)
	if labels := footerLabels(m); labels["remove"] != 0 {
		t.Errorf("a row action naming no list is offered beside a table no action names: %v", labels)
	}
	if m = pressRun(t, m, tea.KeyPressMsg{Code: 'x', Text: "x"}); got.item != nil || m.mode != modeResult {
		t.Errorf("x ran %v (mode %v), want nothing", got.item, m.mode)
	}
}

// tallHome is homePage with list a long enough to page through.
func tallHome() view.Sections {
	a := view.Table{Columns: []view.Column{{Name: "Repo"}, {Name: "#"}, {Name: "Title"}}}
	for i := range 60 {
		a.Rows = append(a.Rows, []string{"acme/api", strconv.Itoa(100 + i), "change"})
	}
	a.Total = len(a.Rows)
	return pageWith(homePage(), "a", a)
}

// A key a list's action binds is that list's alone: pressed in another list it
// says where it acts, and is not passed on to the pane's pager, which has d
// for half a page down. Passed on, d paged down the page until the cursor
// crossed into the list that binds it, and the next d acted on whatever row it
// had crossed into.
func TestAListsKeyInAnotherListSaysWhereItActsRatherThanPaging(t *testing.T) {
	got := &ran{}
	rerun := plugin.Action{Key: "d", Label: "rerun", Target: "demo.run.show", Source: plugin.ActionRow, Bare: true, Section: "b"}
	m := homeResult(t, homeRegistry(t, func() view.View { return tallHome() }, got, rerun), "demo.home", tallHome())
	m = pressRun(t, m, tea.KeyPressMsg{Code: 'd', Text: "d"})
	if got.run != nil || m.row != 0 || !strings.Contains(m.flashBad, "d rerun acts on a row of B; the cursor is in A") {
		t.Errorf("d in list a ran %v, moved the cursor to %d and said %q, want it to say where it acts", got.run, m.row, m.flashBad)
	}
	for _, it := range m.resultFooterItems() {
		if it.label == "page" && slices.Contains(it.keys, "d") {
			t.Errorf("the footer pages on d, which list b's rerun binds: %v", it.keys)
		}
	}
}

// A tile has no row to say which list a key's action is for, so a key bound
// in several lists is offered once on its footer, with each label it has
// there: offered once per action, the footer read "o show · o open", one key
// twice.
func TestATileOffersAKeySeveralListsBindOnce(t *testing.T) {
	m := sectioned(t, listed("alpha", ""), 120, 40)
	m.selected = 1
	c := plugin.Capability{ID: "alpha.status", Safety: plugin.Read}
	m.tiles[1].actions = []capAction{
		{key: "o", label: "show", src: srcRow, section: "a", cap: c},
		{key: "o", label: "open", src: srcRow, section: "b", cap: c},
		{key: "o", label: "show", src: srcRow, section: "gap", cap: c},
	}
	var offered []string
	for _, a := range m.offeredTileActions(1) {
		offered = append(offered, a.key+" "+a.label)
	}
	if len(offered) != 1 || offered[0] != "o show/open" {
		t.Errorf("the tile offers %q, want o once as show/open", offered)
	}
}

// A row's key on a tile opens the page that has a row for it: the page of the tile's own
// shape where the tile drew one of the lists the key is bound on, or is the list, and
// the detail page where it drew none, as an overview's facts do. That page was opened
// in the tile's shape as well, and said to pick a row of it.
func TestARowKeyOnATileOpensThePageHoldingItsLists(t *testing.T) {
	facts := view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "ok"}}}
	onA := capAction{key: "x", label: "drop", src: srcRow, section: "a"}
	for name, c := range map[string]struct {
		drew    view.View
		actions []capAction
		detail  bool
	}{
		"facts, and the lists on the page":        {facts, []capAction{onA}, true},
		"nothing yet":                             {nil, []capAction{onA}, true},
		"a page holding the list":                 {homePage(), []capAction{onA}, false},
		"a page holding one of two":               {homePage(), []capAction{{key: "x", label: "take", src: srcRow, section: "z"}, onA}, false},
		"a page holding another list":             {pageWith(homePage(), "a", nil), []capAction{onA}, true},
		"the list itself, which no section names": {rowsOf(2), []capAction{{key: "x", label: "drop", src: srcRow}, onA}, false},
	} {
		t.Run(name, func(t *testing.T) {
			m := sectioned(t, listed("alpha", ""), 120, 40)
			m.selected = 1
			tl := &m.tiles[1]
			tl.cap.Detailed, tl.view, tl.actions = true, c.drew, c.actions
			got := press(t, m, "x")
			if got.current.ID != "alpha.status" || got.lastValues["detail"] != c.detail {
				t.Errorf("x opened %q with %v, want detail %v", got.current.ID, got.lastValues, c.detail)
			}
		})
	}
}

// The bar has room for two keys, and on a row they are the row's. The page's own are
// declared first, since they lead its tile's bar, and were all that was said over a row
// with an answer of its own to give.
func TestTheKeysOfTheCursorsListLeadThePagesOwn(t *testing.T) {
	m := homeResult(t, homeRegistry(t, func() view.View { return homePage() }, &ran{},
		plugin.Action{Key: "w", Label: "away", Target: "demo.run.show"},
		plugin.Action{Key: "g", Label: "log", Target: "demo.run.show"},
		plugin.Action{Key: "d", Label: "rerun", Target: "demo.run.show", Source: plugin.ActionRow, Bare: true, Section: "b"},
	), "demo.home", homePage())
	if bar := hintsOn(barAt(m, modeResult, 120)); !slices.Equal(bar[:2], []string{"w away", "g log"}) {
		t.Errorf("in a list with no key of its own the bar is %q, want the page's two", bar)
	}
	m = pressAll(t, m, keyEnd)
	if bar := hintsOn(barAt(m, modeResult, 120)); !slices.Equal(bar[:2], []string{"d rerun", "w away"}) {
		t.Errorf("in the list d acts on the bar is %q, want d first", bar)
	}
}

func TestAListKeyOnAPageOfEmptyListsSaysThereIsNoRow(t *testing.T) {
	empty := view.Table{Columns: []view.Column{{Name: "#"}}, Empty: "none"}
	page := pageWith(pageWith(pageWith(homePage(), "a", empty), "b", empty), "skip", nil)
	got := &ran{}
	m := homeResult(t, homeRegistry(t, func() view.View { return page }, got), "demo.home", page)
	m = pressRun(t, m, keyEnter)
	if got.item != nil || got.run != nil || !strings.Contains(m.flashBad, "enter acts on a row of A, Gap or B, and none of them has one") {
		t.Errorf("enter on a page of empty lists ran %v %v and said %q, want it to say its lists have no row", got.item, got.run, m.flashBad)
	}
	one := pageWith(pageWith(pageWith(pageWith(homePage(), "a", empty), "b", nil), "gap", nil), "skip", nil)
	m = pressRun(t, homeResult(t, homeRegistry(t, func() view.View { return one }, got), "demo.home", one), keyEnter)
	if !strings.Contains(m.flashBad, "enter acts on a row of A, which has none") {
		t.Errorf("enter on a page whose one list is empty said %q, want it to name that list", m.flashBad)
	}
}
