package http

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	stdnet "net"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A request refused for a certificate Apple's verifier holds to its
// validity period is answered with that rule and its fix, where the reader
// was told to check the URL was reachable — which it was.
func TestARequestRefusedForItsCertificatesValidityPeriodSaysTheRule(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Apple's verifier is the one that holds a certificate to its validity period")
	}
	open, closing := string(rune(0x201c)), string(rune(0x201d))
	issued := time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)
	leaf := &x509.Certificate{NotBefore: issued, NotAfter: issued.Add(3650 * 24 * time.Hour)}
	err := &url.Error{Op: "Get", URL: "https://lab.internal", Err: &tls.CertificateVerificationError{
		UnverifiedCertificates: []*x509.Certificate{leaf},
		Err:                    fmt.Errorf("x509: %s", open+"lab.internal"+closing+" certificate is not standards compliant"),
	}}
	verr := requestFailed(plugin.SurfaceCLI, "GET", "https://lab.internal", err)
	if verr.Code != "http.request.failed" || !strings.Contains(verr.Hint, "at most 825 days") {
		t.Errorf("got %s %q, want the validity rule for a hint", verr.Code, verr.Hint)
	}

	other := requestFailed(plugin.SurfaceCLI, "GET", "https://lab.internal", errors.New("connection reset"))
	if !strings.Contains(other.Hint, "reachable") {
		t.Errorf("any other failure: hint %q, want the reachability hint", other.Hint)
	}
}

// A certificate that did not verify is the server's certificate, and the host
// is reachable. `http get https://expired.badssl.com` was told to check the URL
// was reachable and that --timeout extends the deadline; the client has no way
// round a certificate, so what helps is seeing the one the server presented,
// with a tool of this binary's own.
func TestARequestRefusedForAnUntrustedCertificatePointsAtWhatTheServerPresented(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "https://self-signed.example.org:8443/x", Err: &tls.CertificateVerificationError{
		Err: x509.UnknownAuthorityError{},
	}}
	verr := requestFailed(plugin.SurfaceCLI, "GET", "https://self-signed.example.org:8443/x", err)
	if strings.Contains(verr.Hint, "reachable") || strings.Contains(verr.Hint, "timeout") ||
		!strings.Contains(verr.Hint, "`rta cert chain self-signed.example.org:8443`") {
		t.Errorf("hint %q for a certificate that did not verify", verr.Hint)
	}
	// Over MCP cert_chain reads a file and dials no host: called with this
	// one it answers cert.file.notfound for "<server cwd>/host:8443". The
	// chain is the operator's to read, and the tool an agent can call with a
	// grant is the probe, which names the certificate and its end.
	mcp := requestFailed(plugin.SurfaceMCP, "GET", "https://self-signed.example.org:8443/x", err)
	if strings.Contains(mcp.Hint, "cert_chain") ||
		!strings.Contains(mcp.Hint, plugin.AskOperator("cert chain self-signed.example.org:8443")) ||
		!strings.Contains(mcp.Hint, "`net_probe` tool") {
		t.Errorf("hint %q over MCP", mcp.Hint)
	}
}

// A request that got no further than the proxy the environment names is said to
// have stopped there, whatever stopped it. The proxy's certificate was read as
// the host's, with a command that shows the host's, and its name as the host's,
// to be looked up in the host's place.
func TestARequestThatStoppedAtTheProxyIsNotTheHostsToAnswerFor(t *testing.T) {
	at := func(target string, err error) error {
		return &url.Error{Op: "Get", URL: target, Err: &stdnet.OpError{Op: "proxyconnect", Net: "tcp", Err: err}}
	}
	for name, tc := range map[string]struct {
		err  error
		says string
	}{
		"its certificate": {&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}, "the certificate that did not pass is the proxy's"},
		"its name": {&stdnet.OpError{Op: "dial", Err: &stdnet.DNSError{Err: "no such host", Name: "proxy.corp", IsNotFound: true}},
			"HTTPS_PROXY names"},
		"nothing listening": {errors.New("dial tcp 192.0.2.1:3128: connect: connection refused"), "HTTPS_PROXY names"},
		"the deadline":      {context.DeadlineExceeded, "--timeout extends the deadline"},
	} {
		verr := requestFailed(plugin.SurfaceCLI, "GET", "https://api.example/x", at("https://api.example/x", tc.err))
		if verr.Code != "http.request.failed" || verr.Input != "" || !strings.Contains(verr.Hint, tc.says) ||
			!strings.Contains(verr.Hint, "got no further than the proxy") ||
			!strings.Contains(verr.Hint, "NO_PROXY naming api.example") {
			t.Errorf("%s: %s, hint %q, want the proxy said to be where it stopped and %q", name, verr.Code, verr.Hint, tc.says)
		}
		if strings.Contains(verr.Hint, "cert chain") || strings.Contains(verr.Hint, "net dns") || strings.Contains(verr.Hint, "reachable") {
			t.Errorf("%s: hint %q asks after the host, which was not reached", name, verr.Hint)
		}
	}
	plain := requestFailed(plugin.SurfaceCLI, "GET", "http://api.example/x", at("http://api.example/x", errors.New("EOF")))
	if !strings.Contains(plain.Hint, "HTTP_PROXY names") {
		t.Errorf("a plain request: hint %q, want the variable that names its proxy", plain.Hint)
	}
}

// An answer that cannot be read is quoted whole by Go, with what a server puts in
// it for its own use: said without it, and by the URL that was asked once.
func TestAnAnswerThatDoesNotParseIsNotRepeated(t *testing.T) {
	for answer, says := range map[string]string{
		"302 Found\r\nLocation: https://ops:SECRET@login.example:port/": "the answer is a redirect to an address that does not parse",
		"200 OK\r\nSet-Cookie: session=SECRET\x01":                      "the answer holds a header that does not parse",
	} {
		srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
			conn, _, err := stdhttp.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = io.WriteString(conn, "HTTP/1.1 "+answer+"\r\nContent-Length: 0\r\n\r\n")
			_ = conn.Close()
		}))
		_, err := doRequest(t.Context(), "GET", req(map[string]any{"url": srv.URL, "local-network": true}).WithSurface(plugin.SurfaceCLI))
		srv.Close()
		if verr := view.AsError(err, "x"); err == nil || verr.Code != "http.request.failed" || verr.Message != "GET "+srv.URL+": "+says {
			t.Errorf("%v, want http.request.failed saying %q", err, says)
		}
	}
}

// A name that did not resolve is told as that, with the tool that asks the
// resolver; a deadline is offered only to a request that ran out of time. Both
// were "check the URL is reachable; --timeout extends the deadline", and a
// longer deadline does not make a mistyped host exist or a refused port listen.
func TestARequestHintFollowsHowFarItGot(t *testing.T) {
	unresolved := &url.Error{Op: "Get", URL: "https://nope.example", Err: &stdnet.DNSError{Err: "no such host", Name: "nope.example", IsNotFound: true}}
	verr := requestFailed(plugin.SurfaceCLI, "GET", "https://nope.example:8443/x", unresolved)
	if strings.Contains(verr.Hint, "timeout") || !strings.Contains(verr.Hint, "`rta net dns nope.example`") {
		t.Errorf("hint %q for a name that did not resolve", verr.Hint)
	}

	refused := &url.Error{Op: "Get", URL: "https://x.example", Err: errors.New("dial tcp 192.0.2.1:443: connect: connection refused")}
	if h := requestFailed(plugin.SurfaceCLI, "GET", "https://x.example", refused).Hint; strings.Contains(h, "timeout") {
		t.Errorf("hint %q offers a longer deadline to a connection that was refused", h)
	}

	late := &url.Error{Op: "Get", URL: "https://x.example", Err: context.DeadlineExceeded}
	if h := requestFailed(plugin.SurfaceCLI, "GET", "https://x.example", late).Hint; !strings.Contains(h, "--timeout") {
		t.Errorf("hint %q does not offer the deadline to a request that ran out of time", h)
	}
}

// A scheme the client does not speak is the URL's fault and not the network's.
// `http get ftp://host` was told to check the URL was reachable and that
// --timeout extends the deadline, neither of which has anything to do with a
// request that was never sent. It is refused before the host is looked up.
func TestARequestForASchemeItDoesNotSpeakSaysSo(t *testing.T) {
	c := capabilityOf(t, "http.get")
	_, err := c.Run(context.Background(), plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{
		Caller: map[string]any{"url": "ftp://example.com"}}), false, false).WithSurface(plugin.SurfaceCLI))
	verr := view.AsError(err, "x")
	if verr == nil || verr.Code != "http.request.invalid" || strings.Contains(verr.Hint, "reachable") ||
		strings.Contains(verr.Hint, "timeout") || !strings.Contains(verr.Hint, "http and https") {
		t.Errorf("a scheme the client does not speak = %+v", verr)
	}
}

// The server answered, in plain http, to a request that spoke TLS: it was
// reached, and "check the URL is reachable" sent the reader looking at the
// network for what was a scheme. The URL was written without one, so https was
// assumed.
func TestARequestToAPlainHTTPServerOverTLSSaysToWriteHTTP(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "https://grafana.internal:3000", Err: errors.New("http: server gave HTTP response to HTTPS client")}
	verr := requestFailed(plugin.SurfaceCLI, "GET", "https://grafana.internal:3000", err)
	if strings.Contains(verr.Hint, "reachable") || !strings.Contains(verr.Hint, "http://grafana.internal:3000") {
		t.Errorf("hint %q", verr.Hint)
	}
}
