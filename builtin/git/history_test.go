package git

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// told is a commit as `git fast-import` is told of it: one process writes a whole
// history, with the dates it is to have.
type told struct {
	name    string // of the branch at it
	when    int64  // in seconds, into a history of its own
	parents []string
	files   map[string]string // what it writes, and removes where it writes nothing
}

// imported is a repository of these commits, a branch at each, on the last of them.
func imported(t *testing.T, commits ...told) string {
	t.Helper()
	dir := t.TempDir()
	byGit(t, dir, "init", "-q", ".")
	var in strings.Builder
	marks := map[string]int{}
	for i, c := range commits {
		marks[c.name] = i + 1
		who := fmt.Sprintf("Ada Lovelace <ada@example.com> %d +0000", 1_700_000_000+c.when)
		fmt.Fprintf(&in, "commit refs/heads/%s\nmark :%d\nauthor %s\ncommitter %s\ndata %d\n%s\n", c.name, i+1, who, who, len(c.name), c.name)
		for j, p := range c.parents {
			fmt.Fprintf(&in, "%s :%d\n", []string{"from", "merge"}[min(j, 1)], marks[p])
		}
		for _, name := range slices.Sorted(maps.Keys(c.files)) {
			if content := c.files[name]; content != "" {
				fmt.Fprintf(&in, "M 100644 inline %s\ndata %d\n%s\n", name, len(content), content)
			} else {
				fmt.Fprintf(&in, "D %s\n", name)
			}
		}
		in.WriteString("\n")
	}
	cmd := exec.Command("git", "-C", dir, "fast-import", "--quiet", "--done")
	cmd.Stdin = strings.NewReader(in.String() + "done\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git fast-import: %v\n%s", err, out)
	}
	onBranch(t, dir, commits[len(commits)-1].name)
	return dir
}

// onBranch puts HEAD on a branch without a checkout, which a log has no use for.
func onBranch(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/"+name+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// manyHistories are n histories side by side, of commits that write one of three files
// or none, with merges, several roots, dates that are the same and, where skewed, parents
// dated after their children. names are those of each.
func manyHistories(r *rand.Rand, n int, skewed bool) (commits []told, names [][]string) {
	files := []string{"a.txt", "d/b.txt", "d/e/c.txt"}
	for h := range n {
		sameSecond := 1 + r.IntN(4)
		var here []string
		for i := range 12 + r.IntN(16) {
			c := told{name: fmt.Sprintf("h%dc%d", h, i), when: int64(i / sameSecond), files: map[string]string{}}
			if skewed && r.IntN(4) == 0 {
				c.when = int64(r.IntN(20))
			}
			for range min(i, []int{0, 1, 1, 1, 1, 1, 2, 2, 2, 3}[r.IntN(10)]) {
				back := 1 + r.IntN(min(i, 4))
				if p := here[i-back]; !slices.Contains(c.parents, p) {
					c.parents = append(c.parents, p)
				}
			}
			// Of a few contents, so that two lines come to the same one, and a merge
			// has what one of its parents has.
			if r.IntN(4) != 0 {
				c.files[files[r.IntN(len(files))]] = []string{"", "one", "two"}[r.IntN(3)]
			}
			here, commits = append(here, c.name), append(commits, c)
		}
		names = append(names, here)
	}
	return commits, names
}

// gitLog is what git lists for args, as logged has it.
func gitLog(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return byGit(t, dir, append([]string{"log", "--abbrev=7", "--format=%h %s"}, args...)...)
}

// A log of one path compared each commit with the next of the list, whatever branch
// that was of, so a commit was listed for what another branch had changed, and the merge
// of the two for nothing. git compares it with its own parents, and follows the one it
// took the path from.
func TestALogIsGitsAcrossMerges(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6)) //nolint:gosec // the histories of a test, the same on every run
	commits, names := manyHistories(r, 6, true)
	dir := imported(t, commits...)
	t.Chdir(dir)
	rows := 0
	for i := range 30 {
		here := names[i%len(names)]
		at := here[len(here)-1-r.IntN(4)]
		onBranch(t, dir, at)
		values, args := map[string]any{"limit": maxLogLimit}, []string{at}
		if file := []string{"", ".", "a.txt", "d", "d/e/c.txt"}[i%5]; file != "" {
			values["file"], args = file, append(args, "--", file)
		}
		tbl := logOf(t, dir, values)
		if got, want := logged(tbl), gitLog(t, dir, args...); got != want {
			t.Fatalf("%v: the log is\n%swhere git's is\n%s", args, got, want)
		}
		rows += len(tbl.Rows)
	}
	if rows < 100 {
		t.Errorf("%d commits listed in all, too few to say anything", rows)
	}
}

// A walk that nobody waits for any more is over at the next commit it would read.
func TestALogThatIsInterruptedStops(t *testing.T) {
	dir := imported(t, told{name: "one"}, told{name: "two", parents: []string{"one"}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := runLog(ctx, req(t, dir, map[string]any{"limit": 5}))
	if code := errCode(err); code != "git.log.cancelled" {
		t.Errorf("an interrupted log: %v, want git.log.cancelled", err)
	}
	repo := inMemory(t)
	commits, err := commitsOf(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := newLogWalk(ctx, commits, "").enqueue(commitAt(t, repo, "one", 0)); !errors.Is(err, context.Canceled) {
		t.Errorf("the walk reads on: %v, want it to stop at the first commit", err)
	}
}

// Past the commits one log reads it says that it stopped, and where, rather than that a
// path was never touched. More of the limit brings nothing then, so it does not say that
// the list has more to give.
func TestALogThatStopsAtItsBoundSaysSo(t *testing.T) {
	was := maxLogRead
	t.Cleanup(func() { maxLogRead = was })
	commits := []told{{name: "c0", files: map[string]string{"old.txt": "x"}}}
	for i := 1; i < 9; i++ {
		commits = append(commits, told{name: fmt.Sprintf("c%d", i), when: int64(i), parents: []string{commits[i-1].name},
			files: map[string]string{"a.txt": fmt.Sprint(i)}})
	}
	dir := imported(t, commits...)
	t.Chdir(dir)
	maxLogRead = 4
	tbl := logOf(t, dir, map[string]any{"file": "old.txt"})
	if len(tbl.Rows) != 0 || tbl.Total != 0 || tbl.More || len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != "git.log.stopped" ||
		tbl.Warnings[0].Advisory || !strings.Contains(tbl.Warnings[0].Message, "4 commits") {
		t.Errorf("a log stopped at its bound: %+v, want git.log.stopped", tbl)
	}
	if !strings.Contains(tbl.Empty, "4 commits") {
		t.Errorf("a log stopped at its bound says %q, want of how many commits it says so", tbl.Empty)
	}
	maxLogRead = 9
	if tbl := logOf(t, dir, map[string]any{"file": "old.txt"}); len(tbl.Rows) != 1 || tbl.Total != 1 || len(tbl.Warnings) != 0 {
		t.Errorf("a log that read all there is: %+v, want the one commit and nothing to say", tbl)
	}
}
