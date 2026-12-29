// Package datapath names one part of a document: `spec.containers[0].image`.
//
// It is a small language on purpose. A path is typed by a person into a command
// and by an agent into an argument, and both have to be right about it the first
// time, so it is the part that every such language agrees on, keys and places in
// lists, and what they disagree about is left out: no filters, no functions, no
// search at any depth.
//
//	a.b        the key b of what is under a
//	["a.b/c"]  a key with a dot, a bracket or a quote in it; ['a.b/c'] is the same
//	[0] [-1]   a place in a list, the first and the last
//	[*]        every item: the rest of the path is asked of each, and the answer
//	           is one list of what was found, also with a [*] in a [*]
//
// A path may begin with `.` or `$`, as in the languages that ask for one.
package datapath

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/format"
)

// MaxLen is the longest path that is read, in bytes. It bounds the steps, and
// with them how deep the evaluation goes into itself, once for each `[*]`.
const MaxLen = 1 << 10

// Path is a path that was read. The zero one is the whole document.
type Path struct {
	text  string
	root  int // how much of the text says no more than that a path begins
	steps []step
}

type kind int

const (
	aKey kind = iota
	anIndex
	everyItem
)

// step is one key or one bracket: which, and where in the text it begins, the dot
// before it included.
type step struct {
	kind  kind
	key   string
	index int
	at    int
}

// Error is what is wrong with a path, and at which character of it, from 1.
type Error struct {
	Says string
	At   int
	Hint string
}

func (e *Error) Error() string { return fmt.Sprintf("%s, at character %d", e.Says, e.At) }

const (
	brackets = `in brackets goes [0] for the first item of a list, [-1] for the last, [*] for every one, or a key in quotes, ["a.b/c"]`
	quoted   = `a key with a dot, a bracket, a quote or a * in it is written in brackets and quotes, ["a.b/c"]`
)

// apart are the characters that a key without quotes ends at, or may not hold.
const apart = `.[]"'*`

// Parse reads a path. What it returns beside one is always an *Error.
func Parse(text string) (Path, error) {
	if len(text) > MaxLen {
		return Path{}, &Error{Says: "the path is longer than " + format.Bytes(MaxLen), At: utf8.RuneCountInString(text[:MaxLen]),
			Hint: "take the part that holds what you want, and the rest from that"}
	}
	p := &parser{text: text}
	root := p.root()
	for p.at < len(text) && p.err == nil {
		p.step()
	}
	if p.err != nil {
		return Path{}, p.err
	}
	return Path{text: text, root: root, steps: p.steps}, nil
}

type parser struct {
	text  string
	at    int
	steps []step
	err   error
}

func (p *parser) fail(at int, hint, says string, args ...any) {
	p.err = &Error{Says: fmt.Sprintf(says, args...), At: utf8.RuneCountInString(p.text[:at]) + 1, Hint: hint}
}

// root passes over what a path may begin with. A `$` is the document when it
// stands alone: `$schema` and `$ref` are keys that documents have.
func (p *parser) root() int {
	if rest, ok := strings.CutPrefix(p.text, "$"); ok && (rest == "" || rest[0] == '.' || rest[0] == '[') {
		p.at = 1
	} else if p.text == "." || strings.HasPrefix(p.text, ".[") {
		p.at = 1
	}
	return p.at
}

func (p *parser) step() {
	begins := p.at
	switch c := p.text[p.at]; {
	case c == '[':
		p.bracket()
		return
	case c == '.':
		p.at++
	case begins > 0 && p.text[begins-1] == ']':
		p.fail(begins, "after a ] comes a dot and a key, or another [", "a dot is missing")
		return
	}
	rest := p.text[p.at:]
	end := strings.IndexAny(rest, apart)
	if end < 0 {
		end = len(rest)
	}
	switch {
	case end < len(rest) && rest[end] != '.' && rest[end] != '[':
		hint := quoted
		if rest[end] == '*' {
			hint = "[*] is every item of a list, and " + quoted
		}
		p.fail(p.at+end, hint, "a %c is not read here", rest[end])
	case end > 0:
		p.steps = append(p.steps, step{kind: aKey, key: rest[:end], at: begins})
		p.at += end
	case strings.HasPrefix(rest, "."):
		p.fail(p.at, "write every key on the way: a path does not search at any depth", "a key is missing between two dots")
	case strings.HasPrefix(rest, "["):
		p.fail(p.at, "a bracket goes right after what it is asked of, a[0], with no dot before it", "a key is missing after the dot")
	default:
		p.fail(p.at, "end the path with a key or a bracket", "a key is missing after the dot")
	}
}

// bracket reads from a `[` to its `]`.
func (p *parser) bracket() {
	begins := p.at
	inside := p.text[begins+1:]
	if quote := strings.IndexAny(inside, `"'`); quote == 0 {
		key, after, closed := strings.Cut(inside[1:], inside[:1])
		switch {
		case !closed:
			p.fail(begins+1, quoted, "the quote that opens here is not closed")
		case !strings.HasPrefix(after, "]"):
			p.fail(len(p.text)-len(after), quoted+`; one with a " in it is written with '`, "a ] is missing after the quote")
		default:
			p.steps = append(p.steps, step{kind: aKey, key: key, at: begins})
			p.at = len(p.text) - len(after) + 1
		}
		return
	}
	inside, _, closed := strings.Cut(inside, "]")
	if !closed {
		p.fail(begins, brackets, "the [ that opens here is not closed")
		return
	}
	one := step{kind: everyItem, at: begins}
	if inside != "*" {
		digits := strings.TrimPrefix(inside, "-")
		if digits == "" || strings.Trim(digits, "0123456789") != "" {
			p.fail(begins+1, brackets, "what is in the brackets is no place in a list")
			return
		}
		index, err := strconv.Atoi(inside)
		if err != nil {
			p.fail(begins+1, brackets, "the number in the brackets is larger than any list")
			return
		}
		one = step{kind: anIndex, index: index, at: begins}
	}
	p.steps = append(p.steps, one)
	p.at = begins + 1 + len(inside) + 1
}
