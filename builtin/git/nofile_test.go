package git

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// oneFile is a repository whose one commit has the file a/b.
func oneFile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", "-b", "main", "--template=", ".")
	writeFile(t, dir, "a/b", "one\n")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-qm", "one")
	return dir
}

// commitByHand gives dir a commit of its one of a/b and of a file for each of names, which are
// entries of its root whatever is in them: git writes no such tree itself, and reads it.
func commitByHand(t *testing.T, dir string, names ...string) {
	t.Helper()
	of := func(rev string) string {
		raw, err := hex.DecodeString(strings.TrimSpace(byGit(t, dir, "rev-parse", rev)))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	entries := []string{"40000 a\x00" + of("HEAD:a")}
	for _, name := range names {
		entries = append(entries, "100644 "+name+"\x00"+of("HEAD:a/b"))
	}
	slices.SortFunc(entries, func(a, b string) int {
		_, a, _ = strings.Cut(a, " ")
		_, b, _ = strings.Cut(b, " ")
		return strings.Compare(a, b)
	})
	at := filepath.Join(t.TempDir(), "tree")
	if err := os.WriteFile(at, []byte(strings.Join(entries, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	tree := strings.TrimSpace(byGit(t, dir, "hash-object", "-w", "--literally", "-t", "tree", at))
	byGit(t, dir, "update-ref", "HEAD", strings.TrimSpace(byGit(t, dir, "commit-tree", "-m", "by hand", "-p", "HEAD", tree)))
}

// A name with a slash in it is one entry of a tree, and no path. Read back by its parts, one
// was the name of another file, whose own change was then in neither the status nor the diff.
func TestANameWithASlashInItHidesNoOther(t *testing.T) {
	from := oneFile(t)
	commitByHand(t, from, "a/"+standInStart+"62", "x/"+standInStart+"2e2e/y")
	dir := filepath.Join(t.TempDir(), "clone")
	byGit(t, from, "clone", "-q", "--no-local", from, dir)
	listedAsGit(t, dir)
	writeFile(t, dir, "a/b", "two\n")
	listedAsGit(t, dir)
	if body := text(t, runDiff, mcpReq(t, dir, dir)); !strings.Contains(body, "\n-one\n+two\n") {
		t.Errorf("the change of a/b is not in the diff:\n%s", body)
	}
	// Changed on disk, staged, and taken out of the index, there or not.
	writeFile(t, dir, "x/"+standInStart+"2e2e/y", "two\n")
	listedAsGit(t, dir)
	byGit(t, dir, "add", ".")
	listedAsGit(t, dir)
	byGit(t, dir, "rm", "-q", "--cached", "x/"+standInStart+"2e2e/y")
	listedAsGit(t, dir)
	byGit(t, dir, "rm", "-q", "-f", "a/"+standInStart+"62")
	listedAsGit(t, dir)
	if body := text(t, runDiff, mcpReq(t, dir, dir)); !strings.Contains(body, "--- a/a/"+standInStart+"62\n+++ /dev/null\n") {
		t.Errorf("the file that is gone is not in the diff:\n%s", body)
	}
	body := text(t, runDiff, req(t, dir, map[string]any{"commit": "HEAD"}))
	for _, name := range []string{"a/" + standInStart + "62", "x/" + standInStart + "2e2e/y"} {
		if !strings.Contains(body, "+++ b/"+name+"\n") {
			t.Errorf("the diff of the commit does not have %s:\n%s", name, body)
		}
	}
}

// Where the disk takes .GIT for .git it is the git directory, which git lists nothing of, and
// anywhere else a directory as any other.
func TestTheGitDirectoryIsNotListedByAnotherName(t *testing.T) {
	secret := "Bearer " + strings.Repeat("s", 12)
	config := "http.https://example.com/.extraHeader"
	within := func(t *testing.T) (dir, repo string) {
		dir = oneFile(t)
		byGit(t, dir, "init", "-q", "--template=", "lib")
		return dir, filepath.Join(dir, "lib")
	}
	for name, at := range map[string]func(t *testing.T) (dir, repo string){
		"of the repository": func(t *testing.T) (string, string) { dir := oneFile(t); return dir, dir },
		"of one within":     within,
		"of one within that has a commit": func(t *testing.T) (string, string) {
			dir, lib := within(t)
			byGit(t, lib, "commit", "-q", "--allow-empty", "-m", "one")
			return dir, lib
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir, repo := at(t)
			byGit(t, repo, "config", config, secret)
			if err := os.Rename(filepath.Join(repo, ".git"), filepath.Join(repo, ".GIT")); err != nil {
				t.Fatal(err)
			}
			_, err := os.Stat(filepath.Join(repo, ".git"))
			if err != nil && dir == repo {
				return // It is no repository to anybody.
			}
			listedAsGit(t, dir)
			if body := text(t, runDiff, mcpReq(t, dir, dir)); err == nil && strings.Contains(body, secret) {
				t.Errorf("the diff has the config of the repository:\n%s", body)
			}
		})
	}
}

// An index and a commit are read whatever they name. What is on the disk by the path is not.
func TestAPathThatLeadsOutOfTheWorkingTreeIsNotRead(t *testing.T) {
	const kept = "kept-out-of-it"
	for _, to := range []string{".git/", ".GIT/", ".g\u200cit/", "a/.git/", "../", "a/../", "a//", "./"} {
		top := t.TempDir()
		dir := filepath.Join(top, "r")
		if err := os.CopyFS(dir, os.DirFS(oneFile(t))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".git", "index"), indexOf(2, false, to, 0), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, to), 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, dir, to+"00000000", kept)
		for on, r := range map[string]func() (view.View, error){
			"status, at a terminal": func() (view.View, error) { return runStatus(context.Background(), req(t, dir, nil)) },
			"diff, at a terminal":   func() (view.View, error) { return runDiff(context.Background(), req(t, dir, nil)) },
			"diff, over MCP":        func() (view.View, error) { return runDiff(context.Background(), mcpReq(t, dir, dir)) },
		} {
			if v, err := r(); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("a path that git keeps no file by: %q", to+"00000000")) {
				t.Errorf("%s: the %s is %v, %v; want it refused for the path", to, on, v, err)
			}
		}
	}

	dir := oneFile(t)
	// Whoever asks for it.
	if disk := newWorkingFiles(boundDir{path: dir}); disk.at("a/b") == nil || disk.at(".git/config") != nil {
		t.Errorf("on the disk are a/b, %v, and .git/config, %v; want the first alone", disk.at("a/b"), disk.at(".git/config"))
	}
	commitByHand(t, dir, ".GIT/config", "a/.git/config", "../beside")
	byGit(t, dir, "config", "user.signingKey", kept)
	writeFile(t, filepath.Dir(dir), "beside", kept)
	writeFile(t, dir, "a/.git/config", kept)
	byGit(t, dir, "read-tree", "HEAD~1")
	if body := text(t, runDiff, req(t, dir, nil)); strings.Contains(body, kept) || strings.Count(body, "\ndeleted file mode") != 3 {
		t.Errorf("the diff with a commit of such files is\n%s\nwant each of the 3 deleted", body)
	}
}

// Where the file of the branch HEAD is on holds no commit there is no telling what the last one
// is. Packed refs may still have where the branch was before, and go-git answered with that, or
// that there is no commit yet.
func TestABranchThatHoldsNoCommitIsNotReadAsItWas(t *testing.T) {
	for _, packed := range []bool{true, false} {
		for _, holds := range []string{"", "no commit\n", strings.Repeat("no commit ", 10)} {
			dir := oneFile(t)
			if packed {
				byGit(t, dir, "pack-refs", "--all")
				writeFile(t, dir, "a/b", "two\n")
				byGit(t, dir, "commit", "-qam", "two")
			}
			writeFile(t, dir, ".git/refs/heads/main", holds)
			for name, run := range map[string]func() (view.View, error){
				"status": func() (view.View, error) { return runStatus(context.Background(), req(t, dir, nil)) },
				"diff":   func() (view.View, error) { return runDiff(context.Background(), req(t, dir, nil)) },
				"diff of it": func() (view.View, error) {
					return runDiff(context.Background(), req(t, dir, map[string]any{"commit": "HEAD"}))
				},
				"log": func() (view.View, error) {
					return runLog(context.Background(), req(t, dir, map[string]any{"limit": 5}))
				},
				"blame": func() (view.View, error) {
					return runBlame(context.Background(), req(t, dir, map[string]any{"file": "a/b"}))
				},
			} {
				if v, err := run(); errCode(err) != "git.head.broken" || !strings.Contains(err.Error(), "refs/heads/main") {
					t.Errorf("packed %v, %q: the %s is %v, %v; want it refused for refs/heads/main", packed, holds, name, v, err)
				}
			}
			v, err := runOverview(context.Background(), req(t, dir, nil))
			if err != nil {
				t.Fatal(err)
			}
			pairs := v.(view.KeyValue).Pairs
			if got := pairs[0].Value + "; " + pairs[2].Value; got != "fail — HEAD is broken; main — no commit is written in its file" {
				t.Errorf("packed %v, %q: the overview says %q", packed, holds, got)
			}
		}
	}
}
