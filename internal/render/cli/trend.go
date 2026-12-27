package cli

import (
	"math"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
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

// minTrend is the fewest cells a trend or a bar is drawn in beside a line. Two
// readings already draw a trend, but a line with room for only two or three cuts
// every one to its last moments, which says up or down and nothing about whether
// it is climbing.
const minTrend = 4

// trendGap is the space between a value and what is drawn after it, and between
// its bar and its trend.
const trendGap = 2

// figureLine is a line of a page that names its figure (view.Pair.Figure).
type figureLine struct {
	at       int
	number   float64
	share    bool
	readings []float64
}

// figuresOf is what each line of a tile draws after its value, by the line's
// index, and the cell all of it starts at: one column, after the longest value
// that draws something, so it reads down the page and compares. Nothing for a
// page that has none to draw.
//
// **How full, and then how it moved.** They are two questions, and a trend
// answers the second alone: the heights of a disk that stays at 66% are a flat
// row of cells, which is a picture of nothing, and under another such row a slab
// that looks like something used up. So a share (a figure named `_percent`)
// draws its bar, from the first answer on, in the colour of a line that warns or
// failed; and its trend after that, where the tile is wide enough for both. Any
// other figure has no whole to be a part of, and draws its trend alone.
//
// A trend is drawn only of a figure that moved, among the latest readings that
// fit. On a screen only: it is a picture of numbers a person already has, and a
// pipe gets the numbers. On a tile only, where one line is all a figure has: a
// page has the room to say more in words.
func figuresOf(kv view.KeyValue, keyCol int, st styles, series map[string][]float64) (int, map[int]string) {
	if !st.screen || !st.tile || st.width <= 0 {
		return 0, nil
	}
	var lines []figureLine
	valueCol, shares := 0, false
	for i, p := range kv.Pairs {
		number, named := kv.Numbers[p.Figure]
		if p.Figure == "" || !named || math.IsNaN(number) || strings.Contains(p.Value, "\n") {
			continue
		}
		f := figureLine{at: i, number: number, share: strings.HasSuffix(p.Figure, "_percent"), readings: series[p.Figure]}
		if !f.share && f.trend(st.glyphs.levels) == "" {
			continue
		}
		lines = append(lines, f)
		valueCol, shares = max(valueCol, measure.Width(p.Value)), shares || f.share
	}
	at := keyCol + valueCol + trendGap
	room := st.width - at
	if len(lines) == 0 || room < minTrend {
		return 0, nil
	}
	bar, trend := 0, room
	if shares {
		bar = min(room, usageBarWidth)
		trend = room - bar - trendGap
	}
	out := make(map[int]string, len(lines))
	for _, f := range lines {
		if drawn := f.draw(bar, trend, room, st, st.barStyle(kv.Grade(f.at))); drawn != "" {
			out[f.at] = drawn
		}
	}
	return at, out
}

// draw is the figure's bar in bar cells and its trend in the trend cells after
// it, the fainter of the two: heights are solid cells beside a thin line, and in
// one grey the past would be read before the present. Where the bars of a page leave no room for a second column, a figure that
// has no bar has the first one, all of its room, to itself.
func (f figureLine) draw(bar, trend, room int, st styles, style lipgloss.Style) string {
	before := ""
	switch {
	case f.share:
		full, rest := barOf(f.number, bar, st.glyphs)
		before = style.Render(full) + st.faint.Render(rest)
		if trend < minTrend {
			return before
		}
	case trend < minTrend:
		bar, trend = 0, room
	}
	f.readings = f.readings[max(len(f.readings)-trend, 0):]
	moved := f.trend(st.glyphs.levels)
	if moved == "" {
		return before
	}
	if bar > 0 {
		before += strings.Repeat(" ", bar+trendGap-measure.Width(before))
	}
	return before + st.faint.Render(moved)
}

// barStyle is the colour of the bar of a line graded g: of the grade when
// it is one to look at, and no colour of its own otherwise. A dashboard is green
// all over when nothing is wrong, and a bar is a louder green than a word.
func (st styles) barStyle(g view.Grade) lipgloss.Style {
	if st.color && (g == view.GradeWarn || g == view.GradeFail) {
		return theme.Grade(g)
	}
	return *st.muted
}

// trend is one glyph per reading, its height the reading's place on the scale. A
// share is placed between 0 and 100, so that 79% stands as high in every tile.
// Anything else is placed between zero and the largest reading of the window, the
// one honest autoscale (prettyBars says why), and the lowest reading when one is
// under zero.
//
// Nothing where the figure did not move by half the step from one height to the
// next: its line has said where it is. On a scale that ends at the largest reading
// that is the top, and a row of the highest cells beside "31.3 GiB used" reads as
// used up. The heights alone cannot tell: a share that wavers between two of them
// would draw a step for one percent.
func (f figureLine) trend(levels []string) string {
	if len(levels) == 0 {
		return ""
	}
	lo, hi := 0.0, 100.0
	if !f.share {
		hi = 0
		for _, r := range f.readings {
			if !math.IsNaN(r) {
				lo, hi = min(lo, r), max(hi, r)
			}
		}
	}
	step := (hi - lo) / float64(len(levels))
	var b strings.Builder
	least, most := hi, lo
	for _, r := range f.readings {
		height := 1
		if step > 0 && !math.IsNaN(r) {
			r = min(max(r, lo), hi)
			least, most = min(least, r), max(most, r)
			height = max(int(math.Round((r-lo)/step)), 1)
		}
		b.WriteString(levels[height-1])
	}
	if step > 0 && most-least >= step/2 {
		return b.String()
	}
	return ""
}
