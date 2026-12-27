package hook

// This file finds the commands that the code of an interpreter starts, a
// subprocess.run(["git", "push"]) or an execSync("git push"), and has each read as the
// command of a shell that it is.
//
// **Where the code says it.** The words of a list, a program with the list of its words and a
// text for a shell are said in strings. What stands among them is a word that nobody knows,
// as a variable of the shell's is, and what stands behind a word may be more of it or
// nothing: 'git push' + flags is read both ways. A call that is given a name alone, or one of
// two things, starts something that is not known at all.
//
// **By the name of the call.** A run or an exec is a function of many things, so one counts
// behind the module that starts programs, or where the code has that module.

import (
	"bytes"
	"iter"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/shellquote"
)

// lost stands in a word, or in a script, for what the code puts there.
const lost = "$()"

// starting is how a call that starts a command is told of it: script says that a shell reads
// its first argument and the rest is nothing of the command's, and otherwise it is given
// words, behind mode where it has one, or the text of a script alone. named is a call that
// is told the program, and what that is called again.
type starting struct{ script, mode, named bool }

// starters are the calls that start a command in some code: which there are for its language,
// and what the code calls the module that has them.
type starters struct {
	reads
	language   string
	python     bool
	javascript bool
	// open is a call without a bracket around what it is given, which its line ends, or what
	// says when it is made: system "a" if b.
	open bool
	imports
	// bare is whether the code has node's child_process, whose functions are called by their
	// own names as often as not.
	bare bool
	// requests is whether the code has a module that makes requests, and sessions whether it makes
	// something of its own to make them on.
	requests, sessions bool
}

func startersIn(code, language string) starters {
	s := starters{reads: readsOf(language), language: language, python: strings.HasPrefix(language, "python") || strings.HasPrefix(language, "pypy"),
		javascript: oneOf(language, "node nodejs tsx ts-node deno bun")}
	switch {
	case s.python:
		s.imports = importsOf(code)
		s.requests = s.request()
	case s.javascript:
		s.bare = strings.Contains(code, "child_process")
		s.imports = requiredIn(code)
	case language == "ruby":
		s.requests = strings.Contains(code, "Net::HTTP")
	}
	s.sessions = s.sessionsIn(code)
	return s
}

// of is how the call that the code has as name is told of a command, and whether it starts one.
func (s starters) of(name string) (how starting, ok bool) {
	for _, full := range s.names(name) {
		if how, ok = s.named(full); ok {
			break
		}
	}
	return how, ok
}

// named is what of says of a name in full.
func (s starters) named(name string) (how starting, ok bool) {
	in, last := "", name
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		in, last = name[:i], name[i+1:]
	}
	switch {
	case s.python && in == "os":
		switch {
		case oneOf(last, "system popen"):
			return starting{script: true}, true
		case strings.HasPrefix(last, "execl"), strings.HasPrefix(last, "execv"):
			return starting{named: true}, true
		case strings.HasPrefix(last, "spawnl"), strings.HasPrefix(last, "spawnv"):
			return starting{named: true, mode: true}, true
		}
	case s.python && in == "subprocess":
		return starting{script: oneOf(last, "getoutput getstatusoutput")}, oneOf(last, "run call check_call check_output Popen getoutput getstatusoutput")
	case s.python:
		return starting{script: last == "create_subprocess_shell"}, oneOf(name, "pty.spawn asyncio.create_subprocess_exec asyncio.create_subprocess_shell")
	case s.javascript:
		if oneOf(name, "Bun.spawn Bun.spawnSync Deno.Command execa execaSync") {
			return starting{}, true
		}
		if oneOf(name, "execaCommand execaCommandSync") {
			return starting{script: true}, true
		}
		// A pattern has an exec too.
		return starting{script: oneOf(last, "exec execSync")}, s.bare && (oneOf(last, "execSync execFile execFileSync spawn spawnSync") ||
			last == "exec" && (in == "" || in == "cp" || strings.HasPrefix(in, "child")))
	case oneOf(s.language, "ruby perl"):
		return starting{}, oneOf(name, "system exec spawn IO.popen Open3.popen2 Open3.popen2e Open3.popen3 Open3.capture2 Open3.capture2e Open3.capture3")
	case s.language == "php":
		return starting{script: true}, oneOf(name, "system exec shell_exec passthru popen proc_open")
	case s.language == "osascript":
		return starting{script: true}, name == "script"
	case oneOf(s.language, "lua luajit"):
		return starting{script: true}, oneOf(name, "os.execute io.popen")
	}
	return starting{}, false
}

// started is a command that some code starts, as the text of a script: "" where the code does
// not say it, and made where it puts something into the text of one. bare is the same where
// what it puts behind a word is nothing, and "" where it puts nothing there.
type started struct {
	script, bare string
	made         bool
}

// ofScript is what starts the text of a script.
func ofScript(text string) started {
	c := started{script: text, made: strings.Contains(text, lost)}
	if bare := withoutBehind(text); bare != text {
		c.bare = bare
	}
	return c
}

// withoutBehind is text without what the code puts right behind a word of it.
func withoutBehind(text string) string {
	parts := strings.Split(text, lost)
	var b strings.Builder
	for i, part := range parts {
		if b.WriteString(part); i < len(parts)-1 && (part == "" || variableName(part[len(part)-1:]) == "") {
			b.WriteString(lost)
		}
	}
	return b.String()
}

// startedIn hands f each command that code starts, and how much of that was read for it, until
// f has enough.
func startedIn(code, language string, f func(c started, read int) bool) {
	startersIn(code, language).startedIn(code, 0, f)
}

// filledDeep is how many strings that are filled in, each in what fills in the one around it,
// are looked into.
const filledDeep = 3

// startedIn is the same for a piece of the code, one that fills in a string deep in others.
// It reports whether f would have more.
func (s starters) startedIn(code string, deep int, f func(c started, read int) bool) bool {
	for i := 0; i < len(code); {
		text, next, what := s.at(code, i)
		if what == codeString {
			filled := s.filled(code, i)
			if s.runs(code, i) && !f(ofScript(s.said(text, filled, false)), len(text)) {
				return false
			}
			if filled && deep < filledDeep {
				for piece := range s.fills(text) {
					if !s.startedIn(piece, deep+1, f) {
						return false
					}
				}
			}
		}
		if what != codeItself {
			i = next
			continue
		}
		if text, after, ok := s.quotedRun(code, i); ok {
			if !f(ofScript(s.said(text, true, false)), len(text)) {
				return false
			}
			i = after
			continue
		}
		name := calledAt(code, i)
		if name == "" {
			i = next
			continue
		}
		begins := i
		i += len(name)
		if s.python && oneOf(name, "__import__ import_module importlib.import_module") || s.javascript && name == "require" {
			module, next := s.importedAt(code, i)
			name, i = strings.TrimPrefix(module, "node:")+calledAt(code, next), next+len(calledAt(code, next))
		}
		if more := strings.TrimLeft(code[i:], " \t\r\n"); s.javascript && len(more) < len(code)-i && len(calledAt(more, 0)) > 1 && more[0] == '.' {
			// What is done with it stands on the next line.
			rest := calledAt(more, 0)
			name, i = name+rest, len(code)-len(more)+len(rest)
		}
		if s.javascript && oneOf(name, "promisify util.promisify") {
			if promised, next, ok := promisedAt(code, i); ok {
				name, i = promised, next
			}
		}
		how, ok := s.of(name)
		if !ok {
			if c, read, ok := s.askedAt(code, name, begins, i); ok && !f(c, read) {
				return false
			}
			continue
		}
		args, in := strings.TrimLeft(code[i:], " \t"), s
		switch {
		case strings.HasPrefix(args, "("):
			args = args[1:]
		case s.language == "osascript", oneOf(s.language, "ruby perl") && args != "" && strings.IndexByte("\"'`", args[0]) >= 0:
			args, _, _ = strings.Cut(args, "\n")
			in.open = true
		default:
			continue
		}
		c, rest := in.call(args, how)
		if !f(c, len(args)-len(rest)) {
			return false
		}
	}
	return true
}

// runs is whether the string whose quote is at i is one that the language runs: between
// backquotes, or behind what says so.
func (s starters) runs(code string, i int) bool {
	if s.javascript {
		return code[i] == '`' && strings.HasSuffix(strings.TrimRight(code[max(0, i-32):i], " \t"), "$")
	}
	return code[i] == '`' && oneOf(s.language, "ruby perl php")
}

// quotedRun is the text of a command that ruby and perl have in quotes of their own, where one
// begins at i, and where what follows it starts: %x(git push), qx{git push}.
func (s starters) quotedRun(code string, i int) (text string, next int, ok bool) {
	switch rest := code[i:]; {
	case s.language == "ruby" && strings.HasPrefix(rest, "%x"):
	case s.language == "perl" && strings.HasPrefix(rest, "qx") && (i == 0 || strings.IndexByte("$@%", code[i-1]) < 0):
	default:
		return "", i, false
	}
	i += 2
	opens := at(code, i)
	if opens == 0 || variableName(string(opens)) != "" || strings.IndexByte(" \t\r\n,;)=", opens) >= 0 {
		return "", i, false
	}
	closes := opens
	if n := strings.IndexByte("([{<", opens); n >= 0 {
		closes = ")]}>"[n]
	}
	depth := 1
	for j := i + 1; j < len(code); j++ {
		switch code[j] {
		case '\\':
			j++
		case closes:
			if depth--; depth == 0 {
				return code[i+1 : j], j + 1, true
			}
		case opens:
			depth++
		}
	}
	return code[i+1:], len(code), true
}

// calledAt is the name that begins at i, with those that it is behind: child_process.exec. ""
// where none begins there.
func calledAt(code string, i int) string {
	part := func(c byte) bool {
		return c == '.' || c == '_' || c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'z'
	}
	end := i
	for end < len(code) && part(code[end]) {
		end++
	}
	return code[i:end]
}

// optionsBytes is how far into the options of a call its command is looked for.
const optionsBytes = 1 << 12

// call is the command that a call starts which is given args, up to the parenthesis that ends
// it, and what is left of those.
func (s starters) call(args string, how starting) (c started, rest string) {
	var words []string
	listed := false
	for !listed {
		args = strings.TrimLeft(args, " \t\r\n")
		if in, ok := strings.CutPrefix(args, "{"); ok {
			// The words are one of its options: {cmd: […]}, {args: […]}.
			in, _, _ = strings.Cut(in[:min(len(in), optionsBytes)], "}")
			at := max(strings.Index(in, "cmd:")+len("cmd:"), strings.Index(in, "args:")+len("args:"))
			if at < len("args:") && !strings.HasPrefix(in[max(0, at-len("cmd:")):], "cmd:") {
				break
			}
			args = strings.TrimLeft(args[1+at:], " \t\r\n")
		}
		if args == "" || args[0] == ')' || option(args) {
			break
		}
		if args[0] == '[' {
			list, after, ok := s.list(args[1:])
			args = after
			if !ok {
				return started{}, args
			}
			if how.named && len(list) > 0 {
				list = list[1:]
			}
			words, listed = append(words, list...), true
			// What the code does with it: more words, or another list instead.
			var more codeValue
			more, args = s.word(args)
			if more.chosen {
				return started{}, args
			}
			if more.text != "" {
				words = append(words, lost)
			}
			break
		}
		var word codeValue
		if word, args = s.word(args); word.chosen {
			return started{}, args
		}
		if word.split {
			words, listed = append(words, strings.Fields(word.text)...), true
			break
		}
		words = append(words, word.text)
		if how.script || !strings.HasPrefix(args, ",") {
			break
		}
		args = args[1:]
	}
	if how.mode && len(words) > 0 {
		words = words[1:]
	}
	switch {
	case len(words) == 0, len(words) == 1 && strings.TrimSpace(words[0]) == lost:
		return started{}, args
	case len(words) == 1 && !listed:
		return ofScript(words[0]), args
	case how.named && !listed:
		words = slices.Delete(words, 1, 2)
	}
	bare := make([]string, len(words))
	for i, w := range words {
		words[i], bare[i] = quotedWord(w), quotedWord(withoutBehind(w))
	}
	if c.script = strings.Join(words, " "); !slices.Equal(words, bare) {
		c.bare = strings.Join(bare, " ")
	}
	return c, args
}

// option is whether args begin with one that a call is given by its name: shell=True, out: f.
func option(args string) bool {
	name := variableName(args)
	rest := strings.TrimLeft(args[len(name):], " \t")
	return name != "" && rest != "" && (rest[0] == '=' && !strings.HasPrefix(rest, "==") || rest[0] == ':')
}

// quotedWord is w as a word of a shell's, with what is lost in it where the shell would have
// put it.
func quotedWord(w string) string {
	parts := strings.Split(w, lost)
	for i, p := range parts {
		if p != "" || len(parts) == 1 {
			parts[i] = shellquote.Arg(p)
		}
	}
	return strings.Join(parts, `"`+lost+`"`)
}

// list is the words of a list, up to the bracket that ends it, and what comes behind that. It
// is not ok where one of them is one of two things.
func (s starters) list(code string) (words []string, rest string, ok bool) {
	for {
		code = strings.TrimLeft(code, " \t\r\n,")
		if code == "" {
			return words, "", true
		}
		if code[0] == ']' {
			return words, code[1:], true
		}
		word, after := s.word(code)
		if word.chosen {
			return nil, after, false
		}
		if len(after) == len(code) {
			return words, "", true // a bracket that closes nothing
		}
		words, code = append(words, word.text), after
	}
}

// codeValue is what some code gives a call: what its strings say, with lost for all else. split is
// that the code makes a list of it itself, and chosen that it is one of two things.
type codeValue struct {
	text          string
	split, chosen bool
}

// joins are the characters that put two strings together, but for a +, by language.
func (s starters) joins(c byte) bool {
	return c == '+' || c == '.' && oneOf(s.language, "perl php") || c == '&' && s.language == "osascript"
}

// word is the value that code begins with, up to the comma or the bracket behind it, or to
// where a call without brackets ends.
func (s starters) word(code string) (v codeValue, rest string) {
	var b []byte
	defer func() { v.text = string(b) }()
	miss := func() {
		if !bytes.HasSuffix(b, []byte(lost)) {
			b = append(b, lost...)
		}
	}
	// What a % or a format puts in the string before it, from filled on, is in that string then,
	// and given is that a % is still being told of it.
	depth, filled, given := 0, 0, false
	fill := func(with func(string) string) {
		b = append(b[:filled], with(string(b[filled:]))...)
		filled = len(b)
	}
	for i := 0; i < len(code); {
		text, next, what := s.at(code, i)
		if what == codeString && depth == 0 && !given {
			b = append(b, s.said(text, s.filled(code, i), s.python && strings.Contains(strings.ToLower(code[max(0, i-2):i]), "r"))...)
		}
		if what != codeItself {
			i = next
			continue
		}
		switch c := code[i]; {
		case strings.IndexByte("([{", c) >= 0:
			depth++
		case strings.IndexByte(")]}", c) >= 0:
			if depth--; depth < 0 {
				return v, code[i:]
			}
		case depth > 0 || strings.IndexByte(" \t\r\n", c) >= 0:
		case c == ',', s.open && (c == ';' || strings.HasPrefix(code[i:], "||") || strings.HasPrefix(code[i:], "&&")):
			return v, code[i:]
		case s.joins(c):
			given = false
		case c == '%' && len(b) > 0:
			fill(placed)
			given = true
		case c == '?' && at(code, i+1) != '.', c == '|' && at(code, i+1) == '|':
			v.chosen = true
			if at(code, i+1) == c {
				next = i + 2
			}
		default:
			name := calledAt(code, i)
			next = i + max(len(name), 1)
			switch {
			case s.open && oneOf(name, "if unless or and while until rescue do for foreach with without as in altering"):
				return v, code[i:]
			case oneOf(name, "if or and"):
				v.chosen = true
			case oneOf(name, ".strip .encode .trim"), s.python && len(name) < 3 && next < len(code) && strings.IndexByte("'\"", code[next]) >= 0:
				// Nothing to a word, or how the string behind it is written.
			case s.python && name == ".format":
				fill(func(text string) string { return s.said(text, true, true) })
			case name == ".split":
				v.split = true
			case name == "sys.executable":
				b = append(b, "python3"...)
			case name == "process.execPath":
				b = append(b, "node"...)
			case !given:
				miss()
			}
		}
		i = next
	}
	return v, ""
}

// placed is text with lost for each place that a % puts something in.
func placed(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] != '%' {
			b.WriteByte(text[i])
			continue
		}
		if at(text, i+1) == '%' {
			b.WriteByte('%')
			i++
			continue
		}
		if at(text, i+1) == '(' {
			i += max(strings.IndexByte(text[i:], ')'), 0)
		}
		for i++; i < len(text) && strings.IndexByte("-+ #0123456789.*", text[i]) >= 0; i++ {
		}
		b.WriteString(lost)
	}
	return b.String()
}

// filled is whether the string whose quote is at i has places in it that the code fills in.
func (s starters) filled(code string, i int) bool {
	switch {
	case s.python:
		return strings.Contains(strings.ToLower(code[max(0, i-2):i]), "f")
	case s.javascript:
		return code[i] == '`'
	}
	return s.language == "ruby" && code[i] != '\''
}

// fillAt is whether a place that is filled in begins at i in the text of a string that has
// those, and where it ends.
func (s starters) fillAt(text string, i int) (end int, ok bool) {
	c, next := text[i], at(text, i+1)
	switch {
	case s.python && c == '{' && next != '{':
	case s.javascript && c == '$' && next == '{', s.language == "ruby" && c == '#' && next == '{':
		i++
	default:
		return i, false
	}
	depth := 0
	for ; i < len(text); i++ {
		switch text[i] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return i + 1, true
			}
		}
	}
	return len(text), true
}

// fills are what the code fills in the text of a string with.
func (s starters) fills(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for i := 0; i < len(text); {
			end, ok := s.fillAt(text, i)
			switch {
			case ok && !yield(text[i+strings.IndexByte(text[i:], '{')+1:end]):
				return
			case ok:
				i = end
			case text[i] == '\\', s.python && text[i] == '{':
				i += 2
			default:
				i++
			}
		}
	}
}

// said is what the text of a string stands for: with lost for each place that is filled in,
// where it has those, and what its escapes are unless it is raw.
func (s starters) said(text string, filled, raw bool) string {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		c, next := text[i], at(text, i+1)
		if filled {
			if end, ok := s.fillAt(text, i); ok {
				b.WriteString(lost)
				i = end - 1
				continue
			}
		}
		switch {
		case c == '\\' && !raw && next != 0:
			i++
			switch next {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case '\n':
			default:
				b.WriteByte(next)
			}
		case filled && s.python && (c == '{' || c == '}') && next == c:
			b.WriteByte(c)
			i++
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// startsOf reads the commands that the code of c starts, as scripts that c has a shell run.
func (l *lexer) startsOf(c shellCommand) {
	words, _ := programOf(c.words)
	if len(c.code) == 0 || len(words) == 0 || l.r.flat || l.r.once {
		return
	}
	for _, code := range c.code {
		startedIn(code, programName(words[0]), func(s started, read int) bool {
			if !l.r.make(read + len(s.script) + len(s.bare)) {
				return false
			}
			if s.script == "" {
				l.r.partial = true
				return true
			}
			for _, script := range []string{s.script, s.bare} {
				if script == "" {
					continue
				}
				in := l.under(script, c.at, c.away)
				// What it reads is what the code gives it, which is not looked for.
				in.level, in.composed, in.base = c.level+1, s.made, &group{feed: &feed{at: c.at}}
				l.script(in)
			}
			return true
		})
	}
}
