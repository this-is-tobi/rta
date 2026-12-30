// Package ownlogin gives a call a person makes the login they agreed rta acts with
// for it: the `logins:` block, which `rta login` writes.
//
// **A person's, and never an agent's.** The command line and the TUI call Add where
// they put a call together, and nothing else does. internal/mcp must not be able to:
// it does not import this package, at any distance, and a test there says so. A block
// that said "my calls act as me" and reached a tool an agent calls would be a
// credential nobody granted. What an agent acts with is a profile a person wrote and
// a grant that names it.
package ownlogin

import (
	"context"
	"slices"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/login"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Agreed is the login a call would act with: the program that holds it and the server
// it is for. The zero value is a call that acts with none.
type Agreed struct{ Program, Server string }

// Add is in with the login the person agreed to, asked of its program for this call,
// and in as it came for a call that acts with none.
//
// **Refused where the login was agreed and cannot be had.** Made signed out instead,
// the call answers with what the public sees, and somebody reading the list of their
// repositories would find half of it and no word of why.
//
// load is called only for a call a login could fill, which is a call of two plugins.
func Add(ctx context.Context, load func() (config.Config, error), pins pluginconf.Pins,
	c plugin.Capability, in plugin.Inputs,
) (plugin.Inputs, *view.Error) {
	agreed, verr := For(load, pins, c, in)
	if verr != nil || agreed.Program == "" {
		return in, verr
	}
	ns := plugin.Namespace(c.ID)
	token, verr := login.Token(ctx, ns, agreed.Server)
	if verr != nil && verr.Code == login.CodeCancelled {
		return in, verr
	}
	if verr != nil {
		back := "`rta logout " + ns + "` takes the login back, and " + ns + " is read signed out"
		if verr.Hint != "" {
			back = verr.Hint + "; " + back
		}
		return in, verr.WithHint(back)
	}
	in.Login = plugin.Login{Program: agreed.Program, Token: token}
	return in, nil
}

// For is which login a call would act with, without asking for it.
//
// The order is the point. Whether anything over the login answers the input already;
// then the address the call goes to once every layer has had its say; then whether
// that address's server is one the person agreed to. So an address typed over the
// configured one is held to the list as the configured one is, and one with no server
// a login could be for is a call made as it always was, signed out.
func For(load func() (config.Config, error), pins pluginconf.Pins, c plugin.Capability, in plugin.Inputs,
) (Agreed, *view.Error) {
	program, server, values, ok := couldFill(pins, c, in)
	if !ok {
		return Agreed{}, nil
	}
	ns := plugin.Namespace(c.ID)
	cfg, err := load()
	if err != nil {
		// Whether a login was agreed for this server is in the file, so it is not known,
		// and signed out is an answer for a person who agreed to none.
		return Agreed{}, view.Errorf("core.login.config",
			"your config does not read, so rta cannot tell whether you agreed to a login for %s, and does not call it signed out: %s",
			server, view.AsError(err, "core.login.config").Message).WithHint("`rta config check` says what is wrong in the file")
	}
	if len(cfg.Logins) == 0 {
		return Agreed{}, nil
	}
	logins, _ := pluginconf.ResolveLogins(cfg, pins)
	if p, withheld := logins.Withheld(ns, server); withheld {
		return Agreed{}, view.Errorf("core.login.unapplied",
			"rta did not apply `%s` (%s), and does not call %s signed out in place of the login you agreed to",
			p.Heading(), p.Reason, server).WithHint(p.Hint)
	}
	if !slices.Contains(logins.Agreed(ns), server) {
		return Agreed{}, nil
	}
	if other := login.CheckedFor(c, values); other != "" {
		return Agreed{}, view.Errorf("core.login.servername",
			"you agreed to %s's login for %s, and the certificate of this call is checked for %q", program, server, textclean.Address(other)).
			WithHint("leave `tls-server-name` out, or name the server the login is for in the address")
	}
	return Agreed{Program: program, Server: server}, nil
}

// couldFill is the login that could fill a call, whether or not anybody agreed to it: the
// program that holds it, the server the call goes to, and the values the call would have.
// False where something over the login answers its input, and where the call's server is
// none a login could be for.
func couldFill(pins pluginconf.Pins, c plugin.Capability, in plugin.Inputs) (program, server string, values map[string]any, ok bool) {
	ns := plugin.Namespace(c.ID)
	program, input := plugin.LoginProgram(ns)
	if program == "" || pins == nil {
		return "", "", nil, false
	}
	in.Login = plugin.Login{Program: program}
	values = plugin.Resolve(c, in)
	if plugin.Sources(c, in)[input].Layer != plugin.LayerLogin {
		return "", "", nil, false
	}
	// A build of `rta plugin dev` is what nobody has agreed anything about, whether
	// or not an installed copy was displaced for it (plugin.Inputs.HoldAmbient).
	if o, known := pins.Origin(ns); !known || o.Dev {
		return "", "", nil, false
	}
	server, ok = login.ServerOf(c, values)
	return program, server, values, ok
}
