package cli

import (
	"math"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// usageBarWidth is the cells a usage cell's bar takes. Ten, at an eighth of a
// cell each, draws a step of 1.25%, finer than any grade it sits beside, and is
// short enough that a table of two usage columns keeps its grid on a terminal
// of eighty.
const usageBarWidth = 10

// usageBars is t's rows, one cell per column, with every view.KindUsage cell
// that holds a number drawn as its bar and the number, and false when no cell
// does.
//
// The numbers of a column are padded to the widest of them, so that in a
// column set flush right every bar starts at the same place and they compare
// by length, which is what a bar is for: "7%" and "100%" would otherwise put
// their bars two cells apart. A cell that holds no number, "-" for a pod with
// no limit, keeps its text and draws no bar — theme.UsagePercent is the one
// reading, so a cell that is not graded is not drawn either.
func usageBars(t view.Table, g glyphs) ([][]string, bool) {
	// Asked of every table a screen draws, and a dashboard draws a tile more
	// than once a frame: one with no usage column is not copied to find out.
	if !slices.ContainsFunc(t.Columns, func(c view.Column) bool { return c.Kind == view.KindUsage }) {
		return nil, false
	}
	rows := make([][]string, len(t.Rows))
	for i, row := range t.Rows {
		rows[i] = make([]string, len(t.Columns))
		copy(rows[i], row)
	}
	drew := false
	for col, c := range t.Columns {
		if c.Kind != view.KindUsage {
			continue
		}
		widest := 0
		for _, row := range rows {
			if _, ok := theme.UsagePercent(row[col]); ok {
				widest = max(widest, lipgloss.Width(strings.TrimSpace(row[col])))
			}
		}
		for _, row := range rows {
			if cell, ok := barred(row[col], widest, g); ok {
				row[col] = cell
				drew = true
			}
		}
	}
	return rows, drew
}

// barred is a usage cell that holds a number drawn as its bar and the number,
// the number padded to widest cells, and false for one that holds none.
func barred(cell string, widest int, g glyphs) (string, bool) {
	pct, ok := theme.UsagePercent(cell)
	if !ok {
		return "", false
	}
	number := strings.TrimSpace(cell)
	return usageBar(pct, g) + " " + strings.Repeat(" ", max(widest-lipgloss.Width(number), 0)) + number, true
}

// usageBar is pct of usageBarWidth cells, full to the nearest eighth of a cell
// (to the nearest cell in ASCII), and the rest of them empty. Past 100 is a
// full bar and under 0 an empty one: the number beside it says by how much.
func usageBar(pct float64, g glyphs) string {
	steps := len(g.eighths) + 1
	n := int(math.Round(min(max(pct, 0), 100) / 100 * usageBarWidth * float64(steps)))
	full, part := n/steps, n%steps
	var b strings.Builder
	b.WriteString(strings.Repeat(g.full, full))
	if part > 0 {
		b.WriteString(g.eighths[part-1])
		full++
	}
	b.WriteString(strings.Repeat(g.empty, usageBarWidth-full))
	return b.String()
}
