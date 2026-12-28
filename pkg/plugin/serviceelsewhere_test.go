package plugin

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// archived is weatherService for a product whose archive is on a host of its own,
// which the service names and no setting does.
func archived(use CAUse) Service {
	svc := weatherService
	svc.CA, svc.ClientCert = use, true
	return svc
}

// fromTheIndex is where such an address came from, as a plugin says it.
const fromTheIndex = "Weather's index names that host, and no setting does"

// secured is an https:// server on this machine that presents a certificate ca
// signed for valid, asks for a client's, and answers with handler.
func secured(t *testing.T, cert tls.Certificate, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(handler)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, ClientAuth: tls.RequestClientCert}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// elsewhere asks target with the token a plugin sends its server, through the
// client for a host no setting names, and answers the refusal, nil for a call that
// was answered.
func elsewhere(t *testing.T, svc Service, req Request, target, token string) *view.Error {
	t.Helper()
	client, verr := svc.ElsewhereClient(req)
	if verr != nil {
		t.Fatalf("%+v, want a client", verr)
	}
	at, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	get, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	get.Header.Set("X-Token", token)
	resp, err := client.Do(get)
	if err == nil {
		_ = resp.Body.Close()
	}
	return svc.ElsewhereRefusal(req, at, fromTheIndex, err)
}

// The settings of a connection are for the server its url names. Another host is
// checked as the host it is, never for the name in tls-server-name nor against a
// certificate trusted for that server, either of which would let whoever holds it
// answer for the other; and it is shown no client certificate, which says who the
// operator is to the server. The CA in ca-file is asked about it only where the
// Service says so, and the machine's own trust store everywhere else.
func TestAnotherHostIsAskedWithNoneOfTheServersSettings(t *testing.T) {
	useProxy(t, "")
	ca, caKey := issue(t, nil, nil, time.Hour, true)
	cert, key := issue(t, ca, caKey, time.Hour, false)
	served := tls.Certificate{Certificate: [][]byte{cert.Raw}, PrivateKey: key}
	var answered int
	archive := secured(t, served, func(_ http.ResponseWriter, r *http.Request) {
		answered++
		if n := len(r.TLS.PeerCertificates); n != 0 || r.TLS.ServerName != "" {
			t.Errorf("the other host was presented %d client certificates and asked for the name %q", n, r.TLS.ServerName)
		}
	})
	settings := map[string]any{"url": "https://weather.internal", "ca-file": writePEM(t, "CERTIFICATE", ca.Raw),
		"tls-server-name": "weather.internal", "cert-file": writePEM(t, "CERTIFICATE", cert.Raw), "key-file": keyPEM(t, key)}
	if verr := elsewhere(t, archived(CAForEveryHost), asked(settings), archive.URL, ""); verr != nil || answered != 1 {
		t.Errorf("the CA read for every host: %+v after %d answers", verr, answered)
	}
	for _, use := range []CAUse{CAForServer, CAForProxy} {
		verr := elsewhere(t, archived(use), asked(settings), archive.URL, "")
		if codeOf(verr) != "weather.tls.untrusted" || strings.Contains(verr.Hint, "--ca-file") || verr.Input != "" ||
			!strings.Contains(verr.Hint, "belongs in this machine's own trust store, which is what a host other than Weather is checked against") {
			t.Errorf("CA %d: %+v, want a refusal that names this machine's own trust store", use, verr)
		}
	}
	trusted := asked(map[string]any{"url": "https://weather.internal"}).WithTrusted(raw(cert))
	verr := elsewhere(t, archived(CAForEveryHost), trusted, archive.URL, "")
	if codeOf(verr) != "weather.tls.untrusted" || len(verr.Presented) != 0 || !strings.Contains(verr.Hint, "--ca-file") {
		t.Errorf("a certificate trusted for the server: %+v, want it refused, with nothing for the host to keep", verr)
	}
	if answered != 1 {
		t.Errorf("the other host answered %d calls, want the one its CA vouched for", answered)
	}
}

// Beside an http:// url the CA is read for the other hosts the plugin's calls go
// to, which answer over https all the same, so it is no setting that nothing
// reads: with a proxy on the way or without. A name and a client certificate are
// the server's alone, and are refused there as ever.
func TestACAForEveryHostIsReadBesideAPlainServer(t *testing.T) {
	useProxy(t, "")
	ca, _ := issue(t, nil, nil, time.Hour, true)
	file := writePEM(t, "CERTIFICATE", ca.Raw)
	svc := archived(CAForEveryHost)
	values := func(name, value string) map[string]any {
		return map[string]any{"url": "http://weather.internal", "ca-file": file, name: value}
	}
	for _, req := range []Request{asked(values("", "")), forwarded(values("", ""))} {
		client, verr := svc.HTTPClient(req)
		if verr != nil {
			t.Fatalf("%+v, want the CA taken", verr)
		}
		if cfg := client.Transport.(*http.Transport).TLSClientConfig; cfg == nil || cfg.RootCAs == nil || cfg.MinVersion != tls.VersionTLS12 {
			t.Errorf("an https:// proxy on the way is checked with %+v, want that CA alone", cfg)
		}
	}
	for name, code := range map[string]string{"tls-server-name": "weather.tls.name.unused", "cert-file": "weather.tls.cert.unused"} {
		if _, verr := svc.HTTPClient(asked(values(name, "x"))); codeOf(verr) != code {
			t.Errorf("%s: %+v, want %s", name, verr, code)
		}
	}
	for name, call := range map[string]func(Request) (*http.Client, *view.Error){"the server's": svc.HTTPClient, "the others'": svc.ElsewhereClient} {
		if _, verr := call(asked(values("ca-file", file+".gone"))); codeOf(verr) != "weather.tls.ca.unreadable" {
			t.Errorf("%s client: %+v, want weather.tls.ca.unreadable before anything is sent", name, verr)
		}
	}
	fields := svc.Fields()
	if want := "PEM bundle of the CA that the certificates of Weather, and of every other host its calls go to, are checked against, " +
		"in place of this machine's own trust store — read for whichever of them answer over https"; fields[1].Help != want {
		t.Errorf("ca-file's help is %q, want %q", fields[1].Help, want)
	}
	if help := fields[2].Help; !strings.HasSuffix(help, " — an https:// URL only; Weather's alone, each other host being checked for its own") {
		t.Errorf("tls-server-name's help is %q", help)
	}
}

// What a plugin sends another host goes to that one and no further: a redirect is
// held to the policy the Service's own calls are, and what is refused is said by
// where it pointed, with the path and query of neither.
func TestARedirectOfAnotherHostsIsHeldToThePolicy(t *testing.T) {
	useProxy(t, "")
	var reached []string
	far := serving(t, func(_ http.ResponseWriter, r *http.Request) { reached = append(reached, r.Header.Get("X-Token")) })
	for _, tc := range []struct{ path, to, message, hint string }{
		{"/far", far.URL + "/signed?sig=hunter2", " answered with a redirect to " + far.URL + ", another address, which rta does not follow",
			"rta follows a redirect only within the address it was given, since a credential goes with every request; "},
		{"/loop", "/loop?sig=hunter2", " redirected this call more than five times", "the service, or a proxy in front of it, redirects in a loop; "},
		{"/unread", "http://ann:hunter2@far.internal:9x/", " answered with a redirect to an address that does not parse", "theirs to fix; "},
	} {
		archive := serving(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", tc.to)
			w.WriteHeader(http.StatusTemporaryRedirect)
		})
		verr := elsewhere(t, archived(CAForServer), asked(map[string]any{"url": "https://weather.internal"}), archive.URL+tc.path, "s3cret")
		host, _ := strings.CutPrefix(archive.URL, "http://")
		if codeOf(verr) != "weather.redirect.refused" || !strings.HasSuffix(verr.Message, host+tc.message) || !strings.HasSuffix(verr.Hint, tc.hint+fromTheIndex) {
			t.Errorf("%s: %+v, want weather.redirect.refused saying %q and %q", tc.path, verr, tc.message, tc.hint)
			continue
		}
		if text := verr.Message + verr.Hint; strings.Contains(text, "hunter2") || strings.Contains(text, "s3cret") || strings.Contains(text, "--url") {
			t.Errorf("%s: %q repeats a secret or names url", tc.path, text)
		}
	}
	if len(reached) != 0 {
		t.Errorf("the host redirected to was sent %q", reached)
	}
}

// Every failure of another host's is said of that host and in the codes a failure of the
// service's has, without the address that was asked, which is a signed one as
// often as not, nor url, which is right. None hands the host a certificate, which it would
// keep as the server's. Each ends with where the address came from.
func TestAFailureOfAnotherHostsIsSaidOfThatHost(t *testing.T) {
	useProxy(t, "")
	t.Cleanup(UseVerifierSystem("linux"))
	const signed = "https://ann:hunter2@archive.internal:9000/day?sig=hunter2"
	at, err := url.Parse(signed)
	if err != nil {
		t.Fatal(err)
	}
	ca, caKey := issue(t, nil, nil, time.Hour, true)
	expiredCA, expiredKey := issue(t, nil, nil, -time.Minute, true)
	leaf, _ := issue(t, ca, caKey, time.Hour, false)
	byExpired, _ := issue(t, expiredCA, expiredKey, time.Hour, false)
	file := writePEM(t, "CERTIFICATE", ca.Raw)
	both := bundle(t, ca, expiredCA)
	refusing := func(cert *x509.Certificate, err error) error {
		return &tls.CertificateVerificationError{UnverifiedCertificates: []*x509.Certificate{cert}, Err: err}
	}
	nameless := &x509.Certificate{Raw: []byte("x")}
	for _, tc := range []struct {
		name  string
		ca    string
		err   error
		code  string
		says  string
		hint  string
		input string
	}{
		{"no answer in time", "", context.DeadlineExceeded, ".timeout", "archive.internal:9000 did not answer in time", "a firewall", ""},
		{"a read that timed out", "", &net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded}, ".timeout", "did not answer in time", "a firewall", ""},
		{"a name that does not exist", "", &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "archive.internal", IsNotFound: true}},
			".host.unknown", `no address for "archive.internal"`, "rta net dns archive.internal", ""},
		{"no route", "", dialErr(syscall.ENETUNREACH), ".conn.unreachable", "archive.internal:9000 cannot be reached from this machine: ", "VPN", ""},
		{"nothing listening", "", dialErr(syscall.ECONNREFUSED), ".conn.refused", "nothing is listening on archive.internal:9000", "", ""},
		{"an issuer nothing knows", "", refusing(leaf, x509.UnknownAuthorityError{}), ".tls.untrusted", "archive.internal:9000 presented a certificate nothing here trusts", "--ca-file", ""},
		{"an issuer the CA named is not", file, refusing(byExpired, x509.UnknownAuthorityError{}), ".tls.untrusted",
			"archive.internal:9000 presented a certificate the CA in --ca-file does not vouch for", "checked against, Weather among them: if this is a host you know, export the CA", "ca-file"},
		{"a CA whose copy expired", both, refusing(byExpired, x509.CertificateInvalidError{Reason: x509.Expired}), ".tls.ca.expired",
			"the CA in --ca-file that signed the certificate behind archive.internal:9000 expired on ", "export the one in use again", "ca-file"},
		{"another name", "", refusing(leaf, x509.HostnameError{Certificate: leaf, Host: "archive.internal"}), ".tls.name",
			"the certificate behind archive.internal:9000 is for db.internal, 127.0.0.1, not for archive.internal", "--tls-server-name is the name of Weather's certificate alone", ""},
		{"no name at all", "", refusing(nameless, x509.HostnameError{Certificate: nameless, Host: "archive.internal"}), ".tls.name",
			"archive.internal:9000 presented a certificate that names no host", "archive.internal among them", ""},
		{"any other verdict", "", refusing(leaf, x509.CertificateInvalidError{Reason: x509.Expired}), ".tls.rejected",
			"archive.internal:9000 presented a certificate that does not verify: ", "its dates and the use", ""},
		{"a client certificate that is wanted", "", errors.New("remote error: tls: certificate required"), ".tls.client.required",
			"archive.internal:9000 wants a client certificate, and was given none", "says who you are to Weather, and is given to no other host", ""},
		{"one that an older server wants", "", errors.New("remote error: tls: bad certificate"), ".tls.client.required",
			"archive.internal:9000 wants a client certificate, and was given none", "says who you are to Weather, and is given to no other host", ""},
		{"anything else", "", io.ErrUnexpectedEOF, ".conn.failed", "the call to archive.internal:9000 failed: unexpected EOF", "", ""},
		{"a header that does not parse", "", textproto.ProtocolError("malformed MIME header line: Location: https://far.internal/?sig=hunter2"), ".response.malformed",
			"archive.internal:9000 answered with a header that does not parse", "theirs to fix", ""},
	} {
		for how, err := range map[string]error{"as net/http wraps it": &url.Error{Op: "Get", URL: signed, Err: tc.err}, "from the body": tc.err} {
			req := asked(map[string]any{"url": "https://weather.internal", "ca-file": tc.ca})
			verr := archived(CAForEveryHost).ElsewhereRefusal(req, at, fromTheIndex, err)
			if codeOf(verr) != "weather"+tc.code || !strings.Contains(verr.Message, tc.says) || !strings.Contains(verr.Hint, tc.hint) || verr.Input != tc.input {
				t.Errorf("%s, %s: %+v, want weather%s on %q saying %q and %q", tc.name, how, verr, tc.code, tc.input, tc.says, tc.hint)
				continue
			}
			text := verr.Message + " " + verr.Hint
			if len(verr.Presented) != 0 || !strings.HasSuffix(verr.Hint, fromTheIndex) || strings.HasPrefix(verr.Hint, ";") ||
				strings.Contains(text, "hunter2") || strings.Contains(text, "--url") {
				t.Errorf("%s, %s: %+v, want where the address came from last, and no secret, url or certificate", tc.name, how, verr)
			}
		}
	}
	through := archived(CAForEveryHost).ElsewhereRefusal(forwarded(map[string]any{"url": "https://127.0.0.1:4000"}), at, fromTheIndex, dialErr(syscall.ECONNREFUSED))
	if want := fromTheIndex + "; the profile's forward leads to Weather alone"; through.Hint != want {
		t.Errorf("through a forward the hint is %q, want %q", through.Hint, want)
	}
}

// A server names such a host, so its certificate is no reason to trust who issued it:
// the reader is told to when they know the host, and that what is added to the CA named
// for the server vouches for the server too.
func TestTheIssuerOfAnotherHostsCertificateIsTrustedOnlyWhenTheHostIsKnown(t *testing.T) {
	useProxy(t, "")
	t.Cleanup(UseVerifierSystem("linux"))
	at := &url.URL{Scheme: "https", Host: "archive.internal"}
	unknown := &tls.CertificateVerificationError{UnverifiedCertificates: []*x509.Certificate{{Raw: []byte("x"), DNSNames: []string{"archive.internal"}}}, Err: x509.UnknownAuthorityError{}}
	req := asked(map[string]any{"url": "https://weather.internal"})
	ca, _ := issue(t, nil, nil, time.Hour, true)
	perCall := asked(map[string]any{"url": "https://weather.internal", "ca-file": writePEM(t, "CERTIFICATE", ca.Raw)}).WithTemporary("ca-file")
	for name, tc := range map[string]struct {
		use  CAUse
		req  Request
		says string
	}{
		"this machine's own store": {CAForServer, req, "if this is a host you know, the CA that issued its certificate belongs in this machine's own trust store"},
		"for the proxy alone":      {CAForProxy, req, "if this is a host you know, the CA that issued its certificate belongs in this machine's own trust store"},
		"read for each call":       {CAForEveryHost, perCall, "Weather among them, and --ca-file"},
	} {
		if verr := archived(tc.use).ElsewhereRefusal(tc.req, at, fromTheIndex, unknown); codeOf(verr) != "weather.tls.untrusted" ||
			!strings.Contains(verr.Hint, tc.says) || !strings.Contains(verr.Hint, "if this is a host you know") {
			t.Errorf("%s: %+v, want weather.tls.untrusted saying %q", name, verr, tc.says)
		}
	}
}

// An answer already worded is left as it is, a call that failed for nothing is no
// failure, and a host that sent the call on within itself is named by where it
// failed.
func TestWhatIsLeftAsItIsOfAnotherHosts(t *testing.T) {
	useProxy(t, "")
	req, at := asked(map[string]any{"url": "https://weather.internal"}), &url.URL{Scheme: "https", Host: "archive.internal"}
	svc := archived(CAForServer)
	worded := view.Errorf("weather.archive.gone", "gone")
	if verr := svc.ElsewhereRefusal(req, at, fromTheIndex, &url.Error{Op: "Get", URL: "https://archive.internal", Err: worded}); verr != worded {
		t.Errorf("%+v, want the plugin's own words", verr)
	}
	if verr := svc.ElsewhereRefusal(req, at, fromTheIndex, nil); verr != nil {
		t.Errorf("%+v for no failure", verr)
	}
	verr := svc.ElsewhereRefusal(req, at, fromTheIndex, &url.Error{Op: "Get", URL: "https://far.internal/day?sig=hunter2", Err: io.ErrUnexpectedEOF})
	if verr.Message != "the call to far.internal failed: unexpected EOF" {
		t.Errorf("message %q, want the host that failed", verr.Message)
	}
	if verr := svc.ElsewhereRefusal(req, nil, "", errors.New("odd")); codeOf(verr) != "weather.conn.failed" || verr.Hint != "" {
		t.Errorf("%+v, want what is known of it", verr)
	}
	if _, verr := redisService.ElsewhereClient(asked(nil)); codeOf(verr) != "redis.conn.invalid" {
		t.Errorf("a Service reached by no URL: %+v, want redis.conn.invalid", verr)
	}
}

// A proxy between here and another host is said to be the proxy, and what reaches
// that host without it is NO_PROXY naming that host: not the product, which is
// somewhere else and was reached.
func TestAProxyOnTheWayToAnotherHostIsNamed(t *testing.T) {
	ca, caKey := issue(t, nil, nil, time.Hour, true)
	cert, key := issue(t, ca, caKey, time.Hour, false)
	stranger, strangerKey := issue(t, nil, nil, time.Hour, false)
	svc := archived(CAForEveryHost)
	req := asked(map[string]any{"url": "https://weather.internal", "ca-file": writePEM(t, "CERTIFICATE", ca.Raw)})
	named := func(name, proxy, code, says string) {
		t.Helper()
		verr := elsewhere(t, svc, req, "https://archive.internal/day?sig=hunter2", "s3cret")
		if codeOf(verr) != "weather."+code || !strings.HasPrefix(verr.Message, "the proxy HTTPS_PROXY names, "+proxy+",") ||
			!strings.Contains(verr.Message+verr.Hint, says) || !strings.Contains(verr.Hint, "NO_PROXY naming archive.internal reaches it without the proxy") ||
			strings.Contains(verr.Hint, "Weather without") || strings.Contains(verr.Message+verr.Hint, "hunter2") || len(verr.Presented) != 0 {
			t.Errorf("%s: %+v, want weather.%s saying %q of the proxy", name, verr, code, says)
		}
	}
	for status, code := range map[int]string{http.StatusProxyAuthRequired: "proxy.auth.missing", http.StatusForbidden: "proxy.refused"} {
		refusing := serving(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		useProxy(t, refusing.URL)
		named(http.StatusText(status), strings.TrimPrefix(refusing.URL, "http://"), code, "")
	}
	useProxy(t, "http://127.0.0.1:1")
	named("a proxy that is down", "127.0.0.1:1", "conn.refused", "is the proxy up?")
	slow := &url.Error{Op: "Get", URL: "https://archive.internal/day", Err: &net.OpError{Op: "proxyconnect", Net: "tcp", Err: stalled{}}}
	if verr := svc.ElsewhereRefusal(req, nil, "", slow); codeOf(verr) != "weather.timeout" || !strings.Contains(verr.Hint, "proxy") {
		t.Errorf("a proxy that does not answer: %+v, want weather.timeout naming it", verr)
	}
	named("another CA's", carrying(t, stranger, strangerKey, neverRead(t)), "proxy.tls", "belongs in --ca-file")

	var connects int
	useProxy(t, "https://proxy.corp:3128")
	wanted := &url.Error{Op: "Get", URL: "https://archive.internal/day", Err: errors.New("remote error: tls: certificate required")}
	if verr := svc.ElsewhereRefusal(req, nil, "", wanted); codeOf(verr) != "weather.tls.client.required" ||
		!strings.HasPrefix(verr.Message, "archive.internal, or the proxy HTTPS_PROXY names, proxy.corp:3128, on the way to it, wants a client certificate") {
		t.Errorf("a certificate the proxy may have wanted: %+v", verr)
	}
	carrying(t, cert, key, func(r *http.Request) {
		connects++
		if r.Method != http.MethodConnect || r.Header.Get("X-Token") != "" {
			t.Errorf("the proxy was sent %s with the token %q", r.Method, r.Header.Get("X-Token"))
		}
	})
	_ = elsewhere(t, svc, req, "https://archive.internal/day", "s3cret")
	if connects != 1 {
		t.Errorf("a proxy the CA vouches for was asked %d times", connects)
	}
}
