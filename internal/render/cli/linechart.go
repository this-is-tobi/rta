package cli

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/guptarohit/asciigraph"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/pkg/view"
)

// chartMinHeight is the fewest rows of scale a line chart is drawn with however
// little room its host leaves it: three lines, a top, a middle and a bottom,
// still say which way a series went.
const chartMinHeight = 2

// prettyLines draws line series with asciigraph, each in a line and a colour of
// its own, over a legend that says what each series came to.
//
// A chart is a picture of how series moved, and a picture alone cannot be
// read for a figure: every series was drawn in the same line and the same
// colour, under a caption that listed the names and said nothing of which line
// was whose, and nothing on it said where a series ended or what it reached.
// The legend draws each name beside its line's key and says its range and its
// last point, which are the figures a markdown report of the same chart writes
// (markdownChart).
//
// The axis along the bottom is the chart's own Labels, and nothing else. A
// series is points and no position for them, so an axis made up here could
// only count the points, which says nothing a reader can use and looks like
// time. A chart that names its points gets the names under the plot, each under
// the column its point is drawn in (xAxis), so the curve can be placed in time;
// one that does not has no axis, as it never had.
func prettyLines(w io.Writer, c view.Chart, st styles) error {
	var series []view.Series
	for _, s := range c.Series {
		if _, _, ok := extent(s.Points); ok {
			series = append(series, s)
		}
	}
	if len(series) == 0 {
		_, err := fmt.Fprintln(w, st.muted.Render("(no data)"))
		return err
	}
	low, high := math.Inf(1), math.Inf(-1)
	longest := 0
	for _, s := range series {
		lo, hi, _ := extent(s.Points)
		low, high = min(low, lo), max(high, hi)
		longest = max(longest, len(s.Points))
	}
	// A declared scale is a promise the chart is comparable to the next one
	// drawn of the same metric. The line path used to ignore it and autoscale,
	// so a run where every value sat between 40% and 42% drew the same
	// full-height sawtooth as one that swung from 0 to 100.
	if c.Max > 0 {
		low, high = min(low, 0), max(high, c.Max)
	}
	scale := plotScale{low, high}
	data := make([][]float64, len(series))
	for i, s := range series {
		data[i] = make([]float64, len(s.Points))
		for j, p := range s.Points {
			data[i][j] = scale.at(p)
		}
	}
	precision := scalePrecision(low, high, max(st.height, chartHeight))
	legend := chartLegend(series, c.Unit, precision, st)

	axisUnit := c.Unit
	if wordUnit(axisUnit) {
		axisUnit = ""
	}
	sets := make([]asciigraph.CharSet, len(data))
	for i := range sets {
		sets[i] = st.glyphs.plotOf(i)
	}
	// The scale is bound to every point and not only to the ones drawn.
	// Resampled to fewer columns than it has points, a series loses the peaks
	// that fall between two columns, and asciigraph scales to what is left: a
	// series that reached 258 was drawn on an axis that stopped at 251, which a
	// reader takes as the top.
	draw := func(points, height int) []string {
		return strings.Split(asciigraph.PlotMany(data,
			asciigraph.Height(height),
			asciigraph.Width(points),
			asciigraph.LowerBound(0),
			asciigraph.UpperBound(scale.at(high)),
			asciigraph.YAxisValueFormatter(func(at float64) string { return withUnit(figure(scale.value(at), precision), axisUnit) }),
			asciigraph.SeriesChars(sets...),
		), "\n")
	}

	height := chartHeight
	if st.height > 0 {
		height = max(st.height-len(legend)-warningLines(c.Warnings, st)-1, chartMinHeight)
	}
	// The axis is as wide as its widest figure, which the scale decides and
	// the number of columns does not, so one drawing two points wide measures
	// it. A series resampled to n points is drawn in n-1 columns, the last
	// point closing the segment the one before it opens.
	axis := axisWidth(draw(2, height)[0])
	columns := chartWidth - 1
	switch {
	case st.width > 0 && st.fill:
		columns = st.width - axis
	case st.width > 0:
		columns = min(st.width, chartMaxWidth) - axis
	}
	drawn := max(columns+1, barMinWidth)
	// The line of labels is one of the lines a pane gives the chart, so it is
	// taken from the scale and not from under the legend, which is the last
	// line of the pane.
	ticks := xAxis(c.Labels, longest, drawn, axis, st)
	if ticks != "" && st.height > 0 {
		height = max(height-1, chartMinHeight)
	}
	lines := draw(drawn, height)

	owner := st.glyphs.seriesRunes()
	for i, line := range lines {
		head, body := splitAxis(line)
		if st.glyphs.axis != nil {
			head = st.glyphs.axis.Replace(head)
		}
		if st.color {
			body = paintSeries(body, owner, st)
		}
		lines[i] = head + body
	}
	indent := strings.Repeat(" ", legendIndent(legend, axis, st))
	for i := range legend {
		legend[i] = indent + legend[i]
	}
	if ticks != "" {
		lines = append(lines, ticks)
	}
	_, err := fmt.Fprintln(w, strings.Join(append(lines, legend...), "\n"))
	return err
}

// pointLabel is the label of point i, and nothing where the chart did not name
// it.
func pointLabel(labels []string, i int) string {
	if i < 0 || i >= len(labels) {
		return ""
	}
	return axisLabel(labels[i])
}

// axisLabel is a label on one line, which is what a cell of the axis or of a
// report's table is: a line break in it would draw a row of its own.
func axisLabel(label string) string { return strings.Join(strings.Fields(label), " ") }

// axisGap is the cells kept clear between two labels on the axis: with one, two
// dates read as a single one.
const axisGap = 2

// axisSpan is a label and the cells it takes, from the first to the one before
// to.
type axisSpan struct {
	from, to int
	text     string
}

// xAxis is the line of labels under a line chart's plot, each under the column
// its point is drawn in, or nothing where there is no label to write or none
// that fits. labels name the points in order; points is how many the longest
// series has, drawn is how many asciigraph is asked to draw, and axis is the
// cells of a plot line up to and including its axis.
//
// asciigraph resamples every series to as many points as it is asked to draw,
// the first and the last staying where they were: point k of the drawing reads
// the series at k*(n-1)/(drawn-1) (interpolateArray). The first is drawn at the
// axis and each next one a column to the right, so point i of n is drawn
// i*(drawn-1)/(n-1) columns right of the axis, in the nearest column where that
// is not a whole number, and the last is in the plot's last column. That holds
// for a series with fewer points than columns, which is stretched, as for one
// with more, which loses the points between two columns.
//
// The first label starts in the column of its point and the last ends in the
// column of its, which keeps both inside the plot, and the labels between are
// centred on theirs. A label that would not fit is left out whole and never
// cut, and so is one that would come within axisGap of its neighbour. Where
// all cannot be written the last is the one kept, because it is the most
// recent, then the first, then as many between as fit, evenly spaced among the
// labels there are, so that what is left reads as a scale and not as the dates
// nearest one end.
func xAxis(labels []string, points, drawn, axis int, st styles) string {
	var named []int
	for i := range min(len(labels), points) {
		if pointLabel(labels, i) != "" {
			named = append(named, i)
		}
	}
	if len(named) == 0 {
		return ""
	}
	from := axis - 1
	to := from + drawn
	span := func(i int) axisSpan {
		name := pointLabel(labels, i)
		width := lipgloss.Width(name)
		column := from
		if points > 1 {
			column += int(math.Round(float64(i*(drawn-1)) / float64(points-1)))
		}
		start := column - width/2
		switch i {
		case 0:
			start = column
		case points - 1:
			start = column - width + 1
		}
		return axisSpan{start, start + width, name}
	}

	var placed []axisSpan
	fits := func(add ...axisSpan) bool {
		all := append(slices.Clone(placed), add...)
		inorder.By(all, func(a, b axisSpan) int { return cmp.Compare(a.from, b.from) })
		for k, s := range all {
			if s.from < from || s.to > to || k > 0 && s.from-all[k-1].to < axisGap {
				return false
			}
		}
		return true
	}
	ranks := []int{len(named) - 1}
	if len(named) > 1 {
		ranks = append(ranks, 0)
	}
	for _, rank := range ranks {
		if s := span(named[rank]); fits(s) {
			placed = append(placed, s)
		}
	}
	// A label takes a cell at least, and the gap beside it, which bounds how
	// many can be between however many labels a chart has.
	for k := min(len(named)-2, (to-from)/(1+axisGap)); k >= 1; k-- {
		// Labels are on whole points, so a stride under two rounds to steps of
		// one and of two, which draws two names side by side and a wide gap
		// after them. Every label, or a point between any two.
		if k < len(named)-2 && 2*(k+1) > len(named)-1 {
			continue
		}
		var between []axisSpan
		for j := 1; j <= k; j++ {
			between = append(between, span(named[int(math.Round(float64(j*(len(named)-1))/float64(k+1)))]))
		}
		if fits(between...) {
			placed = append(placed, between...)
			break
		}
	}
	return axisRow(placed, st)
}

// axisRow is a line of labels, each written where its span says, in the muted
// style, and nothing where there is none. A line chart's axis and a heat chart's
// columns choose which labels to write in their own ways, and write them alike.
func axisRow(placed []axisSpan, st styles) string {
	if len(placed) == 0 {
		return ""
	}
	inorder.By(placed, func(a, b axisSpan) int { return cmp.Compare(a.from, b.from) })
	var row strings.Builder
	end := 0
	for _, s := range placed {
		row.WriteString(strings.Repeat(" ", s.from-end) + st.muted.Render(s.text))
		end = s.to
	}
	return row.String()
}

// paintSeries colours each run of a line of plot in the colour of the series
// whose glyphs it is drawn with, and leaves the rest of the line as it is.
func paintSeries(body string, owner map[rune]int, st styles) string {
	var b strings.Builder
	start, current := 0, -1
	flush := func(end int) {
		if part := body[start:end]; current >= 0 {
			b.WriteString(st.series(current).Render(part))
		} else {
			b.WriteString(part)
		}
		start = end
	}
	for at, r := range body {
		set, ok := owner[r]
		if !ok {
			set = -1
		}
		if set != current {
			flush(at)
			current = set
		}
	}
	flush(len(body))
	return b.String()
}

// plotScale places a figure between the lowest and the highest of a chart, 0 to
// 1, which is what is handed to asciigraph and turned back for its axis.
//
// The library works on the figures as they are and converts them to integers on
// the way, so a line that stays at 18446744073709551615 indexed outside its own
// plot and took the program with it. On a scale of 0 to 1 no figure is out of
// its reach, and the top and the bottom of the axis are the chart's own, where
// it rounded both to the nearest line.
type plotScale struct{ low, high float64 }

// half is half the distance between the two ends, which a float holds where
// it cannot always hold the whole.
func (s plotScale) half() float64 { return s.high/2 - s.low/2 }

// at is where v is on the scale, and NaN, which is drawn as a gap, for what is
// not a number.
func (s plotScale) at(v float64) float64 {
	switch {
	case math.IsNaN(v) || math.IsInf(v, 0):
		return math.NaN()
	case s.half() == 0:
		return 0
	}
	return (v/2 - s.low/2) / s.half()
}

// value is the figure at a place on the scale.
func (s plotScale) value(at float64) float64 { return 2 * (s.low/2 + at*s.half()) }

// extent is the lowest and the highest of the points that are numbers, and
// false when none is.
func extent(points []float64) (low, high float64, ok bool) {
	low, high = math.Inf(1), math.Inf(-1)
	for _, p := range points {
		if math.IsNaN(p) || math.IsInf(p, 0) {
			continue
		}
		low, high, ok = min(low, p), max(high, p), true
	}
	return low, high, ok
}

// last is the last of the points that is a number.
func last(points []float64) float64 {
	for i := len(points) - 1; i >= 0; i-- {
		if p := points[i]; !math.IsNaN(p) && !math.IsInf(p, 0) {
			return p
		}
	}
	return math.NaN()
}

// chartPrecision is how many decimals a chart's figures are written with, from
// the largest of them: none from a hundred up, where a decimal is noise beside
// three digits, two down to one, and below that as many as it takes to reach
// the first digit that is not a zero and one after it. One precision for the
// whole chart, so its figures line up and two of them that differ say so.
func chartPrecision(top float64) int {
	switch {
	case top >= 100:
		return 0
	case top >= 1 || top == 0:
		return 2
	}
	return 2 + int(math.Floor(-math.Log10(top)))
}

// scalePrecision is chartPrecision for a scale from low to high drawn over rows
// lines, with the decimals it takes for two lines one under the other to say two
// figures. The largest figure alone does not decide that: a latency that moved
// between 0.11 and 0.13 ms was drawn beside a scale reading 0.13 four times.
//
// Two more at the most, since a series that hardly moved is as flat as it looks
// and its last digits are its arithmetic's.
func scalePrecision(low, high float64, rows int) int {
	precision := chartPrecision(max(math.Abs(low), math.Abs(high)))
	step := (high/2 - low/2) / (float64(rows) / 2)
	if step <= 0 {
		return precision
	}
	return min(max(precision, int(math.Ceil(-math.Log10(step)))), precision+2)
}

// maxDecimals is the most decimals a figure is written with before it is written
// by its size.
const maxDecimals = 12

// figure writes v with precision decimals, and a value that rounds to zero
// without its sign: "-0.00" is a figure nobody wrote. Past the digits a float
// holds, on either side of the point, it is written by its size, 1.84e+19, since
// the rest of them are made up and three hundred of them leave no room for a
// plot.
func figure(v float64, precision int) string {
	if math.Abs(v) >= 1e15 || precision > maxDecimals {
		return strconv.FormatFloat(v, 'g', 3, 64)
	}
	s := strconv.FormatFloat(v, 'f', precision, 64)
	if rest, negative := strings.CutPrefix(s, "-"); negative && strings.Trim(rest, "0.") == "" {
		return rest
	}
	return s
}

// withUnit writes a figure with its unit where a reader looks for it: a
// currency before it ("$7.20", "-$3.00"), a symbol straight after it ("42%"),
// and a unit that is a word after a space ("7.20 ms"), the way they are
// written in prose. A unit glued on after the figure read "9.5$".
func withUnit(figure, unit string) string {
	switch {
	case unit == "":
		return figure
	case currency(unit):
		if rest, negative := strings.CutPrefix(figure, "-"); negative {
			return "-" + unit + rest
		}
		return unit + figure
	case wordUnit(unit):
		return figure + " " + unit
	}
	return figure + unit
}

func currency(unit string) bool {
	r, size := utf8.DecodeRuneInString(unit)
	return size == len(unit) && unicode.Is(unicode.Sc, r)
}

// wordUnit reports a unit with a letter in it, which is written after a space
// and, on a chart, once: on an axis "251 req/min" is the unit on every line,
// and in a legend three times a series, where it took the room the names
// needed. A chart names it over its legend (chartLegend), and writes its
// figures bare.
func wordUnit(unit string) bool { return strings.IndexFunc(unit, unicode.IsLetter) >= 0 }

// axisWidth is the cells of a line of plot up to and including its axis.
func axisWidth(line string) int {
	head, _ := splitAxis(line)
	return lipgloss.Width(head)
}

// splitAxis cuts a line of plot after its axis, which asciigraph draws as ┤,
// or ┼ where a series starts. The figure before it never holds either, and
// the plot after it never does: those two are not in any series' glyphs.
func splitAxis(line string) (head, body string) {
	at := strings.IndexAny(line, "┤┼")
	if at < 0 {
		return line, ""
	}
	_, size := utf8.DecodeRuneInString(line[at:])
	return line[:at+size], line[at+size:]
}

// warningLines is how many lines a chart's warnings take under it.
func warningLines(warnings []view.Error, st styles) int {
	var buf bytes.Buffer
	_ = prettyWarnings(&buf, warnings, st)
	return strings.Count(buf.String(), "\n")
}

// chartLegend is a line naming the columns and a line for each series: its
// key, the line it is drawn with in its colour, its name, and its lowest,
// highest and last figure, right-aligned under the column's name. A unit that
// is a word heads the column of names, the way a table's corner names what is
// counted in it. A name too long for the width is cut, so the figures, which
// are what the legend is for, stay on the line.
func chartLegend(series []view.Series, unit string, precision int, st styles) []string {
	named := ""
	if wordUnit(unit) {
		named, unit = unit, ""
	}
	headings := [3]string{"min", "max", "last"}
	rows := make([][3]string, len(series))
	widths := [3]int{}
	for j, h := range headings {
		widths[j] = len(h)
	}
	nameWidth := 0
	for i, s := range series {
		low, high, _ := extent(s.Points)
		rows[i] = [3]string{
			withUnit(figure(low, precision), unit),
			withUnit(figure(high, precision), unit),
			withUnit(figure(last(s.Points), precision), unit),
		}
		for j, f := range rows[i] {
			widths[j] = max(widths[j], lipgloss.Width(f))
		}
		nameWidth = max(nameWidth, lipgloss.Width(s.Name))
	}
	nameWidth = max(nameWidth, lipgloss.Width(named)-3)
	figures := 0
	for _, w := range widths {
		figures += 2 + w
	}
	if st.width > 0 {
		nameWidth = max(min(nameWidth, st.width-3-figures), 1)
	}
	right := func(s string, width int) string {
		return strings.Repeat(" ", max(width-lipgloss.Width(s), 0)) + s
	}
	head := pad(ansi.Truncate(named, 3+nameWidth, st.glyphs.ellipsis), 3+nameWidth)
	for j, h := range headings {
		head += "  " + right(h, widths[j])
	}
	out := make([]string, 0, 1+len(series))
	out = append(out, st.muted.Render(head))
	for i, s := range series {
		set := st.glyphs.plotOf(i)
		line := st.series(i).Render(set.Horizontal+set.Horizontal) + " " + pad(ansi.Truncate(s.Name, nameWidth, st.glyphs.ellipsis), nameWidth)
		for j, f := range rows[i] {
			line += "  " + right(f, widths[j])
		}
		out = append(out, line)
	}
	return out
}

// legendIndent sets the legend under the plot, its keys under the axis, or as
// far toward it as the width leaves room for.
func legendIndent(legend []string, axis int, st styles) int {
	indent := max(axis-1, 0)
	if st.width <= 0 {
		return indent
	}
	return max(min(indent, st.width-lipgloss.Width(legend[0])), 0)
}
