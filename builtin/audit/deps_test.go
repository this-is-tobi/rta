package audit

import (
	"context"
	"encoding/json"
	"io"
	stdhttp "net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/this-is-tobi/rta/internal/redirect/redirecttest"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestParseGoMod(t *testing.T) {
	got := parseGoMod(`module github.com/example/thing

go 1.26.0

require (
	github.com/spf13/cobra v1.10.2
	golang.org/x/crypto v0.53.0 // indirect
)

require github.com/single/dep v0.1.0

replace github.com/example/other => ../other

exclude github.com/bad/one v6.6.6

exclude (
	github.com/bad/two v1.0.0
)

require(
	github.com/tight/dep v0.2.0
)
`, "go.mod")

	want := map[string]string{
		"github.com/spf13/cobra": "v1.10.2",
		"golang.org/x/crypto":    "v0.53.0",
		"github.com/single/dep":  "v0.1.0",
		"github.com/tight/dep":   "v0.2.0",
		"stdlib":                 "1.26.0",
	}
	if len(got) != len(want) {
		t.Fatalf("read %d requirements, want %d: %+v", len(got), len(want), got)
	}
	for _, c := range got {
		if c.ecosystem != "Go" {
			t.Errorf("%s: ecosystem %q, want Go", c.name, c.ecosystem)
		}
		if want[c.name] != c.version {
			t.Errorf("%s: version %q, want %q", c.name, c.version, want[c.name])
		}
	}
	// An exclude names a version the build does not use, and a replace of a
	// module nothing requires names nothing the build uses either; reporting
	// either would put a version the project does not run into a security
	// report.
	for _, c := range got {
		if strings.Contains(c.name, "bad/") || strings.Contains(c.name, "example/other") {
			t.Errorf("a replace/exclude directive was read as a requirement: %+v", c)
		}
	}
}

// A replace of a required module is what the build uses, and the version
// OSV has to be asked about. Read as the require alone, `require x/net
// v0.38.0` plus `replace x/net => x/net v0.5.0` asked about the clean v0.38.0
// while the build ran v0.5.0, and the k8s.io pattern of requiring v0.0.0 and
// replacing it asked about a version that does not exist.
func TestParseGoModReadsWhatAReplaceBuilds(t *testing.T) {
	got := parseGoMod(`module example.com/p

require (
	golang.org/x/net v0.38.0
	k8s.io/api v0.0.0
	github.com/upstream/lib v1.0.0
	github.com/pinned/only v1.1.0
	github.com/local/sibling v0.3.0
	github.com/untouched/dep v2.0.0
)

replace golang.org/x/net => golang.org/x/net v0.5.0

replace (
	k8s.io/api => k8s.io/api v0.20.0
	github.com/upstream/lib => github.com/me/lib-fork v1.0.1 // our patch
	github.com/pinned/only v1.0.0 => github.com/pinned/only v1.0.9
	github.com/local/sibling => ../sibling
)
`, "go.mod")

	found := map[string]string{}
	for _, c := range got {
		found[c.name] = c.version
	}
	want := map[string]string{
		"golang.org/x/net":         "v0.5.0",
		"k8s.io/api":               "v0.20.0",
		"github.com/me/lib-fork":   "v1.0.1",
		"github.com/pinned/only":   "v1.1.0", // replaced at another version, so not this one
		"github.com/untouched/dep": "v2.0.0",
	}
	if len(found) != len(want) {
		t.Errorf("read %v, want %v", found, want)
	}
	for name, v := range want {
		if found[name] != v {
			t.Errorf("%s: asked about %q, want %q", name, found[name], v)
		}
	}
	// A directory on this machine is on no registry, as a path dependency is
	// in every other format read here.
	if v, ok := found["github.com/local/sibling"]; ok {
		t.Errorf("a module replaced by a local directory was asked about at %s", v)
	}
}

func TestParsePackageLock(t *testing.T) {
	v3 := []byte(`{
	  "lockfileVersion": 3,
	  "packages": {
	    "": {"name": "root", "version": "1.0.0"},
	    "node_modules/lodash": {"version": "4.17.21"},
	    "node_modules/@scope/pkg": {"version": "2.0.0"},
	    "node_modules/a/node_modules/nested": {"version": "0.1.0"},
	    "node_modules/noversion": {}
	  }
	}`)
	got, err := parsePackageLock(v3, "package-lock.json")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, c := range got {
		if c.ecosystem != "npm" {
			t.Errorf("%s: ecosystem %q", c.name, c.ecosystem)
		}
		found[c.name] = c.version
	}
	for name, version := range map[string]string{
		"lodash": "4.17.21", "@scope/pkg": "2.0.0", "nested": "0.1.0",
	} {
		if found[name] != version {
			t.Errorf("%s: got %q, want %q (all: %v)", name, found[name], version, found)
		}
	}
	if _, ok := found["root"]; ok {
		t.Error("the root project was reported as a dependency of itself")
	}
	if _, ok := found["noversion"]; ok {
		t.Error("a package with no version was reported")
	}

	// v1 lockfiles are still in the wild and use a different shape entirely.
	v1 := []byte(`{"lockfileVersion": 1, "dependencies": {"minimist": {"version": "1.2.5"}}}`)
	got, err = parsePackageLock(v1, "package-lock.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].name != "minimist" || got[0].version != "1.2.5" {
		t.Errorf("v1 lockfile not read: %+v", got)
	}

	// v1 nests a copy that conflicts with the hoisted one under whatever
	// needed it — often the older one, and the one with the advisory. Read
	// at the top level alone, lodash 4.17.4 never reached OSV.
	nested := []byte(`{"lockfileVersion": 1, "dependencies": {
	  "lodash": {"version": "4.17.21"},
	  "a": {"version": "1.0.0", "dependencies": {
	    "lodash": {"version": "4.17.4"},
	    "b": {"version": "2.0.0", "dependencies": {"lodash": {"version": "4.17.4"}}}
	  }}
	}}`)
	got, err = parsePackageLock(nested, "package-lock.json")
	if err != nil {
		t.Fatal(err)
	}
	want(t, got, "npm", "lodash@4.17.21", "a@1.0.0", "lodash@4.17.4", "b@2.0.0")
}

// A range does not name a version. Guessing which one is installed would put
// a version the file never stated into a security report.
func TestParseRequirementsTakesOnlyPinnedVersions(t *testing.T) {
	got := parseRequirements(`# comment
django==4.2.1
requests>=2.0        # a range, not a pin
celery[redis]==5.3.0
flask==2.0.0 ; python_version < "3.11"
urllib3 == 1.26.5
-r other.txt
--hash=sha256:abcdef

`, "requirements.txt")

	want := map[string]string{
		"django": "4.2.1", "celery": "5.3.0", "flask": "2.0.0", "urllib3": "1.26.5",
	}
	if len(got) != len(want) {
		t.Fatalf("read %d pins, want %d: %+v", len(got), len(want), got)
	}
	for _, c := range got {
		if c.ecosystem != "PyPI" {
			t.Errorf("%s: ecosystem %q, want PyPI", c.name, c.ecosystem)
		}
		if want[c.name] != c.version {
			t.Errorf("%s: version %q, want %q", c.name, c.version, want[c.name])
		}
	}
}

// ==1.21.* is a prefix match, a range, and was sent to OSV as the version
// "1.21.*": numpy came back critical for releases nobody had pinned. And ===,
// a pin to an exact string, left its third = on the version, "=1.25.0", which
// is no release either. The wildcard is named as unchecked; the pin is read.
func TestParseRequirementsReadsAWildcardAsARangeAndTripleEqualsAsAPin(t *testing.T) {
	text := "numpy==1.21.*\nurllib3===1.25.0\nflask === 2.0.0\ndjango==4.2.1\n"
	got := map[string]string{}
	for _, c := range parseRequirements(text, "requirements.txt") {
		got[c.name] = c.version
	}
	want := map[string]string{"urllib3": "1.25.0", "flask": "2.0.0", "django": "4.2.1"}
	if len(got) != len(want) {
		t.Errorf("read %v, want %v", got, want)
	}
	for name, version := range want {
		if got[name] != version {
			t.Errorf("%s: version %q, want %q", name, got[name], version)
		}
	}
	if gaps := requirementGaps(text); strings.Join(gaps, "|") != "numpy" {
		t.Errorf("gaps = %q, want the wildcard named", gaps)
	}
}

// What a requirements file lists and the scan does not check is said. A range
// above a pin was dropped without a word: seven dependencies declared, no sign
// an eighth was never looked at, in a report that says outright when a file has
// no pin at all.
func TestRequirementsThatAreNotCheckedAreNamed(t *testing.T) {
	text := `# deps
django==4.2.1
flask>=2.0           # a range
celery[redis]>=5 ; python_version >= "3.9"
pyyaml @ https://example.org/pyyaml-6.0.tar.gz
git+https://github.com/x/y.git@main#egg=ypkg
-e .
--index-url https://pypi.example.org/simple
--hash=sha256:abcdef
-r base.txt
--constraint=constraints.txt
requests==2.31.0
`
	got := requirementGaps(text)
	want := []string{"flask", "celery", "pyyaml", "ypkg", "-r base.txt", "--constraint=constraints.txt"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("gaps = %q, want %q", got, want)
	}
	if gaps := requirementGaps("django==4.2.1\nrequests==2.31.0\n"); len(gaps) != 0 {
		t.Errorf("a file of pins has gaps: %q", gaps)
	}

	fsys := fstest.MapFS{"requirements.txt": {Data: []byte(text)}}
	inv := read(fsys, []string{"requirements.txt"}, []string{"requirements.txt"})
	r := &findings.Report{}
	gradeDeps(r, inv, nil, nil, false, true, plugin.SurfaceCLI)
	f := mustFind(t, r, "unpinned")
	if f.Status != findings.Warn || !strings.Contains(f.Detail, "6 requirements") ||
		!strings.Contains(f.Detail, "flask") || !strings.Contains(f.Detail, "and 1 more") {
		t.Errorf("unpinned = %+v, want a warning naming the requirements it did not check", f)
	}
}

// A pin with nothing after the == crashed the whole command: strings.Fields
// returns an empty slice for a whitespace-only string, unlike strings.Split,
// so indexing [0] panicked. Worth pinning as more than an injection case —
// every input here is something an ordinary repository produces by accident.
// A file with CRLF line endings reaches the parser with a trailing \r, and
// "pin later" is a comment somebody genuinely writes.
func TestParseRequirementsSurvivesAnEmptyPin(t *testing.T) {
	for _, line := range []string{
		"foo==",
		"foo==;marker",
		"foo==\r",
		"foo==  # pin later",
		"foo== \t ",
	} {
		t.Run(line, func(t *testing.T) {
			got := parseRequirements("django==4.2.1\n"+line+"\nurllib3==1.26.5\n", "requirements.txt")
			// The unparseable line is skipped, and — the part that matters —
			// the pins on either side of it still arrive.
			if len(got) != 2 {
				t.Fatalf("read %d pins around an empty one, want 2: %+v", len(got), got)
			}
		})
	}
}

func TestParseCycloneDXAndSPDX(t *testing.T) {
	cdx := []byte(`{
	  "bomFormat": "CycloneDX", "specVersion": "1.5",
	  "components": [
	    {"name": "lodash", "version": "4.17.21", "purl": "pkg:npm/lodash@4.17.21"},
	    {"name": "guava", "version": "31.0", "purl": "pkg:maven/com.google.guava/guava@31.0"},
	    {"name": "mystery", "version": "1.0"}
	  ]
	}`)
	got, err := parseSBOM(cdx, "bom.json")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]component{}
	for _, c := range got {
		by[c.name] = c
	}
	if c := by["lodash"]; c.ecosystem != "npm" || c.version != "4.17.21" {
		t.Errorf("npm component wrong: %+v", c)
	}
	// Maven identifies a package as group:artifact, unlike every other
	// ecosystem with a namespace.
	if c := by["com.google.guava:guava"]; c.ecosystem != "Maven" || c.version != "31.0" {
		t.Errorf("maven coordinates not joined: %+v (all: %v)", c, by)
	}
	// No purl means no ecosystem, which is reported as unchecked rather than
	// guessed at.
	if c := by["mystery"]; c.ecosystem != "" || c.version != "1.0" {
		t.Errorf("a component with no purl was given an ecosystem: %+v", c)
	}

	spdx := []byte(`{
	  "spdxVersion": "SPDX-2.3",
	  "packages": [
	    {"name": "requests", "versionInfo": "2.31.0", "externalRefs": [
	      {"referenceType": "purl", "referenceLocator": "pkg:pypi/requests@2.31.0"}]},
	    {"name": "bare", "versionInfo": "9.9"}
	  ]
	}`)
	got, err = parseSBOM(spdx, "sbom.spdx.json")
	if err != nil {
		t.Fatal(err)
	}
	by = map[string]component{}
	for _, c := range got {
		by[c.name] = c
	}
	if c := by["requests"]; c.ecosystem != "PyPI" || c.version != "2.31.0" {
		t.Errorf("spdx purl not read: %+v", c)
	}
	if c := by["bare"]; c.ecosystem != "" {
		t.Errorf("a package with no purl was given an ecosystem: %+v", c)
	}

	// A JSON file that is not an SBOM must not be read as an empty one and
	// reported as "no dependencies".
	other, err := parseSBOM([]byte(`{"name": "tsconfig", "compilerOptions": {}}`), "x.json")
	if err != nil || other != nil {
		t.Errorf("unrelated JSON parsed as an SBOM: %+v, %v", other, err)
	}
}

// OSV's ecosystem names are exact and case-sensitive, and a wrong one returns
// no vulnerabilities rather than an error — the worst possible failure mode
// for a security check.
func TestPURLEcosystemsUseOSVSpelling(t *testing.T) {
	cases := map[string]struct{ eco, name, version string }{
		"pkg:golang/golang.org/x/crypto@v0.53.0": {"Go", "golang.org/x/crypto", "v0.53.0"},
		// A scoped npm name's own leading '@' must not be mistaken for the
		// version separator, whether it arrives percent-encoded (the
		// purl-spec-conformant form real SBOM generators emit) or literal
		// (the common, unescaped form) — and either way, the '@' the name
		// itself carries must not survive into the stored/queried name.
		"pkg:npm/%40scope/pkg@1.0.0":      {"npm", "@scope/pkg", "1.0.0"},
		"pkg:npm/@scope/pkg@1.0.0":        {"npm", "@scope/pkg", "1.0.0"},
		"pkg:pypi/django@4.2":             {"PyPI", "django", "4.2"},
		"pkg:cargo/serde@1.0":             {"crates.io", "serde", "1.0"},
		"pkg:gem/rails@7.0":               {"RubyGems", "rails", "7.0"},
		"pkg:nuget/Newtonsoft.Json@13.0":  {"NuGet", "Newtonsoft.Json", "13.0"},
		"pkg:npm/lodash@4.17.21?arch=x64": {"npm", "lodash", "4.17.21"},
		"pkg:npm/lodash@4.17.21#sub/path": {"npm", "lodash", "4.17.21"},
	}
	for purl, want := range cases {
		got, ok := fromPURL(purl, "src")
		if !ok {
			t.Errorf("%s: not parsed", purl)
			continue
		}
		if got.ecosystem != want.eco || got.name != want.name || got.version != want.version {
			t.Errorf("%s: got %+v, want %+v", purl, got, want)
		}
	}
	// Malformed and unversioned purls are refused rather than half-read.
	for _, bad := range []string{"", "lodash@1.0", "pkg:", "pkg:npm", "pkg:npm/lodash", "pkg:npm/@1.0"} {
		if got, ok := fromPURL(bad, "src"); ok && got.version != "" && got.name != "" {
			t.Errorf("fromPURL(%q) returned %+v", bad, got)
		}
	}
}

func TestDedupeCollapsesTheSamePackageFromTwoManifests(t *testing.T) {
	in := []component{
		{ecosystem: "npm", name: "lodash", version: "4.17.21", source: "bom.json"},
		{ecosystem: "npm", name: "lodash", version: "4.17.21", source: "package-lock.json"},
		{ecosystem: "npm", name: "lodash", version: "4.17.20", source: "package-lock.json"},
		{ecosystem: "npm", name: "", version: "1.0"},
		{ecosystem: "npm", name: "x", version: ""},
	}
	got := dedupe(in)
	if len(got) != 2 {
		t.Fatalf("dedupe gave %d components, want 2: %+v", len(got), got)
	}
	// A different version of the same package is a different component: both
	// may be installed, and both may be vulnerable.
	if got[0].version == got[1].version {
		t.Errorf("two versions collapsed into one: %+v", got)
	}
}

// manifestsOf drives the real entry point rather than the scanner underneath
// it, so the three shapes --path accepts — a directory, one file, a missing
// path — are covered by the function that has to tell them apart.
func manifestsOf(t *testing.T, target string, recursive bool) (shown []string, truncated bool, err error) {
	t.Helper()
	proj, verr := openProject(t.Context(), req(map[string]any{}), target)
	if verr != nil {
		return nil, false, verr
	}
	var cov coverage
	_, shown, cov, err = proj.manifests(recursive)
	return shown, cov.truncated, err
}

func TestFindManifests(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"go.mod", "package-lock.json", "README.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, _, err := manifestsOf(t, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Errorf("found %v, want go.mod and package-lock.json", got)
	}
	// The reader is shown the path they typed, not a path relative to some
	// filesystem root they never named.
	for _, g := range got {
		if !strings.HasPrefix(g, dir) {
			t.Errorf("manifest reported as %q, want it under the path that was asked about", g)
		}
	}
	// A manifest may be named directly — and a file that is none is refused,
	// rather than listed as one with nothing pinned in it.
	one := filepath.Join(dir, "go.mod")
	if got, _, err := manifestsOf(t, one, false); err != nil || len(got) != 1 || got[0] != one {
		t.Errorf("naming a file directly: %v, %v", got, err)
	}
	if _, _, err := manifestsOf(t, filepath.Join(dir, "README.md"), false); err == nil {
		t.Error("a README named directly was read as a manifest")
	}
	if _, _, err := manifestsOf(t, filepath.Join(dir, "nope"), false); err == nil {
		t.Error("a missing path should be an error")
	}
}

// The depth bound is what keeps --recursive from walking a home directory
// when it meets a mistyped path, and it is invisible: a manifest below it is
// simply not there, and the report reads as a project that declares nothing.
// Only the truncation flag distinguishes "clean" from "not looked at", which
// is why the bound needs a test of its own rather than a comment.
func TestTheRecursiveScanStopsAtItsDepthBound(t *testing.T) {
	root := t.TempDir()
	// One level past the bound, with nothing above it to find.
	deep := root
	for range maxScanDepth + 1 {
		deep = filepath.Join(deep, "d")
	}
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "go.mod"), []byte("module x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, _, err := manifestsOf(t, root, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("the walk went past %d levels: %v", maxScanDepth, got)
	}

	// …and stays able to find one at the bound, or the bound is off by one in
	// the direction that loses manifests somebody has.
	shallow := root
	for range maxScanDepth - 1 {
		shallow = filepath.Join(shallow, "s")
	}
	if err := os.MkdirAll(shallow, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shallow, "go.mod"), []byte("module y\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, _, err = manifestsOf(t, root, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Errorf("a manifest inside the bound was not found: %v", got)
	}
}

// A monorepo keeps its manifests one level down, and the default scan is
// deliberately not recursive — so without --recursive the whole repository
// reads as having no dependencies at all, which is the one wrong answer this
// capability must never give.
func TestFindManifestsWalksAMonorepoOnlyWhenAsked(t *testing.T) {
	root := t.TempDir()
	write := func(rel string) {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("services/api/go.mod")
	write("services/worker/uv.lock")
	write("apps/web/pnpm-lock.yaml")
	// The three traps: a vendored tree, a build output, and a dot directory.
	write("apps/web/node_modules/lodash/package-lock.json")
	write("services/api/vendor/x/go.mod")
	write(".git/modules/thing/go.mod")

	flat, _, err := manifestsOf(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(flat) != 0 {
		t.Errorf("the default scan must not walk: %v", flat)
	}

	deep, truncated, err := manifestsOf(t, root, true)
	if err != nil {
		t.Fatal(err)
	}
	if truncated {
		t.Error("six manifests is not a truncating scan")
	}
	want := map[string]bool{"go.mod": true, "uv.lock": true, "pnpm-lock.yaml": true}
	if len(deep) != len(want) {
		t.Fatalf("found %v, want exactly one manifest per package", deep)
	}
	for _, p := range deep {
		if !want[filepath.Base(p)] {
			t.Errorf("%s should not have been reached", p)
		}
		if strings.Contains(p, "node_modules") || strings.Contains(p, "vendor") ||
			strings.Contains(p, string(filepath.Separator)+".") {
			t.Errorf("descended somewhere it must not: %s", p)
		}
	}
}

// Results come back positionally. A short answer that got matched up anyway
// would attribute one package's vulnerabilities to another, which is worse
// than reporting nothing.
func TestOSVRefusesAMismatchedResponse(t *testing.T) {
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		_, _ = io.WriteString(w, `{"results":[{"vulns":[{"id":"GHSA-1"}]}]}`)
	}))
	defer srv.Close()

	comps := []component{
		{ecosystem: "npm", name: "a", version: "1"},
		{ecosystem: "npm", name: "b", version: "2"},
	}
	_, err := queryOSVAt(context.Background(), srv.Client(), srv.URL, comps)
	if err == nil {
		t.Fatal("a response with fewer results than queries was accepted")
	}
	if !strings.Contains(err.Error(), "positional") {
		t.Errorf("the error should say why it cannot be matched: %v", err)
	}
}

func TestOSVMapsVulnerabilitiesToTheirPackage(t *testing.T) {
	var seen map[string]any
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		_ = json.NewDecoder(r.Body).Decode(&seen)
		_, _ = io.WriteString(w, `{"results":[{"vulns":[]},{"vulns":[{"id":"GHSA-2"},{"id":"GHSA-3"}]}]}`)
	}))
	defer srv.Close()

	comps := []component{
		{ecosystem: "Go", name: "clean", version: "v1"},
		{ecosystem: "Go", name: "affected", version: "v2"},
	}
	got, err := queryOSVAt(context.Background(), srv.Client(), srv.URL, comps)
	if err != nil {
		t.Fatal(err)
	}
	if len(got[comps[0].key()]) != 0 {
		t.Errorf("vulnerabilities attributed to the clean package: %v", got)
	}
	if ids := got[comps[1].key()]; len(ids) != 2 || ids[0] != "GHSA-2" {
		t.Errorf("affected package got %v, want both advisories", ids)
	}
	// The request has to speak OSV's schema, or it answers "no vulnerabilities"
	// for everything and the whole capability quietly reports all-clear.
	queries, _ := seen["queries"].([]any)
	if len(queries) != 2 {
		t.Fatalf("request body was not a queries array: %v", seen)
	}
	first, _ := queries[0].(map[string]any)
	pkg, _ := first["package"].(map[string]any)
	if pkg["ecosystem"] != "Go" || pkg["name"] != "clean" || first["version"] != "v1" {
		t.Errorf("query shape wrong: %v", first)
	}
}

func TestOSVReportsAnErrorStatus(t *testing.T) {
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		w.WriteHeader(stdhttp.StatusTooManyRequests)
	}))
	defer srv.Close()
	_, err := queryOSVAt(context.Background(), srv.Client(), srv.URL,
		[]component{{ecosystem: "npm", name: "a", version: "1"}})
	if err == nil {
		t.Fatal("a 429 was treated as a clean result")
	}
}

func TestAnOSVQueryThatFailsWhereItWasSentNamesThatHostAlone(t *testing.T) {
	_, err := queryOSVAt(t.Context(), &stdhttp.Client{Transport: redirecttest.Transport{}}, osvBatchURL,
		[]component{{ecosystem: "npm", name: "a", version: "1"}})
	if err == nil {
		t.Fatal("a query nothing answered was read as answered")
	}
	redirecttest.Told(t, err.Error())
}

// An answer from osv.dev is read only as far as any real one goes. Both reads
// decoded the body to its end, and a JSON decoder holds a value whole before
// it unmarshals it: a proxy the machine trusts, or a mirror misbehaving,
// streaming for the length of the timeout had every one of the eight record
// fetches and the batch query buffer what it sent, in the process that
// enforces every grant, from a read that needs none.
func TestAnOSVAnswerPastAnyRealOneIsRefusedNotBuffered(t *testing.T) {
	pad := func(w io.Writer, n int) {
		chunk := strings.Repeat("x", 64<<10)
		for ; n > 0; n -= len(chunk) {
			_, _ = io.WriteString(w, chunk[:min(len(chunk), n)])
		}
	}
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		limit := osvBatchMaxBytes
		if r.Method == stdhttp.MethodGet {
			limit = osvRecordMaxBytes
		}
		_, _ = io.WriteString(w, `{"results":[{"vulns":[{"id":"GHSA-1"}]}],"id":"GHSA-1","pad":"`)
		pad(w, limit)
		_, _ = io.WriteString(w, `"}`)
	}))
	defer srv.Close()

	_, err := queryOSVAt(context.Background(), srv.Client(), srv.URL, []component{{ecosystem: "npm", name: "a", version: "1"}})
	if err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("a batch answer past the bound = %v, want it refused as more than any answer holds", err)
	}
	if _, ok := fetchOSVRecord(context.Background(), srv.Client(), srv.URL+"/GHSA-1"); ok {
		t.Error("a record past the bound was read and kept")
	}
}

// w on a finding asks what pulled its package in, so on a page of several tables it is
// bound on the one whose every row is a package: the rest say what was read and which
// control a row cites, under the same first column.
func TestTheWhyKeyReadsTheSectionThatListsPackages(t *testing.T) {
	comps := []component{{ecosystem: "Go", name: "example.com/bad", version: "v0.1.0"}, {ecosystem: "npm", name: "worse", version: "1.0.0"}}
	r := &findings.Report{}
	gradeDeps(r, inventory{all: comps, queryable: comps, manifests: []string{"go.mod"}, structure: newGraph()},
		map[string][]string{comps[0].key(): {"GHSA-1"}, comps[1].key(): {"GHSA-2"}}, nil, false, false, plugin.SurfaceCLI)
	page := r.Page(context.Background(), plugin.Request{}, depsGroupOrder, view.KeyValue{}).(view.Sections)

	var bound []string
	for _, c := range Plugin(nil, nil).Capabilities {
		if c.ID != "audit.deps" {
			continue
		}
		for _, a := range c.Actions {
			if a.Target == "audit.why" {
				bound = append(bound, a.Section)
			}
		}
	}
	if want := []string{"", grpVulnerable.ID}; !slices.Equal(bound, want) {
		t.Fatalf("audit.why is bound on sections %q, want %q: the table alone, and the packages of the page", bound, want)
	}
	i := slices.IndexFunc(page.Items, func(it view.Section) bool { return it.Key() == grpVulnerable.ID })
	if i < 0 {
		t.Fatalf("the page has no section %q", grpVulnerable.ID)
	}
	var named []string
	for _, row := range page.Items[i].View.(view.Table).Rows {
		named = append(named, row[0])
	}
	if want := []string{"example.com/bad", "worse"}; !slices.Equal(named, want) {
		t.Errorf("the rows w acts on are %q, want the packages %q", named, want)
	}
}

func TestDepsGradesAffectedPackages(t *testing.T) {
	comps := []component{
		{ecosystem: "Go", name: "example.com/clean", version: "v1.0.0"},
		{ecosystem: "Go", name: "example.com/bad", version: "v0.1.0"},
	}
	vulns := map[string][]string{comps[1].key(): {"GHSA-zzz", "GHSA-aaa"}}

	r := &findings.Report{}
	gradeDeps(r, inventory{all: comps, queryable: comps, manifests: []string{"go.mod"},
		structure: newGraph()}, vulns, nil, false, false, plugin.SurfaceCLI)

	f := mustFind(t, r, "example.com/bad")
	if f.Status != findings.Fail {
		t.Errorf("an affected package graded %q", f.Status)
	}
	// Sorted, so the same run reads the same way twice.
	if !strings.Contains(f.Detail, "GHSA-aaa, GHSA-zzz") {
		t.Errorf("advisory list not sorted: %q", f.Detail)
	}
	// Followable through a field of its own. The URL used to be the tail of
	// detail, which is the half a narrow table cuts.
	if f.Link != "https://osv.dev/vulnerability/GHSA-aaa" {
		t.Errorf("the finding should be followable: link %q", f.Link)
	}
	if strings.Contains(f.Detail, "http") {
		t.Errorf("a URL inside a sentence that is cut does not survive: %q", f.Detail)
	}
	if _, ok := find(r, "example.com/clean"); ok {
		t.Error("a package with no advisories got a finding of its own")
	}
	// A hit has to name what goes deeper — that is the plugin's first rule.
	next := mustFind(t, r, "next step")
	if !strings.Contains(next.Detail, "trivy") {
		t.Errorf("no scanner named for the depth this does not have: %q", next.Detail)
	}
}

func TestDepsSaysWhatItCouldNotCheck(t *testing.T) {
	known := []component{{ecosystem: "Go", name: "a", version: "v1"}}
	unknown := []component{{name: "mystery", version: "1.0"}}

	r := &findings.Report{}
	gradeDeps(r, inventory{
		all: append(known, unknown...), queryable: known, unknown: unknown,
		unreadable: []unreadableManifest{{path: "weird.json", reason: "invalid character"}},
		manifests:  []string{"go.mod", "weird.json"}, structure: newGraph(),
	}, nil, nil, false, false, plugin.SurfaceCLI)

	// Silent partial coverage is the failure mode that matters: a report that
	// looks complete and is not.
	unchecked := mustFind(t, r, "unchecked")
	if unchecked.Status != findings.Warn || !strings.Contains(unchecked.Detail, "mystery") {
		t.Errorf("unrecognised components not declared: %+v", unchecked)
	}
	bad := mustFind(t, r, "manifest")
	if bad.Status != findings.Warn || !strings.Contains(bad.Detail, "weird.json") {
		t.Errorf("an unparseable manifest was not declared: %+v", bad)
	}
}

// A file named on its own is read by what it is, not only by the exact name
// a directory scan looks for. requirements-dev.txt holding two pins read as a
// file with no pins at all, blamed on ranges it did not have — and so did a
// notes.txt, which is no manifest, and a JSON file that is no SBOM.
func TestAFileNamedOnItsOwnIsReadByWhatItIs(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) string {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pins := "django==3.2.0\nrequests==2.19.0\n"
	for _, p := range []string{
		write("requirements-dev.txt", pins),
		write("dev-requirements.txt", pins),
		write("requirements/prod.txt", pins),
	} {
		proj, verr := openProject(t.Context(), req(map[string]any{}), p)
		if verr != nil {
			t.Fatalf("%s: %v", p, verr)
		}
		names, shown, _, err := proj.manifests(false)
		if err != nil {
			t.Fatal(err)
		}
		if inv := read(proj.fsys, names, shown); len(inv.all) != 2 {
			t.Errorf("%s: read %d components, want the 2 it pins", p, len(inv.all))
		}
	}
	for _, p := range []string{
		write("notes.txt", "hello\n"),
		write("config.json", `{"port": 8080}`),
	} {
		_, verr := openProject(t.Context(), req(map[string]any{}), p)
		if verr == nil || verr.Code != "audit.deps.format" {
			t.Errorf("%s: want audit.deps.format, got %v", p, verr)
		}
	}
}

func TestDepsOfflineDoesNotClaimAnAllClear(t *testing.T) {
	comps := []component{{ecosystem: "Go", name: "a", version: "v1"}}
	r := &findings.Report{}
	gradeDeps(r, inventory{all: comps, queryable: comps, manifests: []string{"go.mod"},
		structure: newGraph()}, nil, nil, false, true, plugin.SurfaceCLI)

	f := mustFind(t, r, "advisories")
	if f.Status != findings.Info {
		t.Errorf("offline graded %q — it must not read as a clean bill of health", f.Status)
	}
	if status, _ := r.Worst(); status != findings.OK {
		t.Errorf("an offline inventory graded the project %q", status)
	}
	// Nor as "no issues found" in the overall, which is the line read.
	if _, tally := r.Worst(); !strings.Contains(tally, "could not run") {
		t.Errorf("an offline inventory's overall reads %q", tally)
	}
	if !strings.Contains(f.Detail, "--offline") {
		t.Errorf("the finding should say why nothing was checked: %q", f.Detail)
	}
}

// The flat component list has no size bound of its own, unlike the edge
// graph's maxEdges — fed by the same untrusted lockfiles/SBOMs (including
// one read from an in-memory clone of an arbitrary --path repository URL),
// and at least as large, so a single oversized manifest could grow it
// without bound. read() now caps it the same way, and says so rather than
// silently covering less than it appears to.
func TestReadCapsTheComponentListAndSaysSo(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"lockfileVersion": 3, "packages": {"": {"name": "root", "version": "1.0.0"}`)
	for i := 0; i < maxComponents+1; i++ {
		b.WriteString(`, "node_modules/pkg` + strconv.Itoa(i) + `": {"version": "1.0.0"}`)
	}
	b.WriteString("}}")

	fsys := fstest.MapFS{"package-lock.json": &fstest.MapFile{Data: []byte(b.String())}}
	inv := read(fsys, []string{"package-lock.json"}, []string{"package-lock.json"})

	if !inv.truncated {
		t.Fatal("a manifest declaring more than maxComponents components was not reported as truncated")
	}
	if len(inv.all) > maxComponents {
		t.Fatalf("inv.all holds %d components, more than the %d bound", len(inv.all), maxComponents)
	}
}

// Each affected package held in two versions says how many copies there are,
// and counting them was a pass over the whole inventory per package: the
// square of what the file declares, three seconds for ten thousand of them.
// read counts them once, so describing a package never goes back over the
// inventory — which this holds it to by taking the inventory away.
func TestHowManyCopiesIsCountedOncePerInventory(t *testing.T) {
	lock := `{"lockfileVersion": 3, "packages": {"": {"name": "root", "version": "1.0.0"},
	  "node_modules/lodash": {"version": "4.17.21"},
	  "node_modules/a/node_modules/lodash": {"version": "3.10.1"},
	  "node_modules/b/node_modules/lodash": {"version": "2.4.2"}}}`
	fsys := fstest.MapFS{"package-lock.json": &fstest.MapFile{Data: []byte(lock)}}
	inv := read(fsys, []string{"package-lock.json"}, []string{"package-lock.json"})
	c := inv.all[0]
	inv.all = nil
	if got := whereFrom(inv, c); !strings.Contains(got, "one of 3 copies here") {
		t.Errorf("whereFrom = %q, want it to count the three copies read found", got)
	}
}

func TestEveryDepsFindingLandsInADeclaredGroup(t *testing.T) {
	declared := map[findings.Group]bool{}
	for _, g := range depsGroupOrder {
		declared[g] = true
	}
	comps := []component{{ecosystem: "Go", name: "a", version: "v1"}, {name: "b", version: "2"}}
	for _, offline := range []bool{true, false} {
		r := &findings.Report{}
		gradeDeps(r, inventory{
			all: comps, queryable: comps[:1], unknown: comps[1:],
			unreadable: []unreadableManifest{{path: "x.json", reason: "unexpected end of JSON input"}},
			manifests:  []string{"go.mod"}, structure: newGraph(),
		}, map[string][]string{comps[0].key(): {"GHSA-1"}}, nil, false, offline, plugin.SurfaceCLI)
		for _, f := range r.Findings {
			if !declared[f.Group] {
				t.Errorf("finding %q is in group %q, which the detail page never renders", f.Check, f.Group)
			}
			if f.Ref.CWE == "" {
				t.Errorf("finding %q cites no control", f.Check)
			}
		}
	}
}
