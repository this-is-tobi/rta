package git

import (
	"regexp"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// maxShownBytes is the longest value of git's config that is shown. What looks for a
// credential reads a value a good many times over, and one past this is no address, alias or
// setting of anybody's. It is not cut, since the piece of a password that a cut leaves looks
// like nothing.
const maxShownBytes = 64 << 10

// maskKey is key without the credentials in it. Its subsection alone can hold one, being a
// name somebody gave or an address, and what stands around it reads as a part of that: the
// condition of an includeIf as who signs in to the address it is about.
func maskKey(key string) string {
	from, to := strings.IndexByte(key, '.')+1, strings.LastIndexByte(key, '.')
	if from > to {
		return key
	}
	shown := maskCredentials
	if _, address, is := strings.Cut(key[from:to], remoteCondition); is {
		from, shown = to-len(address), maskAddress
	} else if strings.EqualFold(key[:from], "url.") {
		shown = maskAddress
	}
	return key[:from] + shown(key[from:to]) + key[to:]
}

// remoteCondition is what an includeIf asks of the remotes, before the address it asks for.
const remoteCondition = "hasconfig:remote.*.url:"

// maskCredentials is s, a value, a name or a piece of git's config, without the credentials
// in it. What opens with a scheme is an address. A word with a colon in it may be one, or a
// header, or a name and its password, and is shown as the one that hides the most. Anything
// else is a line of text: an alias or the command of a credential helper, with whatever
// somebody typed into it.
func maskCredentials(s string) string {
	if len(s) <= maxShownBytes {
		if hidden := maskPastQuery(s); hidden != s {
			return withMarks(s, maskCredentials(hidden))
		}
	}
	switch {
	case len(s) > maxShownBytes:
		return "(" + format.Bytes(int64(len(s))) + ", too long to show)"
	case writtenToRef.MatchString(s) && !textclean.HasToken(s):
		return s
	case withScheme.MatchString(s):
		return maskAddress(s)
	case wordWithColon.MatchString(s):
		return withMarks(s, textclean.Setting(s))
	}
	return withMarks(s, textclean.Secrets(passwordInText.ReplaceAllStringFunc(s, func(m string) string {
		at := passwordInText.FindStringSubmatch(m)
		if strings.HasPrefix(at[2], "//") || slices.Contains(digests, at[3]) {
			return m
		}
		return at[1] + textclean.Masked + "@" + at[3] + at[4]
	})))
}

// maskAddress is s, which git reads as an address, without what signs in to it: who signs in
// is still said where that is a name, and the host is the one that is called.
//
// **What is asked of textclean is an address of https, whatever s is one of.** Before a colon
// git has a scheme, or the host of its short form, which ~/.ssh/config gives any name: read
// as text, secrets:team/repo.git is a header and its secret.
func maskAddress(s string) string {
	if len(s) > maxShownBytes || maskPastQuery(s) != s {
		return maskCredentials(s)
	}
	scheme := withScheme.FindString(s)
	rest, nameAlone := s[len(scheme):], nameAndHost
	if scheme == "" {
		if nameAlone = nameAndShortHost; !shortForm.MatchString(s) {
			return maskCredentials(s)
		}
	}
	if at := nameAlone.FindStringSubmatch(rest); at != nil {
		name := at[1]
		if !isName(name) || scheme != "" && !sshScheme.MatchString(scheme) {
			name = textclean.Masked
		}
		return withMarks(s, scheme+name+"@"+strings.TrimPrefix(textclean.Secrets(https+rest[len(at[1])+1:]), https))
	}
	shown := strings.TrimPrefix(textclean.Setting(https+rest), https)
	name, password, _ := strings.Cut(rest, ":")
	password, _, _ = strings.Cut(password, "@")
	// A token in the place of the name has nothing beside it, or a word that says what it is.
	if strings.HasPrefix(shown, textclean.Masked+"@") && isName(name) && password != "" && !slices.Contains(besideAToken, password) {
		shown = name + ":" + shown
	}
	return withMarks(s, scheme+shown)
}

const https = "https://"

// besideAToken is what services have written for a password where the name is a token.
var besideAToken = []string{"x", "x-oauth-basic", "x-access-token", "oauth2", "api_token"}

// maskPastQuery is s without the passwords in it that have a ? or a # in them as they are: to
// what reads an address by its rules the host ends there, and the rest is no password.
func maskPastQuery(s string) string {
	return queryInPassword.ReplaceAllStringFunc(s, func(m string) string {
		signsIn := strings.TrimSuffix(m[len("://"):], "@")
		name, _, both := strings.Cut(signsIn, ":")
		if !both || !isName(name) {
			return "://" + textclean.Masked + "@"
		}
		return "://" + name + ":" + textclean.Masked + "@"
	})
}

// withMarks is shown, which is s without the credentials in it, with git's mark in their place.
func withMarks(s, shown string) string {
	if shown == s {
		return s
	}
	return strings.ReplaceAll(shown, textclean.Masked, view.Mask)
}

// isName reports whether s is a name that somebody signs in by, and no token in its place.
func isName(s string) bool { return aName.MatchString(s) && !isToken(s) }

// isToken reports whether s looks like a token: by its prefix, as a UUID, or for a long run of
// letters and digits that nobody would have for a name.
func isToken(s string) bool {
	return textclean.HasToken(s) || uuid.MatchString(s) || strings.ContainsAny(longRun.FindString(s), "0123456789")
}

var (
	// An address with a scheme, which one for a remote helper has after the helper's name, or
	// with the slashes alone.
	withScheme = regexp.MustCompile(`^(?:[\w.+-]+::)?(?:[A-Za-z][\w.+-]*:)?//`)
	// The schemes whose clients take a name alone for a name, a profile of the AWS client's for
	// the last. HTTP's is as often as not a token.
	sshScheme = regexp.MustCompile(`(?i)^(?:(?:(?:git|svn)\+)?ssh|ssh\+git|sftp|rsync|codecommit(?:::[\w-]+)?)://$`)
	// What is fetched or pushed, and the ref it is written to.
	writtenToRef = regexp.MustCompile(`^[+^]?[^\s:@]*:refs/[^\s:]*$`)
	// What stands before the @ of an address, where a ? or a # is in it and no slash.
	queryInPassword = regexp.MustCompile(`://[^\s/?#@]*[?#][^\s/@]*@`)
	// An address with none, where a colon comes before any slash.
	shortForm = regexp.MustCompile(`^[^/:]+:`)
	// A name and the host after it, where nothing says that it goes on as a password: the port
	// of an address is a number, and after the host of the short form no @ comes before a slash.
	nameAndHost      = regexp.MustCompile(`^([^\s:/?#@]+)@` + host + `(?::[0-9]*)?(?:[/?#]|$)`)
	nameAndShortHost = regexp.MustCompile(`^([^\s:/?#@]+)@` + host + `:[^/@]*(?:/|$)`)
	wordWithColon    = regexp.MustCompile(`^[^\s:/@+]+:\S*$`)
	// user:password@host in a line of text, where a word begins. The host goes on, since an
	// image and its digest or a package and its version would be one too.
	passwordInText = regexp.MustCompile(`(^|[\s"'=(])[^\s:/"'=(]+:([^\s"']+)@([^\s:/@"']+)([:/])`)
	digests        = []string{"sha256", "sha512"}
	aName          = regexp.MustCompile(`^[\w.+-]+(?:@[\w.-]+)?$`)
	longRun        = regexp.MustCompile(`[A-Za-z0-9_]{20,}`)
	uuid           = regexp.MustCompile(`(?i)^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$`)
)

const host = `(?:\[[^\s\]]*\]|[^\s:/?#@\[\]]+)`
