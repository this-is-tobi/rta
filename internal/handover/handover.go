// Package handover is the grammar of the command lines that hand entries of the
// secret store to a program: `rta kv exec` and `rta kv headers`.
//
// Apart from the commands, because such a line is written to be run by somebody
// else, a crontab or an MCP client, and more than the commands reads it. The
// audit of the clients' files does, to judge the server a line starts and not the
// rta in front of it, and a listing of the store, to say who reads an entry. Each
// reading it its own way, they would disagree on what one names.
package handover

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/textclean"
)

// Entry is an entry of the store as a command line names it.
type Entry struct {
	// Variable is the one it asks for, "" for the entry's own.
	Variable string
	Key      string
}

var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// IsVariable reports whether name is what every shell takes for the name of an
// environment variable.
func IsVariable(name string) bool { return variableName.MatchString(name) }

// ParseEntry reads a word of `kv exec`, key or var=key, and false for one that has
// a = and is neither.
func ParseEntry(word string) (Entry, bool) {
	variable, key, named := strings.Cut(word, "=")
	if !named {
		return Entry{Key: word}, word != ""
	}
	return Entry{Variable: variable, Key: key}, IsVariable(variable) && key != ""
}

// IsValue reports whether key is no name but a secret itself, by its shape: a token,
// or a URL with a password in it. GITHUB_TOKEN=ghp_… is what somebody writes who
// takes the word for an assignment, and whoever reads the line must not repeat it.
func IsValue(key string) bool {
	if textclean.HasToken(key) {
		return true
	}
	u, err := url.Parse(key)
	if err != nil || u.Host == "" {
		// What does not parse still has its password: one with a % or a # in it.
		_, rest, ok := strings.Cut(key, "://")
		return ok && strings.Contains(rest, "@")
	}
	_, password := u.User.Password()
	return password
}

// Exec reads args, those a program is started with, as rta's `kv exec`: the
// entries it hands over and the command it becomes.
//
// By the words and not by the program's name, which is whatever the package, the
// build or the person who installed it made it. They are the first two, after any
// of rta's own flags, so that a program that is given `kv exec` further along, as
// `docker run image kv exec …` is, is not taken for one that runs it here.
func Exec(args []string) (entries []Entry, command []string, ok bool) {
	command, ok = Command(args)
	words, _ := split(args)
	if !ok || len(words) < 3 {
		return nil, nil, false
	}
	for _, word := range words[2:] {
		e, ok := ParseEntry(word)
		if !ok {
			return nil, nil, false
		}
		entries = append(entries, e)
	}
	return entries, command, true
}

// Command is the command that `kv exec` in args runs, whatever it is handed: for a
// reader that has to know what runs, also where a word is no entry it can read.
func Command(args []string) ([]string, bool) {
	words, dash := split(args)
	if dash < 0 || dash == len(args)-1 || len(words) < 2 || words[0] != "kv" || words[1] != "exec" {
		return nil, false
	}
	return args[dash+1:], true
}

// The flags every command of rta's has that take their value as a word of its own,
// the short ones by their letter. A test holds them to the command line they are
// read from.
var valueFlags = []string{"--output", "--columns"}

const valueLetters = "o"

// split is the words of a command line of rta's that are no flag and no flag's
// value, up to the `--` that ends them, and where that is, -1 for nowhere. It is
// not always the first: in `--columns -- kv exec key -- server` that one is a
// column's name, and a reader that stops at it does not see what rta runs.
func split(args []string) (words []string, dash int) {
	for i := 0; i < len(args); i++ {
		switch word := args[i]; {
		case word == "--":
			return words, i
		case takesNext(word):
			i++
		case word == "-" || !strings.HasPrefix(word, "-"):
			words = append(words, word)
		}
	}
	return words, -1
}

// takesNext reports whether word is a flag whose value is the word after it: by
// itself, or as the last of several letters, `-yo json`.
func takesNext(word string) bool {
	if strings.HasPrefix(word, "--") || !strings.HasPrefix(word, "-") {
		return slices.Contains(valueFlags, word)
	}
	at := strings.IndexAny(word, valueLetters)
	return at > 0 && at == len(word)-1
}

// InHeader is an entry's place in a header `kv headers` is given: {key}.
var InHeader = regexp.MustCompile(`{([^{}]+)}`)

// headersLine is `rta kv headers` in a line for a shell, and what follows it up to
// the end of that command. A ; or a | in quotes is part of a header.
var headersLine = regexp.MustCompile(`\bkv\s+headers\s((?:'[^']*'|"[^"]*"|[^;|&\n'"])*)`)

// AddHeaders is line, one for a shell, with headers added to those it has rta's `kv
// headers` print, and false where that command is not the last of it.
func AddHeaders(line string, headers ...string) (string, bool) {
	line = strings.TrimSpace(line)
	commands := headersLine.FindAllStringIndex(line, -1)
	if len(commands) == 0 || commands[len(commands)-1][1] != len(line) {
		return "", false
	}
	return strings.Join(append([]string{line}, headers...), " "), true
}

// Headers are the entries a line for a shell has rta's `kv headers` put in
// headers. A ${VARIABLE} of the shell's is none.
func Headers(line string) []Entry {
	var entries []Entry
	for _, command := range headersLine.FindAllStringSubmatch(line, -1) {
		text := command[1]
		for _, at := range InHeader.FindAllStringSubmatchIndex(text, -1) {
			if at[0] > 0 && text[at[0]-1] == '$' {
				continue
			}
			entries = append(entries, Entry{Key: text[at[2]:at[3]]})
		}
	}
	return entries
}

// HeadersCall reads line, one for a shell, as rta's `kv headers` and nothing beside
// it: the variables it sets for that, NAME=value each, and the headers it asks for as
// they are written. False for a line that does anything else, or that only a shell
// can read.
func HeadersCall(line string) (set, headers []string, ok bool) {
	words, ok := shellWords(line)
	if !ok {
		return nil, nil, false
	}
	for len(words) > 0 {
		if name, _, assigns := strings.Cut(words[0], "="); !assigns || !IsVariable(name) {
			break
		}
		set, words = append(set, words[0]), words[1:]
	}
	if len(words) < 3 || words[1] != "kv" || words[2] != "headers" {
		return nil, nil, false
	}
	headers, _ = split(words[3:])
	return set, headers, true
}

// shellWords is line as a shell takes it apart, and false for one with something in it
// that a shell does more with: another command, a variable, a substitution.
func shellWords(line string) (words []string, ok bool) {
	var word strings.Builder
	started := false
	end := func() {
		if started {
			words = append(words, word.String())
		}
		word.Reset()
		started = false
	}
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == ' ' || c == '\t':
			end()
			continue
		case c == '\'' || c == '"':
			length := strings.IndexByte(line[i+1:], c)
			if length < 0 {
				return nil, false
			}
			quoted := line[i+1 : i+1+length]
			if c == '"' && strings.ContainsAny(quoted, "$`\\") {
				return nil, false
			}
			word.WriteString(quoted)
			i += length + 1
		case strings.IndexByte("$`\\;|&<>()#*?[~\n\r", c) >= 0:
			return nil, false
		default:
			word.WriteByte(c)
		}
		started = true
	}
	end()
	return words, true
}
