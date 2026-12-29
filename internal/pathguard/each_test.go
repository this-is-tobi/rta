package pathguard

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stateBeside is a home directory a guard is rooted at, with rta's data directory and its
// configuration in it, a link to each, and a directory of the caller's.
func stateBeside(t *testing.T) (g *Guard, home string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("RTA_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("RTA_DATA_DIR", filepath.Join(home, "data"))
	for _, dir := range []string{"data", "work", "dot", filepath.Join(".config", "rta")} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{
		"data": filepath.Join(home, "data"), "config": filepath.Join(home, ".config", "rta"),
		"out": t.TempDir(), "loop": "loop",
	} {
		if err := os.Symlink(to, filepath.Join(home, "work", link)); err != nil {
			t.Fatal(err)
		}
	}
	if g, err = New(home); err != nil {
		t.Fatal(err)
	}
	return g, home
}

// The many paths of a call are judged as each would be alone, whichever of them is first.
func TestEachOfManyPathsIsJudgedAsOneIs(t *testing.T) {
	g, home := stateBeside(t)
	paths := []string{
		"", "work", "work/a.txt", "work/not/there.txt", "data", "data/kv.identity", ".config/rta/config.yaml",
		"work/data/kv.identity", "work/config/config.yaml", "work/out/a.txt", "work/loop", "work/../data/kv.identity",
		"work/" + strings.Repeat("a", maxBytes),
	}
	for i, path := range paths {
		if path != "" {
			paths[i] = filepath.Join(home, filepath.FromSlash(path))
		}
	}
	paths = append(paths, home+"/work/data/../data/kv.identity", "/", filepath.Dir(home), "https://example.com/a", "git@example.com:a")
	each, codes := g.Bounds().Each, map[string]bool{}
	for range 2 {
		for _, path := range paths {
			at, verr := each("path", path)
			wantAt, want := g.Derived("path", path)
			if at != wantAt || fmt.Sprintf("%+v", verr) != fmt.Sprintf("%+v", want) {
				t.Errorf("%.80q among many: %q, %+v\nand alone: %q, %+v", path, at, verr, wantAt, want)
			}
			if want != nil {
				codes[want.Code] = true
			}
		}
	}
	for _, code := range []string{"protected", "outside", "remote", "toolong", "unresolvable"} {
		if !codes["core.mcp.path."+code] {
			t.Errorf("no path here is refused as %s", code)
		}
	}
}

// Following every link on the way to rta's own state was more than half of what judging a file
// cost, and a diff judges thousands.
func TestTheManyPathsOfACallLookForTheStateOnce(t *testing.T) {
	g, home := stateBeside(t)
	asked := 0
	each := g.each(func() (at, names []string) {
		asked++
		return ownNow()
	})
	if asked != 0 {
		t.Error("the state was looked for before there was a path to judge")
	}
	for i := range 3000 {
		if _, verr := each("path", filepath.Join(home, "work", fmt.Sprint(i))); verr != nil {
			t.Fatal(verr)
		}
	}
	if asked != 1 {
		t.Errorf("the state was looked for %d times for three thousand files, want once", asked)
	}
}

// A server runs for days, and what leads rta's state elsewhere meanwhile is seen by the next
// call.
func TestTheNextCallSeesWhereTheStateHasGone(t *testing.T) {
	g, home := stateBeside(t)
	led := filepath.Join(home, "dot", "rta.yaml")
	if _, verr := g.Bounds().Each("path", led); verr != nil {
		t.Fatalf("refused before a link leads there: %v", verr)
	}
	if err := os.Symlink(led, filepath.Join(home, ".config", "rta", "config.yaml")); err != nil {
		t.Fatal(err)
	}
	if at, verr := g.Bounds().Each("path", led); verr == nil || verr.Code != "core.mcp.path.protected" {
		t.Errorf("a file rta's configuration leads to: %q, %v", at, verr)
	}
}
