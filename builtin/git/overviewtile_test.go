package git

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/index"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// tileCells is what a dashboard tile holds of a line on a screen of 120 columns.
const tileCells = 35

func tileValue(t *testing.T, dir, key string) string {
	t.Helper()
	return valueIn(t, overviewPairsOn(t, dir, plugin.SurfaceTUI), key)
}

// drifted is a repository on master one commit ahead of origin/master and one
// behind it.
func drifted(t *testing.T) (dir string, repo *git.Repository) {
	t.Helper()
	dir, repo = testRepo(t)
	first := commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
	theirs := commitFile(t, repo, dir, "b.txt", "theirs\n", "theirs")
	fetched(t, repo, "origin", "master", theirs)
	moveBranch(t, repo, first)
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if err := wt.Reset(&git.ResetOptions{Mode: git.HardReset}); err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, dir, "c.txt", "ours\n", "ours")
	return dir, repo
}

// unmerge leaves paths in the index as a merge that could not decide them does.
func unmerge(t *testing.T, repo *git.Repository, dir string, paths ...string) {
	t.Helper()
	idx, err := repo.Storer.Index()
	if err != nil {
		t.Fatal(err)
	}
	blob := plumbing.NewHash(strings.Repeat("ab", 20))
	for _, path := range paths {
		writeFile(t, dir, path, "<<<<<<<\n")
		for _, stage := range []index.Stage{index.AncestorMode, index.OurMode, index.TheirMode} {
			idx.Entries = append(idx.Entries, &index.Entry{Name: path, Hash: blob, Mode: 0o100644, Stage: stage})
		}
	}
	if err := repo.Storer.SetIndex(idx); err != nil {
		t.Fatal(err)
	}
}

// A tile cuts a line at its end, and the counts were the end: `origin/main (1…`
// says which branch and not whether to push or to pull. They lead there, and the
// upstream's name follows. A terminal has the width for the name first, as git
// writes it.
func TestATileSaysPushOrPullBeforeTheUpstreamsName(t *testing.T) {
	dir, repo := drifted(t)
	if got := tileValue(t, dir, "tracking"); got != "1 ahead, 1 behind origin" {
		t.Errorf("tile: tracking = %q", got)
	}
	if got := overviewValue(t, dir, "tracking"); got != "origin/master (1 ahead, 1 behind)" {
		t.Errorf("CLI: tracking = %q, want the full wording", got)
	}

	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	fetched(t, repo, "origin", "master", head.Hash())
	if got := tileValue(t, dir, "tracking"); got != "up to date with origin" {
		t.Errorf("tile: tracking = %q on a branch level with its upstream", got)
	}
	commitFile(t, repo, dir, "d.txt", "ours\n", "ours again")
	if got := tileValue(t, dir, "tracking"); got != "1 ahead of origin" {
		t.Errorf("tile: tracking = %q, one commit ahead", got)
	}
	ours, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	fetched(t, repo, "origin", "master", ours.Hash())
	moveBranch(t, repo, head.Hash())
	if got := tileValue(t, dir, "tracking"); got != "1 behind origin" {
		t.Errorf("tile: tracking = %q, one commit behind", got)
	}
}

// The age of the fetch is what says whether to believe the counts, so on a tile
// it stands with them, and what a narrow one cuts is the name.
func TestOnATileTheAgeOfTheFetchStandsBesideTheCounts(t *testing.T) {
	dir, _ := drifted(t)
	fetchedAgo(t, dir, 9*24*time.Hour+time.Hour)
	if got := tileValue(t, dir, "tracking"); got != "1 ahead, 1 behind 9d ago, origin" {
		t.Errorf("tracking = %q", got)
	}
	if got := (tracking{upstream: "origin/main", short: "origin", staleDays: 9}).onTile(); got != "up to date 9d ago, origin" {
		t.Errorf("tracking = %q for a branch that was level nine days ago", got)
	}
}

// The remote says it all where the branch there has the name of the branch here,
// and nothing of the name is left out where it does not: a branch that tracks
// fork/trunk, and one that tracks a branch of this very repository, whose name
// may end as its own does and has no remote in front.
func TestATileNamesTheUpstreamOnlyAsMuchAsItNeeds(t *testing.T) {
	for _, c := range []struct {
		name, remote string
		merge        plumbing.ReferenceName
		plant        plumbing.ReferenceName
		want         string
	}{
		{"the branch of its name", "origin", "refs/heads/master", "refs/remotes/origin/master", "up to date with origin"},
		{"another branch", "fork", "refs/heads/trunk", "refs/remotes/fork/trunk", "up to date with fork/trunk"},
		{"a branch here", ".", "refs/heads/old/master", "refs/heads/old/master", "up to date with old/master"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, repo := testRepo(t)
			first := commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
			if err := repo.Storer.SetReference(plumbing.NewHashReference(c.plant, first)); err != nil {
				t.Fatal(err)
			}
			if c.remote != "." {
				if _, err := repo.CreateRemote(&config.RemoteConfig{Name: c.remote,
					URLs: []string{"https://example.com/r.git"}}); err != nil {
					t.Fatal(err)
				}
			}
			if err := repo.CreateBranch(&config.Branch{Name: "master", Remote: c.remote, Merge: c.merge}); err != nil {
				t.Fatal(err)
			}
			if got := tileValue(t, dir, "tracking"); got != c.want {
				t.Errorf("tracking = %q, want %q", got, c.want)
			}
		})
	}
}

func TestATileSaysAnUpstreamIsGoneInFewWords(t *testing.T) {
	for want, tracked := range map[string]tracking{
		"warn — gone from origin": {upstream: "origin/main", short: "origin", gone: true},
		"warn — fork/trunk gone":  {upstream: "fork/trunk", short: "fork/trunk", gone: true},
	} {
		if got := "warn — " + tracked.onTile(); got != want {
			t.Errorf("tracking = %q, want %q", got, want)
		}
	}
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
	trackRemote(t, repo, "master", "origin")
	if got := tileValue(t, dir, "tracking"); got != "warn — gone from origin" {
		t.Errorf("tile: tracking = %q", got)
	}
}

// Two counts of the working tree are what a tile's line holds, or one beside the
// word of a warning. The rest are added up, so that the line never ends on a
// figure whose word was cut away.
func TestATileCountsTheWorkingTreeInFewWords(t *testing.T) {
	for _, c := range []struct {
		counts     treeCounts
		tile, full string
	}{
		{treeCounts{}, "clean", "clean"},
		{treeCounts{modified: 1, untracked: 2}, "1 modified, 2 untracked", "1 modified, 2 untracked"},
		{treeCounts{staged: 1, modified: 3, untracked: 12}, "1 staged, 3 modified, +12",
			"1 staged, 3 modified, 12 untracked"},
		{treeCounts{unmerged: 2}, "2 unmerged", "2 unmerged"},
		{treeCounts{unmerged: 2, staged: 1, modified: 1, untracked: 3}, "2 unmerged, +5",
			"2 unmerged, 1 staged, 1 modified, 3 untracked"},
	} {
		if got := c.counts.onTile(); got != c.tile {
			t.Errorf("%+v on a tile = %q, want %q", c.counts, got, c.tile)
		}
		if got := c.counts.String(); got != c.full {
			t.Errorf("%+v = %q, want %q", c.counts, got, c.full)
		}
	}
}

// The age ended the line and the subject before it is as long as its author made
// it, so a tile cut the age off nearly every commit there is, after eight cells of
// a hash nobody reads off a tile. The author is on the page and a terminal's line.
func TestOnATileTheLastCommitOpensWithItsAge(t *testing.T) {
	dir, repo := testRepo(t)
	made := time.Now().Add(-3 * time.Hour)
	commitFileAt(t, repo, dir, "a.txt", "v1\n", "feat: a subject far longer than the line of a tile\n\nand a body", made)
	if got := tileValue(t, dir, "commit"); got != "3h ago · feat: a subject far longer than the line of a tile" {
		t.Errorf("tile: commit = %q", got)
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	want := shortHash(head.Hash()) + " feat: a subject far longer than the line of a tile by Ada Lovelace, 3h ago"
	if got := overviewValue(t, dir, "last commit"); got != want {
		t.Errorf("CLI: last commit = %q, want %q", got, want)
	}
}

// A commit may have no subject, which --allow-empty-message makes, and the age is
// then all there is to say.
func TestACommitWithNoSubjectIsItsAgeOnATile(t *testing.T) {
	dir, repo := testRepo(t)
	commitFileAt(t, repo, dir, "a.txt", "v1\n", "", time.Now().Add(-3*time.Hour))
	if got := tileValue(t, dir, "commit"); got != "3h ago" {
		t.Errorf("commit = %q", got)
	}
}

// Every line of a tile fits beside its key: the key column is as wide as the
// longest key, and at "working tree" the values had twenty-one cells left.
func TestEveryLineOfATileFitsBesideItsKey(t *testing.T) {
	states := map[string]func(t *testing.T) string{
		"drifted, with a dirty tree": func(t *testing.T) string {
			dir, _ := drifted(t)
			writeFile(t, dir, "a.txt", "v2\n")
			writeFile(t, dir, "x.log", "x\n")
			writeFile(t, dir, "y.log", "y\n")
			return dir
		},
		"unmerged, and the upstream gone": func(t *testing.T) string {
			dir, repo := testRepo(t)
			commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
			trackRemote(t, repo, "master", "origin")
			unmerge(t, repo, dir, "both.txt")
			writeFile(t, dir, "a.txt", "v2\n")
			writeFile(t, dir, "x.log", "x\n")
			return dir
		},
	}
	for name, make := range states {
		t.Run(name, func(t *testing.T) {
			dir := make(t)
			v, err := runOverview(context.Background(), req(t, dir, nil).WithSurface(plugin.SurfaceTUI))
			if err != nil {
				t.Fatal(err)
			}
			kv := v.(view.KeyValue)
			// But for the commit, whose subject is as long as its author made it.
			kv.Pairs = slices.DeleteFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == "commit" })
			var out bytes.Buffer
			if err := cli.Render(&out, kv, cli.Options{Format: cli.Pretty, NoColor: true, Width: tileCells}); err != nil {
				t.Fatal(err)
			}
			if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); len(lines) != len(kv.Pairs) {
				t.Errorf("%d rows drew %d lines in a tile:\n%s", len(kv.Pairs), len(lines), out.String())
			}
		})
	}
}

// The page `enter` opens has the width of the screen, and says each line whole:
// its first section is the terminal's answer and not the tile's.
func TestThePageATileOpensSaysEachLineWhole(t *testing.T) {
	dir, _ := drifted(t)
	writeFile(t, dir, "a.txt", "v2\n")
	v, err := runOverview(context.Background(),
		req(t, dir, map[string]any{"detail": true}).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	page := v.(view.Sections).Items[0].View.(view.KeyValue).Pairs
	if got := valueIn(t, page, "tracking"); got != "origin/master (1 ahead, 1 behind)" {
		t.Errorf("tracking = %q", got)
	}
	if got := valueIn(t, page, "working tree"); got != "1 modified" {
		t.Errorf("working tree = %q", got)
	}
	if got := valueIn(t, page, "last commit"); !strings.Contains(got, "by Ada Lovelace") {
		t.Errorf("last commit = %q, want its author", got)
	}
}
