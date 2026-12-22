package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// tileDrawing is a tile's body as lines, with what they were drawn from and where
// in them each line and row of it is: what a cut leaves out is counted on both.
type tileDrawing struct {
	lines []string
	// view is the answer as the tile drew it, nil for a tile that draws a sentence
	// or an error in its place.
	view  view.View
	marks []cli.Mark
	// most is the bound its lists were drawn under (tileRenderOptions).
	most int
}

// within is the lines a box with room for so many holds: all of them, or the first
// and how much is left out (cut).
func (d tileDrawing) within(t tile, room int) []string {
	if len(d.lines) <= room {
		return d.lines
	}
	d = d.countedOnce()
	shown := min(max(room-1, 0), len(d.lines))
	return append(d.lines[:shown:shown], d.cut(t, shown))
}

// countedOnce is a drawing that is cut, without the line in which a list says how
// much of it was sent, `15 of 540 rows`. The cut says it as well, `… 525 more`, and
// says it at every height, so of the two it is the one that stays, and a warning of
// the list has the line the other had.
//
// A listing that goes on and does not say of how many keeps its line, `more rows
// after deploy-04`: with every row drawn the cut has none to count, and counts the
// lines under it. So does a list in a page of parts, where the cut counts lines.
func (d tileDrawing) countedOnce() tileDrawing {
	list, ok := d.view.(view.Table)
	at := slices.IndexFunc(d.marks, func(m cli.Mark) bool { return m.Row == cli.CountRow })
	if !ok || at < 0 || list.Total <= len(list.Rows) {
		return d
	}
	count := d.marks[at]
	d.lines = slices.Concat(d.lines[:count.Line], d.lines[count.Line+count.Lines:])
	d.marks = slices.Concat(d.marks[:at], d.marks[at+1:])
	for i := range d.marks[at:] {
		d.marks[at+i].Line -= count.Lines
	}
	return d
}

// cut is the last line of a tile whose box holds the first shown lines of it and
// this one: how much is left out, and the worst of what that says, `… 18 more · 2
// failed`. It is what a person cannot get elsewhere. The dot and the border say
// that something in the answer is wrong, and this says whether it is under the
// cut; enter, which opens the rest, is in the footer.
//
// Rows for a list, the ones it says it has and did not send among them, and lines
// for anything else. The worst is said in its own word, counted as the facts of
// the answer count it, and where what is hidden is wrong in several ways only the
// worst is named. An answer that is no longer current is all muted, as the lines
// above are.
func (d tileDrawing) cut(t tile, shown int) string {
	left := d.leftOut(shown)
	more := fmt.Sprintf("… %d more", left.count)
	if left.goesOn {
		more = fmt.Sprintf("… %d+ more", left.count)
	}
	var worst fact
	hidden := 0
	for _, f := range t.said().facts {
		n := left.of(f)
		switch {
		case f.grade < gradeWarn || n == 0:
		case f.grade > worst.grade:
			worst, hidden = f, n
		case f.grade == worst.grade && strings.EqualFold(f.word, worst.word):
			hidden += n
		}
	}
	if hidden == 0 {
		return theme.Subtle.Render(more)
	}
	more += " · "
	words := fmt.Sprintf("%d %s", hidden, worst.word)
	if t.kept != nil {
		return theme.Subtle.Render(more + words)
	}
	return theme.Subtle.Render(more) + theme.Grade(worst.grade.kind()).Render(words)
}

// leftOut is what a cut leaves out of a drawing.
type leftOut struct {
	// count is how many rows or lines, and goesOn says there are more than anybody
	// counted: a listing that stops short and does not say of how many.
	count  int
	goesOn bool
	// spans are the numbers of the lines and rows that are not drawn, each from its
	// first up to its second (fact.at).
	spans [][2]int
}

// leftOut is what a cut after the first shown lines leaves out.
func (d tileDrawing) leftOut(shown int) leftOut {
	c := cutWalk{marks: d.marks, shown: shown}
	if d.view != nil {
		c.answer(d.view)
	}
	out := leftOut{count: len(d.lines) - shown + c.unwritten, spans: c.spans}
	if list, ok := d.view.(view.Table); ok {
		if rows := max(list.Total, len(list.Rows)) - c.rows; rows > 0 {
			out.count = rows
			out.goesOn = list.Total <= len(list.Rows) && list.Page != nil && list.Page.Next != ""
		}
	}
	return out
}

// of is how many of what f stands for are left out: the lines and rows of it that
// are, and where that is all of them everything it counts, which for a line that
// says two calls wait is two.
func (l leftOut) of(f fact) int {
	n := 0
	for _, at := range f.at {
		for _, s := range l.spans {
			if at >= s[0] && at < s[1] {
				n++
				break
			}
		}
	}
	if n == len(f.at) && n > 0 {
		return f.count
	}
	return n
}

// cutWalk reads an answer beside the marks its drawing left, which are in the
// order the answer is drawn in, and numbers its lines and rows as factWalk does.
type cutWalk struct {
	marks []cli.Mark
	shown int
	// next is the number of the next line or row, and rows how many rows of tables
	// are above the cut.
	next, rows int
	// unwritten is how many rows were never drawn, past the bound a tile puts on
	// each table (cli.Options.MaxRows).
	unwritten int
	spans     [][2]int
}

func (c *cutWalk) answer(v view.View) {
	switch v := v.(type) {
	case view.KeyValue:
		c.items(len(v.Pairs), 0)
	case view.Table:
		c.pass(cli.HeadingRow)
		written, above := c.items(len(v.Rows), 0)
		c.pass(cli.CountRow)
		c.rows += above
		if written < len(v.Rows) {
			c.unwritten += max(v.Total, len(v.Rows)) - written
		}
	case view.Sections:
		for _, s := range v.Items {
			if s.View != nil {
				c.answer(s.View)
			}
		}
	}
	if len(view.WarningsOf(v)) > 0 {
		c.items(1, cli.WarningsRow)
	}
}

// pass takes the mark of a line that is no line or row of the answer, where it is
// the next one.
func (c *cutWalk) pass(row int) {
	if len(c.marks) > 0 && c.marks[0].Row == row {
		c.marks = c.marks[1:]
	}
}

// items takes the marks of the next n lines or rows, the first of them marked as
// row first, and says how many were drawn at all and how many of those above the
// cut. One the cut goes through is above it: its first line is what names it.
func (c *cutWalk) items(n, first int) (written, above int) {
	for written < n && len(c.marks) > 0 && c.marks[0].Row == first+written {
		if c.marks[0].Line < c.shown {
			above++
		}
		c.marks = c.marks[1:]
		written++
	}
	if above < n {
		c.spans = append(c.spans, [2]int{c.next + above, c.next + n})
	}
	c.next += n
	return written, above
}
