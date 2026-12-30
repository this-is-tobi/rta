package http

import (
	"context"
	stdnet "net"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// An SRE debugging a service on a port-forward, or on the internal network,
// has no way to ask for it: the guard was absolute at the terminal too, so the
// one REST client in the tool could reach everything but the thing being
// debugged. A person at the terminal may ask by name, per call. An agent never
// can: the input is Local, and the request is judged by what the surface may
// be given and not by what arrived.
func TestAPersonAtTheTerminalMayReachAServiceOfTheirOwn(t *testing.T) {
	useRealBlocklist(t)
	var hit bool
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		hit = true
		_, _ = w.Write([]byte("mine"))
	}))
	defer srv.Close()

	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI} {
		hit = false
		_, err := doRequest(context.Background(), "GET", req(map[string]any{"url": srv.URL}).WithSurface(sf))
		if err == nil || hit {
			t.Fatalf("%v: a loopback address was reached without being asked for", sf)
		}
		// The refusal names the box that allows it, so a form opens again on it.
		if in := view.AsError(err, "x").Input; in != "local-network" {
			t.Errorf("%v: the refusal names input %q, want local-network", sf, in)
		}
		v, err := doRequest(context.Background(), "GET", req(map[string]any{"url": srv.URL, "local-network": true}).WithSurface(sf))
		if err != nil {
			t.Fatalf("%v: asked for by name, still refused: %v", sf, err)
		}
		if !hit || !strings.Contains(pairsOf(t, v)["body"], "mine") {
			t.Errorf("%v: the service was not reached", sf)
		}
	}

	hit = false
	_, err := doRequest(context.Background(), "GET", req(map[string]any{"url": srv.URL, "local-network": true}).WithSurface(plugin.SurfaceMCP))
	if verr := view.AsError(err, "x"); err == nil || verr.Code != "http.request.blocked" || hit {
		t.Errorf("over MCP the flag opened the way: %v (reached %v)", err, hit)
	}
}

// The guard judges an address when it is dialled, so a connection that is kept is one the
// next call is not judged for. What was opened with the permission is kept for the calls
// that have it.
func TestAConnectionMadeWithThePermissionIsNotKeptForACallWithoutIt(t *testing.T) {
	var opened atomic.Int32
	srv := httptest.NewUnstartedServer(stdhttp.HandlerFunc(func(stdhttp.ResponseWriter, *stdhttp.Request) {}))
	srv.Config.ConnState = func(_ stdnet.Conn, s stdhttp.ConnState) {
		if s == stdhttp.StateNew {
			opened.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()
	for i, call := range []struct {
		own  bool
		want int32
	}{{true, 1}, {true, 1}, {false, 2}, {false, 2}, {true, 2}} {
		if _, err := doRequest(t.Context(), "GET", req(map[string]any{"url": srv.URL, "local-network": call.own}).WithSurface(plugin.SurfaceTUI)); err != nil {
			t.Fatal(err)
		}
		if got := opened.Load(); got != call.want {
			t.Fatalf("after call %d, with the permission %v: %d connections, want %d", i+1, call.own, got, call.want)
		}
	}
}

// Asking for a service of one's own is not asking for the addresses cloud
// metadata lives at, which nothing of one's own is on.
func TestOwnNetworkNeverOpensTheMetadataAddresses(t *testing.T) {
	useRealBlocklist(t)
	for _, host := range []string{"169.254.169.254", "100.100.100.200", "[fe80::1]", "[fd00:ec2::254]", "[fd20:ce::254]", "[fd00:c1::a9fe:a9fe]", "168.63.129.16", "240.0.0.1", "0.0.0.0"} {
		_, err := doRequest(context.Background(), "GET",
			req(map[string]any{"url": "http://" + host + ":9/", "local-network": true, "timeout": "1s"}).WithSurface(plugin.SurfaceCLI))
		blocked := err != nil && view.AsError(err, "x").Code == "http.request.blocked"
		if blocked && view.AsError(err, "x").Input != "" {
			t.Errorf("%s: the refusal names input %q, want none: no box allows it", host, view.AsError(err, "x").Input)
		}
		if !blocked {
			t.Errorf("%s with local-network was not refused: %v", host, err)
		}
	}
}

// The refusal says what to ask for where asking works, and says there is no
// way round where there is none.
func TestTheBlockedHintOffersTheFlagOnlyWhereItWorks(t *testing.T) {
	useRealBlocklist(t)
	hint := func(url string) string {
		_, err := doRequest(context.Background(), "GET", req(map[string]any{"url": url}).WithSurface(plugin.SurfaceCLI))
		return view.AsError(err, "x").Hint
	}
	if got := hint("http://127.0.0.1:9/"); !strings.Contains(got, "--local-network") {
		t.Errorf("a loopback address: hint %q, want the flag named", got)
	}
	if got := hint("http://169.254.169.254/"); strings.Contains(got, "--local-network") || !strings.Contains(got, "no way round") {
		t.Errorf("the metadata address: hint %q, want no flag and no way round", got)
	}
}

func TestAPersonAtTheTerminalReachesAServiceOnTheIPv6Loopback(t *testing.T) {
	useRealBlocklist(t)
	ln, err := stdnet.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("no IPv6 loopback here: %v", err)
	}
	srv := httptest.NewUnstartedServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		_, _ = w.Write([]byte("mine"))
	}))
	srv.Listener = ln
	srv.Start()
	defer srv.Close()

	v, err := doRequest(context.Background(), "GET", req(map[string]any{"url": srv.URL, "local-network": true}).WithSurface(plugin.SurfaceCLI))
	if err != nil {
		t.Fatalf("%s: %v", srv.URL, err)
	}
	if !strings.Contains(pairsOf(t, v)["body"], "mine") {
		t.Errorf("the service was not reached: %v", pairsOf(t, v))
	}
	_, err = doRequest(context.Background(), "GET", req(map[string]any{"url": srv.URL, "local-network": true}).WithSurface(plugin.SurfaceMCP))
	if verr := view.AsError(err, "x"); err == nil || verr.Code != "http.request.blocked" {
		t.Errorf("over MCP the flag opened the IPv6 loopback: %v", err)
	}
}

// `localhost` is a name for two addresses on most machines and a service
// listens on one of them: the first the resolver lists is not always it.
func TestLocalhostIsReachedWhicheverAddressTheServiceIsOn(t *testing.T) {
	useRealBlocklist(t)
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		_, _ = w.Write([]byte("mine"))
	}))
	defer srv.Close()
	_, port, _ := stdnet.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))

	v, err := doRequest(context.Background(), "GET",
		req(map[string]any{"url": "http://localhost:" + port + "/", "local-network": true}).WithSurface(plugin.SurfaceCLI))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pairsOf(t, v)["body"], "mine") {
		t.Errorf("the service was not reached: %v", pairsOf(t, v))
	}
}

// A service of one's own is almost never behind TLS, and `rta http get
// localhost:8080 --local-network` went to https:// and failed on the handshake
// with a server that was never going to speak it. The scheme follows where the
// host is, decided from the text alone: a name that merely might resolve
// somewhere private is not guessed at, because the scheme is chosen before the
// address is looked up and a name that answers differently a moment later must
// not turn a request that was meant to be encrypted into a plain one. That
// includes a name under .localhost, which this binary resolves through whatever
// DNS server it reaches and not on its own authority.
func TestASchemeIsDefaultedByWhereTheHostIs(t *testing.T) {
	for _, c := range []struct {
		in, want string
		own      bool
	}{
		{"localhost:8080", "http://localhost:8080", true},
		{"LocalHost:8080/api?x=1", "http://LocalHost:8080/api?x=1", true},
		{"svc.localhost", "https://svc.localhost", true},
		{"a.b.localhost:8080", "https://a.b.localhost:8080", true},
		{"127.0.0.1:8080", "http://127.0.0.1:8080", true},
		{"[::1]:8080/x", "http://[::1]:8080/x", true},
		{"10.0.0.5:3000", "http://10.0.0.5:3000", true},
		{"192.168.1.1", "http://192.168.1.1", true},
		{"localhost:443", "https://localhost:443", true},
		{"10.0.0.5:443/x", "https://10.0.0.5:443/x", true},
		{"localhost:8080", "https://localhost:8080", false},
		{"example.com", "https://example.com", true},
		{"8.8.8.8:80", "https://8.8.8.8:80", true},
		{"169.254.169.254", "https://169.254.169.254", true},
		{"grafana.internal:3000", "https://grafana.internal:3000", true},
		{"http://localhost:1", "http://localhost:1", true},
		{"https://10.0.0.5:3000", "https://10.0.0.5:3000", true},
	} {
		if got := withScheme(c.in, c.own); got != c.want {
			t.Errorf("withScheme(%q, own=%v) = %q, want %q", c.in, c.own, got, c.want)
		}
	}
}

func TestTheSchemeDefaultReachesAServiceOfOne(t *testing.T) {
	useRealBlocklist(t)
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		_, _ = w.Write([]byte("mine"))
	}))
	defer srv.Close()

	v, err := doRequest(context.Background(), "GET",
		req(map[string]any{"url": strings.TrimPrefix(srv.URL, "http://"), "local-network": true}).WithSurface(plugin.SurfaceCLI))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pairsOf(t, v)["body"], "mine") {
		t.Errorf("the service was not reached: %v", pairsOf(t, v))
	}
}
