package http

import (
	"context"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// withProxy points the guard's proxy at a fixed URL for one test — the seam that
// lets a proxy decision be tested without relying on HTTP_PROXY/HTTPS_PROXY
// env vars, which net/http caches process-wide behind a sync.Once the
// moment any request has gone through stdhttp.ProxyFromEnvironment once.
func withProxy(t *testing.T, proxyURL *url.URL) {
	t.Helper()
	saved := guard.Proxy
	guard.Proxy = func(*stdhttp.Request) (*url.URL, error) { return proxyURL, nil }
	t.Cleanup(func() { guard.Proxy = saved })
}

// useRealBlocklist restores the real address policy for one test, undoing
// TestMain's blanket relaxation. Every test in this file needs it: it is
// the guard's own behavior under test, not the plugin's request handling.
func useRealBlocklist(t *testing.T) {
	t.Helper()
	saved := guard.Refuses
	guard.Refuses = nil
	t.Cleanup(func() { guard.Refuses = saved })
}

// A grant authorizes the URL a caller named, checked once before Run
// starts. Without the dial, that authorization silently covers whatever
// the name resolves to at connection time — loopback included, since
// nothing about the URL string "example.com" says it cannot answer
// 127.0.0.1 today. This is the direct case: asking for a loopback address
// outright.
func TestBlockedAddressesAreRefused(t *testing.T) {
	useRealBlocklist(t)

	cases := []struct {
		name string
		url  string
	}{
		{"loopback", "http://127.0.0.1:9/"},
		{"cloud metadata", "http://169.254.169.254/latest/meta-data/iam/security-credentials/role"},
		{"private RFC 1918", "http://10.1.2.3/"},
		{"Alibaba Cloud metadata", "http://100.100.100.200/latest/meta-data/ram/security-credentials/"},
		{"cloud metadata through NAT64", "http://[64:ff9b::a9fe:a9fe]/latest/meta-data/"},
		{"cloud metadata through SIIT", "http://[::ffff:0:a9fe:a9fe]/latest/meta-data/"},
		{"cloud metadata through Teredo", "http://[2001:0:4136:e378:8000:63bf:5601:5601]/latest/meta-data/"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := doRequest(context.Background(), "GET", req(map[string]any{"url": c.url}))
			if err == nil {
				t.Fatal("want an error, got nil")
			}
			ve := view.AsError(err, "x")
			if ve.Code != "http.request.blocked" {
				t.Errorf("code = %q, want http.request.blocked (message: %s)", ve.Code, ve.Message)
			}
			if ve.Hint == "" {
				t.Error("blocked request has no hint")
			}
		})
	}
}

// The same refusal, but proving it actually stops the connection rather
// than just rejecting a suspicious-looking string: a real, reachable server
// is standing behind the loopback address and the guard has to win the race
// against it every time, not just when nothing is listening.
func TestBlockedAddressIsNeverActuallyReached(t *testing.T) {
	useRealBlocklist(t)

	var hit bool
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(stdhttp.ResponseWriter, *stdhttp.Request) {
		hit = true
	}))
	defer srv.Close()

	_, err := doRequest(context.Background(), "GET", req(map[string]any{"url": srv.URL}))
	if err == nil {
		t.Fatal("want an error, got nil")
	}
	if hit {
		t.Fatal("the server was actually reached — the guard let a loopback connection through")
	}
	ve := view.AsError(err, "x")
	if ve.Code != "http.request.blocked" {
		t.Errorf("code = %q, want http.request.blocked", ve.Code)
	}
}

// The guard changes how a connection is made (resolve first, then dial the
// literal address it checked) even when nothing is blocked. This confirms
// that plumbing still lands a request against an ordinary server — the
// same shape of check every other test in this package relies on via
// TestMain, pinned here by name against the concern that motivated it.
func TestOrdinaryRequestsStillReachTheServer(t *testing.T) {
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	v, err := doRequest(context.Background(), "GET", req(map[string]any{"url": srv.URL}))
	if err != nil {
		t.Fatal(err)
	}
	pairs := pairsOf(t, v)
	if !strings.HasPrefix(pairs["status"], "200") {
		t.Errorf("status = %q", pairs["status"])
	}
}

// A configured proxy used to turn the whole blocklist off: Transport dials
// the proxy's address, not the target's, so the dial validated the
// wrong end of the connection and the real destination — inside the
// CONNECT line — went unchecked. Guard.Check runs before doRequest
// ever asks whether a proxy applies, so this must still be refused with a
// proxy configured to reach anywhere at all.
func TestAConfiguredProxyDoesNotBypassTheDestinationCheck(t *testing.T) {
	useRealBlocklist(t)

	var proxyHit bool
	proxy := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		proxyHit = true
		w.WriteHeader(stdhttp.StatusOK)
	}))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	withProxy(t, proxyURL)

	_, err = doRequest(context.Background(), "GET",
		req(map[string]any{"url": "http://169.254.169.254/latest/meta-data/iam/security-credentials/role"}))
	if err == nil {
		t.Fatal("want an error, got nil")
	}
	ve := view.AsError(err, "x")
	if ve.Code != "http.request.blocked" {
		t.Errorf("code = %q, want http.request.blocked (message: %s)", ve.Code, ve.Message)
	}
	if proxyHit {
		t.Fatal("the proxy was asked to reach the blocked destination — a proxy bypassed the SSRF check")
	}
}

// The other half, and the one that fails a different way: a proxy that
// happens to sit on loopback (an mitmproxy, a corporate egress) is not the
// caller's choice and must not be refused as if it were, merely because
// the dial is about to connect to a loopback address.
func TestALoopbackProxyIsNotRefusedForBeingLoopback(t *testing.T) {
	useRealBlocklist(t)

	var gotRequestURI string
	proxy := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		gotRequestURI = r.RequestURI
		w.Write([]byte("ok"))
	}))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	withProxy(t, proxyURL)

	// A literal public-looking IP, so Guard.Check's lookup needs no
	// real DNS query (LookupIPAddr short-circuits a parseable literal) and
	// the test has no network dependency — the point here is not whether
	// this address is reachable, it never is, only that the proxy (not
	// this address) is what actually gets dialed.
	const target = "http://93.184.216.34/widget"
	v, err := doRequest(context.Background(), "GET", req(map[string]any{"url": target}))
	if err != nil {
		t.Fatalf("a request through a loopback proxy was refused: %v", err)
	}
	pairs := pairsOf(t, v)
	if !strings.HasPrefix(pairs["status"], "200") {
		t.Errorf("status = %q", pairs["status"])
	}
	if !strings.Contains(gotRequestURI, "93.184.216.34") {
		t.Errorf("the proxy never saw the original target: RequestURI = %q", gotRequestURI)
	}
}

// A proxy named without a port is dialed at its scheme's default, and the
// Transport dials that canonical address, never the URL's host as written:
// marking "127.0.0.1" trusted while the dial named "127.0.0.1:80" refused
// every request behind an ordinary corporate egress or a local mitmproxy as
// a blocked destination, and blamed the destination for it. Nothing listens
// on these ports here, so the request fails — at the proxy, as a request
// that failed, rather than as one refused on purpose.
func TestAProxyNamedWithoutAPortIsTrustedAtItsDefaultPort(t *testing.T) {
	useRealBlocklist(t)
	for _, raw := range []string{"http://127.0.0.1", "http://LOCALHOST", "https://127.0.0.1", "http://[::1]"} {
		t.Run(raw, func(t *testing.T) {
			proxyURL, err := url.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			withProxy(t, proxyURL)
			_, err = doRequest(context.Background(), "GET", req(map[string]any{"url": "http://93.184.216.34/widget"}))
			if err == nil {
				return
			}
			if ve := view.AsError(err, "x"); ve.Code == "http.request.blocked" {
				t.Errorf("the operator's own proxy was refused as a blocked destination: %s", ve.Message)
			}
		})
	}
}

// A proxy is handed the host as it was typed, and reads a number by rules of its own: with a
// leading zero, one that is a public address here is a private one to a proxy that takes it
// for octal. So none reaches it, and the person who typed one is told how it is written.
func TestAnAddressAProxyMayReadOtherwiseIsNotHandedToIt(t *testing.T) {
	useRealBlocklist(t)
	var asked []string
	proxy := httptest.NewServer(stdhttp.HandlerFunc(func(_ stdhttp.ResponseWriter, r *stdhttp.Request) {
		asked = append(asked, r.RequestURI)
	}))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	withProxy(t, proxyURL)
	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceMCP} {
		for _, host := range []string{"012.0.0.5", "0x0c.5"} {
			_, err := doRequest(context.Background(), "GET", req(map[string]any{"url": "http://" + host + "/latest"}).WithSurface(sf))
			if err == nil {
				t.Errorf("%s was asked for", host)
				continue
			}
			ve := view.AsError(err, "x")
			if ve.Code != "http.request.blocked" || ve.Input != "url" || !strings.Contains(ve.Hint, "four numbers") {
				t.Errorf("%s: %+v", host, ve)
			}
		}
	}
	if len(asked) != 0 {
		t.Errorf("the proxy was asked for %q", asked)
	}
}

// The refusal is worded for who asked: an agent learns that a grant does not
// move the guard, and a person at the terminal — who holds no grant — that
// the guard holds for them as well, not a sentence about a grant nobody
// issued.
func TestTheBlockedHintIsWordedForWhoAsked(t *testing.T) {
	useRealBlocklist(t)
	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceMCP: "a grant naming this address",
		plugin.SurfaceCLI: "at the terminal too",
		plugin.SurfaceTUI: "at the terminal too",
	} {
		r := req(map[string]any{"url": "http://127.0.0.1:9/"}).WithSurface(sf)
		_, err := doRequest(context.Background(), "GET", r)
		ve := view.AsError(err, "x")
		if ve.Code != "http.request.blocked" || !strings.Contains(ve.Hint, want) {
			t.Errorf("surface %v: %s, hint %q, want it to say %q", sf, ve.Code, ve.Hint, want)
		}
		if sf != plugin.SurfaceMCP && strings.Contains(ve.Hint, "grant") {
			t.Errorf("surface %v: the hint names a grant the person never needed: %q", sf, ve.Hint)
		}
	}
}
