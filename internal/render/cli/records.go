package cli

import (
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What a table looks like when there is no room for a table.
//
// A grid trades vertical space for scanability: every row on one line, every
// column under its heading, and the eye reads down a column to compare. That
// trade only works while each column is wide enough to hold something. Below
// that it inverts — an audit finding at sixty cells read
//
//	│ lodash   │ fail   │ lodash     │ A03:2025   │ https://os │
//	│          │        │ 4.17.20    │ Software   │ v.dev/vuln │
//	│          │        │ (npm) —    │ Supply     │ erability/ │
//
// which is every value present and none of them legible, with the borders
// spending a sixth of each line saying where the gutters are. An operator on a
// narrow terminal, or a split pane, or a phone over ssh, was being shown the
// data in the one arrangement that hides it.
//
// Records give the whole width to one field at a time. Nothing is dropped. A
// value is cut to its one line beside its label by its shape, as a grid's cell
// is (Options.Wrap); wrapped, nothing is truncated, and the prose wraps through
// the same wrap() every other value in this renderer goes through — so the
// hyphen rule holds and a package name or a flag does not break in half.
//
// It is a *rendering* choice and only ever applies where there is a width: one
// measured from a real terminal, or COLUMNS, which shapes a pipe exactly as a
// terminal that wide would be shaped because it was asked for by name. A pipe
// without COLUMNS has no width, so scripts, goldens and diffs are untouched.

// recordStyle carries the per-column facts the record layout still needs.
type recordStyle struct {
	// highlight is the 1-based row to accent, or 0. The TUI's selected row.
	highlight int
	// status and usage name the columns whose values are graded, so they keep
	// their colour — the one piece of a grid's meaning that is not positional.
	// A narrow terminal is where a full disk is easiest to scroll past, so
	// this is the layout that can least afford to drop the grading.
	status map[int]bool
	usage  map[int]bool

	// What follows is how a row drawn on its own, to be read whole (Inspect),
	// differs from one block of a listing. Each is zero for a listing, which is
	// then drawn exactly as it was.
	//
	// alone says the block is the only thing in its pane: its heading starts at
	// the margin, since there is no row to point at, and a blank line parts it
	// from its fields, which a listing of blocks has no lines to spare for.
	alone bool
	// foldEmpty puts the fields that hold nothing in one line under the others
	// (`empty: approver`), rather than leaving them out: that a field exists and
	// holds nothing is an answer a listing does not need to give.
	foldEmpty bool
	// bars draws a usage cell as its bar and its number, as a grid does where
	// there is room for the bars. A block has the room.
	bars bool
	// fates is what the list drew beside the block did with each column, by
	// column, and says so in the cell before each field's label. nil marks none.
	fates []Fate
	// field is the 1-based column the field cursor is on, or 0, and marks that
	// field's line as the highlighted row's heading is marked.
	field int
	// noCursor leaves the cell the field cursor's marker is drawn in out of a
	// field's lead, for a block whose host draws no cursor: those two cells are
	// the field's own, as the listing's are for a host that draws once
	// (Options.Cursor). A listing's blocks always have them.
	noCursor bool
	// beside is what follows a field's value in a muted word of its own, or "".
	// It is drawn after the value where the line has the room, and on the next
	// line where it has not.
	beside func(col int) string
	// nameless is what heads a block whose title is empty, given its place in
	// the listing; nil is the place in parentheses.
	nameless func(n int) string
	// cuts cuts a field, or the title, beside the same one of the other blocks,
	// so that two blocks do not read as one. A row drawn on its own has no others,
	// and is wrapped.
	cuts *cuts
}

// lead is what a field's line begins with: the field cursor's marker where the
// field is under it, and what the list did with the field, in a cell of its own.
// As wide as a record's indent, which it is for every field of a listing.
func (rs recordStyle) lead(col int, st styles) string {
	cursor, mark := "  ", " "
	if rs.noCursor {
		cursor = ""
	} else if rs.field == col+1 {
		cursor = st.glyphs.marker
	}
	if col < len(rs.fates) {
		switch rs.fates[col] {
		case FateHidden:
			mark = st.muted.Render(st.glyphs.notShown)
		case FateCut:
			mark = st.muted.Render(st.glyphs.cutMark)
		}
	}
	return cursor + mark + " "
}

// minRecordKey keeps the label gutter from collapsing when every column name
// is short, so the values still line up with each other.
const minRecordKey = 6

// prettyRecords draws one block per row: the title column as the block's name,
// then every other column as a labelled line beneath it.
//
// The title column is the name because that is what tables in this tool put
// there — a check, a capability, a key, an entry — and a record needs a title
// more than it needs its title repeated as a field. A table says which column
// that is when it is not the first (view.Table.TitleColumn), and a declared id
// follows it on the heading, muted, instead of being a field of its own: the
// words are what a person came for and the number is what they act on.
func prettyRecords(w io.Writer, t view.Table, headers []string, rows [][]string,
	st styles, rs recordStyle) error {

	rs.cuts = newCuts(t, rows, st.ascii)
	keyW := labelGutter(t, headers, rows, st, func(cell string) bool { return strings.TrimSpace(cell) != "" })
	// A block is marked once it is drawn, and the blank line between two is no part
	// of either.
	block := func(w io.Writer, n int, st styles, rs recordStyle) error {
		from := st.rec.line()
		if _, err := drawRecord(w, t, headers, rows[n], n, keyW, st, rs); err != nil {
			return err
		}
		st.rec.mark(st.section, n, from)
		return nil
	}
	for n := range rows {
		if n > 0 {
			if _, err := fmt.Fprintln(w); err != nil {
				return err
			}
		}
		if err := block(w, n, st, rs); err != nil {
			return err
		}
	}
	if st.steered {
		st.rec.keep(part{section: st.section, rows: len(rows), draw: func(rec *recorder, n int) error {
			alone, marked := st, rs
			alone.rec, marked.highlight = rec, n+1
			return block(rec, n, alone, marked)
		}})
	}
	return nil
}

// labelGutter is the width the labels of a block's fields are padded to, sized
// to the widest label that is actually used — and capped, because a heading is
// data too. A thirty-three-cell column name pushed every value line past a
// fifty-cell terminal by five, in the layout whose entire job is to fit one. A
// quarter of the width leaves three quarters for the value, which is the right
// way round when the label is the part the reader already knows.
//
// A label is used where some row has something to say in the column: a cell
// that said is, in said.
func labelGutter(t view.Table, headers []string, rows [][]string, st styles, said func(cell string) bool) int {
	title := t.TitleColumn()
	id := idColumn(t, title)
	keyW := minRecordKey
	for i := range headers {
		if i != title && i != id && usedColumn(rows, i, said) {
			keyW = max(keyW, lipgloss.Width(headers[i]))
		}
	}
	if st.width > 0 {
		keyW = min(keyW, max(minRecordKey, st.width/4))
	}
	return keyW
}

// drawRecord draws the block of one row, the nth of its listing and of t, under a label
// gutter keyW cells wide, and says which lines of it each field took, counted
// from the line it begins on, for a host that points at a field.
//
// The one drawing of a row as a block, so that a listing of them and a row read
// on its own (Inspect) lay a value out the same way.
func drawRecord(w io.Writer, t view.Table, headers []string, row []string, n, keyW int,
	st styles, rs recordStyle) ([]FieldSpan, error) {

	title := t.TitleColumn()
	id := idColumn(t, title)
	// A column the heading already says is not a field of the block.
	isField := func(i int) bool { return i != title && i != id }

	// Labels are lower case here. A grid's headings are shouted because they
	// are a rule across the top; a label beside its own value is read as part
	// of the sentence, and SHOUTING every third word of it is noise.
	label := func(i int) string {
		if i >= len(headers) {
			return ""
		}
		return strings.ToLower(headers[i])
	}
	// Outside Wrap a record is a line its heading and a line each field, every
	// value cut by its shape where the line cannot hold it, as a grid's cell
	// is: the layout a narrow terminal falls back to is the one that most
	// needs a block to be as tall as its fields, and no taller, for the next
	// record to be on the screen at all. A column that asks to be read whole
	// wraps here as it does in a grid (styles.wraps).
	cut := func(i int) bool {
		return st.width > 0 && (i >= len(t.Columns) || !st.wraps(t.Columns[i]))
	}
	shorten := func(i int, s string, room int) string {
		switch {
		case i >= len(t.Columns):
			return Shorten(s, room, ShapeEnd, st.ascii)
		case rs.cuts != nil:
			return rs.cuts.cell(i, s, room)
		}
		return Shorten(s, room, ShapeOf(t.Columns[i], s), st.ascii)
	}

	name := ""
	if title < len(row) {
		name = row[title]
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("(%d)", n+1)
		if rs.nameless != nil {
			name = rs.nameless(n)
		}
	}
	// A name that does not say what it is gets told.
	//
	// Most first columns are the record's identity in words — a check, an
	// entry, a capability — and repeating "check" above every one of them is
	// noise. A *kinded* first column is not that: `note list` leads with a
	// number, and a bare "2" heading a block reads as a stray figure where
	// "ID │ 2" under a heading never could.
	if title < len(t.Columns) && !t.Columns[title].Kind.Textual() {
		name = strings.TrimSpace(label(title)) + " " + strings.TrimSpace(name)
	}
	// The selected record is marked as well as accented: a background band
	// on a heading is easy to miss on a terminal with a busy theme, and the
	// marker survives --no-color, where the accent is nothing at all.
	marker, style, idStyle := "  ", st.paneName(), *st.muted
	nameIndent := hanging("    ", st.width)
	if rs.alone {
		marker, nameIndent = "", hanging("  ", st.width)
	}
	if rs.highlight > 0 && n == rs.highlight-1 {
		marker = st.glyphs.marker
		if st.color {
			style = style.Background(theme.Faint)
			idStyle = idStyle.Background(theme.Faint)
		}
	}
	idText := ""
	if id >= 0 && id < len(row) {
		idText = strings.TrimSpace(row[id])
	}
	// Wrapped before it is styled, and wrapped at all: a record's name is a
	// value like any other and can be longer than the terminal. Styling
	// first would hand the wrapper a string whose width it has to unpick,
	// and would stretch a highlight band across the padding of every line.
	//
	// Behind the marker's room and not behind the marker. The marker is a word, which
	// a line can be broken after, and a name of one long word took a line more under
	// the cursor than it took without it, so that every row below moved.
	gutter := indent(marker)
	nameLines := strings.Split(wrap(gutter+name, st.width, nameIndent), "\n")
	if cut(title) {
		// The id stays beside the title, the title cut to leave it the
		// room, while the title keeps minTitle; a longer id takes the line
		// below, where it is cut by its middle as any id is.
		room := st.width - lipgloss.Width(marker)
		if beside := room - lipgloss.Width(st.glyphs.join+idText); idText != "" && beside >= minTitle {
			room = beside
		}
		nameLines = []string{gutter + shorten(title, name, room)}
	}
	begun := false
	for i, line := range nameLines {
		// The id follows the title on the line the title ends on when it fits
		// there, and takes the line below otherwise. Appended to the styled line
		// rather than wrapped in with the name, so that the title keeps its
		// colour and the id keeps its own.
		tail := ""
		if idText != "" && i == len(nameLines)-1 &&
			(st.width <= 0 || lipgloss.Width(line)+lipgloss.Width(st.glyphs.join+idText) <= st.width) {
			tail, idText = idStyle.Render(st.glyphs.join+idText), ""
		}
		lead := nameIndent
		if i == 0 {
			// A single token longer than the budget is broken by wrap()
			// after the marker's room, which left the first line holding
			// nothing but that and the name hanging underneath a blank
			// heading. Dropped rather than printed: an empty title line is
			// not a record, it is a gap in the middle of one.
			if lead = gutter; strings.TrimSpace(line) == "" {
				continue
			}
		}
		line = strings.TrimPrefix(line, lead)
		// On the first line there is of the name, in its indent, which a line under
		// twenty cells does not have.
		if !begun && lipgloss.Width(lead) >= lipgloss.Width(marker) {
			lead = pad(marker, lipgloss.Width(lead))
		}
		begun = true
		line = lead + style.Render(line) + tail
		if _, err := fmt.Fprintln(w, line); err != nil {
			return nil, err
		}
	}
	if idText != "" && cut(id) {
		line := nameIndent + idStyle.Render(Shorten(idText, st.width-lipgloss.Width(nameIndent), ShapeMiddle, st.ascii))
		if _, err := fmt.Fprintln(w, line); err != nil {
			return nil, err
		}
	} else if idText != "" {
		for _, line := range strings.Split(wrap(idText, st.width, nameIndent), "\n") {
			if _, err := fmt.Fprintln(w, nameIndent+idStyle.Render(strings.TrimPrefix(line, nameIndent))); err != nil {
				return nil, err
			}
		}
	}
	if rs.alone {
		if _, err := fmt.Fprintln(w); err != nil {
			return nil, err
		}
	}

	var spans []FieldSpan
	var empty []string
	for i := range row {
		if !isField(i) {
			continue
		}
		if rs.foldEmpty && NoValue(row[i]) {
			empty = append(empty, label(i))
			continue
		}
		if strings.TrimSpace(row[i]) == "" {
			continue // an empty field is not a fact worth a line
		}
		// Graded by the whole value and coloured after it is cut: a grade is
		// read off its first word, which a cut never reaches, or off the word its
		// producer declared for it (view.Table.GradeWord), and a cut measures
		// text, not the escape sequences around it. A status is coloured on the
		// verdict of its text alone (paintVerdict), a usage whole.
		raw, word := row[i], t.GradeWord(n, i)
		paint := func(s string) string {
			switch {
			case st.color && rs.status[i] && gradedBesideItsName(word):
				return st.paintVerdict(st.verdictOf(raw), s, theme.StatusStyle(word))
			case st.color && rs.usage[i]:
				return theme.UsageStyle(raw).Render(s)
			}
			return s
		}
		shown := raw
		if rs.bars && rs.usage[i] {
			if bar, ok := barred(raw, 0, st.glyphs); ok {
				shown = bar
			}
		}
		// Four cells of indent: two for the marker gutter, two so the
		// fields sit visibly inside their heading.
		//
		// The *value* is wrapped, not the whole line — the same shape
		// prettyKeyValue uses, and for the reason its first line is full
		// width and this one's was not. wrap() charges the continuation
		// indent against the budget it gives every line, so handing it the
		// label as part of the string made the first line short by the
		// width of the gutter and every line after it correct.
		lead := rs.lead(i, st)
		gutter := strings.Repeat(" ", lipgloss.Width(lead)+keyW+2)
		// wrap() floors its budget at minWrap and returns the string
		// untouched below it, so on a genuinely tiny terminal a value put
		// beside its label simply overflowed. Its own line has the whole
		// width, which is the most there is to give.
		own := hanging(strings.Repeat(" ", lipgloss.Width(lead)+2), st.width)
		// A cell read whole that holds a document is drawn as one. Its colours go on
		// last, over the lines it was broken into (paintCode).
		syntax := ""
		if rs.alone && i < len(t.Columns) && t.Columns[i].Kind == view.KindText {
			shown, syntax = st.document(raw, "", st.width-lipgloss.Width(gutter))
		}
		value := paint(shown)
		coloured := func(s string) string { return st.paintCode(s, shown, syntax) }
		// What follows the value continues under it, at the indent the value's
		// own lines have.
		var block, under string
		// A label wider than the capped gutter takes the line to itself
		// rather than being cut down. pad() does not truncate, so leaving
		// it beside its value both broke the alignment the gutter exists
		// for and pushed that one line past the edge — and a label is the
		// part of a record a reader uses to find their way, so shortening
		// it is the wrong economy.
		labelOwn := st.width > 0 &&
			(lipgloss.Width(label(i)) > keyW || st.width-lipgloss.Width(gutter) < minWrap)
		switch {
		case labelOwn:
			drawn := own + coloured(wrap(value, st.width, own))
			if cut(i) {
				drawn = own + paint(shorten(i, raw, st.width-lipgloss.Width(own)))
			}
			block, under = labelLine(label(i), lead, st)+"\n"+drawn, own
		case cut(i):
			block = lead + st.fieldName().Render(pad(label(i), keyW)) + "  " + paint(shorten(i, raw, st.width-lipgloss.Width(gutter)))
			under = gutter
		// A value of several lines goes under its label where moving it keeps
		// every line whole, as a key/value page's does (hangsUnderKey): the lines
		// of a rollout, a dump or a block of YAML were laid out by whoever wrote
		// them, and wrapped beside the label each line that did not fit would be
		// two. A listing's blocks keep wrapping them where they are.
		case rs.alone && st.width > 0 &&
			hangsUnder(value, max(minWrap, st.width-lipgloss.Width(gutter)), st.width-lipgloss.Width(own)):
			block = labelLine(label(i), lead, st) + "\n" + own + coloured(strings.ReplaceAll(value, "\n", "\n"+own))
			under = own
		// A value that cannot be broken and cannot fit beside its label
		// takes the line to itself, where it has the whole width.
		//
		// The case is a URL, and it is the case this layout most has to get
		// right: an advisory link split across two lines is a link nobody
		// can copy, which is the defect that started all of this. Giving up
		// the label gutter buys back nine or ten cells, and for the one
		// shape that cannot spend them any other way that is often the
		// difference between one line and two. Where values are cut it
		// stays beside its label, cut by its shape, which keeps a URL's
		// host and the end of its path on the line the label names.
		case st.width > 0 && unbreakable(value) && lipgloss.Width(value) > st.width-lipgloss.Width(gutter):
			block, under = labelLine(label(i), lead, st)+"\n"+own+coloured(wrap(value, st.width, own)), own
		default:
			block = lead + st.fieldName().Render(pad(label(i), keyW)) + "  " + coloured(wrap(value, st.width, gutter))
			under = gutter
		}
		if rs.beside != nil {
			block = st.trailed(block, rs.beside(i), under)
		}
		from := st.rec.line()
		if _, err := fmt.Fprintln(w, block); err != nil {
			return spans, err
		}
		if st.rec != nil {
			spans = append(spans, FieldSpan{Column: i, Line: from, Lines: st.rec.line() - from})
		}
	}
	if len(empty) > 0 {
		indent := strings.Repeat(" ", lipgloss.Width(rs.lead(0, st)))
		for _, line := range strings.Split(wrap("empty: "+strings.Join(empty, ", "), st.width, indent), "\n") {
			if _, err := fmt.Fprintln(w, indent+st.muted.Render(strings.TrimPrefix(line, indent))); err != nil {
				return spans, err
			}
		}
	}
	return spans, nil
}

// trailed is block with what follows its value after it, muted: after the
// join glyph on the value's last line where it fits there, and on a line of its
// own, indented as the value's lines are, where it does not. Nothing for none.
func (st styles) trailed(block, after, under string) string {
	if after == "" {
		return block
	}
	tail := st.glyphs.join + after
	last := block[strings.LastIndexByte(block, '\n')+1:]
	if st.width <= 0 || lipgloss.Width(last)+lipgloss.Width(tail) <= st.width {
		return block + st.muted.Render(tail)
	}
	return block + "\n" + under + st.muted.Render(after)
}

// labelLine renders a heading on a line of its own.
//
// **Wrapped, because it reaches this path precisely because it did not fit.**
// Both callers above give a label the whole line when it is wider than the
// capped gutter — and then emitted it raw, so a heading wider than the
// terminal itself ran straight past the right edge of the layout whose entire
// job is to fit one. The condition is `4 + width(heading) > width`: any
// terminal under twenty columns for rta's own widest built-in heading, and
// wider than that for a plugin-declared one, which is a string this renderer
// does not control.
//
// Broken rather than shortened, for the reason the callers already give about
// not cutting a label down: it is what a reader uses to find their way down a
// record, and an elided heading costs more than an extra line. Hard-broken
// below wrap()'s floor as well — that floor exists to stop a text column being
// squeezed against a wide key gutter, and a label on its own line has no
// gutter to be squeezed by.
//
// lead is what the line begins with (recordStyle.lead), and what a line the
// label breaks onto is indented as far as.
func labelLine(label, lead string, st styles) string {
	hang := indent(lead)
	budget := st.width - len(hang)
	if st.width <= 0 || budget < 1 || lipgloss.Width(label) <= budget {
		return lead + st.fieldName().Render(label)
	}
	shield, restore := hyphenShield(label)
	lines := hardBreakOverlong(ansi.Wordwrap(shield(label), budget, ""), budget)
	for i, line := range lines {
		begin := hang
		if i == 0 {
			begin = lead
		}
		lines[i] = begin + st.fieldName().Render(restore(strings.TrimRight(line, " ")))
	}
	return strings.Join(lines, "\n")
}

// hanging picks the continuation indent for a value at this width.
//
// wrap() floors its budget at minWrap — below that every break lands mid-word
// and it declines to break at all — so an indent wider than width-minWrap
// makes every continuation line overflow by the difference, on exactly the
// narrow terminals this layout exists for. Where there is not room for both
// the indent and a readable line, the indent goes.
func hanging(indent string, width int) string {
	if width > 0 && width-lipgloss.Width(indent) < minWrap {
		return ""
	}
	return indent
}

// unbreakable reports whether a value is one token with nowhere to wrap.
//
// Whitespace is the only break wrap() will *choose*: hyphens are shielded
// (every hyphen in this tool is inside an identifier somebody may be about to
// paste) and nothing else is a word boundary. A value with no space in it
// either fits on a line, or is cut by hardBreakOverlong — after a separator
// when one sits late enough in the budget, mid-token when none does — so it
// is still worth giving the whole width to.
func unbreakable(s string) bool { return !strings.ContainsAny(s, " \t") }

// idColumn is the column a block's heading says after its title: the first one
// declared view.RoleID, or -1. A second id stays a field, since a heading that
// listed every key a program has for the row would be longer than the name.
func idColumn(t view.Table, title int) int {
	for i, c := range t.Columns {
		if c.Role == view.RoleID && i != title {
			return i
		}
	}
	return -1
}

// usedColumn reports whether any row has something to say in this column, a
// cell that said being one said answers for. A column that is empty for every
// row would otherwise widen the label gutter for a label that never appears.
func usedColumn(rows [][]string, i int, said func(cell string) bool) bool {
	for _, row := range rows {
		if i < len(row) && said(row[i]) {
			return true
		}
	}
	return false
}
