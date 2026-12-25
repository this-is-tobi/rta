// Package noanswertest is what a caller of noanswer.Cause needs to show that it
// is one: a server that takes a request and says nothing, one that stops halfway
// through its answer, and the same two as a transport for the callers whose limit
// is too long to wait for.
//
// A caller that prints Go's error instead says the same of every failure that was
// not a deadline, so nothing but a test of its own tells the two apart.
package noanswertest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// Server answers a request with begun, the first bytes of a body that never
// ends, or with nothing at all when that is empty. It is the server's URL.
func Server(t *testing.T, begun string) string {
	t.Helper()
	over := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if begun != "" {
			_, _ = io.WriteString(w, begun)
			_ = http.NewResponseController(w).Flush()
		}
		<-over
	}))
	t.Cleanup(func() { close(over); srv.Close() })
	return srv.URL
}

// Transport is Server for a client that is not made to wait: what a deadline
// leaves behind, at once, before the answer or after the Begun bytes of its body.
type Transport struct{ Begun string }

// RoundTrip implements http.RoundTripper.
func (c Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		_ = r.Body.Close()
	}
	if c.Begun == "" {
		return nil, os.ErrDeadlineExceeded
	}
	return &http.Response{Status: "200 OK", StatusCode: http.StatusOK, Request: r, Header: http.Header{},
		Body: io.NopCloser(io.MultiReader(strings.NewReader(c.Begun), stopped{}))}, nil
}

type stopped struct{}

func (stopped) Read([]byte) (int, error) { return 0, os.ErrDeadlineExceeded }

// Told fails the test unless said, a caller's words for a wait that ran out, says
// it as want and without any of Go's own words for it.
func Told(t *testing.T, said, want string) {
	t.Helper()
	if !strings.Contains(said, want) {
		t.Errorf("a wait that ran out is told as %q, want %q in it", said, want)
	}
	for _, golang := range []string{"deadline exceeded", "i/o timeout", "Client.Timeout"} {
		if strings.Contains(said, golang) {
			t.Errorf("a wait that ran out is told as %q, in Go's words for it", said)
		}
	}
}
