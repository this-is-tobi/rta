package cli

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/syntax"
	"github.com/this-is-tobi/rta/internal/render/theme"
)

// maxPainted is the longest text drawn in the colours of its language. Past it nobody
// reads the text for its colours, and a colour is several times the bytes of the word
// it is on, each of which a screen goes over whenever it is drawn again.
const maxPainted = 512 << 10

// paintsCode is whether a text in the language word names is drawn in its colours.
func (st *styles) paintsCode(word, text string) bool {
	return st.color && len(text) <= maxPainted && syntax.Known(word)
}

// paintCode draws shown in the colours of the language word names, where shown is text
// as the screen has it: wrapped to its width, and indented under its key.
//
// Painted last, and not wrapped once painted. What the wrap breaks, and where, is
// decided over the text alone (breakToken keeps a hard break for a token with an escape
// in it), so a colour changes nothing of the layout, and `rta … | less` breaks where the
// terminal did. The two hold the same characters in the same order but for the blanks a
// wrap drops and the ones it puts in, so they are gone through side by side.
//
// A colour is closed where its line ends and opened again on the next: a host puts a
// border after each line, and scrolls past the first line of a string.
func (st *styles) paintCode(shown, text, word string) string {
	if !st.paintsCode(word, text) {
		return shown
	}
	runs := syntax.Scan(word, text)
	if len(runs) == 0 {
		return shown
	}
	var pens [syntax.Kinds]pen
	var out strings.Builder
	out.Grow(2 * len(shown))
	// at is where text has been read to, in the first of runs, which ends at edge.
	at, edge := 0, runs[0].Len
	on := syntax.Plain
	lift := func() {
		if on != syntax.Plain {
			out.WriteString(pens[on].up)
			on = syntax.Plain
		}
	}
	for i := 0; i < len(shown); {
		c, n := character(shown[i:])
		if c == '\n' {
			lift()
		}
		if unicode.IsSpace(c) {
			out.WriteString(shown[i : i+n])
			i += n
			continue
		}
		was, m := character(text[at:])
		for m > 0 && unicode.IsSpace(was) {
			at += m
			was, m = character(text[at:])
		}
		if was != c || m == 0 {
			// Not the text it was said to be, so which colour goes where is anybody's guess.
			return shown
		}
		for edge <= at {
			runs = runs[1:]
			edge += runs[0].Len
		}
		if kind := runs[0].Kind; kind != on {
			lift()
			if on = kind; on != syntax.Plain {
				if pens[on].down == "" {
					pens[on] = penOf(codeStyle(on))
				}
				out.WriteString(pens[on].down)
			}
		}
		out.WriteString(shown[i : i+n])
		i += n
		at += m
	}
	lift()
	return out.String()
}

func character(s string) (rune, int) {
	if s != "" && s[0] < utf8.RuneSelf {
		return rune(s[0]), 1
	}
	return utf8.DecodeRuneInString(s)
}

// pen is a style as what a terminal is sent before what it draws, and after.
type pen struct{ down, up string }

func penOf(s lipgloss.Style) pen {
	down, up, _ := strings.Cut(s.Render("x"), "x")
	return pen{down: down, up: up}
}

// codeStyle is the colour a part of a text is drawn in, out of the palette every other
// answer is drawn with. Green, amber and red are for the parts that mean what they do
// elsewhere, what a patch adds and what it takes away, and what a log says went wrong or
// may: on a string or a key they would say that something is right or wrong with it. What
// a key is given is in no colour of its own unless the language marks it, since it is what
// the text is read for.
func codeStyle(kind syntax.Kind) lipgloss.Style {
	switch kind {
	case syntax.Comment:
		return theme.Subtle
	case syntax.Key:
		return lipgloss.NewStyle().Foreground(theme.Label)
	case syntax.Title:
		return theme.PanelTitle
	case syntax.String, syntax.Mark:
		return theme.AccentTxt
	case syntax.Value:
		return lipgloss.NewStyle().Foreground(theme.Primary)
	case syntax.Keyword:
		return theme.Key
	case syntax.Added:
		return theme.GoodText
	case syntax.Removed, syntax.Fault:
		return theme.BadText
	case syntax.Warning:
		return theme.WarnText
	}
	return theme.Plain
}
