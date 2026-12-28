package git

import (
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/this-is-tobi/rta/pkg/view"
)

// commitAt stores a commit of the empty tree with these parents, made when seconds
// into a history of its own. Its message tells it from another of the same second.
func commitAt(t *testing.T, repo *git.Repository, message string, when int64, parents ...plumbing.Hash) plumbing.Hash {
	t.Helper()
	sig := object.Signature{Name: "Ada Lovelace", Email: "ada@example.com", When: time.Unix(1_700_000_000+when, 0)}
	return storeObject(t, repo, &object.Commit{Author: sig, Committer: sig, Message: message, ParentHashes: parents})
}

// inMemory is a repository that is only its objects.
func inMemory(t *testing.T) *git.Repository {
	t.Helper()
	repo, err := git.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

// line is n commits, each the parent of the next and a minute older.
func line(t *testing.T, repo *git.Repository, n int) []plumbing.Hash {
	t.Helper()
	commits := make([]plumbing.Hash, 0, n)
	for i := range n {
		commits = append(commits, commitAt(t, repo, "c", int64(i)*60, commits[max(i-1, 0):i]...))
	}
	return commits
}

// someHistory is a repository of a few commits with branches, merges and two roots,
// and some of them made in the same second, which is how a rebase makes its own and
// where the order of a walk is not that of the history. parents is each one's.
func someHistory(t *testing.T, r *rand.Rand) (repo *git.Repository, commits []plumbing.Hash, parents map[plumbing.Hash][]plumbing.Hash) {
	t.Helper()
	repo, parents = inMemory(t), map[plumbing.Hash][]plumbing.Hash{}
	sameSecond := 1 + r.IntN(4)
	for i := range 2 + r.IntN(24) {
		var from []plumbing.Hash
		for range min(i, r.IntN(3)) {
			// Mostly a recent one, as a history is, and now and then any.
			back := 1 + r.IntN(min(i, 4))
			if r.IntN(5) == 0 {
				back = 1 + r.IntN(i)
			}
			from = append(from, commits[i-back])
		}
		c := commitAt(t, repo, strings.Repeat("x", i+1), int64(i/sameSecond), from...)
		commits, parents[c] = append(commits, c), from
	}
	return repo, commits, parents
}

// counted is the distance between two commits by counting the whole history of each,
// which ends at the commits of last.
func counted(parents map[plumbing.Hash][]plumbing.Hash, tip, other plumbing.Hash, last ...plumbing.Hash) (d distance) {
	reached := func(from plumbing.Hash) map[plumbing.Hash]bool {
		all := map[plumbing.Hash]bool{}
		for todo := []plumbing.Hash{from}; len(todo) > 0; {
			c := todo[0]
			todo = todo[1:]
			if !all[c] && !slices.Contains(last, c) {
				todo = append(todo, parents[c]...)
			}
			all[c] = true
		}
		return all
	}
	ours, theirs := reached(tip), reached(other)
	for c := range ours {
		if !theirs[c] {
			d.ahead++
		}
	}
	for c := range theirs {
		if !ours[c] {
			d.behind++
		}
	}
	return d
}

// The walk stops early, and what it says is what counting the two histories whole
// says.
func TestADistanceIsWhatTheWholeHistoriesSay(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // the histories of a test, the same on every run
	for range 2000 {
		repo, commits, parents := someHistory(t, r)
		tip, other := commits[r.IntN(len(commits))], commits[r.IntN(len(commits))]
		if got, want := distanceOf(repo, tip, other), counted(parents, tip, other); got != want {
			t.Fatalf("%d commits: %+v, want %+v", len(commits), got, want)
		}
	}
}

// A fetch with a depth shortens a history whose commits stay here, and git counts to
// where the list ends it. The walk went on past that, and gave counts git does not.
// What it gives now is what git counts, or that nobody can tell.
func TestADistanceEndsWhereTheShallowListSays(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // the histories of a test, the same on every run
	given, cut := 0, 0
	for range 2000 {
		repo, commits, parents := someHistory(t, r)
		last := []plumbing.Hash{commits[r.IntN(len(commits))], commits[r.IntN(len(commits))]}
		if err := repo.Storer.SetShallow(last); err != nil {
			t.Fatal(err)
		}
		tip, other := commits[r.IntN(len(commits))], commits[r.IntN(len(commits))]
		got, gits := distanceOf(repo, tip, other), counted(parents, tip, other, last...)
		switch {
		case got == distance{cut: true}:
			cut++
		case got != gits:
			t.Fatalf("%d commits: %+v, where git counts %+v", len(commits), got, gits)
		case tip != other:
			given++
		}
	}
	if given < 200 || cut < 200 {
		t.Errorf("%d counted and %d cut, too few of one to say anything", given, cut)
	}
}

// The same in a clone git itself shortened, whose old commits are all still here.
func TestTheDistanceOfAShortenedCloneIsGits(t *testing.T) {
	src, repo := testRepo(t)
	for i := range 6 {
		commitFile(t, repo, src, "a.txt", strings.Repeat("x", i+1), "c")
	}
	branch := strings.TrimSpace(byGit(t, src, "branch", "--show-current"))
	for depth, want := range map[string]string{"3": "behind 2", "2": "differs, shallow clone"} {
		dir := filepath.Join(t.TempDir(), "clone")
		byGit(t, src, "clone", "-q", "file://"+src, dir)
		byGit(t, dir, "reset", "-q", "--hard", "HEAD~2")
		byGit(t, dir, "fetch", "-q", "--depth", depth)
		here, err := git.PlainOpen(dir)
		if err != nil {
			t.Fatal(err)
		}
		tip := plumbing.NewHash(strings.TrimSpace(byGit(t, dir, "rev-parse", "HEAD")))
		upstream := plumbing.NewHash(strings.TrimSpace(byGit(t, dir, "rev-parse", "origin/"+branch)))
		if got := drift(here, tip, upstream); got != want {
			t.Errorf("fetched at depth %s: %q, want %q", depth, got, want)
		}
		counts := strings.Join(strings.Fields(byGit(t, dir, "rev-list", "--left-right", "--count", "HEAD...origin/"+branch)), " ")
		if met := counts == "0 2"; met != (want == "behind 2") {
			t.Errorf("fetched at depth %s, git counts %q, and the list says %q", depth, counts, want)
		}
	}
}

// A clone nobody pulled for a while has nothing to push, however far behind it is.
// Past the limit the count is the least there is, and nothing is said of the side
// the walk never came to.
func TestABranchFarBehindIsNotAhead(t *testing.T) {
	repo := inMemory(t)
	commits := line(t, repo, distanceLimit+200)
	newest := commits[len(commits)-1]
	for back, want := range map[int]distance{
		1:                   {behind: 1},
		1400:                {behind: 1400},
		distanceLimit - 1:   {behind: distanceLimit - 1},
		distanceLimit + 150: {behind: distanceLimit, aheadMore: true, behindMore: true},
	} {
		old := commits[len(commits)-1-back]
		if got := distanceOf(repo, old, newest); got != want {
			t.Errorf("%d behind: %+v, want %+v", back, got, want)
		}
		want.ahead, want.behind = want.behind, want.ahead
		if got := distanceOf(repo, newest, old); got != want {
			t.Errorf("%d ahead: %+v, want %+v", back, got, want)
		}
	}
	// A branch with a root of its own was followed to its end, and only the other
	// side was not.
	alone := commitAt(t, repo, "a root of its own", 1<<30)
	if got, want := distanceOf(repo, alone, newest), (distance{ahead: 1, behind: distanceLimit - 1, behindMore: true}); got != want {
		t.Errorf("a side that was followed whole: %+v, want %+v", got, want)
	}
	far := tracking{upstream: "origin/main", short: "origin", distance: distance{behind: distanceLimit, aheadMore: true, behindMore: true}}
	if got := far.String(); got != "origin/main (3000+ behind)" {
		t.Errorf("a terminal says %q", got)
	}
	if got := far.onTile(); got != "3000+ behind origin" {
		t.Errorf("a tile says %q", got)
	}
}

// A walk that is one commit from its answer reads a few commits and not the
// history: it is made for every branch of the list, and for each redraw of a tile.
func TestADistanceReadsNoMoreHistoryThanItCounts(t *testing.T) {
	repo := inMemory(t)
	commits := line(t, repo, 500)
	last := len(commits) - 1
	mine := commitAt(t, repo, "mine", int64(last)*60+90, commits[last-1])
	w := commitWalk{repo: repo, met: map[plumbing.Hash]*walked{}}
	w.reach(mine, ours)
	w.reach(commits[last], theirs)
	w.follow()
	if got := distanceOf(repo, mine, commits[last]); got != (distance{ahead: 1, behind: 1}) {
		t.Errorf("%+v, want one of each", got)
	}
	if len(w.met) > 4 {
		t.Errorf("read %d commits to tell two that share a parent apart", len(w.met))
	}
}

// A shallow clone holds the newest commits and names parents it has not got. Two
// lines that end on such a parent never meet, and the counts they were given were
// of what happens to be here: an old clone, and the one commit fetched since, read
// "2 ahead, 2 behind" in a clone with nothing to push. A line that reaches the other
// before it ends is counted, and so is one whose missing parent is behind both.
func TestAHistoryCutBeforeTheTwoMeetIsNotCounted(t *testing.T) {
	never := plumbing.NewHash("3333333333333333333333333333333333333333")
	neither := plumbing.NewHash("4444444444444444444444444444444444444444")
	dir, repo := testRepo(t)
	cloned := commitAt(t, repo, "cloned", 0, never)
	mine := commitAt(t, repo, "mine", 60, cloned)
	later := commitAt(t, repo, "fetched later", 120, neither)
	sibling := commitAt(t, repo, "a sibling", 180, never)
	cases := map[string]struct {
		tip, other plumbing.Hash
		want       distance
	}{
		"a commit on top of the clone":  {mine, cloned, distance{ahead: 1}},
		"the clone, behind one of its":  {cloned, mine, distance{behind: 1}},
		"two that meet where it is cut": {mine, sibling, distance{ahead: 2, behind: 1}},
		"two that never meet":           {mine, later, distance{cut: true}},
		"the clone and what came after": {cloned, later, distance{cut: true}},
		"a tip that is not here":        {never, later, distance{cut: true}},
		"the same commit":               {later, later, distance{}},
	}
	// As the parents are missing, and then as the list a clone has says so too.
	for _, listed := range [][]plumbing.Hash{nil, {cloned, later, sibling}} {
		if err := repo.Storer.SetShallow(listed); err != nil {
			t.Fatal(err)
		}
		for name, c := range cases {
			if got := distanceOf(repo, c.tip, c.other); got != c.want {
				t.Errorf("%s, %d listed: %+v, want %+v", name, len(listed), got, c.want)
			}
		}
	}

	if err := repo.Storer.SetReference(plumbing.NewHashReference("refs/heads/master", mine)); err != nil {
		t.Fatal(err)
	}
	fetched(t, repo, "origin", "master", later)
	pair := func(kv view.KeyValue) string {
		for _, p := range kv.Pairs {
			if p.Key == "tracking" {
				return p.Value
			}
		}
		return ""
	}
	full, err := runOverview(t.Context(), req(t, dir, nil))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pair(full.(view.KeyValue)), "origin/master (differs, a shallow clone cannot say by how much)"; got != want {
		t.Errorf("tracking = %q, want %q", got, want)
	}
	for _, side := range []string{"ahead", "behind"} {
		if n, there := full.(view.KeyValue).Numbers[side]; there {
			t.Errorf("%s = %v, of two histories nobody could compare", side, n)
		}
	}
	tile, err := compactOverview(t.Context(), req(t, dir, nil), true)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pair(tile.(view.KeyValue)), "differs from origin"; got != want {
		t.Errorf("on a tile, tracking = %q, want %q", got, want)
	}
	if got, want := drift(repo, mine, later), "differs, shallow clone"; got != want {
		t.Errorf("in the list of branches: %q, want %q", got, want)
	}
	if got, want := drift(repo, mine, sibling), "ahead 2, behind 1"; got != want {
		t.Errorf("in the list of branches: %q, want %q", got, want)
	}
}

// A count the walk had no time to finish is a number, the least there are, and the
// side it never came to has none: 0 is that there is nothing to push.
func TestASideNobodyCountedHasNoNumber(t *testing.T) {
	dir, repo := testRepo(t)
	commits := line(t, repo, distanceLimit+50)
	if err := repo.Storer.SetReference(plumbing.NewHashReference("refs/heads/master", commits[0])); err != nil {
		t.Fatal(err)
	}
	fetched(t, repo, "origin", "master", commits[len(commits)-1])
	got := numbersOf(t, req(t, dir, nil))
	if _, there := got["ahead"]; there || got["behind"] != distanceLimit {
		t.Errorf("numbers = %v, want %d behind and no word of ahead", got, distanceLimit)
	}
	if got, want := drift(repo, commits[0], commits[len(commits)-1]), "behind 3000+"; got != want {
		t.Errorf("in the list of branches: %q, want %q", got, want)
	}
}
