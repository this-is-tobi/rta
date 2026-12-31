// Package sdk is what a plugin author imports. One function — Serve — turns
// a plugin.Plugin declaration into a process rta can launch.
//
// The whole point is that the declaration is the same value a built-in
// writes. builtin/fs returns a plugin.Plugin; an external plugin returns a
// plugin.Plugin and passes it here. Nothing about a capability changes on the
// way across a process boundary, which is what makes "move a built-in out of
// the binary" a refactor rather than a rewrite — and what keeps the four
// renderers from ever learning that some plugins are remote.
//
// What an author does NOT do here is decide anything about security. There is
// no confinement option, no environment knob, no descriptor choice: the host
// makes every one of those, because a plugin that could ask to be
// less confined is a plugin that will.
//
// # What a later SDK may add
//
// An addition to the contract (proto/rta/v1) travels under proto's rules: an
// unknown field is ignored and an unknown enum value refused by name, which is why
// the wire package returns "unknown" lists rather than errors.
//
// Two additions an rta cannot pass over. A new kind of view is one: ignored, it
// is a call that answered nothing. So an answer in a form this rta does not know
// is the failure of its call, which says that a newer rta reads it, and in a page
// it takes the place of its own section alone.
//
// A restriction is the other: ignored, the call it forbids is made. So a
// declaration names the restrictions it makes beside making them (requires,
// which Serve fills), and an rta that does not know one, or the value one is
// given, or the safety class of a capability or the type of an input, refuses to
// run that capability and says what stopped it. The rest of the plugin runs. A
// field added to a declaration is therefore one of two things, a restriction or
// something a host loses nothing by missing, and a test in the wire package asks
// which of every field there is. The second is passed over, and rta doctor says
// that something was.
//
// A capability is what is refused, so requires is a capability's and says nothing
// of the plugin around it: a restriction on the whole plugin would have nowhere to
// be named, and every rta built before it would run the plugin without it. One is
// put on each capability it is about.
package sdk

import (
	"fmt"
	"os"

	"github.com/this-is-tobi/rta/internal/frames"
	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Serve runs p as an rta plugin and does not return until the host
// disconnects. It is the whole of a plugin's main:
//
//	func main() { sdk.Serve(myplugin.Plugin()) }
//
// The declaration is validated before a single byte crosses the wire, and a
// plugin that fails validation exits non-zero with the reason on stderr
// rather than serving. This is the same plugin.Validate the built-in registry
// runs, deliberately: an author who gets a capability wrong should find out
// from `go run .`, in the first fifteen minutes, with the field named — not
// from a host that refuses to register them and cannot say which of their
// forty capabilities is at fault.
//
// It writes to stderr and calls os.Exit on failure, which is right for a main
// and wrong for anything else. ServeErr is the same thing for callers that
// want the error.
func Serve(p plugin.Plugin) {
	if err := ServeErr(p); err != nil {
		fmt.Fprintf(os.Stderr, "rta plugin %q: %v\n", p.Name, err)
		os.Exit(1)
	}
}

// ServeErr is Serve, returning instead of exiting. Tests and embedders use
// it; a plugin's main does not need it.
func ServeErr(p plugin.Plugin) error {
	if err := p.Validate(); err != nil {
		return err
	}
	// The rules a config key follows, met by the author on the first `go run`
	// rather than by an operator whose file reads one key two ways. Here and
	// never on the host's load path, which takes a plugin built on an older
	// SDK as it is.
	if err := p.ValidateKeys(); err != nil {
		return err
	}
	conn, err := frames.Inherited()
	if err != nil {
		return err
	}
	return frames.Serve(conn, maxCall, newServer(p))
}

// Before anything of the plugin's own runs, which Serve is too late for. What a client of the
// plugin's or of a library's reads of a proxy, and a program it starts, is settled here as well:
// one from plugin.Service refuses a proxy that does not read by itself, and says so in full.
func init() {
	if frames.Keep() {
		proxyenv.Refuse()
	}
}

// maxCall is the most a call may weigh: 4 MiB for the values a caller types, and
// beside them what a pipe may hold (plugin.MaxPiped), which would otherwise be read
// whole by the host and refused here.
const maxCall = 4<<20 + plugin.MaxPiped
