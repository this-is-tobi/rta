package cli

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

func memPage() view.KeyValue {
	return view.KeyValue{
		Pairs: []view.Pair{
			{Key: "mem", Value: "79% of 16 GiB", Figure: "mem_percent"},
			{Key: "load", Value: "0.4 per core", Figure: "load_per_core"},
			{Key: "host", Value: "box"},
		},
		Numbers: map[string]float64{"mem_percent": 79, "load_per_core": 0.4},
	}
}

// heights are the glyphs of a trend, and barred those of a bar with something in it.
const (
	heights   = "▁▂▃▄▅▆▇"
	barsDrawn = "━╾"
)

func renderTrends(t *testing.T, v view.View, opts Options, readings map[string][]float64) string {
	t.Helper()
	opts.Tile, opts.Trends = true, &Trends{Readings: readings}
	var buf bytes.Buffer
	if err := Render(&buf, v, opts); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func lineOf(out, key string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, key+" ") {
			return l
		}
	}
	return ""
}

// How full a share is needs one answer and no history, and is told apart from another at a
// glance: 66% and 78% are not one height of a cell.
func TestAShareDrawsHowFullItIsFromTheFirstAnswer(t *testing.T) {
	page := memPage()
	page.Pairs = append(page.Pairs, view.Pair{Key: "disk", Value: "66%", Figure: "disk_percent"})
	page.Numbers["disk_percent"] = 66
	out := renderTrends(t, page, Options{Screen: true, NoColor: true, Width: 60}, nil)
	if got := lineOf(out, "mem"); got != "mem   79% of 16 GiB  ━━━━━━━━──" {
		t.Errorf("mem line = %q", got)
	}
	if got := lineOf(out, "disk"); got != "disk  66%            ━━━━━━╾───" {
		t.Errorf("disk line = %q", got)
	}
	if got := lineOf(out, "load"); strings.ContainsAny(got, barsDrawn) {
		t.Errorf("a figure with no whole drew a bar: %q", got)
	}
}

// How it moved goes after how full it is, in one column down the page, a figure that has no
// bar included.
func TestATrendIsDrawnAfterTheBarsInOneColumn(t *testing.T) {
	out := renderTrends(t, memPage(), Options{Screen: true, NoColor: true, Width: 60},
		map[string][]float64{"mem_percent": {0, 50, 100}, "load_per_core": {1, 2, 4}})
	if got := lineOf(out, "mem"); got != "mem   79% of 16 GiB  ━━━━━━━━──  ▁▄▇" {
		t.Errorf("mem line = %q", got)
	}
	if got := lineOf(out, "load"); got != "load  0.4 per core               ▂▄▇" {
		t.Errorf("load line = %q", got)
	}
	if got := lineOf(out, "host"); got != "host  box" {
		t.Errorf("a line without a figure drew one: %q", got)
	}
}

// A tile a third of a screen wide has the room for one of the two, and that is how full a
// share is. A figure with no bar has the place for its trend.
func TestATileTooNarrowForBothDrawsTheBar(t *testing.T) {
	out := renderTrends(t, memPage(), Options{Screen: true, NoColor: true, Width: 29},
		map[string][]float64{"mem_percent": {0, 50, 100}, "load_per_core": {1, 2, 4}})
	if got := lineOf(out, "mem"); got != "mem   79% of 16 GiB  ━━━━━━╾─" {
		t.Errorf("mem line = %q", got)
	}
	if got := lineOf(out, "load"); got != "load  0.4 per core   ▂▄▇" {
		t.Errorf("load line = %q", got)
	}
	out = renderTrends(t, memPage(), Options{Screen: true, NoColor: true, Width: 36},
		map[string][]float64{"mem_percent": {0, 50, 100}})
	if got := lineOf(out, "mem"); got != "mem   79% of 16 GiB  ━━━━━━━━──" {
		t.Errorf("with three cells after the bar, the mem line = %q", got)
	}
}

// An amount that stays where it is stands at the top of its own scale: a row of the highest
// cells beside "31.3 GiB used" reads as used up. A share that stays says all it has to in
// its bar.
func TestAFigureThatDidNotMoveDrawsNoTrend(t *testing.T) {
	for name, steady := range map[string][]float64{
		"the same":      {31.3, 31.3, 31.3},
		"hardly less":   {31.3, 31.1, 31.4},
		"nothing":       {0, 0},
		"no number":     {math.NaN(), math.NaN()},
		"moved, before": append([]float64{4}, make([]float64, 59)...),
	} {
		out := renderTrends(t, memPage(), Options{Screen: true, NoColor: true, Width: 60},
			map[string][]float64{"load_per_core": steady, "mem_percent": {78, 79, 79}})
		if strings.ContainsAny(out, heights) {
			t.Errorf("%s: drew a trend:\n%s", name, out)
		}
	}
}

// Nor does it push the others to the right: the column starts after the longest value
// that draws something.
func TestAFigureThatDrawsNothingTakesNoPlace(t *testing.T) {
	page := memPage()
	page.Pairs[1].Value = "0.4 per core, over the last five minutes"
	out := renderTrends(t, page, Options{Screen: true, NoColor: true, Width: 60}, map[string][]float64{"load_per_core": {0.4, 0.4}})
	if got := lineOf(out, "mem"); got != "mem   79% of 16 GiB  ━━━━━━━━──" {
		t.Errorf("mem line = %q", got)
	}
}

// A reading that is no number is the lowest cell, and leaves the others where they are.
func TestAReadingThatIsNoNumberLeavesTheOthersTheirHeights(t *testing.T) {
	out := renderTrends(t, memPage(), Options{Screen: true, NoColor: true, Width: 60},
		map[string][]float64{"mem_percent": {50, math.NaN(), 100}, "load_per_core": {1, math.NaN(), 4}})
	if got := lineOf(out, "mem"); !strings.HasSuffix(got, "  ▄▁▇") {
		t.Errorf("mem line = %q", got)
	}
	if got := lineOf(out, "load"); !strings.HasSuffix(got, "  ▂▁▇") {
		t.Errorf("load line = %q", got)
	}
}

// A bar takes the colour of a line that warns or failed, which is the one to look at, and
// none of its own on a line that is well.
func TestABarHasTheColourOfALineThatIsNotWell(t *testing.T) {
	for grade, want := range map[view.Grade]string{
		view.GradeOK: theme.Subtle.Render("━━━━━━━━"), view.GradeWarn: theme.WarnText.Render("━━━━━━━━"), view.GradeFail: theme.BadText.Render("━━━━━━━━"),
	} {
		page := memPage()
		page.Pairs[0].Status = grade
		out := renderTrends(t, page, Options{Screen: true, Width: 60}, map[string][]float64{"mem_percent": {0, 100}})
		if !strings.Contains(out, want+theme.Faded.Render("──")+"  "+theme.Faded.Render("▁▇")) {
			t.Errorf("%s: the bar is not in its colour:\n%q", grade, out)
		}
	}
	page := memPage()
	page.Pairs[0].Status = "warn"
	if out := renderTrends(t, page, Options{Screen: true, NoColor: true, Width: 60}, nil); strings.Contains(out, "\x1b[") {
		t.Errorf("a page without colour has a sequence in it:\n%q", out)
	}
}

// The latest readings that fit, and none past the edge.
func TestOnlyTheLatestReadingsThatFitAreDrawn(t *testing.T) {
	series := make([]float64, 100)
	series[0], series[99] = 100, 100
	out := renderTrends(t, memPage(), Options{Screen: true, NoColor: true, Width: 41}, map[string][]float64{"mem_percent": series})
	if mem := lineOf(out, "mem"); !strings.HasSuffix(mem, "──  ▁▁▁▁▁▁▁▇") || len([]rune(mem)) != 41 {
		t.Errorf("mem line = %q (%d cells)", mem, len([]rune(mem)))
	}
}

// ASCII has no heights to draw a trend in, and two characters for a bar.
func TestAnASCIITileDrawsTheBarAlone(t *testing.T) {
	out := renderTrends(t, memPage(), Options{Screen: true, NoColor: true, ASCII: true, Width: 60},
		map[string][]float64{"mem_percent": {40, 80}, "load_per_core": {1, 4}})
	if got := lineOf(out, "mem"); got != "mem   79% of 16 GiB  ########.." {
		t.Errorf("mem line = %q", got)
	}
	if got := lineOf(out, "load"); got != "load  0.4 per core" {
		t.Errorf("load line = %q", got)
	}
}

// Nothing where it cannot say anything, or is not asked for: a pipe, a page, a line too
// narrow for a few cells, a masked line, a line of several, and a figure with no number.
func TestAFigureIsLeftOutWhereItSaysNothing(t *testing.T) {
	two := map[string][]float64{"mem_percent": {40, 80}}
	masked, numberless, several := memPage(), memPage(), memPage()
	masked.Redacted = []string{"mem"}
	numberless.Numbers = nil
	several.Pairs[0].Value = "79%\nof 16 GiB"
	for name, tc := range map[string]struct {
		v    view.View
		opts Options
	}{
		"a pipe":        {memPage(), Options{NoColor: true, Width: 60}},
		"too narrow":    {memPage(), Options{Screen: true, NoColor: true, Width: 24}},
		"a masked line": {masked, Options{Screen: true, NoColor: true, Width: 60}},
		"no number":     {numberless, Options{Screen: true, NoColor: true, Width: 60}},
		"several lines": {several, Options{Screen: true, NoColor: true, Width: 60}},
	} {
		if out := renderTrends(t, tc.v, tc.opts, two); strings.ContainsAny(out, heights+barsDrawn) {
			t.Errorf("%s drew something:\n%s", name, out)
		}
	}
	var page bytes.Buffer
	if err := Render(&page, memPage(), Options{Screen: true, NoColor: true, Width: 60, Trends: &Trends{Readings: two}}); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(page.String(), heights+barsDrawn) {
		t.Errorf("a page drew what a tile does:\n%s", page.String())
	}
}
