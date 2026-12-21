package tui

import (
	"regexp"
	"strings"
)

// lineBreaks is the whitespace that moves a cursor to another line or another
// column, with the spaces around it.
var lineBreaks = regexp.MustCompile(`[ \t]*[\r\n\v\f\t][ \t\r\n\v\f]*`)

// oneLine is a cell on a single line. The renderer lets a cell take several
// lines of a row, which a borderless table has no way to show: a note title
// with a newline in it, free text an agent with a grant can write, put its
// second half at the left edge of the tile where it reads as a line of the
// tile's own. A table the renderer draws joins those lines itself; this is for
// a name or a label the TUI draws on a line of its own, where that does not
// reach.
func oneLine(s string) string {
	if !strings.ContainsAny(s, "\r\n\v\f\t") {
		return s
	}
	return lineBreaks.ReplaceAllString(s, " ")
}
