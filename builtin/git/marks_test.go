package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// marked is a repository git made of six files in the index version given, all
// but the last marked with update-index's flag, and then changed.
func marked(t *testing.T, version, flag string) string {
	t.Helper()
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	for _, name := range []string{"a.txt", "deleted.txt", "edited.txt", "staged.txt", "sub/edited.txt", "z.txt"} {
		writeFile(t, dir, name, name+"\n")
	}
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-q", "-m", "initial")
	byGit(t, dir, "update-index", "--index-version", version)
	writeFile(t, dir, "staged.txt", "staged\n")
	byGit(t, dir, "add", "staged.txt")
	byGit(t, dir, "update-index", flag, "a.txt", "deleted.txt", "edited.txt", "staged.txt", "sub/edited.txt")
	for _, name := range []string{"edited.txt", "staged.txt", "sub/edited.txt", "z.txt"} {
		writeFile(t, dir, name, "an edit of "+name+"\n")
	}
	if err := os.Remove(filepath.Join(dir, "deleted.txt")); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A file marked assume-unchanged, or skip-worktree, is one git was told not to
// look at: an edit of it was listed as modified and shown by git.diff, and one
// deleted as deleted. What is staged of it is still there to commit.
func TestAFileGitWasToldNotToLookAtIsLeftOut(t *testing.T) {
	for _, flag := range []string{"--assume-unchanged", "--skip-worktree"} {
		for _, version := range []string{"2", "4"} {
			t.Run(flag[2:]+", index version "+version, func(t *testing.T) {
				dir := marked(t, version, flag)
				asGit(t, dir)
				if got := porcelain(table(t, runStatus, req(t, dir, nil))); got != "M  staged.txt\n M z.txt\n" {
					t.Errorf("the status is\n%s", got)
				}
				if body := text(t, runDiff, req(t, dir, nil)); strings.Contains(body, "an edit of staged.txt") || !strings.Contains(body, "\n+staged\n") {
					t.Errorf("the diff of a file marked once it was staged:\n%s", body)
				}
			})
		}
	}
}

// go-git passed over a marked file by the place it had in its walk, and lost
// it beside a file only one of the two sides holds.
func TestAFileMarkedToBeSkippedKeepsItsPlaceInTheWalk(t *testing.T) {
	dir := marked(t, "2", "--skip-worktree")
	writeFile(t, dir, "b-untracked.txt", "x\n")
	writeFile(t, dir, "sub/b-untracked.txt", "x\n")
	listedAsGit(t, dir)
	byGit(t, dir, "update-index", "--no-skip-worktree", "a.txt")
	byGit(t, dir, "rm", "-q", "a.txt")
	listedAsGit(t, dir)
	if body := text(t, runDiff, req(t, dir, nil)); strings.Contains(body, "an edit of edited.txt") {
		t.Errorf("the diff shows a file git was told to skip:\n%s", body)
	}
}

// What a sparse checkout leaves out is not deleted, and a file somebody wrote
// where it left one out is compared, unless files there are meant.
func TestASparseCheckoutIsReadAsGitReadsIt(t *testing.T) {
	dir := marked(t, "2", "--no-skip-worktree")
	byGit(t, dir, "reset", "-q", "--hard")
	byGit(t, dir, "sparse-checkout", "set", "--no-cone", "/a.txt")
	if got := porcelain(table(t, runStatus, req(t, dir, nil))); got != "" {
		t.Errorf("the status of a sparse checkout is\n%s", got)
	}
	asGit(t, dir)
	writeFile(t, dir, "z.txt", "written where it was left out\n")
	asGit(t, dir)
	byGit(t, dir, "config", "sparse.expectFilesOutsideOfPatterns", "true")
	asGit(t, dir)
}

// A file behind a filter that git was told not to look at is not one it left
// not compared.
func TestAMarkedFileBehindAFilterIsLeftOut(t *testing.T) {
	dir := lineEndingCase{
		stored: "pointer\n", attributes: "*.bin filter=big\n", onDisk: "the whole of it\n", name: "a.bin",
		config: []string{"filter.big.clean=false"},
	}.repository(t)
	rowFor(t, table(t, runStatus, req(t, dir, nil)), "Worktree", "not compared")
	byGit(t, dir, "update-index", "--assume-unchanged", "a.bin")
	if tbl := table(t, runStatus, req(t, dir, nil)); len(tbl.Rows) != 0 || len(tbl.Warnings) != 0 {
		t.Errorf("rows %q, warnings %+v, want neither", tbl.Rows, tbl.Warnings)
	}
}

// The marks are read beside the entries go-git decoded, and an index another
// git wrote in between gives none of them to a file they are not of.
func TestTheMarksOfAnotherIndexAreNotRead(t *testing.T) {
	for _, version := range []string{"2", "4"} {
		dir := marked(t, version, "--assume-unchanged")
		// The other mark makes its entry two bytes longer.
		byGit(t, dir, "update-index", "--skip-worktree", "edited.txt")
		repo, err := git.PlainOpen(dir)
		if err != nil {
			t.Fatal(err)
		}
		store := repo.Storer.(*filesystem.Storage)
		idx, err := store.Index()
		if err != nil {
			t.Fatal(err)
		}
		if got := assumedUnchanged(store, idx); len(got) != 5 || !got["sub/edited.txt"] || got["z.txt"] {
			t.Errorf("version %s: marked %v, want the five files that are", version, got)
		}
		writeFile(t, dir, "b.txt", "x\n")
		byGit(t, dir, "add", "b.txt")
		if got := assumedUnchanged(store, idx); len(got) != 0 {
			t.Errorf("version %s: marked %v in an index with one file more", version, got)
		}
	}
}
