// Package plugin defines the public contract every capability provider
// implements — built-ins and external plugins alike. There are no
// second-class plugins: a built-in declares itself exactly as an external
// one does, and the host cannot tell them apart. A Plugin is a namespace plus a set of Capabilities;
// a Capability is one operation with a stable ID, declared inputs, a safety
// class, and a handler returning a view.View.
package plugin

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Safety classifies the blast radius of a capability. The host enforces
// confirmation and AI-exposure rules from it.
type Safety string

const (
	Read        Safety = "read"
	Write       Safety = "write"
	Destructive Safety = "destructive"
)

// FieldType enumerates supported input types. They map to CLI flags/args,
// JSON Schema properties, and MCP tool inputs.
//
// The set is closed, and the zero value is not a member: Validate rejects
// both an unrecognised type and an absent one, because every surface's switch
// has a default branch that would otherwise render either as a string and say
// nothing. Adding a constant here means adding it to fieldTypes — the test
// that walks this block by AST is what stops the two from drifting apart.
type FieldType string

const (
	String      FieldType = "string"
	Int         FieldType = "int"
	Bool        FieldType = "bool"
	Float       FieldType = "float"
	StringSlice FieldType = "stringSlice"
	// Text is a multiline string (markdown-friendly). CLI and MCP treat it
	// exactly like String; interactive surfaces offer a textarea instead of a
	// one-line input.
	Text FieldType = "text"
	// Path is a filesystem path on the machine running rta, and saying so is
	// what makes it completable. Every surface has a way to help with a path
	// and none of them can guess which inputs are one: the shell completes
	// files for it, the TUI completes directory by directory as you type, and
	// an MCP schema says whose filesystem it means — a model that reads
	// "file" alone has no reason to know the path is not its own.
	//
	// CLI and MCP carry it as a plain string; nothing is validated, because a
	// path that does not exist yet is the whole point of an output file.
	Path FieldType = "path"
	// Secret is a string that must never be echoed back — passphrases,
	// tokens. CLI and MCP treat it exactly like String (callers supply it via
	// a flag or env var, not a terminal prompt); the TUI masks it while
	// typing. Handlers should avoid putting a Secret value in a Text/Error
	// message, since that surfaces on every renderer.
	Secret FieldType = "secret"
	// SecretSlice is a repeatable Secret: a credential input a caller may
	// give more than once. `vault.kv.set --data 'password=hunter2'` is the
	// shape — the operation of writing a secret into a secret manager, whose
	// payload is a list of key=value pairs, every one of them the credential.
	//
	// It exists because there was no way to declare one, and "no way to
	// declare it" is not a gap an author routes around, it is one they fall
	// into: the only repeatable type was StringSlice, every sink keyed off
	// Secret, and so a credential supplied through such a field was written
	// verbatim to the completion shortlist (internal/recent) and into the
	// sealed agent log (internal/mcp's auditArgs) — which docs/22-audit-trail
	// promises holds "the arguments with secrets masked".
	//
	// It is Secret's sensitivity and StringSlice's shape, and both halves
	// have to be asked about separately: see Sensitive and Repeatable. CLI
	// carries it as a repeatable flag, MCP as an array of strings; the TUI
	// masks the box.
	//
	// Filled from an EnvFallback or a profile `secrets:` mapping it can only
	// ever carry one element — both deliver one string, which
	// Request.StringSlice reads as a one-item list. That is usable, and it is
	// not a list; an author who needs several values from the environment
	// wants several inputs.
	SecretSlice FieldType = "secretSlice"
	// Duration is a length of time written with its unit — "30s", "5m", "2h",
	// "1d" (ParseDuration) — and carried as that text on every surface and on
	// the wire. A handler reads it with Request.Duration.
	//
	// It exists because an Int called `timeout` never said whether it counted
	// seconds or milliseconds, and the answer lived in a Help string: the same
	// `--timeout 30` was half a minute in one capability and thirty
	// milliseconds in another. A number with its unit attached cannot be
	// misread. A bare number is refused, not read as seconds — the host would be
	// guessing for the plugin that meant something else.
	//
	// Default, Min and Max are written the same way, as text (`Default: "30s"`),
	// because that is what `--help` prints and the schema publishes. Bounds are
	// enforced as they are on an Int: a value the caller sends outside them is
	// refused with the range named, and one from the operator's config is held
	// inside it.
	Duration FieldType = "duration"
)

// Sensitive reports whether a value of this type is a credential — the
// question every sink that must not write a caller's value down is actually
// asking, and the question `== Secret` only appeared to answer.
//
// A predicate rather than a comparison, because the comparison was the bug.
// The moment a second credential-carrying type existed, a dozen sites tested
// one member of a two-member set: internal/recent wrote a repeatable
// credential to the completion shortlist and offered it back on tab, and
// internal/mcp's auditArgs wrote one unmasked into the permanent, sealed
// agent log. Both key off this now, so a third member added later lands on
// every sink at once instead of on whichever ones somebody remembered.
func (t FieldType) Sensitive() bool { return t == Secret || t == SecretSlice }

// Repeatable reports whether a value of this type is a list rather than a
// scalar: a CLI flag that may be given more than once, a JSON Schema "array",
// a comma-separated box.
//
// The other half of the same split, and the half that fails quietly. Every
// surface switches on Field.Type with a default arm meaning "one string", so
// a SecretSlice reaching one becomes a single-valued flag that keeps the last
// value and drops the rest — no error, and the values that vanished were the
// credentials.
func (t FieldType) Repeatable() bool { return t == StringSlice || t == SecretSlice }

// EndpointRole is which part of a resolved tunnel an input takes.
//
// A tunnel produces exactly one fact — the local address a forward is
// listening on — and the roles are the shapes plugins take it in. They exist
// because the shapes genuinely differ rather than the names: a two-role
// Host/Port scheme was proposed and rejected for being unable to express `s3`,
// which has one input holding `host:port`, or `vault`, which has one holding a
// URL. These four cover every plugin in
// the tree, and a shape none of them fits is a reason to add a fifth rather
// than to make the operator hand-map it.
//
// The set is closed and the zero value is a member — EndpointNone, meaning
// "not filled from a tunnel", which is every input of every plugin that has
// not opted in.
type EndpointRole string

const (
	// EndpointNone is an input a tunnel never fills. The zero value.
	EndpointNone EndpointRole = ""
	// EndpointHost takes the address alone: "127.0.0.1".
	EndpointHost EndpointRole = "host"
	// EndpointPort takes the port alone, as an Int: 54321.
	EndpointPort EndpointRole = "port"
	// EndpointAddress takes both, joined: "127.0.0.1:54321".
	EndpointAddress EndpointRole = "address"
	// EndpointURL takes both as a URL: "http://127.0.0.1:54321".
	//
	// Plain http by default, and that is not a downgrade to argue about for
	// the ordinary case. A port-forward is already inside the API server's
	// TLS for the only hop that leaves the machine: rta talks to 127.0.0.1,
	// kubectl wraps that in HTTPS to the API server, and the kubelet
	// delivers it into the pod's network namespace unchanged. Re-encrypting
	// a loopback socket at each end buys nothing there.
	//
	// "Unchanged" is the part worth stating twice: a port-forward is a raw
	// byte pipe into the destination socket, not a proxy that terminates a
	// request. If that socket itself speaks TLS — a service's own listener,
	// as opposed to transport the forward provides — plain http is a
	// downgrade this default cannot see, because nothing about the forward
	// says so. config.Connection's `tunnel-tls: true` is how the operator says
	// it — named apart from any plugin's own tls field, which is a
	// different fact at a different layer; see config.Connection.TunnelTLS's
	// doc comment. internal/profile's endpointValues makes the resulting
	// scheme choice.
	EndpointURL EndpointRole = "url"
	// EndpointTLS takes whether transport security is worth negotiating over
	// the forward, which is: no.
	//
	// **The host owns this decision, because only the host knows.** The
	// plugin cannot tell it is talking through a forward and rta cannot not
	// know. Left to the plugin's own default it actively breaks: PostgreSQL's
	// `prefer` kills the forward on the *clean disconnect*, measured against a
	// real cluster — the TLS layer's trailing close_notify arrives at a socket
	// PostgreSQL has already closed, the pod-side read resets, and kubectl
	// exits. The next call gets "connection refused" on a local port with
	// nothing anywhere connecting the two, and it happens on the first call,
	// to somebody who changed nothing.
	//
	// The value is rendered per input type: "disable" for a String whose
	// Options say so, false for a Bool. A caller who gives this input names
	// no destination by it — the call still goes through the forward — and
	// one who gives anything but that value is refused before the forward
	// opens rather than overruled either way: the TLS they asked for is
	// negotiated only straight to the server, which they name with the other
	// endpoint inputs (internal/profile's Dial).
	//
	// **What depends on this input is the plugin's to read.** A CA bundle, a
	// client certificate, its key or a name to check is an ordinary input of the
	// plugin's own: the host neither fills it nor refuses it beside a forward,
	// and with this one forced off nothing reads it unless the plugin says
	// otherwise. A plugin that should still verify a server it was handed a CA
	// for asks Request.Tunnel and turns TLS back on itself, as the ca-file of a
	// Service does. One that does not leaves a value no call reads, or refuses
	// it in its handler, naming its own input, which the host's generic sentence
	// could not.
	EndpointTLS EndpointRole = "tls"
)

// endpointRoles is every legal role, for validation and for the AST test that
// keeps this block and that list from drifting.
var endpointRoles = []EndpointRole{
	EndpointNone, EndpointHost, EndpointPort, EndpointAddress, EndpointURL, EndpointTLS,
}

// tlsOff is how a String input may spell "do not negotiate TLS", most
// preferred first.
//
// A list rather than one value because this is the plugin's vocabulary, not
// the host's: `pg` says `disable` because libpq does, and another library says
// `off` or `none`. The host has to produce a word the plugin will accept, and
// the only honest way to know which is to read what the author enumerated.
//
// Not `insecure`: in curl, kubectl and redis-cli it means TLS without the
// certificate checked, not no TLS at all, so a plugin offering it as its off
// word read to an operator as the opposite of what the host fills in over a
// forward. No first-party plugin offered it.
var tlsOff = []string{"disable", "off", "false", "none"}

// TLSOffValue is the value the host fills into f to turn transport security
// off, and "" if f declares no way to say it.
//
// Empty is what validate refuses at registration, so by the time anything
// fills a tunnel this has an answer. Exported because the filler lives in
// internal/profile and this is the plugin contract's own statement about what
// a declaration means — deriving it a second time over there is how the two
// come to disagree about which word a plugin accepts.
func TLSOffValue(f Field) any {
	if f.Type == Bool {
		return false
	}
	if v := tlsOffValue(f); v != "" {
		return v
	}
	return nil
}

// tlsOffValue picks the first spelling f's Options offer.
func tlsOffValue(f Field) string {
	for _, want := range tlsOff {
		if slices.Contains(f.Options, want) {
			return want
		}
	}
	return ""
}

// FileKind is what the file a String setting names holds, for a setting that
// names one (Field.File).
//
// The set is closed and the zero value is a member — FileNone, an input that
// names no file the host knows of, which is every input of every plugin that
// has not said otherwise.
type FileKind string

const (
	// FileNone is an input that names no file the host knows of. The zero
	// value.
	FileNone FileKind = ""
	// FileCertificates is a setting naming a file of PEM certificates — the
	// bundle a server's certificate is checked against, a CA's or a
	// self-signed server's own.
	FileCertificates FileKind = "certificates"
)

// fileKinds is every legal kind, for validation and for the AST test that keeps
// this block and that list from drifting.
var fileKinds = []FileKind{FileNone, FileCertificates}

// CheckoutPart is what of the git checkout rta works in the host may fill an
// input with (Field.Checkout).
//
// The set is closed and the zero value is a member — CheckoutNone, an input
// the checkout never fills, which is every input of every plugin that has not
// said otherwise.
type CheckoutPart string

const (
	// CheckoutNone is an input the checkout never fills. The zero value.
	CheckoutNone CheckoutPart = ""
	// CheckoutRepo is the repository a remote of the checkout names on the
	// forge the capability's API is served from: `owner/name` on GitHub,
	// `group/subgroup/name` on GitLab.
	CheckoutRepo CheckoutPart = "repo"
)

// checkoutParts is every legal part, for validation and for the AST test that
// keeps this block and that list from drifting.
var checkoutParts = []CheckoutPart{CheckoutNone, CheckoutRepo}

// Field declares one capability input.
type Field struct {
	Name string
	// Type is required: Validate rejects the zero value rather than treating
	// it as String. See Capability.validate for why an untyped input is a
	// security question and not only a tidiness one.
	Type       FieldType
	Help       string
	Default    any
	Required   bool
	Positional bool // rendered as a CLI positional argument instead of a flag
	// Short is the one-letter form of this input's flag on the CLI: -n for
	// --limit, -d for --decode. For the handful of inputs somebody types every
	// day, so it is the plugin's to declare, being the one that knows which
	// those are; the rest cost nobody anything by staying long. Only the CLI has
	// flags, and every other surface ignores it.
	//
	// A single letter, refused when it is a flag the host owns (ReservedShorts)
	// or one of the capability's own, and on a Positional input, which has no
	// flag. Never a rename: the long form is the name every surface and every
	// script uses.
	Short string
	// Piped marks an input the CLI reads from its standard input when the
	// call leaves it out: the token codec.jwt decodes, the text debug.ansi
	// explains, the words keys.restore rebuilds a key from. A pipe is the
	// channel worth offering for those, because an argument lands in the
	// shell's history and, while the call runs, in a process table every
	// user on the machine can read. The host reads it, up to MaxPiped, and
	// the handler finds the text in the input as though it had been typed,
	// byte for byte as it came: the line break `echo` ends with is there, and
	// is the handler's to drop where it says nothing. One input of a
	// capability at most, since there is one pipe. A `-` in its place, which
	// is how most tools are told to read one, is refused on the CLI and never
	// reaches the handler as the text.
	//
	// A SecretSlice is given the text whole, as its one element, for the
	// handler to read as the entries it holds: only the handler knows what
	// separates two of them. Several credentials were the one thing left that
	// could be given on the command line alone.
	//
	// No other surface has a pipe to read — the TUI owns the terminal, and
	// MCP's standard input is the agent's request stream — so everywhere
	// else a Piped input is required: the MCP schema lists it and a call
	// leaving it out is refused, a TUI form will not submit without it, and
	// a dashboard tile has to state it. Required itself would be wrong,
	// since on the CLI leaving it out is the point. Inferring the shape did
	// not work: the dashboard took "a positional credential" to mean it,
	// which covered codec.jwt and missed debug.ansi, whose text is no
	// credential, so `rta dashboard add debug.ansi` wrote a tile that
	// failed on every refresh.
	//
	// A plugin's input may be Piped as a built-in's is, though the plugin runs
	// in a process of its own that never sees the CLI's standard input: the host
	// reads it and hands the text over. Its handler never runs without the
	// input, since the host refuses the call for one when nothing was piped
	// either. A built-in's does run, and says so itself. The text has to be
	// text: a pipe holding other bytes is refused before the plugin is called.
	//
	// Validate refuses it beside Required, a Default, a Config key or Local —
	// each fills or hides the input before a pipe could — on anything but a
	// String, Text, Secret or SecretSlice, and beside Options, one of a few words being
	// nothing anybody pipes.
	Piped bool
	// Local marks an input a remote caller may never supply: the passphrase
	// that unlocks a store, the path a revealed secret gets written to, the
	// address of the server a call is aimed at — not the payload going into
	// or out of it.
	//
	// Local fields are omitted from MCP tool schemas and refused in incoming
	// MCP arguments as any name the tool does not take, unconditionally. An
	// agent must never be invited to supply, invent, or repeat back a
	// credential — one that reaches a model's context has already leaked,
	// whatever happens next — and must never choose a destination for a value
	// a grant only authorized revealing, not redirecting. CLI and TUI offer
	// Local fields normally: there is a person there, and it is their machine.
	//
	// **A destination is a destination whether or not it is on this
	// machine**, and reading that narrowly was a live credential-redirect
	// hole. A service plugin declares the connection it
	// talks to — host, port, user, database, endpoint, region, address,
	// namespace — as ordinary inputs so config can fill them. Ordinary also
	// meant published in the MCP tool schema and accepted from a caller, and
	// plugin.Resolve applies caller values last, above config and above the
	// host's own environment. So an agent could name any server it liked and
	// the host would fill the operator's RTA_<NS>_PASSWORD in beside it —
	// pointing a real credential at a machine the agent chose. Marking those
	// inputs Local closes it with no contract change: config still fills
	// them, a person still passes them, and the one surface that must not
	// choose them no longer can.
	Local bool
	// Remote marks an input that points the call at another machine — the
	// `server` a queue is parked on, or a roster is read from. A form the
	// TUI opens by acting on one of this machine's own records omits it,
	// together with every input With it: a box for a remote server on the
	// screen answering the local queue is a box for a different call. Typing
	// the capability's name still offers every input.
	Remote bool
	// With names a sibling input this one is only read beside — the operator
	// passphrase that signs a request to `server`. The TUI form omits it
	// wherever it omits the sibling, and the card says "only with".
	With string
	// Widens names the sibling input this Bool switch widens — the
	// `all-namespaces` that makes a call read every namespace the `namespace`
	// input would otherwise have confined it to.
	//
	// **It exists for the fence a profile can put around an input** (an `only:`
	// list in the profile entry, which restricts what the input may resolve
	// to). A switch that reads past a value the operator pinned is a second way
	// to name something outside the list that never passes through the value the
	// host checks: the call says `all-namespaces: true`, `namespace` stays
	// whatever it was, and the handler lists everything. The host cannot read a
	// handler to find that out, so the plugin says it here, and a call that sets
	// the switch while the input it widens is fenced is refused before anything
	// is dialled.
	//
	// Declared by the plugin and honoured by the host, which is the direction
	// that cannot widen anything: naming a sibling here can only make the host
	// refuse more calls, and a plugin that leaves it out has fenced nothing it
	// did not already leave open. An author who ships a switch of this kind
	// without declaring it is the author whose profile fence has a hole, which
	// is why the doc page for declaring inputs lists it beside Config.
	//
	// A Bool only, naming another input of the same capability — refused at
	// registration otherwise, for the reason With is: a name that points at
	// nothing is a rule that holds for no call.
	Widens string
	// EnvFallback lets a Local field also be resolved from this plugin's own
	// environment (RTA_<NAMESPACE>_<FIELD>) when nothing else supplied a
	// value — the passphrase or identity that unlocks a store, handed to an
	// unattended `rta mcp serve` the same way any other credential reaches a
	// long-running process. Ignored on a non-Local field.
	//
	// Off by default, and that default is the fix for a real bug: every
	// Local field used to get this for free, which is right for
	// a credential and wrong for a field that only chooses a destination —
	// kv.get's own --out is Local specifically so a grant on kv.get cannot
	// be read as "and write the value wherever you like", and an ambient
	// RTA_KV_OUT in the server's environment defeated that the same way an
	// explicit MCP argument would have, just more quietly. A field that only
	// picks a destination — where to write, which file to edit — should
	// require an explicit person at a terminal every time; a field that
	// authenticates should not have to be retyped on every call an operator
	// makes from the same shell. That distinction is a property of what the
	// field means, not of its FieldType, so it has to be declared rather
	// than inferred: kv.get's --out and kv.init's --identity are the same
	// FieldType (Path) and want opposite answers.
	EnvFallback bool
	// Config names a dotted key in the operator's configuration that this
	// input may be filled from when the caller supplied none, so somebody
	// states a connection once instead of retyping it on every invocation.
	//
	// Precedence is what the caller passed, then config, then Default. Your
	// handler reads req.String("host") either way and cannot tell which
	// happened, which is the point: a config-backed input is an ordinary
	// input, not a second way for a plugin to reach into the host.
	//
	// The key names a value inside your OWN section of that configuration.
	// Which section is yours is decided by the host from the artifact it
	// launched, not from the namespace you declare — a binary early on $PATH
	// can declare any namespace it likes, and an operator's stated values
	// must not be handed to whoever won that race (see internal/pluginconf).
	//
	// Refused on a Secret input. This path carries no credential: it is a
	// plaintext file, it is read on every invocation with nobody watching,
	// and a Secret filled from it would be published in an MCP tool schema
	// as a default. Declare Local instead and let the host resolve it from
	// its own environment, the way builtin/kv does. Also refused on a
	// Positional, because CLI positional arity is computed from Required and
	// a config-satisfied positional changes what "two arguments" means.
	Config string
	// Options enumerates every value this input accepts.
	//
	// Declared once, it becomes a real affordance on all four surfaces
	// rather than a sentence in the help text: a picker in the TUI form,
	// shell completion on the CLI, and an "enum" in the MCP schema — which
	// is the one that matters most, since a model guessing "PTR" at a field
	// that wants "ptr" currently learns so by failing.
	//
	// A closed set of text, on a String or a StringSlice only: Validate
	// refuses it on any other type, because a number bounds itself with Min
	// and Max and a Bool is already a set of two.
	Options []string
	// Min and Max bound a numeric input, and are enforced by the host rather
	// than by each handler remembering to.
	//
	// A handler that reads req.Int("timeout") and multiplies gets whatever
	// the caller sent, including 0 and including negative — and the failure
	// is rarely a polite error. `net ping --timeout 0` reached
	// time.NewTicker(0) inside a library goroutine and took the process
	// down; over MCP that is one schema-valid call from an unprivileged
	// agent killing `rta mcp serve` for every other tool attached to it.
	//
	// Some handlers clamped by hand and some did not, which is the real
	// problem: "remember to clamp" is not a rule a third-party author can be
	// expected to follow, and there was nowhere to write the bound down. Now
	// there is, and it is enforced once, for every surface, by the host
	// (CheckInputs) — and published to MCP as JSON Schema minimum/maximum, so
	// a model is told the range instead of discovering it by crashing the
	// server.
	//
	// **A value the caller sent outside the bounds is refused, not moved
	// inside them.** The host clamped at first, which kept the crash away and
	// answered a different question: `net listen --port 70000` reported on
	// port 65535, and `sys ps --limit 0` printed one row. A number from the
	// operator's config or a profile is still held inside them, because one
	// config key serves every capability in the namespace that declares it
	// and their bounds differ (Resolve's clampInt has the cases). Either way a
	// handler never sees an out-of-range value, nor a number it cannot read:
	// a refusal is the half that also says so.
	//
	// Nil means unbounded in that direction. They apply to Int and Float.
	Min any
	Max any
	// Endpoint names which part of a resolved tunnel fills this input, so the
	// host can point a call at a port-forward it opened.
	//
	// A tunnel yields one thing — a local address — and plugins take it in
	// different shapes: `pg` wants `host` and `port` separately, `s3` wants one
	// `endpoint` holding `host:port`, `vault` wants one `address` holding a
	// URL. Declaring the role is how the host fills whichever of those a plugin
	// actually has, without knowing any of their names.
	//
	// **Declared rather than conventional**, because a plugin is free to call
	// its inputs `server` and `addr`, and matching on the names `host` and
	// `port` is the mistake this codebase has recorded four times: a name a
	// thing chooses for itself is not an identity.
	//
	// **Declared by the plugin rather than mapped by the operator**, which is
	// the opposite of the rule `secrets:` follows and for a reason that does
	// not apply here. The operator writes a secret mapping because a
	// plugin that could name the secret it wanted could name any secret in the
	// namespace — it would cause a *fetch*. This causes none: it names one of
	// the plugin's own declared inputs as the destination for a value the host
	// already computed, cannot point at anything else, and cannot read
	// anything. It is `Config` one step along — the plugin says which input a
	// value belongs in, and the host decides whether there is a value.
	//
	// Refused on a Secret input, for the reason Config is: an endpoint is not a
	// credential, and an input that takes one has no business being filled with
	// an address. At most one input may claim each role, and EndpointHost and
	// EndpointPort are declared together or not at all — half an address is not
	// a connection. Both are checked at registration, so a plugin that gets it
	// wrong fails to load rather than dialling somewhere surprising.
	//
	// Zero value is EndpointNone: no input is filled from a tunnel, which is
	// every plugin that has not opted in.
	Endpoint EndpointRole
	// File says what the file this setting names holds: FileCertificates for a
	// CA bundle — the `ca-file` a server's certificate is checked against. Zero,
	// FileNone, for every other input.
	//
	// **It lets a profile read the file from where the CA is kept.** A CA a
	// cluster keeps renews itself in place, and the copy an operator exported
	// to a file keeps the dates it was copied with — CloudNativePG's own lasts
	// ninety days — so every call fails on the day the copy goes stale. With
	// the setting declared, a profile maps it as it maps a credential,
	// `secrets: {ca-file: kube:pg-ca/ca.crt}`, the host reads the Secret's
	// certificates for each call, and the handler is given the path of a file
	// holding them, written for the call in the plugin's own temporary
	// directory and removed once the call returns (Request.Temporary). A
	// handler reads the setting as it always did.
	//
	// **Declared by the plugin, and only able to narrow.** The mapping is the
	// operator's, as every `secrets:` mapping is: this causes no fetch and names
	// no source, and what the host hands over is certificates, which it checks
	// before writing them — never a key, which rta writes to no file. Without
	// it, a reference mapped onto the setting handed the plugin the PEM text
	// where a path belongs, and the host refuses that now; with it, the same
	// reference is a file. A String only, Local and Config-keyed, the shape a
	// setting the operator states has, and refused at registration otherwise.
	// A host older than the field does not know it, and hands such a mapping
	// over as the text it holds, as every host did before.
	File FileKind
	// Checkout says the host may fill this input from the git checkout rta
	// is working in: CheckoutRepo for the repository a forge plugin reads, so
	// `rta github pr list` run inside a clone lists that clone's pull
	// requests, and an agent working in a project reads that project's issues
	// without being told which one it is in.
	//
	// **It names a record, never a destination.** The remote fills this input
	// only when its host is the one the capability's own EndpointURL input
	// already points at — the same host, or the one whose API is its `api.`
	// subdomain, as api.github.com is github.com's — so a clone of somebody's
	// GitLab project never sends the operator's GitHub token anywhere, and
	// never names a GitHub repository that only shares the path. Which host
	// the token goes to stays the operator's to say, through that Local
	// input, and a capability declaring this without one is refused at
	// registration.
	//
	// **Below what anybody stated, above what the operator set once.** The
	// caller and a profile beat it, being somebody naming the record for
	// this call or this connection; it beats the plugin's section of the
	// config and the declared default, being a more specific statement about
	// what is being worked on than a default written for every directory.
	// Under a profile's fence it fills only a value the fence allows. It never
	// fills the input a capability declares as its Scope, for the reason a
	// profile does not (ProfileFillable): a grant is checked against the
	// record the call names, so a write names its repository.
	//
	// **The host decides whether there is a checkout to read.** Read once per
	// process, from the directory rta was started in: on an MCP server only
	// inside its roots, and never on one an agent reaches over HTTP, whose
	// working directory is nothing the agent is working in. A plugin process
	// never reads it, and sdktest has none, so a test sees the input as its
	// author declared it.
	//
	// A String with a Config key, not Local, not Sensitive: the shape of a
	// record a caller names and an operator may state once. Refused at
	// registration otherwise. A host older than the field does not know it,
	// and fills nothing.
	Checkout CheckoutPart
	// Suggest returns values that exist right now: the tags you have used,
	// the keys in your store, the hostnames in your hosts file. Unlike
	// Options it is not exhaustive — anything may still be typed — so it
	// helps without constraining.
	//
	// An entry may carry a tab-separated description ("3\tship the release"),
	// which shell completion shows and other surfaces strip.
	//
	// It runs on human surfaces only: shell completion and the TUI form. It
	// is never offered to an MCP caller, because the list itself is
	// information — the names of your secrets are worth something even
	// without their values — and an agent that legitimately needs it can
	// call the capability that lists them and be gated accordingly.
	//
	// It is called on a keystroke, so it must be cheap, side-effect free,
	// and silent on failure: return nil rather than an error, since a
	// completion that cannot answer should slow nobody down. req carries
	// what the caller has supplied so far, which is what lets a suggestion
	// depend on an earlier answer.
	//
	// With Live set the cadence changes and the rest stands: still
	// read-only, still silent on failure, but called only on a deliberate
	// completion press.
	Suggest func(ctx context.Context, req Request) []string
	// Live marks Suggest as reading the service this plugin fronts — a
	// bucket listing, a mount table — rather than computing locally.
	//
	// The split is the rule tunnels already follow: a read of somebody's
	// infrastructure must be something the operator did, not something
	// typing caused. A live Suggest runs only on a deliberate completion
	// press, and with the credentials the run would get (LiveRequest) —
	// the same pinned binary receives the same values moments earlier, on
	// a key that asked for exactly that. The per-keystroke channel never
	// calls it and carries no credentials: Candidates answers nil for a
	// live input.
	//
	// The press is held to the connection's fence first, as a run is: when
	// another input holds a value the connection does not reach, a fenced
	// one is left blank, or a switch reads past one, Suggest is not called at
	// all, so it is never asked to list with a value the call would be
	// refused for. Nor is it called when this input is fenced and the text
	// typed in it (the element being typed, on a StringSlice) is not the start
	// of an entry of its fence, so for a fenced input what Suggest reads under
	// the field's own name is empty or begins an entry the fence holds.
	//
	// Entries may end in a separator ("backups/") to compose: an accepted
	// segment stops extending the box, so the next press fetches deeper
	// with the box's text as the partial — the field's own name carries it
	// in the request.
	//
	// An answer that gives a value more than once is offered once, the first
	// entry keeping its description, so a Suggest need not dedupe.
	//
	// On a StringSlice the element being typed is what is completed: the
	// text after the last comma of the box, which the request carries under
	// the field's own name as a string — req.String(name) is the partial,
	// and req.StringSlice(name) reads it as a list of that one element, or
	// of none while it is empty. Nothing else of the box reaches the
	// Suggest. The host removes the entries the box already lists from the
	// answer and narrows it to the profile's fence, so a Suggest answers
	// with what exists and neither tracks what was chosen nor what a fence
	// holds; an accepted candidate replaces the element being typed. An
	// entry ending in a separator composes within an element the same way
	// it does in a String box.
	//
	// When the answer leaves nothing the fence holds for the input being
	// completed, the host offers the fence's own entries in its place and
	// says the service gave no answer, or that none of its names are in the
	// fence.
	//
	// Registration refuses Live without Suggest, beside Options, or on
	// anything but a String or a StringSlice input.
	Live bool
	// Group names the block of a form this input is shown in, with the others
	// that name it: `network`, `tls`, `credentials`, `target`, or a short word of
	// your own. A run form puts the call's own inputs first and the connection
	// after them, and draws each block under its name as one row.
	//
	// **A heading and nothing else.** It decides nothing about who may supply the
	// input, what a profile fences or what an agent is offered, so a credential
	// may be grouped like any other box. Optional: a connection input that leaves
	// it out is placed by its name and its type, a Secret or a `username` under
	// credentials, a `port` under network, a `ca-file` under tls and the rest under
	// target, which is how a plugin released before this field existed reads as
	// grouped; a call's own input is in no block unless it says so.
	//
	// One to 24 printable ASCII characters, lowercase, with no space at either
	// end — refused at registration otherwise.
	Group string

	// service is this input as a Service's Fields declared it, nil for one the
	// plugin declares itself, which is how the conformance suite tells the two
	// apart (serviceField).
	//
	// Unexported, so a connection written by hand cannot carry it, a copy of a
	// Service's settings letter for letter among them, and so that it is no part
	// of the declaration: it crosses no wire, and the host never has it. In the
	// input rather than in a list beside it, so it goes wherever a plugin puts the
	// input and whatever is edited around it.
	service *Field
}

// Handler executes a capability. Implementations must honor ctx cancellation.
type Handler func(ctx context.Context, req Request) (view.View, error)

// AnsweredError is the failure of a call that has its whole answer and still
// failed: a table with a row for every host, one of which could not be reached.
// The command line draws View first and then fails with Err, the way `rta doctor`
// prints its report before it exits 1, so a script gating on the status and a
// person reading the log read the same rows.
//
// **View has to say by itself what failed**, in the row of the host that could not
// be reached. Err is what the exit status is for, and a surface that has none is
// handed View alone (Outcome): an agent asking about forty hosts must not get one
// error back for the one that was down, and a tile must not lose the thirty-nine.
// So a handler returns this on every surface and asks which it is on for none of it.
//
// With no Err it is no failure, and the call has answered: a handler can hand on
// what counts its failures as it came.
type AnsweredError struct {
	View view.View
	Err  *view.Error
}

func (e *AnsweredError) Error() string { return e.Err.Error() }
func (e *AnsweredError) Unwrap() error { return e.Err }

// answered is the AnsweredError in err that holds an answer, nil for none.
func answered(err error) *AnsweredError {
	var held *AnsweredError
	if errors.As(err, &held) && held != nil && held.View != nil {
		return held
	}
	return nil
}

// Failure is what err, returned by a handler, says about its call: err
// itself, or nil when err is a *view.Error that is nil.
//
// Go makes such a pointer a non-nil error the moment it is returned as one,
// and a handler that hands on a helper's (view.Table, *view.Error) as its own
// (view.View, error) returns one on every success. Every reader that asked
// err != nil took that call for a failed one: the SDK sent the host an Error
// with nothing in it and dropped the view beside it, the host printed
// "ERROR" with no code and no message, and a Page left the section out
// without a warning. qdrant.collection.list shipped that way. So the runtime
// asks this wherever it reads a handler's error — the plugin process's
// server, rta's registry, a Page, and sdktest, which runs what the host
// would run — and an author does not have to know the trap is there to be
// spared it.
//
// Only the error itself, never one it wraps: an error wrapping a nil
// *view.Error was built by somebody on purpose, and says what they wrote —
// which view.AsError reads it by, rather than by the nil pointer inside.
func Failure(err error) error {
	//nolint:errorlint // the error itself is the question, not anything it wraps
	if ve, ok := err.(*view.Error); ok && ve == nil {
		return nil
	}
	return err
}

// Outcome is what a handler returned for a call, as the runtime reads it: its
// view, or its failure and no view.
//
// **An Error that is the whole view is the call's failure.** Error is one of
// the kinds a view can be, so that a page can show a part that failed beside
// the parts that did not, and a handler can return one as its view with no
// error at all. Nothing asked: every surface reads a call's failure from its
// error, so the CLI printed the refusal and exited 0, a script branching on
// the status went on, and an agent was handed the failure as a result, with
// nothing in the envelope saying otherwise. Read here, where the runtime
// already reads a handler's error (Failure), so that no surface has to
// remember that a view can be one. An Error inside a page is a part of an
// answer and stays where it is.
//
// A nil *view.Error is no view, for the reason it is no failure: it is the
// variable a helper left unset.
//
// exits is whether the reader ends with a status (Surface.Exits). A failure that
// carries its answer (AnsweredError) is that answer to a reader that does not.
func Outcome(exits bool, v view.View, err error) (view.View, error) {
	if err = Failure(err); err != nil {
		if held := answered(err); held != nil && (!exits || held.Err == nil) {
			return Outcome(exits, held.View, nil)
		}
		return nil, err
	}
	if verr, ok := v.(*view.Error); ok {
		if verr == nil {
			return nil, nil
		}
		return nil, verr
	}
	return v, nil
}

// HandlerFailure is err, a handler's failure of what — a capability's ID, or
// its prefill — as the runtime hands it on: coded under fallback where the
// handler gave no code, and worded where it gave no message. The plugin
// process's server sends it so, and rta's registry hands it so to every
// surface a built-in's call reaches.
//
// A handler that returns a &view.Error{} it never filled in has failed, and
// handed on as it stood, it reached every surface as ERROR with nothing
// after it — out of process, as the Error an SDK older than Failure sent
// for a call that worked, which the host blamed on an old build. So it is
// coded and worded as a failure of the handler's own, and one with a code
// and no message is worded too, since every surface prints the message and
// would print nothing. What the handler did give, a hint or a refusal, is
// kept, and its own Error is not changed: the handler may hold it.
//
// Its words too, where it wrapped the empty Error in them: view.AsError
// hands back the Error it finds inside, and fmt.Errorf("listing %s: %w",
// ns, verr) was a failure the handler described, handed on as one it said
// nothing about.
func HandlerFailure(err error, what, fallback string) *view.Error {
	verr := view.AsError(err, fallback)
	if verr == nil || verr.Code != "" && verr.Message != "" {
		return verr
	}
	out := *verr
	if out.Code == "" {
		out.Code = fallback
	}
	if out.Message == "" {
		out.Message = strings.Trim(err.Error(), ": \n")
	}
	if out.Message == "" {
		out.Message = what + " failed, and its handler gave no message saying why"
		if out.Hint == "" {
			out.Hint = "this is a bug in the plugin, not in what you asked for — its handler returned " +
				"an error with no message in it"
		}
	}
	return &out
}

// OnlyWith is f, read only beside the named sibling — see Field.With. A
// method because the fields it is applied to are shared declarations, and
// the dependency is the declaring capability's to state, not theirs.
func (f Field) OnlyWith(name string) Field {
	f.With = name
	return f
}

// Capability is the atom of the system: one operation, one stable ID.
type Capability struct {
	// ID is dot-separated, 2 or 3 lowercase segments: "sys.cpu", "pg.table.list".
	// IDs are stable forever; input schemas evolve additively only.
	ID      string
	Summary string
	// Title is what a person calls what this capability shows, for the head of
	// its dashboard tile: "System", "Grants", "Pods". One to three words, a noun
	// and not a sentence, of at most 24 characters. The host draws the ID beside
	// it, always, so a title never has to say which plugin it is. "" shows the
	// ID alone. It is for a screen: no machine-readable surface and no agent is
	// given it.
	Title       string
	Description string
	Safety      Safety
	Idempotent  bool
	Inputs      []Field
	Run         Handler
	// MinWidth is the narrowest column, in terminal cells, that this
	// capability's compact view stays useful in. 0 means it shrinks
	// gracefully and can go anywhere.
	//
	// It is a property of the content, not a layout instruction: gen.overview
	// shows a 44-character base64 key and a 36-character UUID, and in half a
	// column those are wrapped or truncated, which defeats the entire point
	// of showing a real value somebody can read and copy. Most capabilities
	// are summaries and shrink fine. A host with a grid gives a tile as many
	// columns as this needs and no more; a host without one ignores it.
	//
	// This used to be a map of capability IDs inside the TUI, which meant the
	// answer to "my plugin's tile is unreadable at half width" was to send a
	// patch to the host. Declaring it is the same fix available to everybody.
	MinWidth int

	// Detailed marks a capability with a richer full-page view. The host
	// sets the boolean "detail" request value when it has the whole screen
	// (a dashboard tile opened, a browse/search selection) and leaves it
	// false for compact previews (dashboard tiles). Handlers branch on
	// req.Bool("detail"). CLI exposes it as --detail; it is never a form
	// question. Capabilities without a richer view leave this false.
	Detailed bool
	// NoPreview keeps a capability off the automatic dashboard, however
	// cheap it looks from the outside.
	//
	// The dashboard fills itself with every capability that is Read and
	// needs no input, on the reasoning that such a capability is free to
	// run and therefore free to run every few seconds. That reasoning holds
	// for reading /proc: it costs nothing and tells nobody. It breaks in
	// two directions.
	//
	// Reaching off the box: disclosing a dependency list to a third party,
	// spending an API quota, waking a device. None of it is something a
	// person expects from opening a TUI. Network calls here happen only on
	// explicit user action.
	//
	// Unbounded local work: a recursive scan of wherever the caller
	// happened to be standing is cheap in a source tree and ruinous in a
	// home directory, and the dashboard would repeat it every few seconds
	// without anybody having asked once.
	//
	// Safety cannot express this: these capabilities really are Read, they
	// mutate nothing, and gating them behind a grant would be wrong. The
	// question is not whether the caller may run it, but whether the host
	// may run it *unasked*.
	//
	// It governs the automatic dashboard only. A person who names the
	// capability in their config has asked for it, and a search or browse
	// selection is a person asking right now.
	NoPreview bool
	// Prefill, when set, lets interactive surfaces edit-in-place: given the
	// required positional inputs (the record's identity), it returns current
	// values for the remaining fields — a note edit form opens with today's
	// title and body, like editing an issue. Optional; CLI and MCP callers
	// pass explicit values and never need it.
	Prefill func(ctx context.Context, req Request) (map[string]any, error)
	// NeedsGrant marks a capability a remote caller may only invoke with a
	// grant a person issued for it (internal/grant). Destructive
	// capabilities need one implicitly, so this is for the ones the safety
	// class does not already catch: kv.get mutates nothing and is a leak.
	NeedsGrant bool
	// Scope names the input identifying the record this capability acts on —
	// "key" for kv.get, "id" for note.rm. It lets a grant be narrowed to one
	// record instead of the whole capability, so "read the staging token"
	// does not have to mean "read every secret I own".
	Scope string
	// ScopeAlso names further inputs that each name a record this call acts
	// on, beyond Scope's: the destination of a rename or a copy. A grant has
	// to cover every one of them, as it covers every record a repeatable
	// Scope names — though where the call's own record goes is not a second
	// act, so a grant the call already spends a use on covers it at no
	// further use.
	//
	// Checking the record a call moves and not where it moves it to let two
	// narrow grants add up to a wide one. Record names are what the read
	// grants are scoped by, so a rename moves a record between grants: one
	// for renaming a single prod key and one for reading scratch/ were, put
	// together, a read of that prod key — renamed into scratch/, then read
	// there. Requires Scope, is refused on a credential for the reason Scope
	// is, and is never filled by a profile, which is resolved after the gate
	// (ProfileFillable).
	ScopeAlso []string
	// HostSpecific marks a capability whose answer is about the machine rta
	// happens to run on — its CPU, its filesystem, its checked-out repo, its
	// own hosts file — rather than a configured remote service or a pure
	// computation. Read only by the MCP bridge, to decide what a remote,
	// HTTP-transport server exposes.
	//
	// Defaults false, which is fail-*open*: the overwhelming majority of
	// capabilities reach somewhere the operator configured (pg.query,
	// kube.get) or compute from their own arguments (gen.password,
	// codec.b64), and neither changes meaning when the server does not run
	// where the caller is sitting. Defaulting the other way would block
	// almost everything remotely and put the burden of opting back in on
	// every plugin author; instead the small, identifiable set that
	// actually describes this machine opts in.
	//
	// A capability marked true is absent from tools/list entirely on a
	// remote-transport server — not merely refused per call — the same
	// registration-time treatment Safety already gets. There is no override
	// flag: an operator who wants sys.cpu from the box rta runs on has SSH.
	HostSpecific bool
	// HumanOnly marks a capability that answers to the person at the
	// terminal and to nobody else: it is never registered as an MCP tool, on
	// any transport, whatever the operator allowed.
	//
	// It replaces a check every one of these handlers used to open with —
	// `if req.Surface() == SurfaceMCP { refuse }` — copied across five
	// packages under four names for the same rule, and a rule that lives in
	// nine places is a rule the tenth capability forgets. Registration is
	// the one place that cannot be skipped: a capability marked here is
	// absent from tools/list rather than advertised and refused, so an agent
	// never sees grant_allow as something to try, and a call by name anyway
	// is answered as unknown and written to the record like any other probe.
	//
	// It is stronger than NeedsGrant on purpose. A grant is consent for a
	// call an agent may legitimately make; these are calls an agent must not
	// make at all — issuing itself a grant, lifting its own lock, reading the
	// roster of what every other agent may do, listing which package on this
	// host is behind — where "with permission" is the wrong answer and "not
	// here" is the right one. Absent means not gated: a HumanOnly capability
	// needs no grant, is never parked for consent, and `rta explain` lists it
	// under its own heading rather than under a safety class.
	HumanOnly bool
	// Reveals marks the capability whose answer is the value that a masked
	// view elsewhere withholds: kv.get, which hands back what kv.show only
	// describes. It is a statement about what the capability returns, not a
	// switch that lifts a mask, and it ties the act to the gate that already
	// exists.
	//
	// **A reveal is its own capability, so it inherits every control with no
	// new one.** Authority in rta binds to capability IDs — grants, ceilings,
	// roles, an install's claims, an upgrade's diff, the record — so an act
	// that is a capability of its own is granted, narrowed to one record,
	// limited to a few uses, refused, locked and written down by the machinery
	// that already does those things. The alternative is a flag on the masked
	// capability that returns the value, and a flag is a new dimension for the
	// grant schema, the guard and the operator wire to learn, or a switch no
	// grant can name. view.Redact takes the view and nothing else, so nothing
	// downstream of the handler can lift a mask either; a producer that wants
	// the value shown returns a view with nothing marked, from a capability
	// the gate has already admitted.
	//
	// Coupled to that gate at registration: not Read, because showing a value
	// another view withholds is an act with a blast radius and the class says
	// so; and either HumanOnly, where only the person at the terminal reaches
	// it, or both NeedsGrant and a Scope, so the grant that lets a caller see
	// the value is issued for this capability by name and, where it can be,
	// for the one record the value belongs to. A reveal with no Scope makes
	// every grant on it cover every record it can reach.
	//
	// Declared rather than inferred, so that a host can say in the caller's
	// words that this call returns the stored value itself and that the value
	// becomes part of the caller's context, and so that sdktest can hold both
	// ends of the pair: a view that masks a value points at its reveal
	// (view.RevealKey), and the reveal it points at does not mask the value it
	// exists to show.
	Reveals bool
	// Keywords are words a person would search for that this capability's ID
	// and summary do not contain: "todo" for the note list, "ssl" for the
	// certificate check, "timestamp" for the clock. Search on the human
	// surfaces matches them as it matches the ID's words, so a query written in
	// the person's vocabulary finds the capability written in the catalogue's.
	//
	// Single lowercase words, a dozen at most. An agent is shown them after
	// the summary, inside the plugin's block, as "Also called": a client that
	// defers its tools finds one by a search over its name, description and
	// arguments, and the word a task is said in is often none of them. Each one
	// costs the model's context, which is what the dozen is for; and a keyword
	// that is already a word of the ID is noise, which sdktest says.
	Keywords []string
	// Agent is what an agent is told about this capability beyond its Summary,
	// in place of Description (AgentText).
	//
	// Description is read at a terminal as well as by a model, and the two do
	// not want the same text: a person at a command line reads which flag does
	// what and what a pipe changes, and a model has no flags and no pipe — it
	// reads the same sentences as context it pays for on every connection,
	// before it has decided to call anything. One description for both came out
	// either too thin for the person or too long, and too wrong, for the
	// model: a tool listing is rta's biggest bill in a model's context, and
	// most of it is prose written for somebody else. Set, this is what the MCP
	// bridge publishes after the Summary; unset, Description serves both
	// readers as before, which is every capability written before the field
	// existed.
	//
	// Worded for a reader with a tool list and an arguments schema: inputs by
	// name, other capabilities by ID (the bridge spells them as the tools they
	// are), and nothing about flags, `rta` command lines, pipes or the TUI.
	// Refused on a HumanOnly capability, which is never a tool, so its agent
	// text would be read by nobody.
	Agent string
	// Examples are calls worth showing beside the declaration, in `--help`
	// and `rta explain` and wherever else the host teaches one: what a person
	// pastes first. See Example.
	Examples []Example
	// Primary names the column of a Table, or the key of a KeyValue, that is
	// the whole answer when the answer is one value: the password a generator
	// made, the response body, the token. A host writing to something that is
	// not a terminal prints that value alone, one per row, so
	// `rta gen password | pbcopy` copies a password and not the box drawn
	// around it; everything else the view carries stays in the structured
	// formats.
	//
	// The same kind of name as Copy, which says what `c` copies from a row,
	// and kept apart from it because a list can copy a column and still be a
	// list to print whole. sdktest holds it to a column or key the view has,
	// and never to one the view marks Redacted: a primary value that is masked
	// prints as the mask.
	Primary string

	// Actions are the keys a result of this capability offers: a sibling
	// capability opened from a row, from the record's own page, or from the
	// dashboard tile. Declared here rather than known to the TUI so that a
	// third-party list is as actionable as a built-in one; actions.go has
	// the reasoning and Validate the rules.
	Actions []Action
	// Toggles are keys that flip one Bool input of this capability and run
	// it again: the filter on the list in front of you.
	Toggles []Toggle
	// Copy names the column (of a Table) or the key (of a KeyValue) whose
	// value `c` copies from a result of this capability — the password a
	// generator made, the token. A value every renderer masks is never
	// copied whole, whatever this says. Refused beside an action bound to
	// `c`: one key, one meaning on one screen.
	Copy string
	// Live says the view changes while nobody presses anything — a queue of
	// parked calls — and is re-run under the reader on the dashboard's own
	// interval for as long as it is on screen. Read only: a mutation on a
	// timer is not a view.
	Live bool
	// Flash says a run of this capability launched from another view
	// answers with a fixed confirmation — "removed x", "ran: brew upgrade
	// jq" — safe to draw on that view's footer, after which the view
	// reloads. A receipt of pairs opens with that line, `restarted` and
	// `web-1`, and the footer says the first of them. Without it the result
	// opens as its own page, which is right for anything whose answer is or
	// could become the value acted on:
	// kv.get returns the secret, and a secret on a list's footer is a secret
	// shown by accident. A Read capability's result is always a page, so
	// Flash is refused on one.
	Flash bool
	// Refresh is how often a dashboard tile of this capability is re-run.
	// Zero is the host's own pace for the kind of work it does (Pace): every
	// five seconds for a read of this machine, which is right for /proc, and
	// every thirty for one that reaches a configured connection. A declared
	// value is a floor: a configuration can make it slower and never faster.
	//
	// NoPreview keeps a capability off the automatic dashboard; this is for
	// the one a person then names in their config anyway, because they want
	// to keep an eye on it. eol.watch is the case: a list of products graded
	// against endoflife.date, whose answer moves by the day and costs one
	// request per product — twelve requests every five seconds to a public
	// API for as long as a terminal is open is not watching, it is a
	// beacon. The capability knows how fast its answer moves and what a run
	// costs; the host knows neither, so the capability says it here and the
	// host waits it out. Rounded to whole seconds on the wire.
	Refresh time.Duration
	// Keep says the last answer may be kept on this machine's disk, so that a
	// dashboard opened before the pace has passed shows it, with when it was given,
	// and asks again only once the capability is due.
	//
	// Without it a tile that declares SlowPace or more is left unrun when the TUI
	// opens and says so: a launch knows nothing of the one before it, and running the
	// tile each time would spend on every launch what the pace is there to spare.
	//
	// Declared and never inferred from the pace, since it moves an answer from the
	// screen to the disk. gen.overview paces itself by the day and draws passwords
	// nobody asked for, which belong in neither place.
	//
	// For an answer about what the inputs and the configuration name and nothing else,
	// since those are what the host knows it by. One that reads the current folder, as
	// audit.deps does, or kubectl's current context would be shown again by a dashboard
	// opened in another. Refused without such a pace, on a capability that is not Read, and
	// beside an input the checkout fills (Field.Checkout).
	Keep bool
}

// SlowPace is the declared Refresh from which a run is taken to cost something somebody
// else answers for, and a dashboard does not start one because a terminal was opened.
const SlowPace = time.Hour

// Plugin is a unit of distribution and a namespace.
type Plugin struct {
	Name         string // namespace: first segment of every capability ID
	Summary      string
	Version      string
	Capabilities []Capability
	// Needs is the credential locations this plugin cannot work without.
	//
	// Plugins run confined, and the confinement denies a standard list of
	// credential directories — a weather plugin has no business reading your
	// kubeconfig. But some plugins exist precisely to use one, and denying it
	// to them means shipping a plugin that cannot do the thing it is for:
	// `~/.kube` was on that list from the first commit of the plugin host,
	// which made both plugins/kube and plugins/cnpg unable to read a
	// kubeconfig at all on macOS.
	//
	// **Declaring a need does not grant it.** The declaration says what the
	// plugin is asking for; `rta plugin access add` is where somebody decides, and
	// the decision attaches to the artifact's digest exactly as trust does, so
	// a rebuild asks again. A plugin whose need is not granted still runs —
	// with the ordinary denials — and fails at the operation that wanted the
	// file, which is the honest outcome, and the host puts what to grant in the
	// hint of that failure.
	Needs []Need
	// Runs is the programs this plugin starts: kubectl, pg_dump, pandoc.
	//
	// A plugin that shells out works only where that program is installed,
	// and until this field a person found that out from the error of a call
	// that failed, or from a sentence deep in one capability's description.
	// Declared once here, the same fact reaches the plugin's README, the
	// install report, `rta plugin dev` and `rta doctor`, which looks each
	// program up on the $PATH the plugin is started with.
	//
	// **A statement, never a fence.** Nothing holds a plugin to the programs
	// it declares: it is a process of its own, and even `confine: strict`
	// lets it execute what the system directories and $PATH hold, because a
	// program needs its libraries and loader from the same places. So unlike
	// a Need it grants nothing and withholds nothing, and an upgrade that
	// adds one is listed as a change, not held as a widening.
	Runs []Program
	// Renamed maps a config key this plugin no longer reads to the key that
	// replaced it, for what an operator is told about a file still stating
	// the old one: "pg reads `tls` in its place", rather than "nothing in pg
	// reads sslmode" beside a guess.
	//
	// Wording, never behaviour: the old key does nothing, and a section
	// stating it is withheld like any section stating a key nothing reads.
	// A rename an older file still carries is the one key nothing reads that
	// the operator did not mistype, and the plugin is the only one that knows
	// what it became. An entry is used only while the old key is read by no
	// input and the new one by some, so a stale entry can mislead nobody; it
	// is deleted once nobody holds the old name.
	Renamed map[string]string
}

// Capability is the capability p declares as id, for a Page that embeds a
// sibling by its declaration, or the zero Capability when p declares none by
// that name, which a Page refuses to embed.
func (p Plugin) Capability(id string) Capability {
	for _, c := range p.Capabilities {
		if c.ID == id {
			return c
		}
	}
	return Capability{}
}

// Program is one program a plugin starts (Plugin.Runs).
type Program struct {
	// Name is the program as it is looked up on $PATH, bare: `pg_dump`, never
	// `/usr/bin/pg_dump`. Where it lives is the machine's business, and a
	// path in a declaration would be the author's machine described to
	// everybody else's.
	Name string
	// Setting is the config key of the input that names a program to run in
	// Name's place — terraform's `binary`, which may say `tofu`, or convert's
	// `pandoc`, which may give a path. Empty when the program is always Name.
	//
	// The input must be Local and read from config: the program a plugin
	// runs is the operator's choice, and one an agent could name would be a
	// remote caller choosing what executes on this machine. Registration
	// refuses a Setting that is not such an input, so the README sentence
	// "or the program the `binary` setting names" is never a promise about
	// a key nothing reads.
	Setting string
}

// Need names one credential location a plugin may ask to read.
//
// **A closed set, and deliberately not a path.** A plugin naming its own path
// would be a plugin choosing what to be allowed to read, which is the same
// mistake as letting a remote caller choose a destination — the operator would
// be approving a string rather than a thing they recognise. These name
// locations rta already knows about, one per entry of the deny list, so what
// `rta plugin access add` prints is a location an operator can reason about.
type Need string

const (
	NeedKubeconfig Need = "kubeconfig"      // ~/.kube, and the files the kubeconfig: key or $KUBECONFIG names
	NeedSSH        Need = "ssh"             // ~/.ssh
	NeedAWS        Need = "aws"             // ~/.aws
	NeedGnuPG      Need = "gnupg"           // ~/.gnupg
	NeedDocker     Need = "docker"          // ~/.docker/config.json
	NeedGCloud     Need = "gcloud"          // ~/.config/gcloud
	NeedNetrc      Need = "netrc"           // ~/.netrc
	NeedNPM        Need = "npmrc"           // ~/.npmrc
	NeedPyPI       Need = "pypirc"          // ~/.pypirc
	NeedGitCreds   Need = "git-credentials" // ~/.git-credentials
)

var needs = []Need{
	NeedKubeconfig, NeedSSH, NeedAWS, NeedGnuPG, NeedDocker,
	NeedGCloud, NeedNetrc, NeedNPM, NeedPyPI, NeedGitCreds,
}

// Needs returns every need, so anything mapping the set onto another
// representation — the wire codec, the deny list, the help text — has a finite
// list and a way to find out when it grows. The same reason EndpointRoles and
// FieldTypes are exported.
func Needs() []Need { return slices.Clone(needs) }

// KnownNeed reports whether n is a member.
func KnownNeed(n Need) bool { return slices.Contains(needs, n) }

// EndpointRoles returns every endpoint role, including EndpointNone.
//
// Exported for the same reason FieldTypes is: anything mapping a declaration
// onto another representation has a finite set to cover and a way to find out
// when it grows. The wire codec is the caller that matters — a role with no
// wire form crosses as "no tunnel", and the far side then runs the call
// against the plugin's own default host with nothing reporting why.
func EndpointRoles() []EndpointRole { return slices.Clone(endpointRoles) }

// NamesEndpoint reports whether values name any of the inputs that say where
// c's call goes — the host, the port, the address or the URL. Not the TLS
// switch, which says how to talk, never where.
//
// The one reading of "the caller aimed this call" for the two places that
// decide on it: a forward is not opened for a call aimed elsewhere
// (internal/profile's Dial), and the ambient credentials stay out of one that
// is not aimed at all while a run drops the section that would have aimed it
// (Inputs.HoldAmbient).
func (c Capability) NamesEndpoint(values map[string]any) bool {
	for _, f := range c.Inputs {
		if f.Endpoint == EndpointNone || f.Endpoint == EndpointTLS {
			continue
		}
		if _, given := values[f.Name]; given {
			return true
		}
	}
	return false
}

// AgentText is the text an agent is shown after c's Summary: what c wrote for
// it (Agent), and Description when c wrote nothing separate. The one place the
// choice is made, so the tool listing, the conformance suite and the budgets
// that hold what an agent reads cannot disagree about which text that is.
func (c Capability) AgentText() string {
	if c.Agent != "" {
		return c.Agent
	}
	return c.Description
}

// Words returns the ID split into command segments, e.g. ["pg","table","list"].
func (c Capability) Words() []string { return strings.Split(c.ID, ".") }

// Arguments returns c's Positional inputs in the order the command line takes
// them: the required ones first, then the optional ones, each in the order c
// declares them. The CLI's usage line, its binder, its arity check,
// completion and `rta explain` all read this one order, and Validate holds a
// list argument to being the last of it.
//
// It is the order the usage line shows, and the only one it can show: a
// required slot after an optional one would not say which of the two a lone
// argument fills. The binder filled the slots in declaration order, so
// git.blame, which declares its optional repository before the file, read
// `rta git blame README` as the repository README and no file, and refused
// it as core.input.missing under a --help reading `rta git blame <file>
// [path]`. Required first is also the one order in which an optional
// argument can be left out: one bound before a required one never could be.
func (c Capability) Arguments() []Field {
	var required, optional []Field
	for _, f := range c.Inputs {
		switch {
		case !f.Positional:
		case f.Required:
			required = append(required, f)
		default:
			optional = append(optional, f)
		}
	}
	return append(required, optional...)
}
