package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The pane finds the cursor's row, and the heading it keeps over its top, in
// where the drawing says its tables and rows are (cli.Mark), and does not draw
// the answer again to look for them.

// pageOfTwoTables is a model on a page of two tall tables, from a capability with no
// actions, so the pane is turned rather than walked: each table is under a
// heading of its own, and neither is the other's.
func pageOfTwoTables(t *testing.T, width, height, n int) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	first := view.Table{Columns: []view.Column{{Name: "ID", Kind: view.KindNumber}, {Name: "Task"}}}
	second := view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "Owner"}}}
	for i := 1; i <= n; i++ {
		first.Rows = append(first.Rows, []string{fmt.Sprint(i), fmt.Sprintf("task %d", i)})
		second.Rows = append(second.Rows, []string{fmt.Sprintf("name %d", i), fmt.Sprintf("owner %d", i)})
	}
	page := view.Sections{Items: []view.Section{
		{ID: "first", Title: "First", View: first},
		{ID: "second", Title: "Second", View: second},
	}}
	sized, _ := New(testRegistry(t), config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: width, Height: height})
	shown, _ := sized.(Model).Update(resultMsg{
		cap:  plugin.Capability{ID: "demo.two", Summary: "two tables", Safety: plugin.Read},
		view: page,
	})
	return shown.(Model)
}

// lineHolding is the line of the answer that holds text, and fails the test if
// none does.
func lineHolding(t *testing.T, m Model, text string) int {
	t.Helper()
	at := slices.IndexFunc(strings.Split(plain(m.viewport.GetContent()), "\n"), func(l string) bool { return strings.Contains(l, text) })
	if at < 0 {
		t.Fatalf("no line of the answer holds %q", text)
	}
	return at
}

// The heading over the pane's top is the one of the table whose rows are under
// it: the first table's down its rows, the second's once they have taken its
// place, and none on the lines between them, which belong to neither.
func TestTheHeadingOverThePaneIsTheOneOfTheTableUnderItsTop(t *testing.T) {
	m := pageOfTwoTables(t, 100, 20, 40)
	for _, c := range []struct {
		row  string
		want string
	}{
		{"task 20", "ID  TASK"},
		{"task 38", "ID  TASK"},
		{"name 2", "NAME"},
		{"name 20", "NAME"},
	} {
		m.viewport.SetYOffset(lineHolding(t, m, c.row))
		lines := paneLines(m)
		if !strings.Contains(lines[0], c.want) || strings.Contains(lines[0], c.row) {
			t.Errorf("scrolled to %q the pane opens on %q, want the heading %q\n%s", c.row, lines[0], c.want, strings.Join(lines, "\n"))
		}
		if c.want == "NAME" && !strings.Contains(lines[0], "OWNER") {
			t.Errorf("scrolled to %q the pane opens on %q, want the second table's heading", c.row, lines[0])
		}
	}
	// On the second table's own heading the pane has left the first table.
	m.viewport.SetYOffset(lineHolding(t, m, "SECOND"))
	if lines := paneLines(m); !strings.Contains(lines[0], "SECOND") {
		t.Errorf("scrolled to the second section's heading the pane opens on %q", lines[0])
	}
	// And the blank line before it is under no table's rows.
	m.viewport.SetYOffset(lineHolding(t, m, "SECOND") - 1)
	if lines := paneLines(m); strings.Contains(lines[0], "TASK") || strings.Contains(lines[0], "OWNER") {
		t.Errorf("scrolled to the line between the tables the pane opens on a heading: %q", lines[0])
	}
}

// listPage is a model on a page of a text, lead lines long, over a list of rows
// rows whose cursor walks, in a pane of height lines.
func listPage(t *testing.T, width, height, lead, rows int) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	cells := make([][]string, rows)
	for i := range cells {
		cells[i] = []string{fmt.Sprintf("row-%03d", i), fmt.Sprintf("held by owner %03d", i)}
	}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{
		Name: "demo", Summary: "demo",
		Capabilities: []plugin.Capability{
			{ID: "demo.list", Summary: "list", Safety: plugin.Read, Idempotent: true,
				Actions: []plugin.Action{{Key: "x", Label: "remove", Target: "demo.rm", Source: plugin.ActionRow}},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.Sections{Items: []view.Section{
						{ID: "lead", Title: "Lead", View: view.Text{Body: strings.Repeat("a line said above the list\n", lead)}},
						{ID: "rows", Title: "Rows", View: view.Table{Columns: []view.Column{{Name: "name"}, {Name: "note"}}, Rows: cells}},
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
	c, _ := reg.Capability("demo.list")
	v, err := c.Run(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	sized, _ := New(reg, config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: width, Height: height})
	shown, _ := sized.(Model).Update(resultMsg{cap: c, view: v})
	return shown.(Model)
}
