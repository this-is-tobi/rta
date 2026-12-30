package mcp

import (
	"os"
	"reflect"
	"strconv"

	"github.com/this-is-tobi/rta/internal/checkout/remotes"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// kept stands for a value that a connection takes from a store or a cluster, which nothing
// opens before somebody has said yes: where it is taken from, as the connection names it.
type kept string

// GoString tells it from a text of the same words that an agent sent, which a named string
// is not told from by %#v alone (consent.Call.Runs).
func (k kept) GoString() string { return "kept in " + strconv.Quote(string(k)) }

// runsWith is what a call of c runs with, less the inputs no agent gives or is shown
// (plugin.Field.Local), as far as it can be told with nothing fetched and nothing opened.
// gated is all of it for a call that names no connection: the caller's values, over the
// operator's configuration, over the defaults. Over those a connection has its own, which
// are laid here as they are for the run.
//
// For the person who is asked and for the record. Both were given gated, so a call through a
// connection was shown with the default of an input, or the repository of the checkout, and
// ran with the one the connection states.
//
// **Not for the gate, and not for the agent.** The gate has no use for it, since no
// connection fills what a grant or a root is checked against (plugin.ProfileFillable). And a
// name that is no connection for c gives gated back, so an answer that depended on this one
// would tell an agent which of the names it tries exist.
func (o Options) runsWith(cfg config.Config, inst profile.Installed, c plugin.Capability, name string, caller, gated map[string]any) map[string]any {
	if name == "" {
		return gated
	}
	conn, verr := profile.Lookup(cfg, c, name, inst)
	if verr != nil {
		return gated
	}
	fills := profile.Bind(name, conn, c, os.LookupEnv)
	for _, ref := range conn.SecretRefs() {
		if _, said := fills[ref.Input]; !said {
			fills[ref.Input] = kept(profile.ShownRef(ref))
		}
	}
	if conn.Tunnelled() {
		// The address of a forward, which is on no server that a checkout has a remote on.
		if server := plugin.CheckoutServerInput(c); server != "" {
			fills[server] = ""
		}
	}
	values := plugin.Resolve(c, profile.Hold(plugin.Inputs{
		Caller: caller, Profile: fills, ProfileName: name, Config: o.pluginConfig(c),
	}, conn, c, plugin.SurfaceMCP))
	ofCheckout(c, values, func(input string) bool { return caller[input] != nil || fills[input] != nil })
	return withoutLocal(c, values)
}

// ofCheckout says of the inputs in values that the checkout may fill, less the ones that
// something named, that they are not known where the server is not: which remote is on it is
// looked up once its address is read, for the run. Left as they were, they read as empty on
// the question, and the run found the repository and was refused for it (movedFrom).
func ofCheckout(c plugin.Capability, values map[string]any, named func(input string) bool) {
	server, unread := values[plugin.CheckoutServerInput(c)].(kept)
	if !unread || len(remotes.Known()) == 0 {
		return
	}
	for _, f := range c.Inputs {
		if !plugin.CheckoutFills(c, f) || named(f.Name) {
			continue
		}
		from := "what the checkout has on the server in " + string(server)
		if otherwise, _ := values[f.Name].(string); otherwise != "" {
			from += ", or " + otherwise
		}
		values[f.Name] = kept(from)
	}
}

// withoutLocal is values with the inputs of c left out that no agent gives or is shown.
func withoutLocal(c plugin.Capability, values map[string]any) map[string]any {
	for _, f := range c.Inputs {
		if f.Local {
			delete(values, f.Name)
		}
	}
	return values
}

// movedFrom is an input of c that ran holds otherwise than asked, "" for none: asked is what
// a person said yes to (runsWith), and ran what the call is about to run with.
//
// Asked of every approved call, whatever is thought to be able to change in between: what a
// person was shown and what runs are worked out in two places, minutes apart, and an answer
// is worth what the two have in common.
func movedFrom(c plugin.Capability, asked, ran map[string]any) string {
	for _, f := range c.Inputs {
		if _, unread := asked[f.Name].(kept); unread {
			continue
		}
		if !reflect.DeepEqual(asked[f.Name], ran[f.Name]) {
			return f.Name
		}
	}
	return ""
}
