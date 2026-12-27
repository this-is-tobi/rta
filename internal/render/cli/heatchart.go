package cli

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// heatGutter is the cells between a row's name and its first cell.
const heatGutter = 1

// prettyHeat draws a grid of cells, one row a series and one column a
// position, each cell shaded by how large it is: when the work happens by
// weekday and hour, or any other count that lies on two axes, where a line a
// series would draw seven lines on top of one another and a table would give a
// reader 168 figures to compare in their head.
//
// A cell is a shade, the glyph saying which of four levels it is, because the
// glyph is what survives a pipe, NO_COLOR and a terminal of two colours; the
// colour is the one hue a chart's first series is drawn in, so a grid has
// nothing in it that a reader must learn to read twice. Nothing is a dot and
// not the lightest shade, since a shade for nothing says something was there,
// and a cell above zero is never the dot however small, since one call among
// thousands is exactly what a grid like this is looked at to find.
//
// The names of the columns go on a line over the grid, each over its column
// (heatLabels), and a line under it says how to read the shades, where the peak
// is and which cell is the one the chart points at (view.Mark), whose sign
// stands in the grid. Rows do not stretch to a pane's height: the grid is its size, and
// the legend is the last line of it.
func prettyHeat(w io.Writer, c view.Chart, st styles) error {
	columns := 0
	for _, s := range c.Series {
		columns = max(columns, len(s.Points))
	}
	if columns == 0 {
		_, err := fmt.Fprintln(w, st.muted.Render("(no data)"))
		return err
	}
	names := make([]string, len(c.Series))
	nameWidth := 0
	for i, s := range c.Series {
		names[i] = axisLabel(s.Name)
		nameWidth = max(nameWidth, measure.Width(names[i]))
	}
	offset := nameWidth
	if nameWidth > 0 {
		offset += heatGutter
	}
	// Two cells wide, which makes a cell about as tall as it is wide, where the
	// grid fits that, and one where it does not: a grid squeezed any further is
	// a grid of columns that cannot be told apart, which is no grid.
	cell := 2
	if st.width > 0 {
		switch {
		case offset+2*columns <= st.width:
		case offset+columns <= st.width:
			cell = 1
		default:
			_, err := fmt.Fprintln(w, st.muted.Render("(too narrow for this chart)"))
			return err
		}
	}

	peak := heatPeakOf(c)
	top := peak.value
	if c.Max > 0 && !math.IsInf(c.Max, 0) {
		top = c.Max
	}
	var lines []string
	if head := heatLabels(c.Labels, columns, offset, cell, st); head != "" {
		lines = append(lines, head)
	}
	marked := heatMarkOf(c)
	for i, s := range c.Series {
		at := -1
		if marked != nil && marked.Series == i {
			at = marked.Point
		}
		lines = append(lines, heatRow(names[i], nameWidth, s, columns, cell, at, top, st))
	}
	lines = append(lines, heatLegend(c, peak, marked, offset, st))
	_, err := fmt.Fprintln(w, strings.Join(lines, "\n"))
	return err
}

// heatCell is cell col of a row, and false where the row has none or it is not
// a number: a row shorter than the longest leaves the rest blank, and so does
// a point that cannot be shaded.
func heatCell(s view.Series, col int) (float64, bool) {
	if col >= len(s.Points) {
		return 0, false
	}
	v := s.Points[col]
	return v, !math.IsNaN(v) && !math.IsInf(v, 0)
}

// heatLevel is the shade of a cell of size v on a scale that ends at top: 0
// for a cell with nothing in it, and for one above zero a level from 1 to
// heatLevels, linear over what is above zero, so that the first level is the
// lowest quarter of the scale and not a fifth step that nothing can be. A cell
// past the top is the last level, as a bar past a declared scale is clamped.
func heatLevel(v, top float64) int {
	if !(v > 0) {
		return 0
	}
	return min(max(int(math.Ceil(v/top*heatLevels)), 1), heatLevels)
}

// heatLevels is how many shades a cell above zero has.
const heatLevels = 4

// heatPeak is the largest cell of a grid and where it is, the first of them
// in reading order where two are as large.
type heatPeak struct {
	value    float64
	row, col int
}

// heatPeakOf is the largest cell above zero, and none (a value of 0) for a
// grid with nothing in it.
func heatPeakOf(c view.Chart) heatPeak {
	var peak heatPeak
	for r, s := range c.Series {
		for col := range s.Points {
			if v, ok := heatCell(s, col); ok && v > peak.value {
				peak = heatPeak{v, r, col}
			}
		}
	}
	return peak
}

// heatMarkOf is the cell the chart points at, and nil where it points at none or
// at one there is nothing in to draw: a sign on a blank would be a cell the row
// does not have.
func heatMarkOf(c view.Chart) *view.Mark {
	m := c.Mark
	if m == nil || m.Series < 0 || m.Series >= len(c.Series) || m.Point < 0 {
		return nil
	}
	if _, ok := heatCell(c.Series[m.Series], m.Point); !ok {
		return nil
	}
	return m
}

// heatRow is one row of the grid: its name, left-aligned in the width of the
// widest, a gutter, and a cell for each position, each repeated to the cell's
// width. A row's blank cells at its end are not written, so a short row ends
// where its cells do. The cell at marked, -1 for a row with none, ends in the
// mark's sign and keeps what is left of its shade, which in a cell one wide is
// nothing.
func heatRow(name string, nameWidth int, s view.Series, columns, cell, marked int, top float64, st styles) string {
	levels := make([]int, columns)
	for col := range levels {
		levels[col] = -1
		if v, ok := heatCell(s, col); ok {
			levels[col] = heatLevel(v, top)
		}
	}
	for len(levels) > 0 && levels[len(levels)-1] < 0 {
		levels = levels[:len(levels)-1]
	}
	if len(levels) == 0 {
		return st.muted.Render(name)
	}
	var row strings.Builder
	if nameWidth > 0 {
		row.WriteString(st.muted.Render(pad(name, nameWidth)) + strings.Repeat(" ", heatGutter))
	}
	for start := 0; start < len(levels); {
		if start == marked {
			row.WriteString(st.shade(levels[start], cell-1) + st.mark().Render(st.glyphs.mark))
			start++
			continue
		}
		end := start
		for end < len(levels) && end != marked && levels[end] == levels[start] {
			end++
		}
		row.WriteString(st.shade(levels[start], (end-start)*cell))
		start = end
	}
	return row.String()
}

// mark is what the sign on a heat chart's marked cell is drawn in: the accent, so
// that it is not one more cell of the grid's own hue.
func (st styles) mark() lipgloss.Style {
	if !st.color {
		return theme.Plain
	}
	return theme.AccentTxt.Bold(true)
}

// shade is n cells of the level a heat chart's cell is at: blank where there is
// no cell, a muted dot for nothing, and the level's glyph in the hue a chart's
// first series has above that.
func (st styles) shade(level, n int) string {
	switch {
	case n <= 0:
		return ""
	case level < 0:
		return strings.Repeat(" ", n)
	case level == 0:
		return st.muted.Render(strings.Repeat(st.glyphs.zero, n))
	}
	return st.series(0).Render(strings.Repeat(st.glyphs.shades[level-1], n))
}

// heatLabels is the line of names over a heat chart's columns, each starting
// over its column the way a contribution graph writes its months, and nothing
// where no column is named or none fits.
//
// The labels written are those at a regular stride from the first column, the
// smallest at which all of them fit: every column if the names fit side by
// side, else every second, every third and so on. Each is whole and never cut,
// inside the grid, and at least axisGap cells from the one before it; a column
// whose label is blank is skipped and nothing is written in its place.
//
// This is not the choice a line chart's axis makes (labelRow), which keeps the
// last label and spaces the rest between it and the first. The points of a line
// are a series whose last one is the most recent, the one a reader looks for,
// and a stride broken once to name it is a fair price. The columns of a grid
// are categories, hours or weekdays or services, with none of them the one to
// find: what is not named is told by counting from the label before it, which
// only works when every gap is the same, and a forced last label made one of
// them short (0 2 4 ... 10 13 ... 23 for twenty-four hours, which reads as an
// hour that went missing). So the last column is named when the stride lands on
// it, and is not otherwise.
func heatLabels(labels []string, columns, offset, cell int, st styles) string {
	end := offset + columns*cell
	for stride := 1; stride <= columns; stride++ {
		var placed []axisSpan
		fits := true
		for i := 0; i < columns && fits; i += stride {
			name := pointLabel(labels, i)
			if name == "" {
				continue
			}
			start := offset + i*cell
			s := axisSpan{start, start + measure.Width(name), name}
			fits = s.to <= end && (len(placed) == 0 || s.from-placed[len(placed)-1].to >= axisGap)
			placed = append(placed, s)
		}
		if fits && len(placed) > 0 {
			return axisRow(placed, st)
		}
	}
	return ""
}

// heatLegend is the line under the grid, muted: how to read the shades, from
// the dot for nothing to the darkest, and the peak, which is the largest cell
// with the row and the column it is in, written in the unit and the names the
// chart gave and not in words of the renderer's. A grid with nothing above zero
// has no peak to say. The marked cell is named the same way, after its sign and
// the word the chart has for it: "now (Tue 15)".
//
// It sits under the grid, and gives way to the width before the grid does: the
// peak, which is a figure, over the key, which is a convention, and the mark
// over both, since a sign in the grid that nothing explains is a riddle.
func heatLegend(c view.Chart, peak heatPeak, marked *view.Mark, offset int, st styles) string {
	hue := st.series(0)
	shades := make([]string, len(st.glyphs.shades))
	for i, glyph := range st.glyphs.shades {
		shades[i] = hue.Render(glyph)
	}
	join := st.muted.Render(st.glyphs.join)
	parts := []string{st.muted.Render("less "+st.glyphs.zero) + " " + strings.Join(shades, " ") + st.muted.Render(" more")}
	if peak.value > 0 {
		// A count is written whole, and a figure that is not one with the
		// decimals the line chart's are written with.
		shown := strconv.FormatFloat(peak.value, 'f', 0, 64)
		if peak.value != math.Trunc(peak.value) {
			shown = figure(peak.value, chartPrecision(peak.value))
		}
		parts = append(parts, st.muted.Render("peak "+withUnit(shown, c.Unit)+" ("+heatCellName(c, peak.row, peak.col)+")"))
	}
	if marked != nil {
		parts = append(parts, st.mark().Render(st.glyphs.mark)+
			st.muted.Render(" "+strings.TrimSpace(axisLabel(marked.Label)+" ("+heatCellName(c, marked.Series, marked.Point)+")")))
	}
	shorter := make([]string, len(parts))
	for i := range parts {
		shorter[i] = strings.Join(parts[i:], join)
	}
	return heatFitted(offset, st, shorter...)
}

// heatCellName is a cell by the names the chart gives its row and its column,
// "Tue 15", and by the column's number where it has none.
func heatCellName(c view.Chart, row, col int) string {
	column := pointLabel(c.Labels, col)
	if column == "" {
		column = "column " + strconv.Itoa(col+1)
	}
	return strings.TrimSpace(axisLabel(c.Series[row].Name) + " " + column)
}

// heatFitted is the first of the parts that fits the width, indented under the
// grid as far as the width leaves room for, and the last of them cut to it
// where none does.
func heatFitted(offset int, st styles, parts ...string) string {
	pick := parts[0]
	if st.width > 0 {
		pick = measure.Truncate(parts[len(parts)-1], st.width, st.glyphs.ellipsis)
		for _, p := range parts {
			if measure.Width(p) <= st.width {
				pick = p
				break
			}
		}
		offset = max(min(offset, st.width-measure.Width(pick)), 0)
	}
	return strings.Repeat(" ", offset) + pick
}
