package git

import (
	"context"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/agenttime"
	"github.com/this-is-tobi/rta/builtin/internal/turn"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// callTime is how long one call of an agent reads a repository for. A status, a log, a blame
// and the lines of a diff have less time than this for their own part, and say what they make
// of it; this is for all a call does. A variable so a test can lower it.
var callTime = agenttime.Limit

// turnTime is how long one waits to begin.
const turnTime = agenttime.Limit

// agentsReading is the calls of agents that read a repository now.
//
// An agent may send dozens of calls at once, and what one may hold, a few hundred megabytes
// for the diff of the largest files that are read, is not what dozens may. The ones past four
// wait until one is done, and no longer than turnTime: behind the dozens of one agent
// the single call of another is told so, and can come again, where it would have waited for
// all of them. A person makes the calls a person makes, and waits for none.
var agentsReading = turn.Of(4)

// inTime is c, refused where its call was over before its answer was whole.
//
// **No object is read for a call that is over (onDisk.find), and much here reads on past one
// it cannot read**: a branch is listed without how far it is from its upstream, an overview
// without the last commit, a diff without a file. That is right for an object that is lost, and
// said of each. Of a call that ran out it would be a history that is shorter or a tree that is
// cleaner than the one there, so it is asked here, for all of them, once nothing more is read.
func inTime(c plugin.Capability) plugin.Capability {
	run := c.Run
	c.Run = func(ctx context.Context, req plugin.Request) (view.View, error) {
		if req.Surface() == plugin.SurfaceMCP {
			waiting, stop := agenttime.Within(ctx, req, turnTime)
			done, err := agentsReading.Take(waiting)
			stop()
			switch {
			case err != nil && agenttime.Over(waiting):
				return nil, view.Errorf("git.repository.busy", "%s waited %v for its turn: other calls are reading repositories, and %d may at a time",
					req.Surface().CapabilityName(c.ID), turnTime, cap(agentsReading)).
					WithHint("call it again once the ones before it have answered, and fewer of them at a time")
			case err != nil:
				return nil, givenUp(c.ID)
			}
			defer done()
		}
		// From here on: a call is not refused for the time the ones ahead of it took.
		ctx, stop := agenttime.Within(ctx, req, callTime)
		defer stop()
		v, err := run(ctx, req)
		switch {
		case agenttime.Over(ctx):
			return nil, view.Errorf("git.repository.timeout", "%s takes longer to read this repository than the %v one call spends on it",
				req.Surface().CapabilityName(c.ID), callTime).
				WithHint(plugin.AskOperator(strings.ReplaceAll(c.ID, ".", " ")) + " on it, which has no such limit").WithInput("path")
		case ctx.Err() != nil:
			return nil, givenUp(c.ID)
		}
		return v, err
	}
	return c
}

// givenUp is the refusal of a call of the capability id that nobody waits for any more.
func givenUp(id string) *view.Error {
	return view.Errorf(id+".cancelled", "the reading of this repository was interrupted")
}
