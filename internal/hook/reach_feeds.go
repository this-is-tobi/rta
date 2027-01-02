package hook

// This file follows what a command reads on its standard input: from the command
// before it in a pipe, or from what the group it is in is fed.
//
// **A script is one wherever a shell gets it from.** `bash <<EOF` hands a shell
// what the lines after it hold, and so do `cat <<EOF | bash`, `{ cd x; bash; }
// <<EOF`, `ssh host 'cd x && bash' <<EOF` and `echo '…' | bash`, which are written
// as often. What a pipe carries is known where the line holds it: what echo and
// printf say, and what cat and tee pass on. Anything else is what a program makes
// of something, and the line does not hold it.

import (
	"slices"
	"strings"
)

// feed is what a command writes to the pipe after it, as far as the line says:
// a text, or the here-documents of its own line that it passes on. taken is set
// once a command has read it, after which there is nothing left for another.
type feed struct {
	text  string
	known bool
	// What a shell filled into the text.
	expansion
	// found are the words of the find, or the fd, that names what it finds here, or of each
	// that it may be, and picked says that a program between let through some of the lines
	// alone.
	found  [][]string
	picked bool
	// docs are which of the here-documents of the lexer by they are, on its line-th
	// line.
	docs  span
	by    *lexer
	line  int
	at    span
	taken bool
}

// group is a compound command the lexer is in: a { }, a ( ), a loop, an if. feed
// is what is piped to it, reader the first command in it that reads what the
// group itself is fed, which its end says, and settled that there is one.
type group struct {
	feed    *feed
	reader  reader
	settled bool
	// by is the word that opened it, or the ( and body a { } that a loop has in place of a do
	// and a done, and which ends that as well.
	by   string
	body bool
	// defines is the function that runs it, where one does.
	defines *defining
	// inside is how many groups there are up to the innermost ( ), itself among them, and 0 in
	// none: a line of { } has no end of them to look through for each ).
	inside int
}

// opens and ends a group are the words that do, in the place of a program.
const (
	groupOpens = "{ if while until for select repeat case"
	groupEnds  = "} fi done esac"
)

// groupsInside is how many groups that zsh has no word at the end of are looked through for the
// one around them that a word does end.
const groupsInside = 16

// open begins a group, to which what comes down the pipe before it goes.
//
// by is the word that opens it, or the (.
func (l *lexer) open(by string) {
	in := l.around()
	g := group{feed: l.source(), by: by, body: by == "{" && in != nil && oneOf(in.by, "for select repeat")}
	if by == "(" {
		g.inside = len(l.groups) + 1
	} else if in != nil {
		g.inside = in.inside
	}
	l.feed, l.ended = nil, nil
	l.vars.begin(scriptPart{again: oneOf(by, "while until for select repeat"), body: l.body})
	if l.body {
		if g.defines, l.defining.from = l.defining, l.began; by == "(" {
			l.defining.from = l.pos
		}
		if l.lists("@") {
			l.vars.give("@", unsaid("@"), true) // what is around it is given
		}
	}
	l.groups = append(l.groups, g)
	l.body = false
}

// end ends the innermost group, with what it leaves of the variables it set. The
// redirections after it are the group's.
func (l *lexer) end(how partEnd) {
	if l.ended != nil {
		// The last command in it was a group, whose own ended with this word.
		l.endCommand()
	}
	if n := len(l.groups); n > 0 {
		g := l.groups[n-1]
		l.groups, l.ended = l.groups[:n-1], &g
		if l.vars.end(how); g.defines != nil {
			to := l.pos
			if how == ranApart {
				to++ // its )
			}
			l.defined(g.defines, to)
		}
		if g.body {
			l.end(how)
		}
	}
}

// within is which of the groups the innermost that by opened is, of those in the same ( ), and
// less than 0 for none.
func (l *lexer) within(by string) int {
	for n := len(l.groups) - 1; n >= 0 && l.groups[n].by != "("; n-- {
		if l.groups[n].by == by {
			return n
		}
		if len(l.groups)-n == groupsInside {
			l.r.partial = true
			break
		}
	}
	return -1
}

// ends ends the group that w does, and what is open in it. A } that ends none, after one that
// only zsh takes for an end, says that another shell reads the line, and that what a function
// runs goes on over the first.
func (l *lexer) ends(w string) {
	by := map[string]string{"}": "{", "fi": "if", "done": "do", "esac": "case"}[w]
	for n := l.within(by); n >= 0 && len(l.groups) > n+1; {
		l.end(mayHaveRun)
	}
	l.r.partial = l.r.partial || l.early && w == "}" && l.within(by) < 0
	l.end(mayHaveRun)
}

// endParen ends the innermost ( ), and what is open in it: zsh has an if and a while with no
// word at their end.
func (l *lexer) endParen() {
	in := l.around()
	if in == nil || in.inside == 0 {
		return
	}
	for n := in.inside; len(l.groups) > n; {
		l.end(mayHaveRun)
	}
	l.end(ranApart)
}

// around is what the command being read is in: the innermost group, or else the
// command whose script the text is, and nil where that is the line.
func (l *lexer) around() *group {
	if n := len(l.groups); n > 0 {
		return &l.groups[n-1]
	}
	return l.base
}

// source is what is piped to the command being read, or fed to what it is in.
func (l *lexer) source() *feed {
	if g := l.around(); l.feed == nil && g != nil {
		return g.feed
	}
	return l.feed
}

// settle has r be the one that reads what the command being read is in is fed,
// where nothing before it did.
func (l *lexer) settle(r reader) {
	r.away = r.away || l.away
	if g := l.around(); g != nil && !g.settled {
		g.reader, g.settled = r, true
	}
}

// fedTo is what the scripts of the command c find on its standard input, docs being
// its here-documents.
func (l *lexer) fedTo(c shellCommand, notes []notedWord, docs span) *group {
	switch {
	case docs.to > docs.from:
		return &group{feed: &feed{docs: docs, by: l, line: l.line, at: c.at}}
	case len(c.fed) > 0:
		last := len(c.fed) - 1
		f := &feed{text: c.fed[last], known: true, at: c.at}
		for _, n := range notes {
			if n.fed && n.at == last {
				f.expansion = n.expansion
			}
		}
		return &group{feed: f}
	case c.input:
		// A file with a name, which is a script that has one.
		return &group{feed: &feed{taken: true}}
	}
	return &group{feed: l.source()}
}

// reads gives the command c, whose input the line does not redirect, what is
// piped to it when it runs that or reads it all, and otherwise has it be the one
// that reads what the end of its group may say the group is fed.
func (l *lexer) reads(c *shellCommand, notes []notedWord, r reader, all bool) []notedWord {
	if r.input == inputData && !all {
		return notes
	}
	f := l.source()
	if f == nil {
		l.settle(r)
		return notes
	}
	if f.taken {
		return notes
	}
	f.taken = true
	if r.input == inputData {
		return notes
	}
	switch {
	case f.known && !l.r.make(len(f.text)):
	case f.known:
		notes = append(notes, notedWord{at: len(c.fed), fed: true, broken: strings.Contains(f.text, "\n"), expansion: f.expansion})
		c.fed = append(c.fed, f.text)
		c.at = cover(f.at, c.at)
	case f.docs.to > f.docs.from && f.line == f.by.line:
		r.away = r.away || l.away
		for i := f.docs.from; i < f.docs.to; i++ {
			d := &f.by.docs[i]
			d.reader, d.level, d.at = r, c.level, cover(f.at, c.at)
		}
	default:
		// What it runs is what a program before it made.
		l.r.partial = true
	}
	return notes
}

// cover is the piece of a text from the start of a to the end of b.
func cover(a, b span) span { return span{min(a.from, b.from), max(a.to, b.to)} }

// writes is what the command c, whose words from its program on are words and
// whose here-documents are docs, writes to the pipe after it.
func (l *lexer) writes(c shellCommand, words []string, notes []notedWord, docs span) *feed {
	f := &feed{at: c.at, by: l, line: l.line}
	if len(words) == 0 {
		return f
	}
	for _, n := range notes {
		if f.live == "" {
			f.live = n.live
		}
		f.filled, f.fetched = f.filled || n.filled, f.fetched || n.fetched
	}
	switch name := programName(words[0]); {
	case name == "echo":
		args := words[1:]
		for len(args) > 0 && len(args[0]) > 1 && args[0][0] == '-' && strings.Trim(args[0][1:], "neE") == "" {
			args = args[1:]
		}
		f.text, f.known = spelled(strings.Join(args, " ")), true
	case name == "printf":
		f.text, f.known = printed(pastDashes(words[1:]), min(shellBytes, l.r.made))
	case name == "find" || name == "fd" || name == "fdfind":
		if !slices.ContainsFunc(words, writesElse) {
			f.found = [][]string{words}
		}
	case picks(words) && !c.input && len(c.fed) == 0 && docs.to == docs.from && l.source() != nil:
		before := l.source()
		f.found, f.text, f.picked = before.found, before.text, true
		f.at = cover(before.at, c.at)
	case !passesOn(words):
	case docs.to > docs.from:
		f.docs = docs
	case len(c.fed) > 0:
		f.text, f.known = c.fed[len(c.fed)-1], true
	case !c.input && l.source() != nil:
		before := *l.source()
		before.taken, before.at = false, cover(before.at, c.at)
		return &before
	}
	return f
}

// orElse has f be what one command writes, or another, which writes g.
func (f *feed) orElse(l *lexer, g *feed) {
	if f.live == "" {
		f.live = g.live
	}
	f.filled, f.fetched, f.found = f.filled || g.filled, f.fetched || g.fetched, append(slices.Clip(f.found), g.found...)
	if f.known = f.known && g.known && l.r.make(len(g.text)); f.known {
		f.text += "\n" + g.text
	}
}

// passesOn is a command that writes what it reads, and reads all there is: a cat
// of its input alone, a tee.
func passesOn(words []string) bool {
	if len(words) == 0 {
		return false
	}
	switch programName(words[0]) {
	case "cat":
		return !slices.ContainsFunc(positionals(words[1:]), func(w string) bool { return w != "-" && !standardInput(w) })
	case "tee":
		return true
	}
	return false
}

// writesElse is a word that has a find or an fd write something else than the
// names of what it finds.
func writesElse(w string) bool {
	return findExecutes(w) || oneOf(w, "-printf -fprint -fprintf -fls -ls -delete -x --exec -X --exec-batch -l --list-details")
}

// picks is a command that writes some of the lines it reads, or all of them in
// another order: one that is given no file to read them in.
func picks(words []string) bool {
	args, most := words[1:], 0
	switch programName(words[0]) {
	case "head", "tail":
		args = positionals(args, "-n", "-c", "--lines", "--bytes")
	case "sort":
		args = positionals(args, "-k", "-t", "-S", "-T", "--key", "--field-separator")
	case "uniq", "tac", "shuf":
		args = positionals(args, "-f", "-s", "-w", "-n")
	case "grep", "egrep", "fgrep":
		// Its first is what it looks for, unless a flag says that.
		if len(flagValues(args, "-e", "--regexp")) == 0 {
			most = 1
		}
		args = positionals(args, "-e", "--regexp", "-m", "--max-count", "-A", "-B", "-C")
	default:
		return false
	}
	return len(args) <= most
}

// handing is how an xargs gives the words that it reads to the command it runs: mark
// is what stands in that for one of them, "" where they go after the rest, ends the
// letter that each ends with, "" where any space does, and single a command run for
// each of them.
type handing struct {
	mark, ends string
	single     bool
}

// underXargs is whether an xargs is among before, the words of a command up to its
// program, and how it hands that what it reads. It reads what the command is fed,
// and gives it to the program as words: what comes down a pipe to `xargs bash` is
// the name of a script and not one.
func underXargs(before []string) (h handing, ok bool) {
	i := slices.IndexFunc(before, func(w string) bool { return programName(w) == "xargs" })
	if i < 0 {
		return h, false
	}
	valued := valuedBy("xargs")
	flags := before[i+1:]
	flags = flags[:len(flags)-len(skipFlags(flags, valued...))]
	// The letters whose value is what is left of the word, or none.
	glued := append([]string{"-i", "-e", "-l"}, valued...)
	for i := 0; i < len(flags); i++ {
		name, value, _ := strings.Cut(flags[i], "=")
		if !strings.HasPrefix(name, "--") {
			letters := flags[i]
			if at := valuedLetter(letters, glued); at > 0 {
				name, value, letters = "-"+letters[at:at+1], letters[at+1:], letters[:at]
			}
			if strings.Contains(letters, "0") {
				h.ends = "\x00"
			}
		}
		if takesNext(flags[i], valued) {
			i++
			value = wordAt(flags, i)
		}
		switch name {
		case "-I", "-J":
			h.mark = value
		case "-i", "--replace":
			if h.mark = value; value == "" {
				h.mark = "{}"
			}
		case "--null":
			h.ends = "\x00"
		case "-d", "--delimiter":
			h.ends = firstOf(spelled(value))
		case "-n", "--max-args":
			h.single = value == "1"
		}
	}
	return h, true
}

func firstOf(s string) string { return s[:min(1, len(s))] }

// handed are the commands that an xargs makes of c, whose program is at from,
// where the line says what the xargs reads: c with those words after its own, or
// once for each where a mark stands for one. None where it does not say, which leaves
// a script unread that is one of those words.
func (l *lexer) handed(c shellCommand, from int, h handing, notes []notedWord) (runs []shellCommand) {
	f := l.source()
	switch {
	case len(c.fed) > 0:
		f = &feed{text: c.fed[len(c.fed)-1], at: c.at, expansion: expansion{filled: filledIn(notes, true, 0, len(c.fed)), fetched: fetchedIn(notes, true, 0, len(c.fed))}}
	case f == nil || f.taken || c.input:
		f = &feed{}
	}
	names, all := f.names(h)
	mark := h.mark
	if scriptHanded(c.words[from:], mark) {
		l.r.partial = l.r.partial || len(names) == 0 || f.fetched || f.filled && slices.ContainsFunc(names, wholly)
		if h.single && mark == "" {
			// Each of the words is a script, and not only the first.
			mark = "{}"
			c.words = append(slices.Clone(c.words), mark)
		}
	}
	if len(names) == 0 || from == len(c.words) {
		return nil
	}
	c.at = cover(f.at, c.at)
	if room := shellWords - len(c.words); mark == "" && len(names) > room {
		names, all = names[:room], false
	}
	l.r.partial = l.r.partial || !all
	if mark == "" {
		if l.r.make(len(names) * wordBytes) {
			c.words = slices.Concat(c.words, names)
		}
		return []shellCommand{c}
	}
	for _, name := range names {
		words, ok := l.r.filled(c.words[from:], mark, name)
		if !ok {
			break
		}
		k := c
		k.words = slices.Concat(c.words[:from], words)
		runs = append(runs, k)
	}
	return runs
}

// scriptHanded is whether words, which an xargs runs on what it reads, have a shell
// run that as its script: where it has none of its own, or only the mark that
// stands for it.
func scriptHanded(words []string, mark string) bool {
	if len(words) == 0 {
		return false
	}
	if mark != "" && slices.ContainsFunc(scriptsOf(words), func(s script) bool { return strings.TrimSpace(s.text) == mark }) {
		return true
	}
	if !isShell(programName(words[0])) {
		return false
	}
	from, i := shellArgs(words)
	return from == fromWord && (i+1 >= len(words) || mark != "" && strings.TrimSpace(words[i+1]) == mark)
}

// names are the words that an xargs makes of f, as h says, each line one where a mark
// stands for it, and whether they are all of them.
func (f *feed) names(h handing) (names []string, all bool) {
	if len(f.found) > 0 {
		all = true
		for _, words := range f.found {
			some, those := foundByFd, false
			if programName(words[0]) == "find" {
				some = func(args []string) ([]string, bool) { return foundBy(args, f.picked) }
			}
			var found []string
			found, those = some(words[1:])
			names, all = append(names, found...), all && those
		}
		return names, all
	}
	ends := h.ends
	switch {
	case ends != "":
	case h.mark != "":
		ends = "\n\x00"
	default:
		ends = " \t\n\x00"
	}
	names = strings.FieldsFunc(f.text, func(c rune) bool { return strings.ContainsRune(ends, c) })
	if h.mark != "" && len(names) > foundNames {
		return names[:foundNames], false
	}
	return names, true
}

// spelled is a text as echo writes it, its escapes read: bash's does so when it
// is asked to, and the echo of zsh and of dash always, so that is how a line is
// read that says nothing of which it is.
func spelled(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '\\' || strings.IndexByte(`\abefnrtvx0`, at(s, i+1)) < 0 {
			b.WriteByte(s[i])
			i++
			continue
		}
		read, next := escaped(s, i+1)
		b.WriteString(read)
		i = next
	}
	return b.String()
}

// printed is what printf writes of a format and its arguments, over again while
// there are more of them, and false for a format with more in it than a place for
// each, or for more than most bytes of it.
func printed(args []string, most int) (string, bool) {
	if len(args) == 0 {
		return "", true
	}
	parts := strings.Split(spelled(args[0]), "%")
	for _, p := range parts[1:] {
		if strings.IndexByte("sb", at(p, 0)) < 0 {
			return "", false
		}
	}
	var b strings.Builder
	for args = args[1:]; ; {
		b.WriteString(parts[0])
		for _, p := range parts[1:] {
			if len(args) > 0 {
				b.WriteString(args[0])
				args = args[1:]
			}
			b.WriteString(p[1:])
		}
		switch {
		case len(args) == 0 || len(parts) == 1:
			return b.String(), true
		case b.Len() > most:
			return "", false
		}
	}
}
