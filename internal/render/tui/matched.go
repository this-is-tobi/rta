package tui

import (
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/match"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Why an entry is in a list that a query narrowed, shown on the entry: the characters
// the query matched, marked in its ID, its title and its summary, in the catalogue,
// the search box and the command list alike.
//
// The marks are the matcher's own (match.Result.Marks), of how it found the entry, and
// never looked for by another rule here. An entry that a synonym found has none, and a
// row whose match is in what was cut from it has none either: the line above the bar has
// the whole of the one under the cursor.

// markStyle is how a matched character is drawn. The colour is what the eye finds first,
// and the underline and the bold are what is left of it on a terminal that shows none.
// Both, because an ID is bold already on the row under the cursor.
func markStyle() lipgloss.Style { return theme.AccentTxt.Underline(true).Bold(true) }

// drawMatched is shown in style, with the marks of whole drawn where shown has the same
// characters. shown is whole as a row has room for it: all of it, or cut at its end or in
// its middle, with an ellipsis for what is not there and blanks after it.
//
// The marks are of the whole text and are cut with it, since a word that lost its end is
// no longer what the query said, and a row that is cut inside the word that found it
// would show no reason at all.
func drawMatched(shown, whole string, marks []match.Mark, style lipgloss.Style) string {
	head := sameStart(shown, whole)
	tail := sameEnd(shown[head:], whole[head:])
	kept := []struct{ from, to, moved int }{
		{0, head, 0},
		{len(whole) - tail, len(whole), len(shown) - len(whole)},
	}
	var b strings.Builder
	at := 0
	draw := func(to int, style lipgloss.Style) {
		if to > at {
			b.WriteString(style.Render(shown[at:to]))
			at = to
		}
	}
	for _, m := range marks {
		for _, part := range kept {
			start, end := max(m.Start, part.from), min(m.End, part.to)
			if start >= end {
				continue
			}
			start, end = wholeCharacters(shown, start+part.moved, end+part.moved)
			draw(start, style)
			draw(end, markStyle())
		}
	}
	draw(len(shown), style)
	return b.String()
}

// sameStart is how many bytes a and b begin with that are the same characters.
func sameStart(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) {
		r, size := utf8.DecodeRuneInString(a[n:])
		if other, _ := utf8.DecodeRuneInString(b[n:]); other != r {
			break
		}
		n += size
	}
	return n
}

// sameEnd is sameStart for how they end.
func sameEnd(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) {
		r, size := utf8.DecodeLastRuneInString(a[:len(a)-n])
		if other, _ := utf8.DecodeLastRuneInString(b[:len(b)-n]); other != r {
			break
		}
		n += size
	}
	return n
}

// wholeCharacters is start up to end of s, widened to the characters a terminal draws
// as one: a letter with its accent, a syllable written as its letters. A style that
// changes inside one has it drawn as two, a cell wider than it was measured.
func wholeCharacters(s string, start, end int) (int, int) {
	for at := 0; at < end; {
		c, _ := ansi.FirstGraphemeCluster(s[at:], ansi.GraphemeWidth)
		next := at + max(len(c), 1)
		if at < start && start < next {
			start = at
		}
		end = max(end, min(next, len(s)))
		at = next
	}
	return start, end
}

// marksOn is the marks a result gives a text, or a part of one: where the text says more
// than the query was asked of, only the part is looked in.
func marksOn(by match.Result, text, part string) []match.Mark {
	at := strings.Index(text, part)
	if at < 0 {
		return nil
	}
	marks := by.Marks(part)
	for i := range marks {
		marks[i].Start += at
		marks[i].End += at
	}
	return marks
}

// rowMarks is what the catalogue's filter matched on the row of c, of its ID and of its
// summary. Nothing without a filter: the list keeps the answer to one that was closed
// while the answer was on its way.
//
// The matcher is asked again, for the one row as it is drawn, and finds it as it did among
// the others. The filter's own answer is of every row there is, after every key, and a page
// shows some thirty of them: the marks of all, written into it, cost a query many times
// what finding the rows did.
func rowMarks(l *list.Model, c plugin.Capability) (id, summary []match.Mark) {
	if l.FilterState() == list.Unfiltered {
		return nil, nil
	}
	found := rankItems(l.FilterValue(), []searchItem{itemOf(c)})
	if len(found) == 0 {
		return nil, nil
	}
	return found[0].Marks(c.ID), found[0].Marks(c.Summary)
}
