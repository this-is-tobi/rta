package ownlogin

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/login"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Offer is a login a call made signed out could have acted with, had the person agreed
// to it: the plugin, the program that holds one, and the server it would be for.
type Offer struct{ Plugin, Program, Server string }

// Offered is the login that would have filled a call made with in, and false for a call
// that acts with one, has a token of its own, or goes where none could be for it. Nor for
// one that For refuses the login once it is agreed to: what is read signed out would be an
// error from then on.
//
// Nothing is started to know: whether the program is signed in is known when somebody
// takes the offer (Propose), since a screen asks this of every answer it draws. That the
// program is on the machine is looked at, as an offer to act with a gh nobody has is one
// that can only end in a refusal.
func Offered(pins pluginconf.Pins, c plugin.Capability, in plugin.Inputs) (Offer, bool) {
	if in.Login.Program != "" {
		return Offer{}, false
	}
	program, server, values, ok := couldFill(pins, c, in)
	ns := plugin.Namespace(c.ID)
	if !ok || !login.Installed(ns) || login.CheckedFor(c, values) != "" {
		return Offer{}, false
	}
	return Offer{Plugin: ns, Program: program, Server: server}, true
}

// Agreement is a login as a person is asked about it: whose it is, what it may do, and
// the line of the configuration a yes writes. It holds no token, only that there was one.
type Agreement struct {
	Offer
	// Who is the account the program is signed in as, and "" where it does not say.
	Who string
	// May is what the login may do, and nothing where the program does not say.
	May []string
	// Heading is the plugin's under `logins:`, pinned to its build, and Line its servers
	// with this one on it.
	Heading string
	Line    []string
	// Already says that the line has the server, and that a yes would change nothing.
	Already bool

	origin registry.Origin
}

// Propose asks ns's program whose login it holds for server, for a question a person
// answers, and refuses where it holds none. o is the installed build of the plugin, which
// the line is pinned to. It starts the program, and what the login may do is asked of the
// server by some of them.
func Propose(ctx context.Context, cfg config.Config, ns string, o registry.Origin, server string) (Agreement, *view.Error) {
	program, _ := plugin.LoginProgram(ns)
	a := Agreement{Offer: Offer{Plugin: ns, Program: program, Server: server}, origin: o}
	var verr *view.Error
	if a.Heading, a.Line, a.Already, verr = line(cfg, ns, o, server); verr != nil {
		return a, verr
	}
	if _, verr := login.Token(ctx, ns, server); verr != nil || a.Already {
		return a, verr
	}
	a.Who, a.May = login.Who(ctx, ns, server), login.May(ctx, ns, server)
	return a, nil
}

// Agree writes the line, and is the agreement as it was written. It goes by the file as it
// is now, which the question may have stood over for a while.
func (a Agreement) Agree() (Agreement, *view.Error) {
	var verr *view.Error
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		if a.Heading, a.Line, a.Already, verr = line(cfg, a.Plugin, a.origin, a.Server); verr != nil || a.Already {
			return cfg, false
		}
		if cfg.Logins == nil {
			cfg.Logins = map[string][]string{}
		}
		cfg.Logins[a.Heading] = a.Line
		return cfg, true
	}); err != nil {
		return a, view.AsError(err, "core.config.write")
	}
	return a, verr
}

// line is what the plugin's line in cfg reads with server on it, the heading it is under,
// and whether it does already.
//
// A line of the plugin's for another build is refused and not added to: written beside
// it, the file would hold two answers to which servers were agreed to, and it was the
// other build they were agreed for.
func line(cfg config.Config, ns string, o registry.Origin, server string) (heading string, servers []string, already bool, verr *view.Error) {
	heading = headingOf(cfg, ns, o)
	for stated := range cfg.Logins {
		if config.PluginNamespace(stated) == ns && stated != heading {
			return heading, nil, false, view.Errorf("core.login.unapplied", "`logins.%s` is agreed for another build of %s", stated, ns).
				WithHint("`rta config repin --plugin " + ns + "` points it at the installed one, and `rta logout " + ns + "` takes it back")
		}
	}
	servers = cfg.Logins[heading]
	if slices.Contains(servers, server) {
		return heading, servers, true, nil
	}
	return heading, append(slices.Clone(servers), server), false, nil
}

// headingOf is the heading the installed build of ns has in cfg, or gets. A line pinned
// to a longer start of its digest is that build's, as a call takes it (pluginconf), and a
// second line beside it would be of one build twice.
func headingOf(cfg config.Config, ns string, o registry.Origin) string {
	if !o.External() {
		return ns
	}
	for _, stated := range slices.Sorted(maps.Keys(cfg.Logins)) {
		if of, pin, _ := strings.Cut(stated, "@"); of == ns && len(pin) >= registry.MinPinLen && strings.HasPrefix(o.Digest, pin) {
			return stated
		}
	}
	return ns + "@" + o.Short()
}
