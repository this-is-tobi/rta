package git

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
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

// go-git reads a directory whose tree is lost as the end of the one it is in, so the
// diff of a commit left out what changed there and in every file sorted after it, and
// said nothing. git fails on one that changed, and does not look at one that did not.
func TestACommitsDiffNamesADirectoryTheRepositoryHasLost(t *testing.T) {
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	files := []string{"a.txt", "sub/b.txt", "sub/deep/c.txt", "sub/z.txt", "z.txt"}
	write := func(content string, names ...string) {
		for _, f := range names {
			writeFile(t, dir, f, content+f+"\n")
		}
		byGit(t, dir, "add", ".")
		byGit(t, dir, "commit", "-qm", "next")
	}
	write("one ", append(files, "same/s.txt")...)
	write("two ", append(files, "added/n.txt")...)
	for name, c := range map[string]struct {
		lost    []string
		file    string
		said    []string // of the object lost first
		without []string
	}{
		"in the commit":         {lost: []string{"HEAD:sub/deep"}, said: []string{"sub/deep/ not compared: what HEAD has in it"}, without: []string{"sub/deep/c.txt"}},
		"in its parent":         {lost: []string{"HEAD~1:sub/deep"}, said: []string{"sub/deep/ not compared: what HEAD~1 has in it"}, without: []string{"sub/deep/c.txt"}},
		"in both":               {lost: []string{"HEAD:sub/deep", "HEAD~1:sub/deep"}, said: []string{"sub/deep/ not compared: what HEAD has in it"}, without: []string{"sub/deep/c.txt"}},
		"with one in it":        {lost: []string{"HEAD:sub"}, said: []string{"sub/ not compared: what HEAD has in it"}, without: []string{"sub/b.txt", "sub/deep/c.txt", "sub/z.txt"}},
		"added":                 {lost: []string{"HEAD:added"}, said: []string{"added/ not compared: what HEAD has in it"}, without: []string{"added/n.txt"}},
		"unchanged":             {lost: []string{"HEAD:same"}},
		"the file is in it":     {lost: []string{"HEAD:sub/deep"}, file: "sub/deep/c.txt", said: []string{"sub/deep/ not compared: what HEAD has in it"}, without: append(files, "added/n.txt")},
		"it is in the file":     {lost: []string{"HEAD:sub/deep"}, file: "sub", said: []string{"sub/deep/ not compared: what HEAD has in it"}, without: []string{"a.txt", "added/n.txt", "sub/deep/c.txt", "z.txt"}},
		"the file is elsewhere": {lost: []string{"HEAD:sub/deep"}, file: "z.txt", without: []string{"a.txt", "added/n.txt", "sub/b.txt", "sub/deep/c.txt", "sub/z.txt"}},
	} {
		t.Run(name, func(t *testing.T) {
			was := dir
			dir := filepath.Join(t.TempDir(), "copy")
			if err := os.CopyFS(dir, os.DirFS(was)); err != nil {
				t.Fatal(err)
			}
			object := ""
			for i := range c.lost {
				object = loses(t, dir, c.lost[len(c.lost)-1-i])
			}
			values := map[string]any{"commit": "HEAD"}
			if c.file != "" {
				values["file"] = filepath.Join(dir, filepath.FromSlash(c.file))
			}
			body := text(t, runDiff, req(t, dir, values))
			tail := ""
			for _, said := range c.said {
				for _, commit := range []string{"HEAD~1", "HEAD"} {
					said = strings.Replace(said, commit, strings.TrimSpace(byGit(t, dir, "rev-parse", "--short=7", commit)), 1)
				}
				tail += said + ", object " + object + ", is missing from this repository\n"
			}
			if tail != "" {
				tail += lostWayOut + "\n"
			}
			if !strings.HasSuffix(body, tail) || strings.Count(body, "missing from") != len(c.said) {
				t.Errorf("the diff does not end with\n%sand say it once:\n%s", tail, body)
			}
			for _, f := range append(files, "added/n.txt") {
				if shown := strings.Contains(body, " b/"+f+"\n"); shown == slices.Contains(c.without, f) {
					t.Errorf("%s is shown: %v, in\n%s", f, shown, body)
				}
			}
		})
	}
}

// A directory that is lost is named, and one whose name would write to a terminal is
// not: go-git refuses to look for a directory of that name before it is known to be lost.
func TestACommitsDiffDoesNotPrintTheNameOfALostDirectoryRaw(t *testing.T) {
	dir := editedSinceHEAD(t)
	writeFile(t, dir, "one\x1b[31m/a.txt", "one\n")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "two")
	loses(t, dir, "HEAD:one\x1b[31m")
	v, err := runDiff(context.Background(), req(t, dir, map[string]any{"commit": "HEAD"}))
	if err == nil || strings.Contains(err.Error(), "\x1b") {
		t.Errorf("%q and %q, want a refusal without the name", v, err)
	}
}

// A tree written by hand may hold the very entry a lost one is given in its place, and
// has lost nothing.
func TestACommitsDiffDoesNotTakeAFileForALostDirectory(t *testing.T) {
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	writeFile(t, dir, "a.txt", "one\n")
	byGit(t, dir, "add", ".")
	blob, err := hex.DecodeString(strings.TrimSpace(byGit(t, dir, "rev-parse", ":a.txt")))
	if err != nil {
		t.Fatal(err)
	}
	tree := ""
	for _, holds := range []string{"100644 " + lostMark, "40000 sub"} {
		writeFile(t, dir, ".git/planted", holds+"\x00"+string(blob))
		tree = strings.TrimSpace(byGit(t, dir, "hash-object", "-w", "--literally", "-t", "tree", ".git/planted"))
		if blob, err = hex.DecodeString(tree); err != nil {
			t.Fatal(err)
		}
	}
	byGit(t, dir, "update-ref", "HEAD", strings.TrimSpace(byGit(t, dir, "commit-tree", "-m", "one", tree)))
	if body := text(t, runDiff, req(t, dir, map[string]any{"commit": "HEAD"})); !strings.HasSuffix(body, "\n+one\n") {
		t.Errorf("the file is not shown as one that was added:\n%s", body)
	}
}

// Of a commit whose own tree is lost there is nothing to tell, nor of one whose
// parent's is: every file would be one it added.
func TestACommitWhoseTreeIsLostIsNotDiffed(t *testing.T) {
	for _, commit := range []string{"HEAD", "HEAD~1"} {
		dir := editedSinceHEAD(t)
		byGit(t, dir, "commit", "-qam", "two")
		want := "reading HEAD: the tree of " + strings.TrimSpace(byGit(t, dir, "rev-parse", "--short=7", commit)) +
			", object " + loses(t, dir, commit+"^{tree}") + ", is missing from this repository"
		_, err := runDiff(context.Background(), req(t, dir, map[string]any{"commit": "HEAD"}))
		if verr, ok := err.(*view.Error); !ok || verr.Code != "git.diff.failed" || verr.Message != want || verr.Hint != lostWayOut {
			t.Errorf("%v, want git.diff.failed:\n%s", err, want)
		}
	}
}

// A blame needs every version of its file down to the one that wrote its last line. One
// the repository has lost was "file not found", with the advice to track a file that
// is tracked, and a directory lost on the way was read as one without the file, so
// that its lines were blamed on the commit after it. git names the object of the
// first and gives up, and so does this of each.
func TestABlameNamesTheVersionTheRepositoryHasLost(t *testing.T) {
	for rev, said := range map[string]string{
		"HEAD:sub/a.txt":     "its version in HEAD, object %s,",
		"HEAD~1:sub/a.txt":   "its version in HEAD~1, object %s,",
		"HEAD:sub":           "the directory sub in HEAD, object %s,",
		"HEAD~1:sub":         "the directory sub in HEAD~1, object %s,",
		"HEAD~1^{tree}":      "the tree of HEAD~1, object %s,",
		"HEAD~2:old/dir":     "a directory compared to find what it was renamed from, object %s,",
		"HEAD~2:old/dir/was": "a file compared to find what it was renamed from",
	} {
		t.Run(rev, func(t *testing.T) {
			dir := t.TempDir()
			byGit(t, dir, "init", "-q", ".")
			writeFile(t, dir, "old/dir/was", "one\ntwo\nthree\nfour\n")
			byGit(t, dir, "add", ".")
			byGit(t, dir, "commit", "-qm", "one")
			byGit(t, dir, "rm", "-q", "old/dir/was")
			for _, content := range []string{"one\ntwo\nthree\n4\n", "one\ntwo\n3\n4\n"} {
				writeFile(t, dir, "sub/a.txt", content)
				byGit(t, dir, "add", ".")
				byGit(t, dir, "commit", "-qm", "next")
			}
			for _, commit := range []string{"HEAD~1", "HEAD"} {
				said = strings.Replace(said, commit, strings.TrimSpace(byGit(t, dir, "rev-parse", "--short=7", commit)), 1)
			}
			said = strings.Replace(said, "%s", loses(t, dir, rev), 1)

			_, err := runBlame(context.Background(), req(t, dir, map[string]any{"file": filepath.Join(dir, "sub", "a.txt")}))
			verr, ok := err.(*view.Error)
			if want := "sub/a.txt: " + said + " is missing from this repository"; !ok || verr.Code != "git.blame.failed" || verr.Message != want {
				t.Fatalf("%v, want git.blame.failed:\n%s", err, want)
			}
			if verr.Hint != lostWayOut || verr.Input != "" {
				t.Errorf("hint %q on input %q, want what can be done, on none", verr.Hint, verr.Input)
			}
		})
	}
}

// A name that was a file, or a submodule, before it was a directory is no directory
// that is lost: a file in it is new there, as git has it.
func TestABlameOfAFileWhereSomethingElseWasIsGits(t *testing.T) {
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	writeFile(t, dir, "file", "unlike\n")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	at := strings.TrimSpace(byGit(t, dir, "rev-parse", "HEAD"))
	byGit(t, dir, "update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("3", 40)+",module")
	byGit(t, dir, "commit", "-qm", "two")
	byGit(t, dir, "rm", "-q", "--cached", "file", "module")
	if err := os.Remove(filepath.Join(dir, "file")); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"file/a.txt", "module/a.txt"} {
		writeFile(t, dir, f, "one\ntwo\n")
	}
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "three")
	for _, f := range []string{"file/a.txt", "module/a.txt"} {
		tbl := table(t, runBlame, req(t, dir, map[string]any{"file": filepath.Join(dir, f)}))
		want := strings.TrimSpace(byGit(t, dir, "rev-parse", "--short=7", "HEAD"))
		if got := hashesOf(tbl); len(got) != 2 || got[0] != want || got[1] != want || want == at[:7] {
			t.Errorf("%s is blamed on %v, want %s for both lines", f, got, want)
		}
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
