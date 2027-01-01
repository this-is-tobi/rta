// Package credname tells a name a credential is kept under from one it is
// not, by the name alone: a field's, a header's, a URL query parameter's, an
// environment variable's.
//
// It is shared by what masks a credential and what forgets one: the http dry
// run, which shows a request with its credential headers masked, and the
// completion history, which never writes one down, and the agent record
// (textclean.Credentials), which masks one in what it keeps. They kept a
// list each, and the record's, of exact names, wrote down GitLab's and
// Vault's tokens that the other two knew.
// The history's began as Authorization alone and grew to every header an API
// takes its key in; the dry run kept Authorization, Cookie and
// Proxy-Authorization, so `rta http post … --header 'PRIVATE-TOKEN: glpat-…'
// --dry-run` printed GitLab's token in clear, on the terminal and in -o json,
// while the history knew it for a credential. One list, so that a word added
// for one surface covers the other.
//
// A name heuristic and never a gate: the value is never read, and nothing is
// allowed or refused by it. Wrong in the direction it leans, it masks a header
// that held nothing secret, or leaves out a suggestion nobody sees.
//
// Paths too: the files a credential is kept in, by where they are and what
// they are called, for the page that says which of an AI CLI's calls touched
// one (internal/hook). Wrong there, a session is marked as having touched a
// secret it did not, or not marked for one it did: a mark on a page, never a
// refusal.
package credname

import (
	"path"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// fieldWords are the names a field carries when it holds a credential,
// whatever type its author declared it as.
//
// A backstop, not the rule. `Type: Secret` is the rule, and it is what keeps a
// value out of a form's plain box as well as out of the completion history —
// but a declaration can be wrong, and one was: builtin/http declared `bearer`
// and `basic` as plain Strings, so a token went to disk and came back on a
// completion list rendered in the clear. That is fixed at the declaration;
// this is here because the next plugin to get it wrong will not be one this
// repo can edit.
var fieldWords = []string{
	"secret", "token", "password", "passwd", "passphrase", "credential", "creds", "auth", "bearer", "apikey",
}

// headerWords are what a header that carries a credential has in its name,
// separators removed: the words a field's has, and the ones particular to
// headers — the key, the cookie, the session, the signature — and Honeycomb's, which
// calls its key a team.
var headerWords = append([]string{"cookie", "session", "signature", "key", "honeycombteam"}, fieldWords...)

// Field reports whether a field, an input or a setting, named name holds a
// credential, whatever separators its name is spelled with.
func Field(name string) bool {
	folded := fold(ownWords(name))
	return containsAny(folded, fieldWords) || slices.Contains(shortFields, folded) || shortened(name)
}

// Option reports whether an option of a command line named name holds a credential:
// named as a field that holds one is, but for the names placeSuffixes end.
// `--password-file`, `--os-auth-url`, `--token-ttl` and `--password-stdin` are given
// what is no secret, and the first is how a secret is kept off the line.
func Option(name string) bool {
	return Field(name) && !placed(strings.ReplaceAll(name, "-", "_"))
}

// shortFields are a field's whole name where it is a password's: `--pass` of curl
// and of openssl, which has one for each file. As a header's or in a sentence,
// `pass: 12` is what a test run says.
var shortFields = []string{"pass", "passin", "passout", "pw"}

// shortened reports whether name is one that shortens password: DB_PASS, DB_PW and
// MYSQL_PWD, whose last word it is, and SSHPASS, which is one word. The last word
// and no other place, since it is part of bypass and compass; and not the whole
// name, since PWD is the working directory.
func shortened(name string) bool {
	last := max(strings.LastIndexByte(name, '_'), strings.LastIndexByte(name, '-'))
	if last <= 0 {
		return strings.EqualFold(name, "sshpass")
	}
	word := strings.ToLower(name[last+1:])
	return word == "pass" || word == "pwd" || word == "pw"
}

// Header reports whether a header named name carries a credential. The
// separators go first, so that `X-Api-Key`, `x_api_key` and `XApiKey` are one
// word.
func Header(name string) bool {
	return containsAny(fold(ownWords(name)), headerWords) || shortened(name)
}

// ownWords is name without the words in it that begin as a credential's does and are
// another thing: an author, a tokenizer, a keyboard, Keycloak.
//
// Taken out before the separators are, and only the ones that two words cannot make
// between them: commonKey has a monkey in it, and apiKeyMap a keymap.
func ownWords(name string) string {
	lower := strings.ToLower(name)
	if !strings.Contains(lower, "key") && !strings.Contains(lower, "author") && !strings.Contains(lower, "tokenizer") {
		return lower
	}
	return otherWords.Replace(lower)
}

// otherWords leaves the start of authorization and authority as it is.
var otherWords = strings.NewReplacer("authori", "authori", "author", "", "tokenizer", "",
	"keyboard", "", "keycloak", "", "keyerror", "", "keyframe", "", "keynote", "", "keyspace", "", "keystone", "", "keyword", "")

// Counted reports whether a field named name may say how many tokens there are of a text,
// and not what one is: MAX_TOKENS, contextTokens, token_count. API_TOKENS may be either,
// which only its value tells.
func Counted(name string) bool {
	folded := fold(name)
	return slices.ContainsFunc([]string{"tokens", "tokencount", "tokenlimit", "tokenbudget"}, func(end string) bool { return strings.HasSuffix(folded, end) })
}

// Param reports whether a URL query parameter named name carries a
// credential: one named as such a header is (`?api_key=…`,
// `?access_token=…`), or a word too short to look for inside other names:
// `sig`, the signature of a shared-access URL, `pwd`, `jwt` and `pat`, and what
// a password's field is called by itself, `pass` for one.
func Param(name string) bool {
	folded := fold(name)
	return slices.Contains(shortParams, folded) || slices.Contains(shortFields, folded) || Header(name)
}

var shortParams = []string{"sig", "pwd", "jwt", "pat"}

// placeSuffixes end a variable's name that holds where a credential is kept, how
// it is given, how long one lasts, what it is for, or who someone is, and not a
// credential: SSH_AUTH_SOCK, AWS_SHARED_CREDENTIALS_FILE, AUTH_MODE, TOKEN_TTL,
// OAUTH_SCOPES, GIT_AUTHOR_NAME.
var placeSuffixes = []string{
	"_SOCK", "_SOCKET", "FILE", "_PATH", "_DIR", "_ADDR", "_URL", "_HOST", "_PORT", "_NAME", "_EMAIL", "_TTL",
	"_TIMEOUT", "_TYPE", "_MODE", "_METHOD", "_SCHEME", "_PROVIDER", "_STDIN", "_LIMIT",
	"_MS", "_SCOPES", "_HOSTS", "_CLIENT_ID",
}

// Env reports whether an environment variable named name holds a credential:
// named as a header that carries one is, but for the names placeSuffixes end.
// Narrower than the record's masking (internal/textclean), which holds a
// variable to the header list: a value masked for nothing costs nothing there,
// where a mark set for nothing (internal/hook) costs a warning nobody can
// believe the next time.
func Env(name string) bool { return !placed(name) && Header(name) }

// placed is whether one of placeSuffixes ends name.
func placed(name string) bool {
	upper := strings.ToUpper(name)
	return slices.ContainsFunc(placeSuffixes, func(s string) bool { return strings.HasSuffix(upper, s) })
}

// HomeLocations are where in a home directory the standard tools keep their
// credentials, relative to it.
func HomeLocations() []string { return slices.Clone(homeLocations()) }

// homeLocations is a function, not a table built at start: the hook receiver
// imports this package, and it starts once for every call an agent makes.
var homeLocations = sync.OnceValue(func() []string {
	return []string{
		// The plugin sandbox's, which denies them to every plugin not granted
		// them (internal/pluginhost, whose test holds that list to this one).
		".ssh", ".aws", ".kube", ".gnupg", ".docker/config.json", ".config/gcloud",
		".netrc", ".npmrc", ".pypirc", ".git-credentials",
		// And the ones the CLIs a person runs beside them keep a token or a
		// key in.
		".vault-token", ".config/gh/hosts.yml", ".config/glab-cli", ".azure", ".config/argocd",
		".terraform.d/credentials.tfrc.json", ".cargo/credentials", ".cargo/credentials.toml",
		".gem/credentials", ".password-store", ".config/op", ".s3cfg",
	}
})

// Path reports whether the file at p is one a credential is kept in, by its
// path alone: p as a session's record gives it — relative to its directory,
// under ~ for one in the home directory, or absolute — or as a command line
// names it, under $HOME.
//
// A public key and the hosts a client trusts are not, though they are kept
// beside the keys: reading one is how a key is set up, not taken.
//
// In whatever case it is spelled, on every system (AnyCase).
func Path(p string) bool {
	if p = strings.TrimSpace(p); p == "" {
		return false
	}
	clean := path.Clean(p)
	base := path.Base(clean)
	if public(AnyCase(base)) {
		return false
	}
	if rel, ok := HomeRelative(clean); ok {
		rel = AnyCase(rel)
		for _, loc := range homeLocations() {
			if rel == loc || strings.HasPrefix(rel, loc+"/") {
				return true
			}
		}
	}
	// A Mac keeps /etc under /private, and a program that resolved the link says so.
	switch system := strings.TrimPrefix(AnyCase(clean), "/private"); {
	case system == "/etc/shadow" || system == "/etc/gshadow" || system == "/etc/master.passwd":
		return true
	case strings.HasPrefix(system, "/proc/") && strings.HasSuffix(system, "/environ"):
		// Another process's environment, its tokens with it.
		return true
	}
	return credentialName(base)
}

// AnyCase is name as a file system has it that takes .ENV for .env, which is what a
// Mac's does: `cat .ENV` prints the file there, and no name of a credential's was in
// the line. The system a name is read on is not asked for. The line may be for another
// machine, and one that opens nothing says a mark too many where the other says one too
// few.
//
// A letter that such a system takes for one of ours (the long s, the sign of the
// kelvin) is that letter.
func AnyCase(name string) string {
	for i := range len(name) {
		if name[i] >= utf8.RuneSelf {
			return strings.ToLower(strings.ToUpper(name))
		}
	}
	return strings.ToLower(name)
}

// public is a file that is kept beside a key and is none.
func public(base string) bool {
	return strings.HasSuffix(base, ".pub") || strings.HasPrefix(base, "known_hosts")
}

// HomeRelative is p under the home directory, for p spelled from it as a
// shell or a session's record spells it: ~/, $HOME/ or ${HOME}/.
func HomeRelative(p string) (string, bool) {
	for _, home := range []string{"~/", "$HOME/", "${HOME}/"} {
		if rest, ok := strings.CutPrefix(p, home); ok {
			return rest, true
		}
	}
	return "", false
}

// credentialName reports whether a file called base keeps a credential
// wherever it is: a dotenv file that is not an example of one, a private key,
// a keystore, a cloud's credentials, a kubeconfig, a Terraform state.
//
// A name with no dot in it is taken as it is written. In capitals it is a variable's or
// a type's far more often than a file's: `unset KUBECONFIG`, `go test -run Credentials`.
// So is an extension that only begins with one, of a field: `--query 'Contents[].Key'`.
func credentialName(base string) bool {
	written := base
	if strings.Contains(base, ".") {
		base = AnyCase(base)
	}
	switch base {
	case ".env", ".envrc", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "id_ecdsa_sk", "id_ed25519_sk",
		"credentials", "kubeconfig", ".kubeconfig", ".htpasswd", ".pgpass", ".my.cnf", "kv.identity", "kv-exposed.identity",
		".netrc", ".pypirc", ".git-credentials", ".vault-token":
		return true
	}
	if rest, ok := strings.CutPrefix(base, ".env."); ok {
		return !example(strings.Split(rest, "."))
	}
	if strings.HasSuffix(base, ".tfstate.backup") {
		return true
	}
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 {
		return false
	}
	stem, ext := base[:dot], base[dot+1:]
	field := false
	if said := written[strings.LastIndexByte(written, '.')+1:]; said != ext {
		field = said != strings.ToUpper(said)
	}
	switch ext {
	case "pem", "key", "p12", "pfx", "jks", "keystore", "kdbx", "tfstate", "kubeconfig":
		return !field
	case "env":
		return !field && !example(strings.FieldsFunc(stem, func(r rune) bool { return r == '.' || r == '-' || r == '_' }))
	case "json", "yaml", "yml", "toml":
		return stem == "credentials" || stem == "secret" || stem == "secrets"
	}
	return false
}

// Sought reports whether a search for pattern, with the wildcards of a shell's, is
// one for a file that a credential is kept in: by the file's name, or by the whole
// of its path.
//
// **The letters of the pattern have to say so, and not what its wildcards may stand
// for.** `.env*` and `id_*` are how such a file is looked for as often as by its
// whole name, and so says every one of them; `*` finds the same file and says
// nothing, nor does `*config*`, which is a kubeconfig's and everything else's.
func Sought(pattern string, whole bool) bool {
	base := pattern[strings.LastIndexByte(pattern, '/')+1:]
	pieces, name := spelled(base), Letters(base)
	if public(AnyCase(name)) {
		return false
	}
	if whole {
		letters := Letters(pattern)
		in := "/" + AnyCase(letters) + "/"
		if slices.ContainsFunc(homeLocations(), func(loc string) bool { return strings.Contains(in, "/"+loc+"/") }) {
			return true
		}
		// `.env/*` is what a directory holds, and names none of it.
		if !strings.HasSuffix(letters, "/") && Path(letters) {
			return true
		}
	}
	if credentialName(name) {
		return true
	}
	// An extension alone is a file's only after what a * stands for.
	if pieces[0] == "" && strings.HasPrefix(name, ".") && credentialName("x"+name) {
		return true
	}
	return slices.ContainsFunc(pieces, begins) && slices.ContainsFunc(begun, func(n string) bool {
		found, err := path.Match(base, n)
		return found && err == nil
	})
}

// begins reports whether piece begins as the names in begun do, and as few others:
// with that much of one, a * for the rest is one of them.
func begins(piece string) bool {
	return slices.ContainsFunc([]string{"id_", "credential", "secret.", "secrets."}, func(b string) bool { return strings.HasPrefix(piece, b) })
}

var begun = []string{"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "id_ecdsa_sk", "id_ed25519_sk",
	"credentials", "credentials.json", "credentials.yaml", "credentials.yml", "credentials.toml",
	"secret.json", "secret.yaml", "secret.yml", "secret.toml", "secrets.json", "secrets.yaml", "secrets.yml", "secrets.toml"}

// Letters is what pattern says by itself of the names it finds: what is left of it without its
// wildcards.
func Letters(pattern string) string { return strings.Join(spelled(pattern), "") }

// spelled is the letters of a pattern between its wildcards, from the ones before
// the first: a [ ] is one, but for a [ ] of a single letter, which is that letter.
func spelled(pattern string) []string {
	pieces, piece := []string{}, []byte{}
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; c {
		case '*', '?':
			pieces, piece = append(pieces, string(piece)), piece[:0]
		case '[':
			end := strings.IndexByte(pattern[i:], ']')
			if end == 2 {
				piece = append(piece, pattern[i+1])
			} else {
				pieces, piece = append(pieces, string(piece)), piece[:0]
			}
			i += max(end, 0)
		case '\\':
			if i++; i < len(pattern) {
				piece = append(piece, pattern[i])
			}
		default:
			piece = append(piece, c)
		}
	}
	return append(pieces, string(piece))
}

// example reports whether the words a dotenv file's name is made of say it is
// an example of one, kept in the repository for its names and not its values, or holds the
// versions of what a build is made of.
func example(words []string) bool {
	for _, w := range words {
		switch strings.ToLower(w) {
		case "example", "sample", "template", "dist", "defaults", "version", "versions":
			return true
		}
	}
	return false
}

func fold(name string) string { return separators.Replace(strings.ToLower(name)) }

// separators is made once: a replacer builds its table on its first use, which
// is more memory than all the names of a long command.
var separators = strings.NewReplacer("-", "", "_", "")

func containsAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}
