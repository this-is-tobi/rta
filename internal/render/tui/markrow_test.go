package tui

import (
	"fmt"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/cli"
)

// The row the cursor is on stays on the pane, under the heading the pane keeps
// over its top, wherever the page puts the list and whichever way the cursor
// goes. Its line is the one its mark says, and the line the row is drawn on: a
// grid's row and a record's name, at a width for each.
func TestTheCursorsRowStaysInViewFromItsMark(t *testing.T) {
	for _, width := range []int{80, 44} {
		m := listPage(t, width, 16, 30, 60)
		if !m.interactive() {
			t.Fatal("the page's list is not walked")
		}
		var keys []string
		for range 59 {
			keys = append(keys, "down")
		}
		keys = append(keys, "pgup", "pgup", "ctrl+d", "ctrl+u", "end", "home")
		for range 20 {
			keys = append(keys, "down")
		}
		for step, key := range keys {
			m = send(t, m, key)
			drawn, err := cli.Draw(m.result.raw, m.resultOptions())
			if err != nil {
				t.Fatal(err)
			}
			line := -1
			for _, mark := range drawn.Marks {
				if mark.Section == "rows" && mark.Row == m.row {
					line = mark.Line + 2
				}
			}
			if want := lineHolding(t, m, fmt.Sprintf("row-%03d", m.row)); line != want {
				t.Fatalf("width %d, step %d (%s): row %d's mark says line %d, and the row is drawn on line %d", width, step, key, m.row, line, want)
			}
			_, covered := m.pinnedAt(m.viewport.YOffset())
			if top, h := m.viewport.YOffset(), m.viewport.Height(); line < top+covered || line >= top+h {
				t.Fatalf("width %d, step %d (%s): row %d is on line %d, and the pane shows lines %d to %d under %d of heading", width, step, key, m.row, line, top, top+h-1, covered)
			}
		}
	}
}
