package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The grid has no border. Its heading is the column names in capitals, which
// is what says it is a heading where there is no colour, and its columns are
// parted by two cells of space and nothing else.
//
// A border cost three cells a column and one more, which at eighty columns is
// what sent `rta agent log`'s sixty-six cells of content to a block a row. A
// pane in the TUI is a box already, and a box in a box is two lines saying
// where one edge is. A box only for a table of a few columns would be a
// cliff: one column more and the same listing changed its look.

// segment is a run of a grid's line drawn in one style.
type segment struct {
	text  string
	style lipgloss.Style
}

// grid is a table laid out to be drawn as one: what is worked out once from the
// whole of it, and every row is drawn from.
type grid struct {
	t     view.Table
	plan  Plan
	st    styles
	cells [][]string
	cut   *cuts
	band  int

	gap   segment
	blank string
	// What a line is built in. A segment carries a whole style, which is a good
	// deal to copy, so every line of the grid reuses one slice and the cells of a
	// row are not each given a slice of their own to be thrown away.
	segs []segment
	// verdicts is what is left to colour of each status cell's verdict, line by
	// line.
	verdicts []string
}

// drawGrid draws t as plan lays it out. highlight is the 1-based row the
// cursor is on, or 0.
func drawGrid(w io.Writer, t view.Table, plan Plan, st styles, highlight int, sorted SortMark) error {
	cells := t.Rows
	if plan.Bars {
		cells, _ = usageBars(t, st.glyphs)
	}
	// Every row was measured to size the columns, and a bar's number is padded
	// to the widest of them, so the cells above are every row's; what is drawn,
	// styled and cut is the first of them only, which is the whole of what a
	// bound is for (Options.MaxRows).
	cells = cells[:st.drawnRows(len(cells))]
	widths := make([]int, len(t.Columns))
	cols := make([]int, len(plan.Cols))
	for n, c := range plan.Cols {
		widths[c.Index], cols[n] = c.Width, c.Index
	}
	span := spanOf(cols, widths, plan.Lead)
	// The band of the cursor's row runs the width of the screen, so that it
	// reads as one row and not as a run of highlighted words; across the grid
	// alone where there is no width, or where the grid is wider than it.
	band := max(st.width, span)
	top := st.rec.line()

	g := &grid{
		t: t, plan: plan, st: st, cells: cells, band: band,
		// Told apart among the rows that are drawn, which are the ones there are to
		// mistake for each other.
		cut: newCuts(t, cells, st.ascii),
		gap: segment{text: strings.Repeat(" ", columnGap)}, blank: strings.Repeat(" ", plan.Lead),
		segs: make([]segment, 0, 1+3*len(plan.Cols)), verdicts: verdictSlots(t, plan, st),
	}
	head := append(g.segs, segment{text: g.blank})
	for n, c := range plan.Cols {
		if n > 0 {
			head = append(head, g.gap)
		}
		// Cut to the column where a tile gave it less than the heading says: a
		// page's floors are never under one, so there it is the heading whole.
		name := Shorten(heading(t.Columns[c.Index], sorted, st.glyphs), c.Width, ShapeEnd, st.ascii)
		style := *st.header
		if sorted.Column != "" && t.Columns[c.Index].Name == sorted.Column {
			style = *st.key
		}
		head = aligned(head, name, c, style, len(name))
	}
	if _, err := fmt.Fprintln(w, st.line(head, false, band)); err != nil {
		return err
	}
	if len(cells) > 0 {
		st.rec.mark(st.section, HeadingRow, top)
	}

	drawn := make([][][]string, len(cells))
	several := false
	for r := range cells {
		drawn[r] = g.lines(r)
		several = several || slices.ContainsFunc(drawn[r], func(lines []string) bool { return len(lines) > 1 })
	}
	// A rule between the rows when any of them takes more than one line.
	//
	// A grid draws no line between rows, so the second line of a cell is the
	// first line of nothing else only by the blank cells beside it, and in a
	// listing of descriptions or notes a person reads "thing" under a row's
	// blank key as a row of its own. Rules put the lines inside the row they
	// belong to. The alternative, a mark in place of the break, would turn
	// `rta grant roles`, which lists one grant per line of a role's cell on
	// purpose ("every line of each"), into a run of text wrapped inside it.
	// Left off for a grid with none, which keeps the compact grid every
	// listing has, and never under the heading, whose capitals already part
	// it from the rows.
	rule := strings.Repeat(" ", plan.Lead) + st.faint.Render(strings.Repeat(st.glyphs.rule, span-plan.Lead))
	for r := range drawn {
		if r > 0 && several {
			if _, err := fmt.Fprintln(w, rule); err != nil {
				return err
			}
		}
		if err := g.row(w, r, drawn[r], r == highlight-1); err != nil {
			return err
		}
	}
	if st.steered {
		st.rec.keep(part{section: st.section, rows: len(cells), draw: func(rec *recorder, r int) error {
			alone := *g
			alone.st.rec = rec
			return alone.row(rec, r, g.lines(r), true)
		}})
	}
	return nil
}

// lines is the cells of row r, each as the lines it is drawn on in its column.
func (g *grid) lines(r int) [][]string {
	out := make([][]string, len(g.plan.Cols))
	for n, c := range g.plan.Cols {
		out[n] = g.st.cellLines(g.cells[r][c.Index], c.Width, c.Index, g.cut)
	}
	return out
}

// row draws row r, its cells as lines says and in the band where the cursor is on
// it, and marks where it is.
func (g *grid) row(w io.Writer, r int, lines [][]string, marked bool) error {
	t, plan, st := g.t, g.plan, &g.st
	height := 1
	for _, cell := range lines {
		height = max(height, len(cell))
	}
	for n, c := range plan.Cols {
		if g.verdicts != nil && t.Columns[c.Index].Kind == view.KindStatus {
			g.verdicts[n] = st.verdictOf(t.Rows[r][c.Index])
		}
	}
	first := st.rec.line()
	for l := range height {
		lead := g.blank
		// The marker as well as the band: a band is colour, which NO_COLOR
		// and --no-color leave as nothing at all, and the cursor is the one
		// thing on the screen a person is steering. On the row's first line
		// only, where a list's cursor is looked for.
		if marked && l == 0 && plan.Lead > 0 {
			lead = pad(st.glyphs.marker, plan.Lead)
		}
		segs := append(g.segs[:0], segment{text: lead})
		for n, c := range plan.Cols {
			if n > 0 {
				segs = append(segs, g.gap)
			}
			text := ""
			if l < len(lines[n]) {
				text = lines[n][l]
			}
			if text == nothingHere {
				text = st.glyphs.nothing
			}
			styled := len(text)
			if st.color && t.Columns[c.Index].Kind == view.KindStatus {
				var painted string
				painted, g.verdicts[n] = st.verdictOnLine(text, g.verdicts[n])
				styled = len(painted)
			}
			segs = aligned(segs, text, c, st.cellStyle(t, r, c.Index), styled)
		}
		if _, err := fmt.Fprintln(w, st.line(segs, marked && st.color, g.band)); err != nil {
			return err
		}
	}
	st.rec.mark(st.section, r, first)
	return nil
}

// aligned is segs with text in a column of c's width added to them, set flush
// right for a figure and flush left for the rest, as the segments it is drawn
// in: the first styled bytes of the text in style, the rest of it and the
// padding in none, so that a coloured cell does not colour the space beside it.
//
// The text is split here and not handed over as segments, which would be copied
// on the way for every cell of every grid, coloured or not (drawGrid).
func aligned(segs []segment, text string, c PlacedColumn, style lipgloss.Style, styled int) []segment {
	fill := segment{text: strings.Repeat(" ", max(c.Width-measure.Width(text), 0))}
	if c.Right {
		segs = append(segs, fill)
	}
	segs = append(segs, segment{text: text[:styled], style: style})
	if styled < len(text) {
		segs = append(segs, segment{text: text[styled:]})
	}
	if c.Right {
		return segs
	}
	return append(segs, fill)
}

// line joins segs into one line of the grid. A line in the band is padded to
// the band's width and drawn on it, every segment in its own style; any other
// line ends at its last character, since spaces after it are noise to a
// selection, to a diff and to whatever reads a pipe.
func (st styles) line(segs []segment, banded bool, band int) string {
	if !banded {
		for len(segs) > 0 && strings.TrimRight(segs[len(segs)-1].text, " ") == "" {
			segs = segs[:len(segs)-1]
		}
		if len(segs) > 0 {
			segs[len(segs)-1].text = strings.TrimRight(segs[len(segs)-1].text, " ")
		}
	}
	var b strings.Builder
	n := 0
	for _, s := range segs {
		n += measure.Width(s.text)
		switch {
		case banded:
			b.WriteString(s.style.Background(theme.Faint).Render(s.text))
		case st.color && s.text != "":
			b.WriteString(s.style.Render(s.text))
		default:
			b.WriteString(s.text)
		}
	}
	if banded && n < band {
		b.WriteString(lipgloss.NewStyle().Background(theme.Faint).Render(strings.Repeat(" ", band-n)))
	}
	return b.String()
}

// cellStyle is how the cell of t at row and col is coloured: a status and a usage by
// their grade (view.Table.Grade), a status on the verdict of its text alone
// (styles.verdictOnLine), and an id muted, since it is what a
// program keys the row on and the words beside it are what a person reads. The mark of a
// cell with nothing in it is muted too, so that a column of few values shows those.
// Nothing without colour.
func (st styles) cellStyle(t view.Table, row, col int) lipgloss.Style {
	if !st.color {
		return theme.Plain
	}
	switch c := t.Columns[col]; {
	case NoValue(t.Rows[row][col]):
		return *st.muted
	case c.Kind == view.KindStatus, c.Kind == view.KindUsage:
		return theme.CellStyle(t, row, col)
	case c.Role == view.RoleID:
		return *st.muted
	}
	return lipgloss.NewStyle()
}

// cellLines is a cell of a column drawn in width cells: wrapped onto as many
// lines as it takes where its column wraps (styles.wraps), its own lines kept
// where they were asked for (styles.lines), or cut to one beside the others of
// its column (cuts), its line breaks already joined (rowsAsDrawn).
func (st styles) cellLines(cell string, width, column int, cut *cuts) []string {
	if !st.lines && !st.wraps(cut.columns[column]) {
		return []string{cut.cell(column, cell, width)}
	}
	return WrapCell(cell, width)
}

// WrapCell breaks a cell into lines of at most width cells: at its own line
// breaks, then at spaces, then, for a word longer than the line, after a
// separator late in it or at the edge (breakToken).
//
// Not wrap(), which leaves a line alone under minWrap: a column is as narrow
// as its floor says, and a value that ran past its column ran into the next.
// A hyphen is not a place to break, for wrap's reason: an advisory ID and a URL
// broken at one are a line nobody can copy.
func WrapCell(cell string, width int) []string {
	if width <= 0 {
		return strings.Split(cell, "\n")
	}
	shield, restore := hyphenShield(cell)
	var out []string
	for _, line := range strings.Split(cell, "\n") {
		if measure.Width(line) <= width {
			out = append(out, line)
			continue
		}
		for _, l := range hardBreakOverlong(measure.Wordwrap(shield(line), width, ""), width) {
			out = append(out, strings.TrimRight(restore(l), " "))
		}
	}
	return out
}
