package pkg

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// fake installs recorded command output and a fixed set of "installed"
// binaries for one test, and restores the real seams afterwards.
type fake struct {
	bins    map[string]bool
	answers map[string]fakeAnswer
	// mu guards ran: the managers are asked at the same time.
	mu      sync.Mutex
	ran     []string
	upgrade [][]string
	// What the scripted upgrade writes as the manager's own output, whether
	// it fails, and whether that output went to the terminal (os.Stderr) or
	// somewhere the caller could read back.
	upgradeOut        string
	upgradeErr        error
	upgradeToTerminal bool
}

type fakeAnswer struct {
	out    string
	code   int
	stderr string
}

func install(t *testing.T, f *fake) {
	t.Helper()
	oldRun, oldLook, oldUp, oldRoot, oldDisk := runCommand, lookPath, runUpgrade, isRoot, versionOnDisk
	// The paths the fake $PATH hands back name files on the machine running
	// the test; nothing may read them there. A test of the readers on disk
	// points lookPath at a directory of its own and puts this seam back.
	versionOnDisk = func(string, string) string { return "" }
	runCommand = func(_ context.Context, name string, args ...string) (string, string, error) {
		key := strings.Join(append([]string{name}, args...), " ")
		f.mu.Lock()
		f.ran = append(f.ran, key)
		f.mu.Unlock()
		a, ok := f.answers[key]
		if !ok {
			if !f.bins[name] {
				return "", "", &exec.Error{Name: name, Err: exec.ErrNotFound}
			}
			return "", "unscripted: " + key, errors.New("exit status 1")
		}
		if a.code != 0 {
			return a.out, a.stderr, fakeExit(a.code)
		}
		return a.out, a.stderr, nil
	}
	lookPath = func(name string) (string, error) {
		if f.bins[name] {
			return "/usr/local/bin/" + name, nil
		}
		return "", exec.ErrNotFound
	}
	runUpgrade = func(_ context.Context, argv []string, out io.Writer) error {
		f.upgrade = append(f.upgrade, argv)
		f.upgradeToTerminal = out == os.Stderr
		_, _ = io.WriteString(out, f.upgradeOut)
		return f.upgradeErr
	}
	isRoot = func() bool { return false }
	t.Cleanup(func() {
		runCommand, lookPath, runUpgrade, isRoot, versionOnDisk = oldRun, oldLook, oldUp, oldRoot, oldDisk
	})
}

// fakeExit builds an *exec.ExitError carrying the code, which is what run()
// reads back. The only portable way to mint one is to run a process.
func fakeExit(code int) error {
	cmd := exec.Command("sh", "-c", "exit "+itoa(code))
	return cmd.Run()
}

func req(t *testing.T, capID string, values map[string]any) plugin.Request {
	t.Helper()
	for _, c := range Plugin().Capabilities {
		if c.ID == capID {
			return plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: values}), false, false)
		}
	}
	t.Fatalf("no capability %q", capID)
	return plugin.Request{}
}

// Nothing to list is a sentence on a screen and a table to a parser — no tool
// configured, no package manager on $PATH. The sentence in place of the table
// was what every format got: `-o json | jq '.rows[]'` met a text view, and -o
// csv refused one and exited 2.
func TestNothingToListIsATableToAParser(t *testing.T) {
	install(t, &fake{})
	tools, err := toolsCapability().Run(context.Background(), req(t, "pkg.tools", nil))
	if err != nil {
		t.Fatal(err)
	}
	outdated, err := outdatedCapability().Run(context.Background(), req(t, "pkg.outdated", nil))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		v      view.View
		say    string
		header string
	}{
		"tools":    {tools, "No tools listed", "Target,Source,Installed,Latest,Status,Where"},
		"outdated": {outdated, "No package manager found", "Target,Package,Installed,Latest,Status,Upgrade"},
	} {
		tbl, ok := c.v.(view.Table)
		if !ok || len(tbl.Rows) != 0 || !strings.Contains(tbl.Empty, c.say) {
			t.Errorf("%s = %+v, want an empty table saying %q", name, c.v, c.say)
			continue
		}
		var out bytes.Buffer
		if err := cli.Render(&out, c.v, cli.Options{Format: cli.CSV}); err != nil ||
			strings.TrimSpace(out.String()) != c.header {
			t.Errorf("%s: csv = %q (%v), want the header row alone", name, out.String(), err)
		}
	}
}

func TestPluginIsValid(t *testing.T) {
	if err := Plugin().Validate(); err != nil {
		t.Fatal(err)
	}
}

// The line: the reads describe the machine and never take a destination
// from a caller; the upgrade is destructive, scoped, and off the MCP surface.
func TestTheShapeOfTheNamespace(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if !c.HostSpecific || !c.NoPreview {
			t.Errorf("%s must be HostSpecific and NoPreview", c.ID)
		}
		for _, f := range c.Inputs {
			if f.Name == "tools" && !f.Local {
				t.Errorf("%s: the tools list names network sources and must be Local", c.ID)
			}
		}
		switch c.ID {
		case "pkg.upgrade":
			if c.Safety != plugin.Destructive || c.Scope != "target" {
				t.Errorf("pkg.upgrade: Safety=%s Scope=%q", c.Safety, c.Scope)
			}
		default:
			if c.Safety != plugin.Read {
				t.Errorf("%s should be read", c.ID)
			}
		}
	}
}

// None of it is reachable by an agent: every capability, the reads
// included, is for the person at the terminal — never a tool, so nothing an
// agent sends can run anything here.
func TestEveryCapabilityIsForThePersonAtTheTerminal(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if !c.HumanOnly {
			t.Errorf("%s is reachable over MCP", c.ID)
		}
	}
}

// brew lists what it holds at a version among what is outdated, and refuses to upgrade it:
// the row offered `brew upgrade` for a package somebody had pinned.
func TestAPinnedPackageIsSaidToBeHeldAndNotOfferedForUpgrade(t *testing.T) {
	f := &fake{bins: map[string]bool{"brew": true}, answers: map[string]fakeAnswer{
		"brew outdated --json=v2": {out: `{"formulae":[
			{"name":"jq","installed_versions":["1.6"],"current_version":"1.7.1","pinned":true,"pinned_version":"1.6"},
			{"name":"yq","installed_versions":["4.1"],"current_version":"4.2","pinned":false,"pinned_version":null}],
			"casks":[{"name":"iterm2","installed_versions":["3.4"],"current_version":"3.5","pinned":true,"pinned_version":"3.4"}]}`},
	}}
	install(t, f)
	v, err := outdatedCapability().Run(context.Background(), req(t, "pkg.outdated", nil))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"jq": {"brew", "jq", "1.6", "1.7.1", "info pinned at 1.6", "-"}, "iterm2": {"brew", "iterm2", "3.4", "3.5", "info pinned at 3.4", "-"},
		"yq": {"brew", "yq", "4.1", "4.2", "outdated", "brew upgrade yq"},
	}
	rows := v.(view.Table).Rows
	if len(rows) != len(want) {
		t.Fatalf("rows = %v", rows)
	}
	for _, r := range rows {
		if !slices.Equal(r, want[r[1]]) {
			t.Errorf("row %v, want %v", r, want[r[1]])
		}
	}
	// What is held is not waiting for anybody.
	if got := managerStatus(collect(context.Background(), newRegistryClient(), ""), "brew"); got != "outdated 1" {
		t.Errorf("brew's own line is %q, want the one that can be upgraded counted", got)
	}
}

// brew updates itself before it answers `outdated`, and a read changes nothing.
func TestAReadDoesNotLetBrewUpdateItself(t *testing.T) {
	out, _, err := runQuery(context.Background(), "sh", "-c", "echo $HOMEBREW_NO_AUTO_UPDATE$RTA_PKG_TEST")
	t.Setenv("RTA_PKG_TEST", " kept")
	kept, _, keptErr := runQuery(context.Background(), "sh", "-c", "echo $HOMEBREW_NO_AUTO_UPDATE$RTA_PKG_TEST")
	if err != nil || keptErr != nil || out != "1\n" || kept != "1 kept\n" {
		t.Errorf("a query is run with %q (%v), then %q (%v)", out, err, kept, keptErr)
	}
}

func TestOutdatedAcrossManagersWithTheCommandOnEveryRow(t *testing.T) {
	f := &fake{
		bins: map[string]bool{"brew": true, "npm": true, "apt-get": true},
		answers: map[string]fakeAnswer{
			"brew outdated --json=v2": {out: `{"formulae":[{"name":"jq","installed_versions":["1.6"],"current_version":"1.7.1"}],"casks":[]}`},
			"npm outdated -g --json":  {out: `{"typescript":{"current":"5.3.0","wanted":"5.6.0","latest":"5.6.0"}}`, code: 1},
			"apt list --upgradable":   {out: "Listing... Done\ncurl/stable 8.5.0-2 amd64 [upgradable from: 8.4.0-1]\n"},
		},
	}
	install(t, f)
	v, err := outdatedCapability().Run(context.Background(), req(t, "pkg.outdated", nil))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	want := map[string][]string{
		"jq":         {"brew", "1.6", "1.7.1", "outdated", "brew upgrade jq"},
		"curl":       {"apt", "8.4.0-1", "8.5.0-2", "outdated", "sudo apt-get install --only-upgrade -y curl"},
		"typescript": {"npm", "5.3.0", "5.6.0", "outdated", "npm install -g typescript@latest"},
	}
	if len(tbl.Rows) != len(want) {
		t.Fatalf("rows = %v", tbl.Rows)
	}
	for _, r := range tbl.Rows {
		w := want[r[1]]
		if r[0] != w[0] || r[2] != w[1] || r[3] != w[2] || r[4] != w[3] || r[5] != w[4] {
			t.Errorf("row %v, want %v", r, w)
		}
	}
	// Inventory order: apt before brew before npm.
	if tbl.Rows[0][0] != "brew" || tbl.Rows[1][0] != "apt" || tbl.Rows[2][0] != "npm" {
		t.Errorf("order = %v %v %v", tbl.Rows[0][0], tbl.Rows[1][0], tbl.Rows[2][0])
	}
}

func TestAFailedManagerIsARowNotASilence(t *testing.T) {
	f := &fake{bins: map[string]bool{"brew": true}, answers: map[string]fakeAnswer{
		"brew outdated --json=v2": {out: "not json"},
	}}
	install(t, f)
	v, err := outdatedCapability().Run(context.Background(), req(t, "pkg.outdated", nil))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) != 1 || tbl.Rows[0][0] != "brew" || !strings.HasPrefix(tbl.Rows[0][4], "fail ") {
		t.Errorf("rows = %v", tbl.Rows)
	}
}

// **A list that failed is a failed row, whatever the manager printed.** A
// manager that could not answer — mise refusing an untrusted config, npm
// behind a shim that cannot find its runtime — says why on stderr, prints
// nothing on stdout and exits non-zero. The status was handed back for the
// manager to read and only dnf did: every other parser read no lines as
// nothing behind, and the row said ok.
func TestAManagerThatExitsNonZeroIsAFailedRowNotOk(t *testing.T) {
	failing := fakeAnswer{code: 1, stderr: "config not trusted\nrun `mise trust` to trust it\n"}
	f := &fake{
		bins: map[string]bool{"mise": true, "npm": true, "uv": true, "gem": true, "cargo": true, "bun": true,
			"apt-get": true, "apk": true, "pacman": true, "dnf": true, "brew": true, "pipx": true},
		answers: map[string]fakeAnswer{
			"mise outdated --json":    failing,
			"npm outdated -g --json":  failing,
			"uv tool list":            failing,
			"gem outdated":            failing,
			"cargo install --list":    failing,
			"bun pm ls -g":            failing,
			"apt list --upgradable":   failing,
			"apk version -l <":        failing,
			"dnf -q check-update":     failing,
			"brew outdated --json=v2": failing,
			"pipx list --json":        failing,
			// Exit 1 with nothing on either stream is pacman's "nothing
			// matched" — the one non-zero status that means all is well.
			"pacman -Qu": {code: 1},
		},
	}
	install(t, f)
	v, err := outdatedCapability().Run(context.Background(), req(t, "pkg.outdated", nil))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	status := map[string]string{}
	for _, r := range tbl.Rows {
		status[r[0]] = r[4]
	}
	for _, m := range []string{"mise", "npm", "uv", "gem", "cargo", "bun", "apt", "apk", "dnf", "brew", "pipx"} {
		if status[m] != "fail "+m+": config not trusted" {
			t.Errorf("%s = %q, want a failed row carrying the first line of its stderr", m, status[m])
		}
	}
	if _, listed := status["pacman"]; listed {
		t.Errorf("pacman with nothing behind = %q, want no row beside the failures", status["pacman"])
	}

	// Alone, pacman's clean answer is ok; with a reason on stderr it is not.
	v, _ = outdatedCapability().Run(context.Background(), req(t, "pkg.outdated", map[string]any{"manager": "pacman"}))
	if rows := v.(view.Table).Rows; len(rows) != 1 || rows[0][4] != "ok" {
		t.Errorf("pacman with nothing behind = %v, want ok", rows)
	}
	f.answers["pacman -Qu"] = fakeAnswer{code: 1, stderr: "error: failed to initialize alpm library\n"}
	v, _ = outdatedCapability().Run(context.Background(), req(t, "pkg.outdated", map[string]any{"manager": "pacman"}))
	if rows := v.(view.Table).Rows; len(rows) != 1 || rows[0][4] != "fail pacman: error: failed to initialize alpm library" {
		t.Errorf("pacman failing = %v, want its reason", rows)
	}

	// npm's exit 1 is "something is outdated" only when something is.
	f.answers["npm outdated -g --json"] = fakeAnswer{out: "{}\n", code: 1, stderr: "npm error code E401\n"}
	v, _ = outdatedCapability().Run(context.Background(), req(t, "pkg.outdated", map[string]any{"manager": "npm"}))
	if rows := v.(view.Table).Rows; len(rows) != 1 || rows[0][4] != "fail npm: npm error code E401" {
		t.Errorf("npm exiting 1 with nothing outdated = %v, want a failed row", rows)
	}

	// bun before its first global install says it has no package.json to
	// read, and exits 1: nothing is installed, so nothing is behind.
	f.answers["bun pm ls -g"] = fakeAnswer{code: 1, stderr: "error: No package.json was found for directory \"/home/x/.bun/install/global\"\nnote: Run \"bun init\" to initialize a project\n"}
	v, _ = outdatedCapability().Run(context.Background(), req(t, "pkg.outdated", map[string]any{"manager": "bun"}))
	if rows := v.(view.Table).Rows; len(rows) != 1 || rows[0][4] != "ok" {
		t.Errorf("bun with no global packages = %v, want ok", rows)
	}

	// A manager that fails without a word still fails.
	f.answers["npm outdated -g --json"] = fakeAnswer{code: 2}
	v, _ = outdatedCapability().Run(context.Background(), req(t, "pkg.outdated", map[string]any{"manager": "npm"}))
	if rows := v.(view.Table).Rows; len(rows) != 1 || !strings.HasPrefix(rows[0][4], "fail npm: exited 2") {
		t.Errorf("npm exiting 2 silently = %v, want a failed row naming the status", rows)
	}
}

// Every other status a manager exits with to answer rather than to fail is
// still read as the answer.
func TestTheStatusesThatAnswerAreStillAnswers(t *testing.T) {
	f := &fake{bins: map[string]bool{"dnf": true, "needs-restarting": true, "uname": true}, answers: map[string]fakeAnswer{
		"dnf -q check-update": {out: "curl.x86_64  8.5.0-2.fc40  updates\n", code: 100},
		"needs-restarting -r": {out: "Reboot is required\n", code: 1},
		"uname -r":            {out: "6.8.0-45-generic\n"},
		"rpm -q kernel --qf %{VERSION}-%{RELEASE}.%{ARCH}\n": {out: "package kernel is not installed\n", code: 1},
	}}
	install(t, f)
	l := collect(context.Background(), newRegistryClient(), "dnf")
	if len(l.failed) != 0 || len(l.rows) != 1 || l.rows[0].Name != "curl" {
		t.Errorf("dnf's 100 = %+v, want curl as the answer", l)
	}
	f.bins["rpm"] = true
	st := readLinux(context.Background())
	// readLinux asks needs-restarting only where Debian's flag file is not
	// there to say it first, and a Debian-family runner may have one.
	if _, err := os.Stat("/var/run/reboot-required"); err != nil &&
		(!st.RebootRequired || st.RebootReason != "needs-restarting says so") {
		t.Errorf("needs-restarting's 1 = %+v, want a reboot owed", st)
	}
	// rpm says a package is not installed on stdout, with a status of 1;
	// read as the answer it was the newest kernel's version.
	if st.KernelNewest != "" {
		t.Errorf("KernelNewest = %q, want nothing from an rpm query that failed", st.KernelNewest)
	}
}

// **npm's account of a failure is not a package called "error".** With
// --json npm writes why it could not answer to stdout, as {"error": {…}},
// and exits 1 — the status it also means "something is outdated" by. Read
// as the answer, that was a row for a package named error with no version
// on either side, and `u` on it ran `npm install -g error@latest`: a global
// install of whatever the registry holds under that name.
func TestNpmsOwnErrorIsAFailedRowNotAPackage(t *testing.T) {
	f := &fake{bins: map[string]bool{"npm": true}, answers: map[string]fakeAnswer{
		"npm outdated -g --json": {out: `{"error":{"code":"ECONNREFUSED","summary":"request to http://127.0.0.1:9/npm failed, reason: connect ECONNREFUSED 127.0.0.1:9","detail":"proxy settings"}}`, code: 1},
	}}
	install(t, f)
	v, err := outdatedCapability().Run(context.Background(), req(t, "pkg.outdated", nil))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) != 1 || tbl.Rows[0][0] != "npm" || tbl.Rows[0][1] != "-" ||
		!strings.HasPrefix(tbl.Rows[0][4], "fail ") || !strings.Contains(tbl.Rows[0][4], "ECONNREFUSED") {
		t.Errorf("rows = %v, want one failed npm row carrying npm's reason", tbl.Rows)
	}

	// A package that really is called error is still one, and an entry
	// with neither version — in npm's answer or mise's — is not.
	f.bins["mise"] = true
	f.answers["npm outdated -g --json"] = fakeAnswer{out: `{"error":{"current":"1.0.0","wanted":"1.1.0","latest":"1.1.0"},"ghost":{}}`, code: 1}
	f.answers["mise outdated --json"] = fakeAnswer{out: `{"node":{"current":"20.1.0","latest":"22.0.0"},"error":{"message":"boom"}}`}
	l := collect(context.Background(), newRegistryClient(), "")
	got := map[string]bool{}
	for _, r := range l.rows {
		got[r.Manager+"/"+r.Name] = true
	}
	if !got["npm/error"] || !got["mise/node"] || got["npm/ghost"] || got["mise/error"] || len(l.rows) != 2 {
		t.Errorf("rows = %+v, want npm/error and mise/node alone", l.rows)
	}
}

func TestRegistryBackedManagersCompareAgainstTheirRegistry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pypi/black/json":
			w.Write([]byte(`{"info":{"version":"24.8.0"}}`))
		case "/pypi/ruff/json":
			w.Write([]byte(`{"info":{"version":"0.6.0"}}`))
		case "/api/v1/crates/ripgrep":
			w.Write([]byte(`{"crate":{"max_stable_version":"14.1.1"}}`))
		case "/github.com/junegunn/fzf/@latest":
			w.Write([]byte(`{"Version":"v0.55.0"}`))
		case "/prettier/latest":
			w.Write([]byte(`{"version":"3.3.3"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := newRegistryClient()
	c.pypi, c.crates, c.gomod, c.npm = srv.URL, srv.URL, srv.URL, srv.URL

	f := &fake{
		bins: map[string]bool{"pipx": true, "cargo": true, "go": true, "bun": true},
		answers: map[string]fakeAnswer{
			"pipx list --json":     {out: `{"venvs":{"black":{"metadata":{"main_package":{"package":"black","package_version":"24.1.0"}}},"ruff":{"metadata":{"main_package":{"package":"ruff","package_version":"0.6.0"}}}}}`},
			"cargo install --list": {out: "ripgrep v14.0.0:\n    rg\n"},
			"go env GOBIN":         {out: "\n"},
			"go env GOPATH":        {out: t.TempDir() + "\n"},
			"bun pm ls -g":         {out: "/home/x/.bun/install/global node_modules\n├── prettier@3.0.0\n"},
		},
	}
	install(t, f)
	gopath := strings.TrimSpace(f.answers["go env GOPATH"].out)
	os.MkdirAll(filepath.Join(gopath, "bin"), 0o755)
	os.WriteFile(filepath.Join(gopath, "bin", "fzf"), []byte("x"), 0o755)
	f.answers["go version -m "+filepath.Join(gopath, "bin", "fzf")] = fakeAnswer{out: "fzf: go1.22\n\tpath\tgithub.com/junegunn/fzf\n\tmod\tgithub.com/junegunn/fzf\tv0.50.0\th1:abc\n"}

	l := collect(context.Background(), c, "")
	got := map[string]string{}
	for _, r := range l.rows {
		got[r.Manager+"/"+r.Name] = r.Current + "→" + r.Latest
	}
	want := map[string]string{"pipx/black": "24.1.0→24.8.0", "cargo/ripgrep": "14.0.0→14.1.1", "go/fzf": "v0.50.0→v0.55.0", "bun/prettier": "3.0.0→3.3.3"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q (all: %v)", k, got[k], v, got)
		}
	}
	if _, has := got["pipx/ruff"]; has {
		t.Error("ruff is current and must not be listed")
	}
	if len(l.failed) != 0 {
		t.Errorf("failed: %v", l.failed)
	}
}

// pipx lists the venvs it can read and exits 1 when any other is broken, one
// whose interpreter went with a Python upgrade most often, naming each on
// stderr. The exit made the whole pipx row a failure, hiding what the healthy
// venvs have behind. The broken venv is a row of its own, named by pipx's
// own sentence, and the rest are graded.
func TestAPipxVenvThatIsBrokenIsNamedAndTheRestGraded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pypi/black/json" {
			w.Write([]byte(`{"info":{"version":"24.8.0"}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c := newRegistryClient()
	c.pypi = srv.URL

	hazard := string(rune(0x26A0)) + string(rune(0xFE0F))
	f := &fake{
		bins: map[string]bool{"pipx": true},
		answers: map[string]fakeAnswer{
			"pipx list --json": {
				out:  `{"venvs":{"black":{"metadata":{"main_package":{"package":"black","package_version":"24.1.0"}}}}}`,
				code: 1,
				stderr: "   package ruff has invalid interpreter /home/x/.local/pipx/venvs/ruff/bin/python\r" + hazard + "\n" +
					"\nOne or more packages have a missing python interpreter.\n    To fix, execute: pipx reinstall-all\n\n",
			},
		},
	}
	install(t, f)
	l := collect(context.Background(), c, "")
	if len(l.failed) != 0 {
		t.Fatalf("failed: %v, want the healthy venvs graded", l.failed)
	}
	status := map[string]string{}
	for _, r := range outdatedTable(l).Rows {
		status[r[1]] = r[4]
	}
	if status["black"] != "outdated" {
		t.Errorf("black = %q, want outdated beside the broken venv", status["black"])
	}
	if want := "fail pipx: package ruff has invalid interpreter /home/x/.local/pipx/venvs/ruff/bin/python"; status["ruff"] != want {
		t.Errorf("ruff = %q, want %q", status["ruff"], want)
	}
	if n := l.countFor("pipx"); n != 1 {
		t.Errorf("pipx counts %d behind, want black alone", n)
	}
	if got := managerStatus(l, "pipx"); got != "outdated 1 (1 could not be read)" {
		t.Errorf("overview says %q for pipx", got)
	}

	// A broken venv pipx names no way this reads is still said to be there.
	f.answers["pipx list --json"] = fakeAnswer{out: `{"venvs":{}}`, code: 1, stderr: "something new went wrong\n"}
	l = collect(context.Background(), c, "")
	if rows := outdatedTable(l).Rows; len(rows) != 1 || rows[0][4] != "fail pipx: something new went wrong" {
		t.Errorf("rows = %v, want pipx's own reason on a row", rows)
	}
	if got := managerStatus(l, "pipx"); got != "could not be read — 1 package" {
		t.Errorf("overview says %q for pipx", got)
	}

	// Exit 1 with no list at all is the failure it always was.
	f.answers["pipx list --json"] = fakeAnswer{code: 1, stderr: "pipx: error: no such venv dir\n"}
	if l = collect(context.Background(), c, ""); l.failed["pipx"] == nil {
		t.Errorf("pipx exiting 1 with no list = %+v, want a failed manager", l)
	}
}

func TestUpgradeRunsOneManagerAndNeverSudo(t *testing.T) {
	f := &fake{bins: map[string]bool{"brew": true, "apt-get": true, "cargo": true}}
	install(t, f)

	v, err := runUpgradeCapability(context.Background(), req(t, "pkg.upgrade", map[string]any{"target": "brew", "package": "jq"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.upgrade) != 1 || strings.Join(f.upgrade[0], " ") != "brew upgrade jq" || !strings.Contains(v.(view.Text).Body, "brew upgrade jq") {
		t.Errorf("ran %v, said %v", f.upgrade, v)
	}

	_, err = runUpgradeCapability(context.Background(), req(t, "pkg.upgrade", map[string]any{"target": "apt"}))
	ve := view.AsError(err, "x")
	if ve.Code != "pkg.upgrade.root" || !strings.Contains(ve.Hint, "sudo apt-get upgrade -y") {
		t.Errorf("apt as non-root = %+v", ve)
	}
	if len(f.upgrade) != 1 {
		t.Error("a root-needing manager ran without root")
	}

	_, err = runUpgradeCapability(context.Background(), req(t, "pkg.upgrade", map[string]any{"target": "cargo"}))
	if ve := view.AsError(err, "x"); ve.Code != "pkg.upgrade.package" {
		t.Errorf("cargo without a package = %+v", ve)
	}
	_, err = runUpgradeCapability(context.Background(), req(t, "pkg.upgrade", map[string]any{"target": "nope"}))
	if ve := view.AsError(err, "x"); ve.Code != "pkg.upgrade.unknown" {
		t.Errorf("unknown target = %+v", ve)
	}
}

// The target upgraded is the one the gate judged. It was trimmed first, so a
// call on " brew" — its own record, which a grant on brew does not cover —
// upgraded brew. No manager or tool is named with white space around it, so
// one that is names none, and is refused as unknown, quoted so the white
// space shows.
func TestUpgradeTakesTheTargetAsGiven(t *testing.T) {
	f := &fake{bins: map[string]bool{"brew": true}}
	install(t, f)
	for _, target := range []string{" brew", "brew ", "brew" + string(rune(0xa0))} {
		_, err := runUpgradeCapability(context.Background(), req(t, "pkg.upgrade", map[string]any{"target": target}))
		if ve := view.AsError(err, "x"); err == nil || ve.Code != "pkg.upgrade.unknown" || !strings.Contains(ve.Message, strconv.Quote(target)) {
			t.Errorf("target %q = %v, want pkg.upgrade.unknown naming it quoted", target, err)
		}
	}
	if len(f.upgrade) != 0 {
		t.Errorf("a target given with white space around it ran %v", f.upgrade)
	}
}

func TestUpgradeDryRunRunsNothing(t *testing.T) {
	f := &fake{bins: map[string]bool{"brew": true}}
	install(t, f)
	r := plugin.NewRequest(plugin.Resolve(upgradeCapability(), plugin.Inputs{Caller: map[string]any{"target": "brew"}}), true, false)
	v, err := runUpgradeCapability(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(v.(view.Text).Body, "would run: brew upgrade") || len(f.upgrade) != 0 {
		t.Errorf("dry run: %v ran %v", v, f.upgrade)
	}
}

// The TUI reaches pkg.upgrade from the outdated and tools rows, and it owns
// the terminal for as long as the run takes: a manager streaming to stderr
// draws over the screen. Under that surface the output stays off the
// terminal, the result keeps the fixed shape the footer flashes, and a
// failure carries the manager's last words in its hint — there is no
// "above" to point at.
func TestUpgradeUnderTheTUIKeepsTheManagerOffTheScreen(t *testing.T) {
	f := &fake{bins: map[string]bool{"brew": true}, upgradeOut: "==> Upgrading jq\njq 1.7.1 installed\n"}
	install(t, f)
	r := req(t, "pkg.upgrade", map[string]any{"target": "brew", "package": "jq"}).WithSurface(plugin.SurfaceTUI)

	v, err := runUpgradeCapability(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if f.upgradeToTerminal {
		t.Fatal("the manager wrote to the terminal the TUI is drawing on")
	}
	if body := v.(view.Text).Body; body != "ran: brew upgrade jq" {
		t.Errorf("body = %q, want the fixed confirmation the footer flashes", body)
	}

	f.upgradeOut, f.upgradeErr = "==> Upgrading jq\nError: jq: no bottle available\n", fakeExit(1)
	_, err = runUpgradeCapability(context.Background(), r)
	ve := view.AsError(err, "x")
	if ve.Code != "pkg.upgrade.failed" || !strings.Contains(ve.Hint, "Error: jq: no bottle available") || strings.Contains(ve.Hint, "above") {
		t.Errorf("failure under the TUI = %+v, want the manager's last words in the hint", ve)
	}
}

// From a shell the output scrolls past as it happens, which is the point of
// watching an upgrade, and a failure's hint can point at it.
func TestUpgradeFromTheShellStreamsToTheTerminal(t *testing.T) {
	f := &fake{bins: map[string]bool{"brew": true}, upgradeOut: "==> Upgrading jq\n"}
	install(t, f)
	r := req(t, "pkg.upgrade", map[string]any{"target": "brew", "package": "jq"}).WithSurface(plugin.SurfaceCLI)

	v, err := runUpgradeCapability(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if !f.upgradeToTerminal {
		t.Fatal("a shell run buffered the output a person was meant to watch")
	}
	if body := v.(view.Text).Body; body != "ran: brew upgrade jq" {
		t.Errorf("body = %q", body)
	}

	f.upgradeErr = fakeExit(1)
	_, err = runUpgradeCapability(context.Background(), r)
	if ve := view.AsError(err, "x"); ve.Code != "pkg.upgrade.failed" || !strings.Contains(ve.Hint, "above") {
		t.Errorf("failure from the shell = %+v, want the hint to point at the output above", ve)
	}
}

func TestToolsGrammarAndListing(t *testing.T) {
	if _, verr := parseTools([]string{"kubectl-neat=github:itaysk/kubectl-neat", "bad"}); verr == nil || verr.Code != "pkg.tools.entry" {
		t.Errorf("bad entry = %+v", verr)
	}
	c := newRegistryClient()
	c.tags = newTagCache(time.Now)
	c.web = latestTags(t, map[string]string{"junegunn/fzf": "v0.55.0"})
	f := &fake{bins: map[string]bool{"fzf": true}, answers: map[string]fakeAnswer{
		"fzf --version": {out: "0.50.0 (brew)\n"},
	}}
	install(t, f)
	states, verr := readTools(context.Background(), c, []string{"fzf=github:junegunn/fzf", "ghost=github:no/such"})
	if verr != nil {
		t.Fatal(verr)
	}
	if states[0].Installed != "0.50.0" || states[0].Latest != "0.55.0" || !states[0].behind() {
		t.Errorf("fzf = %+v", states[0])
	}
	if states[1].Note != "not on $PATH" && states[1].Note != "no release on GitHub" {
		t.Errorf("ghost = %+v", states[1])
	}
	tbl := toolsTable(states)
	if tbl.Rows[0][4] != "outdated" || tbl.Columns[0].Name != "Target" {
		t.Errorf("table = %v", tbl)
	}
}

// **A release tag is read for the version in it, not taken as one.** Bun
// tags bun-v1.1.38, jq jq-1.7.1 and Codex rust-v0.47.0; with only a leading
// v trimmed, the product's name read as a zero, 0.0.1.38 is never newer
// than 1.1.20, and each tool read ok with a release it did not have.
func TestAReleaseTagIsReadForTheVersionInIt(t *testing.T) {
	tags := map[string]string{"oven-sh/bun": "bun-v1.1.38", "jqlang/jq": "jq-1.7.1", "openai/codex": "rust-v0.47.0",
		"junegunn/fzf": "v0.55.0", "some/nightly": "nightly"}
	c := newRegistryClient()
	c.tags = newTagCache(time.Now)
	c.web = latestTags(t, tags)
	f := &fake{bins: map[string]bool{"bun": true, "jq": true, "codex": true, "fzf": true, "nightly": true}, answers: map[string]fakeAnswer{
		"bun --version":     {out: "1.1.20\n"},
		"jq --version":      {out: "jq-1.6\n"},
		"codex --version":   {out: "codex-cli 0.46.0\n"},
		"fzf --version":     {out: "0.55.0 (brew)\n"},
		"nightly --version": {out: "nightly 1.2.3\n"},
	}}
	install(t, f)
	states, verr := readTools(context.Background(), c, []string{"bun=github:oven-sh/bun", "jq=github:jqlang/jq",
		"codex=github:openai/codex", "fzf=github:junegunn/fzf", "nightly=github:some/nightly"})
	if verr != nil {
		t.Fatal(verr)
	}
	rows := toolsTable(states).Rows
	for i, want := range []struct{ latest, status string }{
		{"1.1.38", "outdated"}, {"1.7.1", "outdated"}, {"0.47.0", "outdated"}, {"0.55.0", "ok"},
		// A tag with no version in it cannot be compared, and says which
		// side it was that could not be read.
		{"nightly", "unknown — its release tag holds no version"},
	} {
		if rows[i][3] != want.latest || rows[i][4] != want.status {
			t.Errorf("%s: Latest %q Status %q, want %q %q", rows[i][0], rows[i][3], rows[i][4], want.latest, want.status)
		}
	}
}

// The install path, end to end against a fake GitHub and a real archive:
// the digest the release publishes is checked, the member is found under a
// directory, and the binary lands atomically with the executable bit.
func TestInstallToolVerifiesAndPlaces(t *testing.T) {
	archive, digest := tarGz(t, "fzf-0.55.0/fzf", "#!/bin/sh\necho new\n")
	assetName := "fzf-0.55.0-" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/junegunn/fzf/releases/latest":
			w.Write([]byte(`{"tag_name":"v0.55.0","assets":[{"name":"` + assetName + `","browser_download_url":"` + srv.URL + `/dl/` + assetName + `","size":123},{"name":"checksums.txt","browser_download_url":"` + srv.URL + `/dl/checksums.txt"}]}`))
		case "/dl/" + assetName:
			w.Write(archive)
		case "/dl/checksums.txt":
			w.Write([]byte(digest + "  " + assetName + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := newRegistryClient()
	c.github = srv.URL

	dest := filepath.Join(t.TempDir(), "bin", "fzf")
	os.MkdirAll(filepath.Dir(dest), 0o755)
	os.WriteFile(dest, []byte("old"), 0o755)
	f := &fake{bins: map[string]bool{}}
	install(t, f)
	lookPath = func(name string) (string, error) {
		if name == "fzf" {
			return dest, nil
		}
		return "", exec.ErrNotFound
	}
	// The download goes through plugindist.Fetch, which speaks https only;
	// a test server is http, so the URL check is what this asserts first.
	_, verr := installTool(context.Background(), plugin.SurfaceCLI, c, tool{Bin: "fzf", Owner: "junegunn", Repo: "fzf"}, false, false)
	if verr == nil || verr.Code != "pkg.tool.url" {
		t.Fatalf("an http asset must be refused: %+v", verr)
	}
}

func tarGz(t *testing.T, member, content string) ([]byte, string) {
	t.Helper()
	dir := t.TempDir()
	full := filepath.Join(dir, member)
	os.MkdirAll(filepath.Dir(full), 0o755)
	os.WriteFile(full, []byte(content), 0o755)
	out := filepath.Join(dir, "a.tar.gz")
	if err := exec.Command("tar", "-czf", out, "-C", dir, filepath.Dir(member)).Run(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(out)
	return raw, "0000000000000000000000000000000000000000000000000000000000000000"
}

func TestMemberNamedFindsTheBinaryUnderADirectory(t *testing.T) {
	archive, _ := tarGz(t, "fzf-0.55.0/fzf", "x")
	m, verr := memberNamed(strings.NewReader(string(archive)), "fzf")
	if verr != nil || m != "fzf-0.55.0/fzf" {
		t.Errorf("member = %q, %v", m, verr)
	}
	if _, verr := memberNamed(strings.NewReader(string(archive)), "other"); verr == nil || verr.Code != "pkg.tool.archive" {
		t.Errorf("missing member = %+v", verr)
	}
}

// The name is looked for before the file is taken out, and this look inflated the archive as
// far as it went: a few megabytes were gigabytes of work.
func TestMemberNamedDoesNotInflateAnArchiveWithoutEnd(t *testing.T) {
	was := plugindist.ArchiveCap
	plugindist.ArchiveCap = 1 << 20
	t.Cleanup(func() { plugindist.ArchiveCap = was })
	archive, _ := tarGz(t, "big/zeros", strings.Repeat("0", 4<<20))
	if _, verr := memberNamed(strings.NewReader(string(archive)), "fzf"); verr == nil || !strings.Contains(verr.Message, "inflates past") {
		t.Errorf("an archive of four times the bound: %+v", verr)
	}
}

func TestOSReadingOnLinuxShapes(t *testing.T) {
	f := &fake{bins: map[string]bool{"dpkg-query": true, "uname": true}, answers: map[string]fakeAnswer{
		"uname -r": {out: "6.8.0-40-generic\n"},
		"dpkg-query -W -f ${Package}\n linux-image-*": {out: "linux-image-6.8.0-40-generic\nlinux-image-6.8.0-45-generic\nlinux-image-generic\n"},
	}}
	install(t, f)
	st := readLinux(context.Background())
	if st.KernelRunning != "6.8.0-40-generic" || st.KernelNewest != "6.8.0-45-generic" || !st.kernelBehind() || !st.RebootRequired {
		t.Errorf("linux state = %+v", st)
	}
}

func TestMacOSUpdatesParse(t *testing.T) {
	f := &fake{bins: map[string]bool{"softwareupdate": true}, answers: map[string]fakeAnswer{
		"softwareupdate --list": {out: "Software Update Tool\n\nFinding available software\nSoftware Update found the following new or updated software:\n* Label: macOS Sonoma 14.6.1-23G93\n\tTitle: macOS Sonoma 14.6.1, Version: 14.6.1, Size: 1234KiB, Recommended: YES, Action: restart,\n"},
	}}
	install(t, f)
	st := readMacOS(context.Background())
	if len(st.Updates) != 1 || st.Updates[0].Version != "14.6.1" || !st.Updates[0].Restart || st.RebootRequired || st.RebootKnown {
		t.Errorf("macos state = %+v", st)
	}
}

// pkg os printed "1 offered" once and "3 offered" on four runs against what was
// taken to be one answer from softwareupdate. The reading is a pure function of
// the listing it is handed, so it was pinned across the shapes a listing has —
// several updates, the order they come in, an entry with no Action, a title
// with a comma, CRLF line ends — and each gives the same three on every run.
// A count that varies between runs is therefore the listing's, which
// softwareupdate builds from a catalogue fetch, and not this reading's.
func TestMacOSUpdatesParseEveryEntryOfAListing(t *testing.T) {
	entries := []string{
		"* Label: macOS Sequoia 15.6.1-24G90\n\tTitle: macOS Sequoia 15.6.1, Version: 15.6.1, Size: 3312090KiB, Recommended: YES, Action: restart,\n",
		"* Label: Safari18.6SequoiaAuto-18.6\n\tTitle: Safari, Version: 18.6, Size: 188564KiB, Recommended: YES,\n",
		"* Label: Command Line Tools for Xcode 16.4-16.4\n\tTitle: Command Line Tools for Xcode, Version: 16.4, Size: 788462KiB, Recommended: YES,\n",
	}
	head := "Software Update Tool\n\nFinding available software\nSoftware Update found the following new or updated software:\n"
	for name, listing := range map[string]string{
		"in order":   head + strings.Join(entries, ""),
		"reversed":   head + entries[2] + entries[1] + entries[0],
		"crlf":       strings.ReplaceAll(head+strings.Join(entries, ""), "\n", "\r\n"),
		"no heading": strings.Join(entries, ""),
	} {
		f := &fake{bins: map[string]bool{"softwareupdate": true}, answers: map[string]fakeAnswer{
			"softwareupdate --list": {out: listing},
		}}
		install(t, f)
		for run := range 20 {
			st := readMacOS(context.Background())
			if len(st.Updates) != 3 {
				t.Fatalf("%s, run %d: %d updates, want 3", name, run, len(st.Updates))
			}
		}
	}
}

func TestSemverLess(t *testing.T) {
	for _, c := range []struct {
		a, b string
		less bool
	}{{"1.6", "1.7.1", true}, {"v0.50.0", "v0.55.0", true}, {"24.8.0", "24.8.0", false}, {"6.8.0-45", "6.8.0-40", false}, {"1.10", "1.9", false}} {
		if got := semverLess(c.a, c.b); got != c.less {
			t.Errorf("semverLess(%q,%q) = %v", c.a, c.b, got)
		}
	}
}

// **A pre-release is behind the release it leads up to.** Every segment
// was read as its numeric prefix, so 2.0.0-rc.1 was 2.0.0.0.1 — newer than
// 2.0.0 — and PEP 440's 2.0.0rc1 was 2.0.0 itself. Registries answer stable
// versions, but the installed side is where a pre-release sits: a tool at a
// release candidate, a pipx --pre, a go install @rc, each reading ok once
// the release it was waiting for had shipped.
func TestAPreReleaseIsBehindItsRelease(t *testing.T) {
	for _, c := range []struct {
		a, b string
		less bool
	}{
		{"v2.0.0-rc.1", "v2.0.0", true},
		{"2.0.0rc1", "2.0.0", true},
		{"1.5.0-beta.3", "1.5.0", true},
		{"1.0.dev0", "1.0", true},
		{"2.0.0", "2.0.0-rc.1", false},
		{"2.0.0", "2.0.1-rc.1", true},
		{"2.0.0-rc.1", "2.0.0-rc.2", true},
		{"2.0.0-rc.10", "2.0.0-rc.9", false},
		{"2.0.0-alpha", "2.0.0-beta", true},
		{"2.0.0a1", "2.0.0rc1", true},
		// A numeric dash suffix is the kernel's release number, not a
		// pre-release; a post-release and a word that is no pre-release
		// marker are not either.
		{"6.8.0-40", "6.8.0-45", true},
		{"6.8.0-45-generic", "6.8.0-40-generic", false},
		{"1.0.post1", "1.0", false},
		{"1.2.3-dirty", "1.2.3", false},
		{"1.2.3-linux", "1.2.3", false},
	} {
		if got := semverLess(c.a, c.b); got != c.less {
			t.Errorf("semverLess(%q, %q) = %v, want %v", c.a, c.b, got, c.less)
		}
	}
}

func TestManagersListsPresentAndAbsentWithVersions(t *testing.T) {
	f := &fake{
		bins: map[string]bool{"brew": true, "go": true, "apt-get": true, "pacman": true},
		answers: map[string]fakeAnswer{
			"brew --version":    {out: "Homebrew 4.3.10\n"},
			"go version":        {out: "go version go1.23.0 darwin/arm64\n"},
			"apt-get --version": {out: "apt 2.7.14 (amd64)\nSupported modules:\n"},
			"pacman --version":  {out: "\n .--.                  Pacman v6.1.0 - libalpm v14.0.0\n"},
		},
	}
	install(t, f)
	v, err := managersCapability().Run(context.Background(), req(t, "pkg.managers", nil))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) != len(managers()) {
		t.Fatalf("rows = %d, want one per known manager", len(tbl.Rows))
	}
	got := map[string][]string{}
	for i, r := range tbl.Rows {
		got[r[0]] = r
		if want := map[string]view.Grade{"ok": view.GradeOK, "absent": view.GradeInfo}[r[5]]; tbl.Grade(i, 5) != want {
			t.Errorf("%s is %q graded %q, want %q", r[0], r[5], tbl.Grade(i, 5), want)
		}
	}
	for name, want := range map[string][]string{
		"brew":   {"brew", "/usr/local/bin/brew", "4.3.10", "-", "ok"},
		"go":     {"go", "/usr/local/bin/go", "1.23.0", "-", "ok"},
		"apt":    {"apt-get", "/usr/local/bin/apt-get", "2.7.14", "yes", "ok"},
		"pacman": {"pacman", "/usr/local/bin/pacman", "6.1.0", "yes", "ok"},
		"npm":    {"npm", "-", "-", "-", "absent"},
		"dnf":    {"dnf", "-", "-", "yes", "absent"},
	} {
		r := got[name]
		if r == nil || r[1] != want[0] || r[2] != want[1] || r[3] != want[2] || r[4] != want[3] || r[5] != want[4] {
			t.Errorf("%s: row %v, want %v", name, r, want)
		}
	}
	for _, ran := range f.ran {
		if strings.HasPrefix(ran, "npm ") || strings.HasPrefix(ran, "dnf ") {
			t.Errorf("an absent manager was asked: %s", ran)
		}
	}
}

func TestParseVersionReadsTheFirstThingThatLooksLikeOne(t *testing.T) {
	for in, want := range map[string]string{
		"10.8.2\n":                                 "10.8.2",
		"uv 0.4.0 (Homebrew 2024-08-20)\n":         "0.4.0",
		"apk-tools 2.14.0, compiled for x86_64.\n": "2.14.0",
		"mise 2024.9.0 macos-arm64\n":              "2024.9.0",
		"cargo 1.80.0 (376290515 2024-07-16)\n":    "1.80.0",
		"nothing here\n":                           "-",
		"":                                         "-",
	} {
		if got := parseVersion(in); got != want {
			t.Errorf("parseVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

// **"ok" is a claim that the installed version was held against the latest
// one, and a tool whose own --version output did not parse never was.**
//
// behind() requires a non-empty Installed, so a tool on $PATH that prints
// something versionRe cannot read came back not-behind — and toolsTable's
// default turned that into "ok", the same word a genuinely current tool
// gets. pkg.overview then counted it among "N current".
func TestAToolWhoseVersionCouldNotBeReadIsNotOk(t *testing.T) {
	c := newRegistryClient()
	c.tags = newTagCache(time.Now)
	c.web = latestTags(t, map[string]string{"junegunn/fzf": "v0.55.0"})
	// On $PATH, answering --version with something that holds no version:
	// a wrapper script, a tool that prints only a commit hash, a binary
	// whose flag means something else.
	f := &fake{bins: map[string]bool{"fzf": true}, answers: map[string]fakeAnswer{
		"fzf --version": {out: "built from source\n"},
	}}
	install(t, f)

	states, verr := readTools(context.Background(), c, []string{"fzf=github:junegunn/fzf"})
	if verr != nil {
		t.Fatal(verr)
	}
	if states[0].behind() {
		t.Fatal("the arrangement no longer reproduces: the version parsed")
	}
	if status := toolsTable(states).Rows[0][4]; status == "ok" {
		t.Errorf("a tool whose installed version could not be read is reported %q", status)
	} else if !strings.Contains(status, "unknown") {
		t.Errorf("status = %q, want it to say the comparison could not be made", status)
	}
}

// **A listed tool is asked `--version` and nothing else.** The second form it
// used to try, `<bin> version`, is the subcommand that asks a server: kubectl,
// argocd, istioctl, linkerd and docker answer it by calling the one in the
// current context, so every refresh of a tile reached a cluster or a daemon
// that the tools list never named. A tool whose `--version` yields no version
// reads as unknown, which is what every other tool that cannot be read reads.
func TestAToolIsNeverAskedForItsVersionTheSecondWay(t *testing.T) {
	c := newRegistryClient()
	c.tags = newTagCache(time.Now)
	c.web = latestTags(t, map[string]string{"kubernetes/kubectl": "v1.31.0"})
	f := &fake{bins: map[string]bool{"kubectl": true}, answers: map[string]fakeAnswer{
		"kubectl --version": {code: 1, stderr: "error: unknown flag: --version\n"},
		"kubectl version":   {out: "Client Version: v1.30.0\nServer Version: v1.29.0\n"},
	}}
	install(t, f)

	states, verr := readTools(context.Background(), c, []string{"kubectl=github:kubernetes/kubectl"})
	if verr != nil {
		t.Fatal(verr)
	}
	for _, ran := range f.ran {
		if ran != "kubectl --version" {
			t.Errorf("the tool was run as %q, want %q only", ran, "kubectl --version")
		}
	}
	if states[0].Installed != "-" {
		t.Errorf("installed = %q, want it unread", states[0].Installed)
	}
	if status := toolsTable(states).Rows[0][4]; status != "unknown — its version could not be read" {
		t.Errorf("status = %q, want it unknown", status)
	}
}
