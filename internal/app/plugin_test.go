package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/this-is-tobi/rta/builtin/all"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The M2 acceptance gate, as close to mechanically as it can be checked:
// scaffold a plugin, build it, and load it through the real host. If the
// template stops compiling — a renamed field in pkg/plugin, a changed handler
// signature — this fails, rather than a stranger discovering it.
//
// It is the most valuable test in this file by a distance. A scaffold is a
// copy of the SDK's surface frozen at the moment it was written, and nothing
// else in the tree references it, so it is exactly the kind of code that rots
// without anybody noticing until somebody new arrives.
func TestTheScaffoldBuildsAndLoads(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles a binary")
	}
	root := repoRoot(t)
	dir := filepath.Join(t.TempDir(), "rta-plugin-probe")

	s := scaffold{
		Name:    "probe",
		Binary:  pluginhost.Prefix + "probe",
		Module:  "rta-plugin-probe",
		RtaMod:  rtaModule,
		RtaPath: root,
	}
	if _, err := s.write(dir, false); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"main.go", "main_test.go", "go.mod", "README.md", ".gitignore"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}

	made := scaffoldMade(dir, s)
	if made.err != nil {
		t.Fatal(made.err)
	}

	// The scaffold ships a conformance test, so it had better pass. An author
	// whose first `go test` fails on generated code learns to ignore it.
	//
	// And it runs the one capability the scaffold has. The suite cannot invent
	// a required input, so a scaffold that left conformanceInputs empty passed
	// with the greeting "not run": green, and checking nothing, which is the
	// outcome the test's own comment warns an author against.
	if strings.Contains(made.tested, "not run") {
		t.Errorf("the scaffold's own capability is not driven by its conformance suite:\n%s", made.tested)
	}

	// And it is a plugin rta accepts, not merely a program that builds.
	h := pluginhost.New()
	t.Cleanup(h.CloseAll)
	c, err := h.Open(context.Background(), made.binary)
	if err != nil {
		t.Fatalf("the scaffolded plugin did not load: %v", err)
	}
	if c.Declared.Name != "probe" {
		t.Errorf("declared name = %q, want probe", c.Declared.Name)
	}
	if len(c.Declared.Capabilities) != 1 {
		t.Fatalf("capabilities = %d, want 1", len(c.Declared.Capabilities))
	}
	cap := c.Declared.Capabilities[0]
	if cap.ID != "probe.greet" {
		t.Errorf("capability id = %q", cap.ID)
	}
	v, err := cap.Run(context.Background(), plugin.NewRequest(map[string]any{"name": "world"}, false, false))
	if err != nil {
		t.Fatalf("running the scaffolded capability: %v", err)
	}
	if text, _ := v.(view.Text); !strings.Contains(text.Body, "world") {
		t.Errorf("body = %q", text.Body)
	}
}

// Nothing is written when anything would be overwritten. A scaffold that
// creates three files and refuses on the fourth leaves a directory that is
// neither empty nor a plugin, and the author has to work out which half is
// theirs.
func TestScaffoldingRefusesRatherThanOverwrites(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "main.go")
	if err := os.WriteFile(existing, []byte("package mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := scaffold{Name: "x", Binary: "rta-plugin-x", Module: "rta-plugin-x", RtaMod: rtaModule}
	_, err := s.write(dir, false)
	if err == nil {
		t.Fatal("an existing main.go was overwritten")
	}
	if ve, ok := err.(*view.Error); !ok || ve.Code != "plugin.exists" {
		t.Errorf("error = %v, want plugin.exists", err)
	}
	if data, _ := os.ReadFile(existing); string(data) != "package mine\n" {
		t.Error("the existing file was modified")
	}
	// And none of the others landed either.
	for _, name := range []string{"go.mod", "README.md", ".gitignore", "main_test.go"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s was written despite the refusal", name)
		}
	}
}

// The suite's notes are test log lines: `go test` prints them for a failing
// test and under -v, and the scaffold's test passes from the first minute, so
// an author who only ran `go test ./...` never saw the verb advice, a keyword
// the ID already carries or a waiver in force. The two places that tell an
// author how to try the plugin out say how to read them.
func TestTheScaffoldSaysHowToReadTheConformanceNotes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "rta-plugin-probe")
	s := scaffold{Name: "probe", Binary: "rta-plugin-probe", Module: "rta-plugin-probe", RtaMod: rtaModule,
		GoVersion: "1.26"}
	if _, err := s.write(dir, false); err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile(filepath.Join(dir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(readme), "go test -v") {
		t.Errorf("the scaffold's README does not name `go test -v`:\n%s", readme)
	}
	var next string
	for _, p := range scaffoldAnswer(s, dir, nil, false).Pairs {
		if p.Key == "next" {
			next = p.Value
		}
	}
	if !strings.Contains(next, "go test -v") {
		t.Errorf("plugin new's next step does not name `go test -v`: %q", next)
	}
}

// The written .gitignore has to cover both names a build can actually
// produce, not just the installed one — found by running `make plugins`
// against plugins/pg and plugins/eol, both scaffolded into a short
// plugins/<name> directory (this repo's own convention for a first-party
// plugin) rather than the default plugins/rta-plugin-<name>, where
// `go build ./...` names its output after the directory instead of
// {{.Binary}}. plugins/pg had been carrying that artifact as a tracked file
// since it was written, for exactly this reason.
func TestScaffoldedGitignoreCoversBothBuildArtifactNames(t *testing.T) {
	dir := scaffoldedRepo(t, "eol")
	ignored := gitIgnored(t, dir, "rta-plugin-eol", "eol")
	for _, name := range []string{"rta-plugin-eol", "eol"} {
		if !ignored[name] {
			t.Errorf("a built binary called %s is not ignored", name)
		}
	}
}

// A plugin named for its domain is the ordinary case, and a package of the
// same name beside main.go is the ordinary layout. The unanchored .gitignore
// the scaffold wrote hid that package — and internal/<name>/ — from `git add`
// without a word, and the loss surfaced as a build that failed in CI or in
// somebody's clone.
func TestScaffoldedGitignoreDoesNotHideAPackageNamedLikeThePlugin(t *testing.T) {
	dir := scaffoldedRepo(t, "weather")
	for _, path := range []string{"weather/client.go", "internal/weather/api.go", "pkg/weather/api.go", "main.go"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte("package weather\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ignored := gitIgnored(t, dir, "weather/client.go", "internal/weather/api.go", "pkg/weather/api.go", "main.go")
	for path, hidden := range ignored {
		if hidden {
			t.Errorf("%s is ignored: a source file never reaches a commit", path)
		}
	}
}

// scaffoldedRepo is a scaffold for a plugin called name, written into a fresh
// git repository.
func scaffoldedRepo(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	s := scaffold{Name: name, Binary: "rta-plugin-" + name, Module: "rta-plugin-" + name, RtaMod: rtaModule}
	if _, err := s.write(dir, false); err != nil {
		t.Fatal(err)
	}
	if out, err := gitIn(dir, "init", "-q", ".").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir
}

// gitIgnored says, for each path, whether git would ignore it in dir. Paths
// that do not exist yet are created as empty files: the question is about the
// patterns, and git answers it by name.
func gitIgnored(t *testing.T, dir string, paths ...string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, path := range paths {
		full := filepath.Join(dir, path)
		if _, err := os.Stat(full); err != nil {
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, nil, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		err := gitIn(dir, "check-ignore", "-q", path).Run()
		var exit *exec.ExitError
		switch {
		case err == nil:
			out[path] = true
		case errors.As(err, &exit) && exit.ExitCode() == 1:
			out[path] = false
		default:
			t.Fatalf("git check-ignore %s: %v", path, err)
		}
	}
	return out
}

// gitIn is a git(1) run in dir that reads no configuration but the
// repository's own: a global excludes file on the machine running the suite
// would otherwise answer for the scaffold's.
func gitIn(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	return cmd
}

// The name becomes a cobra command, the prefix of every capability ID and
// part of a filename, so it has to satisfy all three.
func TestPluginNamesAreCheckedAgainstWhatTheyBecome(t *testing.T) {
	for _, ok := range []string{"pg", "kube", "my-plugin", "s3", "a"} {
		if verr := checkName(ok); verr != nil {
			t.Errorf("%q was refused: %v", ok, verr)
		}
	}
	for _, bad := range []string{
		"",          // nothing
		"My-Plugin", // a command nobody would type twice
		"my.plugin", // would make a capability ID with two dots
		"my plugin", // not one argv element
		"-leading",  // reads as a flag
		"9lives",    // a command starting with a digit
		"../escape", // part of a filename
		"a/b",       // ditto
		strings.Repeat("x", 40),
	} {
		if verr := checkName(bad); verr == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// A checkout under a directory with a space in its name is an ordinary one, and
// go.mod reads a bare path up to that space: the scaffold's did not parse, and no
// build of it could.
func TestAScaffoldsGoModParsesWhateverTheCheckoutIsCalled(t *testing.T) {
	for _, checkout := range []string{"/src/my rta", "/src/rta (old)", `/src/r"t"a`, "/src/rta's", "/src/a,b", "/src/rta//x", "/src/plain"} {
		dir := t.TempDir()
		s := scaffold{Name: "x", Binary: "rta-plugin-x", Module: "rta-plugin-x", RtaMod: rtaModule, RtaPath: checkout}
		if _, err := s.write(dir, false); err != nil {
			t.Fatal(err)
		}
		edit := exec.Command("go", "mod", "edit", "-json")
		edit.Dir = dir
		out, err := edit.CombinedOutput()
		if err != nil {
			t.Errorf("%s: go.mod does not parse: %s", checkout, out)
			continue
		}
		var mod struct {
			Replace []struct{ New struct{ Path string } }
		}
		if err := json.Unmarshal(out, &mod); err != nil {
			t.Fatal(err)
		}
		if len(mod.Replace) != 1 || mod.Replace[0].New.Path != checkout {
			t.Errorf("%s: go.mod builds against %+v", checkout, mod.Replace)
		}
	}
}

// modulePaths says of a path whether the go command takes it as the module of a
// plugin, which is a main package at the module's root.
var modulePaths = map[string]bool{
	"rta-plugin-probe": true, "github.com/you/rta-plugin-probe": true, "EXAMPLE.com/X": true, "127.0.0.1/x": true,
	"example.com/a_b.c": true, "example.com/a+b": true, "example.com/x-": true, "example.com/x..y": true, "example.com/foo~": true,
	".hidden/x": true, "example.com/.x": true, "_x/y": true, "git.sr.ht/~you/probe": true, "example.com/-x/y": true,
	"a b": false, "a\"b": false, "a\tb": false, "\u00e9": false, "a@v1": false, "https://example.com/x": false, "a//b": false,
	"m\nreplace x => /tmp/x": false, "m\n": false, "m\r": false, "m // x": false,
	"/abs": false, "a/": false, "./a": false, "a/../b": false, "example.com/a.": false, "example.com/...": false,
	"-x": false, "~x/y": false, "+x/y": false, "example.com/-x": false, "example.com/~x": false, "example.com/+x": false,

	"example.com/con-x": true, "example.com/com0": true, "example.com/foo~x1": true,
	"example.com/con": false, "example.com/CON.x": false, "aux/x": false, "example.com/com1": false, "example.com/foo~1": false, "a~1.b/x": false,

	"example.com/x/v2": true, "example.com/x/v10": true, "example.com/x/v": true, "example.com/xv1": true, "example.com/v1/x": true, "v1": true,
	"example.com/x/v0": false, "example.com/x/v1": false, "example.com/x/v02": false, "example.com/x/v2.1": false,
	"gopkg.in/x.v0": true, "gopkg.in/x.v1": true, "gopkg.in/you/x.v2-unstable": true,
	"gopkg.in/x": false, "gopkg.in/x/v2": false, "gopkg.in/x.v01": false, "gopkg.in/x.v1/y": false,

	"go/x": true, "test": true, "main": true,
	"go": false, "toolchain": false, "std": false, "cmd": false, "all": false, "tool": false, "work": false, "C": false,
}

// --module goes into go.mod as it is given, where a line break starts another
// directive and a space leaves a file no go command reads.
func TestPluginNewTakesTheModulePathsTheGoCommandTakes(t *testing.T) {
	run := session(t, registry.New())
	for module, takes := range modulePaths {
		_, _, err := run("plugin", "new", "probe", "--dir", filepath.Join(t.TempDir(), "p"), "--module="+module, "--dry-run")
		var ve *view.Error
		if takes && err != nil {
			t.Errorf("--module %q was refused: %v", module, err)
		}
		if !takes && (!errors.As(err, &ve) || ve.Code != "plugin.badmodule") {
			t.Errorf("--module %q = %v, want plugin.badmodule", module, err)
		}
	}
}

// The table is held to the go command itself, since the rules are Go's and are
// written out here a second time.
func TestTheGoCommandAgreesOnTheModulePaths(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command for every path")
	}
	for module, takes := range modulePaths {
		t.Run(module, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			out, err := goFromCache(dir, "mod", "init", "--", module).CombinedOutput()
			if err == nil {
				if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				out, err = goFromCache(dir, "list", ".").CombinedOutput()
			}
			if (err == nil) != takes {
				t.Errorf("the table says %v of %q, and the go command: %v\n%s", takes, module, err, out)
			}
		})
	}
}

// The answer's steps are pasted into a shell, so a directory in one is a word of
// that shell: `cd my plugin` goes to another directory, and a name holding $(…)
// runs what it holds.
func TestTheScaffoldsNextStepsQuoteTheDirectoryForAShell(t *testing.T) {
	t.Setenv("HOME", "/home/a b")
	s := scaffold{Name: "x", Binary: "rta-plugin-x", Module: "rta-plugin-x", RtaMod: rtaModule}
	for dir, want := range map[string]string{
		"plain":       "`cd plain`",
		"my plugin":   "`cd 'my plugin'`",
		"$(touch it)": "`cd '$(touch it)'`",
		"-x":          "`cd ./-x`",
	} {
		steps := map[string]string{}
		for _, pair := range scaffoldAnswer(s, dir, nil, false).Pairs {
			steps[pair.Key] = pair.Value
		}
		if !strings.HasPrefix(steps["next"], want) {
			t.Errorf("next = %q, want it to open with %s", steps["next"], want)
		}
		if want := "`go build -o '/home/a b/.local/bin/rta-plugin-x' .`"; !strings.HasPrefix(steps["to install it"], want) {
			t.Errorf("to install it = %q, want it to open with %s", steps["to install it"], want)
		}
	}
}

// The scaffold's files are filled by replacing their marks, and a mark no
// value answers for is left as it is: a file an author would be handed with
// {{.Something}} in it.
func TestNoFileOfAScaffoldKeepsAMark(t *testing.T) {
	base := scaffold{Name: "hello", Binary: "rta-plugin-hello", Module: "example.com/hello", RtaMod: rtaModule}
	local, released := base, base
	local.RtaPath, released.RtaVersion = "/somewhere/rta", "v0.18.0"
	shapes := map[string]scaffold{"a checkout": local, "a release": released, "neither": base}
	for _, role := range scaffoldRoles() {
		reached := base
		reached.Reaches = role
		shapes["neither, reaches "+string(role)] = reached
	}
	for shape, s := range shapes {
		dir := t.TempDir()
		files, err := s.write(dir, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range files {
			body, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if _, after, found := strings.Cut(string(body), "{{"); found {
				t.Errorf("built against %s, %s keeps the mark {{%.20s", shape, name, after)
			}
		}
	}
}

// The replace directive is what makes a scaffold build before rta is
// published, so an absent source has to be said out loud rather than emitted
// as a path that is not there.
func TestTheReplaceDirectiveIsOnlyEmittedWhenItPointsSomewhere(t *testing.T) {
	with := scaffold{Name: "x", Binary: "rta-plugin-x", Module: "m", RtaMod: rtaModule, RtaPath: "/somewhere/rta"}
	dir := t.TempDir()
	if _, err := with.write(dir, false); err != nil {
		t.Fatal(err)
	}
	mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mod), "replace "+rtaModule+" => /somewhere/rta") {
		t.Errorf("go.mod has no replace:\n%s", mod)
	}

	// Without a checkout the plugin requires the released module at the
	// scaffolding rta's own version: a stranger with a release binary needs
	// no source tree of anything. This used to demand --rta-source on the
	// stale premise that the module was unpublished.
	released := with
	released.RtaPath, released.RtaVersion = "", "v0.18.0"
	other := t.TempDir()
	if _, err := released.write(other, false); err != nil {
		t.Fatal(err)
	}
	mod, err = os.ReadFile(filepath.Join(other, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(mod), "replace") {
		t.Errorf("a replace was emitted with nothing to point at:\n%s", mod)
	}
	if !strings.Contains(string(mod), "require "+rtaModule+" v0.18.0") {
		t.Errorf("go.mod does not require the released module:\n%s", mod)
	}
	if !strings.Contains(string(mod), "go "+toolchainVersion()) {
		t.Errorf("go.mod does not carry the toolchain's go directive:\n%s", mod)
	}
	if steps := buildsAgainst(released); strings.Contains(steps, "--rta-source") || !strings.Contains(steps, "v0.18.0") {
		t.Errorf("the answer should name the required release, not a missing checkout:\n%s", steps)
	}

	// A build that knows no version names none, and says `go mod tidy` will
	// pick the latest — rather than inventing one.
	unknown := released
	unknown.RtaVersion = ""
	third := t.TempDir()
	if _, err := unknown.write(third, false); err != nil {
		t.Fatal(err)
	}
	mod, err = os.ReadFile(filepath.Join(third, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(mod), rtaModule) {
		t.Errorf("an unknown version produced a require line anyway:\n%s", mod)
	}
	if steps := buildsAgainst(unknown); !strings.Contains(steps, "latest") {
		t.Errorf("the answer does not say the latest release is what tidy picks:\n%s", steps)
	}
}

// The version a scaffold requires is the one this binary states about
// itself: the release stamp, or the module version the toolchain recorded
// for a `go install …@vX` build, and nothing for a build that is neither.
func TestReleasedVersionComesFromTheStampOrNotAtAll(t *testing.T) {
	for stamp, want := range map[string]string{
		"0.18.0":  "v0.18.0",
		"v0.18.0": "v0.18.0",
		" 1.2.3 ": "v1.2.3",
	} {
		if got := releasedVersion(stamp); got != want {
			t.Errorf("releasedVersion(%q) = %q, want %q", stamp, got, want)
		}
	}
	// Under `go test` the main module's version is (devel), so a "dev" stamp
	// has nothing to fall back on.
	if got := releasedVersion("dev"); got != "" {
		t.Errorf("releasedVersion(dev) = %q, want nothing", got)
	}
	for _, notAVersion := range []string{"(devel)", "v0.18.1-0.20260901120000-abcdef123456", "pr-12", ""} {
		if got := semverOf(notAVersion); got != "" {
			t.Errorf("semverOf(%q) = %q, want nothing", notAVersion, got)
		}
	}
}

// localRta walks up, because scaffolding beside a checkout is as common as
// scaffolding inside one.
func TestLocalRtaFindsTheCheckoutFromBelow(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"),
		[]byte("module "+rtaModule+"\n\ngo 1.25\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := localRta(deep); got != root {
		t.Errorf("localRta(%q) = %q, want %q", deep, got, root)
	}
	// A directory with a different module must not match.
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "go.mod"),
		[]byte("module example.com/other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := localRta(other); got == other {
		t.Errorf("localRta matched an unrelated module at %q", other)
	}
}

// repoRoot is the rta checkout these tests run inside.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatalf("cannot find the rta checkout at %s: %v", dir, err)
	}
	return dir
}

// goFromCache is a go(1) run whose dependencies come from the module cache and
// nowhere else.
//
// This test was a network test, and nothing about what it checks needed to
// be. A scaffold is a new module, so its go.sum starts empty, and cmd/go
// records a checksum it does not already hold by asking the checksum database
// first — useSumDB is GOSUMDB != "off", and a module sitting in the cache
// does not change that answer. So each of the sixty-odd hashes a fresh `go
// mod tidy` writes is a lookup against sum.golang.org, and nothing else in
// this repository ever asks it anything: every other `go` command here runs
// inside a module whose go.sum is committed and complete, so it never adds a
// line and never fills the on-disk lookup cache that would answer offline. On
// a runner that has only ever built rta that cache is empty and this tidy is
// the only thing in the job that touches the network at all — which is how a
// 30-second DNS timeout on "verifying module: github.com/hashicorp/go-plugin@v1.8.0"
// came to fail a release.
//
// GOSUMDB=off is what removes the call, and it gives up nothing. Every module
// the template can reach is one this test binary is already linked against,
// downloaded and verified against rta's own committed go.sum on the way in;
// the hashes tidy then writes into a temp directory it deletes are a
// restatement of hashes this checkout already pins.
//
// GOPROXY is deliberately left alone. A brand-new go.mod has none of the
// //indirect completeness a tidied one carries, so `go mod tidy` on it falls
// back to Go's pre-1.17 eager graph loading — which, unlike a build, walks
// the *test* imports of every module in the graph to establish the pruned
// form. Measured directly: with a cold GOMODCACHE and GOPROXY=off, tidy fails
// on golang.org/x/exp/maps — a test-only dependency of a dependency four
// hops down (xo/terminfo, via colorprofile) — that `go mod graph` in rta's own,
// already-tidy checkout never touches, because rta's pruned graph has no
// reason to load it either. Nothing here can warm that offline: the set is a
// property of eager loading on an untidy module, not of what rta happens to
// import. So GOSUMDB=off carries the whole fix by itself, exactly as it did
// before GOPROXY=off was added on top: it removes the one call the original
// failure actually made (a sumdb lookup, routed through the proxy, is what
// timed out — "verifying module: … Get https://proxy.golang.org/sumdb/…"),
// and everything tidy still needs to fetch keeps using the ambient GOPROXY,
// the same one every other `go get`/`go mod tidy` on this machine or on a
// GitHub-hosted runner already resolves.
//
// Appended rather than prepended: os/exec keeps the last value for a repeated
// key, so this wins over whatever the machine running the suite has set.
func goFromCache(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOSUMDB=off")
	return cmd
}

// madeScaffold is a scaffold as its author has it a minute after `rta plugin new`.
type madeScaffold struct {
	binary string
	tested string // what `go test -v` said
	err    error  // what any of the commands had to say against it
}

// scaffoldMade puts the scaffold written to dir through what its author runs first: tidied,
// then built, vetted and tested. The last three at the same time, since none needs another's
// result: a go command is one step after another for most of its time, and a scaffold of
// each kind put through four of them in turn was the longest test of the suite.
func scaffoldMade(dir string, s scaffold) madeScaffold {
	made := madeScaffold{binary: filepath.Join(dir, s.Binary)}
	run := func(failed string, args ...string) (string, error) {
		out, err := goFromCache(dir, args...).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%s: %w\n%s", failed, err, out)
		}
		return string(out), nil
	}
	if _, made.err = run("go mod tidy on a fresh scaffold failed", "mod", "tidy"); made.err != nil {
		return made
	}
	var compiles, vetted, passes error
	var wg sync.WaitGroup
	wg.Go(func() { _, compiles = run("the scaffold does not compile", "build", "-o", made.binary, ".") })
	wg.Go(func() { _, vetted = run("go vet has something to say about the scaffold", "vet", "./...") })
	wg.Go(func() { made.tested, passes = run("the scaffold fails its own tests", "test", "-v", "./...") })
	wg.Wait()
	made.err = errors.Join(compiles, vetted, passes)
	return made
}

// An error a command returns without printing it must reach the user.
//
// The rule this replaced could not hold: the top-level handler suppressed
// *every* *view.Error, on the assumption that runCapability — which prints
// its own — was the only thing producing one. It was not. `rta plugin dev`
// returns view.Errors of its own, and every one of them vanished, so a plugin
// that failed to compile exited 1 with nothing on the terminal at all.
//
// The default is now inverted: an unmarked view.Error is printed, and only
// the ones explicitly marked as already-rendered are suppressed. A new
// command that returns one gets it shown, which is the behaviour worth having
// by default because its failure mode is loud rather than silent.
func TestOnlyAlreadyPrintedErrorsAreSuppressed(t *testing.T) {
	raw := view.Errorf("plugin.dev.build", "the build failed").WithHint("run go mod tidy")

	if _, ok := any(raw).(RenderedError); ok {
		t.Fatal("a plain view.Error claims to have been rendered")
	}
	marked := Rendered(raw)
	if _, ok := marked.(RenderedError); !ok {
		t.Fatalf("Rendered returned %T", marked)
	}
	if Rendered(nil) != nil {
		t.Error("Rendered(nil) produced a non-nil error, which would fail a command that succeeded")
	}

	// The exit-code contract must see through the marker, or whether a
	// command printed its own error would change its exit code.
	if got := ExitCode(raw); got != 1 {
		t.Errorf("ExitCode(unmarked) = %d, want 1", got)
	}
	if got := ExitCode(marked); got != 1 {
		t.Errorf("ExitCode(marked) = %d, want 1", got)
	}
	confirm := view.Errorf(CodeConfirmRequired, "needs --yes")
	if got := ExitCode(Rendered(confirm)); got != 3 {
		t.Errorf("ExitCode(marked confirm-required) = %d, want 3", got)
	}
	// And the message survives the wrapper, since something has to print it.
	if marked.Error() != "the build failed" {
		t.Errorf("marked.Error() = %q", marked.Error())
	}
}

// The authoring guide's verb list must be the one sdktest enforces.
//
// It was not, and the failure ran in the worst direction: the guide listed
// cp, run, watch, backup and restore — none of them vocabulary — and omitted
// eleven words that are. An author following the page would have been warned
// by the very tool the page told them to trust, about words the page gave
// them.
//
// sdktest exports Vocabulary() so the list has exactly one home. Prose is a
// second home whether or not anybody intended it to be, so this is the test
// that makes it a copy rather than a fork.
func TestTheGuideAndTheToolAgreeOnTheVerbVocabulary(t *testing.T) {
	guide := filepath.Join(repoRoot(t), "docs", "40-plugins", "24-testing-and-publishing.md")
	data, err := os.ReadFile(guide)
	if err != nil {
		t.Fatal(err)
	}
	_, after, found := strings.Cut(string(data), "The whole list:")
	if !found {
		t.Fatal("the guide no longer introduces the vocabulary with `The whole list:`")
	}
	_, block, _ := strings.Cut(after, "```")
	block, _, ok := strings.Cut(block, "```")
	if !ok {
		t.Fatal("no fenced block follows the vocabulary introduction")
	}

	documented := strings.Fields(block)
	sort.Strings(documented)
	enforced := sdktest.Vocabulary()
	sort.Strings(enforced)

	if !slices.Equal(documented, enforced) {
		t.Errorf("the guide and sdktest disagree:\n  guide:    %v\n  enforced: %v\n"+
			"  only in guide:    %v\n  only in sdktest: %v",
			documented, enforced,
			missing(documented, enforced), missing(enforced, documented))
	}
}

// missing returns the elements of a that are not in b.
func missing(a, b []string) []string {
	var out []string
	for _, s := range a {
		if !slices.Contains(b, s) {
			out = append(out, s)
		}
	}
	return out
}

// The README's headline count must be the catalogue's real size.
//
// It said 73 while the catalogue held 76, which is the same drift as the verb
// list and matters for the same reason: a number nothing checks is a number
// that is wrong shortly after it is written, and it is the first concrete
// claim anybody reads about the project.
//
// The test is deliberately brittle — adding a capability fails it. That is the
// point, and the fix is one word, named in the failure. Doing it any other way
// means the README states a number rta does not stand behind.
func TestTheREADMECountsTheCatalogueCorrectly(t *testing.T) {
	reg, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	plugins, caps := len(reg.Plugins()), len(reg.Capabilities())

	data, err := os.ReadFile(filepath.Join(repoRoot(t), "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%d built-in plugins, %d capabilities", plugins, caps)
	if !strings.Contains(string(data), want) {
		got := regexp.MustCompile(`\d+ built-in plugins, \d+ capabilities`).Find(data)
		t.Errorf("README says %q, the catalogue is %q", got, want)
	}
}

// `rta plugin dev` is the author's only view of what rta decided about their
// plugin, and which capability becomes the dashboard tile is a decision they
// cannot read off their own source: it falls out of safety classes, defaults,
// NoPreview and declaration order together. An author who wanted a different
// tile has no way to discover that `<plugin>.overview` is the lever unless
// the report names the one they got.
func TestDevReportNamesTheDashboardTile(t *testing.T) {
	p := plugin.Plugin{
		Name: "acme", Summary: "a third-party plugin", Capabilities: []plugin.Capability{
			{
				ID: "acme.debug-dump", Summary: "declared first, and nobody's idea of a glance",
				Safety: plugin.Read,
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.Text{Body: "goroutine 1 [running]"}, nil
				},
			},
			{
				ID: "acme.overview", Summary: "what acme looks like at a glance", Safety: plugin.Read,
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.Text{Body: "all good"}, nil
				},
			},
		},
	}
	reg := registry.New()
	if err := reg.RegisterFrom(p, registry.Origin{Path: "/usr/local/bin/rta-plugin-acme", Digest: "sha256:acme"}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := cli.Render(&buf, devReport(reg, &pluginhost.Client{Declared: p}),
		cli.Options{Format: cli.Pretty, NoColor: true, Width: 100}); err != nil {
		t.Fatal(err)
	}
	// The value on that line, not merely somewhere in the report: every
	// capability is listed in the table below it, so "the report contains
	// acme.overview" is true no matter which tile it named.
	line := ""
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, "dashboard tile") {
			line = l
			break
		}
	}
	if line == "" {
		t.Fatalf("plugin dev report does not mention the dashboard tile:\n%s", buf.String())
	}
	if !strings.Contains(line, "acme.overview") {
		t.Errorf("dashboard tile line names something else: %q", strings.TrimSpace(line))
	}
}

// A plugin scaffolded inside the rta tree moves with the tree, so the replace
// has to be relative. Four plugins in this repository shipped an absolute one
// and built on exactly one machine — the laptop that scaffolded them — while
// every other clone and every CI runner got `replacement directory does not
// exist`. Locally there is nothing to see, because locally the path resolves.
func TestAPluginInsideTheTreeGetsARelativeReplace(t *testing.T) {
	rta := t.TempDir()
	inside := filepath.Join(rta, "plugins", "weather")
	if got, want := replacePath(rta, inside), "../.."; got != want {
		t.Errorf("replace points at %q, want %q — an absolute path here builds on one machine", got, want)
	}
	// One level down and several levels down are both relative, and by
	// different amounts: the depth is what a hard-coded "../.." would get
	// wrong.
	if got, want := replacePath(rta, filepath.Join(rta, "weather")), ".."; got != want {
		t.Errorf("replace points at %q, want %q", got, want)
	}
}

// Outside the tree the original rule stands: the two directories are
// independent and only an absolute path survives either one moving.
func TestAPluginOutsideTheTreeKeepsAnAbsoluteReplace(t *testing.T) {
	rta := t.TempDir()
	elsewhere := t.TempDir()
	if got := replacePath(rta, elsewhere); got != rta {
		t.Errorf("replace points at %q, want the absolute %q", got, rta)
	}
}

// The containment test is what decides between the two, and a prefix
// comparison is the wrong tool for it: "/rta-other" starts with "/rta" and is
// not inside it. Getting this backwards would emit "../.." for a plugin that
// is nowhere near the tree — a build failure, not a portability nicety.
func TestWithinIsNotAPrefixComparison(t *testing.T) {
	for _, c := range []struct {
		dir, path string
		want      bool
	}{
		{"/rta", "/rta/plugins/pg", true},
		{"/rta", "/rta", true},
		{"/rta", "/rta-other/plugins/pg", false},
		{"/rta", "/elsewhere", false},
		{"/rta/plugins", "/rta", false},
	} {
		if got := within(c.dir, c.path); got != c.want {
			t.Errorf("within(%q, %q) = %v, want %v", c.dir, c.path, got, c.want)
		}
	}
}

// **A plugin author has to be able to exercise their own declaration**, and
// almost could not: `rta plugin dev` rebuilds the plugin on every run, so the
// temporary binary's digest is new each time and `rta plugin access add` — which
// names an artifact — could never reach it. The mechanism would have been
// usable by everybody except the people writing for it.
//
// Dev mode honours the declaration for the reason it is already exempt from
// trust: compiling from a directory named in the command just typed is a
// stronger act of approval than a digest in a file. The report says so,
// because the difference between "works here" and "works installed" is
// exactly what an author needs told before somebody else installs it.
func TestTheDevReportSaysWhatItAllowedAndWhatInstallingWillNot(t *testing.T) {
	p := plugin.Plugin{
		Name: "clusters", Summary: "reads a cluster through kubectl",
		Needs: []plugin.Need{plugin.NeedKubeconfig},
		Capabilities: []plugin.Capability{
			{ID: "clusters.list", Summary: "list", Safety: plugin.Read,
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.Text{Body: "ok"}, nil
				}},
		},
	}
	reg := registry.New()
	if err := reg.RegisterFrom(p, registry.Origin{
		Path: "/tmp/rta-plugin-clusters", Digest: "sha256:clusters"}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := cli.Render(&buf, devReport(reg, &pluginhost.Client{Declared: p}),
		cli.Options{Format: cli.Pretty, NoColor: true, Width: 120}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "kubeconfig") {
		t.Errorf("the report does not name what it allowed:\n%s", out)
	}
	if !strings.Contains(out, "rta plugin access add clusters") {
		t.Errorf("the report does not say what installing it will need:\n%s", out)
	}

	// And a plugin that asks for nothing gets no such line — a report that
	// mentions credentials for every plugin is one where the mention means
	// nothing.
	plain := plugin.Plugin{
		Name: "quiet", Summary: "asks for nothing",
		Capabilities: []plugin.Capability{
			{ID: "quiet.get", Summary: "get", Safety: plugin.Read,
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.Text{Body: "ok"}, nil
				}},
		},
	}
	reg2 := registry.New()
	if err := reg2.Register(plain); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := cli.Render(&buf, devReport(reg2, &pluginhost.Client{Declared: plain}),
		cli.Options{Format: cli.Pretty, NoColor: true, Width: 120}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "credentials") {
		t.Errorf("a plugin that asks for nothing has a credentials line:\n%s", buf.String())
	}
}

// A second `allow` naming a different location must add to what an earlier
// one granted, not replace it — `access rm` is its own command specifically
// because taking access away is meant to be deliberate, and Allow itself
// stores exactly the list it is given.
func TestMergedAllowAddsRatherThanReplaces(t *testing.T) {
	had := []string{"kv.file"}
	want := []plugin.Need{"net.hosts"}

	got := mergedAccess(had, want)

	if !slices.Contains(got, "kv.file") {
		t.Errorf("mergedAccess(%v, %v) = %v, dropped a location an earlier call already granted",
			had, want, got)
	}
	if !slices.Contains(got, "net.hosts") {
		t.Errorf("mergedAccess(%v, %v) = %v, missing the newly requested location", had, want, got)
	}
}

// Asking again for something already allowed must not duplicate it — the
// list plugintrust.Allow stores is what a report reads back and what a
// person sees in `rta plugin access`.
func TestMergedAllowDoesNotDuplicate(t *testing.T) {
	had := []string{"kv.file"}
	want := []plugin.Need{"kv.file"}

	got := mergedAccess(had, want)

	if len(got) != 1 {
		t.Errorf("mergedAccess(%v, %v) = %v, want the one location once", had, want, got)
	}
}

// With nothing previously allowed, the result is exactly what was asked
// for — merging with an empty set must not itself introduce anything.
func TestMergedAllowWithNothingPreviouslyAllowed(t *testing.T) {
	want := []plugin.Need{"kv.file", "net.hosts"}

	got := mergedAccess(nil, want)

	if len(got) != 2 || !slices.Contains(got, "kv.file") || !slices.Contains(got, "net.hosts") {
		t.Errorf("mergedAccess(nil, %v) = %v, want exactly the two requested", want, got)
	}
}

// A stored grant is read by what the plugin declared, as the sandbox reads
// it. A record allowing ssh to a plugin that asks for kubeconfig opens
// nothing, so plugin allow's table must not count it as the answer — the
// length check it made said "ok" beside a denied kubeconfig — and a later
// allow must not carry it forward into a record that names it as granted.
func TestPluginAllowReadsAGrantByWhatThePluginDeclares(t *testing.T) {
	run := session(t, registry.New())
	digest := strings.Repeat("c", 64)
	if verr := plugintrust.Add(digest, "lab", "/somewhere/rta-plugin-lab"); verr != nil {
		t.Fatal(verr)
	}
	if verr := plugintrust.Allow(digest, []string{string(plugin.NeedSSH)}); verr != nil {
		t.Fatal(verr)
	}
	SetLoadedPlugins([]*pluginhost.Client{{
		Identity: pluginhost.Identity{Path: "/somewhere/rta-plugin-lab", Digest: digest},
		Declared: plugin.Plugin{
			Name: "lab", Summary: "a lab plugin",
			Capabilities: []plugin.Capability{{ID: "lab.get", Safety: plugin.Read}},
			Needs:        []plugin.Need{plugin.NeedKubeconfig},
		},
	}})
	t.Cleanup(func() { SetLoadedPlugins(nil) })

	tbl, ok := needsInventory().(view.Table)
	if !ok || len(tbl.Rows) != 1 {
		t.Fatalf("needsInventory = %#v, want the one row", needsInventory())
	}
	if got := tbl.Rows[0][2]; got != "warn" {
		t.Errorf("status = %q for a plugin whose kubeconfig is denied, want warn", got)
	}

	if _, errOut, err := run("plugin", "access", "add", "lab"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if got := plugintrust.Load().Allowed(digest); !slices.Equal(got, []string{string(plugin.NeedKubeconfig)}) {
		t.Fatalf("Allowed = %v, want the declared kubeconfig and nothing the record carried", got)
	}
}

// D3: --dry-run used to be silently ignored by every hand-written plugin
// command — `rta plugin trust weather --dry-run` trusted it for real.
func TestPluginTrustDryRunDoesNotTrust(t *testing.T) {
	run := session(t, registry.New())
	binDir := t.TempDir()
	binPath := filepath.Join(binDir, pluginhost.Prefix+"probe")
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)

	out, errOut, err := run("plugin", "trust", "probe", "--dry-run")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if !strings.Contains(out, "would trust") {
		t.Errorf("output does not say would trust: %q", out)
	}
	if len(plugintrust.Load().Entries()) != 0 {
		t.Error("--dry-run trusted the artifact anyway")
	}

	if _, errOut, err := run("plugin", "trust", "probe"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if len(plugintrust.Load().Entries()) != 1 {
		t.Error("the real run did not trust the artifact")
	}
}

// The withdrawal side, previewed through PreviewRemove: matches Remove's
// own count without touching the trust store.
func TestPluginUntrustDryRunDoesNotWithdraw(t *testing.T) {
	run := session(t, registry.New())
	if verr := plugintrust.Add(strings.Repeat("ab", 32), "probe", "/usr/local/bin/rta-plugin-probe"); verr != nil {
		t.Fatal(verr)
	}

	out, errOut, err := run("plugin", "untrust", "probe", "--dry-run")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if !strings.Contains(out, "would untrust") {
		t.Errorf("output does not say would untrust: %q", out)
	}
	if !plugintrust.Load().Trusts(strings.Repeat("ab", 32)) {
		t.Error("--dry-run withdrew trust anyway")
	}

	if _, errOut, err := run("plugin", "untrust", "probe"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if plugintrust.Load().Trusts(strings.Repeat("ab", 32)) {
		t.Error("the real run did not withdraw trust")
	}
}

// plugin untrust answers with pairs, by name and with --all alike: it printed
// a sentence on stdout whatever -o said, so a script withdrawing a plugin
// across machines parsed "withdrew 2 approvals — ...", and --all with nothing
// to withdraw answered a text view where every other run answered prose.
func TestPluginUntrustAnswersWithAViewInTheFormatAskedFor(t *testing.T) {
	run := session(t, registry.New())
	// One artifact the system root trusts, which --all leaves alone and says
	// so.
	system := t.TempDir()
	t.Setenv("RTA_SYSTEM_DIR", system)
	record := `{"trusted":[{"digest":"` + strings.Repeat("99", 32) + `","names":["baked"]}]}`
	if err := os.WriteFile(filepath.Join(system, "trusted.json"), []byte(record), 0o600); err != nil {
		t.Fatal(err)
	}
	// Two builds of one plugin, so the name stands for two approvals, and one
	// artifact recorded with no name, which --all names by its digest.
	for i, digest := range []string{strings.Repeat("ab", 32), strings.Repeat("cd", 32), strings.Repeat("ef", 32), strings.Repeat("12", 32)} {
		name := "probe"
		switch i {
		case 2:
			name = "other"
		case 3:
			name = ""
		}
		if verr := plugintrust.Add(digest, name, "/usr/local/bin/rta-plugin-"+name); verr != nil {
			t.Fatal(verr)
		}
	}

	out, errOut, err := run("plugin", "untrust", "probe", "--dry-run", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	pairs := answerPairs(t, out)
	if pairs["would untrust"] != "probe" || pairs["approvals to withdraw"] != "2" || pairs["approvals left after"] != "2" || !strings.Contains(pairs["next"], "--dry-run") {
		t.Errorf("a dry run answered %v", pairs)
	}

	out, errOut, err = run("plugin", "untrust", "probe", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	pairs = answerPairs(t, out)
	if pairs["untrusted"] != "probe" || pairs["approvals withdrawn"] != "2" || pairs["approvals left"] != "2" || pairs["record"] != plugintrust.Path() {
		t.Errorf("answered %v, want the name, both approvals and the record written", pairs)
	}

	// A default that names no format stops it before the record is written,
	// as it stops every command that renders.
	t.Setenv("RTA_OUTPUT", "bogus")
	_, _, err = run("plugin", "untrust", "other")
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != CodeOutputInvalid {
		t.Errorf("err = %#v, want %s", err, CodeOutputInvalid)
	}
	if !plugintrust.Load().Trusts(strings.Repeat("ef", 32)) {
		t.Error("a broken default withdrew trust before the refusal")
	}
	t.Setenv("RTA_OUTPUT", "")

	onATerminal(t)
	out, errOut, err = run("plugin", "untrust", "--all", "--yes", "--no-color")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	readsOnATerminal(t, out, "untrusted", "approvals withdrawn", "approvals left", "left alone", "record", "next")
	if !strings.Contains(out, "other") || !strings.Contains(out, strings.Repeat("12", 6)) {
		t.Errorf("--all did not name everything it withdrew:\n%s", out)
	}

	out, errOut, err = run("plugin", "untrust", "--all", "--yes", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if pairs = answerPairs(t, out); pairs["approvals withdrawn"] != "0" || pairs["approvals left"] != "0" || pairs["untrusted"] != "nothing" {
		t.Errorf("--all with nothing to withdraw answered %v, want the same pairs, counting 0", pairs)
	}
	if !strings.HasPrefix(pairs["left alone"], "1 artifact trusted by the system root") {
		t.Errorf("left alone = %q, want the system root's one artifact", pairs["left alone"])
	}
}

// `plugin untrust --all` with a single approval of its own spoke of it in the plural: "none of them
// will load again", "withdraw them". One thing is "it".
func TestUntrustAllWithOneApprovalSpeaksOfIt(t *testing.T) {
	run := session(t, registry.New())
	if verr := plugintrust.Add(strings.Repeat("ab", 32), "solo", "/usr/local/bin/rta-plugin-solo"); verr != nil {
		t.Fatal(verr)
	}

	out, errOut, err := run("plugin", "untrust", "--all", "--dry-run", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if next := answerPairs(t, out)["next"]; next != "run without --dry-run to withdraw it" {
		t.Errorf("the preview of one approval said %q", next)
	}

	out, errOut, err = run("plugin", "untrust", "--all", "--yes", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	next := answerPairs(t, out)["next"]
	if !strings.HasPrefix(next, "it will not load again") || strings.Contains(next, "them") {
		t.Errorf("one approval withdrawn said %q, want it in the singular", next)
	}
}

// An untrust that withdraws the operator's copy of an artifact the system
// root trusts as well must not say it will not load again: it printed that,
// exited 0, and the plugin answered the very next command. By name, by
// preview, and with --all, it says the artifact keeps loading and names the
// root that keeps it.
func TestUntrustSaysWhatTheSystemRootKeepsLoading(t *testing.T) {
	run := session(t, registry.New())
	system := t.TempDir()
	t.Setenv("RTA_SYSTEM_DIR", system)
	baked, mine := strings.Repeat("77", 32), strings.Repeat("88", 32)
	record := `{"trusted":[{"digest":"` + baked + `","names":["baked"]}]}`
	if err := os.WriteFile(filepath.Join(system, "trusted.json"), []byte(record), 0o600); err != nil {
		t.Fatal(err)
	}
	copyOf := func() {
		t.Helper()
		if verr := plugintrust.Add(baked, "baked", filepath.Join(system, "plugins", "bin", "rta-plugin-baked")); verr != nil {
			t.Fatal(verr)
		}
	}
	keepsLoading := func(t *testing.T, pairs map[string]string) {
		t.Helper()
		if !strings.Contains(pairs["left alone"], system) {
			t.Errorf("left alone = %q, want the system root that still trusts it named", pairs["left alone"])
		}
		if !plugintrust.Load().Trusts(baked) {
			t.Fatal("the fixture is wrong: the system root's trust went too")
		}
	}

	copyOf()
	out, errOut, err := run("plugin", "untrust", "baked", "--dry-run", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	pairs := answerPairs(t, out)
	keepsLoading(t, pairs)
	if !strings.Contains(pairs["next"], "keep loading") {
		t.Errorf("a preview said %q, want that it would keep loading", pairs["next"])
	}

	out, errOut, err = run("plugin", "untrust", "baked", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	pairs = answerPairs(t, out)
	keepsLoading(t, pairs)
	if strings.Contains(pairs["next"], "will not load again") {
		t.Errorf("next = %q for an artifact the system root still trusts", pairs["next"])
	}
	if pairs["approvals withdrawn"] != "1" || !strings.Contains(pairs["next"], "keeps loading") {
		t.Errorf("answered %v, want the one approval withdrawn and the plugin still loading", pairs)
	}

	copyOf()
	if verr := plugintrust.Add(mine, "mine", "/usr/local/bin/rta-plugin-mine"); verr != nil {
		t.Fatal(verr)
	}
	out, errOut, err = run("plugin", "untrust", "--all", "--yes", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	pairs = answerPairs(t, out)
	keepsLoading(t, pairs)
	if pairs["approvals withdrawn"] != "2" || pairs["approvals left"] != "0" ||
		!strings.HasPrefix(pairs["left alone"], "1 artifact trusted by the system root") {
		t.Errorf("--all answered %v, want both approvals withdrawn and the shared one left loading", pairs)
	}
	if !strings.Contains(pairs["next"], "the rest will not load again") {
		t.Errorf("next = %q, want the two outcomes told apart", pairs["next"])
	}
	if plugintrust.Load().Trusts(mine) {
		t.Error("--all left the operator's own approval in place")
	}
}

// A remove deletes the store's copy of an artifact the system root trusts as
// well, and takes the operator's approval of it — not the image's trust,
// which rta never writes. It said "trust withdrawn from each" all the same,
// by name, by preview and with --all. It says what went and what was left
// alone now, as untrust does, and still says "trust" where that is true.
func TestRemoveSaysWhatTheSystemRootKeepsTrusting(t *testing.T) {
	run := session(t, registry.New())
	system := t.TempDir()
	t.Setenv("RTA_SYSTEM_DIR", system)
	baked, mine := strings.Repeat("77", 32), strings.Repeat("88", 32)
	record := `{"trusted":[{"digest":"` + baked + `","names":["baked"]}]}`
	if err := os.WriteFile(filepath.Join(system, "trusted.json"), []byte(record), 0o600); err != nil {
		t.Fatal(err)
	}
	install := func(name, digest string) {
		t.Helper()
		dir := filepath.Join(plugindist.StoreDir(), name, digest)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, pluginhost.BinaryName(name))
		if err := os.WriteFile(path, []byte(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if verr := plugintrust.Add(digest, name, path); verr != nil {
			t.Fatal(verr)
		}
	}
	install("baked", baked)
	install("mine", mine)

	out, errOut, err := run("plugin", "remove", "baked", "--dry-run", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	pairs := answerPairs(t, out)
	if pairs["artifacts"] != "1 (your approval would be withdrawn from each)" ||
		!strings.Contains(pairs["left alone"], system) {
		t.Errorf("a preview answered %v, want the approval named and the system root's trust left alone", pairs)
	}

	out, errOut, err = run("plugin", "remove", "baked", "--yes", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	pairs = answerPairs(t, out)
	if pairs["artifacts"] != "1 (your approval withdrawn from each)" ||
		!strings.HasPrefix(pairs["left alone"], "1 artifact trusted by the system root at "+system) {
		t.Errorf("answered %v, want the approval named and the system root's trust left alone", pairs)
	}
	if !plugintrust.Load().Trusts(baked) {
		t.Fatal("the fixture is wrong: the system root's trust went too")
	}

	out, errOut, err = run("plugin", "remove", "mine", "--yes", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if pairs = answerPairs(t, out); pairs["artifacts"] != "1 (trust withdrawn from each)" || pairs["left alone"] != "" {
		t.Errorf("a plugin only the operator trusted answered %v", pairs)
	}

	install("baked", baked)
	install("mine", mine)
	lock := `{"plugins":[{"name":"baked","digest":"` + baked + `"},{"name":"mine","digest":"` + mine + `"}]}`
	if err := os.WriteFile(plugindist.LockPath(), []byte(lock), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, err = run("plugin", "remove", "--all", "--yes", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if !strings.Contains(out, "removed 2 plugins — your approval withdrawn from each. "+
		"Left alone: 1 artifact trusted by the system root at "+system) {
		t.Errorf("--all answered %s, want the approvals named and the system root's trust left alone", out)
	}
}

// D3: plugin rm is destructive (it withdraws trust from every stored
// artifact) and needs --yes the same way a Destructive capability does,
// checked before plugindist.Remove runs for a plugin that is installed.
func TestPluginRemoveWithoutConfirmationRefuses(t *testing.T) {
	run := session(t, registry.New())
	if err := os.MkdirAll(filepath.Join(plugindist.StoreDir(), "probe", strings.Repeat("ab", 32)), 0o700); err != nil {
		t.Fatal(err)
	}
	_, _, err := run("plugin", "remove", "probe")
	if err == nil {
		t.Fatal("plugin rm ran with no --yes and no --dry-run")
	}
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != CodeConfirmRequired {
		t.Errorf("err = %v, want %s", err, CodeConfirmRequired)
	}
}

// A name nothing manages is refused as that, not asked about: the
// confirmation claims trust would be withdrawn from stored artifacts, and a
// typo has none, so asking made it look like a decision and the --yes it
// asked for only led to the real answer.
func TestPluginRemoveOfAGhostSaysSoBeforeAskingForConsent(t *testing.T) {
	run := session(t, registry.New())
	_, _, err := run("plugin", "remove", "ghost")
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "plugin.remove.unknown" {
		t.Errorf("err = %v, want plugin.remove.unknown ahead of the consent gate", err)
	}
}

// --dry-run needs no confirmation — a preview is not the action it
// previews — and reaches plugindist's own refusal for a name nothing has
// installed.
func TestPluginRemoveDryRunNeedsNoConfirmation(t *testing.T) {
	run := session(t, registry.New())
	_, _, err := run("plugin", "remove", "probe", "--dry-run")
	if err == nil {
		t.Fatal("removing an uninstalled plugin reported success")
	}
	verr, ok := err.(*view.Error)
	if !ok {
		t.Fatalf("err = %v, want a *view.Error", err)
	}
	if verr.Code == CodeConfirmRequired {
		t.Errorf("--dry-run still hit the confirmation gate: %v", verr)
	}
	if verr.Code != "plugin.remove.unknown" {
		t.Errorf("code = %q, want plugin.remove.unknown", verr.Code)
	}
}

// plugin new: a --dry-run must not create the directory at all, and must
// list exactly what a real run would write.
func TestPluginNewDryRunWritesNothing(t *testing.T) {
	run := session(t, registry.New())
	dir := filepath.Join(t.TempDir(), "rta-plugin-probe")

	out, errOut, err := run("plugin", "new", "probe", "--dir", dir, "--dry-run")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if _, statErr := os.Stat(dir); statErr == nil {
		t.Fatalf("--dry-run created %s anyway", dir)
	} else if !os.IsNotExist(statErr) {
		t.Fatal(statErr)
	}
	for _, want := range []string{"main.go", "go.mod", "README.md"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry-run output does not list %s: %q", want, out)
		}
	}
}

// A scaffold named after a plugin that is already here can never load: `plugin
// dev` and every start refuse a namespace that is taken. `rta plugin new sys`
// wrote the whole directory, and the author learned so from their first
// `plugin dev`, about code they had not written.
func TestPluginNewRefusesTheNameOfAPluginThatIsAlreadyHere(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	run := session(t, reg)
	dir := filepath.Join(t.TempDir(), "rta-plugin-sys")

	_, _, err = run("plugin", "new", "sys", "--dir", dir)
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "plugin.taken" || !strings.Contains(ve.Message, `"sys"`) {
		t.Fatalf("plugin new sys = %v, want a plugin.taken refusal naming it", err)
	}
	if _, statErr := os.Stat(dir); statErr == nil {
		t.Errorf("a refused scaffold still wrote %s", dir)
	}
	if _, _, err = run("plugin", "new", "probe", "--dir", dir, "--dry-run"); err != nil {
		t.Errorf("a name nothing answers to was refused: %v", err)
	}
}

// plugin new answers with pairs: it printed a page of prose on stdout whatever
// -o said, so a script scaffolding plugins parsed "Created ..." for where the
// files went. The directory is named by its full path, and a `go mod tidy`
// that failed is a warning on stderr beside the answer, never inside it.
func TestPluginNewAnswersWithAViewInTheFormatAskedFor(t *testing.T) {
	root := repoRoot(t)
	run := session(t, registry.New())
	t.Chdir(t.TempDir())
	// No go on PATH, so tidy fails at once: the case whose warning must stay
	// out of the answer.
	t.Setenv("PATH", t.TempDir())

	out, errOut, err := run("plugin", "new", "probe", "--dir", "first", "--rta-source", root,
		"--dry-run", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	pairs := answerPairs(t, out)
	if got := pairs["would create"]; !filepath.IsAbs(got) || filepath.Base(got) != "first" {
		t.Errorf("would create = %q, want the directory by its full path", got)
	}
	if _, ok := pairs["to install it"]; ok || !strings.Contains(pairs["next"], "--dry-run") {
		t.Errorf("a dry run answered %v", pairs)
	}

	out, errOut, err = run("plugin", "new", "probe", "--dir", "first", "--rta-source", root, "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	pairs = answerPairs(t, out)
	if _, err := os.Stat(filepath.Join(pairs["created"], "main.go")); err != nil {
		t.Errorf("created = %q, which holds no main.go: %v", pairs["created"], err)
	}
	for key, want := range map[string]string{
		"files":          "main.go",
		"module":         "rta-plugin-probe",
		"builds against": root,
		"next":           "rta plugin dev -- probe greet world",
		"to install it":  "go build -o ",
	} {
		if !strings.Contains(pairs[key], want) {
			t.Errorf("%s = %q, want it to hold %q", key, pairs[key], want)
		}
	}
	if !strings.Contains(errOut, "go mod tidy") {
		t.Errorf("the failed tidy was not said on stderr: %q", errOut)
	}

	onATerminal(t)
	out, errOut, err = run("plugin", "new", "probe", "--dir", "second", "--rta-source", root, "--no-color")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	readsOnATerminal(t, out, "created", "files", "module", "builds against", "next", "to install it")
}

// A refusal the launch already coded reaches the author as itself. plugin dev
// re-coded every load failure as plugin.dev.load, with a hint about a panic
// in Plugin() or a declaration rta refuses, so a TMPDIR too long for the
// plugin's socket arrived under the wrong code and with a hint that sent the
// author to their own code for a problem in their environment.
func TestPluginDevPassesALaunchRefusalOnAsItself(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles a binary")
	}
	src := devModule(t)
	// One on an SDK from before rta handed a plugin its connection, by what it says.
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte("package main\n\nimport \"os\"\n\nfunc main() {\n"+
		"\tprintln(\"This binary is a plugin. These are not meant to be executed directly.\")\n\tos.Exit(1)\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Too long for any socket's path, and there, so that the build, which
	// makes its own directory in TMPDIR, gets as far as the launch.
	long := filepath.Join(t.TempDir(), strings.Repeat("d", 110))
	if err := os.Mkdir(long, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", long)
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = run(t, reg, "plugin", "dev", src)
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "plugin.tmpdir.toolong" {
		t.Fatalf("got %v, want the launch's own plugin.tmpdir.toolong", err)
	}
	if strings.Contains(verr.Hint, "Plugin()") || !strings.Contains(verr.Hint, "TMPDIR") {
		t.Errorf("the hint is not the launch's own: %q", verr.Hint)
	}
}

// The dev report's confinement line agrees with its count, one included.
func TestTheDevReportCountsWhatItsSandboxDenies(t *testing.T) {
	for want, deny := range map[string]pluginhost.DenySet{
		"sandboxed: 1 path denied read+write, 1 denied read": {
			NoAccess: []string{"/a"}, NoRead: []string{"/b"},
		},
		"sandboxed: 3 paths denied read+write, 2 denied read": {
			NoAccess: []string{"/a"}, NoRead: []string{"/b", "/c"}, NoSignIn: []string{"/d", "/d-*"},
		},
	} {
		if got := sandboxedLine(deny); !strings.HasPrefix(got, want) {
			t.Errorf("got %q, want it to start %q", got, want)
		}
	}
}

// devClientFor is the plugin a directory built, as plugin dev holds it once the
// host has opened it: the declaration p, from a temporary binary with its own
// digest.
func devClientFor(p plugin.Plugin, digest string) *pluginhost.Client {
	return &pluginhost.Client{
		Identity: pluginhost.Identity{Path: "/tmp/rta-plugin-dev-1/rta-plugin-dev", Digest: digest},
		Declared: p,
	}
}

// `rta plugin dev` runs the directory it was given even when the plugin is
// installed. The loop the docs teach ends in a `go build` onto $PATH and `rta
// plugin trust`, and the next edit-and-run was refused as "namespace already
// registered", with a hint to rename a plugin that is the author's own. The
// registry now names the build that is running, and the run says which
// installed copy it did not use.
func TestPluginDevRunsTheDirectoryInPlaceOfTheInstalledCopyAndSaysSo(t *testing.T) {
	reg, installedOrigin := configCapability(t)
	devDigest := "fedcba9876543210fedcba"
	dev := plugin.Plugin{Name: "pg", Summary: "postgres, edited", Capabilities: []plugin.Capability{{
		ID: "pg.query", Summary: "run a query", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) {
			return view.Text{Body: "from the directory"}, nil
		},
	}}}

	var stderr bytes.Buffer
	if verr := registerDev(reg, devClientFor(dev, devDigest), &stderr); verr != nil {
		t.Fatalf("plugin dev refused a plugin that is also installed: %v (hint: %s)", verr, verr.Hint)
	}
	got, _ := reg.Origin("pg")
	if got.Digest != devDigest {
		t.Errorf("pg is registered from %+v, want the build from the directory (%s)", got, devDigest)
	}
	c, _ := reg.Capability("pg.query")
	v, err := c.Run(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil || v.(view.Text).Body != "from the directory" {
		t.Errorf("pg.query answered %v, %v; the installed copy is still the one that runs", v, err)
	}
	for _, want := range []string{"pg is also installed", installedOrigin.Path, installedOrigin.Short(), "the directory instead"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("the notice does not say %q: %q", want, stderr.String())
		}
	}
}

// What an operator pinned to the installed bytes does not reach a different
// build that answers to the same namespace: the section is resolved once, by
// namespace, against the installed artifact, and a directory run in its place
// would otherwise be handed it on every call.
func TestPluginDevDoesNotHandTheInstalledCopysPinnedConfigToTheBuild(t *testing.T) {
	reg, installedOrigin := configCapability(t)
	t.Cleanup(func() { SetPluginConfig(nil, nil) })
	SetPluginConfig(pluginconf.Resolve(trustedConfig(t, config.Config{Plugins: map[string]map[string]any{
		"pg@" + installedOrigin.Short(): {"host": "db.internal"},
	}}), reg))
	queryCap, _ := reg.Capability("pg.query")
	if PluginConfig(queryCap)["host"] != "db.internal" {
		t.Fatalf("the installed copy does not read its own section: %v", PluginConfig(queryCap))
	}

	dev := plugin.Plugin{Name: "pg", Summary: "postgres, edited", Capabilities: []plugin.Capability{{
		ID: "pg.query", Summary: "run a query", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
	}}}
	if verr := registerDev(reg, devClientFor(dev, "fedcba9876543210fedcba"), io.Discard); verr != nil {
		t.Fatal(verr)
	}
	if got := PluginConfig(queryCap); got != nil {
		t.Errorf("the build from the directory is handed the section pinned to the installed digest: %v", got)
	}
}

// A directory whose build is the installed artifact, byte for byte, is that
// artifact: what is pinned to those bytes is still theirs, and the run says
// which copy it replaced all the same.
func TestPluginDevKeepsPinnedConfigForABuildThatIsTheInstalledArtifact(t *testing.T) {
	reg, installedOrigin := configCapability(t)
	t.Cleanup(func() { SetPluginConfig(nil, nil) })
	SetPluginConfig(pluginconf.Resolve(trustedConfig(t, config.Config{Plugins: map[string]map[string]any{
		"pg@" + installedOrigin.Short(): {"host": "db.internal"},
	}}), reg))
	queryCap, _ := reg.Capability("pg.query")

	dev := plugin.Plugin{Name: "pg", Summary: "postgres", Capabilities: []plugin.Capability{{
		ID: "pg.query", Summary: "run a query", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
	}}}
	if verr := registerDev(reg, devClientFor(dev, installedOrigin.Digest), io.Discard); verr != nil {
		t.Fatal(verr)
	}
	if got := PluginConfig(queryCap); got["host"] != "db.internal" {
		t.Errorf("a build identical to the installed artifact lost the section pinned to it: %v", got)
	}
}

// The notice says what stops applying, since nothing else would: the section
// pinned to the installed digest is dropped without a word, and a profile
// entry for the installed copy is then refused as a stale pin in a run that
// never asked to change the pin.
func TestPluginDevSaysThatTheInstalledCopysPinsDoNotApplyToTheBuild(t *testing.T) {
	reg, installedOrigin := configCapability(t)
	t.Cleanup(func() { SetPluginConfig(nil, nil) })
	SetPluginConfig(pluginconf.Resolve(trustedConfig(t, config.Config{Plugins: map[string]map[string]any{
		"pg@" + installedOrigin.Short(): {"host": "db.internal"},
	}}), reg))
	dev := plugin.Plugin{Name: "pg", Summary: "postgres, edited", Capabilities: []plugin.Capability{{
		ID: "pg.query", Summary: "run a query", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
	}}}

	var stderr bytes.Buffer
	if verr := registerDev(reg, devClientFor(dev, "fedcba9876543210fedcba"), &stderr); verr != nil {
		t.Fatal(verr)
	}
	for _, want := range []string{"the directory instead", "a `plugins:` section", "profile entries pinned to the installed copy",
		"do not apply", "credentials in the environment go only to a destination named on the command line"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("the notice does not say %q: %q", want, stderr.String())
		}
	}
	if got, _ := reg.Origin("pg"); !got.Dev {
		t.Errorf("the registry does not mark %+v as made for this run", got)
	}
	if !ConfigDisplaced(dev.Capabilities[0]) {
		t.Error("the run that dropped pg's section does not hold its ambient credentials")
	}

	// A build that is the installed artifact keeps what was pinned to it, and
	// the notice does not claim otherwise.
	reg2, installed2 := configCapability(t)
	stderr.Reset()
	if verr := registerDev(reg2, devClientFor(dev, installed2.Digest), &stderr); verr != nil {
		t.Fatal(verr)
	}
	if strings.Contains(stderr.String(), "do not apply") {
		t.Errorf("a build identical to the installed artifact was said to lose its pins: %q", stderr.String())
	}
}

// A section for a plugin nothing installed answers to is set aside at startup
// as no plugin's, and a call of the build `rta plugin dev` then registered
// under that name, failing, quoted it: "no plugin named "weather" is
// registered", of the plugin that had just answered, with a hint sending the
// author to `rta plugin list`, which does not list it. The run says what is
// true of the section instead, and still runs without it.
func TestPluginDevSaysItsBuildReadsNoSectionOfAPluginNotInstalled(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { SetPluginConfig(nil, nil) })
	SetPluginConfig(pluginconf.Resolve(trustedConfig(t, config.Config{Plugins: map[string]map[string]any{
		"weather": {"city": "Lyon"},
	}}), reg))
	dev := plugin.Plugin{Name: "weather", Summary: "weather", Capabilities: []plugin.Capability{{
		ID: "weather.now", Summary: "the weather now", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
	}}}
	var stderr bytes.Buffer
	if verr := registerDev(reg, devClientFor(dev, "fedcba9876543210fedcba"), &stderr); verr != nil {
		t.Fatal(verr)
	}
	now := dev.Capabilities[0]
	if got := PluginConfig(now); got != nil {
		t.Errorf("the build is handed a section with no digest: %v", got)
	}
	if verr := ConfigWithheld(now); verr != nil {
		t.Errorf("the build's calls are refused over a section it does not read: %v", verr)
	}
	said := ConfigNotApplied(now)
	for _, want := range []string{"`plugins.weather`", `the "weather" this run built from a directory reads none of it`,
		"so this ran without it", "a dev run reaches a service with what you pass it"} {
		if !strings.Contains(said, want) {
			t.Errorf("a failing call says %q, not %q", said, want)
		}
	}
	for _, stale := range []string{"is registered", "rta plugin list"} {
		if strings.Contains(said, stale) {
			t.Errorf("a failing call still says %q of the build that answered: %q", stale, said)
		}
	}
	if stderr.Len() != 0 {
		t.Errorf("a run that took no installed copy's place printed a notice: %q", stderr.String())
	}
}

// A failing call of the build does not quote what startup made of the installed
// copy's sections either: a stale pin beside the one that applied was refused
// as not matching the installed pg, with `rta config repin` to fix it, which is
// advice about bytes the run is not using.
func TestPluginDevSaysTheInstalledCopysSectionsAreNotTheBuilds(t *testing.T) {
	reg, installedOrigin := configCapability(t)
	t.Cleanup(func() { SetPluginConfig(nil, nil) })
	SetPluginConfig(pluginconf.Resolve(trustedConfig(t, config.Config{Plugins: map[string]map[string]any{
		"pg@" + installedOrigin.Short(): {"host": "db.internal"},
		"pg@000000000000":               {"host": "old.internal"},
	}}), reg))
	dev := plugin.Plugin{Name: "pg", Summary: "postgres, edited", Capabilities: []plugin.Capability{{
		ID: "pg.query", Summary: "run a query", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
	}}}
	if verr := registerDev(reg, devClientFor(dev, "fedcba9876543210fedcba"), io.Discard); verr != nil {
		t.Fatal(verr)
	}
	said := ConfigNotApplied(dev.Capabilities[0])
	if !strings.Contains(said, `the "pg" this run built from a directory reads none of it`) {
		t.Errorf("a failing call says %q", said)
	}
	for _, stale := range []string{"the installed", "repin"} {
		if strings.Contains(said, stale) {
			t.Errorf("a failing call speaks of the installed copy's pin (%q): %q", stale, said)
		}
	}
}

// A namespace compiled into rta is refused, and the hint is the one that fits
// it: the old hint spoke of another installed plugin, which is not what is in
// the way of `rta plugin dev` in a plugin named sys. The run changes nothing
// the built-in owns.
func TestPluginDevRefusesABuiltInNamespaceAndSaysWhoseItIs(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	dev := plugin.Plugin{Name: "sys", Summary: "mine", Capabilities: []plugin.Capability{{
		ID: "sys.mine", Summary: "mine", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
	}}}
	var stderr bytes.Buffer
	verr := registerDev(reg, devClientFor(dev, "fedcba9876543210fedcba"), &stderr)
	if verr == nil {
		t.Fatal("a plugin named after a built-in was registered over it")
	}
	if verr.Code != "plugin.dev.register" || !strings.Contains(verr.Message, "built into rta") {
		t.Errorf("refused as %s %q, want a message saying the namespace is built in", verr.Code, verr.Message)
	}
	if strings.Contains(verr.Hint, "another installed plugin") || !strings.Contains(verr.Hint, "Plugin().Name") {
		t.Errorf("the hint does not fit a built-in: %q", verr.Hint)
	}
	if stderr.Len() != 0 {
		t.Errorf("a refused registration said %q", stderr.String())
	}
	if got, _ := reg.Origin("sys"); got.External() {
		t.Errorf("sys is registered from %+v after the refusal", got)
	}
}

// The first thing a newcomer copies off the inputs page is its example, and an
// example that declares a Secret without Local is an input an agent is asked
// to fill: an API key typed into a tool call, against the same page's rule
// that a credential is `Local: true, EnvFallback: true`. Nothing refuses it,
// because a value to store is a legitimate Secret for an agent to give; the
// suite and plugin dev only note it, to an author who has already copied the
// example, so the page is the guidance that comes first.
func TestTheDocsDeclareACredentialInputLocal(t *testing.T) {
	root := repoRoot(t)
	page := readDoc(t, root, "docs/40-plugins/21-declaring-inputs.md")
	found := 0
	for _, line := range strings.Split(page, "\n") {
		if !strings.Contains(line, "Type: plugin.Secret") {
			continue
		}
		found++
		if !strings.Contains(line, "Local: true") {
			t.Errorf("a Secret input in the docs is one an agent is asked to fill:\n%s", strings.TrimSpace(line))
		}
	}
	if found == 0 {
		t.Error("the page no longer declares a Secret input; if the example moved, move this test with it")
	}
}

// The scaffold's README is what an author reads beside the code they just
// generated, and its one line about secrets used to say only to ask for one
// with a plugin.Secret input.
func TestTheScaffoldREADMETellsAnAuthorHowToDeclareACredential(t *testing.T) {
	dir := t.TempDir()
	s := scaffold{Name: "weather", Binary: "rta-plugin-weather", Module: "rta-plugin-weather", RtaMod: rtaModule}
	if _, err := s.write(dir, false); err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile(filepath.Join(dir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(readme), "Local: true, EnvFallback: true") {
		t.Errorf("the README does not say how a credential is declared:\n%s", readme)
	}
}

// The Agents column of the dev report is where an author learns what an agent
// can do with a capability, and "yes, by default" for one whose required input
// only a person at a terminal can give reads as a tool an agent can use.
func TestTheDevReportSaysWhenNoAgentCanCallACapability(t *testing.T) {
	needsName := plugin.Capability{ID: "acme.station.show", Summary: "show a station", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "name", Type: plugin.String, Required: true, Local: true}}}
	if got := agentReach(nil, needsName); !strings.HasPrefix(got, "no — needs name") {
		t.Errorf("a capability no agent can call reads %q", got)
	}
	needsName.HumanOnly = true
	if got := agentReach(nil, needsName); !strings.Contains(got, "never an agent") {
		t.Errorf("a HumanOnly capability reads %q", got)
	}
	setByConfig := plugin.Capability{ID: "acme.station.show", Summary: "show a station", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "name", Type: plugin.String, Required: true, Local: true, Config: "name"}}}
	// Configurable is also a connection a profile can name, and a call naming
	// one needs a grant for it whatever its class: the column says until when.
	if got := agentReach(nil, setByConfig); !strings.HasPrefix(got, "yes, until a profile names its connection") {
		t.Errorf("a capability an operator can configure reads %q", got)
	}
}

// The tile line is read by the author of the plugin, who needs to know both
// which capability the dashboard took and whether they chose it: a tile picked
// by declaration order looked like the result of their declaration.
func TestTheDevReportSaysHowTheDashboardTileWasChosen(t *testing.T) {
	read := func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil }
	line := func(p plugin.Plugin) string {
		reg := registry.New()
		if err := reg.RegisterFrom(p, registry.Origin{Path: "/tmp/rta-plugin-" + p.Name, Digest: "sha256:" + p.Name}); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := cli.Render(&buf, devReport(reg, &pluginhost.Client{Declared: p}),
			cli.Options{Format: cli.Pretty, NoColor: true, Width: 200}); err != nil {
			t.Fatal(err)
		}
		for _, l := range strings.Split(buf.String(), "\n") {
			if strings.Contains(l, "dashboard tile") {
				return l
			}
		}
		t.Fatalf("no tile line in:\n%s", buf.String())
		return ""
	}
	byOrder := line(plugin.Plugin{Name: "acme", Summary: "a plugin", Capabilities: []plugin.Capability{
		{ID: "acme.debug-dump", Summary: "dump", Safety: plugin.Read, Run: read}}})
	if !strings.Contains(byOrder, "acme.debug-dump") || !strings.Contains(byOrder, "picked automatically") ||
		!strings.Contains(byOrder, "declare acme.overview") {
		t.Errorf("a tile picked by order does not say so: %q", byOrder)
	}
	chosen := line(plugin.Plugin{Name: "acme", Summary: "a plugin", Capabilities: []plugin.Capability{
		{ID: "acme.debug-dump", Summary: "dump", Safety: plugin.Read, Run: read},
		{ID: "acme.overview", Summary: "overview", Safety: plugin.Read, Run: read}}})
	if !strings.Contains(chosen, "acme.overview") || strings.Contains(chosen, "picked automatically") {
		t.Errorf("a tile the author chose reads %q", chosen)
	}
	none := line(plugin.Plugin{Name: "acme", Summary: "a plugin", Capabilities: []plugin.Capability{
		{ID: "acme.station.show", Summary: "show", Safety: plugin.Read, Run: read,
			Inputs: []plugin.Field{{Name: "name", Type: plugin.String, Required: true}}}}})
	if !strings.Contains(none, "none") || !strings.Contains(none, "declare acme.overview") {
		t.Errorf("a plugin with no tile is not told what to do: %q", none)
	}
}

// Two declarations are valid and leave the agent surface poor, and the author
// who wrote them sees nothing: a credential an agent is asked to fill (a
// Secret that is not Local) and an input an agent is offered with no Help,
// whose description in the tool's schema is empty. `go test` passes and the
// report stayed silent, so the report says so — beside the page, as an advisory
// warning, since the page is whole and the plugin loads — naming the capability
// and the inputs and saying what to change.
func TestTheDevReportNotesWhatLeavesTheAgentSurfacePoor(t *testing.T) {
	read := func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil }
	report := func(c plugin.Capability) view.Sections {
		p := plugin.Plugin{Name: "acme", Summary: "a plugin", Capabilities: []plugin.Capability{c}}
		reg := registry.New()
		if err := reg.RegisterFrom(p, registry.Origin{Path: "/tmp/rta-plugin-acme", Digest: "sha256:acme"}); err != nil {
			t.Fatal(err)
		}
		sections, ok := devReport(reg, &pluginhost.Client{Declared: p}).(view.Sections)
		if !ok {
			t.Fatal("the dev report is not a page of sections")
		}
		return sections
	}

	got := report(plugin.Capability{ID: "acme.thing.get", Summary: "Get a thing", Safety: plugin.Read, Run: read,
		Inputs: []plugin.Field{
			{Name: "apikey", Type: plugin.Secret, Help: "the key"},
			{Name: "shout", Type: plugin.Bool},
			{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true},
			{Name: "region", Type: plugin.String, Local: true},
			{Name: "city", Type: plugin.String, Help: "which city"},
		}})
	byCode := map[string]view.Error{}
	for _, w := range got.Warnings {
		byCode[w.Code] = w
	}
	if len(got.Warnings) != 2 {
		t.Fatalf("warnings = %v, want one for the credential and one for the input with no help", got.Warnings)
	}
	credential, help := byCode["plugin.dev.credential"], byCode["plugin.dev.help"]
	for _, w := range []view.Error{credential, help} {
		if !w.Advisory {
			t.Errorf("%s is a note beside a whole page, and was drawn as one that accounts for a gap", w.Code)
		}
		if !strings.Contains(w.Message, "acme.thing.get") {
			t.Errorf("%s does not name the capability: %q", w.Code, w.Message)
		}
	}
	if !strings.Contains(credential.Message, `"apikey"`) || strings.Contains(credential.Message, `"token"`) ||
		!strings.Contains(credential.Hint, "Local: true, EnvFallback: true") {
		t.Errorf("the credential note: %q / %q", credential.Message, credential.Hint)
	}
	if !strings.Contains(help.Message, `"shout"`) || strings.Contains(help.Message, `"region"`) ||
		strings.Contains(help.Message, `"city"`) || !strings.Contains(help.Hint, "Help") {
		t.Errorf("the help note: %q / %q", help.Message, help.Hint)
	}

	// Seen by the author where they look: the pretty report.
	var buf bytes.Buffer
	if err := cli.Render(&buf, got, cli.Options{Format: cli.Pretty, NoColor: true, Width: 200}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"plugin.dev.credential", "plugin.dev.help", `"apikey"`, `"shout"`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("the report does not show %q:\n%s", want, buf.String())
		}
	}

	// A declaration with neither slip, or a capability no agent is offered, says nothing.
	clean := plugin.Capability{ID: "acme.thing.get", Summary: "Get a thing", Safety: plugin.Read, Run: read,
		Inputs: []plugin.Field{{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true, Help: "the key"},
			{Name: "city", Type: plugin.String, Help: "which city"}}}
	if w := report(clean).Warnings; len(w) != 0 {
		t.Errorf("a declaration with nothing to note was warned about: %v", w)
	}
	humanOnly := plugin.Capability{ID: "acme.thing.get", Summary: "Get a thing", Safety: plugin.Read, Run: read,
		HumanOnly: true, Inputs: []plugin.Field{{Name: "apikey", Type: plugin.Secret}, {Name: "shout", Type: plugin.Bool}}}
	if w := report(humanOnly).Warnings; len(w) != 0 {
		t.Errorf("a capability no agent is offered was warned about: %v", w)
	}
}

// What the notes above say of the plugins rta ships. A credential an agent is
// asked to fill is a choice, and each one here was made on purpose, for the
// reason its declaration gives (a bearer an agent granted a URL may bring, a
// value to store, a token handed over to be read), so they are listed and a new
// one is not: a built-in that starts offering an agent a credential has to be
// added here with the same care. And no built-in leaves an input an agent is
// offered without a Help.
func TestNoBuiltinOffersAnAgentACredentialOrAnUndescribedInputUnlessItIsOnPurpose(t *testing.T) {
	onPurpose := map[string][]string{
		"codec.jwk":   {"key"},
		"codec.jwt":   {"token", "key"},
		"http.delete": {"bearer", "basic"},
		"http.get":    {"bearer", "basic"},
		"http.head":   {"bearer", "basic"},
		"http.post":   {"bearer", "basic"},
		"http.put":    {"bearer", "basic"},
		"kv.set":      {"value"},
	}
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	names := func(fields []plugin.Field) []string {
		var out []string
		for _, f := range fields {
			out = append(out, f.Name)
		}
		return out
	}
	seen := map[string]bool{}
	for _, c := range reg.Capabilities() {
		if got := names(c.AgentSecretInputs()); len(got) > 0 {
			seen[c.ID] = true
			if want := onPurpose[c.ID]; !slices.Equal(got, want) {
				t.Errorf("%s offers an agent the credential inputs %v; the ones on purpose are %v", c.ID, got, want)
			}
		}
		if got := names(c.AgentInputsWithoutHelp()); len(got) > 0 {
			t.Errorf("%s offers an agent %v with no Help, which is the whole of what the agent reads of it", c.ID, got)
		}
	}
	for id := range onPurpose {
		if !seen[id] {
			t.Errorf("%s no longer offers an agent a credential; take it off the list", id)
		}
	}
}

// A path is not the name a plugin is installed under, and the hint said rta
// looks for `rta-plugin-./rta-plugin-weather` on $PATH.
func TestPluginTrustGivenAPathSaysItTakesAName(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	run := session(t, registry.New())
	for arg, want := range map[string]string{
		"./rta-plugin-weather":        "`rta plugin trust weather`",
		"/opt/tools/rta-plugin-tides": "`rta plugin trust tides`",
		"./build/weather":             "not a path",
	} {
		_, _, err := run("plugin", "trust", arg)
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "plugin.trust.notfound" {
			t.Fatalf("%s: err = %v, want plugin.trust.notfound", arg, err)
		}
		if !strings.Contains(verr.Hint, want) || strings.Contains(verr.Hint, "rta-plugin-./") || strings.Contains(verr.Hint, "rta-plugin-/") {
			t.Errorf("%s: hint = %q, want it to say %s", arg, verr.Hint, want)
		}
	}
}

// An address is not a name either, and what signs in with one is in no refusal of it.
func TestAPluginCommandGivenAnAddressSaysItWithoutItsPassword(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	run := session(t, registry.New())
	word := "ses" + "ame"
	for _, address := range []string{"https://ana:" + word + "@git.example/x", "//ana:" + word + "@git.example/x", "ana:" + word + "@git.example"} {
		for _, args := range [][]string{{"trust", address}, {"untrust", address}, {"access", "add", address, "ssh"}, {"dev", address}} {
			_, _, err := run(append([]string{"plugin"}, args...)...)
			var verr *view.Error
			if !errors.As(err, &verr) {
				t.Fatalf("plugin %s: %v", args[0], err)
			}
			if said := verr.Message + " " + verr.Hint; strings.Contains(said, word) || !strings.Contains(said, "***@git.example") {
				t.Errorf("plugin %s says %s", args[0], said)
			}
		}
	}
}

// The first install step in the docs builds into ~/.local/bin, which is on no
// $PATH until somebody put it there, and the failure that followed was two
// errors that never named the directory. When the file is there, the refusal
// says so.
func TestPluginTrustSaysWhenTheBinaryIsInLocalBinOffThePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	run := session(t, registry.New())

	_, _, err := run("plugin", "trust", "weather")
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "plugin.trust.notfound" {
		t.Fatalf("err = %v, want plugin.trust.notfound", err)
	}
	if strings.Contains(verr.Hint, ".local/bin") {
		t.Errorf("the hint names a directory nothing is in: %q", verr.Hint)
	}

	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "rta-plugin-weather"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, err = run("plugin", "trust", "weather")
	if !errors.As(err, &verr) {
		t.Fatalf("err = %v", err)
	}
	for _, want := range []string{"rta-plugin-weather is in", bin, "not on your $PATH"} {
		if !strings.Contains(verr.Hint, want) {
			t.Errorf("the hint does not say %q: %q", want, verr.Hint)
		}
	}
}

// The install step the scaffold and `plugin new` give ends in a file that is
// found only if its directory is on $PATH and only run once it is trusted,
// and neither condition was said: the README stopped at go build, and the
// answer never mentioned the approval.
func TestTheScaffoldSaysToTrustWhatItBuildsAndWhereItHasToBe(t *testing.T) {
	dir := t.TempDir()
	s := scaffold{Name: "weather", Binary: "rta-plugin-weather", Module: "rta-plugin-weather", RtaMod: rtaModule}
	if _, err := s.write(dir, false); err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile(filepath.Join(dir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(readme), "rta plugin trust weather") || !strings.Contains(string(readme), "has to be on your $PATH") {
		t.Errorf("the README's install step does not say to trust the build, or where it has to be:\n%s", readme)
	}
	var install string
	for _, pair := range scaffoldAnswer(s, dir, nil, false).Pairs {
		if pair.Key == "to install it" {
			install = pair.Value
		}
	}
	for _, want := range []string{"rta plugin trust weather", "has to be one"} {
		if !strings.Contains(install, want) {
			t.Errorf("the install line does not say %q: %q", want, install)
		}
	}
}

// Trust never runs the artifact, so it cannot know what it declares, and what
// it said — "it loads on your next command" — was a promise a file that
// declares another namespace breaks. The sentence carries the condition.
func TestPluginTrustSaysItLoadsOnlyIfTheNamespaceIsTheFilesName(t *testing.T) {
	run := session(t, registry.New())
	binDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(binDir, pluginhost.Prefix+"forecast"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	out, errOut, err := run("plugin", "trust", "forecast")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if !strings.Contains(out, "if it declares the namespace `forecast`") {
		t.Errorf("trust promises the load without the condition: %q", out)
	}
}

// A plugin that shells out says so once, in its declaration, and each surface
// that tells a person before a call fails reads that one fact: the README a
// stranger reads, and — looked up on this machine, on $PATH or at the program
// the operator named in the declared setting — the dev report and doctor.
func TestADeclaredProgramIsNamedAndLookedUpWhereItWillRun(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"pg_dump", "tofu"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)

	p := plugin.Plugin{
		Name: "acme", Summary: "acme things",
		Runs: []plugin.Program{{Name: "pg_dump"}, {Name: "terraform", Setting: "binary"}},
		Capabilities: []plugin.Capability{{
			ID: "acme.get", Summary: "one acme thing", Safety: plugin.Read,
			Inputs: []plugin.Field{{Name: "binary", Type: plugin.String, Help: "the program",
				Local: true, Config: "binary", Default: "terraform"}},
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
		}},
	}

	page, verr := pluginDocView(p)
	if verr != nil {
		t.Fatal(verr)
	}
	head := page.(view.Sections).Items[0].View.(view.Text).Body
	want := "Runs `pg_dump` and `terraform` (or the program the `binary` setting names), " +
		"looked up on $PATH: `rta doctor` says whether each is found."
	if !strings.Contains(head, want) {
		t.Errorf("the README head does not name the programs:\n%s", head)
	}

	line, missing := programsHere(p, nil)
	if wantLine := "pg_dump (" + filepath.Join(dir, "pg_dump") + "), terraform (not found)"; line != wantLine {
		t.Errorf("programsHere = %q, want %q", line, wantLine)
	}
	if !slices.Equal(missing, []string{"terraform"}) {
		t.Errorf("missing = %q, want terraform", missing)
	}
	// The operator's choice is what runs, so it is what is looked up: a
	// machine on tofu is not told terraform is missing.
	if _, missing := programsHere(p, map[string]any{"binary": "tofu"}); len(missing) != 0 {
		t.Errorf("the configured program was not the one looked up: missing %q", missing)
	}

	reg := registry.New()
	if err := reg.RegisterFrom(p, registry.Origin{Path: "/usr/local/bin/rta-plugin-acme", Digest: "sha256:acme"}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := cli.Render(&buf, devReport(reg, &pluginhost.Client{Declared: p}),
		cli.Options{Format: cli.Pretty, NoColor: true, Width: 200}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "terraform (not found)") {
		t.Errorf("the dev report does not say which program is missing:\n%s", buf.String())
	}
}

// The report quotes a plugin's name and summary as its author wrote them.
func TestTheDevReportQuotesTheAuthorsWords(t *testing.T) {
	p := plugin.Plugin{Name: "failover", Summary: "Write a failover plan", Capabilities: []plugin.Capability{
		{ID: "failover.plan", Summary: "plan", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil }},
	}}
	reg := registry.New()
	if err := reg.RegisterFrom(p, registry.Origin{Path: "/tmp/rta-plugin-failover", Digest: "sha256:failover"}); err != nil {
		t.Fatal(err)
	}
	kv := devReport(reg, &pluginhost.Client{Declared: p}).(view.Sections).Items[0].View.(view.KeyValue)
	for i, pair := range kv.Pairs {
		if pair.Value != p.Name && pair.Value != p.Summary {
			continue
		}
		if got := kv.Grade(i); got != view.GradePlain {
			t.Errorf("%s %q is graded by %q", pair.Key, pair.Value, got)
		}
	}
}
