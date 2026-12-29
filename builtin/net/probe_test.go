package net

import (
	"context"
	stdnet "net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer/noanswertest"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestUnescape(t *testing.T) {
	if got := unescape(`EHLO rta\r\n`); got != "EHLO rta\r\n" {
		t.Errorf("unescape = %q", got)
	}
	if got := unescape(`a\\nb`); got != `a\nb` {
		t.Errorf("escaped backslash = %q", got)
	}
}

// A service on the other end is not trusted output: control bytes must not
// reach the terminal, but the line structure that makes a banner readable
// has to survive.
func TestPrintableNeutralizesControlBytes(t *testing.T) {
	got := printable([]byte("220 mail\r\nline\ttab\x00\x1b[31mred\n"))
	if strings.ContainsAny(got, "\x00\x1b\r") {
		t.Errorf("control bytes survived: %q", got)
	}
	if !strings.Contains(got, "220 mail\nline\ttab") {
		t.Errorf("readable structure lost: %q", got)
	}
}

// listenOnce serves one connection with the given greeting (empty = silence)
// and returns its port.
func listenOnce(t *testing.T, greeting string) int {
	t.Helper()
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		if greeting != "" {
			conn.Write([]byte(greeting))
		}
		// Hold the connection open so the probe's wait window, not an EOF,
		// is what ends the read.
		time.Sleep(500 * time.Millisecond)
	}()
	return ln.Addr().(*stdnet.TCPAddr).Port
}

func probeSections(t *testing.T, values map[string]any) view.Sections {
	t.Helper()
	v, err := runProbe(context.Background(), req(values))
	if err != nil {
		t.Fatal(err)
	}
	s, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("want Sections, got %s", view.TypeOf(v))
	}
	return s
}

func TestProbeReportsBanner(t *testing.T) {
	port := listenOnce(t, "SSH-2.0-OpenSSH_9.6\r\n")
	s := probeSections(t, map[string]any{
		"host": "127.0.0.1", "port": port, "timeout": "2s", "wait": "2s",
	})
	body := s.Items[1].View.(view.Text).Body
	if !strings.Contains(body, "SSH-2.0-OpenSSH_9.6") {
		t.Errorf("banner = %q", body)
	}
	kv := s.Items[0].View.(view.KeyValue)
	var target string
	for _, p := range kv.Pairs {
		if p.Key == "target" {
			target = p.Value
		}
	}
	if target != "127.0.0.1:"+strconv.Itoa(port) {
		t.Errorf("target = %q", target)
	}
}

// Silence is a real answer and the most confusing one, so it gets an
// explanation rather than an empty pane — beside the response, which is
// empty, as what the port sent was.
//
// The explanation was the response, so -o json and an agent read rta's prose
// where the server's bytes go.
func TestProbeSilenceExplainsItself(t *testing.T) {
	port := listenOnce(t, "")
	s := probeSections(t, map[string]any{
		"host": "127.0.0.1", "port": port, "timeout": "2s", "wait": "1s",
	})
	response := s.Items[1].View.(view.Text)
	if response.Body != "" {
		t.Errorf("silent response body = %q, want nothing, which is what the port sent", response.Body)
	}
	if !strings.Contains(response.Empty, "said nothing") || !strings.Contains(response.Empty, "net send") {
		t.Errorf("silence explained as %q", response.Empty)
	}
}

// Silence after net.send does not offer net.send: that is the call that just
// went unanswered. It said "try: rta net send", word for word the probe's
// advice, to somebody who had done exactly that.
func TestSendSilenceDoesNotOfferSendAgain(t *testing.T) {
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		// Read what was sent before closing, so the close is an end of
		// stream and not a reset over unread bytes.
		_, _ = conn.Read(make([]byte, 64))
		conn.Close()
	}()
	v, err := runSend(context.Background(), plugin.NewRequest(map[string]any{
		"host": "127.0.0.1", "port": ln.Addr().(*stdnet.TCPAddr).Port,
		"data": `PING\r\n`, "timeout": "2s", "wait": "1s",
	}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	body := v.(view.Sections).Items[1].View.(view.Text).Empty
	if strings.Contains(body, "net send") || !strings.Contains(body, "said nothing back") ||
		!strings.Contains(body, "6 B sent") || !strings.Contains(body, "--wait") {
		t.Errorf("silence after a send = %q, want what was sent and what to change, not net send again", body)
	}
}

// Speaking first is net.send, not net.probe: writing attacker-chosen bytes to
// an arbitrary port is a write, and shipping it as Read put it on every MCP
// server with no grant and a readOnlyHint the client was entitled to believe.
func TestSendThenRead(t *testing.T) {
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 64)
		n, _ := conn.Read(buf)
		conn.Write([]byte("ECHO:" + string(buf[:n])))
		time.Sleep(300 * time.Millisecond)
	}()

	v, err := runSend(context.Background(), plugin.NewRequest(map[string]any{
		"host": "127.0.0.1", "port": ln.Addr().(*stdnet.TCPAddr).Port,
		"data": `PING\r\n`, "timeout": "2s", "wait": "2s",
	}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	s := v.(view.Sections)
	if body := s.Items[1].View.(view.Text).Body; !strings.Contains(body, "ECHO:PING") {
		t.Errorf("response to --data = %q", body)
	}
}

// net.probe only ever listens now, so the write path is unreachable from it.
func TestSendRefusesAnEmptyPayload(t *testing.T) {
	_, err := runSend(context.Background(), plugin.NewRequest(map[string]any{
		"host": "127.0.0.1", "port": 1, "data": "  ",
	}, false, false))
	if err == nil {
		t.Fatal("net.send accepted nothing to send")
	}
}

func TestProbeBadPortIsCoded(t *testing.T) {
	_, err := runProbe(context.Background(), req(map[string]any{"host": "127.0.0.1", "port": 0}))
	ve := view.AsError(err, "x")
	if ve.Code != "net.probe.badport" || ve.Hint == "" {
		t.Errorf("want net.probe.badport with hint, got %+v", ve)
	}
}

func TestProbeClosedPortIsCoded(t *testing.T) {
	// Port 1 is one the kernel hands to nobody. The port of a listener closed a moment ago is
	// one it may give to the next test that asks.
	_, err := runProbe(context.Background(), req(map[string]any{
		"host": "127.0.0.1", "port": 1, "timeout": "1s", "wait": "1s",
	}))
	ve := view.AsError(err, "x")
	if ve.Code != "net.probe.unreachable" || !strings.Contains(ve.Hint, "refused") {
		t.Errorf("want net.probe.unreachable with a hint that says the host refused, got %+v", ve)
	}
	if ve.Input != "" {
		t.Errorf("a refused connection names input %q: the host is there, and so is the port", ve.Input)
	}
}

// What the dial came back with is known, so the hint does not leave closed and filtered
// to whoever reads it: a host that refused is up, one that said nothing may not be, and
// where there is no way to the host its ports are not the question.
func TestTheHintOfAFailedDialSaysWhichFailureItWas(t *testing.T) {
	dial := func(err error) error { return &stdnet.OpError{Op: "dial", Net: "tcp", Err: err} }
	for _, tc := range []struct {
		name string
		err  error
		says string
		scan bool
	}{
		{"refused", dial(os.NewSyscallError("connect", syscall.ECONNREFUSED)), "the host refused", true},
		{"silence", dial(context.DeadlineExceeded), "nothing came back", true},
		{"no route", dial(os.NewSyscallError("connect", syscall.EHOSTUNREACH)), "no way to the host", false},
		{"another", dial(os.NewSyscallError("connect", syscall.EACCES)), "`rta net port`", true},
	} {
		hint := dialHint(plugin.SurfaceCLI, "db.internal", tc.err)
		if !strings.Contains(hint, tc.says) || strings.Contains(hint, "net port") != tc.scan || strings.Contains(hint, "closed or filtered") {
			t.Errorf("%s: %q", tc.name, hint)
		}
	}
	if hint := dialHint(plugin.SurfaceMCP, "db.internal", dial(context.DeadlineExceeded)); strings.Contains(hint, "--timeout") || !strings.Contains(hint, "timeout") {
		t.Errorf("over MCP the deadline is named %q", hint)
	}
}

// A name that does not resolve never reached a port, and the hint said the
// port might be closed or filtered and offered to scan the ports of the host
// that does not exist. The hint follows how far the dial got: past the
// resolver, it is the port; short of it, it is the name — and ping, which
// resolves first, had no hint at all.
func TestAHostThatDoesNotResolveIsNotBlamedOnItsPort(t *testing.T) {
	const host = "no-such-name-rta-test.invalid"
	_, err := runProbe(context.Background(), req(map[string]any{
		"host": host, "port": 80, "timeout": "2s", "wait": "1s",
	}))
	ve := view.AsError(err, "x")
	if ve.Code != "net.probe.unreachable" {
		t.Fatalf("code = %q, want net.probe.unreachable: %+v", ve.Code, ve)
	}
	if strings.Contains(ve.Hint, "closed or filtered") || !strings.Contains(ve.Hint, "rta net dns") {
		t.Errorf("probe of a name that does not resolve points at the port: %q", ve.Hint)
	}
	if want := notFoundInput(ve); ve.Input != want {
		t.Errorf("probe: names input %q, want %q: %s", ve.Input, want, ve.Message)
	}

	_, err = runPing(context.Background(), req(map[string]any{"host": host, "count": 1, "timeout": "2s"}))
	ve = view.AsError(err, "x")
	if ve.Code != "net.ping.resolve" || !strings.Contains(ve.Hint, "rta net dns") {
		t.Errorf("ping of a name that does not resolve names no next step: %+v", ve)
	}
	if want := notFoundInput(ve); ve.Input != want {
		t.Errorf("ping: names input %q, want %q: %s", ve.Input, want, ve.Message)
	}

	// And so does trace, which resolves the name itself.
	_, err = runTrace(context.Background(), req(map[string]any{"host": host, "max-hops": 2, "probes": 1, "timeout": "1s"}))
	ve = view.AsError(err, "x")
	if ve.Code != "net.trace.resolve" || !strings.Contains(ve.Hint, "rta net dns") {
		t.Errorf("trace of a name that does not resolve names no next step: %+v", ve)
	}
	if want := notFoundInput(ve); ve.Input != want {
		t.Errorf("trace: names input %q, want %q: %s", ve.Input, want, ve.Message)
	}
}

// A scan of a name that does not resolve answered "closed" for every port on a
// host that does not exist, which reads as a firewall and sends the person to
// the wrong place. The name is the finding, as it is for probe and ping.
func TestAScanOfAHostThatDoesNotResolveIsNotAColumnOfClosed(t *testing.T) {
	_, err := runPort(context.Background(), req(map[string]any{
		"host": "no-such-name-rta-test.invalid", "ports": "80,443", "timeout": "2s",
	}))
	ve := view.AsError(err, "x")
	if ve.Code != "net.port.resolve" || !strings.Contains(ve.Hint, "rta net dns") {
		t.Errorf("scan of a name that does not resolve = %+v, want net.port.resolve pointing at net dns", ve)
	}
	if want := notFoundInput(ve); ve.Input != want {
		t.Errorf("scan: names input %q, want %q: %s", ve.Input, want, ve.Message)
	}
}

// A regression test for a real bug: the TLS
// handshake was never bounded by the documented timeout field — only the
// TCP dial was — so a peer that accepts the connection and then never sends
// a single TLS record hung HandshakeContext forever.
func TestProbeTLSHandshakeRespectsTimeout(t *testing.T) {
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		// Accept the TCP connection and say nothing at all, never a single
		// TLS record, for as long as the test runs, so only a bounded
		// handshake context can end this.
		<-stop
	}()
	port := ln.Addr().(*stdnet.TCPAddr).Port

	done := make(chan error, 1)
	go func() {
		_, err := runProbe(context.Background(), req(map[string]any{
			"host": "127.0.0.1", "port": port, "timeout": "1s", "wait": "1s", "tls": true,
		}))
		done <- err
	}()
	select {
	case err := <-done:
		ve := view.AsError(err, "x")
		if ve == nil || ve.Code != "net.probe.tls" {
			t.Fatalf("want net.probe.tls, got %v", err)
		}
		noanswertest.Told(t, ve.Message, ": no answer within 1s")
	case <-time.After(30 * time.Second):
		t.Fatal("probe did not return — the TLS handshake was not bounded by --timeout")
	}
}

// A regression test for a real bug: every
// read after the first got a fresh 200ms deadline no matter how long the
// call had already run, so a peer trickling one byte at a time — fully
// within its control, since host/port are caller-supplied — could hold the
// call open for up to 4096 reads * 200ms, about 13.6 minutes, regardless of
// what --wait actually asked for.
func TestProbeBannerReadRespectsWaitAgainstATricklingPeer(t *testing.T) {
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	stop := make(chan struct{})
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		// One byte every 50ms — well inside each fresh drainWait window
		// before this fix — for far longer than --wait allows.
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
			}
			if _, err := conn.Write([]byte{'x'}); err != nil {
				return
			}
		}
	}()
	defer close(stop)
	port := ln.Addr().(*stdnet.TCPAddr).Port

	done := make(chan error, 1)
	go func() {
		_, err := runProbe(context.Background(), req(map[string]any{
			"host": "127.0.0.1", "port": port, "timeout": "2s", "wait": "1s",
		}))
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("probe did not return against a 1s --wait — a trickling peer held it open")
	}
}

// A dry run must not reach the network. net.send shipped without the branch,
// so `rta net send --dry-run` opened the connection, wrote the bytes, and
// then reported what "would" happen — the exact mistake http.post made once
// already, on the capability whose own declaration calls it
// a remote write primitive strictly more capable than http.post.
//
// The listener accepts and records; a dry run that touches it at all fails.
func TestSendDryRunNeverReachesTheNetwork(t *testing.T) {
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var mu sync.Mutex
	connected := 0
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			connected++
			mu.Unlock()
			conn.Close()
		}
	}()

	host, portStr, _ := stdnet.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)
	values := map[string]any{
		"host": host, "port": port, "data": `FLUSHALL\r\n`, "timeout": "2s", "wait": "1s",
	}
	v, err := runSend(t.Context(), plugin.NewRequest(values, true, true))
	if err != nil {
		t.Fatalf("dry run failed: %v", err)
	}

	mu.Lock()
	got := connected
	mu.Unlock()
	if got != 0 {
		t.Errorf("--dry-run opened %d connection(s); the payload was delivered", got)
	}

	line, ok := v.(view.Text)
	if !ok {
		t.Fatalf("dry run returned %T, want the one line a destructive capability previews in", v)
	}
	if !strings.Contains(line.Body, "to "+ln.Addr().String()+":") {
		t.Errorf("dry run %q does not name the address it would have dialled (%s)", line.Body, ln.Addr())
	}
	// The escapes are interpreted in the report, because interpreting them is
	// the half people get wrong and a preview showing the literal backslash
	// would hide exactly that; quoted, so the line breaks stay on one line.
	if !strings.Contains(line.Body, `"FLUSHALL\r\n"`) || strings.Contains(line.Body, `\\r`) ||
		strings.Contains(line.Body, "\n") {
		t.Errorf("dry run %q should show the interpreted bytes, quoted, on one line", line.Body)
	}
}

// net.send sends whatever any protocol takes — a DELETE, a FLUSHALL — so it is
// destructive, as the narrowest of the requests it can make already is.
func TestSendIsDestructive(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if c.ID == "net.send" {
			if c.Safety != plugin.Destructive {
				t.Errorf("net.send is %s, want destructive", c.Safety)
			}
			return
		}
	}
	t.Fatal("net.send is not declared")
}

// The name on a certificate is whatever its owner had put there: a word that is a verdict
// elsewhere, or a line that reads as rta's. One without a common name has others.
func TestACertificatesNameIsNoVerdict(t *testing.T) {
	for name, want := range map[string]string{
		"failover.example.com": "failover.example.com",
		"a\nexpires  2099":     `"a\nexpires  2099"`,
		"":                     "db.example.com, 127.0.0.1",
	} {
		t.Run(want, func(t *testing.T) {
			t.Parallel() // each waits a second for a greeting that does not come
			p := tlsPeer(t, time.Now().Add(24*time.Hour), name, "db.example.com", "127.0.0.1")
			v, err := runProbe(context.Background(), req(map[string]any{
				"host": "127.0.0.1", "port": p.port, "tls": true, "timeout": "2s"}))
			if err != nil {
				t.Fatal(err)
			}
			kv := v.(view.Sections).Items[0].View.(view.KeyValue)
			i := slices.IndexFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == "certificate" })
			if i < 0 || kv.Pairs[i].Value != want {
				t.Fatalf("no certificate of that name on the page: %+v", kv.Pairs)
			}
			if got := kv.Grade(i); got != view.GradePlain {
				t.Errorf("the certificate's name is graded by %q", got)
			}
		})
	}
}
