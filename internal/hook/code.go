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
// value is the word after, which is not the file it runs, and loads those that name a file
// to run ahead of the code behind it, and the endings of one that needs no flag for that.
// script are the words that come before the file it runs, and start nothing by themselves, ""
// where there is none; and prompts whether with no file at all it reads its standard input.
//
// evals is a program whose first word past its flags is code and no file, and begins what
// such a word begins with where it may be either. open is one whose flags go on behind any
// other word, as it runs no file whose own they would be.
type language struct {
	code, module, joined string
	apart                []string
	loads, script        string
	begins               string
	evals, open, prompts bool
}

// languageOf is a function, not a table built at start, as programRules is.
func languageOf(program string) (language, bool) {
	if strings.HasPrefix(program, "python") || strings.HasPrefix(program, "pypy") {
		return language{code: "c", module: "m", joined: "WXQ", apart: []string{"-W", "-X", "--check-hash-based-pycs"},
			prompts: true}, true
	}
	switch program {
	case "node", "nodejs", "tsx", "ts-node":
		return language{code: "ep", joined: "Cr", apart: []string{"-r", "--require", "--import", "--loader", "-C", "--conditions", "--env-file"}, prompts: true}, true
	case "deno":
		return language{code: "ep", script: "run", apart: []string{"-c", "--config", "--import-map", "-L", "--log-level", "--ext"}, prompts: true}, true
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
	case "r":
		return language{code: "e", joined: "dfgl", apart: []string{"-d", "-f", "-g", "-l"}, open: true, prompts: true}, true
	case "octave":
		return language{joined: "p", apart: []string{"-p", "--path", "--image-path", "--info-file"}, prompts: true}, true
	case "elixir":
		return language{code: "e", joined: "Srp", apart: []string{"-S", "-r", "-pr", "-pa", "-pz", "--name", "--sname", "--cookie", "--erl"}, prompts: true}, true
	case "erl":
		return language{apart: []string{"-s", "-run", "-pa", "-pz", "-name", "-sname", "-setcookie", "-config", "-boot"}, open: true, prompts: true}, true
	case "scala":
		return language{code: "e", joined: "DJSXi", apart: []string{"-cp", "-classpath", "-i", "-S", "--dep"}, script: "run", prompts: true}, true
	case "bb", "babashka":
		return language{code: "e", joined: "Sfmx", begins: "({[*@#", prompts: true,
			apart: []string{"-Sdeps", "-cp", "--classpath", "-m", "--main", "-x", "--exec", "--init", "--config", "--deps-root"}}, true
	case "clojure", "clj":
		return language{code: "e", joined: "AJMPSTXfim", apart: []string{"-Sdeps", "-cp", "--classpath", "-m", "--main", "-i", "--init"}, prompts: true}, true
	case "racket":
		return language{code: "e", joined: "CGIKSWXflpqrtu", apart: []string{"-l", "-p", "-I", "-S", "-X", "-W"}, loads: "-t --require -f --load", prompts: true}, true
	case "sbcl":
		return language{apart: []string{"--core", "--dynamic-space-size", "--control-stack-size", "--sysinit", "--userinit"}, loads: "--load", prompts: true}, true
	case "ocaml":
		return language{code: "e", joined: "Iiow", apart: []string{"-I", "-init", "-open", "-ppx", "-w"}, loads: ".cma .cmo", prompts: true}, true
	case "jshell":
		return language{joined: "CR", apart: []string{"--startup", "--feedback", "--class-path", "--module-path", "--add-modules"}, prompts: true}, true
	case "runghc", "runhaskell":
		return language{joined: "Xfi", apart: []string{"-f", "-X"}, prompts: true}, true
	case "dotnet":
		return language{script: "fsi", prompts: true}, true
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

// moduleLanguage is how a module of python's that runs code is told of it, and false for one
// that has its words for itself.
func moduleLanguage(module string) (language, bool) {
	switch module {
	case "timeit":
		return language{code: "s", joined: "nru", apart: []string{"-n", "--number", "-r", "--repeat", "-u", "--unit"}, evals: true, open: true}, true
	case "cProfile", "profile":
		return language{joined: "os", apart: []string{"-o", "--outfile", "-s", "--sort"}}, true
	case "pdb":
		return language{code: "c", apart: []string{"-c", "--command"}}, true
	case "trace":
		return language{joined: "fC", apart: []string{"-f", "--file", "-C", "--coverdir", "--ignore-module", "--ignore-dir"}}, true
	case "runpy":
		return language{}, true
	}
	return language{}, false
}

// moduleIn is the module that words, an interpreter's from its name on, start it with, which of
// them comes after that, and false where they start it with none.
func moduleIn(words []string) (module string, rest int, ok bool) {
	in, _ := languageOf(programName(words[0]))
	for i := 1; in.module != "" && i < len(words) && strings.HasPrefix(words[i], "-") && words[i] != "-"; i++ {
		w := words[i]
		if takesNext(w, in.apart) {
			i++
			continue
		}
		at := strings.IndexAny(w, in.code+in.module+in.joined)
		switch {
		case strings.HasPrefix(w, "--") || at < 0 || strings.Contains(in.joined, w[at:at+1]):
			continue
		case !strings.Contains(in.module, w[at:at+1]):
			return "", 0, false
		}
		if module, rest = w[at+1:], i+1; module == "" {
			module, rest = wordAt(words, i+1), min(i+2, len(words))
		}
		return module, rest, true
	}
	return "", 0, false
}

// languageIn is how words, an interpreter's from its name on, tell it of the code that it runs,
// and where those begin that do: behind a module, and behind the word that says that code comes.
func languageIn(words []string) (in language, from int) {
	if module, rest, ok := moduleIn(words); ok {
		in, ok := moduleLanguage(module)
		if !ok {
			rest = len(words)
		}
		return in, rest
	}
	name := programName(words[0])
	in, _ = languageOf(name)
	if rest, ok := after(words, "eval"); ok && name == "deno" {
		in.evals, in.prompts = true, false
		return in, len(words) - len(rest)
	}
	return in, 1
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
	if len(pos) > 0 && oneOf(pos[0], in.script) {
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

// codeGiven is whether one of args is a flag with the code that the language's program runs
// in the same word.
func (in language) codeGiven(args []string) bool {
	return slices.ContainsFunc(args, func(w string) bool {
		_, given := in.codeWith(w)
		return given
	})
}

// codeWith is the code that w has behind the flag which takes it, in the same word, and
// whether it has any: python's -c'print(1)', perl's -lne'print', node's --eval=….
func (in language) codeWith(w string) (code string, given bool) {
	if flag, value, ok := strings.Cut(w, "="); ok && strings.HasPrefix(flag, "--") && in.takesCode(flag) {
		return value, true
	}
	if len(w) < 2 || w[0] != '-' || w[1] == '-' {
		return "", false
	}
	// The first letter that takes a value has all that is left.
	i := strings.IndexAny(w, in.code+in.module+in.joined)
	if i < 1 || i+1 == len(w) || strings.IndexByte(in.code, w[i]) < 0 {
		return "", false
	}
	return w[i+1:], true
}

// codeIn is which of words, an interpreter's, are code, and the code in each: what follows
// the flag that takes it, alone or the last of a group (python -c, perl -ne, node --eval, php
// -r) or in the same word, up to the file it runs, whose own flags are its own; what a program
// has in the place of a file, as the list that a babashka runs; and any argument of many lines.
func codeIn(words []string) (at []int, code []string) {
	in, from := languageIn(words)
	is := func(i int, text string) { at, code = append(at, i), append(code, text) }
	past := false // the file it runs
	for i := 1; i < len(words); i++ {
		w, before := words[i], ""
		if i > from {
			before = words[i-1]
		}
		own := i >= from && !past
		text, given := in.codeWith(w)
		switch {
		case own && given:
			is(i, text)
		case strings.Contains(w, "\n"), own && (in.takesCode(before) || in.beginsCode(w)):
			is(i, w)
		case !own, len(w) > 1 && w[0] == '-', takesNext(before, in.apart), oneOf(before, in.loads), oneOf(path.Ext(w), in.loads), oneOf(w, in.script):
		case in.evals:
			is(i, w)
			past = !in.open
		default:
			past = !in.open
		}
	}
	return at, code
}

// beginsCode is whether w, in the place of a file, is code by how it begins.
func (in language) beginsCode(w string) bool {
	w = strings.TrimLeft(w, " \t")
	return w != "" && strings.IndexByte(in.begins, w[0]) >= 0
}

// takesCode is whether the word after flag is code.
func (in language) takesCode(flag string) bool {
	if oneOf(flag, "--eval -eval --print --setup --command") {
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

// marked are the languages whose # begins no comment but something of the code, a function
// or a map, and quoting those whose single quote and backquote do not go around a text: the
// one before a name in a list would have the next hide what is between them. In lettered the
// single quotes are around one character, and a double quote between two of them opens no text.
const (
	marked   = "node nodejs tsx ts-node deno bun lua luajit erl " + quoting
	quoting  = "clojure clj bb babashka racket sbcl " + lettered
	lettered = "scala ocaml jshell runghc runhaskell"
)

func stringsIn(code, language string, f func(text, name string)) {
	read := readsOf(language)
	for i := 0; i < len(code); {
		text, next, what := read.at(code, i)
		if what == codeString && !strings.Contains(text, "\n") {
			f(text, nameBefore(code[:i]))
		}
		i = next
	}
}

// reads is how a language is told from the strings and the comments in it.
type reads struct {
	slashes, hash, letters, python bool
	// patterns is whether a / begins one where no value is before it.
	patterns bool
	quotes   string
}

func readsOf(language string) reads {
	r := reads{slashes: oneOf(language, "node nodejs tsx ts-node deno bun php scala jshell"), hash: !oneOf(language, marked),
		letters: oneOf(language, lettered), python: strings.HasPrefix(language, "python"), quotes: "'\"`",
		patterns: oneOf(language, "node nodejs tsx ts-node deno bun ruby perl")}
	if oneOf(language, quoting) {
		r.quotes = `"`
	}
	return r
}

// codePart is what a piece of some code is.
type codePart uint8

const (
	codeItself codePart = iota
	codeString
	codeComment // or a letter that is escaped, or a quote that opens nothing
)

// at is what begins at i, the text of it where that is a string, and where what follows starts.
func (r reads) at(code string, i int) (text string, next int, what codePart) {
	begins := i == 0 || strings.IndexByte(" \t\n;", code[i-1]) >= 0
	switch c := code[i]; {
	case begins && (r.hash && c == '#' || r.slashes && strings.HasPrefix(code[i:], "//")):
		end := strings.IndexByte(code[i:], '\n')
		if end < 0 {
			return "", len(code), codeComment
		}
		return "", i + end, codeComment
	case r.slashes && strings.HasPrefix(code[i:], "/*"):
		end := strings.Index(code[i+2:], "*/")
		if end < 0 {
			return "", len(code), codeComment
		}
		return "", i + end + len("/**/"), codeComment
	case c == '/' && r.patterns && patternBegins(code[:i]):
		return "", patternEnd(code, i), codeComment
	case c == '\\':
		return "", min(i+2, len(code)), codeComment
	case c == '\'' && r.letters && strings.HasPrefix(code[i:], `'"'`):
		return "", i + len(`'"'`), codeComment
	case strings.IndexByte(r.quotes, c) >= 0:
		text, next, ok := stringAt(code, i, r.python)
		if !ok {
			return "", next, codeComment
		}
		return text, next, codeString
	}
	return "", i + 1, codeItself
}

// patternBegins is whether a / behind code begins a pattern, and divides nothing: there is no
// value before it. A < before it is a tag's.
func patternBegins(code string) bool {
	code = strings.TrimRight(code, " \t")
	return code == "" || strings.IndexByte("(,=:[!&|?{};+-*%~^\n", code[len(code)-1]) >= 0 || strings.HasSuffix(code, "return")
}

// patternBytes is how long a pattern may be, for its end to be looked for.
const patternBytes = 1 << 10

// patternEnd is where the pattern that begins at i ends: at the / behind it that is in no
// brackets, or at the first one where they are not closed, or at once where its line has none.
func patternEnd(code string, i int) int {
	first, class := i+1, false
	for j := i + 1; j < min(len(code), i+patternBytes) && code[j] != '\n'; j++ {
		switch c := code[j]; {
		case c == '\\':
			j++
		case c == '[':
			class = true
		case c == ']':
			class = false
		case c == '/' && !class:
			return j + 1
		case c == '/' && first == i+1:
			first = j + 1
		}
	}
	return first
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
