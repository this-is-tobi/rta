package grant

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/match"
	"github.com/this-is-tobi/rta/internal/near"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	profiles "github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// One validation path for both ways a grant gets asked for: the local
// `grant allow` and the operator channel's prepare verb. The channel's
// whole correctness story is that the machine whose config, policy and
// catalogue bind is the machine that builds the grant — so the builder is
// the same function the local flow runs, not a remote approximation of it.

// buildNotes carries what parseTTL decided, so each caller can word the
// capped-TTL story without re-deriving whose ceiling bit.
type buildNotes struct {
	ttl, asked time.Duration
	byPolicy   bool
	capWhere   string
}

// buildGrant validates one issuance request and constructs the grant
// exactly as it would be stored — unsigned; signing is the caller's step,
// because who signs is precisely what differs between the flows. sf is the
// surface asking, for the names a refusal gives inputs and calls.
func buildGrant(sf plugin.Surface, catalog func() []plugin.Capability, artifact func(string) (string, bool), refused RefusedBy,
	spec operatorid.IssueSpec, from string) (core.Grant, buildNotes, *view.Error) {
	return build(sf, catalog, artifact, refused, spec, from, nil)
}

// refusedTarget is the refusal of a grant on a capability its plugin declares and
// this rta will not run, nil for every other target. Asked before whether the name
// is one rta has: it is, and "did you mean" would offer the grant of another
// capability for the one the operator named correctly. Every call of it is
// answered with the same refusal, so a grant on it could not be spent.
//
// Nil refused refuses nothing: whoever asks has no declaration to ask about.
func refusedTarget(refused RefusedBy, target string) *view.Error {
	if refused == nil {
		return nil
	}
	for _, f := range refused(core.Namespace(target)) {
		if f.Capability.ID == target {
			return f.Refusal().WithInput("target")
		}
	}
	return nil
}

// noTarget is the refusal of a grant that names nothing to allow.
func noTarget(sf plugin.Surface) *view.Error {
	return view.Errorf("grant.notarget", "name what to allow").
		WithHint("for example `" + sf.Call("grant.allow", plugin.Arg{Name: "target", Value: "kv.get", Positional: true},
			plugin.Arg{Name: "scope", Value: "db-password", Positional: true}, plugin.Arg{Name: "ttl", Value: "15m"}) + "`").WithInput("target")
}

func build(sf plugin.Surface, catalog func() []plugin.Capability, artifact func(string) (string, bool), refused RefusedBy,
	spec operatorid.IssueSpec, from string, answer *answered) (core.Grant, buildNotes, *view.Error) {
	var notes buildNotes
	target := core.Normalize(spec.Target)
	if target == "" {
		return core.Grant{}, notes, noTarget(sf)
	}
	if verr := refusedTarget(refused, target); verr != nil {
		return core.Grant{}, notes, verr
	}
	// A grant that authorizes nothing is worse than an error: `grant list`
	// shows it looking exactly like a working one, so a typo — kv.gett for
	// kv.get — reads back as "done" right up until the agent tries the call
	// it was supposedly just allowed to make, and is refused anyway.
	if !targetExists(catalog, target) {
		hint := "rta explain lists capability IDs, rta plugin list lists plugin names — check for a typo"
		if nearest := nearestTarget(catalog, target); nearest != "" {
			// The closest name first, as a mistyped command is answered: this
			// is where a person types IDs from memory while an agent waits.
			hint = "did you mean " + nearest + "? " + hint
		}
		if more := notInstalledHint(catalog, target); more != "" {
			hint += "; " + more
		}
		return core.Grant{}, notes, view.Errorf("grant.unknowntarget", "%q does not name a registered capability or plugin", target).
			WithHint(hint).WithInput("target")
	}
	if verr := grantNeeded(sf, catalog, target, spec.Profile); verr != nil {
		// Said of the capabilities this rta runs. A plugin has more to it when
		// some of what it declares is refused, and that part may need a grant.
		if n := len(refused(target)); n > 0 {
			verr.Hint += fmt.Sprintf("; this rta refuses %s of %s that it cannot read whole — upgrade rta",
				format.Count(n, "capability", "capabilities"), target)
		}
		return core.Grant{}, notes, verr
	}
	// The artifact behind the plugin this target names, recorded now so the
	// grant binds to the binary the operator is consenting about rather than
	// to the name a replacement would answer to. Empty for a built-in, which
	// has no artifact separate from the rta the operator chose to run.
	digest, verr := boundArtifact(sf, artifact, target)
	if verr != nil {
		return core.Grant{}, notes, verr
	}
	profile, pin := strings.TrimSpace(spec.Profile), ""
	if answer != nil {
		pin = answer.pin
	} else if profile, pin, verr = checkProfile(target, spec.Profile); verr != nil {
		return core.Grant{}, notes, verr
	}
	ttl, asked, byPolicy, capWhere, verr := parseTTL(sf, spec.TTL, target)
	if verr != nil {
		return core.Grant{}, notes, verr
	}
	notes = buildNotes{ttl: ttl, asked: asked, byPolicy: byPolicy, capWhere: capWhere}
	if verr := checkMaxUses(sf, spec.MaxUses); verr != nil {
		return core.Grant{}, notes, verr
	}
	rateMax, rateWindow, verr := parseRate(sf, spec.Rate)
	if verr != nil {
		return core.Grant{}, notes, verr
	}
	scope := spec.Scope
	if verr := givenRecord(sf, scope); verr != nil {
		return core.Grant{}, notes, verr
	}
	if verr := core.CheckScope(scope); verr != nil {
		return core.Grant{}, notes, verr.WithInput("scope")
	}
	// A scope only ever narrows a grant by matching the record a call names
	// through the capability's own Scope field. If nothing under target
	// declares one, scopes() derives an empty record from every call it
	// makes, and a non-empty stored scope would then compare a value the
	// operator wrote against "" forever — a row `grant list` shows looking
	// narrowed that the gate can never satisfy. The same dead end
	// grantNeeded above refuses for a target nothing could ever spend.
	if scope != "" && !scopable(catalog, target) {
		return core.Grant{}, notes, view.Errorf("grant.scope.unscoped",
			"%s has no scoped input — every capability it reaches takes no record, so a scope here would never match a call", target).
			WithHint("leave " + sf.ArgumentName("scope") + " out to grant the whole target").WithInput("scope")
	}
	// Named, never inferred here. `rta grant allow` resolves an omitted
	// --agent from this machine's own known agents before it builds a spec
	// (resolveAgent); the operator channel deliberately does not, because a
	// server that filled the name in would be choosing who an operator's
	// signature authorizes — and checkPrepared would refuse the draft for
	// exactly that reason. An answer names whoever asked, which may be the
	// server launched with no name (buildAnswered).
	agent := strings.TrimSpace(spec.Agent)
	if agent == "" && answer == nil {
		return core.Grant{}, notes, view.Errorf("grant.noagent",
			"name the agent this is for, with %s", sf.InputName("agent")).
			WithHint("the name is the one from `rta mcp serve --as`, which " +
				"`rta mcp install <client>` sets to the client's name").WithInput("agent")
	}
	if verr := core.CheckAgent(agent); verr != nil {
		return core.Grant{}, notes, verr.WithInput("agent")
	}
	now := time.Now()
	return core.Grant{
		Target: target,
		Scope:  scope,
		// The name and the connection behind it. The pin is what makes this a
		// grant against a place rather than against a label: edit the
		// environment afterwards and this stops covering calls on it, instead
		// of quietly following the name to wherever it now points.
		Profile:    profile,
		ProfilePin: pin,
		// The artifact this authority is about. See core.Grant.Digest: it is
		// what `--allow-destructive <id>@<digest>` used to carry, moved onto
		// the thing that now does the authorizing.
		Digest: digest,
		// Who may spend it. Empty is not "anybody": it is the server the
		// operator launched without a name, which is the only caller a grant
		// issued before agents were named has ever had.
		Agent:      agent,
		Issued:     now,
		From:       from,
		Expires:    now.Add(ttl),
		Note:       spec.Note,
		TTL:        strings.TrimSpace(spec.TTL),
		MaxUses:    spec.MaxUses,
		RateMax:    rateMax,
		RateWindow: rateWindow,
	}, notes, nil
}

func checkMaxUses(sf plugin.Surface, n int) *view.Error {
	if n < 0 {
		return view.Errorf("grant.badmaxuses", "%s cannot be negative", sf.InputName("max-uses")).
			WithHint("0 means unlimited within the TTL, which is also the default").WithInput("max-uses")
	}
	return nil
}

// boundArtifact is the artifact a grant on target is issued against: the
// digest of the plugin answering for target's namespace, empty for a
// built-in. Every path that builds a grant asks it, because a grant with the
// wrong answer here covers nothing — the gate compares it exactly (see
// core.Grant.Digest), so one issued with no digest on a plugin is the row
// `grant list` shows as live and the call it was issued for is refused. The
// answer to a parked call (`agent approve --ttl`) once skipped it, and said the
// next calls were covered.
func boundArtifact(sf plugin.Surface, artifact func(string) (string, bool), target string) (string, *view.Error) {
	digest, known := artifact(core.Namespace(target))
	if !known {
		return "", view.Errorf("grant.unknownplugin",
			"%q is registered but rta cannot say which binary answers for it", core.Namespace(target)).
			WithHint(sf.CapabilityName("audit.doctor") + " reports a plugin whose provenance went missing; a grant must name an artifact")
	}
	return digest, nil
}

// notInstalledHint answers the other reading of an unknown target: not a typo
// of a capability but a plugin that is not here yet — `pg.query` on a machine
// that has not installed pg. Read from what is already on the machine, the
// attached indexes' manifests, so a grant never reaches a network to find out.
// A first-party name no index is attached for is named as that, and the install
// attaches the index itself; any other word is as often a typo as a service, and
// gets no guess.
func notInstalledHint(catalog func() []plugin.Capability, target string) string {
	ns := core.Namespace(target)
	if targetExists(catalog, ns) || !plugin.ValidName(ns) {
		return ""
	}
	if listed, verr := plugindist.Resolve(ns); verr == nil {
		return ns + " is a plugin in the " + listed.Index + " index, not installed here — `rta plugin install " + ns +
			"` installs it, and then it can be granted"
	}
	return plugindist.FirstPartyHintFor(target, catalog())
}

// breadthNote says how much a plugin-wide grant covers. `grant allow kv` reads
// like one grant and is every capability in kv that needs one, destructive
// ones included, and the receipt used to say the same as it did for a single
// key: "claude may call kv for 1h".
//
// Counted as the grant will cover them (reachedBy): a grant that names a
// profile covers only the capabilities a call can name one on, so `grant
// allow http --profile staging` said it covered six where the same grant
// with no profile covered five, the sixth being a capability that takes no
// profile at all. And when none does, it says that rather than nothing: the
// grant is issued, listed healthy, and covers no call.
func breadthNote(catalog func() []plugin.Capability, g core.Grant) string {
	if strings.Contains(g.Target, ".") {
		return ""
	}
	gated, destructive, _ := core.ReachOf(catalog(), g)
	if len(gated) == 0 {
		if g.Profile != "" && targetExists(catalog, g.Target) {
			return fmt.Sprintf("note: no capability of %s takes a profile, so a grant naming %s covers no call — "+
				"leave the profile out", g.Target, g.Profile)
		}
		return ""
	}
	which := core.DestructiveSummary(destructive)
	return fmt.Sprintf("note: %s covers %s an agent needs a grant for, %s — name one to allow only it",
		g.Target, format.Count(len(gated), "capability", "capabilities"), which)
}

// reachNotes are the sentences that say how far a grant reaches, in the order
// `grant allow` prints them: how many capabilities a plugin-wide one covers and
// which are destructive (breadthNote), and what one with no record named lets an
// agent read (revealNote).
//
// One list for every place a grant is issued or prepared, because it was said
// where it was typed and nowhere else: a role's lines were issued on the strength
// of the words they were written in, and a grant issued on a server was
// signed here on a receipt that did not say what the server would let it do.
func reachNotes(catalog func() []plugin.Capability, g core.Grant) []string {
	var notes []string
	for _, n := range []string{breadthNote(catalog, g), revealNote(catalog, g)} {
		if n != "" {
			notes = append(notes, n)
		}
	}
	return notes
}

// wideReach is what a grant on a whole plugin would let an agent destroy or read,
// in the lines reachNotes words it in, when it lets it do either; nothing for a
// grant on one capability, whose reach is the name typed, or for a plugin whose
// gated capabilities neither destroy nor reveal.
//
// These are the grants asked about before they are issued (runApprove): `grant
// allow kv` reads like one grant and is every capability in kv an agent needs a
// grant for, kv.rm and kv.get among them, and the lines that said so came in the
// receipt, after the clock had started.
func wideReach(catalog func() []plugin.Capability, g core.Grant) []string {
	if strings.Contains(g.Target, ".") {
		return nil
	}
	if _, destructive, _ := core.ReachOf(catalog(), g); len(destructive) == 0 && revealNote(catalog, g) == "" {
		return nil
	}
	return reachNotes(catalog, g)
}

// notConfirmed ends a grant the person did not say yes to. It carries the code
// the destructive prompt ends with, so a "no" exits 3 as that one does and stops
// a `&&` chain: the command line maps the code to the exit (internal/app's
// CodeConfirmRequired, which this package cannot import; the app's test of the
// question holds the two spellings together).
func notConfirmed(g core.Grant) *view.Error {
	return &view.Error{
		Code:    "core.confirm.required",
		Message: "not confirmed — no grant was issued",
		Hint:    "name one capability of " + g.Target + " to allow only it, or pass --yes",
	}
}

// revealNote says what a grant with no record named lets an agent read. A
// capability that reveals a stored value is gated by the grant alone, so the
// grant is the whole consent: named to one record it hands over that record's
// value, and left without one it hands over every record the capability
// reaches, which is the sentence a person typing `grant allow kv.get` needs in
// front of them before the clock starts. A plugin-wide grant counts the ones it
// carries, since "kv" does not read like a grant to read every secret in it.
//
// HumanOnly capabilities are left out: an agent never reaches them, so no
// grant lets one read anything.
func revealNote(catalog func() []plugin.Capability, g core.Grant) string {
	if g.Scope != "" {
		return ""
	}
	_, _, ids := core.ReachOf(catalog(), g)
	switch len(ids) {
	case 0:
		return ""
	case 1:
		return "note: " + ids[0] + " reveals the stored value itself, and with no record named it does so for every " +
			"record it reaches — name one to allow only that record"
	}
	return "note: " + g.Target + " covers " + format.Count(len(ids), "capability", "capabilities") +
		" that reveal stored values (" + strings.Join(ids, ", ") + "), each for every record it reaches — name one to allow only it"
}

// kvNamespace is the plugin whose entries a profile's `kv:` reference names,
// and so the one whose capabilities can read a credential a profile keeps.
const kvNamespace = "kv"

// credentialNote warns when a grant lets an agent read a store entry that a
// profile maps to one of its credentials. A profile exists to let an agent use
// a connection without ever holding what opens it, and `grant allow kv.get
// staging-db-password` beside a grant on the profile hands the agent the very
// password the profile keeps from it: the developer recipe once issued exactly
// that pair. Neither grant is wrong on its own, so nothing refuses; the
// operator who typed the second is the one to be told what it undoes.
//
// Asked of the references a profile reads (config.KVReaders, which owns their
// grammar) against what the grant covers (core.ScopeCovers, the rule the gate
// reads a record by), so a folder and a plugin-wide grant are counted by the
// same reading as the call they would let through. Only a capability that
// reveals a value and belongs to the plugin the `kv:` scheme names counts: a
// grant on another plugin's reveal reads another store, whatever its scope
// would cover here.
func credentialNote(catalog func() []plugin.Capability, g core.Grant) string {
	readsStore := false
	for _, c := range catalog() {
		if core.Namespace(c.ID) == kvNamespace && c.Reveals && g.Reaches(c) {
			readsStore = true
			break
		}
	}
	if !readsStore {
		return ""
	}
	cfg, err := config.Load()
	if err != nil {
		return ""
	}
	readers := cfg.KVReaders()
	var entries []string
	for entry := range readers {
		if core.ScopeCovers(g.Scope, entry) {
			entries = append(entries, entry)
		}
	}
	sort.Strings(entries)
	if len(entries) == 1 {
		return fmt.Sprintf("note: kv entry %s is kept from the agent by %s, and this grant lets it read it — "+
			"a grant on the profile lets it use the connection without reading the credential",
			plugin.ListedName(entries[0]), profileNames(readers[entries[0]]))
	}
	if len(entries) == 0 {
		return ""
	}
	shown := entries[:min(3, len(entries))]
	named := make([]string, len(shown))
	for i, entry := range shown {
		named[i] = plugin.ListedName(entry) + " for " + strings.Join(shownNames(readers[entry]), ", ")
	}
	which := strings.Join(named, "; ")
	if rest := len(entries) - len(shown); rest > 0 {
		which += " and " + format.Count(rest, "other", "others")
	}
	return fmt.Sprintf("note: this grant lets the agent read %s that profiles keep from it (%s) — name the entries it "+
		"needs, or grant the profile and leave the credentials unread",
		format.Count(len(entries), "kv entry", "kv entries"), which)
}

// profileNames is the connections that read an entry, as a phrase: "profile
// staging", "profiles prod and staging".
func profileNames(refs []string) string {
	names := shownNames(refs)
	if len(names) == 1 {
		return "profile " + names[0]
	}
	return "profiles " + format.And(names)
}

// shownNames is names as a person reads them in a list of names (plugin.ListedName).
func shownNames(names []string) []string {
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = plugin.ListedName(name)
	}
	return out
}

// givenRecord refuses a record that is nothing but white space, the one
// record allow, renew and revoke do not take as given.
//
// **Every other record is taken as typed, never trimmed.** The gate compares
// a record byte for byte, and the three trimmed theirs — strings.TrimSpace
// takes a no-break space as readily as a space. So the command the
// core.grant.required refusal hands the operator, shell-quoted with the
// padding the parked call named, issued a grant on the bare record, which
// covers nothing that call asked for; and `grant revoke kv.get` on the
// padded record took back the bare grant and left the padded one standing,
// the one an answer given with --ttl had issued.
//
// **White space alone is refused rather than read either way.** Trimmed, it
// was the empty record, and the empty record is every record: `grant allow
// kv.get " "` issued a grant over the whole store, and `grant revoke kv.get
// " "` took back every grant on it. Taken as given it would name a record
// no store holds. Such an argument is a slip — a variable that expanded to
// padding, a stray pair of quotes — and neither reading is what was meant,
// so the one answer that can neither widen a grant nor miss one is to ask.
func givenRecord(sf plugin.Surface, scope string) *view.Error {
	if !core.BlankRecord(scope) {
		return nil
	}
	return view.Errorf("grant.scope.blank", "%s is %q, only white space, which names no record",
		sf.ArgumentName("scope"), scope).
		WithHint("name the record, or leave " + sf.ArgumentName("scope") + " out to mean every record").WithInput("scope")
}

// exactField is the switch that makes revoke's and renew's selectors name
// one grant; verb is the command's, for its help.
func exactField(verb string) plugin.Field {
	return plugin.Field{Name: "exact", Type: plugin.Bool,
		Help: verb + " the one grant named: a record, profile or agent left out means the grant naming " +
			"none rather than every one, and a plugin name its grant on the whole plugin alone"}
}

// selector is what revoke and renew match stored grants by: one spelling of
// the rule for both, the local flows and the operator channel's revoke.
//
// **Every selector narrows, and one left out matches every grant** — a
// record left out is every record, a profile every connection, an agent
// every agent, a plugin name every grant inside it. That is the command
// line's reading, and the right one there: `grant revoke kv.get` in a
// hurry takes back every grant on it.
//
// **It left the grant naming no record, or the base connection, with no
// selector at all**, since the empty value was already "any". So x and n on
// a TUI roster row whose record read "any" or whose profile read "—" acted
// on every grant for that target and agent the other cells matched — and a
// renewal extended grants the row never pointed at, which is the widening
// direction. exact is that selector: the target, record, profile and agent
// each as given, a left-out one meaning the grant that names none, and a
// plugin name its grant on the whole plugin rather than everything in it.
// A grant is stored once per target, record, connection and agent
// (core.Issue), so exact names at most one; role still narrows.
type selector struct {
	all                                 bool
	target, scope, profile, agent, role string
	exact                               bool
}

func (s selector) matches(g core.Grant) bool {
	if s.role != "" && g.Role != s.role {
		return false
	}
	if s.exact {
		return g.Target == s.target && g.Scope == s.scope && g.Profile == s.profile && g.Agent == s.agent
	}
	// A plugin name takes every grant inside it, and --all every target —
	// never widening --profile or --agent into "every one of them": the
	// narrowest request must never silently do the widest thing.
	if !s.all && s.target != "" && g.Target != s.target && core.Namespace(g.Target) != s.target {
		return false
	}
	switch {
	case s.scope != "" && g.Scope != s.scope,
		s.profile != "" && !profileNamed(s.profile, g.Profile),
		s.agent != "" && g.Agent != s.agent:
		return false
	}
	return true
}

// profileNamed reports whether a selector's --profile reaches a grant held on
// held. A connection's whole reference names that connection, and an
// environment's bare name names every connection inside it: a grant on
// `staging/analytics` is a grant on staging, as the ceiling reads
// `never-profile: [staging]` and as deleting a profile revokes every instance
// grant in it. Without that, `grant revoke --profile staging` answered "no
// active grant" beside a roster of `staging/main` and `staging/scratch` rows,
// and the one command that takes an environment back left every instance of
// it standing. Never widened past the environment: `staging/main` names that
// instance alone, and --exact, which does not come through here, names
// exactly what it is given.
func profileNamed(asked, held string) bool {
	return held == asked || (!strings.Contains(asked, "/") && config.RefName(held) == asked)
}

// check refuses an exact selector that can name no grant: one with no
// target, which every grant has, and one beside all, which names every
// grant there is. sf is the surface asking, for the names of the inputs.
func (s selector) check(sf plugin.Surface) *view.Error {
	if !s.exact {
		return nil
	}
	if s.all {
		return view.Errorf("grant.exact.all", "%s takes every grant and %s one — give one of them",
			sf.InputName("all"), sf.InputName("exact")).
			WithHint(sf.CapabilityName("grant.list") + " shows the grants, one row each")
	}
	if s.target == "" {
		return view.Errorf("grant.exact.target", "%s names one grant, and a grant names what it allows — give %s",
			sf.InputName("exact"), sf.ArgumentName("target")).
			WithHint(sf.CapabilityName("grant.list") + " shows the grants, one row each").WithInput("target")
	}
	return nil
}

// described is the grant an exact selector names, for a sentence saying
// none is standing: "kv.get on no record, on the base connection, for
// claude". Every part said, since the parts left out are what exact reads
// differently — and the role when one was given, which still narrows: left
// unsaid, the sentence denied a grant the roster showed standing under
// another role, or under none.
func (s selector) described() string {
	record := "on no record"
	if s.scope != "" {
		record = "on " + core.ShownRecord(s.scope, "any")
	}
	connection := "on the base connection"
	if s.profile != "" {
		connection = "via profile " + s.profile
	}
	who := "for no named agent"
	if s.agent != "" {
		who = "for " + s.agent
	}
	described := s.target + " " + record + ", " + connection + ", " + who
	if s.role != "" {
		described += ", under role " + s.role
	}
	return described
}

// narrowed is what a selector with no target narrows to, for a sentence
// saying no grant matched it: "for agent claude via profile prod". Only the
// parts given, since each one left out matched every grant.
func (s selector) narrowed() string {
	var parts []string
	if s.agent != "" {
		parts = append(parts, "for agent "+s.agent)
	}
	if s.scope != "" {
		parts = append(parts, "on "+core.ShownRecord(s.scope, "any"))
	}
	if s.profile != "" {
		parts = append(parts, "via profile "+s.profile)
	}
	if s.role != "" {
		parts = append(parts, "under role "+s.role)
	}
	return strings.Join(parts, " ")
}

// stillArgs is the revoke that takes back still, the grant left covering
// what spec took back: its target, as it always was, and after an exact
// revoke that grant exactly. The target alone takes back every grant on
// it, for every agent and connection, which is a wider decision than the
// one row an exact revoke was about — the x on a roster row.
//
// server is the remote server the revoke was sent to, empty for this
// machine's own store, and the command names it: still is that server's
// grant, and the revoke handed on without it took back a grant of the same
// name on this machine, or none, while the one covering the target there
// stood.
func stillArgs(spec operatorid.RevokeSpec, server string, still core.Grant) []plugin.Arg {
	args := []plugin.Arg{{Name: "target", Value: still.Target, Positional: true}}
	if spec.Exact {
		args = exactArgs(still)
	}
	if server != "" {
		args = append(args, plugin.Arg{Name: "server", Value: server})
	}
	return args
}

// exactArgs names g alone to a revoke: its target, its record, its connection
// and its agent, then --exact, without which a selector left out matches every
// grant and the target alone takes back every grant on it.
func exactArgs(g core.Grant) []plugin.Arg {
	args := []plugin.Arg{{Name: "target", Value: g.Target, Positional: true}}
	if g.Scope != "" {
		args = append(args, plugin.Arg{Name: "scope", Value: g.Scope, Positional: true})
	}
	if g.Profile != "" {
		args = append(args, plugin.Arg{Name: "profile", Value: g.Profile})
	}
	if g.Agent != "" {
		args = append(args, plugin.Arg{Name: "agent", Value: g.Agent})
	}
	return append(args, plugin.Arg{Name: "exact", Value: true})
}

// TakeBack is the call that revokes g and nothing else, as sf makes it, for an
// answer that issued g and could not do the rest of what was asked.
func TakeBack(sf plugin.Surface, g core.Grant) string {
	return sf.Call("grant.revoke", exactArgs(g)...)
}

// revokeSelector is the selector a revoke's spec names.
func revokeSelector(spec operatorid.RevokeSpec) selector {
	return selector{all: spec.All, target: spec.Target, scope: spec.Scope, profile: spec.Profile,
		agent: spec.Agent, role: spec.Role, exact: spec.Exact}
}

// stillCovering answers, after a revoke, whether anything left in the file
// still authorizes the target — for *whoever* holds it.
//
// Asked once per surviving grant, against that grant's own identity, rather
// than once against the revoke's selectors. The selectors are narrowing
// filters: `rta grant revoke kv.get` with no --agent takes the capability
// back from every agent, so "is anything still covering it" has to be asked
// the same way. Asking it once with an empty caller answers "does an unnamed
// server still reach this", and there are no unnamed servers — so the
// warning that exists to stop `revoke` reporting success while a wider grant
// survives would never fire again.
//
// An exact revoke asks it of the agent and connection it named, the ones
// left out included: the grant it took back was the one for no named agent,
// or on the base connection, and a wider grant covering that holder is the
// one worth naming.
func stillCovering(live []core.Grant, spec operatorid.RevokeSpec) *core.Grant {
	for i := range live {
		g := live[i]
		if (spec.Exact || spec.Agent != "") && g.Agent != spec.Agent {
			continue
		}
		if (spec.Exact || spec.Profile != "") && g.Profile != spec.Profile {
			continue
		}
		by := core.Caller{Agent: g.Agent, Profile: g.Profile, Pin: g.ProfilePin, Digest: g.Digest}
		if found := core.Covering(live[i:i+1], spec.Target, spec.Scope, by); found != nil {
			return &live[i]
		}
	}
	return nil
}

// unknownRevokeTarget is the refusal for a revoke that took nothing back
// because the name it was given is not one anything answers to.
//
// "No active grant for kv.gett." is true, and reads as all clear: a transposed
// letter left a destructive grant standing while the operator, and any script,
// took it for gone. `grant allow` refuses the same name for
// the same reason (a typo is a grant that authorizes nothing, shown as one
// that does), and revoke, which is what is reached for in a hurry, is the
// command that least can afford to say less.
//
// Only a name that also matched no grant is refused. A grant for a capability
// that has since left the catalogue — a plugin that was removed — is still the
// operator's to take back, and a real name with no grant is told that it has
// none (noneRevoked); so is any name when nothing at all is allowed, since the
// belief the operator holds then is true.
//
// **Held is asked of the name alone, past the other selectors.** A revoke that
// took nothing because `--agent codex` missed a grant of claude's has not
// found a name nobody holds: the grant is standing, the selector is what
// missed, and "no grant is held under it" would be false about the very row
// the operator is trying to take back. That case is the plain "no active
// grant for X, for agent codex", which says what the revoke was narrowed to.
//
// server is nil for this machine's own store and a plugin.Placeholder for the
// one the operator channel reaches: the revoke that would take the nearest
// grant back is then said with the `--server` it needs, since the sentence is
// read where the command is typed and the server that answers is not this
// machine. within is revokeOutcome's: the agent whose grants are asked, the
// server's own over the channel, empty for every agent's here.
func unknownRevokeTarget(sf plugin.Surface, server any, catalog func() []plugin.Capability,
	spec operatorid.RevokeSpec, out operatorid.RevokeOutcome, within string) *view.Error {
	if spec.Target == "" || out.NoneActive || out.Revoked > 0 || out.Still != nil ||
		targetExists(catalog, spec.Target) || holdsUnder(spec.Target, within) {
		return nil
	}
	hint := sf.CapabilityName("grant.list") + " shows what is currently allowed"
	if server != nil {
		hint = "`" + sf.Call("grant.list", plugin.Arg{Name: "server", Value: server}) +
			"` shows what is currently allowed there"
	}
	if nearest := nearestStandingTarget(spec.Target, within); nearest != "" {
		args := []plugin.Arg{{Name: "target", Value: nearest, Positional: true}}
		if server != nil {
			args = append(args, plugin.Arg{Name: "server", Value: server})
		}
		hint = "did you mean " + nearest + "? `" + sf.Call("grant.revoke", args...) + "` takes it back; " + hint
	}
	return view.Errorf("grant.unknowntarget", "%q does not name a registered capability or plugin, and no grant is held under it", spec.Target).
		WithHint(hint).WithInput("target")
}

// holdsUnder reports whether an active grant names target, or lies inside it
// when it names a plugin, whatever else a revoke narrowed itself by — among
// the grants of within when it is set (revokeOutcome).
func holdsUnder(target, within string) bool {
	stored, verr := core.Load()
	if verr != nil {
		return false
	}
	named := selector{target: target}
	now := time.Now()
	for _, g := range stored {
		if g.Active(now) && named.matches(g) && (within == "" || g.Agent == within) {
			return true
		}
	}
	return false
}

// nearestTarget is the capability ID or plugin name a target that names
// neither was most likely meant for, or "" when none is close enough. By the
// rule `rta explain` answers the same name by, so that a role line and a tile
// of one capability that went are not told two things.
func nearestTarget(catalog func() []plugin.Capability, typed string) string {
	var items []match.Item
	seen := map[string]bool{typed: true}
	offer := func(it match.Item) {
		if !seen[it.ID] {
			seen[it.ID] = true
			items = append(items, it)
		}
	}
	for _, c := range catalog() {
		// The plugin before what it has, which is the order equals keep.
		offer(match.Item{ID: core.Namespace(c.ID)})
		offer(match.Item{ID: c.ID, Summary: c.Summary, Keywords: c.Keywords})
	}
	for _, at := range match.Offer(typed, items, 1) {
		return items[at].ID
	}
	return ""
}

// nearestStandingTarget is the target of an active grant that a mistyped name
// was most likely meant for, or "" when none is close enough to be worth
// saying. Never the name that was typed: a hint that offers back what the
// operator just wrote reads as advice and is the one sentence that cannot help.
// Among the grants of within when it is set (revokeOutcome): over the operator
// channel, "did you mean" naming another agent's grant is that grant disclosed.
func nearestStandingTarget(typed, within string) string {
	stored, verr := core.Load()
	if verr != nil {
		return ""
	}
	now := time.Now()
	var targets []string
	seen := map[string]bool{typed: true}
	for _, g := range stored {
		if g.Active(now) && !seen[g.Target] && (within == "" || g.Agent == within) {
			seen[g.Target] = true
			targets = append(targets, g.Target)
		}
	}
	return near.Word(typed, targets)
}

// resolveAgent decides who a grant is for when the operator did not say.
//
// Every server is named (`rta mcp serve --as`), and Grant.Agent matches
// exactly with no wildcard, so a grant naming nobody authorizes nothing —
// it would be a row `grant list` shows and the gate ignores, which is the
// dead end the one-gate change exists to remove. Refusing outright would
// mean typing `--agent claude` on every grant for the overwhelmingly common
// machine that has exactly one, so: one known agent is the answer, several
// is a question, none is a setup problem worth naming.
//
// Known means connected right now, or holding a grant already. Those are
// the two populations an operator could be thinking of, and a name from
// either is one they have already used.
//
// The record does not fill a name in on its own, since a name from an old
// session may be a client long gone, but it does make the guess a question.
// Filled in from the first two alone, the guess went to the one agent holding a
// grant while another had just been refused and was the one the operator was
// answering: `grant allow kv.get prod/db/password` with no --agent issued the
// password to codex, an agent that had never connected, because claude, whose
// refusal it answered, held no grant. One known agent is the answer only when
// the record has seen no other.
//
// sf is the surface asking, for the name its refusals give the agent input.
func resolveAgent(sf plugin.Surface, asked string) (string, *view.Error) {
	if agent := strings.TrimSpace(asked); agent != "" {
		return agent, nil
	}
	known := knownAgents()
	seen := agentsSeen()
	switch {
	case len(known) == 1 && len(seen) == 1:
		return known[0], nil
	case len(known) == 0:
		// Not "no agent has connected": the log shows the ones that did, and
		// told they never had, an operator whose agent called an hour ago and
		// whose grant has since expired was sent looking for a name they had
		// already used. The guess above stops at what is connected or holds a
		// grant, since a name from an old session may be a client long gone;
		// the person asking can be shown them.
		hint := "no agent is connected right now and none holds a grant"
		if len(seen) > 0 {
			hint += " — the log has seen " + strings.Join(seen, ", ")
		}
		return "", view.Errorf("grant.noagent", "name the agent this is for, with %s", sf.InputName("agent")).
			WithHint(hint + "; the name is the one from " +
				"`rta mcp serve --as`, which `rta mcp install <client>` sets to the client's name")
	default:
		return "", view.Errorf("grant.whichagent",
			"name the agent this is for, with %s — this machine knows %s",
			sf.InputName("agent"), strings.Join(seen, ", ")).
			WithHint("a grant matches one agent exactly: issued to the wrong one, it lets that " +
				"agent in and leaves the one that asked refused")
	}
}

// loggedAgents is the agent names in the last stretch of the log, sorted.
func loggedAgents() []string {
	entries, err := agentlog.Read(500)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.Agent != "" {
			seen[e.Agent] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// knownAgents is every agent name this machine has seen: connected now, or
// holding a grant. Sorted and deduplicated, so the refusal above reads the
// same way twice.
func knownAgents() []string {
	seen := map[string]bool{}
	if open, err := session.List(); err == nil {
		for _, s := range open {
			if s.Agent != "" {
				seen[s.Agent] = true
			}
		}
	}
	if grants, verr := core.Load(); verr == nil {
		for _, g := range grants {
			if g.Agent != "" {
				seen[g.Agent] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// agentsSeen is every name an agent has been seen under: connected now,
// holding a grant, or in the record. knownAgents is the first two, and what a
// grant fills in on its own; this is the three, and what a lock, a filter and
// a completion are checked against, because the agent an incident is about
// is as likely to have called an hour ago as to be connected now.
func agentsSeen() []string {
	seen := map[string]bool{}
	for _, n := range knownAgents() {
		seen[n] = true
	}
	for _, n := range loggedAgents() {
		seen[n] = true
	}
	return slices.Sorted(maps.Keys(seen))
}

// SuggestAgents completes an agent name from the ones this machine has seen,
// for every command that takes one to filter by.
func SuggestAgents(context.Context, plugin.Request) []string { return agentsSeen() }

// grantNeeded refuses a grant that could never be spent. Reads are free —
// core.Required is the one gate, and a Read on the base connection passes it
// without a row — so a grant on one is a row `grant list` shows as live that
// the gate never consults; and a capability reserved for the person at the
// terminal is never a tool, so no call could ever reach the grant. Both used
// to succeed, and read back as "done" — the same dead end a typo'd target
// is refused for above, reached by a correct spelling.
//
// A plugin name is asked the same question of everything in it: `grant allow
// sys` on a plugin of reads is the same nothing, spelled wider.
func grantNeeded(sf plugin.Surface, catalog func() []plugin.Capability, target, profile string) *view.Error {
	var caps []plugin.Capability
	for _, c := range catalog() {
		if c.ID == target || core.Namespace(c.ID) == target {
			caps = append(caps, c)
		}
	}
	human := 0
	takesProfile := false
	for _, c := range caps {
		if c.HumanOnly {
			human++
			continue
		}
		if core.Required(c, profile) {
			return nil
		}
		takesProfile = takesProfile || plugin.Profilable(c)
	}
	hint := sf.CapabilityWith("grant.list", "detail") + " shows what needs a grant, what needs none, and what is never a tool"
	// A read needs none on the base connection and one on every other, so
	// "agents can already call it" is true only of a call that names no
	// profile — and a grant that names one is the one somebody who reached
	// this refusal with a service's name in hand was after.
	// And a read's refusal is answered on the box that would have made it one:
	// the profile, when the target takes one, and otherwise the target itself.
	until, fix := "", "target"
	if takesProfile {
		until, fix = " "+core.UntilAProfile, "profile"
		hint += "; a call that names a connection needs one: `" + sf.Call("grant.allow",
			plugin.Arg{Name: "target", Value: target, Positional: true}, plugin.Arg{Name: "profile", Value: plugin.Placeholder("name")}) + "`"
	}
	switch {
	case human == len(caps) && len(caps) == 1:
		return view.Errorf("grant.needless",
			"%s is never a tool — only the person at the terminal runs it, so no call could spend a grant on it", target).
			WithHint(hint).WithInput("target")
	case human == len(caps):
		return view.Errorf("grant.needless",
			"%s has nothing an agent can call — everything in it is for the person at the terminal", target).
			WithHint(hint).WithInput("target")
	case len(caps) == 1:
		return view.Errorf("grant.needless",
			"%s needs no grant — it is a read, and agents can already call it%s", target, until).
			WithHint(hint).WithInput(fix)
	default:
		return view.Errorf("grant.needless",
			"%s needs no grant — everything in it is a read, and agents can already call those%s", target, until).
			WithHint(hint).WithInput(fix)
	}
}

// unknownAgentNote says when a name is one this machine has never seen an
// agent under, beside the names it has and the one the typed name is probably
// a slip for. Not a refusal: the first grant on a fresh machine is issued
// before the client has ever connected, and the name on it is the one `rta mcp
// install` just wrote. But a grant matches its agent exactly, so `--agent
// cluade` is a row that authorizes nothing and looks live, and a lock on it
// freezes nobody while the screen says "locked" — and the moment to say so is
// while the operator is still looking. Measured before the row is written,
// because afterwards the name on it is one this machine knows.
//
// seen is agentsSeen: a name from the record counts as one the machine has
// seen, since an agent that called last week and holds nothing now is the one
// an incident is about.
func unknownAgentNote(seen []string, agent string) string {
	if len(seen) == 0 || slices.Contains(seen, agent) {
		return ""
	}
	note := fmt.Sprintf("note: no agent named %q has connected, holds a grant or appears in the record — this machine knows %s",
		agent, strings.Join(seen, ", "))
	if near := nearestName(agent, seen); near != "" {
		note += " (did you mean " + near + "?)"
	}
	return note
}

// UnknownAgentNote is unknownAgentNote for a name typed into another command
// that names an agent, asked of what this machine has seen now.
func UnknownAgentNote(agent string) string { return unknownAgentNote(agentsSeen(), agent) }

// nearestName is the one name in names a slip of the keyboard could have made
// name from, or "" when none is near enough to be a guess worth printing: at
// most a third of the word away, one edit for a short name. A swap of two
// neighbouring letters is one edit, since that is the typo.
func nearestName(name string, names []string) string {
	name = strings.ToLower(name)
	allowed := max(1, len([]rune(name))/3)
	best, bestDistance := "", allowed+1
	for _, n := range names {
		if d := near.Distance(name, strings.ToLower(n)); d < bestDistance {
			best, bestDistance = n, d
		}
	}
	return best
}

// olderServerNote warns when a server that is open right now is running a
// build this one is not, because that server is the one that will be asked
// to honour what was just issued.
//
// **A process keeps the code it started with**, and these stay open for
// days. A grant is stamped here from the config file as it is now; a server
// started before an upgrade decides by the rules it was built with, and when
// the two disagree the call is refused under the sentence an ungranted call
// gets — so nothing on screen connects the refusal to the grant that was
// just issued, and the remedy reached for is to issue it again.
//
// Beside the notes above and for their reason: the clock on a 15-minute
// grant is already running, and this is the moment the operator is still
// looking. Said for every open server on another build rather than only the
// ones named by this grant — a grant names one agent, a client can hold
// several servers open under it, and which of them takes the next call is
// not something this can know.
func olderServerNote() string {
	named, n := olderServersNamed()
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("note: %s open on another build of rta — reconnect the client, or this grant "+
		"can be refused by a server deciding from the build it started with: %s",
		format.Count(n, "server is", "servers are"), named)
}

// olderServersNamed is "claude (pid 17188), cursor (pid 22451)" for every
// server open on a build this one is not, with how many of them there are.
//
// Two surfaces report this — `grant allow` at the moment of issue, `grant
// list` over the roster — and somebody who sees both has to be told about
// the same set in the same words, so neither composes the list itself.
func olderServersNamed() (string, int) {
	others := session.OtherBuilds(session.Self())
	named := make([]string, 0, len(others))
	for _, s := range others {
		named = append(named, s.Named())
	}
	return strings.Join(named, ", "), len(others)
}

// olderServerWarning is that same fact on the roster, where a grant that will
// be refused is listed looking perfectly healthy.
//
// A warning rather than a row, because it is not about any one grant: the rows
// are a complete account of what is on disk, and this is the part the table
// cannot see — how a process that started on another build will decide.
// The refusal an agent gets says nothing about it on purpose (refuseMissing
// keeps it byte-identical to an ungranted call, so an agent cannot enumerate
// the operator's profiles), and that is exactly why the person reading the
// roster has to be able to find it here.
//
// And on what issues a role, an environment or a grant beside an answer (IssuedTogether), whose
// grants the answer lists.
func olderServerWarning() *view.Error {
	named, n := olderServersNamed()
	if n == 0 {
		return nil
	}
	return &view.Error{
		Code: "core.grant.older.server",
		Message: fmt.Sprintf("%s open on another build of rta, and a server decides by the build it "+
			"started with, so a grant listed here can still be refused",
			format.Count(n, "server is", "servers are")),
		Hint: "reconnect the client: " + named,
		// Every row is there: this is about how a server will judge them,
		// so it heads the roster as a warning and never as partial.
		Advisory: true,
	}
}

// cappedNote words a TTL that came back shorter than asked, naming which
// ceiling bit — byPolicy and capWhere are parseTTL's own verdict, not
// re-derived here a second time.
func cappedNote(n buildNotes) string {
	if n.asked <= n.ttl {
		return ""
	}
	if n.byPolicy {
		return fmt.Sprintf("capped at %s by your team's policy (you asked for %s) — %s",
			format.Duration(n.ttl), format.Duration(n.asked), n.capWhere)
	}
	return fmt.Sprintf("capped at the %s maximum (you asked for %s)", format.Duration(core.MaxTTL), format.Duration(n.asked))
}

// profilelessNote warns when a grant names no connection for a plugin that has
// some. A call on a namespace with profiles has to name one, and covers() matches
// the profile exactly, so the grant is issued, listed healthy and never matches a
// call — the same dead end refuseMissing's hint closes from the refusal's side.
// Said on the receipt, where the person is looking while the clock runs, and only
// when a capability the grant reaches could be called on a profile at all: a
// namespace's other capabilities take no profile and are covered as ever.
func profilelessNote(catalog func() []plugin.Capability, g core.Grant) string {
	if g.Profile != "" {
		return ""
	}
	ns := core.Namespace(g.Target)
	reaches := false
	for _, c := range catalog() {
		if core.Namespace(c.ID) != ns || c.HumanOnly || !plugin.Profilable(c) || !core.Required(c, "") {
			continue
		}
		if g.Target == ns || g.Target == c.ID {
			reaches = true
			break
		}
	}
	if !reaches {
		return ""
	}
	cfg, err := config.Load()
	if err != nil {
		return ""
	}
	names := cfg.ProfilesFor(ns)
	if len(names) == 0 {
		return ""
	}
	return fmt.Sprintf("note: %s has %s (%s), and an agent's call on it must name one — a grant naming none covers no such call; "+
		"`rta grant allow %s --profile %s` does", ns, format.Count(len(names), "profile", "profiles"),
		strings.Join(names, ", "), ns, names[0])
}

// inactiveProfileNote warns when a grant names an environment that is not
// the one switched on: the MCP bound refuses every profile but the active
// one, so the grant does nothing until `rta use` — and the clock is running.
//
// The environment is what is switched on, never one connection of it: a
// grant on `staging/analytics` said `rta use staging/analytics`, which `rta
// use` refuses by name, so the one command the note offered was the one that
// could not be run.
func inactiveProfileNote(g core.Grant) string {
	environment := config.RefName(g.Profile)
	if on := profiles.Active(); on != "" && g.Profile != "" && environment != on {
		return fmt.Sprintf("note: %s is switched on, so this grant does nothing until "+
			"`rta use %s` — no agent can reach %s while you are working elsewhere",
			on, environment, environment)
	}
	return ""
}

// movedSince is pluginhost.Moved, a var for a test: what is installed under a name is the
// machine's, and which build of it this process loaded is decided before any test runs.
var movedSince = pluginhost.Moved

// movedUnder is the plugins that grants are on and that are not, on this machine, what this rta
// started with any more: by namespace, the build installed now, "" where none may run.
func movedUnder(grants []core.Grant) map[string]string {
	moved, asked := map[string]string{}, map[string]bool{}
	for _, g := range grants {
		ns := core.Namespace(g.Target)
		if asked[ns] {
			continue
		}
		asked[ns] = true
		if now, _, is := movedSince(ns, g.Digest); is {
			moved[ns] = now
		}
	}
	return moved
}

// otherPluginServers names every open server that has another build of a plugin
// than one of grants is bound to, with the plugins it is so of.
//
// The same disagreement as olderServersNamed is about, one level down: a server
// answers with the plugins it started with, `rta plugin upgrade` leaves it the
// old one, and a grant is for one build (core.Grant.Digest). Unlike the build of
// rta, what a server has of a plugin and what a grant asks for are both written
// down, so it is said only of the servers the grant cannot work on: under the
// name it is for, and offering another build than its own.
//
// A server whose record says nothing of its plugins is on an older rta, and
// named for that. One that has the build installed now, which moved has of the
// plugins this rta is behind on, is not the one to start again: this rta is, and
// reconnecting the client would leave the grant as useless there as it is.
func otherPluginServers(moved map[string]string, grants ...core.Grant) []string {
	open, err := session.List()
	if err != nil {
		return nil
	}
	return serversWith(open, grants, func(has string, g core.Grant) bool {
		return has != g.Digest && has != moved[core.Namespace(g.Target)]
	})
}

// serversWith names each server in open that is under the name one of grants is for and has a
// build of its plugin that is asked for, with the plugins it is so of.
func serversWith(open []session.Record, grants []core.Grant, asked func(has string, g core.Grant) bool) []string {
	var named []string
	for _, s := range open {
		var of []string
		for _, g := range grants {
			ns := core.Namespace(g.Target)
			has := s.Plugins[ns]
			if s.Agent == g.Agent && has != "" && asked(has, g) && !slices.Contains(of, ns) {
				of = append(of, ns)
			}
		}
		if len(of) > 0 {
			named = append(named, s.Named(of...))
		}
	}
	return named
}

// HonouredStill names the servers in open that go on letting calls through on grants whose build
// no longer answers here, by having started with it.
//
// **What this machine would run now does not say what a server that is open runs.** An upgrade,
// and a removal just as well, leaves it the plugin it started with, whose build is the one its
// gate compares a grant with. A grant that is listed as covering nothing is one nobody takes back.
func HonouredStill(open []session.Record, grants ...core.Grant) []string {
	return serversWith(open, grants, func(has string, g core.Grant) bool { return has == g.Digest })
}

// StillHonoured is that said of grants, which servers honour.
func StillHonoured(sf plugin.Surface, servers []string, grants ...core.Grant) view.Error {
	named := make([]string, len(grants))
	for i, g := range grants {
		named[i] = g.Named()
	}
	n := len(grants)
	return view.Error{
		Code: "grant.artifact.open",
		Message: fmt.Sprintf("%s bound to a plugin build that no longer answers here, and still %s calls through in a server that started with it: %s",
			format.Count(n, "grant is", "grants are"), format.Plural(n, "lets", "let"), strings.Join(named, ", ")),
		Hint: fmt.Sprintf("reconnect the client to end that: %s; %s takes %s back now", strings.Join(servers, ", "),
			sf.CapabilityName("grant.revoke"), format.Plural(n, "it", "them")),
		Advisory: true,
	}
}

// IssuedOn is what a person who has just issued grants, or is about to, is told of where they
// cover nothing: on a server that refuses every grant, and by the builds of the plugins they are
// on, that a server has another one or that this rta does.
//
// Beside the receipt and for olderServerNote's reason, and said by whatever issues: a grant on a
// build that nothing runs is listed as the grant it was issued for and covers no call.
func IssuedOn(grants ...core.Grant) []view.Error {
	var said []view.Error
	if w := otherGuardWarning(grants); w != nil {
		said = append(said, *w)
	}
	moved := movedUnder(grants)
	if named := otherPluginServers(moved, grants...); len(named) > 0 {
		said = append(said, view.Error{
			Code: "core.grant.older.plugin",
			Message: fmt.Sprintf("%s open with another build of the plugin than this grant is for, and it covers nothing there",
				format.Count(len(named), "server is", "servers are")),
			Hint:     "reconnect the client: " + strings.Join(named, ", "),
			Advisory: true,
		})
	}
	var replaced, gone []string
	for _, ns := range slices.Sorted(maps.Keys(moved)) {
		if moved[ns] == "" {
			gone = append(gone, ns)
		} else {
			replaced = append(replaced, ns)
		}
	}
	// **This rta is the one that is behind.** It answers for the plugins it started with, as a
	// server does, and a screen stays open for days: what is issued from it after an upgrade is
	// for the build before the upgrade, and never for the new one, whose capabilities it has not
	// read and has shown nobody.
	if len(replaced) > 0 {
		said = append(said, view.Error{
			Code: "core.grant.older.here",
			Message: fmt.Sprintf("%s %s replaced since this rta started, and what is issued here is for the build before: "+
				"it covers nothing where the one installed now runs", format.And(replaced), format.Plural(len(replaced), "was", "were")),
			Hint:     "start rta again and issue it there",
			Advisory: true,
		})
	}
	if len(gone) > 0 {
		said = append(said, view.Error{
			Code: "core.grant.older.here",
			Message: fmt.Sprintf("%s %s removed since this rta started, or may not run any more, and what is issued here is for the build before: "+
				"it covers nothing in a server that starts from now on", format.And(gone), format.Plural(len(gone), "was", "were")),
			Hint:     "`rta plugin list` says what became of " + format.Plural(len(gone), "it", "them"),
			Advisory: true,
		})
	}
	return said
}

// behind reports whether a server that is open under a name one of grants is for is known to go
// by something else than they were issued by: the guard, the build of a plugin, or that of rta.
func behind(grants []core.Grant) bool {
	return otherGuardWarning(grants) != nil || len(otherPluginServers(movedUnder(grants), grants...)) > 0 ||
		slices.ContainsFunc(session.OtherBuilds(session.Self()), func(s session.Record) bool {
			return slices.ContainsFunc(grants, func(g core.Grant) bool { return g.Agent == s.Agent })
		})
}

// otherGuardWarning names the servers under a name that one of grants is for that refuse every
// grant, having started under another guard than the one now (guard.Pin).
//
// The agent is told so by the refusal, and rta doctor has a row for it. The person who has just
// issued a grant saw it listed as good, and the agent refused the call it was for.
//
// Not "reconnect the client" alone, for the reason the doctor has: a guard that goes away is what
// an attack on it looks like, and a person who did not change it is not to be told to finish the
// job.
func otherGuardWarning(grants []core.Grant) *view.Error {
	open, _ := session.List() // one that cannot be read is the doctor's to say
	now := guard.Standing()
	var named []string
	for _, s := range open {
		if guard.Refuses(s.Guard, now) && slices.ContainsFunc(grants, func(g core.Grant) bool { return g.Agent == s.Agent }) {
			named = append(named, s.Named())
		}
	}
	n := len(named)
	if n == 0 {
		return nil
	}
	return &view.Error{
		Code: "core.grant.other.guard",
		Message: fmt.Sprintf("%s open that started under another grant guard than the one now, and %s every call that needs a grant",
			format.Count(n, "server is", "servers are"), format.Plural(n, "it refuses", "they refuse")),
		Hint: "if you changed the guard, reconnect the client: " + strings.Join(named, ", ") +
			"; if you did not, something else did, and `rta agent log` is where to look first",
		Advisory: true,
	}
}

// IssuedTogether is IssuedOn for the grants of a role, of an environment or of an answer to a waiting
// call, with what notesOn says last beside one that is typed: that a server which is open runs
// another build of rta. Once, since it is said of the server and not of a line. A warning on every
// surface, since the footer of the TUI holds a line and opens an answer that has one as a page.
func IssuedTogether(grants ...core.Grant) []view.Error {
	said := IssuedOn(grants...)
	if w := olderServerWarning(); w != nil {
		said = append(said, *w)
	}
	return said
}

// issuedOnNotes is IssuedOn as the lines of a receipt.
func issuedOnNotes(grants ...core.Grant) []string { return asNotes(IssuedOn(grants...)) }

func asNotes(said []view.Error) []string {
	notes := make([]string, len(said))
	for i, e := range said {
		notes[i] = "note: " + e.Message
		if e.Hint != "" {
			notes[i] += " — " + e.Hint
		}
	}
	return notes
}

// otherPluginWarning says it of the roster, for olderServerWarning's reason: of
// the grants listed as good. One marked replaced is not for the build here
// either, and has the warning about that.
func otherPluginWarning(grants []core.Grant, states []core.ArtifactState) *view.Error {
	var good []core.Grant
	for i, state := range states {
		if state == core.ArtifactCurrent {
			good = append(good, grants[i])
		}
	}
	// A roster is judged by the builds installed now (boundBy), so none that is good is on one
	// that this rta alone still has.
	named := otherPluginServers(nil, good...)
	if len(named) == 0 {
		return nil
	}
	return &view.Error{
		Code: "core.grant.older.plugin",
		Message: fmt.Sprintf("%s open with another build of a plugin than a grant listed here is for, and it "+
			"covers nothing there", format.Count(len(named), "server is", "servers are")),
		Hint:     "reconnect the client: " + strings.Join(named, ", "),
		Advisory: true,
	}
}

// registryView is the registry as profile.Lookup reads it, rebuilt from the
// three accessors this plugin is handed: the catalogue, the artifact behind a
// namespace, and what the plugin declares that this rta refuses to run. Lookup
// asks a registry those three things — what a plugin declares, all of it, and
// whether it is external and which build.
// Origin.Path is only ever asked whether it is set, which is what a digest
// stands for here: Registry.Artifact answers a digest for an external plugin
// and nothing for a built-in, so the two cannot disagree.
type registryView struct {
	catalog  func() []plugin.Capability
	artifact func(string) (string, bool)
	refused  RefusedBy
}

func (r registryView) Capabilities() []plugin.Capability { return r.catalog() }

func (r registryView) RefusedBy(namespace string) []registry.Refused { return r.refused(namespace) }

// notesOn is what a person is told of grants beside what they let through, each thing
// once: what they reach, whether anything stands in their way, and that a server open now
// may decide by other rules. For a grant that was typed and one named by the call that
// lacked it, which said less of the same grant while each kept a list of its own.
//
// seen is the agents this machine knows (unknownAgentNote), and none where the name was
// not typed.
func (r registryView) notesOn(seen []string, grants ...core.Grant) []string {
	var notes []string
	add := func(all ...string) {
		for _, n := range all {
			if n != "" && !slices.Contains(notes, n) {
				notes = append(notes, n)
			}
		}
	}
	for _, g := range grants {
		add(reachNotes(r.catalog, g)...)
		add(credentialNote(r.catalog, g), inactiveProfileNote(g), unusableProfileNote(r.catalog, r.artifact, r.refused, g),
			profilelessNote(r.catalog, g), unknownAgentNote(seen, g.Agent), lockedNote(g.Agent, 1))
	}
	add(olderServerNote())
	return notes
}

// lockedNote warns when a lock refuses every call of the agent a grant is for: the receipt
// says the agent may, and nothing it says is let through until the lock is lifted. n is how
// many grants it is said of at once.
func lockedNote(agent string, n int) string {
	locks, _ := lockdown.NewPin().Covering(agent, "")
	if len(locks) == 0 {
		return ""
	}
	if locks[0].Held() {
		return "note: the locks rta keeps cannot be read or do not verify, so every call is refused until `" +
			plugin.SurfaceCLI.Call("lock.list") + "` has been looked at"
	}
	who, lift := make([]string, len(locks)), make([]string, len(locks))
	for i, l := range locks {
		who[i], lift[i] = l.Said(), "`"+l.LiftCall(plugin.SurfaceCLI)+"`"
	}
	return fmt.Sprintf("note: %s %s locked, so %s nothing until %s", format.And(who), format.Plural(len(locks), "is", "are"),
		format.Plural(n, "this grant does", "these grants do"), format.And(lift))
}

func (r registryView) Origin(namespace string) (registry.Origin, bool) {
	digest, known := r.artifact(namespace)
	if !known || digest == "" {
		return registry.Origin{}, known
	}
	return registry.Origin{Path: "external", Digest: digest}, true
}

// unusableProfileNote warns when a grant names a connection every call through
// is refused for. The profile exists, so the grant is issued and listed like a
// working one, and each call the agent then makes is refused under the
// sentence an ungranted call is told — which tells the operator to issue the
// grant again. That sentence is the same for every way a profile can be
// unusable on purpose, so the names of the operator's connections cannot be
// read off it; the reason is told here instead, to the person who issued the
// grant, who is the one who can fix it.
//
// Asked of the check the MCP gate runs (profile.Lookup), against one
// capability the grant reaches: what `profile list` calls invalid is what that
// refuses, and a note that disagreed with the gate would be a second opinion
// about a call.
func unusableProfileNote(catalog func() []plugin.Capability, artifact func(string) (string, bool), refused RefusedBy, g core.Grant) string {
	if g.Profile == "" {
		return ""
	}
	cfg, err := config.Load()
	if err != nil {
		return ""
	}
	ns := core.Namespace(g.Target)
	for _, c := range catalog() {
		if core.Namespace(c.ID) != ns || c.HumanOnly || !plugin.Profilable(c) || (g.Target != ns && g.Target != c.ID) {
			continue
		}
		_, verr := profiles.Lookup(cfg, c, g.Profile, registryView{catalog, artifact, refused})
		if verr == nil {
			return ""
		}
		note := fmt.Sprintf("note: profile %s cannot be used, so every call through this grant is refused until it is fixed — %s",
			g.Profile, verr.Message)
		if verr.Hint != "" {
			note += " (" + verr.Hint + ")"
		}
		return note
	}
	return ""
}

// PrepareRemote is the server half of remote issuance, wired into the serve
// command by the app layer (the kv.Reveal pattern: "this server prepares
// grants" is a line somebody typed, never a transitive import). label is
// the enrolled operator the envelope verified; it lands in the grant's From
// as attribution the roster promised — one label, one person.
//
// agent is the serving process's own --as name, and a draft for any other
// agent is refused (elsewhere): the grant file is every server's of this
// account while a roster is one server's, and the guard's signing set is the
// machine's, so without this an operator enrolled on staging issued grants for
// prod's agent through staging's channel. The name is still never filled in,
// for buildGrant's reason: the operator types it, and this only checks it.
func PrepareRemote(agent string, catalog func() []plugin.Capability,
	artifact func(string) (string, bool), refused RefusedBy) func(spec operatorid.IssueSpec, label string) (operatorid.Prepared, *view.Error) {
	return func(spec operatorid.IssueSpec, label string) (operatorid.Prepared, *view.Error) {
		if asked := strings.TrimSpace(spec.Agent); asked != "" && asked != agent {
			return operatorid.Prepared{}, elsewhere(asked, agent)
		}
		// No surface crosses the operator channel, so the draft's refusals
		// are worded for the command line most operators issue from — the
		// known limit pkg/plugin/naming.go records.
		g, notes, verr := buildGrant(plugin.SurfaceUnknown, catalog, artifact, refused, spec, core.FromOperatorPrefix+label)
		if verr != nil {
			return operatorid.Prepared{}, verr
		}
		// The ceiling before the signature, as runApprove has it before the passphrase. The
		// submitted grant is held to it too, which refused one the operator had signed, and
		// a dry run stops short of that and showed a grant that nobody could issue.
		if verr := core.CheckCeiling(g.Target, g.Scope, g.Profile); verr != nil {
			return operatorid.Prepared{}, verr
		}
		// The binding is the guard state's, the single source of truth the
		// store will verify against — never the request's, and never the
		// channel's own config, which could drift from it.
		g.Server = guard.BoundServer()
		p := operatorid.Prepared{Grant: g}
		if n := cappedNote(notes); n != "" {
			p.Notes = append(p.Notes, n)
		}
		// With the draft and not with the answer to the issue, as every other thing the
		// server knows of a grant is: the dry run and the receipt both show these.
		p.Notes = append(p.Notes, WouldReplace(g)...)
		if n := inactiveProfileNote(g); n != "" {
			p.Notes = append(p.Notes, n)
		}
		if n := unusableProfileNote(catalog, artifact, refused, g); n != "" {
			p.Notes = append(p.Notes, n)
		}
		if n := profilelessNote(catalog, g); n != "" {
			p.Notes = append(p.Notes, n)
		}
		p.Notes = append(p.Notes, reachNotes(catalog, g)...)
		if n := credentialNote(catalog, g); n != "" {
			p.Notes = append(p.Notes, n)
		}
		return p, nil
	}
}

// RevokeRemote is the server half of remote revocation, wired like
// PrepareRemote, with the catalogue it too reads. Revocation asks for no guard
// signature in either mode — taking authority away is the fail-safe direction,
// the same reasoning that lets `grant revoke` run without the passphrase
// locally.
//
// **The catalogue is the server's, and that is why the check on a name nothing
// answers to is made here and not by the machine that typed it.** A mistyped
// capability is an all-clear the same way over the operator channel — exit 0,
// the grant still standing — and on a shared server, which is the revoke made
// in a hurry with other people's agents on it, the hurry is greater. Only this
// side can say whether the name is one of its plugins.
//
// agent is the serving process's own --as name, PrepareRemote's: a revoke
// naming another agent is refused, and one naming none takes back this agent's
// grants alone, --all included. Everything the outcome says is said of those
// grants too — whether any is active, which one still covers the target, the
// name a typo was likely meant for — since each would otherwise tell this
// server's operator something about another server's.
func RevokeRemote(agent string, catalog func() []plugin.Capability) func(spec operatorid.RevokeSpec, write bool) (operatorid.RevokeOutcome, *view.Error) {
	return func(spec operatorid.RevokeSpec, write bool) (operatorid.RevokeOutcome, *view.Error) {
		spec.Target = core.Normalize(spec.Target)
		if verr := revokeSelector(spec).check(plugin.SurfaceUnknown); verr != nil {
			return operatorid.RevokeOutcome{}, verr
		}
		// Role counts as a selector here as it does locally: `revoke --role dev`
		// takes one role back from every agent, and refusing it for naming
		// nothing sent an operator to --all, the widest revoke there is. Worded
		// for the command line, as PrepareRemote's refusals are.
		if !spec.All && spec.Target == "" && strings.TrimSpace(spec.Profile) == "" &&
			strings.TrimSpace(spec.Agent) == "" && strings.TrimSpace(spec.Role) == "" {
			sf := plugin.SurfaceUnknown
			return operatorid.RevokeOutcome{}, view.Errorf("grant.notarget", "name a capability, or give %s", sf.InputName("all")).
				WithHint("`" + sf.Call("grant.list", plugin.Arg{Name: "server", Value: plugin.Placeholder("name")}) +
					"` shows what is currently allowed there")
		}
		// The record as sent, as `grant revoke` takes it here, and white space
		// alone refused for givenRecord's reason: this client refuses it before
		// sending, and one that did not must not be read as every record.
		if verr := givenRecord(plugin.SurfaceUnknown, spec.Scope); verr != nil {
			return operatorid.RevokeOutcome{}, verr
		}
		// Narrowed after the checks above, which read the revoke as it was
		// sent: filled in before them, a revoke naming nothing would pass as
		// one naming this agent, and take back every grant it holds.
		if spec.Agent != "" && spec.Agent != agent {
			return operatorid.RevokeOutcome{}, elsewhere(spec.Agent, agent)
		}
		spec.Agent = agent
		out, verr := revokeOutcome(spec, write, agent)
		if verr != nil {
			return operatorid.RevokeOutcome{}, verr
		}
		if verr := unknownRevokeTarget(plugin.SurfaceUnknown, plugin.Placeholder("name"), catalog, spec, out, agent); verr != nil {
			return operatorid.RevokeOutcome{}, verr
		}
		out.Agent = agent
		return out, nil
	}
}

// elsewhere refuses an operator-channel grant verb naming an agent other than
// the server's own.
func elsewhere(asked, agent string) *view.Error {
	return view.Errorf("grant.agent.elsewhere",
		"this server answers for the grants of the agent %q alone, and this one names %q", agent, asked).
		WithHint("reach it through the server that runs as " + asked + ", or at that machine's terminal").
		WithInput("agent")
}

// revokeOutcome runs one revocation under the store's lock. The count, the
// surviving-coverage answer and the rows written back are three answers to
// one question, so they are all decided from the snapshot the lock is held
// over — deriving them from an unlocked read let an operator be told
// "revoked 1 grant" while a Reserve running at that instant put the
// grant back.
//
// within is the agent whose grants the revoke answers for, the server's own
// over the operator channel; a grant naming any other is left as it is and
// counted for nothing. Empty is this machine's own revoke, which answers for
// every agent's.
func revokeOutcome(spec operatorid.RevokeSpec, write bool, within string) (operatorid.RevokeOutcome, *view.Error) {
	out, _, _, verr := revokeDetailed(spec, write, within)
	return out, verr
}

// revokeDetailed is revokeOutcome with the grants it took back, or would, as
// they stood, and those it left: the operator channel's answer is a count and
// stays one, and the person at this machine is told which grants went, or what
// a revoke that took none missed, from the same snapshot the count was taken
// from.
func revokeDetailed(spec operatorid.RevokeSpec, write bool, within string) (_ operatorid.RevokeOutcome, gone, left []core.Grant, _ *view.Error) {
	// Said back, so a client that asked for exact can tell this revoke
	// matched it from one by a server that never heard of it.
	out := operatorid.RevokeOutcome{Exact: spec.Exact}
	sel := revokeSelector(spec)
	verr := core.Mutate(func(stored []core.Grant) ([]core.Grant, bool) {
		now := time.Now()
		kept := make([]core.Grant, 0, len(stored))
		// live is the active subset of kept. The stored file also holds rows
		// that authorize nothing — expired, or spent and waiting on a refund
		// — and those must survive a revoke of some other target without ever
		// being counted or reported as covering anything.
		var live []core.Grant
		defer func() { left = live }()
		gone = nil
		for _, g := range stored {
			if within != "" && g.Agent != within {
				kept = append(kept, g)
				continue
			}
			// Revoking a plugin takes back every grant inside it: the point of
			// `rta grant revoke kv` in a hurry is that nothing kv-shaped survives
			// it, not that grants naming a capability slip through. The rule,
			// and exact's reading of it, is selector's, shared with renew.
			match := sel.matches(g)
			active := g.Active(now)
			if match {
				if active {
					gone = append(gone, g)
				}
				continue
			}
			kept = append(kept, g)
			if active {
				live = append(live, g)
			}
		}
		if len(gone) == 0 && len(live) == 0 {
			out.NoneActive = true
			return nil, false
		}
		// A row naming exactly this target can be gone while a wider grant
		// still authorizes every call it would ever make — reporting only
		// whether a matching row existed, without asking whether the target is
		// still reachable through something wider, is how a namespace grant on
		// kv survived `rta grant revoke kv.get` while the operator was told
		// there was nothing to revoke — true of the row, false of the access.
		out.Still = stillCovering(live, spec)
		out.Revoked = len(gone)
		if len(gone) == 0 || !write {
			return nil, false
		}
		return kept, true
	})
	return out, gone, left, verr
}

// maxStanding is how many grants a revoke that took none lists. More than a few is a
// roster, and the line then says which command shows it.
const maxStanding = 3

// changing is what a command does to the grants a selector matches, for the sentence that
// offers it again: the command's name, and what it does to the grant it is run on.
type changing struct{ capability, effect string }

var (
	revoking = changing{"grant.revoke", "takes it back"}
	renewing = changing{"grant.renew", "extends it"}
)

// names reports whether s says which grants it is for, rather than asking for whatever stands.
func (s selector) names() bool {
	return s.target != "" || s.scope != "" || s.profile != "" || s.agent != "" || s.role != ""
}

// notFound is the refusal of a revoke or a renewal that named a grant nobody holds. covered is
// that a wider one stands over what it named, and hints say what does, and what to do.
//
// **It is an error, and not an answer.** What the person at the terminal believes after a revoke
// is that the access is gone, and a script goes by the exit code alone: the one that took back a
// grant under a misspelled agent was told 0, and went on beside the grant that stood. `kv rm` of
// a key that is not there has always failed for that reason. Only a revoke or a renewal of
// everything can find nothing and have done what it was asked.
func (s selector) notFound(covered bool, hints ...string) *view.Error {
	said := "no active grant for " + s.target
	switch {
	case s.exact:
		// Every part named: the ones left out are what exact reads as
		// none, and "no active grant for kv.get" beside a roster of
		// kv.get grants read as a revoke that failed.
		said = "no active grant is exactly " + s.described()
	case s.target == "":
		// Narrowed by who or where alone: "no active grant for ." is the
		// sentence for a target, without the target it did not have.
		said = "no active grant " + s.narrowed()
	case covered:
		// "No active grant" would be a flat lie here: nothing named this
		// target exactly, but something else still authorizes it.
		said = "no grant named exactly " + s.target + " to remove"
	default:
		// Said with what it was narrowed to. "No active grant for
		// cert.expiry" after `--agent other` read as no grant on
		// cert.expiry at all, beside the one another agent holds: a
		// mistyped agent name, and an operator told access is gone that
		// is not.
		if narrowed := s.narrowed(); narrowed != "" {
			said += ", " + narrowed
		}
	}
	return view.Errorf("grant.notfound", "%s", said).
		WithHint(strings.Join(slices.DeleteFunc(hints, func(h string) bool { return h == "" }), "; "))
}

// missed is the hint for a selector that matched none of the grants in left: the record or the
// agent that a slip of the keyboard made its own from, with the call that names it, more given
// to it, and what still stands for what it named.
//
// "No active grant for kv.get, on tokk" is true, and reads as all clear beside the grant on
// tok: the words of the one who typed them are the last place they see the slip in. A record
// and an agent are names nobody declares, so whether one is misspelled cannot be known, only
// what stands beside it.
func (s selector) missed(sf plugin.Surface, to changing, left []core.Grant, more ...plugin.Arg) string {
	on := selector{target: s.target}
	var standing []string
	over := 0
	for _, g := range left {
		switch {
		case !on.matches(g):
		case len(standing) == maxStanding:
			over++
		default:
			standing = append(standing, fmt.Sprintf("%s for %s (%s left)", g.Named(), subject(g), format.Left(time.Until(g.Expires))))
		}
	}
	list := sf.CapabilityName("grant.list")
	if len(standing) == 0 {
		return list + " shows what is currently allowed"
	}
	line := "still standing: " + strings.Join(standing, ", ")
	if over > 0 {
		line += fmt.Sprintf(" and %d more — %s shows them", over, list)
	}
	if name, meant := s.nearest(left); name != "" {
		line = to.offer(sf, name, meant, more...) + "; " + line
	}
	return line
}

// offer is the call again with the name it was most likely meant to have.
func (c changing) offer(sf plugin.Surface, name string, meant selector, more ...plugin.Arg) string {
	return "did you mean " + name + "? `" + sf.Call(c.capability, slices.Concat(meant.args(), more)...) + "` " + c.effect
}

// nearest is the record or the agent of a grant in left that s was most likely meant to name,
// as a person is shown it, and s naming it: one that, put in the place of what was typed, has s
// match.
func (s selector) nearest(left []core.Grant) (string, selector) {
	for _, named := range []struct {
		in func(*selector) *string
		of func(core.Grant) string
	}{
		{func(s *selector) *string { return &s.scope }, func(g core.Grant) string { return g.Scope }},
		{func(s *selector) *string { return &s.agent }, func(g core.Grant) string { return g.Agent }},
	} {
		meant := s
		typed, box := *named.in(&s), named.in(&meant)
		if typed == "" {
			continue
		}
		var names []string
		for _, g := range left {
			if *box = named.of(g); *box != "" && *box != typed && meant.matches(g) {
				names = append(names, *box)
			}
		}
		if *box = near.Word(typed, names); *box != "" {
			return textclean.Record(*box), meant
		}
	}
	return "", s
}

// args is s as the command that names the same grants again.
func (s selector) args() []plugin.Arg {
	var args []plugin.Arg
	for _, a := range []plugin.Arg{
		{Name: "target", Value: s.target, Positional: true}, {Name: "scope", Value: s.scope, Positional: true},
		{Name: "profile", Value: s.profile}, {Name: "agent", Value: s.agent}, {Name: "role", Value: s.role},
		{Name: "all", Value: s.all}, {Name: "exact", Value: s.exact},
	} {
		if a.Value != "" && a.Value != false {
			args = append(args, a)
		}
	}
	return args
}

// noneRevoked is the refusal of a revoke that named a grant and took none, for the local flow
// and the remote one alike. sent is what was asked and spec what was looked for, which the
// server narrows to its own agent; left is what stands on this machine, and nil for a remote
// server, whose answer is a count. Nil when there is nothing to refuse: a grant was taken, or
// everything was asked for.
func noneRevoked(sf plugin.Surface, sent, spec operatorid.RevokeSpec, server string, out operatorid.RevokeOutcome, left []core.Grant) *view.Error {
	sel := revokeSelector(spec)
	if out.Revoked > 0 || !revokeSelector(sent).names() {
		return nil
	}
	switch {
	case out.NoneActive && server != "":
		return sel.notFound(false, "no grant is active there")
	case out.NoneActive:
		return sel.notFound(false, "no grant is active", stillConnected(sf))
	case out.Still != nil:
		return sel.notFound(true, stillCovered(sf, spec, server, *out.Still))
	case server != "":
		return sel.notFound(false, "`"+sf.Call("grant.list", plugin.Arg{Name: "server", Value: server})+"` shows what is currently allowed there")
	}
	return sel.notFound(false, sel.missed(sf, revoking, left))
}

// noneRenewed is the refusal of a renewal that named a grant and matched none of the active
// ones. A misspelled capability is answered here with the nearest that has a grant, where a
// revoke asks the catalogue first (unknownRevokeTarget).
func noneRenewed(req plugin.Request, sel selector, active []core.Grant) *view.Error {
	if len(active) == 0 {
		return sel.notFound(false, "no grant is active")
	}
	sf := req.Surface()
	var more []plugin.Arg
	if ttl := strings.TrimSpace(req.String("ttl")); ttl != "" {
		more = []plugin.Arg{{Name: "ttl", Value: ttl}}
	}
	offer, meant := "", sel
	var targets []string
	for _, g := range active {
		if meant.target = g.Target; meant.matches(g) {
			targets = append(targets, g.Target)
		}
	}
	if meant.target = near.Word(sel.target, targets); meant.target != "" {
		offer = renewing.offer(sf, meant.target, meant, more...)
	}
	return sel.notFound(false, offer, sel.missed(sf, renewing, active, more...))
}

// stillCovered names the grant that still authorizes what a revoke named, and the revoke that
// takes it.
func stillCovered(sf plugin.Surface, spec operatorid.RevokeSpec, server string, still core.Grant) string {
	return fmt.Sprintf("still covered by an active grant on %s (record: %s) — revoke that too: `%s`",
		still.Target, core.ShownRecord(still.Scope, "any"), sf.Call("grant.revoke", stillArgs(spec, server, still)...))
}

// revokeBody words one outcome, for the local flow and the remote one
// alike — the sentences an operator acts on must not depend on which
// machine computed them. sf is the surface asking, which is this machine's
// either way, for the call a leftover grant is named with, and server the
// remote server the outcome came from, empty for this machine's own. An
// outcome that took nothing is one for everything (noneRevoked).
func revokeBody(sf plugin.Surface, spec operatorid.RevokeSpec, server string, out operatorid.RevokeOutcome,
	gone []core.Grant, bundle string, dry bool,
) string {
	if out.Revoked == 0 {
		return "Nothing to revoke — no grant is active."
	}
	covered := ""
	if out.Still != nil {
		covered = "\n" + stillCovered(sf, spec, server, *out.Still)
	}
	// A server's outcome lists nothing (goneLines), so its count says whose
	// grants they were: its own agent's, the only ones it takes back.
	count := format.Count(out.Revoked, "grant", "grants")
	if server != "" && spec.Agent != "" {
		count += " for agent " + spec.Agent
	}
	if dry {
		return "would revoke " + count + goneLines(sf, gone, true) + covered
	}
	taken := "revoked " + count + goneLines(sf, gone, false)
	if bundle != "" {
		taken += "\nall of them are what `" + bundle + "` issues: one call puts the set back, for a new window"
	}
	return taken + covered
}

// goneLines is the grants a revoke took back, or would, each in the sentence
// `grant allow` said it in, and — for one that is gone — the call that puts it
// back. The receipt of "revoked 5 grants" was a count, and a count cannot be
// checked against what was meant: the revoke that took the wrong five had to
// be retyped from memory.
//
// The call is the grant as it stood: what time and what uses it had left, not
// what it was first issued with, since putting back a spent grant with its
// first budget would be a widening nobody asked for. It is a line to read and
// to run by hand; rta runs nothing on a revoke's behalf.
//
// The remote flow has a count and nothing to list: the operator channel's
// answer carries one, and a server on an older rta could not send more.
func goneLines(sf plugin.Surface, gone []core.Grant, dry bool) string {
	if len(gone) == 0 {
		return ""
	}
	now := time.Now()
	var b strings.Builder
	b.WriteString(":")
	for _, g := range gone {
		b.WriteString("\n  " + subject(g) + " may " + describe(g))
		if !dry {
			b.WriteString("\n    re-issue: " + reissueCall(sf, g, now))
		}
	}
	return b.String()
}

// reissueCall is the `grant allow` that gives g back with what it had left.
func reissueCall(sf plugin.Surface, g core.Grant, now time.Time) string {
	args := []plugin.Arg{{Name: "target", Value: g.Target, Positional: true}}
	if g.Scope != "" {
		args = append(args, plugin.Arg{Name: "scope", Value: g.Scope, Positional: true})
	}
	if g.Profile != "" {
		args = append(args, plugin.Arg{Name: "profile", Value: g.Profile})
	}
	if g.Agent != "" {
		args = append(args, plugin.Arg{Name: "agent", Value: g.Agent})
	}
	left := max(g.Expires.Sub(now), time.Second)
	if left >= time.Minute {
		// Rounded down to the minute: a command somebody reads and runs by hand
		// is not improved by seconds, and never rounding up keeps it from
		// giving back more time than was left.
		left = left.Truncate(time.Minute)
	}
	args = append(args, plugin.Arg{Name: "ttl", Value: format.Duration(left)})
	if left := g.MaxUses - g.Uses; g.MaxUses > 0 && left > 0 {
		args = append(args, plugin.Arg{Name: "max-uses", Value: left})
	}
	if g.RateMax > 0 && g.RateWindow != "" {
		args = append(args, plugin.Arg{Name: "rate", Value: fmt.Sprintf("%d/%s", g.RateMax, g.RateWindow)})
	}
	// The reason it was issued, which `grant list` shows and the line that
	// puts it back used to drop: the grant that comes back is the one that
	// was taken, why included.
	if g.Note != "" {
		args = append(args, plugin.Arg{Name: "note", Value: g.Note})
	}
	return sf.Call("grant.allow", args...)
}

// stillConnected is what a revoke leaves running: the agents that have an rta
// server open and are not locked. Revoking takes back what grants gave and
// nothing else — the ungated reads an agent's server answers stay open — and
// the revoke someone types in a hurry is the one for which "the agent is
// stopped" is the thing they believe. Said once, last, with the command that
// does stop it. Empty when nothing is connected, or everything that is has
// been frozen already.
func stillConnected(sf plugin.Surface) string {
	open, err := session.List()
	if err != nil {
		return ""
	}
	frozen := map[string]bool{}
	if locks, verr := lockdown.Load(); verr == nil {
		for _, l := range locks {
			if l.Kind == lockdown.KindAgent {
				frozen[l.Name] = true
			}
		}
	}
	if frozen[lockdown.Everyone] {
		return ""
	}
	var running []string
	for _, srv := range open {
		if srv.Agent != "" && !frozen[srv.Agent] && !slices.Contains(running, srv.Agent) {
			running = append(running, srv.Agent)
		}
	}
	sort.Strings(running)
	switch len(running) {
	case 0:
		return ""
	case 1:
		return running[0] + " is still connected (reads stay open): `" +
			sf.Call("lock.add", plugin.Arg{Name: "name", Value: running[0], Positional: true}) + "`"
	}
	return strings.Join(running, ", ") + " are still connected (reads stay open): `" +
		sf.Call("lock.add", plugin.Arg{Name: "all", Value: true}) + "` freezes them all, or `" +
		sf.Call("lock.add", plugin.Arg{Name: "name", Value: plugin.Placeholder("name"), Positional: true}) + "` one"
}
