package audit

import (
	"sort"
	"strings"
)

// Where a vulnerable dependency came from.
//
// The advisory list answers "are we affected". This answers the question that
// arrives half a second later and decides what the rest of the day looks
// like: **did we ask for this, or did something else drag it in** — and if
// something else, what. A package the project names itself is one somebody
// bumps in a minute. A package four levels down is one where the upgrade
// belongs to whoever owns the thing above it, and the choice is between
// waiting, overriding a resolution, or dropping the top-level dependency
// altogether. Those are three different afternoons, and today the report gave
// no way to tell which one you were in.
//
// Everything here is read from what the project already committed. Nothing is
// resolved, no package manager is run, no network is touched — the same rule
// manifest.go states for components, for the same reason.
//
// Three rules keep it honest, and all three are about refusing to invent:
//
//   - **A silent format says nothing, not "no".** Most lockfiles record which
//     dependencies the project asked for; several do not, because the answer
//     lives in the file beside them (package.json, pyproject.toml,
//     composer.json). Where the manifest does not say, this says it does not
//     say. "indirect" printed from a file that never mentioned the
//     distinction is a fact invented in a security report.
//   - **Edges are between copies, and one the file does not state is marked.**
//     A tree that holds qs 6.5.1 for express and 6.11.0 for everything else
//     has two answers to "what pulled qs in", and an edge between names gives
//     both of them for both copies: an advisory on 6.5.1 sent somebody to
//     upgrade a package that never loads it. Most lockfiles state the copy —
//     by its version, by the range that is an entry's own key, or by where
//     Node finds it. poetry.lock and pip-compile's annotations state a
//     package alone, and no range is resolved here to make up for it: with
//     one copy in the file that is the copy, and with several the edge is
//     kept to each of them and marked as not stated (see graph.unsaid).
//   - **Shallow, and separate from the component parsers.** parseComponents
//     and parseGraph read the same bytes and share nothing. A mistake here
//     costs a missing explanation; a mistake there would report the wrong
//     version as vulnerable. Keeping them apart is what makes the second
//     impossible to cause from the first.

// graph is what a project's manifests record about their own structure.
type graph struct {
	// direct and indirect are the packages a manifest placed on one side or
	// the other, by ref. Two sets rather than one boolean map, because a
	// package in neither is a third answer — the format did not say — and the
	// report has to be able to give it.
	direct   map[string]bool
	indirect map[string]bool
	// directAt is the direct set again for the formats that say which
	// *version* the project asked for, keyed "eco/name@version"; pinned names
	// the refs it covers.
	//
	// **Because a name is not enough when a tree holds two copies of it.** A
	// real project asks for `commander: ^15.0.0` and carries 15.0.0, 7.2.0 and
	// 8.3.0 — the last two dragged in by other packages. Keyed on the name,
	// all three were reported as "a direct dependency", so an advisory against
	// 7.2.0 sent somebody to bump a version in a package.json that has nothing
	// to do with that copy. Measured across five real lockfiles: 9 such
	// components in one, 12 in another.
	//
	// The four npm-family formats all state the resolved version of a direct
	// dependency, so this is exactness rather than a workaround. Where a
	// format does not, pinned is empty for that ref and the name-keyed answer
	// stands — with relation refusing to claim anything when the name is
	// ambiguous.
	directAt map[string]bool
	pinned   map[string]bool
	// requires maps a copy to the copies it requires, each keyed as at keys
	// it: by ref and version, or by ref alone where the file records no
	// version for it.
	requires map[string][]string
	// unsaid holds the edges of requires whose file names the package and not
	// the copy, in a tree that holds several: one of them is what is required,
	// and which one is not written down.
	unsaid map[edge]bool
	// count is how many edges requires holds.
	//
	// Kept rather than computed, and that is a correctness matter and not a
	// tidiness one: the bound below is checked on every insert, and computing
	// it by walking the whole map made construction quadratic in the number of
	// edges. Measured at 0.4 s for 25,000 edges, 1.6 s for 50,000 and 6.1 s
	// for 100,000 — a clean 4× per doubling — so the *bound itself* permitted
	// around twenty-five seconds of pure map-walking on the happy path of a
	// large pnpm monorepo, before any network call.
	count int
	// truncated records that a manifest was larger than maxEdges and the rest
	// of its structure was not read. Reported, never silent: a chain that
	// stops early because a bound was hit reads exactly like a chain that
	// stops early because it reached the top.
	truncated bool
	// up holds requires read the other way, once somebody has asked for it.
	// See upward.
	up *upward
	// wide holds, for a package whose list outgrew wideList, the set of what
	// it requires, so require can refuse a duplicate without a scan.
	wide map[string]map[string]bool
}

// edge is one copy requiring another.
type edge struct{ from, to string }

// upward is what requires a copy, each list sorted: the index every walk
// from a vulnerable package up to the project reads.
//
// Built on demand rather than kept alongside: it is only ever wanted for the
// handful of packages that turned out to be vulnerable, and building it for
// a clean project would be the largest thing this plugin did on the happy
// path. But built once, behind a pointer every copy of the graph shares, and
// sorted once: it used to be rebuilt by every via() call — two per affected
// package — and each list copied and sorted again every time the walk
// reached its package. A lockfile naming a few hundred known-vulnerable
// versions beside one package required from a hundred thousand places paid
// for that hub's list hundreds of times over, which is the file's author
// choosing what a report costs.
//
// It also keeps the work every walk has done between them, against
// maxWalkAll: see walksCut.
type upward struct {
	parents map[string][]string
	walked  int
	cut     bool
}

// walksCut reports that the walks over this graph spent maxWalkAll, and the
// ones after that traced nothing.
func (g graph) walksCut() bool { return g.up != nil && g.up.cut }

// requiredBy returns the upward index, building it on first use.
func (g graph) requiredBy() map[string][]string {
	if g.up != nil && g.up.parents != nil {
		return g.up.parents
	}
	parents := map[string][]string{}
	for from, to := range g.requires {
		for _, t := range to {
			parents[t] = append(parents[t], from)
		}
	}
	// Sorted, so the same lockfile explains itself the same way twice.
	for _, ps := range parents {
		sort.Strings(ps)
	}
	if g.up != nil {
		g.up.parents = parents
	}
	return parents
}

// maxEdges bounds one run's structure. A pnpm monorepo lockfile can carry
// tens of thousands of packages; the edges are the largest thing this plugin
// holds in memory and the only one that grows with somebody else's tree
// rather than with their project. Twenty times the largest real lockfile
// measured, and a bound that is announced when it fires.
const maxEdges = 200000

// ref names a package inside its ecosystem. Versionless, since a manifest's
// direct set can be, and ecosystem-qualified because a monorepo holds `redis`
// on npm and `redis` on PyPI and they are not the same package. at names one
// copy of it.
func ref(ecosystem, name string) string {
	if ecosystem == "PyPI" {
		name = normalizePyPI(name)
	}
	return ecosystem + "/" + name
}

// normalizePyPI applies PEP 503's rule: names compare case-insensitively with
// runs of `-`, `_` and `.` all equal to a single `-`.
//
// Needed because the formats spell the same package two ways in one file.
// poetry.lock writes `name = "jinja2"` in the record and `Jinja2 = ">=3.1.2"`
// in the [package.dependencies] table three lines down; pip-compile writes
// `# via Flask`. Without this an edge points at a package that is right there
// under a different spelling, and the chain silently stops one step short.
func normalizePyPI(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	dash := false
	for _, r := range strings.ToLower(name) {
		if r == '-' || r == '_' || r == '.' {
			dash = true
			continue
		}
		if dash && b.Len() > 0 {
			b.WriteByte('-')
		}
		dash = false
		b.WriteRune(r)
	}
	return b.String()
}

// refName is ref's inverse for display: the part a person recognises.
func refName(r string) string {
	if _, name, ok := strings.Cut(r, "/"); ok {
		return name
	}
	return r
}

func newGraph() graph {
	return graph{
		direct:   map[string]bool{},
		indirect: map[string]bool{},
		directAt: map[string]bool{},
		pinned:   map[string]bool{},
		requires: map[string][]string{},
		unsaid:   map[edge]bool{},
		up:       &upward{},
	}
}

// at keys a package's ref together with the version installed, or the ref
// alone where the file records no version: that is a copy nothing else is
// known about, and no component of the inventory answers to it.
//
// Divided by a byte that is in no name and no version rather than by the @
// people write, which a scoped name starts with.
func at(r, version string) string {
	if version == "" {
		return r
	}
	return r + "\x00" + version
}

// copyOf is at's inverse.
func copyOf(node string) (r, version string) {
	r, version, _ = strings.Cut(node, "\x00")
	return r, version
}

// copies is every copy one manifest holds, by the package's ref: what decides
// which copy an edge means when the file names the package alone.
//
// Each manifest's own, and never the inventory's. Two projects under one scan
// share no node_modules, and an edge the first project's file leaves open is
// not an edge to a copy only the second one has.
type copies struct {
	of   map[string][]string
	seen map[string]bool
}

func newCopies() copies { return copies{of: map[string][]string{}, seen: map[string]bool{}} }

// add records that the manifest holds this version of r, and returns its key.
func (c copies) add(r, version string) string {
	node := at(r, version)
	if !c.seen[node] {
		c.seen[node] = true
		c.of[r] = append(c.of[r], node)
	}
	return node
}

// named returns the copies a manifest can mean by r and version, which is ""
// where it gives none: the one it names, or every one it holds. A package it
// holds no copy of is returned as the bare name it was given.
func (c copies) named(r, version string) []string {
	if version != "" {
		return []string{at(r, version)}
	}
	if held := c.of[r]; len(held) > 0 {
		return held
	}
	return []string{r}
}

// pin records that the project asked for this exact version of this package.
func (g *graph) pin(r, version string) {
	g.direct[r] = true
	g.pinned[r] = true
	if version != "" {
		g.directAt[at(r, version)] = true
	}
}

// asked collects, per package, the versions this project's own manifests
// resolved their declarations to — and whether any declaration could not be
// located at all.
//
// **A pin is a claim about every copy of a name, so it may only be made from a
// complete answer.** relation reads `pinned[r]` as "this file said which copy
// the project asked for", and answers relIndirect for every other copy on the
// strength of it. That is only true if every declaration of the name was
// found: in a workspace repository two packages declare `commander` at
// incompatible ranges, one copy is hoisted to the top and the other is nested
// beside the workspace that asked for it, and pinning only the hoisted one
// made the report say "indirect" about a dependency named in the package.json
// two directories down. Where a declaration cannot be attributed, the name
// stays unpinned and falls back to the name-keyed answer, which relation
// already withholds when the inventory holds more than one copy.
type asked struct {
	versions map[string][]string
	partial  map[string]bool
}

func newAsked() asked {
	return asked{versions: map[string][]string{}, partial: map[string]bool{}}
}

// found records that a declaration of r resolved to this version.
func (a asked) found(r, version string) {
	a.versions[r] = append(a.versions[r], version)
}

// missing records a declaration of r that no installed entry answers, which
// disqualifies the name from being pinned at all.
func (a asked) missing(r string) { a.partial[r] = true }

// among records a declaration of r by its name and the version the file gives
// it, which is "" where the file gives none: answered then by the only copy
// the file holds, and by nothing when it holds several.
func (a asked) among(held copies, r, version string) {
	if meant := held.named(r, version); len(meant) == 1 {
		_, version = copyOf(meant[0])
	}
	if version == "" {
		a.missing(r)
		return
	}
	a.found(r, version)
}

// apply promotes the complete answers to pins and leaves the rest name-keyed.
func (a asked) apply(g *graph) {
	for r, versions := range a.versions {
		if a.partial[r] {
			continue
		}
		for _, v := range versions {
			g.pin(r, v)
		}
	}
}

// edges counts what this graph holds, for the bound.
func (g graph) edges() int { return g.count }

// merge folds another manifest's structure in.
//
// Union, deliberately, and the direct set wins a disagreement: in a monorepo
// a package can be a workspace's own dependency and another workspace's
// transitive one, and "somebody here asked for this by name" is the answer
// that changes what you do about it.
func (g *graph) merge(o graph) {
	if g.requires == nil {
		*g = newGraph()
	}
	// **A pin only speaks for a package when every manifest that called it
	// direct said which version.** Two projects under one scan, one with a
	// package-lock.json (which states the resolved version) and one with a
	// composer.json or a yarn v1 lockfile (which does not), both depending on
	// the same package: unioning the pins let the first project's pin answer
	// relIndirect about the second project's copy — a version-exact statement
	// neither file made. Computed from each side's own pre-merge state, so it
	// does not matter which manifest was read first.
	loose := map[string]bool{}
	for _, side := range []graph{*g, o} {
		for r := range side.direct {
			if !side.pinned[r] {
				loose[r] = true
			}
		}
	}
	for r := range loose {
		delete(g.pinned, r)
	}
	for r := range o.direct {
		g.direct[r] = true
	}
	for r := range o.indirect {
		g.indirect[r] = true
	}
	for r := range o.directAt {
		g.directAt[r] = true
	}
	for r := range o.pinned {
		if !loose[r] {
			g.pinned[r] = true
		}
	}
	for from, to := range o.requires {
		for _, t := range to {
			if o.unsaid[edge{from, t}] {
				g.mayRequire(from, t)
			} else {
				g.require(from, t)
			}
		}
	}
	g.truncated = g.truncated || o.truncated
}

// Relations a component can stand in to the project.
const (
	relDirect   = "direct"
	relIndirect = "indirect"
	// relUnstated is the empty string so that "the format did not say" is the
	// zero value, and a caller that forgets to handle it renders nothing
	// rather than rendering a guess.
	relUnstated = ""
)

// relation reports whether the project asked for this package.
//
// ambiguous names the refs this project holds more than one version of, which
// the graph cannot know on its own — it is a fact about the inventory. For
// those, a name-keyed direct set says nothing this function may repeat: the
// project asked for *a* commander and this is one of three, and which one is
// not something the file records. A format that pinned the version answers
// exactly and never reaches that case.
func (g graph) relation(c component, ambiguous map[string]bool) string {
	return g.relationAt(at(ref(c.ecosystem, c.name), c.version), ambiguous)
}

// relationAt is relation for a copy by its key.
func (g graph) relationAt(node string, ambiguous map[string]bool) string {
	r, version := copyOf(node)
	if g.pinned[r] && version != "" {
		if g.directAt[node] {
			return relDirect
		}
		// Pinned to a different version: this copy is something else's, and
		// the file said so. Indirect is a statement here, not an inference.
		return relIndirect
	}
	switch {
	case g.direct[r]:
		if ambiguous[r] {
			return relUnstated
		}
		return relDirect
	case g.indirect[r]:
		return relIndirect
	}
	return relUnstated
}

// via returns the chains that lead to target, a copy by its key, shortest
// first: each chain runs from a copy the project asked for down to target,
// keyed at every step.
//
// Breadth-first upwards from the target, so the shortest explanation — the
// one somebody can act on soonest — is the one reported. A chain never
// revisits a package it already contains: dependency cycles are ordinary in
// npm and Cargo graphs, and a walk that did not say so would not terminate.
//
// maxChains bounds the answer because a widely-used utility is reached from
// forty places and a report that lists all forty has said nothing. maxDepth
// bounds the walk for the same reason a chain of eleven packages explains
// less than a chain of three.
func (g graph) via(target string, maxChains, maxDepth int) [][]string {
	if len(g.requires) == 0 {
		return nil
	}
	requiredBy := g.requiredBy()

	type step struct {
		chain []string
		seen  map[string]bool
	}
	start := step{chain: []string{target}, seen: map[string]bool{target: true}}
	queue := []step{start}
	var out [][]string
	// Deduplicated by their rendered form: two workspaces of a monorepo
	// reaching the same package the same way is one explanation, not two.
	shown := map[string]bool{}

	emit := func(chain []string) {
		if len(chain) < 2 {
			return // "it is reached from itself" explains nothing
		}
		key := strings.Join(chain, ">")
		if !shown[key] {
			shown[key] = true
			out = append(out, chain)
		}
	}

	// A work budget as well as the two the caller sets. maxChains only stops
	// the walk once three chains have been *emitted*, and a package required
	// from a thousand places whose requirers are themselves required from a
	// thousand places emits nothing for a long time while the queue widens by
	// a factor of a thousand a level. The two visible bounds shape the answer;
	// these bound the work, and they are the only ones a hostile lockfile
	// could otherwise walk past.
	//
	// **Both the steps taken and the steps queued**, because either alone is
	// a budget the file's author can spend around. Counting only the steps
	// taken left the queue free to grow by a whole parent list per step: a
	// vulnerable package required by a few hundred packages, each required
	// by one hub that a hundred thousand others require, has every route
	// reach the hub before any reaches a top — and each arrival queued the
	// hub's hundred thousand parents, each with its own copy of the chain.
	// Measured at 800 MiB for one call on a 300 KB lockfile, with the edge
	// bound allowing a file that asks for hundreds of gigabytes.
	//
	// **And what every walk over the graph has spent before this one**, since
	// a report runs two per affected package and the file decides how many
	// packages are affected: eight thousand named in it, each reaching one
	// wide hub, spent the whole of maxWalk each time — fifteen seconds and
	// thirty-six gigabytes allocated, bounded per call and not per report.
	budget := maxWalk
	if g.up != nil {
		if g.up.cut {
			return nil
		}
		budget = min(budget, maxWalkAll-g.up.walked)
	}
	pushed, steps := 0, 0
	defer func() {
		if g.up != nil {
			g.up.walked += steps + pushed
			g.up.cut = g.up.walked >= maxWalkAll
		}
	}()
	for ; len(queue) > 0 && len(out) < maxChains && steps < budget; steps++ {
		cur := queue[0]
		queue = queue[1:]
		head := cur.chain[0]
		// The top of a chain: the project asked for this by name, or nothing
		// in any manifest requires it. Both are explanations worth printing,
		// and the caller can tell them apart because it has the relation.
		//
		// The target itself is a top only for having nothing above it. What is
		// asked about has a relation of its own, and where the file names a
		// direct dependency without its copy, stopping here would withhold
		// the routes that are written down.
		if len(requiredBy[head]) == 0 || len(cur.chain) > 1 && g.relationAt(head, nil) == relDirect {
			emit(cur.chain)
			continue
		}
		// Deep enough. The ellipsis is the point: a chain cut by a bound and a
		// chain that reached the top render identically otherwise, and one of
		// them is a claim about where the dependency came from.
		if len(cur.chain) >= maxDepth {
			emit(append([]string{deeper}, cur.chain...))
			continue
		}
		grew := false
		for _, p := range requiredBy[head] {
			if cur.seen[p] {
				continue
			}
			if pushed >= budget {
				break
			}
			pushed++
			grew = true
			seen := make(map[string]bool, len(cur.seen)+1)
			for k := range cur.seen {
				seen[k] = true
			}
			seen[p] = true
			queue = append(queue, step{chain: append([]string{p}, cur.chain...), seen: seen})
		}
		// Every way up leads back through something already on this chain: a
		// cycle, which is ordinary. Without this the chain is dropped and a
		// package inside a cycle gets no explanation at all. Or the budget is
		// spent, and the chain is cut by a bound — which is what the mark
		// says, and what a walk that ran out has to report rather than
		// nothing.
		if !grew {
			emit(append([]string{deeper}, cur.chain...))
		}
	}
	return out
}

// deeper marks a chain this walk stopped short of the top of.
const deeper = "…"

// maxWalk bounds one via() call regardless of the graph's shape: at most this
// many steps taken and this many queued, each a chain of at most maxDepth
// names.
//
// It is not tuned against a measurement and does not need to be: the search
// stops as soon as it has three chains, so on any tree where an explanation
// exists it ends in tens of steps, and the only inputs that reach this
// ceiling are the ones where the walk would otherwise widen without
// terminating. What it buys is that the cost of "why is lodash here" depends
// on rta rather than on how tangled somebody else's lockfile is — the one
// property worth having when the file is untrusted input.
const maxWalk = 5000

// maxWalkAll bounds every via() call over one graph together: a hundred walks
// that each spend all of maxWalk, where a real project's walks end in tens of
// steps apiece. Past it a walk traces nothing, and the report says so (see
// gradeProvenance).
const maxWalkAll = 100 * maxWalk
