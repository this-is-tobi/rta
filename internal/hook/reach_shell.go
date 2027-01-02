package hook

// A shell command read for what it runs, a line or a script of many: its
// simple commands, with their words as the program receives them and the
// files their redirections name. Not a shell: no glob is matched and nothing is
// run, though braces are written out (reach_braces.go), a variable is what the
// line put in it (reach_variables.go), an array and a script's arguments the words
// they were given (reach_lists.go), and a function is read as it is called
// (reach_functions.go). A short form that only zsh has is read as the long one, and
// a construct with no reading here (a coproc) is split where a shell would split it
// or not at all. What runs inside the line — a command substitution, a process
// substitution, the script handed to sh -c, eval or another program that runs one
// (reach_words.go), or fed to a shell by a here-document — is read too, a few levels
// deep.
//
// **What a script holds and what it runs are two things.** Most lines of one
// that an agent sends whole are text: the body of a file it writes with a
// here-document, a commit's message, a comment, the patterns of a case. Read
// as commands they would mark a page about curl as a send, and a rule that
// speaks of what never ran is one the person stops reading. So the text is
// told from the commands the way a shell tells them, and only what a shell
// would run, or put in place of a variable, counts.

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/credname"
	"github.com/this-is-tobi/rta/internal/handover"
)

const (
	// shellBytes is how much of a command is read. Linux takes no argument
	// longer than this, so a command a CLI hands a shell there is read whole,
	// and the hook, which somebody's session waits for, reads no more of one
	// that came another way. The body of a here-document that is data is
	// passed over, not read, and counts for nothing.
	shellBytes = 128 << 10
	// shellDepth is how many levels of a script handed to a shell inside another
	// are read, each of which reads its text again: sh -c, eval, backquotes.
	shellDepth = 3
	// shellNesting is how many substitutions open inside each other are read.
	// They are read where they stand, once however deep, so this bounds the
	// stack and nothing else.
	shellNesting = 64
	// shellCommands is how many simple commands are read, and shellWords how
	// many words of each: more than a script an agent sends holds, and few
	// enough that a text made to hold as many as it can is judged in time.
	shellCommands = 4096
	shellWords    = 4096
	// shellDocs is how many here-documents one line opens, which is bash's
	// own bound.
	shellDocs = 16
	// shellLevels is how many subshells deep a cd is followed.
	shellLevels = 32
	// shellAhead is how many bytes are looked at ahead of the reading, for where
	// a ((…)) ends: each of a script's once, and enough over for no more than a
	// few that never close, which would each be looked for to the end.
	shellAhead = 4 * shellBytes
	// shellMade is how much is made in one reading that the command does not
	// hold: the words of a command that another runs, with the name of what it is
	// run on where they have a place for one (reach_runs.go), what a printf
	// writes to a shell (reach_feeds.go), the words that braces make beside
	// the first (reach_braces.go), and what variables hold, with what is read again for
	// each value of one (reach_variables.go). A line written for real makes a few
	// hundred bytes, and one whose every word is such a place would make them all
	// over again for each name: all of it is judged as what the line holds is, and
	// the hook has as long for that as for a line of the longest that is read.
	shellMade = 4 * shellBytes
	// shellGuesses is how many times in one reading the words behind a flag that is not
	// known are read as a command, beside being read past it (toRun.maybe), for what a pipe
	// is read by (readerOf). Each of them can begin with a program that has such flags too,
	// and a line of a few dozen of those has more ways to be read than there is time for.
	shellGuesses = 64
	// paramSpan is how much of a ${…} its word keeps, and longestIndex how many digits say which
	// word of an array is meant.
	paramSpan    = 256
	longestIndex = 6
)

// shellCommand is one simple command: its words, quotes taken off, the files
// its redirections write and read, what it is fed that the shell reads or
// expands first (a here-string, the variables of a here-document), and how
// many subshells deep it runs, which a cd inside one does not outlive.
type shellCommand struct {
	words, writes, reads, fed []string
	level                     int
	// input is whether one of the files it reads is its standard input, and not
	// opened beside that (3<x), and copied that it is another descriptor's.
	input, copied bool
	// scripts are which of its words are ones read on their own: a credential in
	// one is that script's, and is looked for there.
	scripts []span
	// away is a command that runs in a container or on another machine, where the
	// files it names are.
	away bool
	// goes are the directories that it is told to run in, each read from the one
	// before it, by what only runs it (env -C ~), and begins the outermost of the
	// subshells that began since the command before it, 0 where none did.
	goes   []string
	begins int
	// set is a command that a variable names, for another program to run and not
	// this line.
	set bool
	// stood are which of its words a variable stood for, as it was read.
	stood []int
	// code is what an interpreter is given to run, in an argument or on its
	// standard input, which is no word of a shell's (code.go). The argument that
	// held it is left with what the shell expands in it.
	code []string
	// at is the piece of the line that it is.
	at span
}

// span is a piece of a text, from the byte at from up to the one at to.
type span struct{ from, to int }

// commands is the simple commands of a shell line or script, and of what runs
// inside it, inner ones first.
func commands(line string) []shellCommand { return readShell(line).commands }

// readShell reads a shell line or script, up to the bounds above.
func readShell(s string) *reading {
	r := &reading{left: shellBytes, ahead: shellAhead, made: shellMade, guesses: shellGuesses}
	l := &lexer{r: r, t: &text{s: s}, vars: &variables{}}
	l.vars.of = l
	l.read(0)
	return r
}

// reading is what was read of a command: what it runs, and whether some of it
// went unread — by its length, the number of its commands, how deep one is
// nested, or because it is a script that the line makes while it runs
// (reach_unseen.go) — so that whoever finds nothing in it can say that it did not
// read it whole.
//
// **What is opened and never closed is unread too.** A quote, a ${ or a
// here-document takes the text after it for its own, and one that reaches the
// end of the command was no quote to the shell that ran it, or the shell ran
// nothing of what it is in. Which one cannot be told from here, and a reading
// that took a page of commands for text knows only that it may have.
type reading struct {
	commands []shellCommand
	partial  bool
	// left is how many bytes may still be read, ahead how many may be looked at
	// before they are, made how many may be made beside them, and stopped says
	// that nothing more is read, whatever is left.
	left, ahead, made int
	stopped           bool
	// guesses is how many of shellGuesses are left.
	guesses int
	// asked is how many of the commands were asked whether they take something in from
	// outside, and brought is one past the last that does (reach_unseen.go).
	asked, brought int
	// began is the outermost level at which a subshell began since the last command.
	began int
	// flat is a reading of the words alone, for a text that is no script, and once one of a
	// command that was read before, whose own commands are not read in several ways again.
	flat, once bool
	// files are what the line wrote to files, by the last part of their paths, and ran the
	// files that it ran (reach_files.go).
	files map[string][]fileText
	// runs are those in their order, ran and again the same by name, all of them and those
	// that may run once more, and jobs how many of runs were read for one that goes on.
	runs       []*fileRun
	ran, again map[string][]*fileRun
	jobs       int
	// functions are those that the line defines, by their names, calls the calls that may come
	// before one, and calling how many times each is being read for one (reach_functions.go).
	// uses is how many uses of an argument were read, and programs of one for a program.
	functions      map[string][]function
	calls          map[string][]functionCall
	calling        map[string]int
	uses, programs int
	// read are the commands that functions ran, place the number of the directory that the
	// commands read now run in, and moved that the one before it was gone to since a subshell
	// began.
	read  map[readAt]struct{}
	place int
	moved bool
}

// text is a piece of shell being read, and how far into it the reading has
// been counted: to its end from the start for a script that came out of words
// already read, as sh -c's did, so that reading it again costs none of the
// bytes there are.
//
// in is the piece of the line that such a script came out of, and nil for the
// line itself, whose own offsets say which piece of it a command is.
type text struct {
	s       string
	counted int
	in      *span
	// gives is where it gives variables a value (reach_given.go).
	gives *givenAt
}

// at is the piece of the line that the text's from and to are.
func (t *text) at(from, to int) span {
	if t.in != nil {
		return *t.in
	}
	return span{from, to}
}

// within is the part of t that may be read.
func (r *reading) within(t *text) string { return t.s[:min(len(t.s), t.counted+r.left)] }

// count takes t up to i from the bytes that may be read.
func (r *reading) count(t *text, i int) {
	if i = min(i, len(t.s)); i > t.counted {
		r.left = max(r.left-(i-t.counted), 0)
		t.counted = i
	}
}

// begin notes that a subshell begins at level, whether anything runs in it or not.
func (r *reading) begin(level int) {
	if r.moved {
		r.place++
		r.moved = false
	}
	if r.began == 0 || level < r.began {
		r.began = level
	}
}

// stop ends the reading before the end of the command.
func (r *reading) stop() { r.partial, r.stopped = true, true }

// The parts of a case the lexer is in: before its subject, before the `in`
// after it, in the patterns of a clause, in the commands of one.
const (
	caseSubject = iota
	caseIn
	casePattern
	caseBody
)

type lexer struct {
	r *reading
	t *text
	// depth is how many scripts this text is inside, each read again out of the
	// one around it, and nesting how many constructs it is open in.
	depth, nesting int
	// level is how many subshells deep the text runs, parens how many of its own
	// it has opened so far, and away whether it runs somewhere else than here.
	level, parens int
	away          bool
	// poured is the body of a here-document that a shell fills in before another has
	// it for its script. The quotes and the comments of that script are nothing to
	// the first, which runs the substitutions in them too, where pouredAway says.
	poured, pouredAway bool
	// composed is a script that a shell filled something into before it ran.
	composed bool
	// goes are the directories that the command whose script this is runs in.
	goes []string
	// closes is a text that ends at a parenthesis it did not open: a
	// substitution's, read in place.
	closes bool
	cur    shellCommand
	// pos is what is being read, began where the word read so far did, and from
	// and to the piece of the text that cur is so far, which nothing is until
	// some of it was kept.
	pos, began, from, to int
	kept                 bool
	// named says cur has its program: a word that assigns nothing came. Before
	// it, a name and a [ begin an array's index.
	named bool
	// naming is a word that names a function, up to the { its commands are in.
	naming bool
	// noted are the words of cur that hold a line break or a $, and what a shell
	// would expand in each.
	noted  []notedWord
	word   strings.Builder
	inWord bool
	// marked is a word some of which was quoted: it is no keyword, and a
	// here-document it delimits is not expanded.
	marked bool
	expansion
	// braces are where in the word its braces are, and from the first of them on
	// its commas, but for those that are quoted.
	braces []int
	// target is what the next word is the target of: 'w' a file written, 'r'
	// one read, 'b' one opened for both, 'd' a descriptor or a file (>&), 'h' a
	// here-document's delimiter, 's' a here-string, 'n' none of them. beside is whether
	// the descriptor before the operator is another than the standard input's.
	target byte
	beside bool
	// indented is a here-document whose lines may be indented (<<-), and docs
	// are those whose bodies start at the next line, line being how many of those
	// there were.
	indented bool
	docs     []hereDoc
	line     int
	// feed is what is piped to the command being read, pipes says that cur writes
	// to a pipe, groups are the compound commands cur is in, the innermost last,
	// and ended is the one whose end the words being read come after
	// (reach_feeds.go).
	feed   *feed
	pipes  bool
	groups []group
	ended  *group
	// base is the command whose script this text is, for what is fed to that, and
	// input what is fed to the command being run, for the scripts it is given.
	base, input *group
	// cases are the parts of the cases open, the innermost last, and glob how
	// many parentheses of a pattern are.
	cases []byte
	glob  int
	// test is inside [[ ]], where < and ( are the test's own. array is the
	// parenthesis that opened an array's words, over any number of lines, and
	// sums where the arithmetic it is in ends, where << shifts.
	test  bool
	array int
	sums  int
	// filling is the array that those words are, and gone a word that is nothing but one that
	// holds none, which is no word.
	filling filling
	gone    bool
	// early says that a } which was not first in its command ended a { }.
	early bool
	// over is how many parentheses are open in the words in a ( ), an array's or those that a
	// loop of zsh's goes over, the one around them among them.
	over int
	// vars is what the variables hold, and defaults what a ${…:=…} of cur gives those that
	// hold nothing.
	vars     *variables
	defaults []formerly
	// pick is which of the ways to read cur, for the values that its variables may have,
	// this is, and apart that each has its own whatever the others have. choices are those
	// made so far, ways how many there are, most how many values one of them has, varies
	// is whether its program is one of several, and missed that there are values it is not
	// read with.
	pick                  int
	apart, varies, missed bool
	choices               []choice
	ways, most            int
	// body says that the next group is what a function runs, defining the last one that was
	// named, and function that this reads one for a call of it, which is no script in another.
	// called are the calls of one that the command being run may be.
	body, function bool
	defining       *defining
	called         []functionCall
	// outer reads the script that has an eval of this one.
	outer *lexer
}

// expansion is what a shell does to a word before a program has it: live is the first
// variable named for a credential that it expands there, filled that it fills something
// in, fetched that some of that came from outside, printed that a command of the line's prints
// it, and stood that a variable stood for some of it whose value is in its place.
type expansion struct {
	live                            string
	filled, fetched, printed, stood bool
}

// notedWord is a word that may be text, or code: which of the command's words
// it is, or of what it is fed, whether it holds a line break, and what a shell would
// expand in it.
type notedWord struct {
	at          int
	fed, broken bool
	expansion
}

// noted is a word at at, and false for one that holds nothing worth noting.
func noted(w string, left expansion, at int, fed bool) (notedWord, bool) {
	n := notedWord{at: at, fed: fed, broken: strings.Contains(w, "\n"), expansion: left}
	return n, n.broken || strings.Contains(w, "$")
}

// read reads the text from i to its end, or to the parenthesis that closes
// the substitution it is, and is where it stopped.
func (l *lexer) read(i int) int {
	for {
		s := l.r.within(l.t)
		l.pos = min(i, len(s))
		if i >= len(s) || l.r.stopped {
			l.r.partial = l.r.partial || i < len(l.t.s)
			break
		}
		if !l.inWord {
			l.began = i
		}
		if s[i] == ')' && l.closes && l.parens == 0 && !l.test && !l.matching() {
			i++
			l.r.count(l.t, i)
			break
		}
		i = l.step(s, i)
		l.r.count(l.t, i)
	}
	l.endCommand()
	if l.matching() {
		l.r.partial = true
	}
	return i
}

func (l *lexer) step(s string, i int) int {
	c := s[i]
	switch {
	case c == '\\':
		if i+1 < len(s) && s[i+1] != '\n' {
			l.add(s[i+1 : i+2])
			l.marked = true
		}
		return i + 2
	case c == '\'' && l.poured:
		return l.quoted(i+1, '\'')
	case c == '\'':
		l.marked = true
		j := strings.IndexByte(s[i+1:], '\'')
		if j < 0 {
			l.r.partial = true
			l.add(s[i+1:])
			return len(s)
		}
		l.add(s[i+1 : i+1+j])
		return i + 2 + j
	case c == '"':
		return l.quoted(i+1, '"')
	case c == '$' || c == '`':
		if text, next, ok := l.variable(s, i, false); ok {
			if l.spread(text); text == "" && !l.matching() {
				// It is no word, and one with another value.
				l.inWord = l.inWord || l.target != 0
				l.keep(l.began, next)
			}
			return next
		}
		w, next := l.expand(s, i, false)
		l.add(w)
		return next
	case c == '\n':
		return l.newline(i + 1)
	case c == '#' && !l.inWord:
		return l.comment(s, i)
	case c == '\r' && (i+1 == len(s) || s[i+1] == '\n'):
		// The end of a line, for a script written with Windows' own — but for the
		// one word a shell compares with another line, the end of a here-document,
		// which holds its \r there and is not met without it. Anywhere else in a
		// line a \r is a letter: taken for a space, it would let a # after it begin
		// a comment that the shell runs.
		if l.target == 'h' && l.inWord {
			l.add("\r")
		}
		l.endWord()
		return i + 1
	case c == ' ' || c == '\t':
		l.endWord()
		return i + 1
	case l.matching():
		return l.pattern(c, i)
	case l.test && strings.IndexByte("<>&|;()", c) >= 0:
		// The word it ends may be the ]] that ends the test, and it is then the
		// shell's again.
		if l.endWord(); !l.test {
			return i
		}
		return i + 1
	case c == '[' && l.indexes():
		end := l.param(i+1, ']', false)
		if index := s[i+1 : max(i+1, end-1)]; len(index) < longestIndex && isNumber(index) {
			l.add("[" + index + "]")
		} else {
			l.add("[]")
		}
		return end
	case (c == '<' || c == '>') && i < l.sums:
		l.endWord()
		return i + 1
	case (c == '<' || c == '>' || c == '=' && !l.inWord) && at(s, i+1) == '(':
		// A file, that what is in the parentheses writes or reads. What it reads there is
		// what the command writes, which nothing here says; and zsh has it wait for a
		// whole one with an =.
		var fed *group
		if c == '>' {
			fed = &group{feed: &feed{at: l.t.at(i, i+2)}}
		} else {
			c = '<'
		}
		l.add(string(c) + "$()")
		from := len(l.r.commands)
		next := l.inner(i+2, 0, fed)
		l.fills(from)
		return next
	case c == '<' || c == '>':
		return l.redirect(s, i)
	case c == '&' && at(s, i+1) == '>':
		l.endWord()
		l.keep(i, i+2)
		l.target = 'w'
		if at(s, i+2) == '>' {
			return i + 3
		}
		return i + 2
	case c == ';' && l.in(caseBody) && (at(s, i+1) == ';' || at(s, i+1) == '&'):
		if l.endCommand(); l.in(caseBody) {
			// The word it ended may be the esac, after which there is no clause.
			l.cases[len(l.cases)-1] = casePattern
			l.vars.another()
		}
		if at(s, i+2) == '&' {
			return i + 3
		}
		return i + 2
	case l.over > 0 && strings.IndexByte("(|)", c) >= 0:
		return l.inList(c, i)
	case c == '|' && at(s, i+1) != '|':
		l.pipes = true
		l.endCommand()
		if at(s, i+1) == '&' {
			return i + 2
		}
		return i + 1
	case c == '&' || c == '|' || c == ';':
		l.endCommand()
		if at(s, i+1) == c && c != ';' {
			l.vars.follows(c == '|')
			return i + 2
		}
		l.vars.endList()
		if l.vars.ends(c == '&'); c == '&' {
			l.r.runOn()
		}
		return i + 1
	case c == '(' && !l.inWord && l.array == 0 && len(l.cur.words) > 1 && oneOf(l.cur.words[0], "for select") && !slices.Contains(l.cur.words, "in"):
		// What for x in … is to every shell.
		l.cur.words, l.over = append(l.cur.words, "in"), 1
		l.keep(i, i+1)
		return i + 1
	case c == '(':
		if at(s, i+1) == '(' && !l.inWord && i >= l.sums {
			l.sums = l.r.arithmetic(s, i)
		}
		into, array := l.fillsArray()
		function := !array && at(strings.TrimLeft(s[i+1:], " \t"), 0) == ')'
		if array {
			l.filling = into
		}
		if function && !l.naming {
			name := l.word.String()
			if !l.inWord && len(l.cur.words) > 0 {
				name = l.cur.words[len(l.cur.words)-1]
			}
			l.defines(name)
		}
		l.endCommand()
		l.open("(")
		l.body = function
		l.parens++
		l.r.begin(l.level + l.parens)
		if array {
			l.array, l.over = l.parens, 1
		}
		return i + 1
	case c == ')' && l.array > 0 && l.array == l.parens:
		l.endArray()
		return i + 1
	case c == ')':
		l.endCommand()
		l.parens = max(l.parens-1, 0)
		l.endParen()
		return i + 1
	case c == '{', len(l.braces) > 0 && (c == ',' || c == '}'):
		l.braces = append(l.braces, l.word.Len())
	}
	l.add(s[i : i+1])
	return i + 1
}

// at is the byte of s at i, and 0 past its end.
func at(s string, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return 0
}

// keep takes the text from from to to as part of the command being read.
func (l *lexer) keep(from, to int) {
	if !l.kept {
		l.from, l.kept = from, true
	}
	l.to = max(l.to, to)
}

func (l *lexer) add(s string) {
	l.word.WriteString(s)
	l.inWord = true
}

// indexes reports whether the [ that comes next begins the index of an array's
// element that is assigned, which is arithmetic up to its ] and no text of the
// shell's: after a name where a program could be named (a[1<<2]=x), or first in
// a word of an array's.
func (l *lexer) indexes() bool {
	if !l.inWord {
		return l.array > 0 && l.array == l.parens
	}
	w := l.word.String()
	return !l.marked && !l.named && l.target == 0 && variableName(w) == w
}

// drop forgets the word read so far.
func (l *lexer) drop() {
	l.word.Reset()
	l.inWord, l.marked, l.gone, l.expansion, l.braces = false, false, false, expansion{}, nil
}

// comment is where the one that begins at i does its line: at its end.
func (l *lexer) comment(s string, i int) int {
	ends := "\n"
	if l.poured {
		ends = "\n\\$`"
	}
	for i < len(s) {
		j := strings.IndexAny(s[i:], ends)
		if j < 0 {
			return len(s)
		}
		switch i += j; s[i] {
		case '\n':
			return i
		case '\\':
			i += 2
		default:
			_, i = l.expand(s, i, true)
			l.drop()
		}
	}
	return i
}

// quoted reads a string in double quotes from i, just past the one that opens it,
// into the word, and is where it ends. So is one in single quotes read where a
// shell fills it in, which is the end it is told by.
func (l *lexer) quoted(i int, end byte) int {
	stops, escapes := "\"\\$`", "\"\\$`\n"
	if end == '\'' {
		stops, escapes = "'\\$`", "\\$`\n"
	}
	l.inWord, l.marked = true, true
	for {
		s := l.r.within(l.t)
		if i >= len(s) {
			l.r.partial = true
			return i
		}
		j := strings.IndexAny(s[i:], stops)
		if j < 0 {
			l.r.partial = true
			l.word.WriteString(s[i:])
			return len(s)
		}
		l.word.WriteString(s[i : i+j])
		i += j
		switch {
		case s[i] == end:
			if l.gone && l.word.Len() == 0 {
				l.keep(l.began, i+1)
				l.drop()
			}
			return i + 1
		case s[i] == '\\' && i+1 < len(s) && strings.IndexByte(escapes, s[i+1]) >= 0:
			if s[i+1] != '\n' {
				l.word.WriteByte(s[i+1])
			}
			i += 2
		case s[i] == '\\':
			l.word.WriteByte('\\')
			i++
		default:
			w, next, ok := l.variable(s, i, true)
			if !ok {
				w, next = l.expand(s, i, true)
			}
			l.separate(w)
			i = next
		}
	}
}

// expand reads the expansion at i, a $ or a backquote, inside double quotes or
// not, and is what the word gets for it and where it ends. What a
// substitution prints is nothing known here, but for the name of a program that it
// looks for (lexer.prints): its word gets a "$()", and one read as a path is no path
// then (Place.resolve).
func (l *lexer) expand(s string, i int, quoted bool) (string, int) {
	if s[i] == '`' {
		end := backtick(s, i+1)
		l.r.partial = l.r.partial || end == len(s)
		from := len(l.r.commands)
		l.sub(s[i+1:end], l.t.at(i+1, end), l.fillsAway(), false)
		return l.prints(from), end + 1
	}
	switch next := at(s, i+1); {
	case next == '(':
		sums := 0
		if at(s, i+2) == '(' {
			sums = l.r.arithmetic(s, i+1)
		}
		from := len(l.r.commands)
		end := l.inner(i+2, sums, nil)
		return l.prints(from), end
	case next == '{':
		l.filled = true
		if argument(s[min(i+2, len(s)):]) {
			l.r.uses++
		}
		l.expands(s[min(i+2, len(s)):])
		end := l.param(i+2, '}', quoted)
		return s[i:min(end, i+paramSpan, len(s))], end
	case next == '[':
		// $[…] is the arithmetic of before $((…)), which bash and zsh still read:
		// a << in it shifts, and opens no here-document.
		return "$()", l.param(i+2, ']', quoted)
	case next == '\'' && !quoted:
		l.marked = true
		return l.ansiQuoted(s, i+2)
	case next == '"' && !quoted:
		// $"…" is a string to translate: the string.
		return "", i + 1
	}
	l.filled = l.filled || wholly(s[i:min(i+2, len(s))])
	if argument(s[i+1:]) {
		l.r.uses++
	}
	l.expands(s[i+1:])
	return "$", i + 1
}

// expands notes the variable that begins w as one the word expands, when it
// is named for a credential.
func (l *lexer) expands(w string) {
	if name := variableName(w); l.live == "" && name != "" && credname.Env(name) {
		l.live = "$" + name
	}
}

// fillsAway is whether what the shell runs to fill the text in runs somewhere else
// than here.
func (l *lexer) fillsAway() bool {
	if l.poured {
		return l.pouredAway
	}
	return l.away
}

// inner reads what a substitution opened just before i runs, in place, and is
// where it closes. sums is where the arithmetic it is ends, when it is one, and fed what
// is written to it, when something is.
func (l *lexer) inner(i, sums int, fed *group) int {
	if l.nesting >= shellNesting {
		l.r.stop()
		return i
	}
	in := &lexer{r: l.r, t: l.t, depth: l.depth, nesting: l.nesting + 1, level: l.level + l.parens + 1, away: l.fillsAway(),
		composed: l.composed, closes: true, sums: sums, base: fed, vars: &variables{around: l.shell()}}
	in.vars.of = in
	l.r.begin(in.level)
	i = in.read(i)
	// A here-document opened on the line a substitution closes on has its
	// body after that line.
	l.docs = append(l.docs, in.docs...)
	return i
}

// param reads a ${…}, a $[…] or an array's index from i, just past what opens
// it, up to the end that closes it, and is where that is. Its words are a
// default, a pattern or a sum: only what they expand counts.
func (l *lexer) param(i int, end byte, quoted bool) int {
	if l.nesting >= shellNesting {
		l.r.stop()
		return i
	}
	in := &lexer{r: l.r, t: l.t, depth: l.depth, nesting: l.nesting + 1, level: l.level + l.parens, away: l.fillsAway(), vars: l.shell()}
	for open := 0; ; {
		s := l.r.within(l.t)
		if i >= len(s) {
			l.r.partial = true
			return i
		}
		switch c := s[i]; {
		case c == end && open > 0:
			open--
			i++
		case c == '[' && end == ']':
			open++
			i++
		case c == end:
			if l.live == "" {
				l.live = in.live
			}
			if in.fetched {
				l.fetches()
			}
			return i + 1
		case c == '\\':
			i += 2
		case c == '\'' && !quoted:
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				l.r.partial = true
				return len(s)
			}
			i += j + 2
		case c == '"':
			i = in.quoted(i+1, '"')
		case c == '$' || c == '`':
			_, i = in.expand(s, i, quoted)
		default:
			i++
		}
	}
}

// ansiQuoted is the string of a $'…' from i, just past its quote, and where it
// ends. Its escapes are the shell's own: a program and a host can be spelled with
// them as well as with letters. One that ends the string, the byte no argument
// holds, takes the rest of it, as bash has it.
func (l *lexer) ansiQuoted(s string, i int) (string, int) {
	var b []byte
	ended := false
	for i < len(s) {
		if s[i] == '\'' {
			return string(b), i + 1
		}
		read, next := s[i:i+1], i+1
		if s[i] == '\\' && next < len(s) {
			read, next = escaped(s, next)
		}
		if ended = ended || read == "\x00"; !ended {
			b = append(b, read...)
		}
		i = next
	}
	l.r.partial = true
	return string(b), len(s)
}

// escaped is what the escape of a $'…' whose \ comes before i says, and where
// what follows it starts. A letter that is none is itself, as zsh reads it.
//
// Where bash and zsh differ it is as bash reads it, which most scripts are written
// for, as long as that hides nothing from what zsh runs. So a control character
// is read only where it ends a word, a command or the string: zsh has no \cX, runs
// $'\curl' as curl, and writes the same characters \C-X, which bash does not have.
func escaped(s string, i int) (string, int) {
	if j := strings.IndexByte("abeEfnrtv", s[i]); j >= 0 {
		return "\a\b\x1b\x1b\f\n\r\t\v"[j : j+1], i + 1
	}
	base, most, from := 16, 0, i+1
	switch s[i] {
	case 'c':
		if j := strings.IndexByte("iIjJ@", at(s, from)); j >= 0 {
			return "\t\t\n\n\x00"[j : j+1], from + 1
		}
	case 'C':
		if letter := at(s, from+1); at(s, from) == '-' && letter > ' ' && letter != '\'' {
			return string([]byte{letter & 0x1f}), from + 2
		}
	case 'x':
		if at(s, from) == '{' {
			return braced(s, from+1)
		}
		most = 2
	case 'u':
		most = 4
	case 'U':
		most = 8
	case '0', '1', '2', '3', '4', '5', '6', '7':
		base, most, from = 8, 3, i
	}
	to := from
	for to < len(s) && to < from+most && isDigit(s[to], base) {
		to++
	}
	n, err := strconv.ParseUint(s[from:to], base, 32)
	switch {
	case err != nil:
		return s[i : i+1], i + 1
	case s[i] == 'u' || s[i] == 'U':
		return string(utf8.AppendRune(nil, rune(min(n, utf8.MaxRune+1)))), to
	}
	return string([]byte{byte(n & 0xff)}), to
}

// braced is the byte of a \x{…} whose digits are at i, as many as there are, and
// where what follows it starts: the last two are what is left of them in a byte.
func braced(s string, i int) (string, int) {
	to := i
	for to < len(s) && isDigit(s[to], 16) {
		to++
	}
	n, _ := strconv.ParseUint(s[max(i, to-2):to], 16, 8)
	if at(s, to) == '}' {
		to++
	}
	return string([]byte{byte(n)}), to
}

func isDigit(c byte, base int) bool {
	_, err := strconv.ParseUint(string(rune(c)), base, 8)
	return err == nil
}

// arithmetic is where the ((…)) that starts at i ends, and 0 when it is no
// arithmetic: two subshells opened together close apart.
//
// It is still read for the commands it holds, as a shell with no arithmetic
// command would run them (dash runs `((rm x))`), but for its < and >: a shift
// read as a here-document would take the rest of the script for its body.
func (r *reading) arithmetic(s string, i int) int {
	depth := 2
	for j := i + 2; j < len(s); j++ {
		if r.ahead--; r.ahead < 0 {
			r.partial = true
			return 0
		}
		switch s[j] {
		case '(':
			depth++
		case ')':
			if depth--; depth == 1 {
				if at(s, j+1) == ')' {
					return j + 2
				}
				return 0
			}
		}
	}
	return 0
}

// redirect reads the operator at i, and the descriptor written right before
// it (2>), and says what the next word is the target of.
func (l *lexer) redirect(s string, i int) int {
	l.beside = false
	if l.inWord && !l.marked && strings.Trim(l.word.String(), "0123456789") == "" {
		l.beside = strings.Trim(l.word.String(), "0") != ""
		l.drop()
	} else {
		l.endWord()
		l.began = i
	}
	l.keep(l.began, i+1)
	next := at(s, i+1)
	switch {
	case s[i] == '>' && (next == '>' || next == '|'):
		l.target = 'w'
		return i + 2
	case s[i] == '>' && next == '&':
		l.target = 'd'
		return i + 2
	case s[i] == '>':
		l.target = 'w'
		return i + 1
	case next == '<' && at(s, i+2) == '<':
		l.target = 's'
		return i + 3
	case next == '<':
		l.target, l.indented = 'h', at(s, i+2) == '-'
		if l.indented {
			return i + 3
		}
		return i + 2
	case next == '&':
		l.target = 'n'
		return i + 2
	case next == '>':
		l.target = 'b'
		return i + 2
	}
	l.target = 'r'
	return i + 1
}

func (l *lexer) endWord() {
	if !l.inWord {
		return
	}
	w, marked, left, target, braces := l.word.String(), l.marked, l.expansion, l.target, l.braces
	l.drop()
	l.target = 0
	if target != 0 {
		l.keep(l.began, l.pos)
	}
	if l.matching() {
		if w == "esac" && !marked {
			l.cases = l.cases[:len(l.cases)-1]
			l.end(mayHaveRun)
		}
		return
	}
	if !l.spellsBraces(w, target, braces) {
		l.place(w, target, marked, left)
		return
	}
	l.r.braced(w, braces, func(made string) {
		// What braces leave nothing of is no word, and what they make no keyword.
		if made != "" || marked {
			l.place(made, target, marked || made != w, left)
		}
	})
}

// spellsBraces is whether the shell writes out the braces of w, a word that is the
// target of what target says: anywhere but in what it compares, in the value of a
// variable that the command assigns, and in what it takes for a text.
func (l *lexer) spellsBraces(w string, target byte, braces []int) bool {
	if len(braces) < 2 || w[braces[len(braces)-1]] == '{' || l.r.flat || l.test || l.in(caseSubject) {
		return false
	}
	switch target {
	case 0:
		return l.named || l.array > 0 || !assignment(w)
	case 'w', 'r', 'b', 'd':
		return true
	}
	return false
}

// place takes w for what target says it is.
func (l *lexer) place(w string, target byte, marked bool, left expansion) {
	switch target {
	case 'w':
		l.cur.writes = append(l.cur.writes, w)
	case 'r', 'b':
		l.cur.reads = append(l.cur.reads, w)
		l.cur.input = l.cur.input || !l.beside
		if target == 'b' {
			l.cur.writes = append(l.cur.writes, w)
		}
	case 'd':
		// >&2 duplicates a descriptor; >&file, which bash also takes, writes.
		if strings.Trim(w, "0123456789-") != "" {
			l.cur.writes = append(l.cur.writes, w)
		}
	case 'h':
		if len(l.docs) == shellDocs {
			l.r.stop()
			return
		}
		l.docs = append(l.docs, hereDoc{delimiter: w, indented: l.indented, literal: marked})
	case 's':
		if n, ok := noted(w, left, len(l.cur.fed), true); ok {
			l.noted = append(l.noted, n)
		}
		l.cur.fed = append(l.cur.fed, w)
	case 'n':
		// <&3, and <&- that closes it.
		if !l.beside && w != "0" {
			l.cur.input, l.cur.copied = true, w != "-"
		}
	default:
		l.operand(w, marked, left)
	}
}

// separate adds w to the word being read, and ends that at each wordEnd in it: a quote that holds all
// the words of an array.
func (l *lexer) separate(w string) {
	for {
		word, rest, more := strings.Cut(w, wordEnd)
		if l.word.WriteString(word); !more {
			return
		}
		left := l.expansion
		l.endWord()
		w, l.inWord, l.marked, l.expansion = rest, true, true, left
	}
}

// operand takes w as the next word of the command, or as the part of a
// compound one that it is.
func (l *lexer) operand(w string, marked bool, left expansion) {
	switch {
	case l.in(caseSubject):
		l.cases[len(l.cases)-1] = caseIn
	case l.in(caseIn):
		if w == "in" && !marked {
			l.endCommand()
			l.cases[len(l.cases)-1] = casePattern
			return
		}
		l.cases = l.cases[:len(l.cases)-1]
	}
	if l.naming && w == "{" {
		l.naming, l.body = false, true
	}
	if l.naming {
		l.defines(w)
		return
	}
	switch words := l.cur.words; {
	case len(words) < 2 || l.array > 0 || l.over > 0:
	case w == "do" && !marked && len(words) == 2 && oneOf(words[0], "for select"):
		l.endCommand() // it goes over what the script is given
	case words[0] == "[[" && words[len(words)-1] == "]]" && !l.test:
		l.endCommand() // and zsh runs what comes behind a test with no then or do before it
	case len(words) == 2 && words[0] == "repeat" && l.within("repeat") >= 0:
		// How often is no part of what it runs.
		l.cur.words, l.cur.stood, l.noted, l.named = nil, nil, nil, false
	}
	if w == "}" && !marked && !l.test && len(l.cur.words) > 0 && l.array == 0 && l.within("{") >= 0 {
		l.endCommand() // as zsh has it, with no ; before it
		l.early = true
	}
	if !marked && l.array == 0 && timing(l.cur.words) && (keyword(w) || oneOf(w, groupOpens)) {
		// What it times is a compound command, and not a program of that name.
		l.cur.words, l.named = nil, false
	}
	first := len(l.cur.words) == 0 && !marked && l.array == 0
	if first && w == "foreach" {
		w = "for"
	}
	switch {
	case first && oneOf(w, groupOpens):
		l.open(w)
	case first && w == "do" && len(l.groups) > 0:
		l.groups[len(l.groups)-1].by = w
	case first && oneOf(w, groupEnds):
		l.ends(w)
	case first && oneOf(w, "else elif"):
		l.vars.another()
	}
	switch {
	case first && keyword(w):
		return
	case first && w == "always" && l.ended != nil:
		l.endCommand() // what zsh runs after a { } whatever comes of it
		return
	case first && w == "function":
		l.naming = true
		l.defines("")
		return
	case first && w == "esac":
		if l.in(caseBody) {
			l.cases = l.cases[:len(l.cases)-1]
		}
		return
	case first && w == "case":
		l.cases = append(l.cases, caseSubject)
	case first && w == "[[":
		l.test = true
	case w == "]]" && !marked:
		l.test = false
	}
	if len(l.cur.words) == shellWords {
		l.r.partial = true
		return
	}
	if n, ok := noted(w, left, len(l.cur.words), false); ok {
		l.noted = append(l.noted, n)
	}
	l.named = l.named || !assignment(w)
	if left.stood {
		l.cur.stood = append(l.cur.stood, len(l.cur.words))
	}
	l.cur.words = append(l.cur.words, w)
	l.keep(l.began, l.pos)
}

// timing is whether words are the shell's own time, and nothing after it so far.
func timing(words []string) bool {
	return len(words) > 0 && words[0] == "time" && (len(words) == 1 || len(words) == 2 && words[1] == "-p")
}

// in reports whether the innermost case open is in part.
func (l *lexer) in(part byte) bool { return len(l.cases) > 0 && l.cases[len(l.cases)-1] == part }

// matching is inside a case's patterns, which are no commands.
func (l *lexer) matching() bool { return l.in(casePattern) }

// pattern reads one character of a case's patterns, up to the parenthesis
// that ends them.
func (l *lexer) pattern(c byte, i int) int {
	switch {
	case c == '(' && l.inWord:
		l.glob++
	case c == '(':
		return i + 1 // the one a clause may open its patterns with
	case c == ')' && l.glob > 0:
		l.glob--
	case strings.IndexByte("<>&|;)", c) >= 0 && l.glob == 0:
		if l.endWord(); !l.matching() {
			return i // past the esac, which the character ended
		}
		if c == ')' {
			l.cases[len(l.cases)-1] = caseBody
		}
		return i + 1
	}
	l.add(string(c))
	return i + 1
}

// newline ends a line at i: the command it held, or the word alone where a
// command goes on over it, and then come the bodies of the here-documents it
// opened.
func (l *lexer) newline(i int) int {
	if l.matching() || l.array > 0 || l.over > 0 {
		l.endWord()
	} else {
		goesOn := !l.kept && !l.inWord && l.ended == nil
		if l.endCommand(); !goesOn {
			l.vars.endList()
			l.vars.ends(false)
		}
	}
	return l.bodies(i)
}

func (l *lexer) endCommand() {
	l.endWord()
	c, notes := l.cur, l.noted
	pipes, ended := l.pipes, l.ended
	words, _ := programOf(c.words)
	others := l.others(l.from, l.to)
	if len(others) > 0 && len(words) > 0 && oneOf(words[0], "cd pushd") {
		// One that nobody said the value of takes the line nowhere that is known, and the
		// commands after it are still run where the others go.
		others = slices.DeleteFunc(others, func(o reread) bool {
			return slices.ContainsFunc(o.words, func(w string) bool { return wholly(w) })
		})
	}
	l.sets(append([]reread{{c, notes}}, others...), pipes || l.feed != nil)
	switch {
	case l.naming:
		l.body = true // its { is on the next line, or a ( is
	case l.body && len(c.words) > 0:
		// All that the function runs, as zsh has it, whenever it does.
		l.body, l.vars.always = false, true
		l.defining.from = l.from
		defer l.defined(l.defining, l.to)
	}
	l.r.partial = l.r.partial || l.missed && !c.saysAll(pipes)
	c.level, c.at = l.level+l.parens, l.t.at(l.from, l.to)
	l.next()
	before := len(c.words) - len(words)
	h, xargs := underXargs(c.words[:before])
	r, all := l.readerOf(words), passesOn(words)
	switch {
	case len(c.words) == 0 && ended != nil:
		r, all = ended.reader, ended.settled
	case xargs:
		r, all = reader{}, true
	}
	if r.input == inputProgram && programName(r.program) == "make" {
		l.r.partial = true // its rules are commands, in a language of their own
	}
	docs := span{len(l.docs), len(l.docs)}
	for docs.from > 0 && !l.docs[docs.from-1].placed {
		docs.from--
		d := &l.docs[docs.from]
		d.placed, d.reader, d.level, d.at = true, r, c.level, c.at
	}
	instead := l.instead(others, c, r, docs)
	if len(c.words) == 0 && ended == nil && !pipes {
		// The end of a line after a pipe, which goes on over it.
		l.run(c, words, r, notes, 0)
		l.runInstead(instead)
		return
	}
	runs, said := []shellCommand{c}, !xargs
	if xargs {
		if handed := l.handed(c, before, h, notes); len(handed) > 0 {
			runs, said = handed, len(handed) == 1
		}
	}
	if !c.input && len(c.fed) == 0 && docs.from == docs.to {
		notes = l.reads(&runs[0], notes, r, all)
	}
	var next *feed
	if pipes {
		next = &feed{at: runs[0].at}
		if said {
			next = l.writes(runs[0], runs[0].words[before:], notes, docs)
			for _, o := range instead {
				next.orElse(l, l.writes(o.runs[0], o.runs[0].words[o.before:], o.notes, docs))
			}
		}
	}
	l.keeps(runs[0], runs[0].words[min(before, len(runs[0].words)):], notes, docs)
	for _, o := range instead {
		l.keeps(o.runs[0], o.runs[0].words[o.before:], o.notes, docs)
	}
	if r.input == inputData && !all {
		l.input = l.fedTo(runs[0], notes, docs)
	}
	for _, c := range runs {
		l.run(c, c.words[before:], r, notes, 0)
	}
	l.runInstead(instead)
	l.calls(l.input)
	if ended != nil && ended.defines != nil && ended.defines.name == "" && len(c.words) > 0 {
		// Behind a function of zsh's with no name is what it is given.
		l.call(ended.defines.function, functionCall{"", holding{values: []value{listed(c.words, notes, 0)}}, c.level, c.at, c.away}, l.input)
	}
	if l.input != nil && l.input.feed == nil && l.input.settled {
		l.settle(l.input.reader)
	}
	l.feed, l.input = next, nil
}

// next has what was read of the command that ended be nothing of the one that begins.
func (l *lexer) next() {
	l.cur, l.noted, l.named, l.target, l.test, l.naming = shellCommand{}, nil, false, 0, false, false
	l.from, l.to, l.kept, l.pipes, l.ended = 0, 0, false, false, nil
	l.varies, l.missed, l.choices, l.defaults, l.ways, l.most, l.over = false, false, nil, nil, 0, 0, 0
}

// run keeps c, a command whose words from its program on are words, and reads
// what it runs: the script it hands a shell, and the commands its words are
// (carries), hops of which c is inside.
func (l *lexer) run(c shellCommand, words []string, reader reader, notes []notedWord, hops int) {
	if hops > shellDepth {
		l.r.partial = true
		return
	}
	before := len(c.words) - len(words)
	c.goes = append(slices.Clip(c.goes), sentTo(c.words[:before])...)
	named, loads := namedBy(c.words[:before], words)
	if loads || deeper(words, before) || l.unseen(c, words, before, reader, notes) {
		l.r.partial = true
	}
	l.runsKept(c, words, reader, notes)
	// Text of many lines given to a program that only says it: a commit's
	// message, a page echoed into a file. Only what the shell expands in it is
	// the command's.
	for _, w := range notes {
		switch {
		case w.broken && w.fed && reader.input == inputData:
			c.fed[w.at] = w.live
		case w.broken && !w.fed && saysText(words):
			c.words[w.at] = w.live
		}
	}
	coded := len(words) > 0 && interprets(programName(words[0]))
	if coded && c.takeCode(words, reader.input, notes) {
		l.r.partial = true
	}
	if len(c.words) == 0 && len(c.writes) == 0 && len(c.reads) == 0 && len(c.fed) == 0 {
		return
	}
	scripts := scriptsOf(words)
	for i := range scripts {
		at := &scripts[i].at
		at.from, at.to = before+at.from, before+at.to
		c.scripts = append(c.scripts, *at)
	}
	var fed []string
	switch {
	case reader.input == inputScript:
		fed, c.fed = c.fed, nil
	case reader.input == inputProgram && !coded:
		// The code of an interpreter that is not this command: one that runs
		// somewhere else, or in the group that this is the end of.
		l.emit(shellCommand{words: []string{reader.program}, code: c.fed, level: c.level + 1, at: c.at, away: reader.away})
		l.r.partial = l.r.partial || madeCode(c.fed, notes)
		c.fed = nil
	}
	if len(words) > 0 && l.pos >= l.sums && strings.HasPrefix(words[0], "$") && argument(strings.TrimPrefix(words[0][1:], "{")) {
		l.r.programs++
	}
	l.emit(c)
	if l.r.flat {
		return
	}
	input := l.input
	if len(words) > 0 && oneOf(programName(words[0]), "trap alias watch watchexec entr nodemon parallel") {
		// It is run later, or for what the program itself reads.
		input = nil
	}
	for _, s := range scripts {
		l.r.partial = l.r.partial || fetchedIn(notes, false, s.at.from, s.at.to)
		in, from := l.under(s.text, c.at, l.away || c.away || s.away), len(l.r.commands)
		in.composed, in.base, in.goes = filledIn(notes, false, s.at.from, s.at.to), input, c.goes
		if in.vars = l.started(c, before, s.at.from, notes, in.away); in.vars != l.vars {
			in.vars.later = oneOf(words[0], "trap alias")
		}
		l.script(in)
		if s.connects {
			l.r.connecting(from, programName(words[0])+"'s ssh")
		}
	}
	for i, s := range fed {
		uses := l.r.uses
		l.r.partial = l.r.partial || fetchedIn(notes, true, i, i+1)
		in := l.under(s, c.at, l.away || c.away || reader.away)
		in.composed, in.vars = filledIn(notes, true, i, i+1), l.newShell()
		l.script(in)
		l.r.partial = l.r.partial || reader.given && l.r.uses > uses
	}
	if hops == 0 {
		l.mayCall(c, words, before, notes)
	}
	for _, n := range named {
		l.runNamed(n, c)
	}
	runs, all := carries(words)
	l.r.partial = l.r.partial || !all
	whole := words
	if len(runs) > 1 {
		whole = slices.Clone(words) // a word can be in two of them, and each takes its own out
	}
	for _, r := range runs {
		l.carry(c, words, whole, r, notes, hops)
	}
}

// takeCode sets aside the code that c's program, an interpreter, is given to
// run, in the arguments of words that hold it and in what it is fed, and leaves
// in its place what the shell expands in it. made says that some of it is nothing
// but that, or came from outside.
func (c *shellCommand) takeCode(words []string, input inputKind, notes []notedWord) (made bool) {
	before, taken := len(c.words)-len(words), map[int]bool{}
	at, code := codeIn(words)
	for n, i := range at {
		taken[before+i] = true
		made = made || wholly(strings.TrimSpace(code[n])) && filledIn(notes, false, before+i, before+i+1) || fetchedIn(notes, false, before+i, before+i+1)
		c.code = append(c.code, code[n])
		c.words[before+i] = ""
	}
	if input == inputProgram {
		made = made || madeCode(c.fed, notes)
		c.code = append(c.code, c.fed...)
		clear(c.fed)
	}
	for _, w := range notes {
		switch {
		case w.fed && input == inputProgram:
			c.fed[w.at] = w.live
		case !w.fed && taken[w.at]:
			c.words[w.at] = w.live
		}
	}
	return made
}

// emit keeps a command read, up to as many as are.
func (l *lexer) emit(c shellCommand) {
	if len(c.words) > 0 && oneOf(c.words[0], "cd pushd popd") {
		l.r.place++
		l.r.moved = true
	}
	if c.away = c.away || l.away; l.r.readBefore(c) {
		return
	}
	if len(l.r.commands) == shellCommands {
		l.r.stop()
		return
	}
	c.begins, l.r.began = l.r.began, 0
	l.r.commands = append(l.r.commands, c)
	l.startsOf(c)
}

// sub reads a script that runs inside the line, a level deeper, in a subshell
// of the command it is part of. s came out of what was already read, the piece
// of the line that in is, with something filled into it where composed says so.
func (l *lexer) sub(s string, in span, away, composed bool) {
	k := l.under(s, in, away)
	k.composed = composed
	l.script(k)
}

// under is what reads such a script, before it does.
func (l *lexer) under(s string, in span, away bool) *lexer {
	return &lexer{t: &text{s: s, counted: len(s), in: &in}, level: l.level + l.parens + 1, away: away}
}

// script reads the text of in, which the one being read hands a shell.
func (l *lexer) script(in *lexer) {
	if l.depth >= shellDepth && !in.function {
		l.r.partial = l.r.partial || strings.TrimSpace(in.t.s) != ""
		return
	}
	in.r, in.depth, in.nesting, in.composed = l.r, l.depth+1, l.nesting+1, l.composed || in.composed
	if in.function {
		in.depth--
	}
	if in.vars == nil {
		in.vars = &variables{around: l.vars}
	}
	if of := in.vars.of; of == nil {
		in.vars.of = in
	} else {
		in.outer, in.vars.of = of, in
		defer func() { in.vars.of = of }()
	}
	in.r.begin(in.level)
	for _, dir := range in.goes {
		in.emit(shellCommand{words: []string{"cd", "--", dir}, level: in.level, at: in.t.at(0, 0)})
	}
	in.read(0)
}

// hereDoc is a here-document a line opened: what ends it, whether its lines
// may be indented, whether its delimiter was quoted, which keeps the shell
// from expanding anything in it, and what the command it feeds, the piece of the
// line that at is, makes of it.
type hereDoc struct {
	delimiter         string
	indented, literal bool
	placed            bool
	reader            reader
	level             int
	at                span
	// files are those that its body is written to, by the last part of their paths, and
	// since how many had run by then.
	files []string
	since int
}

// bodies reads the here-documents opened on the line that ended before i, and
// is where the last one ends. A body is data, and passed over: what counts of
// it is what the shell runs or expands in it before the program sees it. One
// that is a shell's script is read as the script of a sh -c is, and one that
// is the code of an interpreter as the argument it would have been.
func (l *lexer) bodies(i int) int {
	docs := l.docs
	l.docs = nil
	l.line++
	for _, d := range docs {
		body, next, ends := hereBody(l.t.s, i, d, l.closes)
		t := &text{s: body, counted: min(max(l.t.counted-i, 0), len(body)), in: &d.at}
		switch d.reader.input {
		case inputScript:
			if !d.literal {
				t.s = pouredOut(body)
			}
			uses := l.r.uses
			l.script(&lexer{t: t, level: d.level + 1, away: l.away || d.reader.away, composed: !d.literal, poured: !d.literal, pouredAway: l.away, vars: l.newShell()})
			l.r.partial = l.r.partial || d.reader.given && l.r.uses > uses
		case inputProgram:
			s := l.r.within(t)
			l.r.count(t, len(s))
			l.r.partial = l.r.partial || len(s) < len(body)
			code := []string{s}
			if !d.literal {
				code = l.pouredInto(s)
			}
			l.emit(shellCommand{words: []string{d.reader.program}, code: code, level: d.level + 1, at: d.at, away: d.reader.away})
		default:
			l.r.partial = l.r.partial || !ends
		}
		made := !d.literal && d.reader.input != inputScript && l.expansions(t, d.level)
		l.r.partial = l.r.partial || made && d.reader.input == inputProgram
		l.bodyOf(d, fileText{text: body, known: ends, poured: !d.literal, made: made})
		l.t.counted = max(l.t.counted, next)
		i = next
	}
	return i
}

// expansions reads what a shell expands in the body of a here-document: the
// substitutions it runs, and a variable named for a credential. made says that there is
// nothing in it but that, or that some of it came from outside.
func (l *lexer) expansions(t *text, level int) (made bool) {
	in := &lexer{r: l.r, t: t, depth: l.depth, nesting: l.nesting, level: level, away: l.away, vars: l.vars}
	written := false
	for i := 0; ; {
		rest := t.s[min(i, len(t.s)):]
		j := strings.IndexAny(rest, "\\$`")
		written = written || strings.TrimSpace(rest[:max(j, 0)]) != "" || j < 0 && strings.TrimSpace(rest) != ""
		if j < 0 {
			break
		}
		i += j
		t.counted = max(t.counted, i)
		s := l.r.within(t)
		if i >= len(s) {
			l.r.partial = true
			break
		}
		switch next := at(s, i+1); {
		case s[i] == '\\':
			i += 2
			written = true
		case s[i] == '`' || next == '(' || next == '{':
			_, i = in.expand(s, i, true)
			l.r.count(t, i)
		default:
			in.expands(s[i+1:])
			name := variableName(s[i+1:])
			text, known := in.given(name)
			held, _ := in.shell().find(name)
			made := !known || slices.ContainsFunc(held.values, func(v value) bool { return wholly(v.text) })
			in.filled = in.filled || name != "" && made
			written = written || name == "" || !made && text != ""
			i += 1 + len(name)
		}
	}
	if in.live != "" {
		l.emit(shellCommand{fed: []string{in.live}, level: level, at: t.at(0, len(t.s))})
	}
	return in.filled && !written || in.fetched
}

// hereBody is the body of the here-document d, whose first line starts at i,
// where what follows it starts, and whether anything ends it: when nothing
// does, it is the rest of s, as a shell has it. Inside a substitution the line
// that ends it may close that too (EOF)), which bash takes.
//
// Where the shell expands the body, a line that ends in a \ is joined to the
// next before the end is looked for: the end may be written over two lines, and
// a line that looks like it may be the rest of the one before.
func hereBody(s string, i int, d hereDoc, closes bool) (body string, next int, ends bool) {
	// first is where the line being joined starts, left what it leaves of the
	// delimiter to be met, and met whether it is the start of it so far.
	first, left, met := i, d.delimiter, true
	for start := i; start < len(s); {
		end := len(s)
		if nl := strings.IndexByte(s[start:], '\n'); nl >= 0 {
			end = start + nl
		}
		line := s[start:end]
		if d.indented && left == d.delimiter {
			line = strings.TrimLeft(line, "\t")
		}
		joined := !d.literal && end < len(s) && (len(line)-len(strings.TrimRight(line, `\`)))%2 == 1
		if joined {
			line = line[:len(line)-1]
		}
		switch {
		case !met:
		case joined:
			left, met = strings.CutPrefix(left, line)
		case line == left:
			return s[i:first], min(end+1, len(s)), true
		case closes && strings.HasPrefix(line, left) && at(line, len(left)) == ')':
			return s[i:first], end - len(line) + len(left), true
		}
		start = end + 1
		if !joined {
			first, left, met = start, d.delimiter, true
		}
	}
	return s[min(i, len(s)):], len(s), false
}

// keyword is a word that opens or closes a compound command rather than
// naming a program: what follows it is the command.
func keyword(w string) bool {
	switch w {
	case "if", "then", "else", "elif", "fi", "do", "done", "while", "until", "coproc", "!", "{", "}":
		return true
	}
	return false
}

// backtick is where the backquote that closes the substitution from i is.
func backtick(s string, i int) int {
	for ; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '`':
			return i
		}
	}
	return len(s)
}

// saysText is whether the program words run says the text it is given, or
// keeps it, and does nothing by what the text holds: many lines of it are a
// message.
func saysText(words []string) bool {
	if len(words) == 0 {
		return false
	}
	switch programName(words[0]) {
	case "echo", "printf", "git", "gh", "glab":
		return true
	}
	return false
}

// inputKind is what a command makes of its standard input.
type inputKind uint8

const (
	// inputData is read, kept or sent, and not run.
	inputData inputKind = iota
	// inputScript is a shell's script, as the argument of its -c is.
	inputScript
	// inputProgram is the code of a language's interpreter, as the argument of
	// `python -c` is.
	inputProgram
)

// reader is what reads a command's standard input: what it makes of it, the
// interpreter that it is, and whether it runs somewhere else. given is a shell that has
// arguments for the script it reads there, which are not read with it.
type reader struct {
	input       inputKind
	program     string
	away, given bool
}

// readerOf is what reads the standard input of the command that words run: the
// program, or the one that it runs (onward), in a container or on another machine
// too, each of which may do the same.
func (l *lexer) readerOf(words []string) (r reader) {
	for range programHops {
		if len(words) == 0 {
			return reader{}
		}
		name := programName(words[0])
		if startsShell(words) || oneOf(name, "source .") && standardInput(wordAt(words, 1)) {
			if how, _, ok := runningOf(words); ok && how.away {
				r.away = true
			}
			r.input = inputScript
			return r
		}
		if isShell(name) {
			if readsScript(words) {
				_, i := shellArgs(words)
				r.input, r.given = inputScript, i+1 < len(words)
				return r
			}
			return reader{}
		}
		if interprets(name) {
			if in, from := languageIn(words); in.readsCode(words[from:]) {
				r.input, r.program = inputProgram, words[0]
				return r
			}
			if _, ok := moduleRun(words); !ok {
				return reader{}
			}
		}
		if name == "at" && !told(words[1:], "flcdrV", "qt") || name == "batch" || oneOf(name, "parallel sem") && len(skipFlags(words[1:], parallelValued...)) == 0 {
			// Each line of it is a command, for later or for all at once.
			r.input = inputScript
			return r
		}
		if slices.ContainsFunc(filesRun(words), func(f ranFile) bool { return f.name == "-" || standardInput(f.name) }) {
			r.input, r.program = inputProgram, words[0]
			return r
		}
		if name == "ssh" {
			// The host, then the command run there: with none, its shell.
			remote := sshCommand(words[1:])
			if remote == nil {
				return reader{}
			}
			if r.away = true; len(remote) == 0 {
				r.input = inputScript
				return r
			}
			words = strings.Fields(strings.Join(remote, " "))
		} else {
			runs, _ := onward(words)
			if len(runs) == 0 {
				return reader{}
			}
			run := func(c carried) []string {
				if len(c.before) == 0 {
					return words[c.at.from:c.at.to]
				}
				return slices.Concat(c.before, words[c.at.from:c.at.to])
			}
			// Each of several is given all of it.
			for ; len(runs) > 1; runs = runs[1:] {
				if runs[0].guess {
					if l.r.guesses == 0 {
						continue // such a command is said to be read in part as it is
					}
					l.r.guesses--
				}
				one, _ := programOf(run(runs[0]))
				if of := l.readerOf(one); of.input != inputData {
					of.away = of.away || r.away
					return of
				}
			}
			r.away, words = r.away || runs[0].away, run(runs[0])
		}
		words, _ = programOf(words)
	}
	return reader{}
}

// sshCommand is what args, an ssh's, run on the host they name, empty for its
// shell and nil where they name none. ssh reads its flags after the host too, up to
// the command.
func sshCommand(args []string) []string {
	remote := skipFlags(args, sshValued...)
	if len(remote) == 0 {
		return nil
	}
	return remote[len(remote)-len(skipFlags(remote[1:], sshValued...)):]
}

var sshValued = []string{"-B", "-b", "-c", "-D", "-E", "-e", "-F", "-I", "-i", "-J", "-L", "-l", "-m", "-O", "-o", "-P",
	"-p", "-Q", "-R", "-S", "-W", "-w"}

func isShell(name string) bool {
	return oneOf(name, "sh bash zsh dash ksh ash mksh yash fish csh tcsh rbash ksh93 oksh osh oil ysh nu elvish xonsh")
}

// startsShell is whether words run a program that starts the shell of a user, where
// it is given no command to run as them: sudo -i, su ada.
func startsShell(words []string) bool {
	args := words[1:]
	name := programName(words[0])
	if oneOf(name, "sudo doas") {
		return len(skipFlags(args, valuedBy(name)...)) == 0 && flagged(args, "is", "--login", "--shell")
	}
	how, found, ok := runningOf(words)
	if !ok || found.command > 0 || len(found.scripts) > 0 {
		return false
	}
	if oneOf(name, "su runuser") && how.words == noCommand {
		who := positionals(args, strings.Fields(how.valued)...)
		who = slices.DeleteFunc(who, func(w string) bool { return w == "-" })
		return len(who) <= 1
	}
	return how.shell
}

// standardInput is whether w is the name of the file that a program's standard input
// is to it.
func standardInput(w string) bool { return oneOf(w, "/dev/stdin /dev/fd/0 /proc/self/fd/0") }

// readsScript is whether words run a shell on the script its standard input
// holds: one given no script and no file to run.
func readsScript(words []string) bool {
	from, i := shellArgs(words)
	return isShell(programName(words[0])) && (from == fromInput || from == fromFile && standardInput(words[1+i]))
}

// scriptFrom is where a shell has the script that it runs from.
type scriptFrom uint8

const (
	// fromInput is its standard input.
	fromInput scriptFrom = iota
	// fromWord is one of its arguments, as its -c says.
	fromWord
	// fromFile is a file, which one of its arguments names.
	fromFile
	// fromNone is a shell that runs none: asked whether a script is one (-n), it
	// reads it from any of these, and does nothing it says.
	fromNone
)

// shellArgs reads the arguments that words start a shell with: where it has its script
// from, and which of them that is, where it is one. A -c with nothing after it says
// one past the last. For its standard input it is the first of its arguments.
//
// A group of flags is read letter by letter, as every shell has it. An o in one
// takes the next word for the option it names, wherever in the group it is
// (-euo pipefail), as bash's O does; a c or an s takes none, and says what the
// first word past the flags is: `bash -c -e 'make'` runs make.
func shellArgs(words []string) (from scriptFrom, i int) {
	args, given, stdin, checks := words[1:], false, false, false
	if how, found, ok := runningOf(words); ok {
		// One that is no sh, and has flags of its own.
		rest := skipFlags(args, strings.Fields(how.valued+" "+how.scripts)...)
		switch {
		case how.asked != "" && len(found.scripts) > 0:
			return fromWord, found.scripts[0].at.from - 1
		case how.asked != "":
			return fromWord, len(args)
		case flagged(args, "n", "--no-execute"):
			return fromNone, 0
		case len(rest) == 0:
			return fromInput, 0
		}
		return fromFile, len(args) - len(rest)
	}
flags:
	for ; i < len(args); i++ {
		w := args[i]
		switch {
		case w == "-" || w == "--":
			i++
			break flags
		case w == "--rcfile" || w == "--init-file" || w == "--emulate":
			i++
		case strings.HasPrefix(w, "--"):
		case w == "" || w[0] != '-' && w[0] != '+':
			break flags
		default:
			given = given || strings.Contains(w, "c")
			stdin = stdin || strings.Contains(w, "s")
			options := strings.Count(w, "o") + strings.Count(w, "O")
			checks = checks || w[0] == '-' && (strings.Contains(w, "n") || options > 0 && wordAt(args, i+1) == "noexec")
			i += options
		}
	}
	switch {
	case checks:
		return fromNone, 0
	case given:
		return fromWord, i
	case stdin || i >= len(args):
		return fromInput, i
	}
	return fromFile, i
}

// scriptsOf are the scripts that the words of a command, from its program on
// (programOf), hand a shell to run, now or later, and which of the words they
// are in: sh -c's, eval's, the one trap keeps for a signal and alias under a name, the
// command sops runs with a file's secrets, the one ssh hands the shell of another
// machine, and what the table of programs says of any other (runnings).
func scriptsOf(words []string) (scripts []script) {
	if len(words) == 0 {
		return nil
	}
	if _, found, ok := runningOf(words); ok {
		scripts = found.scripts
	}
	args, from, to := words[1:], 0, 0
	name := programName(words[0])
	switch {
	case isShell(name) && len(scripts) == 0:
		if has, i := shellArgs(words); has == fromWord {
			from, to = i+1, i+2
		}
	case name == "eval":
		from, to = len(words)-len(pastDashes(args)), len(words)
	case oneOf(name, "parallel sem"):
		from, to = len(words)-len(skipFlags(args, parallelValued...)), len(words)
		// Past a ::: are what it runs the command for, each in turn.
		if i := slices.IndexFunc(words, func(w string) bool { return strings.HasPrefix(w, ":::") }); i >= 0 {
			to = i
		}
	case name == "ssh":
		// What follows the host is one text for the shell there.
		from, to = len(words)-len(sshCommand(args)), len(words)
	case name == "trap":
		// With a signal alone it is put back to what it was.
		if rest := pastDashes(args); len(rest) > 1 && rest[0] != "-" {
			from = len(words) - len(rest)
			to = from + 1
		}
	case name == "alias":
		for i, a := range args {
			if _, text, ok := strings.Cut(a, "="); ok {
				scripts = append(scripts, script{text: text, at: span{i + 1, i + 2}})
			}
		}
	case name == "sops":
		if at, _ := sopsScript(words); at > 0 {
			from, to = at, at+1
		}
	}
	if from >= to || to > len(words) {
		return scripts
	}
	return append(scripts, script{text: strings.Join(words[from:to], " "), at: span{from, to}, away: name == "ssh"})
}

var parallelValued = []string{"-j", "--jobs", "-n", "--max-args", "-N", "-L", "-I", "-a", "--arg-file", "-d", "--delimiter",
	"--colsep", "-C", "-P", "--max-procs", "--delay", "--timeout", "--retries", "--joblog", "--results", "--halt", "-S", "--sshlogin", "--env", "--workdir"}

// pastDashes is args without the -- that ends the flags of a command that has
// none.
func pastDashes(args []string) []string {
	if len(args) > 0 && args[0] == "--" {
		return args[1:]
	}
	return args
}

// programOf is a command's words from its program on: past the variables
// assigned for it and the programs that only run it (runnings: sudo, env, uv
// run). Secret, when one of those hands the program a store's secrets in its
// environment, or when env is run to print the environment. An env given a text to
// split stays the program: its words are not these (carries). So does one that is
// given none to run: a sudo that starts a shell (startsShell), a mise with no --.
func programOf(words []string) ([]string, Reach) {
	var r Reach
	for range programHops {
		for len(words) > 0 && assignment(words[0]) {
			words = words[1:]
		}
		if len(words) == 0 {
			return nil, r
		}
		name := programName(words[0])
		if how, found, ok := runningOf(words); ok && (how.words == aCommand || how.words == aLine) && !how.stays && !how.away {
			if name == "env" {
				if _, _, split := envSplits(words[1:]); split {
					return words, r
				}
			}
			rest := words[len(words):]
			if found.command > 0 {
				rest = words[found.command:]
			}
			for name == "env" && len(rest) > 0 && assignment(rest[0]) {
				rest = rest[1:]
			}
			switch {
			case len(rest) == 0 && name == "env":
				return nil, r | Secret
			case len(rest) == 0:
				return words, r
			}
			words = rest
			continue
		}
		if rest, ok := injected(words); ok {
			r |= Secret
			if len(rest) == len(words) {
				// sops, whose command is a script it hands a shell (scriptsOf).
				return words, r
			}
			words = rest
			continue
		}
		return words, r
	}
	return words, r
}

// programHops is how many programs that only run another are looked past:
// each looks through the words after it, and nobody chains more. A command behind
// more is said not to have been read (deeper).
const programHops = 32

// deeper is whether words, a command's from its program on with before others in front
// of them, begin with one more program that only runs another, which was not looked past.
func deeper(words []string, before int) bool {
	if before < programHops {
		return false
	}
	rest, _ := programOf(words)
	return len(rest) < len(words)
}

// assignment is a word that sets a variable, or an element of an array, for the
// command after it.
func assignment(w string) bool {
	eq := strings.IndexByte(w, '=')
	if eq <= 0 {
		return false
	}
	name := strings.TrimSuffix(w[:eq], "+")
	if array, _, ok := element(w); ok {
		name = array
	}
	for i, c := range name {
		if c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return name != ""
}

// injected is the command a secrets manager runs with its secrets in the
// environment (doppler run -- npm start), and whether words are one: words
// whole for sops, whose command is a script.
func injected(words []string) ([]string, bool) {
	if len(words) < 2 {
		return nil, false
	}
	var rest []string
	ok, named := true, false // named: a profile, a service or a namespace comes before the command
	switch programName(words[0]) {
	case "doppler", "op", "infisical", "dotenvx", "teller":
		rest, ok = after(words, "run")
	case "aws-vault", "chamber":
		rest, ok = after(words, "exec")
		named = true
	case "rta":
		return handover.Command(words[1:])
	case "sops":
		// Its command is a script of its own: sops stays the program, and
		// scriptsOf reads what it runs.
		_, ok = sopsScript(words)
		return words, ok
	case "envchain":
		rest, named = words[1:], true
	case "dotenv":
		rest = words[1:]
	default:
		return nil, false
	}
	if !ok {
		return nil, false
	}
	if i := slices.Index(rest, "--"); i >= 0 {
		return rest[i+1:], true
	}
	rest = skipFlags(rest, "-e", "-c", "-f", "--env-file", "--config", "--project")
	if named && len(rest) > 0 {
		rest = rest[1:]
	}
	return rest, true
}

// after is what follows sub, a program's subcommand, in its words, and false where
// they run another. A flag of the program's own can come first (doppler --silent
// run), with a value that nothing here knows it takes: the word after a flag is
// passed over with it.
func after(words []string, sub string) ([]string, bool) {
	for i := 1; i < len(words); i++ {
		switch w := words[i]; {
		case w == sub:
			return words[i+1:], true
		case w == "--", !strings.HasPrefix(w, "-") && !strings.HasPrefix(words[i-1], "-"):
			return nil, false
		}
	}
	return nil, false
}

// sopsScript is where the script is that sops hands the decrypted file to.
func sopsScript(words []string) (at int, ok bool) {
	rest, ok := after(words, "exec-env")
	if !ok {
		rest, ok = after(words, "exec-file")
	}
	if !ok {
		return 0, false
	}
	if pos := positionals(rest); len(pos) > 1 {
		return len(words) - len(rest) + slices.Index(rest, pos[1]), true
	}
	return 0, true
}

// positionals are a command's arguments that are neither flags nor the values
// of the flags in valued, which take the word after them.
func positionals(args []string, valued ...string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return append(out, args[i+1:]...)
		case len(a) > 1 && a[0] == '-':
			if takesNext(a, valued) {
				i++
			}
		default:
			out = append(out, a)
		}
	}
	return out
}

// skipFlags is words from the first that is neither a flag nor the value of
// one in valued.
func skipFlags(words []string, valued ...string) []string {
	for i := 0; i < len(words); i++ {
		w := words[i]
		switch {
		case w == "--":
			return words[i+1:]
		case len(w) > 1 && w[0] == '-':
			if takesNext(w, valued) {
				i++
			}
		default:
			return words[i:]
		}
	}
	return nil
}

// takesNext is whether w, a flag or a group of short ones, takes the word after it
// for its value, as valued says of the flag or of the group's last letter.
func takesNext(w string, valued []string) bool {
	return len(w) > 1 && !strings.Contains(w, "=") && (slices.Contains(valued, w) || valuedLetter(w, valued) == len(w)-1)
}

// valuedLetter is where in w, a group of short flags, the first is that valued says
// takes a value, and 0 where none does. What is left of w after it is that value.
func valuedLetter(w string, valued []string) int {
	if len(w) < 2 || w[0] != '-' || w[1] == '-' {
		return 0
	}
	for i := 1; i < min(len(w), longestGroup); i++ {
		if slices.ContainsFunc(valued, func(v string) bool { return len(v) == 2 && v[1] == w[i] }) {
			return i
		}
	}
	return 0
}

// longestGroup is how much of a group of short flags is read: more than there are
// letters to put in one.
const longestGroup = 64
