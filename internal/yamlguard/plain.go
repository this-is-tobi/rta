package yamlguard

import (
	"errors"
	"fmt"
	"strings"

	"github.com/goccy/go-yaml/token"
)

// What a text without quotes says, where the lexer gets it wrong.
//
// It takes a tab inside of one for indentation and leaves it out, so `x<TAB>y`
// was read as "xy", `1<TAB>2` as the number 12, and a key could become another
// one; and of a text over several lines that has one beginning `- ` it keeps the
// line breaks, which YAML folds to a space. Neither is refused or said, and the
// value is another than the file has. Each token keeps the text it was made of,
// whole, so what it says is worked out from that again.

// ErrTabs is a tab the lexer drops something over, which it says nothing of.
//
// One after a tag or the name of an anchor it takes into the name, with the value
// after it. One in a text of double quotes has it pass over a character too many
// after the closing quote, so that a text with six of them lost the key on the
// next line; and what it makes of anything after the first is not to be gone by.
var ErrTabs = errors.New("has a tab where the YAML parser loses what comes next")

// respell gives each text without quotes what it says, and its type by that.
func respell(tokens token.Tokens) error {
	var prev *token.Token
	for _, tk := range tokens {
		before := prev
		prev = tk
		if !strings.ContainsAny(tk.Origin, "\t\n\r") {
			continue
		}
		if tk.Type == token.DoubleQuoteType && passesTabs(tk.Origin) {
			return fmt.Errorf("%w: write the one between double quotes as \\t, or use single quotes (line %d)", ErrTabs, tk.Position.Line)
		}
		name := before != nil && (before.Type == token.AnchorType || before.Type == token.AliasType)
		switch {
		case tk.Type == token.TagType && strings.Contains(tk.Value, "\t"),
			name && tk.Indicator == token.NotIndicator && strings.Contains(folded(tk.Origin), "\t"):
			return fmt.Errorf("%w: put a space after the !tag or the &anchor (line %d)", ErrTabs, tk.Position.Line)
		case name, tk.Type == token.InvalidType, tk.Indicator != token.NotIndicator,
			before != nil && before.Indicator == token.BlockScalarIndicator:
			continue
		}
		says := folded(tk.Origin)
		if says == tk.Value {
			continue
		}
		is := token.New(says, tk.Origin, tk.Position)
		tk.Type, tk.CharacterType, tk.Indicator, tk.Value = is.Type, is.CharacterType, is.Indicator, is.Value
	}
	return nil
}

// passesTabs reports whether a text of double quotes has a tab that the lexer
// miscounts: any but one that is escaped, that is among the blanks a line begins
// or ends with, or that is the last thing in it.
func passesTabs(origin string) bool {
	_, text, _ := strings.Cut(origin, `"`)
	begins := false
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '\\':
			i++
			begins = false
		case c == '\n', c == '\r':
			begins = true
		case c == '\t' && !begins && text[i+1:] != `"`:
			line, _, _ := strings.Cut(strings.ReplaceAll(text[i:], "\r", "\n"), "\n")
			if strings.Trim(line, " \t") != "" {
				return true
			}
			i += len(line) - 1
		case c != ' ' && c != '\t':
			begins = false
		}
	}
	return false
}

// folded is a text without quotes as YAML reads it: the blanks around each line
// left out, one line break a space, and of several all but the first kept.
func folded(origin string) string {
	origin = strings.ReplaceAll(strings.ReplaceAll(origin, "\r\n", "\n"), "\r", "\n")
	var b strings.Builder
	breaks := 0
	for line := range strings.SplitSeq(strings.Trim(origin, " \t\n"), "\n") {
		line = strings.Trim(line, " \t")
		if line == "" {
			breaks++
			continue
		}
		switch {
		case b.Len() == 0:
		case breaks == 0:
			b.WriteByte(' ')
		default:
			for range breaks {
				b.WriteByte('\n')
			}
		}
		breaks = 0
		b.WriteString(line)
	}
	return b.String()
}
