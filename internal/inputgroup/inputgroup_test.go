package inputgroup

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

func connected(inputs ...plugin.Field) plugin.Capability {
	return plugin.Capability{ID: "svc.get", Inputs: inputs}
}

// The inputs of a connection, as a database plugin declares them: a Local input
// with a config key, and the credential the environment supplies.
func serviceInputs() []plugin.Field {
	return []plugin.Field{
		{Name: "host", Type: plugin.String, Local: true, Config: "host"},
		{Name: "port", Type: plugin.Int, Local: true, Config: "port"},
		{Name: "user", Type: plugin.String, Local: true, Config: "user"},
		{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true},
		{Name: "database", Type: plugin.String, Local: true, Config: "database"},
		{Name: "sslmode", Type: plugin.String, Local: true, Config: "sslmode"},
		{Name: "limit", Type: plugin.Int, Config: "limit"},
		{Name: "table", Type: plugin.String, Required: true},
	}
}

func TestTheConnectionIsWhatTheOperatorStatesAndTheCredentialBesideIt(t *testing.T) {
	c := connected(serviceInputs()...)
	for name, want := range map[string]bool{
		"host": true, "port": true, "user": true, "password": true, "database": true, "sslmode": true,
		// Config-backed and not Local: the call's own input with a default from the config.
		"limit": false,
		// Nothing says an operator can set it.
		"table": false,
	} {
		for _, f := range c.Inputs {
			if f.Name == name && Connection(c, f) != want {
				t.Errorf("Connection(%s) = %v, want %v", name, !want, want)
			}
		}
	}

	// A store's passphrase is Local and the environment can fill it, and no config states a
	// connection beside it: there is none.
	store := connected(
		plugin.Field{Name: "key", Type: plugin.String, Required: true},
		plugin.Field{Name: "passphrase", Type: plugin.Secret, Local: true, EnvFallback: true},
	)
	for _, f := range store.Inputs {
		if Connection(store, f) {
			t.Errorf("Connection(%s) on a capability whose config states no setting", f.Name)
		}
	}
}

// A plugin released before the field existed has no group declared, and a form
// reads as grouped anyway: the group of a connection input is read off its name
// and its type.
func TestAConnectionInputWithNoGroupDeclaredFallsBackToTheOneItsNameSays(t *testing.T) {
	for name, want := range map[string]string{
		"host": "network", "port": "network", "address": "network", "url": "network",
		"socket": "network", "endpoint": "network", "context": "network", "region": "network",
		"user": "credentials", "username": "credentials", "password": "credentials", "token": "credentials",
		"access-key": "credentials", "secret-key": "credentials", "client-id": "credentials",
		"client-secret": "credentials",
		"sslmode":       "tls", "tls": "tls", "tls-server-name": "tls", "ca-file": "tls", "cert-file": "tls",
		"key-file": "tls", "sslcert": "tls", "sslkey": "tls", "sslrootcert": "tls", "ssl-home": "tls",
		"client-cert": "tls",
		"database":    "target", "realm": "target", "mount": "target", "namespace": "target", "db": "target",
		"insecure": "target",
	} {
		c := connected(plugin.Field{Name: name, Type: plugin.String, Local: true, Config: name})
		if got := Of(c, c.Inputs[0]); got != want {
			t.Errorf("Of(%s) = %q, want %q", name, got, want)
		}
	}

	// A credential is a credential whatever it is called.
	secret := connected(plugin.Field{Name: "x", Type: plugin.String, Local: true, Config: "x"},
		plugin.Field{Name: "session-blob", Type: plugin.Secret, Local: true, EnvFallback: true})
	if got := Of(secret, secret.Inputs[1]); got != "credentials" {
		t.Errorf("a Secret named session-blob is in %q, want credentials", got)
	}
	slice := connected(plugin.Field{Name: "x", Type: plugin.String, Local: true, Config: "x"},
		plugin.Field{Name: "tokens", Type: plugin.SecretSlice, Local: true, EnvFallback: true})
	if got := Of(slice, slice.Inputs[1]); got != "credentials" {
		t.Errorf("a SecretSlice is in %q, want credentials", got)
	}
	// And one that is a credential and also reads like TLS stays a credential, because what a
	// person types into a masked box is the thing to keep apart.
	both := connected(plugin.Field{Name: "x", Type: plugin.String, Local: true, Config: "x"},
		plugin.Field{Name: "ssl-password", Type: plugin.Secret, Local: true, EnvFallback: true})
	if got := Of(both, both.Inputs[1]); got != "credentials" {
		t.Errorf("a Secret named ssl-password is in %q, want credentials", got)
	}
}

func TestADeclaredGroupWinsOverTheFallback(t *testing.T) {
	c := connected(
		plugin.Field{Name: "host", Type: plugin.String, Local: true, Config: "host", Group: "replica"},
		plugin.Field{Name: "user", Type: plugin.String, Local: true, Config: "user"},
		plugin.Field{Name: "bucket", Type: plugin.String, Group: "bucket"},
	)
	if got := Of(c, c.Inputs[0]); got != "replica" {
		t.Errorf("a declared group is read as %q", got)
	}
	if got := Of(c, c.Inputs[2]); got != "bucket" {
		t.Errorf("a call input's declared group is read as %q", got)
	}
}

// The fallback names the blocks of a connection and of nothing else: a call's own
// input is not headed because of what it is called.
func TestACallsOwnInputHasNoGroupUnlessItDeclaresOne(t *testing.T) {
	c := connected(serviceInputs()...)
	for _, f := range c.Inputs {
		if (f.Name == "limit" || f.Name == "table") && Of(c, f) != "" {
			t.Errorf("Of(%s) = %q, want none", f.Name, Of(c, f))
		}
	}
	// And a name that reads like a host, on a capability with no connection.
	plain := connected(plugin.Field{Name: "host", Type: plugin.String, Required: true})
	if got := Of(plain, plain.Inputs[0]); got != "" {
		t.Errorf("a call's own host is in %q", got)
	}
}
