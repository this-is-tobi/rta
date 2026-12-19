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

// fittingBars is t's rows with a bar beside every usage number, when there are
// any and the table drawn with them still fits the screen whole, and false for
// every other table, which is drawn as it always was.
//
// On a screen only. What a pipe receives is what a script parses, and a bar is
// not a number; csv, markdown and the machine formats never reach a grid. And
// only whole: a bar is the first thing a narrow terminal gives up, before a
// column (fitColumns) and before the grid (fitsAsGrid), because the number it
// stands beside says the same thing and the column it would have cost says
// something else.
func fittingBars(t view.Table, st styles, sorted SortMark) ([][]string, bool) {
	if !st.screen || st.width <= 0 {
		return nil, false
	}
	barred, ok := usageBars(t, st.glyphs)
	if !ok {
		return nil, false
	}
	headers := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		headers[i] = heading(c, sorted, st.glyphs)
	}
	laid := t
	laid.Rows = barred
	// One border cell per column plus one to close the table.
	if sum(naturalWidths(laid, headers)) > st.width-(len(t.Columns)+1) {
		return nil, false
	}
	return barred, true
}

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
			pct, ok := theme.UsagePercent(row[col])
			if !ok {
				continue
			}
			number := strings.TrimSpace(row[col])
			row[col] = usageBar(pct, g) + " " + strings.Repeat(" ", widest-lipgloss.Width(number)) + number
			drew = true
		}
	}
	return rows, drew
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
