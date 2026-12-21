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

	title := t.TitleColumn()
	id := idColumn(t, title)
	// A column the heading already says is not a field of the block.
	isField := func(i int) bool { return i != title && i != id }

	// The label gutter, sized to the widest label that is actually used — and
	// capped, because a heading is data too. A thirty-three-cell column name
	// pushed every value line past a fifty-cell terminal by five, in the layout
	// whose entire job is to fit one. A quarter of the width leaves three
	// quarters for the value, which is the right way round when the label is
	// the part the reader already knows.
	keyW := minRecordKey
	for i := range headers {
		if isField(i) && usedColumn(rows, i) {
			keyW = max(keyW, lipgloss.Width(headers[i]))
		}
	}
	if st.width > 0 {
		keyW = min(keyW, max(minRecordKey, st.width/4))
	}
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
		if i >= len(t.Columns) {
			return Shorten(s, room, ShapeEnd, st.ascii)
		}
		return Shorten(s, room, ShapeOf(t.Columns[i], s), st.ascii)
	}

	// A block is marked once it is drawn, and the fields below it have several
	// ways of ending it early (continue), so it is the next block, or the end of
	// the loop, that says where the last one stopped.
	block, from := -1, 0
	endBlock := func() {
		if block >= 0 {
			st.rec.mark(st.section, block, from)
		}
	}
	for n, row := range rows {
		if n > 0 {
			endBlock()
			if _, err := fmt.Fprintln(w); err != nil {
				return err
			}
		}
		block, from = n, st.rec.line()
		name := ""
		if title < len(row) {
			name = row[title]
		}
		if name == "" {
			name = fmt.Sprintf("(%d)", n+1)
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
		marker, style, idStyle := "  ", st.header, st.muted
		if rs.highlight > 0 && n == rs.highlight-1 {
			marker = st.glyphs.marker
			if st.color {
				style = style.Background(theme.Faint)
				idStyle = idStyle.Background(theme.Faint)
			}
		}
		// Wrapped before it is styled, and wrapped at all: a record's name is a
		// value like any other and can be longer than the terminal. Styling
		// first would hand the wrapper a string whose width it has to unpick,
		// and would stretch a highlight band across the padding of every line.
		nameIndent := hanging("    ", st.width)
		idText := ""
		if id >= 0 && id < len(row) {
			idText = strings.TrimSpace(row[id])
		}
		nameLines := strings.Split(wrap(marker+name, st.width, nameIndent), "\n")
		if cut(title) {
			// The id stays beside the title, the title cut to leave it the
			// room, while the title keeps minTitle; a longer id takes the line
			// below, where it is cut by its middle as any id is.
			room := st.width - lipgloss.Width(marker)
			if beside := room - lipgloss.Width(st.glyphs.join+idText); idText != "" && beside >= minTitle {
				room = beside
			}
			nameLines = []string{marker + shorten(title, name, room)}
		}
		for i, line := range nameLines {
			// The id follows the title on the line the title ends on when it fits
			// there, and takes the line below otherwise. Appended to the styled line
			// rather than wrapped in with the name, so that the title keeps the
			// accent and the id keeps its own.
			tail := ""
			if idText != "" && i == len(nameLines)-1 &&
				(st.width <= 0 || lipgloss.Width(line)+lipgloss.Width(st.glyphs.join+idText) <= st.width) {
				tail, idText = idStyle.Render(st.glyphs.join+idText), ""
			}
			if i > 0 {
				line = nameIndent + style.Render(strings.TrimPrefix(line, nameIndent)) + tail
			} else {
				// A single token longer than the budget is broken by wrap()
				// after the marker, which left the first line holding nothing
				// but the marker and the name hanging underneath a blank
				// heading. Dropped rather than printed: an empty title line is
				// not a record, it is a gap in the middle of one.
				line = strings.TrimPrefix(line, marker)
				if strings.TrimSpace(line) == "" {
					continue
				}
				line = marker + style.Render(line) + tail
			}
			if _, err := fmt.Fprintln(w, line); err != nil {
				return err
			}
		}
		if idText != "" && cut(id) {
			line := nameIndent + idStyle.Render(Shorten(idText, st.width-lipgloss.Width(nameIndent), ShapeMiddle, st.ascii))
			if _, err := fmt.Fprintln(w, line); err != nil {
				return err
			}
		} else if idText != "" {
			for _, line := range strings.Split(wrap(idText, st.width, nameIndent), "\n") {
				if _, err := fmt.Fprintln(w, nameIndent+idStyle.Render(strings.TrimPrefix(line, nameIndent))); err != nil {
					return err
				}
			}
		}
		for i := range row {
			if !isField(i) || strings.TrimSpace(row[i]) == "" {
				continue // an empty field is not a fact worth a line
			}
			// Coloured by the whole value and after it is cut: a grade is read
			// off its first word, which a cut never reaches, and a cut measures
			// text, not the escape sequences around it.
			raw := row[i]
			paint := func(s string) string {
				switch {
				case st.color && rs.status[i]:
					return theme.StatusStyle(raw).Render(s)
				case st.color && rs.usage[i]:
					return theme.UsageStyle(raw).Render(s)
				}
				return s
			}
			value := paint(raw)
			// Four cells of indent: two for the marker gutter, two so the
			// fields sit visibly inside their heading.
			//
			// The *value* is wrapped, not the whole line — the same shape
			// prettyKeyValue uses, and for the reason its first line is full
			// width and this one's was not. wrap() charges the continuation
			// indent against the budget it gives every line, so handing it the
			// label as part of the string made the first line short by the
			// width of the gutter and every line after it correct.
			gutter := strings.Repeat(" ", 4+keyW+2)
			// wrap() floors its budget at minWrap and returns the string
			// untouched below it, so on a genuinely tiny terminal a value put
			// beside its label simply overflowed. Its own line has the whole
			// width, which is the most there is to give.
			own := hanging("      ", st.width)
			// A label wider than the capped gutter takes the line to itself
			// rather than being cut down. pad() does not truncate, so leaving
			// it beside its value both broke the alignment the gutter exists
			// for and pushed that one line past the edge — and a label is the
			// part of a record a reader uses to find their way, so shortening
			// it is the wrong economy.
			if st.width > 0 &&
				(lipgloss.Width(label(i)) > keyW || st.width-lipgloss.Width(gutter) < minWrap) {
				if _, err := fmt.Fprintln(w, labelLine(label(i), st)); err != nil {
					return err
				}
				drawn := own + wrap(value, st.width, own)
				if cut(i) {
					drawn = own + paint(shorten(i, raw, st.width-lipgloss.Width(own)))
				}
				if _, err := fmt.Fprintln(w, drawn); err != nil {
					return err
				}
				continue
			}
			if cut(i) {
				line := "    " + st.key.Render(pad(label(i), keyW)) + "  " + paint(shorten(i, raw, st.width-lipgloss.Width(gutter)))
				if _, err := fmt.Fprintln(w, line); err != nil {
					return err
				}
				continue
			}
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
			if unbreakable(value) && lipgloss.Width(value) > st.width-lipgloss.Width(gutter) {
				if _, err := fmt.Fprintln(w, labelLine(label(i), st)); err != nil {
					return err
				}
				if _, err := fmt.Fprintln(w, own+wrap(value, st.width, own)); err != nil {
					return err
				}
				continue
			}
			line := "    " + st.key.Render(pad(label(i), keyW)) + "  " + wrap(value, st.width, gutter)
			if _, err := fmt.Fprintln(w, line); err != nil {
				return err
			}
		}
	}
	endBlock()
	return nil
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
func labelLine(label string, st styles) string {
	const indent = "    "
	budget := st.width - len(indent)
	if st.width <= 0 || budget < 1 || lipgloss.Width(label) <= budget {
		return indent + st.key.Render(label)
	}
	shield, restore := hyphenShield(label)
	lines := hardBreakOverlong(ansi.Wordwrap(shield(label), budget, ""), budget)
	for i, line := range lines {
		lines[i] = indent + st.key.Render(restore(strings.TrimRight(line, " ")))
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

// usedColumn reports whether any row has something to say in this column. A
// column that is empty for every row would otherwise widen the label gutter
// for a label that never appears.
func usedColumn(rows [][]string, i int) bool {
	for _, row := range rows {
		if i < len(row) && strings.TrimSpace(row[i]) != "" {
			return true
		}
	}
	return false
}
