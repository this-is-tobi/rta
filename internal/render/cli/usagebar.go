package cli

import (
	"math"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/grading"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/pkg/view"
)

// usageBarWidth is the cells the bar of a usage cell takes, and of a line of a
// tile. Ten, at half a cell each, draws a step of 5%, as fine as the grades it
// sits beside are apart, and is short enough that a table of two usage columns
// keeps its grid on a terminal of eighty.
const usageBarWidth = 10

// usageBars is t's rows, one cell per column, with every view.KindUsage cell
// that holds a number drawn as its bar and the number, and false when no cell
// does.
//
// The numbers of a column are padded to the widest of them, so that in a
// column set flush right every bar starts at the same place and they compare
// by length, which is what a bar is for: "7%" and "100%" would otherwise put
// their bars two cells apart. A cell that holds no number, "-" for a pod with
// no limit, keeps its text and draws no bar — grading.Percent is the one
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
			if _, ok := grading.Percent(row[col]); ok {
				widest = max(widest, measure.Width(strings.TrimSpace(row[col])))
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
	pct, ok := grading.Percent(cell)
	if !ok {
		return "", false
	}
	number := strings.TrimSpace(cell)
	return usageBar(pct, g) + " " + strings.Repeat(" ", max(widest-measure.Width(number), 0)) + number, true
}

// usageBar is a usage cell's bar, all of it in the colour of the cell.
func usageBar(pct float64, g glyphs) string {
	full, rest := barOf(pct, usageBarWidth, g)
	return full + rest
}

// barOf is pct of width cells, the part that is full and the rest: to the nearest half of a
// cell, and to the nearest cell in ASCII. Past 100 is a full bar and under 0 an empty one: the
// number beside it says by how much. What is short of the whole is never drawn as all of it,
// and what is more than nothing never as nothing: those two are read off a bar, and the
// number for the rest.
func barOf(pct float64, width int, g glyphs) (full, rest string) {
	steps := 1
	if g.half != "" {
		steps = 2
	}
	most := width * steps
	n := int(math.Round(min(max(pct, 0), 100) / 100 * float64(most)))
	if pct > 0 && pct < 100 {
		n = min(max(n, 1), most-1)
	}
	full = strings.Repeat(g.full, n/steps)
	if n%steps > 0 {
		full += g.half
	}
	return full, strings.Repeat(g.empty, width-measure.Width(full))
}
