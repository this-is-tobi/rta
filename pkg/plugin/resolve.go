package plugin

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strings"
	"time"
)

// Inputs are the layers Resolve merges, listed highest-precedence first — in
// the struct and in this comment, because the ordering *is* the security
// property and a positional parameter list is a swap the compiler cannot
// catch whose failure mode is a silent inversion.
//
// A nil field is a decision somebody typed, which is the argument the cfg
// parameter this replaced already made at length: three surfaces were found
// shadowing config by building values in a way that could never lose to it,
// and there is exactly one Resolve so a fourth cannot appear.
type Inputs struct {
	// Caller is what a person typed or an agent sent. It wins everything —
	// including the profile, so `--profile prod --host x` connects to x.
	Caller map[string]any

	// Profile is the operator's named connection, already resolved, keyed by
	// INPUT name rather than by Config key: internal/profile has done that
	// translation, and it is the only layer that may carry a Secret.
	Profile map[string]any

	// ProfileName is the profile in play, empty for none.
	//
	// Separate from Profile because an EMPTY profile map is still an active
	// profile: it is the *name*, not the contents, that switches the
	// namespace-wide environment layer off below.
	ProfileName string

	// Tunnel is the kind of forward the host opened on the profile's
	// connection for this call, TunnelNone for none. No layer either: it
	// rides with ProfileName onto the Request ResolveRequest builds, for a
	// handler that names the connection again (Request.Profile).
	Tunnel Tunnel

	// Coordinate is the `kube:` or `ssh:` coordinate Tunnel's forward was
	// opened on, scheme and all (Request.Coordinate): the host's, never sent to
	// the plugin. Read only beside a tunnel and a profile, since the host opens
	// a forward only on a profile's connection.
	Coordinate string

	// Fence is the allowlist the profile's connection states, keyed by
	// Field.Config key. Not a layer, though it sits in this struct: it never
	// overrides a value anybody supplied. It does two things, and Resolve does
	// only the first — an input a fence allows exactly one value of resolves to
	// that value when no layer and no config key states one, which is what
	// lets `only: {namespace: [staging]}` be the whole of a profile's
	// namespace — and CheckFence holds the answer to the list.
	//
	// It is carried on every surface that resolves for a connection, whether or
	// not that surface checks, because a surface that checks the fence and then
	// runs without it would run the input blank.
	Fence Fence

	// WholeScope lets the fence answer a scope that was left blank, as it does any
	// other input nobody filled (fenceDefault): one value is that value, and a list
	// is every value it allows. For a read, and nothing else.
	//
	// **Only where no grant stands in front of the call.** A grant is checked against
	// the record a call names, before the call is resolved, and a scope filled in
	// after that is a record the gate never saw — which is why the zero value, what an
	// agent's call has, leaves a blank scope blank for CheckFence to refuse. A person
	// at a terminal is asked by no gate, and the call that names none is the plain way
	// to say "what this environment reaches": refused, it left them typing every
	// namespace of the list on each line, and copying the list into each tile.
	//
	// Set by internal/profile (Hold) from the surface and in no other place, with the
	// Fence it goes with, so that the check of a call and its run cannot differ on it:
	// a check that filled the scope in front of a run that did not would send the
	// blank past the fence.
	WholeScope bool

	// Unfinished names the input whose value is still being typed, for a check
	// made on a call that is not complete: CheckFence leaves that value untested,
	// since what a box holds mid-typing is the start of a value and not a value of
	// the call. Only the value — a switch that widens the input is still held, being
	// a way past the fence whatever the input holds. Not a layer and not read by
	// Resolve; a surface that checks a finished call leaves it empty.
	Unfinished string

	// Login is another program's login, for the one input LoginProgram says it
	// fills. A layer of its own under the environment, which a person sets for one
	// shell and means, and over the configuration, which never holds a credential.
	//
	// Only what a person runs carries one (internal/ownlogin). It is left out of a
	// call a profile is in play for, which carries its own credential or none, and
	// of one HoldAmbient is set on, wherever that goes: the login was agreed for
	// the installed artifact and not for a build run in its place.
	Login Login

	// Config is the operator's plugins:<ns@pin> section, keyed by Field.Config.
	Config map[string]any

	// ConfigSection is the heading Config was written under — `pg@1a2b3c4d`
	// for a plugin pinned to its artifact, the bare namespace for a built-in
	// — so a refusal of a value from it names the line the operator has to
	// change. Built from the namespace, it named `plugins.pg.port` for a
	// section that has to be written `pg@<pin>:`, a key the file does not
	// have. Empty is the namespace, which is every built-in's heading.
	ConfigSection string

	// HoldAmbient keeps the ambient RTA_<NS>_<INPUT> credentials out of a call
	// that does not name where it goes (Capability.NamesEndpoint). Not a layer.
	// A surface sets it for a plugin whose operator section this run does not
	// apply — a `plugin dev` build run in place of an installed copy — since
	// the credential was exported for the destination that section names, and
	// without it the call goes to the plugin's own default.
	HoldAmbient bool
}

// Login is a program's login as a layer of a call: whose it is, and the token it
// gave for that call. A Token that is empty is a login that would be asked for and
// was not, which fills nothing and is still where the value would come from
// (Sources): what a form says of it before the call.
type Login struct {
	Program string
	Token   string
}

// Resolve turns the values a surface collected into the values a handler
// actually runs with: declared defaults filled in, numbers normalised to one
// Go type, an option typed in another case spelled as declared, and a number
// from the operator's config or profile held inside this capability's own
// range (clampInt says why those and not the caller's). What the declaration
// says a value may be — its type, its Options, its Min and Max — the host
// holds to after this, in CheckInputs, where a refusal can be returned.
//
// It exists because four surfaces build a Request and each was doing a
// different subset of that work. The CLI got it right by accident — cobra
// bakes defaults into the flag set, so collectValues reads them back — while
// the TUI and the dashboard filled defaults only when the caller supplied no
// values at all, so a tile pinned as
//
//	{id: sys.ps, with: {limit: 5}}
//
// dropped every *other* declared default on the floor and handed the handler
// zero values it had no way to distinguish from real ones. The same config
// worked from a shell, which is the worst version of a bug: the user's file
// is right, the capability is right, and only one surface is wrong.
//
// Normalising types is the second half of the same problem. The config loader
// decodes untyped non-negative YAML integers as uint64, which Request.Int did
// not recognise, so it returned 0 — again silently, and again only on the
// surface that reads config.
//
// Every surface that runs a handler builds its request with ResolveRequest,
// which is this with a note of where the operator's values came from for the
// one reader that has to say so; this alone is for the readers that run
// nothing — completion, a form's seed, dashboard add's check of what it is
// about to write. Nothing downstream has to know which of the values were
// declared or defaulted.
//
// Precedence is caller, then profile, then the namespace-wide environment
// fallback, then another program's login for the credential it fills, then the
// checkout rta works in for an input that declares it (Field.Checkout), then
// config, then Default. A handler reads
// req.String("host") and cannot tell which of the seven it got, which is the
// point: a config-backed input is an ordinary input, and so is a
// profile-backed one.
func Resolve(c Capability, in Inputs) map[string]any {
	out, _ := resolve(c, in)
	return out
}

// Layer is one of the layers Resolve merges.
type Layer int

// The layers, highest precedence first.
const (
	LayerCaller Layer = iota + 1
	LayerProfile
	LayerCheckout
	LayerEnvironment
	LayerLogin
	LayerConfig
	LayerDefault
)

// Source is the layer a resolved value came from, and that layer's own name for
// itself where it has one: the profile, the environment variable, or the program
// whose login it is.
type Source struct {
	Layer Layer
	Name  string
}

// Sources says where each input Resolve gives a value got it, by input name.
//
// For a screen that shows the values before the call they are for: a form whose
// host box reads db.internal is read differently when staging put it there, and
// the person looking at it cannot tell from the value. Asked of resolve itself,
// since a second reading of the layers would name a layer that did not win on the
// day one of the two was corrected.
//
// A value a connection's allowlist gave (fenceDefault) is the profile's: the list
// is a line of it. Which value won is never in the answer, so naming a layer shows
// nothing of what it holds.
func Sources(c Capability, in Inputs) map[string]Source {
	values, from := resolve(c, in)
	exported, fenced := exportedInputs(c, in), fencedInputs(c, in)
	login := loginInput(c, in)
	out := make(map[string]Source, len(values))
	for _, f := range c.Inputs {
		if _, held := values[f.Name]; !held && f.Name != login {
			continue
		}
		o, stated := from[f.Name]
		_, ambient := exported[f.Name]
		_, allowed := fenced[f.Name]
		switch {
		case in.Caller[f.Name] != nil:
			out[f.Name] = Source{Layer: LayerCaller}
		case o.checkout:
			out[f.Name] = Source{Layer: LayerCheckout}
		case o.key != "":
			out[f.Name] = Source{Layer: LayerConfig}
		case stated:
			out[f.Name] = Source{Layer: LayerProfile, Name: o.profile}
		case ambient:
			out[f.Name] = Source{Layer: LayerEnvironment, Name: LocalEnvVar(c.ID, f.Name)}
		case f.Name == login:
			out[f.Name] = Source{Layer: LayerLogin, Name: in.Login.Program}
		case allowed:
			out[f.Name] = Source{Layer: LayerProfile, Name: in.ProfileName}
		default:
			out[f.Name] = Source{Layer: LayerDefault}
		}
	}
	return out
}

// ResolveRequest is Resolve's values as a Request, carrying where each value
// the operator's config or profile supplied came from. A handler cannot read
// that and must not: it is for the host's own guard, whose refusal of such a
// value — an option none of the declared ones, a number written as text —
// was addressed to a flag nobody typed (see CheckInputs' fromSource).
//
// A surface that runs a handler builds its request with this rather than
// NewRequest(Resolve(...)); the two carry the same values. Written the
// second way, the note was dropped with no sign: every surface did that
// when this first existed, so the readdressed refusal it carries was
// reached by no call at all.
//
// It carries the profile in play and the tunnel opened on it as well
// (Request.Profile), which a handler may read: the name of the operator's
// connection, for an answer that names it again. Stamped here rather than
// by each surface, for the same reason as the note.
func ResolveRequest(c Capability, in Inputs, dryRun, yes bool) Request {
	values, from := resolve(c, in)
	req := NewRequest(values, dryRun, yes).WithProfile(in.ProfileName, in.Tunnel).WithTunnelStays(true)
	req.origins = from
	if req.Tunnel() != TunnelNone {
		req.coordinate = in.Coordinate
	}
	return req
}

// origin is where a value the operator stated came from: a config key, the
// profile that set it, or the checkout rta works in. Never the value.
type origin struct {
	key     string // the Field.Config key, for a value from the config
	section string // the heading that key sits under, "" for the namespace
	profile string // the profile's name, for a value from one
	// checkout is a value the remote of the git checkout rta works in
	// supplied (Field.Checkout).
	checkout bool
}

// fencedInputs is what the connection's allowlist answers by itself, by input
// name: the layer over the declared defaults (resolve).
func fencedInputs(c Capability, in Inputs) map[string]any {
	out := map[string]any{}
	for _, f := range c.Inputs {
		if allowed, fenced := in.Fence.of(f); fenced && fenceFills(c, f, in) {
			if v, filled := fenceDefault(f, allowed); filled {
				out[f.Name] = v
			}
		}
	}
	return out
}

// fenceFills reports whether the allowlist may answer f when nobody did: what a
// profile may fill, and the scope of a read where nothing checked a grant for the
// call (Inputs.WholeScope). A write names what it changes, whoever makes it. A file
// is the third clause of ProfileFillable and holds here for the reason it gives.
func fenceFills(c Capability, f Field, in Inputs) bool {
	return ProfileFillable(c, f) || (in.WholeScope && c.Safety == Read && f.Type != Path && IsScope(c, f))
}

// exportedInputs is what the host's environment answers, by input name: nothing
// while a profile is active, nor for a call whose destination nobody named, for
// the reasons resolve gives where it lays them.
func exportedInputs(c Capability, in Inputs) map[string]string {
	if in.ProfileName != "" || (in.HoldAmbient && !c.NamesEndpoint(in.Caller)) {
		return nil
	}
	out := map[string]string{}
	for _, f := range c.Inputs {
		if !f.Local || !f.EnvFallback {
			continue
		}
		if v, ok := os.LookupEnv(LocalEnvVar(c.ID, f.Name)); ok {
			out[f.Name] = v
		}
	}
	return out
}

// loginInput is the input of c that in's login fills, "" for none: the one the
// table names for the program, held to what the environment may fill, which is the
// channel an author offered for a credential of the host's.
func loginInput(c Capability, in Inputs) string {
	if in.Login.Program == "" || in.ProfileName != "" || in.HoldAmbient {
		return ""
	}
	program, input := LoginProgram(Namespace(c.ID))
	if program != in.Login.Program {
		return ""
	}
	for _, f := range c.Inputs {
		if f.Name == input && f.Type == Secret && f.Local && f.EnvFallback {
			return input
		}
	}
	return ""
}

func resolve(c Capability, in Inputs) (map[string]any, map[string]origin) {
	out := make(map[string]any, len(c.Inputs)+len(in.Caller))
	for _, f := range c.Inputs {
		if f.Default != nil {
			out[f.Name] = f.Default
		}
	}
	// An input the connection's fence allows one value of is that value, and a
	// list-shaped input is every value the fence allows (fenceDefault), when
	// nothing above this says otherwise. Over the declared default and under
	// every layer that states something: the operator who wrote a one-entry list
	// has said where this connection goes, and the plugin's own default is the
	// one answer that statement is there to replace — but a value somebody
	// supplied is theirs, and is held to the list afterwards (CheckFence), not
	// replaced by it. Written as a default and not as a profile value so that
	// the base `plugins:` section, the one layer a profile does not own, still
	// beats it and is then held to the list like any other value: a fence
	// narrows what the layers say and never rewrites them.
	//
	// Not for an input a profile may never fill (ProfileFillable): the one a
	// grant names as its scope is checked against the record the call names,
	// before this runs, and a default filled in afterwards would be a record
	// the gate never saw. Left unset it reads blank, and blank is outside the
	// list, so the call has to name the value and the gate sees it. A read that
	// no gate was in front of is the exception (Inputs.WholeScope).
	maps.Copy(out, fencedInputs(c, in))
	// Between the defaults and the caller's values, so it beats the first and
	// loses to the second — by position, not by a check. An earlier draft also
	// skipped an input the caller had supplied, which reads like the rule and
	// is dead: the loop below overwrites whatever this one wrote. A mutation
	// run removed it and nothing failed, which is the only way that kind of
	// line gets found.
	//
	// Only for inputs that declared a key: config cannot reach an input whose
	// author did not offer it, which is what keeps the reachable set a
	// property of the declaration — checkable before the process runs, and
	// printable by `rta explain` — rather than of whatever is in a file.
	//
	// from records which values the operator's own layers — this one and the
	// profile — supplied, for the clamp below (see clampInt) and for a
	// refusal to say where the value came from (ResolveRequest).
	from := map[string]origin{}
	// named is what a profile or the caller stated, which the checkout never
	// overrides: somebody named the record for this connection or this call.
	named := map[string]bool{}
	for _, f := range c.Inputs {
		if f.Config == "" {
			continue
		}
		if v, ok := lookupConfig(in.Config, f.Config); ok {
			out[f.Name] = v
			from[f.Name] = origin{key: f.Config, section: in.ConfigSection}
		}
	}
	if name := loginInput(c, in); name != "" && in.Login.Token != "" {
		out[name] = in.Login.Token
		delete(from, name)
	}
	// Local inputs that opted into it (EnvFallback), from the host's own
	// environment, under a name derived from the plugin's namespace:
	// RTA_<NS>_<INPUT>.
	//
	// This is the one way an external plugin can obtain a credential, and
	// until now there was none. The plugin process inherits an allowlist of
	// seven variable names (internal/pluginhost/env.go) and RTA_* is
	// deliberately not among them — a plugin that never reads a file must not
	// be able to exfiltrate an AWS session by starting up. Local meant only
	// "never accepted from a remote caller"; nothing ever *supplied* one, so
	// an external plugin declaring a Local Secret received the empty string.
	// Verified by building one: PGPASSWORD empty, the Local input empty.
	//
	// kv has resolved RTA_KV_PASSPHRASE and RTA_KV_IDENTITY by hand since it
	// was written, which is this convention already — implemented once,
	// written down nowhere, and available only to a built-in because a
	// built-in runs inside rta and sees rta's whole environment. That is a
	// second-class plugin, and there are none of those. Lifting it here
	// makes it the host's job for everyone.
	//
	// The name is derived, never declared, and that is the security property:
	// a plugin can only ever read variables under its own namespace's prefix.
	// A declared Env field would let a hostile declaration name
	// AWS_SECRET_ACCESS_KEY and have the host hand it over.
	//
	// Gated on EnvFallback, not on Local alone — a real bug this closed:
	// kv.get's --out is Local so an MCP caller can never
	// aim a revealed secret at an arbitrary file, but every Local field used
	// to resolve from the environment unconditionally, so an operator's own
	// RTA_KV_OUT silently redirected a legitimate, per-key-granted kv_get
	// call's response to disk instead of returning it — the exact thing
	// Local's own doc comment says a grant does not authorize. EnvFallback
	// is for the fields that actually are credentials (a passphrase, the key
	// that unlocks one); a field that only chooses a destination on this
	// machine should never be filled from anywhere but an explicit caller.
	//
	// Below the caller's values, because an explicitly typed credential beats
	// an ambient one, and above config, which refuses Secret inputs outright.
	//
	// **Skipped entirely while a profile is active**, and that is a security
	// rule rather than a tidiness one. RTA_<NS>_<INPUT> is bound to a
	// namespace, so it follows the connection wherever a profile points it:
	// an operator with RTA_PG_PASSWORD exported for their own database, whose
	// agent then names a profile aimed somewhere else, would have the host
	// pair a destination somebody else chose with a credential they did not
	// supply for it — the credential-redirect hole Local closes, rebuilt one
	// layer up.
	//
	// The whole layer, not just the inputs the profile happened to fill.
	// Skipping only the overlap leaves exactly the same shape: a profile that
	// sets `host` and no password still redirects the ambient one. A profile
	// carries its own credential (RTA_PROFILE_<P>_<INPUT>, which
	// internal/profile reads into in.Profile above) or it carries none and
	// the connection fails saying so.
	//
	// **And held while the call goes where nobody said** (HoldAmbient), the same
	// pairing one step over: a `plugin dev` run drops the section pinned to the
	// installed copy, and RTA_PROM_TOKEN, exported for the server that section
	// named, went to whatever listened on the plugin's default port. A call that
	// names its endpoint has been aimed by the person who typed it, and gets the
	// credential as it would anywhere.
	for name, v := range exportedInputs(c, in) {
		out[name] = v
		delete(from, name)
	}
	// The operator's named connection, above config and the ambient
	// environment because naming one is a more specific statement than either,
	// and below the caller because a person who typed --host meant it.
	//
	// Gated on ProfileFillable so the reachable set stays a property of the
	// declaration: a profile can never fill a Path, nor the input a capability
	// declares as its Scope, nor anything its author offered neither to
	// configuration nor as a credential.
	for _, f := range c.Inputs {
		if !ProfileFillable(c, f) {
			continue
		}
		if v, ok := in.Profile[f.Name]; ok && v != nil {
			out[f.Name] = v
			from[f.Name] = origin{profile: in.ProfileName}
			named[f.Name] = true
		}
	}
	// A nil from either of these layers is nothing given, and leaves what is
	// under it standing — the rule lookupConfig already applies to a config
	// key written with no value, and the one CheckInputs reads a present nil
	// by. Written over the default instead, it reached the handler as the
	// zero with no check between: a tile saying `with: {timeout: ~}` ran
	// net.ping with a timeout of 0, which is time.NewTicker(0) and a TUI
	// that exits, the crash the bounds exist to keep away.
	for k, v := range in.Caller {
		if v == nil {
			continue
		}
		out[k] = v
		delete(from, k)
		named[k] = true
	}
	// The record the checkout rta works in names (Field.Checkout), over the
	// config and the default and under anybody who named one. Last, and not
	// between the config and the profile, because which server the remote
	// has to be on is the EndpointURL input's final value, and a profile or
	// the caller may be what set it: decided any earlier, a remote on
	// github.com would fill a call a profile had aimed at an Enterprise
	// Server, naming a repository there that only shares the path.
	//
	// Never the Scope, which a grant is checked against (Field.Checkout), and
	// under a fence only a value it allows: the fence is the operator saying
	// which records this connection reaches, and a value outside it would
	// turn a call that ran into one CheckFence refuses.
	for _, f := range c.Inputs {
		if !CheckoutFills(c, f) || named[f.Name] {
			continue
		}
		v, ok := checkoutValue(c, f, out)
		if !ok {
			continue
		}
		if allowed, fenced := in.Fence.of(f); fenced && !FenceAllows(f, allowed, v) {
			continue
		}
		out[f.Name] = v
		from[f.Name] = origin{checkout: true}
	}

	byName := make(map[string]Field, len(c.Inputs))
	for _, f := range c.Inputs {
		byName[f.Name] = f
	}
	for name, v := range out {
		f, declared := byName[name]
		if !declared {
			continue
		}
		switch f.Type {
		case Int:
			if n, ok := toInt(v); ok {
				if _, stated := from[name]; stated {
					n = clampInt(n, f)
				}
				out[name] = n
			}
		case Float:
			if n, ok := toFloat(v); ok {
				if _, stated := from[name]; stated {
					n = clampFloat(n, f)
				}
				out[name] = n
			}
		case Duration:
			if d, ok := toDuration(v); ok {
				if _, stated := from[name]; stated {
					out[name] = clampDuration(v, d, f)
				}
			}
		case String:
			if s, ok := v.(string); ok {
				out[name] = canonicalOption(f, s)
			}
		case StringSlice:
			if len(f.Options) > 0 {
				out[name] = canonicalOptions(f, v)
			}
		}
	}
	for name, v := range out {
		out[name] = detached(v)
	}
	return out, from
}

// detached is v with every list and mapping in it copied, so what a request
// holds is its own.
//
// **Because a value's memory outlives the call it is handed to.** A list under
// the base plugins: section is the server's startup read, laid onto every call
// for the life of the process; a list under a profile's set: is the read a
// server answers from while the config file does not parse; a default is the
// declaration's own; a tile's with: is the dashboard the TUI keeps. A handler
// that sorted, appended into or rewrote a list it was handed — Values copies
// one level, not what is inside it — rewrote it for every later call, and under
// a profile moved the connection's fingerprint, so the operator's grant stopped
// matching. No handler does that today: this makes "no handler can" a property
// of the request rather than of an audit of every handler. The lists are an
// operator's few entries, so copying them per call costs nothing a call notices.
//
// The decoder's own containers are copied all the way down; a typed list is
// copied once, since what it holds is values.
func detached(v any) any {
	switch t := v.(type) {
	case []any:
		if t == nil {
			return v
		}
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = detached(e)
		}
		return out
	case map[string]any:
		if t == nil {
			return v
		}
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = detached(e)
		}
		return out
	case map[any]any:
		if t == nil {
			return v
		}
		out := make(map[any]any, len(t))
		for k, e := range t {
			out[k] = detached(e)
		}
		return out
	case []string:
		return slices.Clone(t)
	case []byte:
		return slices.Clone(t)
	}
	return v
}

// toInt accepts every shape an integer arrives in. YAML gives uint64, JSON
// gives float64, cobra gives int, and a plugin's own Default is whatever its
// author wrote — so the set is wider than it looks, and a value this does not
// recognise is left alone rather than replaced with a confident zero.
func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int8:
		return int(n), true
	case int16:
		return int(n), true
	case int32:
		return int(n), true
	case int64:
		return int(n), true
	case uint:
		return toInt(uint64(n))
	case uint8:
		return int(n), true
	case uint16:
		return int(n), true
	case uint32:
		return int(n), true
	case uint64:
		// Past what int holds the conversion wraps negative, and a bound
		// check would then read a YAML literal of 2^64-1 as "below the
		// minimum". Refused instead, like a value that is not a number.
		if n > math.MaxInt {
			return 0, false
		}
		return int(n), true
	case float32:
		return toInt(float64(n))
	case float64:
		// The same wall for JSON, which hands every number over as a
		// float64: outside int's range the conversion is whatever the CPU
		// does with it, and NaN converts to a confident zero.
		//
		// And a fraction is not a whole number. int(n) truncated it, so
		// `count: 2.5` in the config ran net.ping twice and `limit: 0.5`
		// became 0 and then, clamped, 1 — with doctor calling the file fine,
		// while `--count 2.5` and the same value over MCP were refused.
		if math.IsNaN(n) || n < math.MinInt || n >= math.MaxInt || n != math.Trunc(n) {
			return 0, false
		}
		return int(n), true
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i), true
		}
		// JSON may spell a whole number `5.0` or `1e2`, and decoded as a
		// float64 either one was read as the number it is. Int64 parses
		// digits alone, so the same value decoded with UseNumber was not
		// a number at all. Read the way a float64 is, fraction and wall
		// included.
		if x, err := n.Float64(); err == nil {
			return toInt(x)
		}
	}
	return 0, false
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case json.Number:
		if f, err := n.Float64(); err == nil {
			return f, true
		}
	default:
		if i, ok := toInt(v); ok {
			return float64(i), true
		}
	}
	return 0, false
}

// clampInt and clampFloat move a number from the operator's config or profile
// inside the range of the capability reading it. A number the caller sent on
// this call is never moved: CheckInputs refuses it, naming the range, because
// that caller asked this capability a question and the bound says which ones
// it answers.
//
// The operator's layers are different because one key is not one input. A
// namespace's config key serves every capability that declares it, and they
// do not share bounds: net's `timeout` is read by net.ping up to 300 seconds,
// net.dns, net.probe and net.send up to 120, and net.port and net.trace up to
// 60; fs's `limit` by fs.usage up to 1000 and fs.tree up to 500; and pg's by
// five capabilities with four different maxima. Refused like a caller's,
// `timeout: 90` — right for most of net — refused every net.port and net.trace
// call with a message about a flag nobody typed, and no single value could be
// right for the whole namespace. Held to each capability's own range, the
// file says "as long as you allow, up to 90" and every capability can answer.
//
// A value no accessor reads as a number is not moved, because there is no
// number to move: CheckInputs refuses it wherever it came from.
func clampInt(n int, f Field) int {
	if lo, ok := toInt(f.Min); ok && n < lo {
		n = lo
	}
	if hi, ok := toInt(f.Max); ok && n > hi {
		n = hi
	}
	return n
}

// clampDuration is clampInt for a Duration. A value inside the range is left as
// it was written; one outside it becomes the bound it crossed, as its author
// wrote that.
func clampDuration(v any, d time.Duration, f Field) any {
	if lo, ok := toDuration(f.Min); ok && d < lo {
		return f.Min
	}
	if hi, ok := toDuration(f.Max); ok && d > hi {
		return f.Max
	}
	return v
}

func clampFloat(n float64, f Field) float64 {
	if lo, ok := toFloat(f.Min); ok && n < lo {
		n = lo
	}
	if hi, ok := toFloat(f.Max); ok && n > hi {
		n = hi
	}
	return n
}

// canonicalOption returns the declared spelling of v when v names one of
// f's Options in another case — `--type mx` for a field that offers MX — and
// v unchanged otherwise, including when it names none of them, which is
// CheckInputs' to refuse.
//
// Normalised here, beside the numbers, so a handler reads one spelling of
// each value whatever a person typed: net.dns upper-cases its own input and
// the rest compare exactly, so `--encoding HEX` and `--proto TCP` meant
// different things to different handlers.
func canonicalOption(f Field, v string) string {
	if len(f.Options) == 0 || v == "" {
		return v
	}
	o, _ := f.CanonicalOption(v)
	return o
}

// canonicalOptions is canonicalOption over every shape a StringSlice value
// arrives in, each kept in its own shape. Only a []string was rewritten, and
// that is the shape of a flag and nothing else: a list from YAML — a config
// section, a tile's with:, a profile — or JSON arrives as []any, and a bare
// string is one value to Request.StringSlice, so the same `Alpha` that
// became `alpha` from the CLI was refused from a file as naming no option.
// The shape stays because the readers of the raw value — the grant gate
// among them — read each one on its own terms.
func canonicalOptions(f Field, v any) any {
	switch list := v.(type) {
	case []string:
		out := make([]string, len(list))
		for i, s := range list {
			out[i] = canonicalOption(f, s)
		}
		return out
	case []any:
		out := make([]any, len(list))
		for i, e := range list {
			if s, ok := e.(string); ok {
				e = canonicalOption(f, s)
			}
			out[i] = e
		}
		return out
	case string:
		return canonicalOption(f, list)
	}
	return v
}

// CanonicalOption reports whether s names one of f's Options, exactly or in
// another case, and returns it spelled the way f declares it — s itself when
// it names none. The one rule for what counts as naming an option, exported
// for the host's other readers of a value before a run: `rta doctor` over a
// config file, and `rta profile set` and `rta dashboard add` over what they
// write, which reported or stored a spelling every run accepted and rewrote.
func (f Field) CanonicalOption(s string) (string, bool) {
	if slices.Contains(f.Options, s) {
		return s, true
	}
	for _, o := range f.Options {
		if strings.EqualFold(o, s) {
			return o, true
		}
	}
	return s, false
}

// lookupConfig is the value cfg states at a dotted key: written as one key,
// which is how the host hands a plugins: section over (flattened, a path
// stated twice refused, internal/pluginconf), or nested one map per segment,
// which is how any other caller may hold it.
//
// Both map shapes when nested, because goccy-yaml decodes a nested block as
// map[string]any and anything that has been through a JSON round trip or an
// older decoder can hand back map[any]any. A key that runs out of map before
// it runs out of segments is simply absent: a key nothing reads is refused
// once, against the whole catalogue, before any call (internal/pluginconf).
func lookupConfig(cfg map[string]any, key string) (any, bool) {
	if cfg == nil || key == "" {
		return nil, false
	}
	if v, ok := cfg[key]; ok {
		switch v.(type) {
		case map[string]any, map[any]any, nil:
			return nil, false
		}
		return v, true
	}
	cur := any(cfg)
	for _, seg := range strings.Split(key, ".") {
		switch m := cur.(type) {
		case map[string]any:
			v, ok := m[seg]
			if !ok {
				return nil, false
			}
			cur = v
		case map[any]any:
			v, ok := m[seg]
			if !ok {
				return nil, false
			}
			cur = v
		default:
			return nil, false
		}
	}
	// A nested block is a namespace, not a value: handing a map to
	// Request.String would stringify a Go map into somebody's connection.
	switch cur.(type) {
	case map[string]any, map[any]any, nil:
		return nil, false
	}
	return cur, true
}

// LocalEnvVar is the environment variable a Local input is filled from:
// RTA_<NAMESPACE>_<INPUT>, uppercased, with a dash of the input as an underscore
// and one of the namespace as two.
//
// Two, because the name has to say where the namespace ends. With one, the
// `secret-id` of vault and the `id` of a plugin called vault-secret were the same
// variable, and the credential exported for the one was handed to the other.
// Neither name holds an underscore of its own (nameRe, fieldRe) and an input
// begins with a letter, so a namespace makes its underscores in pairs, the first
// odd run of them is where it ends, and no two inputs of two plugins share a
// variable, whichever plugins there are.
//
// Exported because it is a contract with plugin authors and with operators,
// not an implementation detail: `rta explain` prints it, so the answer to
// "how do I give this plugin its password" is on the page describing the
// capability rather than in a plugin's README.
func LocalEnvVar(capID, input string) string {
	ns, _, _ := strings.Cut(capID, ".")
	return "RTA_" + envToken(strings.ReplaceAll(ns, "-", "--")) + "_" + envToken(input)
}

// exampleNumber is a number for a hint to show, one the field takes: its
// default, or an edge of its range, or fallback. The value itself is never
// quoted back (see StatedTypeProblem), and a fixed example read as advice:
// `5432` beside a limit that runs from 1 to 100 names a value every call
// would refuse.
func exampleNumber(f Field, fallback string) string {
	for _, v := range []any{f.Default, f.Min, f.Max} {
		if _, ok := f.Range(v); v != nil && ok {
			return NumberText(v)
		}
	}
	return fallback
}

// StatedTypeProblem reports why a value written in a configuration file will
// not reach a handler as the type f declares, and how to write it instead.
// Both are empty when the value is fine.
//
// **The failure this names used to be silent, and it pointed the wrong
// way.** Resolve normalises the shapes an integer legitimately arrives in
// (uint64 from YAML, float64 from JSON) and leaves anything else alone rather
// than replacing it with a confident zero — right for Resolve, because a
// value it does not recognise is not its to invent. But the accessor
// downstream is a type assertion, so what a handler read was the zero:
// Request.Bool on the string "true" is false, and Request.Int on "5432" is 0
// with the declared default already overwritten. YAML makes it easy to hit
// without noticing: `tls: "true"` is a string because somebody quoted it, and
// `tls: yes` is a string because YAML 1.2 stopped treating it as a boolean.
// Both left a connection running without the transport security its own
// configuration states.
//
// The host refuses every such value now (CheckInputs), so `port: "5432"` and
// `tls: yes` fail every call rather than connecting to port 0 or in
// plaintext. That makes them loud, not fine — reported here all the same,
// once, before any call does, and the ground on which a profile carrying one
// is refused before it is used.
//
// Deliberately no coercion. Reading "true" as true would fix the quoted case
// and then have to answer for "yes", "on", "1" and "TRUE", and every answer
// is a guess about a value that decides whether a connection is encrypted.
// The value gets reported and the operator writes what they meant.
//
// The value itself is never echoed — only its shape. This runs over
// configuration the operator wrote, and a message quoting it would be one
// mistyped block away from printing a credential.
func StatedTypeProblem(f Field, v any) (problem, hint string) {
	// A key written with nothing after it is the one shape that is not read
	// as the zero: lookupConfig drops it, and Resolve skips a nil from a
	// profile or a caller, so the input runs exactly as if the key were not
	// there — its default, or the layer below. Reported as "the handler would
	// read 0" (or false, or an empty string), doctor told an operator with
	// `tls:` left empty that the connection ran unencrypted while it ran with
	// the declared default, and sent them to quote a number that was never
	// the problem. Still a problem, because the file states a value the run
	// does not use, and internal/profile refuses a profile whose `set:`
	// carries one — which is also why the sentence claims nothing about how
	// a call then runs: through a profile, it is refused.
	if v == nil && slices.Contains(fieldTypes, f.Type) {
		return "is written with no value, so it sets nothing", "write a value, or remove the key"
	}
	switch f.Type {
	case Int:
		if _, ok := toInt(v); ok {
			return "", ""
		}
		if fractional(v) {
			return "is a fractional number where a whole number is declared — every call reading it is refused",
				"write a whole number"
		}
		if statedShape(v) == "a number" {
			// uint64 past MaxInt from YAML, 1e300 from JSON: a number, and
			// "written as a number where an integer is declared" would read
			// as a contradiction to whoever wrote it.
			return "is a number past what an integer holds — every call reading it is refused",
				"write a whole number the input's range allows"
		}
		n := exampleNumber(f, "5")
		return statedRefusal(v, "an integer"),
			"write it as a bare number: `" + n + "`, not `\"" + n + "\"`"
	case Float:
		if _, ok := toFloat(v); ok {
			return "", ""
		}
		n := exampleNumber(f, "1.5")
		return statedRefusal(v, "a number"),
			"write it as a bare number: `" + n + "`, not `\"" + n + "\"`"
	case Bool:
		if _, ok := v.(bool); ok {
			return "", ""
		}
		return statedRefusal(v, "a boolean"),
			"write it unquoted as `true` or `false` — a quoted `\"true\"` is a string, " +
				"and so is a bare `yes`"
	case Duration:
		if _, ok := v.(time.Duration); ok {
			return "is a Go time.Duration, which every surface would show as a count of nanoseconds",
				"declare it as text with its unit, as `\"30s\"`"
		}
		if _, ok := toDuration(v); ok {
			return "", ""
		}
		if bareNumber(v) {
			return "is a bare number, which does not say its unit — every call reading it is refused", durationHint
		}
		if text, isText := v.(string); isText && text != "" {
			return "is text that is not a duration — every call reading it is refused", durationHint
		}
		return statedRefusal(v, "a duration"), durationHint + " — a bare number does not say its unit"
	case StringSlice, SecretSlice:
		switch v.(type) {
		case []string, []any, string:
			return "", ""
		}
		return statedRefusal(v, "a list"),
			"write it as `[a, b]`, as a `- ` list, or as one bare value"
	case String, Text, Path, Secret:
		if _, ok := v.(string); ok {
			return "", ""
		}
		return statedRefusal(v, "text"),
			"quote it, so it is read as text rather than as a number, a boolean or a date"
	}
	// A type this does not know is a field Validate would have refused. No
	// opinion is the right answer: inventing a problem about a declaration
	// nothing here understands would be a report the run does not make.
	return "", ""
}

// fractional reports whether v is a finite number with a fraction, which no
// Int reads (toInt).
func fractional(v any) bool {
	x, ok := toFloat(v)
	return ok && !math.IsInf(x, 0) && x != math.Trunc(x)
}

// statedRefusal says what v was written as, where the field declares want,
// and that the host refuses it (CheckInputs) rather than let a handler read
// it as the zero.
func statedRefusal(v any, want string) string {
	return "is written as " + statedShape(v) + " where " + want +
		" is declared — every call reading it is refused"
}

// statedShape names what a decoded value arrived as, in the words somebody
// reading their own YAML would use. Never its contents.
func statedShape(v any) string {
	switch v.(type) {
	case nil:
		return "nothing"
	case string:
		return "text"
	case bool:
		return "a boolean"
	case int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64,
		float32, float64, json.Number:
		return "a number"
	case []string, []any:
		return "a list"
	case map[string]any, map[any]any:
		return "a block"
	}
	return "a " + fmt.Sprintf("%T", v)
}
