package audit

import (
	"encoding/json"
	"strings"

	"github.com/this-is-tobi/rta/internal/jsonc"
)

// The JavaScript lockfiles: npm's package-lock, pnpm-lock, yarn.lock and
// bun.lock each record the dependency graph their installer resolved, in
// four different shapes that answer the same question.

// npmLockGraph reads lockfile v2/v3, whose `packages` map carries both halves:
// the root entry names what the project asked for, and every other entry
// names what it in turn requires.
//
// v1 has no such map, and is npmV1Graph's to read.
type npmLockGraphFile struct {
	Packages map[string]struct {
		// Name is written only for a copy an alias installed; see npmAlias.
		Name                 string                     `json:"name"`
		Version              string                     `json:"version"`
		Dependencies         map[string]json.RawMessage `json:"dependencies"`
		DevDependencies      map[string]json.RawMessage `json:"devDependencies"`
		OptionalDependencies map[string]json.RawMessage `json:"optionalDependencies"`
		PeerDependencies     map[string]json.RawMessage `json:"peerDependencies"`
		Link                 bool                       `json:"link"`
	} `json:"packages"`
}

func npmLockGraph(data []byte) graph {
	var lock npmLockGraphFile
	if err := json.Unmarshal(data, &lock); err != nil {
		return graph{}
	}
	if len(lock.Packages) == 0 {
		return npmV1Graph(data)
	}
	g := newGraph()
	var all []string
	// What the root and each workspace asked for, recorded **against the
	// manifest that asked** — and, second pass, the copy each of those
	// declarations actually resolved to.
	//
	// Attribution rather than a flat set of names, because npm hoists exactly
	// one copy to the top and leaves the rest nested beside whoever asked for
	// them. `node_modules/<name>` is therefore whichever declaration won that
	// race, which need not be the root's and need not be the one being looked
	// at. Verified against a lockfile npm wrote: two workspaces asking for
	// `commander` at `^7.2.0` and `^11.0.0` put 7.2.0 at `node_modules/commander`
	// and 11.1.0 at `packages/toolkit/node_modules/commander`.
	type declaration struct{ from, name string }
	var declared []declaration
	// Every installed copy's key by its path, for the resolution walks below.
	installed := map[string]string{}
	for path, pkg := range lock.Packages {
		name, inTree := npmPackageName(path)
		if !inTree {
			// The root entry ("") and each workspace entry (a path with no
			// node_modules segment) name what somebody wrote in a package.json,
			// which is the definition of a direct dependency.
			for _, set := range []map[string]json.RawMessage{
				pkg.Dependencies, pkg.DevDependencies, pkg.OptionalDependencies,
			} {
				for dep := range set {
					declared = append(declared, declaration{from: path, name: dep})
				}
			}
			continue
		}
		// The package, not the path's last segment: an alias installs lodash at
		// node_modules/old-lodash, and every declaration and edge naming
		// old-lodash means that copy of lodash. Named by the path, the graph
		// held a package the inventory — which reads the entry's name — never
		// lists, and `audit why lodash` found no route to the copy it reported.
		if pkg.Name != "" {
			name = pkg.Name
		}
		// A `link: true` entry is a symlink into a workspace, not an installed
		// copy: npm writes `node_modules/@acme/app` pointing at `packages/app`,
		// with no version. It is in the way of a lookup all the same: what
		// stands nearer than the registry's copy is what is loaded. Counted as
		// installed it landed in `all`, so stateIndirect marked the project's
		// own workspace package "indirect".
		installed[path] = at(ref("npm", name), pkg.Version)
		if !pkg.Link {
			all = append(all, ref("npm", name))
		}
	}
	walk := lookup{left: lookupBudget, nested: map[string]bool{}}
	for path := range installed {
		if name, _ := npmPackageName(path); path != "node_modules/"+name {
			walk.nested[name] = true
		}
	}
	// What the project asked for before what its packages require: where the
	// budget does not reach both, the first is the half somebody acts on.
	a := newAsked()
	for _, d := range declared {
		to, ok := walk.npm(installed, d.from, d.name)
		if !ok {
			to = ref("npm", d.name)
		}
		r, version := copyOf(to)
		g.direct[r] = true
		// Only a real version. An entry that records none — npm writes one
		// for a link, a bundled dependency, or a resolution it could not pin
		// — would otherwise resolve *successfully* to the empty string, and
		// pin() then marks the name pinned while leaving directAt empty, so
		// relation takes the pinned branch, matches nothing, and answers
		// "indirect" for a package the root package.json names. Every sibling
		// parser already refuses an empty version here.
		if version != "" {
			a.found(r, version)
		} else {
			a.missing(r)
		}
	}
	for path, pkg := range lock.Packages {
		from, ok := installed[path]
		if !ok || pkg.Link {
			continue
		}
		// devDependencies of an installed package are not installed, so they
		// are not why anything is in this tree. peerDependencies are, when
		// they resolve — and an unresolved peer simply has no node of its own
		// for the chain to reach: another copy of it, out of this package's
		// reach, is not the one it loads.
		for _, set := range []map[string]json.RawMessage{
			pkg.Dependencies, pkg.OptionalDependencies, pkg.PeerDependencies,
		} {
			for dep := range set {
				to, ok := walk.npm(installed, path, dep)
				if !ok {
					to = ref("npm", dep)
				}
				g.require(from, to)
			}
		}
	}
	a.apply(&g)
	g.stateIndirect(all)
	// A declaration the budget left unresolved has no pin, so relation falls
	// back to what the name alone says — and the report says the structure
	// was not read whole, rather than let that read like a stated answer.
	g.truncated = g.truncated || walk.cut
	return g
}

// lookup resolves what a manifest names by Node's own rule, within a budget:
// the declarations of the project, and what each installed copy requires.
//
// **The budget is the file's shape, not its size.** Each step up builds the
// path of one more ancestor to look in, so a declaration costs its manifest's
// depth times its path's length — nothing for a real workspace, "packages/app"
// three steps up, and cubic in the file for one somebody wrote to be walked:
// a workspace entry thousands of directories deep that declares thousands of
// packages. Measured at 140 ms for 13 KB and doubling the file multiplying
// it by six, so a lockfile of a few hundred kilobytes, on a checkout audit.deps
// reads over MCP with no grant, held the call for minutes. A real lockfile
// builds well under a megabyte of these paths; one that spends the budget
// gets the rest of its declarations unresolved and the lookup marked cut.
type lookup struct {
	left int  // bytes of candidate paths still to be built
	cut  bool // a resolution was abandoned for the budget
	// nested names what is installed anywhere but at the top of the tree. For
	// any other name the top is the only place to look, whoever asks, and a
	// walk per edge is a cost the budget is better kept for.
	nested map[string]bool
}

// lookupBudget is what one lockfile's resolutions may build between them.
const lookupBudget = 32 << 20

// spend takes the cost of a path from the budget, and reports whether there
// was that much left. Asked before the path is built, so the step that would
// overspend costs nothing.
func (w *lookup) spend(cost int) bool {
	if cost > w.left {
		w.left, w.cut = 0, true
		return false
	}
	w.left -= cost
	return true
}

// npm finds the copy one manifest's declaration resolved to, by walking
// Node's own lookup: the nearest node_modules holding the name, starting beside
// the manifest that declared it and rising to the root. `from` is the
// manifest's own key — "" for the root, "packages/app" for a workspace, an
// installed copy's path for what it requires. It returns what installed holds
// there.
func (w *lookup) npm(installed map[string]string, from, name string) (string, bool) {
	if !w.nested[name] {
		from = ""
	}
	for dir := from; ; {
		if !w.spend(len(dir) + len("/node_modules/") + len(name)) {
			return "", false
		}
		key := "node_modules/" + name
		if dir != "" {
			key = dir + "/" + key
		}
		if node, ok := installed[key]; ok {
			return node, true
		}
		if dir == "" {
			return "", false
		}
		if i := strings.LastIndexByte(dir, '/'); i >= 0 {
			dir = dir[:i]
		} else {
			dir = ""
		}
	}
}

// npmV1Copy is one installed copy of a v1 lockfile, and where it stands: under
// `in`, the copy whose `dependencies` hold it. The project itself is the one
// that stands nowhere.
type npmV1Copy struct {
	node     string
	in       *npmV1Copy
	holds    map[string]npmV1Dependency
	requires json.RawMessage
}

// npmV1Graph reads the `requires` of lockfile v1. What they hold is ranges, and
// none has to be resolved: the nested `dependencies` are npm's own layout of
// node_modules, so the copy a name means is where Node would find it.
//
// Nothing is direct or indirect here. The file lists the hoisted copies and not
// which of them package.json asks for, and one that nothing requires may as
// well be left over.
func npmV1Graph(data []byte) graph {
	var lock npmLock
	if err := json.Unmarshal(data, &lock); err != nil || len(lock.Dependencies) == 0 {
		return graph{} // not a package lock at all, or one of nothing
	}
	walk := lookup{left: lookupBudget, nested: map[string]bool{}}
	root := &npmV1Copy{holds: lock.Dependencies}
	copies := []*npmV1Copy{root}
	for i := 0; i < len(copies); i++ {
		for name, pkg := range copies[i].holds {
			copies = append(copies, &npmV1Copy{
				node: pkg.node(name), in: copies[i], holds: pkg.Dependencies, requires: pkg.Requires,
			})
			if i > 0 {
				walk.nested[name] = true
			}
		}
	}
	g := newGraph()
	for _, c := range copies[1:] {
		var requires map[string]json.RawMessage
		if json.Unmarshal(c.requires, &requires) != nil {
			continue // none, or the bare `true` npm writes for the project
		}
		for dep := range requires {
			from := c
			if !walk.nested[dep] {
				from = root
			}
			to, ok := walk.npmV1(from, dep)
			if !ok {
				to = ref("npm", dep)
			}
			g.require(c.node, to)
		}
	}
	g.truncated = g.truncated || walk.cut
	return g
}

// npmV1 is npm for a v1 tree: the nearest `dependencies` that holds the name,
// from the copy that requires it outwards. A step is priced as the path it
// stands for, because a tree nested thousands deep is as cheap to write here.
func (w *lookup) npmV1(from *npmV1Copy, name string) (string, bool) {
	for c := from; c != nil; c = c.in {
		if !w.spend(len("/node_modules/") + len(name)) {
			return "", false
		}
		if pkg, ok := c.holds[name]; ok {
			return pkg.node(name), true
		}
	}
	return "", false
}

// npmPackageName reads a `packages` key. The bool says whether the key names
// something installed into a node_modules tree, as opposed to the project's
// own root or one of its workspaces.
func npmPackageName(path string) (string, bool) {
	i := strings.LastIndex(path, "node_modules/")
	if i < 0 {
		return path, false
	}
	return path[i+len("node_modules/"):], true
}

// pnpmGraph reads the blocks pnpm splits the answer across: `importers:` says
// what each workspace asked for, and `snapshots:` (v9) or `packages:` (v5/v6)
// says what each package pulled in.
//
// Indentation is the grammar, as it is for every pnpm version: the block at
// column zero, its entries at two, their `dependencies:` at four, and the
// dependencies themselves at six.
//
// **Except in a v5/v6 lockfile for a project that is not a monorepo**, which
// omits `importers:` entirely and writes the root's own `dependencies:` at
// column zero instead — one indentation level up from everything above.
// Reading only `importers:` meant every package in such a file came back
// "the format did not say" when the format said it on line three: measured on
// a real vitepress project, 88 components and not one relation among them.
// It is the single most common pnpm layout there is, since most projects are
// one project.
func pnpmGraph(text string) graph {
	g := newGraph()
	const (
		none = iota
		importers
		packages
		rootDeps
	)
	block, entry, inDeps := none, "", false
	importing := ""
	var all []string
	// resolved pins the dependency being read to the version val says
	// satisfied it. Under an alias val names the package as well —
	// `string-width@4.2.3` for a string-width-cjs — and that package is the
	// one the project asked for, so it takes the mark and the pin. The alias
	// keeps its mark too: nothing is installed under it, so it relates
	// nothing.
	resolved := func(val string) {
		if c, ok := pnpmAlias(val); ok {
			importing = ref("npm", c.name)
			g.direct[importing] = true
			g.pin(importing, c.version)
			return
		}
		if v := pnpmVersion(val); v != "" {
			g.pin(importing, v)
		}
	}

	for _, raw := range strings.Split(text, "\n") {
		if strings.TrimSpace(raw) == "" || strings.HasPrefix(strings.TrimSpace(raw), "#") {
			continue
		}
		if raw[0] != ' ' && raw[0] != '\t' {
			switch strings.TrimSpace(raw) {
			case "importers:":
				block = importers
			case "packages:", "snapshots:":
				// v9 writes both: `packages:` holds resolutions and
				// `snapshots:` holds the edges. Reading both is harmless —
				// `packages:` simply has no dependencies block to find — and
				// it is what makes one scanner serve three lockfile versions.
				block = packages
			case "dependencies:", "devDependencies:", "optionalDependencies:":
				// The root importer of a single-project v5/v6 file. A monorepo
				// never reaches here: its equivalent lines live under
				// `importers:` at indent four.
				block = rootDeps
			default:
				block = none
			}
			entry, inDeps = "", false
			continue
		}
		if block == none {
			continue
		}
		switch indentOf(raw) {
		case 2:
			key := strings.TrimSuffix(strings.TrimSpace(raw), ":")
			inDeps, importing = false, ""
			if block == rootDeps {
				// v5 writes the resolved version inline (`vite: 4.0.0(x@1)`);
				// v6 leaves the value empty and puts `specifier:`/`version:`
				// at indent four. Both name the package here.
				name, val, _ := strings.Cut(strings.TrimSpace(raw), ":")
				name = strings.Trim(strings.TrimSpace(name), `'"`)
				if name == "" {
					continue
				}
				importing = ref("npm", name)
				g.direct[importing] = true
				resolved(val)
				continue
			}
			if block == importers {
				entry = key // a workspace path; its identity does not matter
				continue
			}
			if c, ok := pnpmComponent(key, ""); ok {
				entry = at(ref("npm", c.name), c.version)
				all = append(all, ref("npm", c.name))
			} else {
				entry = ""
			}
		case 4:
			if block == rootDeps {
				// The v6 root importer's `version:`, the counterpart of the
				// indent-eight line below.
				if importing == "" {
					continue
				}
				key, val, ok := strings.Cut(strings.TrimSpace(raw), ":")
				if ok && strings.TrimSpace(key) == "version" {
					resolved(val)
				}
				continue
			}
			// optionalDependencies are installed when they resolve, so they
			// explain a package's presence. peerDependencies under `packages:`
			// are a declaration about the consumer, not an install, and pnpm
			// records the resolved ones under snapshots anyway.
			switch strings.TrimSpace(raw) {
			case "dependencies:", "optionalDependencies:", "devDependencies:":
				inDeps = true
			default:
				inDeps = false
			}
		case 6:
			if !inDeps || entry == "" {
				continue
			}
			name, val, ok := strings.Cut(strings.TrimSpace(raw), ":")
			if !ok {
				continue
			}
			name = strings.Trim(strings.TrimSpace(name), `'"`)
			if name == "" {
				continue
			}
			if block == importers {
				g.direct[ref("npm", name)] = true
				// Held so the `version:` line two below can pin it. v5 writes
				// the version here instead.
				importing = ref("npm", name)
				resolved(val)
			} else {
				// A value that is not a version is a directory, a tarball or
				// a repository, none of which is a copy the inventory lists:
				// the name alone, so that the registry's copy of it is not
				// said to be the one required.
				to, version := ref("npm", name), pnpmVersion(val)
				if c, ok := pnpmAlias(val); ok {
					to, version = ref("npm", c.name), c.version
				}
				if !isVersionish(version) {
					version = ""
				}
				g.require(entry, at(to, version))
			}
		case 8:
			// An importer's dependency states which version satisfied it —
			// `version: 4.17.1(peer@1.0.0)` — which is the one thing that tells
			// the copy the project asked for from another copy of the same name
			// that something else dragged in.
			if block != importers || importing == "" {
				continue
			}
			key, val, ok := strings.Cut(strings.TrimSpace(raw), ":")
			if !ok || strings.TrimSpace(key) != "version" {
				continue
			}
			resolved(val)
		}
	}
	// Only a block that states the direct set makes it exhaustive. A lockfile
	// carrying packages and neither an importers block nor a root dependency
	// block is a fragment, and inferring "indirect" from it would be inferring
	// from silence.
	if len(g.direct) > 0 {
		g.stateIndirect(all)
	}
	return g
}

// pnpmVersion reads the resolved version off a pnpm `version:` value, dropping
// the peer-dependency suffix — `4.17.1(peer@1.0.0)` in v6 and v9, and
// `4.0.0_@types+node@20.11.0` in v5, both of which name the build rather than
// the version. Empty when there is nothing there, which is v6's own shape for
// a dependency whose version sits on the next line.
//
// Cutting at `_` is safe rather than a guess: semver permits `_` nowhere — not
// in the version core, not in a pre-release, and not in build metadata, which
// is alphanumerics and hyphens only. Left in, the suffix made the pin name a
// version no component could ever carry, which relation reads as "every copy
// of this package is somebody else's" — the same wrong answer the workspace
// fix above exists to remove.
func pnpmVersion(val string) string {
	v := strings.Trim(strings.TrimSpace(val), `'"`)
	if i := strings.IndexAny(v, "(_"); i > 0 {
		v = v[:i]
	}
	return v
}

// pnpmAlias reads the package a pnpm dependency's value names, which it does
// only for a copy an alias installed: `string-width@4.2.3` in v9,
// `/string-width@4.2.3` in v6, `/string-width/4.2.3` in v5, where any other
// dependency's value is its version alone — which starts with a digit.
func pnpmAlias(val string) (component, bool) {
	v := strings.Trim(strings.TrimSpace(val), `'"`)
	if v == "" || v[0] >= '0' && v[0] <= '9' {
		return component{}, false
	}
	return pnpmComponent(v, "")
}

// yarnGraph reads the `dependencies:` sub-block both yarn dialects write
// under an entry, and — for Berry, which records them — the workspace entries
// that say what the project itself asked for.
//
//	v1      "express@^4.17.1":        then    dependencies:\n    qs "6.7.0"
//	berry   "express@npm:^4.17.1":    then    dependencies:\n    qs: "npm:6.7.0"
//
// **The range is the entry's own key**: `qs "6.7.0"` under a package is
// satisfied by the entry whose specs hold qs@6.7.0, and that entry's version is
// the copy. Collected as the file is read and looked up at the end, because an
// entry can come before or after what wants it. A range no entry has for a key,
// which a `resolutions` override leaves behind, is answered as a format that
// states no copy is.
func yarnGraph(text string) graph {
	g := newGraph()
	type yarnEntry struct {
		ref, version string
		// workspace marks the project's own package. What it requires is what
		// the project asked for — the one place a yarn.lock states it.
		workspace bool
	}
	type yarnDep struct {
		from      *yarnEntry
		name, rng string // as written: under an alias, the name is not the package's
	}
	var entries []*yarnEntry
	var deps []yarnDep
	bySpec := map[string]*yarnEntry{}
	var entry *yarnEntry
	inDeps := false

	for _, raw := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if raw[0] != ' ' && raw[0] != '\t' {
			entry, inDeps = nil, false
			if !strings.HasSuffix(trimmed, ":") {
				continue
			}
			var specs []string
			for _, one := range strings.Split(strings.TrimSuffix(trimmed, ":"), ",") {
				if one = strings.Trim(strings.TrimSpace(one), `'"`); one != "" {
					specs = append(specs, one)
				}
			}
			if len(specs) == 0 || specs[0] == "__metadata" {
				continue
			}
			sep := specSeparator(specs[0])
			if sep <= 0 {
				continue
			}
			name, rng := specs[0][:sep], specs[0][sep+1:]
			if real, _, ok := npmAlias(rng); ok {
				name = real
			}
			entry = &yarnEntry{ref: ref("npm", name), workspace: strings.HasPrefix(rng, "workspace:")}
			entries = append(entries, entry)
			for _, one := range specs {
				bySpec[one] = entry
			}
			continue
		}
		if entry == nil {
			continue
		}
		switch indentOf(raw) {
		case 2:
			// `version "6.7.0"` (v1) or `version: 6.7.0` (berry).
			if val, ok := strings.CutPrefix(trimmed, "version"); ok && entry.version == "" {
				entry.version = strings.Trim(strings.TrimSpace(strings.TrimPrefix(val, ":")), `'"`)
			}
			switch strings.TrimPrefix(trimmed, "\"") {
			case "dependencies:", "optionalDependencies:", "dependencies\":":
				inDeps = true
			default:
				inDeps = false
			}
		case 4:
			if !inDeps {
				continue
			}
			// `qs "6.7.0"` (v1) or `qs: "npm:6.7.0"` (berry). The name is
			// everything before the first colon-or-space that is not part of a
			// scope, and a scope's @ is at position zero.
			name, value := trimmed, ""
			if i := strings.IndexAny(name[1:], ": "); i >= 0 {
				name, value = name[:i+1], name[i+1:]
			}
			name = strings.Trim(strings.TrimSuffix(name, ":"), `'"`)
			if name == "" {
				continue
			}
			rng := strings.Trim(strings.TrimSpace(strings.TrimPrefix(value, ":")), `'"`)
			deps = append(deps, yarnDep{from: entry, name: name, rng: rng})
		}
	}

	held, a := newCopies(), newAsked()
	var all []string
	for _, e := range entries {
		if !e.workspace {
			held.add(e.ref, e.version)
			all = append(all, e.ref)
		}
	}
	for _, d := range deps {
		// Under an alias, `string-width-cjs "npm:string-width@^4.2.0"`, the
		// package required is the one the value names.
		pkg := ref("npm", d.name)
		if real, _, ok := npmAlias(d.rng); ok {
			pkg = ref("npm", real)
		}
		meant := []string{pkg}
		to, ok := bySpec[d.name+"@"+d.rng]
		if !ok {
			// Berry wrote a registry's range without its protocol in a
			// dependency before it did in a key.
			to, ok = bySpec[d.name+"@npm:"+d.rng]
		}
		switch {
		case ok:
			meant = []string{at(to.ref, to.version)}
		case !strings.HasPrefix(d.rng, "workspace:"):
			meant = held.named(pkg, "")
		}
		if !d.from.workspace {
			g.link([]string{at(d.from.ref, d.from.version)}, meant)
			continue
		}
		r, version := copyOf(meant[0])
		g.direct[r] = true
		if ok && version != "" {
			a.found(r, version)
		} else {
			a.missing(r)
		}
	}
	a.apply(&g)
	if len(g.direct) > 0 {
		g.stateIndirect(all)
	}
	return g
}

// bunLockGraphFile is bun's text lockfile. A package entry is a positional
// array whose third element, when present, is the object holding its
// dependency maps.
type bunLockGraphFile struct {
	Workspaces map[string]struct {
		// Name is the workspace's own package name, which is how bun keys the
		// copies installed for it — see bunResolve.
		Name                 string                     `json:"name"`
		Dependencies         map[string]json.RawMessage `json:"dependencies"`
		DevDependencies      map[string]json.RawMessage `json:"devDependencies"`
		OptionalDependencies map[string]json.RawMessage `json:"optionalDependencies"`
	} `json:"workspaces"`
	Packages map[string][]json.RawMessage `json:"packages"`
}

func bunGraph(data []byte) graph {
	var lock bunLockGraphFile
	if err := json.Unmarshal(jsonc.Strip(data), &lock); err != nil {
		return graph{}
	}
	g := newGraph()
	// Recorded against what asked, for the reason npmLockGraph gives at
	// length: one copy is hoisted and the rest are nested, so the hoisted one
	// is not necessarily the one any given workspace or package gets. name is
	// the key the declaration is made under, which is the key bun installs it
	// under too; pkg is the package it names, which differs from it under an
	// alias.
	type declaration struct{ owner, name, pkg string }
	var declared, required []declaration
	for path, ws := range lock.Workspaces {
		// The root workspace's copies are the hoisted ones — bun writes them
		// under the bare name, never under the root package's name. Verified
		// against a lockfile bun wrote with the root and two workspaces all
		// declaring the same package.
		owner := ws.Name
		if path == "" {
			owner = ""
		}
		for _, set := range []map[string]json.RawMessage{
			ws.Dependencies, ws.DevDependencies, ws.OptionalDependencies,
		} {
			for dep, rng := range set {
				pkg := bunDependency(dep, rng)
				g.direct[ref("npm", pkg)] = true
				declared = append(declared, declaration{owner: owner, name: dep, pkg: pkg})
			}
		}
	}
	var all []string
	// Every resolved copy by its lockfile key, for lookup.bun.
	installed := map[string]string{}
	walk := lookup{left: lookupBudget, nested: map[string]bool{}}
	for key, entry := range lock.Packages {
		if len(entry) == 0 {
			continue
		}
		var spec string
		if err := json.Unmarshal(entry[0], &spec); err != nil {
			continue
		}
		name, version, ok := bunSpec(spec)
		if !ok {
			continue
		}
		// The name it is installed under is the last of the key's, and the
		// whole of it at the top.
		if holder, last := bunHolder(key); holder != "" {
			walk.nested[last] = true
		}
		if !isVersionish(version) {
			// A workspace, not a package: in the way of a lookup all the same.
			installed[key] = ref("npm", name)
			continue
		}
		all = append(all, ref("npm", name))
		installed[key] = at(ref("npm", name), version)
		if len(entry) < 3 {
			continue
		}
		var meta struct {
			Dependencies         map[string]json.RawMessage `json:"dependencies"`
			OptionalDependencies map[string]json.RawMessage `json:"optionalDependencies"`
			PeerDependencies     map[string]json.RawMessage `json:"peerDependencies"`
		}
		if err := json.Unmarshal(entry[2], &meta); err != nil {
			continue
		}
		for _, set := range []map[string]json.RawMessage{
			meta.Dependencies, meta.OptionalDependencies, meta.PeerDependencies,
		} {
			for dep, rng := range set {
				required = append(required, declaration{owner: key, name: dep, pkg: bunDependency(dep, rng)})
			}
		}
	}
	a := newAsked()
	for _, d := range declared {
		to, _ := walk.bun(installed, d.owner, d.name)
		if _, version := copyOf(to); version != "" {
			a.found(ref("npm", d.pkg), version)
		} else {
			a.missing(ref("npm", d.pkg))
		}
	}
	for _, d := range required {
		to, ok := walk.bun(installed, d.owner, d.name)
		if !ok {
			to = ref("npm", d.pkg)
		}
		g.require(installed[d.owner], to)
	}
	a.apply(&g)
	if len(g.direct) > 0 {
		g.stateIndirect(all)
	}
	g.truncated = g.truncated || walk.cut
	return g
}

// bunDependency is the package a bun.lock dependency map names under key
// dep: dep itself, or under an alias the package its range names —
// `"string-width-cjs": "npm:string-width@^4.2.0"`.
func bunDependency(dep string, rng json.RawMessage) string {
	var s string
	if json.Unmarshal(rng, &s) == nil {
		if real, _, ok := npmAlias(s); ok {
			return real
		}
	}
	return dep
}

// bun finds the copy one declaration resolved to, by the key bun writes it
// under in installed: Node's lookup again, over keys that leave node_modules
// out.
//
// bun keys a hoisted package by its bare name and every other copy by the
// *package name* of whatever holds it — "commander" against
// "@acme/toolkit/commander", not by the workspace's directory — and one held
// deeper by every holder down to it. So a copy is looked for under the key of
// what asks, then under each of its holders in turn, and the hoisted one
// answers when none of them needed a copy of its own.
func (w *lookup) bun(installed map[string]string, owner, name string) (string, bool) {
	if !w.nested[name] {
		owner = ""
	}
	for {
		if !w.spend(len(owner) + len("/") + len(name)) {
			return "", false
		}
		key := name
		if owner != "" {
			key = owner + "/" + name
		}
		if node, ok := installed[key]; ok {
			return node, true
		}
		if owner == "" {
			return "", false
		}
		owner, _ = bunHolder(owner)
	}
}

// bunHolder divides a bun.lock key into the key of what holds the copy, empty
// at the top, and the name the copy is installed under. A scope is one name
// with what follows it: "@acme/toolkit/commander" is held by @acme/toolkit,
// and "@acme" holds nothing.
func bunHolder(key string) (holder, name string) {
	i := strings.LastIndexByte(key, '/')
	if i < 0 {
		return "", key
	}
	if j := strings.LastIndexByte(key[:i], '/'); key[j+1] == '@' {
		i = j
	}
	if i < 0 {
		return "", key
	}
	return key[:i], key[i+1:]
}
