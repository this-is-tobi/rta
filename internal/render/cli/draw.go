package cli

import (
	"bytes"
	"io"

	"github.com/this-is-tobi/rta/internal/charset"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Mark is where a table, or a part of one, sits in a drawing: Lines lines from
// line Line, counted from 0 at the first line of Drawing.Text.
//
// A grid is its heading (HeadingRow) and each of its rows, in the order they are
// drawn. A row of several lines is one mark of all of them, and the rule
// between rows that take more than one belongs to none. A table drawn as
// records, a block of lines a row, is one mark a block, its Row the row it
// heads: the block's first line is the record's name, the one a host keeps over
// its pane while the fields scroll under it, and the rest of the block is its
// fields. A table with nothing to draw rows of leaves no mark: there is nothing
// of it to keep in view, and no row for its heading to stay over.
//
// A tree under a cursor (Options.Cursor) is one mark a node, its Row the node's place
// down the tree, each before what is under it. A tree has no heading, and a drawing no
// cursor walks says nothing of its nodes: a tile counts the marks of what it cuts, and
// a tree is not cut there by its nodes.
//
// Section is the key of the section the table is in (view.Section.Key), as a
// page is drawn: cleaned of terminal controls, as the keys a host walks a page
// by are read (tui's drawnKey). "" is a table that is the whole view. A table
// in a page nested in another is named by the path of the keys it sits under,
// "outer/inner", so that no table of a page of its own can be mistaken for it;
// and where one key names two lists of a page, the first of them is the one a
// host acts on, as it is the one Options.Highlight and Options.Sorted reach.
//
// A tile's drawing (Options.Tile) marks four things more, for a host that cuts it
// at the lines its box holds and says what is under the cut: each line of a page
// of facts, its Row the pair it draws, what a table that was sent in part says of
// that under its rows (CountRow), the warnings of a view as one mark of all of
// them (WarningsRow), and the heading of each section, those of a page in a page
// too (TitleRow), which is worth a line for as long as something is drawn under it.
// A page has no use for them, and is walked by the marks of its tables.
//
// A page that folds (Options.Folds) marks the heading of each of its own sections as
// well (TitleRow), in the order of the page, for a host that is asked to fold the one
// a person points at.
type Mark struct {
	Section     string
	Row         int
	Line, Lines int
}

const (
	// HeadingRow is the Row of the mark of a grid's heading.
	HeadingRow = -1
	// WarningsRow is the Row of the mark of a view's warnings, in a tile's drawing.
	WarningsRow = -2
	// CountRow is the Row of the mark of the line that says how much of a table the
	// rows are, or where the listing continues, in a tile's drawing.
	CountRow = -3
	// TitleRow is the Row of the mark of a section's heading, on a page that folds
	// and in a tile's drawing.
	TitleRow = -4
)

// Drawing is a view drawn as pretty text, and where the tables and the trees in it are.
type Drawing struct {
	Text  string
	Marks []Mark
	// Pictures are what goes on the lines left for them, where the host lays pictures
	// over the text (Pictures.Cell).
	Pictures []PlacedPicture
	parts    []part
}

// part is what of a drawing a highlight can be on, to be drawn again with it: the
// rows of the table of section, the nodes of its tree, or, where item says which counted from 1, the heading
// of a section of the page (RowMark). Its marks are the rows of them from first on.
type part struct {
	section     string
	item        int
	first, rows int
	draw        func(rec *recorder, row int) error
}

// Highlighted is what of d a highlight on at changes (Options.Highlight): the lines of
// the row or of the heading it names, drawn with it, and the mark in d whose lines they
// take the place of, as many. False where d has nothing there, and the drawing with
// that highlight is d.
//
// d is a drawing with no highlight. For a host that moves one over a long list: a step
// changes the row it leaves, which is in d as it is without it, and the row it comes to,
// which is this. The others would be drawn again to come out the same, at a cost that
// grows with the list.
//
// **Drawn by what drew it in d, from all that was measured there.** A table of the one
// row would be drawn otherwise: a value is cut beside the others of its column (cuts),
// a bar's number is padded to the widest of them, and a column is as wide as its cells
// make it. So a drawing holds on to the tables it was made from, for as long as its host
// holds on to it.
func (d Drawing) Highlighted(at RowMark) (Drawing, Mark, bool) {
	row := at.Row - 1
	if at.Item > 0 {
		at.Section, row = "", 0
	}
	for _, p := range d.parts {
		if p.item != at.Item || p.section != at.Section || row < 0 || row >= p.rows {
			continue
		}
		var buf bytes.Buffer
		rec := &recorder{w: &buf}
		if err := p.draw(rec, row); err != nil {
			break
		}
		return Drawing{Text: buf.String(), Marks: rec.marks}, d.Marks[p.first+row], true
	}
	return Drawing{}, Mark{}, false
}

// Draw draws v as Render draws it for the pretty format, and says where in it
// each table's heading and each row are (Mark), in the order they are drawn.
//
// For a host that scrolls a drawing and keeps a table's heading on screen while
// its rows go under it, as a TUI pane does, or that finds the line a row is
// drawn on. Said by the drawing and not read back from it, because a borderless
// grid has no border to be found by: its heading is a line of capitals, and so
// is a page's section heading, a key's name in a block, or a word somebody
// stored in capitals. The lines are counted as they are written, through every
// shape a table can sit in, pages of pages included, since they all write
// through the one writer.
//
// **The lines never depend on which row Options.Highlight marks.** The gutter
// the marker is drawn in is reserved before every row under Options.Cursor,
// and the band and the marker take no line of their own, so a host measures a
// drawing once and moves the cursor over its marks. What the highlight does
// change is the text of the lines it is on, which a host can have drawn alone
// (Drawing.Highlighted).
//
// What was drawn before a failure is returned with it.
//
// Off a screen a time is the moment and not how far it is (view.Dated): what is
// written to a pipe or a file is read later.
func Draw(v view.View, o Options) (Drawing, error) {
	if !o.Screen {
		v = view.Dated(v)
	}
	var buf bytes.Buffer
	rec := &recorder{w: &buf}
	st := stylesFor(o)
	st.rec, st.steered = rec, true
	err := renderPretty(rec, o.clean(v), o, st)
	text := buf.String()
	if o.Spell {
		text = charset.Framed(text)
	}
	return Drawing{Text: text, Marks: rec.marks, Pictures: rec.pictures, parts: rec.parts}, err
}

// recorder is the writer a drawing is written through: it counts the lines
// written, which is how a table says where it is, and keeps the marks it says.
// A nil one counts nothing and keeps nothing, which is what a table drawn on its
// own is drawn with.
type recorder struct {
	w     io.Writer
	lines int
	marks []Mark
	parts []part

	pictures []PlacedPicture
}

func (r *recorder) Write(p []byte) (int, error) {
	n, err := r.w.Write(p)
	r.lines += bytes.Count(p[:n], []byte{'\n'})
	return n, err
}

// line is the number of the line the next write starts on.
func (r *recorder) line() int {
	if r == nil {
		return 0
	}
	return r.lines
}

// mark keeps where a part of a table is.
func (r *recorder) mark(section string, row, from int) {
	if r != nil {
		r.marks = append(r.marks, Mark{Section: section, Row: row, Line: from, Lines: r.lines - from})
	}
}

// place keeps what goes on the lines the next write leaves for it.
func (r *recorder) place(p PlacedPicture) {
	if r != nil {
		r.pictures = append(r.pictures, p)
	}
}

// keep keeps what draws a part of the drawing again, once its rows are drawn and the
// marks of them are the last ones made.
func (r *recorder) keep(p part) {
	if r != nil {
		p.first = len(r.marks) - p.rows
		r.parts = append(r.parts, p)
	}
}
