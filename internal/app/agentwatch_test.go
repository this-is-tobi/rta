package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/view"
)

// watchLine is what `rta agent watch` with args answers, with a server named work.
func watchLine(t *testing.T, atTerminal bool, args ...string) string {
	t.Helper()
	withServers(t)
	was := confirmTerminal
	t.Cleanup(func() { confirmTerminal = was })
	confirmTerminal = func() bool { return atTerminal }
	return watchRun(t, append([]string{"agent", "watch"}, args...)...)
}

func withServers(t *testing.T) {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	if err := os.WriteFile(filepath.Join(filepath.Dir(config.Path()), "remotes.yaml"),
		[]byte("servers:\n  work:\n    url: https://rta.example.com\n  lab:\n    url: https://lab.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// watchRun runs line in the environment as it is, and is what it answers or fails with.
func watchRun(t *testing.T, line ...string) string {
	t.Helper()
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	root := NewRoot(reg, "test")
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(line)
	if err := root.ExecuteContext(context.Background()); err != nil {
		verr := view.AsError(err, "uncoded")
		return out.String() + strings.Join([]string{verr.Code, verr.Message, verr.Hint}, "\n")
	}
	return out.String()
}

// Everything about the line that is wrong is said before the passphrase is asked for.
func TestAWatchSaysWhatIsWrongWithItsLineFirst(t *testing.T) {
	for name, c := range map[string]struct {
		terminal bool
		args     []string
		want     []string
	}{
		"no server":        {true, nil, []string{"--server", "rta agent approve"}},
		"unknown server":   {true, []string{"--server", "prod"}, []string{"prod names no server", "lab, work"}},
		"too long":         {true, []string{"--server", "work", "--for", "9h"}, []string{"--for", "8h"}},
		"no time at all":   {true, []string{"--server", "work", "--for", "0s"}, []string{"--for"}},
		"a yes for all":    {true, []string{"--server", "work", "--yes"}, []string{"--yes", "each call"}},
		"nobody to answer": {false, []string{"--server", "work"}, []string{"agent.watch.terminal", "rta agent pending --server work"}},
	} {
		t.Run(name, func(t *testing.T) {
			said := watchLine(t, c.terminal, c.args...)
			for _, want := range c.want {
				if !strings.Contains(said, want) {
					t.Errorf("does not say %q:\n%s", want, said)
				}
			}
			if strings.Contains(said, "passphrase") {
				t.Errorf("asked for the passphrase first:\n%s", said)
			}
		})
	}
}

// A dry run asks nothing and says what would be asked, for how long.
func TestAWatchDryRun(t *testing.T) {
	said := watchLine(t, false, "--server", "work", "--dry-run")
	for _, want := range []string{"would ask for the operator key's passphrase", "work", "1h"} {
		if !strings.Contains(said, want) {
			t.Errorf("does not say %q: %s", want, said)
		}
	}
}

// The servers of remotes.yaml complete.
func TestTheServersToWatchComplete(t *testing.T) {
	withServers(t)
	if out := watchRun(t, "__complete", "agent", "watch", "--server", ""); !strings.HasPrefix(out, "lab\nwork\n") {
		t.Errorf("--server completes to %q", out)
	}
}
