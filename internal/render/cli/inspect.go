package cli

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/charset"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A list is drawn to be read down: a row a line, each value cut by its shape
// where its column is short of it, and the columns that do not fit left off
// and named. That is what makes a hundred rows readable, and it is the reason a
// row read on its own is another drawing. Inspect draws one row of a table whole,
// every value, however long, so that what the list cut or left off is a thing a
// person can read, and says which of the two it was.

// InspectOptions is how Inspect draws a row.
type InspectOptions struct {
	// Width is the cells the row is drawn in, a pane's inside. 0 draws it at
	// its natural width, no value wrapped.
	Width int
	// NoColor draws no colour, and ASCII only ASCII characters for what the
	// renderer draws itself (Options.ASCII): a value is never rewritten by it. Spell is
	// Options.Spell, which writes the values so too.
	NoColor, ASCII, Spell bool
	// Fates is what the list drawn beside the row did with each of its columns,
	// by column (Plan.Fate), and the mark before each field says it. nil, or a
	// column past its end, marks nothing.
	Fates []Fate
	// Cursor draws a field cursor, and reserves the two cells before every field
	// that its marker is drawn in, on the field of column Field, as
	// Options.Cursor does for a listing: a host that walks the fields sets it,
	// and one that draws a row once does not, and has the two cells for its
	// fields. Without it Field is not read.
	Cursor bool
	// Field is the column the field cursor is on, when there is one (Cursor).
	// The zero value is the table's first column; a column that is not a field
	// of the row, such as -1, leaves the cursor on none.
	Field int
}

// FieldSpan is the lines a field took in an Inspection: Lines of them from line
// Line, counted from 0 at the first line of its Text, for the column Column of
// the table. A host that scrolls the record keeps the field under its cursor
// whole with it, and finds the field a click landed on.
type FieldSpan struct{ Column, Line, Lines int }

// Inspection is a row drawn whole, and where each of its fields is in it.
type Inspection struct {
	Text   string
	Fields []FieldSpan
}

// Inspect draws row of t whole: its title and id as a heading, then every other
// field that holds something in the table's order, each marked with what the
// list beside it did with it (InspectOptions.Fates), and the ones that hold
// nothing in a line of their own. A masked field is drawn as the list draws it.
//
// It cleans and masks a copy of the one row itself, as Render does the whole
// view it draws, so that what a host hands it is never what reaches a screen:
// a host that read the row from the view it was given, as returned, would show
// a secret a list masks. A cell past the table's last column has no name to
// be masked by and is not drawn, and the table is not changed.
//
// What it draws is a drawing, and not the row: the text a host copies is the
// cell as returned, after the mask, and never this.
func Inspect(t view.Table, row int, o InspectOptions) (Inspection, error) {
	if row < 0 || row >= len(t.Rows) {
		return Inspection{}, view.Errorf("render.inspect.row", "row %d is not in a table of %s", row+1, format.CountOf(len(t.Rows), "row"))
	}
	one := view.Table{Columns: t.Columns, Rows: [][]string{t.Rows[row]}, Redacted: t.Redacted}
	if row < len(t.Values) && t.Values[row] != nil {
		one.Values = [][]string{t.Values[row]}
	}
	drawing := Options{NoColor: o.NoColor, ASCII: o.ASCII, Spell: o.Spell, Width: o.Width, Wrap: true, Screen: true}
	one, _ = view.Redact(drawing.clean(one)).(view.Table)
	one.Rows = evenRows(one)

	st := stylesFor(drawing)
	var buf bytes.Buffer
	rec := &recorder{w: &buf}
	st.rec = rec

	headers := make([]string, len(one.Columns))
	rs := recordStyle{
		status: map[int]bool{}, usage: map[int]bool{},
		alone: true, foldEmpty: true, bars: true,
		fates: o.Fates, noCursor: !o.Cursor,
		nameless: func(int) string { return fmt.Sprintf("(row %d)", row+1) },
	}
	if o.Cursor {
		rs.field = o.Field + 1
	}
	for i, c := range one.Columns {
		headers[i] = heading(c, SortMark{}, st.glyphs)
		rs.status[i] = c.Kind == view.KindStatus
		rs.usage[i] = c.Kind == view.KindUsage
	}
	// A masked field says so beside its mask, where a field with a value of its
	// own says it beside its text. The two are exclusive: Redact took the value
	// of the cell it masked.
	rs.beside = func(col int) string {
		if one.IsRedacted(one.Columns[col].Name) {
			return "masked"
		}
		if one.Columns[col].Kind == view.KindTimestamp {
			if said, ok := momentBeside(one.Rows[0][col], one.Value(0, col)); ok {
				return said
			}
		}
		value, _ := one.ValueBeside(0, col)
		return value
	}

	keyW := labelGutter(one, headers, one.Rows, st, func(cell string) bool { return !NoValue(cell) })
	spans, err := drawRecord(rec, one, headers, one.Rows[0], 0, keyW, st, rs)
	if err != nil {
		return Inspection{}, err
	}
	text := strings.TrimRight(buf.String(), "\n")
	if o.Spell {
		text = charset.Framed(text)
	}
	if key := legend(st, o.Fates, spans, strings.Repeat(" ", measure.Width(rs.lead(0, st))-2)); key != "" {
		text += "\n\n" + key
	}
	return Inspection{Text: text, Fields: spans}, nil
}

// momentBeside is what a time's cell leaves unsaid of the instant value names:
// when that was on this machine's clock where the text says how long ago it was,
// or an hour with no day, and how long ago where the text is the moment.
//
// False for a time whose source gave no zone, or a day: it is a reading of some
// clock and no distance from now, and what stands beside it is its value, as for
// every other kind (view.Table.ValueBeside).
func momentBeside(text, value string) (string, bool) {
	at, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return "", false
	}
	if view.NamesItsDay(text) {
		return format.Relative(at), true
	}
	return at.Local().Format(time.DateTime), true
}

// legend says what the marks drawn before the fields mean, the ones that were
// drawn and no others, muted at the foot of the record and under the marks, which
// indent is the cells before.
func legend(st styles, fates []Fate, spans []FieldSpan, indent string) string {
	var hidden, cut bool
	for _, s := range spans {
		if s.Column < len(fates) {
			hidden = hidden || fates[s.Column] == FateHidden
			cut = cut || fates[s.Column] == FateCut
		}
	}
	var parts []string
	if hidden {
		parts = append(parts, st.glyphs.notShown+" not in the list")
	}
	if cut {
		parts = append(parts, st.glyphs.cutMark+" cut there")
	}
	if len(parts) == 0 {
		return ""
	}
	lines := strings.Split(wrap(strings.Join(parts, st.glyphs.join), st.width, indent), "\n")
	for i, line := range lines {
		lines[i] = indent + st.muted.Render(strings.TrimPrefix(line, indent))
	}
	return strings.Join(lines, "\n")
}
