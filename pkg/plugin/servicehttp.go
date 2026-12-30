package plugin

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/pkg/view"
)

// defaultResponseTimeout is how long a request waits for its response's
// headers when the Service names no other wait.
const defaultResponseTimeout = 30 * time.Second

// idleConnection is how long a connection waits for the next request of its call.
const idleConnection = 10 * time.Second

// proxyFromEnvironment is the proxy a request goes through, as HTTP(S)_PROXY
// and NO_PROXY say: the host hands both to every plugin. A variable so a test
// can stand in for net/http's, which reads the environment once per process.
var proxyFromEnvironment = http.ProxyFromEnvironment

// HTTPClient is the client an HTTP API's calls go through, for one call:
// build it in the handler and let it go with the call.
//
// **Never keep one past the call** — in a package variable, a cache, a
// session that outlives it — as the obvious optimisation would. One plugin
// process serves every profile and every caller, and a kept client pools
// connections across them: one opened with one profile's client certificate
// would carry the next profile's request.
//
// Its transport states every setting a call relies on: the proxy, HTTP/2, and
// the dial and handshake timeouts http.DefaultTransport has. Stated, not
// cloned from that global, which any dependency may have replaced or changed;
// and never a bare http.Transport, which has none of them — two plugins built
// one the moment a CA was named, and lost the operator's proxy with it. Its
// ResponseHeaderTimeout (Service.ResponseTimeout, 30 seconds by default)
// bounds a server that takes a request and never answers, which nothing else
// would: the host bounds no call. It bounds the wait for the headers alone,
// so a long download still streams. No overall Timeout, for that download,
// and no cookie jar, so nothing one call was told rides on the next.
//
// CheckRedirect is s.Redirects. A request body must be one Go can send again,
// a bytes or strings reader, or a 307 comes back as a response rather than
// being followed.
//
// Refused for a Service reached by no URL, and for an https:// proxy beside
// ca-file, tls-server-name, cert-file or a certificate the operator trusted for
// the server on first use (<ns>.proxy.tls): Go reaches the proxy with the TLS
// settings meant for the server behind it, so what vouches for the one would
// vouch for the other, and what names the operator to the one would name them to
// the other, which the operator never said. Beside an http:// url there is no
// server to vouch for, and a Service that says so (CAForProxy, CAForEveryHost)
// checks the proxy against ca-file's CA in place of the system's roots.
//
// **The proxy is asked about again for every request**, since it is chosen by the
// host a request is for. A plugin that calls another host with this client went
// through an https:// proxy with every one of those settings where NO_PROXY
// names url's host and not that one. Such a call fails before the proxy is
// dialled, with this same refusal, which Refusal answers as it is. ElsewhereClient
// is the one to call such a host with.
//
// So does a call whose proxy is not written as one (<ns>.proxy.invalid): a / in its
// password ends the address there, and what Go dials is the user and a part of it. A bare
// % leaves none that parses, and Go would call the server with no proxy at all.
//
// So does an https:// call that a proxy took and did not carry
// (<ns>.proxy.auth.missing, .proxy.auth.failed, .proxy.refused), which Go says in
// the proxy's own words and with nothing of whose they are. An http:// call's
// answer is the plugin's to read, a proxy's 407 among them: nothing but a
// transport of another type could look at it first.
func (s Service) HTTPClient(req Request) (*http.Client, *view.Error) {
	if verr := s.overHTTP(); verr != nil {
		return nil, verr
	}
	target, verr := s.Target(req)
	if verr != nil {
		return nil, verr
	}
	plan, verr := s.TLS(req)
	if verr != nil {
		return nil, verr
	}
	if verr := s.proxyTLS(req, target); verr != nil {
		return nil, verr
	}
	transport := s.transport(cmp.Or(plan.Config, plan.proxy))
	transport.Proxy = func(r *http.Request) (*url.URL, error) {
		if verr := s.proxyTLS(req, r.URL); verr != nil {
			return nil, verr
		}
		// The CA stands in for the system's roots for all this client meets, and it
		// was named for the proxy: a certificate of its issuer would pass for any
		// https:// host.
		if s.CA == CAForProxy && plan.proxy != nil && r.URL.Scheme == "https" {
			return nil, view.Errorf(s.Namespace+".conn.invalid", "%s is not %s, whose client checks only a proxy against the CA it is given",
				originOf(r.URL), s.Product).WithHint("Service.ElsewhereClient is the client for a host no setting names")
		}
		return s.proxyFor(r)
	}
	return &http.Client{Transport: transport, CheckRedirect: s.Redirects.CheckRedirect}, nil
}

// proxyFor is the proxy r goes through, and the refusal of a call whose proxy is not
// written as one, before anything is dialled (proxyenv.Unread).
func (s Service) proxyFor(r *http.Request) (*url.URL, error) {
	proxy, err := proxyFromEnvironment(r)
	proxy, err = proxyenv.Checked(r.URL, proxy, err)
	var unread *proxyenv.Unread
	if errors.As(err, &unread) {
		return nil, view.Errorf(s.Namespace+".proxy.invalid", "%v, so %s was not asked", unread, s.Product).
			WithHint(proxyenv.Form + "; and " + s.withoutProxy(r.URL))
	}
	return proxy, err
}

// overHTTP refuses an HTTP client to a Service that is not reached by a URL.
func (s Service) overHTTP() *view.Error {
	if s.Reach == EndpointURL {
		return nil
	}
	return view.Errorf(s.Namespace+".conn.invalid", "%s is not reached over HTTP, so it has no HTTP client", s.Product).
		WithHint("Service.HTTPClient is for a Service whose Reach is EndpointURL")
}

// notCarried is the refusal of a call to target that proxy answered with status in
// place of carrying it. By the status and never by the words beside it, which are
// the proxy's to choose, and with nothing of what the environment signs in with.
//
// **A sign-in the proxy did not take ends .auth.failed**, so that a tile stops
// asking: a proxy's accounts are as often a directory's, which locks one after a
// few wrong passwords. One that was not given is no such thing
// (view.Error.CredentialRefused).
func (s Service) notCarried(proxy, target *url.URL, status int) *view.Error {
	named, without := proxyNamed(proxy, target), s.withoutProxy(target)
	if status == http.StatusProxyAuthRequired {
		held := proxyVariable(target) + " holds them before the proxy's host, as http://user:password@host:port, each " +
			"percent-encoded; and " + without
		if proxy.User == nil {
			return view.Errorf(s.Namespace+".proxy.auth.missing", "%s wants a user and a password, and was given none", named).
				WithHint(held)
		}
		return view.Errorf(s.Namespace+".proxy.auth.failed", "%s did not accept the user and the password it was given", named).
			WithHint(held)
	}
	answered := strings.TrimSpace(strconv.Itoa(status) + " " + http.StatusText(status))
	return view.Errorf(s.Namespace+".proxy.refused", "%s answered %s and did not carry the call", named, answered).
		WithHint("what the proxy lets through, and its way to " + target.Hostname() + ", are what to check; and " + without)
}

// transport is the transport an HTTP API's calls go through, with cfg as its
// TLS settings. A proxy that does not carry a call is worded here, where its answer
// is still a proxy's (notCarried).
//
// Its connections are kept for the next request of the same call and for nothing else
// (HTTPClient), so not for the minute and a half that is usual for a client a program
// keeps: a plugin that answers an agent makes a transport a call, and held the
// connections of every call of that time.
func (s Service) transport(cfg *tls.Config) *http.Transport {
	wait := s.ResponseTimeout
	switch {
	case wait == 0:
		wait = defaultResponseTimeout
	case wait < 0:
		wait = 0
	}
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Transport{
		Proxy:                 s.proxyFor,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       idleConnection,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: wait,
		TLSClientConfig:       cfg,
		OnProxyConnectResponse: func(_ context.Context, proxy *url.URL, connect *http.Request, resp *http.Response) error {
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			return s.notCarried(proxy, &url.URL{Scheme: "https", Host: connect.Host}, resp.StatusCode)
		},
	}
}

// proxyTLS refuses an https:// proxy for a call whose TLS settings would reach
// the proxy too (sharedWithProxy), before anything is dialled. An http:// proxy
// carries the call as a tunnel, its TLS end to end, and a call with none of
// them checks the proxy against the system's roots, or against the CA a Service
// reads for it (checksProxy).
func (s Service) proxyTLS(req Request, target *url.URL) *view.Error {
	shared := s.sharedWithProxy(req)
	if shared == "" {
		return nil
	}
	proxy := httpsProxy(target)
	if proxy == nil {
		return nil
	}
	return view.Errorf(s.Namespace+".proxy.tls", "the proxy %s names, %s, is reached over TLS, and %s",
		proxyVariable(target), proxy.Host, shared).
		WithHint(sharedTLS + ", and NO_PROXY naming " + target.Hostname() + " reaches it directly")
}

// sharedTLS is why an https:// proxy and a server checked in a way of its own
// do not go together, and the proxy that does.
const sharedTLS = "Go reaches an https:// proxy with the TLS settings meant for the server behind it: an http:// proxy " +
	"carries the call with its TLS still end to end"

// sharedWithProxy is the clause saying which of the call's TLS settings Go would
// use with an https:// proxy as well as with the server, or "" for none: it
// handshakes such a proxy with the transport's own TLS settings, so ca-file's
// CA replaces the roots the proxy's certificate is checked against,
// tls-server-name is the name it is checked for, and cert-file is presented to a
// proxy that asks for a client certificate, which then knows who the operator is
// to the server.
//
// **What the operator trusted for the server on first use is one of them.** It
// stood in for the roots at the proxy too, and a proxy's certificate trusted as
// the server's let the proxy answer as the server and be sent the credential;
// the server's own, trusted as it should be, refused every proxy as a server
// that had changed.
func (s Service) sharedWithProxy(req Request) string {
	set := s.tlsSettings(req)
	if mode, verr := s.mode(req, set); verr != nil || mode == TLSDisable {
		return ""
	}
	var named []string
	if set.ca != "" {
		named = append(named, "ca-file")
	}
	if set.name != "" {
		named = append(named, "tls-server-name")
	}
	switch {
	case len(named) > 0:
		return req.Surface().SettingName(named...) + " would check its certificate as well as " + s.Product + "'s"
	case s.trusts(req):
		return "its certificate would be checked against the one trusted for " + s.Product
	case set.cert != "":
		return req.Surface().SettingName("cert-file") + " would be presented to it as well as to " + s.Product + ", if it asks"
	}
	return ""
}

// httpsProxy is the https:// proxy a call to target goes through, or nil.
func httpsProxy(target *url.URL) *url.URL {
	if proxy := proxyTo(target); proxy != nil && proxy.Scheme == "https" {
		return proxy
	}
	return nil
}

// proxied is the proxy the HTTP API's call that failed with err went through, nil
// for one that went direct and for every other service's, whose driver chose its
// own, and the address the call was for, nil when nothing says.
//
// The address is the one the request that failed was for, which net/http names,
// and the setting's only when it names none: a plugin asks another service of the
// same cloud with the same client, and that request goes through the proxy another
// variable names, or through one that NO_PROXY keeps the setting's host from.
func (s Service) proxied(req Request, err error) (proxy, target *url.URL) {
	var failed *url.Error
	if s.Reach == EndpointURL && errors.As(err, &failed) {
		if u, perr := url.Parse(failed.URL); perr == nil && u.Host != "" {
			target = u
		}
	}
	if target == nil {
		at, verr := s.Target(req)
		if verr != nil {
			return nil, nil
		}
		target = at
	}
	if s.Reach != EndpointURL {
		return nil, target
	}
	return proxyTo(target), target
}

// proxyTo is the proxy a call to target goes through, or nil. A setting net/http
// refuses, HTTP_PROXY in a CGI's environment, is the transport's to say, and so is one
// that is not written as a proxy, whose host is a part of what signs in to it.
func proxyTo(target *url.URL) *url.URL {
	proxy, err := proxyFromEnvironment(&http.Request{URL: target})
	if proxy, err = proxyenv.Checked(target, proxy, err); err != nil {
		return nil
	}
	return proxy
}

// proxyVariable is the variable that names the proxy a call to target goes
// through.
func proxyVariable(target *url.URL) string { return proxyenv.Variable(target) }
