package audit

import (
	"encoding/json"
	"strings"
)

// Reading the structure out of the same files manifest.go reads the list out
// of.
//
// What each format actually records, which is the whole design constraint:
//
//	go.mod            direct/indirect, marked per require. No edges — the
//	                  graph lives in the module cache, and `go mod graph`
//	                  is the command that has it.
//	package-lock.json direct (the root and each workspace entry) and every
//	                  edge, v2/v3. v1's nested shape is not read.
//	pnpm-lock.yaml    direct (`importers:`) and every edge (`snapshots:` in
//	                  v9, `packages:` in v5/v6).
//	yarn.lock         every edge, both dialects. Direct only for Berry,
//	                  which records the workspace entries v1 does not.
//	bun.lock          direct (`workspaces`) and every edge.
//	Cargo.lock        direct (the sourceless workspace members) and edges.
//	uv.lock           direct (the virtual/editable root) and edges.
//	poetry.lock       edges. Direct lives in pyproject.toml.
//	Gemfile.lock      direct (`DEPENDENCIES`) and edges.
//	composer.lock     edges. Direct lives in composer.json.
//	requirements.txt  both, but only when pip-compile wrote it — its `# via`
//	                  annotations are exact. A hand-written or pip-frozen
//	                  file says nothing and is read as saying nothing.
//	Pipfile.lock      nothing. The format has no edges to read.
//	CycloneDX SBOM    direct (what the metadata component depends on) and
//	                  every edge.
//	SPDX SBOM         nothing yet. Its relationships are expressive enough
//	                  to need care, and an SBOM's producer had the real
//	                  graph — see the native commands the report names.
//
// An edge names the copy it reaches in every one of them but three.
// poetry.lock and requirements.txt can hold two versions of a package and name
// it alone, and Gemfile.lock and composer.lock name it alone and hold one.
//
// Every one of these is a line or token scanner over a file a program wrote.
// None of them pulls in a YAML or TOML dependency, for lockfiles.go's reason:
// a generated file has a rigid shape, and a scanner that reads the two things
// it needs cannot be wrong about the rest.

// parseGraph reads what a manifest records about its own structure. An
// unrecognised or unstructured file yields the zero graph, which states
// nothing — the honest answer, and the one every caller already handles.
func parseGraph(base string, data []byte) graph {
	switch base {
	case "go.mod":
		return goModGraph(string(data))
	case "package-lock.json":
		return npmLockGraph(data)
	case "pnpm-lock.yaml":
		return pnpmGraph(string(data))
	case "yarn.lock":
		return yarnGraph(string(data))
	case "bun.lock":
		return bunGraph(data)
	case "Cargo.lock":
		return tomlGraph(string(data), "crates.io", cargoLock)
	case "uv.lock":
		return tomlGraph(string(data), "PyPI", uvLock)
	case "poetry.lock":
		return tomlGraph(string(data), "PyPI", poetryLock)
	case "Gemfile.lock":
		return gemfileGraph(string(data))
	case "composer.lock":
		return composerGraph(data)
	case "requirements.txt":
		return requirementsGraph(string(data))
	}
	if strings.HasSuffix(base, ".json") {
		return sbomGraph(data)
	}
	return graph{}
}

// stateIndirect places every package the manifest listed, and did not name as
// direct, on the indirect side.
//
// Only called from a format that states the direct set *exhaustively*. That
// is the whole precondition: in a file that lists which dependencies the
// project asked for, absence from that list is a statement. In a file that
// does not — yarn v1, poetry.lock, composer.lock — absence means nothing, and
// calling this there would manufacture "indirect" out of silence.
func (g *graph) stateIndirect(all []string) {
	for _, r := range all {
		if !g.direct[r] {
			g.indirect[r] = true
		}
	}
}

// full reports whether the edge budget is spent.
func (g *graph) full() bool {
	if g.edges() >= maxEdges {
		g.truncated = true
		return true
	}
	return false
}

// require records one edge the file states. Stated wins over unsaid: a second
// manifest that names the copy answers what the first left open.
func (g *graph) require(from, to string) {
	if !g.add(from, to) {
		delete(g.unsaid, edge{from, to})
	}
}

// mayRequire records an edge the file leaves open: from requires this package,
// and this copy is one of those it can mean.
func (g *graph) mayRequire(from, to string) {
	if g.add(from, to) {
		g.unsaid[edge{from, to}] = true
	}
}

// link records that one of the copies from can mean requires one of the copies
// to can mean, as copies.named lists them: stated where each is one copy, and
// between all of them as unsaid otherwise.
//
// The file decides how many copies there are on each side and how often it
// repeats a line, so an edge that is already here ends it — the first is only
// ever added together with the rest — and so does a spent budget.
func (g *graph) link(from, to []string) {
	if len(from) == 1 && len(to) == 1 {
		g.require(from[0], to[0])
		return
	}
	for _, f := range from {
		for _, t := range to {
			known := g.count
			g.mayRequire(f, t)
			if g.count == known && f != t {
				return
			}
		}
	}
}

// add records one edge and reports whether it is new, ignoring the self-edges
// some formats emit for a workspace that depends on a sibling by its own name,
// and ignoring an edge this graph already has.
//
// Deduplicated because the same edge arrives by ordinary routes, not odd
// ones: an npm package naming a dependency in both `dependencies` and
// `optionalDependencies`, and — the case manifest.go calls "the normal case,
// not an odd one" — a CycloneDX SBOM merged with the lockfile it was
// generated from. Left in, `rta audit why` drew every route twice and each
// copy spent one of its three hundred nodes.
//
// Scanning the slice rather than keeping a set per package: a package's
// dependency list is tens of entries, and a map per node would cost more than
// it saves at every size this actually sees. Up to wideList, that is — the
// file is untrusted input, and one package whose list names a hundred
// thousand others made the scan quadratic in the file: 0.8 s at forty
// thousand, and around twenty at the edge bound, before any walk. Past it a
// package's list gets the set after all, which is the cost of a list that
// long anyway.
func (g *graph) add(from, to string) bool {
	if from == "" || to == "" || from == to || g.full() {
		return false
	}
	if set := g.wide[from]; set != nil {
		if set[to] {
			return false
		}
		set[to] = true
	} else {
		for _, existing := range g.requires[from] {
			if existing == to {
				return false
			}
		}
	}
	g.requires[from] = append(g.requires[from], to)
	if len(g.requires[from]) == wideList {
		if g.wide == nil {
			g.wide = map[string]map[string]bool{}
		}
		set := make(map[string]bool, 2*wideList)
		for _, t := range g.requires[from] {
			set[t] = true
		}
		g.wide[from] = set
	}
	g.count++
	if g.up != nil {
		g.up.parents = nil // stale now; the next walk rebuilds it
	}
	return true
}

// wideList is how long a package's dependency list grows before add
// stops scanning it. Several times the longest a real package declares.
const wideList = 256

// goModGraph reads the `// indirect` marker, which is the one thing go.mod
// records and every other Go manifest does not.
//
// No edges: go.mod lists the module graph's *requirements*, flattened by MVS,
// and which module pulled in which is knowledge the module cache holds. `go
// mod why` is the command that has it, and the report names it rather than
// guessing.
//
// The marker is recorded against what the build uses, as parseGoMod reports
// it: a module replaced by a fork is listed under the fork's path, and a
// relation kept under the path it was required by would leave the listed one
// with none.
//
// The standard library is direct at the version the file gives it, by the line
// somebody edits to change it.
func goModGraph(text string) graph {
	g := newGraph()
	if version, _, release := goModGo(text); release {
		g.pin(ref("Go", goStdlib), version)
	}
	replaced := goModReplaces(text)
	goModLines(text, func(verb, line, comment string) {
		fields := strings.Fields(line)
		if verb != "require" || len(fields) < 2 || !strings.HasPrefix(fields[1], "v") {
			return
		}
		t, ok := goModBuilds(replaced, fields[0], fields[1])
		if !ok {
			return
		}
		r := ref("Go", t.name)
		if strings.Contains(comment, "indirect") {
			g.indirect[r] = true
		} else {
			g.direct[r] = true
		}
	})
	return g
}

// gemfileGraph reads both blocks a Gemfile.lock carries: the indentation
// under `specs:` is the edge list, and `DEPENDENCIES` at the bottom is what
// the Gemfile itself asked for.
//
// Four spaces is a gem, six is one of its requirements — the same grammar
// parseGemfileLock reads the versions out of. A requirement carries a range and
// Bundler locks one version of a gem, so the copy is the one that is listed.
func gemfileGraph(text string) graph {
	g := newGraph()
	held, a := newCopies(), newAsked()
	type requirement struct{ from, to string }
	var required []requirement
	var declared []string
	const (
		none = iota
		specs
		dependencies
	)
	block, entry := none, ""
	var all []string

	for _, raw := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if indentOf(raw) == 0 {
			block = none
			if trimmed == "DEPENDENCIES" {
				block = dependencies
			}
			entry = ""
			continue
		}
		if indentOf(raw) <= 2 {
			if block != dependencies {
				block = none
				if trimmed == "specs:" {
					block = specs
				}
				entry = ""
				continue
			}
		}
		switch block {
		case dependencies:
			// `rails (~> 7.0)` or `rails` or `rails!` for a git/path gem.
			name, _, _ := strings.Cut(trimmed, " ")
			name = strings.TrimSuffix(name, "!")
			if name != "" {
				declared = append(declared, ref("RubyGems", name))
			}
		case specs:
			name, rest, ok := strings.Cut(trimmed, " (")
			if !ok {
				name = trimmed
			}
			switch indentOf(raw) {
			case 4:
				r := ref("RubyGems", name)
				entry = held.add(r, gemVersion(rest))
				all = append(all, r)
			case 6:
				required = append(required, requirement{entry, ref("RubyGems", name)})
			}
		}
	}
	for _, q := range required {
		g.link([]string{q.from}, held.named(q.to, ""))
	}
	for _, r := range declared {
		g.direct[r] = true
		a.among(held, r, "")
	}
	a.apply(&g)
	if len(g.direct) > 0 {
		g.stateIndirect(all)
	}
	return g
}

// composerGraph reads the `require` map each package carries. The direct set
// is not here — it is in composer.json, which is not a lockfile and is not
// what this reads.
func composerGraph(data []byte) graph {
	var lock struct {
		Packages    []composerGraphPkg `json:"packages"`
		PackagesDev []composerGraphPkg `json:"packages-dev"`
	}
	if err := json.Unmarshal(data, &lock); err != nil {
		return graph{}
	}
	g := newGraph()
	held := newCopies()
	all := append(append([]composerGraphPkg{}, lock.Packages...), lock.PackagesDev...)
	for _, p := range all {
		held.add(ref("Packagist", p.Name), composerVersion(p.Version))
	}
	for _, p := range all {
		if p.Name == "" {
			continue
		}
		from := at(ref("Packagist", p.Name), composerVersion(p.Version))
		for dep := range p.Require {
			// php, ext-*, lib-* and composer-* are platform requirements, not
			// packages — Packagist has never heard of them and a chain running
			// through "php" explains nothing.
			if !strings.Contains(dep, "/") {
				continue
			}
			g.link([]string{from}, held.named(ref("Packagist", dep), ""))
		}
	}
	return g
}

type composerGraphPkg struct {
	Name    string                     `json:"name"`
	Version string                     `json:"version"`
	Require map[string]json.RawMessage `json:"require"`
}

// requirementsGraph reads pip-compile's annotations, and nothing else.
//
// A requirements.txt is three different files wearing one name: something
// hand-written (every line direct), something `pip freeze` produced (no
// structure at all), and something pip-compile generated. Only the third
// records which is which, and it records it exactly:
//
//	flask==3.0.0
//	    # via -r requirements.in
//	click==8.1.7
//	    # via flask
//
// `# via -r <file>` means the project asked for it. `# via <package>` is an
// edge. A file with no annotations produces the zero graph, which is the
// truthful answer for the two shapes that record nothing.
//
// The annotation hangs under one pin, so a file resolved for several Pythons
// states which copy of a package is required, and names what requires it alone.
func requirementsGraph(text string) graph {
	g := newGraph()
	held, a := newCopies(), newAsked()
	type annotation struct{ from, to string }
	var required []annotation
	pkg, version := "", ""
	var all []string
	// inVia gates the continuation lines. pip-compile writes the first source
	// after `# via` and any further ones on their own indented comment lines
	// beneath it, so a bare comment following a pin is only a source when a
	// `via` opened the run. Without the gate, `flask==3.0.0` followed by a
	// human's `# pinned until the 3.1 migration` becomes an edge from a
	// package called "pinned until the 3.1 migration".
	inVia := false
	annotated := false

	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			// Indented, always: pip-compile's annotations hang under the pin
			// they belong to, and a comment at column zero is the file's own
			// header or somebody's note.
			if pkg == "" || indentOf(raw) == 0 {
				continue
			}
			body := strings.TrimSpace(strings.TrimPrefix(line, "#"))
			// "via" as a word, not as a prefix. `# viable replacement pending`
			// under a pin became an edge from a package called "ble replacement
			// pending", and — worse than the nonsense node — set `annotated`,
			// which switches the whole file from "states nothing" to "states a
			// graph" and makes every other line's silence mean "indirect".
			switch rest, isVia := cutWord(body, "via"); {
			case isVia:
				inVia, annotated = true, true
				body = rest
				if body == "" {
					continue
				}
			case !inVia:
				continue
			}
			if projectSource(body) {
				// `-r requirements.in`, `-c constraints.txt`, or the project
				// itself — pip-tools writes `myproject (pyproject.toml)` when
				// the requirement came from the project's own metadata rather
				// than an input file. Read as an edge it invented a package
				// named after a filename and, in a file mixing both shapes,
				// left genuinely direct dependencies to be marked indirect.
				g.direct[ref("PyPI", pkg)] = true
				a.among(held, ref("PyPI", pkg), version)
				continue
			}
			for _, src := range strings.Split(body, ",") {
				if src = strings.TrimSpace(src); src != "" {
					required = append(required, annotation{ref("PyPI", src), at(ref("PyPI", pkg), version)})
				}
			}
			continue
		}
		inVia = false
		if strings.HasPrefix(line, "-") {
			pkg = ""
			continue
		}
		// The reader the inventory goes through, so that both name one copy.
		pinned := parseRequirements(line, "")
		if len(pinned) == 0 {
			pkg = ""
			continue
		}
		pkg, version = pinned[0].name, pinned[0].version
		held.add(ref("PyPI", pkg), version)
		all = append(all, ref("PyPI", pkg))
	}
	for _, q := range required {
		g.link(held.named(q.from, ""), []string{q.to})
	}
	a.apply(&g)
	// A file with no annotations is a hand-written list or a `pip freeze`, and
	// neither records the distinction. Saying nothing is the truthful answer:
	// "every line is direct" is right for one of those shapes and badly wrong
	// for the other, and nothing in the file says which it is looking at.
	if !annotated {
		return graph{}
	}
	if len(g.direct) > 0 {
		g.stateIndirect(all)
	}
	return g
}

// sbomGraph reads CycloneDX's `dependencies` array, which is the one place in
// any of these formats where the graph is a first-class thing the producer
// wrote down on purpose.
//
// Refs are bom-refs — opaque identifiers, conventionally the purl — so they
// are resolved through the component list rather than parsed. A ref that
// names no component is dropped: a chain through an identifier nobody can
// look up is not an explanation.
func sbomGraph(data []byte) graph {
	var b struct {
		BOMFormat string `json:"bomFormat"`
		Metadata  struct {
			Component struct {
				BOMRef string `json:"bom-ref"`
			} `json:"component"`
		} `json:"metadata"`
		Components []struct {
			BOMRef  string `json:"bom-ref"`
			Name    string `json:"name"`
			Version string `json:"version"`
			PURL    string `json:"purl"`
		} `json:"components"`
		Dependencies []struct {
			Ref       string   `json:"ref"`
			DependsOn []string `json:"dependsOn"`
		} `json:"dependencies"`
	}
	if err := json.Unmarshal(data, &b); err != nil || b.BOMFormat == "" {
		return graph{}
	}
	byRef := map[string]string{}
	// Every component listed, not only those that turn up as a dependency
	// ref: a leaf has no entry of its own in the dependencies array, and it
	// is exactly the leaves that "indirect" most needs to be said about.
	var all []string
	for _, c := range b.Components {
		got, ok := fromPURL(c.PURL, "")
		if !ok {
			got = component{name: c.Name, version: c.Version}
		}
		if got.name == "" {
			continue
		}
		r := ref(got.ecosystem, got.name)
		all = append(all, r)
		node := at(r, got.version)
		if c.BOMRef != "" {
			byRef[c.BOMRef] = node
		}
		if c.PURL != "" {
			byRef[c.PURL] = node
		}
	}
	g, a := newGraph(), newAsked()
	root := b.Metadata.Component.BOMRef
	for _, d := range b.Dependencies {
		from, known := byRef[d.Ref]
		for _, on := range d.DependsOn {
			to, ok := byRef[on]
			if !ok {
				continue
			}
			if d.Ref == root && root != "" {
				r, version := copyOf(to)
				g.direct[r] = true
				if version != "" {
					a.found(r, version)
				} else {
					a.missing(r)
				}
				continue
			}
			if known {
				g.require(from, to)
			}
		}
	}
	a.apply(&g)
	if len(g.direct) > 0 {
		g.stateIndirect(all)
	}
	return g
}

// specSeparator finds the `@` that divides a yarn entry's name from its range.
//
// The *first* one after a leading scope, never the last. A Berry resolution
// embeds a second `name@range` inside itself —
//
//	"fsevents@patch:fsevents@npm%3A2.3.2#optional!builtin<compat/fsevents>":
//
// — so the last `@` sits inside the resolution and the name came out as
// `fsevents@patch:fsevents`: a package that does not exist, printed in a
// security report as the thing that pulled a vulnerable one in, while the real
// fsevents node got no edges at all. `patch:` entries are routine in Berry
// lockfiles, and `resolutions` overrides produce the same shape.
//
// Returns -1 when there is no separator. A leading `@` is a scope and is never
// it, which is why the search starts at one.
func specSeparator(spec string) int {
	if len(spec) < 2 {
		return -1
	}
	i := strings.IndexByte(spec[1:], '@')
	if i < 0 {
		return -1
	}
	return i + 1
}

// cutWord strips a leading word and the space after it, and reports whether
// the word was there as a word rather than as the start of a longer one.
func cutWord(s, word string) (string, bool) {
	if s == word {
		return "", true
	}
	if rest, ok := strings.CutPrefix(s, word+" "); ok {
		return strings.TrimSpace(rest), true
	}
	return s, false
}

// projectSource reports whether a pip-compile `# via` source is the project
// itself rather than another package.
//
// Two shapes: an input file (`-r requirements.in`, `-c constraints.txt`) and
// the project's own metadata, which pip-tools writes as the project name
// followed by the file it read — `myproject (pyproject.toml)`.
func projectSource(src string) bool {
	if strings.HasPrefix(src, "-r ") || strings.HasPrefix(src, "-c ") {
		return true
	}
	for _, f := range []string{"(pyproject.toml)", "(setup.py)", "(setup.cfg)"} {
		if strings.HasSuffix(src, f) {
			return true
		}
	}
	return false
}
