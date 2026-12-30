package tui

import (
	"bytes"
	"strings"
	"sync/atomic"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// tileDrawings is what a tile's answer has been drawn as, kept with the answer
// (returned.drawings) so that it is drawn when it arrives and not at every paint.
//
// A paint draws each tile up to three times: for how tall it is, for the
// lines the screen has to spare, and to show it. An arrow key lays the canvas out
// twice, once to scroll and once to paint. Every one of them measured every row
// of every list on the dashboard, to show again what the last paint showed.
//
// **It belongs to the answer and not to the tile or the screen.** The answer is
// what a drawing is made from, it never changes once it is here, and it is
// replaced as one thing: its drawings are dropped with it by being its own, and
// no code has to remember to drop them. A copy of the model shares it with the
// one it was copied from, which is safe since equal ways of drawing one answer
// give the same lines. What else a drawing depends on is in drawnAs, and the
// colours are in palette.
type tileDrawings struct {
	// palette is the palette the kept ones are drawn in (theme.Generation).
	palette int
	kept    map[drawnAs]tileDrawing
}

// drawnAs is every way one answer is drawn differently, but for its colours and
// how many rows of a list it has (tileDrawing.most). Whatever a tile comes to draw
// of an answer by something new goes in here, or the tile goes on showing what it
// was before that changed.
type drawnAs struct {
	inner int
	// dim is an answer that is no longer current (tile.kept), and paused an error
	// whose tile has stopped asking (pausedAs).
	dim, paused bool
	// empty is the sentence of an empty list, which is not the same on the tile that
	// is selected as on one that is not (keyPromised).
	empty string
	// count is how the terminal counts cells (measure.Method), which it says once the
	// first tiles are drawn.
	count ansi.Method
}

// drawingsKept is how many drawings of one answer are kept: the two a selected
// empty list has, for each of two tiles that show one answer at two widths. They
// pile up only while a window is dragged through its sizes, and the next paint
// draws again whichever of them it needs.
const drawingsKept = 4

// answersDrawn is how many times an answer has been drawn for a tile, which is
// what a test counts the cost of a paint by.
var answersDrawn atomic.Int64

// drawTile is a tile's body at width, with what a cut made in it is counted by
// (tileDrawing.cut): the answer it holds, or what it says while it has none.
//
// selected matters to one sentence (keyPromised). A tile's height is read off it
// unselected, which is the longer of the two, so selecting a tile never asks for
// lines it was not given.
func drawTile(t tile, width int, selected bool, most int) tileDrawing {
	inner := width - 4
	if t.onDemand {
		return tileDrawing{lines: t.offered(inner), inner: inner}
	}
	if t.kept == nil && t.err == nil && t.view == nil {
		return tileDrawing{lines: strings.Split(theme.Subtle.Render(t.waitsFor(inner)), "\n"), inner: inner}
	}
	// At the most the screen could ask for, so that a box given more lines by the
	// next paint is cut from what is here.
	most = max(most, t.room)
	if t.drawings == nil {
		return drawAnswer(t, inner, selected, most)
	}
	as := drawnAs{inner: inner, dim: t.kept != nil, paused: t.paused(), count: measure.Method()}
	if list, ok := keyPromised(t.current(), selected).(view.Table); ok && len(list.Rows) == 0 {
		as.empty = list.Empty
	}
	if now := theme.Generation(); t.drawings.palette != now {
		t.drawings.palette = now
		clear(t.drawings.kept)
	}
	if drawn, ok := t.drawings.kept[as]; ok && drawn.most >= most {
		return drawn
	}
	if t.drawings.kept == nil {
		t.drawings.kept = map[drawnAs]tileDrawing{}
	}
	if len(t.drawings.kept) >= drawingsKept {
		clear(t.drawings.kept)
	}
	drawn := drawAnswer(t, inner, selected, most)
	t.drawings.kept[as] = drawn
	return drawn
}

// current is the tile holding the answer it is drawn from in the place of its
// latest one, where those are not the same (keepAnswer).
func (t tile) current() tile {
	if t.kept != nil {
		t.view = t.kept.view
	}
	return t
}

// drawAnswer draws the answer a tile holds, with no row of a list past most.
func drawAnswer(t tile, inner int, selected bool, most int) tileDrawing {
	answersDrawn.Add(1)
	drawn := tileDrawing{inner: inner, most: most}
	body := ""
	now := t.current()
	switch say, quiet := quietSentence(t); {
	case now.view != nil:
		drawn.view = now.glance(selected)
		answer := tileBody(drawn.view, inner, most, t.trend)
		body, drawn.marks = answer.Text, answer.Marks
	case quiet:
		body = theme.Subtle.Render(measure.Wordwrap(say, max(inner, 1), ""))
	default:
		var buf bytes.Buffer
		_ = cli.RenderError(&buf, pausedAs(t), cli.Options{Format: cli.Pretty, Width: inner, ASCII: spelledOut(), Spell: spelledOut()})
		body = buf.String()
	}
	if t.kept != nil {
		// What the tile last had, as a tile that has lost touch with its source
		// draws it: every colour off, so that an old green is not read as a current
		// one, and the panel's border says when it was current, or whose it is.
		body = dimmed(body)
	}
	drawn.lines = strings.Split(strings.TrimRight(body, "\n"), "\n")
	return drawn
}
