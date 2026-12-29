// Package grant is the human half of agent consent: the commands a person
// runs to allow, review and withdraw what an AI agent may do.
//
// The mechanism lives in internal/grant and is enforced in the MCP bridge,
// once, for every plugin. This package is only its face: four capabilities
// that read as a sentence — allow, list, renew, revoke.
package grant

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/internal/config"
	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/inorder"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	profiles "github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/session"
	"golang.org/x/term"

	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// RefusedBy is what a plugin declares and this rta refuses to run, by the name of
// the plugin: registry.Registry.RefusedBy.
type RefusedBy = func(namespace string) []registry.Refused

// Plugin returns the grant plugin declaration.
//
// It takes the catalogue it governs, because this is the one plugin that is
// about the others: what may be granted is whatever the registry holds that
// needs a grant, and a hand-maintained list would be wrong the day a plugin
// is added. It takes the artifact lookup beside it because a grant binds to
// a binary and not to a name — see core.Grant.Digest. And it takes what the
// plugins declare and this rta refuses to run, which is not in the catalogue and
// is not a name nobody has heard of either. The accessors are lazy: the registry
// is still being filled when this is called.
func Plugin(catalog func() []plugin.Capability, artifact func(string) (string, bool), refused RefusedBy) plugin.Plugin {
	suggestGatedTargets := func(_ context.Context, req plugin.Request) []string {
		var out []string
		seen := map[string]bool{}
		grantable := grantableUnder(req.String("profile"))
		for _, c := range catalog() {
			// Only what a grant can cover: a read that names no profile needs
			// none, and a capability for the person at the terminal is never a
			// tool, so offering either hands over a command that refuses as
			// needless.
			if c.HumanOnly || !grantable(c) {
				continue
			}
			out = append(out, c.ID+"\t"+c.Summary)
			if ns := core.Namespace(c.ID); !seen[ns] {
				seen[ns] = true
				out = append(out, ns+"\tevery gated capability in "+ns)
			}
		}
		sort.Strings(out)
		return out
	}
	// The record a grant narrows to is whatever the target itself completes:
	// `rta grant allow kv.get <tab>` offers your key names because kv.get
	// says its scope is a key and how to complete one. Nothing here knows
	// what a key is.
	suggestTargetScope := func(ctx context.Context, req plugin.Request) []string {
		target := core.Normalize(req.String("target"))
		for _, c := range catalog() {
			if c.ID != target || c.Scope == "" {
				continue
			}
			for _, f := range c.Inputs {
				if f.Name == c.Scope {
					return f.Candidates(ctx, req)
				}
			}
		}
		return nil
	}
	calls := registryView{catalog, artifact, refused}
	return plugin.Plugin{
		Name:    "grant",
		Summary: "Permissions for AI agents that expire on their own",
		Capabilities: []plugin.Capability{
			{
				ID: "grant.allow", Summary: "Allow AI agents to use one capability, temporarily",
				Flash:     true,
				HumanOnly: true,
				Safety:    plugin.Write, Idempotent: true,
				Description: "Grants expire (15m by default, 24h maximum) and can only be issued by " +
					"a person at a terminal — an agent that could grant itself access would be no " +
					"gate at all. The target is a capability ID (kv.get) or a plugin name (kv), " +
					"which covers all of it; at a terminal, a plugin whose gated capabilities " +
					"destroy or reveal stored values is asked about first, with what it covers " +
					"shown. `scope` narrows the grant to one record: kv.get " +
					"scoped to db-password allows that key and no other. " +
					"`agent` narrows it to one of your named agents, so consent given while " +
					"talking to one client does not follow every other client on this machine. " +
					"`max-uses` expires the grant after that many calls, on top of " +
					"`ttl`, whichever comes first — 1 for a value that should be " +
					"read exactly once. A call spends its use when it runs, whether or not " +
					"the capability then succeeds: a mistyped key or a backend that is down " +
					"spends it too, and only a call refused before it ran gives it back. `rate` bounds how fast instead of how much: " +
					"10/1h allows ten calls in any hour and tells the agent when to " +
					"come back, so a session that has gone wrong slows to something you can " +
					"notice rather than draining at machine speed. `from` names the grant by the number of a " +
					"refused call in the agent record: for the agent, the profile and the records that call " +
					"named and no wider, shown whole at a terminal before it is issued. A call that was " +
					"refused for another reason, or whose record is masked or does not verify, is refused by name. " +
					"A call that is waiting for an answer goes on by a grant that covers it, and the receipt says which.",
				Inputs: []plugin.Field{
					{Name: "target", Type: plugin.String, Positional: true,
						Suggest: suggestGatedTargets,
						Help:    "capability to allow, e.g. kv.get — or a plugin name for all of it"},
					{Name: "scope", Type: plugin.String, Positional: true, Suggest: suggestTargetScope,
						Help: "narrow it to one record: a key, a task id, a hostname"},
					{Name: "profile", Type: plugin.String, Suggest: suggestConfiguredProfiles,
						Help: "narrow it to one configured connection — name/instance when an " +
							"environment holds several for this plugin"},
					{Name: "agent", Type: plugin.String, Suggest: suggestHeldAgents,
						Help: "which agent it is for — the name a server is started as (`rta mcp serve --as`); " +
							"omit only when this machine knows exactly one"},
					{Name: "from", Type: plugin.Int, Min: 1, Suggest: calls.suggestRefused,
						Help: "instead of naming it: the number of a refused call, as `agent.log` lists it — the grant that call lacked"},
					{Name: "ttl", Type: plugin.Duration, Default: "15m", Min: "1s", Max: plugin.FormatDuration(core.MaxTTL),
						Suggest: suggestTTL,
						Help:    "how long it lasts: 30s, 15m, 2h"},
					{Name: "max-uses", Type: plugin.Int, Help: "expire after this many calls that run, failures included (0 = unlimited)"},
					{Name: "rate", Type: plugin.String, Suggest: suggestRate,
						Help: "how fast it may be used, as calls/window — e.g. 10/1h"},
					{Name: "note", Type: plugin.String, Help: "why — shown by `grant.list`"},
					// One passphrase field serves both gates that can ask: the
					// local guard's, and — with --server — the operator key's.
					// Same name, same channels, same argv refusal.
					guard.PassphraseField,
					{Name: "server", Type: plugin.String, Local: true, Remote: true,
						Help: "issue on a remote server instead (a name from remotes.yaml): it prepares " +
							"the grant under its own policy, you sign it with your operator key"},
				},
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return runApprove(ctx, req, catalog, artifact, refused)
				},
			},
			{
				ID: "grant.issue", Summary: "Issue a role, or everything an environment covers, to one agent under one passphrase",
				HumanOnly: true,
				Safety:    plugin.Write,
				Description: "A role is a named list of grant lines — `kv.get db-password`, `pg.query --profile " +
					"staging --ttl 1h` — under `roles:` in the team's .rta-policy.yaml, your own policy file, " +
					"or your config. Every line is built and checked exactly as `grant.allow` builds one, " +
					"the team ceiling caps each, and with the guard on the passphrase is asked once for all. " +
					"The grants last `ttl`, else the role's `ttl:`, else " + DefaultRoleTTL + "; a line with its " +
					"own ttl keeps the shorter. What a line replaces — a grant issued by hand with time left " +
					"— is shown before anything is signed. A role from a repository's file is somebody else's " +
					"list: it is issued at the command line only, and with the guard off wants a confirmation " +
					"after `grant.roles` has shown it. `grant.revoke` given the `role` takes it back.\n\n" +
					"With `profile` instead of a role, the list is read out of an environment: one grant for " +
					"every capability of every plugin it configures, on every connection it holds for that plugin " +
					"— `pg` and `pg/analytics` are two rows of each capability, and every one is listed before " +
					"the passphrase. `safety` is how far it reaches: read, the default, is the reads; write adds " +
					"the writes, and a capability that reveals a stored value is one of them; destructive adds " +
					"what destroys. A capability the team ceiling forbids is skipped and named rather than " +
					"refusing the rest, and the ones that are for the person at the terminal or take no profile " +
					"are counted as left out. `max-uses` and `rate` bound each grant on its own and not the " +
					"bundle. The grants carry no role: `grant.revoke` and `grant.renew` given the same `profile` " +
					"and `agent` take back or move every grant that agent holds on it.\n\n" +
					"Local only: the operator channel signs one grant per envelope, so a bundle cannot be issued " +
					"to a remote server (`grant.allow --server` issues one grant at a time).",
				Inputs: []plugin.Field{
					{Name: "role", Type: plugin.String, Positional: true, Suggest: suggestRoles,
						Help: "the role to issue — `grant.roles` lists them; give this or profile, not both"},
					{Name: "profile", Type: plugin.String, Suggest: suggestEnvironments,
						Help: "issue everything this environment covers instead of a role — its name, not one connection of it; give this or a role, not both"},
					{Name: "safety", Type: plugin.String, Options: bundleClassOptions(),
						Help: "with profile: how far to reach — read (the default), write, or destructive"},
					{Name: "agent", Type: plugin.String, Suggest: suggestHeldAgents,
						Help: "which agent it is for — the name a server is started as (`rta mcp serve --as`); omit only when this machine knows exactly one"},
					{Name: "ttl", Type: plugin.Duration, Min: "1s", Max: plugin.FormatDuration(core.MaxTTL), Suggest: suggestRoleTTL,
						Help: "how long the grants last: 4h, 12h (the role's ttl, else " + DefaultRoleTTL + ")"},
					{Name: "max-uses", Type: plugin.Int,
						Help: "with profile: expire each grant after this many calls that run, failures included (0 = unlimited) — each grant, not the bundle"},
					{Name: "rate", Type: plugin.String, Suggest: suggestRate,
						Help: "with profile: how fast each grant may be used, as calls/window — each grant, not the bundle"},
					{Name: "note", Type: plugin.String, Help: "with profile: why — shown by `grant.list`"},
					guard.PassphraseField,
				},
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return runIssue(ctx, req, catalog, artifact, refused)
				},
			},
			{
				ID: "grant.roles", Title: "Roles", Summary: "The roles this machine can issue, every line of each, and how long each will really stand",
				HumanOnly: true,
				Safety:    plugin.Read, Idempotent: true,
				// Not a dashboard tile: two files that never change on a timer,
				// and grant.list is the tile that shows what stands.
				NoPreview: true,
				Description: "The team's roles from the policy files and yours from your config, each naming its " +
					"file, with the window its grants will actually get under the ceiling. With a role name, " +
					"only that one — worth a look before issuing a role somebody else wrote.",
				Inputs: []plugin.Field{
					{Name: "role", Type: plugin.String, Positional: true, Suggest: suggestRoles,
						Help: "show one role's lines"},
				},
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return runRoles(ctx, req, catalog)
				},
			},
			{
				ID: "grant.renew", Summary: "Push out the deadline on grants you already have",
				Flash:     true,
				HumanOnly: true,
				Safety:    plugin.Write, Idempotent: true,
				Description: "Renew extends time and nothing else. Scope, profile, use limit, uses " +
					"already spent and note are all carried forward from the stored grant — so a " +
					"renewal can never turn a one-time grant into an unlimited one, which is what " +
					"re-running `grant.allow` without giving `max-uses` again quietly did. The moment " +
					"of first consent is not moved either, so a chain of renewals is still capped " +
					"at 24h from when a person first said yes. With no arguments it renews every " +
					"active grant, which is the common case: the work is still going, the clock is " +
					"not. Each selector narrows, and one left out matches every grant — `exact` makes " +
					"them name one grant, a left-out record, profile or agent meaning the grant that " +
					"names none.",
				Inputs: []plugin.Field{
					{Name: "target", Type: plugin.String, Positional: true, Suggest: suggestHeldTargets,
						Help: "only grants on this capability or plugin"},
					{Name: "scope", Type: plugin.String, Positional: true, Suggest: suggestHeldScopes,
						Help: "only the grant for this record"},
					{Name: "profile", Type: plugin.String, Suggest: suggestHeldProfiles,
						Help: "only grants on this connection — an environment's name takes every connection in it"},
					{Name: "agent", Type: plugin.String, Suggest: suggestHeldAgents,
						Help: "only grants for this named agent"},
					{Name: "role", Type: plugin.String, Suggest: suggestStandingRoles,
						Help: "only the grants `grant.issue` issued under this role — a whole role, one passphrase"},
					exactField("renew"),
					{Name: "ttl", Type: plugin.Duration, Min: "1s", Max: plugin.FormatDuration(core.MaxTTL), Suggest: suggestTTL,
						Help: "how much longer — defaults to the window the grant was issued with"},
					guard.PassphraseField,
				},
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return runRenew(ctx, req, artifact, refused)
				},
			},
			{
				ID: "grant.list", Title: "Grants", Summary: "List what AI agents are currently allowed to do",
				HumanOnly: true,
				Safety:    plugin.Read, Idempotent: true,
				Detailed: true,
				Description: "Readable without unlocking anything, so the question stays answerable " +
					"in a hurry. Expired grants are dropped on read. At a terminal each grant is one " +
					"line — what, which record, for whom, how long, how much budget; `detail`, a pipe " +
					"or a machine format gives every field, the deadline as an RFC 3339 instant " +
					"among them. With `agent` or `role`: only that agent's or role's grants. A grant whose plugin has been " +
					"replaced since it was issued — upgraded, rebuilt — covers nothing, and is marked so. " +
					"With `detail`: what is currently allowed, with the plugin artifact each grant is " +
					"bound to, then everything an agent can reach with no grant at all, and everything " +
					"that would need one — because \"what did I allow\" is only half of \"what can it do\". " +
					"With `server` (a name from remotes.yaml): the same roster read from a " +
					"remote rta server as a signed operator call, each grant's plugin build judged by that " +
					"server, your operator key's passphrase asked first. Can only be run by a person at a " +
					"terminal, the same as `grant.allow`, `grant.renew` and `grant.revoke`: " +
					"the roster names every agent by name, which is exactly the cross-agent visibility an " +
					"agent asking about itself must not get.",
				Inputs: []plugin.Field{
					{Name: "role", Type: plugin.String, Suggest: suggestStandingRoles,
						Help: "only the grants `grant.issue` issued under this role"},
					{Name: "agent", Type: plugin.String, Suggest: suggestHeldAgents,
						Help: "only the grants for this named agent"},
					{Name: "server", Type: plugin.String, Local: true, Remote: true,
						Help: "read a remote server's roster instead of this machine's (a name from remotes.yaml)"},
					operatorid.PassphraseField,
				},
				// A stale grant is something you notice on the dashboard, so taking it
				// back has to be possible from there and not only from a shell. `n` renews
				// the grant under the cursor — renew, not a fresh allow: the re-issue path
				// is the one `grant renew --help` warns turns a one-time grant into an
				// unlimited one.
				//
				// In the order of what somebody opens the roster for, which is the
				// order the TUI offers them in: taking an access back, then
				// keeping one. A new one is `a`, last, since an access is asked for
				// from the call that lacked it and rarely from the list of those
				// that stand.
				//
				// Each row action twice: naming no section for the roster on its
				// own, which the tile refreshes, and naming "granted" for the same
				// roster on the detail page, where it sits beside the tables of
				// what needs no grant and a key naming no list reads none of them.
				Actions: []plugin.Action{
					{Key: "x", Label: "revoke", Target: "grant.revoke", Source: plugin.ActionRow},
					{Key: "x", Label: "revoke", Target: "grant.revoke", Source: plugin.ActionRow, Section: grantedSection},
					{Key: "n", Label: "renew", Target: "grant.renew", Source: plugin.ActionRow},
					{Key: "n", Label: "renew", Target: "grant.renew", Source: plugin.ActionRow, Section: grantedSection},
					{Key: "a", Label: "allow", Target: "grant.allow"},
				},
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return runList(ctx, req, catalog, artifact, refused)
				},
			},
			{
				ID: "grant.revoke", Summary: "Take an agent's access back", Safety: plugin.Write, Idempotent: true,
				Flash:     true,
				HumanOnly: true,
				Description: "Can only be run by a person at a terminal, the same as `grant.allow` and " +
					"for the same reason: consent state belongs to whoever is deciding it, not to " +
					"whoever is currently being granted or denied. Each selector narrows, and one left " +
					"out matches every grant — `exact` makes them name one grant, a left-out record, " +
					"profile or agent meaning the grant that names none.",
				Inputs: []plugin.Field{
					{Name: "target", Type: plugin.String, Positional: true, Suggest: suggestHeldTargets,
						Help: "capability or plugin to revoke"},
					{Name: "scope", Type: plugin.String, Positional: true, Suggest: suggestHeldScopes,
						Help: "only the grant for this record"},
					{Name: "profile", Type: plugin.String, Suggest: suggestHeldProfiles,
						Help: "only the grants for this connection — an environment's name takes every connection in it"},
					{Name: "agent", Type: plugin.String, Suggest: suggestHeldAgents,
						Help: "only the grant for this named agent"},
					{Name: "role", Type: plugin.String, Suggest: suggestStandingRoles,
						Help: "every grant `grant.issue` issued under this role — the whole bundle back"},
					exactField("revoke"),
					{Name: "all", Type: plugin.Bool, Help: "revoke every grant"},
					{Name: "server", Type: plugin.String, Local: true, Remote: true,
						Help: "revoke on a remote server instead (a name from remotes.yaml), as a " +
							"signed operator call"},
					operatorid.PassphraseField,
				},
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return runRevoke(ctx, req, catalog)
				},
			},
			{
				ID: "grant.guard.on", Summary: "Require a passphrase to issue or renew a grant",
				HumanOnly: true,
				Safety:    plugin.Write, Idempotent: true,
				Description: "Turns issuance from something any process running as you can do into " +
					"something that needs a secret only you hold: every grant is signed with a key " +
					"that exists only encrypted under the passphrase, and a grant without that " +
					"signature is not honoured. An agent that runs `grant.allow` from a shell " +
					"is refused, however it invokes the binary — prevention for the ordinary " +
					"self-granting path, where the origin column could only detect it after the " +
					"fact. Enabling clears the grants currently held: they were issued without a " +
					"passphrase, and blessing them wholesale would launder exactly what the guard " +
					"exists to pin. Grants last a day at most, so re-issuing costs minutes. " +
					"Forgotten passphrase: remove the guard state and revoke everything — the " +
					"recovery is loud and loses at most a day of grants, never a secret.",
				Inputs: []plugin.Field{guard.PassphraseField},
				Run:    runGuardOn,
			},
			{
				ID: "grant.guard.off", Summary: "Stop requiring the guard passphrase",
				HumanOnly: true,
				Safety:    plugin.Write, Idempotent: true,
				Description: "Proves the passphrase first — turning the guard off is exactly what " +
					"an agent would want, so the legitimate way off costs what turning it on " +
					"promised. Clears the grants the guard signed, mirroring enable: signatures " +
					"without a guard beside them read as tampering, by design. A Write and not " +
					"Destructive, although it removes a protection: the passphrase is the " +
					"confirmation, and a confirmation demanded before the prompt was a second gate " +
					"in front of the real one.",
				Inputs: []plugin.Field{guard.PassphraseField},
				Run:    runGuardOff,
			},
			{
				ID: "grant.guard.remote", Summary: "Trust remote operators to sign grants — and nothing on this machine",
				HumanOnly: true,
				Safety:    plugin.Write, Idempotent: true,
				Description: "The guard for a server whose humans are elsewhere: enrolls the public " +
					"keys from an operators roster file (the same file `rta mcp serve --operators` " +
					"reads), after which a grant is honoured only if signed by one of them — issued " +
					"from an enrolled operator's own machine over the operator channel, never from a " +
					"shell here. No key material lives on this machine at all: nothing to steal, " +
					"nothing to phish, and `grant.allow` at this terminal is refused by " +
					"construction. Enabling clears the grants currently held, for guard-on's reason. " +
					"Run where the server runs, at provisioning time.",
				Inputs: []plugin.Field{
					{Name: "operators", Type: plugin.Path, Positional: true,
						Help: "the roster file whose keys to enroll"},
					{Name: "url", Type: plugin.String,
						Help: "this server's canonical URL, exactly as operators write it in remotes.yaml — " +
							"signed into every grant, so one issued for this server verifies on no other"},
				},
				Run: runGuardRemote,
			},
			{
				ID: "grant.guard.status", Summary: "Whether grant issuance requires the passphrase",
				HumanOnly: true,
				Safety:    plugin.Read, Idempotent: true,
				// Not on a dashboard tile redrawing on a timer: the status
				// names the verification key's fingerprint, which is worth a
				// deliberate look rather than ambient display.
				NoPreview: true,
				Description: "On or off, since when, the verification key's fingerprint, and how " +
					"many grants are held under it. The same state's one-line form leads " +
					"`grant.list` with `detail` and `rta doctor`, which is where somebody is " +
					"usually already looking. Never an MCP tool, like every grant surface: " +
					"whether the guard stands is part of the map of what an agent could reach.",
				Run: runGuardStatus,
			},
		},
	}
}

// suggestEnvironments completes an environment for `grant issue --profile`,
// each with the plugins it configures: a name alone does not say what issuing
// it would cover.
func suggestEnvironments(context.Context, plugin.Request) []string {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	var out []string
	for _, name := range cfg.ProfileNames() {
		out = append(out, name+"\t"+strings.Join(cfg.Profiles[name].Namespaces(), ", "))
	}
	return out
}

// grantableUnder is which capabilities a grant could be spent on, given the
// profile typed so far — "" when none is.
//
// **Whether a capability needs a grant depends on the profile**, and asking
// without one was the completion's blind spot: a read needs none until a call
// names a profile (core.Required), so a plugin of nothing but reads was never
// offered, however many environments configured it, and `grant allow` could
// not be tab-completed to the one thing that most needs it. A target is
// completed before the flag that names its profile as often as after, so with
// none typed a capability counts when it needs a grant outright, or takes a
// profile and an environment configures its plugin — the environment is what
// would make it need one. With one typed the answer is that environment's:
// what it configures and a call can name it on, and nothing a grant naming
// the profile could never be spent on (a capability that takes none).
//
// A profile that is not configured, or that nothing honours, is a typo or a
// working-directory file, and answers as no profile does rather than as
// nothing at all.
func grantableUnder(profile string) func(plugin.Capability) bool {
	needsOne := func(c plugin.Capability) bool { return core.Required(c, "") }
	cfg, err := config.Load()
	if err != nil {
		return needsOne
	}
	if p, ok := cfg.Profiles[config.RefName(strings.TrimSpace(profile))]; ok && profile != "" && p.Trusted() {
		return func(c plugin.Capability) bool {
			return plugin.Profilable(c) && p.Covers(core.Namespace(c.ID))
		}
	}
	return func(c plugin.Capability) bool {
		if needsOne(c) {
			return true
		}
		if !plugin.Profilable(c) {
			return false
		}
		for _, name := range cfg.ProfilesFor(core.Namespace(c.ID)) {
			if cfg.Profiles[name].Trusted() {
				return true
			}
		}
		return false
	}
}

// suggestHeldTargets completes from the grants that exist: revoking is
// something you do to a grant you already have.
func suggestHeldTargets(context.Context, plugin.Request) []string {
	grants, verr := core.Load()
	if verr != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, g := range grants {
		if seen[g.Target] {
			continue
		}
		seen[g.Target] = true
		out = append(out, g.Target)
	}
	sort.Strings(out)
	return out
}

// suggestHeldScopes narrows to the records actually granted on that target.
//
// Filtered by profile as well as by target: a scope offered here is one the
// operator could act on, and a record granted on a connection this command is
// not about is not one of them.
//
// Each described as the grant it names, record as the gate compares it
// (Grant.Named), the way suggestPending describes a parked call. The value
// is the record itself — accepting it has to name the grant exactly — and a
// shell or a form draws a no-break space in it as a space, so a grant on
// "prod/db" and one on "prod/db" with a no-break space after it were two
// entries reading alike, one of which takes back or extends nothing the
// operator meant. The description is what tells them apart.
func suggestHeldScopes(_ context.Context, req plugin.Request) []string {
	grants, verr := core.Load()
	if verr != nil {
		return nil
	}
	target := core.Normalize(req.String("target"))
	profile := strings.TrimSpace(req.String("profile"))
	seen := map[string]bool{}
	var out []string
	for _, g := range grants {
		if g.Scope == "" || (target != "" && g.Target != target) {
			continue
		}
		if profile != "" && !profileNamed(profile, g.Profile) {
			continue
		}
		// A tab ends a candidate's value (plugin.CandidateValue), so a
		// record holding one was offered as the part before it: another
		// record, which a revoke would take back instead. Left to be typed,
		// the way a surface drops a value it cannot offer as itself.
		if strings.Contains(g.Scope, "\t") {
			continue
		}
		// One entry per record and target: two agents' grants on the same
		// record are one thing to type.
		entry := g.Scope + "\t" + g.Named()
		if seen[entry] {
			continue
		}
		seen[entry] = true
		out = append(out, entry)
	}
	sort.Strings(out)
	return out
}

// suggestHeldProfiles completes from the profiles that grants actually name —
// the set revoke and renew can act on. A connection held as `staging/analytics`
// is offered beside the environment `staging`, which names every connection of
// it held (profileNamed).
func suggestHeldProfiles(context.Context, plugin.Request) []string {
	grants, verr := core.Load()
	if verr != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, g := range grants {
		for _, ref := range []string{g.Profile, config.RefName(g.Profile)} {
			if ref == "" || seen[ref] {
				continue
			}
			seen[ref] = true
			out = append(out, ref)
		}
	}
	sort.Strings(out)
	return out
}

// suggestHeldAgents completes from the grants that exist, and is used by allow
// as well as by revoke and renew.
//
// Deliberately not from a configured list, because there is no such list to
// read: an agent's name is written into whatever MCP client config the
// operator wired up — Claude's, Cursor's, a systemd unit — and rta never sees
// those files. The names it has seen are the ones it was told about, so this
// completes what has been used and never claims to enumerate what exists. The
// first grant for a new agent is typed in full, which is the honest behaviour
// for a name only the operator knows. The record counts as having used a name:
// the agent a revoke or a filter is about called an hour ago as often as it
// is connected now.
func suggestHeldAgents(context.Context, plugin.Request) []string { return agentsSeen() }

// suggestConfiguredProfiles completes from the operator's own config, which is
// the set `grant allow` can issue against — unlike revoke and renew, which act
// on grants that already exist.
func suggestConfiguredProfiles(_ context.Context, req plugin.Request) []string {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	target := core.Normalize(req.String("target"))
	if ns := core.Namespace(target); target != "" && ns != "" {
		// The refs a grant would accept, not just the names: an environment
		// holding several connections to this plugin completes as
		// staging/analytics beside staging, because that is the string
		// checkProfile requires — offering only the name would complete
		// straight into the instance-required refusal.
		var refs []string
		for _, name := range cfg.ProfilesFor(ns) {
			refs = append(refs, profiles.InstanceRefs(cfg.Profiles[name], name, ns)...)
		}
		if len(refs) > 0 {
			return refs
		}
	}
	return cfg.ProfileNames()
}

// checkProfile confirms a profile named on the command line exists and belongs
// to the plugin the target names.
//
// A grant that authorizes nothing is worse than an error — the same reasoning
// targetExists already applies to a mistyped capability. Here it is sharper: a
// grant naming a profile that does not exist looks identical in `grant list`
// to one that works, while every call it was meant to authorize is refused,
// and the refusal an agent reports says "needs a person's consent" for
// something the person believes they already consented to.
//
// This runs for a person at a terminal, so it names the profiles that would
// have worked. The MCP surface deliberately says nothing of the sort.
// It also returns the pin: the fingerprint of the connection being consented
// to, which is what the grant is bound to rather than the name. Taken here
// because this function has already loaded the config and already holds the
// profile, and because the pin has to describe the connection the operator is
// looking at when they decide.
func checkProfile(target, ref string) (string, string, *view.Error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", "", nil
	}
	key, conn, verr := connectionNamed(target, ref)
	if verr != nil {
		return "", "", verr
	}
	return ref, profiles.ConnStamp(key, conn), nil
}

// connectionNamed is the one connection ref names for target's plugin, and the key it
// has in the profile, or the refusal of a reference that names none or several.
func connectionNamed(target, ref string) (string, config.Connection, *view.Error) {
	cfg, err := config.Load()
	if err != nil {
		return "", config.Connection{}, view.AsError(err, "grant.config")
	}
	return connectionIn(cfg, target, ref)
}

// connectionIn is connectionNamed asked of cfg.
func connectionIn(cfg config.Config, target, ref string) (string, config.Connection, *view.Error) {
	none := config.Connection{}
	name, instance := config.SplitRef(ref)
	p, verr := configuredEnvironment(cfg, name, core.Namespace(target))
	if verr != nil {
		return "", none, verr
	}
	// A profile spans plugins now, so the question is whether this one says
	// anything about the target's — not whether the whole profile is that
	// plugin. Granting pg.query against an environment that has no pg entry
	// would issue a permission that can never be exercised.
	ns := core.Namespace(target)
	if ns != "" && !p.Covers(ns) {
		return "", none, view.Errorf("grant.profilemismatch",
			"profile %q says nothing about %s", name, ns).
			WithHint(profileCovers(p, name)).WithInput("profile")
	}
	// One instance, exactly. Consent is a decision about a connection, and
	// "analytics, not the main database" is precisely the distinction the
	// operator minting a grant is making — so a bare name over several
	// labeled connections is refused with the refs a grant would use, never
	// resolved by sort order into a consent nobody gave.
	var (
		key  string
		conn config.Connection
		ok   bool
	)
	switch {
	case instance != "":
		key, conn, ok = p.ForInstance(ns, instance)
		if !ok {
			return "", none, view.Errorf("grant.unknowninstance",
				"profile %q has no %s instance called %q", name, ns, instance).
				WithHint("it has: " + strings.Join(profiles.InstanceRefs(p, name, ns), ", ")).WithInput("profile")
		}
	case p.Ambiguous(ns):
		return "", none, view.Errorf("grant.instancerequired",
			"profile %q holds several %s connections, and consent must name which one", name, ns).
			WithHint("one of: " + strings.Join(profiles.InstanceRefs(p, name, ns), ", ")).WithInput("profile")
	default:
		key, conn, ok = p.For(ns)
	}
	if !ok {
		// Covers() just said otherwise, so this is a target with no namespace
		// at all — nothing a grant can name today, and a pin over the whole
		// profile would be the wrong answer rather than a safe one.
		return "", none, view.Errorf("grant.profilescope",
			"%q does not name a plugin, so there is no connection to grant against", target)
	}
	return key, conn, nil
}

// configuredEnvironment is the profile a grant is about: one that exists, and
// one the config says nothing in a working directory wrote. ns names the plugin
// the grant is for, so the refusal can list the profiles configured for it;
// empty when the grant is for the whole environment.
func configuredEnvironment(cfg config.Config, name, ns string) (config.Profile, *view.Error) {
	p, ok := cfg.Profiles[name]
	if !ok {
		return config.Profile{}, view.Errorf("grant.unknownprofile", "no profile named %q", name).
			WithHint(profileHint(cfg, ns)).WithInput("profile")
	}
	if !p.Trusted() {
		return config.Profile{}, view.Errorf("grant.untrustedprofile",
			"profile %q comes from a working-directory config file, so nothing honours it", name).
			WithHint("set $RTA_CONFIG to name that file deliberately, or move the profile to " +
				config.Path())
	}
	return p, nil
}

func profileCovers(p config.Profile, name string) string {
	if ns := p.Namespaces(); len(ns) > 0 {
		return name + " covers " + strings.Join(ns, ", ")
	}
	return name + " covers nothing — it has no `plugins:` block"
}

func profileHint(cfg config.Config, ns string) string {
	if named := cfg.ProfilesFor(ns); ns != "" && len(named) > 0 {
		return "configured for " + ns + ": " + strings.Join(named, ", ")
	}
	if all := cfg.ProfileNames(); len(all) > 0 {
		return "configured: " + strings.Join(all, ", ")
	}
	return "no profiles are configured — see `rta profile list`"
}

func runApprove(ctx context.Context, req plugin.Request, catalog func() []plugin.Capability,
	artifact func(string) (string, bool), refused RefusedBy,
) (view.View, error) {
	if seq := int64(req.Int("from")); seq != 0 {
		return runAllowFrom(ctx, req, registryView{catalog, artifact, refused}, seq)
	}
	// Neither says what is allowed. Said here, before an agent is asked for and before a
	// server is, since what is missing first is what the grant is on.
	if core.Normalize(req.String("target")) == "" {
		// Under the code of an input that is left out, which exits 2 as one does: the
		// target is not declared as required since a number may stand in for it, so
		// nothing refused it before this.
		sf, none := req.Surface(), noTarget(req.Surface())
		return nil, view.Errorf("core.input.missing", "%s", none.Message).WithInput(none.Input).
			WithHint(none.Hint + ", or give " + sf.InputName("from") + " the number of a refused call, as " +
				sf.CapabilityWith("agent.log", "refused") + " lists it")
	}
	if server := req.String("server"); server != "" {
		return remoteAllow(ctx, req, server, catalog)
	}
	// Validation and construction live in buildGrant, shared with the
	// operator channel's prepare verb — the machine whose config, policy and
	// catalogue bind is the machine that builds the grant, whichever flow
	// asked. From is measured here because it is the one input the shared
	// builder must not guess: stdio.Real rather than os.Stdin, for the
	// reason builtin/kv records — after main takes fd 0 away from the
	// plugins it spawns, os.Stdin is /dev/null and every run would read as
	// unattended.
	// Resolved here rather than in the shared builder: this is the flow with
	// a person at the machine, so an omitted --agent can be filled in from
	// what this machine knows. The operator channel's flow cannot — see
	// buildGrant.
	agent, verr := resolveAgent(req.Surface(), req.String("agent"))
	if verr != nil {
		return nil, verr.WithInput("agent")
	}
	origin := core.Origin(req.Surface(), term.IsTerminal(int(stdio.Real().Fd())))
	read := func() (core.Grant, buildNotes, *view.Error) {
		g, notes, verr := buildGrant(req.Surface(), catalog, artifact, refused, specOf(req, agent), origin)
		if verr != nil {
			return g, notes, verr
		}
		// The ceiling before the passphrase: a target the team policy forbids
		// is refused before anybody types anything, not after.
		return g, notes, core.CheckCeiling(g.Target, g.Scope, g.Profile)
	}
	g, notes, verr := read()
	if verr != nil {
		return nil, verr
	}
	ttl := notes.ttl
	// A passphrase on argv is refused whether or not the guard would read
	// it. With the guard on, the prompt refuses it; with the guard off,
	// nothing read the flag and the command succeeded — leaving the value
	// in shell history and the operator with the habit.
	if verr := guard.RefuseArgv(req); verr != nil {
		return nil, verr
	}
	seen := agentsSeen()
	// A grant on a whole plugin that reaches capabilities that destroy or reveal
	// is asked about at a terminal before anything is signed or written, with the
	// lines the receipt says after the fact (wideReach). After every refusal the
	// command could still make, so a yes is never followed by one; before the
	// guard's passphrase, so a no costs none. Not asked where nobody can answer
	// (Request.CanConfirm), with --yes, on a dry run, which is the same card
	// without the question, or under a remote guard, which refuses a grant made
	// here whatever the answer.
	//
	// The calls that wait for it and go on with it are said there too, and before the
	// passphrase where nothing else is asked.
	asked, reg := false, registryView{catalog, artifact, refused}
	goesOn := reg.goOn("", g)
	if !req.DryRun && !req.Yes && req.CanConfirm() && (!guard.Enabled() || !guard.Remote()) {
		if reach := wideReach(catalog, g); len(reach) > 0 {
			reach = append(reach, WouldReplace(g)...)
			if goesOn.said != "" {
				reach = append(reach, goesOn.said)
			}
			if !req.Confirm(wouldLet(g, ttl) + "\n" + strings.Join(reach, "\n")) {
				return nil, notConfirmed(g)
			}
			asked = true
		}
	}
	guarded := !req.DryRun && guard.Enabled()
	var signer guard.Signer
	if guarded {
		if req.Surface() == plugin.SurfaceCLI && !asked {
			BeforePassphrase(os.Stderr, goesOn.said)
		}
		if signer, verr = guard.UnlockPrompted(req); verr != nil {
			return nil, verr
		}
	}
	// A yes is to what the question said, and it is open for as long as the
	// person takes: the policy and the profile are files, and either may say
	// something else by now. So the grant is built again on what they say, and
	// one that is not the one asked about is not issued under a yes to the
	// other.
	if asked {
		again, _, verr := read()
		if verr != nil {
			return nil, verr
		}
		now := time.Now()
		if g = g.StartingAt(now); !reflect.DeepEqual(g, again.StartingAt(now)) {
			return nil, view.Errorf("grant.changed", "the team's policy or the profile changed while this was asked, and the grant would be another now — no grant was issued").
				WithHint("run it again to be asked about the one it would be")
		}
	}
	// The guard, before anything is written: prove the passphrase, sign the
	// authority. After the Grant is fully built — the signature covers the
	// struct as issued, and signing a draft that a later field-set would
	// silently invalidate is the bug this ordering forbids.
	if guarded {
		core.SignWith(signer, &g)
	}
	// Reading the file and replacing it used to be two unlocked steps here,
	// which is how a revoke issued in between got written back out. The
	// replace-equivalent rule itself now lives in core.IssueReplacing, shared
	// with the consent prompt that can also issue one.
	//
	// The queue is read again: a call can have come since the question was put.
	goesOn = reg.goOn("", g)
	old, verr := core.IssueReplacing(g, !req.DryRun)
	if verr != nil {
		return nil, verr
	}
	var warnings []view.Error
	if !req.DryRun {
		goesOn, warnings = goesOn.After(ctx)
	}
	var msg string
	if req.DryRun {
		note := ""
		if guard.Enabled() {
			note = " — the guard will ask for its passphrase"
		}
		msg = wouldLet(g, ttl) + note
	} else {
		msg = nowMay(g, ttl)
	}
	if goesOn.said != "" {
		msg += "\n" + goesOn.said
	}
	// Which ceiling bit, whether the environment this names is even
	// switched on, and whether the agent is one this machine has seen:
	// worded by cappedNote and inactiveProfileNote, shared with the operator
	// channel's prepare verb so the remote flow warns in the same sentences.
	// Said here because the operator has just spent a command — the clock
	// is running, and a 15-minute grant issued and then noticed is most of a
	// grant wasted. Said on a dry run too: finding this out is what the dry
	// run was for.
	capped, beside := cappedNote(notes), reg.notesOn(seen, g)
	if old != nil {
		beside = append([]string{Replaces(*old)}, beside...)
	}
	if req.Surface() == plugin.SurfaceTUI && !req.DryRun {
		// The bar holds a line, and an answer that warns is opened as a page: as more lines
		// these were "grant.allow done", a credential that the grant hands over among them.
		for _, n := range beside {
			warnings = append(warnings, view.Error{Code: "grant.note", Message: strings.TrimPrefix(n, "note: "), Advisory: true})
		}
		warnings = append(warnings, IssuedOn(g)...)
		return view.Text{Body: barReceipt([]string{nowMay(g, ttl)}, []core.Grant{g}, capped != "", req.String("ttl"), goesOn), Warnings: warnings}, nil
	}
	if capped != "" {
		msg += "\n" + capped
	}
	for _, n := range append(beside, issuedOnNotes(g)...) {
		msg += "\n" + n
	}
	return view.Text{Body: msg, Warnings: warnings}, nil
}

// specOf is the grant that req asks for, for agent.
func specOf(req plugin.Request, agent string) operatorid.IssueSpec {
	return operatorid.IssueSpec{
		Target:  req.String("target"),
		Scope:   req.String("scope"),
		Profile: req.String("profile"),
		Agent:   agent,
		TTL:     req.String("ttl"),
		Note:    req.String("note"),
		MaxUses: req.Int("max-uses"),
		Rate:    req.String("rate"),
	}
}

// wouldLet is the sentence a dry run answers with, and the first line of the
// question a grant on a whole plugin asks: who it lets do what, for how long.
func wouldLet(g core.Grant, ttl time.Duration) string {
	return fmt.Sprintf("would let %s %s for %s%s%s",
		subject(g), describe(g), format.Duration(ttl), usesSuffix(g.MaxUses), rateSuffix(g))
}

// nowMay is wouldLet once the grant stands: the sentence a receipt opens with.
func nowMay(g core.Grant, ttl time.Duration) string {
	return fmt.Sprintf("%s may %s for %s (until %s)%s%s",
		subject(g), describe(g), format.Duration(ttl), format.Clock(g.Expires), usesSuffix(g.MaxUses), rateSuffix(g))
}

// usesSuffix renders the use-count half of a grant's lifetime, when there is
// one to mention — most grants have no limit, and saying nothing beats
// saying "unlimited" on every single one.
func usesSuffix(maxUses int) string {
	if maxUses <= 0 {
		return ""
	}
	if maxUses == 1 {
		return ", or once, whichever comes first"
	}
	return fmt.Sprintf(", or %d uses, whichever comes first", maxUses)
}

// parseRate reads "10/1h" — how many calls, over what window.
//
// One argument rather than two because the two halves are meaningless
// apart: "10" is not a rate and neither is "1h", and a pair of flags is a
// pair somebody sets one of. sf is the surface asking, for the name a
// refusal gives max-uses.
func parseRate(sf plugin.Surface, raw string) (int, string, *view.Error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, "", nil
	}
	bad := func(why string) *view.Error {
		return view.Errorf("grant.badrate", "%q is not a rate: %s", raw, why).
			WithHint("write it as calls/window — 10/1h, 1/30s, 100/24h").WithInput("rate")
	}
	n, window, ok := strings.Cut(raw, "/")
	if !ok {
		return 0, "", bad("it needs a window, after a slash")
	}
	calls, err := strconv.Atoi(strings.TrimSpace(n))
	if err != nil || calls <= 0 {
		return 0, "", bad("the number of calls has to be a positive whole number")
	}
	if calls > core.MaxRate {
		return 0, "", bad(fmt.Sprintf("the most rta will pace is %d calls a window — "+
			"past that it is not slowing anything down", core.MaxRate))
	}
	window = strings.TrimSpace(window)
	d, err := format.ParseDuration(window)
	if err != nil || d <= 0 {
		return 0, "", bad("the window has to be a duration: 30s, 1h, 24h")
	}
	// A window longer than a grant can live is a limit that never refills,
	// which is --max-uses wearing a different hat and worth saying so.
	if d > core.MaxTTL {
		return 0, "", bad(fmt.Sprintf("a window longer than the %s a grant can live is "+
			"%s %d in disguise", format.Duration(core.MaxTTL), sf.InputName("max-uses"), calls))
	}
	return calls, window, nil
}

// rateSuffix says the pace, when there is one.
func rateSuffix(g core.Grant) string {
	if g.RateMax <= 0 || g.RateWindow == "" {
		return ""
	}
	return fmt.Sprintf(", no faster than %d %s per %s",
		g.RateMax, format.Plural(g.RateMax, "call", "calls"), g.RateWindow)
}

// suggestRate offers the paces worth typing, rather than leaving somebody to
// discover the format from an error message.
func suggestRate(context.Context, plugin.Request) []string {
	return []string{
		"1/1m	one call a minute",
		"10/1h	ten calls an hour",
		"60/1h	a call a minute, averaged",
		"100/24h	a hundred calls a day",
	}
}

// targetExists reports whether target names a real capability ID or a
// plugin namespace with at least one capability registered under it — the
// two forms grant.allow's own target field accepts.
func targetExists(catalog func() []plugin.Capability, target string) bool {
	for _, c := range catalog() {
		if c.ID == target || core.Namespace(c.ID) == target {
			return true
		}
	}
	return false
}

// scopable reports whether target reaches at least one capability that
// declares a Scope — the field internal/grant's scopes() reads a record's
// name from. A namespace grant may cover several capabilities that scope on
// different fields, or a mix of scoped and unscoped ones, and a non-empty
// scope is meaningful the moment any one of them could match it.
func scopable(catalog func() []plugin.Capability, target string) bool {
	for _, c := range catalog() {
		if (c.ID == target || core.Namespace(c.ID) == target) && c.Scope != "" {
			return true
		}
	}
	return false
}

// parseTTL reads the requested lifetime and caps it.
//
// byPolicy and where are core.ClampTTL's own verdict, computed here against
// the same min(parsed, core.MaxTTL) that decides ttl — not left for a caller
// to re-derive from the raw ask afterwards. A caller that re-asked the
// question against `asked` instead of reusing this answer could disagree
// with what was actually stored: rta's own day can already be the tighter of
// the two ceilings, in which case the policy ceiling never even applies, and
// checking the raw ask against it in isolation reports it as the cause
// anyway.
func parseTTL(sf plugin.Surface, raw, target string) (ttl, asked time.Duration, byPolicy bool, where string, verr *view.Error) {
	// The default is under the ceilings like a time somebody wrote: a request that
	// gives none, as one over the operator channel may, was built for the whole of it.
	parsed, err := core.DefaultTTL, error(nil)
	if raw = strings.TrimSpace(raw); raw != "" {
		parsed, err = format.ParseDuration(raw)
	}
	if err != nil {
		// Not Go's own sentence, and the one spelling for it everywhere: a day is
		// "1d" here as it is in a lock and a profile's deadline. A grant lasts a day
		// at most, which is what the clamp below says when more is asked.
		hint := "write it with a unit: 30s, 15m, 2h, 1d"
		return 0, 0, false, "", view.Errorf("grant.badttl", "%q is not a duration", raw).WithHint(hint).WithInput("ttl")
	}
	if parsed <= 0 {
		return 0, 0, false, "", view.Errorf("grant.badttl", "a grant must last longer than zero").
			WithHint("to take access away, use `" + sf.Call("grant.revoke",
				plugin.Arg{Name: "target", Value: target, Positional: true}) + "`").WithInput("ttl")
	}
	// Two ceilings, and the tighter one wins: rta's own day, and whatever the
	// team's policy file says.
	capped, byPolicy, where := core.ClampTTL(min(parsed, core.MaxTTL))
	return capped, parsed, byPolicy, where, nil
}

// suggestTTL offers the windows a grant is usually given, up to the ceiling
// parseTTL enforces.
//
// Suggest rather than Options, because a duration stays free text: somebody
// who wants 90m should be able to type it. What this removes is the pause to
// work out what the spelling is and what the maximum is — on the surface where
// an operator is deciding how long an agent keeps something, which is the
// wrong moment to be guessing.
// Written as the strings somebody types, not as core.DefaultTTL.String(),
// which renders 15 minutes as "15m0s" and a day as "24h0m0s" — accepted by
// ParseDuration and typed by nobody. TestTheOfferedWindowsMatchTheRealBounds
// keeps them honest against the constants.
func suggestTTL(context.Context, plugin.Request) []string {
	return []string{
		"30s\tone call, more or less",
		"5m\ta quick job",
		"15m\tthe default",
		"1h\ta task",
		"4h\tan afternoon",
		"24h\tthe most a grant can last",
	}
}

// describe says what a grant allows, in the words the person used.
func describe(g core.Grant) string {
	s := "call " + g.Target
	switch {
	case core.IsFolderScope(g.Scope):
		// Said differently from an exact scope on purpose. "on prod/" reads
		// like one record with an odd name; this grant covers every record
		// under it, including ones that do not exist yet, and the operator is
		// agreeing to that rather than to what a listing shows today.
		s += " on any record under " + textclean.Record(g.Scope)
	case g.Scope != "":
		s += " on " + textclean.Record(g.Scope)
	}
	if g.Profile != "" {
		s += " via profile " + g.Profile
	}
	return s
}

// subject is who a grant is for, as the sentence's subject: "claude may call
// kv.get". It used to trail describe as ", as agent claude" after a sentence
// that began "agents may", which named the agent twice and the wrong one
// first. A grant with no agent cannot be issued any more, but one from
// before --as was required can still be on disk, and "agents" is what it
// meant.
func subject(g core.Grant) string {
	if g.Agent != "" {
		return g.Agent
	}
	return "agents"
}

// runRenew extends the deadline on grants that already exist, and changes
// nothing else about them.
//
// It exists because "renewing" was re-running `grant allow`, and that is not a
// renewal — it builds a fresh grant from the flags of *this* invocation. A
// person extending a `--max-uses 1` grant without retyping the flag converted
// it to unlimited and reset the uses already spent, so the grant that was
// meant to reveal one secret once could reveal it again, and again. Nothing
// said so; `grant list` showed a healthy row.
//
// Issued is deliberately not moved. Active() already tests
// now.Before(Issued.Add(MaxTTL)) on every read, so leaving it alone caps any
// chain of renewals at 24h from the moment a person first said yes — the
// ceiling survives for free, and consent cannot be made perpetual one quarter
// hour at a time.
func runRenew(_ context.Context, req plugin.Request, artifact func(string) (string, bool), refused RefusedBy) (view.View, error) {
	target := core.Normalize(req.String("target"))
	// As given (givenRecord): the grant extended is the one on the record
	// named, byte for byte, as the gate reads it.
	scope := req.String("scope")
	if verr := givenRecord(req.Surface(), scope); verr != nil {
		return nil, verr
	}
	sel := selector{target: target, scope: scope, profile: strings.TrimSpace(req.String("profile")),
		agent: strings.TrimSpace(req.String("agent")), role: strings.TrimSpace(req.String("role")),
		exact: req.Bool("exact")}
	if verr := sel.check(req.Surface()); verr != nil {
		return nil, verr
	}
	askedTTL := strings.TrimSpace(req.String("ttl"))

	var ttl time.Duration
	if askedTTL != "" {
		var verr *view.Error
		ttl, _, _, _, verr = parseTTL(req.Surface(), askedTTL, target)
		if verr != nil {
			return nil, verr
		}
	}

	now := time.Now()
	var renewed, kept []string
	var stale, unbound, waits []string
	var again, honoured []core.Grant
	// The renewed grants on a changed connection, counted apart from the
	// connections stale names once each: the note is about the grants.
	var staleGrants int
	here := boundBy(artifact)
	var capped bool
	teamCeiling, verr := core.Ceiling()
	if verr != nil {
		return nil, verr
	}
	// Read once, outside the lock, for the staleness note below. A config that
	// cannot be read costs the note and nothing else.
	cfg, cfgErr := config.Load()
	seenStale := map[string]bool{}
	// The guard: renewing extends authority, so it costs the passphrase
	// exactly as issuing does. Unlocked out here — prompting inside a locked
	// Mutate would hold the grant lock across a human's typing speed — and a
	// dry run declines the write below, so it asks for nothing.
	var signer *guard.Signer
	if !req.DryRun && guard.Enabled() {
		s, verr := guard.UnlockPrompted(req)
		if verr != nil {
			return nil, verr
		}
		signer = &s
	}
	if verr := core.Mutate(func(stored []core.Grant) ([]core.Grant, bool) {
		renewed, kept = nil, nil
		stale, unbound, waits, again, honoured = nil, nil, nil, nil, nil
		staleGrants = 0
		clear(seenStale)
		capped = false
		for i := range stored {
			g := stored[i]
			// Only what is still standing. A spent or expired grant is a fresh
			// decision, not an extension of one — that is `grant allow`.
			if !g.Active(now) {
				continue
			}
			// The same selector as revoke: a plugin name takes every grant
			// inside it. `renew kv` used to match nothing while `revoke kv`
			// took them all. And exact names one grant, for renew most of
			// all: a renewal is the widening direction, and the TUI's n on a
			// row naming no record extended every grant on its target.
			if !sel.matches(g) {
				continue
			}
			window := ttl
			if window == 0 {
				window = g.Window()
			}
			expires := now.Add(window)
			// The ceiling, applied here so the message can say it happened.
			// Active() would enforce it regardless; what it cannot do is
			// tell somebody why their grant died earlier than they asked.
			// The team's ceiling counts from first consent exactly as the
			// absolute one does, and Load drops the grant there: renew used
			// to print a deadline past it and never say the ceiling bit.
			limit := core.MaxTTL
			if teamCeiling.MaxTTL > 0 && teamCeiling.MaxTTL < limit {
				limit = teamCeiling.MaxTTL
			}
			if ceiling := g.Issued.Add(limit); expires.After(ceiling) {
				expires, capped = ceiling, true
			}
			// **Renew extends time and nothing else, and that includes never
			// taking it away.** `renew --ttl 2h` on a grant with eight hours
			// left set it to two and said "renewed", the way a grant allow
			// with a shorter window would have: a deadline moved in the
			// direction renewing is not for, under the word for the opposite.
			// A grant that already runs at least that long is left as it is and
			// listed as left, so the receipt does not claim a renewal that did
			// not happen. Shortening is a revoke and a fresh grant, which ask
			// for what they are.
			if !expires.After(g.Expires) {
				kept = append(kept, fmt.Sprintf("  %s may %s until %s",
					subject(g), describe(g), format.Clock(g.Expires)))
				continue
			}
			// The deadline, and nothing else. **ProfilePin is deliberately not
			// touched**, and its absence here is load-bearing: a renewal that
			// adopted the current connection would let an operator extend a
			// grant straight onto an environment somebody repointed in the
			// meantime, without ever seeing the connection they were agreeing
			// to. Re-consenting to a changed connection is a fresh decision,
			// which is `rta grant allow`.
			stored[i].Expires = expires
			if askedTTL != "" {
				stored[i].TTL = askedTTL
			}
			// A renewal rewrites signed authority — the deadline — so the
			// extended grant is re-signed under the same locked write, or
			// loadAll would refuse the whole file as forged on the next read.
			if signer != nil {
				core.SignWith(*signer, &stored[i])
			}
			renewed = append(renewed, fmt.Sprintf("  %s may %s until %s", subject(g), describe(g), format.Clock(expires)))
			// A renewal is the only person-facing surface that reports
			// per-grant success, and it was the only one silent about a grant
			// whose connection has been repointed: `grant list` marks it
			// (changed) and `doctor` warns, while this printed a fresh
			// deadline on a grant that authorizes nothing. The operator walks
			// away believing they re-confirmed consent and learns otherwise
			// from an agent's refusal — which is checkProfile's own named
			// failure, one command over.
			if cfgErr == nil && g.Stale(profiles.ConnStampFor(cfg, g.Profile, core.Namespace(g.Target))) {
				staleGrants++
				if !seenStale[g.Profile] {
					seenStale[g.Profile] = true
					stale = append(stale, g.Profile)
				}
			}
			// And the one whose plugin is no longer the build it was issued
			// against, for the same reason: renewing moves the deadline and
			// never rebinds a grant, so a renewal after an upgrade printed a
			// fresh deadline on a grant that covers no call.
			switch {
			case here == nil || here.state(g) == core.ArtifactCurrent:
			case here.honoured(g):
				honoured = append(honoured, g)
			case refusedTarget(refused, g.Target) != nil:
				waits = append(waits, g.Named())
			default:
				unbound, again = append(unbound, g.Named()), append(again, g)
			}
		}
		return stored, len(renewed) > 0 && !req.DryRun
	}); verr != nil {
		return nil, verr
	}
	if len(renewed)+len(kept) == 0 {
		if sel.exact {
			return view.Text{Body: "Nothing to renew — no active grant is exactly " + sel.described() + "."}, nil
		}
		return view.Text{Body: "Nothing to renew — no matching grant is active."}, nil
	}
	verb := "renewed"
	if req.DryRun {
		verb = "would renew"
	}
	var head string
	switch {
	case len(kept) == 0:
		head = fmt.Sprintf("%s %s", verb, format.Count(len(renewed), "grant", "grants"))
	case len(renewed) == 0:
		head = "nothing renewed"
		if req.DryRun {
			head = "nothing would be renewed"
		}
		head += " — " + format.Plural(len(kept), "this grant already runs", "every grant already runs") + " at least that long"
	default:
		head = fmt.Sprintf("%s %d of %s", verb, len(renewed), format.Count(len(renewed)+len(kept), "grant", "grants"))
		for i := range kept {
			kept[i] += " — unchanged, it already runs that long"
		}
	}
	body := head + ":\n" + strings.Join(slices.Concat(renewed, kept), "\n")
	if n := staleGrants; n > 0 {
		body += fmt.Sprintf("\nnote: %d of these %s a connection that has changed since %s "+
			"issued (%s), so the deadline moved and %s nothing — "+
			"%s re-consents to the connection as it is now",
			n, format.Plural(n, "names", "name"), format.Plural(n, "it was", "they were"),
			strings.Join(stale, ", "), format.Plural(n, "it still authorizes", "they still authorize"),
			req.Surface().CapabilityName("grant.allow"))
	}
	if n := len(honoured); n > 0 {
		named := make([]string, n)
		for i, g := range honoured {
			named[i] = g.Named()
		}
		body += fmt.Sprintf("\nnote: %d of these %s bound to a plugin build that no longer answers here (%s), "+
			"so the time was added where a server that started with it is open, and nowhere else: %s",
			n, format.Plural(n, "is", "are"), strings.Join(named, ", "), strings.Join(HonouredStill(here.open, honoured...), ", "))
	}
	if n := len(unbound); n > 0 {
		body += fmt.Sprintf("\nnote: %d of these %s bound to a plugin build that no longer answers (%s), "+
			"so the deadline moved and %s nothing — %s%s issues %s again against the plugin as it is now",
			n, format.Plural(n, "is", "are"), strings.Join(unbound, ", "),
			format.Plural(n, "it still authorizes", "they still authorize"), here.startAgain(again...),
			req.Surface().CapabilityName("grant.allow"), format.Plural(n, "it", "them"))
	}
	if n := len(waits); n > 0 {
		body += fmt.Sprintf("\nnote: %d of these %s bound to a plugin build that no longer answers (%s), "+
			"so the deadline moved and %s nothing — %s",
			n, format.Plural(n, "is", "are"), strings.Join(waits, ", "),
			format.Plural(n, "it still authorizes", "they still authorize"), core.RefusedFix(n))
	}
	if capped {
		// Named by the rule that did the capping: the team's ceiling when it
		// is the lower one, and the file it came from, since "the 24h maximum"
		// on a two-hour cap sent people looking for the wrong rule.
		cap, by := core.MaxTTL, "maximum"
		if teamCeiling.MaxTTL > 0 && teamCeiling.MaxTTL < cap {
			cap, by = teamCeiling.MaxTTL, "ceiling of your team's policy ("+teamCeiling.Where()+")"
		}
		body += fmt.Sprintf("\ncapped at the %s %s from first consent — "+
			"%s starts a new window, which is a fresh decision", format.Duration(cap), by,
			req.Surface().CapabilityName("grant.allow"))
	}
	return view.Text{Body: body}, nil
}

// The roster is HumanOnly like its allow/renew/revoke siblings, for the
// reading side of the same rule: it names every agent's grants, by name,
// which is exactly the cross-caller visibility an agent must not get from
// asking — a handler has no notion of "which agent is calling" to filter it
// down to (Request carries a Surface, not an identity), and this is the file
// consent state belongs to whoever is deciding it, not to whoever is
// currently allowed or denied.
func runList(ctx context.Context, req plugin.Request, catalog func() []plugin.Capability,
	artifact func(string) (string, bool), refused RefusedBy,
) (view.View, error) {
	if server := req.String("server"); server != "" {
		return remoteList(ctx, req, server)
	}
	opts := rosterOpts{
		role: strings.TrimSpace(req.String("role")), agent: strings.TrimSpace(req.String("agent")),
		detail: req.Bool("detail"), terse: compact.For(req), tile: compact.Tile(req),
	}
	r, verr := heldRoster(req.Surface(), opts, artifact, refused)
	if verr != nil {
		return nil, verr
	}
	r.table.Warnings = append(r.table.Warnings, wideWarnings(req.Surface(), catalog, r.grants)...)
	if !opts.detail {
		return r.table, nil
	}
	// "What did I allow" is only half of "what can an agent do here". The
	// other half is what needs no allowing, and the page is only useful if
	// both are derived from the catalogue rather than written down again —
	// a list maintained by hand goes stale exactly when a capability is
	// added, which is the moment somebody most wants to read it.
	p := plugin.NewPage(ctx, req)
	// The guard leads, because whether a grant needs a passphrase to exist
	// is a fact about every row below it. The compact view stays the flat
	// table it has to be — it is what the dashboard tile refreshes.
	stored, storedErr := core.Load()
	p.PutAs("guard", "the guard", view.Text{Body: "guard  " + guardLine(req.Surface(), stored, storedErr)})
	// The roles in force above the rows, where the docs send people before
	// they walk away from a machine: one line per role and agent, with the
	// suppression count carried in so a summary never claims authority the
	// gate would not honour. On the page and not in the roster, which is one
	// table whatever is in force — the roles' own column says which row is
	// whose.
	if r.roles != "" {
		p.PutAs("roles", "Roles in force", view.Text{Body: r.roles})
	}
	p.PutAs(grantedSection, "granted", r.table)
	if r.suppressed > 0 {
		// A partial suppression is the confusing one: some rows are here, the one
		// being looked for is not, and nothing on the screen accounts for it.
		// A whole one is no better: a grant that is on disk and held back by
		// the team's ceiling is not "no grant", and somebody certain they
		// issued one has to be told why it is not here.
		p.PutAs("policy", "Your team's policy",
			view.Text{Body: strings.TrimPrefix(suppressedNote(req.Surface(), r.suppressed), "\n\n")})
	}
	caps := catalog()
	for _, tier := range reachTiers {
		title := tier.title
		if tier.endsAtAProfile && slices.ContainsFunc(caps, func(c plugin.Capability) bool {
			return tier.holds(c) && plugin.Profilable(c)
		}) {
			title += ", " + core.UntilAProfile
		}
		p.PutAs(tier.id, title, reachTable(caps, tier.holds))
	}
	return p.View(), nil
}

// grantedSection is the ID of the detail page's section holding the roster,
// which grant.list's row actions name to read its rows there.
const grantedSection = "granted"

// reachTiers name the ways an agent's access is decided, in widening order
// of what it takes to get there: free, a person's decision per record and
// per quarter-hour, or not on offer at any price.
var reachTiers = []struct {
	// id is what a script or an agent addresses the section by; title is
	// what a person reads. One string doing both jobs made every wording
	// improvement a silent break for whoever had scripted the old one —
	// see view.Section.
	id, title string
	// endsAtAProfile marks the tier whose reach is true of a call that names
	// no profile and stops being true of one that does: a read costs no grant
	// until it names a connection (core.Required). The title says so when a
	// capability in it takes a profile, and not before — a page of reads that
	// can never name one has nothing to qualify.
	endsAtAProfile bool
	holds          func(plugin.Capability) bool
}{
	{"default", "reachable by default", true, func(c plugin.Capability) bool {
		return !c.HumanOnly && !core.Required(c, "") && c.Safety == plugin.Read
	}},
	{"grant", "needs a grant a person issues", false, func(c plugin.Capability) bool {
		return !c.HumanOnly && core.Required(c, "")
	}},
	{"human", "never a tool — for the person at the terminal", false, func(c plugin.Capability) bool {
		return c.HumanOnly
	}},
}

// reachTable lists the capabilities in one tier.
func reachTable(caps []plugin.Capability, holds func(plugin.Capability) bool) view.View {
	t := view.Table{Columns: []view.Column{
		{Name: "Capability"},
		{Name: "Safety", Kind: view.KindStatus},
		{Name: "Per-record"},
		{Name: "Summary"},
	}}
	// Sorted before the rows are added, never after: sorting the rows alone
	// would leave each value beside another capability's row.
	held := slices.DeleteFunc(slices.Clone(caps), func(c plugin.Capability) bool { return !holds(c) })
	inorder.By(held, func(a, b plugin.Capability) int { return strings.Compare(a.ID, b.ID) })
	for _, c := range held {
		record := "no"
		if c.Scope != "" {
			record = c.Scope
		}
		t.Add(view.Plain(c.ID), view.Plain(string(c.Safety)), view.Plain(record), view.Plain(c.Summary))
	}
	t.Total = len(t.Rows)
	return t
}

// rosterOpts is what narrows and shapes the roster: the role and the agent it
// is read for, whether it is `grant list --detail`'s page, whether it is drawn
// compact (compact.For), and whether in a tile of the dashboard (compact.Tile),
// which is compact too.
type rosterOpts struct {
	role, agent         string
	detail, terse, tile bool
}

// roster is the table, and the two facts about the grants standing that a
// table of rows does not carry and the detail page gives their own sections:
// the roles in force and how many grants the team's ceiling is holding back.
type roster struct {
	table      view.Table
	roles      string
	suppressed int
	// grants are the rows the table shows, for what is said about them beside it
	// and not in a cell (wideWarnings).
	grants []core.Grant
}

// heldTable is the roster as a view: always the one table, however many roles
// are in force and whatever a ceiling is holding back, so that `grant list -o
// json` has one shape that a script written on the first day still reads on
// the day a role is issued.
func heldTable(sf plugin.Surface, opts rosterOpts, artifact func(string) (string, bool)) (view.View, *view.Error) {
	r, verr := heldRoster(sf, opts, artifact, nil)
	if verr != nil {
		return nil, verr
	}
	return r.table, nil
}

// heldRoster is the roster, or one role's or one agent's part of it.
//
// opts.detail says the page it goes on is `grant list --detail`'s. That page
// already leads with the guard's state, so the roster does not state it
// again — an empty one drew the guard line twice there on a terminal, once
// as the page's first section and once in its own sentence — and it shows
// the artifact every grant is bound to. sf is the surface showing it, for
// the calls its sentences offer; artifact is the registry's lookup of the
// plugin answering for a namespace now (registry.Artifact), which a grant's
// Digest is judged against, and refused what this rta will not run of it.
func heldRoster(sf plugin.Surface, opts rosterOpts, artifact func(string) (string, bool), refused RefusedBy) (roster, *view.Error) {
	grants, verr := core.Load()
	standing := len(grants)
	if verr == nil && (opts.role != "" || opts.agent != "") {
		kept := grants[:0]
		for _, g := range grants {
			if (opts.role == "" || g.Role == opts.role) && (opts.agent == "" || g.Agent == opts.agent) {
				kept = append(kept, g)
			}
		}
		grants = kept
	}
	if verr != nil {
		// The orphaned state is a screen rather than an error: it is what
		// `grant list` exists to show, and refusing here would send somebody
		// to a command that no longer exists to find out.
		if verr.Code == "core.grant.guard.orphaned" {
			// The roster is what that state means for it: the table, empty,
			// as in every other state of it. It answered the guard line as a
			// text view when no guard section led the page, so `jq '.rows[]'`
			// met a view with no rows in the state somebody most needs a
			// script to catch, and -o csv a text cell where a header was.
			t := grantsTable(nil, func(core.Grant) bool { return false }, nil, opts)
			t.Empty = "No grant is honoured while the guard is orphaned."
			// Under the guard's own line (--detail), which says the same
			// thing and how to recover, that is all it needs. Without one,
			// the tamper sign goes beside the table as the load's own
			// error, coded, so it reaches json and the csv notes: an empty
			// sentence is for a screen, and "no rows" alone reads as a
			// roster nobody has issued anything into.
			if !opts.detail {
				t.Warnings = append(t.Warnings, *verr)
			}
			return roster{table: t}, nil
		}
		return roster{}, verr
	}
	here := boundBy(artifact)
	states := judged(grants, here)
	cfg, cfgErr := config.Load()
	t := grantsTable(grants, func(g core.Grant) bool {
		// A grant whose connection has been repointed since it was issued is
		// still a row, and it is the row somebody most needs to see: it looks
		// live, it is listed, and every call it was issued for is refused.
		//
		// **This is where the remedy belongs.** The MCP refusal is deliberately
		// the same sentence an ungranted call gets — telling an agent "this
		// profile changed since you were granted" would disclose both that the
		// profile exists and that consent was once given for it — so the person
		// has to be able to find out here instead.
		return cfgErr == nil && g.Stale(profiles.ConnStampFor(cfg, g.Profile, core.Namespace(g.Target)))
	}, states, opts)
	if w := olderServerWarning(); w != nil {
		t.Warnings = append(t.Warnings, *w)
	}
	if w := otherGuardWarning(grants); w != nil {
		t.Warnings = append(t.Warnings, *w)
	}
	if w := otherPluginWarning(grants, states); w != nil {
		t.Warnings = append(t.Warnings, *w)
	}
	// The remedy, beside the rows it is about, for the reason the one for a
	// changed connection is here: the refusal an agent gets says only what
	// an ungranted call is told.
	t.Warnings = append(t.Warnings, artifactWarnings(sf, grants, states, refused, here, "")...)
	if w := switchWarning(grants, profiles.Fence()); w != nil {
		t.Warnings = append(t.Warnings, *w)
	}
	suppressed := core.Suppressed()
	if suppressed > 0 {
		t.Warnings = append(t.Warnings, suppressedWarning(sf, suppressed))
	}
	// An empty roster is still the table, with what a person is told in
	// place of it beside it (view.Table.Empty). It answered with the
	// sentence as a Text view, which every format carried: `jq '.rows[]'`
	// met a view with no rows, and -o csv a text cell where a header was.
	if len(grants) == 0 {
		t.Empty = emptyRoster(sf, !opts.detail, opts, standing)
	}
	return roster{table: t, roles: rolesInForce(grants), suppressed: suppressed, grants: grants}, nil
}

// emptyRoster is what a person is told in place of a roster with no grant in
// it, the guard's state above it as the screen has always shown it — unless
// the page already leads with that state (heldTable's detail).
//
// standing counts the grants honoured before --role narrowed them. A role
// that matched none of them is not an empty roster, and was drawn as one:
// `grant list --role ops` said no grant is standing and that agents reach
// only what needs none, while every grant issued outside that role stood.
// This is the screen somebody reads to learn what an agent may do right
// now, the one place that sentence must not be wrong.
func emptyRoster(sf plugin.Surface, withGuard bool, opts rosterOpts, standing int) string {
	head := ""
	if withGuard {
		head = "guard  " + guardLine(sf, nil, nil) + "\n\n"
	}
	// The agent named: an empty roster is most often a machine where no agent
	// holds anything, which is where a grant naming none is refused
	// (resolveAgent), and the line was the one that failed there.
	allowOne := "Allow one with: `" + sf.Call("grant.allow",
		plugin.Arg{Name: "target", Value: plugin.Placeholder("capability"), Positional: true},
		plugin.Arg{Name: "agent", Value: plugin.Placeholder("agent")}, plugin.Arg{Name: "ttl", Value: "15m"}) + "`"
	if sf == plugin.SurfaceTUI {
		// The list's own key, on the screen this is read on, as the empty
		// notebook says it: its form asks for what a call has to be typed with.
		allowOne = "Press a to allow one."
	}
	// An empty list is the ordinary answer and a dropped file is not, so the
	// difference has to be visible here: this is the one screen where
	// somebody looking for a grant they issued will come looking for it.
	if core.Legacy() {
		return head +
			"Grants are now sealed against tampering, and " + core.Path() + " predates\n" +
			"the seal, so nothing in it is honoured. Any grant it held is gone; re-issue\n" +
			"what you still need. Removing the file clears this notice:\n" +
			"  rm " + core.Path() + "\n\n" + allowOne
	}
	if standing > 0 && (opts.role != "" || opts.agent != "") {
		what := "under the role " + opts.role
		if opts.role == "" {
			what = "for the agent " + opts.agent
		} else if opts.agent != "" {
			what += " for " + opts.agent
		}
		note := ""
		if opts.agent != "" {
			if n := unknownAgentNote(agentsSeen(), opts.agent); n != "" {
				note = "\n" + n
			}
		}
		return head +
			"No standing grant was issued " + what + ".\n" +
			"Every grant standing: " + sf.Call("grant.list") + note
	}
	return head +
		"No grant is standing — agents reach only what needs none.\n" + allowOne
}

// rolesInForce is one line per role and agent among the grants standing:
// how many, since when, until when. Empty when no grant carries a role.
func rolesInForce(grants []core.Grant) string {
	type key struct{ role, agent string }
	type force struct {
		n              int
		started, until time.Time
	}
	by := map[key]*force{}
	var order []key
	for _, g := range grants {
		if g.Role == "" {
			continue
		}
		k := key{g.Role, g.Agent}
		f := by[k]
		if f == nil {
			f = &force{started: g.Issued, until: g.Expires}
			by[k] = f
			order = append(order, k)
		}
		f.n++
		if g.Issued.Before(f.started) {
			f.started = g.Issued
		}
		if g.Expires.After(f.until) {
			f.until = g.Expires
		}
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].role != order[j].role {
			return order[i].role < order[j].role
		}
		return order[i].agent < order[j].agent
	})
	lines := make([]string, 0, len(order))
	for _, k := range order {
		f := by[k]
		lines = append(lines, fmt.Sprintf("%s for %s — %d %s, issued %s, expires in %s",
			k.role, k.agent, f.n, format.Plural(f.n, "grant", "grants"), format.Ago(f.started), format.Left(time.Until(f.until))))
	}
	return strings.Join(lines, "\n")
}

// grantsTable renders grant rows, wherever they came from — this machine's
// store or a remote server's answer. stale reports whether a row's
// connection changed under it; the remote path passes nil, because
// staleness is judged against the server's config and the server already
// judged it by the same rule when it loaded the rows. states says, row for
// row, how each grant's artifact compares with the plugin answering now:
// judged here against this machine's registry (judged), or by the server
// that holds the rows against its own (remoteStates), since the plugins
// that answer there are the server's; nil judges nothing. opts says where it is
// drawn (rosterOpts); who it is read for was settled when the rows were chosen.
//
// **Two shapes.** The whole table, a column for every field a grant has, is
// what a script and `--detail` read: eight columns drawn at eighty cells are
// a card of seven lines for every grant, and the roster is the screen
// somebody opens to see, at a glance, what they have allowed and for how
// long. terse is what a terminal gets instead (compact.For): the capability,
// the record, the agent, the time left and the budget, in a row of its own.
// What it drops is what is constant — the connection when no grant names one,
// where the grant came from when a person typed every one, the note when no
// grant has one — and it keeps, whatever the width, the columns whose arrival
// is the finding: a grant on a connection, one issued with nobody at the
// terminal, one whose plugin has been replaced. A note was dropped whole once,
// and `--note`'s help says the roster shows it: the reason somebody wrote for a
// grant is what a person reviewing grants reads beside it, and it showed only
// in -o json and --detail.
//
// **A tile has the second shape in fewer cells**, and what it cannot do without
// is who holds the grant. A tile gives up its plain columns from the last one
// back, and the agent came after the record there: beside a long record it was
// the first to go, and two agents' grants of one capability read as one grant
// twice. So the agent is beside the capability, the record is what a short line
// gives up or cuts, and the headings are no wider than what is under them, since
// a heading is never cut and `Expires In` over "9m" is eight cells the record
// would have had. Record and Agent keep their names, which a row's keys read it
// by, and the capability stays first, for the same reason.
func grantsTable(grants []core.Grant, stale func(core.Grant) bool, states []core.ArtifactState,
	opts rosterOpts,
) view.Table {
	detail, terse := opts.detail, opts.terse
	// The Agent column appears only once something has one, and that is the
	// point rather than a saving. An operator who has never named an agent has
	// exactly one principal, so a column of em dashes answers a question they
	// do not have — the failure budgetLeft below is written against. The
	// moment they name one, the column's arrival is itself the news: there is
	// now more than one caller, and which one a grant is for is the most
	// important thing on the row.
	has := func(f func(core.Grant) bool) bool { return slices.ContainsFunc(grants, f) }
	named := has(func(g core.Grant) bool { return g.Agent != "" })
	roled := has(func(g core.Grant) bool { return g.Role != "" })
	// The Origin column follows the Agent column's rule and for a sharper
	// version of its reason: it appears only when a grant was issued with
	// nobody at the terminal, so the column's arrival *is* the finding. On a
	// machine where every grant was typed by the operator it never shows up,
	// and the day one was not, a column appears saying which.
	//
	// Not a warning, because all three of the things that issue one
	// unattended — a provisioning script, a CI job, an agent's shell tool —
	// are legitimate, and only the operator knows which of them ran.
	unwatched := has(func(g core.Grant) bool {
		return g.From == core.FromCommand || strings.HasPrefix(g.From, core.FromOperatorPrefix)
	})
	// The Artifact column is the plugin build each grant is bound to
	// (Grant.Digest), on the detail page always and on the compact one only
	// once a grant's plugin is no longer what answers — the Origin column's
	// rule, for its reason: a column of digests on the dashboard tile is
	// noise until the day one of them is the finding. That day it is the
	// only sign of it: upgrading a plugin invalidates every grant standing on
	// it, and each such row read as live while every call it was issued for
	// was refused. A grant nobody judged — a remote roster from a server
	// older than the verdict — is not what answers either, as far as this
	// screen can say, so the column is there to say unknown.
	artifacts := detail && states != nil
	for _, s := range states {
		if s != core.ArtifactCurrent {
			artifacts = true
		}
	}
	// Which connection this grant is about. Without it the operator cannot
	// see what they consented to: two grants on the same capability, one for
	// staging and one for production, render as identical rows — and the
	// screen whose entire job is "what is the agent allowed to do right
	// now?" answers a question narrower than the one it was asked.
	profiled := !terse || has(func(g core.Grant) bool { return g.Profile != "" })

	// What a narrow screen gives up, and in what order, is Column.Priority, and
	// the roster's answer is that the grant itself is never given up: the
	// capability, the record it names, the agent, the connection, the plugin
	// build it is bound to, and how long it stands. That is who may read what,
	// and a screen too narrow for it is one that falls back to a block per
	// grant, headed by the capability, where nothing is lost. Everything else
	// says something about the grant rather than what it allows, and on the
	// compact roster goes in this order, the first named going first: the
	// reason beside it (5), the role it was issued from (3), how many uses are
	// left (2), and last the origin (1), whose arrival is the finding when a
	// grant was issued with nobody at the terminal.
	//
	// **The full table ranks nothing.** It is what `--detail` asked for, every
	// field of every grant, and a column dropped to fit would answer that with
	// a page short of what it promised; a terminal too narrow for it gets the
	// blocks instead, which are long but whole.
	ranked := func(p int) int {
		if terse {
			return p
		}
		return 0
	}
	type column struct {
		view.Column
		cell func(i int, g core.Grant, now time.Time) string
	}
	var cols []column
	add := func(show bool, c view.Column, cell func(i int, g core.Grant, now time.Time) string) {
		if show {
			cols = append(cols, column{c, cell})
		}
	}
	capability, left, budget := view.Column{Name: "Capability", Role: view.RoleTitle},
		view.Column{Name: "Expires In", Kind: view.KindDuration}, view.Column{Name: "Budget Left", Priority: ranked(2)}
	if opts.tile {
		capability.Name, left.Name, budget.Name = "Grant", "Left", "Budget"
	}
	// An em dash for the same reason the Profile column uses one: an
	// empty agent is not a wildcard. It is the server launched without a
	// name, and beside a row that names one the difference is exactly what the
	// operator needs to see.
	agent := func(_ int, g core.Grant, _ time.Time) string { return dash(g.Agent) }
	add(true, capability, func(_ int, g core.Grant, _ time.Time) string { return g.Target })
	add(opts.tile && named, view.Column{Name: "Agent"}, agent)
	add(artifacts, view.Column{Name: "Artifact"}, func(i int, g core.Grant, _ time.Time) string {
		return core.RosterArtifact(g.Digest, states[i])
	})
	add(profiled, view.Column{Name: "Profile"}, func(_ int, g core.Grant, _ time.Time) string {
		return core.RosterProfile(g.Profile, stale != nil && stale(g))
	})
	role := func(_ int, g core.Grant, _ time.Time) string { return dash(g.Role) }
	// As the gate compares it, byte for byte: a record holding a no-break
	// space, or a space at its end, is shown quoted with the character named,
	// never as the record it looks like (textclean.Record). It is the one
	// screen that answers "what may the agent do right now?", and a grant on
	// the look-alike covers nothing the operator meant. Drawn by internal/grant,
	// beside the reading a row action seeds its command from (RecordOfRoster),
	// so the two cannot drift apart.
	record := func(_ int, g core.Grant, _ time.Time) string { return core.RosterRecord(g.Scope) }
	recordColumn := view.Column{Name: "Record"}
	roleColumn := view.Column{Name: "Role", Priority: ranked(3)}
	if terse {
		add(true, recordColumn, record)
		add(named && !opts.tile, view.Column{Name: "Agent"}, agent)
		add(roled, roleColumn, role)
	} else {
		add(named, view.Column{Name: "Agent"}, agent)
		add(roled, roleColumn, role)
		add(true, recordColumn, record)
	}
	add(unwatched, view.Column{Name: "Origin", Priority: ranked(1)}, func(_ int, g core.Grant, _ time.Time) string { return originLabel(g) })
	add(true, left, func(_ int, g core.Grant, now time.Time) string {
		return format.Left(g.Expires.Sub(now))
	})
	// The deadline as a clock reads it, beside the time left. "29m55s" is for
	// the person watching and changes between two reads; the instant is what a
	// script alerts on, in the one spelling every tool parses.
	add(!terse, view.Column{Name: "Expires At", Kind: view.KindTimestamp}, func(_ int, g core.Grant, _ time.Time) string {
		return g.Expires.UTC().Format(time.RFC3339)
	})
	add(true, budget, func(_ int, g core.Grant, now time.Time) string { return budgetLeft(g, now) })
	// On a terminal the note is the column given up first when the row does not
	// fit (Column.Priority): it is the reason beside the grant, not the grant.
	noted := has(func(g core.Grant) bool { return g.Note != "" })
	add(!terse || noted, view.Column{Name: "Note", Priority: ranked(5)}, func(_ int, g core.Grant, _ time.Time) string { return g.Note })

	t := view.Table{Columns: make([]view.Column, len(cols))}
	for i, c := range cols {
		t.Columns[i] = c.Column
	}
	now := time.Now()
	for i, g := range grants {
		row := make([]view.Cell, len(cols))
		for j, c := range cols {
			row[j] = rosterCell(c.Column, c.cell(i, g, now), g, now)
		}
		t.Add(row...)
	}
	t.Total = len(t.Rows)
	return t
}

// rosterCell is one cell of a grant's row with its value (view.Table.Values):
// the roster's one duration and one timestamp are both its deadline, the time
// left and the instant.
func rosterCell(c view.Column, text string, g core.Grant, now time.Time) view.Cell {
	switch c.Kind {
	case view.KindDuration:
		return view.Duration(text, g.Expires.Sub(now))
	case view.KindTimestamp:
		return view.Time(text, g.Expires)
	}
	return view.Plain(text)
}

// bound judges a grant's artifact against the plugin answering for its
// namespace now, through the registry's lookup — the same one the MCP gate
// compares against, so the listing and the gate cannot disagree about which
// build a grant is for.
//
// Where the plugin has been replaced since this rta started, the build
// installed now is the one that answers: the registry is this process's, and
// every server that starts goes by the new one. A screen left open through an
// upgrade marked each grant issued since as replaced and said to issue it
// again, which there is for the build before, and listed that one as good.
type bound struct {
	artifact func(string) (string, bool)
	asked    map[string]pluginBuild
	// open is the servers that are, which go by the builds they started with.
	open []session.Record
}

// pluginBuild is what answers for a namespace now, and whether this rta is behind it.
type pluginBuild struct {
	digest        string
	known, behind bool
}

// boundBy is bound by artifact, nil when there is no lookup to ask.
func boundBy(artifact func(string) (string, bool)) *bound {
	if artifact == nil {
		return nil
	}
	open, _ := session.List()
	return &bound{artifact: artifact, asked: map[string]pluginBuild{}, open: open}
}

func (b *bound) now(ns string) pluginBuild {
	is, asked := b.asked[ns]
	if !asked {
		is.digest, is.known = b.artifact(ns)
		if now, known, moved := movedSince(ns, is.digest); moved {
			is = pluginBuild{now, known, true}
		}
		b.asked[ns] = is
	}
	return is
}

func (b *bound) state(g core.Grant) core.ArtifactState {
	return g.ArtifactFrom(func(ns string) (string, bool) { is := b.now(ns); return is.digest, is.known })
}

// honoured is whether a server that is open still lets calls through on g, though its build is
// not the one that answers here. Never said of a server's roster, which has none.
func (b *bound) honoured(g core.Grant) bool { return b != nil && len(HonouredStill(b.open, g)) > 0 }

// startAgain is what goes before issuing a grant again for the build installed now, where this rta
// is behind on the plugin of one of the grants and would issue it for the build before once more.
func (b *bound) startAgain(grants ...core.Grant) string {
	if b != nil && slices.ContainsFunc(grants, func(g core.Grant) bool { return b.now(core.Namespace(g.Target)).behind }) {
		return "start rta again, which still has the build before, and then "
	}
	return ""
}

// judged is each grant's state by b, position for position, and nil
// when there is nothing to judge by.
func judged(grants []core.Grant, b *bound) []core.ArtifactState {
	if b == nil {
		return nil
	}
	states := make([]core.ArtifactState, len(grants))
	for i, g := range grants {
		states[i] = b.state(g)
	}
	return states
}

// wideWarnings say, beside the roster, what a grant that names a whole plugin
// reaches. `grant allow kv` reads like the smallest row on the list and is the
// widest one: every capability in kv that needs a grant, destructive ones and the
// readers of stored values included, each for every record. The receipt says so
// when it is issued (breadthNote, revealNote), and that was the only time: a
// roster is read at three in the morning for what is dangerous, and a row
// reading `kv` beside one reading `kv.get deploy-key` looks like a sibling of it.
//
// Beside the rows and not in a cell, because the Capability cell is what a row
// action reads back to revoke by (RecordOfRoster), and one advisory a grant: the
// rows are all there, and a surface heads the roster as partial only for what
// is missing. Counted as the grant covers (core.ReachOf), so a plugin with
// nothing that needs a grant says nothing.
func wideWarnings(sf plugin.Surface, catalog func() []plugin.Capability, grants []core.Grant) []view.Error {
	var out []view.Error
	for _, g := range grants {
		if strings.Contains(g.Target, ".") {
			continue
		}
		gated, destructive, reveals := core.ReachOf(catalog(), g)
		if len(gated) == 0 {
			continue
		}
		whose := ""
		if g.Agent != "" {
			whose = " for " + g.Agent
		}
		msg := fmt.Sprintf("%s is a whole-plugin grant%s: it covers %s an agent needs a grant for, %s",
			g.Target, whose, format.Count(len(gated), "capability", "capabilities"), core.DestructiveSummary(destructive))
		if len(reveals) > 0 {
			msg += fmt.Sprintf(", and %s that reveal%s stored values (%s), each for every record it reaches",
				strconv.Itoa(len(reveals)), format.Plural(len(reveals), "s", ""), strings.Join(reveals, ", "))
		}
		// The exact revoke: the target alone takes back every grant on it, the
		// grant on one capability, named for one record, that this same
		// sentence recommends among them, and without a question.
		out = append(out, view.Error{Code: "grant.wide", Advisory: true, Message: msg,
			Hint: "`" + sf.Call("grant.revoke", exactArgs(g)...) +
				"` takes this grant back alone, and a grant on one capability, named for one record, allows only that"})
	}
	return out
}

// switchWarning is what the roster says of the grants the environment switched
// on is holding inert, and it is said beside the rows because nothing on a row
// can: `rta use staging` makes every grant naming another environment cover no
// call, and each of them stays issued, stays listed and reads exactly as it did.
// The roster is the screen somebody opens to learn what an agent may do right
// now, and it answered with every grant that stands, the dead ones among them.
//
// The agent is refused in the words an ungranted call gets, which is the
// design (core.RefusedBySwitch), so a person who read "no active grant" in the
// record and found the grant here had nothing that said the two were the same
// grant and the same switch. Advisory, like the artifact marks: every row is on
// the roster, and a surface heads it as partial only for what is missing.
//
// Nothing for a grant that names no profile, which no environment holds, and
// nothing while nothing is switched on. While the selection cannot be believed
// every profiled grant is held (profile.Fence), and the cause is another one.
func switchWarning(grants []core.Grant, active string) *view.Error {
	if active == "" {
		return nil
	}
	var held int
	var names []string
	for _, g := range grants {
		if !core.HeldBySwitch(g, active) {
			continue
		}
		held++
		if ref := config.RefName(g.Profile); !slices.Contains(names, ref) {
			names = append(names, ref)
		}
	}
	if held == 0 {
		return nil
	}
	if active == profiles.Unverified {
		return &view.Error{Code: "grant.held", Advisory: true,
			Message: "the file that says which environment is switched on does not verify, so no grant that names an environment covers a call",
			Hint:    "`rta doctor` says what is wrong with it, and `rta use` writes it again"}
	}
	sort.Strings(names)
	how := "`rta use <name>` switches to the one a grant names"
	if len(names) == 1 {
		how = "`rta use " + names[0] + "` switches to it"
	}
	return &view.Error{Code: "grant.held", Advisory: true,
		Message: fmt.Sprintf("%s nothing while %s is switched on — %s %s, and an agent reaches only the environment that is on",
			format.Count(held, "grant covers", "grants cover"), active, format.Plural(held, "it names", "they name"), strings.Join(names, ", ")),
		Hint: how + ", `rta use --off` switches nothing on, and `rta agent log --refused` says when a call met one"}
}

// artifactWarnings is what the Artifact column's marks mean and what to do
// about them, one warning per kind of mark: coded, so a script reading -o
// json finds them, and worded for the person who has to act. states is the
// column's, row for row (grantsTable); server names the remote server the
// rows came from, empty for this machine's own.
//
// Beside the rows rather than in the refusal an agent gets. That refusal is
// deliberately the sentence an ungranted call is told, so the fix — issue
// the grant again, against the plugin as it is now — has nowhere else to be
// found. renew is named as what does not fix it: it moves a deadline and
// never rebinds a grant, for the reason it never adopts a new connection.
// On a remote roster the fix is issued there, and renew is not named: it
// takes no server.
//
// refused is what this rta will not run of a plugin, nil for a server's roster,
// which its own rta answers for. A grant on such a capability is a warning of its
// own: issuing it again is refused until rta is upgraded.
//
// here is what judged the grants, nil for a server's roster: whether this rta is
// behind on a plugin is part of the fix, which is done where it is read.
//
// Advisory (view.Error.Advisory): the rows they are about are all on the
// roster, marked, and a surface heads the roster as partial only for what
// is missing from it.
func artifactWarnings(sf plugin.Surface, grants []core.Grant, states []core.ArtifactState, refused RefusedBy, here *bound, server string) []view.Error {
	if states == nil {
		return nil
	}
	var replaced, waits, gone []string
	var again, honoured []core.Grant
	unknown := 0
	unbound := false
	for i, g := range grants {
		if (states[i] == core.ArtifactReplaced || states[i] == core.ArtifactGone) && here.honoured(g) {
			honoured = append(honoured, g)
			continue
		}
		switch states[i] {
		case core.ArtifactReplaced:
			if refusedTarget(refused, g.Target) != nil {
				waits = append(waits, g.Named())
				continue
			}
			replaced, again = append(replaced, g.Named()), append(again, g)
			unbound = unbound || g.Digest == ""
		case core.ArtifactGone:
			gone = append(gone, g.Named())
		case core.ArtifactUnknown:
			unknown++
		}
	}
	// "1 grant was issued" here, "1 grant on lab was issued" of a roster
	// read from lab, and a plugin replaced or not loaded "there".
	on, there := "", ""
	if server != "" {
		on, there = " on "+server, " there"
	}
	var out []view.Error
	if len(honoured) > 0 {
		out = append(out, StillHonoured(sf, HonouredStill(here.open, honoured...), honoured...))
	}
	if n := len(replaced); n > 0 {
		hint := fmt.Sprintf("a grant is bound to the plugin build it was issued against, and an upgrade or a "+
			"rebuild is another build — %sissue %s again after the upgrade with %s; %s moves a deadline "+
			"and does not rebind a grant", here.startAgain(again...), format.Plural(n, "it", "each"),
			sf.CapabilityName("grant.allow"), sf.CapabilityName("grant.renew"))
		if server != "" {
			hint = fmt.Sprintf("a grant is bound to the plugin build it was issued against, and an upgrade or a "+
				"rebuild is another build — issue %s again there with `%s`", format.Plural(n, "it", "each"),
				sf.Call("grant.allow", plugin.Arg{Name: "server", Value: server}))
		}
		// A grant that records no build and stands on a plugin was never bound
		// to one, so no upgrade explains it and "after the upgrade" would send
		// its owner looking for one that did not happen. It reads `built in
		// (replaced)` on the roster, which is the only clue it leaves.
		if unbound {
			hint += "; a grant marked `built in (replaced)` was issued with no plugin build to bind to " +
				"— by an answer to a parked call on an rta that recorded none, or before the plugin was " +
				"installed — so no upgrade explains it, and issuing it again is the same fix"
		}
		out = append(out, view.Error{
			Code: "grant.artifact.replaced",
			Message: fmt.Sprintf("%s on a plugin that has been replaced%s since, and %s nothing now: %s",
				format.Count(n, "grant"+on+" was issued", "grants"+on+" were issued"), there,
				format.Plural(n, "authorizes", "authorize"), strings.Join(replaced, ", ")),
			Hint:     hint,
			Advisory: true,
		})
	}
	if n := len(waits); n > 0 {
		out = append(out, view.Error{
			Code: "grant.artifact.refused",
			Message: fmt.Sprintf("%s on a plugin that has been replaced since, and %s nothing now: %s",
				format.Count(n, "grant was issued", "grants were issued"),
				format.Plural(n, "authorizes", "authorize"), strings.Join(waits, ", ")),
			Hint:     core.RefusedFix(n),
			Advisory: true,
		})
	}
	if n := len(gone); n > 0 {
		hint := "`rta plugin list` says which plugins load; once it does, a grant issued against " +
			"another build of it has to be issued again"
		if server != "" {
			hint = "`rta plugin list` on " + server + " says which plugins load there; once it does, a grant " +
				"issued against another build of it has to be issued again"
		}
		out = append(out, view.Error{
			Code: "grant.artifact.gone",
			Message: fmt.Sprintf("%s a plugin rta does not load%s now, and %s nothing: %s",
				format.Count(n, "grant"+on+" names", "grants"+on+" name"), there,
				format.Plural(n, "authorizes", "authorize"), strings.Join(gone, ", ")),
			Hint:     hint,
			Advisory: true,
		})
	}
	// Said once for the roster rather than per row: it is the server that
	// sent no verdict, not any grant that has none.
	if unknown > 0 {
		out = append(out, view.Error{
			Code: "grant.artifact.unknown",
			Message: fmt.Sprintf("%s does not say whether the plugin build each grant is bound to still "+
				"answers there, so the Artifact column cannot say either", server),
			Hint: "a server on a build of rta older than that verdict sends none — `" +
				sf.Call("operator.status", plugin.Arg{Name: "server", Value: server}) + "` says which it runs",
			Advisory: true,
		})
	}
	return out
}

// remoteStates is the server's verdict on each of gl's grants, and
// ArtifactUnknown for every one when there is none to read: a server older
// than the verdict sends none, and a list that is not the roster's length
// cannot say which verdict is whose.
func remoteStates(gl operatorid.GrantList) []core.ArtifactState {
	if len(gl.Artifacts) == len(gl.Grants) {
		return gl.Artifacts
	}
	states := make([]core.ArtifactState, len(gl.Grants))
	for i := range states {
		states[i] = core.ArtifactUnknown
	}
	return states
}

// suppressedNote accounts for grants the ceiling is holding back, so that
// "where did my grant go" has an answer on the screen where it is asked.
//
// The files are named after a dash when there are files to name, and the
// sentence ends at "policy" when there are none: it ended at a dash with
// nothing after it, which reads as a name the screen lost.
func suppressedNote(sf plugin.Surface, n int) string {
	return fmt.Sprintf("\n\n%s suppressed by your team's policy%s\n%s not deleted: relaxing the policy brings %s back, and %s says what it forbids.",
		format.Count(n, "grant on disk is", "grants on disk are"), policyWhere(),
		format.Plural(n, "It is", "They are"), format.Plural(n, "it", "them"), sf.CapabilityName("audit.doctor"))
}

// suppressedWarning is suppressedNote beside the rows, coded: the roster is
// one table whatever a ceiling is holding back, and a table that shows fewer
// grants than are on disk says so under itself rather than in a section a
// script reading the rows would have to know to look for. Advisory: the rows
// are all there, it is the ones that are not rows it accounts for.
func suppressedWarning(sf plugin.Surface, n int) view.Error {
	return view.Error{
		Code: "grant.policy.suppressed",
		Message: fmt.Sprintf("%s suppressed by your team's policy%s",
			format.Count(n, "grant on disk is", "grants on disk are"), policyWhere()),
		Hint: fmt.Sprintf("%s not deleted: relaxing the policy brings %s back, and %s says what it forbids",
			format.Plural(n, "it is", "they are"), format.Plural(n, "it", "them"), sf.CapabilityName("audit.doctor")),
		Advisory: true,
	}
}

// policyWhere names the policy files after a dash, or nothing when none is
// known.
func policyWhere() string {
	if c, verr := core.Ceiling(); verr == nil && c.Where() != "" {
		return " — " + c.Where()
	}
	return ""
}

// budgetLeft is the one cell that answers "how much of this is left", across
// both kinds of budget a grant can carry.
//
// One column rather than two: a grant almost never carries both, and a table
// with an "unlimited" in every row of a column nobody uses is a table people
// stop reading across. When it does carry both, they are separated by a
// comma and the reader can see which bites first.
func budgetLeft(g core.Grant, now time.Time) string {
	var parts []string
	if g.MaxUses > 0 {
		parts = append(parts, fmt.Sprintf("%d of %s", g.MaxUses-g.Uses, format.CountOf(g.MaxUses, "use")))
	}
	if room, next, limited := g.RateRoom(now); limited {
		switch {
		case room > 0:
			parts = append(parts, fmt.Sprintf("%d of %d per %s", room, g.RateMax, g.RateWindow))
		case next.IsZero():
			parts = append(parts, "paced, and the window will not parse")
		default:
			parts = append(parts, fmt.Sprintf("paced out, %s to go",
				time.Until(next).Truncate(time.Second)))
		}
	}
	if len(parts) == 0 {
		return unlimited
	}
	return strings.Join(parts, ", ")
}

// unlimited is budgetLeft's word for a grant that counts neither its uses nor their pace.
const unlimited = "unlimited"

// HumanOnly for the same reason as grant.allow, the other direction: an
// agent that could erase grants could silently take back its own
// restriction, or somebody else's mid-task — and the operator's `grant list`
// is supposed to be a reliable record of what they decided, not something an
// agent can rewrite. Consent state belongs to the person at the terminal in
// both directions, not to whoever is currently being granted or denied.
func runRevoke(ctx context.Context, req plugin.Request, catalog func() []plugin.Capability) (view.View, error) {
	// One spec for both paths, so a selector cannot be read here and left
	// off the envelope: --role once was, and the server, matching on the
	// selectors it was sent, took back every grant the agent held.
	spec := operatorid.RevokeSpec{
		All:    req.Bool("all"),
		Target: core.Normalize(req.String("target")),
		// As given (givenRecord): the grant taken back is the one on the
		// record named, byte for byte, as the gate reads it.
		Scope:   req.String("scope"),
		Profile: strings.TrimSpace(req.String("profile")),
		Agent:   strings.TrimSpace(req.String("agent")),
		Role:    strings.TrimSpace(req.String("role")),
		Exact:   req.Bool("exact"),
		DryRun:  req.DryRun,
	}
	if verr := givenRecord(req.Surface(), spec.Scope); verr != nil {
		return nil, verr
	}
	if verr := revokeSelector(spec).check(req.Surface()); verr != nil {
		return nil, verr
	}
	server := strings.TrimSpace(req.String("server"))
	if !spec.All && spec.Target == "" && spec.Profile == "" && spec.Agent == "" && spec.Role == "" {
		sf := req.Surface()
		list := sf.CapabilityName("grant.list") + " shows what is currently allowed"
		if server != "" {
			list = "`" + sf.Call("grant.list", plugin.Arg{Name: "server", Value: server}) +
				"` shows what is currently allowed there"
		}
		return nil, view.Errorf("grant.notarget", "name a capability, or give %s", sf.InputName("all")).
			WithHint(list)
	}
	if server != "" {
		return remoteRevoke(ctx, req, server, spec)
	}
	// The matching rules and the locked-snapshot discipline live in
	// revokeOutcome, shared with the operator channel's revoke verb; the
	// sentences live in revokeBody, shared with the remote flow's rendering.
	out, gone, left, verr := revokeDetailed(spec, !req.DryRun, "")
	if verr != nil {
		return nil, verr
	}
	if verr := unknownRevokeTarget(req.Surface(), nil, catalog, spec, out, ""); verr != nil {
		return nil, verr
	}
	bundle := ""
	if !req.DryRun {
		bundle = issuedAsABundle(req.Surface(), catalog, gone)
	}
	body := revokeBody(req.Surface(), spec, "", out, gone, bundle, req.DryRun)
	if out.Revoked == 0 && !out.NoneActive && out.Still == nil {
		lines := missed(req.Surface(), spec, left)
		if req.Surface() != plugin.SurfaceTUI {
			return view.Text{Body: strings.Join(append([]string{body}, lines...), "\n")}, nil
		}
		// The bar holds a line, and an answer that warns is opened as a page.
		answer := view.Text{Body: body}
		for _, line := range lines {
			answer.Warnings = append(answer.Warnings, view.Error{Code: "grant.note", Message: line, Advisory: true})
		}
		return answer, nil
	}
	if spec.Role != "" && !req.DryRun {
		body += "\n" + stillStanding(req.Surface(), spec.Agent)
	}
	if !req.DryRun && (out.Revoked > 0 || out.NoneActive) {
		if running := stillConnected(req.Surface()); running != "" {
			body += "\n" + running
		}
	}
	return view.Text{Body: body}, nil
}

// stillStanding is what a revoked role leaves for its agent, computed
// rather than asserted: a role line that had replaced a hand-issued grant
// took that grant with it when the role went, and a sentence claiming
// hand grants survive would be false exactly then.
func stillStanding(sf plugin.Surface, agent string) string {
	grants, verr := core.Load()
	if verr != nil {
		return ""
	}
	var names []string
	for _, g := range grants {
		if agent != "" && g.Agent != agent {
			continue
		}
		names = append(names, g.Named())
	}
	who := ""
	if agent != "" {
		who = " for " + agent
	}
	if len(names) == 0 {
		return "nothing else stands" + who
	}
	return fmt.Sprintf("still standing%s: %s (%s)", who, strings.Join(names, ", "), sf.CapabilityName("grant.list"))
}

// originLabel is how a grant says where it came from.
//
// An em dash for a grant sealed before the field existed, and never the word
// "command": unknown and unattended are different facts, and a display that
// conflated them would accuse an old grant of something it did not do.
func originLabel(g core.Grant) string {
	switch g.From {
	case core.FromForm:
		return "form"
	case core.FromTerminal:
		return "terminal"
	case core.FromCommand:
		return "command"
	}
	// A remote operator's grant carries its issuer: "operator:tobi" is the
	// attribution the roster promised, shown whole because on a
	// multi-operator server *which* operator is the point of the column.
	if strings.HasPrefix(g.From, core.FromOperatorPrefix) {
		return g.From
	}
	return "—"
}
