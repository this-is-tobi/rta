package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// procs is a process list of n rows, as a capability with no actions answers
// one: a pid each row is keyed on and a name it is read by.
func procs(n int) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "PID", Kind: view.KindNumber, Role: view.RoleID},
		{Name: "Name"},
		{Name: "CPU%", Kind: view.KindPercent},
	}}
	for i := range n {
		t.Rows = append(t.Rows, []string{strconv.Itoa(4100 + i), fmt.Sprintf("worker-%02d", i+1), fmt.Sprintf("%d.0", 90-i)})
	}
	t.Total = n
	return t
}

// usagePage is fs.usage's detail page: facts, and two lists that no action
// names.
func usagePage() view.Sections {
	entries := view.Table{Columns: []view.Column{{Name: "Entry", Kind: view.KindName}, {Name: "Size", Kind: view.KindBytes}}}
	for _, e := range []string{"cache/", "logs/", "notes.txt"} {
		entries.Rows = append(entries.Rows, []string{e, "4.0 KiB"})
	}
	files := view.Table{Columns: []view.Column{{Name: "File", Kind: view.KindName}, {Name: "Size", Kind: view.KindBytes}}}
	for _, f := range []string{"cache/a.bin", "logs/b.log"} {
		files.Rows = append(files.Rows, []string{f, "2.0 KiB"})
	}
	return view.Sections{Items: []view.Section{
		{ID: "summary", Title: "Summary", View: view.KeyValue{Pairs: []view.Pair{{Key: "total", Value: "12.0 KiB"}}}},
		{ID: "entries", Title: "Biggest entries", View: entries},
		{ID: "files", Title: "Largest files", View: files},
	}}
}

// leafRegistry declares demo.ps, a capability with no actions that answers
// what page returns; demo.deploys, a list whose enter opens a deploy's
// events; and demo.events, the events, which answer what events returns.
func leafRegistry(t *testing.T, page, events func() view.View) *registry.Registry {
	t.Helper()
	reg := registry.New()
	deploys := view.Table{Columns: []view.Column{{Name: "ID", Role: view.RoleID}, {Name: "Service"}}}
	for i := range 8 {
		deploys.Rows = append(deploys.Rows, []string{fmt.Sprintf("dep_%02d", i+1), fmt.Sprintf("svc-%d", i+1)})
	}
	deploys.Total = len(deploys.Rows)
	err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{
		{ID: "demo.ps", Summary: "processes", Safety: plugin.Read, Idempotent: true,
			Run: func(context.Context, plugin.Request) (view.View, error) { return page(), nil }},
		{ID: "demo.deploys", Summary: "deploys", Safety: plugin.Read, Idempotent: true,
			Actions: []plugin.Action{{Key: "enter", Label: "events", Target: "demo.events", Source: plugin.ActionRow, Bare: true}},
			Run:     func(context.Context, plugin.Request) (view.View, error) { return deploys, nil }},
		{ID: "demo.events", Summary: "events", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{{Name: "id", Type: plugin.String, Positional: true, Required: true, Help: "i"}},
			Run:    func(context.Context, plugin.Request) (view.View, error) { return events(), nil }},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// leafOn is capability id of reg on screen at w by h, answering what it runs.
func leafOn(t *testing.T, reg *registry.Registry, id string, w, h int) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	sized, _ := New(reg, config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: w, Height: h})
	c, _ := reg.Capability(id)
	v, err := c.Run(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	shown, _ := sized.(Model).Update(resultMsg{cap: c, view: v})
	return shown.(Model)
}

// psOn is demo.ps answering page, on screen at w by h.
func psOn(t *testing.T, page func() view.View, w, h int) Model {
	t.Helper()
	return leafOn(t, leafRegistry(t, page, func() view.View { return procs(3) }), "demo.ps", w, h)
}

// withNotes is a page of t followed by n lines of prose, the shape of a
// capability that says something around a short list.
func withNotes(t view.Table, n int) view.Sections {
	var body strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&body, "note %d\n", i)
	}
	return view.Sections{Items: []view.Section{
		{ID: "procs", Title: "Processes", View: t},
		{ID: "notes", Title: "Notes", View: view.Text{Body: body.String()}},
	}}
}

// A capability with no actions answers a table as much as one with them does,
// and its rows are as much worth walking: a cursor is the way into a row, and
// not only the way to act on one. It has the cursor's band, its count in the
// line above the answer, and the keys that walk it, and no action, since it has
// none.
func TestALeafTableHasACursor(t *testing.T) {
	m := psOn(t, func() view.View { return procs(12) }, 80, 24)
	if meta := plain(m.resultMeta()); !strings.Contains(meta, "row 1/12") {
		t.Errorf("the line above a leaf table says %q, want row 1/12", meta)
	}
	if opts := m.resultOptions(); !opts.Cursor || opts.Highlight.Row != 1 {
		t.Errorf("a leaf table is drawn with cursor %v on %+v, want the cursor's gutter and its first row", opts.Cursor, opts.Highlight)
	}
	down := pressAll(t, m, keyDown)
	if down.row != 1 || !strings.Contains(plain(down.resultMeta()), "row 2/12") {
		t.Errorf("a step down stands on row %d and says %q, want the second row", down.row, plain(down.resultMeta()))
	}
	walks := false
	for _, it := range m.resultFooterItems() {
		if it.rank == rankAction {
			t.Errorf("a capability with no actions offers %s %s", it.display, it.label)
		}
		walks = walks || it.label == "row" && slices.Contains(it.keys, "down")
	}
	if !walks {
		t.Errorf("the footer of a leaf table does not offer the keys that walk it: %s",
			plain(fitHintBar(0, footerMaxLines, m.resultFooterItems()...)))
	}
}

// Walking a short list is no reason to lose the page around it: at the list's
// last row down scrolls the pane, as it did before the list had a cursor, and
// at its first row up does. The cursor stays where it is either way.
func TestTheArrowsScrollThePanePastAListsEnds(t *testing.T) {
	m := psOn(t, func() view.View { return withNotes(procs(3), 30) }, 80, 16)
	m = pressAll(t, m, keyDown, keyDown)
	if m.row != 2 {
		t.Fatalf("two steps down stand on row %d, want the last, 2", m.row)
	}
	for range 4 {
		top := m.viewport.YOffset()
		m = pressAll(t, m, keyDown)
		if m.row != 2 || m.viewport.YOffset() != top+1 {
			t.Fatalf("down on the last row moved the cursor to %d and the pane from %d to %d, want the pane a line down",
				m.row, top, m.viewport.YOffset())
		}
	}
	m = pressAll(t, m, keyUp, keyUp)
	if m.row != 0 {
		t.Fatalf("two steps up stand on row %d, want the first", m.row)
	}
	top := m.viewport.YOffset()
	if top == 0 {
		t.Fatal("the pane is at its top already, so up has nothing to show")
	}
	if m = pressAll(t, m, keyUp); m.row != 0 || m.viewport.YOffset() != top-1 {
		t.Errorf("up on the first row moved the cursor to %d and the pane from %d to %d, want the pane a line up",
			m.row, top, m.viewport.YOffset())
	}
}

// fs.usage's detail page is two lists and its capability has no action to
// name either: both are walked, in page order, under one cursor.
func TestAPageOfTwoListsNamingNeitherIsWalkedInOrder(t *testing.T) {
	m := psOn(t, func() view.View { return usagePage() }, 120, 30)
	standsOn(t, m, "entries", 0, "cache/")
	m = pressAll(t, m, keyDown, keyDown, keyDown)
	standsOn(t, m, "files", 0, "cache/a.bin")
	if meta := plain(m.resultMeta()); !strings.Contains(meta, "Largest files 1/2") {
		t.Errorf("the line above the page says %q, want the list the cursor is in counted", meta)
	}
}

// A row action naming no list reads the page's one table, and on a page of
// two it would be a guess which: walked or not, the page refuses it and says
// why, as it did before the page was walked.
func TestARowActionNamingNoListIsRefusedOnAPageOfTwo(t *testing.T) {
	reg := leafRegistry(t, func() view.View { return procs(3) }, func() view.View { return procs(3) })
	ran := false
	err := reg.Register(plugin.Plugin{Name: "disk", Summary: "disk", Capabilities: []plugin.Capability{
		{ID: "disk.usage", Summary: "usage", Safety: plugin.Read, Idempotent: true,
			Actions: []plugin.Action{{Key: "x", Label: "open", Target: "disk.entry", Source: plugin.ActionRow, Bare: true}},
			Run:     func(context.Context, plugin.Request) (view.View, error) { return usagePage(), nil }},
		{ID: "disk.entry", Summary: "entry", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{{Name: "entry", Type: plugin.String, Positional: true, Required: true, Help: "e"}},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				ran = true
				return view.Text{Body: "entry"}, nil
			}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	m := leafOn(t, reg, "disk.usage", 120, 30)
	standsOn(t, m, "entries", 0, "cache/")
	for _, a := range m.actionsHere() {
		if a.key == "x" {
			t.Errorf("a row action naming no list is offered on a page of two: %s %s", a.key, a.label)
		}
	}
	m = pressRun(t, m, tea.KeyPressMsg{Code: 'x', Text: "x"})
	if ran || m.mode != modeResult || !strings.Contains(m.flashBad, "x open acts on a row of a page's only list, and this page holds several") {
		t.Errorf("x ran %v (mode %v) and said %q, want it refused for the page holding several lists", ran, m.mode, m.flashBad)
	}
}

// A confirmation's preview is what a call would do, drawn for reading before
// it is allowed, and not a list: its keys scroll it, and a table in it has no
// cursor, no gutter and no count of a row nobody can stand on.
func TestAConfirmationsPreviewHasNoCursor(t *testing.T) {
	var doneLog []int
	m := listResult(t, listRegistry(t, &doneLog))
	removed, _ := m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	rm := removed.(Model)
	shown, _ := rm.Update(previewMsg{cap: rm.current, view: procs(3), seq: rm.runSeq})
	conf := shown.(Model)
	if conf.mode != modeConfirm {
		t.Fatalf("the preview left the screen %v, want the confirmation", conf.mode)
	}
	if opts := conf.resultOptions(); opts.Cursor || opts.Highlight.Row != 0 {
		t.Errorf("the preview is drawn with cursor %v on %+v, want neither", opts.Cursor, opts.Highlight)
	}
	if got := plain(conf.confirmView()); strings.Contains(got, "▸") || strings.Contains(got, "row 1/3") {
		t.Errorf("the preview draws a cursor:\n%s", got)
	}
}

// Another capability's answer is another list, and it opens on its own first
// row: a page opened from the fifth row of a list stood on its own fifth, which
// nothing showed while a page with no actions had no cursor. Coming back keeps
// the list's row.
func TestAnotherCapabilitysListOpensOnItsFirstRow(t *testing.T) {
	for _, tail := range []bool{false, true} {
		events := func() view.View {
			v := procs(6)
			v.Tail = tail
			return v
		}
		reg := leafRegistry(t, func() view.View { return procs(3) }, events)
		m := leafOn(t, reg, "demo.deploys", 80, 24)
		m = pressAll(t, m, keyDown, keyDown, keyDown, keyDown)
		standsOn(t, m, "", 0, "dep_05")
		opened := answer(t, pressAll(t, m, keyEnter), "demo.events", events())
		want := 0
		if tail {
			want = 5
		}
		if opened.current.ID != "demo.events" || opened.row != want {
			t.Errorf("tail %v: the events opened from row 5 of the deploys stand on %s row %d, want row %d",
				tail, opened.current.ID, opened.row, want)
		}
		back := answer(t, pressAll(t, opened, tea.KeyPressMsg{Code: tea.KeyEscape}), "demo.deploys", m.result.raw)
		standsOn(t, back, "", 0, "dep_05")
	}
}
