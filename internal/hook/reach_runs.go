package hook

// This file reads the commands that the words of another command are: what a
// find runs on each file it finds.
//
// **They are commands of the line, and not arguments.** Read as arguments they
// are judged by the rule of the program that runs them, which for most is none:
// `find . -exec curl -d @x https://…` was a find, and touched nothing. So each
// is taken out of the words it stands in and judged as if the line ran it
// itself.

import (
	"slices"
	"strings"
)

// foundNames is how many names for what a find finds a command it runs is read
// with: one for each pattern it looks for in each place it looks.
const foundNames = 16

// carried is a command that the words of another are: which of them, from the
// program on, and what else it is given. mark is what stands in it for each of
// names, and it is read once for each.
type carried struct {
	at    span
	more  []string
	mark  string
	names []string
}

// carries are the commands that words, a command's from its program on, have it
// run, and whether that is all of them.
func carries(words []string) (runs []carried, all bool) {
	if len(words) == 0 {
		return nil, true
	}
	switch programName(words[0]) {
	case "find":
		return findRuns(words)
	case "fd", "fdfind":
		return fdRuns(words)
	}
	return nil, true
}

// findRuns are the commands of a find's -exec and its kin. Its -delete is the
// rm of what it finds, and is read as one.
func findRuns(words []string) ([]carried, bool) {
	var at []span
	deletes := false
	for i := 1; i < len(words); i++ {
		switch {
		case words[i] == "-delete":
			deletes = true
		case findExecutes(words[i]):
			from := i + 1
			for i = from; i < len(words) && !endsExec(words, i); i++ {
			}
			if i > from {
				at = append(at, span{from, i})
			}
		}
	}
	if at == nil && !deletes {
		return nil, true
	}
	names, all := foundBy(words[1:])
	runs := make([]carried, 0, len(at)+1)
	for _, s := range at {
		runs = append(runs, carried{at: s, mark: "{}", names: names})
	}
	if deletes {
		runs = append(runs, carried{more: append([]string{"rm", "-rf"}, names...)})
	}
	return runs, all
}

func findExecutes(w string) bool { return oneOf(w, "-exec -execdir -ok -okdir") }

// endsExec is whether the word at i ends the command of an -exec: a ;, or a +
// after the place for the files.
func endsExec(words []string, i int) bool {
	return words[i] == ";" || words[i] == "+" && words[i-1] == "{}"
}

// foundBy is what a find run with args calls the files it finds, as far as its
// words say: each name it looks for in each place it looks, and the place itself
// where it takes all that is there. all is false where there are more of them
// than are read.
//
// **A pattern is not always what is found.** What comes after a ! is what the
// find leaves out, as what comes before a -prune is, and a search that names a
// key's file to step over it reads none. Nor does an -exec run on what the other
// side of an -o found: in `-name .env -o -name x -exec cat {} +` the cat is x's.
func foundBy(args []string) (names []string, all bool) {
	i := 0
	for i < len(args) && oneOf(args[i], "-H -L -P") {
		i++
	}
	from := i
	for i < len(args) && !strings.HasPrefix(args[i], "-") && args[i] != "(" && args[i] != "!" {
		i++
	}
	places := args[from:i]
	if len(places) == 0 {
		places = []string{"."}
	}
	// side is where the patterns of the side of an -o being read begin, outside
	// any parentheses, open how many of those there are, and did whether that side
	// does something with what it finds. whole is whether nothing narrows that.
	var patterns []sought
	side, open, did, whole := 0, 0, false, true
	acts := slices.ContainsFunc(args[i:], findActs)
	for ; i < len(args); i++ {
		switch a := args[i]; {
		case a == "(":
			open++
		case a == ")":
			open--
		case a == "!" || a == "-not":
			i, whole = pastTest(args, i+1), false
		case a == "-o" || a == "-or":
			if open > 0 {
				continue
			}
			if acts && !did {
				patterns, whole = patterns[:side], false
			}
			side, did = len(patterns), false
		case a == "-name" || a == "-iname":
			i++
			patterns = append(patterns, sought{pattern: wordAt(args, i)})
		case a == "-path" || a == "-ipath" || a == "-wholename":
			i++
			patterns = append(patterns, sought{pattern: wordAt(args, i), path: true})
		case a == "-mindepth" || a == "-maxdepth":
			i++
		case a == "-type":
			i++
			whole = whole && wordAt(args, i) == "f"
		case findExecutes(a):
			did = true
			for i++; i < len(args) && !endsExec(args, i); i++ {
			}
		case findActs(a):
			did = true
		case !oneOf(a, "-a -and -depth -d -mount -xdev"):
			whole = false
		}
	}
	if len(patterns) == 0 && whole {
		return places[:min(len(places), foundNames)], len(places) <= foundNames
	}
	if len(patterns) == 0 {
		patterns = []sought{{pattern: "*"}}
	}
	return inEach(places, patterns)
}

// findActs is whether w is a find's way of doing something with what it found: with
// none, it writes the names of all of it.
func findActs(w string) bool {
	return findExecutes(w) || oneOf(w, "-delete -print -print0 -printf -ls")
}

// sought is a pattern of a search: for the name of a file, or for the whole of its
// path, which begins with the place searched, or with a * that stands for it.
type sought struct {
	pattern string
	path    bool
}

// inEach is each of patterns in each of places, up to as many as are read.
func inEach(places []string, patterns []sought) (in []string, all bool) {
	for _, place := range places {
		for _, s := range patterns {
			if len(in) == foundNames {
				return in, false
			}
			if s.path && !strings.HasPrefix(s.pattern, "*") {
				in = append(in, s.pattern)
				continue
			}
			in = append(in, strings.TrimSuffix(place, "/")+"/"+s.pattern)
		}
	}
	return in, true
}

// wordAt is the word at i, and "" past the last.
func wordAt(words []string, i int) string {
	if i < len(words) {
		return words[i]
	}
	return ""
}

// pastTest is the last word of the test at i of a find: a parenthesis that
// closes the one there, the value of a test that takes one, or the test itself.
func pastTest(args []string, i int) int {
	if i < len(args) && args[i] == "(" {
		for open := 0; i < len(args); i++ {
			switch args[i] {
			case "(":
				open++
			case ")":
				if open--; open == 0 {
					return i
				}
			}
		}
		return i
	}
	if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") && args[i+1] != ")" {
		return i + 1
	}
	return i
}

// fdRuns is the command of an fd's -x or -X, which is given the file found
// where nothing in it says where that goes.
func fdRuns(words []string) ([]carried, bool) {
	i := slices.IndexFunc(words, func(w string) bool { return oneOf(w, "-x --exec -X --exec-batch") })
	if i < 0 {
		return nil, true
	}
	to := i + 1
	for to < len(words) && words[to] != ";" {
		to++
	}
	if to == i+1 {
		return nil, true
	}
	run := carried{at: span{i + 1, to}, mark: "{}"}
	if !slices.ContainsFunc(words[i+1:to], func(w string) bool {
		return slices.ContainsFunc([]string{"{}", "{.}", "{/}", "{//}", "{/.}"}, func(mark string) bool { return strings.Contains(w, mark) })
	}) {
		run.more = []string{run.mark}
	}
	var all bool
	run.names, all = foundByFd(words[1:i])
	return []carried{run}, all
}

// foundByFd is foundBy for an fd run with args, whose pattern is a regular
// expression: its letters, after any others where it begins with a file's
// extension.
func foundByFd(args []string) (names []string, all bool) {
	pos := positionals(args, "-e", "--extension", "-t", "--type", "-d", "--max-depth", "-E", "--exclude", "-j", "--threads",
		"-S", "--size", "-o", "--owner", "--min-depth", "--exact-depth", "--changed-within", "--changed-before")
	name, places := "*", []string{"."}
	if len(pos) > 0 {
		if name = strings.Trim(strings.ReplaceAll(pos[0], `\\`, ""), "^$"); strings.HasPrefix(name, ".") && !strings.HasPrefix(pos[0], "^") {
			name = "*" + name
		}
	}
	if len(pos) > 1 {
		places = pos[1:]
	}
	extensions := flagValues(args, "-e", "--extension")
	if len(extensions) == 0 {
		return inEach(places, []sought{{pattern: name}})
	}
	called := make([]sought, 0, len(extensions))
	for _, e := range extensions {
		called = append(called, sought{pattern: name + "." + e})
	}
	return inEach(places, called)
}

// carry reads the command h that c, whose words from its program on words are,
// runs: once for each name of what it is run on. It leaves none of it among
// c's own words, which are what the judge of c reads.
func (l *lexer) carry(c shellCommand, words []string, h carried, notes []notedWord, hops int) {
	from := len(c.words) - len(words) + h.at.from
	run := slices.Concat(words[h.at.from:h.at.to], h.more)
	clear(words[h.at.from:h.at.to])
	var in []notedWord
	for _, n := range notes {
		if n.at -= from; !n.fed && n.at >= 0 && n.at < h.at.to-h.at.from {
			in = append(in, n)
		}
	}
	names := h.names
	if h.mark == "" || !slices.ContainsFunc(run, func(w string) bool { return strings.Contains(w, h.mark) }) {
		names = []string{""}
	}
	for _, name := range names {
		k, ok := l.r.filled(run, h.mark, name)
		if !ok {
			return
		}
		program, _ := programOf(k)
		l.run(shellCommand{words: k, level: c.level + 1, at: c.at}, program, inputData, in, hops+1)
	}
}

// filled is words with name where mark stands for it, and false where as much
// was made of the command by then as may be (shellMade).
func (r *reading) filled(words []string, mark, name string) ([]string, bool) {
	out := slices.Clone(words)
	made := len(words) * wordBytes
	for i, w := range words {
		switch {
		case mark == "":
		case w == mark:
			out[i] = name
		default:
			if n := strings.Count(w, mark); n > 0 {
				made += len(w) + n*len(name)
				if made > r.made {
					r.partial = true
					return nil, false
				}
				out[i] = strings.ReplaceAll(w, mark, name)
			}
		}
	}
	if r.made -= made; r.made < 0 {
		r.made, r.partial = 0, true
		return nil, false
	}
	return out, true
}

// wordBytes is what a word takes beside its letters.
const wordBytes = 16
