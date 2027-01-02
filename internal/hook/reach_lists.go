package hook

// This file gives a command the words that an array holds, and those that the script or the
// function that it is in is given: `args=(--force); git push "${args[@]}"` is a `git push
// --force`, and so is `sh -c 'git push "$@"' _ --force`.
//
// **Either is a variable with several words for a value**, the arguments one that is called
// "@". So what holds of a variable holds of them (reach_variables.go): the values that it may
// have, and those that a loop or a function gives it further on, and that a command is read
// with each. One that no argument is given for is one that nobody said the value of.
//
// **Which shell reads the line is not in it.** ${a[1]} is the second word of an array in bash
// and the first in zsh, and $a the first and all of them. It is read as both have it.

import (
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/credname"
)

// wordEnd stands behind each word of a list, and between those that an expansion makes of
// one: no word of a shell's has it in it.
const wordEnd = "\x00"

// listOf is words as the text of a value that is a list.
func listOf(words []string) string {
	var b strings.Builder
	for _, w := range words {
		b.WriteString(w)
		b.WriteString(wordEnd)
	}
	return b.String()
}

// first are the first n words of v, and what is left of its text behind them.
func (v value) first(n int) (words []string, rest string) {
	if !v.list {
		return []string{v.text}, ""
	}
	for rest = v.text; rest != "" && len(words) < n; {
		var w string
		w, rest, _ = strings.Cut(rest, wordEnd)
		words = append(words, w)
	}
	return words, rest
}

// words are all of them.
func (v value) words() []string {
	words, _ := v.first(len(v.text))
	return words
}

// filling is the array whose words are being read: what it is called, that they come after
// those that it has, and that it is a function's own.
type filling struct {
	name          string
	longer, local bool
}

// fillsArray is the array that the word before a ( gives its words, and false for a ( that is none's.
func (l *lexer) fillsArray() (filling, bool) {
	w := l.word.String()
	if !l.inWord || !strings.HasSuffix(w, "=") || !assignment(w) {
		return filling{}, false
	}
	name, longer := strings.CutSuffix(strings.TrimSuffix(w, "="), "+")
	return filling{name: name, longer: longer, local: wordAt(l.cur.words, 0) == "local"}, true
}

// inList reads the c at i, a parenthesis or a | among the words in a ( ), an array's or those
// that a loop of zsh's goes over: one in a pattern is a letter of it, and the last ends the words.
func (l *lexer) inList(c byte, i int) int {
	switch c {
	case '(':
		l.over++
	case ')':
		l.over--
	}
	switch {
	case l.over > 0:
		l.add(string(c))
	case l.array > 0:
		l.endArray()
	default:
		l.endCommand()
	}
	return i + 1
}

// endArray ends the words of the array being read, at the ) behind them. They are no command,
// and run nothing until one is made of them.
func (l *lexer) endArray() {
	l.endWord()
	ways := append([]reread{{l.cur, l.noted}}, l.others(l.from, l.to)...)
	now, into := holding{more: l.missed}, l.filling
	for _, w := range ways {
		now.add(w.list())
	}
	l.next()
	l.array, l.filling = 0, filling{}
	l.parens--
	l.endParen()
	if before, ok := l.vars.find(into.name); ok && into.longer {
		now = l.longer(before, now)
	}
	l.vars.give(into.name, now, into.local)
}

// list is the words of c as the value of an array: of `[key]=word`, the word.
func (c reread) list() value {
	words := slices.Clone(c.words)
	for i, w := range words {
		if _, _, ok := element(w); ok {
			_, words[i], _ = strings.Cut(w, "=")
		}
	}
	return listed(words, c.notes, 0)
}

// listed is a value that is words, those of a command from the from-th on that notes are of.
func listed(words []string, notes []notedWord, from int) value {
	to := from + len(words)
	return value{text: listOf(words), list: true, filled: filledIn(notes, false, from, to), fetched: fetchedIn(notes, false, from, to)}
}

// longer is an array that held before, with what it is given behind that.
func (l *lexer) longer(before, more holding) holding {
	out := holding{more: before.more || more.more}
	for _, a := range before.values {
		for _, b := range more.values {
			if !l.r.make(len(a.text) + len(b.text)) {
				out.more = true
				return out
			}
			out.add(value{text: listOf(a.words()) + b.text, list: true, filled: a.filled || b.filled, fetched: a.fetched || b.fetched})
		}
	}
	return out
}

// add gives h one more value that it may have, up to as many as are read.
func (h *holding) add(v value) {
	switch {
	case slices.Contains(h.values, v):
	case len(h.values) == variableValues:
		h.more = true
	default:
		h.values = append(h.values, v)
	}
}

// element is the name of the array that the word w gives one of its words to, files[0]=x, and
// which that is: "" for one that is not told by its number, of which the lexer leaves nothing
// between the brackets.
func element(w string) (name, index string, ok bool) {
	name, _, _ = strings.Cut(w, "=")
	name, ok = strings.CutSuffix(strings.TrimSuffix(name, "+"), "]")
	open := strings.LastIndexByte(name, '[')
	if !ok || open < 0 || strings.Trim(name[open+1:], "0123456789") != "" {
		return "", "", false
	}
	return name[:open], name[open+1:], true
}

// withElement is an array that held before, and is given v at index. One that holds as many
// words as that says has it behind them in bash, and for the last of them in zsh.
func (l *lexer) withElement(before holding, index string, v value) holding {
	out := holding{more: before.more}
	at, err := strconv.Atoi(index)
	for _, a := range before.values {
		if !l.r.make(len(a.text) + len(v.text) + wordBytes) {
			out.more = true
			break
		}
		words := a.words()
		with := func(words []string) {
			out.add(value{text: listOf(words), list: true, filled: a.filled || v.filled, fetched: a.fetched || v.fetched})
		}
		if err == nil && 0 < at && at <= len(words) {
			with(slices.Concat(words[:at-1], []string{v.text}, words[at:]))
		}
		if err == nil && at < len(words) {
			with(slices.Concat(words[:at], []string{v.text}, words[at+1:]))
		} else {
			with(append(words, v.text))
		}
	}
	return out
}

// lists is whether the variable called name may hold an array, of none that a credential is in by its
// name.
func (l *lexer) lists(name string) bool {
	held, _ := l.shell().find(name)
	return !credname.Env(name) && slices.ContainsFunc(held.values, func(v value) bool { return v.list })
}

// look is what the variable called name holds where the command is read, or the one word of an
// array that an index names, a[0], and any of them for an index that is no number. An
// argument is called by its number alone.
func (l *lexer) look(name string) (holding, bool) {
	array, index, one := strings.Cut(strings.TrimSuffix(name, "]"), "[")
	numbered := isNumber(name) && name != "0"
	if numbered {
		array, index, one = "@", name, true
	}
	if array == "@" {
		l.r.uses++
	}
	if !one {
		return l.shell().find(name)
	}
	held, ok := l.shell().find(array)
	out := holding{more: held.more}
	for _, v := range held.values {
		// Looking for it is paid for, but for the last time.
		if !v.list || !l.r.make(1) {
			out.add(unsaid(variableOf(name)).values[0])
			continue
		}
		words, rest := v.first(variableValues)
		l.r.make(len(v.text) - len(rest))
		if at, err := strconv.Atoi(index); numbered {
			if err != nil || at > len(words) {
				out.add(unsaid(name).values[0])
				continue
			}
			words, rest = words[at-1:at], ""
		} else if err == nil && at >= 0 && (at < len(words) || at == len(words) && at > 0 && rest == "") {
			words, rest = words[max(at-1, 0):min(at+1, len(words))], ""
		}
		out.more = out.more || rest != ""
		for _, w := range slices.Backward(words) {
			out.add(value{text: w, filled: v.filled, fetched: v.fetched})
		}
	}
	return out, ok && len(out.values) > 0
}

// variableOf is the variable that one called name is an element of, or is.
func variableOf(name string) string {
	array, _, _ := strings.Cut(name, "[")
	return array
}

// ofArray is what the shell puts in place of one word of the array called name, or of all of
// them, whose [ is at next, and where that ends.
func (l *lexer) ofArray(s, name string, next int, braced, quoted bool) (text string, end int) {
	if which := at(s, next+1); (which == '@' || which == '*') && at(s, next+2) == ']' {
		return l.allOf(s, name, next+3, which == '@', braced, quoted)
	}
	end = l.param(next+1, ']', quoted)
	text, last, ok := l.valueOf(s, name+s[next:max(next+1, end-1)]+"]", end, braced, quoted)
	if ok {
		return text, last
	}
	if l.filled = true; braced {
		end = l.param(end, '}', quoted)
	}
	return "$" + name, end
}

// allOf is ofArray for all of its words, or for the arguments, which are words of their own where each says so, with a
// wordEnd between them.
func (l *lexer) allOf(s, name string, next int, each, braced, quoted bool) (text string, end int) {
	held, _ := l.look(name)
	v := l.takes(name, held)
	if !l.r.make(len(v.text)) {
		v, l.filled = unsaid(name).values[0], true
	}
	words := v.words()
	if braced {
		words, next = l.someOf(words, s[next:], name, quoted), l.param(next, '}', quoted)
	}
	if !quoted || !each || !l.splits() {
		return strings.Join(words, " "), next
	}
	l.gone = l.gone || len(words) == 0
	return strings.Join(words, wordEnd), next
}

// someOf are the words that a ${…} makes of those of an array, rest being what follows its name: of
// what is not read here, them as they are, or one that nobody said.
func (l *lexer) someOf(words []string, rest, name string, quoted bool) []string {
	other, how := l.otherwise(rest, quoted, 0)
	from, most, ok := slice(rest)
	again := strings.TrimLeft(rest, `:+"`)
	switch {
	case how == '+' && len(words) == 0:
		return nil
	case how == '+' && (strings.HasPrefix(again, "${"+name+"[") || name == "@" && strings.HasPrefix(again, "$@")):
		return words // ${a[@]+"${a[@]}"}, for a shell that takes none of them for an error
	case how == '+', how != 0 && len(words) == 0:
		return []string{other}
	case how != 0:
		return words
	case ok:
		if name == "@" {
			from = max(from-1, 0) // it counts from the script's own name
		}
		words = words[min(from, len(words)):]
		return words[:min(most, len(words))]
	}
	out := make([]string, len(words))
	for i, w := range words {
		if out[i], ok = l.cut(w, rest, quoted, 0); ok {
			continue
		}
		if l.way("", 2) == 0 {
			l.filled = true
			return []string{"$" + name}
		}
		return words
	}
	return out
}

// shifted is the arguments without the first n, and where any says so without more of them besides,
// up to the last: what a loop that shifts them has.
func (h holding) shifted(n int, more bool) holding {
	out := holding{more: h.more, listed: h.listed}
	for _, v := range h.values {
		for range min(n, len(v.text)) {
			if v.list {
				_, v.text, _ = strings.Cut(v.text, wordEnd)
			}
		}
		out.add(v)
		for more && v.list && len(out.values) < variableValues {
			_, rest, _ := strings.Cut(v.text, wordEnd)
			if v.text = rest; rest == "" {
				break
			}
			out.add(v)
		}
	}
	slices.Reverse(out.values) // the first time is the one that it is read with
	return out
}

// argumentsAt is which of the words behind a set are arguments from there on, and -1 where none is.
func argumentsAt(words []string) int {
	for i := 0; i < len(words); i++ {
		switch w := words[i]; {
		case w == "--" || w == "-":
			if i+1 == len(words) {
				return -1
			}
			return i + 1
		case w == "" || w[0] != '-' && w[0] != '+':
			return i
		case strings.ContainsAny(w, "A"):
			return -1 // an array of ksh's
		case strings.HasSuffix(w, "o"):
			i++
		}
	}
	return -1
}

// slice is which words a ${…:from:most} takes, s being what follows the name, where it says that in
// numbers.
func slice(s string) (from, most int, ok bool) {
	s, ok = strings.CutPrefix(s[:min(len(s), paramSpan)], ":")
	s, _, closed := strings.Cut(s, "}")
	first, second, two := strings.Cut(s, ":")
	from, err := strconv.Atoi(strings.TrimSpace(first))
	if most = len(s) + shellBytes; two && err == nil {
		most, err = strconv.Atoi(strings.TrimSpace(second))
	}
	return from, most, ok && closed && err == nil && from >= 0 && most >= 0
}
