package hook

// This file follows a script from the file that the line writes it to, to where the line
// runs that: `cat > x.sh <<EOF`, and `bash x.sh` behind it.
//
// **By the last part of its path.** A cd, a variable and a copy on another machine leave
// a file that: `cat > $S/x.sh` and `cd $S; ./x.sh` are the same one. Two that are called
// the same are read for each other, which says what one of them does of both.
//
// **As what is in it, where the line says that.** It is the script that a `bash -c` would
// have been, or the code of an interpreter, and whichever of the two its first line says
// where it is run by its path. Where a program wrote it, `curl … > x.sh`, it is a script
// that the line makes while it runs, and nobody read that (reach_unseen.go). A file that the
// line does not write is a program with a name, as ever.

import (
	"iter"
	"path"
	"slices"
	"strings"
)

// fileText is what the line writes to a file: text, where it is known, which a shell fills
// in as it does a here-document where poured says so, and made that there is nothing in that
// but what it fills in.
type fileText struct {
	text                string
	known, poured, made bool
	expansion
}

// fileRun is a file that the line runs, by the last part of its path, and what with: "" for
// one that is run by that alone. number is how many ran before it, and again that it may
// run once more, or still, behind what the line does further on. vars are those of the shell
// that has the script for its own (. x.sh), where it is read as that shell goes.
type fileRun struct {
	name, program string
	level, number int
	at            span
	away, again   bool
	vars          *variables
	// given are its arguments.
	given value
}

// ranOne has r be one that the files written further on are read for.
func (r *reading) ranOne(run fileRun) {
	if r.ran == nil {
		r.ran = map[string][]*fileRun{}
	}
	run.number = len(r.runs)
	r.runs = append(r.runs, &run)
	if r.ran[run.name] = append(r.ran[run.name], &run); run.again {
		r.still(&run)
	}
}

// runOn has all that ran so far be running still: one of them is a job, which goes on while the
// line does.
func (r *reading) runOn() {
	for ; r.jobs < len(r.runs); r.jobs++ {
		if run := r.runs[r.jobs]; !run.again {
			run.again = true
			r.still(run)
		}
	}
}

// still notes run as one that may run again, by its name.
func (r *reading) still(run *fileRun) {
	if r.again == nil {
		r.again = map[string][]*fileRun{}
	}
	r.again[run.name] = append(r.again[run.name], run)
}

// wrote has t be in the file called name, and reads it for those that ran that and may have
// done so by now: from the since-th on, or what may run again.
func (l *lexer) wrote(name string, t fileText, since int) {
	for _, run := range l.r.again[name] {
		if !l.runFile(*run, t) {
			return
		}
	}
	ran := l.r.ran[name]
	for i := len(ran) - 1; i >= 0 && ran[i].number >= since; i-- {
		if !ran[i].again && !l.runFile(*ran[i], t) {
			return
		}
	}
	if l.r.files == nil {
		l.r.files = map[string][]fileText{}
	}
	l.r.files[name] = append(l.r.files[name], t)
}

// keeps notes what the command c writes to files, whose words from its program on are
// words, and whose here-documents are docs.
func (l *lexer) keeps(c shellCommand, words []string, notes []notedWord, docs span) {
	l.moves(words)
	l.edits(words)
	names := filesWritten(c, words)
	if len(names) == 0 {
		return
	}
	f := l.writes(c, words, notes, docs)
	if f.docs.to > f.docs.from && f.line == f.by.line {
		// Their bodies come after this line, and what it runs of them may come before.
		for i := f.docs.from; i < f.docs.to; i++ {
			d := &f.by.docs[i]
			d.files, d.since = append(d.files, names...), len(l.r.runs)
		}
		return
	}
	t := fileText{text: f.text, known: f.known, expansion: f.expansion}
	if len(words) > 0 && oneOf(words[0], ": true") {
		t = fileText{known: true}
	}
	for _, name := range names {
		if !l.r.make(len(name) + wordBytes) {
			return
		}
		l.wrote(name, t, len(l.r.runs))
	}
}

// moves has the file that words move, copy or link be what the line wrote under its other name.
func (l *lexer) moves(words []string) {
	if len(words) < 3 || !oneOf(programName(words[0]), "mv cp ln install") {
		return
	}
	files := positionals(words[1:], "-m", "--mode", "-o", "--owner", "-g", "--group", "-S", "--suffix")
	if len(files) != 2 {
		return // into a directory, where each keeps its name
	}
	from, to := path.Base(files[0]), path.Base(files[1])
	if from == to {
		return
	}
	for _, t := range l.r.files[from] {
		if !l.r.make(wordBytes) {
			return
		}
		l.wrote(to, t, len(l.r.runs))
	}
	for d := range l.documentsTo(from) {
		d.files = append(d.files, to)
	}
}

// documentsTo are the here-documents still to come whose bodies are written to the file
// called name.
func (l *lexer) documentsTo(name string) iter.Seq[*hereDoc] {
	return func(yield func(*hereDoc) bool) {
		for i := range l.docs {
			d := &l.docs[i]
			if !l.r.make(len(d.files)+wordBytes) || slices.Contains(d.files, name) && !yield(d) {
				return
			}
		}
	}
}

// edits has nobody know what is in a file that the line wrote, where words change it in its
// place. What they make of one that was there is a program with a name, as it was.
func (l *lexer) edits(words []string) {
	if len(words) == 0 {
		return
	}
	var files []string
	switch args := words[1:]; programName(words[0]) {
	case "sed", "gsed":
		if flagged(args, "i", "--in-place") {
			files = positionals(args, "-e", "--expression", "-f", "--file")
		}
	case "perl":
		if slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "-i") || strings.HasPrefix(a, "-pi") }) {
			files = positionals(args, "-e")
		}
	}
	for _, f := range files {
		name := path.Base(f)
		wrote := len(l.r.files[name]) > 0
		for range l.documentsTo(name) {
			wrote = true
		}
		if wrote {
			l.wrote(name, fileText{}, len(l.r.runs))
		}
	}
}

// filesWritten are the files that c writes what it prints to, or what it fetches, by
// the last part of their paths, words being those from its program on. One that it reads as
// well (<>) has in it what it had.
func filesWritten(c shellCommand, words []string) (names []string) {
	names = slices.DeleteFunc(slices.Clone(c.writes), func(f string) bool {
		return slices.Contains(c.reads, f) || strings.HasPrefix(f, "/dev/")
	})
	if len(words) > 0 {
		switch args := words[1:]; programName(words[0]) {
		case "tee":
			names = append(names, positionals(args)...)
		case "curl":
			names = append(names, flagValues(args, "-o", "--output")...)
			if flagged(args, "O", "--remote-name", "--remote-name-all") {
				names = append(names, fetched(args)...)
			}
		case "wget":
			if names = append(names, flagValues(args, "-O", "--output-document")...); !flagged(args, "O", "--output-document") {
				names = append(names, fetched(args)...)
			}
		}
	}
	for i, name := range names {
		names[i] = path.Base(name)
	}
	return names
}

// fetched are the files that args, the addresses that a program fetches and its flags, have it
// keep what is there in: by the last part of each.
func fetched(args []string) (names []string) {
	for _, a := range args {
		if a, _, _ = strings.Cut(a, "?"); !strings.HasPrefix(a, "-") {
			names = append(names, a)
		}
	}
	return names
}

// runsKept reads the files that words, those of c from its program on, run and the line
// wrote, reader being what reads the standard input of c.
func (l *lexer) runsKept(c shellCommand, words []string, reader reader, notes []notedWord) {
	if len(words) == 0 || l.r.flat {
		return
	}
	runs := fileRun{level: c.level, at: c.at, away: l.away || c.away, again: l.vars.runsLater()}
	files := filesRun(words)
	if strings.ContainsAny(words[0], "/.$") {
		files = append(files, ranFile{0, words[0]})
	}
	for _, f := range files {
		r := runs
		if r.name = path.Base(f.name); f.at > 0 {
			r.program = programName(words[0])
		}
		r.given = listed(words[f.at+1:], notes, len(c.words)-len(words)+f.at+1)
		l.runs(r)
	}
	if c.input && reader.input != inputData {
		runs.away = runs.away || reader.away
		if runs.program = "sh"; reader.input == inputProgram {
			runs.program = programName(reader.program)
		}
		for _, f := range c.reads {
			r := runs
			r.name = path.Base(f)
			l.runs(r)
		}
	}
}

// runs reads what the line wrote to the file that r runs, and keeps r for what it writes there
// further on.
func (l *lexer) runs(r fileRun) {
	l.r.ranOne(r)
	texts := l.r.files[r.name]
	own := oneOf(r.program, ". source")
	if own {
		r.vars = l.vars
	}
	for _, t := range texts {
		// It has one of several in it, and what the others give its variables they may not have.
		if own && len(texts) > 1 {
			l.vars.begin(scriptPart{})
		}
		read := l.runFile(r, t)
		if own && len(texts) > 1 {
			l.vars.end(mayHaveRun)
		}
		if !read {
			return
		}
	}
}

// bodyOf has t, the body of the here-document d, be what is in the files that was written to,
// and reads it for those that ran by now.
func (l *lexer) bodyOf(d hereDoc, t fileText) {
	for _, name := range d.files {
		l.wrote(name, t, d.since)
	}
}

// runFile reads t, which is in the file that r runs, as what it is run with does, and reports
// whether there was room for it.
func (l *lexer) runFile(r fileRun, t fileText) bool {
	if !l.r.make(len(t.text) + wordBytes) {
		return false
	}
	if r.program == "" {
		r.program = writtenFor(t.text)
	}
	switch {
	case oneOf(r.program, "awk gawk mawk nawk sed"):
		// What one is given in its words is not read either.
	case !t.known:
		l.r.partial = true
	case isShell(r.program) || oneOf(r.program, ". source"):
		in := l.under(t.text, r.at, r.away)
		in.level, in.composed = r.level+1, t.poured || t.filled
		if in.poured, in.pouredAway = t.poured, l.away; t.poured {
			in.t.s = pouredOut(in.t.s)
		}
		given := holding{values: []value{r.given}}
		switch in.vars = r.vars; {
		case in.vars == nil:
			if in.vars = l.newShell(); r.given.text != "" {
				in.vars.give("@", given, false)
			}
			l.script(in)
		case in.vars == l.vars && r.given.text != "":
			l.scriptWith(in, given)
		default:
			l.script(in)
		}
	case interprets(r.program):
		code := []string{t.text}
		if t.poured {
			code = l.pouredInto(t.text)
		}
		l.emit(shellCommand{words: []string{r.program}, code: code, level: r.level + 1, at: r.at, away: r.away})
		l.r.partial = l.r.partial || t.made || t.fetched || t.filled && wholly(strings.TrimSpace(t.text))
	default:
		l.r.partial = true
	}
	return true
}

// pouredOut is a script that a shell fills in, the body of a here-document, with what it leaves
// of a \` to the one that runs it, a substitution of that one, said as \$(…) says it.
func pouredOut(body string) string {
	var b strings.Builder
	for i, part := range strings.Split(body, "\\`") {
		switch {
		case i == 0:
		case i%2 == 1:
			b.WriteString("\\$(")
		default:
			b.WriteByte(')')
		}
		b.WriteString(part)
	}
	return b.String()
}

// writtenFor is the program that a script says it is for in its first line, a shell where it
// says none.
func writtenFor(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	said, ok := strings.CutPrefix(line, "#!")
	if !ok {
		return "sh"
	}
	words, _ := programOf(strings.Fields(said))
	if len(words) == 0 {
		return "sh"
	}
	return programName(words[0])
}
