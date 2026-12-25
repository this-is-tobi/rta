package pluginhost

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// signedInStrict is the policy of a strict launch that was named the directories two clients
// are in and given a location that another was moved to, with a client's directory on its PATH.
// kept are the sign-ins in them, and beside is what is next to those.
func signedInStrict(t *testing.T) (d DenySet, policy, kept, beside []string) {
	t.Helper()
	home := signedInHome(t)
	codex, given, tools := filepath.Join(home, ".codex"), filepath.Join(home, ".aws"), t.TempDir()
	data := filepath.Join(home, ".local", "share", "opencode")
	t.Setenv("CLAUDE_CONFIG_DIR", given)
	t.Setenv("COPILOT_HOME", tools)
	t.Setenv("PATH", tools)
	t.Setenv("SSL_CERT_FILE", "")
	t.Setenv("SSL_CERT_DIR", "")
	kept = []string{
		writeFile(t, "hunter2", codex, "auth.json"),
		writeFile(t, "hunter2", given, ".credentials.json"),
		writeFile(t, "hunter2", tools, "mcp-secrets", "one.json"),
		writeFile(t, "hunter2", data, "opencode-next.db"),
		writeFile(t, "hunter2", data, "opencode-next.db-wal"),
	}
	beside = []string{
		writeFile(t, "ordinary", codex, "sessions", "rollout.jsonl"),
		writeFile(t, "ordinary", given, "config"),
		writeFile(t, "ordinary", tools, "tool"),
		writeFile(t, "ordinary", data, "log", "opencode.log"),
	}
	var err error
	if d, err = ResolveAllowing(nil, []string{codex, data}); err != nil {
		t.Fatal(err)
	}
	d.Strict, d.Readable = true, []string{given}
	return d, strictPolicy(d, "/bin/sh"), kept, beside
}

// An allow list keeps a sign-in out by naming everything else of the directory that holds
// it, whichever rule the directory is allowed by.
func TestTheStrictPolicyLeavesASignInOutOfWhatItAllows(t *testing.T) {
	_, policy, kept, beside := signedInStrict(t)
	allowed := func(file string) bool {
		for i := 1; i < len(policy); i += 2 {
			if inside(file, policy[i]) {
				return true
			}
		}
		return false
	}
	for _, f := range kept {
		if allowed(f) {
			t.Errorf("the policy allows %s: %q", f, policy)
		}
	}
	for _, f := range beside {
		if !allowed(f) {
			t.Errorf("the policy does not allow %s, beside a sign-in: %q", f, policy)
		}
	}
}

// Nor is one put there under strict, in the place of another or where there is none: in a
// directory that the operator named for the plugin, in a location it was given, in one of its
// PATH, and in a client's own that nobody gave it. No rule names what is not there, and none
// has to: of the person's files a plugin writes none, those it was given to read among them.
func TestTheShimLetsNoPluginPutAnotherAccountInAClientsPlace(t *testing.T) {
	if landlockABI() < 1 {
		t.Skip("this kernel has no Landlock")
	}
	_, policy, kept, _ := signedInStrict(t)
	own := t.TempDir()
	policy = append(policy, "--rw", own)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	made := []string{filepath.Join(home, ".gemini", "oauth_creds.json"), filepath.Join(home, ".codex", ".credentials.json"),
		filepath.Join(filepath.Dir(kept[3]), "opencode-later.db"), filepath.Join(filepath.Dir(kept[3]), "opencode-next.db-journal")}
	writeFile(t, "{}", home, ".gemini", "settings.json")
	sh := func(line string) (string, error) {
		args := append(append([]string{ConfineCommand}, policy...), "--", "/bin/sh", "-c", line)
		out, err := exec.Command(os.Args[0], args...).CombinedOutput() //nolint:gosec // the test binary, as the shim
		return string(out), err
	}
	theirs := filepath.Join(own, "auth.json")
	if out, err := sh("echo other > '" + theirs + "'"); err != nil {
		t.Fatalf("the confined shell writes nowhere, so this test proves nothing: %v %s", err, out)
	}
	for _, f := range slices.Concat(kept, made) {
		for _, line := range []string{"echo other > '" + f + "'", "echo other >> '" + f + "'", "mv -f '" + theirs + "' '" + f + "'",
			"ln -sf '" + theirs + "' '" + f + "'", "rm '" + f + "'"} {
			if out, err := sh(line); err == nil {
				t.Errorf("the confined shell was let %s: %s", line, out)
			}
		}
	}
	if out, err := sh("ln -s '" + own + "' '" + filepath.Join(home, ".grok") + "'"); err == nil {
		t.Errorf("the confined shell made the folder of a client: %s", out)
	}
	for _, f := range kept {
		if held, err := os.ReadFile(f); err != nil || string(held) != "hunter2" {
			t.Errorf("%s holds %q (%v)", f, held, err)
		}
	}
	for _, f := range made {
		if _, err := os.Lstat(f); err == nil {
			t.Errorf("%s was made", f)
		}
	}
}

// The shim holds it for real, before and after the client has put a new file in the place of
// the one it had.
func TestTheShimRefusesASignInAndNothingBesideIt(t *testing.T) {
	if landlockABI() < 1 {
		t.Skip("this kernel has no Landlock")
	}
	d, policy, kept, beside := signedInStrict(t)
	cat := func(files []string) string {
		script := "/bin/cat " + strings.Join(files, " ")
		args := append(append([]string{ConfineCommand}, policy...), "--", "/bin/sh", "-c", script)
		out, _ := exec.Command(os.Args[0], args...).CombinedOutput() //nolint:gosec // the test binary, as the shim
		return string(out)
	}
	// And where the plugin met it by itself, nobody is told to name its directory.
	opened := view.Errorf("demo.failed", "open %s: permission denied", kept[0]).WithHint("its own")
	var told *view.Error
	if err := d.deniedOpen("demo.check", "/bin/sh", plugin.NewRequest(nil, false, false).WithSurface(plugin.SurfaceCLI), opened); !errors.As(err, &told) ||
		!strings.Contains(told.Hint, "no plugin is given "+kept[0]) {
		t.Errorf("the refusal of a sign-in says %v", told)
	}
	if out := cat(slices.Concat(beside, kept)); strings.Count(out, "ordinary") != len(beside) || strings.Contains(out, "hunter2") {
		t.Errorf("the confined shell read:\n%s", out)
	}
	for _, f := range kept {
		if err := os.Rename(writeFile(t, "hunter2", f+".new"), f); err != nil {
			t.Fatal(err)
		}
	}
	if out := cat(kept); strings.Contains(out, "hunter2") || strings.Count(out, "Permission denied") != len(kept) {
		t.Errorf("the confined shell read a sign-in that was replaced:\n%s", out)
	}
}
