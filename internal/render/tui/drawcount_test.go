package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// A step of the cursor draws the answer once: it is drawn with the row marked,
// and where that row is comes from the marks of that drawing, whichever row it
// marks. Drawn once more to find the row it moved to, a page key or the wheel
// took two drawings of a list, and a list of a thousand rows is not drawn for
// nothing.
func TestAStepOfTheCursorDrawsTheAnswerOnce(t *testing.T) {
	for name, m := range map[string]Model{
		"a grid":        longList(t, 100, 20, 80),
		"records":       records(t, 44, 24, 12, 3),
		"a page":        listPage(t, 80, 16, 30, 60),
		"a narrow page": listPage(t, 44, 16, 30, 60),
	} {
		if !m.interactive() {
			t.Fatalf("%s: the list is not walked", name)
		}
		m = send(t, m, "down")
		moved := 0
		for _, key := range []string{"down", "down", "pgdown", "pgdown", "ctrl+d", "up", "pgup", "end", "home", "wheel"} {
			before, row := m.result.drawn.draws, m.row
			if key == "wheel" {
				m = sent(t, m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
			} else {
				m = send(t, m, key)
			}
			if m.row == row {
				continue
			}
			moved++
			if drew := m.result.drawn.draws - before; drew != 1 {
				t.Errorf("%s: %s moved the cursor from row %d to %d and drew the answer %d times", name, key, row, m.row, drew)
			}
		}
		if moved < 5 {
			t.Errorf("%s: the cursor moved on only %d of the steps, so the count proves little", name, moved)
		}
	}
}
