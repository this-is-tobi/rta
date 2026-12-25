package textclean

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/textclean/glyph"
)

// Quoted is s in quotation marks, on one line and in at most cells cells besides the mark of
// a cut, for a value that stands in a sentence of rta's own.
//
// **Always quoted, where Record and Name quote what does not read as itself.** A value that
// stood bare went on in the words around it: an agent that called a note
// `second — would add nothing` had its question say so. And a mark that only looks like the
// closing one is written out as the characters nobody sees are (glyph.Quote), or the value
// ends, for a reader, wherever the agent put one. So is the second of two that look like half
// of it, and an accent on nothing or on a mark, which is drawn as one of its own.
//
// What a cut takes off is said after the marks and not inside them, where an ellipsis is the
// value's. The whole of it is on the page that has room for it.
func Quoted(s string, cells int) string {
	for end := 0; end < len(s); {
		_, size := utf8.DecodeRuneInString(s[end:])
		if Cells(quotedText(s[:end+size])) > cells {
			return quotedText(s[:end]) + "…"
		}
		end += size
	}
	return quotedText(s)
}

func quotedText(s string) string {
	shown := glyph.Quote(s)
	if !strings.ContainsFunc(shown, func(r rune) bool { return likeQuote(r) || likeHalf(r) || unicode.Is(unicode.Mn, r) }) {
		return shown
	}
	var b strings.Builder
	// The mark Quote opens with is what an accent at the start would stand on.
	var half, bare bool
	for i, r := range shown {
		accent := unicode.Is(unicode.Mn, r)
		if likeQuote(r) || half && likeHalf(r) || bare && accent {
			b.WriteString(glyph.Escape(r))
		} else {
			b.WriteRune(r)
		}
		// An accent is drawn over the mark before it, and the one after it is beside that mark.
		if !accent {
			half, bare = likeHalf(r), i == 0 || unicode.IsSpace(r) || unicode.IsPunct(r)
		}
	}
	return b.String()
}

// likeQuote reports whether r is drawn as a double quotation mark, or as more than one mark,
// and is not `"`. What Unicode lists as confused with one (UTS 39), the quotation marks it has
// besides, and the accents and primes that stand by themselves as two strokes.
//
// Not the angle marks, which nobody takes for one, and not the Yiddish double yod, which is
// drawn as one and is a letter of its words.
func likeQuote(r rune) bool {
	switch r {
	case 0x00a8, 0x02ba, 0x02dd, 0x02ee, 0x02f5, 0x02f6, 0x030e, // accents and primes as letters of their own, and the mark over a letter
		0x0385, 0x1fcd, 0x1fce, 0x1fcf, 0x1fdd, 0x1fde, 0x1fdf, 0x1fed, 0x1fee, // Greek accents, two at once
		0x05f4, 0x1cd3, 0x3003, 0x1145a, // gershayim, nihshvasa, ditto, Newa double comma
		0x201c, 0x201d, 0x201e, 0x201f, 0x2e42, 0x301d, 0x301e, 0x301f, 0xff02, // double quotation marks
		0x2033, 0x2034, 0x2036, 0x2037, 0x2057, // primes, two and more
		0x275d, 0x275e, 0x2760, 0x1f676, 0x1f677, 0x1f678: // the same as ornaments
		return true
	}
	return false
}

// likeHalf reports whether r is drawn as one of the two strokes of a quotation mark, so that
// two of them in a row are drawn as one: two apostrophes ended a value for its reader as well
// as the mark itself. By itself it is the apostrophe of a word, and stays.
//
// Not the grave accent of ASCII, which leans the other way in the fonts of a terminal and
// opens every block of code in a note three at a time, and not the Hebrew yod, which is a
// letter that words double.
func likeHalf(r rune) bool {
	switch r {
	case '\'', 0x00b4, 0x0384, 0x1fbd, 0x1fbf, 0x1fef, 0x1ffd, 0x1ffe, // apostrophe, accents by themselves
		0x02b9, 0x02bb, 0x02bc, 0x02bd, 0x02be, 0x02bf, 0x02c8, 0x02ca, 0x02cb, 0x02d2, 0x02d3, 0x02f4, // modifier letters
		0x0374, 0x0559, 0x055a, 0x055b, 0x055d, 0x05f3, 0x07f4, 0x07f5, 0x2cff, // the marks of other scripts
		0x144a, 0x16cc, 0xa78b, 0xa78c, 0x16f51, 0x16f52, 0x1e94b, // letters that are a stroke
		0x2018, 0x2019, 0x201a, 0x201b, 0x2e32, 0xff07, 0xff40, // single quotation marks
		0x2032, 0x2035, 0x275b, 0x275c, 0x275f: // primes, ornaments
		return true
	}
	return false
}
