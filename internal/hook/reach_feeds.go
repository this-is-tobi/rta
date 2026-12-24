package hook

// This file follows what a command reads on its standard input: from the command
// before it in a pipe, or from what the group it is in is fed.
//
// **A script is one wherever a shell gets it from.** `bash <<EOF` hands a shell
// what the lines after it hold, and so do `cat <<EOF | bash`, `{ cd x; bash; }
// <<EOF` and `echo '…' | bash`, which are written as often. What a pipe carries
// is known where the line holds it: what echo and printf say, and what cat and
// tee pass on. Anything else is what a program makes of something, and the line
// does not hold it.

import (
	"slices"
	"strings"
)

// feed is what a command writes to the pipe after it, as far as the line says:
// a text, or the here-documents of its own line that it passes on. taken is set
// once a command has read it, after which there is nothing left for another.
type feed struct {
	text  string
	live  string
	known bool
	// docs are which of the lexer's here-documents they are, on its line-th line.
	docs  span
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
}

// opens and ends a group are the words that do, in the place of a program.
const (
	groupOpens = "{ if while until for select case"
	groupEnds  = "} fi done esac"
)

// open begins a group, to which what comes down the pipe before it goes.
func (l *lexer) open() {
	l.groups = append(l.groups, group{feed: l.source()})
	l.feed, l.ended = nil, nil
}

// end ends the innermost group. The redirections after it are the group's.
func (l *lexer) end() {
	if l.ended != nil {
		// The last command in it was a group, whose own ended with this word.
		l.endCommand()
	}
	if n := len(l.groups); n > 0 {
		g := l.groups[n-1]
		l.groups, l.ended = l.groups[:n-1], &g
	}
}

// source is what is piped to the command being read, or to the group it is in.
func (l *lexer) source() *feed {
	if l.feed != nil || len(l.groups) == 0 {
		return l.feed
	}
	return l.groups[len(l.groups)-1].feed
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
		if n := len(l.groups); n > 0 && !l.groups[n-1].settled {
			l.groups[n-1].reader, l.groups[n-1].settled = r, true
		}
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
		notes = append(notes, notedWord{at: len(c.fed), fed: true, broken: strings.Contains(f.text, "\n"), live: f.live})
		c.fed = append(c.fed, f.text)
		c.at = cover(f.at, c.at)
	case f.line == l.line:
		for i := f.docs.from; i < f.docs.to; i++ {
			l.docs[i].reader, l.docs[i].level, l.docs[i].at = r, c.level, cover(f.at, c.at)
		}
	}
	return notes
}

// cover is the piece of a text from the start of a to the end of b.
func cover(a, b span) span { return span{min(a.from, b.from), max(a.to, b.to)} }

// writes is what the command c, whose words from its program on are words and
// whose here-documents are docs, writes to the pipe after it.
func (l *lexer) writes(c shellCommand, words []string, notes []notedWord, docs span) *feed {
	f := &feed{at: c.at, line: l.line}
	if len(words) == 0 {
		return f
	}
	for _, n := range notes {
		if f.live == "" {
			f.live = n.live
		}
	}
	switch name := programName(words[0]); {
	case name == "echo":
		args := words[1:]
		for len(args) > 0 && len(args[0]) > 1 && args[0][0] == '-' && strings.Trim(args[0][1:], "neE") == "" {
			args = args[1:]
		}
		f.text, f.known = spelled(strings.Join(args, " ")), true
	case name == "printf":
		f.text, f.known = printed(pastDashes(words[1:]))
	case !passesOn(words):
	case docs.to > docs.from:
		f.docs = docs
	case len(c.fed) > 0:
		f.text, f.known = c.fed[len(c.fed)-1], true
	case len(c.reads) == 0 && l.source() != nil:
		before := *l.source()
		before.taken, before.at = false, cover(before.at, c.at)
		return &before
	}
	return f
}

// passesOn is a command that writes what it reads, and reads all there is: a cat
// of its input alone, a tee.
func passesOn(words []string) bool {
	if len(words) == 0 {
		return false
	}
	switch programName(words[0]) {
	case "cat":
		return !slices.ContainsFunc(positionals(words[1:]), func(w string) bool { return w != "-" })
	case "tee":
		return true
	}
	return false
}

// underXargs is whether an xargs is among before, the words of a command up to its
// program. It reads what the command is fed, and gives it to the program as words:
// what comes down a pipe to `xargs bash` is the name of a script and not one.
func underXargs(before []string) bool {
	return slices.ContainsFunc(before, func(w string) bool { return programName(w) == "xargs" })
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
// each.
func printed(args []string) (string, bool) {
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
		case b.Len() > shellBytes:
			return "", false
		}
	}
}
