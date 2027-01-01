package fs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// agentTimeIs has a call an agent makes last d, for the length of a test.
func agentTimeIs(t *testing.T, d time.Duration) {
	t.Helper()
	saved := agentTime
	agentTime = d
	t.Cleanup(func() { agentTime = saved })
}

// A file of a length nobody wrote takes hours to hash, and the one who asked may be gone by
// then. The caller's own ten seconds are there for a hash that would not stop by itself, and
// end it with another code than the one asked for.
func TestAHashAnAgentAsksForEndsWithItsTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "long")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(1 << 40); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	agentTimeIs(t, 20*time.Millisecond)
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	_, err = runHash(ctx, plugin.NewRequest(map[string]any{"path": path}, false, false).WithSurface(plugin.SurfaceMCP))
	verr := view.AsError(err, "")
	if verr.Code != "fs.hash.timeout" {
		t.Fatalf("a hash past its time: %v, want fs.hash.timeout", err)
	}
	if !strings.Contains(verr.Message, "20ms") || !strings.Contains(verr.Message, "1.0 TiB") || verr.Input != "path" {
		t.Errorf("the refusal does not say how long was spent and on how much: %+v", verr)
	}
	if !strings.Contains(verr.Hint, plugin.AskOperator("fs hash")) {
		t.Errorf("hint %q, want who can hash it", verr.Hint)
	}
}

// A scan reads as many directories as there are, and holds each file that has two names until
// it ends. What it had counted by then is no total, so there is none in the answer.
func TestAScanAnAgentAsksForEndsWithItsTime(t *testing.T) {
	root := fixture(t, map[string]int{"a/b/c.bin": 16})
	agentTimeIs(t, 0)
	got, err := runUsage(context.Background(), bounded(t, root, map[string]any{"path": root}))
	if err == nil || got != nil {
		t.Fatalf("a scan past its time: %v, %v, want a refusal alone", got, err)
	}
	verr := view.AsError(err, "")
	if verr.Code != "fs.usage.timeout" {
		t.Fatalf("a scan past its time: %v, want fs.usage.timeout", err)
	}
	if verr.Input != "path" || !strings.Contains(verr.Hint, plugin.SurfaceMCP.InputName("depth")) {
		t.Errorf("the refusal does not say what to ask for instead: %+v", verr)
	}
}

// A person who hashes a disk image waits for it, or stops it.
func TestAPersonsHashAndScanHaveNoEnd(t *testing.T) {
	root := fixture(t, map[string]int{"a/b/c.bin": 16})
	agentTimeIs(t, 0)
	for _, surface := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI} {
		for name, run := range map[string]plugin.Handler{"fs.hash": runHash, "fs.usage": runUsage} {
			path := root
			if name == "fs.hash" {
				path = filepath.Join(root, "a", "b", "c.bin")
			}
			if _, err := run(context.Background(), plugin.NewRequest(map[string]any{"path": path}, false, false).WithSurface(surface)); err != nil {
				t.Errorf("%s at the %v: %v", name, surface, err)
			}
		}
	}
}

// A caller that gave up is told that, and not that the file is too long for it.
func TestAHashAndAScanGivenUpAreNotOutOfTime(t *testing.T) {
	root := fixture(t, map[string]int{"a/b/c.bin": 16})
	gone, stop := context.WithCancel(context.Background())
	stop()
	_, err := runHash(gone, bounded(t, root, map[string]any{"path": filepath.Join(root, "a", "b", "c.bin")}))
	if code := view.AsError(err, "").Code; code != "fs.hash.read" {
		t.Errorf("a hash given up: %v, want fs.hash.read", err)
	}
	_, err = runUsage(gone, bounded(t, root, map[string]any{"path": root}))
	if code := view.AsError(err, "").Code; code != "fs.usage.cancelled" {
		t.Errorf("a scan given up: %v, want fs.usage.cancelled", err)
	}
}
