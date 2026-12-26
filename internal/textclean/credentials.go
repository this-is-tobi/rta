package textclean

import (
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/credname"
)

// Credentials masks what in a piece of text is a credential by its shape: the
// userinfo of a URL, a query parameter that carries a token or a key, and an
// HTTP header that carries one.
//
// For the places text is kept, which is a different thing from where it is
// shown: the agent log is sealed, permanent and meant to be read, and what an
// agent sent as a URL or a header was written into it as it was sent.
// Declaring an input a Secret masks a whole value, and that is the answer for a
// field that is a credential; it does nothing for a field that is a URL or a
// header, which is a field that may carry one — `https://user:pass@host/`, a
// `?token=` on a link, `Authorization: Bearer …` among a list of headers — and
// which only the shape of the value says. The host, the path and every part
// that is not the secret stay, because they are what the record is for.
//
// A heuristic, and meant as one: it recognises the common shapes and cannot
// recognise a credential that looks like anything else. What it never does is
// leave a recognised one in the clear, or touch text that has none.
func Credentials(s string) string {
	if s == "" {
		return s
	}
	s = urlUserinfo.ReplaceAllString(s, "${1}"+Masked+"@")
	s = maskNamed(s, queryParam, credentialParam)
	return maskNamed(s, headerLine, credname.Header)
}

// maskNamed masks the value of every match of re whose name, re's second
// group, is one a credential is kept under; the first group is everything
// before the value, and stays.
func maskNamed(s string, re *regexp.Regexp, credential func(string) bool) string {
	return re.ReplaceAllStringFunc(s, func(m string) string {
		sub := re.FindStringSubmatch(m)
		if !credential(sub[2]) || credname.Counted(sub[2]) && aCount(m[len(sub[1]):]) {
			return m
		}
		return sub[1] + Masked
	})
}

// aCount is whether value is a number and nothing else but the comma behind it, too short to
// be a token: how many there are, under a name that may say so.
func aCount(value string) bool {
	value = strings.Trim(strings.TrimSuffix(strings.TrimRight(value, " \t"), ","), " \t")
	return value != "" && len(value) <= countDigits && strings.Trim(value, "0123456789_") == ""
}

// countDigits is as many as a count has: a credential that is all digits has more, but for
// a code that is sent to a phone, and none of those is kept under a name in the plural.
const countDigits = 12

// credentialParam is credname.Param for a name as an address holds it: a client that reads
// `p%61ssword` sends a password.
func credentialParam(name string) bool {
	if read, err := url.QueryUnescape(name); err == nil {
		name = read
	}
	return credname.Param(name)
}

// Masked stands where a credential was.
const Masked = "***"

// Setting masks what is a credential in s, the whole value of one setting that says where
// something leads, whatever is wrong with it: who signs in to an address, and then
// everything whose shape is a credential's (Secrets). What holds nothing secret is shown as
// it is written, since a person changes the file by it and puts a tile back with it.
//
// For what is shown of the configuration, whose every key may hold one by mistake, and for
// an error that quotes such a key: the value it says is malformed is the one a password was
// typed into the wrong half of.
//
// Three things hold a password: an address with a scheme, one with none and a colon
// somewhere before its last `@`, and Oracle's `user/password@db`, whose user stays. The
// second is `user:password@host`, which most clients take without a scheme, a list of hosts
// in which a later one has a userinfo, and a password with a space in it. A name with
// neither, `reader@internal` or a bastion's `me@host:22/db:5432`, is shown, and so are the
// two that are spelled as Oracle's is and are something else: a package of a scope and an
// image by its digest.
//
// **Whatever stands before the last `@` goes where a password may hold a `/`, and only
// there.** A client ends the name and the password at the first one, and what is left of
// `https://ana:k/rest@host` has to be taken for the rest of the password, not for a path. An
// address with no colon before its first `/` has no password that could have broken so: in
// `https://registry.npmjs.org/@types/node` the host is the host, and shown as ***@types/node
// it names one that nobody calls. passwordGoesOn says which is which.
//
// **Not for what a call was given, which is Address's to show.** What is guessed about here
// is said with the host that follows the last `@`. Whoever wrote the configuration wrote that
// one as well, and what is kept off the screen is their own password; an agent writes the
// address of a call.
func Setting(s string) string {
	pinned := digest.FindString(s)
	address := s[:len(s)-len(pinned)]
	if before, after, found := strings.CutLast(address, "@"); found && !strings.Contains(before, ":") {
		if userAndPassword(before) {
			user, _, _ := strings.Cut(before, "/")
			address = user + "/" + Masked + "@" + after
		}
		return Secrets(address + pinned)
	}
	scheme, rest := cutKnownScheme(address)
	end := authorityEnd(rest)
	user, host, signed := strings.CutLast(rest[:end], "@")
	if !signed {
		user, host = "", rest[:end]
	}
	if strings.Contains(user, ":") || passwordGoesOn(host, rest[end:]) {
		return Secrets(Userinfo(address) + pinned)
	}
	masked := Secrets(address + pinned)
	if from, isMasked := strings.CutPrefix(masked, scheme+Masked+"@"); isMasked && onlyAName(scheme, user) {
		return scheme + user + "@" + from
	}
	return masked
}

// passwordGoesOn reports whether an `@` in after, which is what follows host in an address,
// can be the one that ends who signs in: whether what stands for the host and its port can be
// a name and the piece of a password up to a `/`, a `?` or a `#`.
//
// One with no colon can not, unless after holds another address, as a list does. One whose
// port is none is, and a number can be either: `https://ana:2024/rest@host` is a password,
// and `http://npm.internal:4873/@types/node` a registry. The number is a port where the host
// is an address of the network or this machine, which is nobody's name, and where every `@`
// opens a name in the path, as a scope's does, or is in the value of a parameter, as in
// `?mail=ana@corp.example`. What that costs is the number that such a password opens with,
// and what follows it: `https://ana:2024/@host`, `https://ana:2024?a=rest@host`.
func passwordGoesOn(host, after string) bool {
	last := strings.LastIndex(after, "@")
	if last < 0 {
		return false
	}
	name, port, ported := cutPort(host)
	if _, err := strconv.ParseUint(port, 10, 16); ported && err != nil {
		return true
	}
	numbered := ported && !noOnesName(name)
	path, query := after, ""
	if i := strings.IndexAny(after, "?#"); i >= 0 {
		path, query = after[:i], after[i+1:]
	}
	if strings.Contains(after[:last], "://") || strings.Contains(path, ":") && last > strings.IndexByte(path, ':') {
		return true
	}
	if numbered && strings.Count(path, "@") > strings.Count(path, "/@") {
		return true
	}
	for part := range strings.SplitSeq(query, "&") {
		if before, _, has := strings.CutLast(part, "@"); has && (strings.Contains(before, ":") || numbered && !strings.Contains(before, "=")) {
			return true
		}
	}
	return false
}

// cutPort is host without its port, and that. An address of IPv6 stands in brackets, and its
// colons are its own.
func cutPort(host string) (name, port string, ported bool) {
	if inside, after, bracketed := strings.Cut(host, "]"); bracketed && host[0] == '[' {
		port, ported = strings.CutPrefix(after, ":")
		return inside[1:], port, ported
	}
	return strings.Cut(host, ":")
}

// noOnesName reports whether host is this machine or an address of the network, and so
// nothing that anybody signs in as.
func noOnesName(host string) bool {
	_, err := netip.ParseAddr(host)
	return err == nil || strings.EqualFold(host, "localhost")
}

// onlyAName reports whether user, which stands alone before the host of an address, says who
// signs in and nothing that signs them in: where the scheme is one whose clients ask for the
// password or a key by itself, and where it is a plain word. HTTP's and a message broker's
// are as often as not a token.
func onlyAName(scheme, user string) bool {
	return namesOnly.MatchString(scheme) && plainName.MatchString(user) && Secrets(user) == user
}

// userAndPassword reports whether s is `user/password`, and not a package's `@scope/name`.
func userAndPassword(s string) bool {
	user, password, two := strings.Cut(s, "/")
	return two && user != "" && user[0] != '@' && password != "" && !strings.Contains(password, "/")
}

// Userinfo masks the userinfo of a value that is one URL — a proxy variable,
// an agent gateway's base URL — whole, username included: the host is the
// useful part, the userinfo is the secret. A value with no userinfo comes
// back as it is.
//
// For one setting's value, where Credentials is for text: the whole value is
// what a client reads, so the rules are the client's, and they differ from
// text's in two places. A value may have no scheme, and an `@` anywhere in it
// may be the one that ends a userinfo.
//
// **Parsed by hand rather than by url.Parse, because url.Parse does not read
// every working value as a URL.** Given `bob:s3cret@proxy.corp:3128` — with
// no scheme, which is what a great many shells actually export as a proxy —
// url.Parse takes `bob` for the scheme and the rest for an opaque body, so
// u.User is nil, and net.overview printed the password in the clear directly
// underneath its own published promise that proxy credentials are masked. It
// is not a form to dismiss as malformed: golang.org/x/net/http/httpproxy
// re-parses a schemeless value with `http://` prepended, so the credential
// works, and rta's own http plugin reaches through it via DefaultTransport.
// And url.Parse refuses a userinfo holding a space, a `^`, a `{` or a `|`,
// which the URL parsers agents are written with percent-encode and send. A
// value that authenticates is a value that has to be masked.
//
// Scanning for the userinfo covers every spelling with one rule and no
// dependency on a parser's opinion of what a URL is.
func Userinfo(raw string) string {
	prefix, rest := cutKnownScheme(raw)
	// **The last `@`, not the first**, because that is where url.Parse splits
	// — and url.Parse is what net/http reads a proxy variable with. A password
	// holding a raw `@`, `bob:P@ssw0rd@proxy.corp:3128`, is a working
	// configuration that authenticates as bob with P@ssw0rd; cut at the first
	// `@`, this printed `***@ssw0rd@proxy.corp:3128`, most of the password.
	//
	// **And the last in the whole value, not in its authority.** The scan
	// stopped at the authority's end, the first `/`, `?` or `#`, so that an
	// `@` in a path would not mask the host — and a raw `/`, `?` or `#` in a
	// password ends the authority just as early. `bob:2024/Secret@proxy.corp`
	// is, to url.Parse, a proxy at bob:2024 with a path and no userinfo, and
	// the scan, finding no `@` in that authority, printed the password whole.
	// `bob:s3/cr3t@…`, which url.Parse refuses for its port, was printed the
	// same way. Nothing in such a value tells the password from a path, so the
	// rare value whose path holds an `@` loses its host to the mask, and a
	// password never reaches the screen; a proxy's path, query and fragment
	// are never read, by net/http or by the SOCKS dialer, so for a proxy
	// nothing is lost at all.
	at := strings.LastIndex(rest, "@")
	if at < 0 {
		return raw
	}
	return prefix + Masked + "@" + rest[at+1:]
}

// cutKnownScheme is raw after its scheme and the `://` that ends it, and those.
//
// A `://` is the end of a scheme only when what stands before it is one
// (isScheme). The first one anywhere in the value was taken for it, so
// `bob:s3cret@proxy.corp:3128/x://y` — schemeless, and read by net/http
// as bob with s3cret, since the path is not its business — was split
// after the credential, and printed whole; and `bob:x://s3cret@…`, whose
// password holds the `://`, printed the username and the password's
// first letter as though they were a scheme.
func cutKnownScheme(raw string) (scheme, rest string) {
	if i := strings.Index(raw, "://"); i >= 0 && isScheme(raw[:i]) {
		return raw[:i+3], raw[i+3:]
	}
	return "", raw
}

var (
	// scheme://, then everything up to the last @ before the path, query or
	// fragment: a password may hold an @, and the host is what follows the
	// last one (url.Parse reads it so).
	urlUserinfo = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.\-]*://)[^/?#\s]*@`)

	// A parameter in a query or a form body, whose name is held to credname's
	// list: the one the http dry run and the completion history read. This
	// kept a list of its own, of exact names, and the sealed record wrote down
	// the `?private_token=`, `?api_token=` and `?session=` the history forgot.
	// The list matches words inside a name, so a `?tokenize=` loses its value
	// too, which is the side to be wrong on in a record kept for good. The
	// value ends where a URL does in prose — at a quote, a backtick, an angle
	// or round bracket, a semicolon — so the quote that closes a command or a
	// message around the URL is not taken with it. A fragment's are read the same
	// way: an OAuth provider answers with the token as the first of them.
	queryParam = regexp.MustCompile(`([?&;#]([^=&#?;\s"'\x60<>()]+)=)[^&#\s"'\x60<>);]*`)

	// What an image that is named by its content ends in.
	digest = regexp.MustCompile(`@(?:sha256|sha512|blake3):[0-9a-f]{64,}$`)

	// The schemes whose clients take a name alone for a name.
	namesOnly = regexp.MustCompile(`(?i)^(?:ssh|sftp|git\+ssh|ssh\+git|postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?)://$`)

	// A name as people and systems have one, with nothing written in it for something else.
	plainName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

	// A header at the start of a value or of a line, the value of every header
	// in a list of them being one string, its name held to the same list:
	// GitLab's PRIVATE-TOKEN, Vault's X-Vault-Token and Google's X-Goog-Api-Key
	// were masked by the dry run and kept in clear by the record.
	headerLine = regexp.MustCompile(`(?m)(^[ \t]*([!#$%&'*+.^_\x60|~0-9A-Za-z-]+)[ \t]*:[ \t]*)[^\r\n]*`)
)
