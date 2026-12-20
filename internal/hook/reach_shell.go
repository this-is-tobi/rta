package hook

// A shell line read for what it runs: its simple commands, with their words
// as the program receives them and the files their redirections name. Not a
// shell: no variable is expanded and no glob matched, and a construct it has
// no reading of (a case pattern's parenthesis, a function body) is split
// where a shell would split it or not at all. What runs inside the line — a
// command substitution, a process substitution, the script handed to sh -c or
// eval — is read too, a few levels deep.

import (
	"path"
	"slices"
	"strings"
)

const (
	// shellDepth is how many levels of a line nested inside itself are read.
	shellDepth = 3
	// shellCommands is how many simple commands of a line are read: more
	// than the three hundred characters the record keeps of one can hold.
	shellCommands = 256
	// shellLevels is how many subshells deep a cd is followed.
	shellLevels = 32
)

// shellCommand is one simple command: its words, quotes taken off, the files
// its redirections write and read, and how many subshells deep it runs, which
// a cd inside one does not outlive.
type shellCommand struct {
	words, writes, reads []string
	level                int
}

// commands is the simple commands of a shell line, and of what runs inside
// it, inner ones first.
func commands(line string) []shellCommand {
	var out []shellCommand
	lexLine(line, 0, 0, &out)
	return out
}

type lexer struct {
	depth int
	// level is how many subshells deep the line runs, and parens how many
	// of its own it has opened so far.
	level, parens int
	out           *[]shellCommand
	cur           shellCommand
	word          strings.Builder
	inWord        bool
	// target is what the next word is the target of: 'w' a file written,
	// 'r' one read, 'd' a descriptor or a file (>&), 's' neither — a here
	// document's delimiter, a here-string.
	target byte
}

func lexLine(s string, depth, level int, out *[]shellCommand) {
	l := &lexer{depth: depth, level: level, out: out}
	for i := 0; i < len(s) && len(*out) < shellCommands; {
		i = l.step(s, i)
	}
	l.endCommand()
}

func (l *lexer) step(s string, i int) int {
	c := s[i]
	switch {
	case c == '\\':
		if i+1 < len(s) && s[i+1] != '\n' {
			l.add(s[i+1 : i+2])
		}
		return i + 2
	case c == '\'':
		j := strings.IndexByte(s[i+1:], '\'')
		if j < 0 {
			l.add(s[i+1:])
			return len(s)
		}
		l.add(s[i+1 : i+1+j])
		return i + 2 + j
	case c == '"':
		return l.quoted(s, i+1)
	case c == '$' && i+1 < len(s) && s[i+1] == '(':
		end := closing(s, i+2)
		l.sub(s[i+2 : end])
		// What the substitution printed, which nothing here knows: a word
		// read as a path is no path then (Place.resolve).
		l.add("$()")
		return end + 1
	case c == '`':
		end := backtick(s, i+1)
		l.sub(s[i+1 : end])
		l.add("$()")
		return end + 1
	case (c == '<' || c == '>') && i+1 < len(s) && s[i+1] == '(':
		l.endWord()
		end := closing(s, i+2)
		l.sub(s[i+2 : end])
		return end + 1
	case c == '<' || c == '>':
		return l.redirect(s, i)
	case c == '&' && i+1 < len(s) && s[i+1] == '>':
		l.endWord()
		l.target = 'w'
		if i+2 < len(s) && s[i+2] == '>' {
			return i + 3
		}
		return i + 2
	case c == '&' || c == '|' || c == ';' || c == '\n':
		l.endCommand()
		return i + 1
	case c == '(':
		l.endCommand()
		l.parens++
		return i + 1
	case c == ')':
		l.endCommand()
		// A case pattern closes one it never opened.
		l.parens = max(l.parens-1, 0)
		return i + 1
	case c == '#' && !l.inWord:
		if nl := strings.IndexByte(s[i:], '\n'); nl >= 0 {
			return i + nl
		}
		return len(s)
	case c == ' ' || c == '\t' || c == '\r':
		l.endWord()
		return i + 1
	}
	l.add(s[i : i+1])
	return i + 1
}

func (l *lexer) add(s string) {
	l.word.WriteString(s)
	l.inWord = true
}

// quoted reads a double-quoted string from i, just past its opening quote,
// into the word, and is where it ends.
func (l *lexer) quoted(s string, i int) int {
	l.inWord = true
	for i < len(s) {
		c := s[i]
		switch {
		case c == '"':
			return i + 1
		case c == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`\n", s[i+1]) >= 0:
			if s[i+1] != '\n' {
				l.word.WriteByte(s[i+1])
			}
			i += 2
		case c == '$' && i+1 < len(s) && s[i+1] == '(':
			end := closing(s, i+2)
			l.sub(s[i+2 : end])
			l.word.WriteString("$()")
			i = end + 1
		case c == '`':
			end := backtick(s, i+1)
			l.sub(s[i+1 : end])
			l.word.WriteString("$()")
			i = end + 1
		default:
			l.word.WriteByte(c)
			i++
		}
	}
	return i
}

// redirect reads the operator at i, and the descriptor written right before
// it (2>), and says what the next word is the target of.
func (l *lexer) redirect(s string, i int) int {
	if l.inWord && strings.Trim(l.word.String(), "0123456789") == "" {
		l.word.Reset()
		l.inWord = false
	} else {
		l.endWord()
	}
	at := func(k int) byte {
		if i+k < len(s) {
			return s[i+k]
		}
		return 0
	}
	switch {
	case s[i] == '>' && (at(1) == '>' || at(1) == '|'):
		l.target = 'w'
		return i + 2
	case s[i] == '>' && at(1) == '&':
		l.target = 'd'
		return i + 2
	case s[i] == '>':
		l.target = 'w'
		return i + 1
	case at(1) == '<' && (at(2) == '<' || at(2) == '-'):
		l.target = 's'
		return i + 3
	case at(1) == '<' || at(1) == '&':
		l.target = 's'
		return i + 2
	case at(1) == '>':
		l.target = 'w'
		return i + 2
	}
	l.target = 'r'
	return i + 1
}

func (l *lexer) endWord() {
	if !l.inWord {
		return
	}
	w := l.word.String()
	l.word.Reset()
	l.inWord = false
	switch l.target {
	case 'w':
		l.cur.writes = append(l.cur.writes, w)
	case 'r':
		l.cur.reads = append(l.cur.reads, w)
	case 'd':
		// >&2 duplicates a descriptor; >&file, which bash also takes, writes.
		if strings.Trim(w, "0123456789-") != "" {
			l.cur.writes = append(l.cur.writes, w)
		}
	case 's':
	default:
		l.cur.words = append(l.cur.words, w)
	}
	l.target = 0
}

func (l *lexer) endCommand() {
	l.endWord()
	l.target = 0
	c := l.cur
	c.level = l.level + l.parens
	l.cur = shellCommand{}
	for len(c.words) > 0 && keyword(c.words[0]) {
		c.words = c.words[1:]
	}
	if (len(c.words) == 0 && len(c.writes) == 0 && len(c.reads) == 0) || len(*l.out) >= shellCommands {
		return
	}
	*l.out = append(*l.out, c)
	if script, ok := scriptOf(c.words); ok {
		l.sub(script)
	}
}

// sub reads what runs inside the line, a level deeper, in a subshell of the
// command it is part of.
func (l *lexer) sub(s string) {
	if l.depth < shellDepth {
		lexLine(s, l.depth+1, l.level+l.parens+1, l.out)
	}
}

// keyword is a word that opens or closes a compound command rather than
// naming a program: what follows it is the command.
func keyword(w string) bool {
	switch w {
	case "if", "then", "else", "elif", "fi", "do", "done", "while", "until", "!", "{", "}":
		return true
	}
	return false
}

// closing is where the parenthesis that closes the one opened before start
// is, past what quotes and nested parentheses hold, or the line's end.
func closing(s string, start int) int {
	depth := 1
	for i := start; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return len(s)
			}
			i += j + 1
		case '"':
			if i = quoteEnd(s, i+1); i >= len(s) {
				return len(s)
			}
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return len(s)
}

// quoteEnd is where the double quote that closes the string from i is.
func quoteEnd(s string, i int) int {
	for ; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i
		case '$':
			if i+1 < len(s) && s[i+1] == '(' {
				i = closing(s, i+2)
			}
		case '`':
			i = backtick(s, i+1)
		}
	}
	return len(s)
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

// scriptOf is the script a command hands a shell to run: sh -c's, eval's,
// watch's, and the command sops runs with a file's secrets.
func scriptOf(words []string) (string, bool) {
	words, _ = programOf(words)
	if len(words) == 0 {
		return "", false
	}
	switch path.Base(words[0]) {
	case "sh", "bash", "zsh", "dash", "ksh":
		for i := 1; i < len(words); i++ {
			w := words[i]
			switch {
			case w == "-o" || w == "+o":
				i++
			case len(w) > 1 && w[0] == '-' && w[1] != '-' && strings.Contains(w, "c"):
				if i+1 < len(words) {
					return words[i+1], true
				}
				return "", false
			case w == "" || (w[0] != '-' && w[0] != '+'):
				return "", false
			}
		}
	case "eval":
		return strings.Join(words[1:], " "), len(words) > 1
	case "watch":
		rest := skipFlags(words[1:], "-n", "--interval", "-q", "--equexit")
		return strings.Join(rest, " "), len(rest) > 0
	case "sops":
		if len(words) > 3 && (words[1] == "exec-env" || words[1] == "exec-file") {
			if pos := positionals(words[2:]); len(pos) > 1 {
				return pos[1], true
			}
		}
	}
	return "", false
}

// programOf is a command's words from its program on: past the variables
// assigned for it and the programs that only run it (sudo, env, timeout,
// xargs, npx...). Secret, when one of those hands the program a store's
// secrets in its environment, or when env is run to print the environment.
func programOf(words []string) ([]string, Reach) {
	var r Reach
	for len(words) > 0 {
		w := words[0]
		if assignment(w) {
			words = words[1:]
			continue
		}
		name := path.Base(w)
		if valued, ok := wrapper(name); ok {
			flags := words[1:]
			words = skipFlags(flags, valued...)
			switch {
			case name == "command" && (slices.Contains(flags[:len(flags)-len(words)], "-v") || slices.Contains(flags[:len(flags)-len(words)], "-V")):
				return nil, r
			case name == "timeout" && len(words) > 0:
				words = words[1:]
			case name == "env":
				for len(words) > 0 && assignment(words[0]) {
					words = words[1:]
				}
				if len(words) == 0 {
					return nil, r | Secret
				}
			}
			continue
		}
		if rest, ok := injected(words); ok {
			r |= Secret
			if len(rest) == len(words) {
				// sops, whose command is a script it hands a shell (scriptOf).
				return words, r
			}
			words = rest
			continue
		}
		if rest, ok := runner(words); ok {
			words = rest
			continue
		}
		return words, r
	}
	return nil, r
}

// assignment is a word that sets a variable for the command after it.
func assignment(w string) bool {
	eq := strings.IndexByte(w, '=')
	if eq <= 0 {
		return false
	}
	name := strings.TrimSuffix(w[:eq], "+")
	for i, c := range name {
		if c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return name != ""
}

// wrapper is whether a program only runs the command after it, and which of
// its flags take the word after them.
func wrapper(name string) ([]string, bool) {
	switch name {
	case "sudo":
		return []string{"-u", "-g", "-C", "-D", "-h", "-p", "-r", "-t", "-U", "-T", "-R", "--user", "--group",
			"--chdir", "--host", "--prompt", "--role", "--type", "--other-user", "--close-from", "--command-timeout", "--chroot"}, true
	case "doas":
		return []string{"-u", "-C"}, true
	case "env":
		return []string{"-u", "-C", "-S", "--unset", "--chdir", "--split-string"}, true
	case "exec":
		return []string{"-a"}, true
	case "nice":
		return []string{"-n", "--adjustment"}, true
	case "time":
		return []string{"-f", "-o", "--format", "--output"}, true
	case "timeout":
		return []string{"-s", "-k", "--signal", "--kill-after"}, true
	case "stdbuf":
		return []string{"-i", "-o", "-e", "--input", "--output", "--error"}, true
	case "xargs":
		return []string{"-I", "-L", "-n", "-P", "-s", "-E", "-d", "-a", "--max-args", "--max-procs",
			"--delimiter", "--arg-file", "--max-chars", "--eof", "--replace", "--max-lines"}, true
	case "caffeinate":
		return []string{"-t", "-w"}, true
	case "ionice":
		return []string{"-c", "-n", "-p"}, true
	case "command", "builtin", "nohup", "setsid", "unbuffer", "chronic":
		return nil, true
	}
	return nil, false
}

// injected is the command a secrets manager runs with its secrets in the
// environment (doppler run -- npm start), and whether words are one: words
// whole for sops, whose command is a script.
func injected(words []string) ([]string, bool) {
	if len(words) < 2 {
		return nil, false
	}
	name, sub := path.Base(words[0]), words[1]
	var rest []string
	named := false // a profile, a service or a namespace comes before the command
	switch {
	case (name == "doppler" || name == "op" || name == "infisical" || name == "dotenvx" || name == "teller") && sub == "run":
		rest = words[2:]
	case (name == "aws-vault" || name == "chamber") && sub == "exec":
		rest, named = words[2:], true
	case name == "sops" && (sub == "exec-env" || sub == "exec-file"):
		// Its command is a script of its own: sops stays the program, and
		// scriptOf reads what it runs.
		return words, true
	case name == "envchain":
		rest, named = words[1:], true
	case name == "dotenv":
		rest = words[1:]
	default:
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

// runner is the package's command a package runner runs (npx wrangler deploy),
// and whether words are one.
func runner(words []string) ([]string, bool) {
	switch path.Base(words[0]) {
	case "npx", "bunx", "pnpx":
		return skipFlags(words[1:], "-p", "--package"), true
	case "uvx":
		return skipFlags(words[1:], "--from", "--with", "--python", "-p"), true
	}
	if len(words) < 2 {
		return nil, false
	}
	name, sub := path.Base(words[0]), words[1]
	switch {
	case (name == "pnpm" || name == "yarn") && (sub == "dlx" || sub == "exec"),
		name == "npm" && sub == "exec", name == "bun" && sub == "x", name == "pipx" && sub == "run":
		return skipFlags(words[2:], "-p", "--package"), true
	}
	return nil, false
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
			if !strings.Contains(a, "=") && slices.Contains(valued, a) {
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
			if !strings.Contains(w, "=") && slices.Contains(valued, w) {
				i++
			}
		default:
			return words[i:]
		}
	}
	return nil
}
