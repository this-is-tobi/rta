package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// asked is a request over MCP for the repository at dir, and how often it asks the gate.
func asked(t *testing.T, root, dir string) (plugin.Request, *int) {
	t.Helper()
	g, err := pathguard.New(root)
	if err != nil {
		t.Fatal(err)
	}
	times := new(int)
	return req(t, dir, nil).WithConfinement(func(field, path string) (string, *view.Error) {
		*times++
		return g.Derived(field, path)
	}).WithBounds(g.Bounds()).WithSurface(plugin.SurfaceMCP), times
}

// A path in the repository's own config was put to the gate at each of its parts, whether
// or not anything was there: a line of a few thousand held one status for minutes, and the
// caller may write that line.
func TestAPathInAConfigIsNotAskedOfTheGateAtEachOfItsParts(t *testing.T) {
	machineConfig(t, "")
	root := realPath(t.TempDir())
	dir := filepath.Join(root, "repo")
	writeFile(t, dir, "a.txt", "one\n")
	byGit(t, dir, "init", "-q")
	status := func(excludes string) (string, int) {
		writeFile(t, dir, ".git/config", "[core]\n\tbare = false\n\texcludesFile = "+excludes+"\n")
		r, times := asked(t, root, dir)
		v, err := runStatus(context.Background(), r)
		if err != nil {
			t.Fatalf("with an excludes file of %d bytes: %v", len(excludes), err)
		}
		return porcelain(v.(view.Table)), *times
	}
	want, few := status("/nowhere/a")
	shut := filepath.Join(t.TempDir(), "shut")
	if err := os.Mkdir(shut, 0); err != nil {
		t.Fatal(err)
	}
	for name, excludes := range map[string]string{
		"none of them there":       "/nowhere" + strings.Repeat("/a", 5000),
		"there, up and down":       strings.Repeat("/etc/..", 5000) + "/nowhere",
		"under a file":             "/etc/hosts" + strings.Repeat("/a", 5000),
		"under too long a name":    "/" + strings.Repeat("b", 5000) + strings.Repeat("/a", 900),
		"where it may not look":    shut + strings.Repeat("/a", 900),
		"down where nothing is":    "/nowhere" + strings.Repeat("/a/..", 5000) + "/a",
		"in the roots by a detour": "/nowhere/.." + root + strings.Repeat("/a", 5000),
	} {
		if got, times := status(excludes); got != want || times > 2*few {
			t.Errorf("%s: the gate is asked %d times, and %d for a short path; the status is\n%s", name, times, few, got)
		}
	}
}

// Each entry of the alternates is a look at the disk, and a caller may write any number.
func TestAlternatesPastAnyRealNumberAreNotJudged(t *testing.T) {
	root := realPath(t.TempDir())
	dir := filepath.Join(root, "repo")
	writeFile(t, dir, "a.txt", "one\n")
	byGit(t, dir, "init", "-q")
	for entries, refused := range map[int]bool{maxAlternates: false, maxAlternates + 1: true, 20000: true} {
		writeFile(t, dir, ".git/objects/info/alternates", "# borrowed\n"+strings.Repeat(dir+"\n", entries))
		r, times := asked(t, root, dir)
		_, err := runConfig(context.Background(), r)
		if said := err != nil && strings.Contains(err.Error(), "names more than 100 directories"); said != refused || *times > 4*maxAlternates {
			t.Errorf("%d entries: %v, the gate asked %d times; want it refused: %v", entries, err, *times, refused)
		}
	}
}
