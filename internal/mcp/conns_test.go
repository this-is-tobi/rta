package mcp

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/pkg/view"
)

var (
	aliceToken = "tok-a-" + strings.Repeat("a", minTokenLen)
	bobToken   = "tok-b-" + strings.Repeat("b", minTokenLen)
)

func aliceAndBob() auth.TokenVerifier {
	return StaticTokenVerifier(map[string]string{aliceToken: "alice", bobToken: "bob"})
}

// hurry sets how long a listener waits for a silent connection, until the test ends. Before
// the server starts, which is what reads them.
func hurry(t *testing.T, headers, request, idle time.Duration) {
	t.Helper()
	h, r, i := headersWithin, requestWithin, idleWithin
	headersWithin, requestWithin, idleWithin = headers, request, idle
	t.Cleanup(func() { headersWithin, requestWithin, idleWithin = h, r, i })
}

// behindTheWall serves next to alice and bob, limited as the MCP listener is, on most
// connections at once.
func behindTheWall(t *testing.T, most int, next http.Handler) (addr string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return serveBehindTheWall(t, limitConns(ln, most), next)
}

func serveBehindTheWall(t *testing.T, conns *connLimit, next http.Handler) (addr string) {
	t.Helper()
	wall := auth.RequireBearerToken(aliceAndBob(), &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})
	srv := newHTTPServer(wall(newBodyLimit().read(conns.serve(next))), conns, nil)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(conns) }()
	t.Cleanup(func() { _ = srv.Close(); <-done })
	return conns.Addr().String()
}

// dialled opens a connection to addr and sends words on it.
func dialled(t *testing.T, addr, words string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if _, err := io.WriteString(c, words); err != nil {
		t.Fatal(err)
	}
	return c
}

func getAs(token string) string {
	return "GET / HTTP/1.1\r\nHost: localhost\r\nAuthorization: Bearer " + token + "\r\n\r\n"
}

// closedWithin is whether the server closes c before d has passed, whatever it says first.
func closedWithin(c net.Conn, d time.Duration) bool {
	_ = c.SetReadDeadline(time.Now().Add(d))
	_, err := io.Copy(io.Discard, c)
	ne, ok := err.(net.Error)
	return !ok || !ne.Timeout()
}

// streaming answers at once and goes on until its client leaves or the test ends.
func streaming(t *testing.T) http.Handler {
	t.Helper()
	over, end := context.WithCancel(context.Background())
	t.Cleanup(end)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "on\n")
		_ = http.NewResponseController(w).Flush()
		for {
			select {
			case <-over.Done():
				return
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
				_, _ = io.WriteString(w, "still\n")
				_ = http.NewResponseController(w).Flush()
			}
		}
	})
}

// streams waits until c, which asked for a stream, has n more lines of it.
func streams(t *testing.T, c net.Conn, n int) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	lines := bufio.NewScanner(c)
	for got := 0; got < n; {
		if !lines.Scan() {
			t.Fatalf("the stream of a client that signed in ended: %v", lines.Err())
		}
		if text := lines.Text(); text == "on" || text == "still" {
			got++
		}
	}
}

// A listener strangers filled lets the next client in, and the connection closed for it is
// a stranger's: neither the stream of one that signed in, older than all of them, nor the
// client that has just come.
func TestAListenerFullOfStrangersLetsAClientIn(t *testing.T) {
	addr := behindTheWall(t, 4, streaming(t))
	stream := dialled(t, addr, getAs(aliceToken))
	streams(t, stream, 1)
	strangers := make([]net.Conn, 0, 20)
	for range cap(strangers) {
		strangers = append(strangers, dialled(t, addr, "GET / HTTP/1.1\r\nHost: "))
	}
	next := dialled(t, addr, getAs(bobToken))
	streams(t, next, 1)
	streams(t, stream, 20)
	if !closedWithin(strangers[0], 5*time.Second) {
		t.Error("the stranger that came first still holds its connection")
	}
}

// signedInOn asks for something as token on a connection of its own, which is open and idle
// once it returns, and returns what asks again on it.
func signedInOn(t *testing.T, addr, token string) (c net.Conn, ask func() error) {
	t.Helper()
	c = dialled(t, addr, "")
	ask = func() error {
		_, _ = io.WriteString(c, getAs(token))
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		res, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			return err
		}
		_, err = io.Copy(io.Discard, res.Body)
		// The answer is here before the handler is done with the connection.
		time.Sleep(50 * time.Millisecond)
		return err
	}
	if err := ask(); err != nil {
		t.Fatal(err)
	}
	return c, ask
}

// A client keeps its connection between two calls, however many strangers come meanwhile:
// one that somebody signed in on is closed only where there is no other, and then the one
// that has been idle the longest. Whoever comes is let in each time.
func TestAConnectionThatWasOfUseIsClosedAfterTheStrangers(t *testing.T) {
	addr := behindTheWall(t, 3, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	alice, _ := signedInOn(t, addr, aliceToken)
	_, askBob := signedInOn(t, addr, bobToken)
	for range 10 {
		_ = dialled(t, addr, "GET")
	}
	if closedWithin(alice, 200*time.Millisecond) {
		t.Fatal("the connection of a client that signed in was closed for a stranger's")
	}
	_, askCarol := signedInOn(t, addr, aliceToken)
	_, askAgain := signedInOn(t, addr, aliceToken)
	if !closedWithin(alice, 5*time.Second) {
		t.Error("four clients signed in where there is room for three connections, and the first still has its own")
	}
	for who, ask := range map[string]func() error{"second": askBob, "third": askCarol, "last": askAgain} {
		if err := ask(); err != nil {
			t.Errorf("the connection of the %s client to sign in was closed: %v", who, err)
		}
	}
}

// twoAddresses is a listener that two addresses reach, as different from each other as two
// machines are, and the ways to dial it from each.
func twoAddresses(t *testing.T) (ln net.Listener, one, other string) {
	t.Helper()
	first, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	second, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		_ = first.Close()
		t.Skipf("this machine has one loopback address, and the test takes two: %v", err)
	}
	both := &eitherListener{Listener: first, other: second, accepted: make(chan net.Conn), closed: make(chan struct{})}
	for _, ln := range []net.Listener{first, second} {
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				select {
				case both.accepted <- c:
				case <-both.closed:
					_ = c.Close()
				}
			}
		}()
	}
	return both, first.Addr().String(), second.Addr().String()
}

type eitherListener struct {
	net.Listener
	other    net.Listener
	accepted chan net.Conn
	once     sync.Once
	closed   chan struct{}
}

func (l *eitherListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.accepted:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *eitherListener) Close() error {
	l.once.Do(func() { close(l.closed); _ = l.other.Close(); _ = l.Listener.Close() })
	return nil
}

// A flood from one address closes its own connections. A client at another that takes its
// time between connecting and asking, as one across a network does, is answered during it.
func TestAFloodFromOneAddressClosesItsOwn(t *testing.T) {
	ln, near, far := twoAddresses(t)
	addr := serveBehindTheWall(t, limitConns(ln, 32), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	if addr != near {
		t.Fatalf("the listener is at %s, want %s", addr, near)
	}
	flood, over := context.WithCancel(t.Context())
	var opened atomic.Int32
	var wg sync.WaitGroup
	t.Cleanup(wg.Wait)
	t.Cleanup(over)
	for range 4 {
		wg.Go(func() {
			// No more than a few thousand, each of which takes the machine a port.
			for flood.Err() == nil && opened.Load() < 3000 {
				c, err := net.Dial("tcp", near)
				if err != nil {
					continue
				}
				_ = c.(*net.TCPConn).SetLinger(0)
				defer func() { _ = c.Close() }()
				opened.Add(1)
				time.Sleep(time.Millisecond)
			}
		})
	}
	for i := range 5 {
		c := dialled(t, far, "")
		for came := opened.Load(); opened.Load() < came+100 && opened.Load() < 3000; {
			time.Sleep(time.Millisecond)
		}
		_, _ = io.WriteString(c, getAs(aliceToken))
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		if res, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil || res.StatusCode != http.StatusOK {
			t.Errorf("sign-in %d, with %d connections opened by somebody else, is answered %v, %v", i+1, opened.Load(), res, err)
		}
	}
}

// One credential that leaves as many connections idle as the listener takes keeps nobody from
// signing in, whoever goes on connecting: an operator who comes to lock it is a stranger until
// the request is read. Nor is the one idle connection of somebody else closed for it.
func TestIdleConnectionsLeaveRoomToSignIn(t *testing.T) {
	addr := behindTheWall(t, 32, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	oldest := dialled(t, addr, "")
	answers := bufio.NewReader(oldest)
	asked := func() error {
		_, _ = io.WriteString(oldest, getAs(bobToken))
		_, err := http.ReadResponse(answers, nil)
		return err
	}
	if err := asked(); err != nil {
		t.Fatal(err)
	}
	for range 31 {
		_, err := io.ReadFull(dialled(t, addr, getAs(aliceToken)), make([]byte, 12))
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := range 10 {
		c := dialled(t, addr, "")
		for range 5 {
			_ = dialled(t, addr, "")
		}
		time.Sleep(10 * time.Millisecond)
		_, _ = io.WriteString(c, getAs(bobToken))
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		if res, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil || res.StatusCode != http.StatusOK {
			t.Errorf("sign-in %d beside the idle connections of another is answered %v, %v", i+1, res, err)
		}
	}
	if err := asked(); err != nil {
		t.Errorf("the connection that was idle the longest, of another than who has the most, is closed: %v", err)
	}
}

func TestWhichConnectionIsClosedForANewOne(t *testing.T) {
	// The connections of a listener for eight that keeps two places for strangers, by age: whose
	// it is, in capitals while it serves a request, or the address of a stranger.
	for _, c := range []struct{ open, closed string }{
		{"1 2 1 a b a b a 3", "1"},
		{"1 2 2 a b a b a 3", "2"},
		{"1 a b a b a b a 3", "a"},
		{"b b a b a a a c 3", "a"},
		{"1 A b b a A A c 3", "b"},
		{"1 A a b a b a c 3", "a"},
		{"1 A B A B A B A 3", "1"},
		{"1 2 A B A B A B 3", "1"},
		{"A B A B A B A B 3", "3"},
	} {
		l := limitConns(nil, 8)
		first := map[string]*limitedConn{}
		for who := range strings.FieldsSeq(c.open) {
			conn := &limitedConn{limit: l}
			if who <= "9" {
				conn.from = netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, 0, who[0]}), 32)
			} else {
				conn.signedIn, conn.who, conn.kept = true, strings.ToLower(who), who <= "Z"
			}
			if first[who] == nil {
				first[who] = conn
			}
			l.open = append(l.open, conn)
		}
		if out := l.outFor(l.open[len(l.open)-1]); out != first[c.closed] {
			t.Errorf("%s: connection %d is closed, want the oldest of %s", c.open, slices.Index(l.open, out)+1, c.closed)
		}
	}
}

// The strangers' places are those that requests under way cannot take, so there is always a
// connection to close for a stranger while they have fewer.
func TestTheStrangersPlacesAreThoseNoRequestTakes(t *testing.T) {
	if l := limitConns(nil, maxConns); l.strangers > maxConns-maxServed {
		t.Errorf("strangers have %d places, and requests leave %d", l.strangers, maxConns-maxServed)
	}
}

// Whoever has one address of an IPv6 network has as many as there can be connections.
func TestAnAddressIsANetworkInIPv6(t *testing.T) {
	from := func(a string) netip.Prefix {
		t.Helper()
		addr, err := net.ResolveTCPAddr("tcp", a)
		if err != nil {
			t.Fatal(err)
		}
		return addressOf(addr)
	}
	for _, c := range []struct {
		one, other string
		same       bool
	}{
		{"10.0.0.7:1", "10.0.0.7:2", true},
		{"10.0.0.7:1", "10.0.0.8:1", false},
		{"10.0.0.7:1", "[::ffff:10.0.0.7]:2", true},
		{"[2001:db8:0:1::1]:1", "[2001:db8:0:1:ffff::2]:1", true},
		{"[2001:db8:0:1::1]:1", "[2001:db8:0:2::1]:1", false},
	} {
		if same := from(c.one) == from(c.other); same != c.same {
			t.Errorf("%s and %s are counted as one: %v, want %v", c.one, c.other, same, c.same)
		}
	}
}

// Of the connections of clients, the one that goes is the one that has been idle the longest,
// and not the one that was opened first and is in use.
func TestTheConnectionThatIsIdleLongestIsClosed(t *testing.T) {
	addr := behindTheWall(t, 2, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	_, first := signedInOn(t, addr, aliceToken)
	second, _ := signedInOn(t, addr, bobToken)
	if err := first(); err != nil {
		t.Fatal(err)
	}
	_ = dialled(t, addr, "")
	if !closedWithin(second, 5*time.Second) {
		t.Error("the connection that is idle the longest is left open on a full listener")
	}
	if err := first(); err != nil {
		t.Errorf("a connection that was used just now is closed before it: %v", err)
	}
}

// Where everybody on a full listener has signed in, it is the one that comes that is closed.
func TestNobodySignedInIsClosedForAnother(t *testing.T) {
	addr := behindTheWall(t, 2, streaming(t))
	both := []net.Conn{dialled(t, addr, getAs(aliceToken)), dialled(t, addr, getAs(bobToken))}
	for _, c := range both {
		streams(t, c, 1)
	}
	if !closedWithin(dialled(t, addr, ""), 5*time.Second) {
		t.Error("a connection over the most the listener holds was left open")
	}
	for _, c := range both {
		streams(t, c, 2)
	}
}

// Whatever a stranger leaves unfinished ends by itself, reading the answers to what it
// asked for included, and the stream of a client that signed in outlives all of it.
func TestASilentStrangerIsHungUpOn(t *testing.T) {
	hurry(t, 200*time.Millisecond, 400*time.Millisecond, 300*time.Millisecond)
	addr := behindTheWall(t, 100, streaming(t))
	stream := dialled(t, addr, getAs(aliceToken))
	for what, words := range map[string]string{
		"nothing sent":      "",
		"half a header":     "GET / HTTP/1.1\r\nHost: lo",
		"half a body":       "POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: 100\r\n\r\nhalf",
		"nothing more sent": "GET / HTTP/1.1\r\nHost: localhost\r\n\r\n",
	} {
		if !closedWithin(dialled(t, addr, words), 5*time.Second) {
			t.Errorf("%s: the connection is still open", what)
		}
	}
	deaf, hungUp := dialled(t, addr, ""), make(chan struct{})
	go func() {
		defer close(hungUp)
		ask := strings.Repeat("GET / HTTP/1.1\r\nHost: localhost\r\n\r\n", 1000)
		for {
			if _, err := io.WriteString(deaf, ask); err != nil {
				return
			}
		}
	}()
	select {
	case <-hungUp:
	case <-time.After(10 * time.Second):
		t.Error("a stranger that reads no answer still holds its connection")
	}
	streams(t, stream, 30)
}

// One credential takes no more requests than it leaves for the others, 64 at most, so that
// one that comes after them finds a place until there is none at all. Together they leave
// room for who has not signed in yet, and each that ends makes room again.
func TestRequestsUnderWayAreLimited(t *testing.T) {
	l := limitConns(nil, maxConns)
	answered := func(who string) int {
		t.Helper()
		status, why := l.begin(who, 1)
		if (status == 0) != (why == "") {
			t.Fatalf("%s is answered %d and told %q", who, status, why)
		}
		return status
	}
	for i, want := range []int{64, 64, 32, 16, 8, 4, 2, 1, 1} {
		who, took := fmt.Sprint("credential ", i+1), 0
		for answered(who) == 0 {
			took++
		}
		if took != want {
			t.Errorf("%s has %d requests at once, want %d", who, took, want)
		}
		if got := answered(who); i < 8 && got != http.StatusTooManyRequests {
			t.Errorf("%s is answered %d for one more, and there is room for others", who, got)
		}
	}
	if got := answered("the last to come"); got != http.StatusServiceUnavailable {
		t.Errorf("one more than there is room for is answered %d", got)
	}
	l.end("credential 1", 1)
	if got := answered("the last to come"); got != 0 {
		t.Errorf("a request ended, and one more is answered %d", got)
	}
	if maxServed >= maxConns {
		t.Error("credentials can hold every connection there is, and an operator has none to lock them")
	}
}

// A batch is answered as many times as it has messages, and holds all of that until its client
// has read it: one request of a thousand of them had one place.
func TestABatchTakesAPlaceForEachOfItsMessages(t *testing.T) {
	l := limitConns(nil, maxConns)
	for _, c := range []struct {
		who    string
		places int
		want   int
	}{
		{"a", 65, http.StatusRequestEntityTooLarge},
		{"a", 60, 0}, {"a", 5, http.StatusTooManyRequests}, {"a", 4, 0},
		{"b", 64, 0},
		{"c", 33, http.StatusServiceUnavailable}, {"c", 32, 0}, {"c", 1, http.StatusTooManyRequests},
		{"d", 16, 0},
	} {
		if status, why := l.begin(c.who, c.places); status != c.want {
			t.Errorf("a batch of %d of %s is answered %d %q, want %d", c.places, c.who, status, why, c.want)
		}
	}
	for who, places := range map[string]int{"a": 64, "b": 64, "c": 32, "d": 16} {
		l.end(who, places)
	}
	if len(l.served) != 0 {
		t.Errorf("with every batch answered, %v are under way", l.served)
	}
}

// A request over the limit is answered and told to come back, and the one before it goes on.
func TestARequestOverTheLimitIsToldToWait(t *testing.T) {
	addr := behindTheWall(t, maxConns, streaming(t))
	under := make([]net.Conn, maxServedEach)
	var wg sync.WaitGroup
	for i := range under {
		under[i] = dialled(t, addr, getAs(aliceToken))
		wg.Go(func() { streams(t, under[i], 1) })
	}
	wg.Wait()
	res, err := authedClient(aliceToken).Get("http://" + addr)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") == "" {
		t.Errorf("alice's request over the limit is answered %s, Retry-After %q", res.Status, res.Header.Get("Retry-After"))
	}
	streams(t, dialled(t, addr, getAs(bobToken)), 1)
	streams(t, under[0], 2)

	_ = under[1].Close()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		res, err := authedClient(aliceToken).Get("http://" + addr)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode == http.StatusOK {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("alice ended a request and is answered %s", res.Status)
		}
	}
}

// Both listeners Serve opens are limited so, each by itself: whoever fills one is hung up
// on there, and the probes answer, whose silence has an orchestrator restart the pod.
func TestServeLimitsBothItsListeners(t *testing.T) {
	observe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = observe.Close() })
	addr := startRemoteWith(t, Options{}, func(string) RemoteOptions {
		return RemoteOptions{Verifier: aliceAndBob(), ObserveListener: observe, ObserveHandler: NewObserveHandler(ObserveConfig{})}
	})
	for _, c := range []struct {
		what, url string
		most      int
		client    *http.Client
		want      int
	}{
		// A GET that names no session is refused by what is behind the wall.
		{"mcp", "http://" + addr, maxConns, authedClient(aliceToken), http.StatusBadRequest},
		{"observe", "http://" + observe.Addr().String() + "/livez", maxObserveConns, http.DefaultClient, http.StatusOK},
	} {
		at := strings.TrimSuffix(strings.TrimPrefix(c.url, "http://"), "/livez")
		first := dialled(t, at, "GET")
		for range c.most {
			_ = dialled(t, at, "GET")
		}
		if !closedWithin(first, 5*time.Second) {
			t.Errorf("%s: %d connections are open at once", c.what, c.most+1)
		}
		res, err := c.client.Get(c.url)
		if err != nil {
			t.Fatalf("%s: a client is not let in: %v", c.what, err)
		}
		_ = res.Body.Close()
		if res.StatusCode != c.want {
			t.Errorf("%s: a client is answered %s, want %d", c.what, res.Status, c.want)
		}
	}
}

// An operator whose signature held and a scraper whose token did are somebody too: what they
// asked for is answered, whoever connects meanwhile.
func TestAnAnswerUnderWayIsNotCutOffForAStranger(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("RTA_CONFIG", "")
	signer, roster := enrolled(t, "tobi")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	// Strangers come while the answer is being made, as many as there is room for and more.
	crowded := func() {
		for range 4 {
			_ = dialled(t, addr, "GET")
		}
		time.Sleep(50 * time.Millisecond)
	}
	mux := http.NewServeMux()
	mux.Handle("/operator/v1/", NewOperatorHandler(OperatorConfig{Roster: roster, URL: "http://" + addr, Consent: true,
		Pending: func() (operator.ConsentList, *view.Error) { crowded(); return operator.ConsentList{}, nil }}))
	mux.Handle("/", NewObserveHandler(ObserveConfig{Verifier: aliceAndBob(),
		Metrics: func() (string, error) { crowded(); return "up 1\n", nil }}))
	conns := limitConns(ln, 2)
	srv := newHTTPServer(mux, conns, nil)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(conns) }()
	t.Cleanup(func() { _ = srv.Close(); <-done })

	var list operator.ConsentList
	if verr := (operator.Client{URL: "http://" + addr, Signer: signer}).Call(t.Context(), operator.VerbConsentList, nil, &list); verr != nil {
		t.Errorf("an operator's call was cut off: %v", verr)
	}
	// On a connection of its own: the operator's is known by now.
	alone := &http.Transport{}
	t.Cleanup(alone.CloseIdleConnections)
	res, err := (&http.Client{Transport: bearerRoundTripper{token: aliceToken, base: alone}}).Get("http://" + addr + "/metrics")
	if err != nil {
		t.Fatalf("a scrape was cut off: %v", err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("a scrape is answered %s", res.Status)
	}
}
