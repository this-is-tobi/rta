package audit

import (
	"regexp"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/credname"
)

// ofPerson reads a command of a person's own: a hook, a status line, a rule that lets one
// run. They have many, of every program there is, where a name with the word of a credential
// in it is most often something else: `--key` sorts, `--secret` names a file for a build,
// and `token: ` begins the message of a commit. So a name counts by its last word, and what
// stands there has to be something that was given out: TOKEN=test before a run of the tests
// is no credential, and neither is the password every new database has.
var ofPerson reading = func(name, value string, as given) bool {
	if !written(value) {
		return false
	}
	key := forWhich().ReplaceAllString(snake(name), "")
	value = strings.TrimSpace(strings.ReplaceAll(value, fromShell, ""))
	if scheme, after, _ := strings.Cut(value, " "); authSchemes[strings.ToLower(scheme)] {
		value = strings.TrimSpace(after)
	}
	if as == asText && (!headerAlone().MatchString(key) || strings.ContainsAny(value, " \t")) {
		return false
	}
	if key == "passin" || key == "passout" {
		// openssl's, which says what kind it is: pass:, env:, file:.
		value = strings.TrimPrefix(value, "pass:")
	}
	if !ownValue(key, value) || notForSecret().MatchString(key) {
		return false
	}
	switch {
	case passwordKey().MatchString(key):
		return true
	case key == "secret" && as == asFlag:
		// The name one has in a store as often as the thing itself: `--secret=db-password-v2`.
		return givenOut(value) && !strings.ContainsAny(value, "-_")
	case key == "sig" && as == asParameter:
		return givenOut(value)
	case secretKey().MatchString(key):
		return true
	}
	if !someKey().MatchString(key) && (key != "key" || as != asParameter) {
		return false
	}
	return givenOut(value) || givenOut(afterUser(value))
}

var (
	passwordKey = lazily(`(?:password|passwd|passphrase|sshpass|passin|passout|(?:^|_)pass|_pwd)$`)
	secretKey   = lazily(`(?:secret|token|apikey|bearer|bearer_token_bedrock|authorization|cookie|(?:^|_)jwt|honeycomb_team|` +
		`(?:^|_)(?:api|access|auth|private|secret|service|account|master|encryption|client)_key)$`)
	someKey = lazily(`(?:_key|(?:^|_)(?:auth|pat|creds)|credentials?)$`)
	// notForSecret are the names of a switch, of what is no secret by its kind, and of where
	// a list goes on from.
	notForSecret = lazily(`^(?:no|ask|skip|show|prompt|next_public|nuxt_public|expo_public|vite|react_app)_|(?:^|_)(?:public|publishable|idempotency|web_?socket|cache|` +
		`primary|partition|sort|foreign|project|object|s3|ssh|gpg|pgp|recv|default|signing|next|page|starting|continuation|csrf|xsrf|bos|eos|pad)_(?:key|token)$`)
	// forWhich is what a name has behind it to tell one of several from the others:
	// API_KEY_V2, TOKEN_PROD, and Rails' SECRET_KEY_BASE.
	forWhich = lazily(`_(?:v?[0-9]{1,2}|prod|production|staging|preprod|live|base|old|new)$`)
)

// ownValue reports whether value can be what key is named for in something a person wrote
// for himself: not a word for one, nor where one is.
func ownValue(key, value string) bool {
	if !settingIn(key, value) || credname.Path(value) || standsIn(value) {
		return false
	}
	return passwordKey().MatchString(key) || len(value) >= 8 && (len(value) >= 16 || strings.ContainsAny(value, "0123456789"))
}

// standsIn reports whether value says where a credential is, or is a word for one.
func standsIn(value string) bool {
	if value != "" && strings.Trim(value, value[:1]) == "" {
		return true
	}
	return slices.ContainsFunc([]func() *regexp.Regexp{givenElsewhere, noValue, everyones, nameOrPattern, published},
		func(form func() *regexp.Regexp) bool { return form().MatchString(value) })
}

var (
	// givenElsewhere is what says where a value is: @file, env:NAME, an entry of a store.
	givenElsewhere = lazily(`^(?:@|(?:env|file|fd|op|kv|vault|keychain|sm|arn|id|type|source|src)[:=]|ref\+)`)
	// noValue is what stands where a value goes until there is one.
	noValue = lazily(`(?i)^(?:<.*>|\{[^{}]*\}|x{4,}|\*+)$|\.\.\.$|…$|your[-_ ]|yourstrong|placeholder|no[-_]key|not?[-_](?:needed|required|used)|unused|insecure|dummy|not[-_]for[-_]prod|change[-_]?me|replace[-_]`)
	// nameOrPattern is the name of a variable, and a class of characters in a pattern to
	// search for.
	nameOrPattern = lazily(`^[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+$|\[[^\[\]]*[a-zA-Z0-9]-[a-zA-Z0-9][^\[\]]*\]`)
	// published is a key that a service gives out for a page that everybody loads.
	published = lazily(`^(?:pk_(?:live|test)|phc)_`)
	// everyones are what a database or a service has before somebody gives it a password,
	// and what a test of one has: plain words, and a few digits after them. Out of a file
	// they are as known as in it, and a weak password that is one of them is not told apart.
	everyones = lazily(`(?i)^(?:(?:password|passw0rd|p@ssw0rd|passwd|pass|pw|secret|token|key|api|jwt|auth|access|my|super|the|this|is|not|a|an|no|for|only|` +
		`test|testing|tests|dummy|fake|example|sample|mock|foo|bar|baz|some|any|value|string|default|local|localhost|dev|development|ci|` +
		`postgres|postgresql|mysql|mariadb|mongo|mongodb|redis|rabbitmq|minio|elastic|grafana|keycloak|docker|app|root|toor|admin|user|guest)[-_.]?)+[0-9!@#$%]{0,8}$`)
)
