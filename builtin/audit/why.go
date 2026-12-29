package audit

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// "Why is this here?" — asked about one package, answered from the lockfile.
//
// `audit deps` answers it in a sentence for the packages that turned out to be
// vulnerable, because a sentence is what fits in a finding. This is the same
// question asked deliberately, about any package, with room for the whole
// answer: every route from something the project asked for down to the package
// in hand, as a tree rather than a list, so shared prefixes collapse and the
// shape of the problem is visible.
//
// It exists as its own capability rather than a flag on `deps` because it is a
// different question with a different subject. `deps` is about a project; this
// is about a package. A flag that changed the subject of a command would also
// change the shape of its output, which is the kind of thing that makes a
// command impossible to script against.

// How much of a graph is worth drawing. Larger than the finding's bounds by a
// long way — this is the view somebody opened *to see the whole thing* — and
// still bounded, because a widely-shared utility in a large monorepo is
// reached from hundreds of places and a tree with hundreds of leaves has not
// explained anything.
const (
	maxTreeDepth = 12
	maxTreeNodes = 300
)

func runWhy(ctx context.Context, req plugin.Request) (view.View, error) {
	name := strings.TrimSpace(req.String("package"))
	if name == "" {
		return nil, view.Errorf("audit.why.nopackage", "no package named").
			WithHint(req.Surface().ArgumentName("package") + " takes the name as the lockfile spells it, lodash say").
			WithInput("package")
	}
	path := strings.TrimSpace(req.String("path"))
	if path == "" {
		path = "."
	}
	proj, verr := openProject(ctx, req, path)
	if verr != nil {
		return nil, verr
	}
	names, shown, cov, err := proj.manifests(req.Bool("recursive"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, view.Errorf("audit.why.nopath", "no such path: %s", remoteLabel(req, path)).
				WithHint("pass the directory holding the lockfile or SBOM, the file itself, " +
					"or a repository URL").WithInput("path")
		}
		return nil, view.Errorf("audit.why.path", "reading %s: %v", remoteLabel(req, path), err)
	}
	if len(names) == 0 {
		if len(cov.withheld) > 0 {
			return nil, cov.withheld[0].err
		}
		if len(cov.unreadable) > 0 {
			return nil, view.Errorf("audit.why.unreadable",
				"nothing could be read under %s: %s", remoteLabel(req, path), strings.Join(cov.unreadable, ", ")).
				WithHint("run as a user that can list those directories, or point " + req.Surface().InputName("path") +
					" at one that is readable")
		}
		return nil, view.Errorf("audit.why.nomanifest", "no lockfile or SBOM in %s", remoteLabel(req, path)).
			WithHint("reads what a project already declares, so one of these has to exist: " +
				strings.Join(ecosystems, "; ")).WithInput("path")
	}

	inv := read(proj.fsys, names, shown)
	found := matching(inv.all, name)
	if len(found) == 0 {
		// "Nothing here declares it" is a claim about the whole tree, and a
		// tree this could only partly read is not entitled to make it.
		if len(cov.unreadable) > 0 {
			return nil, view.Errorf("audit.why.unreadable",
				"%s is not declared in what could be read, and %s could not be read: %s",
				name, format.CountOf(len(cov.unreadable), "directory"), strings.Join(cov.unreadable, ", ")).
				WithHint("run as a user that can list those directories before concluding it is absent")
		}
		if len(cov.withheld) > 0 {
			return nil, view.Errorf("audit.why.withheld",
				"%s is not declared in what could be read; withheld as another name for rta's own state "+
					"or configuration: %s", name, cov.withheldNames())
		}
		return nil, notInstalled(req.Surface(), name, inv)
	}

	p := plugin.NewPage(ctx, req)
	p.PutAs("summary", "summary", whySummary(found, inv, cov.truncated || inv.truncated))
	tree, cut := whyTree(inv, found)
	p.PutAs("reached from", "reached from", tree)
	// An edge the readers' own bound left out is a route missing from the tree
	// just as much as one there was no room to draw.
	if cut || inv.structure.truncated {
		p.Warn(view.Errorf("audit.why.truncated",
			"the graph is larger than this draws, so some routes are not shown").
			WithHint("`" + whyCommand(inv, found...) + "` prints all of them"))
	}
	if len(cov.unreadable) > 0 {
		p.Warn(view.Errorf("audit.why.unreadable",
			"%s could not be read, so a route through what they declare is not in this answer: %s",
			format.CountOf(len(cov.unreadable), "directory"), strings.Join(cov.unreadable, ", ")))
	}
	if len(cov.withheld) > 0 {
		p.Warn(view.Errorf("audit.why.withheld",
			"withheld as another name for rta's own state or configuration, so a route through what "+
				"they declare is not in this answer: %s", cov.withheldNames()))
	}
	return p.View(), nil
}

// matching finds every component the name could mean.
//
// Every version, because two copies of one package at two versions is the
// ordinary state of a JavaScript tree and is often the entire answer: one of
// them is the vulnerable one and only one thing pulled it in. And every
// ecosystem, because a polyglot repository really does hold `redis` on npm and
// `redis` on PyPI, and refusing to guess which was meant is better than
// picking.
//
// Matched exactly first, then by the ecosystem's own equivalence rule, so
// `Jinja2` finds `jinja2` without `express` ever finding `Express`.
func matching(all []component, name string) []component {
	var exact, loose []component
	for _, c := range all {
		switch {
		case c.name == name:
			exact = append(exact, c)
		case c.ecosystem == "PyPI" && normalizePyPI(c.name) == normalizePyPI(name):
			loose = append(loose, c)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return loose
}

// notInstalled is the error for a package this project does not have, with the
// near misses that are usually what was meant, and otherwise with the call
// that lists what it does have, as sf, the surface asking, makes it.
func notInstalled(sf plugin.Surface, name string, inv inventory) *view.Error {
	misses := nearby(name, inv.all)
	err := view.Errorf("audit.why.absent", "nothing in this project declares %q", name).WithInput("package")
	if len(misses) > 0 {
		return err.WithHint(near.Asked(misses...))
	}
	return err.WithHint(strconv.Itoa(len(inv.all)) + " dependencies were read from " +
		manifestSummary(".", inv.manifests) + " — " + sf.CapabilityWith("audit.deps", "offline") + " lists them")
}

// nearby is the handful of installed packages whose names contain, or are
// contained by, what was asked for.
//
// Substring rather than an edit distance, because the mistake this catches is
// not a typo: it is a scope left off (`core` for `@babel/core`), a module path
// shortened (`cobra` for `github.com/spf13/cobra`), or a package remembered by
// the half of its name that is the interesting half.
func nearby(name string, all []component) []string {
	lower := strings.ToLower(name)
	var out []string
	seen := map[string]bool{}
	for _, c := range all {
		l := strings.ToLower(c.name)
		if !strings.Contains(l, lower) && !strings.Contains(lower, l) {
			continue
		}
		if seen[c.name] {
			continue
		}
		seen[c.name] = true
		out = append(out, c.name)
		if len(out) == 5 {
			break
		}
	}
	sort.Strings(out)
	return out
}

// whySummary is the answer in the four lines somebody reads before the tree.
func whySummary(found []component, inv inventory, truncated bool) view.KeyValue {
	c := found[0]
	versions := make([]string, 0, len(found))
	ecos := map[string]bool{}
	for _, f := range found {
		versions = append(versions, f.version)
		ecos[f.ecosystem] = true
	}
	sort.Strings(versions)

	declared := filepath.Base(c.source)
	if c.line != "" {
		declared += ", on its `" + c.line + "` line"
	}
	pairs := []view.Pair{
		{Key: "package", Value: c.name},
		{Key: "version", Value: strings.Join(versions, ", ")},
		{Key: "ecosystem", Value: strings.Join(slices.Sorted(maps.Keys(ecos)), ", ")},
		{Key: "declared in", Value: declared},
	}

	// The relation first among the things that vary, because it is the one that
	// decides whether the tree below is worth reading at all: a direct
	// dependency needs no explanation, it needs a version bump.
	pairs = append(pairs, view.Pair{Key: "relation", Value: whyRelation(found, inv)})
	if cmd := whyCommand(inv, found...); cmd != "" {
		// Always offered, not only when this could not answer. What rta reads
		// is a committed file; what the command reads is the resolver's own
		// state, and where those disagree the command is right and the
		// disagreement is worth knowing about.
		pairs = append(pairs, view.Pair{Key: "or run", Value: cmd})
	}
	if truncated {
		pairs = append(pairs, view.Pair{Key: "scan",
			Value: "stopped at " + strconv.Itoa(maxManifests) + " manifests — narrow the path to cover the rest"})
	}
	return view.KeyValue{Pairs: pairs}
}

// whyRelation is how the project came by the package, for every copy found: one
// sentence where they agree, and the versions on each side where the project
// asks for one copy and something else brought another. The first copy's answer
// given for all of them called a dependency direct that nobody here asked for.
func whyRelation(found []component, inv inventory) string {
	by := map[string][]string{}
	for _, c := range found {
		relation := inv.relation(c)
		by[relation] = append(by[relation], c.version)
	}
	if len(by) == 1 {
		switch inv.relation(found[0]) {
		case relDirect:
			return "direct — this project asks for it by name"
		case relIndirect:
			return "indirect — something else pulled it in"
		}
		return "not stated — " + filepath.Base(found[0].source) + " does not record which dependencies are direct"
	}
	var parts []string
	for _, side := range []struct{ relation, says string }{
		{relDirect, "direct"}, {relIndirect, "indirect"}, {relUnstated, "not stated"},
	} {
		if versions := by[side.relation]; len(versions) > 0 {
			sort.Strings(versions)
			parts = append(parts, side.says+" for "+strings.Join(versions, ", "))
		}
	}
	return strings.Join(parts, "; ")
}

// whyTree draws the package at the root and what requires it beneath, upwards
// until every branch reaches something the project asked for.
//
// Inverted on purpose. The forward direction — a direct dependency at the top,
// the package at the bottom — is how the tree was built, and it is the wrong
// way round for this question: the subject would be a leaf repeated once per
// route, and the thing somebody is looking at would be the thing hardest to
// find. Inverted, the subject is the root, and the routes share their near
// ends, which is where the actionable answer usually is — "four things need
// it, and all four go through webpack".
//
// A root per copy, each with the routes to that copy. Drawn by name, the two
// roots of a package held twice had the same routes beneath them, and the one
// with the advisory blamed every package that uses the other.
//
// The bool reports that a bound was hit, so the caller can say so rather than
// let a cut branch read like a complete one.
func whyTree(inv inventory, found []component) (view.Tree, bool) {
	g := inv.structure
	requiredBy := g.requiredBy()

	var draw func(r *route) view.Node
	draw = func(r *route) view.Node {
		node := view.Node{Label: inv.label(r.copy)}
		for _, above := range r.above {
			node.Children = append(node.Children, draw(above))
		}
		var detail []string
		if g.relationAt(r.copy, inv.ambiguous) == relDirect {
			// Where a branch ends is the actionable part: this is the one
			// the project asked for, so this is the one to change.
			detail = append(detail, "← asked for by this project")
		}
		if r.to != nil && g.unsaid[edge{r.copy, r.to.copy}] {
			detail = append(detail, "perhaps: "+unsaidCopy)
		}
		if r.cut {
			detail = append(detail, moreRoutes)
		}
		node.Detail = strings.Join(detail, "; ")
		return node
	}

	left, cut := maxTreeNodes, false
	roots := make([]view.Node, 0, len(found))
	for i, c := range found {
		top := &route{copy: at(ref(c.ecosystem, c.name), c.version)}
		// A share of what is left for each copy, and what one does not use for
		// those after it: a copy half the tree requires took all there was, and
		// the one beside it said nothing of what brought it in.
		drawn, short := top.climb(requiredBy, left/(len(found)-i))
		left -= drawn
		cut = cut || short
		root := draw(top)
		root.Label = c.name + " " + c.version
		switch {
		case inv.relation(c) == relDirect:
			root.Detail = "asked for by this project"
		case top.cut:
			root.Detail = ""
		case len(root.Children) == 0:
			root.Detail = "nothing read records what requires it"
		}
		if top.cut {
			root.Detail = strings.TrimPrefix(root.Detail+"; "+moreRoutes, "; ")
		}
		roots = append(roots, root)
	}
	return view.Tree{Roots: roots}, cut
}

// moreRoutes marks a copy that more requires than is drawn above it.
const moreRoutes = "more routes not shown"

// route is one copy on the way up from the package asked about.
type route struct {
	copy  string
	to    *route // the copy it requires, one step nearer to the package
	depth int
	above []*route
	cut   bool
}

// passes reports whether p is on the way from r to the package already. A cycle
// is ordinary in an npm or Cargo graph; a branch that revisits what it came from
// is not a route, it is a loop.
func (r *route) passes(p string) bool {
	for ; r != nil; r = r.to {
		if r.copy == p {
			return true
		}
	}
	return false
}

// climb finds what leads to r, at most most copies, and returns how many it found
// and whether there were more.
//
// **Nearest first, over the whole tree and not one branch at a time.** What
// requires the package itself is most of the answer, and a branch followed to its
// end spends the bound on the first of them.
func (r *route) climb(requiredBy map[string][]string, most int) (drawn int, cut bool) {
	for queue := []*route{r}; len(queue) > 0; queue = queue[1:] {
		r := queue[0]
		for _, p := range requiredBy[r.copy] {
			if r.passes(p) {
				continue
			}
			if drawn >= most || r.depth >= maxTreeDepth {
				r.cut, cut = true, true
				break
			}
			drawn++
			above := &route{copy: p, to: r, depth: r.depth + 1}
			r.above = append(r.above, above)
			queue = append(queue, above)
		}
	}
	return drawn, cut
}
