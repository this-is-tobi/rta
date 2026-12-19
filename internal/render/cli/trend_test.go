package cli

import (
	"bytes"
	"strings"
	"testing"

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

func renderTrends(t *testing.T, v view.View, opts Options) string {
	t.Helper()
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

// A share is drawn against its full end, so 50% sits half way up whatever the
// window holds, and two tiles of one figure compare.
func TestAShareIsDrawnAgainstItsFullEnd(t *testing.T) {
	out := renderTrends(t, memPage(), Options{Screen: true, NoColor: true, Width: 60,
		Trends: &Trends{Readings: map[string][]float64{"mem_percent": {0, 50, 100}}}})
	if !strings.HasSuffix(lineOf(out, "mem"), "79% of 16 GiB  ▁▅█") {
		t.Errorf("mem line = %q", lineOf(out, "mem"))
	}
}

// Any other figure has no full end, so it is drawn against the largest of
// its window, from zero: the bar chart's rule, which keeps a flat line flat.
func TestAnyOtherFigureIsDrawnFromZeroToItsLargest(t *testing.T) {
	out := renderTrends(t, memPage(), Options{Screen: true, NoColor: true, Width: 60,
		Trends: &Trends{Readings: map[string][]float64{"load_per_core": {1, 2, 4}, "mem_percent": {40, 41}}}})
	if !strings.HasSuffix(lineOf(out, "load"), "▃▅█") {
		t.Errorf("load line = %q", lineOf(out, "load"))
	}
}

// The trends of a page start in one column, after the longest value that has
// one, so they read as a column and compare.
func TestTrendsLineUp(t *testing.T) {
	out := renderTrends(t, memPage(), Options{Screen: true, NoColor: true, Width: 60,
		Trends: &Trends{Readings: map[string][]float64{"load_per_core": {1, 2}, "mem_percent": {40, 41}}}})
	mem, load := lineOf(out, "mem"), lineOf(out, "load")
	at := func(l string) int { return len([]rune(l)) - 2 }
	if mem == "" || load == "" || at(mem) != at(load) {
		t.Errorf("trends do not line up:\n%s", out)
	}
	if strings.ContainsAny(lineOf(out, "host"), "▁▂▃▄▅▆▇█") {
		t.Errorf("a line without a figure drew a trend:\n%s", out)
	}
}

// The latest readings that fit, and none past the edge.
func TestOnlyTheLatestReadingsThatFitAreDrawn(t *testing.T) {
	series := make([]float64, 100)
	for i := range series {
		series[i] = 0
	}
	series[99] = 100
	out := renderTrends(t, memPage(), Options{Screen: true, NoColor: true, Width: 34,
		Trends: &Trends{Readings: map[string][]float64{"mem_percent": series}}})
	mem := lineOf(out, "mem")
	if !strings.HasSuffix(mem, "▁▁▁▁▁▁▁█") || len([]rune(mem)) > 34 {
		t.Errorf("mem line = %q (%d cells)", mem, len([]rune(mem)))
	}
}

// No trend where it cannot say anything, or cannot be drawn: a pipe, ASCII, a
// single reading, a line too narrow for a few of them, and a masked line.
func TestATrendIsLeftOutWhereItSaysNothing(t *testing.T) {
	two := map[string][]float64{"mem_percent": {40, 80}}
	masked := memPage()
	masked.Redacted = []string{"mem"}
	for name, tc := range map[string]struct {
		v    view.View
		opts Options
	}{
		"a pipe":           {memPage(), Options{NoColor: true, Width: 60, Trends: &Trends{Readings: two}}},
		"ascii":            {memPage(), Options{Screen: true, NoColor: true, ASCII: true, Width: 60, Trends: &Trends{Readings: two}}},
		"one reading":      {memPage(), Options{Screen: true, NoColor: true, Width: 60, Trends: &Trends{Readings: map[string][]float64{"mem_percent": {40}}}}},
		"too narrow":       {memPage(), Options{Screen: true, NoColor: true, Width: 24, Trends: &Trends{Readings: two}}},
		"a masked line":    {masked, Options{Screen: true, NoColor: true, Width: 60, Trends: &Trends{Readings: two}}},
		"no figure stated": {memPage(), Options{Screen: true, NoColor: true, Width: 60, Trends: &Trends{Readings: map[string][]float64{"other": {1, 2}}}}},
	} {
		if out := renderTrends(t, tc.v, tc.opts); strings.ContainsAny(out, "▁▂▃▄▅▆▇█") {
			t.Errorf("%s drew a trend:\n%s", name, out)
		}
	}
}
