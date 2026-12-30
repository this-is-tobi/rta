package tui

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/recent"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The title of a result page: what its answer is the answer to.

// longestSaid is the most of one input's value a title holds, in bytes: more than the
// widest terminal has room for on a line, of a value that is as long as whoever wrote it
// made it.
const longestSaid = 512

// askedFor is what a call of c with values asked, for the title of its answer:
// `localhost · ports 22 80`. Empty for one that was given nothing to say.
//
// **The title was c's summary, the same over every answer it gives.** A scan of one host
// had the title of a scan of another, and a page a key opened on a row said nowhere which
// row, once the list was gone from the screen.
//
// What is given by its place comes first and bare, as on a command line, and the rest
// after it by name in the order of the form (blocked), where the connection is last: a
// title is cut from its end. The words are a form's about the record it is for
// (aboutRecord), and each value is shown as a record is there (textclean.Record): quoted
// where it would not read as the one value it is, since whoever named a row could
// otherwise write the rest of the title.
//
// Left out are a switch that is as its declaration leaves it, a body, which is no line,
// and a credential, by the rule of what a kept run may hold (recent.Credential): a box
// masks one, and a title is on the screen for as long as the answer is. What the values
// hold that is no input of c, the connection that was picked and the detail a page asks
// for on its own, is no answer to a question c asks.
func askedFor(c plugin.Capability, values map[string]any) string {
	said, _ := askedOf(c, values)
	return said
}

// askedOf is askedFor, and the path that is all of it, without the name of its input: the
// `acme/billing` of `repo acme/billing`, which is a repository without the word. "" for
// anything else: a number, a state or a namespace says little without what it is of.
func askedOf(c plugin.Capability, values map[string]any) (all, path string) {
	fields, _ := blocked(c, c.Inputs)
	var placed, named []string
	for _, f := range fields {
		said := saidOf(f, values[f.Name])
		switch {
		case said == "":
		case f.Type == plugin.Bool:
			named = append(named, said)
		case f.Positional:
			placed = append(placed, said)
		default:
			named = append(named, f.Name+" "+said)
			path = said
		}
	}
	if len(placed)+len(named) != 1 || !strings.Contains(path, "/") {
		path = ""
	}
	return strings.Join(append(placed, named...), " · "), path
}

// saidOf is what askedFor says of the value v of f, and "" for nothing.
func saidOf(f plugin.Field, v any) string {
	if f.Type == plugin.Text || v == nil {
		return ""
	}
	if f.Type == plugin.Bool {
		on, _ := strconv.ParseBool(written(v))
		byDefault, _ := f.Default.(bool)
		switch {
		case on == byDefault:
			return ""
		case on:
			return f.Name
		}
		return f.Name + " false"
	}
	list, ok := elements(v)
	if !ok {
		value := strings.TrimSpace(written(v))
		if value == "" {
			return ""
		}
		list = []string{value}
	}
	// A list goes whole with one element that may be a credential: the half of a header
	// that a comma cut off is not told from an ordinary element.
	if slices.ContainsFunc(list, func(e string) bool { return recent.Credential(f, e) }) {
		return ""
	}
	return startOf(list)
}

// startOf is values as a call lists them (textclean.Records), or as many of them as a
// title has any use for.
func startOf(values []string) string {
	room := longestSaid
	for i, v := range values {
		end := min(len(v), room)
		for end < len(v) && end > 0 && !utf8.RuneStart(v[end]) {
			end--
		}
		switch {
		case end < len(v) && end > 0:
			return textclean.Records(append(slices.Clone(values[:i]), v[:end])) + "…"
		case end < len(v) || room == 0:
			return textclean.Records(values[:i]) + " …"
		}
		room = max(room-len(v)-1, 0)
	}
	return textclean.Records(values)
}
