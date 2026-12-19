package cli

import (
	"math"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Trends are the readings a host kept of a page's figures (Options.Trends).
type Trends struct {
	// Readings are each figure's, by its name (view.Pair.Figure), oldest
	// first.
	Readings map[string][]float64
}

func (t *Trends) readings() map[string][]float64 {
	if t == nil {
		return nil
	}
	return t.Readings
}

// minTrend is the fewest cells a trend is drawn in. Two readings already draw
// one, but a line with room for only two or three cuts every trend to its last
// moments, which says up or down and nothing about whether it is climbing.
const minTrend = 4

// trendGap is the space between a value and its trend.
const trendGap = 2

// trendsOf is the trend each line of kv draws, by the line's index, and the
// cell the trends start at: one column, after the longest value that draws
// one, so they read down the page and compare. Nothing for a page that has
// none to draw.
//
// A line draws one when it names a figure (view.Pair.Figure), the host has two
// readings or more of that figure, the value is one line and the trend has
// minTrend cells after it at the width the page has. As many of the latest
// readings are drawn as fit. On a screen only, and not in ASCII, which has no
// glyphs for eight heights: a trend is a picture of numbers a person already
// has, and a pipe gets the numbers.
func trendsOf(kv view.KeyValue, keyCol int, st styles, series map[string][]float64) (int, map[int]string) {
	if !st.screen || st.width <= 0 || len(st.glyphs.levels) == 0 || len(series) == 0 {
		return 0, nil
	}
	valueCol := 0
	var drawn []int
	for i, p := range kv.Pairs {
		if p.Figure == "" || len(series[p.Figure]) < 2 || strings.Contains(p.Value, "\n") {
			continue
		}
		valueCol = max(valueCol, lipgloss.Width(p.Value))
		drawn = append(drawn, i)
	}
	at := keyCol + valueCol + trendGap
	room := st.width - at
	if len(drawn) == 0 || room < minTrend {
		return 0, nil
	}
	out := make(map[int]string, len(drawn))
	for _, i := range drawn {
		p := kv.Pairs[i]
		readings := series[p.Figure]
		readings = readings[max(len(readings)-room, 0):]
		out[i] = sparkline(readings, strings.HasSuffix(p.Figure, "_percent"), st.glyphs.levels)
	}
	return at, out
}

// sparkline is one glyph per reading, its height the reading's place on the
// scale. A share (share is true: a figure named `_percent`) is placed between 0
// and 100, so that 79% stands as high in every tile and a steady 79% is a flat
// line high up rather than noise stretched to fill the box. Anything else is
// placed between zero and the largest reading of the window, the one honest
// autoscale (prettyBars says why), and the lowest reading when one is under
// zero.
func sparkline(readings []float64, share bool, levels []string) string {
	lo, hi := 0.0, 100.0
	if !share {
		hi = 0
		for _, r := range readings {
			lo, hi = min(lo, r), max(hi, r)
		}
	}
	top := len(levels) - 1
	var b strings.Builder
	for _, r := range readings {
		level := 0
		if hi > lo && !math.IsNaN(r) {
			level = int(math.Round((min(max(r, lo), hi) - lo) / (hi - lo) * float64(top)))
		}
		b.WriteString(levels[level])
	}
	return b.String()
}
