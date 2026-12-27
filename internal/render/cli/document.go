package cli

import (
	"encoding/json"
	"strings"

	"github.com/this-is-tobi/rta/internal/jsonlayout"
	"github.com/this-is-tobi/rta/internal/render/measure"
)

// document is a value as a screen draws it where it is shown whole, and the word for the
// language that is painted in (paintCode): text and syntax as they came, but for JSON.
//
// JSON is told by reading the value where nobody declared what it is. A value that opens
// as an object or a list and parses to its end is one, whoever stored it, and most of
// what hands rta one has nowhere to say so: a table's cell, a plugin that has not heard
// of the word. Any other language can be taken for prose, so it is its producer's to
// declare (view.Text.Syntax, view.SyntaxIn).
//
// One wider than room cells and on a single line, which is how a program writes it, is
// laid out over lines, since wrapped where the screen ends it cannot be read. Not on a
// dashboard's tile, which has lines for the first of it alone, and never off a screen:
// what a pipe is written is the value.
func (st *styles) document(text, syntax string, room int) (drawn, word string) {
	if !st.screen || len(text) > maxPainted || !opensAsJSON(text) {
		return text, syntax
	}
	if syntax == "" {
		if !json.Valid([]byte(text)) {
			return text, syntax
		}
		syntax = "json"
	}
	if st.tile || st.width <= 0 || strings.Contains(strings.TrimSpace(text), "\n") || measure.Width(text) <= room {
		return text, syntax
	}
	if laid, ok := jsonlayout.Indent([]byte(text)); ok {
		return laid, syntax
	}
	return text, syntax
}

// opensAsJSON is whether text begins as a JSON object or list does.
func opensAsJSON(text string) bool {
	text = strings.TrimLeft(text, " \t\r\n")
	return text != "" && (text[0] == '{' || text[0] == '[')
}
