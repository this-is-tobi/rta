package hook

// This file reads the code an interpreter is given on a command line, python
// -c's argument or the here-document node is fed, for the files its strings
// name and the credentials written in them.
//
// **Its strings, and nothing else of it.** Code is not made of a shell's words.
// `k = item.key`, `process.env` and a `.env` among the lines of a file it
// writes are all spelled like a file a credential is kept in, and a session
// marked for one of them stays marked, so that every send after the next page
// it reads is asked about. A file that code opens, it names in a string. What
// the code does is not read: a path it puts together and a command it hands a
// shell (os.system("…")) are not seen here, as what a script's file holds is
// not.

import (
	"path"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/credname"
)

// language is how a program that runs a language's code is told of it.
//
// code are the letters of its flags whose value is code, in the word after one or in the
// rest of its own, module the one that names a module to run, and joined the others whose
// value may be the rest of the word, which is then no code. apart are the flags whose
// value is the word after, which is not the file it runs. script is a word that comes
// before that file, and starts nothing by itself, and evals one that comes before code,
// each "" where there is none; and prompts whether with no file at all it reads its
// standard input.
type language struct {
	code, module, joined string
	apart                []string
	script, evals        string
	prompts              bool
}

// languageOf is a function, not a table built at start, as programRules is.
func languageOf(program string) (language, bool) {
	if strings.HasPrefix(program, "python") || strings.HasPrefix(program, "pypy") {
		return language{code: "c", module: "m", joined: "WXQ", apart: []string{"-W", "-X", "--check-hash-based-pycs"}, prompts: true}, true
	}
	switch program {
	case "node", "tsx", "ts-node":
		return language{code: "ep", joined: "Cr", apart: []string{"-r", "--require", "--import", "--loader", "-C", "--conditions", "--env-file"}, prompts: true}, true
	case "deno":
		return language{code: "ep", script: "run", evals: "eval", apart: []string{"-c", "--config", "--import-map", "-L", "--log-level"}, prompts: true}, true
	case "bun":
		return language{code: "ep", joined: "r", script: "run", apart: []string{"-r", "--preload", "--cwd", "-c", "--config", "--env-file"}}, true
	case "perl":
		return language{code: "eE", joined: "CDFIMVdimx", apart: []string{"-I"}, prompts: true}, true
	case "ruby":
		return language{code: "e", joined: "CEFIKTWirx", apart: []string{"-I", "-r", "-C", "-E"}, prompts: true}, true
	case "php":
		return language{code: "rRBE", joined: "FScdftz", apart: []string{"-c", "-d", "-f", "-F", "-S", "-t", "-z"}, prompts: true}, true
	case "lua", "luajit":
		return language{code: "e", joined: "l", apart: []string{"-l"}, prompts: true}, true
	case "osascript":
		return language{code: "e", joined: "ls", apart: []string{"-l", "-s"}, prompts: true}, true
	case "rscript":
		return language{code: "e"}, true
	case "julia":
		return language{code: "eE", joined: "LJptm", apart: []string{"-L", "--load", "-J", "-p", "-t"}, prompts: true}, true
	case "tclsh", "expect":
		return language{code: "c", prompts: true}, true
	case "pwsh", "powershell":
		// What its -c has is a script (runnings).
		return language{apart: []string{"-ExecutionPolicy", "-WorkingDirectory", "-File", "-f"}, prompts: true}, true
	}
	return language{}, false
}

// interprets is a program that runs a language's code, given in an argument or
// on its standard input.
func interprets(name string) bool {
	_, ok := languageOf(name)
	return ok
}

// operands are args, those of the language's program, without its flags: the file that it
// runs first, and what that is given.
func (in language) operands(args []string) []string {
	pos := positionals(args, in.apart...)
	if in.script != "" && len(pos) > 0 && pos[0] == in.script {
		return pos[1:]
	}
	return pos
}

// readsCode is whether args have the language's program run what its standard input
// holds.
func (in language) readsCode(args []string) bool {
	pos := in.operands(args)
	if len(pos) > 0 {
		return (pos[0] == "-" || standardInput(pos[0])) && !in.codeGiven(args)
	}
	return in.prompts && !in.codeGiven(args)
}

// codeGiven is whether one of args is a flag with the code or the module that the
// language's program runs in the same word: python's -c'print(1)' and -mjson.tool, perl's
// -lne'print', node's --eval=….
func (in language) codeGiven(args []string) bool {
	return slices.ContainsFunc(args, func(w string) bool {
		if strings.HasPrefix(w, "--eval=") || strings.HasPrefix(w, "--print=") {
			return true
		}
		if len(w) < 2 || w[0] != '-' || w[1] == '-' {
			return false
		}
		// The first letter that takes a value has all that is left.
		i := strings.IndexAny(w, in.code+in.module+in.joined)
		return i > 0 && i+1 < len(w) && strings.IndexByte(in.code+in.module, w[i]) >= 0
	})
}

// codeIn is which of words, an interpreter's, are code: what follows the flag that
// takes it, alone or the last of a group (python -c, perl -ne, node --eval, php -r), up
// to the file it runs, whose own flags are its own; and any argument of many lines.
func codeIn(words []string) (at []int) {
	in, _ := languageOf(programName(words[0]))
	own := true
	for i := 1; i < len(words); i++ {
		w, before := words[i], words[i-1]
		switch {
		case strings.Contains(w, "\n"), own && (in.takesCode(before) || in.evals != "" && before == in.evals):
			at = append(at, i)
		case len(w) > 1 && w[0] == '-', takesNext(before, in.apart), w == in.script, w == in.evals:
		default:
			own = false
		}
	}
	return at
}

// takesCode is whether the word after flag is code.
func (in language) takesCode(flag string) bool {
	if flag == "--eval" || flag == "--print" {
		return true
	}
	return len(flag) > 1 && flag[0] == '-' && flag[1] != '-' && strings.IndexByte(in.code, flag[len(flag)-1]) >= 0
}

// codeStrings hands f each string written in the code c's interpreter is
// given, without its quotes, and the name the code gives it when it stands
// right after one: password="…", 'password': "…". One over several lines is a
// text the code holds, and is not handed over, nor is anything in a comment.
func (c shellCommand) codeStrings(f func(text, name string)) {
	if len(c.code) == 0 {
		return
	}
	words, _ := programOf(c.words)
	if len(words) == 0 {
		return
	}
	language := programName(words[0])
	for _, code := range c.code {
		stringsIn(code, language, f)
	}
}

func stringsIn(code, language string, f func(text, name string)) {
	slashes, hash := oneOf(language, "node tsx ts-node deno bun php"), !oneOf(language, "node tsx ts-node deno bun lua luajit")
	for i := 0; i < len(code); {
		begins := i == 0 || strings.IndexByte(" \t\n;", code[i-1]) >= 0
		switch c := code[i]; {
		case begins && (hash && c == '#' || slashes && strings.HasPrefix(code[i:], "//")):
			end := strings.IndexByte(code[i:], '\n')
			if end < 0 {
				return
			}
			i += end
		case slashes && strings.HasPrefix(code[i:], "/*"):
			end := strings.Index(code[i+2:], "*/")
			if end < 0 {
				return
			}
			i += end + len("/**/")
		case c == '\\':
			i += 2
		case c == '\'' || c == '"' || c == '`':
			text, next, ok := stringAt(code, i, strings.HasPrefix(language, "python"))
			if ok && !strings.Contains(text, "\n") {
				f(text, nameBefore(code[:i]))
			}
			i = next
		default:
			i++
		}
	}
}

// stringAt is the string whose quote is at i, where what follows it starts, and
// whether it is one: a quote that no other closes on its line is an apostrophe
// in a pattern or in a text that was not told from the code. Python's three
// quotes, and a backquote, go on over lines.
func stringAt(code string, i int, python bool) (text string, next int, ok bool) {
	quote := code[i]
	if three := strings.Repeat(string(quote), 3); python && strings.HasPrefix(code[i:], three) {
		from := i + len(three)
		end := strings.Index(code[from:], three)
		if end < 0 {
			return "", len(code), false
		}
		return code[from : from+end], from + end + len(three), true
	}
	for j := i + 1; j < len(code); j++ {
		switch c := code[j]; {
		case c == '\\':
			j++
		case c == quote:
			return code[i+1 : j], j + 1, true
		case c == '\n' && quote != '`':
			return "", i + 1, false
		}
	}
	return "", i + 1, false
}

// nameBefore is the name that code, up to a string, gives it: by an = or a :,
// or the => of a hash. "" for a string that is given none.
func nameBefore(code string) string {
	code = strings.TrimSuffix(strings.TrimRight(code, " \t"), ">")
	if !strings.HasSuffix(code, "=") && !strings.HasSuffix(code, ":") {
		return ""
	}
	code = strings.TrimRight(code[:len(code)-1], " \t\"'")
	i := len(code)
	for i > 0 && variableName(code[i-1:i]) != "" {
		i--
	}
	return code[i:]
}

// spelledAsPath is whether a string of some code may name a file: one word, or
// one that begins as a path does, for the directories with a space in their
// name. A message that ends in a file's name is no path, nor is a text with its
// line breaks spelled out, and a bare word is a field as often as a file:
// config["credentials"].
func spelledAsPath(s string) bool {
	switch {
	case strings.Contains(s, `\n`):
		return false
	case strings.ContainsAny(s, " \t"):
		_, home := credname.HomeRelative(s)
		return home || path.IsAbs(s) || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../")
	}
	return strings.ContainsAny(s, "./_")
}

// credentialText is a string of some code as a credential is looked for in it:
// after its name, when the code gives it one that is a credential's. "" for one
// with a place to fill in, whose value is not written there.
func credentialText(text, name string) string {
	if text = strings.TrimSpace(text); strings.ContainsAny(text, "{%$") {
		return ""
	}
	if name != "" && credname.Field(name) {
		return name + "=" + text
	}
	return text
}
