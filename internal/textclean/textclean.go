// Package textclean neutralises text on its way to a consumer that will act
// on it.
//
// Two consumers, two different ideas of what "act on it" means, one shared
// idea of where the text came from. A view carries data from somewhere else —
// an HTTP response body, a DNS record, a certificate subject, a filename, a
// database row — so the rule that "views carry data, never ANSI codes" was one
// the code we write kept and the data we display never did.
//
// Terminal is for a person reading a screen. Model is for an LLM reading tool
// output, which is a superset: an MCP client usually renders that output in a
// terminal too, so everything Terminal removes has to go, plus the characters
// that are invisible to the reviewer and not to the reader.
//
// Record is neither: it is for a person deciding about one record, who needs
// to see every byte the gate will compare rather than a cleaner version of
// them, and it spells out instead of removing.
package textclean

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/this-is-tobi/rta/internal/textclean/frame"
	"github.com/this-is-tobi/rta/internal/textclean/glyph"
)

// Terminal removes what a terminal would act on.
//
// Sequences go first and each as a unit — OSC 52's terminating BEL belongs to
// the sequence, and dropping stray control bytes first would leave the
// introducer behind for the terminal to resynchronise on. One that its line
// never closes loses only its opening: the text after it is kept (strip).
//
// Newline and tab survive: both are content a value may legitimately carry,
// both are handled by the layout, and neither moves the cursor anywhere a
// reader cannot see. Everything else in C0, DEL, and C1 (0x9B is CSI in its
// 8-bit form, which ansi.Strip does not treat as an introducer) is dropped
// rather than escaped, because a visible marker in every cell of a hexdump is
// noise and the value is being shown to be read, not round-tripped — `-o json`
// is where round-tripping lives.
//
// A byte that is not UTF-8 is replaced with U+FFFD, and before anything else
// looks at the text. The C1 controls have a second spelling, the bare byte:
// 0x9B alone is CSI to a terminal that reads its input as bytes, 0x9D OSC and
// 0x9C its terminator. Ranged over, such a byte decodes as U+FFFD, which is
// no control, so a string holding nothing else was clean by every test here
// and came back as it went in — a JSON body carrying 8-bit CSI and OSC
// reached piped output byte for byte. Replaced rather than dropped, because
// bytes that are not text are a fact about the value a reader should see, and
// U+FFFD is what every other surface already shows for them: lipgloss on a
// terminal, and encoding/json in `-o json` and to a model, one per byte as
// here. And first, so ansi.Strip only ever sees valid UTF-8: it works on
// bytes, and removing a sequence from between two stray bytes could otherwise
// join them into a character neither was.
//
// The bidi embeddings, overrides and isolates are the one thing escaped
// instead, each as a backslash-u escape of its code point. A terminal that
// implements the bidi algorithm acts on them as surely as on a CSI: it draws
// the text after one in an order that is not the order it is stored in, so a
// file named `invoice` RLO `fdp.exe` is listed as `invoiceexe.pdf`, and a line
// of a diff reads as other code than it is (Trojan Source, CVE-2021-42574).
// Dropped, the name would read as `invoicefdp.exe`, which is not the file
// either, with nothing to say a character was ever there; escaped, it reads as
// what it is. None of the noise argument applies: these never appear in a
// hexdump's printable column, and right-to-left text written the ordinary way
// needs none of them — though text that went through an i18n library often
// carries the isolates.
//
// The spelling is a display, not an encoding, and it is not unique: a value
// holding a backslash, a u and 202e as text is drawn exactly as one holding
// the override, and nothing on the screen tells the two apart. `-o json` is
// the exact form, where view.Marshal writes the nine characters as JSON
// escapes and a literal backslash doubled. Doubling every backslash in a
// string that holds either would make the screen unique too, and is not done.
// It makes Terminal give a different answer the second time it runs, and
// lockdown's credential check compares a name with what Terminal makes of
// it, so the credential the bridge presented could no longer be locked. And
// one such character anywhere doubled every backslash in the text around it
// — every line of a diff, for one line holding one, and the escapes in
// codec's quoted claims, which then read as a literal backslash where the
// override stood. Everything but the nine characters is left as it was.
func Terminal(s string) string {
	if !dirtyForTerminal(s) {
		return s
	}
	out := strip(s)
	if !strings.ContainsFunc(out, reorders) {
		return out
	}
	var b strings.Builder
	b.Grow(len(out) + 8)
	for _, r := range out {
		if reorders(r) {
			fmt.Fprintf(&b, escape+"%04x", r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// escape is what Terminal opens the spelling of a character with, before the four
// digits of its code point.
const escape = `\u`

// SpelledOut reports whether s, a value Terminal has cleaned, has a character in it
// that Terminal spelled out. What a cell is cut to must not depend on anybody else's
// then: the spelling is the warning, and a cut that left it out would draw the name
// it warns of as any other.
func SpelledOut(s string) bool {
	for {
		_, after, found := strings.Cut(s, escape)
		if !found {
			return false
		}
		if r, err := strconv.ParseInt(after[:min(len(after), 4)], 16, 32); err == nil && reorders(rune(r)) {
			return true
		}
		s = after
	}
}

// Model removes what a model would read as instructions.
//
// It is Terminal plus two things a terminal does not care about and a model
// does. Invisible characters — the tag block above all, which is a full
// invisible ASCII alphabet — mean the text a person reviews and the text a
// model reads are different documents. And the authorship frame is how a
// published tool description says which half rta wrote, so a *result* able to
// contain that literal could close the frame from inside the data and continue
// in rta's voice; the declaration is already refused it at registration, and
// results are not declared at all.
//
// This is not a claim to have solved prompt injection. Tool output is
// attacker-influenced text arriving in a model's context and it stays that
// way; what this removes is the part that is invisible to the human who would
// otherwise have a chance of noticing.
//
// Terminal's spelling-out of the bidi controls is the one part left out: they
// are invisible characters here like any other, and dropped. The escape is for
// a person, who can do something with a name spelled out; the tag block
// written out as escapes would be a hidden instruction any model can read
// back, which is the thing this exists to remove.
//
// A name is the one place that is not so, and it is not this function's: a
// list draws a name holding such a character with each one written as the
// escape of its code point (glyph.Name), the tag block's included, because a
// name cleaned is another name and the agent has to be able to pass the
// right one back. Those escapes stand in the text the person reviewing reads
// as plainly as in the model's, a wall of them is itself the sign that a name
// is odd, and reading letters out of them takes arithmetic, where the raw
// characters are read as tokens with none.
//
// The order is load-bearing. ansi.Strip works on bytes, so from invalid UTF-8
// it could drop a stray byte and leave the bytes either side of it forming a
// character that was not in the input — a tag character, found by FuzzModel.
// strip now hands it valid UTF-8 only, and the filter still runs after it:
// what it has to see is what the strip leaves, whatever the strip does.
func Model(s string) string {
	out := s
	if dirtyForTerminal(out) {
		out = strip(out)
	}
	if strings.ContainsFunc(out, isInvisible) {
		out = filter(out, isInvisible)
	}
	// By sense rather than by bytes: the reader is a model, and "─── end of
	// plugin-written text ───" with a third dash closes the block as
	// convincingly as the literal while matching no ReplaceAll. See
	// frame.Strip.
	return frame.Strip(out)
}

// Deceives reports whether s would display as something other than what it
// is: the control and escape sequences a terminal acts on, bytes that are not
// UTF-8, and the invisible and bidi characters that hide or reorder what a
// reader sees.
//
// A predicate rather than a third cleaner, because its one caller must not
// clean. internal/recent remembers what an operator used so a completion can
// offer it back, and a completion entry is a string somebody accepts as an
// input with one keystroke — so handing them a *cleaned* version would hand
// them a value that is not the one that worked. Declining to remember it costs
// nothing, and leaves nothing on a list that reads as one thing and is
// another.
func Deceives(s string) bool {
	// Newline and tab included here and exempt in isTerminalControl, and the
	// difference is the context. A *view* value may legitimately hold either —
	// a note body, a table cell — and the layout handles them. A completion
	// entry is one line offered as one value: a newline in it renders as two
	// entries and a tab as a column break, so what somebody accepts is not
	// what they saw.
	return strings.ContainsAny(s, "\n\t") ||
		dirtyForTerminal(s) || strings.ContainsFunc(s, isInvisible)
}

// Record is a record — the key, name, address or path a grant is scoped to
// and a call is judged on — as a person reads it where they approve, grant or
// audit one: as it is when it reads as itself, and otherwise quoted as a
// JSON string, with every character a reader would not see as itself named
// by its code point (glyph.Quote).
//
// The gate compares records byte for byte, and Terminal does not draw them
// that way. A no-break space draws as a space, a space at either end draws as
// nothing, and a zero-width space, a soft hyphen, a Hangul filler or a
// variation selector draws as nothing wherever it stands, so a parked kv.get
// on "prod/db" and a no-break space was listed as kv.get prod/db — a question
// the operator answered about one record while approving another. Dropping
// the character would name a record that does not exist, and cleaning is not
// what a person deciding needs anyway: they need to see that the record is
// not the one it looks like, and what is in it.
//
// Reads as itself: every character is one a reader sees, and none is a
// space. A space is visible inside a word and not at its ends, and several
// records are listed one after another with spaces between them, where "a b"
// would read as two. And it does not begin with a quotation mark, so a record
// shown as it is can never be mistaken for one shown quoted: every quoted
// form begins with one, and the quoting is one to one, so no two records
// are ever shown alike — the property a byte-for-byte judge needs from what
// the person answering it reads. Nor does it hold the escape of a character as
// text (glyph.HoldsEscape): on a terminal that is written ASCII, the record that
// has the character itself is drawn so (charset.Shown), and the two were one line.
//
// A record that names a host in anything but ASCII is followed by that host's
// ASCII form, its xn-- name, in parentheses (hostNote): a lookalike host reads
// as the one a person knows however carefully its characters are shown, and the
// name it is published under is the one thing that tells them apart. The note
// is ASCII and repeats the host alone, so it cannot hold what the quoting is
// for, and it cannot be taken for a record: a record that is drawn as it is
// holds no space, and a quoted one ends in its quotation mark, so the text of
// a note after either is never the showing of another record. WithoutNote
// takes it off again for what reads a drawing back.
//
// Not a cleaner, and not for values: a record shown this way is text for a
// person, and what anybody acts on is the record itself.
//
// Quoted by glyph.Quote, which the TUI's spelling of a call quotes a box's
// value with too, so the call and the record the gate names beside it are
// one spelling rather than two copies kept alike.
func Record(s string) string {
	shown := s
	if !readsAsItself(s) {
		shown = glyph.Quote(s)
	}
	if name := hostNote(s); name != "" {
		return shown + noteOpen + name + ")"
	}
	return shown
}

// Name is a name read off a disk or out of a store — a file in a listing, a
// link's target — as a person reads it in a list of them: as it is when it
// reads as itself, and otherwise quoted with every character they would not
// see written out, as Record does it for a record they decide about.
//
// **A listing is the one place a name cannot be cleaned.** Terminal drops what
// a terminal would act on, which is right of a body or a cell and wrong of a
// name: `esc` ESC `[31mred` came out as `escred`, which is not the file, a
// newline in a name split a tree line or a table row in two, and a tab drew
// as a gap. None of it tells the reader the name is odd, and the listing is
// where they would learn it. Quoted, the name is shown as it is on disk, and
// the one place it can be told from an ordinary one is the quotation marks.
//
// Unlike Record, a space inside a name is a name's own: a list of files is one
// name to a line or a cell, and "Annual Report.pdf" is what it reads as. One
// at either end draws as nothing and is quoted, as is a name opening with a
// quotation mark, so a name shown as it is can never be mistaken for one
// shown quoted.
func Name(s string) string { return glyph.Name(s) }

// Records is the records one call names, each as Record shows it, one after
// another as a call lists them.
func Records(records []string) string {
	shown := make([]string, len(records))
	for i, r := range records {
		shown[i] = Record(r)
	}
	return strings.Join(shown, " ")
}

// CallRecords is Records for what a call is said to name, and empty for a
// call that names none: no records at all, or only the empty one. A call
// about a capability itself reaches the gate with that empty record — the one
// a grant that names no record covers — so a parked call or a ledger row
// carries it, and shown as Records shows it, `pg.query ""` read as a record
// that had been lost on a line a person was about to answer. A list that is
// several records with an empty one among them is still said whole: the empty
// one is then a record the call named and the others did not replace.
func CallRecords(records []string) string {
	if !slices.ContainsFunc(records, func(r string) bool { return r != "" }) {
		return ""
	}
	return Records(records)
}

func readsAsItself(s string) bool {
	return s != "" && s[0] != '"' && utf8.ValidString(s) && !glyph.HoldsEscape(s) &&
		!strings.ContainsFunc(s, func(r rune) bool { return r == ' ' || !glyph.Seen(r) })
}

// strip is the part of Terminal that removes, without the part that spells
// out: every byte that is not UTF-8 replaced, then each escape sequence taken
// out as a unit, then whatever control characters that left.
//
// A sequence is looked for within one line. A terminal reads on until something
// ends it, which is right of a stream and wrong of a value: a log cut in the
// middle of a window title lost every line after it, with nothing on the screen
// to say there had been any, and one cut inside a color lost the first letter of
// the next.
func strip(s string) string {
	s = validUTF8(s)
	if strings.IndexByte(s, esc) >= 0 {
		var b strings.Builder
		b.Grow(len(s))
		for line := range strings.SplitAfterSeq(s, "\n") {
			writeStripped(&b, line)
		}
		s = b.String()
	}
	return filter(s, isTerminalControl)
}

// esc is the byte every sequence opens with, and stringOpeners what follows it in
// the ones that carry a string rather than numbers: OSC, DCS, SOS, PM and APC.
const (
	esc           = 0x1b
	stringOpeners = "]PX^_"
)

// writeStripped writes one line without its sequences. The strings are read here
// and not by ansi.Strip, which drops all that follows one that is never closed,
// and takes the last byte of a curly quote for the end of one that is.
func writeStripped(b *strings.Builder, line string) {
	for from := 0; ; {
		at := strings.IndexByte(line[from:], esc)
		if at < 0 {
			break
		}
		at += from
		from = at + 1
		opener := from + carriedOut(line[from:])
		if opener == len(line) || strings.IndexByte(stringOpeners, line[opener]) < 0 {
			continue
		}
		b.WriteString(ansi.Strip(line[:at]))
		b.WriteString(line[from:opener])
		line, from = afterString(line[opener:]), 0
	}
	if strings.IndexByte(line, esc) >= 0 {
		line = ansi.Strip(line)
	}
	b.WriteString(line)
}

// carriedOut is how many control characters s begins with that a terminal carries out
// between an escape and what it opens, and reads on after: all but the escape itself and
// the two that call a sequence off. `ESC RS ]` opens a title as `ESC ]` does, and read as
// no opener it left the line to ansi.Strip, which took the rest of it for the title.
func carriedOut(s string) int {
	for i := range len(s) {
		if c := s[i]; c >= 0x20 && c != 0x7f || strings.IndexByte(callsOff, c) >= 0 {
			return i
		}
	}
	return len(s)
}

// callsOff is what ends a sequence before its end: another one, CAN and SUB.
const callsOff = "\x1b\x18\x1a"

// afterString is what follows the string sequence whose opener s begins with, or everything
// after the opener when nothing closes it: its text is then text, and dropping it would hide
// it. What calls a string off does not close it, and BEL closes an OSC alone.
func afterString(s string) string {
	opener, rest := s[0], s[1:]
	ends := callsOff
	if opener == ']' {
		ends += "\a"
	}
	end := strings.IndexAny(rest, ends)
	switch {
	case end < 0:
		return rest
	case rest[end] == '\a':
		return rest[end+1:]
	case strings.HasPrefix(rest[end:], "\x1b\\"):
		return rest[end+2:]
	}
	return rest
}

// validUTF8 replaces each byte that does not begin a whole UTF-8 character
// with U+FFFD — one per byte, the way encoding/json writes them, rather than
// one per run as strings.ToValidUTF8 does, so the screen and `-o json` count
// the same bytes.
func validUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for _, r := range s {
		b.WriteRune(r) // range yields utf8.RuneError for each such byte
	}
	return b.String()
}

func filter(s string, drop func(rune) bool) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !drop(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isTerminalControl(r rune) bool {
	if r == '\n' || r == '\t' {
		return false
	}
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f)
}

// dirtyForTerminal reports whether Terminal would change s, without
// allocating. Most strings are clean and the TUI re-renders every pane on
// every keystroke.
func dirtyForTerminal(s string) bool {
	return !utf8.ValidString(s) || strings.ContainsFunc(s, actsOn)
}

// actsOn reports whether a terminal would act on r: a control it interprets,
// or a character that reorders what it draws.
func actsOn(r rune) bool { return isTerminalControl(r) || reorders(r) }

// reorders is the Trojan Source set pkg/plugin refuses in a declaration: the
// characters that make stored order and displayed order differ (glyph).
func reorders(r rune) bool { return glyph.Reorders(r) }

// isInvisible is what pkg/plugin refuses in a declaration, taken out of a
// result: the characters nobody sees and the ones that reorder the text around
// them (glyph.Hidden, glyph.Reorders). What the sets leave out matters more
// here than in a declaration — a result is a filename or a row and not a label
// its author can rewrite, so dropping a ZWJ or a variation selector would
// corrupt somebody's data — and glyph.Hidden says why each is left out.
func isInvisible(r rune) bool { return glyph.Hidden(r) || glyph.Reorders(r) }
