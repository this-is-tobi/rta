package view

import (
	"encoding/json"
	"path"
	"strings"
)

// Stored is the line of a value somebody else wrote and a store kept: the entry of a
// key, a field of a secret, the payload of a message. It is graded by nothing, since a
// value that begins with "failed" is no failure of the page's (StatusPlain), and drawn
// in the language it says it is written in (SyntaxIn).
func Stored(key, value string) Pair {
	return Pair{Key: key, Value: value, Status: StatusPlain, Syntax: SyntaxIn(value)}
}

// SyntaxIn is the word for the language a text is written in, by the text alone: for a
// value kept under a name that says nothing, where SyntaxOf has nothing to read. "" for
// a text that could be prose.
//
// It says so only of what prose is not: a JSON object or list, whole; a text that opens
// by naming itself, as a script, XML and HTML do; and two lines or more that all have
// the shape of YAML, of variables or of a file of settings. A word, a token, a sentence
// and a single "key: value" are most of what a store holds, and drawn as something they
// are not they would be harder to read, while a document taken for prose is the text it
// always was.
//
// A text over 1 MiB is not read: no host draws one that long in colours.
func SyntaxIn(text string) string {
	if len(text) > maxTold {
		return ""
	}
	text = strings.TrimSpace(strings.TrimPrefix(text, "\xef\xbb\xbf"))
	switch {
	case text == "":
		return ""
	case text[0] == '{' || text[0] == '[':
		if json.Valid([]byte(text)) {
			return "json"
		}
	case strings.HasPrefix(text, "#!"):
		return interpreted(text)
	case opens(text, "<?xml"):
		return "xml"
	case opens(text, "<!doctype html"), opens(text, "<html"):
		return "html"
	}
	for _, l := range lineLanguages {
		if l.wrote(text) {
			return l.word
		}
	}
	return ""
}

// maxTold is the longest text SyntaxIn reads.
const maxTold = 1 << 20

// opens reports whether text begins with what, in any case.
func opens(text, what string) bool {
	return len(text) >= len(what) && strings.EqualFold(text[:len(what)], what)
}

// interpreters is the word for the language of each program a script's first line names,
// without the version some of them carry.
var interpreters = map[string]string{
	"sh": "shell", "bash": "shell", "zsh": "shell", "dash": "shell", "ksh": "shell", "ash": "shell",
	"python": "python", "node": "javascript", "deno": "javascript", "bun": "javascript",
}

// interpreted is the language of a script, by the program its first line names: by its
// path, or by its name to env, whose own options come before it.
func interpreted(text string) string {
	first, _, _ := strings.Cut(strings.TrimPrefix(text, "#!"), "\n")
	words := strings.Fields(first)
	for i, word := range words {
		name := path.Base(word)
		if i == 0 && name == "env" || i > 0 && (strings.HasPrefix(word, "-") || strings.Contains(word, "=")) {
			continue
		}
		return interpreters[strings.TrimRight(name, "0123456789.")]
	}
	return ""
}

// lineLanguages are the languages told by the shape of their lines, each of which reads
// every line of a text and says what it is, in the order they are asked in.
var lineLanguages = []lineLanguage{
	{word: "yaml", read: yamlLine, remarks: "#"},
	{word: "env", read: envLine, remarks: "#"},
	{word: "ini", read: iniLine, remarks: "#;", headed: true},
}

type lineLanguage struct {
	word    string
	read    func(line string) lineShape
	remarks string // the characters a line that says nothing begins with
	headed  bool   // the first line that says something has to be a heading
}

// lineShape is what a line is in a language.
type lineShape uint8

const (
	foreign lineShape = iota // no line of the language
	within                   // one that goes on with the line above
	names                    // one that names something: key and value
	heads                    // one that opens a part: a section, a document, an item
)

// wrote reports whether text is written in l: every line one of the language's, two of
// them at least that say something, and one at least that names something.
func (l lineLanguage) wrote(text string) bool {
	said, named := 0, false
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, " \t\r\n")
		if bare := strings.TrimLeft(line, " \t"); bare == "" || strings.IndexByte(l.remarks, bare[0]) >= 0 {
			continue
		}
		shape := l.read(line)
		if shape == foreign || said == 0 && (shape == within || l.headed && shape != heads) {
			return false
		}
		said++
		named = named || shape == names
	}
	return said > 1 && named
}

// yamlLine reads a line of YAML. One that is indented belongs to the line above and is
// not read, with blanks alone: YAML does not indent with a tab, and a makefile does.
func yamlLine(line string) lineShape {
	switch {
	case line[0] == ' ':
		return within
	case line == "---" || line == "..." || line == "-":
		return heads
	}
	item, listed := strings.CutPrefix(line, "- ")
	if yamlKeyed(strings.TrimLeft(item, " ")) {
		return names
	}
	if listed {
		return heads
	}
	return foreign
}

// yamlKeyed reports whether a line begins with a key: one word, or a name in quotes, then
// a colon with a blank or the line's end after it. The blank is YAML's own rule, and what
// tells a key from an address and a time of day.
func yamlKeyed(line string) bool {
	var after string
	if line != "" && (line[0] == '"' || line[0] == '\'') {
		_, after, _ = strings.Cut(line[1:], line[:1])
	} else {
		word := strings.IndexAny(line, ": \t{}[],&*!|>%`@\x00")
		if word < 1 {
			return false
		}
		after = line[word:]
	}
	after, found := strings.CutPrefix(after, ":")
	return found && (after == "" || after[0] == ' ')
}

// envLine reads a line of a file of variables.
func envLine(line string) lineShape {
	name, _, found := strings.Cut(strings.TrimPrefix(line, "export "), "=")
	if !found || name == "" || name[0] >= '0' && name[0] <= '9' {
		return foreign
	}
	for _, c := range name {
		if c != '_' && (c < '0' || c > '9') && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
			return foreign
		}
	}
	return names
}

// iniLine reads a line of a file of settings in sections.
func iniLine(line string) lineShape {
	if line[0] == '[' && line[len(line)-1] == ']' {
		return heads
	}
	if name, _, found := strings.Cut(line, "="); found && strings.TrimSpace(name) != "" {
		return names
	}
	return foreign
}
