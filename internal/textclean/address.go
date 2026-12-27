package textclean

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Address is an address somebody gave, as a message or an answer says it back: without
// what signs in with it, which is what stands before its host, and without the value of a
// parameter that holds a token or a key.
//
// **One that parses is shown with the host that is called, whatever stands after it.** It
// is on the line a person says yes to, and an @ after the host is anybody's to write: shown
// from the last @ on, a DELETE to http://evil.example:80/@api.example/x asked about
// api.example, and a server that redirected to its own /@www.bank.example named the bank in
// its report. So the host is where url.Parse has it, which is what every client here calls
// by. What that costs is a password that begins with digits and holds a raw / ? or #:
// https://ana:80/rest@git.example is a call to ana on port 80, and is shown as one.
//
// A port that is empty is one that nobody writes, so https://ana:/rest@git.example is a call
// to ana whose password opens with the /. The host stays, being the one that is called, and
// what stands between it and the last @ does not.
//
// **One that does not parse is guessed about, since nothing is called then.** The last @
// ends who signs in, as Userinfo has it: a raw / or a bare % in the password is what broke
// it as a rule. With no @ in it the text after a colon can be a port that is none, or a
// password whose @ was written %40, and it is left out.
//
// **A name alone is kept where it is no HTTP address.** ssh://git@host says who signs in,
// and nothing that signs them in. HTTP's is as often as not a token, which a code host takes
// in the place of a name.
//
// One with no scheme is read as if https:// stood before it, which is how a host and a port
// are; a repository's has a rule of its own (GitAddress).
func Address(raw string) string {
	blank, address := cutBlank(raw)
	scheme, rest := cutScheme(address)
	switch {
	case scheme == "" && !signsIn(rest):
		return blank + parameters(rest)
	case scheme == "":
		return blank + located("", rest, unschemedUser)
	}
	alone := tokenAlone(scheme)
	return blank + scheme + located(scheme, rest, func(user string) string {
		if !alone && !strings.Contains(user, ":") {
			return user
		}
		return Masked
	})
}

// Input is the value of an input as a question says it back, which is an address as often as
// not and can be a text with one in it: a note, a body. What surrounds the one in a text
// stays (Credentials).
//
// ana:password@host stays as it is. Nothing about the input says that it asks for a host,
// and in one that asks for a record the same letters are a name, user:ana@corp.example,
// which has to be read to be agreed to.
func Input(value string) string {
	addresses, blank := onlyAddresses(value)
	switch {
	case len(addresses) == 1:
		return Address(addresses[0]) + blank
	case strings.Contains(value, "://"):
		return Kept(value)
	}
	return value
}

// Covered is Input for a box that holds value while somebody types in it: with one mark for
// each character that Input leaves out, so that the rest stands where it stands in value and
// the cursor of the box is on the character it is on.
func Covered(value string) string { return coveredAs(value, Input(value)) }

// coveredAs is value with a mark for each character that shown has none of, where shown is
// value with parts of it left out (Masked). Of one that is no such thing nothing is shown.
func coveredAs(value, shown string) string {
	if shown == value {
		return value
	}
	marks := func(left string) string { return strings.Repeat("*", utf8.RuneCountInString(left)) }
	parts := strings.Split(shown, Masked)
	last := len(parts) - 1
	rest, opens := strings.CutPrefix(value, parts[0])
	middle, ends := strings.CutSuffix(rest, parts[last])
	if last == 0 || !opens || !ends {
		return marks(value)
	}
	var b strings.Builder
	b.WriteString(parts[0])
	for _, part := range parts[1:last] {
		left, after, found := strings.Cut(middle, part)
		if !found {
			return marks(value)
		}
		b.WriteString(marks(left) + part)
		middle = after
	}
	b.WriteString(marks(middle) + parts[last])
	return b.String()
}

// Kept is the value of an input as what is kept of a call holds it: the agent record, the
// queue of the calls that wait for an answer.
//
// Input with the text's rules for everything that is no address, a header among them, and
// for the name alone before a host as well. A question is on a screen until it is answered,
// and git in ssh://git@host is worth reading there; what is sealed is read for good, and in
// nats://token@host the name is what signs in.
func Kept(value string) string {
	addresses, blank := onlyAddresses(value)
	if addresses == nil {
		return Credentials(value)
	}
	for i, address := range addresses {
		addresses[i] = Credentials(Address(address))
	}
	return strings.Join(addresses, ",") + blank
}

// onlyAddresses is value where it is an address and nothing else, or several with a comma
// between them, and the blanks after it, with which the last would parse for nobody and be
// guessed about. It is none for every other value.
//
// **Not a text that opens with one.** What is guessed about loses all that stands before its
// last @, and any word can stand before a ://, so in `msg://drop it: now / cc ops@x.example`
// that was what the call would do, gone from the record and from the question put to a
// person. So a value with a blank in it is a text, and is held to a text's rule, unless the
// blank is in a password (blankInPassword), less one that comes after a / in it.
//
// One whose scheme lost a character is an address all the same, since it is one that somebody
// meant to write: what it says is not what it was meant to be, and its password is.
func onlyAddresses(value string) (addresses []string, blank string) {
	address := strings.TrimRightFunc(value, unicode.IsSpace)
	_, opened := cutBlank(address)
	scheme, _ := cutScheme(opened)
	name, _ := strings.CutSuffix(scheme, "://")
	switch {
	case strings.ContainsFunc(opened, unicode.IsSpace) && !blankInPassword(opened):
		return nil, ""
	case scheme != "//" && !isScheme(name) && !shortOfOne(opened):
		return nil, ""
	}
	from := 0
	for _, next := range nextAddress.FindAllStringIndex(address, -1) {
		addresses = append(addresses, address[from:next[0]])
		from = next[0] + 1
	}
	return append(addresses, address[from:]), value[len(address):]
}

// blankInPassword reports whether the first blank in address can only be in a password: a
// name, a colon and nothing that ends either come before it, and the host after the last @
// has none. No client takes such an address as it is, and it is what somebody writes whose
// password has a blank in it. A text that is written so, `msg://note:call me, ops@x.example`,
// is masked as one, and a person who is asked about it is told that something is.
func blankInPassword(address string) bool {
	_, rest := cutScheme(address)
	opens, _, _ := strings.Cut(strings.Map(toBlank, rest), " ")
	name, password, signs := strings.Cut(opens, ":")
	at := strings.LastIndex(rest, "@")
	return signs && name != "" && at >= 0 && !strings.ContainsAny(name+password, "/?#@") &&
		!strings.ContainsFunc(rest[at:], unicode.IsSpace)
}

func toBlank(r rune) rune {
	if unicode.IsSpace(r) {
		return ' '
	}
	return r
}

// nextAddress is where another address begins in a list of them.
var nextAddress = regexp.MustCompile(`,[A-Za-z][A-Za-z0-9+.\-]*://`)

// shortOfOne reports whether address opens with a scheme that lost its colon or a /, and no
// more of it: ssh/ana is a path.
func shortOfOne(address string) bool {
	end := authorityEnd(address)
	return misspelt(address[:end]) && (strings.HasSuffix(address[:end], ":") || strings.HasPrefix(address[end:], "//"))
}

// signsIn reports whether an address with no scheme can have who signs in before its host.
// What has a / before its first colon is a path, unless what the / follows is a scheme that
// lost its colon; and an image is pinned by its digest, so that name:tag before one is no
// name and password.
func signsIn(address string) bool {
	before, _, _ := strings.Cut(address, ":")
	folder, _, path := strings.Cut(before, "/")
	return (!path || misspelt(folder)) && !strings.HasPrefix(address[strings.LastIndex(address, "@")+1:], "sha256:")
}

// unschemedUser is who signs in to an address with no scheme, as it is shown. In
// ana@corp.example:password@host that is ana@corp.example to a client that takes https://
// for granted, and to ssh the rest is a path on corp.example: whoever reads it sees both.
func unschemedUser(user string) string {
	name, _, password := strings.Cut(user, ":")
	switch {
	case !password:
		return user
	case strings.Contains(name, "@"):
		return name + ":" + Masked
	}
	return Masked
}

// located is rest, an address after its scheme, with who signs in put as shown has it.
func located(scheme, rest string, shown func(user string) string) string {
	end := authorityEnd(rest)
	authority, after := rest[:end], rest[end:]
	if misspelt(authority) {
		return authority + afterMisspelt(after)
	}
	if parses(scheme, rest) {
		signed := strings.LastIndex(authority, "@")
		if signed >= 0 {
			authority = shown(authority[:signed]) + authority[signed:]
		}
		// In git@host:/srv/x@y, with no scheme, what the colon ends is ssh's.
		if at := strings.LastIndex(after, "@"); at >= 0 && strings.HasSuffix(authority, ":") && (scheme != "" || signed < 0) {
			return authority + after[:1] + Masked + "@" + parameters(after[at+1:])
		}
		return authority + parameters(after)
	}
	if at := strings.LastIndex(rest, "@"); at >= 0 {
		return shown(rest[:at]) + "@" + parameters(rest[at+1:])
	}
	// What stopped it is after a host that reads; or it is a word and a colon, which is no
	// address to anybody.
	if parses("", authority) || scheme == "" && !strings.Contains(rest, encodedAt) {
		return authority + parameters(after)
	}
	return withoutPort(rest)
}

// parses reports whether a client calls an address: it parses, and names a host. A file's
// names none, and is read.
func parses(scheme, rest string) bool {
	if scheme == "" || scheme == "//" {
		scheme = "https://"
	}
	at, err := url.Parse(scheme + rest)
	return err == nil && (at.Host != "" || at.Scheme == "file")
}

// encodedAt is an @ as it is written in a password. Where the one that ends who signs in is
// written so too, there is none, and the password is where the port goes.
const encodedAt = "%40"

// withoutPort is an address that has no @ and a port that is none, without the port.
func withoutPort(rest string) string {
	host := 0
	if strings.HasPrefix(rest, "[") {
		host = strings.Index(rest, "]") + 1
	}
	port := strings.IndexByte(rest[host:], ':')
	if port < 0 {
		return parameters(rest)
	}
	port += host + 1
	end := max(port, strings.LastIndex(rest, encodedAt))
	return rest[:port] + Masked + parameters(rest[end+authorityEnd(rest[end:]):])
}

// GitAddress is Address for a repository's, as the git program reads one. With no scheme
// before it, git@host:path is ssh's short form, whose host is what stands before the first
// colon whatever follows it: git@evil.example:a@git.example/x is a path on evil.example.
//
// Where nobody signs in before that host, an @ after it is most of all the end of a password
// (ana:password@git.example/x), for which git calls ana, and what is before it is left out.
func GitAddress(raw string) string {
	blank, address := cutBlank(raw)
	scheme, rest := cutScheme(address)
	host, path, short := strings.Cut(rest, ":")
	if scheme != "" || !short || strings.Contains(host, "/") {
		return Address(raw)
	}
	at := max(strings.LastIndex(path, "@"), strings.LastIndex(path, encodedAt))
	if at < 0 || strings.Contains(host, "@") {
		return blank + host + ":" + parameters(path)
	}
	return blank + host + ":" + Masked + parameters(path[at+authorityEnd(path[at:]):])
}

// GoGitAddress is GitAddress for what go-git reads, which has a user and a password in
// ana:password@host:path, where git has the host ana.
func GoGitAddress(raw string) string {
	blank, address := cutBlank(raw)
	scheme, rest := cutScheme(address)
	user, after, _ := strings.Cut(rest, "@")
	name, _, password := strings.Cut(user, ":")
	host, path, short := strings.Cut(after, ":")
	if scheme != "" || !password || strings.Contains(name, "/") || !short || path == "" || path[0] == '\\' ||
		host == "" || strings.ContainsFunc(host, unicode.IsSpace) {
		return GitAddress(raw)
	}
	// No name of a host has an @ in it, so what is before one there is the password's.
	return blank + Masked + "@" + host[strings.LastIndex(host, "@")+1:] + ":" + parameters(path)
}

// cutBlank is s after the blanks it opens with, which are no part of an address and leave
// none that parses, and those.
func cutBlank(s string) (blank, rest string) {
	rest = strings.TrimLeftFunc(s, unicode.IsSpace)
	return s[:len(s)-len(rest)], rest
}

// cutScheme is what opens an address and the rest, from where its host is read: https://, or
// // alone, for one on the scheme of the page it is on. "" for one with neither.
func cutScheme(address string) (scheme, rest string) {
	if strings.HasPrefix(address, "//") && !strings.HasPrefix(address, "///") {
		return address[:2], address[2:]
	}
	if i := strings.IndexAny(address, ":/?#"); i > 0 && strings.HasPrefix(address[i:], "://") {
		return address[:i+3], address[i+3:]
	}
	return "", address
}

// tokenAlone reports whether what stands before a host with no colon in it can be a token:
// where the scheme is HTTP's, and where it is none that anything speaks.
func tokenAlone(scheme string) bool {
	name, _ := strings.CutSuffix(scheme, "://")
	return !isScheme(name) || strings.EqualFold(name, "https") || strings.EqualFold(name, "http")
}

// misspelt reports whether a host is the scheme of an address that lost its colon or a /:
// https:/ana:password@host is a call to a host named https.
func misspelt(host string) bool {
	host = strings.TrimSuffix(host, ":")
	return strings.EqualFold(host, "https") || strings.EqualFold(host, "http") || strings.EqualFold(host, "ssh")
}

// afterMisspelt is what follows such a scheme, without what signs in with it.
func afterMisspelt(after string) string {
	rest := strings.TrimLeft(after, "/")
	slashes := after[:len(after)-len(rest)]
	if at := strings.LastIndex(rest, "@"); slashes != "" && at >= 0 {
		return slashes + Masked + "@" + parameters(rest[at+1:])
	}
	return slashes + parameters(rest)
}

// authorityEnd is where the path, the query or the fragment begins in rest, which opens
// before it.
func authorityEnd(rest string) int {
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		return i
	}
	return len(rest)
}

// parameters is what stands after the host of an address, without what of it is a
// credential: the value of a parameter named as one is, in the query and in the fragment,
// which is where a sign-in page hands a token back.
//
// **The whole value, up to the next &.** Credentials ends one at a quote, a bracket or a
// semicolon, since the text it reads goes on after the address; here the address is all
// there is, and what followed one of those in a token was still on the screen.
func parameters(after string) string {
	path := after
	if i := strings.IndexAny(after, "?#"); i >= 0 {
		path = after[:i]
	}
	var out strings.Builder
	out.WriteString(Credentials(path))
	for rest := after[len(path):]; rest != ""; {
		part, more, found := strings.Cut(rest[1:], "&")
		out.WriteString(rest[:1] + parameter(part))
		if rest = ""; found {
			rest = "&" + more
		}
	}
	return out.String()
}

// parameter is one name=value of a query. A name stands at its start, and in it after a ;
// which was once the mark between two of them, and after a ? or a #, for a query in a
// fragment and for the fragment.
func parameter(part string) string {
	for at := 0; ; {
		name := part[at:]
		if i := strings.IndexAny(name, ";?#"); i >= 0 {
			name = name[:i]
		}
		next := at + len(name) + 1
		if named, _, given := strings.Cut(name, "="); given && credentialParam(named) {
			return Credentials(part[:at]) + part[at:at+len(named)+1] + Masked
		}
		if at = next; at > len(part) {
			return Credentials(part)
		}
	}
}

// Unparsed is why url.Parse did not take raw for an address, to go after a message that
// names it: ": invalid port", or nothing. The parser quotes the whole address, and then
// the part that stopped it, which in one with a password is a piece of the password: of an
// address that Address takes something out of, no part is repeated.
func Unparsed(raw string, err error) string {
	var failed *url.Error
	if !errors.As(err, &failed) {
		return ""
	}
	why := failed.Err.Error()
	switch {
	case Address(raw) == raw:
		return ": " + why
	case !strings.Contains(raw, "@") && strings.HasPrefix(why, badPort):
		return ": " + badPort
	}
	return ""
}

// badPort opens what net/url says of a port that is no number, before it quotes it.
const badPort = "invalid port"
