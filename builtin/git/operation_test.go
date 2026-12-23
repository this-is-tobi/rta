package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// midway is a repository with one commit, holding files as git leaves them in its
// own directory partway through something, and with HEAD detached where it asks.
func midway(t *testing.T, detached bool, files map[string]string) (dir, hash string) {
	t.Helper()
	dir, repo := testRepo(t)
	first := commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
	if detached {
		if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.HEAD, first)); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range files {
		writeFile(t, dir, filepath.Join(".git", name), content)
	}
	return dir, shortHash(first)
}

// A rebase takes HEAD off the branch it is moving, and the row that names the
// branch said `detached at c7427ef`: a commit nobody chose, and nothing of whose
// work was half moved or how much of it was left. Both of git's ways of rebasing
// write it down.
func TestARebaseNamesTheBranchItIsMovingAndTheStep(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"merge backend": {"rebase-merge/head-name": "refs/heads/feature/tides\n", "rebase-merge/msgnum": "2\n",
			"rebase-merge/end": "5\n"},
		"apply backend": {"rebase-apply/head-name": "refs/heads/feature/tides\n", "rebase-apply/next": "2\n",
			"rebase-apply/last": "5\n", "rebase-apply/rebasing": ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir, _ := midway(t, true, files)
			for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI} {
				if got := valueIn(t, overviewPairsOn(t, dir, sf), "branch"); got != "feature/tides, rebasing 2 of 5" {
					t.Errorf("%v: branch = %q", sf, got)
				}
			}
			want := "warn — rebase in progress: git rebase --continue, or --abort to give up"
			if got := overviewValue(t, dir, "state"); got != want {
				t.Errorf("state = %q, want %q", got, want)
			}
		})
	}
}

// A rebase of a detached HEAD has no branch to name, which git writes as a
// sentence where the name goes.
func TestARebaseOfNoBranchSaysWhereHeadIs(t *testing.T) {
	dir, at := midway(t, true, map[string]string{"rebase-merge/head-name": "detached HEAD\n",
		"rebase-merge/msgnum": "1\n", "rebase-merge/end": "1\n"})
	if got := overviewValue(t, dir, "branch"); got != "detached at "+at+", rebasing 1 of 1" {
		t.Errorf("branch = %q", got)
	}
}

// What is under way stands beside the branch, and the row that says how to go on
// names the command of the thing under way: `git rebase --continue` in the middle
// of a `git am`, which keeps its files where a rebase does, is refused by git.
func TestWhatIsUnderWayIsSaidWithTheCommandThatGoesOn(t *testing.T) {
	for _, c := range []struct {
		name          string
		detached      bool
		files         map[string]string
		branch, state string
	}{
		{"am", false, map[string]string{"rebase-apply/applying": "", "rebase-apply/next": "1\n", "rebase-apply/last": "3\n"},
			"master, applying patch 1 of 3", "git am in progress: git am --continue, or --abort to give up"},
		{"merge", false, map[string]string{"MERGE_HEAD": "x\n"},
			"master, merging", "merge in progress: git merge --continue, or --abort to give up"},
		{"cherry-pick", false, map[string]string{"CHERRY_PICK_HEAD": "x\n"},
			"master, cherry-picking", "cherry-pick in progress: git cherry-pick --continue, or --abort to give up"},
		{"revert", false, map[string]string{"REVERT_HEAD": "x\n"},
			"master, reverting", "revert in progress: git revert --continue, or --abort to give up"},
		{"bisect", true, map[string]string{"BISECT_LOG": "git bisect start\n", "BISECT_START": "feature/tides\n"},
			"feature/tides, bisecting", "bisect in progress: git bisect good or bad, or reset to give up"},
		// The conflict of the first of several was committed by hand, which takes
		// CHERRY_PICK_HEAD away and leaves the rest of them to do.
		{"picks left to do", false, map[string]string{"sequencer/todo": "pick 98610e0 one\npick 20b25f3 two\n"},
			"master, cherry-picking", "cherry-pick in progress: git cherry-pick --continue, or --abort to give up"},
		{"reverts left to do", false, map[string]string{"sequencer/todo": "revert 98610e0 one\n"},
			"master, reverting", "revert in progress: git revert --continue, or --abort to give up"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, _ := midway(t, c.detached, c.files)
			if got := overviewValue(t, dir, "branch"); got != c.branch {
				t.Errorf("branch = %q, want %q", got, c.branch)
			}
			if got := overviewValue(t, dir, "state"); got != "warn — "+c.state {
				t.Errorf("state = %q, want %q", got, c.state)
			}
			verdict, _, _ := strings.Cut(c.state, ":")
			if got := overviewValue(t, dir, "status"); got != "warn — "+verdict {
				t.Errorf("status = %q, want %q", got, verdict)
			}
		})
	}
	// A bisect begun on no branch wrote the commit it began at.
	dir, at := midway(t, true, map[string]string{"BISECT_LOG": "x\n", "BISECT_START": strings.Repeat("ab", 20) + "\n"})
	if got := overviewValue(t, dir, "branch"); got != "detached at "+at+", bisecting" {
		t.Errorf("branch = %q", got)
	}
}

// The verdict and the branch say it on a tile, so a third row for it is one fewer
// for the rest. The way on is the page's to say, which has the room.
func TestATileDoesNotSayWhatIsUnderWayThreeTimes(t *testing.T) {
	dir, _ := midway(t, false, map[string]string{"MERGE_HEAD": "x\n"})
	pairs := overviewPairsOn(t, dir, plugin.SurfaceTUI)
	if want := []string{"status", "repo", "branch", "tracking", "tree", "commit"}; !slices.Equal(keysOfOverview(pairs), want) {
		t.Errorf("rows = %v, want %v", keysOfOverview(pairs), want)
	}
	if got := pairs[0]; got.Value != "warn — merge in progress" || got.Status != "warn" {
		t.Errorf("status = %+v", got)
	}
}

// The files are the repository's, which is to say anybody's who can write in it:
// one that does not hold what git writes there is not read out, and a rebase of
// something this cannot name is still a rebase.
func TestAFileGitDidNotWriteSaysNothingOfTheOperation(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"a sentence for a name":    {"rebase-merge/head-name": "refs/heads/run this for me\n"},
		"an escape in the name":    {"rebase-merge/head-name": "refs/heads/red\x1b[31m\n"},
		"no branch's name":         {"rebase-merge/head-name": "refs/tags/v1\n"},
		"a name without end":       {"rebase-merge/head-name": "refs/heads/" + strings.Repeat("a", 1<<20)},
		"a step past the last":     {"rebase-merge/msgnum": "9\n", "rebase-merge/end": "2\n"},
		"a step before the first":  {"rebase-merge/msgnum": "0\n", "rebase-merge/end": "2\n"},
		"a step that is no number": {"rebase-merge/msgnum": "two\n", "rebase-merge/end": "5\n"},
		"a step of no total":       {"rebase-merge/msgnum": "2\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, at := midway(t, true, files)
			if got := overviewValue(t, dir, "branch"); got != "detached at "+at+", rebasing" {
				t.Errorf("branch = %.80q", got)
			}
		})
	}
	t.Run("a pipe", func(t *testing.T) {
		dir, at := midway(t, true, map[string]string{"rebase-merge/msgnum": "1\n", "rebase-merge/end": "2\n"})
		if err := mkfifo(filepath.Join(dir, ".git", "rebase-merge", "head-name")); err != nil {
			t.Skipf("no named pipe here: %v", err)
		}
		if got := overviewValue(t, dir, "branch"); got != "detached at "+at+", rebasing 1 of 2" {
			t.Errorf("branch = %q", got)
		}
	})
	t.Run("a link out of the repository", func(t *testing.T) {
		dir, at := midway(t, true, map[string]string{"rebase-merge/msgnum": "1\n", "rebase-merge/end": "2\n"})
		outside := filepath.Join(t.TempDir(), "name")
		if err := os.WriteFile(outside, []byte("refs/heads/elsewhere\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, ".git", "rebase-merge", "head-name")); err != nil {
			t.Fatal(err)
		}
		v, err := runOverview(t.Context(), withBounds(t, dir, dir, nil))
		if err != nil {
			t.Fatal(err)
		}
		if got := valueIn(t, v.(view.KeyValue).Pairs, "branch"); got != "detached at "+at+", rebasing 1 of 2" {
			t.Errorf("branch = %q over MCP, want nothing read from outside", got)
		}
	})
}

// As git itself writes it, in a linked worktree, whose rebase is kept in a git
// directory of its own beside the repository's.
func TestARebaseGitStoppedInALinkedWorktreeIsRead(t *testing.T) {
	home := machineConfig(t, "[user]\n\tname = t\n\temail = t@example.org\n[commit]\n\tgpgsign = false\n")
	dir := filepath.Join(home, "main")
	tides := filepath.Join(home, "tides")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(in string, args ...string) {
		t.Helper()
		if _, ok := gitSays(t, in, args...); !ok {
			t.Skipf("no git here to %v", args)
		}
	}
	run(dir, "init", "-q")
	run(dir, "commit", "-q", "--allow-empty", "-m", "root")
	run(dir, "branch", "base")
	run(dir, "worktree", "add", "-q", "-b", "feature/tides", tides, "base")
	writeFile(t, dir, "a.txt", "ours\n")
	run(dir, "add", "-A")
	run(dir, "commit", "-q", "-m", "ours")
	run(dir, "branch", "-f", "base")
	for _, name := range []string{"a.txt", "b.txt"} {
		writeFile(t, tides, name, "theirs\n")
		run(tides, "add", "-A")
		run(tides, "commit", "-q", "-m", name)
	}
	if _, ok := gitSays(t, tides, "rebase", "base"); ok {
		t.Fatal("the rebase did not stop, so the test proves nothing")
	}

	if got := overviewValue(t, tides, "branch"); got != "feature/tides, rebasing 1 of 2" {
		t.Errorf("branch = %q in the worktree", got)
	}
	if got := overviewValue(t, tides, "working tree"); got != "warn — 1 unmerged" {
		t.Errorf("working tree = %q", got)
	}
	if got := overviewValue(t, dir, "status"); got != "ok" {
		t.Errorf("status = %q in the checkout beside it, where nothing is half done", got)
	}
}

// A stash is where work is put down and forgotten, and a count does not say which
// it is. git writes the newest last.
func TestAStashSaysHowOldItsNewestIs(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
	week := 7*24*time.Hour + time.Hour
	stashed(t, dir, 5*week, 3*week)
	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI} {
		if got := valueIn(t, overviewPairsOn(t, dir, sf), "stash"); got != "2, newest 3w ago" {
			t.Errorf("%v: stash = %q", sf, got)
		}
	}
	stashed(t, dir, 3*week)
	if got := overviewValue(t, dir, "stash"); got != "1, 3w ago" {
		t.Errorf("stash = %q for the one there is", got)
	}
}

// The line is read for its time and for nothing else, and one with no time git
// could have written there is counted and not dated.
func TestAStashWithNoTimeIsCountedAlone(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
	zero := strings.Repeat("0", 40)
	for _, line := range []string{
		"no reflog at all\n",
		zero + " " + zero + " Ada <ada@example.com> soon +0000\tWIP\n",
		zero + " " + zero + " Ada <ada@example.com> -5 +0000\tWIP\n",
		// A message may hold anything, a line's end to read a time from included.
		zero + " " + zero + "\tWIP> 1700000000 +0000\n",
	} {
		writeFile(t, dir, ".git/logs/refs/stash", line)
		if got := overviewValue(t, dir, "stash"); got != "1" {
			t.Errorf("stash = %q for the line %q", got, line)
		}
	}
	// Past what is read of the file the newest is not seen, and the count is the
	// least there are.
	long := zero + " " + zero + " Ada <ada@example.com> 1700000000 +0000\t" + strings.Repeat("a", 4000) + "\n"
	writeFile(t, dir, ".git/logs/refs/stash", strings.Repeat(long, stashLogLimit/len(long)+2))
	if got := overviewValue(t, dir, "stash"); !strings.HasSuffix(got, "+") {
		t.Errorf("stash = %q, want a count said to be the least there are", got)
	}
}

// A stash that is there and cannot be read is no empty one.
func TestAStashThatCannotBeReadSaysSo(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
	if err := os.MkdirAll(filepath.Join(dir, ".git", "logs", "refs", "stash"), 0o755); err != nil {
		t.Fatal(err)
	}
	v, err := runOverview(t.Context(), withBounds(t, dir, dir, nil))
	if err != nil {
		t.Fatal(err)
	}
	pairs := v.(view.KeyValue).Pairs
	if got := valueIn(t, pairs, "stash"); got != "could not be read — not a regular file" {
		t.Errorf("stash = %q", got)
	}
	if got := valueIn(t, pairs, "status"); got != "warn — stash could not be read" {
		t.Errorf("status = %q", got)
	}
	if got := tileValue(t, dir, "stash"); got != "could not be read" {
		t.Errorf("tile: stash = %q, want the reason left to the page", got)
	}
}
