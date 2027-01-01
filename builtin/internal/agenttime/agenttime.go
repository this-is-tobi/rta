// Package agenttime is the end a call of an agent has of its own.
//
// A person at a terminal waits for a long read or stops it, and theirs goes on for as long as
// they let it. An agent's runs on with nobody to see it, for as long as what is at the path
// takes, and what is there may be of its author's making: a file is as long as its directory
// says, whatever was written of it, and a repository of a few kilobytes describes any number
// of large objects. So what reads in proportion to either gives an agent's call an end, and
// refuses it past that, since a part of the answer reads as the whole.
package agenttime

import (
	"context"
	"errors"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Limit is how long that is. Half a minute, since many clients wait one for an answer.
const Limit = 30 * time.Second

// errOver is why a context Within made has ended, where the caller did not end it.
var errOver = errors.New("an agent's call reads no longer than this")

// Within is ctx, with an end after limit for the call of an agent.
func Within(ctx context.Context, req plugin.Request, limit time.Duration) (context.Context, context.CancelFunc) {
	if req.Surface() != plugin.SurfaceMCP {
		return ctx, func() {}
	}
	return context.WithTimeoutCause(ctx, limit, errOver)
}

// Over reports whether ctx ended for the limit Within gave it, and not because the caller
// stopped waiting or had less time itself.
func Over(ctx context.Context) bool { return errors.Is(context.Cause(ctx), errOver) }
