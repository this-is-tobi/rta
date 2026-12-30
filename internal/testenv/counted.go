package testenv

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Counted is an HTTP server on loopback for the test, and left, which is how many of the
// connections made to it nobody has closed. One that a client did close is waited for, since
// its server learns of that a moment later: the wait is only as long as this where one stays.
func Counted(t testing.TB, h http.Handler) (srv *httptest.Server, left func() int) {
	t.Helper()
	var open atomic.Int64
	srv = httptest.NewUnstartedServer(h)
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			open.Add(1)
		case http.StateClosed, http.StateHijacked:
			open.Add(-1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return srv, func() int {
		for until := time.Now().Add(5 * time.Second); open.Load() > 0 && time.Now().Before(until); {
			time.Sleep(time.Millisecond)
		}
		return int(open.Load())
	}
}
