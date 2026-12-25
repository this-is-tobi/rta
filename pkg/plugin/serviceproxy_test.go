package plugin

import (
	"context"
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// listeningProxy is a proxy the environment names for every call, reached over
// TLS with cert when it is given one and in the clear when it is not, and how
// many requests got as far as being read by it.
func listeningProxy(t *testing.T, cert *x509.Certificate, key *ecdsa.PrivateKey) (host string, read *atomic.Int32) {
	t.Helper()
	read = new(atomic.Int32)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { read.Add(1) }))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	if cert == nil {
		srv.Start()
	} else {
		srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{cert.Raw}, PrivateKey: key}}}
		srv.StartTLS()
	}
	t.Cleanup(srv.Close)
	host = srv.Listener.Addr().String()
	useProxy(t, "https://"+host)
	return host, read
}

// calling is what a GET through client comes back with.
func calling(t *testing.T, client *http.Client, target string) error {
	t.Helper()
	resp, err := client.Get(target)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatalf("a call through a proxy that cannot be trusted was answered %s", resp.Status)
	}
	return err
}

// An https:// proxy presents a certificate of its own before the server's is
// seen. One that does not verify is said to be the proxy's, with the ways past
// it that work, and nothing of it is handed to the host: kept as the server's,
// it would vouch for the proxy when it answers as the server, and be sent the
// credential.
func TestAProxysCertificateIsNeverTakenForTheServers(t *testing.T) {
	cert, key := issue(t, nil, nil, time.Hour, false)
	proxy, read := listeningProxy(t, cert, key)
	for _, tc := range []struct{ url, variable, way string }{
		{"https://vault.internal:8200", "HTTPS_PROXY", "an http:// proxy carries the call with its TLS still end to end"},
		{"http://vault.internal:8200", "HTTP_PROXY", "NO_PROXY naming vault.internal"},
	} {
		req := asked(map[string]any{"url": tc.url})
		client, verr := vaultService.HTTPClient(req)
		if verr != nil {
			t.Fatal(verr)
		}
		verr = vaultService.Refusal(req, calling(t, client, tc.url+"/v1/sys/health"))
		if codeOf(verr) != "vault.proxy.tls" ||
			!strings.HasPrefix(verr.Message, "the proxy "+tc.variable+" names, "+proxy+", presented a certificate that does not verify: ") {
			t.Errorf("%s: %+v, want vault.proxy.tls naming the proxy", tc.url, verr)
			continue
		}
		if len(verr.Presented) != 0 {
			t.Errorf("%s: the proxy's certificate was handed over as the server's", tc.url)
		}
		if !strings.Contains(verr.Hint, tc.way) || !strings.Contains(verr.Hint, "NO_PROXY naming vault.internal reaches Vault without the proxy") ||
			!strings.Contains(verr.Hint, "this machine's own trust store") || strings.Contains(verr.Hint, "ca-file") {
			t.Errorf("%s: hint %q, want the ways past the proxy", tc.url, verr.Hint)
		}
		// Named in the clear, the proxy would be sent a plain call's credential
		// with nothing around it.
		if plain := strings.HasPrefix(tc.url, "http://"); plain && strings.Contains(verr.Hint, "an http:// proxy") {
			t.Errorf("%s: hint %q sends a plain call to the proxy in the clear", tc.url, verr.Hint)
		}
	}
	if n := read.Load(); n != 0 {
		t.Errorf("the proxy read %d requests", n)
	}
}

// A client certificate names the operator to whoever asks for it, and Go offers
// the one meant for the server to an https:// proxy that asks. The operator named
// it for the server alone, so the two are refused together before the proxy is
// dialled; an http:// proxy sees nothing of it, and a plain call has none.
func TestAClientCertificateIsNotForTheProxy(t *testing.T) {
	cert, key := issue(t, nil, nil, time.Hour, false)
	mutual := vaultService
	mutual.ClientCert = true
	pair := map[string]any{"url": "https://vault.internal", "cert-file": writePEM(t, "CERTIFICATE", cert.Raw), "key-file": keyPEM(t, key)}
	useProxy(t, "https://proxy.corp:3128")
	_, verr := mutual.HTTPClient(asked(pair))
	if codeOf(verr) != "vault.proxy.tls" ||
		verr.Message != "the proxy HTTPS_PROXY names, proxy.corp:3128, is reached over TLS, and --cert-file would be presented to it as well as to Vault, if it asks" ||
		!strings.Contains(verr.Hint, "an http:// proxy carries the call") || !strings.Contains(verr.Hint, "NO_PROXY naming vault.internal") {
		t.Errorf("%+v, want vault.proxy.tls naming the client certificate", verr)
	}
	if _, verr := mutual.HTTPClient(asked(map[string]any{"url": "https://vault.internal"})); verr != nil {
		t.Errorf("with no client certificate: %+v, want it carried", verr)
	}
	useProxy(t, "http://proxy.corp:3128")
	if _, verr := mutual.HTTPClient(asked(pair)); verr != nil {
		t.Errorf("an http:// proxy: %+v, want it carried", verr)
	}
}

// The client is asked for the address in url and may be used for another: a call
// to a service beside it goes through the https:// proxy that NO_PROXY keeps
// url's host from, with the same TLS settings. Whichever host is called, that
// proxy is refused before a connection to it is opened, and named with that host.
func TestAnHTTPSProxyIsRefusedForWhicheverHostIsCalled(t *testing.T) {
	ca, key := issue(t, nil, nil, time.Hour, true)
	pem := writePEM(t, "CERTIFICATE", ca.Raw)
	mutual := vaultService
	mutual.ClientCert = true
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	dialled := make(chan struct{}, 16)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			dialled <- struct{}{}
			_ = conn.Close()
		}
	}()
	proxy := ln.Addr().String()
	for _, tc := range []struct {
		name    string
		values  map[string]any
		trusted [][]byte
		says    string
	}{
		{"a CA", map[string]any{"ca-file": pem}, nil, "--ca-file would check its certificate"},
		{"a server name", map[string]any{"tls-server-name": "vault.lan"}, nil, "--tls-server-name would check its certificate"},
		{"a client certificate", map[string]any{"cert-file": pem, "key-file": keyPEM(t, key)}, nil, "--cert-file would be presented to it"},
		{"a trusted certificate", nil, raw(ca), "its certificate would be checked against the one trusted for Vault"},
		{"nothing", nil, nil, ""},
	} {
		values := map[string]any{"url": "https://vault.internal"}
		maps.Copy(values, tc.values)
		req := asked(values).WithTrusted(tc.trusted)
		for _, target := range []struct{ scheme, variable string }{{"https", "HTTPS_PROXY"}, {"http", "HTTP_PROXY"}} {
			useProxies(t, map[string]string{"https": "https://" + proxy, "http": "https://" + proxy}, "vault.internal")
			client, verr := mutual.HTTPClient(req)
			if verr != nil {
				t.Fatalf("%s: %+v, want a client for a host that needs no proxy", tc.name, verr)
			}
			verr = mutual.Refusal(req, calling(t, client, target.scheme+"://images.internal/v2"))
			if tc.says == "" {
				<-dialled
				continue
			}
			if codeOf(verr) != "vault.proxy.tls" || !strings.Contains(verr.Message, tc.says) ||
				!strings.HasPrefix(verr.Message, "the proxy "+target.variable+" names, "+proxy+", is reached over TLS") ||
				!strings.Contains(verr.Hint, "NO_PROXY naming images.internal reaches it directly") {
				t.Errorf("%s, over %s: %+v, want the proxy refused beside it", tc.name, target.scheme, verr)
			}
			if len(dialled) != 0 {
				t.Fatalf("%s, over %s: the proxy was dialled", tc.name, target.scheme)
			}
		}
	}
}

// Whatever checked the proxy, its certificate is the proxy's: a client a plugin
// built for itself from the plan checks an https:// proxy with the CA or the
// certificate trusted for the server, and the server is blamed for neither.
func TestAProxyCheckedAsTheServerIsStillTheProxy(t *testing.T) {
	cert, key := issue(t, nil, nil, time.Hour, false)
	other, _ := issue(t, nil, nil, time.Hour, true)
	_, read := listeningProxy(t, cert, key)
	for name, req := range map[string]Request{
		"a CA":                  asked(map[string]any{"url": "https://vault.internal", "ca-file": writePEM(t, "CERTIFICATE", other.Raw)}),
		"a server name":         asked(map[string]any{"url": "https://vault.internal", "tls-server-name": "vault.lan"}),
		"a trusted certificate": asked(map[string]any{"url": "https://vault.internal"}).WithTrusted(raw(other)),
	} {
		transport := vaultService.transport(planned(t, vaultService, req))
		err := calling(t, &http.Client{Transport: transport}, "https://vault.internal/v1/sys/health")
		verr := vaultService.Refusal(req, err)
		if codeOf(verr) != "vault.proxy.tls" || len(verr.Presented) != 0 || verr.Input != "" ||
			!strings.Contains(verr.Hint, "with the TLS settings meant for the server behind it") {
			t.Errorf("%s: %+v (%v), want vault.proxy.tls handing nothing over", name, verr, err)
		}
	}
	if n := read.Load(); n != 0 {
		t.Errorf("the proxy read %d requests", n)
	}
}

// A proxy that speaks no TLS named with https://, the usual slip, is said to be
// that rather than a server that could not be reached.
func TestAProxyThatSpeaksNoTLSIsNamed(t *testing.T) {
	proxy, _ := listeningProxy(t, nil, nil)
	req := asked(map[string]any{"url": "https://vault.internal"})
	client, verr := vaultService.HTTPClient(req)
	if verr != nil {
		t.Fatal(verr)
	}
	verr = vaultService.Refusal(req, calling(t, client, "https://vault.internal/v1/sys/health"))
	if codeOf(verr) != "vault.proxy.tls" ||
		verr.Message != "the proxy HTTPS_PROXY names, "+proxy+", did not complete a TLS handshake: tls: first record does not look like a TLS handshake" ||
		!strings.Contains(verr.Hint, "http://") || !strings.Contains(verr.Hint, "NO_PROXY naming vault.internal") {
		t.Errorf("%+v, want vault.proxy.tls saying the proxy speaks no TLS", verr)
	}
}

// So is one that closes or resets the connection it was greeted on, as a proxy
// that speaks no TLS does as often as it answers: Go words neither as TLS, and
// left to the plugin each was a server that could not be reached.
func TestAProxyThatHangsUpOnTheHandshakeIsNamed(t *testing.T) {
	for _, tc := range []struct {
		name, says string
		hangUp     func(*net.TCPConn)
	}{
		{"closed", "EOF", func(*net.TCPConn) {}},
		{"reset", "read: connection reset by peer", func(c *net.TCPConn) { _ = c.SetLinger(0) }},
	} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				_, _ = conn.Read(make([]byte, 4096))
				tc.hangUp(conn.(*net.TCPConn))
				_ = conn.Close()
			}
		}()
		proxy := ln.Addr().String()
		useProxy(t, "https://"+proxy)
		for _, target := range []struct{ url, variable string }{{"https://vault.internal", "HTTPS_PROXY"}, {"http://vault.internal", "HTTP_PROXY"}} {
			req := asked(map[string]any{"url": target.url})
			client, verr := vaultService.HTTPClient(req)
			if verr != nil {
				t.Fatal(verr)
			}
			verr = vaultService.Refusal(req, calling(t, client, target.url+"/v1/sys/health"))
			if codeOf(verr) != "vault.proxy.tls" ||
				verr.Message != "the proxy "+target.variable+" names, "+proxy+", did not complete a TLS handshake: "+tc.says ||
				!strings.Contains(verr.Hint, "one that speaks plain HTTP is named with http://") ||
				!strings.Contains(verr.Hint, "NO_PROXY naming vault.internal") {
				t.Errorf("%s, %s: %+v, want vault.proxy.tls saying where it ended", tc.name, target.url, verr)
			}
		}
	}
}

// An alert the proxy sent is said to be one it sent, and not one of this side's.
func TestAProxysAlertIsSaidToBeSent(t *testing.T) {
	useProxy(t, "https://proxy.corp:3128")
	verr := vaultService.Refusal(asked(map[string]any{"url": "https://vault.internal"}),
		atTheProxy(&net.OpError{Op: "remote error", Err: tls.AlertError(40)}))
	if codeOf(verr) != "vault.proxy.tls" || !strings.HasSuffix(verr.Message, "did not complete a TLS handshake: remote error: tls: handshake failure") {
		t.Errorf("%+v, want vault.proxy.tls with the alert as the proxy's", verr)
	}
}

// atTheProxy is err as Go's transport answers it when it failed on the way to
// the proxy.
func atTheProxy(err error) error {
	return &url.Error{Op: "Get", URL: "https://vault.internal/v1/sys/health",
		Err: &net.OpError{Op: "proxyconnect", Net: "tcp", Err: err}}
}

// Each verdict on the proxy's certificate is answered with what cures it, and
// none with a CA to name: an expired certificate and one for another name are
// the proxy's to have reissued, and a ten-year one macOS refuses by its own
// rule is told that rule.
func TestEachVerdictOnAProxysCertificateIsAnsweredWithItsCure(t *testing.T) {
	useProxy(t, "https://proxy.corp:3128")
	cert, _ := issue(t, nil, nil, time.Hour, false)
	decade, _ := issue(t, nil, nil, 10*365*24*time.Hour, false)
	t.Cleanup(UseVerifierSystem("darwin"))
	open, closing := string(rune(0x201c)), string(rune(0x201d))
	said := func(verdict string) error {
		return errorString("x509: " + open + "proxy.corp" + closing + " " + verdict)
	}
	req := asked(map[string]any{"url": "https://vault.internal"})
	for _, tc := range []struct {
		name    string
		verdict error
		says    string
	}{
		{"expired", x509.CertificateInvalidError{Cert: cert, Reason: x509.Expired}, "has to be renewed, or reissued for the name the environment gives it"},
		{"for another name", x509.HostnameError{Certificate: cert, Host: "proxy.corp"}, "reissued for the name the environment gives it"},
		{"revoked", said("certificate is revoked"), "has to be renewed"},
		{"past Apple's limit", said("certificate is not standards compliant"), "825 days"},
		{"untrusted", x509.UnknownAuthorityError{Cert: cert}, "the CA that issued it belongs in this machine's own trust store"},
	} {
		verr := vaultService.Refusal(req, atTheProxy(&tls.CertificateVerificationError{
			UnverifiedCertificates: []*x509.Certificate{decade}, Err: tc.verdict}))
		if codeOf(verr) != "vault.proxy.tls" || !strings.Contains(verr.Hint, tc.says) || len(verr.Presented) != 0 ||
			strings.Contains(verr.Hint, "ca-file") || !strings.Contains(verr.Hint, "NO_PROXY naming vault.internal") {
			t.Errorf("%s: %+v, want vault.proxy.tls saying %q", tc.name, verr, tc.says)
		}
	}
}

// A service whose endpoint is no URL still has an HTTP client under some
// drivers, and the proxy it went through is said to be what failed, though
// which one the driver chose is not known here.
func TestAProxyIsNamedForAServiceReachedByNoURL(t *testing.T) {
	req := asked(map[string]any{"address": "cache.internal", "tls": true})
	for name, tc := range map[string]struct {
		err        error
		code, says string
	}{
		"its certificate": {&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}, "redis.proxy.tls",
			"the proxy the call goes through presented a certificate that does not verify"},
		"nothing listening": {&net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)},
			"redis.conn.refused", "the proxy the call goes through did not take the call: connect: connection refused"},
	} {
		verr := redisService.Refusal(req, atTheProxy(tc.err))
		if codeOf(verr) != tc.code || !strings.HasPrefix(verr.Message, tc.says) ||
			!strings.Contains(verr.Hint, "NO_PROXY naming cache.internal reaches Redis without the proxy") {
			t.Errorf("%s: %+v, want %s saying %q", name, verr, tc.code, tc.says)
		}
	}
}

// useProxies stands in for an environment that names a proxy per scheme, the
// variable's own, and leaves the hosts in direct to be reached without one.
func useProxies(t *testing.T, byScheme map[string]string, direct ...string) {
	t.Helper()
	previous := proxyFromEnvironment
	proxyFromEnvironment = func(r *http.Request) (*url.URL, error) {
		raw := byScheme[r.URL.Scheme]
		if raw == "" || slices.Contains(direct, r.URL.Hostname()) {
			return nil, nil
		}
		return url.Parse(raw)
	}
	t.Cleanup(func() { proxyFromEnvironment = previous })
}

// A / in the password of a proxy ends its address there, and what is left to dial is
// who signs in and the start of the password: it was asked for, and then named in the
// refusal. Nothing is asked, and the variable alone is named.
func TestAProxyThatIsNotWrittenAsOneIsNeitherAskedNorNamed(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var asks atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			asks.Add(1)
			_ = c.Close()
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	_, start, _ := net.SplitHostPort(ln.Addr().String())
	req := asked(map[string]any{"url": "https://vault.internal"})
	for _, end := range []string{"/", "?", "#"} {
		for _, scheme := range []string{"http", "https"} {
			useProxy(t, scheme+"://127.0.0.1:"+start+end+"ter2@proxy.corp:3128")
			for name, ask := range map[string]func(Request) (*http.Client, *view.Error){"the server": vaultService.HTTPClient, "another host": vaultService.ElsewhereClient} {
				client, verr := ask(req)
				if verr != nil {
					t.Fatal(verr)
				}
				resp, err := client.Get("https://vault.internal/v1")
				if err == nil {
					_ = resp.Body.Close()
				}
				verr = vaultService.Refusal(req, err)
				if codeOf(verr) != "vault.proxy.invalid" || !strings.HasPrefix(verr.Message, "HTTPS_PROXY does not read as the address of a proxy") ||
					!strings.Contains(verr.Hint, "%2F") || !strings.Contains(verr.Hint, "NO_PROXY naming vault.internal") {
					t.Errorf("%s, a %s in the password: %+v, want vault.proxy.invalid naming the variable", name, end, verr)
				}
				for _, part := range []string{start, "ter2", "127.0.0.1", "corp"} {
					if verr != nil && strings.Contains(verr.Message+verr.Hint, part) {
						t.Errorf("a %s in the password: %+v holds %q, a part of the value", end, verr, part)
					}
				}
			}
			// A plugin with a client of its own reads the environment itself.
			for name, failed := range map[string]error{"a dial": &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, "a wait": stalled{}} {
				if verr := vaultService.Refusal(req, atTheProxy(failed)); verr == nil || strings.Contains(verr.Message+verr.Hint, start) {
					t.Errorf("%s, a %s in the password: %+v, want none of the value", name, end, verr)
				}
			}
		}
	}
	if n := asks.Load(); n != 0 {
		t.Errorf("%d connections to what the address was cut to", n)
	}
}

// Go takes a variable it cannot parse for one that is not set, and answers that there is
// no proxy: the call went to the server directly, on a machine whose owner had named one.
func TestACallWhoseProxyGoDropsIsNotMadeWithoutIt(t *testing.T) {
	useProxy(t, "")
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	t.Setenv("https_proxy", "http://user:ter2%@proxy.corp:3128")
	req := asked(map[string]any{"url": "https://192.0.2.1"})
	for name, ask := range map[string]func(Request) (*http.Client, *view.Error){"the server": vaultService.HTTPClient, "another host": vaultService.ElsewhereClient} {
		client, verr := ask(req)
		if verr != nil {
			t.Fatal(verr)
		}
		transport := client.Transport.(*http.Transport)
		dialled := false
		transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
			dialled = true
			return nil, net.ErrClosed
		}
		err := calling(t, client, "https://192.0.2.1/v1")
		if verr := vaultService.Refusal(req, err); dialled || codeOf(verr) != "vault.proxy.invalid" ||
			!strings.HasPrefix(verr.Message, "https_proxy does not read as the address of a proxy") || strings.Contains(verr.Error()+verr.Hint, "ter2") {
			t.Errorf("%s: dialled %t, %+v, want vault.proxy.invalid naming the variable", name, dialled, verr)
		}
		t.Setenv("NO_PROXY", "192.0.2.1")
		if err := calling(t, client, "https://192.0.2.1/v1"); !dialled || !errors.Is(err, net.ErrClosed) {
			t.Errorf("%s, that NO_PROXY names: dialled %t, %v, want a call that goes directly", name, dialled, err)
		}
		t.Setenv("NO_PROXY", "")
	}
}

// A plugin asks another service with the client of the one its setting names:
// the images of a cloud whose sign-in is what url holds. The proxy that failed is
// the one that request went through, which another variable may name, or the only
// one there is where NO_PROXY names the setting's host; the setting's was said to
// have failed without being asked, and NO_PROXY was to name a host it named.
func TestTheProxyNamedIsTheFailedRequests(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	untrusted := &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}
	served, _ := issue(t, nil, nil, time.Hour, false)
	proxies := map[string]string{"http": "https://plain.corp:3128", "https": "https://secure.corp:3129"}
	req := asked(map[string]any{"url": "https://vault.internal"})
	const plain, secure = "the proxy HTTP_PROXY names, plain.corp:3128, ", "the proxy HTTPS_PROXY names, secure.corp:3129, "
	for _, tc := range []struct {
		name, target string
		direct       []string
		proxied      bool
		err          error
		message      string
		hint         string
	}{
		{"another scheme, its certificate", "http://images.internal/v2", nil, true, untrusted, plain + "presented", "NO_PROXY naming images.internal reaches Vault"},
		{"another scheme, the dial", "http://images.internal/v2", nil, true, refused, plain + "did not take", "NO_PROXY naming images.internal reaches Vault"},
		{"another scheme, a wait", "http://images.internal/v2", nil, true, stalled{}, "", "the proxy at plain.corp:3128 that HTTP_PROXY names, and NO_PROXY naming images.internal reaches"},
		{"the setting's host needs no proxy", "https://images.internal/v2", []string{"vault.internal"}, true, untrusted, secure + "presented", "NO_PROXY naming images.internal reaches Vault"},
		{"what is offered for the server", "https://images.internal/v2", []string{"vault.internal"}, false,
			&tls.CertificateVerificationError{UnverifiedCertificates: []*x509.Certificate{served}, Err: x509.UnknownAuthorityError{}},
			"", "the https:// proxy at secure.corp:3129 is refused beside a CA"},
		{"the setting's own", "https://vault.internal/v1", nil, true, untrusted, secure + "presented", "NO_PROXY naming vault.internal reaches Vault"},
	} {
		useProxies(t, proxies, tc.direct...)
		failed := &url.Error{Op: "Get", URL: tc.target, Err: tc.err}
		if tc.proxied {
			failed.Err = &net.OpError{Op: "proxyconnect", Net: "tcp", Err: tc.err}
		}
		verr := vaultService.Refusal(req, failed)
		if verr == nil || !strings.HasPrefix(verr.Message, tc.message) || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%s: %+v, want %q and %q", tc.name, verr, tc.message, tc.hint)
		}
	}
	useProxies(t, proxies, "images.internal")
	verr := vaultService.Refusal(req, &url.Error{Op: "Get", URL: "https://images.internal/v2", Err: stalled{}})
	if verr == nil || strings.Contains(verr.Hint, "proxy") {
		t.Errorf("a request that went direct: %+v, want no proxy named", verr)
	}
}

// A dial to the proxy that failed for none of the reasons a dial is known by is
// still the proxy's, and not a server that could not be reached.
func TestAnyOtherDialToTheProxyIsTheProxys(t *testing.T) {
	useProxy(t, "http://proxy.corp:3128")
	req := asked(map[string]any{"url": "https://vault.internal"})
	for says, err := range map[string]error{
		"connect: permission denied": &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.EACCES)},
		"no session to the bastion":  errorString("no session to the bastion"),
	} {
		verr := vaultService.Refusal(req, atTheProxy(err))
		if codeOf(verr) != "vault.conn.failed" ||
			verr.Message != "the proxy HTTPS_PROXY names, proxy.corp:3128, did not take the call: "+says ||
			!strings.Contains(verr.Hint, "NO_PROXY naming vault.internal") {
			t.Errorf("%+v, want vault.conn.failed naming the proxy and saying %q", verr, says)
		}
	}
}

// A failure at the proxy that is no handshake keeps the words it had, and a
// failure anywhere else is never the proxy's.
func TestOnlyAHandshakeWithTheProxyIsTheProxysTLS(t *testing.T) {
	useProxy(t, "https://proxy.corp:3128")
	req := asked(map[string]any{"url": "https://vault.internal"})
	untrusted := &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}
	for _, tc := range []struct {
		name string
		err  error
		code string
	}{
		{"a dial refused", atTheProxy(&net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}), "vault.conn.refused"},
		{"a name", atTheProxy(&net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "proxy.corp"}}), "vault.host.unknown"},
		{"a timeout", atTheProxy(stalled{}), "vault.timeout"},
		{"the server's certificate", &url.Error{Op: "Get", URL: "https://vault.internal", Err: untrusted}, "vault.tls.untrusted"},
	} {
		if verr := vaultService.Refusal(req, tc.err); codeOf(verr) != tc.code {
			t.Errorf("%s: %+v, want %s", tc.name, verr, tc.code)
		}
	}
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{atTheProxy(untrusted), true}, {atTheProxy(stalled{}), true}, {untrusted, false}, {nil, false},
		{&net.OpError{Op: "dial", Net: "tcp", Err: stalled{}}, false}, {view.Errorf("vault.denied", "proxyconnect"), false},
	} {
		if got := AtProxy(tc.err); got != tc.want {
			t.Errorf("AtProxy(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

// errorString is an error that is only its words, as Go passes on the system
// verifier's.
type errorString string

func (e errorString) Error() string { return string(e) }

// A proxy that takes the call and does not carry it answers CONNECT with a
// status of its own, which Go passes on as the bare words of it: "Forbidden",
// about a server that was never asked. It is said to be the proxy's, a sign-in
// apart from the rest, and what the environment signs in with is in none of it.
func TestAProxyThatDoesNotCarryTheCallIsNamed(t *testing.T) {
	user, password := "ops-"+t.Name(), "p@ss/"+t.Name()
	for _, tc := range []struct {
		name   string
		status int
		signIn *url.Userinfo
		code   string
		says   string
		cure   string
	}{
		{"no sign-in given", http.StatusProxyAuthRequired, nil, "vault.proxy.auth.missing",
			"wants a user and a password, and was given none", "HTTPS_PROXY holds them before the proxy's host"},
		{"a sign-in it does not take", http.StatusProxyAuthRequired, url.UserPassword(user, password), "vault.proxy.auth.failed",
			"did not accept the user and the password it was given", "HTTPS_PROXY holds them before the proxy's host"},
		{"a host its rules leave out", http.StatusForbidden, url.UserPassword(user, password), "vault.proxy.refused",
			"answered 403 Forbidden and did not carry the call", "its way to vault.internal"},
		{"a server it cannot reach", http.StatusBadGateway, nil, "vault.proxy.refused",
			"answered 502 Bad Gateway and did not carry the call", "its way to vault.internal"},
		{"a status with no name", 599, nil, "vault.proxy.refused", "answered 599 and did not carry the call", "its way to vault.internal"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tc.status) }))
		t.Cleanup(srv.Close)
		host := srv.Listener.Addr().String()
		useProxy(t, (&url.URL{Scheme: "http", User: tc.signIn, Host: host}).String())
		req := asked(map[string]any{"url": "https://vault.internal:8200"})
		client, verr := vaultService.HTTPClient(req)
		if verr != nil {
			t.Fatal(verr)
		}
		err := calling(t, client, "https://vault.internal:8200/v1/sys/health")
		verr = vaultService.Refusal(req, err)
		if codeOf(verr) != tc.code || verr.Message != "the proxy HTTPS_PROXY names, "+host+", "+tc.says {
			t.Errorf("%s: %+v, want %s", tc.name, verr, tc.code)
			continue
		}
		if !strings.Contains(verr.Hint, tc.cure) || !strings.Contains(verr.Hint, "NO_PROXY naming vault.internal reaches Vault without the proxy") {
			t.Errorf("%s: hint %q, want %q and the way past the proxy", tc.name, verr.Hint, tc.cure)
		}
		for _, secret := range []string{user, password, url.QueryEscape(password)} {
			if said := err.Error() + verr.Message + verr.Hint; strings.Contains(said, secret) {
				t.Errorf("%s: what the environment signs in to the proxy with is in the refusal: %s", tc.name, said)
			}
		}
	}
}
