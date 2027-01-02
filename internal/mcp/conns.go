package mcp

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
)

// What anybody who reaches a listener may cost this process before it has shown who it
// is. Each connection holds its headers, the body of a call to the operator channel
// (operator.MaxEnvelope) and a few buffers, which is under 256 KiB with the limits below,
// so a listener full of strangers holds under 64 MiB, a quarter of what the chart gives
// a pod.
const (
	// maxHeaderBytes leaves room for the largest header a client has reason to send, an
	// OIDC token whose claims list every group of somebody in hundreds of them. The
	// proxies in front of a server mostly stop at 32 KiB or under, so a token past it
	// would not have come this far.
	maxHeaderBytes = 32 << 10
	// maxConns is the connections open at once on the MCP listener, the operator channel's
	// among them.
	maxConns = 256
	// maxServed is the requests behind the bearer wall at once, each on a connection that
	// is not closed for another (connLimit). A quarter under maxConns, which are the places
	// of those who have yet to sign in (connLimit.strangers): whatever the credentials hold,
	// an operator can still connect to lock them. Requests and not calls: one goes on where
	// its client hung up, and is counted where it is made.
	maxServed = 192
	// maxServedEach is the most of them one credential has, and it has no more than are
	// left for the others. So the third that takes all it can gets 32 and the next half
	// of that, and one that comes after them all still finds a place. A client holds one
	// for the stream of each session it has (maxSessions), and one for each call it
	// waits for.
	maxServedEach = 64
	// maxObserveConns is maxConns for the probes and the counters.
	maxObserveConns = 64
)

// How long a connection may be silent, and how long a request may take to arrive and its
// answer to be taken. All of them end: a listener that strangers filled empties by itself.
// Variables, so that a test need not wait.
var (
	headersWithin = 10 * time.Second
	requestWithin = 30 * time.Second
	idleWithin    = 120 * time.Second
)

// newHTTPServer is a server with the limits every listener here has.
//
// WriteTimeout is for who has not signed in: somebody who sends requests and never reads
// an answer held its connection for good. connLimit.serve takes it off a request that
// passed the bearer wall, since the streamable transport can hold a response open for a
// long tool call or a subscribed stream, and a fixed deadline would cut that off
// mid-flight whether or not anything is wrong. ReadTimeout needs no such care: it ends
// with the request's body.
func newHTTPServer(handler http.Handler, limit *connLimit, stderr io.Writer) *http.Server {
	return &http.Server{
		Handler:           handler,
		MaxHeaderBytes:    maxHeaderBytes,
		ReadHeaderTimeout: headersWithin,
		ReadTimeout:       requestWithin,
		WriteTimeout:      requestWithin,
		IdleTimeout:       idleWithin,
		ConnContext:       limit.connContext,
		ErrorLog:          errorLog(stderr),
	}
}

// connLimit is a listener that holds max connections open at most, and the count of the
// requests that are served on them.
//
// **Past max, a connection that is of no use is closed, and the new one is let in.**
// Refused or left waiting instead, the next client would be locked out for as long as a
// stranger cares to keep max connections open, which costs nothing: it opens each again
// when its time is up. Which one is closed is connLimit.outFor's to say.
type connLimit struct {
	net.Listener
	max int
	// strangers is how many of them may be connections nobody signed in on, before one of those
	// is closed rather than one that is idle.
	strangers int

	mu sync.Mutex
	// open is the connections, by when each was accepted or last served somebody who has
	// signed in.
	open []*limitedConn
	// served is the requests behind the bearer wall, by credential.
	served map[string]int
}

// limitedConn is a connection connLimit counts until it is closed.
type limitedConn struct {
	net.Conn
	limit *connLimit
	// from is whose connection it is, as far as an address says.
	from netip.Prefix
	// signedIn is whether it ever carried a request of somebody who has signed in, and
	// kept whether it serves one now. HTTP/1 has one request on a connection at a time,
	// and these listeners speak nothing else.
	signedIn, kept bool
	// who is the credential of the last of them.
	who string
}

func limitConns(ln net.Listener, limit int) *connLimit {
	return &connLimit{Listener: ln, max: limit, strangers: limit / 4, served: map[string]int{}}
}

func (l *connLimit) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		conn := &limitedConn{Conn: c, limit: l, from: addressOf(c.RemoteAddr())}
		out := l.add(conn)
		if out != nil {
			_ = out.Close()
		}
		if out != conn {
			return conn, nil
		}
	}
}

// addressOf is the address a connection is counted under: of IPv6 the network, a /64, since
// whoever has one address of it has them all.
func addressOf(a net.Addr) netip.Prefix {
	at, err := netip.ParseAddrPort(a.String())
	if err != nil {
		return netip.Prefix{}
	}
	addr, bits := at.Addr(), 32
	if addr.Is6() {
		bits = 64
	}
	from, _ := addr.Prefix(bits)
	return from
}

// add counts conn, and returns the one to close for it.
func (l *connLimit) add(conn *limitedConn) *limitedConn {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.open = append(l.open, conn)
	if len(l.open) <= l.max {
		return nil
	}
	return l.outFor(conn)
}

// outFor is the connection to close for the one that has just come.
//
// **Of those nobody ever signed in on, the oldest from the address that has the most of them**:
// a flood from one address closes its own connections, and neither the one that a client is
// signing in on nor the ones that are kept open between two calls.
//
// **Where those are no more than their places, an idle one that somebody did sign in on**, of
// the credential that has the most of them and the one idle the longest. One credential could
// have the listener full of its own otherwise, and whoever was signing in would be the only
// stranger there, and be closed for each that came.
//
// One that serves a request of somebody who has signed in is never closed for another, a
// stream that has been quiet for hours included. The strangers' places are as many as requests
// leave (maxServed), so there is an idle one then, unless operators' calls have the rest.
func (l *connLimit) outFor(conn *limitedConn) *limitedConn {
	strangers, idle, unknown := map[netip.Prefix]int{}, map[string]int{}, 0
	for _, c := range l.open {
		switch {
		case !c.signedIn:
			strangers[c.from]++
			unknown++
		case !c.kept:
			idle[c.who]++
		}
	}
	stranger := oldestOfMost(l.open, func(c *limitedConn) int {
		if c == conn || c.signedIn {
			return 0
		}
		return strangers[c.from]
	})
	known := oldestOfMost(l.open, func(c *limitedConn) int {
		if !c.signedIn || c.kept {
			return 0
		}
		return idle[c.who]
	})
	switch {
	case known != nil && (stranger == nil || unknown <= l.strangers):
		return known
	case stranger != nil:
		return stranger
	}
	return conn
}

// oldestOfMost is the first of open of which has is the highest, and nil where it is zero for
// each.
func oldestOfMost(open []*limitedConn, has func(*limitedConn) int) (out *limitedConn) {
	most := 0
	for _, c := range open {
		if n := has(c); n > most {
			out, most = c, n
		}
	}
	return out
}

func (c *limitedConn) Close() error {
	c.limit.mu.Lock()
	c.limit.open = slices.DeleteFunc(c.limit.open, func(o *limitedConn) bool { return o == c })
	c.limit.mu.Unlock()
	return c.Conn.Close()
}

type connKey struct{}

// connContext puts the connection a request came on in its context, for keepConn.
func (l *connLimit) connContext(ctx context.Context, c net.Conn) context.Context {
	return context.WithValue(ctx, connKey{}, c)
}

// useConn is for a request that has shown that it is from who: its connection is none of a
// stranger from then on, and the last in line of those that are closed for another.
func useConn(ctx context.Context, who string) {
	c, ok := ctx.Value(connKey{}).(*limitedConn)
	if !ok {
		return
	}
	c.limit.mu.Lock()
	defer c.limit.mu.Unlock()
	c.used(who)
}

// keepConn is useConn for a request that is answered now: until release is called, its
// connection is not closed for another.
func keepConn(ctx context.Context, who string) (release func()) {
	c, ok := ctx.Value(connKey{}).(*limitedConn)
	if !ok {
		return func() {}
	}
	set := func(kept bool) {
		c.limit.mu.Lock()
		defer c.limit.mu.Unlock()
		c.used(who)
		c.kept = kept
	}
	set(true)
	return func() { set(false) }
}

// used puts c last in line, where it is still open. The caller holds the lock.
func (c *limitedConn) used(who string) {
	c.signedIn, c.who = true, who
	if i := slices.Index(c.limit.open, c); i >= 0 {
		c.limit.open = append(slices.Delete(c.limit.open, i, i+1), c)
	}
}

// serve is next within maxServed and maxServedEach, each request's connection kept. It
// runs inside the bearer check, which is what puts the credential on the request, and
// once the request is read (bodyLimit.read).
func (l *connLimit) serve(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		who, places := credentialOf(req), 1
		if b, ok := req.Body.(*heldBody); ok {
			places = b.messages()
		}
		if status, why := l.begin(who, places); status != 0 {
			if status >= http.StatusTooManyRequests {
				w.Header().Set("Retry-After", "1")
			}
			http.Error(w, why, status)
			return
		}
		defer l.end(who, places)
		defer keepConn(req.Context(), who)()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		next.ServeHTTP(w, req)
	})
}

// begin counts a request of who that takes so many places, or says with which status it is
// refused and why.
func (l *connLimit) begin(who string, places int) (status int, why string) {
	if places > maxServedEach {
		return http.StatusRequestEntityTooLarge, fmt.Sprintf("a batch of %d messages is more than the %d requests one credential may have "+
			"under way, of which each message is one: send fewer at once", places, maxServedEach)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	mine, left := l.served[who], maxServed
	for _, n := range l.served {
		left -= n
	}
	// As if they came one after the other, each finding as many left as it leaves.
	switch {
	case mine+places <= min(maxServedEach, left-places+1):
		l.served[who] += places
		return 0, ""
	case mine == 0:
		return http.StatusServiceUnavailable, fmt.Sprintf("this server has %d requests under way, and %d more are past what it takes: "+
			"try again", maxServed-left, places)
	}
	return http.StatusTooManyRequests, fmt.Sprintf("this credential has %d requests under way, and %d more are past what it may have "+
		"beside those of others: wait for one to be answered, or end a session", mine, places)
}

func (l *connLimit) end(who string, places int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.served[who] -= places; l.served[who] == 0 {
		delete(l.served, who)
	}
}

// credentialOf is the credential a request inside the bearer check came with.
func credentialOf(req *http.Request) string {
	if info := auth.TokenInfoFromContext(req.Context()); info != nil {
		return info.UserID
	}
	return ""
}
