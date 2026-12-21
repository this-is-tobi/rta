package cli

import (
	"bytes"
	"regexp"
	"slices"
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

// A command writing to a terminal is not a pane: a chart stretched across 200
// columns is harder to read, not easier, so it keeps the size it had there.
func TestALineChartOnATerminalKeepsItsSize(t *testing.T) {
	lines := drawChart(t, spend, Options{NoColor: true, Width: 200, Screen: true})
	if plot := plotted(lines); len(plot) != chartHeight+1 || widest(plot) > chartWidth+10 {
		t.Errorf("on a 200-column terminal the plot is %dx%d:\n%s", widest(plot), len(plot), strings.Join(lines, "\n"))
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
