package plugin

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/this-is-tobi/rta/internal/redirect"
	"github.com/this-is-tobi/rta/pkg/view"
)

// RedirectPolicy is how a plugin's HTTP client answers a redirect.
//
// A plugin's request carries its credential in a header, an Authorization or
// an X-Vault-Token or an api-key, and Go's client forwards every header but
// Authorization and Cookie to wherever a redirect points, and those two as
// well to another port or scheme of the same host. A client that follows any
// redirect hands the credential to an address the server named, an SSO
// proxy's sign-in page among them, and one that turns a write answered 301,
// 302 or 303 into a GET reports a write that never happened as one that
// succeeded.
type RedirectPolicy int

const (
	// RedirectSameOrigin follows a redirect to the same scheme, host and port
	// as the request it answers, an omitted port being its scheme's and a host
	// compared in any case, at most five times, and only one that keeps the
	// request what it was: a 307 or a 308 keeps a write a write with its body,
	// and a 301, 302 or 303 on one would send it again as a GET without it.
	// The same origin is the server the operator named, verified the same way,
	// so following it sends the credential nowhere it was not already going,
	// and a base path or a trailing slash behind a reverse proxy just works.
	// Anything else is a RedirectRefusal, which a plugin words with Refusal.
	RedirectSameOrigin RedirectPolicy = iota
	// RedirectNever follows none: for a request whose signature binds the
	// address it was sent to.
	RedirectNever
	// RedirectReads follows a GET or a HEAD as RedirectSameOrigin does, and sends
	// no other request again, within its own address included: for an API that is
	// handed a credential in a request's body, as a token endpoint is a client
	// secret. A 307 or a 308 would send it whole to a path the server chose, and
	// the one asked for is the one place it is for.
	RedirectReads
)

// maxRedirects is past every legitimate canonicalisation, a trailing slash, a
// base path or a sign-in hop, and short of a loop.
const maxRedirects = 5

// RedirectReason is why a redirect was not followed.
type RedirectReason int

const (
	// RedirectElsewhere is another host or port.
	RedirectElsewhere RedirectReason = iota
	// RedirectUpgrade is plain HTTP sent on to HTTPS on the same host: the
	// call already crossed the network in the clear.
	RedirectUpgrade
	// RedirectDowngrade is HTTPS sent on to plain HTTP.
	RedirectDowngrade
	// RedirectRewrite is a 301, 302 or 303 answering a write, which would
	// have sent it again as a GET without its body.
	RedirectRewrite
	// RedirectLoop is more than five redirects for one call.
	RedirectLoop
	// RedirectPolicyNever is any redirect, to a client that follows none, or none
	// of a request like this one.
	RedirectPolicyNever
)

// RedirectRefusal is a redirect a policy did not follow: the 3xx, the method
// of the request it answered, and where it came from and pointed to. From and
// To keep only a scheme, a host and a port, since the path and query of a
// sign-in redirect can carry a token and a refusal is read, and recorded.
//
// **A To with a path is a plugin's own word for where its service is now.** No
// policy leaves one. A plugin whose setting is not the base its requests are
// joined to, one that adds a version's path itself, knows better than Refusal
// what the setting has to hold: it writes the whole of that in To, and Refusal
// says and offers it as it is.
type RedirectRefusal struct {
	Status   int
	Method   string
	From, To *url.URL
	Reason   RedirectReason

	// asked is the path the call first asked for and sent the one the redirect
	// points to, both escaped: read beside the setting, they say what the base
	// path is at the other end (movedTo). Of the second, what stands before the
	// request's own path is offered as that base, and nothing else is printed.
	asked, sent string
	// policy is the one that did not follow it, which tells a client that sends a
	// write once from one that follows nothing.
	policy RedirectPolicy
}

func (e *RedirectRefusal) Error() string {
	return fmt.Sprintf("%s answered %s with %d to %s, which was not followed", e.From, e.Method, e.Status, e.To)
}

// CheckRedirect is p as an http.Client's CheckRedirect. Go hands it the
// request a redirect would send, method already rewritten, which is how a
// write turned into a GET is caught before it goes out.
func (p RedirectPolicy) CheckRedirect(next *http.Request, via []*http.Request) error {
	prev := via[len(via)-1]
	refuse := func(reason RedirectReason) error {
		status := 0
		if next.Response != nil {
			status = next.Response.StatusCode
		}
		return &RedirectRefusal{Status: status, Method: prev.Method,
			From: originOf(prev.URL), To: originOf(next.URL), Reason: reason,
			asked: via[0].URL.EscapedPath(), sent: next.URL.EscapedPath(), policy: p}
	}
	switch {
	case p == RedirectNever:
		return refuse(RedirectPolicyNever)
	case len(via) > maxRedirects:
		return refuse(RedirectLoop)
	case prev.URL.Scheme == "https" && next.URL.Scheme != "https":
		return refuse(RedirectDowngrade)
	case !sameOrigin(prev.URL, next.URL):
		if prev.URL.Scheme == "http" && next.URL.Scheme == "https" && redirect.SameHost(prev.URL, next.URL) {
			return refuse(RedirectUpgrade)
		}
		return refuse(RedirectElsewhere)
	case p == RedirectReads && prev.Method != http.MethodGet && prev.Method != http.MethodHead:
		return refuse(RedirectPolicyNever)
	case next.Method != prev.Method:
		return refuse(RedirectRewrite)
	}
	return nil
}

// Refusal words e for req's reader under <namespace>.redirect.refused.
// setting is the input that holds the service's URL, base path included, named
// the way the reader changes it; hint is the product's own sentence for a
// redirect to another address, what in the product sends one and what to point
// at instead, "" for none. A forward is said to be why when the call went
// through one, since its fix is the profile's.
//
// The setting's value is read from req, to say what it has to be instead: the
// whole of it, with the base path the service has at the new address, or, when
// the redirect does not say, why it does not and no URL (movedTo).
func (e *RedirectRefusal) Refusal(req Request, namespace, setting, hint string) *view.Error {
	return e.refusal(req, namespace, setting, redirectWords{hint: hint})
}

// redirectWords are a product's own words for a refused redirect, each "" for
// none: a Service's RedirectHint, RedirectCause and URLForm.
type redirectWords struct{ hint, cause, form string }

// refusal is Refusal with everything a Service has to say of its product.
func (e *RedirectRefusal) refusal(req Request, namespace, setting string, words redirectWords) *view.Error {
	sf := req.Surface()
	form := holding(sf.SettingName(setting), words.form)
	moved, unsaid := e.movedTo(sf.SettingName(setting), req.String(setting))
	forward := req.Tunnel() != TunnelNone
	fix := e.because()
	switch e.Reason {
	case RedirectElsewhere:
		follow := fix
		switch {
		case forward:
			fix = "the address it named is the service's own, outside the forward the profile opened, and rta " +
				"follows a redirect only within the address it was given: give the profile a connection that reaches it"
		case words.hint != "":
			fix = words.hint + " — " + follow
		case moved != "":
			fix = "if the service answers there, what reaches it is " + sf.SettingTo(setting, moved) + "; " + follow
		default:
			fix = unsaid + form + "; " + follow
		}
	case RedirectUpgrade:
		switch {
		case forward:
			fix = "`tunnel-tls: true` on that connection addresses the forward over HTTPS — the call crossed the " +
				"network in the clear before the redirect came back"
		case moved != "":
			fix = sf.SettingTo(setting, moved) + " reaches it directly — " + fix
		default:
			fix = unsaid + form + " — " + fix
		}
	case RedirectPolicyNever:
		why := fix
		point := "point " + sf.SettingName(setting) + " at the address the service answers on"
		switch {
		// The end of the forward is what the setting holds, and the host fills it.
		case forward:
			fix = "the profile's connection has to lead to where the service answers with no redirect"
		case !e.within():
			fix = point + form
		// The path as it was asked is no news of the base: what would be offered is
		// what the setting holds already.
		case moved != "" && strings.TrimRight(e.asked, "/") != strings.TrimRight(e.sent, "/"):
			fix = sf.SettingTo(setting, moved) + " reaches it directly"
		default:
			fix = point + ", base path included" + form
		}
		if why != "" {
			fix += " — " + why
		}
	}
	// Not of an upgrade or a rewrite, which are a front's doing whatever is behind
	// it, nor of any redirect at all to a client that follows none.
	explained := e.Reason == RedirectElsewhere || e.Reason == RedirectDowngrade || e.Reason == RedirectLoop
	if words.cause != "" && explained {
		fix = words.cause + "; " + fix
	}
	return view.Errorf(namespace+".redirect.refused", "%s", e.said(req.Reached(e.From.String()))).WithHint(fix)
}

// said is what happened, of a server named by from.
func (e *RedirectRefusal) said(from string) string {
	to := e.To.String()
	switch e.Reason {
	case RedirectElsewhere:
		return fmt.Sprintf("%s answered with a redirect to %s, another address, which rta does not follow", from, to)
	case RedirectUpgrade:
		return fmt.Sprintf("%s answered with a redirect to %s: it serves this over HTTPS, and this call went out over plain HTTP", from, to)
	case RedirectDowngrade:
		return fmt.Sprintf("%s answered with a redirect to %s, over plain HTTP, which rta never follows", from, to)
	case RedirectRewrite:
		return fmt.Sprintf("%s answered this %s with %d, which would have sent it again as a GET without its body; "+
			"it was not sent again", from, e.Method, e.Status)
	case RedirectLoop:
		return fmt.Sprintf("%s redirected this call more than five times", from)
	}
	if e.within() {
		return fmt.Sprintf("%s answered this %s with a redirect within its own address, which this client does not follow", from, e.Method)
	}
	return fmt.Sprintf("%s answered with a redirect to %s, which this client never follows", from, to)
}

// within reports whether e points to the address that was asked, at whatever path.
func (e *RedirectRefusal) within() bool { return sameOrigin(e.From, e.To) }

// because is why it was not followed, and whose it is to fix where that is not the
// reader: all there is to say of a redirect from a host no setting names. "" for a
// client that follows none, which is the plugin's own reason.
func (e *RedirectRefusal) because() string {
	switch e.Reason {
	case RedirectElsewhere:
		return "rta follows a redirect only within the address it was given, since a credential goes with every request"
	case RedirectUpgrade:
		return "the call and its credential crossed the network in the clear before the redirect came back, and " +
			"following it would do so again on every call"
	case RedirectDowngrade:
		return "following it would send the credential in the clear: the service, or a proxy in front of it, sends " +
			"HTTPS clients to plain HTTP, and that is theirs to fix"
	case RedirectRewrite:
		return "rta follows a redirect of a write only when it is a 307 or 308, which keep it a write — a proxy in " +
			"front of the service that answers writes with 301, 302 or 303 does this"
	case RedirectLoop:
		return "the service, or a proxy in front of it, redirects in a loop"
	case RedirectPolicyNever:
		if e.policy == RedirectReads {
			return "what a " + e.Method + " carries can be a credential, so it is sent to the path asked for and to no other"
		}
	}
	return ""
}

// movedTo is what the setting, whose value is now, has to be for the service to
// be reached where e points: that address, with the base path the service has
// there. When the redirect does not say, it is "" and unsaid is why.
//
// **The whole of it, or nothing.** The setting holds the base every request's
// path is joined to, and an address without it, or with the path it had where it
// was, was offered as the one that reaches the service and reached a server with
// nothing to read. The base is what stands before the request's own path at the
// other end, and is what it was when no path changed. A redirect to anything
// else, a page that signs somebody in, says nothing of where the service is.
//
// **And only of the server the setting names.** A plugin's calls may go
// elsewhere, to a log's storage or to another service of the same cloud, and
// where one of those moved is no place for the setting's service: its credential
// went there once the url made of the two was typed.
//
// Read from the path the call first asked for, and not from the request this
// redirect answered: a redirect within the address is followed, and may have
// moved the base path before this one changed the scheme. A trailing slash,
// which such a redirect often adds, is no change of path.
func (e *RedirectRefusal) movedTo(setting, now string) (moved, unsaid string) {
	because := func(why string) (string, string) {
		return "", why + ", so the redirect does not say what " + setting + " has to be instead"
	}
	if (e.To.Scheme != "http" && e.To.Scheme != "https") || e.To.Hostname() == "" {
		return because("that is no http:// or https:// address with a host")
	}
	there := originOf(e.To).String()
	if path := e.To.EscapedPath(); path != "" {
		return there + path, ""
	}
	base, err := url.Parse(strings.TrimSpace(now))
	asked, sent := strings.TrimRight(e.asked, "/"), strings.TrimRight(e.sent, "/")
	switch {
	case err != nil || base.Host == "":
		if asked == sent {
			return "", "if the service answers there, " + setting + " is what has to name it"
		}
	case !sameOrigin(e.From, base):
		return because("the call did not go to the address " + setting + " holds")
	default:
		path := strings.TrimRight(base.EscapedPath(), "/")
		own, below := strings.CutPrefix(asked, path)
		before, same := strings.CutSuffix(sent, own)
		switch {
		case asked == sent:
			return there + path, ""
		case below && same && strings.HasPrefix(own, "/"):
			return there + before, ""
		// The same host, and a path still under the base: what changed is the
		// request's own, as a server that renamed what was asked for sends it on.
		case e.Reason == RedirectUpgrade && path != "" && strings.HasPrefix(sent, path+"/"):
			return there + path, ""
		}
	}
	return because("the path changed too, as it does on the way to a sign-in page")
}

// sameOrigin reports whether a and b are one scheme, one host
// (redirect.SameHost), and one port, an omitted port being the scheme's.
func sameOrigin(a, b *url.URL) bool {
	return a.Scheme == b.Scheme && redirect.SameHost(a, b) && port(a) == port(b)
}

// port is u's port, its scheme's when it names none.
func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch u.Scheme {
	case "https":
		return "443"
	case "http":
		return "80"
	}
	return ""
}

// originOf is u's scheme, host and port alone.
func originOf(u *url.URL) *url.URL {
	if u == nil {
		return &url.URL{}
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}
}
