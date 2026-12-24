package git

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A path that is not there is refused inside a checkout as it is outside one.
// The search for the repository walks up from the path without looking whether
// it exists, so a mistyped directory was answered with the state of the whole
// repository, `nothing to commit` for a name that is nothing, and in the TUI,
// where the path is the first box of git.log, a count typed there was dropped
// without a word.
func TestAPathThatIsNotThereIsRefusedInsideACheckout(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "one\n", "initial commit")
	asked := 0
	for _, c := range Plugin().Capabilities {
		for where, r := range map[string]plugin.Request{
			"at a terminal": req(t, dir, nil),
			"over mcp":      guarded(t, dir, dir),
		} {
			for name, missing := range map[string]string{
				"a name beside the files": filepath.Join(dir, "500"),
				"a directory below one":   filepath.Join(dir, "deep", "nested"),
				"a name below a file":     filepath.Join(dir, "a.txt", "x"),
			} {
				asked++
				_, err := c.Run(context.Background(), r.With(map[string]any{"path": missing, "file": filepath.Join(dir, "a.txt")}))
				if err == nil {
					t.Errorf("%s %s, %s: answered for the repository above it", c.ID, where, name)
				} else if ve := view.AsError(err, "x"); ve.Code != "git.path.notfound" || ve.Input != "path" {
					t.Errorf("%s %s, %s: refused as %s for %q, want git.path.notfound for the path: %v", c.ID, where, name, ve.Code, ve.Input, err)
				}
			}
		}
	}
	if asked == 0 {
		t.Fatal("no capability was asked")
	}
}

// What is there still finds its repository, however it is spelled: a directory
// below the checkout, a file of it, a link to either, a path taken from the
// current directory.
func TestAPathThatIsThereStillFindsItsRepository(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "deploy/a.txt", "one\n", "initial commit")
	links := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, "deploy"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(links, "checkout")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(dir, "deploy"))
	for name, path := range map[string]string{
		"the root":                         dir,
		"a directory of it":                filepath.Join(dir, "deploy"),
		"a file of it":                     filepath.Join(dir, "deploy", "a.txt"),
		"a link inside it":                 filepath.Join(dir, "link"),
		"a link to it from somewhere else": filepath.Join(links, "checkout"),
		"where the command runs":           ".",
		"up from where it runs":            "..",
	} {
		if tbl := table(t, runLog, req(t, path, map[string]any{"limit": 5})); len(tbl.Rows) != 1 {
			t.Errorf("%s: %d rows, want the one commit", name, len(tbl.Rows))
		}
	}
}

// A file git knows and the checkout has no more is one to ask the log about:
// `file` names what the history is narrowed to, and only `path` says where the
// repository is.
func TestAFileThatWasDeletedIsStillOneToAskTheLogAbout(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "gone.txt", "one\n", "the file")
	commitFile(t, repo, dir, "kept.txt", "one\n", "another")
	gone := filepath.Join(dir, "gone.txt")
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	if tbl := table(t, runLog, req(t, dir, map[string]any{"limit": 5, "file": gone})); len(tbl.Rows) != 1 {
		t.Errorf("the log of a deleted file has %d rows, want the commit that made it", len(tbl.Rows))
	}
}
