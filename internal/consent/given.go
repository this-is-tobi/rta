package consent

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

const (
	// mostGiven is how many arguments a line about a call names, and mostListed how many
	// entries of a list among them.
	mostGiven  = 3
	mostListed = 3
	// wideGiven is how many cells one text of them takes, and wideName one name.
	wideGiven = 40
	wideName  = 24
)

// Given is what r was called with, for a line that has the call and room for little else:
// `title "second", pinned true and 2 more`. "" for a call that names a record or has a
// preview, which say what it is about.
//
// A capability with neither was the same words whatever it was asked: two notes that an agent
// wanted to add were one row twice, and the question about each was the question about the
// other. The page of the call has all of it, and this says enough to tell which page to read.
//
// The arguments are the ones that page shows, masked by whoever parked the call. inputs is
// what this machine's catalogue declares for the capability, whose order puts what the call is
// about before what is optional; an argument that is not there comes after, by its name.
//
// Written by the agent, every one of them, on a line that goes on in rta's words: see
// textclean.Quoted.
func (r Request) Given(inputs []plugin.Field) string {
	if textclean.CallRecords(r.Scopes) != "" || r.Preview != "" || len(r.Args) == 0 {
		return ""
	}
	names := make([]string, 0, len(r.Args))
	for name := range r.Args {
		names = append(names, name)
	}
	place := func(name string) int {
		if i := slices.IndexFunc(inputs, func(f plugin.Field) bool { return f.Name == name }); i >= 0 {
			return i
		}
		return len(inputs)
	}
	inorder.By(names, func(a, b string) int { return cmp.Or(cmp.Compare(place(a), place(b)), cmp.Compare(a, b)) })
	said := make([]string, 0, mostGiven)
	for _, name := range names[:min(len(names), mostGiven)] {
		one := givenName(name) + " " + givenValue(r.Args[name])
		if slices.Contains(r.Masked, name) {
			// Outside the marks, since three stars in them are as easily the agent's own.
			one += " (masked)"
		}
		said = append(said, one)
	}
	return strings.Join(said, ", ") + more(len(names)-mostGiven)
}

func more(n int) string {
	if n <= 0 {
		return ""
	}
	return " and " + strconv.Itoa(n) + " more"
}

// givenName is the name of an argument, bare where it is one word. The call was checked
// against the inputs its capability declares, and the request is a file all the same.
func givenName(name string) string {
	if textclean.Record(name) == name && textclean.Cells(name) <= wideName {
		return name
	}
	return textclean.Quoted(name, wideName)
}

// givenValue is a value as one word of that line. A list is what it holds, as []any once a
// request is read back from its file.
func givenValue(v any) string {
	switch t := v.(type) {
	case []string:
		return givenList(t)
	case []any:
		return givenList(t)
	}
	return givenOne(v)
}

// givenOne is a value that is no list, or one inside of a list, which can be as deep as an
// agent makes it: what is no text, number or yes and no is a text again, as JSON writes it.
func givenOne(v any) string {
	if text, ok := v.(string); ok {
		return textclean.Quoted(text, wideGiven)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return textclean.Quoted(fmt.Sprint(v), wideGiven)
	}
	text := strings.TrimSpace(b.String())
	if strings.ContainsAny(text, `"{[`) {
		return textclean.Quoted(text, wideGiven)
	}
	return text
}

func givenList[T any](list []T) string {
	said := make([]string, 0, mostListed)
	for _, v := range list[:min(len(list), mostListed)] {
		said = append(said, givenOne(v))
	}
	return "[" + strings.Join(said, " ") + more(len(list)-mostListed) + "]"
}
