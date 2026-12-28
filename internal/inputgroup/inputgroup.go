// Package inputgroup says which block of a form, and of `rta explain`, each of a
// capability's inputs is shown in: the call's own, or one of its connection's.
package inputgroup

import (
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Connection reports whether f is part of the connection c is aimed at: an input
// only the person at the terminal may give (Local) that an operator's profile can
// fill (plugin.ProfileFillable) — a host, a port, how to verify the server, and the
// credential the environment supplies, which no config states but is as much the
// connection as the host beside it — left among the call's own inputs, pg.status
// opened on its password with every other box headed under it.
//
// A capability whose config states no such setting has no connection to speak of:
// the passphrase of a store is Local and fillable too, and is not the connection
// of anything. An input with a default from the config that an agent may also give
// (a limit, a prefix) is the call's own.
//
// Derived from what the author already declared, as plugin.ProfileFillable is, so
// nothing here is something a declaration can claim for itself.
func Connection(c plugin.Capability, f plugin.Field) bool {
	if !f.Local || !plugin.ProfileFillable(c, f) {
		return false
	}
	return slices.ContainsFunc(c.Inputs, func(o plugin.Field) bool { return o.Local && o.Config != "" })
}

// Of names the block f is shown in on a form and on `rta explain`, or "" when
// it is in none.
//
// **A group is a heading and nothing more.** It changes nothing about who may
// supply the input, what a profile fences or what an agent is offered, and it is
// not read by anything that decides. The author declares it on the input
// (plugin.Field.Group); the names a connection uses by convention are network, tls,
// credentials and target.
//
// A connection input that declares none gets one from its name and its type, so
// that a plugin released before the field existed reads as grouped on the first
// release of rta that carries it. The fallback is this function and nowhere else,
// so every surface agrees, and an author reads what they would get in
// docs/40-plugins/21-declaring-inputs.md:
//
//   - a Secret or SecretSlice, or a name among user, username, password, token,
//     access-key, secret-key, client-id and client-secret: credentials;
//   - a name holding tls, ssl, ca-file, cert or key-file: tls;
//   - a name among address, host, port, url, socket, endpoint, context and
//     region: network;
//   - anything else: target, what is selected inside the service.
//
// The first match wins, in that order, so a masked box is a credential whatever
// it is called. A call's own input is in a group only when it says so: the
// fallback names the blocks of a connection and does not head a call's inputs by
// what they happen to be called.
func Of(c plugin.Capability, f plugin.Field) string {
	if f.Group != "" {
		return f.Group
	}
	if !Connection(c, f) {
		return ""
	}
	return connectionGroup(f)
}

var (
	credentialNames = []string{"user", "username", "password", "token", "access-key", "secret-key", "client-id", "client-secret"}
	networkNames    = []string{"address", "host", "port", "url", "socket", "endpoint", "context", "region"}
	tlsWords        = []string{"tls", "ssl", "ca-file", "cert", "key-file"}
)

func connectionGroup(f plugin.Field) string {
	switch {
	case f.Type.Sensitive() || slices.Contains(credentialNames, f.Name):
		return "credentials"
	case slices.ContainsFunc(tlsWords, func(w string) bool { return strings.Contains(f.Name, w) }):
		return "tls"
	case slices.Contains(networkNames, f.Name):
		return "network"
	}
	return "target"
}
