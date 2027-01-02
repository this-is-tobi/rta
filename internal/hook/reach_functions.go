package hook

// This file reads what a function runs with what it is called with: `run() { "$@"; }; run git
// push --force` is a `git push --force`.
//
// **Where it stands it is read as one that is called with nobody knows what**, which says all
// that it does whatever it is given. So it is only read again, at each call, where it has a use
// for that, and by its name alone: a function that is defined twice runs as either.
//
// **A call may come before the function**, in another that is called after both, as a script has
// its main at the top. So one that may run later is kept for those that are still to come.

import "slices"

const (
	// functionBodies is how many functions of one name are kept.
	functionBodies = 8
	// functionCalls is how many functions are read inside of each other, and functionAgain how many
	// times one is inside of itself.
	functionCalls = 16
	functionAgain = 2
)

// function is what one runs, and whether that has a use for what it is given as a program.
type function struct {
	text string
	runs bool
}

// defining is a function as it is read: what it is called, where what it runs begins in the text
// and how many uses of an argument there were before it (reading), and that once it is known.
type defining struct {
	name                 string
	from, uses, programs int
	function
}

// functionCall is a call of a function: what it is given, which may be one of several, and where
// the command is that does.
type functionCall struct {
	name  string
	given holding
	level int
	at    span
	away  bool
}

// argument is whether s, what follows a $ or a ${, begins with what a script or a function is given.
func argument(s string) bool {
	c := at(s, 0)
	return c == '@' || c == '*' || '1' <= c && c <= '9'
}

// defines says that what is read next is a function called name.
func (l *lexer) defines(name string) {
	l.defining = &defining{name: name, uses: l.r.uses, programs: l.r.programs}
}

// defined keeps the function d, which ends at to, and reads it for the calls before it.
func (l *lexer) defined(d *defining, to int) {
	if l.r.uses == d.uses || l.r.once || d.from > to {
		return
	}
	if l.poured {
		return // the shell before this one filled in what it is given
	}
	f := function{text: l.t.s[d.from:to], runs: l.r.programs > d.programs}
	d.function = f
	all := l.r.functions[d.name]
	switch {
	case d.name == "" || slices.Contains(all, f):
		return
	case len(all) == functionBodies:
		l.r.partial = true
		return
	}
	if l.r.functions == nil {
		l.r.functions = map[string][]function{}
	}
	l.r.functions[d.name] = append(all, f)
	for _, c := range slices.Clone(l.r.calls[d.name]) {
		if !l.call(f, c, nil) {
			return
		}
	}
}

// mayCall keeps that words, those of c from its program at before on, may be a call of a function.
func (l *lexer) mayCall(c shellCommand, words []string, before int, notes []notedWord) {
	if len(words) < 2 || slices.ContainsFunc(c.words[:before], func(w string) bool { return !assignment(w) && !oneOf(w, "time -p noglob nocorrect") }) ||
		len(l.r.functions[words[0]]) == 0 && !l.vars.runsLater() {
		return
	}
	given := listed(words[1:], notes, before+1)
	for i := range l.called {
		// The same command, with another value of its variables.
		if l.called[i].name == words[0] {
			l.called[i].given.add(given)
			return
		}
	}
	l.called = append(l.called, functionCall{words[0], holding{values: []value{given}}, c.level, c.at, c.away})
}

// calls reads the functions that the command that ended calls, input being what it is fed.
func (l *lexer) calls(input *group) {
	called := l.called
	l.called = nil
	for _, c := range called {
		if l.vars.runsLater() {
			if l.r.calls == nil {
				l.r.calls = map[string][]functionCall{}
			}
			l.r.calls[c.name] = append(l.r.calls[c.name], c)
		}
		for _, f := range l.r.functions[c.name] {
			if !l.call(f, c, input) {
				return
			}
		}
	}
}

// call reads what f runs where c calls it, and reports whether there was room for that.
//
// It is the same shell that does, so what f gives a variable is there after it, but for what it
// is given itself.
func (l *lexer) call(f function, c functionCall, input *group) bool {
	name, size := c.name, len(f.text)+wordBytes
	for _, v := range c.given.values {
		size += len(v.text)
	}
	if l.r.calling[name] == functionAgain {
		// It does again what it was read to do, but where what it is given is the program.
		l.r.partial = l.r.partial || f.runs
		return true
	}
	if len(l.r.calling) == functionCalls || l.r.made < shellMade/2 || len(l.r.commands) > shellCommands/2 {
		// What is left is for the rest of the line, which nothing else reads.
		l.r.partial = true
		return false
	}
	if !l.r.make(size) {
		return false
	}
	if l.r.calling == nil {
		l.r.calling = map[string]int{}
	}
	l.r.calling[name]++
	in := l.under(f.text, c.at, l.away || c.away)
	in.level, in.base, in.vars, in.function = c.level, input, l.vars, true
	l.scriptWith(in, c.given)
	if l.r.calling[name]--; l.r.calling[name] == 0 {
		delete(l.r.calling, name)
	}
	return !l.r.stopped
}

// readBefore is whether c, which a function runs where it is called, was read at another call, and
// does the same here as there: nothing went to another directory in between. A script calls what
// prints its errors once a line, and what those do is said once. One whose output says something
// of the word it is in is read each time.
func (r *reading) readBefore(c shellCommand) bool {
	if len(r.calling) == 0 || len(c.code)+len(c.fed)+len(c.goes) > 0 || c.set || takesIn(c) || looksFor(c.words) != "" || printsSetUp([]shellCommand{c}) {
		return false
	}
	words := listOf(slices.Concat(c.words, []string{""}, c.reads, []string{""}, c.writes))
	at := readAt{words: words, level: c.level, place: r.place, away: c.away}
	if _, ok := r.read[at]; ok {
		return true
	}
	if r.read == nil {
		r.read = map[readAt]struct{}{}
	}
	r.read[at] = struct{}{}
	return false
}

// readAt is a command that was read, and in which of the directories that the line goes to, by
// its number.
type readAt struct {
	words        string
	level, place int
	away         bool
}

// scriptWith reads the text of in, which the shell being read runs itself, with given for its
// arguments.
func (l *lexer) scriptWith(in *lexer, given holding) {
	open, loose := len(l.vars.parts), l.vars.loose
	l.vars.begin(scriptPart{call: true})
	l.vars.give("@", given, true)
	l.script(in)
	for len(l.vars.parts) > open || l.vars.loose > loose {
		l.vars.end(mayHaveRun) // and what it left open
	}
}
