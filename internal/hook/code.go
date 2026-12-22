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
	"strings"

	"github.com/this-is-tobi/rta/internal/credname"
)

// interprets is a program that runs a language's code, given in an argument or
// on its standard input.
func interprets(name string) bool {
	return strings.HasPrefix(name, "python") || oneOf(name, "node ruby perl php")
}

// isCode is whether w, the argument of an interpreter that comes after before,
// is code: what follows the flag that takes it, alone or the last of a group
// (python -c, perl -ne, node --eval, php -r), or any argument of many lines.
func isCode(before, w string) bool {
	switch {
	case strings.Contains(w, "\n") || before == "--eval" || before == "--print":
		return true
	case len(before) < 2 || before[0] != '-' || before[1] == '-':
		return false
	}
	return strings.IndexByte("ceEpr", before[len(before)-1]) >= 0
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
	slashes, hash := oneOf(language, "node php"), language != "node"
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
