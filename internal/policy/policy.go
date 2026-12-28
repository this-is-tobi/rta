// Package policy is the ceiling: what a team says no grant on this machine
// may exceed, in a file they can commit to the repository they already share.
//
// # Why this is shareable when the grant file is not
//
// A grant is consent — a first-person, time-boxed act by a person at a
// terminal — so a shared grant file would mean one person's
// consent authorizing another person's agent, on another machine, against
// another set of credentials. That is not a sharing feature; it is the
// removal of the control. The grant file is also sealed with a machine-local
// key, so sharing one means dropping the seal or sharing the key.
//
// A ceiling has the opposite shape, and one property is the whole argument:
// **it can only subtract authority.** A grant file has to be trusted because
// a forged line *adds* permission. Nothing here can add anything — the worst
// a hostile edit achieves is that rta refuses more than it should, which is
// loud, local and recoverable. So this file needs no seal, no key
// distribution and no trust in its transport, and several of them intersect
// rather than override: on every axis the strictest wins.
//
// # It is advice to a machine, not a control over one
//
// The operator owns the machine and the binary. A ceiling they can delete is
// a ceiling they can escape, and saying so is the point rather than a
// caveat. The alternative is a feature that presents as enforcement and is
// not, and a bound that reports itself without being enforced is worse than
// no bound at all.
//
// What this defends against is the 3am "allow everything for twenty-four
// hours so it stops failing", which is the failure teams actually have and
// the one just-in-time consent was written against from the other direction.
package policy

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/yamlguard"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// RepoFile is the name looked for on the way up from the working directory.
// Dotted and rta-named, so a repository holding one is obviously holding one.
const RepoFile = ".rta-policy.yaml"

// maxPolicyFile bounds one policy file. Sized as "larger than anything a
// person writes by hand" rather than as small as possible: the point is to
// refuse a file that is evidence of something other than a policy.
const maxPolicyFile = 256 << 10

// maxWalk bounds the climb toward the filesystem root. A path deeper than
// this is not a repository checkout, and an unbounded loop over a path is
// worth refusing to write even where the loop would terminate anyway.
const maxWalk = 64

// Ceiling is what no grant may exceed. Every field narrows; none widens, and
// there is deliberately no field that could.
type Ceiling struct {
	// MaxTTL caps how long any grant may stand, under grant.MaxTTL rather
	// than over it: this can only bring the day down.
	MaxTTL time.Duration `yaml:"-"`
	// RawTTL is what the file said, kept for the refusal to quote back.
	RawTTL string `yaml:"max-ttl,omitempty"`
	// Never lists targets — capability IDs or plugin names — that may not be
	// granted at all. `pg.dump` on a team that has decided a whole-database
	// dump is never an agent's business.
	Never []string `yaml:"never,omitempty"`
	// NeverProfile lists connections no grant may name. The blunt instrument
	// for "agents do not touch production", and blunt is the point.
	NeverProfile []string `yaml:"never-profile,omitempty"`
	// RequireScope lists targets that may only be granted against a named
	// record. This is the "every secret at once" grant, refused: `kv.get`
	// with no scope authorizes the whole store, which is exactly the pressure
	// folder scopes exist to relieve.
	RequireScope []string `yaml:"require-scope,omitempty"`
	// RequireRepo says a repository policy must have been found, and is the
	// answer to the one attack the subtract-only property does not cover.
	//
	// Every other axis here defends against a hostile *edit*, which can only
	// ever remove authority. None of them defends against the file not being
	// there — and the failure modes are inverted, which is what makes it worth
	// a mechanism. Corrupt .rta-policy.yaml and every grant load fails loudly.
	// Delete it, or replace its contents with `{}`, and rta runs with no
	// ceiling and says nothing, because a machine whose policy vanished is
	// indistinguishable from a machine that never had one.
	//
	// A file cannot close that on its own: a repository policy demanding a
	// repository policy is deleted along with the demand. So this is honoured
	// only from the operator's own policy file and from RTA_POLICY — sources
	// that live outside the repository and survive a bad merge, a branch that
	// never carried the file, a `git clean`, and a client that launched rta
	// from somewhere else entirely.
	//
	// It only ever causes more refusals, so it keeps the property that makes
	// the rest of this package safe.
	RequireRepo bool `yaml:"require-repo-policy,omitempty"`
	// RawRoles is the file's `roles:` block; Roles is the same list with
	// each role naming its file, which is what a session shows before it
	// issues one. Not a ceiling axis and not an allow key: a role grants
	// nothing by being here. It names what a person may issue with one
	// word, after seeing the list, under the ceiling this same file sets —
	// and internal/role refuses a name two files both define rather than
	// letting either win.
	RawRoles map[string]config.Role `yaml:"roles,omitempty"`
	Roles    []NamedRole            `yaml:"-"`
	// From names the files this ceiling was assembled from, nearest first, so
	// a refusal can say which one to go and edit.
	From []string `yaml:"-"`
	// Repo names the repository policy files the walk up from the working
	// directory found, nearest first: From's share that came from the walk.
	// Distinct from From because the operator's own file and RTA_POLICY's are
	// sources too, and neither is the one RequireRepo is asking about.
	//
	// A list rather than whether one was found, because a report naming the
	// repository's policy needs the files: `rta policy show` printed From on
	// its "repository policy" row, and so named the operator's own file there
	// as well as on the row below it that is about that file.
	Repo []string `yaml:"-"`
	// SearchedFrom is the directory the walk started in, so a report can say
	// where rta looked rather than only that it found nothing. For an MCP
	// server this is whatever directory the client launched it from, which is
	// the fact most likely to be surprising.
	SearchedFrom string `yaml:"-"`
}

// Empty reports whether this ceiling constrains nothing, which is the answer
// on a machine with no policy file — and the answer that must leave every
// existing behaviour exactly as it was.
// respelled are the keys a policy file once spelled in camelCase, by their
// spelling now: every key rta reads is kebab-case. Wording only — a file still
// stating one is refused like any key nothing reads, since the bound it carried
// would otherwise be gone — and deleted once nobody holds the old spelling.
var respelled = map[string]string{
	"maxTTL": "max-ttl", "neverProfile": "never-profile", "requireScope": "require-scope",
	"requireRepoPolicy": "require-repo-policy",
}

// maxNamed is how much of what a policy file names a refusal repeats. It answers
// every gated call made below the file, and a cloned repository chooses how long
// the name is. No role has a longer one.
const maxNamed = 64

// unknownKey refuses a policy file stating key, which no policy reads, naming
// the spelling it has now or the key it was likely meant as.
//
// **A respelled key is a team's to change together.** The policy file is the
// one settings file a team commits, and an rta that reads one spelling refuses
// the other, so the hint says so rather than letting one member's upgrade read
// as the file breaking.
func unknownKey(path, key string) *view.Error {
	refusal := view.Errorf("policy.unknownkey", "%s: %q is not a key a policy file has", path, format.Clip(key, maxNamed))
	if now, ok := respelled[key]; ok {
		return refusal.WithHint("`" + key + "` is spelled `" + now + "` now, like every key rta reads; a team that " +
			"shares this file upgrades rta together, since an rta that reads one spelling refuses the other")
	}
	hint := "max-ttl, never, never-profile, require-scope, require-repo-policy, roles — a key rta does not read " +
		"would be a bound that is not there"
	if guess := near.Word(key, slices.Sorted(maps.Keys(policyKeys))); guess != "" {
		hint = "did you mean `" + guess + "`? " + hint
	}
	return refusal.WithHint(hint)
}

// policyKeys is every top-level key a policy file may carry.
var policyKeys = map[string]bool{
	"max-ttl": true, "never": true, "never-profile": true, "require-scope": true,
	"require-repo-policy": true, "roles": true,
}

// NamedRole is one role and the file it came from. Team says the file was
// found by the walk up from the working directory — a repository's, which
// somebody other than the operator may have edited. A file the operator
// named with RTA_POLICY, and their own beside the config, are theirs.
type NamedRole struct {
	Name string
	Role config.Role
	From string
	Team bool
}

func (c Ceiling) Empty() bool {
	return c.MaxTTL == 0 && len(c.Never) == 0 &&
		len(c.NeverProfile) == 0 && len(c.RequireScope) == 0 && !c.RequireRepo
}

// Where names the policy files in force, for a message that has to send
// somebody to the right file.
func (c Ceiling) Where() string {
	if len(c.From) == 0 {
		return ""
	}
	return strings.Join(c.From, ", ")
}

// Forbids reports why this ceiling refuses a grant of target on scope through
// profile, or "" if it does not.
//
// The sentence is the return value because every caller needs it: refusing at
// `grant allow` is only useful if it says which rule and which file, and the
// consequence of that is that a ceiling which applies must say so out loud —
// a silent clamp teaches people to distrust the number they typed.
func (c Ceiling) Forbids(target, scope, profile string) string {
	for _, t := range c.Never {
		// A namespace in the file covers every capability in it, the same
		// widening a grant target already has: "pg" in `never` means no
		// grant on pg at all, not a grant on something literally named pg.
		// The reverse containment matters just as much: a namespace grant
		// like "pg" reaches "pg.dump" too, so a `never: [pg.dump]` entry
		// must forbid the namespace grant that would authorize it, or the
		// ceiling is bypassable by asking for the whole plugin instead of
		// the one capability it named.
		if t == target || t == plugin.Namespace(target) || plugin.Namespace(t) == target {
			return fmt.Sprintf("%q is not grantable here", t)
		}
	}
	if profile != "" {
		for _, p := range c.NeverProfile {
			// A ceiling naming an environment covers every instance inside
			// it: `never-profile: [prod]` must forbid `prod/analytics`, or
			// the ceiling is bypassable by one slash. The exact match stays
			// first so a ceiling may also name a single instance.
			if p == profile || p == config.RefName(profile) {
				return fmt.Sprintf("no grant may name the %q connection", p)
			}
		}
	}
	if scope == "" {
		for _, t := range c.RequireScope {
			// Same containment in both directions as Never above: a
			// namespace grant on "kv" reaches "kv.get", so
			// `require-scope: [kv.get]` must forbid the unscoped namespace
			// grant too, not only an unscoped "kv.get" grant.
			if t == target || t == plugin.Namespace(target) || plugin.Namespace(t) == target {
				return fmt.Sprintf("a grant on %q must name a record", t)
			}
		}
	}
	return ""
}

// ForbidsEveryGrant reports whether this ceiling refuses every grant that would cover a
// call to c, so that nobody can let an agent make one. refs are the connections a call to
// it may name, spelled as a grant names them (staging, staging/analytics), and none for a
// capability whose calls name none.
//
// Asked of the capability and not of its plugin too, because Forbids refuses a grant on
// the plugin wherever it refuses the one on the capability. And asked with a record where
// c takes one, which is the only grant require-scope leaves: the name of the input stands
// for any value of it, and a capability that has none cannot be given a grant that names
// one, so require-scope on it is as much a refusal as never.
func (c Ceiling) ForbidsEveryGrant(capability plugin.Capability, refs []string) bool {
	if len(refs) == 0 {
		refs = []string{""}
	}
	return !slices.ContainsFunc(refs, func(ref string) bool {
		return c.Forbids(capability.ID, capability.Scope, ref) == ""
	})
}

// Load assembles the ceiling in force for the working directory.
//
// **Every file found intersects; none overrides.** A monorepo whose root says
// 15m and whose subdirectory says 5m gets 5m, because a subdirectory may
// tighten and must not loosen — which is the same rule as everything else
// here and needs no separate mechanism.
//
// Three sources, all optional:
//
//   - RTA_POLICY, an explicit path. Unlike the others it must exist: naming a
//     file that is not there is a mistake somebody made, not a machine
//     without a policy, and quietly running with no ceiling is the failure
//     mode this whole package is written against.
//   - the operator's own, beside their config.
//   - .rta-policy.yaml on the way up from the working directory, which is the
//     one a team commits.
//
// Walking up from an arbitrary directory is safe *because* of the subtract-only
// property: the worst a file planted somewhere can do is make rta refuse more
// than the operator wanted, which is loud and immediate. rta already reads
// ./.rta.yaml as a config fallback — and nothing in such a file is honoured
// now, so this walk-up is the larger of the two surfaces rather than the
// smaller. What keeps it safe is the subtract-only property above, not a
// comparison to a fallback that has since been closed.
func Load() (Ceiling, *view.Error) {
	var found []Ceiling
	// requireRepo is collected only from the two sources outside the
	// repository. A repository file asking for a repository file is deleted
	// along with its own demand, so honouring it there would be a check that
	// passes exactly when it is not needed.
	requireRepo := false

	if explicit := strings.TrimSpace(os.Getenv("RTA_POLICY")); explicit != "" {
		c, verr := read(explicit, true)
		if verr != nil {
			return Ceiling{}, verr
		}
		requireRepo = requireRepo || c.RequireRepo
		found = append(found, c)
	}

	var repo []string
	repoConstrains := false
	start, err := os.Getwd()
	if err == nil {
		dir := start
		for range maxWalk {
			candidate := filepath.Join(dir, RepoFile)
			// The name and not what it leads to: a link to a policy that was moved
			// is one that went missing, which read refuses.
			if _, err := os.Lstat(candidate); err == nil {
				c, verr := read(candidate, false)
				if verr != nil {
					return Ceiling{}, verr
				}
				repo = append(repo, candidate)
				for i := range c.Roles {
					c.Roles[i].Team = true
				}
				// Presence is not the same as a ceiling. A file holding `{}`
				// parses, is found, and constrains nothing — so checking only
				// that something is there would make the quietest edit the
				// most effective one, which is the shape of the problem this
				// whole mechanism exists to fix.
				repoConstrains = repoConstrains || !c.Empty()
				found = append(found, c)
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}

	if own := OperatorPath(); own != "" {
		c, verr := read(own, false)
		if verr != nil {
			return Ceiling{}, verr
		}
		requireRepo = requireRepo || c.RequireRepo
		found = append(found, c)
	}

	out := intersect(found)
	// **The one place the requirement is decided.** The assignment rather than
	// the intersect is deliberate: requireRepo was collected only inside the
	// two branches reading sources outside the repository, so a
	// .rta-policy.yaml setting the key cannot satisfy its own demand. Folding
	// it in through intersect would let a repository file require itself,
	// which passes in exactly the case this exists to catch — the file being
	// gone.
	out.RequireRepo, out.Repo, out.SearchedFrom = requireRepo, repo, start

	if requireRepo && len(repo) > 0 && !repoConstrains {
		return out, view.Errorf("policy.repo.empty",
			"the %s found from %s constrains nothing, and this machine requires a ceiling",
			RepoFile, start).
			WithHint("a policy file holding no limits is not a ceiling — set max-ttl, never, " +
				"never-profile or require-scope in it, or unset require-repo-policy in your own " +
				"policy file")
	}
	if requireRepo && len(repo) == 0 {
		// Fail closed, and say all three things somebody needs: what was
		// expected, where rta looked, and who asked for it. The last one
		// matters because this refusal appears on a machine whose repository
		// looks fine — the demand lives in a file they may have forgotten
		// setting.
		return out, view.Errorf("policy.repo.missing",
			"no %s found from %s, and this machine requires one", RepoFile, start).
			WithHint("either you are not in the repository you meant to be in — an MCP client " +
				"launches rta from a directory it chooses, not one you do — or the file was " +
				"removed. `rta policy show` says where rta looked; unset require-repo-policy in " +
				"your own policy file if this machine no longer needs one")
	}
	return out, nil
}

// OperatorPath is the operator's own policy file, beside their config.
//
// Derived from the config's own location rather than from os.UserConfigDir
// directly, because RTA_CONFIG moves the config and this used not to follow
// it. On a default install the two are identical; on a portable or managed
// setup they were not, so "beside their config" was false in exactly the
// deployments most likely to be relying on a policy — and require-repo-policy
// set there would have been written to a file rta never reads.
//
// "" where the config is only the working directory's (config.Beside), and not
// where RTA_CONFIG names a file there.
func OperatorPath() string { return config.Beside("policy.yaml") }

// read parses one file. A missing file is an empty ceiling unless the caller
// asked for it by name, or a link stands where it should be.
func read(path string, mustExist bool) (Ceiling, *view.Error) {
	// Capped because the anchor guard below bounds what the bytes *expand*
	// into and nothing bounded the bytes themselves: this file is found by
	// walking up from the working directory, so a cloned repository chooses
	// its size, and Ceiling() re-reads it on every gated call. A ceiling that
	// needs a megabyte is not a ceiling anybody wrote by hand.
	data, err := atomicfile.ReadCapped(path, maxPolicyFile)
	if os.IsNotExist(err) {
		if mustExist {
			return Ceiling{}, view.Errorf("policy.missing",
				"RTA_POLICY names %s, which does not exist", path).
				WithHint("unset RTA_POLICY, or create the file — running with no ceiling " +
					"because a path was wrong is the one outcome this must not have")
		}
		if _, err := os.Lstat(path); err == nil {
			return Ceiling{}, view.Errorf("policy.link.broken",
				"%s is a link, and the policy it leads to is not there", path).
				WithHint("put the policy back where the link leads, or remove the link if this " +
					"machine is to have none: a ceiling that was moved is not one that was lifted")
		}
		return Ceiling{}, nil
	}
	if err != nil {
		return Ceiling{}, view.Errorf("policy.unreadable", "reading %s: %v", path, err)
	}
	return Parse(path, data)
}

// Parse is read's decoding, for a caller that already holds the bytes and
// wants them judged as the gate would judge them: `rta policy init --force`
// says what a file stands for before it replaces it, and a second reading of
// the grammar would drift from this one the first time a key was added. path
// only names the file in what it says.
func Parse(path string, data []byte) (Ceiling, *view.Error) {
	var c Ceiling
	// Before the decode, because the expansion *is* the decode. This file is
	// the most exposed of the three rta parses: Load walks up to 64 parents
	// from the working directory looking for it, which for an MCP server is
	// whatever directory the client launched it from, so a cloned repository
	// ships one and every gated call re-reads it — Ceiling() is deliberately
	// uncached, measured at 7.7µs against a benign file. A hostile one is not
	// bounded by that measurement: 510 bytes of nested aliases aimed at any
	// declared []string field here cost 37.8 seconds and 34.7 GB.
	//
	// The subtract-only argument this package rests on ("the worst a hostile
	// edit achieves is that rta refuses more than it should, which is loud,
	// local and recoverable") is an argument about authority, and it does not
	// reach availability: an OOM kill is not a refusal, it lands on every
	// gated call rather than one, and `rta policy show` — the command the
	// refusal below tells the operator to run — loads the same file and dies
	// the same way.
	//
	// One parse, which both readings below decode from: the text is a stranger's
	// to size, and each parse of it costs what the first one did.
	root, err := yamlguard.Parse(data)
	if err == nil {
		err = yamlguard.NodeToValue(root, &c)
	}
	var raw map[string]any
	if err == nil {
		err = yamlguard.NodeToValue(root, &raw)
	}
	if err != nil {
		return Ceiling{}, view.Errorf("policy.malformed", "%s: %v", path, err).
			WithHint("a policy that cannot be parsed is not a policy — fix it, or " +
				"remove it and say so to whoever shares it")
	}
	// A key nothing claims is refused, not dropped. goccy drops an
	// unrecognised key without a word, and here that is the one failure
	// this package exists to prevent: `nevr:` for `never:` deleted a bound
	// while the file still looked like it constrained — the vanishing
	// ceiling require-repo-policy was written against, arriving by typo. A
	// file with a stray key refuses every gated call until fixed, which is
	// loud, local and recoverable. So does one whose keys could not be read a
	// second time, above: nobody would know what it had dropped.
	for _, key := range slices.Sorted(maps.Keys(raw)) {
		if !policyKeys[key] {
			return Ceiling{}, unknownKey(path, key)
		}
	}
	if c.RawTTL != "" {
		d, err := format.ParseDuration(c.RawTTL)
		if err != nil || d <= 0 {
			return Ceiling{}, view.Errorf("policy.badttl",
				"%s: max-ttl %q is not a duration", path, format.Clip(c.RawTTL, maxNamed)).
				WithHint("15m, 1h, 30s")
		}
		c.MaxTTL = d
	}
	c.From = []string{path}
	for name, r := range c.RawRoles {
		// Which principal receives a list is the one allow-shaped decision
		// a file on this path must not make: the ceiling's whole argument
		// is that an edit here can only subtract, and a role that picked
		// its own agent would be an edit that chooses who gets authority.
		if r.Agent != "" {
			name = format.Clip(name, maxNamed)
			return Ceiling{}, view.Errorf("policy.roleagent", "%s: role %q names an agent, and a policy file may not", path, name).
				WithHint("the agent is the operator's to give — `rta grant issue " + name + " --agent <name>`, or `agent:` on a role in their own config")
		}
		c.Roles = append(c.Roles, NamedRole{Name: name, Role: r, From: path})
	}
	c.RawRoles = nil
	return c, nil
}

// Loosens lists, one sentence per axis, what replacing the ceiling standing
// with next would stop forbidding, and nothing when next forbids all that
// standing does.
//
// **Whatever a command writes in place of a ceiling must pass through this
// first.** The subtract-only property this package rests on is about a
// hostile edit and says nothing about a helpful one: a starter written over a
// team's `never: [pg.dump]` takes a bound out of the file, and nobody asked
// for that. Replacing a ceiling with a looser one is a decision to loosen,
// and a person makes it by editing the file.
//
// Entries are compared as the gate compares them (Forbids): an entry naming a
// plugin covers every capability in it, and one naming a connection covers
// each of its instances, so `pg` kept in place of `pg.dump` loosens nothing
// and `pg.dump` kept in place of `pg` loosens the rest of the plugin.
// require-repo-policy and roles are not compared: the first is honoured only
// from the operator's own file, and a role grants nothing by being written.
func Loosens(standing, next Ceiling) []string {
	var out []string
	if standing.MaxTTL > 0 && (next.MaxTTL == 0 || next.MaxTTL > standing.MaxTTL) {
		to := "no limit"
		if next.MaxTTL > 0 {
			to = format.Duration(next.MaxTTL)
		}
		out = append(out, fmt.Sprintf("max-ttl %s would become %s", format.Duration(standing.MaxTTL), to))
	}
	targetCovers := func(kept, dropped string) bool {
		return kept == dropped || kept == plugin.Namespace(dropped)
	}
	profileCovers := func(kept, dropped string) bool {
		return kept == dropped || kept == config.RefName(dropped)
	}
	for _, axis := range []struct {
		name, consequence string
		standing, next    []string
		covers            func(kept, dropped string) bool
	}{
		{"never", "would be grantable", standing.Never, next.Never, targetCovers},
		{"never-profile", "could be named by a grant", standing.NeverProfile, next.NeverProfile, profileCovers},
		{"require-scope", "could be granted without naming a record", standing.RequireScope, next.RequireScope, targetCovers},
	} {
		var dropped []string
		for _, s := range axis.standing {
			if !slices.ContainsFunc(axis.next, func(kept string) bool { return axis.covers(kept, s) }) {
				dropped = append(dropped, s)
			}
		}
		if len(dropped) > 0 {
			out = append(out, fmt.Sprintf("%s: %s %s", axis.name, strings.Join(dropped, ", "), axis.consequence))
		}
	}
	return out
}

// intersect takes the strictest value on every axis.
func intersect(all []Ceiling) Ceiling {
	var out Ceiling
	seen := map[string]bool{}
	for _, c := range all {
		if c.MaxTTL > 0 && (out.MaxTTL == 0 || c.MaxTTL < out.MaxTTL) {
			out.MaxTTL, out.RawTTL = c.MaxTTL, c.RawTTL
		}
		out.Never = append(out.Never, c.Never...)
		out.NeverProfile = append(out.NeverProfile, c.NeverProfile...)
		out.RequireScope = append(out.RequireScope, c.RequireScope...)
		// Roles are collected, not intersected: nothing about them is a
		// bound to take the strictest of.
		out.Roles = append(out.Roles, c.Roles...)
		for _, f := range c.From {
			if !seen[f] {
				seen[f] = true
				out.From = append(out.From, f)
			}
		}
	}
	return out
}
