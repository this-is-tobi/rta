package hook

// This file gives a variable the value that the line gave it: `F=.env; cat $F` reads the
// file that `cat .env` does, and `C='git push'; $C` pushes.
//
// **Any value it may have is one it has.** A line that sets a variable in one branch of an
// if, in a loop, or behind an &&, may use the one or the other, and which cannot be told
// from here. So a command is read once for each of them, up to a few, and does what any of
// those would. What was set in a shell of its own is gone with it, and so is what a
// function keeps for itself.
//
// **In the order it is written, and by its name as well where that is not the order it runs
// in.** What a loop, a function or a trap reads may be what the line gives the variable
// further on (givenAt), and what a file that is sourced gives it is not in the line. There
// it is read as one that nobody said the value of too, which is what a command with one is
// `partial` for.
//
// **A name that says credential stays.** `$API_TOKEN` is one whatever the line put there,
// and its value may look like nothing.

import (
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/credname"
)

const (
	// variableValues is how many values of one variable are read, the last that it was
	// given.
	variableValues = 32
	// variableWays is how many times a command is read for the values of the variables in
	// it, each of one with each of the others.
	variableWays = 256
	// variableChoices is how many variables of one command have the same value wherever
	// they stand in it, and variableText how much of the text of a ${X:-…} is read, and
	// variableDefaults how deep in each other those are.
	variableChoices  = 8
	variableText     = 1 << 10
	variableDefaults = 4
	// commandBytes is what a command inside of one that is read again takes beside its
	// letters.
	commandBytes = 128
	// variableParts is how many parts of a script are open in each other before what one
	// sets is taken for something that may have been set, there as everywhere else.
	variableParts = 16
)

// value is one that a variable may have, and whether the shell filled something into it when
// it was given, or something that came from outside (expansion). What it was filled with that
// is a credential's is in its text, by its name.
//
// list is one that is several words, an array's (reach_lists.go).
type value struct {
	text                  string
	filled, fetched, list bool
}

// holding is what the line says of a variable: the values that it may have, the last given at
// the end, and more where there are others.
type holding struct {
	values []value
	more   bool
	// listed is a variable that a loop has go over words that are all in the line: the
	// name of a credential says nothing of those.
	listed bool
	// in is the part of the script that gave it these, by its number (variables.parts), sure
	// that nothing else may have, and local that it is a function's own.
	in          int
	sure, local bool
	// unknown is variables.unknown when it was given them.
	unknown int
}

// variables are those that a shell of the line gave a value, and around those of the shell
// that started it, which it has too.
type variables struct {
	around *variables
	// of reads the script that the shell with these runs, or the innermost that an eval has it
	// run besides, and later is that it does when what is around it has gone on: a trap's.
	of    *lexer
	later bool
	set   map[string]holding
	// called are what the functions of the script give variables, which one that is called
	// may do anywhere below it.
	called map[string]holding
	// unknown is how many times something gave variables a value that the line does not say,
	// nor which ones, and always that anything may from here on.
	unknown int
	always  bool
	// parts are the parts of the script open now that may not run, or whose variables are
	// their own, the innermost last, loose how many more are open than are followed, and
	// numbered how many there were.
	parts           []scriptPart
	loose, numbered int
	// was is what the variables that those parts set held before, and since what each held
	// that the list being read set, in the part that it is in.
	was, since []formerly
	// gave is what variables were given, but for those that a function keeps for itself.
	gave []formerly
}

// scriptPart is a branch, the body of a loop, which runs again, or of a function, a
// subshell, or, where list says so, what stands behind an && or an ||: either once one of
// them was an ||. unknown is variables.unknown where it begins. call is a body that is read for
// a call of it, where that stands (reach_functions.go).
type scriptPart struct {
	number       int
	was, gave    int
	unknown      int
	again, body  bool
	list, either bool
	call         bool
}

type formerly struct {
	holding
	name string
	// kept is a variable that a function keeps for itself, and depth how many parts are open
	// where it is given.
	kept  bool
	depth int
}

// unsaid is a variable called name that nobody said the value of.
func unsaid(name string) holding {
	return holding{values: []value{{text: "$" + name, filled: true}}}
}

// find is what the variable called name holds.
func (v *variables) find(name string) (holding, bool) {
	for later, unknown := false, false; v != nil; v = v.around {
		if held, ok := v.set[name]; ok {
			changes := v.changes(name, held, later)
			if changes && name == "@" {
				held = held.shifted(0, true) // each time that a loop comes back
			}
			if unknown || v.always || held.unknown < v.unknown || changes {
				both := eitherOf(unsaid(name), held)
				both.in, both.unknown = held.in, held.unknown
				return both, true
			}
			return held, true
		}
		later, unknown = later || v.later, unknown || v.always || v.unknown > 0
	}
	return holding{}, false
}

// changes is whether the variable called name, which held is what the line gave it so far,
// may have what it is given further on where it is read now: in a loop, which comes back to
// it, but for one that the loop gives a value itself each time before that, and in a
// function or, where later says so, a script that runs when it is called.
//
// A function's own is given one by those that it calls, and not by what is their own.
func (v *variables) changes(name string, held holding, later bool) bool {
	called, again := later || v.loose > 0 || v.of != nil && v.of.body, -1
	for i, p := range v.parts {
		called = called || p.body
		if p.again {
			again = i
		}
	}
	comesBack := v.loose > 0 || again >= 0 && !(held.sure && slices.ContainsFunc(v.parts[again:], func(p scriptPart) bool { return p.number == held.in }))
	if !called && !comesBack {
		return false
	}
	theirs := called && !comesBack && !later && held.local
	for of := v.of; of != nil; of = of.outer {
		if of.t.valuesGiven().after(name, of.pos, theirs) {
			return true
		}
	}
	return false
}

// loops is whether what is read now is in a loop.
func (v *variables) loops() bool {
	return v.loose > 0 || slices.ContainsFunc(v.parts, func(p scriptPart) bool { return p.again })
}

// runsLater is whether what is read now runs when it is called, or again, and what the line
// does further on may come before it.
func (v *variables) runsLater() bool {
	for ; v != nil; v = v.around {
		if v.later || v.always || v.loose > 0 || slices.ContainsFunc(v.parts, func(p scriptPart) bool { return p.again || p.body || p.call }) {
			return true
		}
	}
	return false
}

// byCall is what the functions there are give the variable called name.
func (v *variables) byCall(name string) (holding, bool) {
	for ; v != nil; v = v.around {
		if held, ok := v.called[name]; ok {
			return held, true
		}
	}
	return holding{}, false
}

func (v *variables) holds(name string) holding {
	if held, ok := v.find(name); ok {
		return held
	}
	return unsaid(name)
}

// part is the number of the innermost part open, 0 for none.
func (v *variables) part() int {
	if n := len(v.parts); n > 0 {
		return v.parts[n-1].number
	}
	return 0
}

// give has the variable called name hold now, and what nobody said where there was no room to
// put any of its values together.
func (v *variables) give(name string, now holding, local bool) {
	if len(now.values) == 0 {
		now.values = unsaid(name).values
	}
	held, own := v.set[name]
	if !own {
		held = v.holds(name)
		held.in, held.unknown = 0, v.unknown // the part of another shell's script
	}
	sure := v.loose == 0
	if !sure {
		now = eitherOf(held, now)
	}
	if called, ok := v.byCall(name); ok {
		now = eitherOf(called, now)
	}
	part := v.part()
	if part != 0 && held.in != part {
		v.was = append(v.was, formerly{holding: held, name: name, kept: local})
	}
	v.since = append(v.since, formerly{holding: held, name: name, depth: len(v.parts)})
	if v.set == nil {
		v.set = map[string]holding{}
	}
	now.in, now.sure, now.local, now.unknown = part, sure, local || held.local, v.unknown
	v.set[name] = now
	if !now.local {
		v.gave = append(v.gave, formerly{holding: now, name: name})
	}
}

// ends forgets what the variables held before the list that ends here, which ran apart where
// it is a job: with what they hold since then, nobody knows of here.
func (v *variables) ends(job bool) {
	n := len(v.since)
	for ; n > 0 && v.since[n-1].depth >= len(v.parts); n-- {
		if was := v.since[n-1]; job {
			now := eitherOf(was.holding, v.set[was.name])
			now.in = v.part()
			v.set[was.name] = now
		}
	}
	v.since = v.since[:n]
}

// eitherOf is a variable that holds what a does, or b.
func eitherOf(a, b holding) holding {
	both := holding{values: slices.Clone(a.values), more: a.more || b.more, listed: a.listed && b.listed, unknown: min(a.unknown, b.unknown)}
	for _, v := range b.values {
		both.values = append(slices.DeleteFunc(both.values, func(w value) bool { return v == w }), v)
	}
	if n := len(both.values) - variableValues; n > 0 {
		both.values, both.more = both.values[n:], true
	}
	return both
}

// begin opens a part of the script.
func (v *variables) begin(p scriptPart) {
	if len(v.parts) >= variableParts {
		v.loose++
		v.always = v.always || p.body
		return
	}
	v.open(p)
}

func (v *variables) open(p scriptPart) {
	v.numbered++
	p.number, p.was, p.gave, p.unknown = v.numbered, len(v.was), len(v.gave), v.unknown
	v.parts = append(v.parts, p)
}

// How a part of a script ends, for the variables that it set.
type partEnd uint8

const (
	// mayHaveRun leaves them with what it gave them, but for those that a function keeps
	// for itself, or with what they held before.
	mayHaveRun partEnd = iota
	// ranApart leaves them as they were.
	ranApart
)

// end closes the innermost part open, with the list that is open in it.
func (v *variables) end(how partEnd) {
	if v.loose > 0 {
		v.loose--
		return
	}
	v.endList()
	if len(v.parts) > 0 {
		v.close(how)
	}
}

// endList closes the innermost part where that is a list.
func (v *variables) endList() {
	if n := len(v.parts); v.loose == 0 && n > 0 && v.parts[n-1].list {
		v.close(mayHaveRun)
	}
}

// close closes the innermost part. What a variable held before that is kept for the part
// around it, unless that one set the variable too and kept it itself.
func (v *variables) close(how partEnd) {
	last := len(v.parts) - 1
	p := v.parts[last]
	v.parts = v.parts[:last]
	part, kept := v.part(), v.was[:p.was]
	switch {
	case how == ranApart:
		v.unknown, v.gave = p.unknown, v.gave[:p.gave]
	case p.body:
		// It may be called anywhere below, and give them these there, or nobody knows what.
		v.always = v.always || v.unknown > p.unknown
		if v.called == nil {
			v.called = map[string]holding{}
		}
		for _, given := range v.gave[p.gave:] {
			v.called[given.name] = eitherOf(v.called[given.name], given.holding)
		}
	}
	for _, was := range v.was[p.was:] {
		if how == ranApart || (p.body || p.call) && was.kept {
			v.set[was.name] = was.holding
			continue
		}
		now := v.set[was.name]
		if !p.call {
			now = eitherOf(was.holding, now)
		}
		now.in = part
		v.set[was.name] = now
		if part != 0 && was.in != part {
			kept = append(kept, was)
		}
	}
	v.was = kept
}

// follows opens the list that what stands behind an && or an || is in, or goes on in it.
// Behind an || comes what ran instead of what stands before it, so neither is what the
// variables hold from there on.
func (v *variables) follows(either bool) {
	if v.loose > 0 {
		return
	}
	if n := len(v.parts); n > 0 && v.parts[n-1].list {
		if !either && !v.parts[n-1].either {
			return
		}
		either = true
		v.close(mayHaveRun)
	}
	v.open(scriptPart{list: true, either: either})
}

// another ends one of the branches of the compound command being read, where the next one
// begins.
func (v *variables) another() {
	v.end(mayHaveRun)
	v.begin(scriptPart{})
}

// variable is what the shell puts in place of the variable that the $ at i names, and
// where what names it ends: false for one that the line does not say the value of, or for
// a place where the shell leaves it as it stands.
func (l *lexer) variable(s string, i int, quoted bool) (text string, next int, ok bool) {
	if s[i] != '$' || l.r.flat || l.target == 'h' {
		return "", 0, false
	}
	from := i + 1
	braced := at(s, from) == '{'
	if braced {
		from++
	}
	from += len(s[from:]) - len(strings.TrimLeft(s[from:], "=~^")) // how zsh is to fill it in
	name := variableName(s[from:])
	if next = from + len(name); name == "" {
		if which := at(s, from); which != '@' && which != '*' || !l.lists("@") {
			return "", 0, false
		}
		text, next = l.allOf(s, "@", from+1, s[from] == '@', braced, quoted)
		return text, next, true
	}
	if !braced && isNumber(name) {
		name, next = name[:1], from+1 // $10 is $1 and a 0
	}
	if rest := strings.TrimPrefix(s[next:], ":"); name == "1" && strings.HasPrefix(rest, `+"$@"`) && l.lists("@") {
		text, next = l.allOf(s, "@", next, true, braced, quoted) // ${1+"$@"}, as it was written once
		return text, next, true
	}
	if at(s, next) == '[' && l.lists(name) {
		text, next = l.ofArray(s, name, next, braced, quoted)
		return text, next, true
	}
	return l.valueOf(s, name, next, braced, quoted)
}

// valueOf is variable for the one called name, which ends at next, or for an element of it, which is
// called name[0].
func (l *lexer) valueOf(s, name string, next int, braced, quoted bool) (text string, end int, ok bool) {
	if !braced {
		text, ok = l.given(name)
		return text, next, ok
	}
	other, how := l.otherwise(s[next:], quoted, 0)
	if how == 0 && strings.IndexByte("}%#/^,:?@", at(s, next)) < 0 {
		return "", 0, false // the element of what is no array here
	}
	text, ok = l.given(name)
	if how != 0 && text == "$"+variableOf(name) {
		text, ok = "", false // what may as well hold nothing
	}
	switch {
	case ok && how == 0:
		if text, ok = l.cut(text, s[next:], quoted, 0); !ok && l.way("", 2) == 0 {
			return "", 0, false
		} else if !ok {
			text, _ = l.given(name)
		}
	case ok && (text == "" && s[next] == ':') == (how == '+'):
	case how == 0 || !ok && (other == "" || other == "$()" || l.way("", 2) == 0):
		// What it holds is not said, and may be what stands for nothing.
		if how == '=' {
			l.defaults = append(l.defaults, formerly{name: name, holding: holding{values: []value{{text: other, filled: strings.Contains(other, "$")}}}})
		}
		return "", 0, false
	default:
		text = other
	}
	// What it says of the value besides may run something, and is not read into it.
	return text, l.param(next, '}', quoted), true
}

// otherwise is the text that a ${…} has in place of a variable, s being what follows its
// name, and when: - or = where the variable holds nothing, + where it holds something, and
// 0 for a ${…} that says no such text. One that a program writes is what is left of that.
//
// quoted is one in double quotes, where another quote is a letter.
func (l *lexer) otherwise(s string, quoted bool, depth int) (text string, how byte) {
	rest := strings.TrimPrefix(s, ":")
	if rest == "" || strings.IndexByte("-=+", rest[0]) < 0 {
		return "", 0
	}
	if text, _, ok := l.inPlace(rest[1:], quoted, depth); ok {
		return text, rest[0]
	}
	l.filled = true
	return "$()", rest[0]
}

// cut is what a ${…} makes of text, which its variable holds, s being what follows its name:
// all of it, or all but what a pattern takes from its front or its end. False for another
// thing that a shell makes of one, for a pattern that is not read here, and where the text has
// something in it that nobody said the value of.
func (l *lexer) cut(text, s string, quoted bool, depth int) (string, bool) {
	how := at(s, 0)
	switch {
	case how == '}' || how == '?' || strings.HasPrefix(s, ":?"):
		return text, true
	case how != '%' && how != '#' || depth > variableDefaults || strings.Contains(text, "$"):
		return "", false
	}
	most := at(s, 1) == how
	if s = s[1:]; most {
		s = s[1:]
	}
	pattern, end, ok := l.inPlace(s, quoted, depth)
	if !ok || strings.ContainsAny(s[:end], "\\\"'[(") || strings.Contains(pattern, "$") || len(text) > variableText || !l.r.make(len(text)*len(pattern)) {
		return "", false
	}
	return without(text, pattern, how == '%', most), true
}

// without is text but for what pattern stands for at its front, or at its end: the least that
// it may, or the most.
func without(text, pattern string, end, most bool) string {
	// How many letters what was read of the pattern may stand for.
	n := len(text)
	may := make([]bool, n+1)
	may[0] = true
	for i := range len(pattern) {
		p := pattern[i]
		if end {
			p = pattern[len(pattern)-1-i]
		}
		for j := 1; p == '*' && j <= n; j++ {
			may[j] = may[j] || may[j-1]
		}
		if p == '*' {
			continue
		}
		for j := n; j > 0; j-- {
			c := text[j-1]
			if end {
				c = text[n-j]
			}
			may[j] = may[j-1] && (p == '?' || p == c)
		}
		may[0] = false
	}
	taken := 0
	for j, ok := range may {
		if ok && (taken == 0 || most) {
			taken = j
		}
		if ok && !most {
			break
		}
	}
	if end {
		return text[:n-taken]
	}
	return text[taken:]
}

// inPlace is the text that s begins with, to the } that ends it, with the values of the
// variables in it, and where that is. False where the line does not say all of it, or where
// it is longer than anybody writes. Each byte is paid for: one in others is read for each.
func (l *lexer) inPlace(s string, quoted bool, depth int) (text string, end int, ok bool) {
	var b strings.Builder
	s = s[:min(len(s), variableText)]
	var quote byte
	for i := 0; i < len(s) && l.r.make(1); i++ {
		c, next := s[i], at(s, i+1)
		switch {
		case quote == '\'' && c != quote:
			b.WriteByte(c)
		case c == '}' && quote == 0:
			return b.String(), i, true
		case c == '"' || c == '\'' && quote == 0 && !quoted:
			if quote == 0 {
				quote = c
			} else {
				quote = 0
			}
		case c == '\'':
			if quote == c {
				quote = 0
				continue
			}
			b.WriteByte(c)
		case c == '\\' && next != 0:
			i++
			b.WriteByte(next)
		case c == '`' || c == '$' && next == '(':
			return "", 0, false
		case c != '$':
			b.WriteByte(c)
		default:
			from := i + 1
			if next == '{' {
				from++
			}
			name := variableName(s[from:])
			at := from + len(name)
			held, known := "", false
			if name != "" {
				held, known = l.given(name)
			}
			if next == '{' {
				other, how := "", byte(0)
				if depth < variableDefaults {
					other, how = l.otherwise(s[at:], quoted || quote != 0, depth+1)
				}
				switch {
				case how == 0 && known:
					held, known = l.cut(held, s[at:]+"}", quoted || quote != 0, depth+1)
				case how != 0 && known:
					if (held == "" && s[at] == ':') == (how != '+') {
						held = other
					}
				case how != 0 && how != '+':
					// It may hold something, and what that is nobody said.
					if known = l.way("", 2) > 0; known {
						held = other
					}
				}
				_, end, ok := l.inPlace(s[at:], quoted || quote != 0, variableDefaults)
				if !ok {
					return "", 0, false
				}
				at += end + 1
			}
			if !known {
				l.filled, held = true, s[i:at]
			}
			b.WriteString(held)
			i = at - 1
		}
	}
	return "", 0, false
}

// shell is the variables of the shell that fills in what is being read: in a here-document
// that is the one before the shell that has it for its script.
func (l *lexer) shell() *variables {
	if l.poured && l.vars.around != nil {
		return l.vars.around
	}
	return l.vars
}

// given is the value of the variable called name that the command is read with.
func (l *lexer) given(name string) (string, bool) {
	held, ok := l.look(name)
	variable := variableOf(name)
	if !ok || len(held.values) == 1 && held.values[0].text == "$"+variable || credname.Env(variable) && !held.listed {
		return "", false
	}
	v := l.takes(name, held)
	if !l.r.make(len(v.text)) {
		return "", false
	}
	if words := v.words(); v.list {
		// An array by its name alone.
		if v.text = strings.Join(words, " "); len(words) > 1 && l.way("", 2) > 0 {
			v.text = words[0]
		}
	}
	if l.poured && strings.ContainsAny(strings.ReplaceAll(v.text, "$()", ""), ";&|<>()`\"'\\#\n") {
		// More of a script than its words, which is read where a word is.
		l.r.partial = true
	}
	if v.text == "$()" {
		return "$" + variable, true // what a substitution left has no other name
	}
	return v.text, true
}

// takes is the one of the values that the variable called name holds that the command is read
// with.
func (l *lexer) takes(name string, held holding) value {
	l.varies = l.varies || !l.named && l.word.Len() == 0 && l.target == 0 && len(held.values) > 1
	l.missed, l.stood = l.missed || held.more, true
	v := held.values[len(held.values)-1-l.way(name, len(held.values))]
	l.filled = l.filled || v.filled
	if v.fetched {
		l.fetches()
	}
	return v
}

// choice is which of its values a variable of a command has, where it may have several.
type choice struct {
	name string
	at   int
}

// way is which of the n values of the variable called name the command is read with this
// time, counted from the last, and "" one that is no other's. All of them are read with
// all of those of another, until there are too many ways to.
func (l *lexer) way(name string, n int) int {
	if n < 2 {
		return 0
	}
	if i := slices.IndexFunc(l.choices, func(c choice) bool { return c.name == name && name != "" }); i >= 0 {
		return min(l.choices[i].at, n-1) // further on in the command it may have fewer
	}
	at := l.pick % n
	if !l.apart {
		at = l.pick / max(l.ways, 1) % n
	}
	l.ways, l.most = min(max(l.ways, 1)*n, 1<<16), max(l.most, n)
	if len(l.choices) < variableChoices {
		l.choices = append(l.choices, choice{name, at})
	}
	return at
}

// spread adds text, which a variable holds, to the word being read, or to as many words as
// a shell splits it in.
func (l *lexer) spread(text string) {
	if strings.ContainsAny(text, " \t\n") && l.splits() {
		left := l.expansion
		for {
			i := strings.IndexAny(text, " \t\n")
			if i < 0 {
				break
			}
			if i > 0 {
				l.add(text[:i])
				l.marked = true
			}
			l.endWord()
			text, l.expansion = text[i+1:], left
		}
	}
	if text != "" {
		l.add(text)
		l.marked = true // no word of the shell's own
	}
}

// splits is whether the shell makes several words of what a variable holds here: not in
// what it compares, where one file is named, nor in the value of another variable.
func (l *lexer) splits() bool {
	if l.test || l.target != 0 || len(l.cases) > 0 && !l.in(caseBody) {
		return false
	}
	return !l.inWord || l.named && !declares(l.cur.words) || !assignment(l.word.String())
}

// declares is whether words begin with what gives a variable a value as an assignment
// does.
func declares(words []string) bool {
	return len(words) > 0 && oneOf(words[0], "export local declare typeset readonly")
}

// reread is a command as it is read once, and what is worth noting of its words.
type reread struct {
	shellCommand
	notes []notedWord
}

// again reads the command between from and to of the text once more, with other values for
// its variables, the pick-th of the ways to.
//
// What runs inside of it was read the first time, and is not kept.
func (l *lexer) again(from, to, pick int, apart bool) (reread, bool) {
	if !l.r.make(to - from) {
		return reread{}, false
	}
	r := &reading{left: l.r.left, ahead: l.r.ahead, made: l.r.made, once: true}
	in := &lexer{r: r, t: &text{s: l.t.s[:to], counted: to}, depth: l.depth, nesting: l.nesting, level: l.level, away: l.away,
		poured: l.poured, pouredAway: l.pouredAway, composed: l.composed, sums: l.sums, vars: &variables{around: l.shell()},
		pick: pick, apart: apart}
	if l.array > 0 {
		in.array, in.parens, in.over = 1, 1, 1
	}
	for i := from; i < to && !r.stopped; {
		if in.pos = i; !in.inWord {
			in.began = i
		}
		i = in.step(in.t.s, i)
	}
	in.pos = to
	in.endWord()
	l.r.ahead, l.r.made, l.r.partial = r.ahead, r.made, l.r.partial || r.partial
	l.r.make(len(r.commands) * commandBytes)
	return reread{in.cur, in.noted}, true
}

// others are the other ways to read the command c, which is between from and to of the
// text and was read with the last value of each of its variables.
func (l *lexer) others(from, to int) (others []reread) {
	if l.ways < 2 || l.r.once || l.r.flat {
		return nil
	}
	n, apart := l.ways, false
	if n > variableWays {
		// Each value of each, and not with all of the others'.
		n, apart, l.missed = l.most, true, true
	}
	for pick := 1; pick < n; pick++ {
		other, ok := l.again(from, to, pick, apart)
		if !ok {
			break
		}
		others = append(others, other)
	}
	return others
}

// another is a command read with other values of its variables, as the commands that it
// runs, whose program is at before, and what reads its standard input.
type another struct {
	runs   []shellCommand
	before int
	reader reader
	notes  []notedWord
}

// instead is what the others of the command c run, whose own standard input r reads, and
// whose here-documents are docs.
func (l *lexer) instead(others []reread, c shellCommand, r reader, docs span) []another {
	out := make([]another, 0, len(others))
	for _, o := range others {
		o.level, o.at = c.level, c.at
		words, _ := programOf(o.words)
		a := another{[]shellCommand{o.shellCommand}, len(o.words) - len(words), l.readerOf(words), o.notes}
		if h, ok := underXargs(o.words[:a.before]); ok {
			a.reader = reader{}
			if handed := l.handed(o.shellCommand, a.before, h, o.notes); len(handed) > 0 {
				a.runs = handed
			}
		}
		if a.reader.input != inputData && a.reader != r && len(o.fed) == 0 && (docs.to > docs.from || !o.input && l.source() != nil) {
			l.r.partial = true // it runs what the one before it only reads
		}
		out = append(out, a)
	}
	return out
}

func (l *lexer) runInstead(instead []another) {
	for _, o := range instead {
		for _, c := range o.runs {
			l.run(c, c.words[o.before:], o.reader, o.notes, 0)
		}
	}
}

// saysAll is whether a command that was not read with all the values of the variables in it
// does what it was read to do: one that gives others theirs, which keep that there are more,
// or that has no use for a word but to write it to nobody that runs it.
func (c shellCommand) saysAll(piped bool) bool {
	return len(c.words) == 0 || !piped && len(c.writes) == 0 && oneOf(c.words[0], "for select case echo printf : [ [[ test") ||
		!slices.ContainsFunc(c.words, func(w string) bool { return !assignment(w) })
}

// pouredInto is s, the body of a here-document that is code, with each of the values of the
// variables in it, as others reads a command.
func (l *lexer) pouredInto(s string) (all []string) {
	for pick, n, apart := 0, 1, false; pick < n; pick++ {
		if pick > 0 && !l.r.make(len(s)) {
			break
		}
		in := &lexer{r: l.r, vars: l.shell(), named: true, apart: apart, pick: pick}
		all = append(all, in.pour(s))
		if pick == 0 {
			if n = max(in.ways, 1); n > variableWays {
				n, apart, l.r.partial = in.most, true, true
			}
		}
		l.r.partial = l.r.partial || in.missed
	}
	return all
}

func (l *lexer) pour(s string) string {
	var b strings.Builder
	from := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '$':
			at, braced := i+1, strings.HasPrefix(s[i+1:], "{")
			if braced {
				at++
			}
			name := variableName(s[at:])
			end := at + len(name)
			if braced && !strings.HasPrefix(s[end:], "}") {
				continue
			}
			if text, ok := l.given(name); ok {
				b.WriteString(s[from:i])
				b.WriteString(text)
				if from = end; braced {
					from++
				}
				i = from - 1
			}
		}
	}
	return b.String() + s[from:]
}

// started is what the variables hold in the shell that c, whose program is at before, is
// or starts with the script that is at script, away being somewhere else.
func (l *lexer) started(c shellCommand, before, script int, notes []notedWord, away bool) *variables {
	if before < len(c.words) && c.words[before] == "eval" {
		return l.vars
	}
	in := &variables{around: l.vars}
	switch name := programName(wordAt(c.words, before)); {
	case isShell(name):
		in.started(c, notes, script+1)
	case !oneOf(name, "trap alias"):
		in = l.newShell()
	}
	if away && !l.away {
		in.around = nil
	}
	given := map[string]holding{}
	for i, w := range c.words[:before] {
		if assignment(w) {
			l.assign(given, w, reread{c, notes}.holds(i))
		}
	}
	for name, v := range given {
		in.give(name, v, false)
	}
	return in
}

// newShell is what the variables hold in a shell that what is read now starts: those that it has,
// but for its arguments.
func (l *lexer) newShell() *variables {
	in := &variables{around: l.vars}
	if l.lists("@") {
		in.give("@", unsaid("@"), false)
	}
	return in
}

// started gives the shell with v, which c starts, the words from the from-th on for what it calls
// its script by, $0, and for its arguments. An xargs adds more that the line does not say.
func (v *variables) started(c shellCommand, notes []notedWord, from int) {
	name, arguments := unsaid("0"), unsaid("@")
	if from < len(c.words) {
		name = holding{values: []value{reread{c, notes}.holds(from)}}
		words, more := c.words[from+1:], false
		if slices.ContainsFunc(c.words[:from], func(w string) bool { return programName(w) == "xargs" }) {
			words, more = append(slices.Clip(words), "$@"), true
		}
		if len(words) > 0 {
			given := listed(words, notes, from+1)
			given.filled = given.filled || more
			arguments = holding{values: []value{given}}
		}
	}
	v.give("0", name, false)
	v.give("@", arguments, false)
}

// sets keeps what a command, read in each of ways, gives variables, piped being that it may
// run in a shell of its own.
func (l *lexer) sets(ways []reread, piped bool) {
	if l.r.flat || l.r.once {
		return
	}
	given, others := map[string]holding{}, false
	for n, w := range ways {
		set, more := l.setBy(w)
		others = others || more
		for name, v := range set {
			if n > 0 {
				v = eitherOf(given[name], v)
			}
			given[name] = v
		}
	}
	for name, v := range given {
		v.more = v.more || l.missed
		if piped {
			v = eitherOf(l.vars.holds(name), v)
		}
		l.vars.give(name, v, len(ways[0].words) > 0 && ways[0].words[0] == "local")
	}
	for _, d := range l.defaults {
		l.vars.give(d.name, eitherOf(l.vars.holds(d.name), d.holding), false)
	}
	if others {
		l.vars.unknown++
	}
}

// setBy is sets for the command c, read once, and others that it gives variables a value
// which the line does not name.
func (l *lexer) setBy(c reread) (given map[string]holding, others bool) {
	if len(c.words) == 0 {
		return nil, false
	}
	if name, _, ok := strings.Cut(c.words[0], "="); ok && strings.Contains(name, "$") {
		others = true // eval "$n=x"
	}
	if len(c.words) > 1 && oneOf(c.words[0], "for select") {
		given = map[string]holding{}
		in := max(2, slices.Index(c.words, "in"))
		over, ok := c.goesOver(in)
		for _, name := range c.words[1:in] {
			if given[name] = over; !ok { // zsh takes as many at a time as it has names
				given[name] = unsaid(name)
			}
		}
		if len(c.words) == 2 {
			// It goes over what the script is given.
			if each, ok := l.look("@[]"); ok {
				each.listed = !slices.ContainsFunc(each.values, func(v value) bool { return strings.Contains(v.text, "$") })
				given[c.words[1]] = each
			}
		}
		if c.words[0] == "select" {
			given["REPLY"] = unsaid("REPLY")
		}
		return given, false
	}
	from, some := 0, c.words
	if declares(c.words) {
		from, some = 1, slices.DeleteFunc(slices.Clone(c.words[1:]), func(w string) bool { return !assignment(w) })
		for _, w := range c.words[1:] {
			name, _, _ := strings.Cut(w, "=")
			others = others || strings.Contains(name, "$")
			if c.words[0] != "export" && c.words[0] != "readonly" && len(w) > 1 && w[0] == '-' && w[1] != '-' && strings.Contains(w, "n") {
				l.vars.always = true // another name of a variable's
			}
		}
	}
	given = map[string]holding{}
	if !slices.ContainsFunc(some, func(w string) bool { return !assignment(w) }) {
		for i, w := range c.words[from:] {
			if assignment(w) {
				l.assign(given, w, c.holds(from+i))
			}
		}
		if from == 0 {
			return given, others
		}
	}
	// What only a program that runs says, or nothing.
	words, _ := programOf(c.words)
	if len(words) == 0 {
		return given, others
	}
	names := words[1:]
	switch words[0] {
	case "set":
		if at := argumentsAt(names); at >= 0 {
			given["@"] = holding{values: []value{listed(names[at:], c.notes, len(c.words)-len(names)+at)}}
		}
		return given, others
	case "shift":
		if held, ok := l.vars.find("@"); ok {
			n, err := strconv.Atoi(wordAt(names, 0))
			if len(names) == 0 {
				n, err = 1, nil
			}
			given["@"] = held.shifted(max(n, 0), err != nil || l.vars.loops())
		}
		return given, others
	case ".", "source":
		return given, true
	case "read":
		names = append(slices.Clip(names), "REPLY")
	case "getopts":
		names = append(slices.Clip(names), "OPTARG", "OPTIND")
	case "mapfile", "readarray", "unset", "local", "vared":
	case "printf":
		names = flagValues(names, "-v", "-v")
	default:
		return given, others
	}
	for _, name := range names {
		if words[0] == "read" {
			// The array of a -raX, and the text to ask with of zsh's X?text.
			if len(name) > 1 && name[0] == '-' {
				name = name[strings.LastIndexAny(name, "aA")+1:]
			}
			name, _, _ = strings.Cut(name, "?")
		}
		switch {
		case strings.HasPrefix(name, "$"):
			others = true
		case name != "" && variableName(name) == name:
			given[name] = unsaid(name)
		}
	}
	return given, others
}

// holds is what the word at i holds.
func (c reread) holds(i int) value {
	v := value{text: c.words[i]}
	for _, n := range c.notes {
		if !n.fed && n.at == i {
			v.filled, v.fetched = n.filled, n.fetched
		}
	}
	return v
}

// goesOver is what the variables of a loop hold, whose first words c are, the in-th of them
// being its in: for name in …
func (c reread) goesOver(in int) (list holding, ok bool) {
	if len(c.words) < in+2 || c.words[in] != "in" {
		return holding{}, false
	}
	list.listed = true
	counts := false
	for i := len(c.words) - 1; i > in; i-- {
		v := c.holds(i)
		if isNumber(v.text) {
			if counts {
				continue // one is as good as another
			}
			counts = true
		}
		if len(list.values) == variableValues {
			list.more = true
			break
		}
		list.values = append(list.values, v)
		list.listed = list.listed && !strings.Contains(v.text, "$")
	}
	list.values = slices.Clip(list.values)
	return list, true
}

// assign adds to given what w, a word that assigns v, gives its variable.
func (l *lexer) assign(given map[string]holding, w string, v value) {
	name, text, _ := strings.Cut(w, "=")
	name, more := strings.CutSuffix(name, "+")
	v.text = text
	if array, index, ok := element(w); ok {
		held, ok := given[array]
		if !ok {
			held, ok = l.vars.find(array)
		}
		if !ok {
			held.values = []value{{list: true}}
		}
		held.more = held.more || more
		given[array] = l.withElement(held, index, v)
		return
	}
	if l.filling.name == name {
		return // the words that it holds come next
	}
	if !more {
		given[name] = holding{values: []value{v}}
		return
	}
	held, ok := given[name]
	if !ok {
		held = l.vars.holds(name)
	}
	longer := holding{more: held.more}
	for _, before := range held.values {
		if !l.r.make(len(before.text) + len(text)) {
			given[name] = unsaid(name)
			return
		}
		longer.values = append(longer.values, value{text: before.text + text, filled: before.filled || v.filled, fetched: before.fetched || v.fetched})
	}
	given[name] = longer
}

func isNumber(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }
