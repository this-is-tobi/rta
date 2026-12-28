package git

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// byGit is what git itself prints for args in dir, told to refresh nothing as
// it reads: a status that rewrote the index would answer the next one from it.
// It skips the test where there is no git, and fails it where git fails.
func byGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git to compare with")
	}
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	if err != nil {
		var why []byte
		if exit, ok := err.(*exec.ExitError); ok {
			why = exit.Stderr
		}
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, why)
	}
	return string(out)
}

// cloneOfDepth is a clone git made of the newest depth commits of the
// repository at src.
func cloneOfDepth(t *testing.T, src string, depth int) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "clone")
	byGit(t, t.TempDir(), "clone", "-q", "--depth", fmt.Sprint(depth), "file://"+src, dir)
	return dir
}

// logged is a log's rows as `git log --abbrev=7 --format='%h %s'` prints them.
func logged(tbl view.Table) string {
	var b strings.Builder
	for _, row := range tbl.Rows {
		fmt.Fprintf(&b, "%s %s\n", row[0], row[3])
	}
	return b.String()
}

func logOf(t *testing.T, dir string, values map[string]any) view.Table {
	t.Helper()
	if values["limit"] == nil {
		values["limit"] = defaultLogLimit
	}
	return table(t, runLog, req(t, dir, values))
}

// git.log failed whole in every shallow clone, "object not found", where git
// prints the commits it holds. It lists them, says no total, which would say
// that they are all there are, and says why.
func TestALogOfAShallowCloneIsTheCommitsItHolds(t *testing.T) {
	src, repo := testRepo(t)
	for i := range 5 {
		commitFile(t, repo, src, "a.txt", fmt.Sprintf("v%d\n", i), fmt.Sprintf("commit %d", i))
	}
	for _, depth := range []int{1, 3} {
		dir := cloneOfDepth(t, src, depth)
		tbl := logOf(t, dir, map[string]any{})
		if got, want := logged(tbl), byGit(t, dir, "log", "--abbrev=7", "--format=%h %s"); got != want {
			t.Errorf("depth %d: the log is\n%swhere git's is\n%s", depth, got, want)
		}
		if tbl.Total != 0 || len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != "git.log.shallow" {
			t.Errorf("depth %d: total %d, warnings %+v, want no total and that the clone is shallow", depth, tbl.Total, tbl.Warnings)
		}
		if tbl.More {
			t.Errorf("depth %d: the log says it has more to give, and no limit brings any", depth)
		}
	}

	dir := cloneOfDepth(t, src, 3)
	cut := logOf(t, dir, map[string]any{"limit": 2})
	if !cut.More || len(cut.Warnings) != 1 || cut.Warnings[0].Code != "git.log.older" {
		t.Errorf("a log cut at its limit before the clone ends: more %v, warnings %+v, want git.log.older alone", cut.More, cut.Warnings)
	}
	byGit(t, dir, "fetch", "-q", "--unshallow")
	if whole := logOf(t, dir, map[string]any{}); whole.Total != 5 || len(whole.Warnings) != 0 {
		t.Errorf("once the rest is fetched: total %d, warnings %+v, want the 5 commits and none", whole.Total, whole.Warnings)
	}
}

// Narrowed to a path, the last commit of a shallow clone is the one that added
// it, as git has it, and a path no commit of it touched is not one the history
// never touched.
func TestALogOfOnePathInAShallowCloneIsGits(t *testing.T) {
	src, repo := testRepo(t)
	commitFile(t, repo, src, "old.txt", "v1\n", "adds old.txt")
	commitFile(t, repo, src, "a.txt", "v1\n", "adds a.txt")
	commitFile(t, repo, src, "a.txt", "v2\n", "changes a.txt")
	dir := cloneOfDepth(t, src, 2)
	for _, file := range []string{"a.txt", "old.txt"} {
		got := logged(logOf(t, dir, map[string]any{"file": filepath.Join(dir, file)}))
		if want := byGit(t, dir, "log", "--abbrev=7", "--format=%h %s", "--", file); got != want {
			t.Errorf("%s: the log is\n%swhere git's is\n%s", file, got, want)
		}
	}
	writeFile(t, dir, "new.txt", "x\n")
	tbl := logOf(t, dir, map[string]any{"file": filepath.Join(dir, "new.txt")})
	if len(tbl.Rows) != 0 || tbl.Empty != "no commit this shallow clone holds touched new.txt" {
		t.Errorf("a path no commit here touched: %d rows, %q", len(tbl.Rows), tbl.Empty)
	}
}

// endsAt writes the shallow list of the repository at dir.
func endsAt(t *testing.T, dir string, commits ...plumbing.Hash) {
	t.Helper()
	var b strings.Builder
	for _, h := range commits {
		b.WriteString(h.String() + "\n")
	}
	writeFile(t, dir, ".git/shallow", b.String())
}

func checkedOutAt(t *testing.T, repo *git.Repository, h plumbing.Hash) {
	t.Helper()
	if err := repo.Storer.SetReference(plumbing.NewHashReference("refs/heads/master", h)); err != nil {
		t.Fatal(err)
	}
}

// The history ends where the shallow list says and nowhere else: a parent
// missing from a commit it does not name is an object this repository lost, and
// a parent that is there, behind a commit it does name, is not followed. A
// commit reached past that one by another line is still listed.
func TestAHistoryEndsWhereTheShallowListSaysAndNowhereElse(t *testing.T) {
	never := plumbing.NewHash("3333333333333333333333333333333333333333")
	dir, repo := testRepo(t)
	lost := commitAt(t, repo, "its parent is lost", 0, never)
	checkedOutAt(t, repo, commitAt(t, repo, "newest", 60, lost))
	if _, err := runLog(context.Background(), req(t, dir, map[string]any{"limit": 20})); errCode(err) != "git.log.failed" {
		t.Errorf("a parent missing and not listed: %v, want git.log.failed", err)
	}
	if _, err := runDiff(context.Background(), req(t, dir, map[string]any{"commit": lost.String()})); errCode(err) != "git.diff.failed" {
		t.Errorf("the diff of a commit whose parent is lost: %v, want git.diff.failed", err)
	}
	endsAt(t, dir, lost)
	if got := logOf(t, dir, map[string]any{}); len(got.Rows) != 2 {
		t.Errorf("once it is listed: %d commits, want the 2 that are here", len(got.Rows))
	}

	root := commitAt(t, repo, "root", 0)
	middle := commitAt(t, repo, "middle", 60, root)
	checkedOutAt(t, repo, commitAt(t, repo, "newest", 120, middle))
	endsAt(t, dir, middle)
	if got := logged(logOf(t, dir, map[string]any{})); strings.Contains(got, "root") || !strings.Contains(got, "middle") {
		t.Errorf("a history that ends at middle, whose parent is here:\n%s", got)
	}

	other := commitAt(t, repo, "other", 90, root)
	checkedOutAt(t, repo, commitAt(t, repo, "merge", 150, middle, other))
	if got := logged(logOf(t, dir, map[string]any{})); !strings.Contains(got, "root") {
		t.Errorf("root is not listed, and the line through other reaches it:\n%s", got)
	}
}

// The commits offered for a revision are read as the log is.
func TestCommitsAreSuggestedInAShallowClone(t *testing.T) {
	dir, repo := testRepo(t)
	last := commitAt(t, repo, "the last one here", 0, plumbing.NewHash("3333333333333333333333333333333333333333"))
	checkedOutAt(t, repo, last)
	endsAt(t, dir, last)
	want := shortHash(last) + "\tthe last one here"
	if got := suggestCommits(context.Background(), req(t, dir, nil)); len(got) != 1 || got[0] != want {
		t.Errorf("suggested %q, want %q", got, want)
	}
}

// git shows the commit a shallow clone ends at as adding every file it holds,
// and the diff says that this is why. One that has its parent here is diffed
// against it, the last commit or not.
func TestTheLastCommitOfAShallowCloneIsDiffedAsGitShowsIt(t *testing.T) {
	src, repo := testRepo(t)
	commitFile(t, repo, src, "a.txt", "v1\n", "adds a.txt")
	commitFile(t, repo, src, "b.txt", "v1\n", "adds b.txt")
	commitFile(t, repo, src, "a.txt", "v2\n", "changes a.txt")
	dir := cloneOfDepth(t, src, 2)
	const said = "is where this shallow clone's history ends"
	for spec, last := range map[string]bool{"HEAD": false, "HEAD~1": true} {
		body := text(t, runDiff, req(t, dir, map[string]any{"commit": spec}))
		for _, line := range strings.Split(strings.TrimSpace(byGit(t, dir, "show", "--format=", "--numstat", spec)), "\n") {
			if name := strings.Fields(line)[2]; !strings.Contains(body, "diff --git a/"+name+" b/"+name+"\n") {
				t.Errorf("%s: git shows a change to %s, and the diff does not:\n%s", spec, name, body)
			}
		}
		if got := strings.Count(body, "new file mode"); last && got != 2 || !last && got != 0 {
			t.Errorf("%s: %d files added:\n%s", spec, got, body)
		}
		if strings.Contains(body, said) != last {
			t.Errorf("%s: says that the history ends there: %v, want %v\n%s", spec, !last, last, body)
		}
	}
}

// A shallow list past the bound its like are held to is not read.
func TestAShallowListPastItsBoundIsRefused(t *testing.T) {
	dir, repo := testRepo(t)
	endsAt(t, dir, commitFile(t, repo, dir, "a.txt", "v1\n", "initial"))
	grow(t, filepath.Join(dir, ".git", "shallow"), maxPackedRefsBytes+1)
	if _, err := runLog(context.Background(), req(t, dir, map[string]any{"limit": 20})); err == nil ||
		!strings.Contains(err.Error(), "larger than") {
		t.Errorf("a shallow list past its bound: %v", err)
	}
}
