package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A step of the cursor draws the row it comes to and no other: the row it leaves is in
// the drawing that is kept, which has no row highlighted, and so is where each of them
// is. A list was drawn whole for every step, which nobody saw on fifty rows, and past a
// thousand it fell behind a key held down.
//
// Held to two rows and not to the one: the row left and the row come to are what a step
// changes, however they are drawn, and what it draws must not grow with the list.
func TestAStepOfTheCursorDrawsTwoRowsAtMost(t *testing.T) {
	const most = 2
	split := send(t, listOfRows(t, 60), " ")
	if shape, _, _ := split.inspectLayout(); shape != inspectSplit {
		t.Fatal("no record is beside the list")
	}
	wrapped := send(t, onResult(t, notesListing()), "W")
	for name, c := range map[string]struct {
		m     Model
		moves int // the fewest steps that move the cursor, for the count to prove something
	}{
		"a grid":          {longList(t, 100, 20, 80), 5},
		"a long grid":     {longList(t, 100, 20, 1500), 5},
		"records":         {records(t, 44, 24, 12, 3), 5},
		"a page":          {listPage(t, 80, 16, 30, 60), 5},
		"a narrow page":   {listPage(t, 44, 16, 30, 60), 5},
		"a record beside": {split, 5},
		"wrapped values":  {wrapped, 2},
		"bars":            {send(t, onResult(t, usageList(40)), "home"), 5},
	} {
		m := c.m
		if !m.walked() {
			t.Fatalf("%s: the list is not walked", name)
		}
		m = send(t, m, "down")
		moved := 0
		for _, key := range []string{"down", "down", "pgdown", "pgdown", "ctrl+d", "up", "pgup", "end", "home", "wheel", "click"} {
			before, row := m.result.drawn.rows, m.row
			switch key {
			case "wheel":
				m = sent(t, m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
			case "click":
				m = sent(t, m, tea.MouseClickMsg{Button: tea.MouseLeft, X: 4, Y: 8})
			default:
				m = send(t, m, key)
			}
			if m.row == row {
				continue
			}
			moved++
			if drew := m.result.drawn.rows - before; drew > most {
				t.Errorf("%s: %s moved the cursor from row %d to %d and drew %d rows", name, key, row, m.row, drew)
			}
		}
		if moved < c.moves {
			t.Errorf("%s: the cursor moved on only %d of the steps, so the count proves little", name, moved)
		}
	}
}

// Nor does a pane that is given other lines, by the window or by the bar under it,
// draw a list again, which is as long in any pane. A chart is drawn to fill it, and is.
func TestAPaneOfAnotherHeightDrawsNoRowAgain(t *testing.T) {
	m := longList(t, 100, 30, 80)
	for _, height := range []int{29, 20, 44} {
		before := m.result.drawn.rows
		m = sent(t, m, tea.WindowSizeMsg{Width: 100, Height: height})
		if drew := m.result.drawn.rows - before; drew > 1 {
			t.Errorf("a window of %d lines drew %d rows, and the one under the cursor is all there is to draw", height, drew)
		}
	}
}

// usageList is a list of n pods whose figures are drawn beside a bar.
func usageList(n int) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "Pod"}, {Name: "CPU", Kind: view.KindUsage}}}
	for i := range n {
		t.Rows = append(t.Rows, []string{fmt.Sprintf("web-%d", i), fmt.Sprintf("%d%%", i*3)})
	}
	return t
}

// listOfRows is a model on a list of rows, of columns of every width a listing has.
func listOfRows(tb testing.TB, rows int) Model {
	tb.Helper()
	list := view.Table{Columns: []view.Column{
		{Name: "Name", Kind: view.KindName}, {Name: "Namespace"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Restarts", Kind: view.KindNumber},
		{Name: "Node", Priority: 1}, {Name: "Image"}, {Name: "Age", Kind: view.KindDuration},
	}}
	for i := range rows {
		list.Rows = append(list.Rows, []string{
			fmt.Sprintf("orbit-api-7d9f8b6c5-%05d", i), "staging", []string{"Running", "Pending", "Failed"}[i%3], fmt.Sprint(i % 7),
			fmt.Sprintf("node-%d.eu-west-1.example.invalid", i%12),
			fmt.Sprintf("registry.example.invalid/platform/services/orbit-api/server:2026.10.%d-%05d", i%28, i), fmt.Sprintf("%dd", i%90),
		})
	}
	c := plugin.Capability{ID: "demo.pods", Summary: "list the pods", Safety: plugin.Read}
	sized, _ := New(registry.New(), config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: 180, Height: 50})
	shown, _ := sized.(Model).Update(resultMsg{cap: c, view: list})
	return shown.(Model)
}

// One key of the cursor and the paint after it, which a key held down asks for as
// often as the terminal repeats it.
func BenchmarkAStepDownAList(b *testing.B) {
	for _, rows := range []int{50, 500, 2000, 10000} {
		for _, beside := range []bool{false, true} {
			name := fmt.Sprintf("%d rows", rows)
			if beside {
				name += ", a record beside"
			}
			b.Run(name, func(b *testing.B) {
				var m tea.Model = listOfRows(b, rows)
				if beside {
					m, _ = m.Update(pressFor(" "))
				}
				keys := []tea.Msg{pressFor("down"), pressFor("up")}
				b.ReportAllocs()
				b.ResetTimer()
				for i := range b.N {
					m, _ = m.Update(keys[i%2])
					_ = m.View()
				}
			})
		}
	}
}
