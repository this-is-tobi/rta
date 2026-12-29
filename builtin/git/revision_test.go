package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// resolved is the commit git.diff takes spec for, as its patch names it, or why it takes
// it for none.
func resolved(t *testing.T, dir, spec string) (string, error) {
	t.Helper()
	repo, done, verr := openRepo(context.Background(), req(t, dir, nil))
	if verr != nil {
		t.Fatal(verr)
	}
	defer done()
	commits, err := commitsOf(repo)
	if err != nil {
		t.Fatal(err)
	}
	c, err := revision(context.Background(), repo, commits, spec)
	if err != nil {
		return "", err
	}
	return c.Hash.String(), nil
}

// go-git takes a name for the start of a hash before it looks for a branch of that name,
// and one letter of it will do: a branch called `b` was the first commit with a hash in b.
// It leaves out what it has no rule for, so `main@{upstream}` and `main:a.txt` were main.
func TestANameIsTheCommitGitTakesItFor(t *testing.T) {
	commits := []told{{name: "c0", files: map[string]string{"a.txt": "one"}}}
	// Enough that a hash starts with each of the digits the names below are made of.
	for i := 1; i < 60; i++ {
		c := told{name: "c" + strings.Repeat("x", i), when: int64(i), parents: []string{commits[i-1].name}}
		commits = append(commits, c)
	}
	last := commits[len(commits)-1].name
	octopus := told{name: "main", when: 300, parents: []string{last, "c0", "cx", "cxx"}}
	dir := imported(t, append(commits, octopus)...)
	for i, name := range []string{"a", "b", "cafe", "2024", "add", "topic/x", "description", "v1", "HEAD.x", "info/exclude"} {
		byGit(t, dir, "branch", name, commits[10+i].name)
	}
	byGit(t, dir, "tag", "v1", commits[30].name)
	byGit(t, dir, "tag", "-a", "-m", "x", "v2", commits[31].name)
	byGit(t, dir, "tag", "-a", "-m", "x", "v3", "v2")
	byGit(t, dir, "update-ref", "refs/remotes/origin/main", commits[40].name)
	byGit(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	byGit(t, dir, "update-ref", "ORIG_HEAD", commits[50].name)
	byGit(t, dir, "fetch", "-q", ".", commits[51].name)
	hash := strings.TrimSpace(byGit(t, dir, "rev-parse", "main"))
	specs := []string{
		"main", "HEAD", "@", "a", "b", "cafe", "2024", "add", "topic/x", "description", "HEAD.x", "info/exclude", "ORIG_HEAD", "FETCH_HEAD",
		"v1", "heads/v1", "refs/heads/v1", "tags/v1", "v2", "v3", "origin", "origin/main", "remotes/origin/main",
		hash, hash[:7], strings.ToUpper(hash[:11]), hash[:12] + "~3",
		"HEAD~3", "@~3", "HEAD^", "HEAD^^", "HEAD^2", "HEAD^3", "HEAD^4", "HEAD^0", "HEAD~0", "HEAD~2^~", "v3^{}", "v3^{commit}~2", "b~9",
	}
	ask := []string{"rev-parse"}
	for _, spec := range specs {
		ask = append(ask, spec+"^{commit}")
	}
	for i, want := range strings.Fields(byGit(t, dir, ask...)) {
		if got, err := resolved(t, dir, specs[i]); got != want {
			t.Errorf("%s is %s, %v, where git's is %s", specs[i], got, err, want)
		}
	}
	for spec, why := range map[string]string{
		"nosuch":           "no branch, tag or commit here goes by that name",
		"":                 "no branch, tag or commit here goes by that name",
		"f":                "no branch, tag or commit here goes by that name",
		hash[:3]:           "no branch, tag or commit here goes by that name",
		"../config":        "no branch, tag or commit here goes by that name",
		"config":           "no branch, tag or commit here goes by that name",
		"main x":           "no branch, tag or commit here goes by that name",
		"HEAD~999":         "it counts back past the first commit",
		"HEAD^5":           "names a parent that commit does not have",
		"HEAD~99999999999": "it counts back past the first commit",
		"main@{upstream}":  "@{...}",
		"@{u}":             "@{...}",
		"main@{1}":         "@{...}",
		"main:a.txt":       "not a commit",
		"main^{tree}":      "not a commit",
		"main~1x":          "not a commit",
		"main^!":           "not a commit",
	} {
		if got, err := resolved(t, dir, spec); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%q is %s, %v, want none for: %s", spec, got, err, why)
		}
	}
}

// The newest commit whose message has a text in it, as git finds it.
func TestACommitIsFoundByItsMessage(t *testing.T) {
	dir := imported(t, told{name: "fix-a"}, told{name: "old", when: 1, parents: []string{"fix-a"}},
		told{name: "fix-b", when: 5}, told{name: "main", when: 9, parents: []string{"old", "fix-b"}})
	for _, spec := range []string{"main^{/fix}", "main^{/fix-a}", "main^{/m.in}", "main^{/fix}^{commit}"} {
		if got, err := resolved(t, dir, spec); got != strings.TrimSpace(byGit(t, dir, "rev-parse", spec)) {
			t.Errorf("%s is %s, %v, which is not git's", spec, got, err)
		}
	}
	for _, spec := range []string{"main^{/nosuch}", "main^{/(}", "main^{/!-fix}"} {
		if got, err := resolved(t, dir, spec); err == nil {
			t.Errorf("%s is %s, want none", spec, got)
		}
	}
}

// Two commits whose hashes start alike are neither of them by that start, and it was the
// first of the two that was met.
func TestAHashCutTooShortNamesNoCommit(t *testing.T) {
	repo, starts := inMemory(t), map[string]int{}
	for _, h := range line(t, repo, 900) {
		starts[h.String()[:4]]++
	}
	commits, err := commitsOf(repo)
	if err != nil {
		t.Fatal(err)
	}
	alike, alone := "", ""
	for start, n := range starts {
		if n > 1 {
			alike = start
		} else {
			alone = start
		}
	}
	if alike == "" {
		t.Fatal("no two commits here start alike")
	}
	if got, err := revision(context.Background(), repo, commits, alike); err == nil || !strings.Contains(err.Error(), "more than one commit") {
		t.Errorf("the start of two hashes is %+v, %v, want it refused as that", got, err)
	}
	if got, err := revision(context.Background(), repo, commits, alone); err != nil || !strings.HasPrefix(got.Hash.String(), alone) {
		t.Errorf("the start of one hash is %+v, %v", got, err)
	}
}

// A step back ends where the history of a shallow clone does, though the commit is here.
func TestAStepBackEndsWhereAShallowCloneDoes(t *testing.T) {
	dir := imported(t, told{name: "one"}, told{name: "two", when: 1, parents: []string{"one"}}, told{name: "three", when: 2, parents: []string{"two"}})
	two := strings.TrimSpace(byGit(t, dir, "rev-parse", "two"))
	if err := os.WriteFile(filepath.Join(dir, ".git", "shallow"), []byte(two+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := resolved(t, dir, "HEAD~1"); got != two {
		t.Errorf("the last commit of the clone is %s, %v", got, err)
	}
	if got, err := resolved(t, dir, "HEAD~2"); err == nil || !strings.Contains(err.Error(), "shallow clone") {
		t.Errorf("one past the last of the clone is %s, %v, want that the clone ends before it", got, err)
	}
}

// A branch that names nothing, and one that names a commit that is gone, are said to be that,
// and not to be missing.
func TestABranchThatNamesNoCommitSaysWhy(t *testing.T) {
	dir := imported(t, told{name: "one"}, told{name: "two", when: 1, parents: []string{"one"}})
	gone := strings.Repeat("3", 40)
	for name, content := range map[string]string{"empty": "", "gone": gone + "\n"} {
		if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "heads", name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string][2]string{
		"empty": {"no commit is written in the file of refs/heads/empty", "git branch <name> <commit>"},
		"gone":  {gone + ", is missing from this repository", "git fsck"},
	} {
		_, err := runDiff(context.Background(), req(t, dir, map[string]any{"commit": name}))
		verr := view.AsError(err, "x")
		if err == nil || verr.Code != "git.diff.unresolved" || verr.Input != "commit" ||
			!strings.Contains(verr.Message, want[0]) || !strings.Contains(verr.Hint, want[1]) {
			t.Errorf("%s: %+v, want %q", name, verr, want)
		}
	}
}
