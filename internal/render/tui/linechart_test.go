package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The labels of a chart are drawn under its plot in the pane as they are on
// the command line, inside the pane's width and in the lines the legend leaves
// it: the pane still ends on the legend, and the last label ends where the plot
// does and not past it.
func TestAResultPageDrawsALabelledLineChartsAxisInsideItsPane(t *testing.T) {
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	week := view.Chart{Kind: view.ChartLine, Unit: "$",
		Labels: []string{"Dec 15", "Dec 16", "Dec 17", "Dec 18", "Dec 19", "Dec 20", "Dec 21"},
		Series: []view.Series{
			{Name: "claude", Points: []float64{4.12, 6.80, 3.05, 9.47, 7.20, 5.50, 8.10}},
			{Name: "codex", Points: []float64{1.10, 0.85, 2.40, 1.95, 3.10, 0, 2.25}},
		}}
	for _, size := range []struct{ w, h int }{{100, 30}, {80, 24}, {160, 48}} {
		sized, _ := New(testRegistry(t), config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		shown, _ := sized.(Model).Update(resultMsg{
			cap:  plugin.Capability{ID: "demo.spend", Summary: "spend a week", Safety: plugin.Read},
			view: week,
		})
		lines := paneLines(shown.(Model))
		frame := strings.Join(lines, "\n")
		if !strings.Contains(lines[len(lines)-1], "codex") {
			t.Errorf("%dx%d: the pane does not end on the legend:\n%s", size.w, size.h, frame)
		}
		last, reach := -1, 0
		for i, line := range lines {
			if strings.ContainsAny(line, "┤┼") {
				last = i
				reach = max(reach, lipgloss.Width(strings.TrimRight(strings.TrimSuffix(strings.TrimRight(line, " "), "│"), " ")))
			}
		}
		axis := strings.TrimRight(strings.TrimSuffix(strings.TrimRight(lines[last+1], " "), "│"), " ")
		for _, label := range week.Labels[:1] {
			if !strings.Contains(axis, label) {
				t.Errorf("%dx%d: no %q under the plot:\n%s", size.w, size.h, label, frame)
			}
		}
		if !strings.HasSuffix(axis, "Dec 21") || lipgloss.Width(axis) != reach {
			t.Errorf("%dx%d: the axis is %d cells wide and ends %q, and the plot is %d wide:\n%s",
				size.w, size.h, lipgloss.Width(axis), axis[max(len(axis)-6, 0):], reach, frame)
		}
	}
}

// A line chart on the result page was drawn at 64 columns and nine lines
// whatever the pane was, and a 100x30 window showed it in the top left third
// of the pane over twenty empty lines. It is drawn to the pane now, its
// legend ending on the pane's last line.
func TestAResultPageDrawsALineChartToItsPane(t *testing.T) {
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	spend := view.Chart{Kind: view.ChartLine, Unit: "$", Series: []view.Series{
		{Name: "claude", Points: []float64{4.12, 6.80, 3.05, 9.47, 7.20}},
		{Name: "codex", Points: []float64{1.10, 0.85, 2.40, 1.95, 3.10}},
	}}
	for _, size := range []struct{ w, h int }{{100, 30}, {80, 24}, {160, 48}} {
		sized, _ := New(testRegistry(t), config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		shown, _ := sized.(Model).Update(resultMsg{
			cap:  plugin.Capability{ID: "demo.spend", Summary: "spend a day", Safety: plugin.Read},
			view: spend,
		})
		lines := paneLines(shown.(Model))
		if !strings.Contains(lines[len(lines)-1], "codex") {
			t.Errorf("%dx%d: the pane does not end on the legend:\n%s", size.w, size.h, strings.Join(lines, "\n"))
		}
		reach := 0
		for _, line := range lines {
			if strings.ContainsAny(line, "┤┼") {
				drawn := strings.TrimRight(strings.TrimSuffix(strings.TrimRight(line, " "), "│"), " ")
				reach = max(reach, lipgloss.Width(drawn))
			}
		}
		if reach < size.w-3 {
			t.Errorf("%dx%d: the chart reaches column %d of %d:\n%s", size.w, size.h, reach, size.w, strings.Join(lines, "\n"))
		}
	}
}
