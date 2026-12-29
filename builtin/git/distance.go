package git

import (
	"container/heap"
	"context"
	"fmt"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// distanceLimit bounds how many commits a distance is counted over.
//
// A distance is a walk over history, and history has no bound. Past this it is said
// as the least it is, since "3000+ behind" and "12000 behind" lead to the same next
// command, and a tile that is read again on a timer does not walk a hundred
// thousand commits of a repository somebody left open.
const distanceLimit = 3000

// distance is how far a branch and what it tracks have gone from each other.
type distance struct {
	ahead, behind int
	// aheadMore and behindMore say the walk stopped at distanceLimit with commits of
	// that side still to follow, so its count is the least there are. With none
	// counted it is not known that there are any, and nothing is said of that side.
	aheadMore, behindMore bool
	// cut says the two do not meet in the history that is here, so nothing was
	// counted. A shallow clone has the newest commits, and not where they come from.
	cut bool
}

// side is which of the two commits another is reached from.
type side uint8

const (
	ours side = 1 << iota
	theirs
	both = ours | theirs
)

// distanceOf counts the commits reached from tip and not from other, and the other
// way about, as `git rev-list --left-right --count` does: one walk from the two at
// once, the newest commit first, until every line still to follow is reached from
// both.
//
// **Each side used to be counted alone, against the newest thousand commits of the
// other.** A branch further behind than that was not among them, so its own history
// counted as ahead: one with nothing to push and 1400 commits to pull read "100
// ahead, 500+ behind", and what follows from that is a push. It read those thousand
// commits, on both sides, to say "1 ahead" too, for each branch of the list and
// each time a tile was drawn.
//
// Nor is a commit counted that is named and not here. The newest commit of a shallow
// clone has a parent nobody fetched, and one fetched later has another: in a clone
// four behind, each side had two commits, one of them absent, and it read "2 ahead,
// 2 behind". Where the two histories end before they meet, nothing here can tell
// what is ahead of what.
//
// **A history ends where the shallow list says, whatever is still here** (commitStore).
// A fetch with a depth shortens one whose commits stay, git counts to the end the list
// gives it, and this went on to count what git no longer reads. The parents of a listed
// commit are taken as commits that are not here: the two histories meet at one that both
// sides reach, and nothing is counted past one that a single side does.
func distanceOf(repo *git.Repository, tip, other plumbing.Hash) distance {
	if tip == other {
		return distance{}
	}
	w, err := walkFrom(repo, tip, other)
	if err != nil {
		return distance{cut: true}
	}
	followed := w.follow()
	if w.cut() {
		return distance{cut: true}
	}
	var d distance
	for _, c := range followed {
		switch c.from {
		case ours:
			d.ahead++
		case theirs:
			d.behind++
		}
	}
	for _, c := range w.queue {
		d.aheadMore = d.aheadMore || c.from == ours
		d.behindMore = d.behindMore || c.from == theirs
	}
	return d
}

// cut reports whether the two histories end, in what is here, before they meet.
func (w *commitWalk) cut() bool {
	beyond := map[plumbing.Hash]side{}
	for _, c := range w.met {
		if c.absent && c.from != both {
			return true
		}
		for _, parent := range c.beyond {
			beyond[parent] |= c.from
		}
	}
	for _, from := range beyond {
		if from != both {
			return true
		}
	}
	return false
}

// endBeforeTheyMeet is cut, of two commits.
func endBeforeTheyMeet(ctx context.Context, repo *git.Repository, tip, other plumbing.Hash) (bool, error) {
	w, err := walkFrom(repo, tip, other)
	if err != nil {
		return false, err
	}
	w.followTo(ctx, maxLogRead)
	return w.cut(), ctx.Err()
}

// known reports whether n, the count of one side, says something of it: it does,
// but for the 0 of a side the walk stopped before it could follow.
func known(n int, more bool) bool { return n > 0 || !more }

// atLeast is a count as it is said: "3", and "3000+" for the least there are.
func atLeast(n int, more bool) string {
	if more {
		return fmt.Sprintf("%d+", n)
	}
	return fmt.Sprintf("%d", n)
}

// dated is when a commit was made, and how many a walk had met before it: git goes first to
// the one it met first, of two made in the same second.
type dated struct {
	when  time.Time
	order int
}

func (d dated) date() dated { return d }

// walked is a commit the walk met.
type walked struct {
	dated
	parents []plumbing.Hash
	// beyond is the parents of a commit the history ends at, which are not followed.
	beyond []plumbing.Hash
	from   side
	// followed says its parents were given what it is reached from.
	followed bool
	// absent is a commit another names as its parent and the repository has not got.
	absent bool
}

type commitWalk struct {
	repo  *git.Repository
	last  map[plumbing.Hash]bool // where the history ends (commitStore)
	met   map[plumbing.Hash]*walked
	queue newestFirst[*walked] // what was met and is not followed, but for the absent
	order int                  // of the last commit it was given to (dated)
	apart int                  // how many of the queue are reached from one side alone
}

// walkFrom is the walk of one commit's history, and of those of the others beside it.
func walkFrom(repo *git.Repository, tip plumbing.Hash, others ...plumbing.Hash) (*commitWalk, error) {
	commits, err := commitsOf(repo)
	if err != nil {
		return nil, err
	}
	w := &commitWalk{repo: repo, last: commits.last, met: map[plumbing.Hash]*walked{}}
	w.reach(tip, ours)
	for _, other := range others {
		w.reach(other, theirs)
	}
	return w, nil
}

// follow takes the commits of the queue in order, the newest first, until there is
// nothing more to find or distanceLimit of them were.
func (w *commitWalk) follow() []*walked {
	return w.followTo(context.Background(), distanceLimit)
}

// followTo is follow, to a limit of its own and for as long as ctx lasts.
func (w *commitWalk) followTo(ctx context.Context, limit int) []*walked {
	var followed []*walked
	for len(w.queue) > 0 && len(followed) < limit && ctx.Err() == nil && !w.settled(followed) {
		c := heap.Pop(&w.queue).(*walked)
		c.followed = true
		if c.from != both {
			w.apart--
		}
		followed = append(followed, c)
		for _, parent := range c.parents {
			w.reach(parent, c.from)
		}
	}
	return followed
}

// settled reports whether the walk has nothing more to find: what is left to follow
// is reached from both sides, and is older than whatever was followed. One as old as
// the last may still be above a commit that was counted, which is common: a rebase
// writes all of its commits in one second.
func (w *commitWalk) settled(followed []*walked) bool {
	if len(followed) == 0 || w.apart > 0 {
		return false
	}
	return w.queue[0].when.Before(followed[len(followed)-1].when)
}

// reach notes that h is reached from s, and so is everything it was followed to: a
// commit is met first by the side that has the newer commits above it, and the
// other may come to it when its ancestors are counted already.
func (w *commitWalk) reach(h plumbing.Hash, s side) {
	for todo := []plumbing.Hash{h}; len(todo) > 0; {
		h, todo = todo[len(todo)-1], todo[:len(todo)-1]
		c, met := w.met[h]
		switch {
		case !met:
			c = &walked{from: s}
			w.met[h] = c
			commit, err := w.repo.CommitObject(h)
			if err != nil {
				c.absent = true
				continue
			}
			c.when, c.parents = commit.Committer.When, commit.ParentHashes
			if w.last[h] {
				c.parents, c.beyond = nil, c.parents
			}
			w.order++
			c.order = w.order
			heap.Push(&w.queue, c)
			if s != both {
				w.apart++
			}
		case c.from|s != c.from:
			c.from |= s
			switch {
			case c.followed:
				// Gone through before the other side came to it, it is one git goes back to
				// (mergeBases).
				w.order++
				c.order = w.order
				todo = append(todo, c.parents...)
			case !c.absent:
				w.apart--
			}
		}
	}
}

// newestFirst is a heap of commits with the newest at its head.
type newestFirst[C interface{ date() dated }] []C

func (q newestFirst[C]) Len() int { return len(q) }
func (q newestFirst[C]) Less(i, j int) bool {
	a, b := q[i].date(), q[j].date()
	return a.when.After(b.when) || a.when.Equal(b.when) && a.order < b.order
}
func (q newestFirst[C]) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *newestFirst[C]) Push(c any)   { *q = append(*q, c.(C)) }
func (q *newestFirst[C]) Pop() any {
	last := len(*q) - 1
	c := (*q)[last]
	*q = (*q)[:last]
	return c
}
