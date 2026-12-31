// Package profile resolves an operator's named environments.
//
// A profile is a named overlay across several pinned plugins' already-declared
// inputs: everywhere "proj1-staging" is, in one name. It is the human's fast
// switch (`rta use proj1-staging`), the unit an agent's permission is granted
// against, and — while one is switched on — the bound on what agents may reach
// at all. Those are deliberately the same object: a permission model people
// find quick to use is one they actually turn on, and the alternative — a
// separate agent-policy block — is a second set of rules that never expires and
// therefore never gets renewed.
//
// The package is split by what a function may do, and the split is
// load-bearing. Bind is pure — config file and process environment, no
// process, no socket, no store — which is what makes it safe on the
// completion surface, resolved on every keystroke, and inside the TUI's form
// seed, which has neither a context nor an error return. Fill is Bind plus
// everything that has to be *done* rather than read — the fetching a
// `secrets:` block asks for, the credentials read out of a cluster, and the
// port-forward a `kube:` coordinate names — so it takes a context, returns a
// teardown, and is called only where a handler is actually about to run with
// somebody waiting: never from completion, and over MCP never before the grant
// gate has approved the call. A hole in a cluster's network boundary must not
// be opened for a call that is about to be refused.
package profile

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/frames"
	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/tunnel"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Origin answers where a namespace came from. The same shape
// pluginconf.Origin has, and the same one registry.Registry.Origin and
// mcp.Options.Origin already satisfy.
type Origin func(namespace string) (registry.Origin, bool)

// Installed is what resolving a profile has to know about this machine: where
// a namespace came from, and what its capabilities declare.
//
// *registry.Registry satisfies it and is the only implementation there will
// ever be. It is an interface so that the two halves travel together: they were
// separate for a while, with Lookup taking only Origin, and the cost was
// precise — Check could see that `hsot: typo.internal` reaches nothing and
// Lookup could not, so a misspelled host was reported as invalid by `rta
// profile list` and resolved anyway by every path that runs a command. The call
// then went to the plugin's *base* connection while the operator believed they
// were on staging, which is the exact shape of the failure profiles exist to
// prevent.
//
// A nil Installed resolves nothing and therefore refuses every external
// plugin's profiles, which is the right zero for a gate: a caller who forgets
// to wire it loses profiles rather than losing the check.
//
// RefusedBy is what the plugin declares and this rta refuses to run. Required,
// where the interfaces below are optional, because it does not word a refusal: it
// decides whether there is one. A profile names a connection to the whole of a
// plugin, and an Installed that kept quiet about a part of it would have every
// line written for that part refused as one nothing reads.
type Installed interface {
	Origin(namespace string) (registry.Origin, bool)
	Capabilities() []plugin.Capability
	RefusedBy(namespace string) []registry.Refused
}

// Declared is implemented by an Installed that also holds the plugins'
// declarations, as the registry does: what a key nothing reads is told it was
// renamed to (plugin.Plugin.Renamed). Optional and asserted, like withheld
// below, since it only words a refusal.
type Declared interface {
	Plugins() []plugin.Plugin
}

// renamedOf is the Renamed table of the plugin inst declares under ns, nil
// when inst cannot say.
func renamedOf(inst Installed, ns string) map[string]string {
	d, ok := inst.(Declared)
	if !ok {
		return nil
	}
	for _, p := range d.Plugins() {
		if p.Name == ns {
			return p.Renamed
		}
	}
	return nil
}

// withheld is implemented by an Installed that also knows which artifacts
// discovery found and refused to launch.
//
// Optional, and asserted rather than required, because it exists only to tell
// two causes apart in a sentence: a plugin that is not there, and a plugin
// that is there and has not been approved. An Installed that cannot say gets
// the older, weaker wording rather than a compile error, and the registry —
// which is the usual implementation and legitimately knows nothing about
// trust — stays as it is.
type withheld interface {
	Untrusted(namespace string) bool
}

// advising is implemented by an Installed that can say what to do about a
// plugin it does not have: that the name is one rta ships and `rta plugin
// install` gets it, or that the plugin is there and failed to start.
//
// Optional for the reason withheld is: the wording is the only thing that
// changes, and the registry knows nothing of where plugins come from. "" is
// no advice, and the generic pointer stands.
type advising interface {
	MissingHint(namespace string) string
}

// Lookup finds the profile called name and confirms it may be used for c.
//
// Every failure is the same shape and, over MCP, the same *text*: an unknown
// profile and a profile belonging to another plugin must not be
// distinguishable by an agent, or the refusal becomes an oracle for the
// operator's connection inventory. The caller decides how much to say — this
// returns a code and a message, and internal/mcp replaces the message with a
// generic one.
func Lookup(cfg config.Config, c plugin.Capability, ref string, inst Installed) (config.Connection, *view.Error) {
	ns := plugin.Namespace(c.ID)
	none := config.Connection{}
	// The reference splits into the profile and, optionally, which instance
	// of this plugin inside it: `staging` or `staging/analytics`. Split
	// first, because everything profile-level below is about the name — the
	// instance only matters once the profile's entries for ns are in hand.
	name, instance := config.SplitRef(ref)
	if !config.ValidRef(ref) {
		return none, view.Errorf("core.profile.invalid",
			"%q is not a valid profile reference", ref).
			WithHint("a name — lowercase letters, digits and dashes, starting with a letter " +
				"or digit — optionally followed by /<instance> to pick one of several " +
				"connections to the same plugin")
	}
	p, ok := cfg.Profiles[name]
	if !ok {
		return none, view.Errorf("core.profile.unknown",
			"no profile named %q", name).
			WithHint(configured(cfg, ns))
	}
	// A profile from ./.rta.yaml is refused rather than ignored. Ignoring it
	// would silently run the call against the base connection, which is the
	// one outcome nobody asked for: the operator who wrote the profile thinks
	// they are talking to it.
	if !p.Trusted() {
		return none, view.Errorf("core.profile.untrusted",
			"profiles in a working-directory config file are not honoured").
			WithHint("a profile names somewhere else, so it is only read from the config " +
				"path rta owns — set $RTA_CONFIG to name this file deliberately")
	}
	if unknown := p.UnknownKeys(); len(unknown) > 0 {
		return none, view.Errorf("core.profile.unknownkey",
			"profile %q has %s, which nothing reads", name, strings.Join(unknown, ", ")).
			WithHint(profileKeysHint(unknown))
	}
	// Ahead of resolution, deliberately: two entries for one namespace and
	// instance — a stale pin left beside its replacement, most realistically
	// — is not something first-match-by-sort-order can answer for. Silently
	// resolving through whichever one sorts first is exactly how Check
	// reports a profile broken while a call through it quietly succeeds
	// anyway, which the doc comment above states this function must not
	// allow: "Lookup refuses what Check reports." Scoped to the entry this
	// call addresses: a duplicated `pg/analytics` does not break a call for
	// the pg default, though Check still reports it.
	addressed := ns
	if instance != "" {
		addressed = ns + "/" + instance
	}
	if dups := p.DuplicateNamespaces(); slices.Contains(dups, addressed) {
		return none, view.Errorf("core.profile.duplicate",
			"profile %q names %s more than once", name, addressed).
			WithHint("`rta profile show " + name + "` lists every entry — remove the one that no longer applies")
	}
	var (
		key     string
		conn    config.Connection
		covered bool
	)
	switch {
	case instance != "":
		key, conn, covered = p.ForInstance(ns, instance)
		if !covered && p.Covers(ns) {
			// The profile covers the plugin; the label is what missed. Told
			// apart from silence because the fix is different: a mistyped
			// label wants the list, not "configure pg".
			return none, view.Errorf("core.profile.instance",
				"profile %q has no %s instance called %q", name, ns, instance).
				WithHint("it has: " + strings.Join(InstanceRefs(p, name, ns), ", "))
		}
	case p.Ambiguous(ns):
		// Several labeled connections and no default. Picking one by sort
		// order would send the call to whichever database's label happens to
		// alphabetize first, so the caller is asked to say which — this is
		// the refusal that makes a labeled entry addressable at all.
		return none, view.Errorf("core.profile.instance.required",
			"profile %q holds several %s connections, so a call must name which one", name, ns).
			WithHint("one of: " + strings.Join(InstanceRefs(p, name, ns), ", "))
	default:
		key, conn, covered = p.For(ns)
	}
	if !covered {
		return none, view.Errorf("core.profile.mismatch",
			"profile %q says nothing about %s", name, ns).
			WithHint(configured(cfg, ns))
	}
	// A labeled key whose label does not parse is refused as what it is; it
	// would otherwise surface as the pin check misreading `pg/x_y` as a
	// namespace nothing registered.
	if _, keyInst, _ := config.SplitKey(key); keyInst != "" && !config.ValidInstance(keyInst) {
		return none, view.Errorf("core.profile.instance.invalid",
			"profile %q, under %s: %q is not a valid instance label", name, key, keyInst).
			WithHint("lowercase letters, digits and dashes, starting with a letter")
	}
	if !plugin.Profilable(c) {
		return none, view.Errorf("core.profile.unusable",
			"%s has no input a profile could fill", c.ID).
			WithHint("a profile overlays inputs a plugin offered to configuration; this " +
				"capability offers none")
	}
	if unknown := conn.UnknownKeys(); len(unknown) > 0 {
		return none, view.Errorf("core.profile.unknownkey",
			"profile %q, under %s, has %s, which nothing reads",
			name, key, strings.Join(unknown, ", ")).
			WithHint(connectionKeysHint(unknown))
	}
	if twice := conn.Twice(); len(twice) > 0 {
		return none, view.Errorf("core.profile.twice",
			"profile %q, under %s, states `%s` twice, as one key and inside a block", name, key, twice[0]).
			WithHint(twiceHint)
	}
	if bad := conn.BadSecretRefs(); len(bad) > 0 {
		return none, view.Errorf("core.profile.secret.scheme",
			"profile %q: %s under %s names no source", name, strings.Join(bad, ", "), key).
			WithHint("write it as " + refSources + " — a bare name would be ambiguous, " +
				"and guessing is not something to do about a credential")
	}
	if p.BadTTL() {
		return none, view.Errorf("core.profile.ttl",
			"profile %q has ttl %q, which is not a duration", name, p.TTL).
			WithHint("write it as `30m`, `2h`, `12h` — or remove it for no deadline")
	}
	// The tunnel parses, checked here and reported by Check, so a typo is
	// found before the call that needs it rather than during. The network
	// questions — does the context exist, does the bastion answer — are left
	// to the open, because asking them here would spawn a kubectl or an ssh
	// per profile on a path people run while something is already broken.
	if verr := checkTunnel(conn); verr != nil {
		return none, view.Errorf("core.profile.tunnel",
			"profile %q, under %s: %s", name, key, verr.Message).WithHint(verr.Hint)
	}
	// A coordinate the plugin cannot be pointed at is refused, not warned
	// about. Without this, the forward is opened, fills nothing, and the call
	// proceeds to the plugin's own default host — real data from the wrong
	// server, under a badge naming the cluster. That is the failure profiles
	// exist to prevent, and it is exactly what a stale plugin binary produces:
	// endpoint roles are declared by the artifact, so a plugin built before
	// they existed declares none. `rta profile show` had this sentence as an
	// advisory "problem" row while every run sailed past it — page-versus-run
	// drift, fifth recorded instance, in the direction that hides the failure.
	//
	// Only when the declaration was actually read. An unregistered namespace
	// falls through to the pin check below, which names the real problem —
	// and refuses just the same, so nothing is loosened by declining to
	// guess here.
	fillable, declRead := tunnellable(config.PluginNamespace(key), inst)
	if conn.TunnelTLS && declRead && !takesURL(config.PluginNamespace(key), inst) {
		return none, view.Errorf("core.profile.tunnel.tls.unused",
			"profile %q, under %s: %s", name, key, tunnelTLSUnused(config.PluginNamespace(key))).
			WithHint(tunnelTLSUnusedHint)
	}
	if conn.Tunnelled() && declRead && !fillable {
		return none, view.Errorf("core.profile.untunnellable",
			"profile %q: %s declares no input a tunnel can fill, so the forward would "+
				"be opened and ignored", name, config.PluginNamespace(key)).
			WithHint("the call would reach the plugin's own destination, not the tunnel. " +
				"`rta profile set " + name + " --plugin " + config.PluginNamespace(key) +
				" --direct` removes the `" + conn.TunnelKey() + ":` line — a plugin that " +
				"reaches its service another way needs no forward, and one that dials but " +
				"predates endpoint roles needs rebuilding instead")
	}
	// The pin, enforced here and not only reported by Check.
	//
	// This was the whole point of pinning and it was briefly advisory: `rta
	// profile list` printed "invalid" for an unpinned profile while the very
	// same profile resolved and connected. A check that appears on a report and
	// not on the path that uses the value is not a check — it is a label. And
	// the thing it labels is the one that matters most here: registration is
	// first-come and $PATH decides the order, so an unpinned profile hands
	// whichever binary answered to "pg" the operator's stated connection.
	if verr := checkPin(key, inst); verr != nil {
		return none, verr
	}
	// And the `set:` block, enforced here for the same reason and not only
	// reported. A key nothing reads is a value the operator believes is in
	// effect: `hsot: staging.db.internal` resolves to nothing, and the call
	// reaches whatever the plugin's own configuration says — production, if
	// that is what the base section holds — while `rta profile show` prints
	// the connection they meant.
	if problems := checkSet(name, key, conn, ns, inst); len(problems) > 0 {
		return none, view.Errorf("core.profile.set",
			"profile %q: %s", name, problems[0].Reason).WithHint(problems[0].Hint)
	}
	// And the fence beside it. A list that cannot hold what it says — an entry
	// of the wrong type, a `set:` value outside it — is a boundary the operator
	// believes is drawn and no call is held to, so it is refused rather than
	// applied in part.
	if problems := checkOnly(name, key, conn, ns, inst); len(problems) > 0 {
		return none, view.Errorf("core.profile.only",
			"profile %q: %s", name, problems[0].Reason).WithHint(problems[0].Hint)
	}
	// And the `secrets:` block, for the same reason: a mapping that can never
	// take effect is a credential the operator believes is in play and is not.
	if problems := checkSecretRefs(name, key, conn, ns, inst); len(problems) > 0 {
		return none, view.Errorf("core.profile.secrets",
			"profile %q: %s", name, problems[0].Reason).WithHint(problems[0].Hint)
	}
	return conn, nil
}

// repinHint is the command that writes the installed pin into every entry
// that names the plugin. The refusals of a pin say which pin is the installed
// one, which is the half to type by hand into one file; this is the half that
// does it for all of them, and an upgrade leaves all of them behind at once.
func repinHint(ns string) string {
	return "`rta profile repin --all --plugin " + ns + "` points every profile at it"
}

// repinTail is what a refusal of a pin adds after saying which pin is in force:
// the command that repoints the profiles at it, or for a build made for one run
// that no profile should be repointed at, what the refusal means for the
// entry. The same command typed in that run would write the digest of a build
// made for that run only into every entry that names the plugin.
func repinTail(ns string, o registry.Origin) string {
	if o.Dev {
		return "; an entry pinned to an installed build is not used in this run"
	}
	return "; " + repinHint(ns)
}

// checkPin confirms a profile's plugin key names the artifact that is actually
// installed.
//
// A nil origin resolves nothing and therefore refuses every external plugin,
// which is the right zero value for a gate: a caller who forgets to wire it
// loses profiles rather than losing the check.
func checkPin(key string, inst Installed) *view.Error {
	ns, _, pin := config.SplitKey(key)
	pinned := pin != ""
	var (
		o     registry.Origin
		known bool
	)
	if inst != nil {
		o, known = inst.Origin(ns)
	}
	switch {
	case !known:
		// Installed and refused is a different problem from not installed, and
		// it is the one an operator hits by rebuilding a plugin: trust is keyed
		// on the digest, so a rebuild drops the approval and the plugin stops
		// registering. Told "not a registered plugin", they go looking for a
		// missing install — and the environment naming it is refused whole, so
		// one rebuilt plugin can take four working ones off the air.
		if w, ok := inst.(withheld); ok && w.Untrusted(ns) {
			return view.Errorf("core.profile.untrustedplugin",
				"profile names %q, which is installed and has not been run", ns).
				WithHint("`rta plugin trust " + ns + "` approves the artifact; rebuilding a " +
					"plugin changes it, so it needs approving again")
		}
		hint := "`rta plugin list` shows what is installed, including anything found and not run"
		if a, ok := inst.(advising); ok {
			if advice := a.MissingHint(ns); advice != "" {
				hint = advice
			}
		}
		return view.Errorf("core.profile.unknownplugin",
			"profile names %q, which is not a registered plugin", ns).WithHint(hint)
	case !o.External():
		if pinned {
			return view.Errorf("core.profile.pinned",
				"%q is built in and has no artifact to pin", ns).
				WithHint("write it as `" + ns + ":`")
		}
	case !pinned:
		what, hint := strconv.Quote(ns)+" is an installed plugin", "write it as `"+ns+"@"+o.Short()+":`"
		if o.Dev {
			what, hint = o.Called(ns)+" is not built in", o.Which(ns)+"; pin the entry to the build you install"
		}
		return view.Errorf("core.profile.unpinned", "%s, so a profile entry for it must name the artifact", what).
			WithHint(hint)
	case len(pin) < registry.MinPinLen:
		// Below the floor every digest-prefix match shares
		// (registry.MinPinLen): short enough to be cheap to grind, which
		// turns "survives a rebuild without silently re-trusting a different
		// artifact" — pinning's whole point — back into trusting whatever
		// currently answers to the name. Every writer of a profile entry
		// (profileset.go, the TUI, explain.go) already always emits the
		// whole short digest (registry.ShortLen); this only closes a
		// hand-written or copy-truncated one.
		return view.Errorf("core.profile.shortpin",
			"this profile's pin for %q is too short to trust", ns).
			WithHint(o.Which(ns) + " — at least " + strconv.Itoa(registry.MinPinLen) + " hex characters" + repinTail(ns, o))
	case !strings.HasPrefix(o.Digest, pin):
		return view.Errorf("core.profile.stalepin",
			"this profile's pin does not match %s", o.Called(ns)).
			WithHint(o.Which(ns) + repinTail(ns, o))
	}
	return nil
}

// Ambient resolves the switched-on profile for one capability, and is silent
// when it has nothing to say about that plugin.
//
// The difference from Lookup is entirely about how the name arrived. `--profile
// proj1-prod` on a command that pg does not appear in is a mistake worth
// stopping: somebody asked for something that cannot happen. But being switched
// on to proj1-prod and running `rta sys disk` is not a mistake at all — an
// environment does not have to contain every plugin, and refusing there would
// make switching on cost you every command the profile is silent about.
//
// So a profile that says nothing about this namespace yields "", and the call
// runs against the base configuration exactly as it would with nothing switched
// on. A profile that says something *broken* about it still fails, because that
// is a statement, and running somewhere else instead is the wrong answer
// delivered confidently.
//
// And so does a profile the config does not have (Gone), which says nothing about any
// plugin and is not one that is silent: nobody can say what it covered.
//
// A reference, not only a name — `staging/analytics` as well as `staging` —
// split the way Lookup splits it. A switch is always a bare name (`rta use`
// refuses an instance), but the TUI's picker offers the refs a call would
// accept, and it offers `staging/analytics` exactly when the bare name is
// what Lookup refuses: several labeled entries and no default. Looking the
// whole ref up as a profile name found nothing, so a picked instance was
// silence — the form opened on the base configuration under a picker
// naming the instance, while the run itself went through Lookup and reached
// it. The screen and the call disagreeing, in the direction that hides it.
func Ambient(cfg config.Config, c plugin.Capability, ref string, inst Installed) (string, config.Connection, *view.Error) {
	if ref == "" || !plugin.Profilable(c) {
		return "", config.Connection{}, nil
	}
	p, known := cfg.Profiles[config.RefName(ref)]
	if !known {
		return "", config.Connection{}, Gone(cfg, config.RefName(ref))
	}
	if !p.Covers(plugin.Namespace(c.ID)) {
		return "", config.Connection{}, nil
	}
	conn, verr := Lookup(cfg, c, ref, inst)
	if verr != nil {
		return "", config.Connection{}, verr
	}
	return ref, conn, nil
}

// Gone is the refusal of a call made while the profile called name is switched on and
// the config has none of that name: renamed or taken out of the file by hand, or
// switched on under another config file than this one. `rta profile rm` switches the one
// it removes off, so nobody meant to be here.
//
// A refusal, where running on the base configuration would be one more place to be
// wrong about: `rta use` goes on saying that the profile is on.
func Gone(cfg config.Config, name string) *view.Error {
	hint := "`rta use --off` switches it off"
	if listed := Listed(cfg); listed != "" {
		hint += ", `rta use <profile>` switches to another — configured: " + listed
	}
	return view.Errorf("core.profile.unknown", "%s is switched on, and the config has no profile of that name",
		plugin.ListedName(name)).WithHint(hint)
}

// Listed is the names of the profiles the config has, for a sentence that offers them,
// and "" where it has none.
func Listed(cfg config.Config) string {
	names := cfg.ProfileNames()
	for i, n := range names {
		names[i] = plugin.ListedName(n)
	}
	return strings.Join(names, ", ")
}

// originOf and capabilitiesOf read an Installed that may be nil, which is the
// state a caller who forgot to wire one leaves behind. Both answer "nothing is
// installed", so the failure is lost profiles rather than lost checks.
func originOf(inst Installed, ns string) (registry.Origin, bool) {
	if inst == nil {
		return registry.Origin{}, false
	}
	return inst.Origin(ns)
}

func capabilitiesOf(inst Installed) []plugin.Capability {
	if inst == nil {
		return nil
	}
	return inst.Capabilities()
}

// runningIn is the capabilities of ns this rta runs.
func runningIn(ns string, inst Installed) []plugin.Capability {
	var out []plugin.Capability
	for _, c := range capabilitiesOf(inst) {
		if plugin.Namespace(c.ID) == ns {
			out = append(out, c)
		}
	}
	return out
}

// declaredIn is every capability of ns, the ones this rta refuses to run among
// them: what decides whether a line of a profile means anything to the plugin. A
// profile that is good with a newer rta is good with this one, and what is said
// for a refused capability alone is left unused rather than held against the ones
// beside it. A line that nothing in the plugin could use is refused by both.
func declaredIn(ns string, inst Installed) []plugin.Capability {
	if inst == nil {
		return nil
	}
	return registry.Declared(runningIn(ns, inst), inst.RefusedBy(ns))
}

// InstanceRefs renders a profile's entries for one namespace the way a call
// would name them — `staging` for the default, `staging/analytics` for a
// labeled one — so a hint about instances is in the grammar the fix uses.
// For a person at a terminal; internal/mcp discards hints.
func InstanceRefs(p config.Profile, name, ns string) []string {
	labels := p.Instances(ns)
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		if l == "" {
			out = append(out, name)
			continue
		}
		out = append(out, name+"/"+l)
	}
	return out
}

// configured names the profiles that would have worked, for a person at a
// terminal. Never reaches an agent: internal/mcp discards this hint.
func configured(cfg config.Config, ns string) string {
	names := cfg.ProfilesFor(ns)
	if len(names) == 0 {
		return "no profiles are configured for " + ns + " — `rta profile list` shows what is"
	}
	return "configured for " + ns + ": " + strings.Join(names, ", ")
}

// Bind is everything a profile contributes, keyed by INPUT name.
//
// Two sources, in this order:
//
//   - Set, translated from Field.Config keys through c's own declaration. An
//     operator writes the key they would write under plugins:, and this is
//     where it becomes the input name a handler reads.
//   - RTA_PROFILE_<NAME>_<INPUT>, for the inputs a profile may carry a
//     credential for. A config file never holds a secret, so this
//     is the channel — narrower than the namespace-wide RTA_<NS>_<INPUT>,
//     which plugin.Resolve switches off entirely while a profile is active.
//
// The environment wins, because Set comes from a plaintext file and a
// credential does not live there. Nothing here can reach an input
// plugin.ProfileFillable refuses.
func Bind(name string, conn config.Connection, c plugin.Capability, look func(string) (string, bool)) map[string]any {
	out := map[string]any{}
	byConfig := map[string]plugin.Field{}
	for _, f := range c.Inputs {
		if !plugin.ProfileFillable(c, f) {
			continue
		}
		if f.Config != "" {
			byConfig[f.Config] = f
		}
	}
	for key, v := range conn.Set {
		if f, ok := byConfig[key]; ok {
			out[f.Name] = v
		}
	}
	// The environment channel exists for the default instance only. A ref
	// like `staging/analytics` has no RTA_PROFILE_* spelling: every separator
	// an env token can carry is one a legal profile name can also produce
	// ("staging--x" and "staging/x" would both render STAGING__X), so a
	// labeled instance's variable would be forgeable by naming a profile
	// carefully — a repoint by spelling. Labeled instances carry credentials
	// the way multi-database setups already do, through `secrets:`
	// references, where nothing is derived from a string.
	//
	// A connection typed on one command line has none either, for the same
	// reason from the other side: "ad hoc" and a profile somebody calls ad-hoc
	// spell one variable, so a call that read it would send what was exported
	// for that profile to whatever the call was aimed at — and a variable
	// outranks a `secrets:` reference, so it would also replace the credential
	// the call asked for.
	if config.RefInstance(name) != "" || name == AdHocName {
		return out
	}
	for _, f := range c.Inputs {
		if !plugin.ProfileFillable(c, f) {
			continue
		}
		if v, ok := look(plugin.ProfileEnvVar(name, f.Name)); ok {
			out[f.Name] = v
		}
	}
	return out
}

// Reader fetches one referenced secret. builtin/kv.Reveal has this shape.
//
// Injected rather than imported, which is the point: internal/profile is
// reached from internal/mcp on every gated call and from the CLI's completion
// path on every keystroke, and it has no business knowing that an encrypted
// store exists. The two call sites that can actually unlock one say so
// explicitly, and everything else passes nil and gets no secrets.
type Reader func(ref string) (string, *view.Error)

// Fill is Bind plus the credentials a profile's `secrets:` block references —
// a local store entry for `kv:`, a cluster Secret for `kube:`. A program's login,
// `login:`, is read by WithLogin.
//
// Split from Bind because Bind must stay pure. It runs on the completion
// surface, which resolves on every keystroke, and inside the TUI's form seed,
// which has neither a context nor an error return — neither may unlock a store
// or reach a cluster.
//
// Called only from the paths that actually run a handler with somebody
// waiting: the CLI's runCapability, the TUI's environment bind, and
// internal/mcp's handler **after** grant.Reserve has approved the call. A
// secret must never be fetched for a call that is about to be refused.
//
// A caller-supplied value wins, so nothing is fetched for an input the person
// already typed — the same precedence Resolve applies, applied early enough to
// avoid the work.
//
// **This opens no tunnel, and that separation is load-bearing.** What Fill
// produces describes the environment and is the same answer for every call
// made while that environment stands, which is why the TUI resolves it once at
// the switch and holds it — unlocking an age store costs about a second of
// scrypt and the dashboard refreshes every five. A forward is the opposite: it
// is per call by decision (because a port-forward outlives the pod
// it points at) and holding one for as long as an environment would leave a
// hole in a cluster's network boundary open across a whole session, one per
// capability the environment covers. Dial is that half, and it is called where
// a run actually begins.
func Fill(ctx context.Context, name string, conn config.Connection, c plugin.Capability,
	caller map[string]any, look func(string) (string, bool), read Reader,
) (map[string]any, *view.Error) {
	out := Bind(name, conn, c, look)

	fillable := map[string]plugin.Field{}
	for _, f := range c.Inputs {
		if plugin.ProfileFillable(c, f) {
			fillable[f.Name] = f
		}
	}
	// wanted records the inputs a reference would fill and nothing else
	// already has, with the reference, so the cluster read below fetches
	// exactly those. Walked here rather than inside kubeSecrets because the
	// precedence rules — a typed value wins, then an env var — are Fill's and
	// apply to every scheme.
	wanted := map[string]config.SecretRef{}
	for _, ref := range conn.SecretRefs() {
		if _, ok := fillable[ref.Input]; !ok {
			// Refused rather than skipped. An operator who mapped a credential
			// onto an input this capability does not have has written something
			// that will never take effect, and finding that out from an
			// authentication failure three steps later is the experience this
			// whole feature exists to remove.
			return nil, view.Errorf("core.profile.secret.unknown",
				"profile %q maps a secret onto %q, which %s does not offer",
				name, ref.Input, plugin.Namespace(c.ID)).
				WithHint("`rta explain " + c.ID + "` lists the inputs it declares")
		}
		if _, typed := caller[ref.Input]; typed {
			continue
		}
		// An env var for the same input beats the reference: it is the more
		// explicit statement, and it is what lets somebody override one
		// connection's credential for a single shell without editing config.
		if _, fromEnv := out[ref.Input]; fromEnv {
			continue
		}
		switch ref.Scheme {
		case "kube":
			wanted[ref.Input] = ref
			continue
		case "login":
			// For the address of one call, and this answers for every call an
			// environment stands for: WithLogin.
			continue
		case "kv":
		default:
			return nil, view.Errorf("core.profile.secret.scheme",
				"profile %q resolves %s through %s:, which names no source", name, ref.Input, ref.Scheme)
		}
		if read == nil {
			return nil, view.Errorf("core.profile.secret.unavailable",
				"profile %q needs an entry from the store and this surface cannot open one", name)
		}
		v, verr := read(ref.Ref)
		if verr != nil {
			// Wrapped rather than passed through, because kv's own message is
			// about a store and the person is looking at a connection.
			return nil, view.Errorf("core.profile.secret.failed",
				"profile %q: reading %s for %s: %s", name, ref.Ref, ref.Input, verr.Message).
				WithHint(verr.Hint)
		}
		value, verr := referenced(name, c, fillable[ref.Input], ref, v)
		if verr != nil {
			return nil, verr
		}
		out[ref.Input] = value
	}
	// The cluster, in the order argued at the top: credentials first, so a
	// refusal costs no forward.
	if len(wanted) > 0 {
		fromCluster, verr := kubeSecrets(ctx, name, conn)
		if verr != nil {
			return nil, verr
		}
		// Only the ones nothing more explicit already answered: kubeSecrets
		// reads a whole Secret per call, so it can return an input a typed value
		// or an env var has already won. In order, so a connection mapping two
		// that are refused names the same one each run.
		for _, input := range slices.Sorted(maps.Keys(wanted)) {
			v, read := fromCluster[input]
			if !read {
				continue
			}
			value, verr := referenced(name, c, fillable[input], wanted[input], v)
			if verr != nil {
				return nil, verr
			}
			out[input] = value
		}
	}
	return out, nil
}

// Dial opens the forward this connection's `kube:` coordinate names and
// returns the inputs it fills and the kind of tunnel it is, together with the
// teardown that closes it. The kind is TunnelNone whenever no forward was
// opened, and rides on the request with the profile's name (plugin.Inputs.
// Tunnel), for a handler about to name the address it was handed.
//
// **close is never nil, and must be called on every path.** For the
// overwhelmingly common connection — no `kube:` at all — this returns an empty
// map and a no-op, so `defer close()` on the line after the call is
// unconditionally correct, including when verr is non-nil: a failure after the
// forward came up closes it here before returning.
//
// It is deliberately not grant.Reserve's release, which the MCP handler calls
// four lines away. release is a *refund* and must run only when the call
// failed; this is a teardown and must run always. A forward left open is a hole
// in a cluster's network boundary with nobody watching, and the two are named
// apart so that reading one as the other is a compile error rather than a leak.
//
// **Separate from Fill because their lifetimes are different**, not merely
// because it is tidy. Fill's answer describes the environment and is cached for
// as long as one stands; this is per call by decision, because a port-forward
// outlives the pod it points at and a cached tunnel to a rescheduled pod fails
// in a way nobody can read. Measured at 54 ms median to open
// against a real cluster, which is the cost that has to stay worth it.
//
// **A caller who names the endpoint connects directly, and no forward is
// opened.** plugin.Resolve applies Caller above Profile, so a typed host
// would win over the forward's address either way — but a forward opened
// and then ignored is a hole in a cluster's network boundary that nothing
// uses, and the operator who typed a host under a misconfigured coordinate
// wanted exactly not to go through it. So the override is decided here, on
// the capability's own endpoint-role inputs: any of those naming a place —
// host, port, address, URL — present among the caller's values means "this
// once, straight to where I said". Over MCP the
// endpoint inputs are Local and never arrive from a caller, so an agent
// cannot take this exit. What the forward's values do override, when it is
// opened, is the plugin's own default and the operator's `set:` — which is
// right, because a `set:` host beside a `kube:` coordinate is two statements
// about where the call goes and the forward is the one that exists.
//
// **A TLS switch names no destination.** It was counted as one, among the
// inputs a forward fills, so `--profile homelab --sslmode require` opened no
// forward and went with the profile's user and password to whatever the
// config or the plugin's default named — localhost:5432, which on a
// developer's machine is somebody's own PostgreSQL, and under a mode that
// verifies nothing, whatever listens there. So with no host, port, address
// or URL from the caller the call goes through the forward, and a TLS
// statement the forward cannot carry is refused before it opens
// (forwardTLSRefusal): never dropped, which would downgrade a mode somebody
// asked for, and never a reason to go elsewhere. sf spells that refusal for
// the surface the call came from.
func Dial(ctx context.Context, name string, conn config.Connection, c plugin.Capability,
	caller map[string]any, sf plugin.Surface,
) (map[string]any, plugin.Tunnel, func(), *view.Error) {
	noop := func() {}
	if !conn.Tunnelled() || c.NamesEndpoint(caller) {
		return nil, plugin.TunnelNone, noop, nil
	}
	if verr := forwardTLSRefusal(name, conn, c, caller, sf); verr != nil {
		return nil, plugin.TunnelNone, noop, verr
	}
	life, end := context.WithCancel(context.WithoutCancel(ctx))
	coming := context.AfterFunc(ctx, end)
	tun, verr := tunnel.Open(life, name, target(conn))
	coming()
	if verr != nil {
		end()
		return nil, plugin.TunnelNone, noop, verr
	}
	// Read here: nobody waits for what the end of a context starts, a test that changes it included.
	longest := lingers
	up := context.AfterFunc(ctx, func() { time.AfterFunc(longest, end) })
	kind := plugin.TunnelKube
	if conn.TunnelKey() == "ssh" {
		kind = plugin.TunnelSSH
	}
	return endpointValues(c, tun.Endpoint, conn.TunnelTLS), kind, func() { up(); tun.Close(); end() }, nil
}

// lingers is how long a forward is there yet once the context of its call is over, for a
// call that has not returned by then.
//
// The context used to end it, and a call that is stopped has something left to say: to the
// database, that its statement is not waited for any more, over a connection of its own
// through the same forward. So it is the call that ends it, by returning, which one served
// by a plugin does within frames.Grace of being stopped. This is for the call that never
// does, since nobody watches a forward that nobody closes.
var lingers = frames.Grace + 250*time.Millisecond

// Problem is one thing wrong with a configured profile.
//
// Reported rather than returned as an error, because `rta doctor` has to be
// able to show every one of them at once — an operator fixing their config
// wants the whole list, not the first line of it.
type Problem struct {
	Name string
	// Plugin is the entry this is about, "" when it is about the profile as a
	// whole. Carried rather than folded into Reason so a screen can group
	// problems under the plugin they belong to without parsing a sentence back
	// apart — and so `rta doctor`'s line and the TUI's row cannot disagree
	// about which plugin an operator has to go and fix.
	Plugin string
	Reason string
	Hint   string
	// InPart marks the note on a `set:` line that some calls take their value from
	// and others pass over (noteInertSet). A person who looks at the profile is told,
	// since it is easily read as reaching them all, and `rta config check` passes the
	// file: the line does what it says for the calls it fills, and no edit of it
	// reaches the rest.
	InPart bool
}

func (p Problem) String() string {
	where := "profiles." + p.Name
	if p.Plugin != "" {
		where += "." + p.Plugin
	}
	if p.Hint == "" {
		return fmt.Sprintf("%s: %s", where, p.Reason)
	}
	return fmt.Sprintf("%s: %s (%s)", where, p.Reason, p.Hint)
}

// Check validates every configured profile against the registry.
//
// A profile with any problem is one an operator must fix before it does
// anything: Lookup refuses what Check reports, so an invalid profile is
// unnameable on every surface rather than half-applied on one.
func Check(cfg config.Config, inst Installed) []Problem {
	var problems []Problem
	for _, name := range cfg.ProfileNames() {
		p := cfg.Profiles[name]
		add := func(reason, hint string) {
			problems = append(problems, Problem{Name: name, Reason: reason, Hint: hint})
		}
		if !config.ValidName(name) {
			add("not a valid profile name",
				"lowercase letters, digits and dashes, starting with a letter or digit")
			continue
		}
		if !p.Trusted() {
			add("read from a working-directory config file, so it is not honoured",
				"set $RTA_CONFIG to name this file deliberately")
			continue
		}
		// Before anything about the plugins block, deliberately. A misspelled
		// `plguins:` produces both problems at once, and "names no plugin" sends
		// somebody looking for a line that is right there in front of them —
		// while "has plguins, which nothing reads" is the whole answer.
		if unknown := p.UnknownKeys(); len(unknown) > 0 {
			add("has "+strings.Join(unknown, ", ")+", which nothing reads", profileKeysHint(unknown))
			continue
		}
		if len(p.Plugins) == 0 {
			add("configures no plugin", "add a `plugins:` block naming at least one")
			continue
		}
		if p.BadTTL() {
			add("has ttl "+p.TTL+", which is not a duration",
				"write it as `30m`, `2h`, `12h` — or remove it for no deadline")
		}
		if _, taken := originOf(inst, name); taken {
			add("has the same name as a registered plugin",
				"rename it — a profile name and a namespace share a command line")
		}
		// Ahead of the per-key loop below: a namespace named twice is a
		// problem about the profile's shape, not about either entry on its
		// own — the same reason Lookup refuses it before ever asking For to
		// pick one. Reported even when every individual entry would
		// otherwise pass CheckConnection, which a stale-pin duplicate is not
		// guaranteed to trip.
		for _, ns := range p.DuplicateNamespaces() {
			add("names "+ns+" more than once, so which entry governs is ambiguous",
				"`rta profile show "+name+"` lists every entry — remove the one that no longer applies")
		}
		for _, key := range p.PluginKeys() {
			problems = append(problems, CheckConnection(name, key, p.Plugins[key], inst)...)
		}
	}
	return problems
}

// Notes reports what is worth saying about a configured profile and is not a
// reason to refuse it: every profile it names still resolves, and runs the
// way the note says. `rta profile list`, `rta profile show` and `rta doctor`
// print them beside Check's problems; nothing that decides whether a profile
// may be used reads them, which is what keeps Check's rule — Lookup refuses
// what Check reports — true.
func Notes(cfg config.Config, inst Installed) []Problem {
	var notes []Problem
	for _, name := range cfg.ProfileNames() {
		p := cfg.Profiles[name]
		if !config.ValidName(name) || !p.Trusted() {
			continue
		}
		// Noted and not refused, unlike an unreadable ttl. A deadline that
		// cannot be read leaves a production switch that never lapses, which
		// is a security consequence; a colour that cannot be read leaves a
		// badge unpainted. Refusing to reach an environment over a mistyped
		// hex would be rta inventing an outage. It sat in Check, whose every
		// problem is a refusal to its readers — so `rta use` refused the
		// profile, `rta profile list` called it invalid and the TUI left it
		// out of its picker, while `--profile` ran through it.
		if p.BadColor() {
			notes = append(notes, Problem{Name: name,
				Reason: "has color " + p.Color + ", which is not a colour",
				Hint: "the form is `#rrggbb`, e.g. `#FF6B7A` — the badge is unpainted, and the screen keeps " +
					"its own primary colour, until it is"})
		}
		// The same reasoning for what a profile states in its theme: an entry
		// that cannot be used is a line that is not painted, and refusing to
		// reach an environment over a mistyped hex is rta inventing an outage.
		// What is said includes the entries the palette leaves out because they
		// would make one status read as another, which are valid colours and
		// not usable ones.
		notes = append(notes, ThemeNotes(cfg, name)...)
		// A screen written in the entry that cannot be drawn is noted for the
		// reason a colour is: the connections are fine and the environment runs,
		// and the `dashboard:` block draws in its place. Refusing to reach an
		// environment over which of two statements of its screen was meant would
		// be the same invented outage.
		if reason, hint := cfg.ShadowedScreen(name); reason != "" {
			notes = append(notes, Problem{Name: name, Reason: reason, Hint: hint})
		}
		for _, key := range p.PluginKeys() {
			notes = append(notes, noteSet(name, key, p.Plugins[key], config.PluginNamespace(key), inst)...)
			notes = append(notes, noteInertSet(name, key, p.Plugins[key], config.PluginNamespace(key), inst)...)
		}
	}
	return notes
}

// noteSet reports a `set:` number that no capability reading its key accepts.
//
// Each capability holds a number from a profile inside its own range
// (plugin.Resolve's clampInt says why the operator's layers are held and not
// refused), so such a profile runs — every capability with its own nearest
// bound, which is a value the file does not state. `rta profile set` refuses
// to write one, and doctor says the same about the base `plugins:` block;
// written by hand into a profile it was listed as `ok`, and redis's `db: 20`
// silently read database 15.
func noteSet(name, key string, conn config.Connection, ns string, inst Installed) []Problem {
	readers := fillableReaders(ns, inst)
	keys := make([]string, 0, len(conn.Set))
	for k := range conn.Set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var notes []Problem
	for _, k := range keys {
		if len(readers[k]) == 0 {
			continue
		}
		f := pluginconf.SharedField(readers[k])
		v := conn.Set[k]
		// A value of the wrong shape is Check's, and refused.
		if problem, _ := plugin.StatedTypeProblem(f, v); problem != "" {
			continue
		}
		if bounds := f.Bounds(); bounds != "" {
			if _, ok := f.Range(v); !ok {
				notes = append(notes, Problem{Name: name, Plugin: key,
					Reason: fmt.Sprintf("`set: %s` is outside what every capability reading it takes, "+
						"so each runs with its own nearest bound instead", k),
					Hint: "write a value " + bounds})
			}
		}
	}
	return notes
}

// keyReach is where one config key of a namespace lands, by capability: the ones
// a profile's value for it is filled into, and the ones that take it as their
// scope, which a call names and no profile fills (plugin.ProfileFillable). Sorted
// capability IDs.
type keyReach struct {
	fills, scoped []string
}

// waits reports whether a profile's value for the key goes somewhere, asked of a
// key no capability this rta runs lets a profile fill: only a refused one does, so
// the line is left unused and its value unjudged (pluginconf.Unused).
func (r keyReach) waits() bool { return len(r.fills) > 0 }

// reachOfKeys is every config key caps declare on any input, a profile
// may fill it or not, and where each lands. What separates "nothing reads that"
// from "that is a key, and a profile may not have it" — and, for the second,
// from "a profile may have it for some of what reads it, and not for the rest".
//
// A key declared only by a Path is in the map and in neither list: it is refused
// for another reason, and unreadKey words it.
func reachOfKeys(caps []plugin.Capability) map[string]keyReach {
	out := map[string]keyReach{}
	for _, c := range caps {
		for _, f := range c.Inputs {
			if f.Config == "" {
				continue
			}
			r := out[f.Config]
			switch {
			case plugin.ProfileFillable(c, f):
				r.fills = append(r.fills, c.ID)
			case f.Type != plugin.Path && plugin.IsScope(c, f):
				r.scoped = append(r.scoped, c.ID)
			}
			out[f.Config] = r
		}
	}
	for k, r := range out {
		sort.Strings(r.fills)
		sort.Strings(r.scoped)
		out[k] = r
	}
	return out
}

// maxCapabilitiesNamed is how many capabilities a sentence about a config key
// names before it counts the rest: kube has seven that take a namespace as their
// scope, and a note naming them all is the part of the line nobody reads.
const maxCapabilitiesNamed = 3

// capabilityList names ids, the first few and then how many more.
func capabilityList(ids []string) string {
	if len(ids) <= maxCapabilitiesNamed {
		return strings.Join(ids, ", ")
	}
	return strings.Join(ids[:maxCapabilitiesNamed], ", ") + fmt.Sprintf(" and %d more", len(ids)-maxCapabilitiesNamed)
}

// takesAsScope is "kube.pod.list takes it as its scope, which a call names", in
// the number the subject is. A grant is checked against the record the call
// names before the call is resolved, so a call is what names one — never a
// profile (plugin.ProfileFillable).
func takesAsScope(ids []string) string {
	return capabilityList(ids) + " " + scopeClause(len(ids), "takes", "take")
}

// scopeClause is what follows the capabilities named: "takes it as its scope,
// which a call names" for one, "take it as their scope, ..." for several.
func scopeClause(n int, one, many string) string {
	if n == 1 {
		return one + " it as its scope, which a call names"
	}
	return many + " it as their scope, which a call names"
}

// ScopeNote says which capabilities of ns take key as their scope, and so are
// never reached by a profile's value for it, as the clause that follows what the
// value is: "does not reach cluster.event.list, cluster.pod.list: they take it as
// their scope, which a call names". "" when none does, which is nearly every key.
//
// One sentence for the note on a `set:` line (noteInertSet) and the help under
// the box that states one (the TUI's connection editor), so the two cannot say
// different things about the same key.
func ScopeNote(ns string, inst Installed, key string) string {
	r := reachOfKeys(runningIn(ns, inst))[key]
	if len(r.scoped) == 0 {
		return ""
	}
	return fmt.Sprintf("does not reach %s: %s", capabilityList(r.scoped),
		scopeClause(len(r.scoped), "it takes", "they take"))
}

// noteInertSet reports a `set:` line that fills some of the capabilities reading
// its key and is never read by the rest, because they take the key as their
// scope.
//
// **A line that does nothing is a line somebody believes is in effect**, which
// is the failure checkSet exists for — and this one passed it, because the key is
// read by something a profile may fill: kube's namespace is what
// kube.serviceaccount.provision provisions in, and what kube.pod.list, the other
// reads and the rest take as their scope. `rta profile set` wrote it without a
// word, `rta profile show` listed it as the namespace the environment works in,
// and every call for a pod, a deployment or an event read the context's own.
// Wrong about the wrong place, and an answer that looks fine.
//
// A note and not a problem, because the profile is not wrong: the line is
// honoured wherever a profile may fill the key, a fence beside it is held to
// whatever a call resolves to, and an operator's existing file, possibly with
// this line in it, must go on resolving — a profile marked invalid refuses every
// call. What is wrong is the reading of it, which is what this corrects.
//
// Only a key some capability does fill. A key every reader takes as its scope is
// the refusal unreadKey words, since there is nothing the line could do.
func noteInertSet(name, key string, conn config.Connection, ns string, inst Installed) []Problem {
	if len(conn.Set) == 0 {
		return nil
	}
	reach := reachOfKeys(runningIn(ns, inst))
	keys := make([]string, 0, len(conn.Set))
	for k := range conn.Set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var notes []Problem
	for _, k := range keys {
		r := reach[k]
		if len(r.scoped) == 0 || len(r.fills) == 0 {
			continue
		}
		notes = append(notes, Problem{Name: name, Plugin: key, InPart: true,
			Reason: fmt.Sprintf("`set: %s` %s", k, ScopeNote(ns, inst, k)),
			Hint:   fmt.Sprintf("name %s on the call; the line fills only %s", k, capabilityList(r.fills))})
	}
	return notes
}

// fillableReaders is every input in ns a profile may fill, by config key: a
// key serves each capability in the namespace that declares it, and they
// need not agree about what it takes (pluginconf.SharedField has the cases).
func fillableReaders(ns string, inst Installed) map[string][]plugin.Field {
	readers := map[string][]plugin.Field{}
	for _, c := range runningIn(ns, inst) {
		for _, f := range c.Inputs {
			if f.Config != "" && plugin.ProfileFillable(c, f) {
				readers[f.Config] = append(readers[f.Config], f)
			}
		}
	}
	return readers
}

// CheckConnection reports what is wrong with one plugin entry, without needing
// the profile it sits in to exist anywhere yet.
//
// Split out of Check for the surface that writes one. A command that builds a
// connection from flags has to refuse a broken one *before* it lands in the
// file — an operator scripting their setup is not watching a report — and the
// only way for that refusal and this report to stay the same refusal is for
// them to be the same code. Every rule this package has ever duplicated
// eventually disagreed with itself; this is the one shape that cannot.
//
// Profile-level rules stay in Check, because they are about the profile: its
// name, whether the file it came from is trusted, its ttl, and whether it
// configures anything at all.
func CheckConnection(name, key string, conn config.Connection, inst Installed) []Problem {
	var problems []Problem
	at := func(reason, hint string) {
		problems = append(problems, Problem{Name: name, Plugin: key, Reason: reason, Hint: hint})
	}
	if unknown := conn.UnknownKeys(); len(unknown) > 0 {
		at("has "+strings.Join(unknown, ", ")+", which nothing reads",
			connectionKeysHint(unknown))
		return problems
	}
	if twice := conn.Twice(); len(twice) > 0 {
		at("states `"+twice[0]+"` twice, as one key and inside a block", twiceHint)
		return problems
	}
	// The same refusal Lookup makes for a label that does not parse, in the
	// same words — before the pin check, which would otherwise misread
	// `pg/x_y` as a namespace nothing registered.
	if _, instance, _ := config.SplitKey(key); instance != "" && !config.ValidInstance(instance) {
		at("is written under "+key+", and "+instance+" is not a valid instance label",
			"lowercase letters, digits and dashes, starting with a letter")
		return problems
	}
	if bad := conn.BadSecretRefs(); len(bad) > 0 {
		at(strings.Join(bad, ", ")+" names no source", "write it as "+refSources)
		return problems
	}
	// The same check Lookup enforces, in the same words. Two copies of
	// this rule is how `rta profile list` came to print "invalid" for
	// a profile that connected perfectly well.
	if verr := checkTunnel(conn); verr != nil {
		at(verr.Message, verr.Hint)
		return problems
	}
	// The same rules Lookup enforces, in the same words, so what this
	// report calls invalid is exactly what refuses to resolve. Two
	// copies of a rule is how `rta profile list` came to print
	// "invalid" for a profile that connected perfectly well — and how
	// `rta profile show` came to print a tunnel "problem" that every
	// run sailed past.
	// Only when there was a declaration to read; otherwise checkPin below
	// says what is actually wrong.
	fillable, declRead := tunnellable(config.PluginNamespace(key), inst)
	if conn.TunnelTLS && declRead && !takesURL(config.PluginNamespace(key), inst) {
		at(tunnelTLSUnused(config.PluginNamespace(key)), tunnelTLSUnusedHint)
		return problems
	}
	if conn.Tunnelled() && declRead && !fillable {
		at(config.PluginNamespace(key)+" declares no input a tunnel can fill, "+
			"so the forward would be opened and ignored",
			"`rta profile set "+name+" --plugin "+config.PluginNamespace(key)+
				" --direct` removes the `"+conn.TunnelKey()+":` line — a plugin that reaches "+
				"its service another way needs no forward, and one that dials but predates "+
				"endpoint roles needs rebuilding instead")
		return problems
	}
	if verr := checkPin(key, inst); verr != nil {
		at(verr.Message, verr.Hint)
		return problems
	}
	problems = append(problems, checkSet(name, key, conn, config.PluginNamespace(key), inst)...)
	problems = append(problems, checkOnly(name, key, conn, config.PluginNamespace(key), inst)...)
	problems = append(problems, checkSecretRefs(name, key, conn, config.PluginNamespace(key), inst)...)
	return problems
}

// checkTunnel reports what is wrong with the tunnel a connection states —
// two of them at once, or one that does not parse. One function feeding both
// Check and Lookup, because two copies of a rule is how the page and the run
// learn to disagree; the scheme-specific halves live in internal/tunnel
// beside the resolvers that honour them.
func checkTunnel(conn config.Connection) *view.Error {
	if conn.Kube != "" && conn.SSH != "" {
		return view.Errorf("core.profile.tunnel.twice",
			"states both `kube:` and `ssh:` — a call opens one forward").
			WithHint("keep whichever names where this connection really goes")
	}
	if conn.TunnelTLS && !conn.Tunnelled() {
		return view.Errorf("core.profile.tunnel.tls",
			"states `tunnel-tls: true` with neither `kube:` nor `ssh:` — there is no forward for it to describe").
			WithHint("tunnel-tls: true tells the host the far side of a tunnel speaks TLS on its own; " +
				"remove it, or add the `kube:`/`ssh:` line it belongs beside")
	}
	// Two statements about where this connection's Secrets come from, which is
	// one fact. Refused rather than ordered, the same treatment `kube:` and
	// `ssh:` get one check above: a coordinate already names the namespace its
	// Secrets are read from, so a `secrets-from:` beside it is either the same
	// answer written twice or a second, different one that a reader has no way
	// to rank.
	if conn.Kube != "" && conn.SecretsFrom != "" {
		return view.Errorf("core.profile.secrets.twice",
			"states both `kube:` and `secrets-from:` — a `kube:` coordinate already names "+
				"the namespace its Secrets are read from").
			WithHint("drop `secrets-from:`, or drop `kube:` if this connection reaches its " +
				"service directly and only its credentials live in the cluster")
	}
	if conn.SecretsFrom != "" {
		if verr := tunnel.CheckKubeNamespace(conn.SecretsFrom); verr != nil {
			return verr
		}
	}
	if conn.Kube != "" {
		return tunnel.CheckKube(conn.Kube)
	}
	if conn.SSH != "" {
		return tunnel.CheckSSH(conn.SSH)
	}
	return nil
}

// profileKeysHint is what a profile with a key it does not take is told: the key it
// was likely meant as, or that the key is one of a plugin's entry, and what a
// profile takes.
func profileKeysHint(unknown []string) string {
	hint := "a profile takes " + format.And(config.ProfileKeys())
	if guess := guessed(unknown, config.ProfileKeys()); guess != "" {
		return guess + " " + hint
	}
	for _, key := range unknown {
		if slices.Contains(config.ConnectionKeys(), key) {
			return key + " goes under a plugin's entry, `plugins: {<plugin>: {" + key + ": …}}`; " + hint
		}
	}
	return hint
}

// connectionKeysHint is the same of a key a plugin's entry does not take.
func connectionKeysHint(unknown []string) string {
	hint := "a plugin entry takes " + format.And(config.ConnectionKeys())
	if guess := guessed(unknown, config.ConnectionKeys()); guess != "" {
		return guess + " " + hint
	}
	return hint
}

// guessed is the question for the first of the keys that is near one of those there
// are, "" when none is.
func guessed(unknown, keys []string) string {
	for _, key := range unknown {
		if guess := near.Word(key, keys); guess != "" {
			return near.Asked(guess)
		}
	}
	return ""
}

// tunnelTLSUnused is the refusal of `tunnel-tls: true` for a plugin that takes
// no URL, which is all the line fills: the forward's URL is https:// when it is
// set, and a plugin that takes an address has nothing it changes. It was
// ignored, and an operator who wrote it for a service that speaks TLS on its
// own believed the call went over TLS.
func tunnelTLSUnused(ns string) string {
	return "`tunnel-tls: true` makes the forward's URL https://, and " + ns + " takes no URL, so it changes nothing"
}

// tunnelTLSUnusedHint is what that refusal says to do.
const tunnelTLSUnusedHint = "remove it: a plugin that takes an address turns TLS on through a forward with its own " +
	"settings, such as tls-server-name or ca-file on that connection"

// takesURL reports whether any capability in ns declares an input that holds a
// URL (plugin.EndpointURL), the one input `tunnel-tls` fills.
func takesURL(ns string, inst Installed) bool {
	for _, c := range declaredIn(ns, inst) {
		for _, f := range c.Inputs {
			if f.Endpoint == plugin.EndpointURL {
				return true
			}
		}
	}
	return false
}

// tunnellable reports whether any capability in the namespace declares an
// input a forward can fill — the condition under which a `kube:` coordinate
// or an `ssh:` target means anything at all. Endpoint roles are a fact about
// the installed artifact, so a rebuilt plugin can gain or lose this without
// the config file changing a character.
// tunnellable answers whether a tunnel can fill anything ns declares, and
// separately whether ns was there to ask.
//
// The second return is the whole point. A namespace with no registered
// capabilities is not a plugin that declares nothing — it is a plugin nobody
// read, and the two are opposite conclusions from the same empty slice.
// Collapsing them produced a refusal asserting what an unread declaration
// says, under a hint offering to delete the operator's `kube:` line: the
// commonest way to get here is a **stale pin**, where the artifact is
// installed and working and the profile names an older digest of it. The
// coordinate is correct, the pin is not, and the advice was to destroy the
// correct half.
func tunnellable(ns string, inst Installed) (fillable, known bool) {
	mine := declaredIn(ns, inst)
	if len(mine) == 0 {
		return false, false
	}
	return plugin.Tunnellable(mine), true
}

// checkSet reports a key of Set that no capability in the namespace reads, a
// value none of the capabilities reading the key offers among its Options, or
// an endpoint key a coordinate shadows.
//
// The first two are the checks internal/pluginconf makes about a plugins:
// section, for the same reason: a key nothing reads is a value an operator
// believes is in effect and is not, which is the failure that costs an
// afternoon. The third is that failure again with the override documented —
// Dial deliberately lays the forward's endpoint over `set:` (two statements
// about the destination, and the forward is the one that exists), which
// keeps the run right and still leaves the file stating a destination no
// run will ever read. Refused like the other two, because this feeds
// Lookup: a file that names two destinations is fixed, not tolerated — and
// a row Check reports but Lookup honours is the page-versus-run drift this
// package has now removed five times.
func checkSet(name, key string, conn config.Connection, ns string, inst Installed) []Problem {
	// Every reader of a key, not one: a key serves each capability in the
	// namespace that declares it, and they need not agree about what it
	// takes (pluginconf.SharedField has the cases). Held to whichever
	// declared it last, `mode: fast` — which `rta profile set` writes, since
	// one capability offers it — made Lookup refuse the whole profile for
	// every capability, the one offering it included.
	readers := fillableReaders(ns, inst)
	reach := reachOfKeys(declaredIn(ns, inst))
	set := make([]string, 0, len(conn.Set))
	for k := range conn.Set {
		set = append(set, k)
	}
	sort.Strings(set)

	var problems []Problem
	for _, k := range set {
		if len(readers[k]) == 0 {
			if !reach[k].waits() {
				problems = append(problems, unreadKey(name, key, k, ns, "", readers, reach, renamedOf(inst, ns)))
			}
			continue
		}
		f := pluginconf.SharedField(readers[k])
		// A role any reader declares, as tunnellable and checkSecretRefs read
		// roles: a forward that overrides the key for one capability has made
		// the line a destination that call never reads.
		endpoint := slices.ContainsFunc(readers[k], func(r plugin.Field) bool { return r.Endpoint != plugin.EndpointNone })
		if conn.Tunnelled() && endpoint {
			// Before the Options check, because a value nothing reads being
			// misspelt on top is not the sentence the operator needs first.
			problems = append(problems, Problem{Name: name, Plugin: key,
				Reason: fmt.Sprintf("`set: %s` is overridden by the forward `%s:` opens",
					k, conn.TunnelKey()),
				Hint: "remove it, or remove `" + conn.TunnelKey() + ":` to connect directly"})
			continue
		}
		// Before the Options check, because a value the handler cannot read
		// at all is the more fundamental complaint — and because Options
		// compares the text of a value, so it has nothing useful to say about
		// one that is not text.
		if problem, hint := plugin.StatedTypeProblem(f, conn.Set[k]); problem != "" {
			problems = append(problems, Problem{Name: name, Plugin: key,
				Reason: fmt.Sprintf("`set: %s` %s", k, problem), Hint: hint})
			continue
		}
		// Matched the way a run matches it: Resolve spells an option given in
		// another case as declared, so `encoding: BASE32` runs as base32, and
		// refusing it here refused the profile a config line with the same
		// value runs through. Every element of a list, as doctor and the
		// host's guard read them — only a lone string was compared, so
		// `kinds: [beta, delta]` passed here and was refused on every call.
		if len(f.Options) == 0 {
			continue
		}
		for _, got := range pluginconf.OptionValues(conn.Set[k]) {
			if _, named := f.CanonicalOption(got); got != "" && !named {
				problems = append(problems, Problem{Name: name, Plugin: key,
					Reason: fmt.Sprintf("%q is not a value %s accepts", got, k),
					Hint:   "one of: " + strings.Join(f.Options, "|")})
				break
			}
		}
	}
	return problems
}

// twiceHint is what a connection stating one key in two spellings is told:
// the two are one key (config.FlatSection), and only the operator knows which
// value they meant.
const twiceHint = "keep one of the two: they are the same key, and which was meant is not rta's to guess"

// unreadKey is the problem of a key a profile block names and no capability in
// the namespace lets a profile fill: a misspelling, or a key that is declared
// and refused.
//
// One sentence for every block that is keyed by Field.Config, so `set:` and
// `only:` cannot come to disagree about what a key that reads nothing means.
// block names the one that held it — "" for `set:`, whose wording this is, and
// "only" for the allowlist, whose reader is told which block to look in.
func unreadKey(name, key, k, ns, block string, readers map[string][]plugin.Field, reach map[string]keyReach,
	renamed map[string]string) Problem {
	reason := fmt.Sprintf("nothing in %s reads %q", ns, k)
	waits := func(key string) bool { return reach[key].waits() }
	hint := pluginconf.NearestKey(renamed, readers, waits, k).Hint(ns, pluginconf.Quoted)
	if hint == "" {
		hint = "`rta explain <capability>` lists the config keys it reads"
	}
	if declared, isKey := reach[k]; isKey {
		// Declared but refused: a Path, or the capability's own Scope.
		// Worth its own sentence — the operator's key is not a typo,
		// the rule is deliberate, and "nothing reads it" would send
		// them looking for a spelling mistake that is not there.
		reason = fmt.Sprintf("%q is a config key in %s, but a profile may not fill it", k, ns)
		hint = "a profile chooses where a call goes, never what it reads or where it writes"
		if len(declared.scoped) > 0 {
			// The other refusal, and not the Path one: this key is what each
			// capability that reads it works on, so a sentence about where a
			// call goes or what it reads says the wrong thing about it.
			hint = takesAsScope(declared.scoped) + " — a profile never supplies one"
		}
	}
	if block != "" {
		reason += ", named under `" + block + ":`"
	}
	return Problem{Name: name, Plugin: key, Reason: reason, Hint: hint}
}

// checkSecretRefs reports a well-formed `secrets:` mapping that can never
// take effect: one aimed at an input the namespace does not offer, one
// reading a cluster with no coordinate to say which, and one aimed at an
// input the coordinate's own forward fills — Dial lays the endpoint over
// everything Fill resolved, so a mapping onto an endpoint-role input beside
// `kube:` is fetched and then discarded on every call.
//
// The first two rules existed only on the run path (Fill's
// core.profile.secret.unknown, kubeSecrets' nocluster refusal), so the page
// called such a profile valid and the run refused it; the third existed
// nowhere. All three feed Lookup like checkSet's rules do, and for the same
// reason: a row Check reports but Lookup honours — or a refusal the run
// makes that the page cannot see — is the drift this package keeps removing.
// Malformed schemes are BadSecretRefs' job, already mirrored, and skipped
// here: there is nothing semantic to say about a ref that names no source.
func checkSecretRefs(name, key string, conn config.Connection, ns string, inst Installed) []Problem {
	fillable := map[string]plugin.Field{}
	for _, c := range runningIn(ns, inst) {
		for _, f := range c.Inputs {
			if !plugin.ProfileFillable(c, f) {
				continue
			}
			// The role-carrying declaration wins the dedup, matching
			// tunnellable's "any capability declares" reading of roles.
			if cur, ok := fillable[f.Name]; !ok || cur.Endpoint == plugin.EndpointNone {
				fillable[f.Name] = f
			}
		}
	}
	// The inputs a profile may fill of what this rta refuses to run: a credential
	// mapped onto one of those is for that capability, and what it delivers is not
	// held to a declaration this rta reads in part.
	waits := map[string]bool{}
	for _, c := range declaredIn(ns, inst) {
		for _, f := range c.Inputs {
			if _, runs := fillable[f.Name]; !runs && plugin.ProfileFillable(c, f) {
				waits[f.Name] = true
			}
		}
	}
	var problems []Problem
	for _, ref := range conn.SecretRefs() {
		if ref.Scheme != "kv" && ref.Scheme != "kube" && ref.Scheme != "login" {
			continue
		}
		at := func(reason, hint string) {
			problems = append(problems, Problem{Name: name, Plugin: key, Reason: reason, Hint: hint})
		}
		f, ok := fillable[ref.Input]
		if !ok && !waits[ref.Input] {
			at(fmt.Sprintf("maps a secret onto %q, which %s does not offer", ref.Input, ns),
				"`rta explain` on one of its capabilities lists the inputs it declares")
			continue
		}
		// A mapping delivers text. Nothing coerces a string into a number
		// or a bool — deliberately, everywhere — so a mapping onto one of
		// those inputs used to resolve, authenticate, and then hand the
		// handler a zero; the host's guard refuses it now, after the store
		// has been opened for a value no call can use. Said here, before
		// anything is fetched.
		if f.Type == plugin.Int || f.Type == plugin.Bool || f.Type == plugin.Float {
			at(fmt.Sprintf("maps a secret onto %q, which is %s — a mapping delivers text, "+
				"which that input refuses", ref.Input, f.Type),
				"only a text-shaped input can carry a secret's value")
			continue
		}
		if ref.Scheme == "login" {
			if reason, hint := loginRefusal(conn, ns, ref, runningIn(ns, inst)); reason != "" {
				at(reason, hint)
				continue
			}
		}
		if ref.Scheme == "kube" && conn.Kube == "" && conn.SecretsFrom == "" {
			hint := "name where to read it: `secrets-from: <context>/<namespace>` for a connection " +
				"that reaches its service directly, or `kube: <context>/<namespace>/svc/<name>:<port>` " +
				"when the call also needs a forward — or use `kv:` for a local entry"
			if conn.SSH != "" {
				// Following the old hint would state two tunnels, which is its
				// own refusal — say the real choice instead. `secrets-from:` is
				// open to an ssh connection, because reading a Secret is a
				// separate cluster call and not part of the forward.
				hint = "an `ssh:` tunnel cannot read a Kubernetes Secret — add " +
					"`secrets-from: <context>/<namespace>` to say which cluster holds it, " +
					"or use `kv:` for a local entry"
			}
			at(fmt.Sprintf("secrets.%s reads a credential from a cluster and does not say which",
				ref.Input), hint)
			continue
		}
		if conn.Tunnelled() && f.Endpoint != plugin.EndpointNone {
			at(fmt.Sprintf("`secrets: %s` is overridden by the forward `%s:` opens",
				ref.Input, conn.TunnelKey()),
				"remove the mapping, or remove `"+conn.TunnelKey()+":` to connect directly")
			continue
		}
		// The two blocks can target the same input — `set:` is keyed by
		// Field.Config and `secrets:` by Field.Name, and for most inputs those
		// are the same word — and when they do, Fill never fetches the
		// reference: a value Bind already supplied wins, deliberately, so that
		// nothing is fetched for an input the caller typed.
		//
		// Which leaves a `secrets:` line that resolves nothing, silently, in
		// the block whose whole purpose is that a credential comes from
		// somewhere safe. It is the failure the rest of this function reports,
		// with the more dangerous ending: an operator who moves a password out
		// of `set:` and into `secrets:` but leaves the old line behind has
		// changed nothing, and the plaintext one is still what authenticates.
		//
		// Reported rather than resolved by reordering. `set:` winning is what
		// makes `--host` beat a profile everywhere else, and quietly inverting
		// it for one block would be a precedence rule that holds in four
		// places and not the fifth.
		if f.Config != "" {
			if _, stated := conn.Set[f.Config]; stated {
				at(fmt.Sprintf("`secrets: %s` never takes effect — `set: %s` supplies that input "+
					"and a stated value wins", ref.Input, f.Config),
					"remove `set: "+f.Config+"`, which is the plaintext one, or remove the mapping")
			}
		}
	}
	return problems
}

// forwardTLSRefusal refuses a caller's TLS-role input given as anything but
// the value the forward fills it with, which is its off value
// (plugin.EndpointTLS). nil when the capability has no TLS-role input, or the
// caller gave it that value or none.
//
// **Refused, not overridden, and not let through.** The forward's value
// cannot simply win: the caller asked for TLS, and running the call without
// it on that person's behalf is the downgrade `tls` is Local to keep an
// agent from making. Nor can the caller's value simply win, the way it
// beats every other layer: the host turns TLS off through a forward because
// the hop off this machine already runs inside the API server's TLS or the
// SSH connection, and because TLS inside the forward is checked against its
// local end, 127.0.0.1, which a server's certificate names only by luck — a
// verifying mode fails, and one that does not verify buys nothing the hop
// did not already give. What remains is to say so and give both ways on:
// the forward with the switch left alone, or the server itself, named.
//
// Before the open, so a refusal costs no forward.
func forwardTLSRefusal(name string, conn config.Connection, c plugin.Capability, caller map[string]any,
	sf plugin.Surface,
) *view.Error {
	for _, f := range c.Inputs {
		// ProfileFillable because that is endpointValues' own gate: an input
		// the forward does not fill is not one it turns off.
		if f.Endpoint != plugin.EndpointTLS || !plugin.ProfileFillable(c, f) {
			continue
		}
		v, given := caller[f.Name]
		off := plugin.TLSOffValue(f)
		if !given || v == nil || off == nil ||
			strings.EqualFold(strings.TrimSpace(fmt.Sprint(v)), fmt.Sprint(off)) {
			continue
		}
		asked := sf.SettingTo(f.Name, v)
		// On a command line the way through is the flag left out. A TUI
		// picker always holds a choice, so there it is the one the forward
		// makes; an agent never reaches here, since every TLS-role input is
		// Local and the bridge passes no caller values.
		through := sf.WithoutInputs(f.Name)
		if sf == plugin.SurfaceTUI || sf == plugin.SurfaceMCP {
			through = "with " + sf.SettingTo(f.Name, off)
		}
		return view.Errorf("core.profile.tls.forward",
			"%s cannot go through the forward profile %q opens with `%s:`, which turns %s's TLS off",
			asked, name, conn.TunnelKey(), plugin.Namespace(c.ID)).
			WithHint(forwardWayOn(conn, c, sf, through, asked))
	}
	return nil
}

// forwardWayOn is the hint forwardTLSRefusal gives: the call through the
// forward, and the call straight to the server, which is the only place TLS
// the caller asked for can be negotiated end to end. through is how the
// reader leaves the TLS statement out; asked is that statement, kept for the
// direct call.
func forwardWayOn(conn config.Connection, c plugin.Capability, sf plugin.Surface, through, asked string) string {
	carrier := "the API server's TLS"
	if conn.TunnelKey() == "ssh" {
		carrier = "the SSH connection"
	}
	hint := "a call " + through + " goes through the forward, its hop off this machine inside " + carrier
	var where []string
	for _, f := range c.Inputs {
		switch f.Endpoint {
		case plugin.EndpointHost, plugin.EndpointPort, plugin.EndpointAddress, plugin.EndpointURL:
			if plugin.ProfileFillable(c, f) {
				where = append(where, f.Name)
			}
		}
	}
	if len(where) == 0 {
		return hint
	}
	give := "give "
	if sf == plugin.SurfaceTUI {
		give = "fill "
	}
	return hint + "; " + give + sf.SettingName(where...) + " as well to connect directly with " + asked
}
