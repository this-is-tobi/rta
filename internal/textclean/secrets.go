package textclean

import (
	"regexp"
	"strings"
	"sync"

	"github.com/this-is-tobi/rta/internal/credname"
)

// Secrets masks what Credentials masks and what a command line or a sentence
// carries beyond it: an assignment or a flag named for a credential
// (`PGPASSWORD=…`, `--token …`), a credential header anywhere on a line, a JSON
// field so named, the password forms that take no name (`mysql -p…`,
// `docker login -p …`, `curl -u user:…`), and the tokens whose shape says what they
// are wherever they stand (GitHub's, GitLab's, Slack's, a model provider's, an
// AWS access key, a JWT, a private key block, and those of the other services that
// give theirs a prefix).
//
// For the text an AI CLI reports to its hooks, which rta keeps for the person
// to read later: a shell command an agent ran, the title of a prompt, the
// pattern of a search. Credentials was written for a URL or a header in a call
// to rta, where the field already says what it holds; an agent's command line
// says nothing of the kind, and it is where a token typed by the person, or
// read by the agent from a file, most often ends up.
//
// A heuristic, and meant as one, leaning to the side of masking: a variable
// named MONKEY loses its value because its name holds "key", which costs the
// record nothing, while a token it did not recognise would cost the person the
// token. It never decides anything; it only shapes what is written down.
//
// **It masks until nothing more is masked.** Its rules overlap, each with its
// own idea of where a value ends — a quoted header's runs to its quote, -u's
// password to the end of a shell word — and the text one rule's mask leaves
// could read to another as more of a value it would have masked. One pass left
// that to the next reader to find; masking to a fixed point means the text
// holds nothing these rules would mask. The rules are written so that one pass
// is the fixed point, and the second only says so: the bound is for a pair of
// rules that still feed each other, which FuzzSecrets is there to find.
func Secrets(s string) string {
	for range maxSecretPasses {
		next := maskOnce(s)
		if next == s {
			break
		}
		s = next
	}
	return s
}

const maxSecretPasses = 4

func maskOnce(s string) string {
	if s == "" {
		return s
	}
	p := secretShapes()
	s = p.privateKey.ReplaceAllString(s, "-----BEGIN ${kind}PRIVATE KEY-----"+Masked+"${end}")
	s = Credentials(s)
	for _, r := range p.rules {
		s = p.mask(r, s)
	}
	s = p.webhooks.ReplaceAllString(s, "${at}"+Masked)
	return p.tokens.ReplaceAllString(s, Masked)
}

// HasToken reports whether s holds a token of a shape that says so by itself, the address
// of a webhook, or a private key.
func HasToken(s string) bool {
	p := secretShapes()
	return p.tokens.MatchString(s) || p.webhooks.MatchString(s) || p.privateKey.MatchString(s)
}

// rule is one way a credential's value is written down, read in two steps:
// where a value starts — a name and what separates it from its value — and
// then the value, from there.
//
// **Two steps, because one let a name hide another.** A regular expression's
// matches do not overlap, and a match whose name was no credential's still
// took its value: `--verbose --token abc` read `--token` as --verbose's value
// and never looked at it again, and `http://api Authorization:x` read the rest
// of the line as the value of a header called http. A start ends where its
// value begins, so no start holds another, and a value is read only for a name
// that is a credential's.
type rule struct {
	// needs is a piece of every text at matches, and a text without it is not
	// searched: the hook that masks a command waits for it, and most hold none.
	needs string
	// at ends where a value begins; its `name` group, when it has one, is what
	// the value is called.
	at *regexp.Regexp
	// value is the value's span in s, for a start that m matched and that stands
	// in the quote in, or outside any (quotes).
	value func(s string, m []int, in byte) (from, to int)
	// named says a name is a credential's; nil for a form that holds one
	// whatever it is called.
	named func(name string) bool
	// refuses says a value is not this name's after all.
	refuses func(value string) bool
}

// mask replaces each value the rule finds with Masked. Only the value's span
// changes, so what surrounds it — a quote, a flag, the name — stays as the
// text had it. A start inside a value already masked is not read again.
func (p secretPatterns) mask(r rule, s string) string {
	if !strings.Contains(s, r.needs) {
		return s
	}
	nameAt := r.at.SubexpIndex("name")
	open := quotes{s: s}
	var b strings.Builder
	last := 0
	for _, m := range r.at.FindAllStringSubmatchIndex(s, -1) {
		if m[0] < last {
			continue
		}
		if r.named != nil && (nameAt < 0 || m[2*nameAt] < 0 || !r.named(s[m[2*nameAt]:m[2*nameAt+1]])) {
			continue
		}
		from, to := r.value(s, m, open.at(m[1]))
		if from == to || r.refuses != nil && r.refuses(s[from:to]) || r.named != nil && p.nothing.MatchString(s[from:to]) {
			continue
		}
		if r.named != nil && p.count.MatchString(s[from:to]) && credname.Counted(s[m[2*nameAt]:m[2*nameAt+1]]) {
			continue
		}
		b.WriteString(s[last:from])
		b.WriteString(Masked)
		last = to
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// matching reads a value by a pattern anchored where its start ends, as its
// `value` group.
func matching(pattern string) func(s string, m []int, in byte) (from, to int) {
	re := regexp.MustCompile(pattern)
	group := re.SubexpIndex("value")
	return func(s string, m []int, _ byte) (int, int) {
		v := re.FindStringSubmatchIndex(s[m[1]:])
		if v == nil || v[2*group] < 0 {
			return m[1], m[1]
		}
		return m[1] + v[2*group], m[1] + v[2*group+1]
	}
}

// wordAfter reads the value past what separator matches as a word of a shell's.
func wordAfter(separator string) func(s string, m []int, in byte) (from, to int) {
	re := regexp.MustCompile(separator)
	return func(s string, m []int, in byte) (int, int) {
		sep := re.FindStringIndex(s[m[1]:])
		if sep == nil {
			return m[1], m[1]
		}
		from := m[1] + sep[1]
		return from, wordEnd(s, from, in)
	}
}

// word reads the value as a word of a shell's.
func word(s string, m []int, in byte) (from, to int) { return m[1], wordEnd(s, m[1], in) }

// quoted reads the value of a name that a quote is opened right before, where the
// start begins, as all there is to the quote that closes it: `-e "NAME=a b"`.
func quoted(s string, m []int, in byte) (from, to int) {
	if in == 0 {
		return word(s, m, in) // the quote before the name closed another string
	}
	end := closing(s, m[1], s[m[0]])
	if end < len(s) && !closes(s, end) {
		return m[1], wordEnd(s, end+1, 0)
	}
	return m[1], end
}

// closing is where the quote that a string was opened with before i closes it, and
// the end of s when nothing does.
func closing(s string, i int, quote byte) int {
	for i < len(s) {
		n := 0
		if quote == '\'' {
			n = quoteInQuotes(s[i:])
		}
		switch {
		case n > 0:
			i += n
		case s[i] == quote:
			return i
		case s[i] == '\\' && quote == '"':
			i += 2
		default:
			i++
		}
	}
	return len(s)
}

// quoteInQuotes is how long the piece is that s begins with, where it is the one that puts
// a single quote in a string in single quotes: the string closed, a quote that is escaped
// or in the other quotes, and the string opened again. 0 for any other.
func quoteInQuotes(s string) int {
	for _, piece := range []string{`'\''`, `'"'"'`} {
		if strings.HasPrefix(s, piece) {
			return len(piece)
		}
	}
	return 0
}

// quotes reads which quote each place of a command line stands in, from its start.
type quotes struct {
	s    string
	next int
	in   byte
}

// at is the quote i stands in, 0 for none, for an i no smaller than the last one.
//
// Of text that is no shell's an apostrophe opens a quote that nothing closes, and
// what follows is read inside out. wordEnd is written for that: read wrong, a value
// is masked past its end and not short of it.
func (q *quotes) at(i int) byte {
	for q.next < i {
		c := q.s[q.next]
		switch {
		case c == '\\' && q.in != '\'':
			q.next++
		case q.in == 0 && c == '#' && (q.next == 0 || strings.IndexByte(" \t\n;", q.s[q.next-1]) >= 0):
			if line := strings.IndexByte(q.s[q.next:], '\n'); line >= 0 {
				q.next += line
			} else {
				q.next = len(q.s)
			}
		case q.in == 0 && (c == '"' || c == '\''):
			q.in = c
		case q.in == c:
			q.in = 0
		}
		q.next++
	}
	return q.in
}

// wordEnd is where the shell word at i ends: the next space or operator outside
// quotes. A word goes on past a closing quote — 'part1'part2 is one value — and
// past what a backslash escapes, and masking up to either showed the rest of it.
//
// In the quote in, the word is of a command for another shell, which has quotes of
// its own, and it ends where in closes too: `bash -c "TOKEN=x" && make` runs a make
// that is no part of the value.
//
// A quote with nothing to close it runs to the end: the hook masks the first line
// of a command alone, and a quote opened there may close on a line it does not keep
// — what it opened is a value all the same, and the part of it on the kept line is
// the part that is shown.
func wordEnd(s string, i int, in byte) int {
	for !endsWord(s, i) {
		switch rest := s[i:]; {
		case in != 0 && s[i] == in && closes(s, i):
			return i
		case in == '"' && strings.HasPrefix(rest, `\"`):
			i = closed(s, i+2, `\"`, in)
		case in == 0 && strings.HasPrefix(rest, "$'"):
			i = closed(s, i+2, `'`, '\\')
		case s[i] == '"' || s[i] == '\'':
			i = closed(s, i+1, s[i:i+1], in)
		case s[i] == '\\' && (in != '\'' || !strings.HasPrefix(rest, `\'`)):
			i += 2
		default:
			i++
		}
	}
	return min(i, len(s))
}

// closed is where the string that begins at i ends, past the quote that closes it.
// One opened in the quote in does not outlast that one. A backslash escapes in
// double quotes and in a $'…', which in says as '\\'.
func closed(s string, i int, quote string, in byte) int {
	for i < len(s) {
		switch {
		case strings.HasPrefix(s[i:], quote):
			return i + len(quote)
		case s[i] == in && in != '\\' && closes(s, i):
			return i
		case s[i] == '\\' && (quote == `"` || in == '\\'):
			i += 2
		default:
			i++
		}
	}
	return len(s)
}

// closes is whether the quote at i is one that ends a word, and not one that opens
// a string in it or that more of the word follows: what comes after it ends one, in a
// command line or in a list of arguments.
func closes(s string, i int) bool {
	return endsWord(s, i+1) || strings.IndexByte(",]}", s[i+1]) >= 0
}

// endsWord is whether a word that reaches i ends there.
func endsWord(s string, i int) bool {
	return i >= len(s) || strings.IndexByte(" \t\n\f\r|;&<>)", s[i]) >= 0
}

// assignedName says a name given a value with = is a credential's. A variable's is
// held to the header list. One with a dot or a dash in it is a setting's, a chart's
// or a property, by its last part (`auth.password`, `auth.enabled`), and held to
// the narrower list as a flag's is: `user.signingkey` names a key and holds none.
func assignedName(name string) bool {
	if !strings.ContainsAny(name, ".-") {
		return credname.Header(name)
	}
	return credentialFlag(name[strings.LastIndexByte(name, '.')+1:])
}

// credentialFlag is credname's list for options, the narrower one: a flag named for
// a key or a session is as often a switch that takes no value
// (`--show-signature`), and masking the word after it would rewrite the
// command. Every other name is held to the header list, the broader one: a
// variable or a JSON field named for a key, a session or a cookie is as likely
// to hold one as a header is, and the cost of masking one that did not is a
// value nobody needed.
func credentialFlag(name string) bool {
	return credname.Option(strings.TrimLeft(name, "-"))
}

// nextFlag is a value that is itself a flag: the next option, not this one's
// value — `docker login --password-stdin -u me` names no password.
func nextFlag(value string) bool { return strings.HasPrefix(value, "-") }

// maskedAlready is a value that another rule has read.
func maskedAlready(value string) bool { return strings.HasPrefix(value, Masked) }

type secretPatterns struct {
	privateKey, webhooks, tokens *regexp.Regexp
	// nothing is a value that says no secret, whatever the name before it.
	nothing *regexp.Regexp
	// count is a value that begins with a number too short to be a token, and with nothing
	// that belongs to it behind that: how many tokens, under a name that may say so.
	count *regexp.Regexp
	rules []rule
}

// secretShapes is compiled on first use and not at init: the receiver of the
// CLIs' hooks is a process started for every tool call an agent makes, and
// cmd/rta's init trace holds every package's work before main to a budget.
var secretShapes = sync.OnceValue(func() secretPatterns {
	const headerName = `(?P<name>[A-Za-z][A-Za-z0-9_\-]*)[ \t]*:`
	const assignment = `(?:export[ \t]+)?(?P<name>[A-Za-z_][A-Za-z0-9_.\-]*)=`
	re := regexp.MustCompile
	return secretPatterns{
		// Whether a setting is on; the pattern a search has for what follows a name,
		// which is a single one and no more; where a printf puts a value; how many
		// arguments a shell has, or how its last command ended; what a loop goes over.
		nothing: re(`^[ \t]*(?:(?i:yes|no|true|false|on|off|none|null|nil)` +
			`|(?:\(?(?:\.|\\[sSwWdD]|\[\^?[^\]\w\s]{1,3}\])?(?:[*+]\??)\)?)?[$"]?` +
			`|%[a-zA-Z]{1,2}(?:\\n)?` +
			`|\$[?#]` +
			`|=[ \t]*range[ \t]+[\w.]+[ \t]*\{?)[ \t]*$`),
		count: re(`^[ \t]*(?:[0-9][0-9_]{0,11}[kKmM]?|"[0-9][0-9_]{0,11}[kKmM]?"|'[0-9][0-9_]{0,11}[kKmM]?')(?:,?(?:$|[\s)}\]])|\\n)`),
		// A whole block, or what is left of one cut short: the body is the
		// secret, the markers say what it was.
		privateKey: re(`-----BEGIN (?P<kind>[A-Z0-9 ]*)PRIVATE KEY-----(?s:.*?)(?P<end>-----END [A-Z0-9 ]*PRIVATE KEY-----|\z)`),
		rules: append([]rule{
			{needs: `"`, at: re(`"(?P<name>[A-Za-z0-9_\-]+)"\s*:\s*"`), value: matching(`^(?P<value>(?:[^"\\]|\\.)*)`), named: credname.Header},
			// The same in a double-quoted word, with each of its quotes escaped, and
			// one in a value escaped twice; and with single quotes, as a program
			// writes one.
			{needs: `\"`, at: re(`\\"(?P<name>[A-Za-z0-9_\-]+)\\"\s*:\s*\\"`), value: matching(`^(?P<value>(?:\\\\\\"|[^"\\]|\\[^"])*)`), named: credname.Header},
			{needs: `'`, at: re(`'(?P<name>[A-Za-z0-9_\-]+)'\s*:\s*'`), value: matching(`^(?P<value>(?:[^'\\]|\\.)*)`), named: credentialFlag},
			// Credentials masks a header at the start of a line; these are one
			// inside a command or a sentence.
			//
			// Inside quotes the value runs to the quote that closes them, the
			// other quote included. Bare — httpie's `Authorization:'Bearer x'`, a
			// header in a sentence — it runs to the end of the line, quotes and
			// all: stopping at a quote missed httpie's quoted value whole, and
			// left the quoted part of a bare one for -u's word to take and the
			// rest for a second pass, one quote at a time.
			{needs: `'`, at: re(`'` + headerName), value: matching(`^[ \t]*(?P<value>(?:[^'\r\n]|'\\''|'"'"')+)`), named: credname.Header},
			{needs: `'`, at: re(`'` + headerName + `[^'\r\n]*'`), value: joined, named: credname.Header},
			{needs: `\"`, at: re(`\\"` + headerName), value: matching(`^[ \t]*(?P<value>(?:[^"\\\r\n]|\\[^"\r\n])+)`), named: credname.Header},
			{needs: `"`, at: re(`(?:^|[^\\])"` + headerName), value: matching(`^[ \t]*(?P<value>(?:[^"\\\r\n]|\\[^\r\n]|\\$)+)`), named: credname.Header},
			{needs: `"`, at: re(`(?:^|[^\\])"` + headerName + `(?:[^"\\\r\n]|\\[^\r\n])*"`), value: joined, named: credname.Header},
			// A field in braces, whose name is held to the narrower list, as an option's is.
			{needs: `"`, at: re(`[{,][ \t]*(?P<name>[A-Za-z_][A-Za-z0-9_\-]*)[ \t]*:[ \t]*"`), value: matching(`^(?P<value>(?:[^"\\]|\\.)*)`), named: credentialFlag},
			// The path of a field is none, in the braces where jq is told what to make:
			// '{id, key: .metadata.key}'.
			{needs: `:`, at: re(`(?m)(?:^|[\s(]|\\n|\s--?[A-Za-z][A-Za-z0-9_\-]*=)` + headerName), value: matching(`^[ \t]*(?P<value>[^\r\n]+)`), named: credname.Header, refuses: re(`^\.[A-Za-z_][\w.\[\]]*[ \t]*[,}]`).MatchString},
			// npm's, whose names begin with the address of a registry.
			{needs: `_`, at: re(`:(?P<name>_(?:authToken|auth|password))=`), value: word, named: credname.Header},
			{needs: `-`, at: re(`(?:^|[\s"'])(?P<name>--?[A-Za-z][A-Za-z0-9_\-]*)`), value: wordAfter(`^(?:=|[ \t]+)`), named: credentialFlag, refuses: nextFlag},
			// A name after a quote is of a value quoted whole, blanks and all, but in
			// a command for a shell, which has words of its own.
			{needs: `=`, at: re(`(?:\s-[A-Za-z]*c|\beval|\bssh\b[^|;&\n"']*)[ \t]+["']` + assignment), value: word, named: assignedName},
			{needs: `=`, at: re(`["']` + assignment), value: quoted, named: assignedName, refuses: maskedAlready},
			{needs: `=`, at: re(`[A-Za-z0-9_]=` + assignment), value: word, named: assignedName},
			{needs: `=`, at: re("(?:^|[\\s;&|(,`]|\\\\n|\\$env:|\\s--?[A-Za-z][A-Za-z0-9_\\-]*=|\\s-[eD])" + assignment), value: word, named: assignedName},
		}, passwordRules(re)...),
		// Whoever has the address can post to it, so the service gives it out as it does
		// a token. What is before that part says which service it is.
		webhooks: re(`(?P<at>\bhooks\.slack\.com/(?:services|workflows|triggers)/` +
			`|\bdiscord(?:app)?\.com/api/(?:v[0-9]+/)?webhooks/[0-9]+/` +
			`|\bapi\.telegram\.org/(?:file/)?bot` +
			`|\.webhook\.office\.com/webhookb2/)[A-Za-z0-9/_:@.%-]{20,}`),
		// A boundary in front, so that a word merely containing a prefix — the
		// sk- of risk-assessment — is not taken for a key.
		tokens: re(`\b(?:` +
			`gh[pousr]_[A-Za-z0-9]{36,}` +
			`|github_pat_[A-Za-z0-9_]{22,}` +
			`|gl(?:pat|dt|rt|ptt|ft|cbt|imt|oas|soat)-[A-Za-z0-9_\-]{20,}` +
			`|xox[abposr]-[A-Za-z0-9\-]{10,}` +
			`|sk-[A-Za-z0-9_\-]{20,}` +
			`|[sr]k_(?:live|test)_[A-Za-z0-9]{16,}` +
			`|(?:AKIA|ASIA)[0-9A-Z]{16}\b` +
			`|AIza[0-9A-Za-z_\-]{35}` +
			`|hv[sbr]\.[A-Za-z0-9_\-]{20,}` +
			`|npm_[A-Za-z0-9]{36}\b` +
			`|hf_[A-Za-z0-9]{30,}` +
			`|ctx7sk[-_][A-Za-z0-9\-]{16,}` +
			`|dckr_[op]at_[A-Za-z0-9_\-]{20,}` +
			`|gl(?:sa_[A-Za-z0-9]{32}_[A-Fa-f0-9]{8}|c_[A-Za-z0-9+/]{32,}={0,3})` +
			`|do[opr]_v1_[a-f0-9]{64}` +
			`|dp\.[a-z]{2,5}\.(?:[a-z0-9_\-]+\.)?[A-Za-z0-9]{40,}` +
			`|dapi[a-f0-9]{32}` +
			`|lin_api_[A-Za-z0-9]{40}` +
			`|ntn_[A-Za-z0-9]{46}` +
			`|pplx-[A-Za-z0-9]{48}` +
			`|PMAK-[a-f0-9]{24}-[a-f0-9]{34}` +
			`|pypi-[A-Za-z0-9_\-]{60,}` +
			`|rubygems_[a-f0-9]{48}` +
			`|SG\.[A-Za-z0-9_\-]{16,}\.[A-Za-z0-9_\-]{32,}` +
			`|shp(?:at|ca|pa|ss)_[A-Fa-f0-9]{32}` +
			`|sntryu_[a-f0-9]{64}` +
			`|AGE-SECRET-KEY-(?:PQ-)?1[0-9A-Z]{50,}` +
			`|eyJ[A-Za-z0-9_\-]{5,}\.eyJ[A-Za-z0-9_\-]{5,}\.[A-Za-z0-9_\-]*` +
			`)`),
	}
})
