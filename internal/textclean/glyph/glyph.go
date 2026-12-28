// Package glyph is textclean's rule for which characters a reader sees as
// themselves, for the places that have to agree about it: textclean.Record,
// which quotes a record holding one a reader would not see, shellquote.Arg,
// which spells one by its bytes in a command a person is shown and pastes,
// and the TUI's spelling of a call (plugin.Surface.Call), which quotes a
// box's value holding one.
//
// A package of its own because they could not share the rule otherwise: every
// plugin is built with pkg/plugin, and with shellquote, which quotes the
// commands its hints name, and textclean would bring the terminal's libraries
// and the pattern of every credential into each. A copy in each is how they came
// to disagree. shellquote asked unicode.IsPrint alone, so a record ending in a
// Hangul filler was shown quoted, its filler named, on the refusal that handed on
// a grant command with the same record in plain single quotes — reading as the
// bare record, which is not the one the command grants.
package glyph

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// Reorders reports whether r makes the order a string is stored in and the
// order it is displayed in differ: the bidi embeddings, overrides and isolates
// (LRE RLE PDF LRO RLO, LRI RLI FSI PDI). These are the Trojan Source class
// (CVE-2021-42574): what a reader sees and what is there differ, with no
// invalid character anywhere for a control-character check to catch.
//
// pkg/plugin refuses them in a declaration and textclean takes them out of a
// result, from this one set, so the two cannot disagree. The marks U+200E and
// U+200F are not in it: they move only the neutral characters beside them,
// and text copied out of right-to-left software is full of them (Hidden).
func Reorders(r rune) bool {
	return (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}

// Hidden reports whether r occupies no space and carries meaning anyway, and
// has no case in a short label or a value somebody is shown: zero-width space,
// the directional marks that pair with the overrides (Reorders), the byte
// order mark used mid-string, the word joiner and the invisible maths
// operators, and the tag block.
//
// The sharp one is the tag block. U+E0000-U+E007F are a full invisible ASCII
// alphabet that renders as nothing, survives copy and paste, and arrives at a
// model as tokens: the standard way instructions are smuggled past a person
// reviewing text they were shown.
//
// The set is deliberately narrower than "all the invisible ranges", because
// the obvious wide version breaks text people write and values people keep:
//
//   - U+200C ZWNJ and U+200D ZWJ build emoji sequences and select letter forms
//     in Persian, Hindi and Devanagari. Refusing them refuses a language, and
//     dropping them from a result corrupts somebody's filename.
//   - A variation selector picks how the character before it is drawn: an
//     emoji's colour form, and in the supplement block the variant of an
//     ideograph a Japanese name is registered with. A long run of them can
//     carry bytes nobody sees — debug.ansi names and decodes one — but reading
//     them takes a decoding step the tag block does not, and a rule that
//     broke every name using one to stop a run is the wrong trade.
//
// pkg/plugin refuses these in a declaration and textclean takes them out of a
// result, from this one set.
func Hidden(r rune) bool {
	switch {
	case r == 0x200b, // ZERO WIDTH SPACE
		r == 0x200e, r == 0x200f, // LRM, RLM — the marks beside the overrides
		r == 0xfeff,                  // ZWNBSP / BOM, meaningless anywhere but the first byte
		r >= 0x2060 && r <= 0x2064,   // word joiner, invisible times/separator/plus
		r >= 0xe0000 && r <= 0xe007f: // the tag block
		return true
	}
	return false
}

// Seen reports whether a reader sees r as itself: a letter, a mark, a
// number, a punctuation mark, a symbol or the ASCII space (strconv.IsPrint),
// and not one a renderer draws as nothing — a default-ignorable code point
// or a variation selector, the classes the grant matcher already reads as
// nothing (internal/grant's onlyDots) — nor one it draws as an empty cell,
// nor the one mark the fonts that cover it draw as nothing.
//
// Those last three are named by code point because no property holds them.
// U+2800, the Braille pattern with no dots raised, and U+1D159, the musical
// null notehead, are symbols to Unicode, neither space nor ignorable, and
// every font draws them as a blank: "prod/db" followed by either one read
// as the bare record, the same way a no-break space did. The Braille blank
// is the one people reach for when a name has to look empty and not be.
//
// U+16FE4, the Khitan Small Script filler, is a mark to Unicode and not a
// default-ignorable one, so strconv counts it printable, but it only says
// how a cluster of Khitan characters is laid out, and the fonts that cover
// it — Noto's three Khitan Small Script faces — draw it as nothing, so
// "prod/db" and the filler read as "prod/db" there. Where no font covers it
// a renderer draws its box for a missing glyph, which a reader does see;
// counted unseen, it is quoted and named on every screen, which costs
// nothing where the box would have shown it anyway.
func Seen(r rune) bool {
	return strconv.IsPrint(r) && r != 0x2800 && r != 0x1d159 && r != 0x16fe4 &&
		!unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) &&
		!unicode.Is(unicode.Variation_Selector, r)
}

// Name is a name read off a disk, a bucket or a store as a list of them
// shows it: as it is when it reads as itself, spaces and accents included, and
// Quote otherwise. One with a space at either end, which draws as nothing, or
// opening with a quotation mark is quoted too, so a name shown as it is can
// never be mistaken for one shown quoted. So is a name that is only an
// ellipsis, the label a tree gives the leaf standing for the entries it does
// not list (view.CutLabel): the machine formats drop that leaf by its label,
// and an entry of that name would go with it. textclean.Name and the plugin
// SDK's ListedName are this, in the one place so that they cannot disagree.
func Name(s string) string {
	if s != "" && s != "…" && s[0] != '"' && utf8.ValidString(s) && strings.TrimSpace(s) == s &&
		!strings.ContainsFunc(s, func(r rune) bool { return r != ' ' && !Seen(r) }) {
		return s
	}
	return Quote(s)
}

// Quote is s as a JSON string, with every character a reader would not see as
// itself (Seen) named by its code point and every byte that is not UTF-8 by
// its value: the one spelling from which a person can tell two values apart
// that would draw alike. The ASCII space is kept as it is, since inside the
// quotes it can be seen. It is how textclean.Record shows a record that does
// not read as itself, how a list of names draws one (Name), and how the
// TUI's spelling of a call quotes a box's value.
//
// strconv.Quote asks strconv.IsPrint, which counts a Hangul filler, a
// Braille blank and a variation selector printable and leaves them raw, so
// a value ending in one read, quoted, as the value without it.
//
// **JSON's escapes, not Go's.** An agent is shown a name only as its
// drawing: an MCP answer carries a table's rows and not its values, so the
// cell is all it has to pass the name back with. Read as a JSON string, the
// drawing is the name, byte for byte, and JSON is the one grammar every
// agent already writes its arguments in. Go's quoting agreed with it on a
// line break, a tab and a code point under U+10000, and nowhere else: an
// escape character came out as Go's \x escape, a bell and a vertical tab as
// letters JSON has no escape for, and the tag block as \U and eight digits,
// none of which JSON reads, so the drawing an agent decoded was refused or,
// stripped of the backslash, another name. Past U+FFFF a character is
// written as the two halves of its UTF-16 surrogate pair, the only spelling
// JSON has for it.
//
// A byte that is not UTF-8 has no JSON, since a JSON string is Unicode, and
// is named as Go names it: two hex digits after \x. No argument an agent
// sends can hold such a byte, so there is no name to pass back, and a
// drawing that no JSON reads cannot be decoded into another one either, as
// the replacement character a lenient decoder writes in its place would be.
//
// What a person reads loses a little: a code point past U+FFFF is two
// escapes rather than one, so a tag character reads as its pair and not as
// the number a chart gives it. Rare, and what the drawing is for is still
// there: that the name holds a character nobody sees, and how many.
func Quote(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteByte(s[i])
		case r == ' ' || Seen(r):
			b.WriteString(s[i : i+size])
		default:
			writeEscape(&b, r)
		}
		i += size
	}
	b.WriteByte('"')
	return b.String()
}

// letterEscapes are the controls JSON writes as a backslash and a letter.
// Go has two more, for the bell and the vertical tab, which JSON does not.
var letterEscapes = map[rune]byte{'\b': 'b', '\f': 'f', '\n': 'n', '\r': 'r', '\t': 't'}

// writeEscape writes r as JSON escapes it: a letter for the five controls
// that have one, a code point under U+10000 as \u and four hex digits, and
// one past it as the two of its surrogate pair.
func writeEscape(b *strings.Builder, r rune) {
	if letter, ok := letterEscapes[r]; ok {
		b.WriteByte('\\')
		b.WriteByte(letter)
		return
	}
	if r > 0xffff {
		hi, lo := utf16.EncodeRune(r)
		fmt.Fprintf(b, `\u%04x\u%04x`, hi, lo)
		return
	}
	fmt.Fprintf(b, `\u%04x`, r)
}

// Escape is r as Quote writes one that a reader would not see, for a caller with a reason of
// its own to write one out.
func Escape(r rune) string {
	var b strings.Builder
	writeEscape(&b, r)
	return b.String()
}

// ASCII is s with every character outside ASCII written as Quote escapes one, for a terminal
// that reads something other than UTF-8 (internal/charset). What is ASCII is left as it is,
// a backslash too, so it says the same of its own answer.
func ASCII(s string) string {
	if !strings.ContainsFunc(s, outsideASCII) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	for _, r := range s {
		if outsideASCII(r) {
			writeEscape(&b, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func outsideASCII(r rune) bool { return r > unicode.MaxASCII }

// HoldsEscape reports whether s holds, as text of its own, what a character is written as
// where it is spelled out: \u and four hex digits. Drawn as it is, such a text is the
// drawing of another one.
func HoldsEscape(s string) bool {
	for {
		_, after, found := strings.Cut(s, `\u`)
		if !found {
			return false
		}
		if len(after) >= 4 && strings.Trim(after[:4], "0123456789abcdefABCDEF") == "" {
			return true
		}
		s = after
	}
}

// Unquote is the value Quote spelled as s, and ok is false for any s Quote
// never writes: no quotes around it, an escape JSON has no reading for, a
// surrogate half with no other half, or a character Quote would have
// escaped standing as it is. Proved rather than parsed leniently: a reading
// is accepted only when quoting it again gives s, so no two texts are read
// as one value, which is what a judge comparing records byte for byte needs
// from what reads a drawing back.
//
// Not strconv.Unquote, which reads Go's quoting and no surrogate pair, and
// not encoding/json, which reads no byte that is not UTF-8: Quote writes
// both, so only its own inverse reads every drawing it makes.
func Unquote(s string) (string, bool) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	body := s[1 : len(s)-1]
	var b strings.Builder
	b.Grow(len(body))
	for i := 0; i < len(body); {
		if body[i] != '\\' {
			b.WriteByte(body[i])
			i++
			continue
		}
		n, ok := readEscape(&b, body[i:])
		if !ok {
			return "", false
		}
		i += n
	}
	v := b.String()
	if Quote(v) != s {
		return "", false
	}
	return v, true
}

// readEscape reads the escape esc opens with into b, and says how many bytes
// it took: two for a letter or a quoted quotation mark or backslash, four
// for a byte, six for a code point and twelve for a surrogate pair.
func readEscape(b *strings.Builder, esc string) (int, bool) {
	if len(esc) < 2 {
		return 0, false
	}
	switch c := esc[1]; c {
	case '"', '\\':
		b.WriteByte(c)
		return 2, true
	case 'x':
		raw, ok := hexBytes(esc, 2, 1)
		if !ok {
			return 0, false
		}
		b.Write(raw)
		return 4, true
	case 'u':
		r, ok := hexRune(esc, 2)
		if !ok {
			return 0, false
		}
		if !utf16.IsSurrogate(r) {
			b.WriteRune(r)
			return 6, true
		}
		if len(esc) < 12 || esc[6] != '\\' || esc[7] != 'u' {
			return 0, false
		}
		lo, ok := hexRune(esc, 8)
		if !ok {
			return 0, false
		}
		pair := utf16.DecodeRune(r, lo)
		if pair == utf8.RuneError {
			return 0, false
		}
		b.WriteRune(pair)
		return 12, true
	}
	for r, letter := range letterEscapes {
		if esc[1] == letter {
			b.WriteRune(r)
			return 2, true
		}
	}
	return 0, false
}

// hexBytes reads the n bytes the hex digits of s spell from from on, two
// digits to a byte.
func hexBytes(s string, from, n int) ([]byte, bool) {
	if len(s) < from+2*n {
		return nil, false
	}
	raw, err := hex.DecodeString(s[from : from+2*n])
	return raw, err == nil
}

// hexRune reads the code unit the four hex digits of s spell from from on.
func hexRune(s string, from int) (rune, bool) {
	raw, ok := hexBytes(s, from, 2)
	if !ok {
		return 0, false
	}
	return rune(raw[0])<<8 | rune(raw[1]), true
}

// ReadName is the name a list of names drew as cell (Name): cell itself when
// it is a name drawn as it is, the name inside the quotes when it is one
// drawn quoted, and ok false for a cell Name draws for no name at all — a
// name that reads as itself in quotation marks, which Name never draws, or
// the lone ellipsis a tree's cut leaf is labelled with.
//
// For an answer to a call that names something by its drawing. An agent
// shown a name only as its cell copies the cell, quotes and all, and a call
// on that spelling names another object or none: the not-found answer can
// hand over the call on the name instead, and the gate's refusal can say so
// before it asks a person for a grant on a record nobody meant.
func ReadName(cell string) (string, bool) {
	if Name(cell) == cell {
		return cell, true
	}
	if name, ok := Unquote(cell); ok && Name(name) == cell {
		return name, true
	}
	return "", false
}
