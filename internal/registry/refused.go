package registry

import (
	"fmt"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Declared is every capability of a plugin, the ones this rta runs and then the
// ones it refuses: what a question about the plugin is asked of, where one about
// what can be called is asked of running alone. Whether an index told the truth
// about the artifact is such a question, and so is whether anything in the plugin
// reads what the operator wrote for it.
//
// A refused capability is only held to the rules about its ID and its summary, so
// the rest of what it declares is compared and never printed.
func Declared(running []plugin.Capability, refused []Refused) []plugin.Capability {
	out := make([]plugin.Capability, 0, len(running)+len(refused))
	out = append(out, running...)
	for _, f := range refused {
		out = append(out, f.Capability)
	}
	return out
}

// CodeRefused is the refusal of a capability this rta cannot run as declared.
const CodeRefused = "plugin.declaration.unknown"

// Refused is a capability a loaded plugin declares and this rta will not run,
// because its declaration says something that was added to the contract after
// this rta was built: a restriction or a value one is given, a safety class, the
// type of an input.
//
// **It is kept beside the capabilities and never among them.** Every surface
// reads what it offers off the registry, so a capability that is not in it has
// no command, no tile, no tool and no handler, on the surfaces there are and on
// the next one. Marked instead, it would be held back by whoever remembered the
// mark, and what it would run without is the restriction its author relies on.
// A surface that says what is installed reads this list for the rest.
type Refused struct {
	// Capability is the declaration as far as this rta reads it, with no
	// handler.
	Capability plugin.Capability
	// Unknown is what it declares that this rta does not know, each as a
	// sentence names it after "it declares" (wire.CapabilityFromProto).
	Unknown []string
}

// Why is what this rta does not know of the capability, as a sentence says it.
func (f Refused) Why() string { return "it " + f.Declares() }

// Declares is Why for a sentence that has named the capability already.
func (f Refused) Declares() string {
	// Each name is bounded where it is read; how many there are is bounded here,
	// where they become one sentence, since the plugin is who wrote the list.
	const most = 3
	named := f.Unknown
	if len(named) > most {
		named = append(slices.Clone(named[:most]), fmt.Sprintf("%d more", len(f.Unknown)-most))
	}
	return "declares " + format.And(named) + ", which this rta does not know"
}

// Refusal is what every surface answers a call of the capability with.
func (f Refused) Refusal() *view.Error {
	return view.Errorf(CodeRefused, "%s is refused: %s", f.Capability.ID, f.Why()).WithHint(UpgradeHint)
}

// UpgradeHint is the way out of a declaration this rta cannot read.
const UpgradeHint = "a newer rta reads it — upgrade rta"

// Refused lists the capabilities the loaded plugins declare and this rta will
// not run, sorted by ID.
func (r *Registry) Refused() []Refused {
	out := make([]Refused, 0, len(r.refused))
	for _, f := range r.refused {
		out = append(out, f)
	}
	inorder.By(out, func(a, b Refused) int { return strings.Compare(a.Capability.ID, b.Capability.ID) })
	return out
}

// RefusedBy is Refused for one plugin.
func (r *Registry) RefusedBy(namespace string) []Refused {
	return slices.DeleteFunc(r.Refused(), func(f Refused) bool {
		return plugin.Namespace(f.Capability.ID) != namespace
	})
}

// DeclaredBy is Declared for one registered plugin.
func (r *Registry) DeclaredBy(namespace string) []plugin.Capability {
	return Declared(r.plugins[namespace].Capabilities, r.RefusedBy(namespace))
}

// RefusedCapability returns the refused capability with the given ID, for a
// surface asked for one that is not among the capabilities.
func (r *Registry) RefusedCapability(id string) (Refused, bool) {
	f, ok := r.refused[id]
	return f, ok
}
