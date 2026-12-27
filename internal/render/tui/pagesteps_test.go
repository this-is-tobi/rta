package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A page key moved the cursor by a page of rows and the pane by as many lines as
// the cursor had moved, and on a page of several lists the next row can be any
// number of lines away: from the last row of one list, a page down went to the
// next one, and the text between the two was never on screen.

// turns are the ways to turn a page, each with the way back.
var turns = []struct {
	name     string
	down, up tea.Msg
}{
	{"pgdown and pgup", pressFor("pgdown"), pressFor("pgup")},
	{"ctrl+d and ctrl+u", pressFor("ctrl+d"), pressFor("ctrl+u")},
	{"the wheel", tea.MouseWheelMsg{Button: tea.MouseWheelDown}, tea.MouseWheelMsg{Button: tea.MouseWheelUp}},
}

func proseOf(tag string, n int) view.Text {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("%s line %d", tag, i+1)
	}
	return view.Text{Body: strings.Join(lines, "\n")}
}

// apart is a page of three lists with n lines of text before each.
func apart(n int) view.Sections {
	return view.Sections{Items: []view.Section{
		{ID: "lead", Title: "Lead", View: proseOf("lead", n)},
		{ID: "a", Title: "Runs", View: rowsOf(5)},
		{ID: "between", Title: "Between", View: proseOf("between", n)},
		{ID: "b", Title: "Jobs", View: rowsOf(40)},
		{ID: "more", Title: "More", View: proseOf("more", n)},
		{ID: "c", Title: "Alerts", View: rowsOf(2)},
		{ID: "notes", Title: "Notes", View: proseOf("notes", 4)},
	}}
}

// manyWords is a list whose rows take several lines each once its values are wrapped.
func manyWords(rows, words int) view.Table {
	tbl := rowsOf(rows)
	for i := range tbl.Rows {
		tbl.Rows[i][1] = strings.TrimSpace(strings.Repeat(fmt.Sprintf("word%d ", i), words))
	}
	return tbl
}

// pageFixtures are the pages every way to turn one is tried on.
func pageFixtures(t *testing.T) map[string]Model {
	t.Helper()
	open := func(v view.View, w, h int) Model {
		return openedAt(t, homeRegistry(t, func() view.View { return v }, &ran{}), "demo.home", v, w, h)
	}
	out := map[string]Model{
		"a list, and little under it": open(view.Sections{Items: []view.Section{
			{ID: "a", Title: "Runs", View: rowsOf(40)}, {ID: "notes", Title: "Notes", View: proseOf("notes", 3)},
		}}, 80, 24),
		"rows of several lines": send(t, open(manyWords(30, 40), 60, 24), "W"),
		"rows of several lines on a page": send(t, open(view.Sections{Items: []view.Section{
			{ID: "a", Title: "Runs", View: manyWords(9, 60)},
			{ID: "between", Title: "Between", View: proseOf("between", 30)},
			{ID: "b", Title: "Jobs", View: manyWords(9, 30)},
		}}, 60, 24), "W"),
	}
	out["records"] = records(t, 44, 24, 12, 3)
	out["records taller than the pane"] = records(t, 44, 16, 4, 16)
	out["sections folded"] = open(view.Sections{Items: []view.Section{
		{ID: "sensors", Title: "Sensors", View: graded("core", 21, "ok")},
		{ID: "between", Title: "Between", View: proseOf("between", 40)},
		{ID: "disks", Title: "Disks", View: saying(graded("disk", 30, "ok"), 2, "failed")},
		{ID: "services", Title: "Services", View: graded("svc", 12, "ok")},
		{ID: "notes", Title: "Notes", View: proseOf("notes", 40)},
	}}, 80, 24)
	out["a filter on"] = send(t, filterRows(t, open(apart(17), 80, 24), "x"), "enter")
	for _, n := range []int{0, 1, 5, 17, 60} {
		for _, h := range []int{12, 24} {
			out[fmt.Sprintf("lists %d lines apart in %d lines", n, h)] = open(apart(n), 80, h)
		}
	}
	return out
}

// linesOn are the lines of the answer that are on the pane.
func linesOn(m Model) []int {
	top := m.viewport.YOffset()
	on := m.pinnedAt(top)
	for at := top + len(on); at < min(top+m.viewport.Height(), m.viewport.TotalLineCount()); at++ {
		on = append(on, at)
	}
	return on
}

// turned is m turned by msg until it answers no more, with every line that was on
// the pane on the way.
func turned(t *testing.T, m Model, msg tea.Msg) (Model, map[int]bool) {
	t.Helper()
	seen := map[int]bool{}
	for range 2 * m.viewport.TotalLineCount() {
		for _, at := range linesOn(m) {
			seen[at] = true
		}
		next := sent(t, m, msg)
		if next.viewport.YOffset() == m.viewport.YOffset() && next.row == m.row {
			return next, seen
		}
		m = next
	}
	t.Fatalf("%v never came to the end of the page", msg)
	return m, nil
}

func unseen(m Model, seen map[int]bool) []int {
	var out []int
	for at := range m.viewport.TotalLineCount() {
		if !seen[at] {
			out = append(out, at)
		}
	}
	return out
}

func TestEveryLineOfAPageIsOnScreenAsItIsTurned(t *testing.T) {
	for name, opened := range pageFixtures(t) {
		if !opened.scrolls() || !opened.walked() {
			t.Fatalf("%s: the fixture has nothing to turn", name)
		}
		for _, w := range turns {
			atTop, _ := turned(t, opened, w.up)
			bottom, seen := turned(t, atTop, w.down)
			if missed := unseen(bottom, seen); len(missed) > 0 {
				t.Errorf("%s: %s down went past lines %v without showing them", name, w.name, missed)
			}
			if !bottom.viewport.AtBottom() {
				t.Errorf("%s: %s down stopped at line %d of %d", name, w.name, bottom.viewport.YOffset(), bottom.viewport.TotalLineCount())
			}
			top, seen := turned(t, bottom, w.up)
			if missed := unseen(top, seen); len(missed) > 0 {
				t.Errorf("%s: %s back up went past lines %v without showing them", name, w.name, missed)
			}
			if !top.viewport.AtTop() {
				t.Errorf("%s: %s back up stopped at line %d", name, w.name, top.viewport.YOffset())
			}
		}
	}
}

// The row a key acts on is the one under the cursor, so a page turned to a list
// takes the cursor to it: left on the list before, it was the row off the pane
// that the next key was about.
func TestThePageTurnedTakesTheCursorToTheRowsOnIt(t *testing.T) {
	for name, opened := range pageFixtures(t) {
		for _, w := range turns {
			m := opened
			for _, msg := range []tea.Msg{w.down, w.up} {
				for range 120 {
					before := fingerprint(m)
					m = sent(t, m, msg)
					if row, ok := wholeRowOn(m); ok && !m.rowShown() {
						t.Fatalf("%s: %s left the cursor on row %d, off the pane, with row %d on it:\n%s",
							name, w.name, m.row, row, strings.Join(paneLines(m), "\n"))
					}
					if fingerprint(m) == before {
						break // the end of the page, where every other turn is this one
					}
				}
			}
		}
	}
}

// wholeRowOn is a row of the page's lists that is on the pane whole, clear of its
// last line, which the pane keeps under the cursor's row.
func wholeRowOn(m Model) (int, bool) {
	stops := m.result.stopsIn(m.result.raw)
	marks := m.result.drawn.marksFor(m.result.raw, m.resultOptions())
	top := m.viewport.YOffset()
	from, to := top+len(m.pinnedAt(top)), top+m.viewport.Height()-2
	for i := range walkedRowCount(stops) {
		cur, _ := cursorAt(stops, i)
		if mark, ok := rowMark(marks, cur); ok {
			if span := spanOf(mark, metaLines); from <= span.first && span.last <= to {
				return i, true
			}
		}
	}
	return 0, false
}

// What stands between two lists is read there: an answer read again, as a live page
// is every few seconds, went back to the list the cursor was in.
func TestAPageTurnedPastItsListIsReadOnFromThereAfterARefresh(t *testing.T) {
	page := apart(60)
	m := openedAt(t, homeRegistry(t, func() view.View { return page }, &ran{}), "demo.home", page, 80, 24)
	for m.row < 4 || m.rowShown() {
		m = send(t, m, "pgdown")
	}
	at := m.viewport.YOffset()
	if cur, _ := m.cursorIn(m.result.raw); cur.section != "a" || cur.row != 4 {
		t.Fatalf("past the first list the cursor is on %s row %d, want its last row", cur.section, cur.row)
	}
	m = answer(t, m, "demo.home", apart(60))
	if got := m.viewport.YOffset(); got != at {
		t.Errorf("a refresh moved the pane from line %d to %d", at, got)
	}
	shorter := sent(t, m, tea.WindowSizeMsg{Width: 80, Height: 22})
	if got := shorter.viewport.YOffset(); got != at {
		t.Errorf("a shorter window moved the pane from line %d to %d", at, got)
	}

	back := answer(t, answer(t, m, "demo.run.show", view.Text{Body: "run"}), "demo.home", apart(60))
	if got := back.viewport.YOffset(); got != at {
		t.Errorf("back on the page left at line %d, the pane is at %d", at, got)
	}

	on := send(t, m, "down")
	rowOnPane(t, on, "after down,")
	if cur, _ := on.cursorIn(on.result.raw); cur.section != "b" || cur.row != 0 {
		t.Errorf("down goes to %s row %d, want the first row of the next list", cur.section, cur.row)
	}
	rowOnPane(t, send(t, m, "enter"), "after a key that acts on the row,")
}
