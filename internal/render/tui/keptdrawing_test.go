package tui

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"
	"weak"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A pane that draws the row the cursor comes to over lines it kept has to hold, to the
// byte, what it would hold had the answer been drawn whole with the cursor there: a row
// left highlighted, a cell cut otherwise or a line too many is a screen that says
// something the answer does not.

// drawnWhole is what the pane of m holds with its answer drawn from nothing: by
// cli.Draw with the cursor's row marked, which is not how the pane comes by it.
func drawnWhole(t *testing.T, m Model) string {
	t.Helper()
	drawing, err := cli.Draw(m.result.raw, m.resultOptions())
	if err != nil {
		t.Fatal(err)
	}
	content := strings.TrimRight(drawing.Text, "\n")
	if meta := m.resultMeta(); meta != "" {
		content = meta + "\n" + m.filterLine() + "\n" + content
	}
	return content
}

// checkDrawn holds the pane of m to its answer drawn whole, and a screen with a record
// on it, which says what the list left out, to the one m has with nothing kept.
func checkDrawn(t *testing.T, said string, m Model) {
	t.Helper()
	if got, want := m.viewport.GetContent(), drawnWhole(t, m); got != want {
		had, has := strings.Split(got, "\n"), strings.Split(want, "\n")
		at := 0
		for at < min(len(had), len(has)) && had[at] == has[at] {
			at++
		}
		t.Fatalf("%s: the pane has %d lines and the answer drawn whole %d, and from line %d on they are\n%q\nand\n%q",
			said, len(had), len(has), at, had[at:min(at+4, len(had))], has[at:min(at+4, len(has))])
	}
	if !m.inspecting() {
		return
	}
	anew := m
	anew.result.drawn = &keptDrawing{}
	anew.renderResult()
	// Where the pane is scrolled to is not the drawing's: a click on the pane's last
	// line leaves it, and the next drawing of the answer brings the line below in.
	anew.viewport.SetYOffset(m.viewport.YOffset())
	if got, want := m.View().Content, anew.View().Content; got != want {
		t.Fatalf("%s: the screen is\n%s\nand with nothing kept\n%s", said, plain(got), plain(want))
	}
}

// A drawing is as long as its list, and one is kept for the answer on screen alone: the
// way back to a list draws it anew. Also where a record had been open beside it, which
// is laid out from that drawing.
func TestADrawingIsLetGoOfWithItsAnswer(t *testing.T) {
	for _, opened := range []bool{false, true} {
		m := longList(t, 160, 30, 80)
		if opened {
			m = send(t, send(t, send(t, m, "space"), "down"), "space")
		}
		kept := weak.Make(m.result.drawn)
		opens, _ := m.reg.Capability("note.show")
		m = send(t, m, "enter")
		m = sent(t, m, resultMsg{cap: opens, view: view.Text{Body: "shown"}})
		runtime.GC()
		if kept.Value() != nil {
			t.Errorf("with a record opened %v, the list is left and its drawing is still held", opened)
		}
		runtime.KeepAlive(m)
	}
}

// Whatever the answer and whatever is pressed, clicked, refreshed, resized and
// recoloured over it.
func TestAPaneHoldsWhatItsAnswerDrawnWholeDoes(t *testing.T) {
	resetTheme(t)
	keys := []string{
		"down", "down", "down", "up", "up", "pgdown", "pgup", "ctrl+d", "ctrl+u", "home", "end", "space", "tab", "W", "z", "Z", "wheel", "wheel",
		"click", "click", "click", "resize", "sort", "filter", "columns", "recolour", "refresh", "answer",
	}
	const answers, steps = 80, 30
	moved, beside, records, wrapped, nodes := 0, 0, 0, 0, 0
	for seed := range uint64(answers) {
		r, lists := viewtest.Rand(seed), anyTables
		if seed >= answers/2 {
			lists = anyTree
		}
		m := sent(t, onResult(t, lists(r)), anyWindow(r))
		var said []string
		for range steps {
			key, row := keys[r.IntN(len(keys))], m.row
			said = append(said, key)
			m = stepped(t, m, r, lists, key)
			checkDrawn(t, fmt.Sprintf("seed %d after %v at %dx%d", seed, said, m.width, m.height), m)
			if m.row != row {
				moved++
			}
			if shape, _, _ := m.inspectLayout(); shape == inspectSplit {
				beside++
			}
			if m.wrap {
				wrapped++
			}
			if cur, _ := m.cursorIn(m.result.raw); cur.onNode() {
				nodes++
			}
			if marks := m.result.drawn.marksFor(m.result.raw, m.resultOptions()); hasRecords(m.result.raw, marks) {
				records++
			}
		}
	}
	if moved < 250 || beside < 75 || records < 30 || wrapped < 200 || nodes < 200 {
		t.Errorf("the cursor moved %d times, with a record beside the list %d times, over records %d times, wrapped values %d and on a node %d: too few to say much", moved, beside, records, wrapped, nodes)
	}
}

// anyTables is an answer for r that holds no tree.
func anyTables(r *rand.Rand) view.View { return viewtest.Answer(r, 14) }

// anyTree is one that holds a tree, alone or somewhere on a page.
func anyTree(r *rand.Rand) view.View {
	page, is := viewtest.Answer(r, 14).(view.Sections)
	if !is {
		return viewtest.Tree(r)
	}
	tree := view.Section{ID: "tree", Title: "Tree", View: viewtest.Tree(r)}
	page.Items = slices.Insert(page.Items, r.IntN(len(page.Items)+1), tree)
	return page
}

// hasRecords is whether one of the tables of v, drawn with marks, is drawn as records,
// which have no heading over them, as a tree has none ever.
func hasRecords(v view.View, marks []cli.Mark) bool {
	trees := map[string]bool{}
	for _, t := range walkedLists(v) {
		trees[t.section] = t.tree != nil
	}
	for i, mark := range marks {
		if !trees[mark.Section] && mark.Row == 0 && (i == 0 || marks[i-1].Row != cli.HeadingRow) {
			return true
		}
	}
	return false
}

// anyWindow is a window for r, a narrow one as often as a wide one.
func anyWindow(r *rand.Rand) tea.WindowSizeMsg {
	return tea.WindowSizeMsg{Width: 40 + r.IntN(60+160*r.IntN(2)), Height: 12 + r.IntN(40)}
}

// stepped is m after key, or after what key names where it is not one.
func stepped(t *testing.T, m Model, r *rand.Rand, lists func(*rand.Rand) view.View, key string) Model {
	t.Helper()
	switch key {
	case "wheel":
		return sent(t, m, tea.MouseWheelMsg{X: r.IntN(m.width), Y: r.IntN(m.height), Button: []tea.MouseButton{tea.MouseWheelUp, tea.MouseWheelDown}[r.IntN(2)]})
	case "click":
		return sent(t, m, tea.MouseClickMsg{X: r.IntN(m.width), Y: r.IntN(m.height), Button: tea.MouseLeft})
	case "resize":
		return sent(t, m, anyWindow(r))
	case "refresh":
		return sent(t, m, resultMsg{cap: m.current, view: reworded(m.result.returned), live: true})
	case "answer":
		return sent(t, m, resultMsg{cap: m.current, view: lists(r), live: true})
	case "recolour":
		theme.Apply(map[string]string{"primary": fmt.Sprintf("#%06X", r.IntN(1<<24)), theme.GradesKey: theme.GradeModes()[r.IntN(3)]})
		m.repaint()
		return m
	}
	tables := walkedTables(m.result.raw)
	if len(tables) == 0 {
		return m
	}
	p := tables[r.IntN(len(tables))]
	switch key {
	case "sort":
		return m.sortResult(tableOrder{section: p.section, column: p.table.Columns[r.IntN(len(p.table.Columns))].Name, desc: r.IntN(2) == 0})
	case "filter":
		return m.refiltered(m.result.lens.filteredWith(p.section, []string{"", "a", "orbit", "nothing like it"}[r.IntN(4)]))
	case "columns":
		// Ticked and not drawn is a column asked for, which a pane too narrow for the
		// ones asked for draws as records.
		var drawn, ticked []string
		for _, c := range p.table.Columns {
			if r.IntN(2) == 0 {
				drawn = append(drawn, c.Name)
			}
			if r.IntN(4) > 0 {
				ticked = append(ticked, c.Name)
			}
		}
		return m.chooseColumns(p.section, ticked, drawn)
	}
	return send(t, m, key)
}

// reworded is v read again with other words in the same cells.
func reworded(v view.View) view.View {
	return view.MapStrings(v, func(s string) string {
		if strings.Contains(s, "orbit") {
			return strings.ReplaceAll(s, "orbit", "relay")
		}
		return strings.ReplaceAll(s, "relay", "orbit")
	})
}

// Each thing a drawing depends on, changed alone: the pane shows it at once, on a list
// the cursor has walked.
func TestAPaneIsDrawnAnewForEachThingItsDrawingDependsOn(t *testing.T) {
	resetTheme(t)
	list := view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "Owner"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Note"}}}
	for i := range 40 {
		list.Rows = append(list.Rows, []string{
			fmt.Sprintf("orbit-%02d", i), fmt.Sprintf("owner %02d", 39-i), []string{"ok", "failed"}[i%2], strings.Repeat("a long note ", 12),
		})
	}
	page := view.Sections{Items: []view.Section{
		{ID: "one", Title: "One", View: list},
		{ID: "two", Title: "Two", View: view.Table{Columns: list.Columns, Rows: slices.Clone(list.Rows[:9])}},
	}}
	profileModel(t, themedProfiles()) // which writes them to the file the palette is read from
	for name, c := range map[string]struct {
		answer view.View
		change func(m Model) Model
	}{
		"a wider window":  {list, func(m Model) Model { return sent(t, m, tea.WindowSizeMsg{Width: 130, Height: 30}) }},
		"a record beside": {list, func(m Model) Model { return send(t, sent(t, m, tea.WindowSizeMsg{Width: 160, Height: 30}), " ") }},
		"a palette": {list, func(m Model) Model {
			theme.Apply(map[string]string{"bad": "#123456", "primary": "#654321"})
			m.repaint()
			return m
		}},
		"a way of drawing status": {list, func(m Model) Model {
			theme.Apply(map[string]string{theme.GradesKey: "off"})
			m.repaint()
			return m
		}},
		"an environment of other colours": {list, func(m Model) Model {
			m.active = "staging"
			m.syncPalette(readStamps())
			return m
		}},
		"a live refresh":  {list, func(m Model) Model { return sent(t, m, resultMsg{cap: m.current, view: reworded(list), live: true}) }},
		"a re-run":        {list, func(m Model) Model { return sent(t, m, resultMsg{cap: m.current, view: reworded(list)}) }},
		"an order":        {list, func(m Model) Model { return m.sortResult(tableOrder{column: "Owner"}) }},
		"an order turned": {list, func(m Model) Model { return m.sortResult(tableOrder{column: "Name", desc: true}) }},
		"a filter":        {list, func(m Model) Model { return filterRows(t, m, "orbit-1") }},
		"columns turned off": {list, func(m Model) Model {
			return m.chooseColumns("", []string{"Name", "Note"}, []string{"Name", "Owner", "Status", "Note"})
		}},
		"wrapped values":   {list, func(m Model) Model { return send(t, m, "W") }},
		"a section folded": {page, func(m Model) Model { return send(t, m, "z") }},
		"every one folded": {page, func(m Model) Model { return send(t, m, "Z") }},
	} {
		theme.Apply(nil)
		m := onResult(t, c.answer)
		for _, key := range []string{"down", "down", "down"} {
			m = send(t, m, key)
		}
		was := m.viewport.GetContent()
		now := c.change(m)
		if now.viewport.GetContent() == was {
			t.Errorf("%s changes nothing of what is drawn, and so proves nothing", name)
		}
		checkDrawn(t, name, now)
		checkDrawn(t, name+", and a step", send(t, now, "down"))
	}
}

// The lines of nothing a wrapped value ends in are the row's: they have the band of the
// cursor on the last row of a list as on any other, and are off the end of the pane
// when it leaves.
func TestTheLastRowKeepsItsLinesOfNothingWhileTheCursorIsOnIt(t *testing.T) {
	m := send(t, onResult(t, view.Table{
		Columns: []view.Column{{Name: "Name"}, {Name: "Note"}},
		Rows:    [][]string{{"first", "one"}, {"last", "two\n\n\n"}},
	}), "W")
	short := m.viewport.TotalLineCount()
	on := send(t, m, "end")
	checkDrawn(t, "on the last row", on)
	if got := on.viewport.TotalLineCount(); on.row != 1 || got <= short {
		t.Fatalf("on row %d the pane has %d lines, and %d with the cursor elsewhere: the last row ends in none", on.row, got, short)
	}
	checkDrawn(t, "off the last row", send(t, on, "home"))
}

// A page that fails partway says so under what it drew, at every step over it.
func TestAPageThatFailsPartwaySaysSoUnderItsRows(t *testing.T) {
	m := onResult(t, view.Sections{Items: []view.Section{{ID: "pods", View: usageList(3)}, {ID: "lost", View: &view.Text{Body: "by address"}}}})
	for _, key := range []string{"down", "up", "down"} {
		m = send(t, m, key)
		if got := plain(m.viewport.GetContent()); !strings.Contains(got, "web-2") || strings.Count(got, "no pretty renderer") != 1 {
			t.Fatalf("after %s the pane holds\n%s", key, got)
		}
	}
	if m.row != 1 {
		t.Errorf("the cursor is on row %d of the list that was drawn", m.row)
	}
}
