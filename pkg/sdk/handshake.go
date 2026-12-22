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
package sdk

import (
	goplugin "github.com/hashicorp/go-plugin"
)

// Handshake is the mutual identification rta and its plugins perform before
// any gRPC traffic. A process that does not print this exact line is not an
// rta plugin, and go-plugin refuses it before the user sees a timeout.
//
// ProtocolVersion is not the same number as `proto/v1`. It gates the
// *handshake* — the transport and the plugin-set names — and moves only when
// a plugin built against an older rta could no longer be launched at all.
// Additive changes inside rta.v1 are proto's problem and travel under proto's
// rules (unknown fields ignored, unknown enum values refused by name), which
// is why the wire package returns "unknown" lists rather than errors.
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
var Handshake = goplugin.HandshakeConfig{
	ProtocolVersion:  1,
	MagicCookieKey:   "RTA_PLUGIN",
	MagicCookieValue: "rule-them-all",
}

// PluginSetName is the single entry in every plugin set rta serves or dials.
//
// One name, not one per plugin: go-plugin's map keys select *which service*
// inside a process, and rta's answer is always "the one that speaks
// PluginService". A plugin's own name comes from Describe, over the wire,
// where the host can validate it — not from a map key the host would have to
// know before it launched anything.
const PluginSetName = "rta"
