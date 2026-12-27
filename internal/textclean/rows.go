package textclean

import (
	"slices"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/text/width"
)

// Cells is how many cells of a terminal s takes at most, whichever terminal draws it: for
// each character with the marks on it, the larger of what it takes drawn as one and what
// its parts take drawn one by one.
//
// **Terminals do not agree, and nothing says which one this is.** A terminal that draws a
// character with its marks as one gives the Thai vowel U+0E33 no cell of its own, and most
// give it one each time. A record that is one letter and two thousand of them is a single
// cell by the first count, which is the one ansi.StringWidth makes, and twenty-five rows of
// a window by the second. Where the count decides what a person was shown, the count is the
// one that is never too small (atMost).
//
// Too large is a line that ends early, so this is for text that has to be on the screen
// whole and not for a column of a table: an accented letter is counted twice, and a flag or a
// family twice and three times over. rta's own words are counted as a value's are, since
// what stands before a value on its row is part of where the row ends.
func Cells(s string) int { return cellsBy(atMost, s) }

// FramedCells is Cells for a row of a frame that is drawn with the lines of a box, on the
// terminals that draw those lines one cell wide.
//
// A terminal set to draw them two wide has no such frame at all, its upper edge being twice
// the window, so a count that allows for it buys nothing there. On every other one it puts
// the right edge of a row a cell further in for each accent and each dash the row has.
func FramedCells(s string) int { return cellsBy(atLeastOne, s) }

func cellsBy(count func(rune) int, s string) int {
	total := 0
	for s != "" {
		piece, cells, _ := firstDrawn(s, count)
		total += cells
		s = s[len(piece):]
	}
	return total
}

// CutCells is s cut to at most cells by the count of Cells, with an ellipsis for what was
// taken off.
func CutCells(s string, cells int) string {
	if Cells(s) <= cells {
		return s
	}
	const cut = "…"
	var b strings.Builder
	for left := cells - Cells(cut); s != ""; {
		piece, wide, _ := firstDrawn(s, atMost)
		if wide > left {
			break
		}
		left -= wide
		b.WriteString(piece)
		s = s[len(piece):]
	}
	return b.String() + cut
}

// firstDrawn is what s begins with, the cells it takes at most where each character takes
// what count says, and whether it is drawn: a character with the marks on it, or, drawn as
// nothing, an escape sequence whole or a control character.
func firstDrawn(s string, count func(rune) int) (piece string, cells int, drawn bool) {
	switch c := s[0]; {
	case c >= ' ' && c < ansi.DEL && (len(s) == 1 || s[1] < 0x80):
		return s[:1], 1, true
	case c < ' ' || c == ansi.DEL:
		_, _, n, _ := ansi.DecodeSequence(s, ansi.NormalState, nil)
		return s[:max(n, 1)], 0, false
	}
	piece, cells = ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
	if piece == "" {
		return s[:1], 0, false
	}
	apart := 0
	for _, r := range piece {
		apart += count(r)
	}
	return piece, max(cells, apart), true
}

// atLeastOne is the cells r takes, by the larger of the two widths there are for it.
//
// **No character takes none.** The tables of a terminal are of the year it was made, and a
// mark that is newer than they are is a letter to it, with a cell of its own: `screen` draws
// U+1AB0 so. Two thousand of them after a record counted for nothing here, and took the
// first line of the question off its screen.
func atLeastOne(r rune) int {
	one := string(r)
	return max(ansi.StringWidth(one), ansi.StringWidthWc(one), 1)
}

// atMost is the cells r takes on the terminal that draws it widest: two for the characters
// whose width East Asian text settles and nothing else does, letters with an accent and the
// lines of a box among them, since a terminal can be set to draw every one of them so; and
// for what this build has no table of, which another may have as wide.
func atMost(r rune) int {
	if !unicode.IsGraphic(r) || width.LookupRune(r).Kind() == width.EastAsianAmbiguous {
		return 2
	}
	return atLeastOne(r)
}

// rowMark and rowMarkASCII begin every row of a line after its first (Rows).
const (
	rowMark      = "  │ "
	rowMarkASCII = "  | "
)

// leftToRight is a letter that is drawn as nothing and is one of a script written from the
// left (firstFromTheLeft).
const leftToRight = "\u200e"

// firstFromTheLeft is mark for the rows of text: with a letter of rta's side before it where
// text has one of the other.
//
// A terminal that draws Hebrew and Arabic from the right may take the direction of a row
// from its first letter, and a mark has none. A row that a value goes on in would begin with
// the value's, and be drawn from the right whole: the mark stood at the right edge, and at
// the left one the words of the value that read like rta's.
func firstFromTheLeft(mark, text string) string {
	if strings.ContainsFunc(text, fromTheRight) {
		return leftToRight + mark
	}
	return mark
}

// fromTheRight reports whether r is, or stands for, a letter of a script written from the
// right, by the blocks Unicode keeps for those that are and those to come.
func fromTheRight(r rune) bool {
	return r >= 0x590 && r <= 0x8ff || r == 0x200f || r >= 0xfb1d && r <= 0xfdff || r >= 0xfe70 && r <= 0xfefc ||
		r >= 0x10800 && r <= 0x10fff || r >= 0x1e800 && r <= 0x1efff
}

// tabStop is how far apart the stops of a tab are.
const tabStop = 8

// Rows is text laid out on the rows of a terminal width cells wide, by the count of Cells,
// so that the terminal has no line left to wrap and the rows it draws are the rows there
// are. Every row of a line after its first begins with a mark that no value can write there.
//
// **For what a person agrees to that somebody else wrote part of.** A line that the
// terminal wraps goes on at the edge of the window as a line of its own would, so a record
// with spaces enough in it put "note: this grants nothing" there, under the line it belonged
// to and like the notes that are true. Behind the mark it reads as the value it is.
//
// Broken between words where the word that does not fit has a row to go on, and inside it
// where it is longer than one. A break stands for the one space it took the place of, and
// for no other: how many there are is part of what is shown. A tab is written as the spaces
// it stands for here, since where its stops are is the terminal's to say.
//
// text is what the terminal acts on already (Terminal), and may be styled: a style that
// goes over a break is taken off for the mark and put back after it. With no width text
// comes back as it is.
func Rows(text string, width int, ascii bool) string {
	if width <= 0 {
		return text
	}
	l := layout{first: max(width, 2), mark: rowMark}
	if ascii {
		l.mark = rowMarkASCII
	}
	l.mark = firstFromTheLeft(l.mark, text)
	l.behind = Cells(l.mark)
	l.next = max(width-l.behind, 2)
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			l.out.WriteByte('\n')
		}
		l.line(line)
	}
	return l.out.String()
}

// Held is text that was laid out for a terminal width cells wide, with each line that the
// terminal would break by itself all the same laid out by Rows.
//
// **An answer is laid out by the count that draws a character and its marks as one**, which
// keeps the columns of a table straight on text in most scripts, and which most terminals do
// not draw by (Cells). One letter under eighty marks is a single cell of a table and a row of
// the window, so what a value had after them began a row, where rta's own lines begin: an agent
// that named such a record wrote a line of its own into the list of its calls.
//
// Marks that a terminal gives no cell are counted as none, so a name with an accent of its own
// stays on its line. A line that is longer by the count it was laid out by was left so on
// purpose, for the terminal to break and to copy whole.
func Held(text string, width int, ascii bool) string {
	if width <= 0 {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		// No character takes more cells than it has bytes, and most lines have none to spare.
		if len(line) > width && ansi.StringWidthWc(line) > width && ansi.StringWidth(line) <= width {
			lines[i] = Rows(line, width, ascii)
		}
	}
	return strings.Join(lines, "\n")
}

// Column is text laid out as Rows lays it out where a value stands beside its name or under
// it: every row but the first is behind indent, so all of them are in the column of the
// value, where no name begins, and none needs a mark. A line the value begins by itself is
// no different, for the same reason.
func Column(text string, width int, indent string) string {
	if width <= 0 {
		return text
	}
	l := layout{mark: firstFromTheLeft(indent, text)}
	l.behind = Cells(l.mark)
	l.first = max(width-l.behind, 2)
	l.next = l.first
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			l.out.WriteString("\n" + l.mark)
		}
		l.line(line)
	}
	return l.out.String()
}

// layout is a text on its way onto rows (Rows, Column).
type layout struct {
	// first is the cells the first row of a line has, and next the ones the others have
	// after their mark.
	first, next int
	// mark is what those begin with, and behind the cells it takes by the count of the text:
	// it is a line of a box, and as wide as the terminal draws one.
	mark   string
	behind int
	out    strings.Builder
	// style is the sequences in force where the text is written to.
	style []string
}

// onRow is a piece of a row: text, the cells it takes, whether a line may be broken at it
// and whether it is a sequence the terminal acts on.
type onRow struct {
	text       string
	cells      int
	space, act bool
}

// line writes one line of the text.
func (l *layout) line(line string) {
	pieces := l.pieces(line)
	var row []onRow
	used, room, carried, full := 0, l.first, false, false
	brk := func(rest []onRow) {
		l.row(row, carried)
		if len(l.style) > 0 {
			l.out.WriteString(ansi.ResetStyle)
		}
		l.out.WriteByte('\n')
		row, used, room, carried, full = slices.Clone(rest), cellsOf(rest), l.next, true, false
	}
	for i := 0; i < len(pieces); i++ {
		p := pieces[i]
		if p.act {
			row = append(row, p)
			continue
		}
		// Only now: a space at the very end of a line that is as wide as the window is no
		// reason for a row with nothing on it.
		if full {
			brk(nil)
		}
		if p.text == "\t" {
			from := used
			if carried {
				from += l.behind
			}
			p.cells = min(tabStop-from%tabStop, max(room-used, 1))
			p.text = strings.Repeat(" ", p.cells)
		}
		if used+p.cells > room {
			if p.space {
				full = true
				continue
			}
			var word []onRow
			if at := lastSpace(row); at > 0 && l.fits(row[at+1:], pieces[i:]) {
				row, word = row[:at], row[at+1:]
			}
			brk(word)
		}
		row, used = append(row, p), used+p.cells
	}
	l.row(row, carried)
}

// pieces is line as what its rows are made of. What is wider than a row by itself, a letter
// under more marks than a window has cells, is taken apart into its characters.
func (l *layout) pieces(line string) []onRow {
	out := make([]onRow, 0, len(line))
	for line != "" {
		piece, cells, drawn := firstDrawn(line, atMost)
		line = line[len(piece):]
		switch {
		case piece == "\t":
			out = append(out, onRow{text: piece, cells: 1, space: true})
		case !drawn:
			// Any other control character would move the cursor, to the edge of the window
			// for one, which is where nothing but a line begins.
			if piece[0] == ansi.ESC {
				out = append(out, onRow{text: piece, act: true})
			}
		case cells > min(l.first, l.next):
			for _, r := range piece {
				out = append(out, onRow{text: string(r), cells: atMost(r)})
			}
		default:
			out = append(out, onRow{text: piece, cells: cells, space: piece == " "})
		}
	}
	return out
}

// lastSpace is where the last space of row is, or -1 where nothing but spaces stands before
// it: broken there, a line that is indented would begin with an empty row.
func lastSpace(row []onRow) int {
	at, begun := -1, false
	for i, p := range row {
		switch {
		case p.space && begun:
			at = i
		case !p.space && !p.act:
			begun = true
		}
	}
	return at
}

// fits reports whether the word that begins as head and goes on in rest has room on a row.
func (l *layout) fits(head, rest []onRow) bool {
	cells := cellsOf(head)
	for _, p := range rest {
		if p.space || cells > l.next {
			break
		}
		cells += p.cells
	}
	return cells <= l.next
}

func cellsOf(row []onRow) int {
	cells := 0
	for _, p := range row {
		cells += p.cells
	}
	return cells
}

// row writes one row, behind the mark where it carries a line on.
func (l *layout) row(row []onRow, carried bool) {
	if carried {
		l.out.WriteString(l.mark)
		l.out.WriteString(strings.Join(l.style, ""))
	}
	for _, p := range row {
		l.out.WriteString(p.text)
		switch {
		case !p.act || !strings.HasPrefix(p.text, "\x1b[") || !strings.HasSuffix(p.text, "m"):
		case p.text == ansi.ResetStyle || p.text == "\x1b[0m":
			l.style = nil
		default:
			l.style = append(l.style, p.text)
		}
	}
}
