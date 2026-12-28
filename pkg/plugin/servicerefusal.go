package plugin

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/redirect"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Refusal words a failed connection or request for req's reader, under the
// codes every connection plugin shares, or answers nil for a failure none of
// them names, which the plugin words itself, as <ns>.conn.failed by
// convention. A *view.Error comes back as it is.
//
// **Ask the driver's own errors first.** A server's coded answer, a status a
// driver typed, a reply it quotes because it could not parse it: whatever a
// server said is read by what it is before this is asked, since a server's
// words relayed with nothing typed under them can spell a dial's failure as a
// dial does (netdiag.go). A plugin may replace a hint for its product, never
// the code.
//
// **And word what it leaves by the reason alone**, errors.Unwrap of what
// client.Do answered: Go puts the address it last asked before the reason, which
// after a redirect that was followed is one the server gave, its signature or
// token in the query.
//
// **It names the server by the setting**, which is where a plugin's calls go. A
// call of its own to a host no setting names is ElsewhereRefusal's to word, and only
// the proxy that call went through is read here from the request that failed
// (proxied).
//
// In the order the plugins settled on, each reading only what it names: a
// refused redirect, or one to an address that does not parse; an answer with a
// header that does not, or that is not HTTP; a deadline; a name that did not
// resolve; a TLS handshake that failed with the proxy the call goes through
// (proxyHandshake); a certificate other than the one trusted for the server on
// first use, one nothing here trusts, one that names no host at all, one for
// another name — through a forward, ForwardNameRefusal — and any other verdict,
// each carrying the chain the server presented when no CA the operator named was
// the judge (presenting); a client certificate that is wanted; the proxy not
// taking the call, whatever stopped it; no route; nothing listening; a timeout;
// plain HTTP to a server that speaks only TLS, and TLS to one that answers in
// the clear. The certificate is asked before the dial, since the dial's
// questions read words where no errno is, and a certificate's names are the
// server's to choose; and whose it is before what is wrong with it, since every
// answer after that one is about the server.
func (s Service) Refusal(req Request, err error) *view.Error {
	if err == nil {
		return nil
	}
	var already *view.Error
	if errors.As(err, &already) {
		return already
	}
	sf := req.Surface()
	setting, endpoint := s.setting(), s.endpoint(req)
	proxy, target := s.proxied(req, err)
	named := strings.TrimSpace(req.String("tls-server-name")) != ""

	var moved *RedirectRefusal
	if errors.As(err, &moved) {
		return moved.refusal(req, s.Namespace, setting, redirectWords{hint: s.RedirectHint, cause: s.RedirectCause, form: s.URLForm})
	}
	if verr := s.misread(req.Reached(endpoint), err); verr != nil {
		return verr
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return s.timedOut(endpoint, proxy, target)
	}
	// The name first: a dial that could not resolve its host fails with a
	// *net.OpError around the *net.DNSError, and read the other way round,
	// every name nothing resolves was a port nothing listens on. The name the
	// resolver was asked, which through a proxy is the proxy's: the server's
	// own name is the proxy's to resolve.
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		name := dnsErr.Name
		if name == "" {
			name = HostOf(endpoint)
		}
		unknown := view.Errorf(s.Namespace+".host.unknown", "no address for %q", name).
			WithHint(sf.DNSHint(name) + through(proxy, target))
		// The setting is marked for its reader to correct only when the resolver said
		// that the host it names does not exist: one that failed says nothing of the
		// name, and through a proxy the name is the proxy's.
		if proxy == nil && dnsErr.IsNotFound && strings.EqualFold(name, HostOf(endpoint)) {
			unknown = unknown.WithInput(setting)
		}
		return unknown
	}
	if verr := s.proxyHandshake(req, err, proxy, target); verr != nil {
		return verr
	}
	// The handshake's verdict, when there is one, carries what the server
	// presented, which each refusal of a certificate below hands the host
	// (presenting). A server that presented none of the certificates trusted
	// for it is that before it is anything else: Go's own verdict on it is no
	// news, since what was trusted stood in for exactly that.
	var verifyErr *tls.CertificateVerificationError
	errors.As(err, &verifyErr)
	if verifyErr != nil && s.trusts(req) {
		return s.changed(req, endpoint, err)
	}
	// The CA named as where it belongs, not as something to pass: over MCP
	// ca-file is the operator's setting, and an agent told to pass it has no
	// such argument to give. Only for a verdict that means an issuer nothing
	// here vouches for (CertUntrusted), never a revoked certificate, which a
	// CA file would get past by checking less.
	// A copy of the CA that signed the server's certificate, expired in the CA
	// the operator named, whatever Go called it: an expired root is reported
	// as the certificate that expired, which read as the server's own.
	ca := s.tlsSettings(req).ca
	if verr := s.staleCA(req, ca, req.Reached(endpoint), verifyErr); verr != nil {
		return verr
	}
	if CertUntrusted(err) {
		if ca != "" {
			return s.unvouched(req, endpoint)
		}
		// macOS's own verifier, which answers when no CA is named, calls such a
		// certificate untrusted before it says that it names no host, and the CA
		// to name is then a detour that ends at the refusal for the name.
		if verifyErr != nil && len(verifyErr.UnverifiedCertificates) > 0 && namesNoHost(verifyErr.UnverifiedCertificates[0]) {
			return s.presenting(req, s.nameless(req, endpoint), err)
		}
		hint := "behind an internal CA, " + s.Product + " wants that CA rather than verification turned off: " +
			sf.CAHint("ca-file") + inspected(proxy)
		return s.presenting(req, view.Errorf(s.Namespace+".tls.untrusted", "%s presented a certificate nothing here trusts",
			req.Reached(endpoint)).WithHint(hint), err)
	}
	// A certificate that is not for the end of a forward is no fault of the
	// server's: the host fills the endpoint with 127.0.0.1, which a server's
	// certificate names only by luck. A name given and not matched is the
	// certificate's to explain, forward or not.
	var hostErr x509.HostnameError
	if errors.As(err, &hostErr) {
		if namesNoHost(hostErr.Certificate) {
			return s.presenting(req, s.nameless(req, endpoint), err)
		}
		if req.Tunnel() != TunnelNone && !named {
			return s.presenting(req, ForwardNameRefusal(req, s.Namespace+".tls.forward", endpoint, "server", hostErr), err)
		}
		hint := sf.SettingName("tls-server-name") + " checks it for one of those names in place of " + hostErr.Host +
			", as strictly; or reach the server by one of them"
		if named {
			hint = "the certificate is checked for the name in " + sf.SettingName("tls-server-name") +
				": name one it is for, or have it reissued for " + hostErr.Host
		}
		return s.presenting(req, view.Errorf(s.Namespace+".tls.name", "the certificate behind %s is for %s, not for %s",
			req.Reached(endpoint), CertNames(hostErr.Certificate), hostErr.Host).WithHint(hint), err)
	}
	// Every other verdict is its own reason, in the verifier's words, and
	// never "could not reach": the server was reached, and answered.
	if verifyErr != nil {
		rejected := view.Errorf(s.Namespace+".tls.rejected", "%s presented a certificate that does not verify: %v",
			req.Reached(endpoint), verifyErr.Err)
		if hint := CertPolicyHint(err); hint != "" {
			return s.presenting(req, rejected.WithHint(hint), err)
		}
		return s.presenting(req, rejected.WithHint("a certificate is checked for "+s.nameChecked(req)+"its dates and the "+
			"use it was issued for, as well as for who issued it"), err)
	}
	if alert := clientAlert(err); alert != "" {
		return s.wantsClient(req, endpoint, alert, proxy, target)
	}
	unroutable, refused := DialUnroutable(err), DialRefused(err)
	var netErr net.Error
	late := errors.As(err, &netErr) && netErr.Timeout()
	// Through a proxy, a dial that failed is the proxy's, whatever it failed
	// for: the server is the proxy's to reach, and "nothing is listening" about
	// the server sent its reader to check a server the call never got near.
	if AtProxy(err) && !late {
		return s.notTaken(err, proxy, target)
	}
	// Short of the host, before the port: a dial that found no way there
	// reached nothing that could refuse it, and read as refused, a server
	// behind a VPN that is down was "nothing is listening".
	if unroutable {
		return view.Errorf(s.Namespace+".conn.unreachable", "%s cannot be reached from this machine: %v",
			endpoint, dialReason(err)).
			WithHint("no route leads there from here — a VPN or tunnel the server sits behind that is down looks " +
				"exactly like this, and so does " + sf.SettingName(setting) + " naming an address on a network this " +
				"machine is not on")
	}
	if refused {
		hint := "is the server up, and is " + sf.SettingName(setting) + " right?"
		switch {
		// The address is the forward's own end, which the host filled in: no setting
		// the reader typed holds it, and what is gone is what stood behind it.
		case req.Tunnel() != TunnelNone:
			hint = "the forward the profile opened ended before the call reached it: is the server up, and does the " +
				"profile's connection lead to the port it answers on?"
		case s.Reach == EndpointHost:
			hint = "is the server up, and are " + sf.SettingName("host", "port") + " right?"
		}
		switch {
		case s.PortHint != "":
			hint += " " + s.PortHint
		case s.Port != 0:
			hint += " " + s.Product + " listens on " + strconv.Itoa(s.Port) + " by default"
		}
		return view.Errorf(s.Namespace+".conn.refused", "nothing is listening on %s", endpoint).WithHint(hint)
	}
	if late {
		return s.timedOut(endpoint, proxy, target)
	}
	if TLSExpected(err) && s.plain(req) {
		return s.onlyTLS(req, endpoint, proxy, target)
	}
	if TLSUnexpected(err) && !s.plain(req) {
		return view.Errorf(s.Namespace+".tls.unexpected", "this call reached %s over TLS, and it answers in the clear",
			req.Reached(endpoint)).WithHint(s.toPlain(req) + through(proxy, target))
	}
	return nil
}

// onlyTLS is the refusal of a call in the clear that reached a port that speaks TLS.
func (s Service) onlyTLS(req Request, endpoint string, proxy, target *url.URL) *view.Error {
	return view.Errorf(s.Namespace+".tls.expected", "this call reached %s in the clear, and it speaks only TLS",
		req.Reached(endpoint)).WithHint(s.toTLS(req) + through(proxy, target))
}

// AnswerRefusal words an HTTP answer that the service never gave, or answers nil
// for one it did, which is the plugin's to read: its status, and as much of its
// body as the plugin read.
//
// Two are of that kind, and only to a call in the clear. A port that speaks only
// TLS answers one with a 400, in the words of whatever stands in front of it
// (TLSExpected): .tls.expected, as Refusal words the same port when it answers
// with an alert. And a proxy answers one in the service's place: its 407 is
// .proxy.auth.missing or .proxy.auth.failed, as HTTPClient words it for a call over
// TLS. Any other status of a proxy's is not told from the service's, and is left.
func (s Service) AnswerRefusal(req Request, status int, body []byte) *view.Error {
	switch status {
	case http.StatusBadRequest:
		// Not handed to Refusal, which reads a failure's words: the rest of these are
		// whatever answered's to choose.
		if TLSExpected(errors.New(string(body))) && s.plain(req) {
			proxy, target := s.proxied(req, nil)
			return s.onlyTLS(req, s.endpoint(req), proxy, target)
		}
	case http.StatusProxyAuthRequired:
		if proxy, target := s.proxied(req, nil); proxy != nil && target.Scheme == "http" {
			return s.notCarried(proxy, target, status)
		}
	}
	return nil
}

// proxyHandshake is the refusal of a call whose TLS handshake failed with the
// https:// proxy on the way to the server, or nil for one that failed anywhere
// else, a proxy that could not be dialled among them.
//
// **Asked before any verdict on a certificate, since each of those is worded as
// the server's and hands the host what was presented (presenting).** Read the
// other way round, a proxy's certificate was offered to be trusted as the
// server's, and once somebody said yes it vouched for the proxy in both places:
// the proxy was let through, answered as the server, and was sent the
// credential. So nothing of it is handed over, and no hint names a setting that
// is the server's: what vouches for a proxy the machine's environment names is
// the machine's own trust store. Or the CA in ca-file, on a call in the clear to a
// Service that reads it for the proxy (checksProxy), where it stands in for that
// store: a CA added to the store then changed nothing.
func (s Service) proxyHandshake(req Request, err error, proxy, target *url.URL) *view.Error {
	set := s.tlsSettings(req)
	mode, verr := s.mode(req, set)
	refusal := s.proxyVerdict(req, err, proxy, target, verr == nil && s.checksProxy(mode, set))
	// Only a client a plugin built for itself gets here with them: HTTPClient
	// refuses the pair before anything is dialled.
	var verifyErr *tls.CertificateVerificationError
	if refusal != nil && errors.As(err, &verifyErr) && s.sharedWithProxy(req) != "" {
		return refusal.WithHint(sharedTLS + ", and " + s.withoutProxy(target))
	}
	return refusal
}

// proxyVerdict is that refusal for a proxy checked against the CA in ca-file, or
// against this machine's own trust store when byCA is false.
func (s Service) proxyVerdict(req Request, err error, proxy, target *url.URL, byCA bool) *view.Error {
	if !AtProxy(err) || !handshook(err) && !hungUp(proxy, err) {
		return nil
	}
	named, without := proxyNamed(proxy, target), s.withoutProxy(target)
	var verifyErr *tls.CertificateVerificationError
	if !errors.As(err, &verifyErr) {
		return view.Errorf(s.Namespace+".proxy.tls", "%s did not complete a TLS handshake: %v", named, proxyReason(err)).
			WithHint("an https:// proxy is spoken to over TLS itself, whatever the call it carries: one that speaks " +
				"plain HTTP is named with http://, and " + without)
	}
	if byCA {
		if verr := s.staleCA(req, s.tlsSettings(req).ca, named, verifyErr); verr != nil {
			return verr
		}
	}
	refusal := view.Errorf(s.Namespace+".proxy.tls", "%s presented a certificate that does not verify: %v", named, verifyErr.Err)
	hint := "what the proxy presents has to be renewed, or reissued for the name the environment gives it"
	if policy := CertPolicyHint(err); policy != "" {
		hint = policy
	} else if CertUntrusted(err) {
		hint = "the CA that issued it belongs in this machine's own trust store, which is what an https:// proxy is " +
			"checked against"
		if byCA {
			hint = "the CA that issued it belongs in " + req.Surface().SettingName("ca-file") + ", which is what the proxy " +
				"is checked against in place of this machine's own trust store"
			refusal = refusal.WithInput("ca-file")
		}
	}
	// Not said of a plain call: its credential crosses to an https:// proxy
	// inside the proxy's TLS, and to an http:// one with nothing around it.
	if target != nil && target.Scheme == "https" {
		hint += "; an http:// proxy carries the call with its TLS still end to end"
	}
	return refusal.WithHint(hint + "; and " + without)
}

// notTaken is the refusal of a call the proxy on its way could not be dialled for.
func (s Service) notTaken(err error, proxy, target *url.URL) *view.Error {
	code := s.Namespace + ".conn.failed"
	switch {
	case DialUnroutable(err):
		code = s.Namespace + ".conn.unreachable"
	case DialRefused(err):
		code = s.Namespace + ".conn.refused"
	}
	return view.Errorf(code, "%s did not take the call: %v", proxyNamed(proxy, target), dialReason(err)).
		WithHint("is the proxy up? " + s.withoutProxy(target))
}

// misread is the refusal of an answer from at that Go could not read, a redirect to
// an address that does not parse, a header that does not or a first line that is not
// HTTP's, or nil for any other failure. Go quotes each whole, and this none.
func (s Service) misread(at string, err error) *view.Error {
	switch {
	case redirect.Unread(err):
		return view.Errorf(s.Namespace+".redirect.refused", "%s answered with a redirect to an address that does not parse", at).
			WithHint("the service, or a proxy in front of it, sends that address, and it is theirs to fix")
	case redirect.Garbled(err):
		return view.Errorf(s.Namespace+".response.malformed", "%s answered with a header that does not parse", at).
			WithHint("the service, or a proxy in front of it, sends that header, and it is theirs to fix")
	// A TLS alert is one too, of a server that has only to be spoken to over TLS.
	case redirect.NotHTTP(err) && !TLSExpected(err):
		return view.Errorf(s.Namespace+".response.malformed", "%s answered with something that is not HTTP", at).
			WithHint("another kind of server may be listening there, or a proxy in front of it gave that answer")
	}
	return nil
}

// inspected is the clause the refusal of a certificate nothing here trusts ends
// with when the call went through a proxy, "" when it went direct.
func inspected(proxy *url.URL) string {
	if proxy == nil {
		return ""
	}
	return "; the call goes through the proxy at " + proxy.Host + ", and a proxy that inspects TLS presents a certificate " +
		"of its own"
}

// hungUp reports whether err, which AtProxy says is the proxy's, is an https://
// proxy that closed or reset the connection in the middle of the handshake. Go
// words that as the read that failed, with nothing of TLS in it. Not a dial that
// failed nor a wait that ran out, which have refusals of their own.
func hungUp(proxy *url.URL, err error) bool {
	var at, dial *net.OpError
	var netErr net.Error
	if proxy == nil || proxy.Scheme != "https" || !errors.As(err, &at) || errors.As(err, &netErr) && netErr.Timeout() {
		return false
	}
	return !errors.As(at.Err, &dial) || dial.Op != "dial"
}

// proxyNamed is the proxy a call goes through, for a sentence: by the variable
// that names it and its address, or as no more than that for a service reached
// by no URL, whose driver chose its own.
func proxyNamed(proxy, target *url.URL) string {
	if proxy == nil {
		return "the proxy the call goes through"
	}
	return "the proxy " + proxyVariable(target) + " names, " + proxy.Host + ","
}

// withoutProxy is how the operator reaches the server without the proxy.
func (s Service) withoutProxy(target *url.URL) string {
	server := "it"
	if target != nil {
		server = target.Hostname()
	}
	return "NO_PROXY naming " + server + " reaches " + s.Product + " without the proxy"
}

// proxyReason is what failed at the proxy, without the words Go's transport
// puts before it, nor the two addresses of a connection that was read from. An
// alert keeps who sent it, which Go says the same way and with no address.
func proxyReason(err error) error {
	var opErr *net.OpError
	for errors.As(err, &opErr) && opErr.Err != nil && (opErr.Op == "proxyconnect" || opErr.Addr != nil) {
		err = opErr.Err
	}
	return err
}

// presenting is verr carrying the chain the server presented (view.Error.
// Presented), for the host to remember so the operator can trust that server
// on first use. Not when a CA the operator named was the judge: that CA is the
// only issuer they vouch for on the connection, and a server it does not vouch
// for is theirs to fix rather than to trust past it.
//
// What is handed over is an offer to trust it, and so says what else has to
// change for a call that trusts it to go through (besideProxy).
func (s Service) presenting(req Request, verr *view.Error, err error) *view.Error {
	var verifyErr *tls.CertificateVerificationError
	if !errors.As(err, &verifyErr) || len(verifyErr.UnverifiedCertificates) == 0 || s.tlsSettings(req).ca != "" {
		return verr
	}
	chain := make([][]byte, 0, len(verifyErr.UnverifiedCertificates))
	for _, c := range verifyErr.UnverifiedCertificates {
		chain = append(chain, c.Raw)
	}
	return verr.WithHint(verr.Hint + besideProxy(s.proxied(req, err))).WithPresented(chain)
}

// unvouched is the refusal of a server the CA the operator named does not
// vouch for. It said "a certificate nothing here trusts" and told them to
// name the CA in ca-file, which they had: what the server presents was issued
// by another CA, or by the same one renewed with a key of its own. (A copy
// that expired is said as that before this is asked, by expiredSigner, and
// CAPool refuses a bundle whose every certificate has expired before anything
// is dialled.) Never with the server's chain to trust on first use: the named
// CA is the only issuer the operator vouches for on the connection
// (presenting).
func (s Service) unvouched(req Request, endpoint string) *view.Error {
	setting := req.Surface().SettingName("ca-file")
	hint := "another CA issued it, or the one named renewed with a key of its own and left this copy behind: " +
		"export the CA the server's certificate is issued by now"
	if req.Temporary("ca-file") {
		hint = "another CA issued it: " + setting + readPerCall + ", and the CA kept there is not the one the server's " +
			"certificate is issued by now"
	}
	return view.Errorf(s.Namespace+".tls.untrusted", "%s presented a certificate the CA in %s does not vouch for",
		req.Reached(endpoint), setting).WithHint(hint).WithInput("ca-file")
}

// noClientCert is the alert TLS 1.3 has for a caller that sent no certificate.
const noClientCert = "certificate required"

// clientAlerts are the alerts a server has for what is wrong with a caller's
// certificate, as Go spells them. A client that is sent one of them is always the one
// it is about: the server's own certificate is for the client to judge.
var clientAlerts = []string{noClientCert, "bad certificate", "unsupported certificate", "revoked certificate",
	"expired certificate", "unknown certificate", "unknown certificate authority"}

// clientAlert is what a server that ended the call said of the client's certificate, or
// "" when err is of anything else. Over TLS 1.3 the server says it once the client's
// side of the handshake is over, so Go reports it from the first read, and a call with a
// body to send may fail on the write instead, with nothing of it.
//
// By how the error ends, which is how Go spells an alert that was received and how a
// driver that flattened one keeps it: a server's own words are quoted, or have words
// after them. TLS 1.2 has no alert for a certificate that never came. Some servers call
// that a bad one, and the others say the one they have for any handshake they did not
// like, which is not read as this.
func clientAlert(err error) string {
	said := err.Error()
	for _, alert := range clientAlerts {
		if strings.HasSuffix(said, "remote error: tls: "+alert) {
			return alert
		}
	}
	return ""
}

// wantsClient is the refusal of a call that a server wanting a client certificate, or
// another one than it was sent, ended with alert, or the https:// proxy on the way to
// it: Go says the same of both, and with nothing of whose it is (AtProxy), since the
// proxy too says it after the handshake.
//
// **Beside such a proxy the server's client certificate is never the cure.** The
// proxy would be presented it (sharedWithProxy), and may be what asked.
//
// One that was sent and not accepted ends .auth.failed, as any credential does, so that
// a tile stops asking with it.
func (s Service) wantsClient(req Request, endpoint, alert string, proxy, target *url.URL) *view.Error {
	at := req.Reached(endpoint)
	if verr := s.proxyWants(at, proxy, target); verr != nil {
		return verr
	}
	sf := req.Surface()
	switch {
	case !s.ClientCert:
		return view.Errorf(s.Namespace+".tls.client.required", "%s %s", at, wants+none).
			WithHint("no setting here names one: what is to be reached is an address of " + s.Product + "'s that asks for none")
	case s.tlsSettings(req).cert == "":
		return view.Errorf(s.Namespace+".tls.client.required", "%s %s", at, wants+none).
			WithHint(sf.SettingName("cert-file", "key-file") + " name one and its key, issued by a CA that " + s.Product +
				" takes client certificates from").WithInput("cert-file")
	}
	if alert != noClientCert {
		return view.Errorf(s.Namespace+".tls.client.auth.failed", "%s refused the client certificate in %s: %s", at,
			sf.SettingName("cert-file"), alert).
			WithHint("name one that is still valid, meant for a client, and issued by a CA that " + s.Product +
				" takes client certificates from").WithInput("cert-file")
	}
	// Sent nothing, and not refused what it was sent: that is another alert.
	return view.Errorf(s.Namespace+".tls.client.required", "%s %sthe one in %s is not of a kind it asked for", at, wants,
		sf.SettingName("cert-file")).
		WithHint("the server says which CAs it takes one from, and a certificate none of them issued is not sent: name one " +
			"that " + s.Product + "'s own CA issued").WithInput("cert-file")
}

const (
	wants = "wants a client certificate, and "
	none  = "was given none"
)

// proxyWants is the refusal of a call an https:// proxy may be what ended, wanting a
// client certificate, on its way to the host at says; nil with no such proxy.
func (s Service) proxyWants(at string, proxy, target *url.URL) *view.Error {
	const noSetting = "no setting gives a proxy one"
	if proxy == nil || proxy.Scheme != "https" {
		return nil
	}
	named, without := proxyNamed(proxy, target), s.withoutProxy(target)
	if target.Scheme == "http" {
		return view.Errorf(s.Namespace+".proxy.tls", "%s %s", named, wants+none).WithHint(noSetting + ": " + without)
	}
	return view.Errorf(s.Namespace+".tls.client.required", "%s, or %s on the way to it, %s", at, named, wants+none).
		WithHint(without + ", and says which of the two it is; " + noSetting)
}

// nameChecked is the setting a certificate was checked for, for the list of what a
// refused one is checked for, or "" where that is no setting of the reader's: under
// verify-ca, which checks no name, and at the end of a forward with none given,
// which is the host's.
func (s Service) nameChecked(req Request) string {
	set, sf := s.tlsSettings(req), req.Surface()
	mode, _ := s.mode(req, set)
	switch {
	case mode == TLSVerifyCA:
		return ""
	case set.name != "":
		return "the name in " + sf.SettingName("tls-server-name") + ", "
	case req.Tunnel() != TunnelNone:
		return ""
	}
	return "the host in " + sf.SettingName(s.setting()) + ", "
}

// namesNoHost reports whether cert carries no subject alternative name, DNS or
// address, which are all that a check for a host reads: never the subject's common
// name.
func namesNoHost(cert *x509.Certificate) bool {
	return cert != nil && len(cert.DNSNames)+len(cert.IPAddresses) == 0
}

// nameless is the refusal of a certificate that names no host, as the one a
// database generates for itself.
//
// **No name to check it for is a way on**: tls-server-name, which the refusal of a
// certificate for another name offers, takes one of the names it carries, and it has
// none. It is reissued, or, for a service that has the mode, checked for its issuer
// alone, against a CA the operator names. The host says beside this how to trust it
// as it is (presenting).
func (s Service) nameless(req Request, endpoint string) *view.Error {
	sf := req.Surface()
	named := strings.TrimSpace(req.String("tls-server-name"))
	wanted := named
	if named == "" {
		wanted = HostOf(endpoint)
	}
	hint := "a certificate with no subject alternative names verifies as no host at all: it is to be reissued with "
	switch {
	case req.Tunnel() != TunnelNone && named == "":
		hint += "the server's name among them, which " + sf.SettingName("tls-server-name") + " then gives, since the " +
			"forward ends at " + wanted
	case req.Tunnel() == TunnelNone && s.Switch == TLSModes:
		hint += wanted + " among them, or " + sf.SettingTo("tls", TLSVerifyCA) + " checks it against the CA in " +
			sf.SettingName("ca-file") + " and for no name"
	default:
		hint += wanted + " among them"
	}
	return view.Errorf(s.Namespace+".tls.name", "%s presented a certificate that names no host",
		req.Reached(endpoint)).WithHint(hint)
}

// staleCA is the refusal of the certificate behind at when the CA that signed it is
// in ca, the bundle the operator named, as a copy that has expired. Nil for any other
// certificate, and where no bundle is named.
func (s Service) staleCA(req Request, ca, at string, verifyErr *tls.CertificateVerificationError) *view.Error {
	if ca == "" {
		return nil
	}
	expired, ok := expiredSigner(ca, verifyErr)
	if !ok {
		return nil
	}
	return view.Errorf(s.Namespace+".tls.ca.expired", "the CA in %s that signed the certificate behind %s expired on %s",
		req.Surface().SettingName("ca-file"), at, expired.UTC().Format(time.DateOnly)).
		WithHint(staleCopy(req, "ca-file")).WithInput("ca-file")
}

// expiredSigner is the end date of an expired certificate in the bundle at
// path that signed the certificate the server presented first, when there is
// one.
func expiredSigner(path string, verifyErr *tls.CertificateVerificationError) (time.Time, bool) {
	if verifyErr == nil || len(verifyErr.UnverifiedCertificates) == 0 {
		return time.Time{}, false
	}
	bundle, err := readTLSFile(path)
	if err != nil {
		return time.Time{}, false
	}
	leaf := verifyErr.UnverifiedCertificates[0]
	for _, c := range certificatesIn(bundle) {
		if time.Now().After(c.NotAfter) && leaf.CheckSignatureFrom(c) == nil {
			return c.NotAfter, true
		}
	}
	return time.Time{}, false
}

// changed is the refusal of a server that presented a certificate other than
// the ones trusted for it on first use, with what it presented: a renewal by
// another CA, a new self-signed certificate and another server answering at
// that address are one answer from here, and only somebody who knows the
// server tells them apart. The host says when what it replaces was trusted,
// and how the operator looks at both.
func (s Service) changed(req Request, endpoint string, err error) *view.Error {
	return s.presenting(req, view.Errorf(s.Namespace+".tls.changed",
		"%s presented a certificate other than the one trusted for it", req.Reached(endpoint)).
		WithHint("a renewal by another CA, a new self-signed certificate and another server answering there all look "+
			"like this, and only somebody who knows the server can tell them apart"), err)
}

func (s Service) timedOut(endpoint string, proxy, target *url.URL) *view.Error {
	return view.Errorf(s.Namespace+".timeout", "%s did not answer in time", endpoint).
		WithHint("a firewall that drops rather than refuses looks exactly like this, and so does a server that took " +
			"the request and never answered" + through(proxy, target))
}

// plain reports whether the call went out in the clear.
func (s Service) plain(req Request) bool {
	mode, verr := s.mode(req, s.tlsSettings(req))
	return verr == nil && mode == TLSDisable
}

// toTLS is where a call that went out in the clear to a server that speaks
// only TLS is changed: through a forward the profile's connection, which the
// host fills, and otherwise the setting that switches TLS.
func (s Service) toTLS(req Request) string {
	sf := req.Surface()
	forward := req.Tunnel() != TunnelNone
	switch {
	case s.Switch == TLSByScheme && forward:
		return "a forward carries plain http:// unless the profile's connection says its far end speaks TLS: " +
			"`tunnel-tls: true` on that connection"
	case s.Switch == TLSByScheme:
		return "an https:// URL is what makes the call TLS: " + sf.SettingName("url") + " names the scheme"
	case forward:
		return "a forward turns TLS off, and either of " + sf.SettingName("ca-file", "tls-server-name") +
			" on that connection turns it back on, the server's certificate checked"
	case s.Switch == TLSOnOff:
		return sf.SettingTo("tls", true) + " connects over TLS"
	}
	return sf.SettingTo("tls", TLSVerifyFull) + " connects over TLS and checks the server's certificate"
}

// toPlain is what to change for a call that went out over TLS to a server that
// answers in the clear. The port first, since a server that has TLS often serves
// it on a port of its own, and the way without TLS with what it costs: a server
// that answers in the clear where TLS was asked of it is also what somebody
// between the two looks like.
func (s Service) toPlain(req Request) string {
	const none, cost = ", or, where it serves none, ", ", which sends the credential in the clear"
	sf := req.Surface()
	forward := req.Tunnel() != TunnelNone
	switch {
	case s.Switch == TLSByScheme && forward:
		return "the profile's connection says that its far end speaks TLS: forward the port " + s.Product +
			" serves HTTPS on" + none + "take `tunnel-tls: true` off that connection" + cost
	case s.Switch == TLSByScheme:
		return sf.SettingName("url") + " names the port: the one " + s.Product + " serves HTTPS on" + none +
			"an http:// URL" + cost
	case forward:
		return "forward the port " + s.Product + " serves TLS on" + none + "take " + sf.SettingName(s.turnedOn(req)...) +
			" off that connection" + cost
	}
	names := sf.SettingName("address") + " names"
	if s.Reach == EndpointHost {
		names = sf.SettingName("host", "port") + " name"
	}
	off := "a call without " + sf.SettingName(s.turnedOn(req)...)
	if s.Switch == TLSModes {
		off = sf.SettingTo("tls", TLSDisable)
	}
	return names + " the port: the one " + s.Product + " serves TLS on" + none + off + cost
}

// turnedOn is the settings that made a call TLS, for a service whose scheme does
// not: the switch, and each setting that means something only over TLS, any one of
// which turns it on.
func (s Service) turnedOn(req Request) []string {
	var on []string
	if s.Switch == TLSOnOff && req.Bool("tls") {
		on = append(on, "tls")
	}
	for _, name := range s.tlsInputs() {
		if strings.TrimSpace(req.String(name)) != "" {
			on = append(on, name)
		}
	}
	return on
}

// dialReason is what the operating system said of a failed dial, without the
// addresses net.OpError puts around it.
func dialReason(err error) error {
	var opErr *net.OpError
	for errors.As(err, &opErr) && opErr.Err != nil {
		err = opErr.Err
	}
	return err
}

// besideProxy is the clause a refusal that offers a certificate to trust ends
// with when an https:// proxy carries the call, "" when none does: that
// certificate, and a CA or a name the hint offers beside it, is refused beside
// that proxy (sharedWithProxy), and offered alone it led to the next refusal.
func besideProxy(proxy, target *url.URL) string {
	if proxy == nil || proxy.Scheme != "https" {
		return ""
	}
	return "; the https:// proxy at " + proxy.Host + " is refused beside a CA, a name or a trusted certificate of the " +
		"server's own: the call then goes through an http:// one, or NO_PROXY naming " + target.Hostname() +
		" reaches it directly"
}

// through is the clause a refusal ends with when the call went through a
// proxy, which may be what answered: NO_PROXY is how the operator reaches the
// server without it.
func through(proxy, target *url.URL) string {
	if proxy == nil {
		return ""
	}
	return "; the call goes through the proxy at " + proxy.Host + " that " + proxyVariable(target) +
		" names, and NO_PROXY naming " + target.Hostname() + " reaches it directly"
}
