package mcp

import (
	"fmt"
	"time"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// gateAgain is the grant gate for a call that waits for an answer, asked again as the grants
// change (consent.Gate).
//
// **The same question as when the call was refused**: the same capability and arguments, for
// the same agent, on the connection it was refused about. What a person read is what goes
// on. A grant for another record, profile or agent does not cover it, nor one on the
// connection the profile leads to since an edit, which the question did not name. What is
// read anew is what a grant is judged by at the time of any call: the plugin's build, the
// environment that is switched on, the hour.
type gateAgain struct {
	c      plugin.Capability
	values map[string]any
	by     grant.Caller
	opts   Options
	// credential is whose lock would stop the call, beside the agent's.
	credential string
	// seen is what the grants and the environment were when the gate last said that no
	// grant covers the call, empty before it was asked.
	seen string
	// busy is whether the grants were in use when the gate was last asked, so that it said
	// nothing of the call.
	busy bool

	// let is whether a grant let the call through, with what gives its use back and the
	// grants it is by.
	let      bool
	release  func()
	covering []grant.Grant
}

// Moved is whether a grant may cover the call now. The environment is part of it, since a
// grant covers nothing in the one that is switched off, and `rta use` writes no grant.
//
// While the grants are in use it says no: Open would not wait for them, and the queue would be
// taken from whoever answers a call for nothing.
func (g *gateAgain) Moved() bool {
	return (g.seen == "" || g.seen != g.stamp()) && !g.barred() && (!g.busy || grant.Unlocked())
}

func (g *gateAgain) stamp() string { return grant.Stamp() + " " + g.opts.active() }

// barred is whether something other than a grant holds the call back, which no grant is to
// be honoured past and none is spent for: a lock on the agent or its credential, and a guard
// that is not the one this server started under. Not remembered as an answer of the gate, so
// that a grant issued under a lock counts once the lock is lifted.
func (g *gateAgain) barred() bool {
	return g.opts.frozen(g.credential) != nil || g.opts.guardPin.Check() != nil
}

// Open asks the gate, and takes a use as every call does.
//
// Only that nothing covers the call is remembered. A grant that is out of pace covers it a
// minute from now with nothing written, and a file that could not be read is read again, as
// is one that was in use.
func (g *gateAgain) Open() (refund func(), open bool) {
	if g.barred() {
		return nil, false
	}
	// Before the gate reads the grants: what changes while it does is asked about again.
	stamp := g.stamp()
	by := g.by
	by.Digest, by.Active = g.opts.artifact(grant.Namespace(g.c.ID)), g.opts.active()
	release, covering, verr := grant.ReserveAtOnce(g.c, g.values, by)
	g.busy = verr != nil && verr.Code == "core.grant.lock"
	if verr != nil {
		if verr.Code == "core.grant.required" {
			g.seen = stamp
		}
		return nil, false
	}
	g.release, g.covering = release, covering
	return release, true
}

// grantWords is which grants let a call through, for the record: what each is on, and when it
// was issued, which is how the one a person has in mind is told from an older one.
func grantWords(covering []grant.Grant) string {
	names := make([]string, len(covering))
	for i, g := range covering {
		name := "the grant on " + g.Target
		if g.Scope != "" {
			name += " " + textclean.Record(g.Scope)
		}
		if g.Profile != "" {
			name += " through " + textclean.Name(g.Profile)
		}
		names[i] = fmt.Sprintf("%s issued at %s", name, g.Issued.UTC().Truncate(time.Second).Format(time.RFC3339))
	}
	if len(names) == 0 {
		return "a grant"
	}
	return format.And(names)
}
