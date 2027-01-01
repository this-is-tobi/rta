package mcp

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// askedFor sends a request to addr under the name of host, and returns the answer.
func askedFor(t *testing.T, method, addr, path, host, body string) (status int, answer string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, "http://"+addr+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	res, err := authedClient(aliceToken).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	all, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(all)
}

// A reverse proxy on the same machine hands on the name its clients asked for, which is the
// one the server is configured with. A page whose name was made to resolve to this machine
// has its own, and gets nothing: not from the MCP endpoint, nor a challenge from the
// operator channel, nor the document that says where to log in.
func TestALoopbackListenerAnswersForItsOwnNamesAlone(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("RTA_CONFIG", "")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	_, roster := enrolled(t, "tobi")
	resource, verr := NewProtectedResource("https://rta.example.com/mcp", "https://login.example.com")
	if verr != nil {
		t.Fatal(verr)
	}
	operators := NewOperatorHandler(OperatorConfig{Roster: roster, URL: "https://ops.example.com:8443/rta"})
	addrWith := func(ro RemoteOptions) string {
		ro.Verifier = aliceAndBob()
		return startRemoteWith(t, Options{}, func(string) RemoteOptions { return ro })
	}
	both, bare := addrWith(RemoteOptions{Resource: resource, Operator: operators}), addrWith(RemoteOptions{})
	always := []string{"localhost", "LocalHost:8443", "127.0.0.1", "127.0.0.1:1", "[::1]:8443"}
	never := []string{"evil.example", "evil.example:443", "rta.example.com.evil.example", "evil.rta.example.com",
		"login.example.com", "example.com", "10.0.0.7", "localhost.evil.example"}
	configured := []string{"rta.example.com", "RTA.example.com:443", "ops.example.com", "ops.example.com:8443"}
	check := func(addr string, hosts []string, lets bool) {
		t.Helper()
		for _, host := range hosts {
			asks := []struct{ method, path, body string }{{http.MethodPost, "/", initialize}}
			if addr == both {
				asks = append(asks, struct{ method, path, body string }{http.MethodPost, "/operator/v1/challenge", ""},
					struct{ method, path, body string }{http.MethodGet, resource.path, ""})
			}
			for _, a := range asks {
				status, answer := askedFor(t, a.method, addr, a.path, host, a.body)
				if lets && status != http.StatusOK {
					t.Errorf("%s %s for host %s is answered %d %s", a.method, a.path, host, status, answer)
				}
				if !lets && (status != http.StatusForbidden || strings.Contains(answer, "nonce")) {
					t.Errorf("%s %s for host %s, which is not this server's, is answered %d %s", a.method, a.path, host, status, answer)
				}
			}
		}
	}
	check(both, always, true)
	check(both, configured, true)
	check(both, never, false)
	check(bare, always, true)
	check(bare, never, false)
	check(bare, configured, false)
}

// An address other machines reach is called what the network calls it.
func TestAListenerOnTheNetworkAnswersForAnyName(t *testing.T) {
	h := onlyItsHosts(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}), nil)
	for local, want := range map[string]int{
		"10.0.0.7:8443": http.StatusOK, "[2001:db8::1]:8443": http.StatusOK,
		"127.0.0.1:8443": http.StatusForbidden, "[::1]:8443": http.StatusForbidden,
	} {
		addr, err := net.ResolveTCPAddr("tcp", local)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://rta.svc.cluster.local/", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, net.Addr(addr))))
		if w.Code != want {
			t.Errorf("a request to %s is answered %d, want %d", local, w.Code, want)
		}
	}
}

// The name is the caller's own word: one line of the log, and not much of it.
func TestARefusedHostWritesOneShortLine(t *testing.T) {
	var log strings.Builder
	h := onlyItsHosts(http.NotFoundHandler(), &log)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Host = strings.Repeat("\x1b\n", 10_000)
	addr := net.Addr(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	h.ServeHTTP(httptest.NewRecorder(), req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, addr)))
	if got := log.String(); strings.Count(got, "\n") != 1 || strings.Contains(got, "\x1b") || len(got) > longestLine {
		t.Errorf("a refused host wrote %d bytes: %.300q", len(got), got)
	}
}
