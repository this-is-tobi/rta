package glyph_test

import (
	"encoding/json"
	"testing"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/internal/textclean/glyph"
	"github.com/this-is-tobi/rta/pkg/view"
)

// quoteFixtures are values whose quoting each says something: the controls
// Go and JSON escape differently (BEL, VT, ESC, DEL), the characters a reader
// does not see on either side of U+FFFF — the tag block and a supplementary
// variation selector are past it, where JSON needs a surrogate pair — and the
// ones Seen counts as seen, which stay as they are.
var quoteFixtures = []string{
	"", "plain", "a b", `say "hi"`, `back\slash`, "tab\there", "line\nbreak", "cr\rlf",
	"bel\a", "vt\v", "esc\x1b[31mred", "del\x7f", "nul\x00", "c1\u0085",
	"café", "東京", string(rune(0x1f600)), "it's", "<file>", "a/b",
	"prod/db" + string(rune(0x3164)), "prod/db" + string(rune(0x2800)), "prod/db" + string(rune(0x16fe4)),
	"vs" + string(rune(0xfe0f)), "vs16" + string(rune(0xe0100)), "nbsp" + string(rune(0xa0)) + "x",
	"a" + string(rune(0x202e)) + "b", "zw" + string(rune(0x200b)), "ls" + string(rune(0x2028)),
	"tag" + string([]rune{0xe0069, 0xe0067}), "notehead" + string(rune(0x1d159)),
}

// Quote names each character a reader does not see by its code point and
// keeps the rest as they are, and what it spells is a JSON string that reads
// back as the value, byte for byte: an agent shown a name drawn quoted passes
// the name on by decoding the drawing, as it decodes any JSON string.
func TestQuoteIsAJSONStringOfTheValueNamingWhatAReaderDoesNotSee(t *testing.T) {
	for _, s := range quoteFixtures {
		q := glyph.Quote(s)
		var back string
		if err := json.Unmarshal([]byte(q), &back); err != nil || back != s {
			t.Errorf("Quote(%q) = %s, which JSON reads back as %q (%v)", s, q, back, err)
		}
		for _, r := range q {
			if !glyph.Seen(r) {
				t.Errorf("Quote(%q) = %s keeps U+%04X as it is", s, q, r)
			}
		}
	}
	for _, s := range []string{"café", "東京", string(rune(0x1f600)), "it's", "<file>", "a/b"} {
		if got, want := glyph.Quote(s), `"`+s+`"`; got != want {
			t.Errorf("Quote(%q) = %s, want %s", s, got, want)
		}
	}
	for s, want := range map[string]string{
		"prod/db" + string(rune(0x3164)): `"prod/db\u3164"`,
		"esc\x1b[31m":                    `"esc\u001b[31m"`,
		"bel\a vt\v":                     `"bel\u0007 vt\u000b"`,
		"line\nbreak\ttab":               `"line\nbreak\ttab"`,
		"tag" + string(rune(0xe0069)):    `"tag\udb40\udc69"`,
	} {
		if got := glyph.Quote(s); got != want {
			t.Errorf("Quote(%q) = %s, want %s", s, got, want)
		}
	}
}

// A byte that is not UTF-8 has no JSON: a JSON string is Unicode, and no
// argument an agent sends can hold one. It is named by its value, which
// tells it apart from every other value and is no JSON at all, so no reader
// decoding the drawing takes it for a name it is not — U+FFFD, which a
// lenient decoder puts in such a byte's place, is another name.
func TestQuoteNamesAByteThatIsNotUTF8AsNoJSON(t *testing.T) {
	q := glyph.Quote("bad\xff")
	if q != `"bad\xff"` {
		t.Errorf(`Quote("bad\xff") = %s, want "bad\xff"`, q)
	}
	var back string
	if err := json.Unmarshal([]byte(q), &back); err == nil {
		t.Errorf("JSON reads %s as %q, a name that is not the one quoted", q, back)
	}
}

// Unquote reads back exactly what Quote writes, and refuses every other text:
// a reading is a value only when quoting it again gives the text, so no two
// texts are read as one value, and a text Quote never writes — Go's \x1b, a
// raw control, a lone surrogate, hex in capitals — reads as none.
func TestUnquoteReadsBackWhatQuoteWritesAndNothingElse(t *testing.T) {
	for _, s := range append(quoteFixtures, "bad\xff", "\xc3", "a\xff\xfeb") {
		if back, ok := glyph.Unquote(glyph.Quote(s)); !ok || back != s {
			t.Errorf("Unquote(Quote(%q)) = %q, %v", s, back, ok)
		}
	}
	for _, text := range []string{
		``, `"`, `plain`, `"open`, `close"`, `"a"b"`, `"\"`, `"\q"`, `"\u12"`, `"\ud800"`, `"\udc00x"`,
		`"\ud800\u0041"`, `"\x1b"`, `"\a"`, `"\U000e0041"`, "\"raw\ncontrol\"", `"\u0041"`, `"\/"`,
		`"\xc3\xa9"`, `"` + "\u202e" + `"`, `"\u001B"`, `"\xC3"`,
	} {
		if back, ok := glyph.Unquote(text); ok {
			t.Errorf("Unquote(%s) = %q, a text Quote never writes", text, back)
		}
	}
}

// ReadName is Name read back: the name a list drew as a cell, whether it was
// drawn as it is or quoted, and nothing for a cell no name is drawn as — the
// quotation marks around a name that reads as itself, which a list never
// draws, and the lone ellipsis a tree's cut leaf is labelled with.
func TestReadNameIsNameReadBack(t *testing.T) {
	for _, s := range append(quoteFixtures, "bad\xff", `"opens with a quote`, view.CutLabel, " padded ") {
		cell := glyph.Name(s)
		if back, ok := glyph.ReadName(cell); !ok || back != s {
			t.Errorf("ReadName(Name(%q) = %s) = %q, %v", s, cell, back, ok)
		}
	}
	for _, cell := range []string{`"plain"`, `"a b"`, view.CutLabel, "", " padded", "\x1b[31m", `"\x1b"`} {
		if back, ok := glyph.ReadName(cell); ok {
			t.Errorf("ReadName(%q) = %q, a cell no list draws for a name", cell, back)
		}
	}
}

// A tree draws the entries it does not list as a leaf labelled with one
// ellipsis (view.CutLabel), and the machine encodings drop it by that label. A
// file or an object really named "…" shown as it is would be the same label,
// and vanish from `fs tree -o json` — a name an attacker picks to hide an
// entry — so a name that is only that character is shown quoted, as one that
// opens with a quotation mark is, and is never mistaken for the marker.
func TestANameThatIsTheCutMarkerIsQuoted(t *testing.T) {
	if got, want := glyph.Name(view.CutLabel), `"`+view.CutLabel+`"`; got != want {
		t.Errorf("Name(%q) = %s, want %s", view.CutLabel, got, want)
	}
	if got := textclean.Name(view.CutLabel); got == view.CutLabel {
		t.Errorf("textclean.Name(%q) = %s, the label of a cut marker", view.CutLabel, got)
	}
	for _, s := range []string{"…a", "a…", "...", "…/"} {
		if got := glyph.Name(s); got != s {
			t.Errorf("Name(%q) = %s, want it as it is: only the lone marker is ambiguous", s, got)
		}
	}
}

// A value the TUI's call spelling quotes reads the way textclean.Record
// shows the same record wherever it does not read as itself, so a person
// comparing the call with the record the gate names sees one spelling.
func TestQuoteSpellsAValueAsRecordShowsIt(t *testing.T) {
	for _, s := range []string{
		"a b", " lead", "trail ", `"quoted`, "tab\there", "bad\xff", `back\slash with space`,
		"prod/db" + string(rune(0x3164)), "prod/db" + string(rune(0x16fe4)), "vs" + string(rune(0xfe0f)),
		"nbsp" + string(rune(0xa0)) + "x", "zw" + string(rune(0x200b)), "a" + string(rune(0x202e)) + "b",
	} {
		record := textclean.Record(s)
		if record == s {
			t.Fatalf("%q reads as itself to Record, so it tests nothing", s)
		}
		if got := glyph.Quote(s); got != record {
			t.Errorf("Quote(%q) = %s, and Record shows it as %s", s, got, record)
		}
	}
}
