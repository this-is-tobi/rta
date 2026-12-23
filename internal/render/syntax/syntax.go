// Package syntax tells the parts of a text written in a known language apart — its
// keys, its strings, its comments, the lines a patch adds — for a renderer to draw
// each in a colour of its own (view.Text.Syntax, view.Pair.Syntax).
//
// It reads a text for how it looks and not for what it means: there is no parse tree,
// a text cut in the middle or not written in its language at all is marked as far as
// it reads and drawn whole either way, and nothing here can fail.
//
// rta's own and not a highlighter's. The library every Go program reaches for is
// close to a megabyte linked, and drives backtracking expressions over a text that is
// often somebody else's: the body a server sent, a file in a repository that was
// cloned a minute ago. Every scanner here goes over a text once, whatever it holds
// (TestTheWorkIsInTheLengthOfTheText).
package syntax

import (
	"maps"
	"slices"
	"strings"
)

// Kind is what a part of a text is.
type Kind uint8

// The kinds. A renderer gives each a colour, and Plain none.
const (
	Plain Kind = iota
	// Comment is what a reader may skip: a comment, a patch's bookkeeping.
	Comment
	// Key is a name something is given under: a key, an attribute, a variable.
	Key
	// String is text between quotes, or in a here document.
	String
	// Value is a number, a date, true, false and null.
	Value
	// Keyword is a word the language gives a meaning to, an element's name in markup.
	Keyword
	// Title is a line that names what follows it: a section, a file of a patch.
	Title
	// Mark is punctuation that says more than where a thing ends: a patch's hunk, a
	// YAML document, anchor or block, the word a here document ends at.
	Mark
	// Added and Removed are the lines a patch adds and takes away.
	Added
	Removed
	// Fault and Warning are what a log says went wrong, and what it says may.
	Fault
	Warning
	kinds
)

// Kinds is how many kinds there are.
const Kinds = int(kinds)

var kindNames = [...]string{"plain", "comment", "key", "string", "value", "keyword", "title", "mark", "added", "removed", "fault", "warning"}

func (k Kind) String() string { return kindNames[k] }

// Run is the next Len bytes of a text, all of one kind.
type Run struct {
	Kind Kind
	Len  int
}

// Known reports whether word names a language Scan reads.
func Known(word string) bool {
	_, ok := languages[word]
	return ok
}

// Words is every word that names a language, in order.
func Words() []string { return slices.Sorted(maps.Keys(languages)) }

// Scan splits text into runs, each a different kind from the one before, that cover it
// whole. None for a word that names no language.
func Scan(word, text string) []Run {
	runs, _ := scan(word, text)
	return runs
}

// scan is Scan, and how many bytes were looked at on the way, which is what holds a
// scanner to the length of its text.
func scan(word, text string) (runs []Run, looked int) {
	read, ok := languages[word]
	if !ok {
		return nil, 0
	}
	s := &scanner{text: text}
	read(s)
	s.mark(Plain, len(text), len(text))
	return s.runs, s.looked
}

// scanner is a text on its way to runs.
type scanner struct {
	text   string
	marked int // how much of text is in runs
	runs   []Run
	looked int
}

// mark says text[from:to] is of kind, and what lies between it and the last thing
// marked is plain.
func (s *scanner) mark(kind Kind, from, to int) {
	s.add(Plain, from-s.marked)
	s.add(kind, to-from)
	s.marked = to
}

func (s *scanner) add(kind Kind, n int) {
	if n <= 0 {
		return
	}
	if last := len(s.runs) - 1; last >= 0 && s.runs[last].Kind == kind {
		s.runs[last].Len += n
		return
	}
	s.runs = append(s.runs, Run{Kind: kind, Len: n})
}

// has reports whether text holds what at i.
func (s *scanner) has(i int, what string) bool {
	return what != "" && strings.HasPrefix(s.text[i:], what)
}

// is reports whether the byte at i is one of set; false past the end.
func (s *scanner) is(i int, set string) bool {
	return i < len(s.text) && strings.IndexByte(set, s.text[i]) >= 0
}

// ends reports whether a line, or the text, ends at i.
func (s *scanner) ends(i int) bool { return i >= len(s.text) || s.text[i] == '\n' }

// stands reports whether nothing but a blank or the line's end is at i: what an
// indicator of YAML's has to be followed by to be one.
func (s *scanner) stands(i int) bool { return s.ends(i) || blank(s.text[i]) }

// line is where the line i is on ends.
func (s *scanner) line(i int) int {
	from := i
	if n := strings.IndexByte(s.text[i:], '\n'); n >= 0 {
		i += n
	} else {
		i = len(s.text)
	}
	s.looked += i - from + 1
	return i
}

// blanks is the first byte from i on that is not a blank.
func (s *scanner) blanks(i int) int {
	from := i
	for i < len(s.text) && blank(s.text[i]) {
		i++
	}
	s.looked += i - from + 1
	return i
}

// past is where what ends, searched for from i on, and -1 where it is not there.
func (s *scanner) past(i int, what string) int {
	n := strings.Index(s.text[i:], what)
	if n < 0 {
		s.looked += len(s.text) - i
		return -1
	}
	s.looked += n + len(what)
	return i + n + len(what)
}

func blank(b byte) bool { return b == ' ' || b == '\t' || b == '\r' }

func digit(b byte) bool { return b >= '0' && b <= '9' }

// letter reports whether b is part of a word in every language here. Every byte of a
// character outside ASCII is, so that no run ends inside one.
func letter(b byte) bool {
	return b == '_' || b >= 0x80 || digit(b) || (b|0x20 >= 'a' && b|0x20 <= 'z')
}

// literal reports whether word is a value by itself: a number, a date, or one of the
// words the language writes a value with.
func literal(word string, values words) bool { return values[word] || numeric(word) }

// numeric reports whether word is written as a number or a date is. An address and a
// version are as well, which is a colour and costs nobody anything.
func numeric(word string) bool {
	word = strings.TrimLeft(word, "+-")
	if word == "" || !digit(word[0]) {
		return false
	}
	if hex, ok := strings.CutPrefix(strings.ToLower(word), "0x"); ok {
		return hex != "" && strings.Trim(hex, "0123456789abcdef_") == ""
	}
	if dated(word) {
		return strings.Trim(word, "0123456789-:.+TtZz") == ""
	}
	return strings.Trim(word, "0123456789._eE+-") == "" && !strings.ContainsAny(word[len(word)-1:], "eE+-")
}

// dated reports whether word opens with a date, year first.
func dated(word string) bool {
	if len(word) < 10 || word[4] != '-' || word[7] != '-' {
		return false
	}
	for i := range 10 {
		if i != 4 && i != 7 && !digit(word[i]) {
			return false
		}
	}
	return true
}
