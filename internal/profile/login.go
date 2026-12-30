package profile

import (
	"context"
	"fmt"
	"maps"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/login"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// refSources is how a reference is written, for a refusal of one that names none.
const refSources = "`kv:<entry>`, `kube:<secret>/<key>`, or `login:gh` for github and `login:glab` for gitlab"

// loginRefusal is why a `login:` reference of a connection could never be read, and
// what to write in its place, both "" for one that can. It names no address and no
// value: the first is on the line the hint names, and the second may be the credential.
//
// An address the connection does not state is not held to anything here: the plugin's
// configuration or its own default answers for it, which WithLogin reads for the call.
func loginRefusal(conn config.Connection, ns string, ref config.SecretRef, caps []plugin.Capability) (reason, hint string) {
	program, input := plugin.LoginProgram(ns)
	says := fmt.Sprintf("`secrets: %s` names %s's login", ref.Input, ref.Ref)
	switch {
	case program == "":
		return says + ", and " + ns + " is not a plugin rta knows a login for",
			"use `kv:<entry>` for a credential of " + ns + "'s own"
	case ref.Ref != program:
		return says + ", and the login of " + ns + " is " + program + "'s", "write it as `login:" + program + "`"
	case ref.Input != input:
		return says + ", which is a value for `" + input + "`", "map it onto `" + input + "`"
	case conn.Tunnelled():
		return says + ", and a login is for one server, which the forward `" + conn.TunnelKey() + ":` opens hides",
			"remove the mapping, or remove `" + conn.TunnelKey() + ":` to connect directly"
	}
	for _, c := range caps {
		for _, f := range c.Inputs {
			stated, said := conn.Set[f.Config]
			if f.Endpoint != plugin.EndpointURL || f.Config == "" || !said {
				continue
			}
			address, _ := stated.(string)
			if _, ok := login.Server(ns, address); !ok {
				return says + ", and `set: " + f.Config + "` is not the address of a server a login can be for",
					"write it as https://<host>, with the path the API is under and nothing after it"
			}
		}
	}
	return "", ""
}

// WithLogin is in with the login a connection's `secrets:` names, asked of its program
// for the server the call goes to, and in as it came for a connection that names none
// or a call that has the credential already.
//
// **Apart from Fill, because it is one call's.** The token is for the address of this
// call, which a person may have typed, and the TUI keeps what Fill answered for as long
// as an environment stands: kept with it, a token would be held for hours and sent to
// an address it was not asked for. Every surface that runs a handler calls this once
// the inputs are together, and an agent's call after the grant that names this profile.
//
// **The address is the profile's own.** A login that a program holds for one server may
// be answered for another by a program that has a token for no server in particular, so
// a profile that says "gh's login" says it of the server it states, and a call typed to
// another is refused. A connection typed whole on one command line states both itself.
func WithLogin(ctx context.Context, name string, conn config.Connection, c plugin.Capability, in plugin.Inputs,
) (plugin.Inputs, *view.Error) {
	program, input := plugin.LoginProgram(plugin.Namespace(c.ID))
	ref, named := config.SecretRef{}, false
	for _, r := range conn.SecretRefs() {
		if r.Scheme == "login" && r.Input == input && r.Ref == program {
			ref, named = r, true
		}
	}
	if !named {
		return in, nil
	}
	_, typed := in.Caller[input]
	if _, stated := in.Profile[input]; typed || stated {
		return in, nil
	}
	says, stands := fmt.Sprintf("profile %q acts with %s's login", name, program), in
	if name == AdHocName {
		says = "this call acts with " + program + "'s login"
	} else {
		stands.Caller = nil
	}
	server, ok := login.ServerOf(c, plugin.Resolve(c, stands))
	if !ok {
		return in, view.Errorf("core.profile.login.address", "%s, and does not go to a server a login can be for", says).
			WithHint("the address is https://<host>, with the path the API is under and nothing after it")
	}
	if to, _ := login.ServerOf(c, plugin.Resolve(c, in)); to != server {
		return in, view.Errorf("core.profile.login.elsewhere",
			"%s for %s, and the address of this call is another server's", says, server).
			WithHint("leave the address out, or state it in a profile of its own")
	}
	if other := login.CheckedFor(c, plugin.Resolve(c, in)); other != "" {
		return in, view.Errorf("core.profile.login.servername",
			"%s for %s, and the certificate of this call is checked for %q", says, server, textclean.Address(other)).
			WithHint("leave `tls-server-name` out, or name the server the login is for in the address")
	}
	token, verr := login.Token(ctx, plugin.Namespace(c.ID), server)
	if verr != nil {
		return in, view.Errorf("core.profile.secret.failed", "%s for %s: %s", says, server, verr.Message).WithHint(verr.Hint)
	}
	for _, f := range c.Inputs {
		if f.Name != input {
			continue
		}
		value, verr := referenced(name, c, f, ref, token)
		if verr != nil {
			return in, verr
		}
		// A copy: the map is the environment's, which more calls than this one read.
		filled := maps.Clone(in.Profile)
		if filled == nil {
			filled = map[string]any{}
		}
		filled[input] = value
		in.Profile = filled
	}
	return in, nil
}
