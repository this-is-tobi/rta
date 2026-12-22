// Package redirecttest is what a caller of redirect.Cause needs to show that it
// is one: a request that is sent on and then fails, which net/http words by the
// whole of the address the answer named.
//
// A caller that prints the error instead says the same of every failure that was
// not redirected, so nothing but a test of its own tells the two apart.
package redirecttest

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

// elsewhere is where Transport sends every request, by its scheme and host.
const elsewhere = "https://signed.example"

// Transport sends every request on to an address that carries a signature, where
// nothing answers.
type Transport struct{}

// RoundTrip implements http.RoundTripper.
func (Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		_ = r.Body.Close()
	}
	if r.URL.Scheme+"://"+r.URL.Host == elsewhere {
		return nil, errors.New("connection refused")
	}
	return &http.Response{Status: "307 Temporary Redirect", StatusCode: http.StatusTemporaryRedirect, Body: http.NoBody, Request: r,
		Header: http.Header{"Location": {elsewhere + "/SECRET/blob?sig=SECRET"}}}, nil
}

// Told fails the test unless said, a caller's words for a request through
// Transport, names the host that failed and gives the reason, and nothing else of
// the address.
func Told(t *testing.T, said string) {
	t.Helper()
	if !strings.Contains(said, "redirected to "+elsewhere+": connection refused") || strings.Contains(said, "SECRET") {
		t.Errorf("a request that failed where it was sent is told as %q, want its reason and that host alone", said)
	}
}
