package cli

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// heatWeek is what a week of model calls by weekday and hour looks like: the
// working hours of five days with a quiet evening around them, one call on a
// Saturday and one on Sunday night, and a peak of 48 on Tuesday at 14.
func heatWeek() view.Chart {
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
	c.Series[5].Points[11] = 1
	c.Series[6].Points[23] = 3
	return c
}

// rawChart is the lines of a drawing with the styles it was drawn with.
func rawChart(t *testing.T, v view.View, opts Options) []string {
	t.Helper()
	opts.Format = Pretty
	var buf bytes.Buffer
	if err := Render(&buf, v, opts); err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
}

// gridRow is the line of a drawing that is the row named name.
func gridRow(t *testing.T, lines []string, name string) string {
	t.Helper()
	for _, line := range lines {
		if line == name || strings.HasPrefix(line, name+" ") {
			return line
		}
	}
	t.Fatalf("no row %q in:\n%s", name, strings.Join(lines, "\n"))
	return ""
}

// A cell is one of four shades, linear over what is above zero, and a cell
// that is anything above zero is at least the first, so one call among
// thousands is seen. Nothing is a dot: a shade for it would say there was
// something there.
func TestAHeatChartShadesEachCellBySize(t *testing.T) {
	grid := view.Chart{Kind: view.ChartHeat, Unit: "calls",
		Series: []view.Series{{Name: "Mon", Points: []float64{0, 1, 12, 13, 24, 25, 36, 37, 48}}}}
	lines := drawChart(t, grid, Options{NoColor: true, Width: 80, Screen: true})
	if got, want := gridRow(t, lines, "Mon"), "Mon ··░░░░▒▒▒▒▓▓▓▓████"; got != want {
		t.Errorf("the row is %q, want %q\n%s", got, want, strings.Join(lines, "\n"))
	}
	huge := view.Chart{Kind: view.ChartHeat,
		Series: []view.Series{{Name: "a", Points: []float64{1, 1_000_000}}}}
	if got, want := gridRow(t, drawChart(t, huge, Options{NoColor: true, Width: 80, Screen: true}), "a"), "a ░░██"; got != want {
		t.Errorf("one call among a million is %q, want %q", got, want)
	}
}

// The glyph carries the level everywhere, so a drawing without colour reads as
// one with it, and ASCII has a spelling of its own, as the bars do.
func TestAHeatChartReadsTheSameWithoutColourAndInASCII(t *testing.T) {
	grid := view.Chart{Kind: view.ChartHeat, Unit: "calls", Labels: []string{"0", "1"},
		Series: []view.Series{{Name: "Mon", Points: []float64{0, 1, 12, 13, 24, 25, 36, 37, 48}}}}
	grid.Labels = nil
	plain := drawChart(t, grid, Options{NoColor: true, Width: 80, Screen: true})
	if coloured := drawChart(t, grid, Options{Width: 80, Screen: true}); !slices.Equal(coloured, plain) {
		t.Errorf("colour changes the glyphs:\n%s\nagainst\n%s", strings.Join(coloured, "\n"), strings.Join(plain, "\n"))
	}
	ascii := drawChart(t, grid, Options{NoColor: true, ASCII: true, Width: 80, Screen: true})
	if got, want := gridRow(t, ascii, "Mon"), "Mon ..----++++****####"; got != want {
		t.Errorf("the ASCII row is %q, want %q", got, want)
	}
	for _, line := range ascii {
		for _, r := range line {
			if r > 127 {
				t.Errorf("ASCII output has %q: %q", r, line)
			}
		}
	}
}

// A charset has a glyph for every level and one for nothing, no two alike,
// which is what tells the levels apart where there is no colour.
func TestEveryCharsetHasADistinctGlyphForEachHeatLevel(t *testing.T) {
	for name, g := range map[string]glyphs{"unicode": unicodeGlyphs, "ascii": asciiGlyphs} {
		if len(g.shades) != heatLevels {
			t.Errorf("%s has %d shades, want %d", name, len(g.shades), heatLevels)
		}
		seen := map[string]bool{g.zero: true, g.mark: true}
		for _, shade := range g.shades {
			if seen[shade] {
				t.Errorf("%s draws two levels as %q", name, shade)
			}
			seen[shade] = true
		}
	}
}

// With colour a cell above zero is one hue, the one a chart's first series is
// drawn in, and a cell of nothing is muted, which is how a dot recedes.
func TestAHeatChartDrawsItsCellsInOneHue(t *testing.T) {
	grid := view.Chart{Kind: view.ChartHeat, Unit: "calls",
		Series: []view.Series{{Name: "Mon", Points: []float64{0, 5, 48}}}}
	out := strings.Join(rawChart(t, grid, Options{Width: 80, Screen: true}), "\n")
	for _, want := range []string{opening(theme.Series(0)) + "░░", opening(theme.Series(0)) + "██", opening(theme.Subtle) + "··"} {
		if !strings.Contains(out, want) {
			t.Errorf("the drawing has no %q:\n%q", want, out)
		}
	}
	if strings.Contains(out, opening(theme.Series(1))+"░") {
		t.Errorf("a cell is drawn in a second hue:\n%q", out)
	}
}

// A cell is two cells wide when the whole grid fits the width, which reads as
// a square, and one where only that fits. Below that there is no grid to draw,
// and the chart says so as one with no data does.
func TestAHeatChartsCellsAreTwoWideWhereTheyFit(t *testing.T) {
	// "Mon", a space and 24 cells.
	for _, c := range []struct {
		width, cell int
	}{{80, 2}, {52, 2}, {51, 1}, {28, 1}} {
		lines := drawChart(t, heatWeek(), Options{NoColor: true, Width: c.width, Screen: true})
		row := gridRow(t, lines, "Mon")
		if got := lipgloss.Width(row) - len("Mon "); got != 24*c.cell {
			t.Errorf("at %d columns a row of 24 cells is %d wide, want %d:\n%s", c.width, got, 24*c.cell, strings.Join(lines, "\n"))
		}
		if widest(lines) > c.width {
			t.Errorf("at %d columns the chart is %d wide:\n%s", c.width, widest(lines), strings.Join(lines, "\n"))
		}
	}
	lines := drawChart(t, heatWeek(), Options{NoColor: true, Width: 27, Screen: true})
	if len(lines) != 1 || lines[0] != "(too narrow for this chart)" {
		t.Errorf("a chart that cannot fit is drawn\n%s", strings.Join(lines, "\n"))
	}
	if out := strings.Join(rawChart(t, heatWeek(), Options{Width: 27, Screen: true}), ""); !strings.Contains(out, opening(theme.Subtle)+"(too narrow") {
		t.Errorf("the line is not muted: %q", out)
	}
}

// A grid of a few columns is drawn two wide however wide the width is, and
// a command writing to a pipe, which has none, gets the same.
func TestAHeatChartIsNotStretchedToTheWidthItIsGiven(t *testing.T) {
	natural := drawChart(t, heatWeek(), Options{NoColor: true})
	pane := drawChart(t, heatWeek(), Options{NoColor: true, Width: 200, Fill: true, Height: 40, Screen: true})
	if !slices.Equal(natural, pane) {
		t.Errorf("a pane draws it\n%s\nand a pipe\n%s", strings.Join(pane, "\n"), strings.Join(natural, "\n"))
	}
	if want := 1 + 7 + 1; len(pane) != want {
		t.Errorf("the chart is %d lines tall, want %d: its labels, a row a weekday and its legend", len(pane), want)
	}
}

// The labels are over their columns, each whole and two cells from the next, at
// a regular stride from the first column: the smallest stride at which every
// one of them fits, and no label added at the end to close the grid. The
// columns of a heat chart are categories and not a series whose last point is
// the most recent, so the column nobody named is told by counting from the
// label before it, and a last label that broke the stride would make one gap
// shorter than the rest: 0 2 4 ... 22, and 23 is the column after 22.
func TestAHeatChartsLabelsAreOverTheirColumnsAtARegularStride(t *testing.T) {
	const gutter = len("Mon ")
	for _, c := range []struct{ width, cell, stride int }{{80, 2, 2}, {52, 2, 2}, {51, 1, 4}, {40, 1, 4}, {28, 1, 4}} {
		lines := drawChart(t, heatWeek(), Options{NoColor: true, Width: c.width, Screen: true})
		head := lines[0]
		var want []string
		for hour := 0; hour < 24; hour += c.stride {
			want = append(want, strconv.Itoa(hour))
		}
		var got []string
		for k, span := range labelSpans.FindAllStringIndex(head, -1) {
			field := head[span[0]:span[1]]
			got = append(got, field)
			if hour, err := strconv.Atoi(field); err == nil && span[0] != gutter+hour*c.cell {
				t.Errorf("width %d: %s starts in cell %d, and its column starts in %d:\n%s", c.width, field, span[0], gutter+hour*c.cell, strings.Join(lines, "\n"))
			}
			if k > 0 {
				if before := labelSpans.FindAllStringIndex(head, -1)[k-1]; span[0]-before[1] < axisGap {
					t.Errorf("width %d: %q is %d cells from the label before it:\n%s", c.width, field, span[0]-before[1], head)
				}
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("width %d: the labels are %v, want every %dth from 0: %v\n%s", c.width, got, c.stride, want, strings.Join(lines, "\n"))
		}
	}
}

// The stride is the smallest at which all the labels fit inside the grid, so a
// label too wide for the stride before it gives a longer one, and none is cut
// to make room: seven days of three letters in cells two wide are told at every
// fourth column, since the sixth would end past the edge of the grid.
func TestAHeatChartsStrideGrowsUntilEveryLabelFits(t *testing.T) {
	week := view.Chart{Kind: view.ChartHeat, Labels: []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"},
		Series: []view.Series{{Name: "r", Points: []float64{1, 2, 3, 4, 5, 6, 7}}}}
	head := drawChart(t, week, Options{NoColor: true, Width: 80, Screen: true})[0]
	if got, want := strings.Fields(head), []string{"mon", "fri"}; !slices.Equal(got, want) {
		t.Errorf("the labels are %v, want %v:\n%s", got, want, head)
	}
}

// A label an author left blank is a column that is not named, and the stride
// goes on without it: nothing is written in its place, not its number either.
// Every label they did write that fits is written where it is.
func TestAHeatChartsBlankLabelsAreSkippedAndNeverNumbered(t *testing.T) {
	grid := view.Chart{Kind: view.ChartHeat, Labels: []string{"0", "", "", "3", "", "", "6"},
		Series: []view.Series{{Name: "r", Points: []float64{1, 2, 3, 4, 5, 6, 7}}}}
	head := drawChart(t, grid, Options{NoColor: true, Width: 80, Screen: true})[0]
	if want := "  0     3     6"; head != want {
		t.Errorf("the labels line is %q, want %q", head, want)
	}
	start := view.Chart{Kind: view.ChartHeat, Labels: []string{"", "b", "c", "d"},
		Series: []view.Series{{Name: "r", Points: []float64{1, 2, 3, 4}}}}
	if got := drawChart(t, start, Options{NoColor: true, Width: 80, Screen: true})[0]; strings.TrimSpace(got) != "c" {
		t.Errorf("a first label left blank, the labels line is %q: the stride runs from the first column and its blank is skipped", got)
	}
}

var labelSpans = regexp.MustCompile(`\S+`)

// The legend is a line under the grid, muted, with the figure of its peak and
// where it was, in the words the chart gave: its unit, its rows and its
// columns. "calls" is not in the renderer.
func TestAHeatChartsLegendNamesItsPeakInTheWordsItWasGiven(t *testing.T) {
	lines := drawChart(t, heatWeek(), Options{NoColor: true, Width: 80, Screen: true})
	if got, want := lines[len(lines)-1], "    less · ░ ▒ ▓ █ more · peak 48 calls (Tue 14)"; got != want {
		t.Errorf("the legend is %q, want %q", got, want)
	}
	ascii := drawChart(t, heatWeek(), Options{NoColor: true, ASCII: true, Width: 80, Screen: true})
	if got, want := ascii[len(ascii)-1], "    less . - + * # more - peak 48 calls (Tue 14)"; got != want {
		t.Errorf("the ASCII legend is %q, want %q", got, want)
	}

	other := view.Chart{Kind: view.ChartHeat, Unit: "ms", Labels: []string{"east", "", "west"},
		Series: []view.Series{{Name: "alpha", Points: []float64{3, 1, 2}}, {Name: "beta", Points: []float64{1, 7.5, 2}}}}
	got := drawChart(t, other, Options{NoColor: true, Width: 80, Screen: true})
	if last := got[len(got)-1]; !strings.HasSuffix(last, "peak 7.50 ms (beta column 2)") || strings.Contains(last, "calls") {
		t.Errorf("the legend is %q", last)
	}
	money := view.Chart{Kind: view.ChartHeat, Unit: "$", Labels: []string{"a", "b"},
		Series: []view.Series{{Name: "x", Points: []float64{3, 20}}}}
	got = drawChart(t, money, Options{NoColor: true, Width: 80, Screen: true})
	if last := got[len(got)-1]; !strings.HasSuffix(last, "peak $20 (x b)") {
		t.Errorf("a currency is written before its figure: %q", last)
	}
	bare := view.Chart{Kind: view.ChartHeat, Labels: []string{"a"}, Series: []view.Series{{Name: "x", Points: []float64{3}}}}
	got = drawChart(t, bare, Options{NoColor: true, Width: 80, Screen: true})
	if last := got[len(got)-1]; !strings.HasSuffix(last, "peak 3 (x a)") {
		t.Errorf("a chart with no unit: %q", last)
	}
	quiet := view.Chart{Kind: view.ChartHeat, Series: []view.Series{{Name: "x", Points: []float64{0, 0}}}}
	got = drawChart(t, quiet, Options{NoColor: true, Width: 80, Screen: true})
	if last := got[len(got)-1]; strings.Contains(last, "peak") {
		t.Errorf("a grid of nothing has a peak: %q", last)
	}
}

// The legend gives way to the width before the grid does: the peak, which is a
// figure, over the key, which is a convention, and the line is never wider than
// the width.
func TestAHeatChartsLegendFitsTheWidth(t *testing.T) {
	for _, width := range []int{80, 60, 45, 40, 30, 28} {
		lines := drawChart(t, heatWeek(), Options{NoColor: true, Width: width, Screen: true})
		if got := widest(lines); got > width {
			t.Errorf("at %d columns the drawing is %d wide:\n%s", width, got, strings.Join(lines, "\n"))
		}
	}
	lines := drawChart(t, heatWeek(), Options{NoColor: true, Width: 40, Screen: true})
	if last := lines[len(lines)-1]; !strings.Contains(last, "peak 48 calls (Tue 14)") || strings.Contains(last, "less") {
		t.Errorf("at 40 columns the legend is %q, want the peak and not the key", last)
	}
}

// The marked cell is found by looking at the grid and not by counting to it: it
// ends in a sign no shade is, beside as much of its shade as there is room for,
// and the legend says what the sign is and where it stands. The sign is a glyph
// for the reason the shades are, so it is there without colour and in ASCII.
func TestAHeatChartMarksTheCellItIsToldTo(t *testing.T) {
	week := heatWeek()
	week.Mark = &view.Mark{Series: 1, Point: 14, Label: "now"}
	quiet := heatWeek()
	quiet.Mark = &view.Mark{Series: 6, Point: 2, Label: "now"}
	for _, c := range []struct {
		name  string
		chart view.Chart
		opts  Options
		row   string
		at    string
		said  string
	}{
		{"beside its shade", week, Options{NoColor: true, Width: 100}, "Tue", "█◆", "◆ now (Tue 14)"},
		{"on a cell of nothing", quiet, Options{NoColor: true, Width: 100}, "Sun", "·◆", "◆ now (Sun 2)"},
		{"in ASCII", week, Options{NoColor: true, ASCII: true, Width: 100}, "Tue", "#@", "@ now (Tue 14)"},
	} {
		lines := drawChart(t, c.chart, c.opts)
		row := []rune(gridRow(t, lines, c.row))
		at := len("Mon ") + 2*c.chart.Mark.Point
		if got := string(row[at : at+2]); got != c.at {
			t.Errorf("%s: the cell is %q, want %q:\n%s", c.name, got, c.at, strings.Join(lines, "\n"))
		}
		if last := lines[len(lines)-1]; !strings.Contains(last, c.said) || !strings.Contains(last, "peak 48 calls (Tue 14)") {
			t.Errorf("%s: the legend is %q, want it to say %q and the peak", c.name, last, c.said)
		}
		bare := c.chart
		bare.Mark = nil
		without := drawChart(t, bare, c.opts)
		for i := range len(lines) - 1 {
			want := []rune(without[i])
			if i == 1+c.chart.Mark.Series {
				want[at+1] = row[at+1]
			}
			if lines[i] != string(want) {
				t.Errorf("%s: the mark moved line %d from %q to %q", c.name, i, without[i], lines[i])
			}
		}
	}
	// One cell wide there is room for the sign alone, and the legend keeps what
	// it means over the peak and the key.
	narrow := drawChart(t, week, Options{NoColor: true, Width: 28})
	if row := []rune(gridRow(t, narrow, "Tue")); row[len("Tue ")+14] != []rune("◆")[0] {
		t.Errorf("at 28 columns the row is %q", string(row))
	}
	if last := narrow[len(narrow)-1]; !strings.Contains(last, "◆ now (Tue 14)") || widest(narrow) > 28 {
		t.Errorf("at 28 columns the legend is %q", last)
	}
}

// A mark on a cell the grid does not have is no mark: nothing is drawn for it,
// and the legend does not name a sign that is nowhere.
func TestAHeatChartDrawsNoMarkWhereThereIsNoCell(t *testing.T) {
	grid := view.Chart{Kind: view.ChartHeat, Unit: "calls", Series: []view.Series{
		{Name: "Mon", Points: []float64{1, math.NaN(), 3}}, {Name: "Tue", Points: []float64{2}}}}
	want := drawChart(t, grid, Options{NoColor: true, Width: 80})
	for _, m := range []view.Mark{{Series: -1}, {Series: 2}, {Point: -1}, {Point: 3}, {Point: 1}, {Series: 1, Point: 1}} {
		m.Label = "now"
		grid.Mark = &m
		if got := drawChart(t, grid, Options{NoColor: true, Width: 80}); !slices.Equal(got, want) {
			t.Errorf("marked at %d, %d it is drawn\n%s\nwant\n%s", m.Series, m.Point, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// A declared scale is a promise the grid is comparable to the next one of the
// same metric: a cell at half of it is the second shade whatever the peak is.
func TestAHeatChartsMaxFixesTheTopOfItsScale(t *testing.T) {
	grid := view.Chart{Kind: view.ChartHeat, Unit: "calls", Max: 96,
		Series: []view.Series{{Name: "Mon", Points: []float64{48, 96, 200}}}}
	if got, want := gridRow(t, drawChart(t, grid, Options{NoColor: true, Width: 80, Screen: true}), "Mon"), "Mon ▒▒████"; got != want {
		t.Errorf("the row is %q, want %q: half the scale, the scale and past it", got, want)
	}
	grid.Max = 0
	if got, want := gridRow(t, drawChart(t, grid, Options{NoColor: true, Width: 80, Screen: true}), "Mon"), "Mon ░░▒▒██"; got != want {
		t.Errorf("without a Max the row is %q, want %q: its own largest cell is the top", got, want)
	}
}

// A grid the author got wrong is drawn as far as it goes: a row short of cells
// leaves the rest blank, a label no cell has is not drawn, a cell that is not a
// number is blank, and none of them is a panic.
func TestAHeatChartDrawsWhatIsThereOfAnUnevenGrid(t *testing.T) {
	grid := view.Chart{Kind: view.ChartHeat, Unit: "calls", Labels: []string{"a", "b", "c", "d", "e"},
		Series: []view.Series{
			{Name: "one", Points: []float64{1, 2, 3}},
			{Name: "two", Points: []float64{4}},
			{Name: "three"},
			{Name: "four", Points: []float64{1, math.NaN(), math.Inf(1)}},
		}}
	lines := drawChart(t, grid, Options{NoColor: true, Width: 80, Screen: true})
	for name, want := range map[string]string{
		"one":   "one   ░░▒▒▓▓",
		"two":   "two   ██",
		"three": "three",
		"four":  "four  ░░",
	} {
		if got := gridRow(t, lines, name); got != want {
			t.Errorf("row %s is %q, want %q\n%s", name, got, want, strings.Join(lines, "\n"))
		}
	}
	if strings.Contains(lines[0], "d") || strings.Contains(lines[0], "e") {
		t.Errorf("a label past the longest row is drawn: %q", lines[0])
	}
	empty := view.Chart{Kind: view.ChartHeat, Series: []view.Series{{Name: "x"}, {Name: "y"}}}
	if got := drawChart(t, empty, Options{NoColor: true, Width: 80, Screen: true}); len(got) != 1 || got[0] != "(no data)" {
		t.Errorf("a grid of no cells is drawn\n%s", strings.Join(got, "\n"))
	}
	long := view.Chart{Kind: view.ChartHeat, Series: []view.Series{{Name: "a\nb", Points: []float64{1}}}}
	if got := drawChart(t, long, Options{NoColor: true, Width: 80, Screen: true}); !slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, "a b ") }) {
		t.Errorf("a row name with a line break in it is drawn\n%s", strings.Join(got, "\n"))
	}
}

// A week of calls as it is drawn: two cells to an hour on an 80-column
// terminal, one where only that fits, and with ASCII where the terminal draws
// no more. The peak is the one dark cell, and Saturday's single call is the
// lightest shade and not a dot.
func TestAHeatChartsFrame(t *testing.T) {
	for _, c := range []struct {
		name  string
		opts  Options
		frame string
	}{
		{"80 columns", Options{Width: 80}, `    0   2   4   6   8   10  12  14  16  18  20  22
Mon ··················▒▒▒▒▒▒░░░░░░▒▒▒▒░░░░··········
Tue ··················░░░░░░▒▒▒▒██░░░░░░▒▒··········
Wed ··················░░▒▒▒▒▒▒░░░░░░▒▒▒▒░░··········
Thu ··················▒▒░░░░░░▒▒▒▒▒▒░░░░░░··········
Fri ··················░░░░▒▒▒▒▒▒░░░░░░▒▒▒▒··········
Sat ······················░░························
Sun ··············································░░
    less · ░ ▒ ▓ █ more · peak 48 calls (Tue 14)`},
		{"80 columns of ASCII", Options{Width: 80, ASCII: true}, `    0   2   4   6   8   10  12  14  16  18  20  22
Mon ..................++++++------++++----..........
Tue ..................------++++##------++..........
Wed ..................--++++++------++++--..........
Thu ..................++------++++++------..........
Fri ..................----++++++------++++..........
Sat ......................--........................
Sun ..............................................--
    less . - + * # more - peak 48 calls (Tue 14)`},
		{"51 columns, one cell to an hour", Options{Width: 51}, `    0   4   8   12  16  20
Mon ·········▒▒▒░░░▒▒░░·····
Tue ·········░░░▒▒█░░░▒·····
Wed ·········░▒▒▒░░░▒▒░·····
Thu ·········▒░░░▒▒▒░░░·····
Fri ·········░░▒▒▒░░░▒▒·····
Sat ···········░············
Sun ·······················░
    less · ░ ▒ ▓ █ more · peak 48 calls (Tue 14)`},
	} {
		c.opts.NoColor, c.opts.Screen = true, true
		if got := strings.Join(drawChart(t, heatWeek(), c.opts), "\n"); got != c.frame {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, got, c.frame)
		}
	}
}

// A report has no shades to draw, and the numbers behind them are what it is
// read for: a table with a row for each row of the grid, headed by nothing, and
// a column for each position, headed by its label or, where it has none, by its
// number. A cell is its figure with the unit written where it is read, and
// nothing where the row has no cell.
func TestMarkdownWritesAHeatChartAsATable(t *testing.T) {
	grid := view.Chart{Kind: view.ChartHeat, Unit: "calls", Labels: []string{"a", "b", "", "unused"},
		Series: []view.Series{{Name: "Mon", Points: []float64{0, 3, 12}}, {Name: "Tue", Points: []float64{48}}}}
	out := md(t, grid)
	checkGrid(t, out)
	got := strings.Split(strings.TrimSpace(out), "\n")
	if len(got) != 4 {
		t.Fatalf("the table is %d lines, want a heading, a rule and a row each:\n%s", len(got), out)
	}
	for i, want := range map[int]string{0: "| | a | b | 3 |", 2: "| Mon | 0 calls | 3 calls | 12 calls |", 3: "| Tue | 48 calls | | |"} {
		if line := strings.Join(strings.Fields(got[i]), " "); line != want {
			t.Errorf("line %d is %q, want %q\n%s", i, line, want, out)
		}
	}
	if strings.Trim(got[1], "|-") != "" {
		t.Errorf("the line under the headings is %q, want its rule", got[1])
	}
	money := view.Chart{Kind: view.ChartHeat, Unit: "$", Series: []view.Series{{Name: "Mon", Points: []float64{4.5}}}}
	if out := md(t, money); !strings.Contains(strings.Join(strings.Fields(out), " "), "| Mon | $4.5 |") {
		t.Errorf("a currency is not written before its figure:\n%s", out)
	}
	none := view.Chart{Kind: view.ChartHeat, Unit: "calls", Series: []view.Series{{Name: "Mon", Points: []float64{math.NaN(), 2}}}}
	if out := md(t, none); !strings.Contains(strings.Join(strings.Fields(out), " "), "| Mon | | 2 calls |") {
		t.Errorf("a cell that is not a number is not left empty:\n%s", out)
	}
}

// json, yaml and csv carry a heat chart as they carry any chart, its kind and
// every value under the path json gives it: the labels are the columns, so
// labels.2 names series.0.points.2 and series.1.points.2.
func TestAHeatChartIsInEveryMachineReadableFormat(t *testing.T) {
	grid := view.Chart{Kind: view.ChartHeat, Unit: "calls", Max: 60, Labels: []string{"0", "1", "2"},
		Series: []view.Series{{Name: "Mon", Points: []float64{0, 3, 12}}, {Name: "Tue", Points: []float64{48, 0, 1}}}}
	csv := strings.Split(strings.TrimSpace(render(t, grid, CSV)), "\n")
	for _, want := range []string{"kind,heat", "labels.2,2", "series.0.name,Mon", "series.0.points.2,12", "series.1.points.0,48", "max,60", "unit,calls"} {
		if !slices.Contains(csv, want) {
			t.Errorf("csv has no row %q:\n%s", want, strings.Join(csv, "\n"))
		}
	}
	var fromJSON view.Chart
	if err := json.Unmarshal([]byte(render(t, grid, JSON)), &fromJSON); err != nil || !reflect.DeepEqual(fromJSON, grid) {
		t.Errorf("json is %+v (%v)", fromJSON, err)
	}
	if out := render(t, grid, YAML); !strings.Contains(out, "kind: heat\n") || !strings.Contains(out, "labels:\n- \"0\"\n- \"1\"\n- \"2\"\n") {
		t.Errorf("yaml is\n%s", out)
	}
}
