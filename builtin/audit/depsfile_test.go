package audit

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// tree writes files under a new directory, a name that ends in a slash as an empty
// directory, and is where that is.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		at := filepath.Join(root, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(at, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// filesOf is the file each finding of a report is about, by the check, of the ones that
// say one.
func filesOf(t *testing.T, v view.View) map[string]string {
	t.Helper()
	tbl, ok := v.(view.Table)
	if !ok {
		t.Fatalf("want a table, got %s", view.TypeOf(v))
	}
	out := map[string]string{}
	at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == "File" })
	if at < 0 {
		return out
	}
	for i, r := range tbl.Rows {
		if file := tbl.Value(i, at); file != "" {
			out[r[0]] = file
		}
	}
	return out
}

// A finding of a lockfile says which, by its path from the root of the repository and not
// by the path that was typed, which is how a code host knows it: from a subdirectory, by
// an absolute path and for one file named on its own alike.
func TestAFindingNamesItsLockfileFromTheRootOfTheRepository(t *testing.T) {
	root := tree(t, map[string]string{
		".git/":                        "",
		"services/pay/go.mod":          "module x\n\nrequire example.com/a v1.0.0\n",
		"services/pay 100%/x.txt":      "",
		"services/py/requirements.txt": "flask>=1.0\nrequests==2.19.0\n",
	})
	t.Chdir(filepath.Join(root, "services"))
	for _, path := range []string{"py", filepath.Join(root, "services", "py"), "py/requirements.txt", "."} {
		v, err := runDeps(t.Context(), req(map[string]any{"path": path, "offline": true, "recursive": path == "."}))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		got := filesOf(t, v)
		if got["unpinned"] != "services/py/requirements.txt" {
			t.Errorf("%s: the finding is about %q", path, got["unpinned"])
		}
		// What is only said, or was not asked, is about no file.
		if len(got) != 1 {
			t.Errorf("%s: the files are %v, want the one finding's", path, got)
		}
	}
}

// Around no repository a path is what was typed, which is what the reader can open, and a
// repository above what the call may read is none. A link is followed to the file, since
// the repository has that one.
func TestAPathIsWrittenFromTheRepositoryAroundIt(t *testing.T) {
	root := tree(t, map[string]string{".git/": "", "a/go.mod": "", "b/sub/.git": "gitdir: ../x", "b/sub/go.mod": ""})
	if err := os.Symlink(filepath.Join(root, "a", "go.mod"), filepath.Join(root, "b", "go.mod")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	nowhere := func(string) (fs.FileInfo, error) { return nil, errors.New("not to be read") }
	for _, c := range []struct {
		path string
		stat func(string) (fs.FileInfo, error)
		want string
	}{
		{"a/go.mod", os.Stat, "a/go.mod"},
		{"./b/../a/go.mod", os.Stat, "a/go.mod"},
		{filepath.Join(root, "a", "go.mod"), os.Stat, "a/go.mod"},
		{"b/go.mod", os.Stat, "a/go.mod"},
		{"b/sub/go.mod", os.Stat, "go.mod"},
		{"a/go.mod", nowhere, "a/go.mod"},
		{"./a/go.mod", nowhere, "./a/go.mod"},
	} {
		if got := inRepository(c.stat, c.path); got != c.want {
			t.Errorf("%s is written %q, want %q", c.path, got, c.want)
		}
	}
}

// A package that several lockfiles name is one finding, since it is one thing to upgrade.
// It is about the first of them, never about the SBOM beside it, which nobody edits, and
// it says the others: fixed in one, the project still has it.
func TestAPackageInSeveralLockfilesNamesThemAll(t *testing.T) {
	comps := dedupe([]component{
		{ecosystem: "npm", name: "lodash", version: "4.17.20", source: "bom.json"},
		{ecosystem: "npm", name: "lodash", version: "4.17.20", source: "web/package-lock.json"},
		{ecosystem: "npm", name: "lodash", version: "4.17.20", source: "web/package-lock.json"},
		{ecosystem: "npm", name: "lodash", version: "4.17.20", source: "admin/yarn.lock"},
		{ecosystem: "npm", name: "qs", version: "6.5.1", source: "bom.json"},
		{ecosystem: "npm", name: "ms", version: "0.7.0", source: "web/package-lock.json"},
	})
	r := &findings.Report{}
	gradeDeps(r, inventory{all: comps, queryable: comps, manifests: []string{"bom.json"}, structure: newGraph()},
		map[string][]string{comps[0].key(): {"GHSA-a"}, comps[1].key(): {"GHSA-b"}, comps[2].key(): {"GHSA-c"}},
		nil, false, false, plugin.SurfaceCLI)
	type found struct{ file, also string }
	got := map[string]found{}
	for _, f := range r.Findings {
		if f.Status == findings.Fail {
			_, also, _ := strings.Cut(f.Detail, "also in ")
			got[f.Check] = found{f.File, also}
		}
	}
	for check, want := range map[string]found{
		"lodash": {"web/package-lock.json", "admin/yarn.lock"},
		"qs":     {"bom.json", ""},
		"ms":     {"web/package-lock.json", ""},
	} {
		if got[check] != want {
			t.Errorf("%s is about %+v, want %+v", check, got[check], want)
		}
	}
}

// Each finding a job can fail on has a file, one about the scan as a whole included, which
// stands on the first lockfile of it: a code host refuses the whole of a report for one result
// that has none.
func TestEveryDependencyFindingHasAFile(t *testing.T) {
	root := tree(t, map[string]string{
		".git/":           "",
		"bom.json":        `{"bomFormat": "CycloneDX", "components": [{"name": "libfoo", "version": "1", "purl": "pkg:generic/libfoo@1"}]}`,
		"Cargo.lock":      "[[package]]\nname = \"serde\"\nversion = \"1.0.0\"\n",
		"go.mod":          "module x\n\nrequire example.com/a v1.0.0\n",
		"bun.lockb":       "\x00",
		"closed/go.mod":   "module x\n",
		"closed/x/go.mod": "module x\n",
	})
	t.Chdir(root)
	names, _, err := findManifests(os.DirFS("."), false)
	if err != nil {
		t.Fatal(err)
	}
	proj := &project{fsys: os.DirFS("."), shown: func(p string) string { return p }, file: func(p string) string { return "repo/" + p }}
	r := &findings.Report{}
	gradeDeps(r, read(proj.fsys, names, names), nil, nil, false, true, plugin.SurfaceCLI)
	addCoverage(r, coverage{truncated: true, unreadable: []string{"closed"}})
	proj.place(r, names, names)
	want := map[string]string{"manifest": "repo/bun.lockb", "unchecked": "repo/bom.json", "scan": "repo/go.mod"}
	for _, f := range r.Findings {
		switch f.Status {
		case findings.Warn, findings.Fail:
			if f.File != want[f.Check] {
				t.Errorf("%s (%s) is about %q, want %q", f.Check, f.Detail, f.File, want[f.Check])
			}
		default:
			if f.File != "" {
				t.Errorf("%s, which is no finding, is about %q", f.Check, f.File)
			}
		}
	}
}

// A project whose every line is a range has nothing to ask about, and what it is told is
// which lines those are: a go.mod was sent to look for a requirements.txt.
func TestAManifestOfRangesOnlySaysWhatItLeftOut(t *testing.T) {
	for file, tc := range map[string]struct{ body, check, says string }{
		"go.mod":           {"module x\n\ngo 1.24\n", "standard library", "go.mod says go 1.24 and no release of it"},
		"requirements.txt": {"flask>=1.0\n", "unpinned", "flask"},
	} {
		names := []string{file}
		r := &findings.Report{}
		gradeDeps(r, read(fstest.MapFS{file: {Data: []byte(tc.body)}}, names, names), nil, nil, false, true, plugin.SurfaceCLI)
		said := map[string]string{}
		for _, f := range r.Findings {
			said[f.Check] = f.Detail
		}
		if !strings.Contains(said[tc.check], tc.says) {
			t.Errorf("%s: nothing says %q: %v", file, tc.says, said)
		}
		if want := "read 1 manifest and found no dependency with a version"; said["dependencies"] != want {
			t.Errorf("%s: says %q, want %q", file, said["dependencies"], want)
		}
	}
}

// The clients of a machine are no one thing that a finding could be said to be about, and how
// many files were read is no name for them: it changes with the next client.
func TestTheAuditOfTheClientsIsAboutNoOneThing(t *testing.T) {
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".cursor/mcp.json": {`{"mcpServers": {"a": {"command": "npx", "args": ["-y", "some-server"]}}}`, 0o600}})
	v, err := runClients(t.Context(), req(map[string]any{"detail": true}), testCatalog)
	if err != nil {
		t.Fatal(err)
	}
	r, about, ok := findings.Read(v)
	if !ok || len(r.Findings) == 0 || about != "" {
		t.Errorf("a page of %+v is read as one about %q (%v)", r, about, ok)
	}
}

// The configuration a project brings is a file of its repository. The ones in a home
// directory are the person's, and no code host has them.
func TestOnlyAProjectsAgentConfigurationIsAFileOfItsRepository(t *testing.T) {
	type file = struct {
		body string
		mode os.FileMode
	}
	fakeHome(t, map[string]file{
		".cursor/mcp.json": {`{"mcpServers": {"a": {"command": "npx", "args": ["-y", "some-server"]}}}`, 0o600},
	})
	wd := tree(t, map[string]string{
		".git/":         "",
		"app/.mcp.json": `{"mcpServers": {"b": {"command": "npx", "args": ["-y", "other-server"]}}}`,
	})
	t.Chdir(filepath.Join(wd, "app"))
	v, err := runClients(t.Context(), req(map[string]any{}), testCatalog)
	if err != nil {
		v = incomplete(t, err, "audit.clients.incomplete")
	}
	files := map[string]bool{}
	for _, file := range filesOf(t, v) {
		files[file] = true
	}
	if len(files) != 1 || !files["app/.mcp.json"] {
		t.Errorf("the files are %v, want the project's alone", files)
	}
}
