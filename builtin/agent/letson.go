package agent

import (
	"strings"

	"golang.org/x/term"

	rtagrant "github.com/this-is-tobi/rta/builtin/grant"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// letsOn is which of the other waiting calls go on by what an answer to r issues with it, the
// grant of a --ttl or a --role: none for an answer that issues nothing, and none where that
// would be refused, which the run says.
func letsOn(req plugin.Request, r consent.Request, catalog func() []plugin.Capability, artifact func(string) (string, bool), refused rtagrant.RefusedBy) rtagrant.GoingOn {
	role, ttl := strings.TrimSpace(req.String("role")), strings.TrimSpace(req.String("ttl"))
	switch {
	case role != "" && ttl != "":
	case role != "":
		return rtagrant.RoleWouldGoOn(roleFor(req, r), catalog, artifact, refused, r.ID)
	case ttl != "":
		if grants, _, verr := grantsFor(req, r, catalog, artifact, refused); verr == nil {
			return rtagrant.WouldGoOn(catalog, artifact, refused, r.ID, grants)
		}
	}
	return rtagrant.GoingOn{}
}

// LetsOn is letsOn for the call that req names, for the form that answers it, which has to say
// what it lets on while it is filled. A call the policy forbids is not approved, so nothing goes
// on beside it, nor does anything of this machine's by an answer to another server.
func LetsOn(req plugin.Request, catalog func() []plugin.Capability, artifact func(string) (string, bool), refused rtagrant.RefusedBy) rtagrant.GoingOn {
	r, waits := consent.Find(req.String("id"))
	if !waits || req.String("server") != "" || checkCeiling(r) != nil {
		return rtagrant.GoingOn{}
	}
	return letsOn(req, r, catalog, artifact, refused)
}

// roleFor is the request that issues the role req names to whoever asked for r.
func roleFor(req plugin.Request, r consent.Request) plugin.Request {
	return plugin.NewRequest(map[string]any{
		"role": strings.TrimSpace(req.String("role")), "agent": r.Agent, "passphrase": req.String("passphrase"),
	}, req.DryRun, req.Yes).WithSurface(req.Surface())
}

// grantsFor is the grants that --ttl issues beside a yes to r, with the note of a window cut
// short, or why none can stand for the call.
func grantsFor(req plugin.Request, r consent.Request, catalog func() []plugin.Capability, artifact func(string) (string, bool), refused rtagrant.RefusedBy) ([]grant.Grant, string, *view.Error) {
	// Measured here rather than inside rtagrant.Answer because the surface
	// is this request's fact, not the parked call's.
	//
	// Measured, never assumed. This was FromForm unconditionally once, on
	// the argument that answering a parked request is always a person —
	// but `rta agent approve` runs from any shell, and an agent that parks
	// a call through its own MCP session can answer it the same way it
	// would run `grant allow`. The assumption made this the one issuing
	// path where a self-issued grant got recorded as the *most* trusted
	// origin, while grant.allow was carefully writing `command` for the
	// identical act. Same measurement as grant.allow's, same honesty
	// clause: a pty can still fake `terminal`, and detection of the
	// ordinary case is still the point.
	from := grant.Origin(req.Surface(), term.IsTerminal(int(stdio.Real().Fd())))
	return rtagrant.Answer(req.Surface(), catalog, artifact, refused,
		rtagrant.Asked{Cap: r.Cap, Records: r.Scopes, Profile: r.Profile, Pin: r.Pin, Agent: r.Agent},
		rtagrant.Terms{TTL: strings.TrimSpace(req.String("ttl")), Note: "issued while answering request " + r.ID}, from)
}
