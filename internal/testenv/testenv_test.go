package testenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/gitenv"
)

func goEnv(t *testing.T, name string) string {
	t.Helper()
	out, err := exec.Command("go", "env", name).Output()
	if err != nil {
		t.Fatalf("go env %s: %v", name, err)
	}
	return strings.TrimSpace(string(out))
}

// Everything the person's own configuration is read through moves to an empty place,
// and the toolchain does not: a test that runs `go` must find the caches it would find
// on this machine and not a cold cache under the new HOME.
func TestIsolateMovesTheHomeAndLeavesTheGoToolchainWhereItWas(t *testing.T) {
	// Restored when the test ends, whatever Isolate set. A machine that exports none of
	// the toolchain's variables is the one the pinning is for, so they are blank.
	for _, name := range []string{
		"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "RTA_CONFIG", "RTA_DATA_DIR",
	} {
		t.Setenv(name, os.Getenv(name))
	}
	for _, name := range []string{"GOCACHE", "GOMODCACHE", "GOPATH", "GOENV"} {
		t.Setenv(name, "")
	}
	cache, mods := goEnv(t, "GOCACHE"), goEnv(t, "GOMODCACHE")

	dir := t.TempDir()
	if err := Isolate(dir); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{
		"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "RTA_CONFIG", "RTA_DATA_DIR",
	} {
		if got := os.Getenv(name); !strings.HasPrefix(got, dir+string(filepath.Separator)) {
			t.Errorf("%s = %q, not under %s", name, got, dir)
		}
	}
	if _, err := os.Stat(os.Getenv("RTA_CONFIG")); !os.IsNotExist(err) {
		t.Errorf("the config file Isolate names exists: %v", err)
	}
	if got := goEnv(t, "GOCACHE"); got != cache {
		t.Errorf("GOCACHE moved from %q to %q", cache, got)
	}
	if got := goEnv(t, "GOMODCACHE"); got != mods {
		t.Errorf("GOMODCACHE moved from %q to %q", mods, got)
	}
}

// git exports GIT_DIR to a hook and to the command of `git rebase --exec` run from a
// linked worktree, and a fixture made with `git -C <directory> ...` then lands in that
// repository instead of the directory. After Isolate it lands where the test says.
func TestIsolateLetsAFixtureRepositoryBeItsOwnWhereGitNamesAnother(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git on $PATH")
	}
	run := func(dir string, args ...string) string {
		t.Helper()
		base := []string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false"}
		out, err := exec.Command(gitBin, append(base, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	for _, name := range []string{
		"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "RTA_CONFIG", "RTA_DATA_DIR",
	} {
		t.Setenv(name, os.Getenv(name))
	}
	// This test is run by hooks and by `git rebase --exec` too, with the variables it is
	// about already set: put away before the first git, and put back when it is over.
	for _, name := range gitenv.Elsewhere {
		if value, set := os.LookupEnv(name); set {
			t.Cleanup(func() { os.Setenv(name, value) })
			os.Unsetenv(name)
		}
	}

	other := t.TempDir()
	run(other, "init", "--quiet")
	run(other, "commit", "--quiet", "--allow-empty", "-m", "the repository the tests are run from")
	before := run(other, "rev-list", "--all", "--count")

	for _, name := range gitenv.Elsewhere {
		t.Setenv(name, filepath.Join(other, ".git"))
	}
	if err := Isolate(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	for _, name := range gitenv.Elsewhere {
		if got, set := os.LookupEnv(name); set {
			t.Errorf("%s = %q survived Isolate", name, got)
		}
	}

	fixture := t.TempDir()
	run(fixture, "init", "--quiet")
	run(fixture, "commit", "--quiet", "--allow-empty", "-m", "fixture")
	if got := run(fixture, "rev-list", "--all", "--count"); got != "1" {
		t.Errorf("the fixture has %s commits, want its own one", got)
	}
	if got := run(other, "rev-list", "--all", "--count"); got != before {
		t.Errorf("the other repository went from %s commits to %s", before, got)
	}
}

// An editor's shell sets TERM=dumb, and LC_ALL=C is a locale that is not UTF-8: rta
// draws in ASCII under either, while the samples the docs quote are drawn in box
// characters. After Isolate neither is set, as on CI.
func TestIsolateForgetsTheTerminalItIsRunFrom(t *testing.T) {
	for _, name := range []string{
		"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "RTA_CONFIG", "RTA_DATA_DIR",
	} {
		t.Setenv(name, os.Getenv(name))
	}
	t.Setenv("TERM", "dumb")
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		t.Setenv(name, "C")
	}
	if err := Isolate(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"TERM", "LC_ALL", "LC_CTYPE", "LANG"} {
		if got, set := os.LookupEnv(name); set {
			t.Errorf("%s = %q survived Isolate", name, got)
		}
	}
}

// An AI CLI's own home variable moves its files out of HOME, and rta reads it where
// that CLI does: left set, a test of the doctor, the audit or the hooks reads the
// person's Claude Code or Codex and not the fixture under the home it was given.
func TestIsolateForgetsWhereTheAICLIsKeepTheirFiles(t *testing.T) {
	for _, name := range []string{
		"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "RTA_CONFIG", "RTA_DATA_DIR",
	} {
		t.Setenv(name, os.Getenv(name))
	}
	moving := agentCLIVariables()
	for _, c := range aicli.Clients() {
		if c.Over.Env != "" && !slices.Contains(moving, c.Over.Env) {
			t.Errorf("%s holds what %s goes by over its files, and is left set", c.Over.Env, c.Label)
		}
	}
	if len(moving) < 3 {
		t.Fatalf("the variables that move an AI CLI's files are %v, want at least Claude Code's, Codex's and Copilot CLI's", moving)
	}
	for _, name := range moving {
		t.Setenv(name, t.TempDir())
	}
	if err := Isolate(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	for _, name := range moving {
		if got, set := os.LookupEnv(name); set {
			t.Errorf("%s = %q survived Isolate", name, got)
		}
	}
}

// A toolchain variable the person already set is theirs, and is not replaced by the
// value `go env` would have answered.
func TestIsolateKeepsAToolchainVariableThatWasSet(t *testing.T) {
	for _, name := range []string{
		"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "RTA_CONFIG", "RTA_DATA_DIR",
		"GOCACHE", "GOMODCACHE", "GOPATH", "GOENV",
	} {
		t.Setenv(name, os.Getenv(name))
	}
	own := t.TempDir()
	t.Setenv("GOMODCACHE", own)
	if err := Isolate(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("GOMODCACHE"); got != own {
		t.Errorf("GOMODCACHE = %q, want the one that was set, %q", got, own)
	}
}

// The first `go` run under a home where the toolchain's telemetry is not off starts a
// sidecar that outlives the command and goes on writing its reports into that home, and
// a test's cleanup removing the home failed on a macOS runner with "directory not empty"
// while it did. In the home Isolate makes it is off.
func TestIsolateTurnsTheToolchainsTelemetryOff(t *testing.T) {
	for _, name := range []string{
		"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "RTA_CONFIG", "RTA_DATA_DIR",
		"GOCACHE", "GOMODCACHE", "GOPATH", "GOENV",
	} {
		t.Setenv(name, os.Getenv(name))
	}
	if err := Isolate(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if got := goEnv(t, "GOTELEMETRY"); got != "off" {
		t.Errorf("the toolchain's telemetry is %q in the home Isolate made, not off", got)
	}
}

// A variable that says where an AI CLI keeps its files, or one of them, has rta read
// the configuration of whoever runs the tests.
func TestIsolateForgetsWhereAnAICLIKeepsItsFiles(t *testing.T) {
	for _, name := range []string{
		"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "RTA_CONFIG", "RTA_DATA_DIR",
	} {
		t.Setenv(name, os.Getenv(name))
	}
	mine := t.TempDir()
	var names []string
	for _, c := range aicli.Clients() {
		names = append(names, c.HomeEnv)
		for _, f := range c.Configs {
			names = append(names, f.Env)
		}
	}
	names = slices.DeleteFunc(names, func(name string) bool { return name == "" })
	for _, name := range names {
		t.Setenv(name, mine)
	}
	if err := Isolate(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if got, set := os.LookupEnv(name); set {
			t.Errorf("%s = %q survived Isolate", name, got)
		}
	}
	for _, c := range aicli.Clients() {
		for _, f := range c.FilesIn(aicli.HostEnv(), "") {
			if strings.HasPrefix(f.At, mine) {
				t.Errorf("%s still reads %s", c.Label, f.At)
			}
		}
	}
}

// A stand-in is found before the machine's program of that name, and what the machine has
// under any other name is still there, for the stand-in itself and for what runs it.
func TestAProgramPutFirstLeavesTheRestOfPathBehindIt(t *testing.T) {
	dir := ProgramsFirst(t, map[string]string{"ls": `cat "$dir/said"`})
	if err := os.WriteFile(filepath.Join(dir, "said"), []byte("the stand-in"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("ls").CombinedOutput(); err != nil || string(out) != "the stand-in" {
		t.Errorf("ls answered %q and %v, want the stand-in's words by way of the machine's cat", out, err)
	}
}

// A test that has gone to a directory of its own has its programs all the same: the script
// they are links to is in the checkout the test binary was started in.
func TestProgramsAreThereForATestThatHasMoved(t *testing.T) {
	t.Chdir(t.TempDir())
	Programs(t, map[string]string{"stand-in": `echo "$1 from $dir"`})
	out, err := exec.Command("stand-in", "hello").Output()
	if err != nil || !strings.HasPrefix(string(out), "hello from /") {
		t.Errorf("the program answered %q, %v", out, err)
	}
}

// A notifier outlives what started it on purpose, and one that waited for the end of its test
// waited for ever: its directory goes with the test, right after the file it looks for.
func TestAProgramThatWaitsEndsWithItsTest(t *testing.T) {
	var waits *exec.Cmd
	t.Run("a test", func(t *testing.T) {
		dir := ProgramsFirst(t, map[string]string{"waits": `: > "$dir/started"; awaits "$dir/never"`})
		waits = exec.Command(filepath.Join(dir, "waits"))
		if err := waits.Start(); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the program never started")
			}
		}
	})
	ended := make(chan error, 1)
	go func() { ended <- waits.Wait() }()
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		_ = waits.Process.Kill()
		t.Error("the program still waits, and its test is over")
	}
}
