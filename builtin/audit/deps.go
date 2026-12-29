package audit

import (
	"context"
	"errors"
	"io/fs"
	stdhttp "net/http"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/gitclone"
	"github.com/this-is-tobi/rta/builtin/internal/noanswer"
	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/internal/redirect"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// "Are we affected?" is the question that arrives at the worst possible
// moment — an advisory lands, and somebody has to answer it for every service
// they own before the meeting. The full answer needs a real scanner. The
// first ninety seconds of it needs this: read what the project already
// declares, ask OSV once, and say which dependencies are named in an advisory.
//
// A03:2025 Software Supply Chain Failures is a new category in the current
// OWASP edition, which is itself the argument for the capability: this moved
// up because it is where breaches are actually coming from.

// Groups order the detail page and name its sections.
var (
	grpVulnerable = findings.Group{ID: "vulnerabilities", Title: "known vulnerabilities"}
	grpInventory  = findings.Group{ID: "inventory", Title: "inventory"}
)

var depsGroupOrder = []findings.Group{grpVulnerable, grpInventory}

func runDeps(ctx context.Context, req plugin.Request) (view.View, error) {
	path := strings.TrimSpace(req.String("path"))
	if path == "" {
		path = "."
	}
	recursive := req.Bool("recursive")
	proj, verr := openProject(ctx, req, path)
	if verr != nil {
		return nil, verr
	}
	names, shown, cov, err := proj.manifests(recursive)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, view.Errorf("audit.deps.nopath", "no such path: %s", remoteLabel(req, path)).
				WithHint("pass the directory holding the lockfile or SBOM, the file itself, " +
					"or a repository URL").WithInput("path")
		}
		return nil, view.Errorf("audit.deps.path", "reading %s: %v", remoteLabel(req, path), err)
	}
	if len(names) == 0 {
		// "Nothing is declared here" and "nothing could be read here" are
		// different answers with different next steps, and a scan that saw
		// none of the tree must not give the first one. Nor one the bounds
		// refused a manifest to: their refusal says which path, and why.
		if len(cov.withheld) > 0 {
			return nil, cov.withheld[0].err
		}
		if len(cov.unreadable) > 0 {
			return nil, view.Errorf("audit.deps.unreadable",
				"nothing could be read under %s: %s", remoteLabel(req, path), strings.Join(cov.unreadable, ", ")).
				WithHint("run as a user that can list those directories, or point " + req.Surface().ArgumentName("path") +
					" at one that is readable")
		}
		hint := "reads what a project already declares, so one of these has to exist: " +
			strings.Join(ecosystems, "; ")
		if !recursive {
			hint += ". In a monorepo the manifests are a level down: try " + req.Surface().InputName("recursive")
		}
		return nil, view.Errorf("audit.deps.nomanifest", "no lockfile or SBOM in %s", remoteLabel(req, path)).
			WithHint(hint).WithInput("path")
	}

	inv := read(proj.fsys, names, shown)

	r := &findings.Report{}
	offline := req.Bool("offline")
	var (
		vulns   map[string][]string
		records map[string]osvRecord
		capped  bool
	)
	if !offline && len(inv.queryable) > 0 {
		timeout := req.Duration("timeout")
		qctx, cancel := noanswer.WithTimeout(ctx, timeout)
		defer cancel()
		// The query is a POST: a 301 or 302 answered to it would send it again
		// as a GET without its body, and a hop down to plain http would hand
		// the inventory and the answer to the path (internal/redirect).
		client := &stdhttp.Client{Timeout: timeout, CheckRedirect: redirect.Follow}
		vulns, err = queryOSV(qctx, client, inv.queryable)
		if err != nil {
			return nil, view.Errorf("audit.deps.osv", "querying osv.dev: %v", err).
				WithHint(proxyenv.Hint(err, req.Surface().InputName("offline")+" inventories the dependencies without asking anything"))
		}
		// Only for what the first question found, which on a clean project is
		// nothing at all. The deadline is the one the caller already set for
		// the whole query, so grading cannot make an audit run longer than it
		// was asked to.
		if packages, stdlib := everyAdvisory(vulns); len(packages)+len(stdlib) > 0 {
			records, capped = detailOSV(qctx, client, packages, stdlib)
		}
	}

	gradeDeps(r, inv, vulns, records, capped, offline, req.Surface())
	addCoverage(r, cov)
	if inv.truncated {
		r.Add(grpInventory, "scan", findings.Warn,
			"one manifest declared more components than this reads at once, so the inventory covers "+
				"part of it — narrow the path to audit the rest",
			refVulnerableDep)
	}
	proj.place(r, names, shown)

	if req.Bool("detail") {
		summary := append([]view.Pair{
			{Key: "path", Value: remoteLabel(req, path)},
			{Key: "manifests", Value: manifestSummary(path, shown)},
			{Key: "dependencies", Value: strconv.Itoa(len(inv.all))},
		}, r.Grade()...)
		summary = append(summary, depsDeeper(req.Surface(), remoteLabel(req, path), gitclone.Elsewhere(req, path), shown)...)
		return r.Answer(r.Page(ctx, req, depsGroupOrder, view.KeyValue{Pairs: summary}), "audit.deps.incomplete")
	}
	return r.Answer(r.Table(true), "audit.deps.incomplete")
}

// How much of a chain is worth printing. Three explanations, eight links: a
// utility reached from forty places has not been explained by listing forty,
// and a chain of eleven names is a diagram rather than a sentence. Both
// bounds announce themselves — via() marks a chain it cut, and the "next
// step" finding names the command that prints the rest.
const (
	maxWhyChains = 3
	maxWhyDepth  = 8
)

// whereFrom is a vulnerable package's provenance, in the words that decide
// what somebody does next.
//
// "Direct" means bump a version in a file you own. "Indirect, pulled in by
// express" means the fix belongs to express, and the choices are wait,
// override the resolution, or stop using express. Those are different
// afternoons, and the report used to give no way to tell which one you were
// in.
//
// An empty string is a real answer and the one this returns most carefully:
// the manifest did not record the distinction and nothing requires this
// package in any file that was read. Saying nothing there is the point —
// see graph.go's first rule.
func whereFrom(inv inventory, c component) string {
	switch c.line {
	case "go":
		return "the oldest the `go` line allows"
	case "toolchain":
		return "from the `toolchain` line"
	}
	r := ref(c.ecosystem, c.name)
	chains := inv.structure.via(at(r, c.version), maxWhyChains, maxWhyDepth)
	// Another copy of the package is in the tree, and what pulled this one in
	// has nothing to do with that one. Said out loud, because the name is what
	// people go looking for, and the first qs they find need not be this one.
	copies := ""
	if inv.ambiguous[r] {
		copies = "one of " + strconv.Itoa(inv.versionCount(r)) + " copies here"
	}
	switch inv.relation(c) {
	case relDirect:
		return "a direct dependency"
	case relIndirect:
		switch {
		case len(chains) == 0 && copies != "":
			return "indirect, " + copies
		case len(chains) == 0:
			return "indirect"
		case copies != "":
			return "indirect, " + copies + ", " + inv.renderChains(chains)
		}
		return "indirect, " + inv.renderChains(chains)
	}
	switch {
	case len(chains) > 0 && copies != "":
		return copies + ", " + inv.renderChains(chains)
	case len(chains) > 0:
		return inv.renderChains(chains)
	case copies != "":
		return copies
	}
	return ""
}

// versionCount is how many copies of an ambiguous package the inventory
// holds.
//
// Counted once, where read finds the package ambiguous, rather than by a pass
// over the whole inventory on every call: it is asked once per affected
// package, and the file decides how many of those there are and how many hold
// two versions — ten thousand of them took three seconds, and the square of
// that count after.
func (inv inventory) versionCount(r string) int { return inv.copies[r] }

// renderChains reads the chains as a sentence, nearest cause first.
//
// The target is dropped from the end of each: the finding already names the
// package, and repeating it at the end of every chain is noise in the one
// cell that has the least room.
//
// A chain with a step its lockfile leaves open is set apart from the ones that
// are stated, and says why it is only a maybe: read as a fact, it is somebody
// upgrading a package that has nothing to do with this copy.
func (inv inventory) renderChains(chains [][]string) string {
	var stated, open []string
	for _, chain := range chains {
		names := make([]string, 0, len(chain)-1)
		unsaid := false
		for i, node := range chain[:len(chain)-1] {
			names = append(names, inv.label(node))
			unsaid = unsaid || inv.structure.unsaid[edge{node, chain[i+1]}]
		}
		if one := strings.Join(names, " → "); unsaid {
			open = append(open, one)
		} else {
			stated = append(stated, one)
		}
	}
	var out []string
	if len(stated) > 0 {
		out = append(out, "pulled in by "+strings.Join(stated, "; also by "))
	}
	if len(open) > 0 {
		out = append(out, "perhaps by "+strings.Join(open, " or ")+", since "+unsaidCopy)
	}
	return strings.Join(out, "; ")
}

// unsaidCopy is why an edge is not stated about the copy in hand.
const unsaidCopy = "the lockfile names the package and not which copy"

// label is a copy as a chain names it: its package, with the version where the
// tree holds more than one and the name would leave the reader to guess.
func (inv inventory) label(node string) string {
	r, version := copyOf(node)
	if version == "" || !inv.ambiguous[r] {
		return refName(r)
	}
	return refName(r) + " " + version
}

// gradeProvenance says what the manifests could not explain, and names the
// one command that can.
//
// This is where the plugin's first rule (it does not reimplement
// scanners) meets the question the operator actually has. Reading a
// committed lockfile is free and safe; resolving a module graph is a package
// manager's job, and every package manager already ships the command. So the
// report answers what the file states, and hands over the exact invocation —
// with the affected package already in it — for the rest.
func gradeProvenance(r *findings.Report, affected []component, inv inventory) {
	g := inv.structure
	// The ones whose presence nothing in the tree explained: no chain leads to
	// them and the project did not ask for them by name.
	//
	// "Not stated" is not the test, and go.mod is why. It marks every require
	// direct or indirect and records no edges at all, so `// indirect` is a
	// complete statement of the relation and no statement whatsoever about
	// *what* pulled the module in — which is the half somebody needs to decide
	// whether the upgrade is theirs. A package with a relation and no chain is
	// still a package to hand over to `go mod why`.
	//
	// Ordered by the affected slice, which is already sorted, so the command
	// named is the same one twice running. A walk the budget refused traced
	// nothing, which is not "nothing in the tree explains it", so it is not
	// counted as that.
	var unexplained []component
	for _, c := range affected {
		if inv.relation(c) == relDirect {
			continue
		}
		if len(g.via(at(ref(c.ecosystem, c.name), c.version), 1, maxWhyDepth)) == 0 && !g.walksCut() {
			unexplained = append(unexplained, c)
		}
	}
	// After the walks rather than before them, since the last of them can be
	// the one that spends the budget.
	switch {
	case g.truncated:
		r.Add(grpInventory, "structure", findings.Warn,
			"the dependency structure was larger than this reads, so a chain above may stop short of "+
				"the package that actually pulled it in", refVulnerableDep)
	case g.walksCut():
		r.Add(grpInventory, "structure", findings.Warn,
			"tracing what pulled each affected package in stopped at its bound, so a row above may "+
				"name no chain, or one that stops short of the package that actually pulled it in",
			refVulnerableDep)
	}
	if len(unexplained) == 0 {
		return
	}
	c := unexplained[0]
	subject := "it"
	if len(unexplained) > 1 {
		subject = "them"
	}
	detail := findings.Plural(len(unexplained), "affected package") + " could not be traced to what pulled " +
		subject + " in, because " + filepath.Base(c.source) + " does not record that"
	if cmd := whyCommand(inv, c); cmd != "" {
		detail += " — `" + cmd + "` prints it"
	}
	r.Add(grpInventory, "provenance", findings.Info, detail, refVulnerableDep)
}

// whyCommand is the native invocation that answers "why is this here", with
// the package already substituted in so it can be copied rather than typed.
//
// Chosen from the manifest the component was read from rather than from its
// ecosystem, because that is the finer answer where one exists: a JavaScript
// project's ecosystem is "npm" whichever of four package managers put the
// tree there, and `npm why` in a pnpm repository is a wasted paste.
//
// copies are what is asked about, every version of one package, and the first
// decides the command. The name is a word of the shell it is pasted into: a
// lockfile is whatever the repository's author wrote.
func whyCommand(inv inventory, copies ...component) string {
	c := copies[0]
	if c.ecosystem == "Go" && c.name == goStdlib {
		return "go version" // the one it is built with, which go.mod is only the least of
	}
	pkg := plugin.ShellWord(c.name)
	switch filepath.Base(c.source) {
	case "go.mod":
		return "go mod why -m " + pkg
	case "package-lock.json":
		return "npm why " + pkg
	case "pnpm-lock.yaml":
		return "pnpm why " + pkg
	case "yarn.lock":
		return "yarn why " + pkg
	case "bun.lock", "bun.lockb":
		return "bun pm why " + pkg
	case "uv.lock":
		return "uv tree --invert --package " + pkg
	case "poetry.lock":
		return "poetry show --tree"
	case "Pipfile.lock":
		return "pipenv graph --reverse"
	case "Cargo.lock":
		return cargoTree(inv, copies)
	case "composer.lock":
		return "composer depends " + pkg
	case "Gemfile.lock":
		return "gem dependency " + pkg + " --reverse-dependencies"
	case "requirements.txt":
		return "pipdeptree --reverse --packages " + pkg
	}
	// An SBOM, or a filename nothing recognises. The ecosystem is the coarser
	// answer and it is still better than none.
	switch c.ecosystem {
	case "Go":
		return "go mod why -m " + pkg
	case "npm":
		return "npm why " + pkg
	case "PyPI":
		return "pipdeptree --reverse --packages " + pkg
	case "crates.io":
		return cargoTree(inv, copies)
	case "RubyGems":
		return "gem dependency " + pkg + " --reverse-dependencies"
	case "Packagist":
		return "composer depends " + pkg
	case "Maven":
		return "mvn dependency:tree -Dincludes=" + pkg
	case "NuGet":
		return "dotnet list package --include-transitive"
	}
	return ""
}

// cargoTree is that command for a crate, which cargo refuses as ambiguous where
// its lockfile holds two versions of the name: each copy asked about is then
// named with its own. Only those of the first one's file, since a version no
// package of the workspace has is refused as well.
//
// The name alone wherever it is enough, because the lockfile read here can be
// older than the tree cargo resolves. `uv tree` has no such spelling, and draws
// every version of a name.
func cargoTree(inv inventory, copies []component) string {
	c := copies[0]
	if !inv.ambiguous[ref(c.ecosystem, c.name)] {
		return "cargo tree --invert --package " + plugin.ShellWord(c.name)
	}
	cmd := "cargo tree --invert"
	for _, o := range copies {
		if o.ecosystem == c.ecosystem && (o.source == c.source || slices.Contains(o.also, c.source)) {
			cmd += " --package " + plugin.ShellWord(o.name+"@"+o.version)
		}
	}
	return cmd
}

// unreadableManifest is a manifest that was found and could not be read. The
// reason travels with it: "bun.lockb could not be parsed" sends somebody
// looking for a bug, while "binary lockfile, run bun install
// --save-text-lockfile" is a thing they can do in ten seconds.
type unreadableManifest struct {
	path   string
	reason string
}

// listed names up to five of names, and counts the rest.
func listed(names []string) string {
	const most = 5
	if len(names) <= most {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:most], ", ") + " and " + strconv.Itoa(len(names)-most) + " more"
}

// uncheckedLines is what a manifest that was read lists and nothing asked
// about: the requirements it does not pin, and the files it includes.
type uncheckedLines struct {
	path  string
	names []string
}

// inventory is everything the scan read off disk, before anything was asked
// about it.
//
// One value rather than six parameters, and the grouping is the argument:
// these are the facts a manifest states, they are always produced together by
// read(), and the grading reads them together. The alternative was a nine-
// argument gradeDeps whose call sites differed by which nils they passed —
// which is how a test comes to exercise a shape the caller never produces.
type inventory struct {
	// all is every component read, deduplicated and sorted.
	all []component
	// queryable and unknown split all by whether OSV could be asked at all.
	queryable []component
	unknown   []component
	// unreadable is what was found and could not be parsed.
	unreadable []unreadableManifest
	// unchecked is what manifests that were read list and the scan did not
	// check, so that coverage of a file that is read in part is stated.
	unchecked []uncheckedLines
	// manifests is every file that was looked at, readable or not.
	manifests []string
	// structure is what those files record about how they fit together.
	structure graph
	// truncated records that the flat component list hit maxComponents and
	// the rest of a manifest's declared components were not read. Its own
	// field rather than reusing structure.truncated: the two bounds fire
	// independently (a manifest can be edge-light and component-heavy, or
	// the reverse), and collapsing them would report the wrong one hit.
	truncated bool
	// ambiguous names the packages this project holds more than one version
	// of. A fact about the inventory rather than about any one manifest, and
	// the thing that decides whether a name-keyed answer may be repeated: a
	// tree with three copies of commander has a direct dependency on one of
	// them, and nothing in the file says which.
	ambiguous map[string]bool
	// copies is how many versions of each ambiguous package there are.
	copies map[string]int
}

// relation is how the project came by this component.
func (inv inventory) relation(c component) string {
	return inv.structure.relation(c, inv.ambiguous)
}

// read parses every manifest into one inventory.
// names are fs paths to read; shown is the same list as the reader should
// see it, index for index. Two slices rather than a struct because every
// consumer downstream wants only the second.
// maxComponents bounds the flat component list one run holds in memory. It
// is fed by the same untrusted lockfiles and SBOMs the edge graph is — up to
// and including one read from an in-memory clone of an arbitrary --path
// repository URL — and is at least as large, so it gets the same
// order-of-magnitude bound and the same announced-rather-than-silent
// treatment maxEdges already gets.
const maxComponents = 200000

func read(fsys fs.FS, names, shown []string) inventory {
	inv := inventory{manifests: shown, structure: newGraph()}
	var comps []component
	for i, m := range names {
		got, g, gaps, err := parseManifest(fsys, m, shown[i])
		if err != nil {
			inv.unreadable = append(inv.unreadable,
				unreadableManifest{path: shown[i], reason: findings.Clip(whyUnread(err))})
			continue
		}
		if room := maxComponents - len(comps); len(got) > room {
			got = got[:max(0, room)]
			inv.truncated = true
		}
		comps = append(comps, got...)
		inv.structure.merge(g)
		if len(gaps) > 0 {
			inv.unchecked = append(inv.unchecked, uncheckedLines{path: shown[i], names: gaps})
		}
	}
	inv.all = dedupe(comps)
	sort.Slice(inv.all, func(i, j int) bool { return inv.all[i].key() < inv.all[j].key() })

	// A component whose ecosystem we could not name cannot be asked about.
	// It is counted and declared rather than dropped: a report that quietly
	// covered less than it appeared to is the failure mode that matters here.
	versions := map[string]map[string]bool{}
	for _, c := range inv.all {
		if c.ecosystem == "" {
			inv.unknown = append(inv.unknown, c)
			continue
		}
		inv.queryable = append(inv.queryable, c)
		r := ref(c.ecosystem, c.name)
		if versions[r] == nil {
			versions[r] = map[string]bool{}
		}
		versions[r][c.version] = true
	}
	inv.ambiguous, inv.copies = map[string]bool{}, map[string]int{}
	for r, vs := range versions {
		if len(vs) > 1 {
			inv.ambiguous[r], inv.copies[r] = true, len(vs)
		}
	}
	return inv
}

// gradeDeps turns the inventory and OSV's answer into findings. Pure, so the
// judgement is testable without a network or a filesystem.
// everyAdvisory is the distinct identifiers across every affected package,
// which is what a detail pass has to ask about — the same advisory naming
// four packages is one request, not four.
//
// Those of Go's standard library are apart, to be asked about last. A release
// a few months old is named in dozens, which one upgrade answers, and they
// spent the whole budget before the module beside it had its grade.
func everyAdvisory(vulns map[string][]string) (packages, stdlib []string) {
	seen := map[string]bool{}
	for key, ids := range vulns {
		for _, id := range ids {
			if seen[id] {
				continue
			}
			seen[id] = true
			if strings.HasPrefix(key, ref("Go", goStdlib)+"@") {
				stdlib = append(stdlib, id)
			} else {
				packages = append(packages, id)
			}
		}
	}
	return packages, stdlib
}

// gradeDeps files what the scan found in r. sf is the surface asking, for
// the name a finding gives an input the caller can change.
func gradeDeps(r *findings.Report, inv inventory, vulns map[string][]string,
	records map[string]osvRecord, capped, offline bool, sf plugin.Surface) {
	for _, m := range inv.unreadable {
		r.AddFailed(grpInventory, "manifest", findings.Warn,
			m.path+" could not be read, so nothing in it was checked: "+m.reason, refVulnerableDep)
		r.InFile(m.path)
	}

	if len(inv.all) == 0 {
		r.Add(grpInventory, "dependencies", findings.Warn,
			"found "+findings.Plural(len(inv.manifests), "manifest")+" but no pinned dependencies in them — "+
				"a requirements.txt of ranges names no version to check", refUnpinnedDep)
		return
	}

	for _, u := range inv.unchecked {
		if filepath.Base(u.path) == "go.mod" {
			r.AddUnchecked(grpInventory, "standard library", u.path+" says "+listed(u.names)+" and no release of it, "+
				"so the advisories of Go's own packages were not asked for — a `toolchain` line names one",
				refUnpinnedDep)
			r.InFile(u.path)
			continue
		}
		r.Add(grpInventory, "unpinned", findings.Warn,
			u.path+" lists "+findings.Plural(len(u.names), "requirement")+" this does not check — a range or a URL "+
				"names no version, and an included file is read only if it is found itself: "+listed(u.names), refUnpinnedDep)
		r.InFile(u.path)
	}

	// Vulnerable packages first, one finding each: a dependency is the unit
	// somebody upgrades, so it is the unit the report is built from.
	affected := make([]component, 0, len(vulns))
	for _, c := range inv.queryable {
		if len(vulns[c.key()]) > 0 {
			affected = append(affected, c)
		}
	}
	for _, c := range affected {
		classes := classify(vulns[c.key()], records)
		// Not c.name: this row's Check column is c.name, and spelling it again
		// here spent twenty of a compact line's ninety-six characters saying
		// "golang.org/x/crypto" beside a cell that already said it — while what
		// fell off the end of the same line was the grade, the remedy, or what
		// the advisory is even about. The clip happens in the data, so those
		// characters were not lost to a narrow terminal; they were gone.
		detail := c.version + " (" + c.ecosystem + ")"
		if where := whereFrom(inv, c); where != "" {
			detail += " — " + where
		}
		detail += " — " + advisoryLine(c, classes)
		// One finding, on the first of the files that name it: a package is the unit
		// somebody upgrades, and fixed in that one alone the project still has it.
		files := c.files()
		if len(files) > 1 {
			detail += " — also in " + listed(files[1:])
		}
		// Linked to the worst rather than the first: classify sorts by grade,
		// so the page this opens is the one that says how bad this is.
		r.AddLinked(grpVulnerable, c.name, findings.Fail, detail, refVulnerableDep, osvURL(classes[0].id))
		r.InFile(files[0])
	}
	switch {
	case offline:
		r.AddUnchecked(grpInventory, "advisories",
			"not checked — "+sf.InputName("offline")+" inventories the dependencies without asking osv.dev about them",
			refVulnerableDep)
	case len(affected) == 0 && len(inv.queryable) > 0:
		r.Add(grpInventory, "advisories", findings.OK,
			"none of the "+strconv.Itoa(len(inv.queryable))+" checked dependencies is named in an OSV advisory",
			refVulnerableDep)
	case len(affected) > 0 && capped:
		// Never silently: a capped or timed-out detail pass leaves some rows
		// ungraded, and a blank severity that means "not asked" reads exactly
		// like one that means "nobody published a grade".
		r.Add(grpInventory, "grading", findings.Warn,
			"stopped after "+strconv.Itoa(osvDetailMax)+" advisories or at the timeout, so some rows "+
				"below are counted but not graded — raise "+sf.InputName("timeout")+", or run osv-scanner, trivy or grype "+
				"for a full pass",
			refVulnerableDep)
	case len(affected) > 0:
		r.Add(grpInventory, "next step", findings.Info,
			"severity and fixed versions come from osv.dev's own records. Run osv-scanner, trivy or "+
				"grype against this project for reachability — whether your code calls the vulnerable "+
				"function at all, which no advisory can say",
			refVulnerableDep)
	}
	if len(affected) > 0 {
		gradeProvenance(r, affected, inv)
	}

	byEco := map[string]int{}
	for _, c := range inv.queryable {
		byEco[c.ecosystem]++
	}
	ecos := make([]string, 0, len(byEco))
	for e := range byEco {
		ecos = append(ecos, e+" "+strconv.Itoa(byEco[e]))
	}
	sort.Strings(ecos)
	r.Add(grpInventory, "dependencies", findings.Info,
		strconv.Itoa(len(inv.all))+" declared across "+findings.Plural(len(inv.manifests), "manifest")+
			": "+strings.Join(ecos, ", ")+structureSummary(inv), refVulnerableDep)

	if len(inv.unknown) > 0 {
		names := make([]string, 0, len(inv.unknown))
		for _, c := range inv.unknown {
			names = append(names, c.name)
		}
		r.Add(grpInventory, "unchecked", findings.Warn,
			findings.Plural(len(inv.unknown), "component")+" declare no ecosystem OSV recognises, so nothing was "+
				"asked about them: "+strings.Join(names, ", "), refVulnerableDep)
		r.InFile(inv.unknown[0].files()[0])
	}
}

// structureSummary is the split of the inventory the manifests were able to
// account for, appended to the dependency count it qualifies.
//
// It sits on the inventory line rather than in a finding of its own because
// it is a fact about the count beside it: "103 declared" reads very
// differently when 12 of them are yours and 91 came along.
func structureSummary(inv inventory) string {
	direct, indirect := 0, 0
	for _, c := range inv.all {
		switch inv.relation(c) {
		case relDirect:
			direct++
		case relIndirect:
			indirect++
		}
	}
	if direct == 0 && indirect == 0 {
		return "" // nothing read said which is which
	}
	out := " — " + strconv.Itoa(direct) + " asked for by name, " + strconv.Itoa(indirect) + " pulled in"
	if rest := len(inv.all) - direct - indirect; rest > 0 {
		out += ", " + strconv.Itoa(rest) + " not stated"
	}
	return out
}

// manifestSummary says what was read, in whichever of the two ways is
// informative.
//
// A few manifests are named individually, relative to the scanned path — for
// one project that is "go.mod", and for a monorepo it is the thing the reader
// actually needs, which is which package each one belongs to. Past that,
// listing them stops being a list and becomes a wall: --recursive over a
// twenty-repository tree printed "pnpm-lock.yaml, uv.lock, pnpm-lock.yaml,
// pnpm-lock.yaml, uv.lock, …" twenty-three times, which names nothing and
// hides the one fact that line could carry — which ecosystems are in here.
func manifestSummary(root string, manifests []string) string {
	const nameIndividually = 6
	if len(manifests) <= nameIndividually {
		out := make([]string, 0, len(manifests))
		for _, p := range manifests {
			if rel, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(rel, "..") {
				p = rel
			}
			out = append(out, p)
		}
		return strings.Join(out, ", ")
	}
	byName := map[string]int{}
	for _, p := range manifests {
		byName[filepath.Base(p)]++
	}
	kinds := make([]string, 0, len(byName))
	for name := range byName {
		kinds = append(kinds, name)
	}
	// Commonest first: it is the one that says what kind of repository this is.
	sort.Slice(kinds, func(i, j int) bool {
		if byName[kinds[i]] != byName[kinds[j]] {
			return byName[kinds[i]] > byName[kinds[j]]
		}
		return kinds[i] < kinds[j]
	})
	out := make([]string, 0, len(kinds))
	for _, name := range kinds {
		out = append(out, strconv.Itoa(byName[name])+"× "+name)
	}
	return strconv.Itoa(len(manifests)) + " across the tree: " + strings.Join(out, ", ")
}
