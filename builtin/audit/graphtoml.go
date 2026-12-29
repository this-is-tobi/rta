package audit

import (
	"slices"
	"strings"
)

// The TOML manifests — Cargo and the pyproject family — which share a
// syntax and differ in where the dependencies live.

// tomlGraph reads the [[package]] records uv, Poetry and Cargo share, and the
// three different ways they write an edge down:
//
//	Cargo   dependencies = ["bar", "baz 1.0.0"]
//	uv      dependencies = [{ name = "click" }, { name = "numpy", version = "1.26.4" }]
//	Poetry  [package.dependencies]\nclick = ">=8.1.3"
//
// Cargo and uv give the version where the file holds several of the package,
// so the copy is stated. Poetry gives the range it asked for, whichever it got.
//
// One scanner rather than three, because the framing — a record opened by
// [[package]], a name, a source that says whether it is the project's own —
// is identical, and three near-identical scanners is how two of them come to
// disagree about what closes a record.
func tomlGraph(text, ecosystem string, flavour tomlFlavour) graph {
	g := newGraph()
	held, a := newCopies(), newAsked()
	var all []string
	name, version := "", ""
	hasSource, sourceKeys, sourceType := false, []string(nil), ""
	var deps []tomlDep
	// Kept until every record is read: which copy a name means is known only
	// once every copy is.
	type record struct {
		from    string
		project bool
		deps    []tomlDep
	}
	var records []record
	inArray, inPoetryDeps := false, false
	// inGroups is whether the lines being read are uv's lists by group: what a
	// record requires for development, or for an extra somebody turned on.
	inGroups := false
	// own is whether the lines being read describe the record itself: the
	// [[package]] table, or its [package.source]. See parseTOMLLock.
	own := false

	flush := func() {
		if name != "" {
			from := ref(ecosystem, name)
			// **Which records are "the project" is a per-format question**, and
			// answering it for all three at once got poetry exactly backwards.
			//
			// Cargo's workspace member is the entry with no source; uv's root
			// is `source = { virtual = "." }` and its workspace members are
			// `{ editable = "…" }` — for both, what the record requires is what
			// the project asked for. **poetry.lock has no such record at all**,
			// which is why this file's own table says its direct set lives in
			// pyproject.toml. Its local entries are *path dependencies* — a
			// sibling library, not the project — so treating one as the project
			// put that library's dependencies into the direct set and, worse,
			// switched on stateIndirect for the whole file, which then marked
			// every genuine top-level dependency "indirect". Both halves of the
			// answer inverted, from a file that states neither.
			project := false
			switch flavour {
			case cargoLock:
				project = !hasSource
			case uvLock:
				project = hasAny(sourceKeys, "virtual", "editable")
			}
			local := project || sourceType == "directory" || sourceType == "file" ||
				hasAny(sourceKeys, "directory", "path", "file")
			// A local library is still a node with edges — it is how its own
			// dependencies got here — it is just not on any registry, so it is
			// not something to count or ask OSV about.
			if !local {
				all = append(all, from)
			}
			records = append(records, record{held.add(from, version), project, deps})
		}
		name, version, hasSource, sourceKeys, sourceType, deps = "", "", false, nil, "", nil
		inArray, inPoetryDeps, inGroups = false, false, false
	}

	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if inArray {
			if line == "]" || strings.HasPrefix(line, "]") {
				inArray = false
				continue
			}
			deps = append(deps, tomlDeps(line)...)
			continue
		}
		switch {
		case line == "[[package]]":
			flush()
			own = true
			continue
		case strings.HasPrefix(line, "[package.dependencies]"):
			inPoetryDeps, inGroups, own = true, false, false
			continue
		case strings.HasPrefix(line, "[package.") || strings.HasPrefix(line, "[[package."):
			inPoetryDeps, own = false, line == "[package.source]"
			inGroups = slices.Contains(uvGroupTables, line)
			continue
		case strings.HasPrefix(line, "["):
			flush()
			own = false
			continue
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if inPoetryDeps {
			// Every key in this subtable is a package name; the value is the
			// range, which is exactly what this does not try to resolve. A line
			// that opens a table is one of several ranges under the name above.
			if !strings.HasPrefix(key, "{") {
				deps = append(deps, tomlDep{name: strings.Trim(key, `"'`)})
			}
			continue
		}
		// The record's own keys only, for the reason parseTOMLLock gives: an
		// extra named `virtual` under [package.optional-dependencies] made a
		// uv package the project, and its dependencies the direct set.
		if inGroups {
			// The key is the group's name, and the list is one of dependencies.
			key = "dependencies"
		} else if !own {
			continue
		}
		switch key {
		case "name":
			if name == "" {
				name = strings.Trim(val, `"'`)
			}
		case "version":
			if version == "" {
				version = strings.Trim(val, `"'`)
			}
		case "source":
			hasSource = true
			sourceKeys = inlineKeys(val)
		case "dependencies":
			if val == "[" || val == "[]" {
				inArray = val == "["
				continue
			}
			deps = append(deps, tomlDeps(val)...)
		case "type":
			// Poetry's [package.source] discriminator, read as a whole value.
			sourceType = strings.Trim(val, `"'`)
		case "path", "editable", "virtual", "directory":
			sourceKeys = append(sourceKeys, key)
		}
	}
	flush()
	for _, rec := range records {
		for _, d := range rec.deps {
			r := ref(ecosystem, d.name)
			if rec.project {
				g.direct[r] = true
				a.among(held, r, d.version)
				continue
			}
			g.link([]string{rec.from}, held.named(r, d.version))
		}
	}
	a.apply(&g)
	// **Cargo and uv state the project's own dependencies; poetry does not.**
	// The gate used to be `len(g.direct) > 0`, which reads "some record in this
	// file happened to be local" as "this format states the direct set
	// exhaustively" — precisely what stateIndirect's own contract forbids. One
	// path dependency in a poetry monorepo was enough to make the whole file
	// claim a split it never states.
	if flavour != poetryLock {
		g.stateIndirect(all)
	}
	return g
}

// tomlFlavour names which of the three formats sharing this scanner is being
// read. They agree on the framing — a record opened by [[package]], a name, a
// source — and disagree about the one thing this file most has to get right:
// which record, if any, is the project itself.
type tomlFlavour int

const (
	cargoLock tomlFlavour = iota
	uvLock
	poetryLock
)

// uvGroupTables are the tables of a uv record that list more of what it
// requires. A person writes them in pyproject.toml as they do its dependencies:
// left out, pytest was said to be pulled in by something, in a project whose
// `dev` group names it. The third is what uv also reads for the first.
//
// [package.metadata] repeats both with the ranges asked for, which is not what
// was resolved.
var uvGroupTables = []string{
	"[package.dev-dependencies]", "[package.optional-dependencies]", "[package.dependency-groups]",
}

func hasAny(keys []string, want ...string) bool {
	for _, k := range keys {
		for _, w := range want {
			if k == w {
				return true
			}
		}
	}
	return false
}

// tomlDep is one entry of a record's dependencies: the package, and the version
// where the file gives one.
type tomlDep struct{ name, version string }

// tomlDeps reads one line of a `dependencies` array, in either shape it comes
// in: Cargo's `"bar"`, `"bar 1.0.0"` or `"bar 1.0.0 (registry+https://…)"`, and
// uv's `{ name = "click", version = "8.1.7", marker = "…" }`. An array written
// on one line puts several on it.
//
// Through the TOML reader rather than by looking for the word: a marker is a
// string that says `python_full_version` and `implementation_name`.
func tomlDeps(line string) []tomlDep {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "[") {
		line = "[" + line + "]"
	}
	values, err := (&tomlParser{s: line}).array()
	if err != nil {
		return nil
	}
	var out []tomlDep
	for _, v := range values {
		var d tomlDep
		switch v := v.(type) {
		case string:
			fields := strings.Fields(v)
			if len(fields) > 0 {
				d.name = fields[0]
			}
			if len(fields) > 1 {
				d.version = fields[1]
			}
		case map[string]any:
			d.name, _ = v["name"].(string)
			d.version, _ = v["version"].(string)
		}
		if d.name != "" {
			out = append(out, d)
		}
	}
	return out
}
