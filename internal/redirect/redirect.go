// Package redirect is the redirect policy rta's own clients follow when they
// fetch what anybody may fetch: release assets, OCI blobs, and the public
// catalogues that eol, audit.deps and the package registries read from.
//
// **Any host, never down to plain http, and never a write turned into a read.**
// net/http follows a redirect anywhere, ten times, in any direction. Another
// host is not a reason to stop here: a GitHub release asset is served from
// another host by design, the content is checked against its digest after, and
// a hop between two https hosts is as trustworthy as the first. A hop from
// https to http is: it hands the request, and the answer rta then believes —
// a version, a vulnerability list, an artifact's checksum — to anybody on the
// path. And a 301, 302 or 303 answered to a POST is sent again as a GET
// without its body, which turns osv's batch query into a request for nothing
// that can come back looking answered.
//
// Not the policy for a request that carries a credential of the operator's,
// which belongs to the address it was given: the operator channel follows no
// redirect, http.* hands every one back, and gitignore and audit.web keep to
// the host they started at.
package redirect

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/textclean"
)

// maxHops is net/http's own bound, kept: a download may be redirected a few
// times on its way to a blob store, and ten is past every one of those.
const maxHops = 10

// Follow is an http.Client's CheckRedirect under this package's policy.
func Follow(next *http.Request, via []*http.Request) error {
	prev := via[len(via)-1]
	switch {
	case len(via) >= maxHops:
		return Refuse("stopped after %d redirects", len(via))
	case next.URL.Scheme != "https" && slices.ContainsFunc(via, func(r *http.Request) bool { return r.URL.Scheme == "https" }):
		return Refuse("%s answered with a redirect to %s, over plain http, which rta does not follow from https",
			origin(prev.URL), origin(next.URL))
	case next.Method != prev.Method:
		return Refuse("%s answered this %s with a redirect that would send it again as a %s without its body, "+
			"which rta does not follow", origin(prev.URL), prev.Method, next.Method)
	}
	return nil
}

// SameHost reports whether a and b name one host, whatever their ports, for a
// policy that keeps a request to the host it was given.
//
// **In any case of the letters DNS has, and of no others.** strings.EqualFold
// folds as Unicode does, where the Kelvin sign (U+212A) is a k and the long s
// (U+017F) an s, and net/http asks for a name that holds one as the xn-- name it
// is, which is another host's. A redirect to it was followed as one within the
// host, with the credential.
func SameHost(a, b *url.URL) bool { return sameName(a.Hostname(), b.Hostname()) }

// sameName compares a and b byte for byte, A to Z being a to z.
func sameName(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if lower(a[i]) != lower(b[i]) {
			return false
		}
	}
	return true
}

func lower(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

// Client is a client under the policy with nothing else set, for a caller
// that bounds each request with its context.
func Client() *http.Client { return &http.Client{CheckRedirect: Follow} }

// Refuse is what a CheckRedirect answers a redirect it does not follow with.
func Refuse(format string, args ...any) error { return refusal(fmt.Sprintf(format, args...)) }

type refusal string

func (r refusal) Error() string { return string(r) }

// Cause is what went wrong with a request for asked, without the address it was
// asking: net/http puts that in front of every failure, and after a redirect it
// is the one the answer named. A release asset and a blob are served from one
// that carries the signature it is read with.
//
// **The host a redirect was followed to is still named**, by its scheme, host
// and port, since asked, which is all the caller says, is not the one that
// failed: a download that a proxy lets as far as the release and no further
// read as a failure of the release's host, which had answered. Not for a
// redirect a policy refused (Refuse), where net/http puts the address it leads
// to in front and nothing was asked there.
func Cause(asked string, err error) error {
	var failed *url.Error
	if !errors.As(err, &failed) || failed.Err == nil {
		return err
	}
	cause := failed.Err
	switch {
	case Unread(err):
		cause = errUnread
	case Garbled(err):
		cause = errGarbled
	case NotHTTP(err):
		cause = errNotHTTP
	}
	var refused refusal
	if at := Elsewhere(asked, failed.URL); at != "" && !errors.As(cause, &refused) {
		return fmt.Errorf("redirected to %s: %w", at, cause)
	}
	return cause
}

// Elsewhere is the scheme, host and port of last, the address a request for
// asked ended at, when they are not asked's, or "".
//
// A port that is the scheme's own is the same as none. go-git calls
// https://host:443 as https://host, and a clone of the first was told that it had
// been redirected to the second.
func Elsewhere(asked, last string) string {
	from, ferr := url.Parse(asked)
	to, terr := url.Parse(last)
	if ferr != nil || terr != nil || from.Scheme == to.Scheme && SameHost(from, to) && port(from) == port(to) {
		return ""
	}
	return origin(to)
}

// Status is the status a request for asked ended with, after the host that gave
// it when a redirect was followed to another one: an asset and a blob are served
// from one by design, and the status read as the first host's.
func Status(asked string, resp *http.Response) string { return sentTo(asked, resp) + StatusLine(resp) }

// maxWords is how much is shown of the words a server puts beside a status, in cells.
const maxWords = 80

// StatusLine is the status of resp: its number, and the words that belong to it.
//
// **Those beside it in the answer are the server's to choose**, as many as it likes, and bare
// they went on as the sentence they were quoted in. So any that are not the number's own are
// in quotation marks, and cut to a line.
func StatusLine(resp *http.Response) string {
	code, own := strconv.Itoa(resp.StatusCode), http.StatusText(resp.StatusCode)
	said := strings.TrimSpace(strings.TrimPrefix(resp.Status, code))
	if said == "" || strings.EqualFold(said, own) {
		return strings.TrimSpace(code + " " + own)
	}
	return code + " " + textclean.Quoted(said, maxWords)
}

// sentTo is the clause that names the host resp came from, "" when it is the one
// that was asked.
func sentTo(asked string, resp *http.Response) string {
	if at := Elsewhere(asked, resp.Request.URL.String()); at != "" {
		return "redirected to " + at + ": "
	}
	return ""
}

// Body is an answer's body, which tells a read that failed as Status tells a
// status: the host that stopped sending is not always the one that was asked.
func Body(asked string, resp *http.Response) io.ReadCloser {
	return arriving{resp.Body, sentTo(asked, resp)}
}

type arriving struct {
	io.ReadCloser
	from string
}

func (a arriving) Read(p []byte) (int, error) {
	n, err := a.ReadCloser.Read(p)
	if err != nil && a.from != "" && !errors.Is(err, io.EOF) {
		err = fmt.Errorf("%s%w", a.from, err)
	}
	return n, err
}

// port is the one a request for u goes to, which is its scheme's where it names none.
func port(u *url.URL) string {
	if named := u.Port(); named != "" {
		return named
	}
	return map[string]string{"http": "80", "https": "443"}[u.Scheme]
}

var (
	errUnread  = errors.New("the answer is a redirect to an address that does not parse")
	errGarbled = errors.New("the answer holds a header that does not parse")
	errNotHTTP = errors.New("the answer is not HTTP")
)

// Unread reports whether err is net/http's for a redirect to an address it
// could not parse, which no CheckRedirect is asked about. It has no type, and
// quotes the address whole, so it is known by how it opens and said without
// its words.
func Unread(err error) bool {
	var failed *url.Error
	return errors.As(err, &failed) && failed.Err != nil &&
		strings.HasPrefix(failed.Err.Error(), "failed to parse Location header ")
}

// Garbled reports whether err is net/http's for an answer with a header that
// does not parse, which it quotes whole: a Location with a control character in
// it is one, refused before it is read as an address (Unread), and a cookie is
// another. So is one net/http reads for itself, to know where the answer ends.
func Garbled(err error) bool {
	var said textproto.ProtocolError
	return errors.As(err, &said) && strings.HasPrefix(string(said), "malformed MIME header") ||
		opens(err, "bad Content-Length ", "http: message cannot contain multiple Content-Length headers",
			"unsupported transfer encoding: ", "too many transfer encodings: ")
}

// NotHTTP reports whether err is net/http's for an answer whose first line is not
// one of HTTP's. It quotes that line, and a server of another kind says there what
// it could not make sense of: the request, with its path and its query.
func NotHTTP(err error) bool {
	return opens(err, "malformed HTTP response ", "malformed HTTP status code ", "malformed HTTP version ")
}

// opens reports whether what net/http says went wrong opens on one of words, which
// it gives no type.
func opens(err error, words ...string) bool {
	if err == nil {
		return false
	}
	var failed *url.Error
	if errors.As(err, &failed) && failed.Err != nil {
		err = failed.Err
	}
	said := strings.TrimPrefix(err.Error(), "net/http: HTTP/1.x transport connection broken: ")
	return slices.ContainsFunc(words, func(w string) bool { return strings.HasPrefix(said, w) })
}

// origin is a URL as a refusal names it: scheme and host, never the path or
// query, where a signed download carries its token.
func origin(u *url.URL) string { return u.Scheme + "://" + u.Host }
