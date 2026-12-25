package textclean

import (
	"regexp"
	"strings"

	"github.com/this-is-tobi/rta/internal/credname"
)

// passwordRules are the passwords that a command line gives with no name beside them:
// what follows an option whose letter means one to that program alone, the second half
// of a user:password, a word in the place a program takes one.
//
// Each is read after the name of its program and in the same command, since the same
// letter is another thing everywhere else (credname.PasswordOption).
func passwordRules(re func(string) *regexp.Regexp) []rule {
	option := func(needs, programs, option string, value func(s string, m []int, in byte) (from, to int)) rule {
		return rule{needs: needs, at: re(`\b(?:` + programs + `)\b[^|;&\n]*?\s` + option), value: value, refuses: nextFlag}
	}
	next, attached := wordAfter(`^[ \t]+`), wordAfter(`^[ \t]*`)
	pair := userPassword(':')
	rules := []rule{}
	for _, o := range credname.PasswordOptions() {
		programs := strings.Join(o.Programs, "|")
		if o.After != "" {
			programs = `(?:` + programs + `)\b[^|;&\n]*?\b` + o.After
		}
		r := option(o.Letter, programs, o.Letter, attached)
		if o.Attached {
			r.value, r.refuses = word, nil
		}
		rules = append(rules, r)
	}
	return append(rules, []rule{
		option(`openssl`, `openssl[ \t]+enc`, `-[kK]`, next),
		// The name of httpie's program is how every address begins, so it is one only
		// where words follow it.
		{needs: `-a`, at: re(`(?:^|[\s;&|(])(?:https?|xhs?)(?:[ \t]+[^\s|;&]+)*?[ \t]+-a`), value: next, refuses: nextFlag},
		// A user and a password in one word. mysql's -uroot has no colon.
		{needs: `-u`, at: re(`(?:^|\s)(?:-u[ \t]*|--(?:proxy-)?user[= \t][ \t]*)`), value: pair, refuses: maskedAlready},
		{needs: `curl`, at: re(`\bcurl\b[^|;&\n]*?\s-[a-zA-Z]*[uU][ \t]+`), value: pair, refuses: maskedAlready},
		option(`smbclient`, `smbclient|smbget|rpcclient`, `(?:-U|--user(?:name)?)(?:[ \t]+|=)`, userPassword('%')),
		// Handed to a program that reads it from what it is fed.
		{needs: `|`, at: re(`\b(?:echo|printf)(?:[ \t]+-[a-zA-Z]+)*[ \t]+`), value: piped(re)},
		{needs: `<<<`, at: re(`(?:` + readsPassword + `)[^|;&\n]*?<<<[ \t]*`), value: word},
		// By the place it is in.
		{needs: `htpasswd`, at: re(`\bhtpasswd\b[^|;&\n]*?\s-[a-zA-Z0-9]*b[a-zA-Z0-9]*`), value: lastWord},
		{needs: `vault`, at: re(`\bvault[ \t]+login[ \t]+`), value: word, refuses: func(v string) bool { return nextFlag(v) || strings.Contains(v, "=") }},
		{needs: `login`, at: re(`\blogin\s+\S+\s+password\s+`), value: word},
		// A setting's value after its name: fish's and csh's variables, and the
		// `config set` of a program. What rta is told to do about a secret is none.
		{needs: `set`, at: re(`(?:\bsetenv|\bset(?:[ \t]+(?:-[a-zA-Z]+|--(?:export|global|universal|local)))+|\bconfig(?:ure)?[ \t]+set)[ \t]+(?P<name>[A-Za-z0-9_.:/@\-]+)[ \t]+`), value: word,
			named:   func(name string) bool { return assignedName(name) && !strings.HasPrefix(name, "hooks.rules.") },
			refuses: func(v string) bool { return nextFlag(v) || strings.HasPrefix(v, "(") }},
	}...)
}

// userPassword reads the password of a user:password given as a word, whichever parts
// of the word are quoted: 'ada:a b', "ada":"$PW", ada:'a b'. The quote that closes a word
// quoted whole is left where it was.
//
// Two words with a colon in them hold none. In `date -u +%H:%M`, as in every script that
// writes the time, the -u is for UTC. And after the -u of a scanner is an address.
func userPassword(colon byte) func(s string, m []int, in byte) (from, to int) {
	return func(s string, m []int, in byte) (int, int) {
		start, end := m[1], commandWord(s, m[1], in)
		i := strings.IndexByte(s[start:end], colon)
		if i < 0 {
			return start, start
		}
		from := start + i + 1
		switch q := s[start]; {
		case (q == '"' || q == '\'') && closing(s, start+1, q) == end-1:
			end--
		case strings.HasPrefix(s[start:], `\"`) && strings.HasSuffix(s[from:end], `\"`):
			end -= 2
		}
		if from >= end {
			return start, start
		}
		user, password := unquote(s[start:from-1]), unquote(s[from:end])
		if strings.HasPrefix(user, "+%") || strings.HasPrefix(password, "//") && isWeb(user) {
			return start, start
		}
		return from, end
	}
}

// readsPassword is a command that takes a password from what it is fed.
const readsPassword = `\s--(?:password|token|secret)-stdin\b|\s--with-token\b|\bsudo(?:[ \t]+-\S+)*?[ \t]+-[a-zA-Z]*S\b|\bchpasswd\b`

// piped reads what a command prints as the value where the next one takes a password
// from it: `echo … | sudo -S make install`.
func piped(re func(string) *regexp.Regexp) func(s string, m []int, in byte) (from, to int) {
	reads := re(`^[ \t]*\|[^|;&\n]*?(?:` + readsPassword + `)`)
	return func(s string, m []int, in byte) (int, int) {
		from, to := words(s[:min(len(s), m[1]+lookedAhead)], m[1], in)
		if from == to || !reads.MatchString(s[to:min(len(s), to+lookedAhead)]) {
			return from, from
		}
		return m[1], to
	}
}

// lookedAhead is how much of a line is read again for the command that one is piped to,
// for each one there: a line can be a whole file.
const lookedAhead = 1 << 10

func unquote(s string) string { return strings.Trim(s, `\"'`) }

func inWord(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c|0x20 && c|0x20 <= 'z'
}

func isWeb(scheme string) bool {
	return scheme == "http" || scheme == "https" || scheme == "ws" || scheme == "wss"
}

// commandWord is where the shell word at i ends, as wordEnd has it, and past the
// blanks of a command whose output is a part of the word: $(id -u):x.
func commandWord(s string, i int, in byte) int {
	for {
		end := wordEnd(s, i, in)
		open := strings.LastIndex(s[i:end], "$(")
		if open < 0 || strings.IndexByte(s[i+open:end], ')') >= 0 {
			return end
		}
		closes := strings.IndexByte(s[end:min(len(s), end+lookedAhead)], ')')
		if closes < 0 {
			return end
		}
		i = end + closes + 1
	}
}

// lastWord reads the last word of a command as the value: `htpasswd -nb user password`,
// with a file before them or none.
func lastWord(s string, m []int, in byte) (from, to int) { return words(s, m[1], in) }

// words goes over the words of a command from the one at i, and is where the last of
// them is.
func words(s string, i int, in byte) (from, to int) {
	for from, to = i, i; ; {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		end := wordEnd(s, i, in)
		if end == i {
			return from, to
		}
		from, to, i = i, end, end
	}
}

// joined reads what goes on in the same word past the quote that closes a header, which
// is as much of its value: 'X-Api-Key: '"$KEY". In a program's text and in a page a quote
// is followed by an operator, a comma or a backtick, and nothing is joined to it.
func joined(s string, m []int, in byte) (from, to int) {
	if m[1] == len(s) {
		return m[1], m[1]
	}
	switch c := s[m[1]]; {
	case c == '"', c == '\'', c == '$', c == '\\', inWord(c):
		return m[1], commandWord(s, m[1], in)
	}
	return m[1], m[1]
}
