package hook

import (
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/this-is-tobi/rta/internal/textclean"
)

// Doing is a shell line from the first command in it that does something, behind
// an ellipsis for what came before: `S=/tmp/x; cd $S && go test ./...` is
// `… go test ./...`.
//
// **For a page, and never for the record.** An agent opens nearly every command
// by naming a directory and going there, and a timeline of them is a column of
// the same forty characters with the command itself cut off its end. What was
// set and where the shell went are part of what ran, though — a `curl $S` says
// nothing without them — so the record keeps the line whole, and so does the
// page of one call.
//
// **It leaves out only what it is sure of.** The line is an agent's, and so
// perhaps somebody else's: read loosely, a quote that ends where it does not seem
// to hides a command that ran on the page a person opens to see what did. So a
// command is left out when it is one of a few that change nothing outside the
// shell, in words with nothing in them for a shell to run or to read twice, and
// at the first thing that is not, the rest of the line is shown as it is.
func Doing(line string) string {
	if len(line) > recordedMost {
		return line
	}
	rest, cut := strings.TrimLeft(line, " \t"), false
	for {
		after := rest[setsUp(rest):]
		// Nothing after it, or nothing that runs: the count of the lines that
		// followed, the ellipsis of a line the record cut there, a comment, the end
		// of a line that goes on, an operator out of place.
		if kept, _ := cutCount(after); len(after) == len(rest) || kept == "" || kept == "…" || strings.IndexByte(`#\;&|)`, kept[0]) >= 0 {
			break
		}
		rest, cut = after, true
	}
	if cut {
		return "… " + rest
	}
	return rest
}

// recordedMost is more than the longest line rta writes of a command. Every part
// left out has the rest of the line read again, so a longer one, which something
// else wrote into the record, would hold up the page that shows it.
const recordedMost = 4 << 10

// The words Doing leaves out: letters, digits and the marks of a path or a
// value, a variable by its name, and the same in quotes with blanks between
// them. No escape, no $'…', no default for a variable that is not set, no
// pattern: each is a way for a word to end, or to say, something else than it
// seems to.
const (
	plainPart = `[\p{L}\p{M}0-9_./~:=,@%+-]|\$[A-Za-z_]\w*|\$\{[A-Za-z_]\w*\}`
	plainWord = `(?:` + plainPart + `|'(?:` + plainPart + `|[ \t])*'|"(?:` + plainPart + `|[ \t])*")+`
	setting   = `([A-Za-z_]\w*)=(?:` + plainWord + `)?`
	// goes is a command that says where the ones after it run, or how the shell
	// reads them.
	goes = `(?:cd|pushd)(?:[ \t]+` + plainWord + `)*|set(?:[ \t]+(?:[-+][euxo]+|pipefail))+`
)

var (
	// stage is a command that only sets the stage for the ones after it, with the
	// operator that ends it, its assignments apart. `export` is not one, and of
	// `set` only the options that stop a script or print it: a variable a program
	// is started with can name another it runs.
	stage = onFirstUse(`^(?:` + goes + `|(` +
		setting + `(?:[ \t]+` + setting + `)*))[ \t]*(?:;|&&)[ \t]*`)
	settings = onFirstUse(setting)
	variable = onFirstUse(`\$\{?([A-Za-z_]\w*)`)
	// names are the words that can be a variable's, wherever they stand.
	names = onFirstUse(`[A-Za-z_]\w*`)
	// lookedAt are the variables a shell or a program looks at by itself. One of
	// them that is exported already, as PATH and HOME are, is set for all the line
	// runs after it, and none of that is read in the line: which git a `git push`
	// ran, and whose configuration it read.
	lookedAt = onFirstUse(`^(?:(?i:path|home|shell|editor|visual|pager|manpager|browser|env|ifs|cdpath|fpath|manpath|zdotdir|` +
		`nullcmd|readnullcmd|prompt_command|ps4|tmpdir|makeflags|cc|cxx)$|` +
		`(?i:git|ld|dyld|bash|zsh|less|ssh|gpg|node|npm|python|perl|ruby|java|go|cargo|rust|docker|kube|helm|aws|azure|google|cloudsdk|http|https|all|no|xdg)_|` +
		`(?:PYTHON|PERL|RUBY|RUSTC|JAVA|GO|KUBE|LESS))`)
)

// onFirstUse is a pattern compiled when it is first asked for. A CLI starts rta
// for each of its tool calls, and what a package compiles as it loads is paid for
// by all of them, where these patterns serve a page a person opens.
func onFirstUse(pattern string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(pattern) })
}

// setsUp is where the command after line's first begins, when the first only
// sets the stage for it, and 0 when it does more.
//
// An assignment does more when nothing after it reads the variable, or when it is
// one that programs look at: it is there for those the line runs, as PATH is. And
// it does when something after it may set the variable again, in a subshell or on a
// condition: left out, the line would seem to use the second value where it used the
// first.
func setsUp(line string) int {
	m := stage().FindStringSubmatchIndex(line)
	if m == nil {
		return 0
	}
	if m[2] >= 0 {
		for _, s := range settings().FindAllStringSubmatchIndex(line[m[2]:m[3]], -1) {
			if name := line[m[2]+s[2] : m[2]+s[3]]; lookedAt().MatchString(name) || !onlyRead(name, line[m[2]+s[1]:]) {
				return 0
			}
		}
	}
	return m[1]
}

// onlyRead is whether the rest of a line has a shell expand variable name, and
// names it for nothing else.
func onlyRead(name, rest string) bool {
	for _, at := range names().FindAllStringIndex(rest, -1) {
		before := rest[:at[0]]
		plain := strings.HasSuffix(before, "$") || strings.HasSuffix(before, "${") && strings.HasPrefix(rest[at[1]:], "}")
		if rest[at[0]:at[1]] == name && !plain {
			return false
		}
	}
	return slices.Contains(variablesIn(expanded(rest)), name)
}

// expanded is what a shell expands variables in of the rest of a line, which
// starts outside any quote: neither a string in single quotes nor a comment.
func expanded(rest string) string {
	var b strings.Builder
	double := false
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		switch {
		case c == '\\':
			i++
			continue
		case c == '"':
			double = !double
		case c == '\'' && !double:
			end := strings.IndexByte(rest[i+1:], '\'')
			if end < 0 {
				return b.String()
			}
			i += end + 1
		case c == '#' && !double && i > 0 && strings.IndexByte(" \t;&|()", rest[i-1]) >= 0:
			return b.String()
		}
		b.WriteByte(c)
	}
	return b.String()
}

// variablesIn are the names of the variables a piece of a line expands, or
// seems to.
func variablesIn(s string) []string {
	found := variable().FindAllStringSubmatch(s, -1)
	out := make([]string, len(found))
	for i, m := range found {
		out[i] = m[1]
	}
	return out
}

// stageSetters are the commands that change the shell for the ones after them,
// and nothing outside it: what a line is counted by only when it runs nothing
// else.
var stageSetters = []string{"cd", "pushd", "set", "setopt", "export", "unset"}

// Program is how a shell line is counted among others: the program that does its
// work, and the word after it when that is a subcommand (`go test`, `git
// status`) and not an argument.
//
// Its first command that does something, one a line runs itself before one it
// runs to have its output: `T=$(cat f); curl …` is counted as curl. "" for a
// line that runs nothing.
func Program(line string) string {
	line, _ = cutCount(line)
	line = afterMaskedValue(line)
	var name string
	level := shellLevels + 1
	for _, c := range commands(line) {
		words, _ := programOf(c.words)
		if len(words) == 0 || c.level >= level || c.set {
			continue
		}
		program := writtenName(words[0])
		if program == "for" || slices.Contains(stageSetters, program) {
			if name == "" {
				name = program
			}
			continue
		}
		name, level = program, c.level
		// A value that a variable stands for behind a program is any of its words.
		at := len(c.words) - len(words)
		if len(words) > 1 && subcommand(words[1]) && (slices.Contains(c.stood, at) || !slices.Contains(c.stood, at+1)) {
			name += " " + words[1]
		}
	}
	return name
}

// afterMaskedValue is line without what is left of a substitution that a
// credential is set from. The mask takes its first word, so `TOKEN=$(cat f); curl …`
// is kept as `TOKEN=*** f); curl …`: up to a parenthesis that nothing before it
// opened, the words are the substitution's and name no program of the line's.
func afterMaskedValue(line string) string {
	const mask = "=" + textclean.Masked
	for from := 0; ; {
		i := strings.Index(line[from:], mask)
		if i < 0 {
			return line
		}
		from += i + len(mask)
		end, _ := parentheses(line[from:])
		if _, open := parentheses(line[:from]); end >= 0 && open == 0 {
			line = line[:from] + line[from+end+1:]
		}
	}
}

// parentheses is where one closes in s that nothing in it opened, and -1 when none
// does, and how many are open there. One in quotes is text.
func parentheses(s string) (closes, open int) {
	var quote byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && quote != '\'':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(':
			open++
		case c == ')' && open == 0:
			return i, 0
		case c == ')':
			open--
		}
	}
	return -1, open
}

// subcommand reports whether a word after a program is one of its commands, and
// not a flag, a path or a file.
func subcommand(word string) bool {
	return word != "" && word[0] != '-' && strings.Trim(word, "abcdefghijklmnopqrstuvwxyz-") == ""
}
