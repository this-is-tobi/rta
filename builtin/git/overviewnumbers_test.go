package git

import (
	"context"
	"maps"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The lines are sentences, and a script that asks whether there is anything to
// push took `origin/main (1 ahead, 1 behind)` apart. The counts go with them, and
// one that is not known is not there: a zero would say that nothing is behind of a
// branch nobody could compare.
func TestTheOverviewCarriesItsCountsAsNumbers(t *testing.T) {
	clean := map[string]float64{"unmerged": 0, "staged": 0, "modified": 0, "untracked": 0, "stash": 0}
	with := func(more map[string]float64) map[string]float64 {
		all := maps.Clone(clean)
		maps.Copy(all, more)
		return all
	}
	for name, c := range map[string]struct {
		repo func(t *testing.T) string
		want map[string]float64
	}{
		"ahead, behind, changed and stashed": {func(t *testing.T) string {
			dir, repo := drifted(t)
			commitFile(t, repo, dir, "d.txt", "ours\n", "ours again")
			writeFile(t, dir, "a.txt", "v2\n")
			writeFile(t, dir, "x.log", "x\n")
			writeFile(t, dir, "y.log", "y\n")
			writeFile(t, dir, "added.txt", "new\n")
			wt, err := repo.Worktree()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := wt.Add("added.txt"); err != nil {
				t.Fatal(err)
			}
			stashed(t, dir, 3*time.Hour, time.Hour)
			return dir
		}, map[string]float64{"ahead": 2, "behind": 1, "unmerged": 0, "staged": 1, "modified": 1, "untracked": 2, "stash": 2}},
		"level with its upstream": {func(t *testing.T) string {
			dir, repo := testRepo(t)
			fetched(t, repo, "origin", "master", commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit"))
			return dir
		}, with(map[string]float64{"ahead": 0, "behind": 0})},
		"unmerged": {func(t *testing.T) string {
			dir, repo := testRepo(t)
			commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
			unmerge(t, repo, dir, "one.txt", "two.txt")
			return dir
		}, with(map[string]float64{"unmerged": 2})},
		"tracking nothing": {func(t *testing.T) string {
			dir, repo := testRepo(t)
			commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
			return dir
		}, clean},
		"tracking what is gone": {func(t *testing.T) string {
			dir, repo := testRepo(t)
			commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
			trackRemote(t, repo, "master", "origin")
			return dir
		}, clean},
		"on no branch": {func(t *testing.T) string {
			dir, repo := testRepo(t)
			first := commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
			fetched(t, repo, "origin", "master", first)
			if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.HEAD, first)); err != nil {
				t.Fatal(err)
			}
			return dir
		}, clean},
		"with no commit": {func(t *testing.T) string {
			dir, _ := testRepo(t)
			return dir
		}, clean},
		"with a stash that cannot be read": {func(t *testing.T) string {
			dir, repo := testRepo(t)
			commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
			writeFile(t, dir, ".git/logs/refs/stash/kept", "a directory and not the file\n")
			return dir
		}, map[string]float64{"unmerged": 0, "staged": 0, "modified": 0, "untracked": 0}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := c.repo(t)
			for _, r := range []plugin.Request{req(t, dir, nil), withBounds(t, dir, dir, nil)} {
				if got := numbersOf(t, r); !maps.Equal(got, c.want) {
					t.Errorf("%v: numbers = %v, want %v", r.Surface(), got, c.want)
				}
			}
		})
	}
}

// Nothing was counted, and the numbers are where a script would take a zero for a
// clean tree.
func TestATreeThatWasNotReadHasNoNumbers(t *testing.T) {
	dir, _ := drifted(t)
	writeFile(t, dir, "a.txt", "v2\n")
	lowerStatusTime(t, -time.Second)
	want := map[string]float64{"ahead": 1, "behind": 1, "stash": 0}
	if got := numbersOf(t, req(t, dir, nil)); !maps.Equal(got, want) {
		t.Errorf("numbers = %v, want %v", got, want)
	}
}

func numbersOf(t *testing.T, r plugin.Request) map[string]float64 {
	t.Helper()
	v, err := runOverview(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.KeyValue).Numbers
}
