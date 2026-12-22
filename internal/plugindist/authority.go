package plugindist

import (
	"slices"
	"sort"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// declChange is one line of the declaration diff together with whether that
// line hands the plugin more than it had.
//
// The two travel together because they are one judgement made in one place.
// A bulk upgrade decides whether to land bytes on the strength of this, and
// the alternative — rendering the lines and matching on their text later —
// would re-derive the judgement from prose, wrongly the first time a line's
// wording changes and silently, in the direction of landing.
type declChange struct {
	line string
	// widens is "the operator would be agreeing to something they have not
	// agreed to", not "this changed". Most of the diff is news.
	widens bool
}

// declarationDiff lists what changed between two declarations, in the
// dimensions an authorization hangs off: each capability's safety class and
// grant, whether it reveals a value a masked view withholds, who it is offered
// to (an agent at all, a remote caller), what it declares that this rta does not
// know and refuses it for, the credential locations the plugin asks to read, and
// the programs it says it runs. A capability changing safety class, or a
// destructive one appearing, is the supply-chain event that matters — and
// precisely what a signature does not tell you.
func declarationDiff(old, next declaration) []string {
	changes := declarationChanges(old, next)
	lines := make([]string, len(changes))
	for i, c := range changes {
		lines[i] = c.line
	}
	return lines
}

// widenings is the half of the diff a gate can act on: the changes that would
// hand the plugin authority the operator has not weighed.
func widenings(old, next declaration) []string {
	var lines []string
	for _, c := range declarationChanges(old, next) {
		if c.widens {
			lines = append(lines, c.line)
		}
	}
	return lines
}

// revealsText is how the diff says a capability's answer is the value a
// masked view elsewhere withholds (plugin.Capability.Reveals).
const revealsText = "reveals a masked value"

func declarationChanges(old, next declaration) []declChange {
	was := map[string]plugin.Capability{}
	for _, c := range old.whole().Capabilities {
		was[c.ID] = c
	}
	wasUnknown, isUnknown := old.unknowns(), next.unknowns()
	var caps []declChange
	for _, c := range next.whole().Capabilities {
		prev, existed := was[c.ID]
		if !existed {
			line := "+ " + c.ID + "  " + classText(c.Safety)
			if c.NeedsGrant {
				line += ", needs a grant"
			}
			if c.Reveals {
				line += ", " + revealsText
			}
			// A new read capability behind no grant is the ordinary way a
			// plugin grows, and a gate that stopped for it would be a gate
			// operators route around — which costs more than it buys, because
			// the flag they reach for turns off the destructive case too.
			// Everything else new is authority that did not exist when they
			// last looked.
			caps = append(caps, declChange{line, c.Safety != plugin.Read || c.NeedsGrant || c.Reveals})
			continue
		}
		if prev.Safety != c.Safety {
			caps = append(caps, declChange{
				line:   "! " + c.ID + "  " + classText(prev.Safety) + " → " + classText(c.Safety),
				widens: harmRank(c.Safety) > harmRank(prev.Safety)})
		}
		caps = append(caps, unknownChanges(c.ID, wasUnknown[c.ID], isUnknown[c.ID])...)
		if !prev.NeedsGrant && c.NeedsGrant {
			caps = append(caps, declChange{line: "! " + c.ID + "  now needs a grant"})
		}
		if prev.NeedsGrant && !c.NeedsGrant {
			// The same event as a capability appearing, reached from the other
			// side: what stood between the plugin and the operation is gone,
			// and nothing will ask the operator again.
			caps = append(caps, declChange{"! " + c.ID + "  no longer needs a grant", true})
		} else if grant.Required(prev, "") && !grant.Required(c, "") {
			// The same gate taken away without touching the flag. Every class
			// above read needs a grant whether or not it says so (grant.Required),
			// so a destructive capability declared read again, with no flag, is
			// callable by any agent with nothing asked — and the safety line
			// above calls that a fall, which it is in harm and is not in who
			// may call it.
			caps = append(caps, declChange{"! " + c.ID + "  no longer needs a grant", true})
		}
		// What a capability says its answer is is what the operator reads in a
		// consent and what the host tells a caller about the call, so a plugin
		// that starts saying the answer is a masked value has put the value
		// into somebody's context under an id they approved as something
		// else, and one that stops saying it has taken the warning off a call
		// that still returns it. Both are a decision, in the direction of
		// the gate, not news.
		if !prev.Reveals && c.Reveals {
			caps = append(caps, declChange{"! " + c.ID + "  now " + revealsText, true})
		}
		if prev.Reveals && !c.Reveals {
			caps = append(caps, declChange{"! " + c.ID + "  no longer declares that it " + revealsText, true})
		}
		// Who a capability is offered to is authority as much as its class.
		// HumanOnly is stronger than a grant — a call no agent may make at
		// all — so dropping it puts a tool in front of every agent that was
		// never one, under an id the operator approved as the person's own;
		// pg.restore going from destructive and HumanOnly to read printed
		// only "destructive → read", a fall, and landed in a sweep. Dropping
		// HostSpecific offers a capability to a remote, HTTP-transport
		// caller, which is growth when something stood in front of it there
		// (a grant, or a value it reveals) and news when it is an open read.
		if prev.HumanOnly && !c.HumanOnly {
			caps = append(caps, declChange{"! " + c.ID + "  now offered to agents", true})
		}
		if !prev.HumanOnly && c.HumanOnly {
			caps = append(caps, declChange{line: "! " + c.ID + "  no longer offered to agents"})
		}
		if prev.HostSpecific && !c.HostSpecific {
			caps = append(caps, declChange{"! " + c.ID + "  now offered to remote callers",
				grant.Required(c, "") || c.Reveals})
		}
		if !prev.HostSpecific && c.HostSpecific {
			caps = append(caps, declChange{line: "! " + c.ID + "  no longer offered to remote callers"})
		}
		delete(was, c.ID)
	}
	// Whatever is left in was is a capability the new declaration dropped.
	removed := make([]declChange, 0, len(was))
	for id := range was {
		removed = append(removed, declChange{line: "- " + id})
	}

	had := map[plugin.Need]bool{}
	for _, n := range old.Needs {
		had[n] = true
	}
	var needs []declChange
	for _, n := range next.Needs {
		if had[n] {
			delete(had, n)
			continue
		}
		// Never silently granted — allow binds to the digest, so an upgrade
		// drops every allow the old artifact had. It is still growth: the
		// plugin now asks for a credential location nobody weighed, and the
		// operator meets that as a prompt they did not expect or as a failure
		// in the middle of an operation.
		needs = append(needs, declChange{"+ asks to read " + string(n), true})
	}
	for n := range had {
		removed = append(removed, declChange{line: "- asks to read " + string(n)})
	}

	ran := map[string]bool{}
	for _, r := range old.whole().Runs {
		ran[r.Name] = true
	}
	var runs []declChange
	for _, r := range next.whole().Runs {
		if ran[r.Name] {
			delete(ran, r.Name)
			continue
		}
		// Listed, never held. A declared program is a statement and not a
		// permission (plugin.Plugin.Runs): the old artifact could already
		// start it, undeclared, so holding the upgrade for it would gate the
		// honesty and not the authority.
		runs = append(runs, declChange{line: "+ runs " + r.Name})
	}
	for name := range ran {
		removed = append(removed, declChange{line: "- runs " + name})
	}

	// Capabilities, then needs, then programs, then everything that went
	// away — grouped rather than sorted as one list so the axis an operator
	// is scanning for stays together, and removals last because they are the
	// only lines that never need a decision.
	sortChanges(caps)
	sortChanges(needs)
	sortChanges(runs)
	sortChanges(removed)
	return slices.Concat(caps, needs, runs, removed)
}

// unknownChanges is what became of the part of a capability's declaration that this
// rta does not know, and so of whether it runs here at all (registry.Refused).
//
// **What it no longer says is growth**, even when nothing else about it moved. An
// unknown restriction is the strongest there is on this rta: the capability is
// refused to everybody. A build that leaves it out is a build in which an agent
// calls what it could not, and the rest of the two declarations can be word for
// word the same, so without this line the receipt called them unchanged and a
// sweep landed it. It is growth as well when something else still has the
// capability refused, since the rta that reads the rest will run it under one
// restriction less, and nobody is asked again on that day.
//
// **And so is what it says differently under a name it keeps.** One person where it
// asked for three is a looser restriction of the same name, and this rta can read
// neither, so it cannot tell that from the reverse. It can tell that they differ
// (differs), and the two are weighed by whoever can read the plugin's own notes.
//
// What it says now and did not is a restriction gained. Listed, since a capability
// somebody ran stops running, and nothing to agree to.
func unknownChanges(id string, was, is unknown) []declChange {
	without := func(from, other []string) []string {
		return slices.DeleteFunc(slices.Clone(from), func(name string) bool { return slices.Contains(other, name) })
	}
	var out []declChange
	lost := without(was.names, is.names)
	if len(lost) > 0 {
		line := "! " + id + "  no longer " + registry.Refused{Unknown: lost}.Declares()
		if len(is.names) == 0 {
			line += "; runs, where it was refused"
		}
		out = append(out, declChange{line, true})
	}
	if kept := without(was.names, lost); len(kept) > 0 && differs(was.later, is.later, len(lost) > 0) {
		out = append(out, declChange{"! " + id + "  still " + registry.Refused{Unknown: kept}.Declares() +
			"; what this rta cannot read of it has changed, so it may restrict less", true})
	}
	if gained := without(is.names, was.names); len(gained) > 0 {
		line := "! " + id + "  now " + registry.Refused{Unknown: gained}.Declares()
		if len(was.names) == 0 {
			line += "; refused, where it ran"
		}
		out = append(out, declChange{line: line})
	}
	return out
}

// differs reports whether something said in was is not said the same way in is.
//
// What only is says is not asked about. It belongs to a restriction the new build
// names and the old did not, which has a line of its own, or it is a thing no name
// was given for, which restricts nothing. What only was said is the same the other
// way round when some name was lost with it; with none lost, it is a restriction that
// is still there and no longer everywhere it was.
func differs(was, is map[string][]string, someLost bool) bool {
	for at, said := range was {
		now, still := is[at]
		if still && !slices.Equal(said, now) || !still && !someLost {
			return true
		}
	}
	return false
}

// classText is a safety class as the diff prints it. A blank one is a class added
// to the contract after this rta was built (registry.Refused).
func classText(s plugin.Safety) string {
	if s == "" {
		return "a class this rta does not know"
	}
	return string(s)
}

func sortChanges(cs []declChange) {
	sort.Slice(cs, func(i, j int) bool { return cs[i].line < cs[j].line })
}

// harmRank orders a safety class by how much harm it admits, reusing
// plugin.Safeties' own ordering rather than restating it. An unrecognised
// class ranks below every real one, so a change into a known class reads as
// growth — the safe direction for a value that should not exist.
func harmRank(s plugin.Safety) int { return slices.Index(plugin.Safeties(), s) }
