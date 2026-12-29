package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-git/go-billy/v5"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// What git ignores is not walked, and the answer is git's all the same: about a file it
// tracks inside a directory it ignores, one a rule brings back, one taken out of the index
// and kept, and a repository of its own.
func TestTheStatusBesideIgnoredDirectoriesIsAsGits(t *testing.T) {
	for name, tree := range map[string]struct {
		ignore  string
		tracked []string
		out     []string
		files   map[string]string
	}{
		"nothing tracked in it": {ignore: "build/\n", files: map[string]string{"build/a/b.o": "o\n", "src/new.txt": "n\n"}},
		"a file tracked in it": {
			ignore: "build/\n", tracked: []string{"build/kept/a.txt"},
			files: map[string]string{"build/kept/a.txt": "changed\n", "build/kept/b.txt": "b\n", "build/other/c.txt": "c\n"},
		},
		"brought back": {
			ignore: "build/*\n!build/keep/\n",
			files:  map[string]string{"build/keep/a.txt": "a\n", "build/drop/a.txt": "a\n"},
		},
		"not brought back from within": {
			ignore: "build/\n",
			files:  map[string]string{"build/.gitignore": "!*\n", "build/keep/a.txt": "a\n", "build/keep/.gitignore": "!a.txt\n"},
		},
		"by a rule of a directory below": {
			ignore: "nothing\n",
			files:  map[string]string{"sub/.gitignore": "/out/\n", "sub/out/a.txt": "a\n", "sub/deep/out/a.txt": "a\n", "out/a.txt": "a\n"},
		},
		"taken out of the index and kept": {
			ignore: "build/\n", tracked: []string{"build/a.txt", "build/b.txt"}, out: []string{"build/a.txt", "build/b.txt"},
			files: map[string]string{"build/a.txt": "changed\n"},
		},
		"one of two taken out": {
			ignore: "build/\n", tracked: []string{"build/a.txt", "build/b.txt"}, out: []string{"build/a.txt"},
		},
		"a file by the name of it": {
			ignore: "build/\n", files: map[string]string{"sub/build": "a file\n", "build/a.txt": "a\n"},
		},
		"by its name anywhere": {
			ignore: "node_modules\n", tracked: []string{"web/index.js"},
			files: map[string]string{"web/node_modules/a/index.js": "a\n", "node_modules/b/index.js": "b\n"},
		},
		"everything but": {
			ignore: "*\n!*/\n!*.txt\n", files: map[string]string{"a/b/c.txt": "c\n", "a/b/c.o": "o\n"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir, repo := testRepo(t)
			commitFile(t, repo, dir, ".gitignore", tree.ignore, "initial")
			for _, name := range tree.tracked {
				writeFile(t, dir, name, "as committed\n")
				byGit(t, dir, "add", "-f", name)
			}
			byGit(t, dir, "commit", "-q", "--allow-empty", "-m", "files")
			for _, name := range tree.out {
				byGit(t, dir, "rm", "-q", "--cached", name)
			}
			for name, content := range tree.files {
				writeFile(t, dir, name, content)
			}
			listedAsGit(t, dir)
		})
	}
}

// A repository in a directory git ignores is no row, where one beside it is.
func TestARepositoryInAnIgnoredDirectoryIsNoRow(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, ".gitignore", "vendored/\n", "initial")
	for _, name := range []string{"vendored", "vendored/deep/other", "beside"} {
		at := filepath.Join(dir, name)
		if err := os.MkdirAll(at, 0o755); err != nil {
			t.Fatal(err)
		}
		byGit(t, at, "init", "-q", ".")
		writeFile(t, at, "a.txt", "a\n")
	}
	listedAsGit(t, dir)
}

// listings is a filesystem that notes each directory it lists.
type listings struct {
	billy.Filesystem
	of *[]string
}

func (f listings) ReadDir(name string) ([]os.FileInfo, error) {
	*f.of = append(*f.of, name)
	return f.Filesystem.ReadDir(name)
}

// **A status went through everything git ignores before it dropped it.** A checkout with its
// dependencies installed, or a cache of builds beside its sources, has more files there than
// in all it tracks, and was refused for the time that took.
func TestTheStatusListsNoDirectoryGitIgnores(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"src/a.txt", "node_modules/a/index.js", "kept/tracked/a.txt", "kept/other/b.txt"} {
		writeFile(t, dir, name, "x\n")
	}
	writeFile(t, dir, ".gitignore", "node_modules/\nkept/\n")
	var listed []string
	disk := listings{hostFilesAt(dir), &listed}
	budget := &statusBudget{ctx: context.Background(), deadline: statusDeadline(context.Background())}
	read := newIgnoresRead(nil, false, disk, budget)
	fs := statusFiles{Filesystem: disk, budget: budget,
		tracks: func(dir string) bool { return dir == "kept" || dir == "kept/tracked" }, ignored: read.ignored}
	for _, name := range []string{"", "src", "node_modules", "kept", "kept/tracked", "kept/other"} {
		if _, err := fs.ReadDir(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	if want := []string{"", "src", "kept", "kept/tracked"}; !slices.Equal(listed, want) {
		t.Errorf("listed %q, want %q", listed, want)
	}
	if budget.dirs != 4 {
		t.Errorf("the budget counts %d directories, want 4", budget.dirs)
	}
}

// closed takes the right to read dir away until the test is over.
func closed(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root reads every directory")
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // a directory of the test's own, to be removed
}

// **One directory nobody may read failed the answer about all the others.** The data of a
// database that runs as another user is one, kept inside a checkout and ignored by it.
func TestAnIgnoredDirectoryThatMayNotBeReadIsNothingToSay(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, ".gitignore", "data/\n", "initial")
	writeFile(t, dir, "data/pg/base", "x\n")
	writeFile(t, dir, "new.txt", "new\n")
	closed(t, filepath.Join(dir, "data"))
	for _, r := range []plugin.Request{
		req(t, dir, nil).WithSurface(plugin.SurfaceCLI), guarded(t, dir, dir).WithSurface(plugin.SurfaceMCP),
	} {
		tbl := table(t, runStatus, r)
		if len(tbl.Rows) != 1 || tbl.Rows[0][0] != "new.txt" || len(tbl.Warnings) != 0 {
			t.Errorf("%v: rows %v, warnings %v, want new.txt alone", r.Surface(), tbl.Rows, tbl.Warnings)
		}
	}
}
