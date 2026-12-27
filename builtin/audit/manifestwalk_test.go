package audit

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"
)

// questions is a tree that notes what a scan asks of it.
type questions struct {
	fs.FS
	stats, lists []string
}

func (a *questions) Stat(name string) (fs.FileInfo, error) {
	a.stats = append(a.stats, name)
	return fs.Stat(a.FS, name)
}

func (a *questions) ReadDir(name string) ([]fs.DirEntry, error) {
	a.lists = append(a.lists, name)
	return fs.ReadDir(a.FS, name)
}

// Under a root each question is a path judged from the root down, and a walk that asks every
// directory for each of the names does little else.
func TestAWalkAsksADirectoryOnlyForWhatItLists(t *testing.T) {
	tree := fstest.MapFS{"go.mod": {Data: []byte("module m\n")}, "web/yarn.lock": {}, "web/package.json": {}}
	want := []string{".", "web"}
	for i := range 30 {
		dir := fmt.Sprintf("docs/d%02d", i)
		tree[dir+"/readme.md"] = &fstest.MapFile{}
		want = append(want, dir)
	}
	want = append(want, "docs")
	a := &questions{FS: tree}
	found, cov, err := findManifests(a, true)
	if err != nil || cov.truncated || !slices.Equal(found, []string{"go.mod", "web/yarn.lock"}) {
		t.Fatalf("found %v, %+v, %v", found, cov, err)
	}
	slices.Sort(want)
	slices.Sort(a.lists)
	if !slices.Equal(a.lists, want) {
		t.Errorf("listed %v, want each directory once: %v", a.lists, want)
	}
	// The one more is the walk's look at where it starts.
	if len(a.stats) != 3 {
		t.Errorf("looked at %v, want what is found there alone", a.stats)
	}
}

// What a directory that cannot be listed holds can still be there for whoever knows its name,
// and a volume that does not tell capitals from small letters answers to either.
func TestAWalkFindsWhatAListingDoesNotName(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("file modes do not deny the owner here")
	}
	dir := t.TempDir()
	for _, name := range []string{"closed/go.mod", "shouting/GO.MOD"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("module m\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	closed := filepath.Join(dir, "closed")
	if err := os.Chmod(closed, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
	want := []string{"closed/go.mod"}
	if _, err := os.Stat(filepath.Join(dir, "shouting/go.mod")); err == nil {
		want = append(want, "shouting/go.mod")
	}
	found, cov, err := findManifests(os.DirFS(dir), true)
	if err != nil || !slices.Equal(found, want) || !slices.Equal(cov.unreadable, []string{"closed"}) {
		t.Errorf("found %v, could not list %v, %v; want %v and closed", found, cov.unreadable, err, want)
	}
}
