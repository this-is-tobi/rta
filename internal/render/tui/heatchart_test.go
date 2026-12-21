package tui

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// calls is a week of model calls by weekday and hour, with invented figures.
func calls() view.Chart {
	c := view.Chart{Kind: view.ChartHeat, Unit: "calls"}
	for h := range 24 {
		c.Labels = append(c.Labels, strconv.Itoa(h))
	}
	for d, name := range []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"} {
		points := make([]float64, 24)
		for h := 9; h <= 18 && d < 5; h++ {
			points[h] = float64(4 + (d*7+h*3)%17)
		}
		c.Series = append(c.Series, view.Series{Name: name, Points: points})
	}
	c.Series[1].Points[14] = 48
	return c
}

// A heat chart on the result page is drawn by the command line's renderer, so
// it is the grid the command line draws, whole in the pane at the sizes a
// terminal is: every row, the names of the columns over them, and the legend
// as the last line of the chart, with nothing cut at the pane's edge. It is not
// stretched to the pane, since a row of a grid is a row whatever the room.
func TestAResultPageDrawsAHeatChartInsideItsPane(t *testing.T) {
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	for _, size := range []struct{ w, h int }{{80, 24}, {100, 30}, {160, 48}} {
		sized, _ := New(testRegistry(t), config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		shown, _ := sized.(Model).Update(resultMsg{
			cap:  plugin.Capability{ID: "demo.when", Summary: "when the calls were", Safety: plugin.Read},
			view: calls(),
		})
		lines := paneLines(shown.(Model))
		frame := strings.Join(lines, "\n")
		drawn := slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return strings.Trim(l, "│ ") == "" })
		if last := drawn[len(drawn)-1]; !strings.Contains(last, "peak 48 calls (Tue 14)") {
			t.Errorf("%dx%d: the pane does not end on the legend:\n%s", size.w, size.h, frame)
		}
		for _, day := range []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"} {
			if !slices.ContainsFunc(lines, func(l string) bool {
				return strings.Contains(l, " "+day+" ") && strings.ContainsAny(l, "·░▒▓█")
			}) {
				t.Errorf("%dx%d: no row for %s:\n%s", size.w, size.h, day, frame)
			}
		}
		head := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, " Mon ") }) - 1
		if head < 0 || !strings.Contains(lines[head], "22") || !strings.HasPrefix(strings.TrimLeft(strings.Trim(lines[head], "│ "), " "), "0") {
			t.Errorf("%dx%d: the columns are not named over the grid:\n%s", size.w, size.h, frame)
		}
		for _, line := range lines {
			if w := lipgloss.Width(line); w > size.w {
				t.Errorf("%dx%d: a line is %d wide:\n%s", size.w, size.h, w, frame)
				break
			}
		}
		if len(lines) > size.h {
			t.Errorf("%dx%d: the pane is %d lines:\n%s", size.w, size.h, len(lines), frame)
		}
		if meta := lines[0]; !strings.Contains(meta, "7 rows") || strings.Contains(meta, "series") {
			t.Errorf("%dx%d: the meta line counts series for a grid of rows: %q", size.w, size.h, meta)
		}
	}
}
