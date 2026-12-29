package git

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// forked is a branch that left main, moved a file, and took a commit of main in since, with a
// history of its own beside the two.
func forked() []told {
	lines := strings.Repeat("a line of it\n", 12)
	return []told{
		{name: "apart", files: map[string]string{"apart.txt": "x\n"}},
		{name: "base", when: 5, files: map[string]string{"a.txt": lines, "d/b.txt": lines + "b\n", "main.txt": "0\n"}},
		{name: "main1", when: 10, parents: []string{"base"}, files: map[string]string{"main.txt": "1\n"}},
		{name: "feature1", when: 20, parents: []string{"base"}, files: map[string]string{"a.txt": lines + "more\n", "f.txt": "f\n"}},
		{name: "feature2", when: 30, parents: []string{"feature1"}, files: map[string]string{"d/b.txt": "", "e/b.txt": lines + "b\n"}},
		{name: "feature", when: 40, parents: []string{"feature2", "main1"}, files: map[string]string{"main.txt": "1\n"}},
		{name: "main", when: 50, parents: []string{"main1"}, files: map[string]string{"main.txt": "2\n", "late.txt": "late\n"}},
	}
}

func rangeRefusal(t *testing.T, h plugin.Handler, r plugin.Request) *view.Error {
	t.Helper()
	v, err := h(context.Background(), r)
	if err == nil {
		t.Fatalf("answered %+v, want a refusal", v)
	}
	return view.AsError(err, "x")
}

// The commits of a range, their order and their number are git's, across merges, dates that
// are the same, and parents dated after their children.
func TestTheCommitsOfARangeAreGits(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 9)) //nolint:gosec // the histories of a test, the same on every run
	commits, names := manyHistories(r, 6, true)
	dir := imported(t, commits...)
	t.Chdir(dir)
	rows := 0
	for i := range 36 {
		here := names[i%len(names)]
		asked := here[len(here)/3+r.IntN(len(here)/2)] + ".." + here[len(here)-1-r.IntN(4)]
		if i%6 == 5 {
			_, asked, _ = strings.Cut(asked, "..")
		}
		values, args := map[string]any{"limit": maxLogLimit, "range": asked}, []string{asked}
		if file := []string{"", "", "a.txt", "d", "."}[i%5]; file != "" {
			values["file"], args = file, append(args, "--", file)
		}
		tbl := logOf(t, dir, values)
		if got, want := logged(tbl), gitLog(t, dir, args...); got != want {
			t.Fatalf("%v: the log is\n%swhere git's is\n%s", args, got, want)
		}
		if tbl.Total != len(tbl.Rows) || tbl.More || len(tbl.Warnings) != 0 {
			t.Errorf("%v: %d rows, total %d, %+v, want them counted and nothing to say", args, len(tbl.Rows), tbl.Total, tbl.Warnings)
		}
		rows += len(tbl.Rows)
	}
	if rows < 60 {
		t.Errorf("%d commits listed in all, too few to say anything", rows)
	}
}

// A merge that has a file as one side left it is where the log of the file goes on along that
// side, and where that side is left out, whether it does so is not the same for the commit the
// range begins at and for one before it.
func TestTheLogOfAFileFollowsAMergeAsGitDoes(t *testing.T) {
	of := func(content string) map[string]string { return map[string]string{"a.txt": content} }
	dir := imported(t, told{name: "base", files: of("one")},
		told{name: "side", when: 5, parents: []string{"base"}, files: of("three")},
		told{name: "before", when: 10, parents: []string{"base"}, files: of("two")},
		told{name: "main", when: 15, parents: []string{"before"}, files: map[string]string{"b.txt": "x"}},
		told{name: "of-main", when: 20, parents: []string{"side", "main"}, files: of("two")},
		told{name: "of-before", when: 21, parents: []string{"side", "before"}, files: of("two")},
		told{name: "on-before", when: 22, parents: []string{"before"}, files: of("four")})
	t.Chdir(dir)
	for asked, commits := range map[string]int{"main..of-main": 0, "main..of-before": 2, "main..on-before": 1, "of-main": 2} {
		tbl := logOf(t, dir, map[string]any{"range": asked, "file": "a.txt"})
		if got, want := logged(tbl), gitLog(t, dir, asked, "--", "a.txt"); got != want || len(tbl.Rows) != commits {
			t.Errorf("%s: the log is\n%swhere git's is\n%s, and %d commits", asked, got, want, commits)
		}
	}
}

// And they are what taking the one whole history from the other leaves, which git's own are not
// where the commit that joins the two is dated far before them (skewRead).
func TestARangeIsWhatTheWholeHistoriesSay(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 1)) //nolint:gosec // the histories of a test, the same on every run
	for range 600 {
		repo, commits, parents := someHistory(t, r)
		tip, without := commits[r.IntN(len(commits))], commits[r.IntN(len(commits))]
		store, err := commitsOf(repo)
		if err != nil {
			t.Fatal(err)
		}
		got, err := listCommits(context.Background(), repo, store, tip, without, "", maxLogLimit)
		if want := counted(parents, tip, without).ahead; err != nil || got.total != want || len(got.commits) != want {
			t.Fatalf("%d commits: %d listed, total %d, %v, want %d", len(commits), len(got.commits), got.total, err, want)
		}
	}

	for name, c := range map[string]struct {
		between int   // how many commits of main are gone through after what is shared
		when    int64 // that they are dated, where what is shared is of 1000
	}{
		"older, after a clock that was wrong":   {60, 900},
		"of one second, as a rebase dates them": {skewRead + 100, 1000},
	} {
		repo := inMemory(t)
		shared := commitAt(t, repo, "shared", 1000)
		for range 4 {
			shared = commitAt(t, repo, "shared", 1000, shared)
		}
		feature, main := commitAt(t, repo, "feature", 1100, shared), shared
		if c.when < 1000 {
			main = commitAt(t, repo, "by a clock that was wrong", 0, shared)
		}
		for range c.between {
			main = commitAt(t, repo, "of main", c.when, main)
		}
		main = commitAt(t, repo, "main", 1200, main)
		store, err := commitsOf(repo)
		if err != nil {
			t.Fatal(err)
		}
		got, err := listCommits(context.Background(), repo, store, feature, main, "", maxLogLimit)
		if err != nil || !slices.Equal(got.commits, []plumbing.Hash{feature}) {
			t.Errorf("%s: what feature adds is %v, %v, want its one commit", name, got.commits, err)
		}
	}
}

// A range is given as git takes one, and as the lists here show a commit.
func TestARangeIsGivenAsGitTakesOne(t *testing.T) {
	dir := imported(t, forked()...)
	byGit(t, dir, "tag", "v1", "main1")
	byGit(t, dir, "update-ref", "refs/remotes/origin/main", "main1")
	onBranch(t, dir, "feature")
	hash := strings.TrimSpace(byGit(t, dir, "rev-parse", "--short=9", "feature2"))
	for _, asked := range []string{
		"main..feature", "feature..main", "main..", "..main", "v1..main~0", "HEAD~1..HEAD^2", "apart..main",
		"main", "v1", "HEAD~1", hash, hash + "..feature", "refs/heads/main..@", "main..main1", "remotes/origin/main..main",
	} {
		if got, want := logged(logOf(t, dir, map[string]any{"range": asked})), gitLog(t, dir, asked); got != want {
			t.Errorf("%s: the log is\n%swhere git's is\n%s", asked, got, want)
		}
	}
	for shown, meant := range map[string]string{"^" + hash: hash, "^" + hash + "..main": hash + "..main"} {
		if got, want := logged(logOf(t, dir, map[string]any{"range": shown})), gitLog(t, dir, meant); got != want {
			t.Errorf("%s: the log is\n%swhere that of %s is\n%s", shown, got, meant, want)
		}
	}
}

// What a log of a range says beside its commits is of that range, and not of HEAD.
func TestALogOfARangeSpeaksOfIt(t *testing.T) {
	dir := imported(t, forked()...)
	t.Chdir(dir)
	for asked, want := range map[[2]string]string{
		{"main..main1", ""}:         "main has every commit that main1 has",
		{"main..feature", "x.txt"}:  "no commit of main..feature touched x.txt",
		{"feature1", "late.txt"}:    "no commit reaching feature1 touched late.txt",
		{"", "x.txt"}:               "no commit reaching HEAD touched x.txt",
		{"..feature1", "apart.txt"}: "no commit of HEAD..feature1 touched apart.txt",
	} {
		tbl := logOf(t, dir, map[string]any{"range": asked[0], "file": asked[1]})
		if len(tbl.Rows) != 0 || tbl.Empty != want {
			t.Errorf("%q: %d rows, %q, want %q", asked, len(tbl.Rows), tbl.Empty, want)
		}
	}
	for asked, want := range map[string]struct {
		total   int
		message string
	}{
		"main..feature": {3, "main..feature continues past its newest 2 commits"},
		"feature":       {0, "feature continues past its newest 2 commits"},
		"":              {0, "the history continues past the newest 2 commits"},
	} {
		tbl := logOf(t, dir, map[string]any{"range": asked, "limit": 2})
		if len(tbl.Rows) != 2 || tbl.Total != want.total || !tbl.More || len(tbl.Warnings) != 1 ||
			tbl.Warnings[0].Code != "git.log.older" || tbl.Warnings[0].Message != want.message {
			t.Errorf("%q cut at 2: %+v, want a total of %d and %q", asked, tbl, want.total, want.message)
		}
	}
}

// A walk that stops at its bound lists what it is sure of, and gives no total.
func TestARangeThatStopsAtItsBoundSaysSo(t *testing.T) {
	was := maxLogRead
	t.Cleanup(func() { maxLogRead = was })
	commits := []told{{name: "base"}, {name: "old", when: 1, parents: []string{"base"}}}
	last := "base"
	for i := range 8 {
		commits = append(commits, told{name: fmt.Sprintf("main%d", i), when: int64(10 + i), parents: []string{last}})
		last = commits[len(commits)-1].name
	}
	dir := imported(t, append(commits, told{name: "new", when: 30, parents: []string{"old"}})...)
	maxLogRead = 5
	tbl := logOf(t, dir, map[string]any{"range": last + "..new"})
	if len(tbl.Rows) != 1 || tbl.Total != 0 || tbl.More || len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != "git.log.stopped" {
		t.Errorf("a range stopped at its bound: %+v, want the one commit it came to and git.log.stopped", tbl)
	}
	if verr := rangeRefusal(t, runDiff, req(t, dir, map[string]any{"range": last + "...new"})); verr.Code != "git.diff.far" || verr.Input != "range" {
		t.Errorf("a diff from where two part, past the bound: %+v, want git.diff.far", verr)
	}
	maxLogRead = 12
	if tbl := logOf(t, dir, map[string]any{"range": last + "..new"}); len(tbl.Rows) != 2 || tbl.Total != 2 {
		t.Errorf("within the bound: %+v, want both commits", tbl)
	}
}

// The patch of two dots is from the one tree to the other, and of three from the commit the
// second left the first at, each as git has it.
func TestTheDiffOfARangeIsGits(t *testing.T) {
	// Each side took in what the other had, so there are two commits they may be said to part
	// at, and git takes the newer.
	crossed := []told{
		{name: "x0", when: 100, files: map[string]string{"x.txt": "0\n", "y.txt": "0\n"}},
		{name: "x1", when: 110, parents: []string{"x0"}, files: map[string]string{"x.txt": "1\n"}},
		{name: "y1", when: 120, parents: []string{"x0"}, files: map[string]string{"y.txt": "1\n"}},
		{name: "x2", when: 130, parents: []string{"x1", "y1"}, files: map[string]string{"y.txt": "1\n", "x2.txt": "x\n"}},
		{name: "y2", when: 140, parents: []string{"y1", "x1"}, files: map[string]string{"x.txt": "1\n", "y2.txt": "y\n"}},
	}
	dir := imported(t, append(crossed, forked()...)...)
	t.Chdir(dir)
	diff := []string{"diff", "--no-color", "--no-ext-diff"}
	for _, asked := range []string{
		"main..feature", "feature..main", "main...feature", "feature...main", "main1...feature", "feature...main1", "..feature",
		"...feature", "main..apart", "x2...y2", "y2...x2", "x2..y2",
	} {
		body := text(t, runDiff, req(t, dir, map[string]any{"range": asked}))
		var notes strings.Builder
		patch := strings.Builder{}
		for line := range strings.Lines(body) {
			if strings.Contains(line, "merge bases") {
				notes.WriteString(line)
			} else {
				patch.WriteString(line)
			}
		}
		if got, want := patchLines(patch.String()), patchLines(byGit(t, dir, append(diff, asked)...)); got != want {
			t.Errorf("%s: the diff is\n%s\nwhere git's is\n%s", asked, got, want)
		}
		if two := strings.Contains(notes.String(), "2 merge bases"); two != strings.Contains(asked, "2...") {
			t.Errorf("%s: says %q of where the two part", asked, notes.String())
		}
	}
	body := text(t, runDiff, req(t, dir, map[string]any{"range": "main...feature", "file": "d"}))
	if got, want := filesOf(body), []string{"d/b.txt"}; !slices.Equal(got, want) || !strings.Contains(body, "rename to e/b.txt") {
		t.Errorf("narrowed to a directory the file moved out of: %v, want its move\n%s", got, body)
	}
	for asked, want := range map[[2]string]string{
		{"main..main", ""}:                 "main and main have the same files",
		{"feature...main1", ""}:            "main1 changed nothing since it left feature",
		{"main...feature", "main.txt"}:     "main...feature changed nothing in main.txt",
		{"feature1..feature2", "main.txt"}: "feature1..feature2 changed nothing in main.txt",
	} {
		txt, err := diffOf(t, map[string]any{"path": dir, "range": asked[0], "file": asked[1]})
		if err != nil || txt.Body != "" || txt.Empty != want {
			t.Errorf("%v: %q, %q, %v, want an empty patch and %q", asked, txt.Body, txt.Empty, err, want)
		}
	}
	if verr := rangeRefusal(t, runDiff, req(t, dir, map[string]any{"range": "main..feature", "file": "nosuch.txt"})); verr.Code != "git.path.notfound" ||
		verr.Input != "file" || !strings.Contains(verr.Message, "either commit of main..feature") {
		t.Errorf("a file on neither side: %+v, want git.path.notfound", verr)
	}
}

// The commits two histories part at are git's, all of them and the one it compares with
// first, where the dates say another order than the parents too.
func TestWhereTwoHistoriesPartIsGits(t *testing.T) {
	r := rand.New(rand.NewPCG(501, 6)) //nolint:gosec // the histories of a test, the same on every run
	commits, names := manyHistories(r, 40, true)
	// Two of one second, which the side that is dated before them has in another order. And two
	// of which one has the other behind it, past two commits older than either.
	commits = append(commits, told{name: "s0"}, told{name: "s1", when: 90, parents: []string{"s0"}}, told{name: "s2", when: 90, parents: []string{"s0"}},
		told{name: "s3", when: 80, parents: []string{"s2", "s1"}}, told{name: "s4", when: 100, parents: []string{"s1", "s2"}},
		told{name: "b0", when: 90}, told{name: "b1", when: 5, parents: []string{"b0"}}, told{name: "b2", when: 6, parents: []string{"b1"}},
		told{name: "b3", when: 85, parents: []string{"b2"}}, told{name: "b4", when: 99, parents: []string{"b0", "b3"}}, told{name: "b5", when: 100, parents: []string{"b3", "b0"}})
	names = append(names, []string{"s0", "s3", "s4"}, []string{"b0", "b4", "b5"})
	dir := imported(t, commits...)
	repo, done, verr := openRepo(context.Background(), req(t, dir, nil))
	if verr != nil {
		t.Fatal(verr)
	}
	defer done()
	store, err := commitsOf(repo)
	if err != nil {
		t.Fatal(err)
	}
	several, one, none := 0, 0, 0
	for _, here := range names {
		tip, err := revision(context.Background(), repo, store, here[len(here)-1])
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range here[len(here)/2 : len(here)-1] {
			other, err := revision(context.Background(), repo, store, name)
			if err != nil {
				t.Fatal(err)
			}
			bases, err := mergeBases(context.Background(), repo, tip.Hash, other.Hash)
			// Most have one, so git is asked of all the others and of a few of those.
			switch {
			case len(here) == 3:
			case err == errNoMergeBase && none < 4:
				none++
			case len(bases) > 1:
				several++
			case err == nil && one < 6:
				one++
			case err != nil && err != errNoMergeBase:
				t.Fatal(err)
			default:
				continue
			}
			var got strings.Builder
			for _, h := range bases {
				got.WriteString(h.String() + "\n")
			}
			// Which fails where there is none.
			want, _ := exec.Command("git", "-C", dir, "merge-base", "--all", tip.Hash.String(), other.Hash.String()).Output()
			if got.String() != string(want) {
				t.Errorf("%s and %s part at\n%swhere git's are\n%s", here[len(here)-1], name, got.String(), want)
			}
		}
	}
	if several < 8 || one < 6 || none < 4 {
		t.Errorf("%d with several, %d with one and %d with none, too few of one to say anything", several, one, none)
	}
}

// A range that is none says which input it is, what is wrong with it, and what to give.
func TestARangeThatIsNoneSaysWhy(t *testing.T) {
	dir := imported(t, forked()...)
	log, diff := plugin.Handler(runLog), plugin.Handler(runDiff)
	for name, c := range map[string]struct {
		run           plugin.Handler
		in            map[string]any
		code          string
		message, hint string
	}{
		"no such name on the left": {log, map[string]any{"range": "nosuch..main"}, "git.log.unresolved",
			"nosuch does not name a commit: no branch, tag or commit here goes by that name (the left side of nosuch..main)", "`rta git branches` the branches"},
		"no such name on the right": {log, map[string]any{"range": "main..nosuch"}, "git.log.unresolved", "(the right side of main..nosuch)", "`rta git log` lists"},
		"no such name":              {log, map[string]any{"range": "nosuch"}, "git.log.unresolved", "nosuch does not name a commit", "`rta git branches`"},
		"all that main has not":     {log, map[string]any{"range": "^main"}, "git.log.unresolved", "^main does not name a commit", ""},
		"dots alone":                {log, map[string]any{"range": ".."}, "git.range.invalid", "no commit on either side", "main..feature"},
		"three dots in a log":       {log, map[string]any{"range": "main...feature"}, "git.range.invalid", "a log lists one side", "main..feature lists what feature has and main has not"},
		"a diff, on the left":       {diff, map[string]any{"range": "nosuch...main"}, "git.diff.unresolved", "(the left side of nosuch...main)", ""},
		"a diff, on the right":      {diff, map[string]any{"range": "..nosuch"}, "git.diff.unresolved", "(the right side of HEAD..nosuch)", ""},
		"a diff of one name":        {diff, map[string]any{"range": "main"}, "git.range.invalid", "main is one commit", "--commit shows what one commit changed, and main..HEAD in --range"},
		"a diff of HEAD":            {diff, map[string]any{"range": "HEAD"}, "git.range.invalid", "HEAD is one commit", "main..HEAD in --range"},
		"a commit as well":          {diff, map[string]any{"range": "main..feature", "commit": "main"}, "git.range.invalid", "both were given", "leave out --commit or --range"},
		"nothing in common":         {diff, map[string]any{"range": "apart...main"}, "git.diff.nobase", "apart and main have no commit in common", "apart..main compares the two as they are"},
	} {
		verr := rangeRefusal(t, c.run, req(t, dir, c.in).WithSurface(plugin.SurfaceCLI))
		if verr.Code != c.code || verr.Input != "range" || !strings.Contains(verr.Message, c.message) || !strings.Contains(verr.Hint, c.hint) {
			t.Errorf("%s: %+v, want %s saying %q, and %q", name, verr, c.code, c.message, c.hint)
		}
	}
	empty, _ := testRepo(t)
	if verr := rangeRefusal(t, log, req(t, empty, map[string]any{"range": "..main"})); !strings.Contains(verr.Message, "HEAD does not name a commit: the branch it is on has no commit yet") {
		t.Errorf("a range from a HEAD with no commit: %+v", verr)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for want, h := range map[string]plugin.Handler{"git.log.cancelled": log, "git.diff.cancelled": diff} {
		if _, err := h(ctx, req(t, dir, map[string]any{"range": "main..feature"})); errCode(err) != want {
			t.Errorf("interrupted: %v, want %s", err, want)
		}
	}
}

// A shallow clone may end before two histories meet, and then nobody here can tell what one
// adds to the other: a log says so, and a diff from where they part is refused. Where they
// meet before that, both are what a whole clone says.
func TestARangeInAShallowCloneIsNotGuessed(t *testing.T) {
	commits := []told{{name: "c0", files: map[string]string{"a.txt": "0\n"}}}
	for i := 1; i < 8; i++ {
		commits = append(commits, told{name: fmt.Sprintf("c%d", i), when: int64(i), parents: []string{commits[i-1].name}, files: map[string]string{"a.txt": fmt.Sprintln(i)}})
	}
	// One that left early and is dated late, and one that left at the last but one.
	commits = append(commits, told{name: "early", when: 20, parents: []string{"c1"}, files: map[string]string{"early.txt": "x\n"}},
		told{name: "late", when: 21, parents: []string{"c6"}, files: map[string]string{"late.txt": "x\n"}},
		told{name: "main", when: 22, parents: []string{"c7"}, files: map[string]string{"main.txt": "x\n"}})
	src := imported(t, commits...)
	dir := filepath.Join(t.TempDir(), "clone")
	byGit(t, t.TempDir(), "clone", "-q", "--depth", "4", "--no-single-branch", "--no-checkout", "file://"+src, dir)
	// The clone has each branch to its depth, and these are the ones whose history is asked for.
	for _, asked := range []string{"origin/main..origin/late", "origin/main..origin/early", "origin/main~2..origin/main"} {
		if got, want := logged(logOf(t, dir, map[string]any{"range": asked})), gitLog(t, dir, asked); got != want {
			t.Errorf("%s: the log is\n%swhere git's is\n%s", asked, got, want)
		}
	}
	meets := logOf(t, dir, map[string]any{"range": "origin/main..origin/late"})
	if meets.Total != 1 || len(meets.Warnings) != 0 {
		t.Errorf("two that meet in the clone: total %d, %+v, want the one commit and nothing to say", meets.Total, meets.Warnings)
	}
	if got, want := patchLines(text(t, runDiff, req(t, dir, map[string]any{"range": "origin/main...origin/late"}))),
		patchLines(byGit(t, src, "diff", "main...late")); got != want {
		t.Errorf("the diff from where two part in the clone is\n%s\nwhere git's is\n%s", got, want)
	}

	byGit(t, dir, "fetch", "-q", "--depth", "2", "origin", "+refs/heads/main:refs/remotes/origin/main", "+refs/heads/early:refs/remotes/origin/early")
	apart := logOf(t, dir, map[string]any{"range": "origin/early..origin/main"})
	if apart.Total != 0 || len(apart.Warnings) != 1 || apart.Warnings[0].Code != "git.log.shallow" ||
		!strings.Contains(apart.Warnings[0].Message, "ends before origin/early and origin/main meet") {
		t.Errorf("two that do not meet in the clone: total %d, %+v, want git.log.shallow and no total", apart.Total, apart.Warnings)
	}
	verr := rangeRefusal(t, runDiff, req(t, dir, map[string]any{"range": "origin/early...origin/main"}))
	if verr.Code != "git.diff.shallow" || verr.Input != "range" || !strings.Contains(verr.Hint, "git fetch --unshallow") {
		t.Errorf("the diff from where they part, which is not here: %+v, want git.diff.shallow", verr)
	}
	if got, want := patchLines(text(t, runDiff, req(t, dir, map[string]any{"range": "origin/early..origin/main"}))),
		patchLines(byGit(t, src, "diff", "early..main")); got != want {
		t.Errorf("the diff of the two as they are is\n%s\nwhere git's is\n%s", got, want)
	}
}

// A commit that is lost behind what a range leaves out may be what the range has too.
func TestARangeIsNotGuessedPastALostCommit(t *testing.T) {
	never := plumbing.NewHash(strings.Repeat("3", 40))
	dir, repo := testRepo(t)
	base := commitAt(t, repo, "base", 0, never)
	main, feature := commitAt(t, repo, "main", 10, base), commitAt(t, repo, "feature", 20, base)
	alone := commitAt(t, repo, "its own parent is lost", 5, never)
	apart := commitAt(t, repo, "beside it", 30)
	met := logOf(t, dir, map[string]any{"range": main.String() + ".." + feature.String()})
	if len(met.Rows) != 1 || met.Total != 1 || len(met.Warnings) != 0 {
		t.Errorf("two that meet above the lost one: %+v, want the one commit", met)
	}
	// What is lost is behind one of them, and the other is on it: that is where they part.
	joined := commitAt(t, repo, "takes in the line that is cut", 40, apart, alone)
	if bases, err := mergeBases(context.Background(), repo, apart, joined); err != nil || !slices.Equal(bases, []plumbing.Hash{apart}) {
		t.Errorf("a commit and one that goes back to it part at %v, %v, want the first", bases, err)
	}
	for dots, h := range map[string]plugin.Handler{"..": runLog, "...": runDiff} {
		verr := rangeRefusal(t, h, req(t, dir, map[string]any{"range": alone.String() + dots + apart.String()}))
		if !strings.HasSuffix(verr.Code, ".failed") || !strings.Contains(verr.Message, never.String()) || !strings.Contains(verr.Hint, "git fsck") {
			t.Errorf("past a lost commit: %+v, want it named", verr)
		}
	}
}

// A clone that left the trees or the files with its remote has every commit, so a range is
// listed whole, and what a path or a patch needs is said to be there.
func TestARangeInAPartialCloneIsListed(t *testing.T) {
	src := imported(t, forked()...)
	byGit(t, src, "config", "uploadpack.allowFilter", "true")
	dir := filtered(t, src, "tree:0")
	asked := "origin/main..origin/feature"
	if got, want := logged(logOf(t, dir, map[string]any{"range": asked})), gitLog(t, src, "main..feature"); got != want {
		t.Errorf("the log is\n%swhere git's is\n%s", got, want)
	}
	t.Chdir(dir)
	for name, verr := range map[string]*view.Error{
		"git.log.failed":  rangeRefusal(t, runLog, req(t, dir, map[string]any{"range": asked, "file": "a.txt", "limit": 5})),
		"git.diff.failed": rangeRefusal(t, runDiff, req(t, dir, map[string]any{"range": asked})),
	} {
		if verr.Code != name || !strings.Contains(verr.Message, "the tree of ") || !strings.Contains(verr.Hint, "this is a partial clone") {
			t.Errorf("%s: %+v, want the tree it needs, and where it is", name, verr)
		}
	}
}

// rta's own state is withheld from the diff of a range as from the diff of a commit.
func TestTheDiffOfARangeWithholdsWhatTheGateRefuses(t *testing.T) {
	const identity = ".local/share/rta/identity"
	secret := strings.Repeat("s3cr3t", 4)
	dir := imported(t, told{name: "main", files: map[string]string{".zshrc": "export A=1\n"}},
		told{name: "feature", when: 1, parents: []string{"main"}, files: map[string]string{".zshrc": "export A=2\n", identity: secret + "\n"}})
	t.Setenv("RTA_DATA_DIR", filepath.Join(dir, ".local", "share", "rta"))
	for _, asked := range []string{"main..feature", "main...feature", "feature..main"} {
		body := text(t, runDiff, guarded(t, dir, dir).With(map[string]any{"range": asked}))
		if strings.Contains(body, secret) || !strings.Contains(body, "export A=2") ||
			!strings.Contains(body, identity+" changed, not diffed: the path gate refuses it (core.mcp.path.protected)") {
			t.Errorf("%s: the diff is\n%s\nwant the file named and not shown", asked, body)
		}
	}
}

// The range diff is of the repository its file is in, one that only a side of it has among them.
func TestAFileOfOneSideFindsItsRepository(t *testing.T) {
	dir := imported(t, told{name: "main", files: map[string]string{"a.txt": "a\n"}},
		told{name: "feature", when: 1, parents: []string{"main"}, files: map[string]string{"host:file.txt": "x\n"}},
		told{name: "back", when: 2, parents: []string{"main"}})
	t.Chdir(dir)
	txt, err := diffOf(t, map[string]any{"file": "host:file.txt", "range": "main..feature"})
	if err != nil || !slices.Equal(filesOf(txt.Body), []string{"host:file.txt"}) {
		t.Errorf("a file named like a remote, on one side of the range: %+v, %v", txt, err)
	}
}

// The names a range is made of are offered before the commits, each said to be what it is.
func TestTheNamesOfARangeAreOffered(t *testing.T) {
	dir := imported(t, forked()...)
	byGit(t, dir, "update-ref", "refs/remotes/origin/main", "main1")
	got := suggestRanges(context.Background(), req(t, dir, nil))
	for i, want := range []string{"apart\tbranch", "base\tbranch", "feature\tbranch", "feature1\tbranch", "feature2\tbranch", "main\tbranch", "main1\tbranch",
		"origin/main\tremote branch", shortHash(mustResolve(t, dir, "main")) + "\tmain"} {
		if i >= len(got) || got[i] != want {
			t.Fatalf("offers %q, want %q at %d", got, want, i)
		}
	}
	for _, id := range []string{"git.log", "git.diff"} {
		for _, c := range Plugin().Capabilities {
			if at := slices.IndexFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == "range" }); c.ID == id && (at < 0 || c.Inputs[at].Suggest == nil) {
				t.Errorf("%s offers nothing for a range", id)
			}
		}
	}
}

func mustResolve(t *testing.T, dir, spec string) plumbing.Hash {
	t.Helper()
	h, err := resolved(t, dir, spec)
	if err != nil {
		t.Fatal(err)
	}
	return plumbing.NewHash(h)
}

// `git log main` asks git for a branch, and here for a directory: the refusal says where a
// branch goes, as whoever asked would give it.
func TestABranchGivenForAPlaceIsSentToTheRange(t *testing.T) {
	dir := imported(t, forked()...)
	t.Chdir(dir)
	for name, c := range map[string]struct {
		run plugin.Handler
		in  map[string]any
	}{
		"git log main":  {runLog, map[string]any{"path": "main"}},
		"git diff main": {runDiff, map[string]any{"file": "main"}},
	} {
		for sf, want := range map[plugin.Surface]string{
			plugin.SurfaceCLI: "a branch or a commit goes in --range",
			plugin.SurfaceMCP: `a branch or a commit goes in the "range" argument`,
			plugin.SurfaceTUI: "a branch or a commit goes in the range box",
		} {
			verr := rangeRefusal(t, c.run, plugin.NewRequest(c.in, false, false).WithSurface(sf))
			if verr.Code != "git.path.notfound" || !strings.Contains(verr.Hint, want) {
				t.Errorf("%s over %q: %+v, want %q", name, sf, verr, want)
			}
		}
	}
	for name, h := range map[string]plugin.Handler{"git.branches": runBranches, "git.blame": runBlame} {
		if verr := rangeRefusal(t, h, plugin.NewRequest(map[string]any{"path": "main", "file": "a.txt"}, false, false)); strings.Contains(verr.Hint, "range") {
			t.Errorf("%s, which has none, speaks of a range: %+v", name, verr)
		}
	}
}
