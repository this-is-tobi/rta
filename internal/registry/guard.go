package registry

import (
	"context"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// CheckRequired reports the first input a request must carry and does not —
// see plugin.Missing — or nil, named the way the request's surface names it.
func CheckRequired(c plugin.Capability, req plugin.Request) *view.Error {
	if missing := plugin.Missing(c, req.Values(), req.Surface()); len(missing) > 0 {
		return plugin.MissingInput(c, missing[0], req.Surface())
	}
	return nil
}

// CheckRequest is everything GuardInputs holds a call to — what it must carry,
// then what each value declares — for a caller that has to refuse before the
// handler rather than through it: the MCP bridge, which refunds a grant's use
// for a call no handler ran.
func CheckRequest(c plugin.Capability, req plugin.Request) *view.Error {
	if verr := CheckRequired(c, req); verr != nil {
		return verr
	}
	return plugin.CheckInputs(c, req)
}

// GuardInputs is c's handler with CheckRequest in front of it, or the handler
// itself when c declares no input, since there is then nothing to carry and
// nothing to hold. The registry installs it on every capability it holds,
// which is what makes the check the host's rather than something each
// surface has to remember.
func GuardInputs(c plugin.Capability) plugin.Handler {
	run := c.Run
	if run == nil || len(c.Inputs) == 0 {
		return run
	}
	return func(ctx context.Context, req plugin.Request) (view.View, error) {
		if verr := CheckRequest(c, req); verr != nil {
			return nil, verr
		}
		return run(ctx, req)
	}
}
