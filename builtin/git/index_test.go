package git

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// checkoutOfThree is a repository with a commit of three files in two directories, and a
// change of one of them.
func checkoutOfThree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	for _, f := range []string{"a/f.txt", "b/f.txt", "top.txt"} {
		writeFile(t, dir, f, f+"\n")
	}
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	writeFile(t, dir, "a/f.txt", "changed\n")
	return dir
}

// git leaves the checksum of an index out where index.skipHash says so, which
// feature.manyFiles does for a large repository, and the status of every such one failed
// with "invalid checksum". One that is there and is wrong is a file that is damaged.
func TestAnIndexGitWroteNoChecksumOfIsRead(t *testing.T) {
	dir := checkoutOfThree(t)
	byGit(t, dir, "config", "feature.manyFiles", "true")
	byGit(t, dir, "add", "a/f.txt")
	at := filepath.Join(dir, ".git", "index")
	content, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(content, make([]byte, 20)) {
		t.Skip("this git writes the checksum all the same")
	}
	if got, want := porcelain(table(t, runStatus, req(t, dir, nil))), changedByGit(t, dir); got != want || got == "" {
		t.Errorf("the status lists %q, where git lists %q", got, want)
	}

	content[len(content)-1] = 1
	if err := os.WriteFile(at, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := failure(runStatus(context.Background(), req(t, dir, nil))); err == nil || !strings.Contains(err.Error(), "invalid checksum") {
		t.Errorf("with a checksum that is wrong, the status says %v", err)
	}
}

// An index git keeps in two files, or with a directory in place of the files in it, is one
// go-git does not read, "unknown extension". It is said what it is, and how git writes it
// whole, after which it is read.
func TestAnIndexThatIsNotWholeIsNamedAndGitMakesItSo(t *testing.T) {
	for name, c := range map[string]struct{ made, undone []string }{
		"sparse": {[]string{"sparse-checkout", "set", "--sparse-index", "a"}, []string{"sparse-checkout", "reapply", "--no-sparse-index"}},
		"split":  {[]string{"update-index", "--split-index"}, []string{"update-index", "--no-split-index"}},
	} {
		dir := checkoutOfThree(t)
		byGit(t, dir, c.made...)
		for capability, err := range map[string]error{
			"git.status": failure(runStatus(context.Background(), req(t, dir, nil))),
			"git.diff":   failure(runDiff(context.Background(), req(t, dir, nil))),
		} {
			verr, ok := err.(*view.Error)
			if !ok || verr.Message != "reading status: its index is a split or a sparse one, which this reader does not read" ||
				!strings.Contains(verr.Hint, "`git "+strings.Join(c.undone, " ")+"`") {
				t.Errorf("%s, %s: %+v", name, capability, err)
			}
		}
		byGit(t, dir, c.undone...)
		if got, want := porcelain(table(t, runStatus, req(t, dir, nil))), changedByGit(t, dir); got != want || got == "" {
			t.Errorf("%s, written whole: the status lists %q, where git lists %q", name, got, want)
		}
	}
}
