package git

import (
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

func TestLogListsCommitsNewestFirst(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "first commit")
	commitFile(t, repo, dir, "a.txt", "v2\n", "second commit")
	commitFile(t, repo, dir, "a.txt", "v3\n", "third commit")

	// Direct handler calls bypass plugin.Resolve, so "limit" carries no
	// Default here the way a real CLI/TUI/MCP call would fill in — an
	// explicit value is this test's job, the same convention every other
	// package's direct-call tests already use.
	tbl := table(t, runLog, req(t, dir, map[string]any{"limit": defaultLogLimit}))
	if len(tbl.Rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(tbl.Rows))
	}
	if got := tbl.Rows[0][3]; got != "third commit" {
		t.Errorf("newest row message = %q, want %q", got, "third commit")
	}
	if got := tbl.Rows[2][3]; got != "first commit" {
		t.Errorf("oldest row message = %q, want %q", got, "first commit")
	}
	if got := tbl.Rows[0][1]; got != "Ada Lovelace" {
		t.Errorf("author = %q, want %q", got, "Ada Lovelace")
	}
}

func TestLogRespectsLimit(t *testing.T) {
	dir, repo := testRepo(t)
	for i := 0; i < 5; i++ {
		commitFile(t, repo, dir, "a.txt", fmt.Sprintf("content %d\n", i), fmt.Sprintf("commit %d", i))
	}

	tbl := table(t, runLog, req(t, dir, map[string]any{"limit": 2}))
	if len(tbl.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(tbl.Rows))
	}
}

// A total equal to the rows sent says the history is whole, and the handshake
// tells every agent exactly that: "when it is more than the rows sent, the list
// is cut". A log cut at its limit answered `total: 5` with five rows, so an agent
// asked how much history there is concluded the repository had five commits.
// The total is exact when the walk ran out of commits and absent when it was
// stopped, with the cut said in a warning rather than counted: counting would
// walk a whole history to answer a limit of twenty.
func TestALogCutAtItsLimitSaysSoAndClaimsNoTotal(t *testing.T) {
	dir, repo := testRepo(t)
	for i := 0; i < 5; i++ {
		commitFile(t, repo, dir, "a.txt", fmt.Sprintf("content %d\n", i), fmt.Sprintf("commit %d", i))
	}

	cut := table(t, runLog, req(t, dir, map[string]any{"limit": 2}))
	if len(cut.Rows) != 2 || cut.Total != 0 || !cut.More {
		t.Errorf("a log cut at 2 of 5 commits = %d rows, total %d, more %v; want 2 rows, no total and more", len(cut.Rows), cut.Total, cut.More)
	}
	if len(cut.Warnings) != 1 || cut.Warnings[0].Code != "git.log.older" || !cut.Warnings[0].Advisory ||
		!strings.Contains(cut.Warnings[0].Message, "newest 2 commits") ||
		!strings.Contains(cut.Warnings[0].Hint, "limit shows more, up to 500") {
		t.Errorf("a cut log does not say the history continues, and how to see more: %+v", cut.Warnings)
	}

	whole := table(t, runLog, req(t, dir, map[string]any{"limit": 5}))
	if len(whole.Rows) != 5 || whole.Total != 5 || whole.More || len(whole.Warnings) != 0 {
		t.Errorf("a log that reached the first commit = %d rows, total %d, warnings %v; want 5 of 5 and nothing to say",
			len(whole.Rows), whole.Total, whole.Warnings)
	}

	t.Chdir(dir)
	at := table(t, runLog, req(t, dir, map[string]any{"limit": 1, "file": "a.txt"}))
	if at.Total != 0 || len(at.Warnings) != 1 {
		t.Errorf("a path-filtered log is cut the same way: total %d, warnings %v", at.Total, at.Warnings)
	}
}

// The way on a cut log names is what the call has not used. One already given
// `file` was told that `file` narrows it, and at the five hundred `limit`
// reaches that was the only advice it had.
func TestACutLogAlreadyNarrowedToAPathIsNotToldToNarrowItAgain(t *testing.T) {
	dir, repo := testRepo(t)
	for i := 0; i < 3; i++ {
		commitFile(t, repo, dir, "deploy/a.txt", fmt.Sprintf("content %d\n", i), fmt.Sprintf("commit %d", i))
	}
	t.Chdir(dir)

	hint := func(values map[string]any) string {
		t.Helper()
		cut := table(t, runLog, req(t, dir, values))
		if len(cut.Warnings) != 1 {
			t.Fatalf("%v: a log cut at its limit carries %v, want the one warning", values, cut.Warnings)
		}
		return cut.Warnings[0].Hint
	}
	if got := hint(map[string]any{"limit": 1}); !strings.Contains(got, "narrows it to the commits that touched one path") {
		t.Errorf("a log with no path was not told a path narrows it: %q", got)
	}
	if got := hint(map[string]any{"limit": 1, "file": "."}); !strings.Contains(got, "narrows it to the commits that touched one path") {
		t.Errorf("the whole tree is no path to have narrowed to: %q", got)
	}
	got := hint(map[string]any{"limit": 1, "file": "deploy"})
	if !strings.Contains(got, "a narrower path in") || strings.Contains(got, "touched one path") ||
		!strings.Contains(got, "limit shows more") {
		t.Errorf("a log already narrowed to deploy: hint = %q, want more limit and a narrower path", got)
	}
}

func TestLogFileNarrowsToCommitsThatTouchedIt(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "a\n", "touches a")
	commitFile(t, repo, dir, "b.txt", "b\n", "touches b")
	commitFile(t, repo, dir, "a.txt", "a2\n", "touches a again")
	t.Chdir(dir)

	tbl := table(t, runLog, req(t, dir, map[string]any{"file": "b.txt", "limit": defaultLogLimit}))
	if len(tbl.Rows) != 1 {
		t.Fatalf("rows = %d, want 1 — only one commit touched b.txt", len(tbl.Rows))
	}
	if got := tbl.Rows[0][3]; got != "touches b" {
		t.Errorf("message = %q, want %q", got, "touches b")
	}
}

// `git log -- deploy` lists the commits that touched anything under deploy/.
// The file input compared a changed path with its name for equality, so a
// directory matched nothing and the log said "no commit reaching HEAD touched
// deploy" of a directory most of the commits had: the sentence that exists so
// an empty table is not read as a failure, saying a thing that is false.
func TestLogFileTakesADirectoryAsGitDoes(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "deploy/values.yaml", "replicas: 2\n", "set replicas")
	commitFile(t, repo, dir, "deploy/sub/extra.yaml", "x: 1\n", "add extra")
	commitFile(t, repo, dir, "deployment.md", "not under deploy/\n", "a sibling that shares the prefix")
	commitFile(t, repo, dir, "src/main.go", "package main\n", "elsewhere")
	t.Chdir(dir)

	for file, want := range map[string]string{
		"deploy":             "add extra, set replicas",
		"deploy/":            "add extra, set replicas",
		"deploy/sub":         "add extra",
		"deploy/values.yaml": "set replicas",
		"deployment.md":      "a sibling that shares the prefix",
		".":                  "elsewhere, a sibling that shares the prefix, add extra, set replicas",
	} {
		tbl := table(t, runLog, req(t, dir, map[string]any{"file": file, "limit": defaultLogLimit}))
		var got []string
		for _, row := range tbl.Rows {
			got = append(got, row[3])
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("--file %s: commits %q, want %q", file, got, want)
		}
	}
}

// A repository with no commits yet has an empty history, as git.branches
// already answers it has no branches: the log is an empty table, where it
// failed with go-git's "reference not found". And each empty answer says
// what it means to a person, where headings with nothing under them read like
// a listing that failed.
func TestAnEmptyAnswerSaysWhatItMeans(t *testing.T) {
	dir, repo := testRepo(t)
	for name, h := range map[string]plugin.Handler{"git.log": runLog, "git.branches": runBranches} {
		if tbl := table(t, h, req(t, dir, map[string]any{"limit": defaultLogLimit})); len(tbl.Rows) != 0 || tbl.Empty == "" {
			t.Errorf("%s with no commits: rows %v, empty %q, want no rows and a sentence", name, tbl.Rows, tbl.Empty)
		}
	}
	commitFile(t, repo, dir, "empty.txt", "", "initial")
	t.Chdir(dir)
	for name, h := range map[string]plugin.Handler{"git.status": runStatus, "git.blame": runBlame} {
		if tbl := table(t, h, req(t, dir, map[string]any{"file": "empty.txt"})); len(tbl.Rows) != 0 || tbl.Empty == "" {
			t.Errorf("%s: rows %v, empty %q, want no rows and a sentence", name, tbl.Rows, tbl.Empty)
		}
	}
	tbl := table(t, runLog, req(t, dir, map[string]any{"file": "missing.txt", "limit": defaultLogLimit}))
	if len(tbl.Rows) != 0 || !strings.Contains(tbl.Empty, "missing.txt") {
		t.Errorf("git.log of a file no commit touched: rows %v, empty %q, want it named", tbl.Rows, tbl.Empty)
	}
}

// A part of a string keeps the whole of it: a log of a thousand commits held every message
// for the line it shows of each.
func TestALogKeepsNoMoreOfAMessageThanItShows(t *testing.T) {
	message := strings.Repeat("a line of a message\n", 1<<16)
	if copies := testing.AllocsPerRun(10, func() { firstLine(message) }); copies != 1 {
		t.Errorf("the line is copied %v times, want once", copies)
	}
	if line := firstLine(strings.Repeat("é", 1<<20)); len([]rune(line)) != maxLine || !strings.HasSuffix(line, "é…") {
		t.Errorf("a line of a megabyte is %d characters, %.20q", len([]rune(line)), line)
	}
}
