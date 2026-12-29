package tui

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/this-is-tobi/rta/internal/boxlist"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A call typed on one line, in the search bar or the list of commands.
//
// The hints on this screen write a call as `grant.allow target=sys.ps ttl=15m`
// (plugin.SurfaceTUI's Call), which reads as something to type. What is typed
// is read by the grammar they write it in: a value holding a space in double
// quotes, escaped as JSON escapes one (glyph.Quote), and a switch turned on as
// its name alone.
//
// **And every word is read, or refused.** A person types a value without the
// quotes, and a value by its place, as on a command line. The words this did
// not know what to do with were left out, so `title=buy milk` opened a form
// that said "buy": a call on something else than what was typed, and nothing
// on screen that said so.

// typedWord is one word of a typed call: a value for the input it names, or a
// word standing alone, whose name is empty.
type typedWord struct {
	name, text string
	// quoted says the text was in quotes, so it is a value whatever it reads as:
	// neither a switch nor a hint's placeholder.
	quoted bool
}

// inputName is the shape a word before = has when it names an input. An
// address typed by its place holds an = too, in its query.
var inputName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// searchCall splits a query into the words that find the capability and the
// words of the call on it. The call begins at the first name=value, or right
// after a first word that is a capability's own ID, where that capability
// takes the word: by its place, or as a switch. `sys.ps memory` is a search,
// since nothing about sys.ps could be given that word.
func searchCall(query string, byID func(string) (plugin.Capability, bool)) (find string, given []typedWord) {
	var words []string
	var named plugin.Capability
	calling := false
	for i, w := range typedWords(query) {
		calling = calling || w.name != "" || (i == 1 && takesWord(named, w))
		if calling {
			given = append(given, w)
			continue
		}
		words = append(words, w.text)
		if i == 0 {
			named, _ = byID(w.text)
		}
	}
	return strings.Join(words, " "), given
}

// takesWord reports whether a call on c can begin with w, a word alone.
func takesWord(c plugin.Capability, w typedWord) bool {
	_, isSwitch := switchNamed(c, w)
	return isSwitch || slices.ContainsFunc(c.Inputs, func(f plugin.Field) bool { return f.Positional })
}

// inputNamed is c's input by that name.
func inputNamed(c plugin.Capability, name string) (plugin.Field, bool) {
	i := slices.IndexFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == name })
	if i < 0 {
		return plugin.Field{}, false
	}
	return c.Inputs[i], true
}

// switchNamed is the switch of c that w, a word alone, turns on.
func switchNamed(c plugin.Capability, w typedWord) (plugin.Field, bool) {
	f, ok := inputNamed(c, w.text)
	return f, ok && f.Type == plugin.Bool && w.name == "" && !w.quoted
}

// typedWords splits a line at its spaces, outside the quotes that open a value.
func typedWords(line string) []typedWord {
	var out []typedWord
	for {
		line = strings.TrimLeftFunc(line, unicode.IsSpace)
		if line == "" {
			return out
		}
		w := typedWord{}
		if name, rest, ok := strings.Cut(line, "="); ok && inputName.MatchString(name) {
			w.name, line = name, rest
		}
		if text, rest, ok := quotedText(line); ok {
			w.text, w.quoted, line = text, true, rest
		} else {
			end := strings.IndexFunc(line, unicode.IsSpace)
			if end < 0 {
				end = len(line)
			}
			w.text, line = line[:end], line[end:]
		}
		out = append(out, w)
	}
}

// quotedText reads the quoted value line opens with, and what follows it. In
// double quotes it is JSON's string, as the hints write one, and in single
// quotes it is what stands between them. Not ok is a line whose text is read
// as it stands instead: one that opens on no quote, one whose quote is never
// closed or closes inside a word, and one that JSON does not read, whose
// quotes then show in the box rather than a value nobody typed.
func quotedText(line string) (text, rest string, ok bool) {
	if line == "" || (line[0] != '"' && line[0] != '\'') {
		return "", line, false
	}
	end := -1
	for i := 1; i < len(line); i++ {
		if line[i] == '\\' && line[0] == '"' {
			i++
			continue
		}
		if line[i] == line[0] {
			end = i
			break
		}
	}
	if end < 0 {
		return "", line, false
	}
	text, rest = line[1:end], line[end+1:]
	if rest != "" && strings.TrimLeftFunc(rest, unicode.IsSpace) == rest {
		return "", line, false
	}
	if line[0] == '"' && json.Unmarshal([]byte(line[:end+1]), &text) != nil {
		return "", line, false
	}
	return text, rest, true
}

// typedInput is what a typed call states for one input: the text of its box.
type typedInput struct {
	field  plugin.Field
	text   string
	quoted bool
}

// typedInputs gives every word of a typed call to an input of c, or says what
// c does not take, worded to follow its ID.
//
// Words alone after a value are the rest of that value, unless its quotes
// closed it, and at the start of the call they are the inputs given by their
// place, in order, the last one taking what is left. The names of switches at
// the end of such a run turn them on: at the end only, so that `title=write
// todo list` stays a title.
func typedInputs(c plugin.Capability, given []typedWord) (inputs []typedInput, refused string) {
	set := func(in typedInput) {
		inputs = slices.DeleteFunc(inputs, func(was typedInput) bool { return was.field.Name == in.field.Name })
		inputs = append(inputs, in)
	}
	for i := 0; i < len(given); {
		if w := given[i]; w.name != "" {
			f, ok := inputNamed(c, w.name)
			if !ok {
				return nil, "has no input " + strconv.Quote(w.name)
			}
			set(typedInput{f, w.text, w.quoted})
			i++
			continue
		}
		run := given[i:]
		if end := slices.IndexFunc(run, func(w typedWord) bool { return w.name != "" }); end >= 0 {
			run = run[:end]
		}
		start := i == 0
		i += len(run)
		var on []plugin.Field
		for len(run) > 0 {
			f, ok := switchNamed(c, run[len(run)-1])
			if !ok {
				break
			}
			on, run = append(on, f), run[:len(run)-1]
		}
		switch last := len(inputs) - 1; {
		case len(run) == 0:
		case start:
			placed := typedByPlace(c, run)
			if placed == nil {
				odd := slices.IndexFunc(run, func(w typedWord) bool { _, ok := switchNamed(c, w); return !ok })
				return nil, "takes no " + strconv.Quote(run[odd].text) + ": write an input as name=value"
			}
			inputs = placed
		case inputs[last].quoted:
			return nil, "takes no " + strconv.Quote(run[0].text) + ": " + inputs[last].field.Name + " ends at its closing quote"
		default:
			inputs[last].text += " " + spaced(run)
		}
		for _, f := range slices.Backward(on) {
			set(typedInput{field: f, text: "true"})
		}
	}
	return inputs, ""
}

// typedByPlace gives run to the inputs c takes by their place, none where it
// takes none.
func typedByPlace(c plugin.Capability, run []typedWord) []typedInput {
	var places []plugin.Field
	for _, f := range c.Inputs {
		if f.Positional {
			places = append(places, f)
		}
	}
	var out []typedInput
	for i, f := range places {
		switch {
		case len(run) == 0:
			return out
		case f.Type.Repeatable():
			// A word is an element, as each argument is on a command line, so it
			// is written as one: a comma in it would be read as two.
			elements := make([]string, len(run))
			for n, w := range run {
				elements[n] = w.text
			}
			text, held := boxlist.Join(elements, ",")
			if !held {
				text = spaced(run)
			}
			return append(out, typedInput{field: f, text: text})
		case i == len(places)-1:
			return append(out, typedInput{f, spaced(run), run[0].quoted})
		}
		out = append(out, typedInput{f, run[0].text, run[0].quoted})
		run = run[1:]
	}
	return out
}

// spaced is the text of words standing alone, as they were typed.
func spaced(words []typedWord) string {
	texts := make([]string, len(words))
	for i, w := range words {
		texts[i] = w.text
	}
	return strings.Join(texts, " ")
}

// givenValues is what a typed call states for c, typed as the form reads its
// boxes back (typedValue), or why it cannot be taken: a word c has no input
// for, or a value its input refuses, in the words the form's box says it with.
// A secret is never taken from the line, which shows what is typed into it; the
// form asks for it in a masked box. A hint's placeholder, `<capability>`, and a
// name with nothing after its = are left for the form to ask.
func givenValues(c plugin.Capability, given []typedWord) (map[string]any, string) {
	inputs, refused := typedInputs(c, given)
	if refused != "" {
		return nil, c.ID + " " + refused
	}
	out := map[string]any{}
	for _, in := range inputs {
		f, text := in.field, in.text
		switch {
		case f.Type.Sensitive():
			return nil, f.Name + " is a secret, and the search bar shows what is typed — the form asks for it"
		case !in.quoted && (text == "" || strings.HasPrefix(text, "<") && strings.HasSuffix(text, ">")):
			continue
		case f.Type == plugin.Bool:
			b, err := strconv.ParseBool(text)
			if err != nil {
				return nil, f.Name + " is a yes or a no: true or false"
			}
			out[f.Name] = b
			continue
		}
		if strings.TrimSpace(text) != "" {
			if err := validatorFor(f)(text); err != nil {
				return nil, f.Name + ": " + err.Error()
			}
		}
		out[f.Name] = typedValue(f, text)
	}
	return out, ""
}

// givenText is what a call typed into the line states for c, as the detail of
// its entry, or what c does not take of it.
func givenText(c plugin.Capability, given []typedWord) string {
	inputs, refused := typedInputs(c, given)
	if refused != "" {
		return refused
	}
	return inputsText(inputs)
}

// inputsText is inputs on one line. A secret is masked whole: the form asks for
// it, and the line it was typed on is the one place it shows.
func inputsText(inputs []typedInput) string {
	parts := make([]string, len(inputs))
	for i, in := range inputs {
		parts[i] = in.field.Name + "="
		switch {
		case in.field.Type.Sensitive():
			parts[i] += view.Mask
		case in.field.Type == plugin.Bool && in.text == "true":
			parts[i] = in.field.Name
		default:
			parts[i] += in.text
		}
	}
	return strings.Join(parts, " · ")
}
