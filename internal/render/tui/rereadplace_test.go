package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/pkg/view"
)

// An answer read again was drawn from its top and scrolled down to the cursor's row,
// so a page of a live list moved under its reader at every tick: the same row, on the
// pane's last line now, with other rows over it than the ones being read.

// reread is m with v as the answer of the capability on screen run again: by a tick
// of a live view, or by its refresh key.
func reread(t *testing.T, m Model, v view.View, live bool) Model {
	t.Helper()
	return sent(t, m, resultMsg{cap: m.current, view: v, live: live})
}

func TestAListReadAgainStaysWhereItIsOnTheScreen(t *testing.T) {
	list := rowsOf(80)
	opened := openedAt(t, homeRegistry(t, func() view.View { return list }, &ran{}), "demo.home", list, 80, 24)
	for name, keys := range map[string][]string{
		"opened":                  nil,
		"a page down":             {"pgdown"},
		"pages down, and rows up": {"pgdown", "pgdown", "up", "up", "up"},
		"up from its end":         {"end", "up", "up", "up", "up", "up"},
		"at its end":              {"end"},
	} {
		m := opened
		for _, key := range keys {
			m = send(t, m, key)
		}
		at, row := m.viewport.YOffset(), m.row
		for _, live := range []bool{true, false} {
			if got := reread(t, m, rowsOf(80), live); got.viewport.YOffset() != at || got.row != row {
				t.Errorf("%s: read again (live %v), the pane went from line %d to %d and the cursor from row %d to %d",
					name, live, at, got.viewport.YOffset(), row, got.row)
			}
		}
		back := answer(t, answer(t, m, "demo.run.show", view.Text{Body: "run"}), "demo.home", rowsOf(80))
		if got := back.viewport.YOffset(); got != at {
			t.Errorf("%s: back from another page, the pane went from line %d to %d", name, at, got)
		}
		rowOnPane(t, m, name+",")
	}
}

// Where its rows are fewer or elsewhere, the cursor's row is brought into view.
func TestAListReadAgainShorterShowsTheCursorsRow(t *testing.T) {
	list := rowsOf(80)
	m := openedAt(t, homeRegistry(t, func() view.View { return list }, &ran{}), "demo.home", list, 80, 24)
	m = send(t, m, "end")
	for _, n := range []int{60, 30, 5, 1} {
		got := reread(t, m, rowsOf(n), true)
		rowOnPane(t, got, "with fewer rows,")
		if got.viewport.port.PastBottom() {
			t.Errorf("with %d rows the pane is past the end of the answer", n)
		}
	}
	from := rowsOf(80)
	moved := rowsOf(80)
	moved.Rows = append(moved.Rows[60:], moved.Rows[:60]...)
	m = openedAt(t, homeRegistry(t, func() view.View { return from }, &ran{}), "demo.home", from, 80, 24)
	for range 3 {
		m = send(t, m, "pgdown")
	}
	rowOnPane(t, reread(t, m, moved, true), "with its rows in another order,")
}

// Another capability's answer opens at its own top, wherever the last one was left.
func TestAnotherAnswerOpensAtItsTop(t *testing.T) {
	list := rowsOf(80)
	m := openedAt(t, homeRegistry(t, func() view.View { return list }, &ran{}), "demo.home", list, 80, 24)
	m = answer(t, sent(t, send(t, m, "end"), tea.WindowSizeMsg{Width: 80, Height: 24}), "demo.plain", rowsOf(80))
	if m.viewport.YOffset() != 0 || m.row != 0 {
		t.Errorf("another list opened at line %d with the cursor on row %d", m.viewport.YOffset(), m.row)
	}
}
