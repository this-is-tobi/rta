// Package noanswer tells a connection or a request nobody answered in time from
// one that failed, for the built-ins that dial. What to do next is not the same:
// a refusal came from something that is there, and a silence is a firewall, a
// host that is down, or a deadline that was too short.
package noanswer

import (
	"context"
	"errors"
	"net"
)

// Is reports whether err is a deadline that passed before the answer came, the
// caller's own, the dialler's or the system's.
func Is(err error) bool {
	var netErr net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout()
}
