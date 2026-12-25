package testenv

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/proxyenv"
)

// UnreadProxy has every call on the transport that clients share refused, for the test,
// as one through a proxy that is not written as one is (proxyenv.Unread). The variable
// itself is no use to a test in one process, where net/http reads it once.
func UnreadProxy(t testing.TB) {
	t.Helper()
	shared, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		t.Fatal("the shared transport is not net/http's")
	}
	before := shared.Proxy
	t.Cleanup(func() { shared.Proxy = before })
	shared.Proxy = func(*http.Request) (*url.URL, error) { return nil, &proxyenv.Unread{Variable: "HTTPS_PROXY"} }
}

// ProxyVariables sets the variables that name a proxy, and what goes without it, to vars
// and nothing else for the test: for what reads them as they are and not net/http's copy
// of them, a program that rta starts for one.
func ProxyVariables(t testing.TB, vars map[string]string) {
	t.Helper()
	for _, name := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY"} {
		t.Setenv(name, "")
		t.Setenv(strings.ToLower(name), "")
	}
	for name, value := range vars {
		t.Setenv(name, value)
	}
}
