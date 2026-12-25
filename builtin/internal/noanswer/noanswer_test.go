package noanswer

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer/noanswertest"
	"github.com/this-is-tobi/rta/internal/redirect"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

func get(ctx context.Context, t *testing.T, target string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	return (&http.Client{Transport: &http.Transport{}}).Do(req) //nolint:bodyclose // the caller's
}

func TestARequestNobodyAnsweredSaysHowLongItWasGiven(t *testing.T) {
	target := noanswertest.Server(t, "")
	ctx, cancel := WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	_, err := get(ctx, t, target) //nolint:bodyclose // there is no answer
	said := Cause(ctx, "", err)
	if got := redirect.Cause(target, said).Error(); got != "no answer within 50ms" {
		t.Errorf("said %q, want the limit it was given", got)
	}
	var failed *url.Error
	if !errors.As(said, &failed) || failed.URL != target {
		t.Errorf("%#v no longer carries the address that was asked", said)
	}
	if !errors.Is(said, context.DeadlineExceeded) || !Is(said) {
		t.Errorf("%#v is no longer a deadline that passed", said)
	}
}

func TestAnAnswerThatStoppedHalfwaySaysItDidNotFinish(t *testing.T) {
	ctx, cancel := WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	resp, err := get(ctx, t, noanswertest.Server(t, "half"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, err = io.ReadAll(resp.Body)
	said := Unfinished(ctx, err)
	if said == nil || said.Error() != "it did not finish within 200ms" || !Is(said) {
		t.Errorf("said %v, want a read that did not finish", said)
	}
}

// The limit is said when it is what passed, and never for a wait something else
// ended: a caller that had less time than the capability gives, and the system,
// which gives up on a connection by a clock of its own.
func TestALimitThatDidNotPassIsNotSaid(t *testing.T) {
	parent, stop := context.WithTimeout(t.Context(), time.Millisecond)
	defer stop()
	ctx, cancel := WithTimeout(parent, time.Hour)
	defer cancel()
	<-ctx.Done()
	if got := Cause(ctx, "", ctx.Err()).Error(); got != "no answer in time" {
		t.Errorf("a caller's own deadline: %q", got)
	}
	if got := Unfinished(ctx, ctx.Err()).Error(); got != "it did not finish in time" {
		t.Errorf("a caller's own deadline: %q", got)
	}

	waiting, cancel := WithTimeout(t.Context(), time.Hour)
	defer cancel()
	if got := Cause(waiting, "", os.NewSyscallError("connect", syscall.ETIMEDOUT)).Error(); got != "no answer in time" {
		t.Errorf("the system's own limit: %q", got)
	}
}

// lagging is a context whose deadline has passed and whose own timer has not
// fired yet.
type lagging struct{ context.Context }

func (lagging) Deadline() (time.Time, bool) { return time.Now().Add(-time.Millisecond), true }

// A dial and a read are cut off by a timer of their own, set to the context's
// deadline, and it can be the first of the two to fire.
func TestADialCutOffAMomentBeforeTheContextSaysTheLimit(t *testing.T) {
	ctx, cancel := WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if got := Cause(lagging{ctx}, "", os.ErrDeadlineExceeded).Error(); got != "no answer within 20ms" {
		t.Errorf("said %q, want the limit", got)
	}
}

// Who stayed silent is said where the caller's message does not say it: the
// address a name led to, the proxy, the resolver.
func TestTheOneThatDidNotAnswerIsNamed(t *testing.T) {
	at := func(ip string, port int) net.Addr { return &net.TCPAddr{IP: net.ParseIP(ip), Port: port} }
	dial := func(ip string, port int) error {
		return &net.OpError{Op: "dial", Net: "tcp", Addr: at(ip, port), Err: os.ErrDeadlineExceeded}
	}
	lookup := &net.DNSError{Err: "i/o timeout", Name: "db.test", Server: "192.0.2.53:53", IsTimeout: true}
	for name, c := range map[string]struct {
		asked string
		err   error
		want  string
	}{
		"an address, asked as it is":      {"192.0.2.1:81", dial("192.0.2.1", 81), "no answer in time"},
		"an IPv6 address":                 {"[2001:db8::1]:81", dial("2001:db8::1", 81), "no answer in time"},
		"the address a name led to":       {"db.test:81", dial("192.0.2.1", 81), "no answer from 192.0.2.1:81 in time"},
		"the resolver, about the host":    {"db.test:81", &net.OpError{Op: "dial", Net: "tcp", Err: lookup}, "no answer from the resolver in time"},
		"the resolver, whatever the case": {"DB.test", lookup, "no answer from the resolver in time"},
		"the resolver, about another":     {"", lookup, "no answer from the resolver about db.test in time"},
		"a request's own host":            {"", &url.Error{Op: "Get", URL: "https://db.test/x", Err: lookup}, "no answer from the resolver in time"},
		"a request's own address":         {"", &url.Error{Op: "Get", URL: "https://192.0.2.1/x", Err: dial("192.0.2.1", 443)}, "no answer in time"},
		"a request's own port":            {"", &url.Error{Op: "Get", URL: "http://192.0.2.1:81/x", Err: dial("192.0.2.1", 81)}, "no answer in time"},
		"the proxy": {"", &url.Error{Op: "Get", URL: "https://db.test/x",
			Err: &net.OpError{Op: "proxyconnect", Net: "tcp", Err: dial("192.0.2.9", 3128)}}, "no answer from the proxy 192.0.2.9:3128 in time"},
		"the proxy, by no address": {"", &url.Error{Op: "Get", URL: "https://db.test/x",
			Err: &net.OpError{Op: "proxyconnect", Net: "tcp", Err: context.DeadlineExceeded}}, "no answer from the proxy in time"},
	} {
		said := Cause(t.Context(), c.asked, c.err)
		var failed *url.Error
		if errors.As(said, &failed) {
			said = failed.Err
		}
		if said.Error() != c.want {
			t.Errorf("%s: %q, want %q", name, said, c.want)
		}
	}
}

// Net/http gives a handshake ten seconds whatever the call was given, and what
// did not answer it had taken the connection.
func TestAHandshakeNobodyAnsweredIsSaidAsOne(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	client := &http.Client{Transport: &http.Transport{TLSHandshakeTimeout: 20 * time.Millisecond}}
	resp, err := client.Get("https://" + ln.Addr().String())
	if err == nil {
		resp.Body.Close()
		t.Fatal("a listener that says nothing completed a handshake")
	}
	if got := redirect.Cause("https://"+ln.Addr().String(), Cause(t.Context(), "", err)).Error(); got != "no answer to the TLS handshake in time" {
		t.Errorf("said %q", got)
	}
}

func TestAFailureThatIsNoSilenceIsLeftAsItIs(t *testing.T) {
	ctx, cancel := WithTimeout(t.Context(), time.Hour)
	defer cancel()
	for _, err := range []error{nil, io.ErrUnexpectedEOF, context.Canceled,
		&url.Error{Op: "Get", URL: "https://db.test", Err: syscall.ECONNREFUSED}} {
		if got := Cause(ctx, "", err); got != err { //nolint:errorlint // the same value, not one like it
			t.Errorf("Cause(%v) = %v", err, got)
		}
		if got := Unfinished(ctx, err); got != err { //nolint:errorlint // the same value, not one like it
			t.Errorf("Unfinished(%v) = %v", err, got)
		}
	}
}

// What a caller reads out of the failure to choose its hint is still in it.
func TestWhatFailedCanStillBeReadOutOfASilence(t *testing.T) {
	lookup := &net.DNSError{Err: "i/o timeout", Name: "db.test", IsTimeout: true}
	var found *net.DNSError
	if said := Cause(t.Context(), "", &url.Error{Op: "Get", URL: "https://db.test", Err: lookup}); !errors.As(said, &found) || found != lookup {
		t.Errorf("%#v no longer holds the lookup that failed", said)
	}
	proxied := &url.Error{Op: "Get", URL: "https://db.test",
		Err: &net.OpError{Op: "proxyconnect", Net: "tcp", Err: context.DeadlineExceeded}}
	if !plugin.AtProxy(Cause(t.Context(), "", proxied)) {
		t.Error("a request that stopped at the proxy no longer says so")
	}
}
