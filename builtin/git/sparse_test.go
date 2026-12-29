package git

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// sparse has git write the index of the repository at dir with one entry for each directory
// but a.
func sparse(t *testing.T, dir string) {
	t.Helper()
	byGit(t, dir, "sparse-checkout", "set", "--cone", "--sparse-index", "a")
	stillSparse(t, dir)
}

// stillSparse fails the test where the index of the repository at dir has the files of b.
func stillSparse(t *testing.T, dir string) {
	t.Helper()
	if listed := byGit(t, dir, "ls-files", "--sparse"); !strings.Contains(listed, "b/\n") {
		t.Fatalf("git writes no sparse index here:\n%s", listed)
	}
}

// An index with a directory in place of the files in it was refused. Read in either version
// of one, with changes where git has the files on disk and where it left them out, and with
// the marks that are read beside the entries.
func TestASparseIndexIsReadAsGitReadsIt(t *testing.T) {
	for _, version := range []string{"2", "4"} {
		dir := checkoutOfThree(t)
		for _, f := range []string{"a/marked.txt", "b/deep/run.sh", "c/f.txt", "c/link"} {
			writeFile(t, dir, f, f+"\n")
		}
		if err := os.Chmod(filepath.Join(dir, "b/deep/run.sh"), 0o755); err != nil { //nolint:gosec // the mode is what is compared
			t.Fatal(err)
		}
		byGit(t, dir, "add", ".")
		byGit(t, dir, "commit", "-qm", "two")
		byGit(t, dir, "update-index", "--index-version", version)
		sparse(t, dir)
		if got := porcelain(table(t, runStatus, req(t, dir, nil))); got != "" {
			t.Errorf("version %s: the status of a clean one is\n%s", version, got)
		}
		asGit(t, dir)

		byGit(t, dir, "update-index", "--assume-unchanged", "a/marked.txt", "top.txt")
		for _, f := range []string{"a/f.txt", "a/marked.txt", "top.txt"} {
			writeFile(t, dir, f, "an edit\n")
		}
		stillSparse(t, dir)
		asGit(t, dir)
		byGit(t, dir, "add", "a/f.txt")
		writeFile(t, dir, "a/new.txt", "new\n")
		listedAsGit(t, dir)
		// Where git left out what it tracks.
		writeFile(t, dir, "b/f.txt", "written where it was left out\n")
		writeFile(t, dir, "c/new.txt", "new\n")
		listedAsGit(t, dir)
		byGit(t, dir, "rm", "-q", "--cached", "--sparse", "b/deep/run.sh")
		listedAsGit(t, dir)
	}
}

// inFullOf is what is read of an index of the last commit of the repository at dir, whose
// folder a is one entry.
func inFullOf(t *testing.T, dir string) ([]*index.Entry, error) {
	t.Helper()
	repo, done, verr := openRepo(context.Background(), req(t, dir, nil))
	if verr != nil {
		t.Fatal(verr)
	}
	defer done()
	store, _ := storageOf(repo)
	a := plumbing.NewHash(strings.TrimSpace(byGit(t, dir, "rev-parse", "HEAD:a")))
	return store.inFull([]*index.Entry{{Name: "a/", Mode: filemode.Dir, Hash: a}, {Name: "g", Mode: filemode.Regular}})
}

// go-git reads no further than the mark of a sparse index, so what is after it is looked at
// here: the checksum, and the marks that this does not know.
func TestASparseIndexThatIsDamagedIsNotRead(t *testing.T) {
	dir := checkoutOfThree(t)
	sparse(t, dir)
	at := filepath.Join(dir, ".git", "index")
	content, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	mark := strings.LastIndex(string(content), "sdir\x00\x00\x00\x00")
	if mark < 0 {
		t.Fatal("the index has no mark of a sparse one")
	}
	noChecksum := make([]byte, 20)
	with := func(end []byte, marks ...byte) []byte {
		return append(append(append([]byte{}, content[:mark]...), marks...), end...)
	}
	tooLong := binary.BigEndian.AppendUint32([]byte("sdir"), 1<<20)
	for name, c := range map[string]struct {
		content []byte
		says    string
	}{
		"as git writes it":            {content, ""},
		"with no checksum":            {with(noChecksum, []byte("sdir\x00\x00\x00\x00")...), ""},
		"with another checksum":       {with(content[:20], []byte("sdir\x00\x00\x00\x00")...), "invalid checksum"},
		"cut short in its mark":       {with(noChecksum, tooLong...), "malformed"},
		"in two files as well":        {with(noChecksum, []byte("sdir\x00\x00\x00\x00link\x00\x00\x00\x00")...), "a split one"},
		"with something to pass over": {with(noChecksum, []byte("sdir\x00\x00\x00\x00XTRA\x00\x00\x00\x01x")...), ""},
	} {
		if err := os.WriteFile(at, c.content, 0o600); err != nil {
			t.Fatal(err)
		}
		v, err := runStatus(context.Background(), req(t, dir, nil))
		if c.says != "" {
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%s: the status says %v, want %q", name, err, c.says)
			}
		} else if err != nil || porcelain(v.(view.Table)) != " M a/f.txt\n" {
			t.Errorf("%s: %+v, %v", name, v, err)
		}
	}
}

// One entry of a sparse index is as many files as its tree says, which is a few kilobytes
// for any number of them.
func TestASparseIndexOfMoreFilesThanAnyRealOneIsNotRead(t *testing.T) {
	was := maxTreeEntries
	t.Cleanup(func() { maxTreeEntries = was })
	maxTreeEntries = 200
	for name, c := range map[string]struct {
		dir     string
		refused bool
	}{
		"few files":        {repeated(t, 10, ""), false},
		"many files":       {repeated(t, 20, ""), true},
		"long names":       {repeated(t, 10, strings.Repeat("n", 500)), true},
		"many directories": {deep(t, 120), true},
	} {
		entries, err := inFullOf(t, c.dir)
		if refused, err := describesTooMuch(nil, err); err != nil || refused != c.refused {
			t.Errorf("a directory of %s is refused: %v, %v; want %v", name, refused, err, c.refused)
		}
		if !c.refused && len(entries) != 101 {
			t.Errorf("a directory of %s is %d entries, want its hundred files and the one beside it", name, len(entries))
		}
	}
}

// What a partial clone left with its remote, and what a repository lost, is said to be that.
// git reads the directory too, and fetches it or fails.
func TestASparseIndexWhoseTreeIsMissingSaysSo(t *testing.T) {
	dir := checkoutOfThree(t)
	sparse(t, dir)
	lost := loses(t, dir, "HEAD:b")
	for _, wayOut := range []string{lostWayOut, fetchedFromOrigin} {
		if wayOut == fetchedFromOrigin {
			byGit(t, dir, "config", "remote.origin.promisor", "true")
		}
		want := "reading status: what the index has in b/, object " + lost + ", is missing from this repository\n" + wayOut
		for name, run := range map[string]plugin.Handler{"git.status": runStatus, "git.diff": runDiff} {
			if said := saidOf(run(context.Background(), req(t, dir, nil))); said != want {
				t.Errorf("%s says\n%s\nwant\n%s", name, said, want)
			}
		}
	}
}
