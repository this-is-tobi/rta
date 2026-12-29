package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// inventoryOf reads lockfiles from disk the way a scan does, so that the reader
// of the list and the reader of the edges have to name the same copy.
func inventoryOf(t *testing.T, files map[string]string) inventory {
	t.Helper()
	dir := t.TempDir()
	var names []string
	for name, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	return read(os.DirFS(dir), names, names)
}

// routes draws what the tree has under one copy, one level a pair of brackets.
func routes(t *testing.T, inv inventory, name, version string) string {
	t.Helper()
	var draw func(nodes []view.Node) string
	draw = func(nodes []view.Node) string {
		var out []string
		for _, n := range nodes {
			one := n.Label
			if strings.Contains(n.Detail, unsaidCopy) {
				one += "?"
			}
			if len(n.Children) > 0 {
				one += "(" + draw(n.Children) + ")"
			}
			out = append(out, one)
		}
		return strings.Join(out, " ")
	}
	tree, _ := whyTree(inv, matching(inv.all, name))
	for _, root := range tree.Roots {
		if root.Label == name+" "+version {
			return draw(root.Children)
		}
	}
	t.Fatalf("no root for %s %s in %v", name, version, tree.Roots)
	return ""
}

func fromWhere(t *testing.T, inv inventory, name, version string) string {
	t.Helper()
	for _, c := range inv.all {
		if c.name == name && c.version == version {
			return whereFrom(inv, c)
		}
	}
	t.Fatalf("no %s %s in the inventory", name, version)
	return ""
}

// One tree in every format that can hold it: express has a qs of its own, and
// client and mid share the other, mid being zeta's. Drawn by name, all three
// stood under both copies, and an advisory on 6.5.1 sent somebody to upgrade
// client.
func TestACopyIsAttributedToWhatResolvesToIt(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"npm": {"package-lock.json": `{"lockfileVersion": 3, "packages": {
		  "": {"dependencies": {"express": "4.16.0", "client": "1.0.0", "zeta": "1.0.0"}},
		  "node_modules/express": {"version": "4.16.0", "dependencies": {"qs": "6.5.1"}},
		  "node_modules/express/node_modules/qs": {"version": "6.5.1"},
		  "node_modules/client": {"version": "1.0.0", "dependencies": {"qs": "^6.11.0"}},
		  "node_modules/zeta": {"version": "1.0.0", "dependencies": {"mid": "1.0.0"}},
		  "node_modules/mid": {"version": "1.0.0", "dependencies": {"qs": "^6.5.0"}},
		  "node_modules/qs": {"version": "6.11.0"}
		}}`},
		"pnpm v9": {"pnpm-lock.yaml": `lockfileVersion: '9.0'

importers:

  .:
    dependencies:
      client:
        specifier: 1.0.0
        version: 1.0.0(react@18.0.0)
      express:
        specifier: 4.16.0
        version: 4.16.0
      zeta:
        specifier: 1.0.0
        version: 1.0.0

packages:

  client@1.0.0:
    resolution: {integrity: sha512-a}

  express@4.16.0:
    resolution: {integrity: sha512-b}

  mid@1.0.0:
    resolution: {integrity: sha512-c}

  qs@6.11.0:
    resolution: {integrity: sha512-d}

  qs@6.5.1:
    resolution: {integrity: sha512-e}

  zeta@1.0.0:
    resolution: {integrity: sha512-f}

snapshots:

  client@1.0.0(react@18.0.0):
    dependencies:
      qs: 6.11.0(react@18.0.0)

  express@4.16.0:
    dependencies:
      qs: 6.5.1

  mid@1.0.0:
    dependencies:
      qs: 6.11.0

  qs@6.11.0(react@18.0.0): {}

  qs@6.5.1: {}

  zeta@1.0.0:
    dependencies:
      mid: 1.0.0
`},
		"pnpm v5": {"pnpm-lock.yaml": `lockfileVersion: 5.4

dependencies:
  client: 1.0.0
  express: 4.16.0
  zeta: 1.0.0

packages:

  /client/1.0.0:
    resolution: {integrity: sha512-a}
    dependencies:
      qs: 6.11.0_react@18.0.0

  /express/4.16.0:
    resolution: {integrity: sha512-b}
    dependencies:
      qs: 6.5.1

  /mid/1.0.0:
    resolution: {integrity: sha512-c}
    dependencies:
      qs: 6.11.0

  /qs/6.11.0_react@18.0.0:
    resolution: {integrity: sha512-d}

  /qs/6.5.1:
    resolution: {integrity: sha512-e}

  /zeta/1.0.0:
    resolution: {integrity: sha512-f}
    dependencies:
      mid: 1.0.0
`},
		"yarn v1": {"yarn.lock": `# yarn lockfile v1


client@1.0.0:
  version "1.0.0"
  dependencies:
    qs "^6.11.0"

express@4.16.0:
  version "4.16.0"
  dependencies:
    qs "6.5.1"

mid@1.0.0:
  version "1.0.0"
  dependencies:
    qs "^6.5.0"

qs@6.5.1:
  version "6.5.1"

qs@^6.11.0, qs@^6.5.0:
  version "6.11.0"

zeta@1.0.0:
  version "1.0.0"
  dependencies:
    mid "1.0.0"
`},
		"yarn berry": {"yarn.lock": `__metadata:
  version: 8

"client@npm:1.0.0":
  version: 1.0.0
  dependencies:
    qs: "npm:^6.11.0"

"express@npm:4.16.0":
  version: 4.16.0
  dependencies:
    qs: "npm:6.5.1"

"mid@npm:1.0.0":
  version: 1.0.0
  dependencies:
    qs: "npm:^6.5.0"

"qs@npm:6.5.1":
  version: 6.5.1

"qs@npm:^6.11.0, qs@npm:^6.5.0":
  version: 6.11.0

"x@workspace:.":
  version: 0.0.0-use.local
  dependencies:
    client: "npm:1.0.0"
    express: "npm:4.16.0"
    zeta: "npm:1.0.0"

"zeta@npm:1.0.0":
  version: 1.0.0
  dependencies:
    mid: "npm:1.0.0"
`},
		// Before version 8 a dependency's range had no protocol, and its key did.
		"yarn berry, older": {"yarn.lock": `__metadata:
  version: 6

"client@npm:1.0.0":
  version: 1.0.0
  dependencies:
    qs: ^6.11.0

"express@npm:4.16.0":
  version: 4.16.0
  dependencies:
    qs: 6.5.1

"mid@npm:1.0.0":
  version: 1.0.0
  dependencies:
    qs: ^6.5.0

"qs@npm:6.5.1":
  version: 6.5.1

"qs@npm:^6.11.0, qs@npm:^6.5.0":
  version: 6.11.0

"zeta@npm:1.0.0":
  version: 1.0.0
  dependencies:
    mid: 1.0.0
`},
		"bun": {"bun.lock": `{"lockfileVersion": 1,
		  "workspaces": {"": {"name": "x", "dependencies": {"client": "1.0.0", "express": "4.16.0", "zeta": "1.0.0"}}},
		  "packages": {
		    "client": ["client@1.0.0", "", {"dependencies": {"qs": "^6.11.0"}}, "sha512-a"],
		    "express": ["express@4.16.0", "", {"dependencies": {"qs": "6.5.1"}}, "sha512-b"],
		    "mid": ["mid@1.0.0", "", {"dependencies": {"qs": "^6.5.0"}}, "sha512-c"],
		    "qs": ["qs@6.11.0", "", {}, "sha512-d"],
		    "zeta": ["zeta@1.0.0", "", {"dependencies": {"mid": "1.0.0"}}, "sha512-e"],
		    "express/qs": ["qs@6.5.1", "", {}, "sha512-f"],
		  }
		}`},
		"cargo": {"Cargo.lock": `version = 3

[[package]]
name = "client"
version = "1.0.0"
source = "registry+https://github.com/rust-lang/crates.io-index"
dependencies = [
 "qs 6.11.0",
]

[[package]]
name = "express"
version = "4.16.0"
source = "registry+https://github.com/rust-lang/crates.io-index"
dependencies = [
 "qs 6.5.1 (registry+https://github.com/rust-lang/crates.io-index)",
]

[[package]]
name = "mid"
version = "1.0.0"
source = "registry+https://github.com/rust-lang/crates.io-index"
dependencies = [
 "qs 6.11.0",
]

[[package]]
name = "qs"
version = "6.5.1"
source = "registry+https://github.com/rust-lang/crates.io-index"

[[package]]
name = "qs"
version = "6.11.0"
source = "registry+https://github.com/rust-lang/crates.io-index"

[[package]]
name = "x"
version = "0.1.0"
dependencies = [
 "client",
 "express",
 "zeta",
]

[[package]]
name = "zeta"
version = "1.0.0"
source = "registry+https://github.com/rust-lang/crates.io-index"
dependencies = [
 "mid",
]
`},
		"uv": {"uv.lock": `version = 1

[[package]]
name = "client"
version = "1.0.0"
source = { registry = "https://pypi.org/simple" }
dependencies = [
    { name = "qs", version = "6.11.0", source = { registry = "https://pypi.org/simple" }, marker = "python_full_version >= '3.10'" },
]

[[package]]
name = "express"
version = "4.16.0"
source = { registry = "https://pypi.org/simple" }
dependencies = [
    { name = "qs", marker = "implementation_name == 'cpython'", version = "6.5.1" },
]

[[package]]
name = "mid"
version = "1.0.0"
source = { registry = "https://pypi.org/simple" }
dependencies = [{ name = "qs", version = "6.11.0" }]

[[package]]
name = "qs"
version = "6.5.1"
source = { registry = "https://pypi.org/simple" }

[[package]]
name = "qs"
version = "6.11.0"
source = { registry = "https://pypi.org/simple" }

[[package]]
name = "x"
version = "0.1.0"
source = { virtual = "." }
dependencies = [{ name = "client" }, { name = "express" }, { name = "zeta" }]

[[package]]
name = "zeta"
version = "1.0.0"
source = { registry = "https://pypi.org/simple" }
dependencies = [
    { name = "mid" },
]
`},
		"pip-compile": {"requirements.txt": `client==1.0.0
    # via -r requirements.in
express==4.16.0
    # via -r requirements.in
mid==1.0.0
    # via zeta
qs==6.5.1 ; python_version < "3.10"
    # via express
qs==6.11.0 ; python_version >= "3.10"
    # via
    #   client
    #   mid
zeta==1.0.0
    # via -r requirements.in
`},
		"cyclonedx": {"bom.json": `{"bomFormat": "CycloneDX", "metadata": {"component": {"bom-ref": "x"}},
		  "components": [
		    {"bom-ref": "a", "name": "client", "version": "1.0.0", "purl": "pkg:npm/client@1.0.0"},
		    {"bom-ref": "b", "name": "express", "version": "4.16.0", "purl": "pkg:npm/express@4.16.0"},
		    {"bom-ref": "c", "name": "mid", "version": "1.0.0", "purl": "pkg:npm/mid@1.0.0"},
		    {"bom-ref": "d", "name": "qs", "version": "6.5.1", "purl": "pkg:npm/qs@6.5.1"},
		    {"bom-ref": "e", "name": "qs", "version": "6.11.0", "purl": "pkg:npm/qs@6.11.0"},
		    {"bom-ref": "f", "name": "zeta", "version": "1.0.0", "purl": "pkg:npm/zeta@1.0.0"}],
		  "dependencies": [
		    {"ref": "x", "dependsOn": ["a", "b", "f"]}, {"ref": "a", "dependsOn": ["e"]},
		    {"ref": "b", "dependsOn": ["d"]}, {"ref": "c", "dependsOn": ["e"]}, {"ref": "f", "dependsOn": ["c"]}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			inv := inventoryOf(t, files)
			for _, tc := range []struct{ version, routes, says string }{
				{"6.5.1", "express", "pulled in by express"},
				{"6.11.0", "client mid(zeta)", "pulled in by client; also by zeta → mid"},
			} {
				if got := routes(t, inv, "qs", tc.version); got != tc.routes {
					t.Errorf("qs %s is reached from %q, want %q", tc.version, got, tc.routes)
				}
				got := fromWhere(t, inv, "qs", tc.version)
				if !strings.HasSuffix(got, "one of 2 copies here, "+tc.says) {
					t.Errorf("qs %s: %q, want it to end with %q", tc.version, got, tc.says)
				}
			}
		})
	}
}

// poetry.lock holds numpy twice for two Pythons and gives pandas a range, so
// which of the two pandas takes is not in the file. It is said to be a maybe for
// both, where the version alone used to be a fact about neither.
func TestAnEdgeTheLockfileLeavesOpenIsSaidToBe(t *testing.T) {
	const poetry = `[[package]]
name = "numpy"
version = "1.26.4"
files = []

[[package]]
name = "numpy"
version = "2.0.0"
files = []

[[package]]
name = "pandas"
version = "2.2.0"
files = []

[package.dependencies]
numpy = [
    {version = ">=1.22.4", markers = "python_version < \"3.11\""},
    {version = ">=1.26.0", markers = "python_version >= \"3.12\""},
]
six = ">=1.5"

[[package]]
name = "six"
version = "1.16.0"
files = []
`
	inv := inventoryOf(t, map[string]string{"a/poetry.lock": poetry})
	for _, version := range []string{"1.26.4", "2.0.0"} {
		if got := routes(t, inv, "numpy", version); got != "pandas?" {
			t.Errorf("numpy %s is reached from %q, want pandas as a maybe", version, got)
		}
		want := "one of 2 copies here, perhaps by pandas, since the lockfile names the package and not which copy"
		if got := fromWhere(t, inv, "numpy", version); got != want {
			t.Errorf("numpy %s: %q, want %q", version, got, want)
		}
	}
	// The only copy of a package is the copy.
	if got := routes(t, inv, "six", "1.16.0"); got != "pandas" {
		t.Errorf("six is reached from %q, want pandas, stated", got)
	}

	// What one project leaves open is open between its own copies: another
	// project's numpy is none of them, and what a second file states is stated.
	inv = inventoryOf(t, map[string]string{
		"a/poetry.lock":      poetry,
		"b/requirements.txt": "numpy==1.19.0\n    # via scipy\nscipy==1.5.0\n    # via -r requirements.in\n",
		"c/requirements.txt": "numpy==2.0.0\n    # via pandas\npandas==2.2.0\n    # via -r requirements.in\n",
	})
	for version, want := range map[string]string{
		"1.19.0": "scipy", "1.26.4": "pandas?", "2.0.0": "pandas",
	} {
		if got := routes(t, inv, "numpy", version); got != want {
			t.Errorf("numpy %s is reached from %q, want %q", version, got, want)
		}
	}
}

// pip-compile writes the copy that is required and names what requires it
// alone, so with two of those it is the other end that is open.
func TestAnAnnotationThatCanMeanTwoCopiesIsOpen(t *testing.T) {
	inv := inventoryOf(t, map[string]string{"requirements.txt": `numpy==2.0.0
    # via pandas
pandas==1.5.3 ; python_version < "3.9"
    # via -r requirements.in
pandas==2.2.0 ; python_version >= "3.9"
    # via -r requirements.in
`})
	if got := routes(t, inv, "numpy", "2.0.0"); got != "pandas 1.5.3? pandas 2.2.0?" {
		t.Errorf("numpy is reached from %q, want each pandas as a maybe", got)
	}
}

// A gem built for each platform can be locked at two versions, and the Gemfile's
// name is all there is of the one it asked for. That leaves the relation open
// and not the routes.
func TestARouteIsShownToACopyTheProjectMayHaveAskedFor(t *testing.T) {
	inv := inventoryOf(t, map[string]string{"Gemfile.lock": `GEM
  remote: https://rubygems.org/
  specs:
    loofah (2.24.0)
      nokogiri (>= 1.12.0)
    nokogiri (1.18.9-x86_64-linux-gnu)
    nokogiri (1.18.10-arm64-darwin)

DEPENDENCIES
  loofah
  nokogiri
`})
	want := "one of 2 copies here, perhaps by loofah, since the lockfile names the package and not which copy"
	if got := fromWhere(t, inv, "nokogiri", "1.18.9"); got != want {
		t.Errorf("nokogiri 1.18.9: %q, want %q", got, want)
	}
	if got := fromWhere(t, inv, "loofah", "2.24.0"); got != "a direct dependency" {
		t.Errorf("loofah: %q", got)
	}
}

// A parent held twice is named with its version, or the reader is sent to
// whichever of the two they find first.
func TestAParentHeldTwiceIsNamedWithItsVersion(t *testing.T) {
	inv := inventoryOf(t, map[string]string{"package-lock.json": `{"lockfileVersion": 3, "packages": {
	  "": {"dependencies": {"debug": "4.0.0", "send": "1.0.0"}},
	  "node_modules/debug": {"version": "4.0.0", "dependencies": {"ms": "2.1.0"}},
	  "node_modules/ms": {"version": "2.1.0"},
	  "node_modules/send": {"version": "1.0.0", "dependencies": {"debug": "2.6.9"}},
	  "node_modules/send/node_modules/debug": {"version": "2.6.9", "dependencies": {"ms": "2.0.0"}},
	  "node_modules/send/node_modules/ms": {"version": "2.0.0"}
	}}`})
	if got := routes(t, inv, "ms", "2.0.0"); got != "debug 2.6.9(send)" {
		t.Errorf("ms 2.0.0 is reached from %q, want debug 2.6.9(send)", got)
	}
	// The project asks for debug 4.0.0, so a chain through 2.6.9 does not end
	// there.
	if got := fromWhere(t, inv, "ms", "2.0.0"); !strings.HasSuffix(got, "pulled in by send → debug 2.6.9") {
		t.Errorf("ms 2.0.0: %q", got)
	}
}

// What is nearest is what is loaded, and a workspace's own package is nearer
// than the registry's copy above it. A peer that is installed where the package
// that names it cannot see it is not loaded by that package at all.
func TestACopyOutOfReachIsNotBlamedOnAParent(t *testing.T) {
	inv := inventoryOf(t, map[string]string{"package-lock.json": `{"lockfileVersion": 3, "packages": {
	  "": {"dependencies": {"holder": "1.0.0", "lonely": "1.0.0", "user": "1.0.0"}},
	  "node_modules/holder": {"version": "1.0.0", "dependencies": {"typescript": "5.0.0", "util": "*"}},
	  "node_modules/holder/node_modules/typescript": {"version": "5.0.0"},
	  "node_modules/holder/node_modules/util": {"link": true, "resolved": "packages/util"},
	  "node_modules/lonely": {"version": "1.0.0", "peerDependencies": {"typescript": "*"}},
	  "node_modules/user": {"version": "1.0.0", "dependencies": {"util": "1.0.0"}},
	  "node_modules/util": {"version": "1.0.0"},
	  "packages/util": {"version": "2.0.0"}
	}}`})
	if got := routes(t, inv, "typescript", "5.0.0"); got != "holder" {
		t.Errorf("typescript is reached from %q, want holder alone", got)
	}
	if got := routes(t, inv, "util", "1.0.0"); got != "user" {
		t.Errorf("the registry's util is reached from %q, want user alone", got)
	}
}

// bun's keys leave node_modules out and a scope is part of a name, so
// "@acme" is nobody's holder: a package of the scope is not nested in it.
func TestABunCopyIsLookedForUnderEachOfItsHolders(t *testing.T) {
	inv := inventoryOf(t, map[string]string{"bun.lock": `{"lockfileVersion": 1,
	  "workspaces": {"": {"name": "x", "dependencies": {"@acme/kit": "1.0.0"}}},
	  "packages": {
	    "@acme/kit": ["@acme/kit@1.0.0", "", {"dependencies": {"send": "1.0.0", "ms": "2.0.0"}}, "sha512-a"],
	    "@acme/ms": ["@acme/ms@9.0.0", "", {}, "sha512-b"],
	    "@acme/kit/ms": ["ms@2.0.0", "", {}, "sha512-c"],
	    "@acme/log": ["@acme/log@1.0.0", "", {"dependencies": {"ms": "2.1.0"}}, "sha512-g"],
	    "@acme/kit/send": ["send@1.0.0", "", {"dependencies": {"ms": "2.0.0"}}, "sha512-d"],
	    "log": ["log@1.0.0", "", {"dependencies": {"ms": "2.1.0"}}, "sha512-e"],
	    "ms": ["ms@2.1.0", "", {}, "sha512-f"],
	  }}`})
	if got := routes(t, inv, "ms", "2.0.0"); got != "@acme/kit send(@acme/kit)" {
		t.Errorf("ms 2.0.0 is reached from %q", got)
	}
	if got := routes(t, inv, "ms", "2.1.0"); got != "@acme/log log" {
		t.Errorf("ms 2.1.0 is reached from %q, want @acme/log and log", got)
	}
}

// A dependency on a directory of the repository is not on the registry's copy of
// the same name.
func TestAPnpmLinkIsNotTheRegistrysCopy(t *testing.T) {
	inv := inventoryOf(t, map[string]string{"pnpm-lock.yaml": `lockfileVersion: '9.0'

packages:

  tool@1.0.0:
    resolution: {integrity: sha512-a}

  user@1.0.0:
    resolution: {integrity: sha512-b}

  util@3.0.0:
    resolution: {integrity: sha512-c}

snapshots:

  tool@1.0.0:
    dependencies:
      util: link:packages/util

  user@1.0.0:
    dependencies:
      util: 3.0.0

  util@3.0.0: {}
`})
	if got := routes(t, inv, "util", "3.0.0"); got != "user" {
		t.Errorf("util is reached from %q, want user alone", got)
	}
}

// Cargo and uv name the version a workspace asks for where the file holds two,
// so one copy is direct and the other is not, and the summary has a word for
// each rather than the first one's for both.
func TestOneCopyIsDirectAndTheOtherIsNot(t *testing.T) {
	inv := inventoryOf(t, map[string]string{"a/Cargo.lock": `[[package]]
name = "old"
version = "1.0.0"
source = "registry+https://github.com/rust-lang/crates.io-index"
dependencies = [
 "time 0.1.42",
]

[[package]]
name = "time"
version = "0.1.42"
source = "registry+https://github.com/rust-lang/crates.io-index"

[[package]]
name = "time"
version = "0.2.7"
source = "registry+https://github.com/rust-lang/crates.io-index"

[[package]]
name = "x"
version = "0.1.0"
dependencies = [
 "old",
 "time 0.2.7",
]
`,
		// Named alone, since this file holds one: that one is what is asked for,
		// and the other project's "old" is not.
		"b/Cargo.lock": `[[package]]
name = "old"
version = "3.0.0"
source = "registry+https://github.com/rust-lang/crates.io-index"

[[package]]
name = "y"
version = "0.1.0"
dependencies = [
 "between",
]

[[package]]
name = "between"
version = "1.0.0"
source = "registry+https://github.com/rust-lang/crates.io-index"
dependencies = [
 "old",
]
`})
	if got := whyRelation(matching(inv.all, "old"), inv); got != "direct for 1.0.0; indirect for 3.0.0" {
		t.Errorf("relation of old = %q", got)
	}
	found := matching(inv.all, "time")
	if got := whyRelation(found, inv); got != "direct for 0.2.7; indirect for 0.1.42" {
		t.Errorf("relation = %q", got)
	}
	tree, _ := whyTree(inv, found)
	for _, root := range tree.Roots {
		if asked := root.Detail == "asked for by this project"; asked != (root.Label == "time 0.2.7") {
			t.Errorf("%s: %q", root.Label, root.Detail)
		}
	}
	if got := fromWhere(t, inv, "time", "0.1.42"); got != "indirect, one of 2 copies here, pulled in by old 1.0.0" {
		t.Errorf("time 0.1.42: %q", got)
	}
}

// The same lookup, and so the same budget, over bun's keys: a copy held four
// thousand packages deep that requires four thousand others builds a path under
// each of its holders for each of them.
func TestTheBunLookupIsBoundedOnADeepKey(t *testing.T) {
	const depth, requires = 4000, 4000
	deep := strings.Repeat("h/", depth) + "h"
	deps, entries := make([]string, requires), make([]string, requires)
	for i := range deps {
		deps[i] = `"d` + itoa(i) + `": "1"`
		entries[i] = `"x/d` + itoa(i) + `": ["d` + itoa(i) + `@1.0.0", "", {}, ""]`
	}
	g := bunGraph([]byte(`{"workspaces": {}, "packages": {` + strings.Join(entries, ", ") + `, "` + deep +
		`": ["h@1.0.0", "", {"dependencies": {` + strings.Join(deps, ", ") + `}}, ""]}}`))
	if !g.truncated {
		t.Error("the lookup ran out of budget and the graph does not say it was cut")
	}
}

// A package half the tree requires, held twice. What requires each copy itself is drawn for
// both, whatever stands above the first: followed branch by branch, the routes of one filled
// the tree, and the other copy was drawn with nothing that brought it in.
func TestEveryCopyIsDrawnWithWhatRequiresIt(t *testing.T) {
	g := newGraph()
	inv := inventory{ambiguous: map[string]bool{ref("npm", "qs"): true}}
	for _, version := range []string{"1.0.0", "2.0.0"} {
		inv.all = append(inv.all, component{ecosystem: "npm", name: "qs", version: version})
		for i := range 20 {
			user := ref("npm", "user"+itoa(i)+"-of-"+version[:1])
			g.require(user, at(ref("npm", "qs"), version))
			for j := range 20 {
				above := ref("npm", "above"+itoa(j)+"-of-"+version[:1])
				g.require(above, user)
				for k := range 20 {
					g.require(ref("npm", "top"+itoa(k)), above)
				}
			}
		}
	}
	inv.structure = g
	tree, cut := whyTree(inv, inv.all)
	if !cut || len(tree.Roots) != 2 {
		t.Fatalf("cut %v, %d roots", cut, len(tree.Roots))
	}
	drawn, marked := 0, 0
	var count func(nodes []view.Node)
	count = func(nodes []view.Node) {
		for _, n := range nodes {
			drawn++
			if strings.Contains(n.Detail, moreRoutes) {
				marked++
			}
			// Every copy here but the tops is required by something, so one drawn with
			// nothing above it has to say that there is more.
			if len(n.Children) == 0 && !strings.HasPrefix(n.Label, "top") && !strings.Contains(n.Detail, moreRoutes) {
				t.Errorf("%s reads as the end of its route", n.Label)
			}
			count(n.Children)
		}
	}
	for _, root := range tree.Roots {
		if len(root.Children) != 20 {
			t.Errorf("%s is drawn with %d of the 20 that require it", root.Label, len(root.Children))
		}
		count(root.Children)
	}
	if drawn > maxTreeNodes || drawn < maxTreeNodes*9/10 || marked == 0 {
		t.Errorf("%d drawn, %d of them marked as cut, want close to %d and some marked", drawn, marked, maxTreeNodes)
	}
}

// What one copy leaves of the bound is another's, and a copy with more above it than there is
// room for says so itself.
func TestACopySaysThatMoreRequiresIt(t *testing.T) {
	g := newGraph()
	inv := inventory{ambiguous: map[string]bool{ref("npm", "qs"): true}}
	for _, version := range []string{"1.0.0", "2.0.0"} {
		inv.all = append(inv.all, component{ecosystem: "npm", name: "qs", version: version})
	}
	g.require(ref("npm", "one"), at(ref("npm", "qs"), "1.0.0"))
	for i := range maxTreeNodes + 50 {
		g.require(ref("npm", "user"+itoa(i)), at(ref("npm", "qs"), "2.0.0"))
	}
	inv.structure = g
	tree, cut := whyTree(inv, inv.all)
	if !cut || len(tree.Roots) != 2 {
		t.Fatalf("cut %v, %d roots", cut, len(tree.Roots))
	}
	if one := tree.Roots[0]; len(one.Children) != 1 || one.Detail != "" {
		t.Errorf("the copy with one route is %+v", one)
	}
	if other := tree.Roots[1]; len(other.Children) != maxTreeNodes-1 || other.Detail != moreRoutes {
		t.Errorf("the other is drawn with %d and says %q", len(other.Children), other.Detail)
	}
}
