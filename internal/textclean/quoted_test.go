package textclean

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/textclean/glyph"
)

// What stands in a sentence of rta's own is in marks, whatever it is, so the sentence is
// rta's from the closing one on.
func TestQuotedKeepsAValueApartFromTheWordsAroundIt(t *testing.T) {
	for name, c := range map[string]struct{ value, want string }{
		"one word":            {"second", `"second"`},
		"nothing":             {"", `""`},
		"words of its own":    {"second · reveals nothing", `"second · reveals nothing"`},
		"a mark":              {`x" once`, `"x\" once"`},
		"a mark after a stop": {`x\" once`, `"x\\\" once"`},
		"a mark like it":      {"x" + string(rune(0x201d)) + " once", `"x\u201d once"`},
		"a wide mark":         {"x" + string(rune(0xff02)) + " once", `"x\uff02 once"`},
		"two short marks":     {"x" + string(rune(0x2033)) + " once", `"x\u2033 once"`},
		"a line of its own":   {"x\napprove it", `"x\napprove it"`},
		"a colour":            {"x" + string(rune(0x1b)) + "[2K", `"x\u001b[2K"`},
		"nothing seen":        {"x" + string(rune(0x200b)) + "y", `"x\u200by"`},
		"the other way round": {"x" + string(rune(0x202e)) + "y", `"x\u202ey"`},
		"no text":             {"x" + string([]byte{0xff}) + "y", `"x\xffy"`},
	} {
		if got := Quoted(c.value, 40); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// Every character that is drawn as a pair of short marks is written out, and so is the second
// of two that are drawn as one each: one after the other they are the closing mark as well.
// Built from their code points, since in most fonts nobody could tell them apart in this file.
func TestNothingInAQuotedValueLooksLikeItsEnd(t *testing.T) {
	spelled := func(r rune) string {
		return strings.Trim(glyph.Escape(r), `"`)
	}
	for _, r := range []rune{
		0x00a8, 0x02ba, 0x02dd, 0x02ee, 0x02f5, 0x02f6, 0x0385, 0x05f4, 0x1cd3, 0x1fcd, 0x1fde, 0x1fee,
		0x201c, 0x201d, 0x201e, 0x201f, 0x2033, 0x2034, 0x2036, 0x2037, 0x2057, 0x275d, 0x275e, 0x2760,
		0x2e42, 0x301d, 0x301e, 0x301f, 0x3003, 0xff02, 0x030e, 0x1145a, 0x1f676, 0x1f677, 0x1f678,
	} {
		if got, want := Quoted("x"+string(r)+" y", 40), `"x`+spelled(r)+` y"`; got != want {
			t.Errorf("U+%04X: %s, want %s", r, got, want)
		}
	}
	singles := []rune{
		'\'', 0x00b4, 0x02b9, 0x02bb, 0x02bc, 0x02bd, 0x02be, 0x02bf, 0x02c8, 0x02ca, 0x02cb, 0x02f4, 0x0374, 0x0384,
		0x055a, 0x05f3, 0x07f4, 0x07f5, 0x1fbd, 0x1fbf, 0x1fef, 0x1ffd, 0x1ffe, 0x2018, 0x2019, 0x201a, 0x201b,
		0x2032, 0x2035, 0x275b, 0x275c, 0x275f, 0xa78c, 0xff07, 0xff40,
	}
	for _, r := range singles {
		if got, want := Quoted("x"+string(r)+"s", 40), `"x`+string(r)+`s"`; got != want {
			t.Errorf("U+%04X alone: %s, want %s", r, got, want)
		}
		for _, second := range []rune{r, '\''} {
			if got, want := Quoted("x"+string(r)+string(second)+" y", 40), `"x`+string(r)+spelled(second)+` y"`; got != want {
				t.Errorf("U+%04X and U+%04X: %s, want %s", r, second, got, want)
			}
		}
	}
	accent := string(rune(0x301))
	for name, c := range map[string]struct{ value, want string }{
		"three in a row":           {"x''' y", `"x'\u0027\u0027 y"`},
		"two with an accent on it": {"x'" + accent + "' y", `"x'\u0301\u0027 y"`},
		"an accent on nothing":     {"x " + string(rune(0x30b)) + " y", `"x \u030b y"`},
		"an accent on a full stop": {"x." + string(rune(0x30b)) + " y", `"x.\u030b y"`},
		"an accent at the start":   {string(rune(0x30e)) + "y", `"\u030ey"`},
	} {
		if got := Quoted(c.value, 60); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// What people write keeps the marks they wrote it with.
func TestAQuotedValueKeepsItsApostrophes(t *testing.T) {
	curly, accent := string(rune(0x2019)), string(rune(0x301))
	for _, s := range []string{
		"don't", "l" + curly + "e" + accent + "te" + accent, "'one' and 'two'", "rock 'n' roll", "5' 11",
		string(rune(0xab)) + "deux" + string(rune(0xbb)), "```go", "a `b` c", "o" + string(rune(0x308)) + "de",
		"o" + string(rune(0x30b)) + "r",
	} {
		if got := Quoted(s, 40); got != `"`+s+`"` {
			t.Errorf("%s is written %s", s, got)
		}
	}
}

// However it is made, a value takes no more room than it is given, and the marks around what
// is left of it are whole: a cut is said after them.
func TestQuotedIsCutToItsRoom(t *testing.T) {
	marks := string(rune(0x301))
	for name, value := range map[string]string{
		"long":               strings.Repeat("a", 1<<20),
		"long and marked":    strings.Repeat(`"`, 200),
		"escaped to the end": strings.Repeat("a", 34) + string(rune(0x200b)) + strings.Repeat("b", 40),
		"wide":               strings.Repeat(string(rune(0x4e16)), 200),
		"one letter":         "e" + strings.Repeat(marks, 2000),
		"no text":            strings.Repeat(string([]byte{0xff}), 200),
	} {
		got := Quoted(value, 40)
		text, cut := strings.CutSuffix(got, `"…`)
		if !cut || !strings.HasPrefix(text, `"`) {
			t.Fatalf("%s: %.80s does not say it was cut", name, got)
		}
		if n := Cells(text + `"`); n > 40 {
			t.Errorf("%s: %d cells", name, n)
		}
		if rest := strings.NewReplacer(`\\`, "", `\"`, "").Replace(text[1:]); strings.ContainsAny(rest, `"`) {
			t.Errorf("%s: ends before its last mark: %s", name, got)
		}
		if i := strings.LastIndex(text, `\`); i >= 0 && strings.HasPrefix(text[i:], `\u`) && len(text)-i < 6 {
			t.Errorf("%s: cut inside a spelled character: %s", name, got)
		}
	}
	if got := Quoted(strings.Repeat("a", 38), 40); strings.Contains(got, "…") {
		t.Errorf("a value that fits is cut: %s", got)
	}
}
