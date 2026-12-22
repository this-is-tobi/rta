package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/pkg/view"
)

// clickAt is m after a click at x, y, which must start no run: a click points
// and never acts.
func clickAt(t *testing.T, m Model, x, y int) Model {
	t.Helper()
	return quietly(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// lineWith is the screen line that holds text, from cell from on.
func lineWith(t *testing.T, m Model, from int, text string) int {
	t.Helper()
	for y, line := range screenLines(m) {
		if cells := []rune(line); from < len(cells) && strings.Contains(string(cells[from:]), text) {
			return y
		}
	}
	t.Fatalf("no line holds %q from cell %d:\n%s", text, from, plain(m.View().Content))
	return 0
}

// listSide is the screen's lines as far as the list goes, less the record beside
// it.
func listSide(m Model) []string {
	_, listW, _ := m.inspectLayout()
	lines := screenLines(m)
	for y, line := range lines {
		cells := []rune(line)
		lines[y] = string(cells[:min(listW, len(cells))])
	}
	return lines
}

// lineOfRow is the screen line of row i of deploysOn drawn a row a line, counted
// from the one that carries the cursor.
func lineOfRow(t *testing.T, m Model, i int) int {
	t.Helper()
	for y, line := range listSide(m) {
		if strings.Contains(line, "▸") {
			return y + i - m.row
		}
	}
	t.Fatalf("no line of the list carries the cursor:\n%s", plain(m.View().Content))
	return 0
}

// holdsADeploy reports whether a line of a list is a deploy's.
func holdsADeploy(line string) bool {
	return slices.ContainsFunc(relayServices, func(s struct{ name, status, word, env, message, started string }) bool {
		return strings.Contains(line, s.name) && strings.Contains(line, s.started)
	})
}

// Every line of the screen, wherever the list is scrolled to: on a row the
// cursor goes there and the list stays where it is under the pointer, and on
// anything else, the headings kept over the pane, the line above them, the
// border and the bar, the cursor stays. A call waiting for an answer holds a line
// above the screen, and every row is a line lower.
func TestAClickSelectsTheRowItIsOnAndNothingElse(t *testing.T) {
	for _, keys := range [][]string{nil, {"pgdown"}, {"pgdown", "pgdown", "up"}, {"end"}, {"space", "pgdown"}, {"waiting", "pgdown"}} {
		m := deploysOn(t, 60, 160, 20)
		if len(keys) > 0 && keys[0] == "waiting" {
			parkCall(t, "note.rm", "2", "would remove note 2: third note")
			if m = sent(t, m, waitingMsg{calls: readWaiting()}); m.banner != 1 {
				t.Fatalf("a waiting call holds %d lines above the screen", m.banner)
			}
			keys = keys[1:]
		}
		m = keysOn(t, m, keys...)
		rows, first := 0, lineOfRow(t, m, 0)
		for y, line := range listSide(m) {
			want := m.row
			if holdsADeploy(line) {
				if want = y - first; want == m.row {
					continue
				}
				rows++
			}
			got := clickAt(t, m, 12, y)
			if got.row != want || got.viewport.YOffset() != m.viewport.YOffset() {
				t.Errorf("after %v a click on line %d, %q, put the cursor on row %d and the list at %d, want %d and %d",
					keys, y, line, got.row, got.viewport.YOffset(), want, m.viewport.YOffset())
			}
			if got.inspecting() != m.inspecting() {
				t.Errorf("after %v a click on line %d opened or closed the record", keys, y)
			}
		}
		if rows < 8 {
			t.Fatalf("after %v only %d rows were clicked:\n%s", keys, rows, plain(m.View().Content))
		}
	}
}

// The line that carries the cursor's mark is the one that was clicked, and the
// record beside the list is that row's.
func TestTheRecordFollowsAClick(t *testing.T) {
	m := keysOn(t, deploysOn(t, 12, 160, 30), "space")
	y := lineOfRow(t, m, 4)
	got := clickAt(t, m, 12, y)
	if line := listSide(got)[y]; !strings.Contains(line, "▸") {
		t.Errorf("the clicked line does not carry the cursor: %s", line)
	}
	recordOnScreen(t, got, inspectSplit, false)
	if top := strings.Split(paneOf(t, got), "\n")[0]; !strings.Contains(top, relayServices[4].name) {
		t.Errorf("the record beside the list is headed %q, want the clicked row's %s", top, relayServices[4].name)
	}
}

// The row under the cursor is opened by a click as space opens it, beside the
// list or over it, and never by the enter its plugin declared; and what a click
// opened a click does not close, which is what a third one of a quick hand would
// do.
func TestAClickOnTheRowUnderTheCursorOpensItsRecord(t *testing.T) {
	for w, shape := range map[int]inspectShape{160: inspectSplit, 80: inspectSheet} {
		var ran []string
		m := relayOn(t, "relay.deploys", &ran, func() view.View { return relayDeploys(12) }, w, 30)
		y := lineOfRow(t, m, 0)
		opened := clickAt(t, m, 12, y)
		recordOnScreen(t, opened, shape, shape == inspectSheet)
		again := clickAt(t, opened, 12, y)
		recordOnScreen(t, again, shape, shape == inspectSheet)
		if again.row != 0 || len(ran) > 0 {
			t.Errorf("at %d the clicks left the cursor on row %d and ran %v", w, again.row, ran)
		}
	}
}

// A click on the last row of the pane selects it where it is: moved up to keep
// a line under it, as a key moves it, the second click of the two that open a
// row landed on the next one.
func TestTwoClicksOnOneLineOpenOneRow(t *testing.T) {
	m := deploysOn(t, 60, 160, 20)
	last := 0
	for y, line := range listSide(m) {
		if holdsADeploy(line) {
			last = y
		}
	}
	want := last - lineOfRow(t, m, 0)
	twice := clickAt(t, clickAt(t, m, 12, last), 12, last)
	if twice.row != want || !twice.inspecting() {
		t.Errorf("two clicks on the pane's last row left the cursor on row %d with its record open %v, want %d and true",
			twice.row, twice.inspecting(), want)
	}
}

// A row wrapped over several lines is that row on every one of them.
func TestAClickOnAnyLineOfARowSelectsIt(t *testing.T) {
	m := keysOn(t, deploysOn(t, 12, 160, 60), "W")
	first := lineWith(t, m, 0, relayServices[2].name)
	if next := listSide(m)[first+1]; holdsADeploy(next) || strings.Trim(next, " │") == "" {
		t.Fatalf("the row takes one line:\n%s", plain(m.View().Content))
	}
	if got := clickAt(t, m, 12, first+1); got.row != 2 {
		t.Errorf("a click on the second line of row 2 put the cursor on row %d", got.row)
	}

	// And drawn as a record, a line a field, from its name to its last field.
	one := deploysOn(t, 1, 30, 60)
	for _, text := range []string{"status", "48.2 MiB", "12m ago"} {
		y := lineWith(t, one, 0, text)
		if got := clickAt(t, one, 12, y); !got.inspecting() {
			t.Errorf("a click on %q of the row drawn as a record did not open it:\n%s", text, plain(one.View().Content))
		}
	}
}

// On a page of several lists a click goes to the list it lands in, and a list
// the cursor cannot walk, the second of two that share a key, is not mistaken
// for the first.
func TestAClickOnAPageOfSeveralLists(t *testing.T) {
	m := psOn(t, func() view.View { return usagePage() }, 100, 40)
	got := clickAt(t, m, 8, lineWith(t, m, 0, "logs/b.log"))
	if cur, _ := got.cursorIn(got.result.raw); cur.section != "files" || cur.row != 1 {
		t.Errorf("a click on the second file put the cursor on row %d of %q", cur.row, cur.section)
	}
	if got := clickAt(t, m, 8, lineWith(t, m, 0, "12.0 KiB")); got.row != 0 || got.inspecting() {
		t.Errorf("a click on the summary moved the cursor to row %d", got.row)
	}

	twins := usagePage()
	twins.Items[2].ID = twins.Items[1].ID
	m = psOn(t, func() view.View { return twins }, 100, 40)
	for _, text := range []string{"cache/a.bin", "logs/b.log"} {
		if got := clickAt(t, m, 8, lineWith(t, m, 0, text)); got.row != 0 || got.inspecting() {
			t.Errorf("a click on %s, in a list the cursor does not walk, left it on row %d with a record open %v",
				text, got.row, got.inspecting())
		}
	}
}

// The side clicked has the keys, and in the record the field cursor goes to the
// field under the pointer, with the record where it was. On what is no field, the
// row's keys and the line that names what is below, only the keys go.
func TestAClickInTheRecord(t *testing.T) {
	for _, w := range []int{160, 80} {
		m := keysOn(t, deploysOn(t, 12, w, 18), "space")
		_, listW, _ := m.inspectLayout()
		if w == 80 {
			listW = 0
		}
		click := func(m Model, text string) Model { return clickAt(t, m, listW+6, lineWith(t, m, listW, text)) }

		field := click(m, "env ")
		if !field.recordKeyed() || !strings.EqualFold(fieldUnder(t, field), "env") || field.row != 0 {
			t.Errorf("at %d a click on Env left the keys in the record %v on field %q", w, field.recordKeyed(), fieldUnder(t, field))
		}

		// Scrolled first, past the field that tab would go to.
		far := m
		for range 2 {
			far = quietly(t, far, tea.MouseWheelMsg{X: listW + 6, Y: 6, Button: tea.MouseWheelDown})
		}
		if strings.Contains(paneOf(t, far), "env ") {
			t.Fatalf("at %d the record was not scrolled past its first fields:\n%s", w, paneOf(t, far))
		}
		for _, text := range []string{"message ", "size "} {
			got := click(far, text)
			if want := strings.TrimSpace(text); !strings.EqualFold(fieldUnder(t, got), want) || got.inspect.top != far.inspect.top {
				t.Errorf("at %d a click on %s of a scrolled record went to field %q and moved it from line %d to %d",
					w, want, fieldUnder(t, got), far.inspect.top, got.inspect.top)
			}
		}

		for text, from := range map[string]Model{"promote": far, " below": m} {
			got := click(from, text)
			if !got.recordKeyed() || got.inspect.top != from.inspect.top || fieldUnder(t, got) == "" {
				t.Errorf("at %d a click on %q left the keys in the record %v, the record at %d from %d and field %q",
					w, text, got.recordKeyed(), got.inspect.top, from.inspect.top, fieldUnder(t, got))
			}
			if kept := click(field, text); fieldUnder(t, kept) != fieldUnder(t, field) {
				t.Errorf("at %d a click on %q moved the field cursor to %q", w, text, fieldUnder(t, kept))
			}
		}
	}

	// Every line of a value is its field's, the panel's border is the record's, and
	// the bar under both sides is neither's.
	m := keysOn(t, deploysOn(t, 12, 160, 24), "space")
	_, listW, _ := m.inspectLayout()
	if got := clickAt(t, m, listW+6, lineWith(t, m, listW, "@sha256:")); fieldUnder(t, got) != "image" {
		t.Errorf("a click on the last line of the image went to field %q", fieldUnder(t, got))
	}
	recordOnScreen(t, clickAt(t, m, listW, 0), inspectSplit, true)
	recordOnScreen(t, clickAt(t, m, listW+6, 23), inspectSplit, false)
	recordOnScreen(t, clickAt(t, keysOn(t, m, "tab"), 12, 23), inspectSplit, true)

	// And back: a click anywhere in the list gives it the keys, on the row the
	// cursor is on without closing the record, and on its headings without moving
	// the cursor.
	in := keysOn(t, deploysOn(t, 12, 160, 24), "space", "tab")
	for y, want := range map[int]int{lineOfRow(t, in, 0): 0, lineWith(t, in, 0, "SERVICE"): 0, lineOfRow(t, in, 3): 3} {
		got := clickAt(t, in, 12, y)
		recordOnScreen(t, got, inspectSplit, false)
		if got.row != want {
			t.Errorf("a click on line %d put the cursor on row %d, want %d", y, got.row, want)
		}
	}
}

// An armed answer is let go by a click as by any key that is not its own, and
// the click is spent on it: the line that names the call and a list whose cursor
// has moved to another one are not on screen together.
func TestAClickLetsGoOfAnArmedAnswer(t *testing.T) {
	parkCall(t, "note.rm", "2", "would remove note 2: third note")
	armed := press(t, screenOf(t, "agent.pending", nil), "a")
	if armed.armed == nil {
		t.Fatal("a armed nothing")
	}
	got := clickAt(t, armed, 12, lineWith(t, armed, 0, "▸"))
	if got.armed != nil || got.inspecting() || !strings.Contains(plain(got.View().Content), "nothing approved") {
		t.Errorf("a click left the answer armed %v and a record open %v:\n%s", got.armed != nil, got.inspecting(), plain(got.View().Content))
	}
}

// The message a key left on the bar is read by the time somebody clicks, and the
// other buttons, a page with no row and a question on screen are not clicked.
func TestWhatAClickLeavesAlone(t *testing.T) {
	m := deploysOn(t, 12, 160, 30)
	m.flash = "promoted"
	y := lineOfRow(t, m, 3)
	if got := clickAt(t, m, 12, y); got.flash != "" || got.row != 3 {
		t.Errorf("a click left the message %q and the cursor on row %d", got.flash, got.row)
	}
	for _, b := range []tea.MouseButton{tea.MouseRight, tea.MouseMiddle} {
		if got := quietly(t, m, tea.MouseClickMsg{X: 12, Y: y, Button: b}); got.row != 0 || got.inspecting() {
			t.Errorf("button %v moved the cursor to row %d", b, got.row)
		}
	}
	prose := psOn(t, func() view.View { return view.Text{Body: "one\ntwo\nthree"} }, 100, 30)
	failed := sent(t, prose, resultMsg{cap: prose.current, err: view.Errorf("relay.refused", "two of them")})
	empty := deploysOn(t, 0, 100, 30)
	for name, m := range map[string]Model{"prose": prose, "a failure": failed, "an empty list": empty} {
		for y := range m.height {
			if got := clickAt(t, m, 6, y); got.inspect.open || got.inspect.focus || got.row != 0 {
				t.Errorf("a click on line %d of %s opened a record", y, name)
			}
		}
	}
	asked := m
	asked.mode = modeConfirm
	next, _ := asked.Update(tea.MouseClickMsg{X: 12, Y: y, Button: tea.MouseLeft})
	if got := next.(Model); got.row != 0 || got.inspect.open {
		t.Errorf("a click under a question moved the cursor to row %d", got.row)
	}
}
