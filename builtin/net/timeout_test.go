package net

import (
	"context"
	stdnet "net"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer/noanswertest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A port that a firewall drops is told as one nobody answered for, and not in
// the words of Go's dialler. The caller's deadline has passed before the dial
// here, so nothing is waited for and nothing outside the test is asked.
func TestAProbeNobodyAnsweredSaysSo(t *testing.T) {
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	_, err := runProbe(ctx, req(map[string]any{"host": "127.0.0.1", "port": 9, "timeout": "1s", "wait": "1s"}))
	verr := view.AsError(err, "x")
	if err == nil || verr.Code != "net.probe.unreachable" {
		t.Fatalf("got %v, want net.probe.unreachable", err)
	}
	noanswertest.Told(t, verr.Message, "connecting to 127.0.0.1:9: no answer in time")
}

// A resolver that says nothing, asked by name: the types it was asked for and
// the limit are in the message, and the server Go names there is not, since it
// is the machine's own even when another was given.
func TestAResolverThatDoesNotAnswerIsToldByTheLimit(t *testing.T) {
	pc, err := stdnet.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	_, err = runDNS(t.Context(), req(map[string]any{
		"name": "db.test", "type": "TXT", "resolver": pc.LocalAddr().String(), "timeout": "300ms",
	}))
	verr := view.AsError(err, "x")
	if err == nil || verr.Code != "net.dns.failed" {
		t.Fatalf("got %v, want net.dns.failed", err)
	}
	noanswertest.Told(t, verr.Message, "resolving TXT db.test: no answer from the resolver within 300ms")
}

// The name a scan could not look up is told the same way.
func TestALookupThatRanOutBeforeAScanSaysSo(t *testing.T) {
	old := lookupPortHost
	t.Cleanup(func() { lookupPortHost = old })
	lookupPortHost = func(context.Context, string) ([]stdnet.IPAddr, error) {
		return nil, &stdnet.DNSError{Err: "i/o timeout", Name: "db.test", IsTimeout: true}
	}
	_, err := runPort(t.Context(), req(map[string]any{"host": "db.test", "ports": "80", "timeout": "1s"}))
	verr := view.AsError(err, "x")
	if err == nil || verr.Code != "net.port.resolve" {
		t.Fatalf("got %v, want net.port.resolve", err)
	}
	noanswertest.Told(t, verr.Message, "resolving db.test: no answer from the resolver in time")
}

// A peer that takes the connection and reads nothing of what is sent.
func TestASendNobodyReadsSaysItDidNotFinish(t *testing.T) {
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	// More than the two ends of a connection hold between them on either system,
	// which would take it off the sender's hands with nobody reading.
	_, err = runSend(t.Context(), req(map[string]any{
		"host": "127.0.0.1", "port": ln.Addr().(*stdnet.TCPAddr).Port,
		"data": strings.Repeat("x", 32<<20), "timeout": "1s", "wait": "1s",
	}))
	verr := view.AsError(err, "x")
	if err == nil || verr.Code != "net.send.write" {
		t.Fatalf("got %v, want net.send.write", err)
	}
	noanswertest.Told(t, verr.Message, ": it did not finish within 1s")
}
