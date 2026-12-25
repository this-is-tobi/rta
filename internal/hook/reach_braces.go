package hook

// This file makes the words a shell makes of one with braces in it: .env{,.bak}
// is two files, {a..e} five words, and {cat,.env} a program and what it reads.
//
// **It is no pattern.** What a * stands for depends on the files there are, and
// is not known here. What braces stand for is in the line, and a shell has
// written it out before it looks for a program, a file or a flag: read as one
// word, a name in them is the name of nothing.
//
// **A few letters can ask for more words than a machine has room for**, and they
// are made one by one, as many as may be made beside a command (shellMade). Past
// that the line was read in part, and says so.

import (
	"strconv"
	"strings"
)

// bracePart is a piece of a word with braces: a text, one of several others, each
// of them pieces in its turn, or one of a sequence of numbers or letters.
type bracePart struct {
	text   string
	others [][]bracePart
	run    *braceRun
}

// braceRun is the sequence from from to to, by step, of letters or of numbers, which
// are written with as many digits as width says.
type braceRun struct {
	from, to, step int64
	width          int
	letters        bool
}

// openBrace is a { whose } was not met yet: the pieces between its commas so far,
// and those since the last.
type openBrace struct {
	done [][]bracePart
	cur  []bracePart
	from int
}

// braced hands f each of the words that a shell makes of w, whose braces and
// commas are at marks, until there is no more room for one. The first takes none:
// it is no longer than what it was made of.
func (r *reading) braced(w string, marks []int, f func(string)) {
	parts, ok := braceParts(w, marks)
	if !ok {
		r.partial = true
		f(w)
		return
	}
	first := true
	spellBraces(parts, nil, func(b []byte) bool {
		if !first && !r.make(len(b)+wordBytes) {
			return false
		}
		first = false
		f(string(b))
		return true
	})
}

// braceParts is w in pieces, and false for one with more braces open in each other,
// or more of them and their commas, than are read.
//
// A { with no comma of its own before its }, and no sequence, is a letter, and so
// is one that nothing closes, as it is to a shell: what is in it is not.
func braceParts(w string, marks []int) ([]bracePart, bool) {
	if len(marks) > shellWords {
		return nil, false
	}
	open, at := make([]openBrace, 1, 4), 0
	text := func(to int) {
		if to > at {
			top := &open[len(open)-1]
			top.cur = append(top.cur, bracePart{text: w[at:to]})
		}
	}
	for _, i := range marks {
		switch w[i] {
		case '{':
			if len(open) > shellNesting {
				return nil, false
			}
			text(i)
			open, at = append(open, openBrace{from: i}), i+1
		case ',':
			if len(open) == 1 {
				continue
			}
			text(i)
			top := &open[len(open)-1]
			top.done, top.cur, at = append(top.done, top.cur), nil, i+1
		case '}':
			if len(open) == 1 {
				continue
			}
			text(i)
			top := open[len(open)-1]
			open, at = open[:len(open)-1], i+1
			below := &open[len(open)-1]
			run, ok := runOf(w[top.from+1 : i])
			switch {
			case len(top.done) > 0:
				below.cur = append(below.cur, bracePart{others: append(top.done, top.cur)})
			case ok:
				below.cur = append(below.cur, bracePart{run: run})
			default:
				below.cur = append(append(append(below.cur, bracePart{text: "{"}), top.cur...), bracePart{text: "}"})
			}
		}
	}
	text(len(w))
	for len(open) > 1 {
		top := open[len(open)-1]
		open = open[:len(open)-1]
		below := &open[len(open)-1]
		below.cur = append(below.cur, bracePart{text: "{"})
		for _, other := range top.done {
			below.cur = append(append(below.cur, other...), bracePart{text: ","})
		}
		below.cur = append(below.cur, top.cur...)
	}
	return open[0].cur, true
}

// runOf is the sequence that s, what is in a pair of braces, says: from one number
// or letter to another, and by how many at a time.
func runOf(s string) (*braceRun, bool) {
	from, to, ok := strings.Cut(s, "..")
	if !ok {
		return nil, false
	}
	to, by, stepped := strings.Cut(to, "..")
	r := &braceRun{step: 1}
	if stepped {
		n, err := strconv.ParseInt(by, 10, 32)
		if err != nil {
			return nil, false
		}
		r.step = max(n, -n, 1)
	}
	if len(from) == 1 && len(to) == 1 && letter(from[0]) && letter(to[0]) {
		r.from, r.to, r.letters = int64(from[0]), int64(to[0]), true
		return r, true
	}
	// As many bits as leave room for the difference of any two, and a step past them. A
	// longer number names nothing, written out or not.
	var errs [2]error
	r.from, errs[0] = strconv.ParseInt(from, 10, 62)
	r.to, errs[1] = strconv.ParseInt(to, 10, 62)
	if errs[0] != nil || errs[1] != nil {
		return nil, false
	}
	for _, n := range []string{from, to} {
		// A number that begins with a 0 has the others written as long as the
		// longer of the two.
		if digits := strings.TrimLeft(n, "+-"); len(digits) > 1 && digits[0] == '0' {
			r.width = max(len(from), len(to))
		}
	}
	return r, true
}

func letter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// spellBraces hands f each word that parts make after before, and is false once f
// was. What it hands over is its own again when f returns.
func spellBraces(parts []bracePart, before []byte, f func([]byte) bool) bool {
	if len(parts) == 0 {
		return f(before)
	}
	p, rest := parts[0], parts[1:]
	then := func(b []byte) bool { return spellBraces(rest, b, f) }
	switch {
	case p.others != nil:
		for _, other := range p.others {
			if !spellBraces(other, before, then) {
				return false
			}
		}
		return true
	case p.run != nil:
		step, many := p.run.step, (p.run.to-p.run.from)/p.run.step
		if many < 0 {
			step, many = -step, -many
		}
		for i := range many + 1 {
			if !then(p.run.spell(before, p.run.from+i*step)) {
				return false
			}
		}
		return true
	}
	return then(append(before, p.text...))
}

// spell is before with n after it, as the sequence writes it.
func (r *braceRun) spell(before []byte, n int64) []byte {
	if r.letters {
		return append(before, byte(n)) //nolint:gosec // between two letters of ASCII
	}
	if n < 0 {
		before = append(before, '-')
	}
	var digits [20]byte
	s := strings.TrimPrefix(string(strconv.AppendInt(digits[:0], n, 10)), "-")
	for i := len(s); i < r.width; i++ {
		if n >= 0 || i > len(s) {
			before = append(before, '0')
		}
	}
	return append(before, s...)
}
