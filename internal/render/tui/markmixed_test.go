package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A grid keeps a heading over the pane, a table drawn as records keeps none
// and pins the record the cursor is on, and a page's marks run one table into
// the next without either taking the other's rows.
func TestHeadingsAreKeptForGridsAndNotForRecords(t *testing.T) {
	marks := []cli.Mark{
		{Section: "a", Row: cli.HeadingRow, Line: 3, Lines: 1},
		{Section: "a", Row: 0, Line: 4, Lines: 2},
		{Section: "a", Row: 1, Line: 7, Lines: 1},
		{Section: "b", Row: 0, Line: 10, Lines: 5},
		{Section: "b", Row: 1, Line: 16, Lines: 5},
		{Section: "c", Row: cli.HeadingRow, Line: 23, Lines: 1},
		{Section: "c", Row: 0, Line: 24, Lines: 1},
		{Section: "d", Row: 0, Line: 26, Lines: 3},
	}
	got := headingsOf(marks, 2)
	want := []pinned{{at: 5, body: 6, end: 9}, {at: 25, body: 26, end: 26}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("headings %+v, want %+v", got, want)
	}
	if none := headingsOf(nil, 2); len(none) != 0 {
		t.Errorf("headings %+v for a drawing with no table", none)
	}
}

// mixedPage is a model on a page of two lists the cursor walks, one after the
// other: a grid of grid rows, and a table whose every column was asked for, too
// wide for its grid at this width and so drawn as records.
func mixedPage(t *testing.T, width, height, grid, cards int) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	tasks := view.Table{Columns: []view.Column{{Name: "ID", Kind: view.KindNumber}, {Name: "Task"}}}
	for i := range grid {
		tasks.Rows = append(tasks.Rows, []string{fmt.Sprint(i), fmt.Sprintf("task %d", i)})
	}
	wide := view.Table{Columns: []view.Column{{Name: "name"}}}
	for f := range 5 {
		wide.Columns = append(wide.Columns, view.Column{Name: fmt.Sprintf("field%d", f)})
	}
	for i := range cards {
		row := []string{fmt.Sprintf("card-%02d", i)}
		for f := range 5 {
			row = append(row, fmt.Sprintf("value %d of card %02d, long enough", f, i))
		}
		wide.Rows = append(wide.Rows, row)
	}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{
		Name: "demo", Summary: "demo",
		Capabilities: []plugin.Capability{
			{ID: "demo.page", Summary: "page", Safety: plugin.Read, Idempotent: true,
				Actions: []plugin.Action{
					{Key: "x", Label: "remove", Target: "demo.rm", Source: plugin.ActionRow, Section: "tasks"},
					{Key: "o", Label: "drop", Target: "demo.rm", Source: plugin.ActionRow, Section: "cards"},
				},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.Sections{Items: []view.Section{
						{ID: "tasks", Title: "Tasks", View: tasks},
						{ID: "cards", Title: "Cards", View: wide},
					}}, nil
				}},
			{ID: "demo.rm", Summary: "remove", Safety: plugin.Write, Idempotent: true,
				Inputs: []plugin.Field{{Name: "name", Type: plugin.String, Positional: true, Required: true, Help: "n"}},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.Text{Body: "removed"}, nil
				}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	c, _ := reg.Capability("demo.page")
	v, err := c.Run(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	sized, _ := New(reg, config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: width, Height: height})
	shown, _ := sized.(Model).Update(resultMsg{cap: c, view: v})
	return asRecords(t, shown.(Model), "cards")
}

// Walked from the first row of the grid to the last record, the cursor's row is
// on the pane at every step, the grid's heading is over the pane while its rows
// are under it and not once the cards are, and a card taller than what is left
// of the pane is shown from its name.
func TestACursorWalkingFromAGridIntoRecordsKeepsItsRowAndTheRightHeading(t *testing.T) {
	const grid, cards = 30, 6
	m := mixedPage(t, 60, 16, grid, cards)
	if !strings.Contains(m.viewport.GetContent(), "TASK") || strings.Contains(m.viewport.GetContent(), "FIELD0") || !strings.Contains(m.viewport.GetContent(), "field0") {
		t.Fatalf("the page is not a grid and records:\n%s", m.viewport.GetContent())
	}
	for range grid + cards - 1 {
		m = send(t, m, "down")
		name := fmt.Sprintf("task %d", m.row)
		if m.row >= grid {
			name = fmt.Sprintf("card-%02d", m.row-grid)
		}
		line := lineHolding(t, m, name)
		top, h := m.viewport.YOffset(), m.viewport.Height()
		covered := len(m.pinnedAt(top))
		if line < top+covered || line >= top+h {
			t.Fatalf("row %d (%s) is on line %d, and the pane shows lines %d to %d under %d of heading", m.row, name, line, top, top+h-1, covered)
		}
		// The grid's heading heads the pane exactly while the pane's top is in
		// the grid's rows, or on the heading itself.
		drawn, err := cli.Draw(m.result.raw, m.resultOptions())
		if err != nil {
			t.Fatal(err)
		}
		var head, last cli.Mark
		for _, mark := range drawn.Marks {
			switch {
			case mark.Section == "tasks" && mark.Row == cli.HeadingRow:
				head = mark
			case mark.Section == "tasks":
				last = mark
			}
		}
		headLine, endLine := head.Line+metaLines, last.Line+last.Lines-1+metaLines
		inGrid := top == headLine || (headLine < top && top+1 <= endLine)
		if shown := strings.Contains(paneLines(m)[0], "ID  TASK"); shown != inGrid {
			t.Fatalf("row %d, the pane from line %d (the grid is lines %d to %d): its first line is %q\n%s", m.row, top, headLine, endLine, paneLines(m)[0], strings.Join(paneLines(m), "\n"))
		}
	}
	// The last card is the page's end, and the cursor's last row is on it.
	if m.row != grid+cards-1 {
		t.Fatalf("walked to row %d, want the last", m.row)
	}
	if lines := paneLines(m); !strings.Contains(strings.Join(lines, "\n"), fmt.Sprintf("card-%02d", cards-1)) {
		t.Errorf("the last card's name is not on the pane:\n%s", strings.Join(lines, "\n"))
	}
}
