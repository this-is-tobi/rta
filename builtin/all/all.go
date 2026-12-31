// Package all assembles the built-in plugins into a registry.
//
// It exists so that "which plugins ship with rta" is stated once, in a
// package that depends on nothing but the plugins themselves. internal/app
// used to own the list, which put it downstream of every renderer and made
// it unreachable from any test living inside one — so the checks that most
// want the real catalogue (does every dashboard tile name a capability that
// exists?) could only run against a hand-built stand-in that drifts.
package all

import (
	"context"
	"slices"

	rtaagent "github.com/this-is-tobi/rta/builtin/agent"
	"github.com/this-is-tobi/rta/builtin/audit"
	"github.com/this-is-tobi/rta/builtin/cert"
	"github.com/this-is-tobi/rta/builtin/codec"
	rtadebug "github.com/this-is-tobi/rta/builtin/debug"
	"github.com/this-is-tobi/rta/builtin/eol"
	rtafs "github.com/this-is-tobi/rta/builtin/fs"
	"github.com/this-is-tobi/rta/builtin/gen"
	rtagit "github.com/this-is-tobi/rta/builtin/git"
	"github.com/this-is-tobi/rta/builtin/gitignore"
	"github.com/this-is-tobi/rta/builtin/grant"
	rtahttp "github.com/this-is-tobi/rta/builtin/http"
	"github.com/this-is-tobi/rta/builtin/image"
	"github.com/this-is-tobi/rta/builtin/keys"
	"github.com/this-is-tobi/rta/builtin/kv"
	rtalock "github.com/this-is-tobi/rta/builtin/lock"
	rtanet "github.com/this-is-tobi/rta/builtin/net"
	"github.com/this-is-tobi/rta/builtin/note"
	rtaoperator "github.com/this-is-tobi/rta/builtin/operator"
	"github.com/this-is-tobi/rta/builtin/pkg"
	"github.com/this-is-tobi/rta/builtin/sys"
	rtatime "github.com/this-is-tobi/rta/builtin/time"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Registry returns every built-in plugin, registered and indexed.
//
// conf answers what the operator's configuration states for a capability —
// the app layer passes its pin-matched resolver, tests pass nil (meaning
// "nothing configured") or their own. It exists for the one built-in that
// runs *other* capabilities: the ai plugin's tool bridge hands each tool
// call the same config every surface would, and a parameter rather than
// package state is what keeps two registries in one test process apart.
// Registry is RegistryWith and no environment report, for the surfaces and
// tests that need the catalogue alone; audit.doctor says it is unwired there.
func Registry(conf func(plugin.Capability) map[string]any) (*registry.Registry, error) {
	return RegistryWith(conf, nil)
}

// RegistryWith builds the catalogue, handing report the registry it will
// describe. The report is internal/app's doctor, which reads state the
// command tree sets up at startup and so cannot be built here; passing it in
// is what makes `rta doctor` a capability rather than a command apart.
func RegistryWith(conf func(plugin.Capability) map[string]any,
	report func(context.Context, *registry.Registry) view.View,
) (*registry.Registry, error) {
	reg := registry.New()
	var doctor func(context.Context) view.View
	if report != nil {
		doctor = func(ctx context.Context) view.View { return report(ctx, reg) }
	}
	for _, p := range plugins(reg, doctor) {
		if err := reg.RegisterHeld(p); err != nil {
			return nil, err
		}
	}
	return reg, nil
}

// plugins is the catalogue, which this package's tests hold to every rule a
// declaration has (registry.Register) so that no run has to.
func plugins(reg *registry.Registry, doctor func(context.Context) view.View) []plugin.Plugin {
	return append(apart(), handed(reg, doctor)...)
}

// readTheOthers names the built-ins that handed builds.
var readTheOthers = []string{"agent", "audit", "grant"}

// ReadsTheOthers is whether the built-in of a namespace is handed the catalogue, and so
// has something to say of the plugins that are installed. A command of any other built-in
// is answered the same with none of them loaded (internal/app's pluginsReached).
func ReadsTheOthers(namespace string) bool { return slices.Contains(readTheOthers, namespace) }

// handed is the built-ins that are about the others, each given the catalogue.
func handed(reg *registry.Registry, doctor func(context.Context) view.View) []plugin.Plugin {
	return []plugin.Plugin{
		audit.Plugin(reg.Capabilities, doctor),
		// agent is the operator's window onto what AI agents did and what
		// they are asking for; grant is the standing policy beside it, and
		// is handed the catalogue so what can be granted is derived from
		// what is registered, never listed twice.
		rtaagent.Plugin(reg.Capabilities, reg.Artifact, reg.RefusedBy),
		grant.Plugin(reg.Capabilities, reg.Artifact, reg.RefusedBy),
	}
}

// apart is the built-ins that know of no plugin but themselves. **It takes no registry,
// which is what holds them to that**: a built-in that comes to need the catalogue has to
// move to handed to be given it, and is then loaded with every plugin installed.
func apart() []plugin.Plugin {
	return []plugin.Plugin{
		sys.Plugin(),
		cert.Plugin(),
		rtanet.Plugin(),
		rtahttp.Plugin(),
		eol.Plugin(),
		rtafs.Plugin(),
		rtagit.Plugin(),
		gitignore.Plugin(),
		image.Plugin(),
		note.Plugin(),
		kv.Plugin(),
		gen.Plugin(),
		codec.Plugin(),
		rtatime.Plugin(),
		rtadebug.Plugin(),
		keys.Plugin(),
		// operator is the person's other half of the same story: the identity
		// with which they manage rta servers that are not this machine.
		rtaoperator.Plugin(),
		// lock is the emergency brake beside both: freeze one principal
		// across the network surfaces now, without restarting anything.
		rtalock.Plugin(),
		pkg.Plugin(),
	}
}
