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
// `sshpass -p …`, `curl -u user:…`), and the tokens whose shape says what they
// are wherever they stand (GitHub's, GitLab's, Slack's, a model provider's, an
// AWS access key, a JWT, a private key block).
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
		s = r.mask(s)
	}
	return p.tokens.ReplaceAllString(s, Masked)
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
	// at ends where a value begins; its `name` group, when it has one, is what
	// the value is called.
	at *regexp.Regexp
	// value is matched where at ends, anchored there; its `value` group is
	// what is masked.
	value *regexp.Regexp
	// named says a name is a credential's; nil for a form that holds one
	// whatever it is called.
	named func(name string) bool
	// refuses says a value is not this name's after all.
	refuses func(value string) bool
}

// mask replaces each value the rule finds with Masked. Only the value's span
// changes, so what surrounds it — a quote, a flag, the name — stays as the
// text had it. A start inside a value already masked is not read again.
func (r rule) mask(s string) string {
	nameAt, valueAt := r.at.SubexpIndex("name"), r.value.SubexpIndex("value")
	var b strings.Builder
	last := 0
	for _, m := range r.at.FindAllStringSubmatchIndex(s, -1) {
		if m[0] < last {
			continue
		}
		if r.named != nil && (nameAt < 0 || m[2*nameAt] < 0 || !r.named(s[m[2*nameAt]:m[2*nameAt+1]])) {
			continue
		}
		start := m[1]
		v := r.value.FindStringSubmatchIndex(s[start:])
		if v == nil || v[2*valueAt] < 0 || v[2*valueAt] == v[2*valueAt+1] {
			continue
		}
		vs, ve := start+v[2*valueAt], start+v[2*valueAt+1]
		if r.refuses != nil && r.refuses(s[vs:ve]) {
			continue
		}
		b.WriteString(s[last:vs])
		b.WriteString(Masked)
		last = ve
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// credentialFlag is credname's field list, the narrower one: a flag named for
// a key or a session is as often a switch that takes no value
// (`--show-signature`), and masking the word after it would rewrite the
// command. Every other name is held to the header list, the broader one: a
// variable or a JSON field named for a key, a session or a cookie is as likely
// to hold one as a header is, and the cost of masking one that did not is a
// value nobody needed.
func credentialFlag(name string) bool {
	return credname.Field(flagSeparators.Replace(strings.TrimLeft(name, "-")))
}

var flagSeparators = strings.NewReplacer("-", "", "_", "")

// nextFlag is a value that is itself a flag: the next option, not this one's
// value — `docker login --password-stdin -u me` names no password.
func nextFlag(value string) bool { return strings.HasPrefix(value, "-") }

type secretPatterns struct {
	privateKey, tokens *regexp.Regexp
	rules              []rule
}

// secretShapes is compiled on first use and not at init: the receiver of the
// CLIs' hooks is a process started for every tool call an agent makes, and
// cmd/rta's init trace holds every package's work before main to a budget.
var secretShapes = sync.OnceValue(func() secretPatterns {
	// A value as a shell writes one: a word, up to the next space or shell
	// operator outside quotes. A word goes on past a closing quote —
	// 'part1'part2 is one value — and masking up to the quote showed the rest
	// of it. A quote with nothing to close it runs to the end: the hook masks
	// the first line of a command alone, and a quote opened there may close on
	// a line it does not keep — what it opened is a value all the same, and
	// the part of it on the kept line is the part that is shown.
	const word = `(?:"[^"]*(?:"|$)|'[^']*(?:'|$)|[^\s"'|;&<>)]+)+`
	const headerName = `(?P<name>[A-Za-z][A-Za-z0-9_\-]*)[ \t]*:`
	re := regexp.MustCompile
	wordValue := re(`^(?P<value>` + word + `)`)
	return secretPatterns{
		// A whole block, or what is left of one cut short: the body is the
		// secret, the markers say what it was.
		privateKey: re(`-----BEGIN (?P<kind>[A-Z0-9 ]*)PRIVATE KEY-----(?s:.*?)(?P<end>-----END [A-Z0-9 ]*PRIVATE KEY-----|\z)`),
		rules: []rule{
			{at: re(`"(?P<name>[A-Za-z0-9_\-]+)"\s*:\s*"`), value: re(`^(?P<value>(?:[^"\\]|\\.)*)`), named: credname.Header},
			// Credentials masks a header at the start of a line; these are one
			// inside a command or a sentence.
			//
			// Inside quotes the value runs to the quote that closes them, the
			// other quote included. Bare — httpie's `Authorization:'Bearer x'`, a
			// header in a sentence — it runs to the end of the line, quotes and
			// all: stopping at a quote missed httpie's quoted value whole, and
			// left the quoted part of a bare one for -u's word to take and the
			// rest for a second pass, one quote at a time.
			{at: re(`'` + headerName), value: re(`^[ \t]*(?P<value>[^'\r\n]+)`), named: credname.Header},
			{at: re(`"` + headerName), value: re(`^[ \t]*(?P<value>[^"\r\n]+)`), named: credname.Header},
			{at: re(`(?m)(?:^|[\s(])` + headerName), value: re(`^[ \t]*(?P<value>[^\r\n]+)`), named: credname.Header},
			{at: re(`(?:^|\s)(?P<name>--?[A-Za-z][A-Za-z0-9_\-]*)`), value: re(`^(?:=|[ \t]+)(?P<value>` + word + `)`),
				named: credentialFlag, refuses: nextFlag},
			{at: re(`(?:^|[\s;&|(])(?:export[ \t]+)?(?P<name>[A-Za-z_][A-Za-z0-9_]*)=`), value: wordValue, named: credname.Header},
			// -p takes its password attached in the MySQL family and is a port
			// everywhere else, so it is masked only after one of their names.
			{at: re(`\b(?:mysql|mariadb|mysqldump|mysqladmin|mysqlimport|mysqlcheck)\b[^|;&\n]*?\s-p`),
				value: re(`^(?P<value>(?:"[^"]*(?:"|$)|'[^']*(?:'|$)|[^\s"']+)+)`)},
			{at: re(`\bsshpass[ \t]+-p`), value: re(`^[ \t]*(?P<value>` + word + `)`)},
			// user:password after -u or --user; mysql's -uroot has no colon.
			// Quoted whole, the password runs to the closing quote; after a bare
			// user it is a word, which may be quoted itself. One pattern for both
			// took a quoted password for none, and cut a quoted pair at its first
			// space.
			{at: re(`(?:^|\s)(?:-u[ \t]*|--user[= \t][ \t]*)'[^\s:']+:`), value: re(`^(?P<value>[^']+)`)},
			{at: re(`(?:^|\s)(?:-u[ \t]*|--user[= \t][ \t]*)"[^\s:"]+:`), value: re(`^(?P<value>[^"]+)`)},
			{at: re(`(?:^|\s)(?:-u[ \t]*|--user[= \t][ \t]*)[^\s:'"]+:`), value: wordValue},
		},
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
			`|eyJ[A-Za-z0-9_\-]{5,}\.eyJ[A-Za-z0-9_\-]{5,}\.[A-Za-z0-9_\-]*` +
			`)`),
	}
})
