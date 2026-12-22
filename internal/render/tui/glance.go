package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A tile is read at a glance, in a box a third of the screen wide, and the page
// it opens on is where an answer is read whole: the capability returned one
// table, the page draws that same table, and the copy key reads what was
// returned. Only what the tile paints is changed, so what a tile does to a view
// is decided here, between the tile and the renderer, and not in the data.
//
// The table in a tile is fitted by the renderer's own layout in its tile mode
// (cli.Options.Tile), where the rules for what a box that size keeps and gives
// up live (cli.Fit). What is left here is what the dashboard decides about a
// view before it is drawn.

// glance is the answer the tile draws, as the tile draws it: with the sentence of
// an empty list made true of it (keyPromised), and without a `status` line that
// says nothing the rest of the tile does not (reading.restated). Only the painting
// leaves the line out. The page has it, and so does what y copies from there.
func (t tile) glance(selected bool) view.View {
	v := keyPromised(t, selected)
	kv, ok := v.(view.KeyValue)
	if !ok || !t.said().restated {
		return v
	}
	status := slices.IndexFunc(kv.Pairs, func(p view.Pair) bool { return textclean.Terminal(p.Key) == statusKey })
	if status < 0 {
		return v
	}
	kv.Pairs = slices.Concat(kv.Pairs[:status], kv.Pairs[status+1:])
	return kv
}

// glanceFlexMin is the least a value is cut to beside its key: narrower and the
// text in it is a stub nobody can read, which is no better than the value left
// whole for the box to wrap.
const glanceFlexMin = 10

// tileBody draws a tile's view at the width its box leaves for content, and no
// table row past most, which is as many as its box can show, with the trend of
// each figure a line names beside it where there is room (cli.Options.Trends).
func tileBody(v view.View, inner, most int, trend map[string][]float64) cli.Drawing {
	v = cutWhole(v)
	if kv, ok := v.(view.KeyValue); ok {
		// Cleaned before it is measured, because the renderer cleans what it draws
		// and a path whose escape sequences were zero cells wide to the measure
		// is longer than that once they are text.
		v = glanceKeyValue(view.MapStrings(kv, textclean.Terminal), inner)
	}
	opts := tileRenderOptions(inner, most)
	if len(trend) > 0 {
		opts.Trends = &cli.Trends{Readings: trend}
	}
	drawn, err := cli.Draw(v, opts)
	if err != nil {
		return cli.Drawing{}
	}
	return drawn
}

// cutWhole is v with no column of its tables asking to be read whole
// (view.Column.Whole): a tile is a glance, and the page it opens on is one key
// away and draws the column whole. A row that took the lines of a role's every
// grant in a box a few lines high would push the rows under it off the tile,
// which is a glance at fewer rows to save a value the page already gives.
func cutWhole(v view.View) view.View {
	switch t := v.(type) {
	case view.Table:
		if !slices.ContainsFunc(t.Columns, func(c view.Column) bool { return c.Whole }) {
			return t
		}
		t.Columns = slices.Clone(t.Columns)
		for i := range t.Columns {
			t.Columns[i].Whole = false
		}
		return t
	case view.Sections:
		t.Items = slices.Clone(t.Items)
		for i := range t.Items {
			t.Items[i].View = cutWhole(t.Items[i].View)
		}
		return t
	}
	return v
}

// tileRenderOptions is how a tile's view is drawn. Fill is for a line chart,
// which a tile draws at the grid's width whether its content wants it or not,
// so that the slack belongs to the content rather than to the space beside it;
// a table is never filled. most is a bound on the rows of a table, which every
// tile draws more than once a frame: a list of five hundred pods drew every row
// each time to show nine of them, which a held arrow key felt. Every row is
// still measured, so a column is as wide, and kept or dropped, as it would be
// with the whole table drawn.
func tileRenderOptions(inner, most int) cli.Options {
	return cli.Options{Format: cli.Pretty, Width: inner, Fill: true, Screen: true, Tile: true, MaxRows: most}
}

// glanceKeyValue keeps each value of a key/value tile to one line, cut the way
// its shape says (cli.ShapeOf): a path or a URL by its ends, an id in the
// middle, and anything else at the end of its last whole word, with an
// ellipsis. The box wrapped a value wider than itself over the lines under it,
// and a tile is cut at the lines its box holds, so a wrapped sentence cost the
// rows after it and could end on the tile's last line in the middle of a
// figure: `warn — pressure, 28.1 of`, with no denominator. The page that enter
// opens has the whole of it.
//
// Left as they are: a secret, which the renderer masks whatever its length; a
// value of several lines, which whoever wrote it laid out; and a log position,
// whose end is digits that would read as another position.
func glanceKeyValue(v view.View, inner int) view.View {
	kv, ok := v.(view.KeyValue)
	if !ok {
		return v
	}
	key := 0
	for _, p := range kv.Pairs {
		key = max(key, lipgloss.Width(p.Key))
	}
	beside, room := inner-key-2, cli.ValueRoom(key+2, inner)
	pairs := slices.Clone(kv.Pairs)
	changed := false
	for i, p := range pairs {
		if slices.Contains(kv.Redacted, p.Key) || strings.Contains(p.Value, "\n") || cli.LogPosition(p.Value) {
			continue
		}
		shape := cli.ShapeOf(view.Column{}, p.Value)
		switch {
		// Beside its key whatever the room, as it always was: a path's end
		// is what names it, and that end is on the key's own line.
		case shape == cli.ShapePath || shape == cli.ShapeURL:
			if beside >= glanceFlexMin && lipgloss.Width(p.Value) > beside {
				pairs[i].Value, changed = cli.Shorten(p.Value, beside, shape, false), true
			}
		case room >= glanceFlexMin && lipgloss.Width(p.Value) > room:
			pairs[i].Value, changed = cli.Shorten(p.Value, room, shape, false), true
		}
	}
	if !changed {
		return v
	}
	kv.Pairs = pairs
	return kv
}
