// Package charset says which characters the terminal can show, for everything that draws on
// one: the results of a command, the screens, and the questions a person is asked, one of
// which a built-in puts by itself.
package charset

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/textclean/glyph"
)

// ASCIIOnly reports whether pretty output should be drawn with ASCII alone:
// the locale is not UTF-8, or the terminal is one that cannot draw a rounded
// corner.
//
// A session over an old ssh, a CI log and a legacy console under LC_ALL=C all
// got box-drawing characters as mojibake, with no way to say "plain" short of
// -o md. Deciding it here, from the two variables that already say what the
// terminal can display, is what keeps it out of the configuration: there is no
// key for it, and the way to get the boxes back is the way every other tool
// takes, a UTF-8 locale (LC_ALL=C.UTF-8).
//
// TERM=linux is the kernel console, whose font has no rounded corners, and
// TERM=dumb is a terminal that cannot place the cursor, which the bare command
// already answers with help instead of a screen.
func ASCIIOnly(env func(name string) string) bool {
	switch env("TERM") {
	case "linux", "dumb":
		return true
	}
	return NotUTF8(env)
}

// NotUTF8 reports whether the locale says that the terminal reads something other than
// UTF-8.
//
// The locale is read as POSIX reads it: LC_ALL, then LC_CTYPE, then LANG, the
// first of them that is set deciding. **None set decides nothing, and that is
// UTF-8 here.** A container or `env -i` with no locale at all is the C locale
// to a C program, and an ASCII table there would be right for a console that
// cannot draw the box and wrong for the terminal emulator nearly every such
// shell is typed in, which all draw it. A locale somebody wrote down is a
// statement about their terminal; the absence of one is not.
//
// One that names no charset, en_US, is not UTF-8 either. The system is what says which one
// it means, and on Linux that is ISO 8859-1. The guess is not even: a character spelled out
// to a terminal that could have drawn it costs its reader some readability, and one written
// to a terminal that reads a byte at a time can clear its screen (Shown).
func NotUTF8(env func(name string) string) bool {
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if locale := env(name); locale != "" {
			return !utf8Locale(locale)
		}
	}
	return false
}

// utf8Locale reports whether a locale name such as en_US.UTF-8, C.utf8 or
// de_DE.UTF-8@euro names UTF-8. A bare "UTF-8" does too, which is how macOS's
// Terminal sets LC_CTYPE.
func utf8Locale(locale string) bool {
	charset := locale
	if _, after, found := strings.Cut(locale, "."); found {
		charset = after
	}
	charset, _, _ = strings.Cut(charset, "@")
	return strings.EqualFold(strings.ReplaceAll(charset, "-", ""), "utf8")
}

// Shown is s as it is written to a person's terminal: as it is, and with every character
// outside ASCII spelled out as JSON spells one where the locale is not UTF-8 (NotUTF8).
//
// **There a character is not one that is drawn wrongly.** A terminal that reads a byte at a
// time takes the bytes one by one, and the ones from 0x80 to 0x9f are controls to it: the
// second byte of U+00DB opens the sequences that move the cursor and clear the screen, which
// textclean has taken out in every form it knows one by. A record an agent wrote cleared the
// question it was in, and wrote a first line of its own.
//
// Before anything is counted or laid out, since the spelling is six cells where the
// character is one.
func Shown(env func(name string) string, s string) string {
	if !NotUTF8(env) {
		return s
	}
	return glyph.ASCII(s)
}

// drawnAs are the characters rta draws its frames, its marks and its hints with, each as
// one of ASCII, for Framed. What is cut ends in a sign that ends no sentence.
var drawnAs = func() map[string]string {
	as := map[string]string{}
	for one, chars := range map[string]string{
		"-": "─━═┄╾╸╺—–·",
		"|": "│┃║┆▏▌",
		"+": "╭╮╰╯┏┓┗┛╔╗╚╝┌┐└┘├┤┼",
		"*": "●•✎", "o": "○◐", "~": "…",
		">": "▸›❯→", "<": "←", "v": "▾↓✓", "^": "↑⇧",
		"x": "✗×", "!": "⚠", "/": "⌕", "u": "µμ", "#": "█",
	} {
		for _, c := range chars {
			as[string(c)] = one
		}
	}
	return as
}()

// Framed is a drawing with nothing outside ASCII left in it, and every cell where it was:
// what is drawn with is the sign of ASCII that stands for it, and anything else a question
// mark for each cell it takes.
//
// For what has been laid out. The values in it were spelled out before (Shown), and one that
// was not is lost here rather than read by the terminal as the controls its bytes are.
func Framed(drawn string) string {
	if glyph.ASCII(drawn) == drawn {
		return drawn
	}
	var b strings.Builder
	b.Grow(len(drawn))
	for drawn != "" {
		seq, cells, n, _ := ansi.DecodeSequence(drawn, ansi.NormalState, nil)
		if n <= 0 {
			seq, cells, n = drawn[:1], 0, 1
		}
		drawn = drawn[n:]
		as, known := drawnAs[seq]
		switch {
		case known:
			b.WriteString(as)
		case glyph.ASCII(seq) == seq:
			b.WriteString(seq)
		default:
			b.WriteString(strings.Repeat("?", cells))
		}
	}
	return b.String()
}
