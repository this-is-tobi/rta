package git

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// loses takes the object rev names out of the repository at dir, where nothing is
// packed, and gives its hash.
func loses(t *testing.T, dir, rev string) string {
	t.Helper()
	h := strings.TrimSpace(byGit(t, dir, "rev-parse", rev))
	if err := os.Remove(filepath.Join(dir, ".git", "objects", h[:2], h[2:])); err != nil {
		t.Fatal(err)
	}
	return h
}

// editedSinceHEAD is a repository with three files changed since its one commit, in
// three directories, and one that is not tracked.
func editedSinceHEAD(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	for _, f := range []string{"a.txt", "sub/b.txt", "sub/deep/c.txt", "sub/deep/same.txt"} {
		writeFile(t, dir, f, "in "+f+"\n")
	}
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	for _, f := range []string{"a.txt", "sub/b.txt", "sub/deep/c.txt"} {
		writeFile(t, dir, f, "edited\n")
	}
	writeFile(t, dir, "sub/deep/untracked.txt", "new\n")
	return dir
}

// A file whose content HEAD names and the repository has lost was diffed as one HEAD
// never had, every line of it added, and so was every file of a directory whose tree
// is lost, the unchanged ones among them. Each is named for what it is, once, and
// the files that can be compared still are; git shows none of them.
func TestDiffNamesWhatTheRepositoryHasLostOfHEAD(t *testing.T) {
	for rev, c := range map[string]struct {
		said    string // its %s is the object
		without []string
		with    []string
	}{
		"HEAD:a.txt": {
			said:    "a.txt changed, not diffed: what HEAD has of it, object %s, is missing from this repository\n",
			without: []string{"a.txt"}, with: []string{"sub/b.txt", "sub/deep/c.txt", "sub/deep/untracked.txt"},
		},
		":a.txt": {
			said:    "a.txt changed, not diffed: what was staged of it, object %s, is missing from this repository\n",
			without: []string{"a.txt"}, with: []string{"sub/b.txt", "sub/deep/c.txt", "sub/deep/untracked.txt"},
		},
		"HEAD:sub/deep": {
			said:    "sub/deep/ not compared: what HEAD has in it, object %s, is missing from this repository\n",
			without: []string{"sub/deep/c.txt", "sub/deep/same.txt", "sub/deep/untracked.txt"}, with: []string{"a.txt", "sub/b.txt"},
		},
		"HEAD:sub": {
			said:    "sub/ not compared: what HEAD has in it, object %s, is missing from this repository\n",
			without: []string{"sub/b.txt", "sub/deep/c.txt", "sub/deep/untracked.txt"}, with: []string{"a.txt"},
		},
	} {
		t.Run(rev, func(t *testing.T) {
			dir := editedSinceHEAD(t)
			if strings.HasPrefix(rev, ":") {
				byGit(t, dir, "add", "a.txt")
			}
			object := loses(t, dir, rev)
			body := text(t, runDiff, req(t, dir, nil))
			said := strings.Replace(c.said, "%s", object, 1)
			if strings.Count(body, said) != 1 || strings.Count(body, "missing from") != 1 || !strings.HasSuffix(body, lostWayOut+"\n") {
				t.Errorf("the diff does not say once\n%sand then what can be done:\n%s", said, body)
			}
			for _, f := range c.without {
				if strings.Contains(body, "b/"+f+"\n") {
					t.Errorf("%s is diffed, and HEAD's cannot be read:\n%s", f, body)
				}
			}
			for _, f := range c.with {
				if !strings.Contains(body, "diff --git a/"+f+" b/"+f+"\n") {
					t.Errorf("%s is not diffed, and nothing of it is lost:\n%s", f, body)
				}
			}
		})
	}
}

// A file where HEAD has a directory is a new one, as git shows it: HEAD's entry of
// that name is there, and is no content the repository has lost.
func TestDiffShowsAFileInPlaceOfADirectory(t *testing.T) {
	dir := editedSinceHEAD(t)
	if err := os.RemoveAll(filepath.Join(dir, "sub")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "sub", "a file now\n")
	byGit(t, dir, "add", ".")
	if got, want := unhashed(text(t, runDiff, req(t, dir, nil))), unhashed(byGit(t, dir, "diff", "--no-renames", "HEAD")); got != want {
		t.Errorf("the diff is\n%swhere git's is\n%s", got, want)
	}
}

// A tree written by hand may hold a name that begins with a slash, which git refuses
// to write, and whoever can write in a repository can put one in it. git.diff went
// looking for the directories it is in, and never came to the last.
func TestADiffWhereHEADHasANameThatBeginsWithASlashAnswers(t *testing.T) {
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	writeFile(t, dir, "a.txt", "one\n")
	byGit(t, dir, "add", ".")
	blob, err := hex.DecodeString(strings.TrimSpace(byGit(t, dir, "rev-parse", ":a.txt")))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, ".git/planted", "100644 /b.txt\x00"+string(blob))
	tree := strings.TrimSpace(byGit(t, dir, "hash-object", "-w", "--literally", "-t", "tree", ".git/planted"))
	byGit(t, dir, "update-ref", "HEAD", strings.TrimSpace(byGit(t, dir, "commit-tree", "-m", "one", tree)))

	answered := make(chan error, 1)
	go func() { answered <- failure(runDiff(context.Background(), req(t, dir, nil))) }()
	select {
	case err := <-answered:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(20 * time.Second):
		t.Error("git.diff has not answered")
	}
}

// The common clone that lacks the content of files has lost nothing: git fetches
// each as it is asked for, which is what the refusal says, and nothing is fetched
// to find that out.
func TestAClonesFilteredContentIsNotCalledLost(t *testing.T) {
	src, repo := testRepo(t)
	commitFile(t, repo, src, "a.txt", "one\n", "first")
	commitFile(t, repo, src, "a.txt", "one\ntwo\n", "second")
	byGit(t, src, "config", "uploadpack.allowFilter", "true")
	dir := filepath.Join(t.TempDir(), "clone")
	byGit(t, t.TempDir(), "clone", "-q", "--filter=blob:none", "file://"+src, dir)
	writeFile(t, dir, "a.txt", "one\ntwo\nthree\n")
	lacks := func() string { return byGit(t, dir, "rev-list", "--objects", "--missing=print", "HEAD") }
	before := lacks()
	if !strings.Contains(before, "\n?") {
		t.Fatalf("the clone lacks nothing:\n%s", before)
	}
	for name, answer := range map[string]error{
		"git.diff":  failure(runDiff(context.Background(), req(t, dir, nil))),
		"git.blame": failure(runBlame(context.Background(), req(t, dir, map[string]any{"file": filepath.Join(dir, "a.txt")}))),
	} {
		if errCode(answer) != "git.objects.partial" || !strings.Contains(answer.Error(), "git fetches the objects it lacks") {
			t.Errorf("%s: %v, want git.objects.partial saying who fetches", name, answer)
		}
	}
	if after := lacks(); after != before {
		t.Errorf("objects were fetched to answer:\n%swhere the clone lacked\n%s", after, before)
	}
}

func failure(_ view.View, err error) error { return err }
