// Package noanswer tells a connection or a request nobody answered in time from
// one that failed, and says it, for the built-ins that dial. What to do next is
// not the same: a refusal came from something that is there, and a silence is a
// firewall, a host that is down, or a deadline that was too short.
package noanswer

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Is reports whether err is a deadline that passed before the answer came, the
// caller's own, the dialler's or the system's.
func Is(err error) bool {
	var netErr net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout()
}

// late is a wait that ended with nothing to show for it, and how long it was
// given. It wraps what Go said, which the callers choose their hints by.
type late struct {
	what  string
	limit time.Duration
	err   error
}

func (l late) Error() string {
	if l.limit <= 0 {
		return l.what + " in time"
	}
	return l.what + " within " + format.FormatDuration(l.limit)
}

func (l late) Unwrap() error { return l.err }

// Timeout keeps a *url.Error around a late one a timeout: it asks what it wraps
// for this method, and looks no further in.
func (late) Timeout() bool { return true }

// WithTimeout is context.WithTimeout for a wait Cause or Unfinished is asked
// about. The deadline a context keeps does not say how long was given, nor
// whose it is: a caller with less time than limit ends the wait first, and
// saying that nobody answered within limit then would be false.
func WithTimeout(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, limit, late{"no answer", limit, context.DeadlineExceeded})
}

// passed is the limit WithTimeout gave ctx, when that is what ended the wait,
// and nothing otherwise.
//
// A dial and a read are cut off by a timer of their own set to the same moment,
// and theirs can fire first. The context is an instant behind then, so it is
// waited for; asked too soon it had not passed, and the limit went unsaid.
func passed(ctx context.Context) time.Duration {
	if end, ok := ctx.Deadline(); ok && !time.Now().Before(end) {
		<-ctx.Done()
	}
	var ended late
	if errors.As(context.Cause(ctx), &ended) {
		return ended.limit
	}
	return 0
}

// Cause is err said as what it means to whoever asked, "no answer within 2s",
// when it is a wait that ran out, and err itself when it is anything else. Go
// says "context deadline exceeded" for one, "i/o timeout" for the next, and for
// a third a sentence with the names of its own options in it.
//
// asked is the host, or the host and port, the caller's message already names,
// so that they are not said twice. It is empty for a request, whose error says
// what it asked: that one comes back as the *url.Error it is, for
// redirect.Cause to read.
func Cause(ctx context.Context, asked string, err error) error {
	if !Is(err) {
		return err
	}
	var failed *url.Error
	if errors.As(err, &failed) && failed.Err != nil {
		said := late{"no answer" + silentOne(hostPort(failed.URL), failed.Err), passed(ctx), failed.Err}
		return &url.Error{Op: failed.Op, URL: failed.URL, Err: said}
	}
	return late{"no answer" + silentOne(asked, err), passed(ctx), err}
}

// Unfinished is Cause for what had begun when the time ran out: an answer whose
// body stopped coming, which is not one nobody gave.
func Unfinished(ctx context.Context, err error) error {
	if !Is(err) {
		return err
	}
	return late{"it did not finish", passed(ctx), err}
}

// silentOne is who did not answer, where that is not what the reader was told
// was asked: the resolver, the proxy on the way, or the address a name led to,
// which is the wrong one when a record is stale.
func silentOne(asked string, err error) string {
	var lookup *net.DNSError
	if errors.As(err, &lookup) {
		if host, _, splitErr := net.SplitHostPort(asked); splitErr == nil {
			asked = host
		}
		if strings.EqualFold(strings.TrimSuffix(asked, "."), strings.TrimSuffix(lookup.Name, ".")) {
			return " from the resolver"
		}
		return " from the resolver about " + lookup.Name
	}
	// net/http gives a handshake a limit of its own and types the failure as
	// nothing but a timeout.
	if strings.HasSuffix(err.Error(), "TLS handshake timeout") {
		return " to the TLS handshake"
	}
	who := ""
	if plugin.AtProxy(err) {
		who = "the proxy"
	}
	if at := dialled(err); at != "" && at != asked {
		who = strings.TrimSpace(who + " " + at)
	}
	if who == "" {
		return ""
	}
	return " from " + who
}

// dialled is the address err says was being connected to, or "". The error of a
// proxy that was not reached is around the one that names it.
func dialled(err error) string {
	var op *net.OpError
	for errors.As(err, &op) {
		if op.Op == "dial" && op.Addr != nil {
			return op.Addr.String()
		}
		err = op.Err
	}
	return ""
}

// hostPort is the host and port a request for rawURL is made to.
func hostPort(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	port := u.Port()
	switch {
	case port != "":
	case u.Scheme == "http":
		port = "80"
	default:
		port = "443"
	}
	return net.JoinHostPort(u.Hostname(), port)
}
