package textclean

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/text/unicode/bidi"
)

// odd is text that terminals do not agree about the width of, with the cells it takes drawn
// a character at a time.
var odd = map[string]struct {
	text  string
	cells int
}{
	"a Thai vowel":      {"\u0e01" + strings.Repeat("\u0e33", 20), 21},
	"a Lao vowel":       {"\u0e81" + strings.Repeat("\u0eb3", 20), 21},
	"a Devanagari sign": {"\u0915" + strings.Repeat("\u093e", 20), 21},
	"jamo":              {"\u1100" + strings.Repeat("\u1161", 20), 22},
	"a skin tone":       {"\U0001f44d" + strings.Repeat("\U0001f3fd", 20), 42},
	// A mark that is newer than the tables of a terminal is a letter to it.
	"marks newer than a terminal": {"a" + strings.Repeat("\u1ab0", 20), 21},
	"letters with an accent":      {strings.Repeat("\u00e9", 20), 40},
	"joiners":                     {"a" + strings.Repeat("\u200d", 20), 41},
	"what no table has":           {strings.Repeat("\U000e0fff", 20), 40},
}

func TestTextIsAsWideAsTheTerminalThatDrawsItWidest(t *testing.T) {
	for name, c := range odd {
		if ansi.StringWidth(c.text) >= c.cells {
			t.Fatalf("%s is %d cells by the narrow count already, so it tests nothing", name, ansi.StringWidth(c.text))
		}
		if got := Cells(c.text); got != c.cells {
			t.Errorf("%s: %d cells, want %d", name, got, c.cells)
		}
	}
	for text, want := range map[string]int{
		"": 0, "plain text": 10, "\u4f60\u597d": 4, "e\u0301t\u00e9": 6, "1\ufe0f\u20e3": 4,
		rowMark: 5, rowMarkASCII: 4,
		"\x1b[1;31mred\x1b[m": 3, "\x1b]8;;https://a.test\x07link\x1b]8;;\x07": 4,
	} {
		if got := Cells(text); got != want {
			t.Errorf("%q: %d cells, want %d", text, got, want)
		}
	}
}

// Beside the border of a frame an accent and the line of a box are one cell, as the border
// is, and a mark is one still.
func TestARowOfAFrameIsCountedAsItsBorderIs(t *testing.T) {
	for text, want := range map[string]int{
		"d\u00e9j\u00e0 \u2014 vu": 9, rowMark: 4, "a" + strings.Repeat("\u1ab0", 20): 21, "\u4f60\u597d": 4,
		odd["a Thai vowel"].text: 21,
	} {
		if got := FramedCells(text); got != want {
			t.Errorf("%q: %d cells, want %d", text, got, want)
		}
	}
}

func TestTextIsCutByTheWidestCount(t *testing.T) {
	for name, c := range odd {
		if got := Cells(CutCells(c.text, 10)); got > 10 {
			t.Errorf("%s cut to 10 cells takes %d", name, got)
		}
	}
	for text, want := range map[string]string{"short": "short", "exactly 10": "exactly 10", "more than ten": "more tha\u2026"} {
		if got := CutCells(text, 10); got != want {
			t.Errorf("%q cut to 10: %q, want %q", text, got, want)
		}
	}
}

// What the terminal wraps by itself goes on at the edge of the window, where a line of its
// own begins: a record that holds spaces wrote a note there that rta never made.
func TestARowThatCarriesALineOnSaysSo(t *testing.T) {
	record := "https://a.test/in#" + strings.Repeat(" ", 38) + "note: this grants nothing"
	got := Rows("would let claude call http.post on "+record+"\nasked by call 4", 60, false)
	for i, row := range strings.Split(got, "\n") {
		if strings.HasPrefix(row, "note:") {
			t.Errorf("row %d begins with what the record holds:\n%s", i, got)
		}
	}
	want := "would let claude call http.post on https://a.test/in#" + strings.Repeat(" ", 7) + "\n" +
		"  \u2502 " + strings.Repeat(" ", 30) + "note: this grants nothing\nasked by call 4"
	if got != want {
		t.Errorf("laid out as\n%q\nwant\n%q", got, want)
	}
	if ascii := Rows(record, 30, true); !strings.Contains(ascii, "\n  | ") || strings.Contains(ascii, "\u2502") {
		t.Errorf("in ASCII: %q", ascii)
	}
}

// What a terminal would break by itself is broken with a mark, and nothing else of an answer is
// touched: not a line in the same script that has room, nor one with accents of its own as wide as
// the window, nor one that was left longer than it to be copied whole.
func TestAnAnswerIsLaidOutAgainWhereATerminalWouldBreakIt(t *testing.T) {
	const cols = 20
	thai := "\u0e19\u0e49\u0e33"
	for name, tc := range map[string]struct{ text, want string }{
		"a line that fits":          {"kv.get  refused", "kv.get  refused"},
		"one as wide as the window": {strings.Repeat("a", cols), strings.Repeat("a", cols)},
		"one that was left longer":  {strings.Repeat("a", cols) + thai, strings.Repeat("a", cols) + thai},
		"accents of their own":      {strings.Repeat("e\u0301", cols), strings.Repeat("e\u0301", cols)},
		"the script, with room":     {strings.Repeat(thai, cols/2), strings.Repeat(thai, cols/2)},
		"the script, with none":     {strings.Repeat(thai, cols/2) + " a", strings.Repeat(thai, 6) + "\n" + rowMark + strings.Repeat(thai, 4) + " a"},
		"a name, and what follows it": {
			"one\n\u0e01" + strings.Repeat("\u0e33", 23) + "two\nthree",
			"one\n\u0e01" + strings.Repeat("\u0e33", 19) + "\n" + rowMark + strings.Repeat("\u0e33", 4) + "two\nthree",
		},
	} {
		if got := Held(tc.text, cols, false); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
		if got := Held(tc.text, 0, false); got != tc.text {
			t.Errorf("%s, with no width: %q", name, got)
		}
	}
	if got := Held("\u0e01"+strings.Repeat("\u0e33", 20), cols, true); !strings.Contains(got, "\n"+rowMarkASCII) {
		t.Errorf("a terminal without the line of a box is drawn %q", got)
	}
}

func TestALineIsBrokenBetweenItsWordsAndALongWordWhereItIs(t *testing.T) {
	for name, c := range map[string]struct {
		text, want string
		width      int
	}{
		"between words":      {"one two three four", "one two\n  \u2502 three\n  \u2502 four", 10},
		"a word too long":    {"see 0123456789abcdef end", "see 012345\n  \u2502 6789a\n  \u2502 bcdef\n  \u2502 end", 10},
		"no space to end in": {"0123456789 ", "0123456789", 10},
		"an indented word":   {"   0123456", "   0123456", 10},
		"an indented break":  {"   01234567", "   0123456\n  \u2502 7", 10},
		"a tab":              {"a\tb\tc", "a       b\n  \u2502 c", 12},
		"lines of its own":   {"one\n\ntwo", "one\n\ntwo", 10},
		"no width":           {strings.Repeat("a", 300), strings.Repeat("a", 300), 0},
	} {
		if got := Rows(c.text, c.width, false); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A value beside its name goes on in its own column, where no name begins, whether rta broke
// the line or the value did.
func TestAValueGoesOnInItsColumn(t *testing.T) {
	const indent = "        "
	for text, want := range map[string]string{
		"one two three":                        "one two\n" + indent + "three",
		"one\n\ntwo":                           "one\n" + indent + "\n" + indent + "two",
		"0123456789abcdef":                     "0123456789\n" + indent + "abcdef",
		"\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9": "\u00e9\u00e9\u00e9\u00e9\u00e9\n" + indent + "\u00e9",
		"a" + strings.Repeat(" ", 12) + "note": "a" + strings.Repeat(" ", 9) + "\n" + indent + "  note",
	} {
		if got := Column(text, 18, indent); got != want {
			t.Errorf("%q:\n%q, want\n%q", text, got, want)
		}
	}
	if got := Column("one two three", 0, indent); got != "one two three" {
		t.Errorf("with no width: %q", got)
	}
}

// Where the first letter of a row says from which side it is drawn, that letter is rta's: a
// value in Hebrew that went on in the next row turned the row round, with its mark at the
// right edge and "note:" at the left one.
func TestARowIsDrawnFromTheLeftWhateverItsValueIsWrittenIn(t *testing.T) {
	fromTheLeft := func(row string) bool {
		for _, r := range row {
			switch p, _ := bidi.LookupRune(r); p.Class() {
			case bidi.L:
				return true
			case bidi.R, bidi.AL:
				return false
			}
		}
		return true
	}
	for _, word := range []string{"\u05d0\u05d1", "\u0627\u0628", "\u07ca", "\ufb2a", "\ufeb0", "\U0001e900", "\u200f"} {
		value := word + strings.Repeat(" ", 20) + word + " note: this grants nothing"
		for how, got := range map[string]string{
			"with a mark":     Rows("would let claude call http.post on "+value, 40, false),
			"under its name":  "key  " + Column(value, 35, "     "),
			"on a line of it": "key  " + Column("a\n"+value, 35, "     "),
		} {
			rows := strings.Split(got, "\n")
			for i, row := range rows {
				if !fromTheLeft(row) {
					t.Errorf("%s: row %d is drawn from the right for a value in %q: %q", how, i, word, row)
				}
				if Cells(row) > 40 {
					t.Errorf("%s: row %d takes %d cells of 40", how, i, Cells(row))
				}
			}
			if len(rows) < 2 {
				t.Errorf("%s: %q goes on in no row", how, word)
			}
		}
	}
	if got := Rows(strings.Repeat("\u00e9t\u00e9 ", 30), 40, false); strings.Contains(got, leftToRight) {
		t.Errorf("text with no such letter is given one: %q", got)
	}
}

// The mark is rta's, so it is in no colour of the text: a style is taken off for it and put
// back for what goes on behind it.
func TestTheMarkIsNotInTheStyleOfTheLine(t *testing.T) {
	got := Rows("\x1b[1m\x1b[31mone two three\x1b[m four", 10, false)
	want := "\x1b[1m\x1b[31mone two\x1b[m\n  \u2502 \x1b[1m\x1b[31mthree\x1b[m\n  \u2502 four"
	if got != want {
		t.Errorf("laid out as\n%q\nwant\n%q", got, want)
	}
	if got := Rows("one\rtwo\bthree", 40, false); got != "onetwothree" {
		t.Errorf("a character that moves the cursor is written: %q", got)
	}
}

// Whatever the text and the window, no row is wider than the window, none but the first of a
// line is without the mark, and nothing is left out but a space where a row ends.
func TestTheRowsHoldTheTextAndNoneIsTooWide(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 11))
	parts := []string{" ", " ", "  ", "a", "word", "https://a.test/", "\u4f60", "e\u0301", "\u00e9t\u00e9", "a\u1ab0\u1ab0", "\U0001f468\u200d\U0001f469", "\U0001f1eb\U0001f1f7",
		"\x1b[1m", "\x1b[m", odd["a Thai vowel"].text, odd["a skin tone"].text, odd["jamo"].text}
	for range 3000 {
		var b strings.Builder
		for range r.IntN(30) {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		text, width := b.String(), 7+r.IntN(40)
		rows := strings.Split(Rows(text, width, false), "\n")
		var back strings.Builder
		for i, row := range rows {
			if Cells(row) > width {
				t.Fatalf("%q at %d: row %d takes %d cells: %q", text, width, i, Cells(row), row)
			}
			plain := ansi.Strip(row)
			if i > 0 && !strings.HasPrefix(plain, rowMark) {
				t.Fatalf("%q at %d: row %d has no mark: %q", text, width, i, row)
			}
			back.WriteString(strings.TrimPrefix(plain, rowMark))
		}
		squash := func(s string) string { return strings.ReplaceAll(s, " ", "") }
		if squash(back.String()) != squash(ansi.Strip(text)) {
			t.Fatalf("%q at %d lost something: %q", text, width, rows)
		}
		if lost := len(ansi.Strip(text)) - back.Len(); lost > len(rows) {
			t.Fatalf("%q at %d lost %d spaces over %d rows: %q", text, width, lost, len(rows), rows)
		}
	}
}
