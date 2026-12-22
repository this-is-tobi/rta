package cli

import (
	"bytes"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// spend is a week's worth of what a chart of money looks like: a few points
// a series and a few series, the case a chart drawn for sixty samples of one
// series has to read well in too.
var spend = view.Chart{Kind: view.ChartLine, Unit: "$", Series: []view.Series{
	{Name: "claude", Points: []float64{4.12, 6.80, 3.05, 9.47, 7.20}},
	{Name: "codex", Points: []float64{1.10, 0.85, 2.40, 1.95, 3.10}},
}}

func drawChart(t *testing.T, v view.View, opts Options) []string {
	t.Helper()
	opts.Format = Pretty
	var buf bytes.Buffer
	if err := Render(&buf, v, opts); err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(ansi.Strip(buf.String()), "\n"), "\n")
}

func widest(lines []string) int {
	w := 0
	for _, line := range lines {
		w = max(w, lipgloss.Width(line))
	}
	return w
}

// plotted is the lines of a drawing that are the plot, each with its axis.
func plotted(lines []string) []string {
	var out []string
	for _, line := range lines {
		if strings.ContainsAny(line, "┤┼") {
			out = append(out, line)
		}
	}
	return out
}

func sixtySamples() view.Chart {
	var a, b []float64
	for i := range 60 {
		a = append(a, float64(120+(i*37)%90+i))
		b = append(b, float64(40+(i*53)%70))
	}
	return view.Chart{Kind: view.ChartLine, Unit: "req/min", Series: []view.Series{
		{Name: "orbit-api", Points: a}, {Name: "billing-gateway", Points: b},
	}}
}

// A pane is drawn at its size whatever its content does, and a line chart in
// one was drawn at 64 columns and 9 lines whatever the pane was: a third of a
// wide pane, the rest of it empty under a chart squeezed to fit a terminal of
// 1980. In a pane the chart is the pane's size, its points resampled to the
// columns and its scale stretched to the lines its legend leaves.
func TestALineChartFillsThePaneItIsGiven(t *testing.T) {
	for _, c := range []struct {
		name  string
		chart view.Chart
		w, h  int
	}{
		{"five points", spend, 120, 30},
		{"five points", spend, 72, 20},
		{"five points", spend, 44, 12},
		{"sixty points", sixtySamples(), 200, 45},
		{"sixty points", sixtySamples(), 50, 14},
	} {
		lines := drawChart(t, c.chart, Options{NoColor: true, Width: c.w, Fill: true, Height: c.h, Screen: true})
		if len(lines) != c.h || widest(lines) != c.w {
			t.Errorf("%s in a %dx%d pane is drawn %dx%d:\n%s", c.name, c.w, c.h, widest(lines), len(lines), strings.Join(lines, "\n"))
		}
	}
}

// A command writing to a terminal draws a line chart as wide as the terminal,
// under headings that are drawn as wide, up to the width a line can still be
// followed across: at 64 columns of a terminal of 135 a week of days was in
// the left half of the page and the names of half the days did not fit. Its
// height stays its own, since it is read in the scrollback, and a pipe, which
// has no width, keeps the size it had.
func TestALineChartOnATerminalTakesItsWidth(t *testing.T) {
	for _, c := range []struct{ width, want int }{{50, 50}, {80, 80}, {135, 135}, {160, 160}, {200, 160}, {400, 160}} {
		lines := drawChart(t, spend, Options{NoColor: true, Width: c.width, Screen: true})
		if plot := plotted(lines); len(plot) != chartHeight+1 || widest(plot) != c.want {
			t.Errorf("on a %d-column terminal the plot is %dx%d, want %d wide:\n%s", c.width, widest(plot), len(plot), c.want, strings.Join(lines, "\n"))
		}
	}
	if piped := plotted(drawChart(t, spend, Options{NoColor: true})); widest(piped) > chartWidth+10 {
		t.Errorf("a pipe is drawn a plot %d wide:\n%s", widest(piped), strings.Join(piped, "\n"))
	}
	// Resampled to fewer columns than it has points, a series lost its peaks,
	// and the axis said the top was the top of what was left: 251 for a series
	// that reached 258. The axis covers every point, drawn or not.
	if top := plotted(drawChart(t, sixtySamples(), Options{NoColor: true, Width: 200, Screen: true}))[0]; !strings.HasPrefix(strings.TrimSpace(top), "258 ") {
		t.Errorf("the axis of a series that reached 258 tops out at %q", top)
	}
	if narrow := drawChart(t, spend, Options{NoColor: true, Width: 50, Screen: true}); widest(narrow) > 50 {
		t.Errorf("on a 50-column terminal the chart is %d wide:\n%s", widest(narrow), strings.Join(narrow, "\n"))
	}
}

// A page holds the chart among other parts, so the lines a host shows the page
// in are not the chart's to fill.
func TestALineChartInAPageKeepsItsHeight(t *testing.T) {
	page := view.Sections{Items: []view.Section{{Title: "Spend", View: spend}}}
	lines := drawChart(t, page, Options{NoColor: true, Width: 100, Fill: true, Height: 60, Screen: true})
	if plot := plotted(lines); len(plot) != chartHeight+1 {
		t.Errorf("a chart in a page is %d lines tall:\n%s", len(plot), strings.Join(lines, "\n"))
	}
}

// What a chart could not read is said under it, inside the lines it fills,
// so filling the pane does not push the warning under the fold.
func TestALineChartLeavesRoomForItsWarnings(t *testing.T) {
	warned := spend
	warned.Warnings = []view.Error{{Code: "demo.usage.partial", Message: "one CLI kept no log"}}
	lines := drawChart(t, warned, Options{NoColor: true, Width: 100, Fill: true, Height: 24, Screen: true})
	if len(lines) != 24 || !strings.Contains(lines[len(lines)-1], "demo.usage.partial") {
		t.Errorf("a warned chart in 24 lines is drawn in %d:\n%s", len(lines), strings.Join(lines, "\n"))
	}
}

// Every series was drawn with the same line in the same colour, under a
// caption that listed the names in no way that said which line was whose.
// Each series has a line of its own now, told apart by its glyphs where there
// is no colour, and the legend draws each name beside its line.
func TestEachSeriesIsDrawnWithALineOfItsOwn(t *testing.T) {
	three := spend
	three.Series = append(slices.Clone(spend.Series), view.Series{Name: "gemini", Points: []float64{0.40, 2.75, 5.10, 0.95, 1.60}})
	for _, c := range []struct {
		ascii bool
		keys  []string
	}{
		{false, []string{"──", "══", "━━"}},
		{true, []string{"--", "**", "oo"}},
	} {
		lines := drawChart(t, three, Options{NoColor: true, ASCII: c.ascii, Width: 100, Fill: true, Height: 24, Screen: true})
		plot := strings.Join(plotted(lines), "\n")
		if c.ascii {
			plot = strings.Join(lines[:len(lines)-4], "\n")
		}
		for i, s := range three.Series {
			key := c.keys[i]
			if !slices.ContainsFunc(lines, func(line string) bool {
				return strings.HasPrefix(strings.TrimSpace(line), key+" "+s.Name+" ")
			}) {
				t.Errorf("ascii=%v: no legend line %q:\n%s", c.ascii, key+" "+s.Name, strings.Join(lines, "\n"))
			}
			if !strings.Contains(plot, key[:len(key)/2]) {
				t.Errorf("ascii=%v: %s is not drawn with %q:\n%s", c.ascii, s.Name, key[:len(key)/2], plot)
			}
		}
	}
}

// A legend too wide for its width cuts the names, and in ASCII cuts them with
// three dots and not the one character that is not ASCII.
func TestALegendCutsANameTooLongForItsWidth(t *testing.T) {
	for _, ascii := range []bool{false, true} {
		lines := drawChart(t, sixtySamples(), Options{NoColor: true, ASCII: ascii, Width: 30, Screen: true})
		if got := widest(lines); got > 30 {
			t.Errorf("ascii=%v: drawn %d wide in 30:\n%s", ascii, got, strings.Join(lines, "\n"))
		}
		cut := "…"
		if ascii {
			cut = "..."
			if out := strings.Join(lines, "\n"); nonASCII(out) != "" {
				t.Errorf("ascii: drew %q:\n%s", nonASCII(out), out)
			}
		}
		if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, "billing") && strings.Contains(line, cut) }) {
			t.Errorf("ascii=%v: no name cut with %q:\n%s", ascii, cut, strings.Join(lines, "\n"))
		}
	}
}

// opening is the escape sequence a style starts a run of text with.
func opening(style lipgloss.Style) string {
	before, _, _ := strings.Cut(style.Render("x"), "x")
	return before
}

func TestEachSeriesHasAColourOfItsOwn(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, spend, Options{Format: Pretty, Width: 100, Fill: true, Height: 20, Screen: true}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	glyphs := []string{"─│╭╮╰╯", "═║╔╗╚╝"}
	for i := range spend.Series {
		open := regexp.QuoteMeta(opening(theme.Series(i)))
		if open == "" {
			t.Fatalf("series %d has no colour", i)
		}
		if !regexp.MustCompile(open + "[" + glyphs[i] + "]").MatchString(out) {
			t.Errorf("series %d is not drawn in its colour:\n%q", i, out)
		}
		if regexp.MustCompile(open + "[" + glyphs[1-i] + "]").MatchString(out) {
			t.Errorf("series %d's colour is on the other series' line:\n%q", i, out)
		}
	}
	if theme.Series(0).GetForeground() == theme.Series(1).GetForeground() {
		t.Error("the first two series share a colour")
	}
}

// legendOf is the fields of the legend line that names series.
func legendOf(t *testing.T, lines []string, series string) []string {
	t.Helper()
	for _, line := range lines {
		if f := strings.Fields(line); len(f) > 1 && f[1] == series {
			return f
		}
	}
	t.Fatalf("no legend line for %s:\n%s", series, strings.Join(lines, "\n"))
	return nil
}

// The picture says how a series moved and not what it came to, and with no
// time on its axis it cannot say more. The legend says the range each series
// covered and where it ended, in the order a report of the chart writes them.
func TestTheLegendSaysEachSeriesRangeAndWhereItEnded(t *testing.T) {
	lines := drawChart(t, spend, Options{NoColor: true, Width: 100, Fill: true, Height: 20, Screen: true})
	if !slices.ContainsFunc(lines, func(line string) bool { return slices.Equal(strings.Fields(line), []string{"min", "max", "last"}) }) {
		t.Errorf("no heading over the legend:\n%s", strings.Join(lines, "\n"))
	}
	for name, want := range map[string][]string{
		"claude": {"──", "claude", "$3.05", "$9.47", "$7.20"},
		"codex":  {"══", "codex", "$0.85", "$3.10", "$3.10"},
	} {
		if got := legendOf(t, lines, name); !slices.Equal(got, want) {
			t.Errorf("legend of %s = %q, want %q", name, got, want)
		}
	}
	// The figures are right-aligned under their headings, so a column of them
	// reads as one.
	heading := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, "last") })
	for _, line := range lines[heading+1:] {
		if lipgloss.Width(line) != lipgloss.Width(lines[heading]) {
			t.Errorf("legend lines end in different columns:\n%s", strings.Join(lines[heading:], "\n"))
			break
		}
	}

	for _, c := range []struct {
		chart view.Chart
		want  []string
	}{
		{view.Chart{Kind: view.ChartLine, Unit: "ms", Series: []view.Series{{Name: "rtt", Points: []float64{1, 5, 3, 8, 2}}}},
			[]string{"──", "rtt", "1.00", "8.00", "2.00"}},
		{view.Chart{Kind: view.ChartLine, Unit: "%", Max: 100, Series: []view.Series{{Name: "cpu", Points: []float64{10, 40, 30, 80, 60}}}},
			[]string{"──", "cpu", "10%", "80%", "60%"}},
		{sixtySamples(), []string{"──", "orbit-api", "120", "258", "202"}},
	} {
		name := c.chart.Series[0].Name
		lines := drawChart(t, c.chart, Options{NoColor: true, Width: 100, Fill: true, Height: 20, Screen: true})
		if got := legendOf(t, lines, name); !slices.Equal(got, c.want) {
			t.Errorf("legend of %s = %q, want %q", name, got, c.want)
		}
		// A unit that is a word is said once, over the names, and not after
		// each figure, where three of it took the room the names needed.
		if !wordUnit(c.chart.Unit) {
			continue
		}
		want := []string{c.chart.Unit, "min", "max", "last"}
		if !slices.ContainsFunc(lines, func(line string) bool { return slices.Equal(strings.Fields(line), want) }) {
			t.Errorf("no heading %q over the legend:\n%s", want, strings.Join(lines, "\n"))
		}
	}
}

// "9.37" down an axis said nothing of what was counted: a currency is said
// before each figure on the axis as in the legend, and a bar's figure put it
// after, as "9.5$".
func TestACurrencyIsSaidBeforeItsFigure(t *testing.T) {
	label := regexp.MustCompile(`^\s*\$\d+\.\d\d [┤┼]`)
	lines := drawChart(t, spend, Options{NoColor: true, Width: 100, Fill: true, Height: 20, Screen: true})
	for _, line := range plotted(lines) {
		if !label.MatchString(line) {
			t.Errorf("axis line %q has no dollar figure", line)
		}
	}
	bar := view.Chart{Kind: view.ChartBar, Unit: "$", Series: []view.Series{{Name: "claude", Points: []float64{9.47}}}}
	if out := strings.Join(drawChart(t, bar, Options{NoColor: true}), "\n"); !strings.Contains(out, "$9.5") || strings.Contains(out, "9.5$") {
		t.Errorf("a bar of dollars reads %q", out)
	}
}

// week is what the usage page's by-day chart is: a point a day, named by the
// day, which is what gives the chart an axis along its bottom.
var week = view.Chart{Kind: view.ChartLine, Unit: "$",
	Labels: []string{"Dec 15", "Dec 16", "Dec 17", "Dec 18", "Dec 19", "Dec 20", "Dec 21"},
	Series: []view.Series{
		{Name: "claude", Points: []float64{4.12, 6.80, 3.05, 9.47, 7.20, 5.50, 8.10}},
		{Name: "codex", Points: []float64{1.10, 0.85, 2.40, 1.95, 3.10, 0, 2.25}},
	}}

// underPlot is the line a chart draws between its plot and its legend, and
// the cell its axis is drawn in. The legend is a heading and a line a series.
func underPlot(t *testing.T, lines []string, series int) (row string, axisAt int) {
	t.Helper()
	at := len(lines) - (1 + series) - 1
	return lines[at], lipgloss.Width(lines[0][:strings.IndexAny(lines[0], "┤┼|+")])
}

// at is the cell a label starts in, and -1 where the row does not hold it
// whole.
func at(row, label string) int {
	if i := strings.Index(row, label); i >= 0 {
		return lipgloss.Width(row[:i])
	}
	return -1
}

// A line chart had no axis along the bottom, because its points had no
// position and an axis could only count them. A chart that names its points
// says where each is: every label is written under the column its point is
// drawn in, the first from the plot's left edge and the last ending at its
// right edge, so a reader can place the curve in time.
func TestALineChartNamesItsPointsUnderThePlot(t *testing.T) {
	lines := drawChart(t, week, Options{NoColor: true, Width: 100, Screen: true})
	row, axisAt := underPlot(t, lines, len(week.Series))
	reach := widest(plotted(lines))
	drawn := reach - axisAt
	for i, label := range week.Labels {
		start := at(row, label)
		if start < 0 {
			t.Errorf("%q is not on the axis whole:\n%s", label, strings.Join(lines, "\n"))
			continue
		}
		// asciigraph resamples a series to the columns it is given, the first
		// and the last point staying where they are.
		column := axisAt + int(math.Round(float64(i*(drawn-1))/float64(len(week.Labels)-1)))
		if column < start || column >= start+lipgloss.Width(label) {
			t.Errorf("%q is in cells %d-%d, and its point is drawn in cell %d:\n%s",
				label, start, start+lipgloss.Width(label)-1, column, strings.Join(lines, "\n"))
		}
	}
	if got := at(row, "Dec 15"); got != axisAt {
		t.Errorf("the first label starts in cell %d, and the first point is drawn in cell %d", got, axisAt)
	}
	if got := at(row, "Dec 21") + lipgloss.Width("Dec 21"); got != reach {
		t.Errorf("the last label ends before cell %d, and the plot ends before cell %d", got, reach)
	}
	if got := lipgloss.Width(row); got > reach {
		t.Errorf("the axis is %d cells wide, and the plot %d", got, reach)
	}
}

// Under asciigraph's own drawing: with as many columns as points, each point
// is drawn in its own column and the bottom of a V is where the line turns
// up, so the label of the lowest point has to be under that cell, and no
// other is.
func TestALabelIsUnderTheCellItsPointIsDrawnIn(t *testing.T) {
	const points, lowest = 20, 9
	v := view.Chart{Kind: view.ChartLine}
	var series view.Series
	series.Name = "load"
	for i := range points {
		series.Points = append(series.Points, math.Abs(float64(i-lowest)))
		v.Labels = append(v.Labels, "p"+strconv.Itoa(i))
	}
	v.Series = []view.Series{series}
	// The plot has a column less than the points it draws, and the axis is as
	// wide as its figures make it: a first drawing says where it ends.
	_, axisAt := underPlot(t, drawChart(t, v, Options{NoColor: true, Width: 100, Screen: true}), 1)
	lines := drawChart(t, v, Options{NoColor: true, Width: axisAt + points, Screen: true})
	row, axisAt := underPlot(t, lines, 1)
	bottom := plotted(lines)
	floor := bottom[len(bottom)-1]
	if turn := lipgloss.Width(floor[:strings.Index(floor, "╰")]); turn != axisAt+lowest {
		t.Fatalf("the line turns up in cell %d, want %d, one for each point after the axis:\n%s", turn, axisAt+lowest, strings.Join(lines, "\n"))
	}
	if len(strings.Fields(row)) < 2 {
		t.Fatalf("no labels:\n%s", strings.Join(lines, "\n"))
	}
	for _, field := range strings.Fields(row) {
		i, err := strconv.Atoi(strings.TrimPrefix(field, "p"))
		if err != nil {
			t.Fatalf("%q is not a label:\n%s", field, strings.Join(lines, "\n"))
		}
		start := at(row, field)
		if column := axisAt + i; column < start || column >= start+len(field) {
			t.Errorf("%s is in cells %d-%d, and point %d is drawn in cell %d:\n%s",
				field, start, start+len(field)-1, i, column, strings.Join(lines, "\n"))
		}
	}
}

// What does not fit is left out whole, and what is left out first is what
// is least needed: the labels between the first and the last. Where two
// cannot both be written, the last is, because it is now.
func TestTheMiddleLabelsGoFirstAndTheLastStays(t *testing.T) {
	for _, c := range []struct {
		width int
		want  []string
	}{
		{100, week.Labels},
		{40, []string{"Dec 15", "Dec 17", "Dec 19", "Dec 21"}},
		{24, []string{"Dec 15", "Dec 21"}},
		{19, []string{"Dec 21"}},
		{12, []string{"Dec 21"}},
	} {
		lines := drawChart(t, week, Options{NoColor: true, Width: c.width, Screen: true})
		row, axisAt := underPlot(t, lines, len(week.Series))
		// Whole labels and nothing else: a piece of one would be a field of
		// its own.
		var got []string
		for _, f := range strings.Fields(strings.ReplaceAll(row, "Dec ", "Dec_")) {
			got = append(got, strings.ReplaceAll(f, "_", " "))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("width %d: the axis holds %q, want %q:\n%s", c.width, got, c.want, strings.Join(lines, "\n"))
		}
		if first := strings.TrimLeft(row, " "); at(row, first[:6]) < axisAt {
			t.Errorf("width %d: the axis starts left of the plot:\n%s", c.width, strings.Join(lines, "\n"))
		}
		if got := widest(plotted(lines)); lipgloss.Width(row) > got {
			t.Errorf("width %d: the axis is %d cells wide, and the plot %d", c.width, lipgloss.Width(row), got)
		}
	}
}

// The labels between are spread evenly over the points, which whole points
// allow only so far: a stride under two rounds to steps of one and two, and
// two dates side by side with a wide gap after them read as a mistake. So a
// chart names every point, or leaves a point between any two names, and the
// steps between the names it keeps differ by one at most.
func TestTheLabelsBetweenAreSpreadEvenly(t *testing.T) {
	for _, points := range []int{8, 9, 14, 30, 60} {
		v := view.Chart{Kind: view.ChartLine}
		series := view.Series{Name: "load"}
		for i := range points {
			series.Points = append(series.Points, float64(i%7))
			v.Labels = append(v.Labels, "day-"+strconv.Itoa(i))
		}
		v.Series = []view.Series{series}
		row, _ := underPlot(t, drawChart(t, v, Options{NoColor: true, Width: 80, Screen: true}), 1)
		var kept []int
		for _, f := range strings.Fields(row) {
			i, err := strconv.Atoi(strings.TrimPrefix(f, "day-"))
			if err != nil {
				t.Fatalf("%d points: %q is not a label in %q", points, f, row)
			}
			kept = append(kept, i)
		}
		if len(kept) < 3 || kept[0] != 0 || kept[len(kept)-1] != points-1 {
			t.Errorf("%d points: kept %v, want the first, the last and some between", points, kept)
			continue
		}
		if len(kept) == points {
			continue
		}
		low, high := points, 0
		for k := 1; k < len(kept); k++ {
			step := kept[k] - kept[k-1]
			low, high = min(low, step), max(high, step)
		}
		if low < 2 || high-low > 1 {
			t.Errorf("%d points: kept %v, with steps from %d to %d points", points, kept, low, high)
		}
	}
}

// A label wider than the plot is not cut to fit it, and not written over the
// ones beside it: it is not there.
func TestALabelTooWideForThePlotIsLeftOutWhole(t *testing.T) {
	long := "the week the migration finished"
	v := view.Chart{Kind: view.ChartLine, Labels: []string{long, "Dec 16", "Dec 17"},
		Series: []view.Series{{Name: "load", Points: []float64{1, 3, 2}}}}
	lines := drawChart(t, v, Options{NoColor: true, Width: 30, Screen: true})
	row, axisAt := underPlot(t, lines, 1)
	if strings.Contains(row, "the week") || at(row, "Dec 17") < axisAt {
		t.Errorf("the axis is %q:\n%s", row, strings.Join(lines, "\n"))
	}
}

// A single point is drawn from the axis across the plot, and its one label
// is under it, from where it starts.
func TestASinglePointIsNamedFromWhereItStarts(t *testing.T) {
	v := view.Chart{Kind: view.ChartLine, Labels: []string{"Dec 21"},
		Series: []view.Series{{Name: "load", Points: []float64{3}}}}
	lines := drawChart(t, v, Options{NoColor: true, Width: 60, Screen: true})
	row, axisAt := underPlot(t, lines, 1)
	if got := at(row, "Dec 21"); got != axisAt {
		t.Errorf("the label starts in cell %d, and the point in cell %d:\n%s", got, axisAt, strings.Join(lines, "\n"))
	}
}

// Fewer labels than points names the first ones and leaves the rest as they
// were, and a label no point has is not drawn.
func TestLabelsAreMatchedToPointsByPosition(t *testing.T) {
	fewer := week
	fewer.Labels = week.Labels[:3]
	row, _ := underPlot(t, drawChart(t, fewer, Options{NoColor: true, Width: 100, Screen: true}), 2)
	for _, want := range []string{"Dec 15", "Dec 17"} {
		if !strings.Contains(row, want) {
			t.Errorf("the axis is %q, and has no %q", row, want)
		}
	}
	for _, not := range []string{"Dec 18", "Dec 21"} {
		if strings.Contains(row, not) {
			t.Errorf("the axis is %q, and names %q, which no label was given for", row, not)
		}
	}

	more := week
	more.Labels = append(slices.Clone(week.Labels), "Dec 22", "Dec 23")
	lines := drawChart(t, more, Options{NoColor: true, Width: 100, Screen: true})
	row, axisAt := underPlot(t, lines, 2)
	if strings.Contains(row, "Dec 22") || strings.Contains(row, "Dec 23") || at(row, "Dec 21")+6 != widest(plotted(lines)) {
		t.Errorf("a label no point has moved the last one, or was drawn:\n%s", strings.Join(lines, "\n"))
	}
	if at(row, "Dec 15") != axisAt {
		t.Errorf("the first label is not under the first point:\n%s", strings.Join(lines, "\n"))
	}
}

// A chart in a pane is still the pane's size, the axis taking its line from
// the scale and not from under the legend.
func TestALabelledLineChartStillFillsThePaneItIsGiven(t *testing.T) {
	sixty := sixtySamples()
	for i := range 60 {
		sixty.Labels = append(sixty.Labels, "d"+strconv.Itoa(i+1))
	}
	five := spend
	five.Labels = []string{"Mon", "Tue", "Wed", "Thu", "Fri"}
	for _, c := range []struct {
		chart view.Chart
		w, h  int
	}{{five, 120, 30}, {five, 44, 12}, {week, 80, 24}, {sixty, 200, 45}, {sixty, 50, 14}} {
		lines := drawChart(t, c.chart, Options{NoColor: true, Width: c.w, Fill: true, Height: c.h, Screen: true})
		if len(lines) != c.h || widest(lines) != c.w {
			t.Errorf("a labelled chart in a %dx%d pane is drawn %dx%d:\n%s", c.w, c.h, widest(lines), len(lines), strings.Join(lines, "\n"))
		}
		if row, _ := underPlot(t, lines, len(c.chart.Series)); !strings.Contains(row, c.chart.Labels[len(c.chart.Labels)-1]) {
			t.Errorf("%dx%d: the last label is not under the plot:\n%s", c.w, c.h, strings.Join(lines, "\n"))
		}
	}
}

// The labels are text, written the same with or without colour and with
// glyphs that are not ASCII or with those that are: only the style of the
// line is the terminal's.
func TestTheAxisIsTheSameInEveryStyle(t *testing.T) {
	want, _ := underPlot(t, drawChart(t, week, Options{NoColor: true, Width: 100, Screen: true}), 2)
	if strings.TrimSpace(want) == "" {
		t.Fatal("no axis")
	}
	for name, opts := range map[string]Options{
		"ascii":  {NoColor: true, ASCII: true, Width: 100, Screen: true},
		"colour": {Width: 100, Screen: true},
	} {
		if got, _ := underPlot(t, drawChart(t, week, opts), 2); got != want {
			t.Errorf("%s: the axis is %q, want %q", name, got, want)
		}
	}
	var buf bytes.Buffer
	if err := Render(&buf, week, Options{Format: Pretty, Width: 100, Screen: true}); err != nil {
		t.Fatal(err)
	}
	if muted := opening(theme.Subtle); muted == "" || !strings.Contains(buf.String(), muted+"Dec 21") {
		t.Errorf("the labels are not in the muted style:\n%q", buf.String())
	}
}

// With no labels a chart has no axis, as it never had: the lines it was drawn
// in are the lines it is drawn in.
func TestAChartWithNoLabelsIsDrawnAsItWas(t *testing.T) {
	const tall = ` $9.47 ┤                                             ╭────╮
 $8.39 ┤                                           ╭─╯    ╰───────╮
 $7.32 ┤                                        ╭──╯              ╰────
 $6.24 ┤         ╭──────────╮                ╭──╯
 $5.16 ┤  ╭──────╯          ╰───╮          ╭─╯
 $4.08 ┼──╯                     ╰────╮  ╭──╯
 $3.01 ┤                             ╰──╯                     ╔════════
 $1.93 ┤                     ╔════════════════════════════════╝
 $0.85 ┼═════════════════════╝
                    min    max   last
       ── claude  $3.05  $9.47  $7.20
       ══ codex   $0.85  $3.10  $3.10`
	const pane = ` $9.47 ┤                                      ╭──╮
 $8.75 ┤                                    ╭─╯  ╰───╮
 $8.03 ┤                                   ╭╯        ╰───╮
 $7.32 ┤                                 ╭─╯             ╰──
 $6.60 ┤          ╭───╮                 ╭╯
 $5.88 ┤      ╭───╯   ╰──╮            ╭─╯
 $5.16 ┤   ╭──╯          ╰─╮         ╭╯
 $4.44 ┼───╯               ╰──╮     ╭╯
 $3.72 ┤                      ╰─╮ ╭─╯
 $3.01 ┤                        ╰─╯                   ╔═════
 $2.29 ┤                      ╔═══════════════════════╝
 $1.57 ┤                ╔═════╝
 $0.85 ┼════════════════╝
                    min    max   last
       ── claude  $3.05  $9.47  $7.20
       ══ codex   $0.85  $3.10  $3.10`
	if got := strings.Join(drawChart(t, spend, Options{NoColor: true}), "\n"); got != tall {
		t.Errorf("a chart with no labels is drawn\n%s\nwant\n%s", got, tall)
	}
	if got := strings.Join(drawChart(t, spend, Options{NoColor: true, Width: 60, Fill: true, Height: 16, Screen: true}), "\n"); got != pane {
		t.Errorf("a chart with no labels is drawn\n%s\nwant\n%s", got, pane)
	}
	blank := spend
	blank.Labels = []string{"", " ", "\t"}
	if got := strings.Join(drawChart(t, blank, Options{NoColor: true}), "\n"); got != tall {
		t.Errorf("labels with nothing in them draw an axis:\n%s", got)
	}
}

// A bar is named by its series, so a bar chart draws no axis whatever it holds.
func TestABarChartDrawsNoAxis(t *testing.T) {
	bars := view.Chart{Kind: view.ChartBar, Labels: []string{"Dec 15", "Dec 16"},
		Series: []view.Series{{Name: "claude", Points: []float64{3}}, {Name: "codex", Points: []float64{2}}}}
	if out := strings.Join(drawChart(t, bars, Options{NoColor: true, Width: 80}), "\n"); strings.Contains(out, "Dec") {
		t.Errorf("a bar chart drew its labels:\n%s", out)
	}
}

func TestAUnitGoesWhereItIsRead(t *testing.T) {
	for _, c := range []struct{ figure, unit, want string }{
		{"7.20", "", "7.20"},
		{"7.20", "$", "$7.20"},
		{"-3.00", "$", "-$3.00"},
		{"3", "€", "€3"},
		{"42", "%", "42%"},
		{"7.20", "ms", "7.20 ms"},
		{"251", "req/min", "251 req/min"},
		{"21", "°C", "21 °C"},
	} {
		if got := withUnit(c.figure, c.unit); got != c.want {
			t.Errorf("withUnit(%q, %q) = %q, want %q", c.figure, c.unit, got, c.want)
		}
	}
}

// Two lines of the scale say two figures, or the scale says nothing: a latency
// between 0.11 and 0.13 ms had 0.13 written four times beside it. A series that
// did not move, or moved by less than its figures are worth, does not grow
// digits for it.
func TestALineChartsScaleDoesNotRepeatAFigure(t *testing.T) {
	for _, points := range [][]float64{
		{0.121, 0.133, 0.116, 0.112, 0.121, 0.11},
		{101, 103, 102.5, 101.5},
		{40, 42, 41},
	} {
		out := render(t, view.Chart{Kind: view.ChartLine, Series: []view.Series{{Name: "s", Points: points}}}, Pretty)
		seen := map[string]bool{}
		for _, line := range strings.Split(out, "\n") {
			if !strings.ContainsAny(line, "┤┼") {
				continue
			}
			at := strings.Fields(line)[0]
			if seen[at] {
				t.Errorf("%v: the scale says %s twice:\n%s", points, at, out)
				break
			}
			seen[at] = true
		}
		if len(seen) < 3 {
			t.Errorf("%v: a scale of %d figures:\n%s", points, len(seen), out)
		}
	}
	for _, c := range []struct {
		low, high float64
		want      int
	}{{0.3, 0.3, 2}, {0.3, 0.30000000000000004, 4}, {0, 100, 0}, {0, 50, 2}} {
		if got := scalePrecision(c.low, c.high, chartHeight); got != c.want {
			t.Errorf("a scale from %v to %v has %d decimals, want %d", c.low, c.high, got, c.want)
		}
	}
}
