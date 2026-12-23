package toolcall

import (
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Need is what an agent needs before it can call a capability.
type Need int

const (
	// NeedsNothing is a capability an agent can call at once.
	NeedsNothing Need = iota
	// NeedsGrant is one it can call once a person has issued a grant for it.
	NeedsGrant
	// NeedsProfileGrant is one whose every call has to name a connection, so it takes a
	// grant that names the same one. A grant for the capability alone covers none of them.
	NeedsProfileGrant
	// NeverAgents is one no agent can call, whatever it is given.
	NeverAgents
)

// NeedOf is what an agent needs for c where the operator has profiles for its
// namespace: the answer of the rules a call is judged by, given before there is a call,
// for whoever has to say it of a capability — the TUI's catalogue, the report an author
// reads of their plugin.
//
// A capability that asks for something only the person at the terminal can give is
// offered to an agent and refuses every call (plugin.Capability.OperatorOnlyInput), so
// it is no more an agent's than one marked HumanOnly.
//
// **The gate does not ask this, and asks the same two rules.** It judges a call and not
// a capability: which connection the call names is an answer it has and this does not,
// and it is checked, refused and recorded at two places with others between them. So the
// rules are shared, TakesProfile and grant.Required, and a server's own refusals are
// what this is tested against.
func NeedOf(c plugin.Capability, profiles []string) Need {
	if _, onlyByHand := c.OperatorOnlyInput(); c.HumanOnly || onlyByHand {
		return NeverAgents
	}
	switch {
	case TakesProfile(c, profiles):
		return NeedsProfileGrant
	case grant.Required(c, ""):
		return NeedsGrant
	}
	return NeedsNothing
}
