package match

import (
	"cmp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/inorder"
)

// Why an item was found, said of its text: a list of matches that does not show
// what matched leaves the person who typed the query to look for it, and an entry
// that is there for a word of its summary reads as one that is there by mistake.
//
// The marks are read from what the ranking recorded, and never looked for a second
// time by another rule: a list that marked every place the letters occur would mark
// the "port" of "exports" beside the net.port that the query found, and say of an
// entry a synonym found that nothing did.

// Mark is a run of a text that a word of the query matched: its bytes from Start up
// to End.
type Mark struct{ Start, End int }

// found is how one word of a query was found in an item, as wordScore scored it.
type found struct {
	// word is what was found, in lower case: the word of the query, or that word
	// without the plural s it had to lose first.
	word string
	// within is a word found nowhere but inside others. One that was found better
	// than that is not marked there, since that is not what the item is listed for.
	within bool
	// near is a word that is not in the item as it was typed: the item's own is the
	// start of it, or a letter or two away.
	near bool
}

// Marks is what of text the query matched, first to last and apart. The text is any
// of the item's, its ID, its title or its summary, or several of them on one line. A
// word that a keyword answered to is marked where the text has it too and nowhere
// otherwise: the keywords are in none of them.
func (r Result) Marks(text string) []Mark {
	if len(r.found) == 0 {
		return nil
	}
	var marks []Mark
	for _, w := range wordsIn(text) {
		for _, f := range r.found {
			marks = append(marks, f.marks(w)...)
		}
	}
	return joined(marks)
}

func (f found) marks(w placed) []Mark {
	switch {
	case f.near:
		return f.common(w)
	case strings.HasPrefix(w.word, f.word):
		return []Mark{w.mark(0, len(f.word))}
	case !f.within:
		return nil
	}
	var marks []Mark
	for at := 0; ; {
		i := strings.Index(w.word[at:], f.word)
		if i < 0 {
			return marks
		}
		marks = append(marks, w.mark(at+i, at+i+len(f.word)))
		at += i + len(f.word)
	}
}

// common is the characters a word that is only near the query's has in common with
// it: how the two begin and how they end. What differs is what was mistyped, and
// marking it would say the query has it.
func (f found) common(w placed) []Mark {
	if nearWord(f.word, w.word, anySlip) == 0 {
		return nil
	}
	typed, have := []rune(f.word), []rune(w.word)
	least := min(len(typed), len(have))
	head := 0
	for head < least && typed[head] == have[head] {
		head++
	}
	tail := 0
	for tail < least-head && typed[len(typed)-1-tail] == have[len(have)-1-tail] {
		tail++
	}
	var marks []Mark
	if head > 0 {
		marks = append(marks, Mark{w.at[0], w.at[head]})
	}
	if tail > 0 {
		marks = append(marks, Mark{w.at[len(have)-tail], w.at[len(have)]})
	}
	return marks
}

// placed is a word of a text in lower case, as Words has it, and where in the text
// it is: the byte each of its characters starts at, and the one after its last. Not
// one offset, because a letter and its lower case can differ in length.
type placed struct {
	word string
	at   []int
}

// mark is the bytes start up to end of the word, as bytes of the text it is in.
func (w placed) mark(start, end int) Mark {
	return Mark{w.at[utf8.RuneCountInString(w.word[:start])], w.at[utf8.RuneCountInString(w.word[:end])]}
}

// wordsIn is Words, each word with its place in s.
func wordsIn(s string) []placed {
	var out []placed
	var word strings.Builder
	var at []int
	end := func(i int) {
		if len(at) > 0 {
			out = append(out, placed{word: word.String(), at: append(at, i)})
		}
		word.Reset()
		at = nil
	}
	for i, r := range s {
		r = unicode.ToLower(r)
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			end(i)
			continue
		}
		word.WriteRune(r)
		at = append(at, i)
	}
	end(len(s))
	return out
}

// joined is the marks in the order of the text, those that touch or overlap as one:
// two words of a query can begin the same word.
func joined(marks []Mark) []Mark {
	inorder.By(marks, func(a, b Mark) int { return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(a.End, b.End)) })
	var out []Mark
	for _, m := range marks {
		if n := len(out); n > 0 && m.Start <= out[n-1].End {
			out[n-1].End = max(out[n-1].End, m.End)
			continue
		}
		out = append(out, m)
	}
	return out
}
