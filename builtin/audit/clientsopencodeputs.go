package audit

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/jsonc"
)

// What a file of OpenCode's is once the values are put in.
//
// Most of them stand in a value and change that value alone. One behind a backslash, between
// two values or in a key changes what the file is made of: `"\{env:NOPE}""` is no JSON as
// it is written, and a text of one character as OpenCode reads it. So a file is put together
// as OpenCode does it and read twice, once as that and once with the references back that
// change nothing but their own value, for the rows that name them.
//
// What a variable holds is not looked at. It is the reader's, a row would show it, and
// OpenCode has the ones of its own background server. What can be told is what one that is
// not set does, and what a value does that fits where it stands.

// putTogether is a file with everything put in.
type putTogether struct {
	// said is all of it as JSON, and written the same with the references in its values.
	// Neither is JSON where OpenCode takes nothing of the file, as far as that can be told.
	said, written []byte
	// text is said with its comments and its commas.
	text []byte
	// escaped says that a reference stands behind a backslash, and key is one in the name of
	// anything, "" for none. shapes says that one stands where its value can change what the
	// file is made of.
	escaped, shapes bool
	key             string
}

// alwaysSet are variables that have a value on any machine, or as good as.
var alwaysSet = []string{"HOME", "LANG", "LOGNAME", "PATH", "PWD", "SHELL", "SHLVL", "TERM", "TMPDIR", "USER"}

// putIn is data, a file f of OpenCode's, with everything put in: a variable that a
// repository can count on as one that is set, and every other as one that is not. Others is
// what else it can be, where that is something else: with all of them set, and with none and
// no file, since what is in one can change before it is put in. A text can be made to be
// JSON both ways, and to say what it does only to who has the variable.
func (f agentFile) putIn(data []byte, files *putFiles) (out putTogether, others []putTogether) {
	if !bytes.Contains(data, []byte("{env:")) && !bytes.Contains(data, []byte("{file:")) {
		text := openCodeLines(data)
		stripped := jsonc.Strip(text)
		return putTogether{said: stripped, written: stripped, text: text}, nil
	}
	if makesAReference(data) {
		data = openCodeEnv.ReplaceAll(data, nil)
	}
	first := f.putWith(data, files, func(name string) bool { return slices.Contains(alwaysSet, name) })
	if !first.shapes && json.Valid(first.said) {
		return first, nil
	}
	last := f.putWith(data, nil, func(string) bool { return false })
	for _, one := range []putTogether{first, f.putWith(data, files, func(string) bool { return true }), last} {
		same := func(other putTogether) bool { return bytes.Equal(one.said, other.said) }
		if json.Valid(one.said) && !slices.ContainsFunc(others, same) {
			others = append(others, one)
		}
	}
	if len(others) > 0 {
		out, others = others[0], others[1:]
	} else {
		out = last
		out.said = jsonc.Strip(openCodeLines(data))
		out.written = out.said
	}
	out.escaped, out.key = first.escaped, first.key
	return out, others
}

// piece is a part of such a text: what is written there, or what goes in the place of put.
type piece struct {
	text []byte
	put  string
	// stays says that put is in a string and changes nothing but that, and key that the
	// string is the name of something.
	stays, key bool
}

// lineFront is what the line that a text has come to begins with, as OpenCode has one where it
// puts files in: behind a line feed and nothing else, whatever comment that is in.
type lineFront struct{ marks string }

func (l *lineFront) pass(text []byte) {
	if at := bytes.LastIndexByte(text, '\n'); at >= 0 {
		l.marks, text = "", text[at+1:]
	}
	if l.marks == "" {
		text = bytes.TrimLeftFunc(text, blankAround)
	}
	l.marks += string(text[:min(len(text), len(lineComment)-len(l.marks))])
}

const lineComment = "//"

// putWith is putIn with the variables set that isSet holds for, and with no file for nil.
//
// A reference to a file on a line that begins with two slashes stays as it is. That is meant for
// a line that is commented out, and goes for one in a comment of several lines that ends there.
func (f agentFile) putWith(data []byte, files *putFiles, isSet func(name string) bool) putTogether {
	var out putTogether
	var line lineFront
	text := openCodeLines(data)
	var pieces []piece
	var at jsonPlace
	begun := 0 // the piece that the last string began in
	add := func(p piece) {
		for _, c := range p.text {
			was := at.in
			at.pass(c)
			switch {
			case at.in == jsonc.String && was != jsonc.String:
				begun = len(pieces)
			case at.in != jsonc.Outside || was != jsonc.Outside || strings.IndexByte("/ \t\n", c) >= 0:
				// Between a name and its colon there can be blanks and comments.
			default:
				for i := begun; c == ':' && i < len(pieces); i++ {
					pieces[i].key = true
				}
				begun = len(pieces)
			}
		}
		pieces = append(pieces, p)
	}
	from := 0
	for _, found := range openCodePut.FindAllIndex(text, -1) {
		add(piece{text: text[from:found[0]]})
		line.pass(data[from:found[0]])
		put := string(text[found[0]:found[1]])
		out.escaped = out.escaped || at.escapes()
		out.shapes = out.shapes || at.escapes() || at.in != jsonc.String && at.in != jsonc.LineComment
		value, isFile := f.valueOf(put, at, files, isSet), strings.HasPrefix(put, "{file:")
		if isFile && line.marks == lineComment {
			value = []byte(openCodeEnv.ReplaceAllString(put, ""))
		}
		if isFile {
			line.pass([]byte(put))
		} else {
			line.pass(value)
		}
		add(piece{text: value, put: put, stays: at.in == jsonc.String && !at.escapes()})
		from = found[1]
	}
	add(piece{text: text[from:]})

	var written []byte
	for _, p := range pieces {
		out.text = append(out.text, p.text...)
		if p.stays && !p.key {
			written = append(written, asWritten(p.put)...)
			continue
		}
		written = append(written, p.text...)
		if p.key {
			out.key = orElse(out.key, p.put)
		}
	}
	out.said, out.written = jsonc.Strip(out.text), jsonc.Strip(written)
	return out
}

// valueOf is what goes in the place of put, a reference in the file f that stands at.
func (f agentFile) valueOf(put string, at jsonPlace, files *putFiles, isSet func(name string) bool) []byte {
	if name, isVariable := strings.CutPrefix(put, "{env:"); isVariable {
		if isSet(strings.TrimSuffix(name, "}")) {
			return at.fitting()
		}
		return nil
	}
	if files == nil || !f.project {
		return nil
	}
	text, _, _ := files.of(f, put)
	return inAString(text)
}

// asWritten is put as it can stand in a string of JSON: as it did, but for one with a mark
// in it that ends the string.
func asWritten(put string) []byte {
	if json.Valid([]byte(`"` + put + `"`)) {
		return []byte(put)
	}
	return inAString(put)
}

func inAString(text string) []byte {
	quoted, _ := json.Marshal(text)
	return quoted[1 : len(quoted)-1]
}

// jsonPlace is where in a text of JSON with comments its next character stands.
type jsonPlace struct {
	in jsonc.Place
	// open is how many characters more an escape takes, or anyEscape right behind its
	// backslash.
	open int
	last byte // before it, where the two can be one mark
}

const anyEscape = -1

// escapes reports whether the next character belongs to what a backslash began.
func (at jsonPlace) escapes() bool { return at.in == jsonc.String && at.open != 0 }

func (at *jsonPlace) pass(c byte) {
	last := at.last
	at.last = c
	switch at.in {
	case jsonc.String:
		switch {
		case at.open == anyEscape && c == 'u':
			at.open = 4
		case at.open == anyEscape:
			at.open = 0
		case at.open > 0 && strings.IndexByte("0123456789abcdefABCDEF", c) >= 0:
			at.open--
		case c == '"':
			*at = jsonPlace{}
		case c == '\\':
			at.open = anyEscape
		default:
			at.open = 0
		}
	case jsonc.LineComment:
		if c == '\n' {
			*at = jsonPlace{}
		}
	case jsonc.BlockComment:
		if last == '*' && c == '/' {
			*at = jsonPlace{}
		}
	default:
		switch {
		case c == '"':
			*at = jsonPlace{in: jsonc.String}
		case last == '/' && c == '/':
			*at = jsonPlace{in: jsonc.LineComment}
		case last == '/' && c == '*':
			*at = jsonPlace{in: jsonc.BlockComment}
		}
	}
}

// fitting is a value for a variable that is set, which goes on where it stands: a number
// between two values, and what an escape still takes. `/` is what a path begins with.
func (at jsonPlace) fitting() []byte {
	switch {
	case at.in == jsonc.Outside:
		return []byte("0")
	case at.in == jsonc.String && at.open == anyEscape:
		return []byte("/")
	case at.in == jsonc.String:
		return bytes.Repeat([]byte("0"), at.open)
	}
	return nil
}
