// Package measure says how many cells of a terminal a text takes, and cuts, breaks and sets
// it out by that.
//
// **There are two counts, and a terminal draws by one of them.** The older gives each
// character its cells and adds them up, so a Thai letter and the vowel after it are two, and
// a family of three joined into one picture is six. The other draws a character and what
// joins it as one, and a terminal that does so says it when it is asked (mode 2027). A
// layout made by the other of the two is wrong by as many cells as they differ: the column
// after a name in Thai stood to the right of its heading, and after a letter under eighty
// vowels it stood outside the window.
//
// lipgloss and the plain functions of x/ansi always go by the second, whatever the terminal
// does. What is laid out on a screen is measured here instead, which a test holds the
// renderers to (TestTheRenderersMeasureHere).
//
// Cutting and breaking are written out here, and not left to the functions of x/ansi that
// take a count: those decide by the second whether a text has to be cut at all, and take a
// digit in a box (1, U+FE0F, U+20E3) for one cell where its own measure says two. Forty of
// them were cut to a column of forty cells and filled eighty.
package measure

import (
	"iter"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/charmbracelet/x/ansi"
)

// apart says that the terminal gives every character cells of its own.
//
// One for the process, which has one terminal, and read by whatever draws for it on any
// goroutine. Not set is the count a table for a pipe or a file is laid out by, and the one
// for a command that ends before a terminal could answer what it draws by.
var apart atomic.Bool

// By has everything here go by the count of m, and reports whether it went by the other.
func By(m ansi.Method) (changed bool) {
	return apart.Swap(m == ansi.WcWidth) != (m == ansi.WcWidth)
}

// Method is the count everything here goes by.
func Method() ansi.Method {
	if apart.Load() {
		return ansi.WcWidth
	}
	return ansi.GraphemeWidth
}

// Width is the cells of the widest line of s. Escape sequences take none.
func Width(s string) int {
	m := Method()
	if !strings.Contains(s, "\n") {
		return m.StringWidth(s)
	}
	widest := 0
	for line := range strings.SplitSeq(s, "\n") {
		widest = max(widest, m.StringWidth(line))
	}
	return widest
}

// Truncate is s where it has no more than width cells, and otherwise as much of it as fits
// before tail. The escape sequences after the cut are kept, so that a style ends.
func Truncate(s string, width int, tail string) string {
	m := Method()
	if m.StringWidth(s) <= width {
		return s
	}
	room := width - m.StringWidth(tail)
	if room < 0 {
		return ""
	}
	var b strings.Builder
	at := 0
	for piece, cells := range pieces(m, s) {
		if room -= cells; room < 0 {
			b.WriteString(tail)
			break
		}
		b.WriteString(piece)
		at += len(piece)
	}
	for rest := s[at:]; ; {
		esc := strings.IndexByte(rest, escape)
		if esc < 0 {
			return b.String()
		}
		seq := sequence(rest[esc:])
		b.WriteString(seq)
		rest = rest[esc+len(seq):]
	}
}

// TruncateLeft is s without its first width cells, behind prefix where any of it is left. A
// character the cut goes through is kept whole, and so are the escape sequences before it.
func TruncateLeft(s string, width int, prefix string) string {
	if width <= 0 {
		return s
	}
	var b strings.Builder
	at := 0
	for piece, cells := range pieces(Method(), s) {
		if width -= cells; width < 0 {
			return b.String() + prefix + s[at:]
		}
		if piece[0] == escape {
			b.WriteString(piece)
		}
		at += len(piece)
	}
	return b.String()
}

// Wordwrap breaks s between words into lines of width cells, a longer word left whole.
func Wordwrap(s string, width int, breakpoints string) string {
	return Method().Wordwrap(s, width, breakpoints)
}

// Hardwrap breaks s into lines of width cells, in a word as well as between two.
func Hardwrap(s string, width int, keepSpace bool) string {
	return held(Method().Hardwrap(s, width, keepSpace), width)
}

// Wrap breaks s between words into lines of width cells, and in a word longer than one.
func Wrap(s string, width int, breakpoints string) string {
	return held(Method().Wrap(s, width, breakpoints), width)
}

// held is s, broken into lines of width cells by x/ansi, with those broken again that are
// longer: it breaks no cluster, and a letter under eighty vowels is one of eighty-one cells
// on a terminal that draws them apart.
func held(s string, width int) string {
	m := Method()
	if width < 1 || Width(s) <= width {
		return s
	}
	var b strings.Builder
	used := 0
	for piece, cells := range pieces(m, s) {
		switch {
		case piece == "\n":
			used = 0
		case used > 0 && used+cells > width:
			b.WriteByte('\n')
			used = cells
		default:
			used += cells
		}
		b.WriteString(piece)
	}
	return b.String()
}

// Center is text in the middle of width by height cells, each line in the middle of its own
// as lipgloss.Place has it, and as it comes in a direction it has no room to spare in.
func Center(width, height int, text string) string {
	lines, wide := strings.Split(text, "\n"), Width(text)
	if wide < width {
		for i, line := range lines {
			spare := width - Width(line)
			lines[i] = strings.Repeat(" ", spare/2) + line + strings.Repeat(" ", spare-spare/2)
		}
	}
	spare := max(height-len(lines), 0)
	blank := strings.Repeat(" ", max(wide, width))
	above, below := slices.Repeat([]string{blank}, spare/2), slices.Repeat([]string{blank}, spare-spare/2)
	return strings.Join(slices.Concat(above, lines, below), "\n")
}

// Beside is right drawn to the right of left, line by line from the top.
func Beside(left, right string) string {
	a, b := strings.Split(left, "\n"), strings.Split(right, "\n")
	wide := Width(left)
	out := make([]string, max(len(a), len(b)))
	for i := range out {
		if i < len(a) {
			out[i] = a[i]
		}
		if i < len(b) {
			out[i] += strings.Repeat(" ", wide-Width(out[i])) + b[i]
		}
	}
	return strings.Join(out, "\n")
}

const escape = '\x1b'

// pieces are what s is drawn of, in order, each with the cells it takes: an escape sequence
// or a control character, which take none, and otherwise the least that a terminal counting
// by m draws at one place. What follows a character without cells of its own goes with it.
func pieces(m ansi.Method, s string) iter.Seq2[string, int] {
	return func(yield func(string, int) bool) {
		for s != "" {
			if c := s[0]; c == escape {
				seq := sequence(s)
				if !yield(seq, 0) {
					return
				}
				s = s[len(seq):]
				continue
			} else if c < utf8Lead && (len(s) == 1 || s[1] < utf8Lead) {
				cells := 1
				if c < ' ' || c == '\x7f' {
					cells = 0
				}
				if !yield(s[:1], cells) {
					return
				}
				s = s[1:]
				continue
			}
			cluster, cells := ansi.FirstGraphemeCluster(s, m)
			s = s[len(cluster):]
			if m == ansi.WcWidth {
				from, taken := 0, 0
				for i, r := range cluster {
					wide := m.StringWidth(string(r))
					if i > from && wide > 0 {
						if !yield(cluster[from:i], taken) {
							return
						}
						from, taken = i, 0
					}
					taken += wide
				}
				cluster, cells = cluster[from:], taken
			}
			if !yield(cluster, cells) {
				return
			}
		}
	}
}

// utf8Lead is the first byte that is no character by itself.
const utf8Lead = 0x80

// sequence is the escape sequence s begins with.
func sequence(s string) string {
	_, _, n, _ := ansi.DecodeSequence(s, 0, nil)
	return s[:max(n, 1)]
}
