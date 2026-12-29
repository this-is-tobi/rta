package git

import (
	"container/heap"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// maxLogRead is how many commits one log reads, and logTime how long it goes on reading.
//
// Twenty rows are twenty commits, and with a path they are as many as it takes to find twenty
// that touched it: the whole history, for a file written once and long ago. What is kept of
// each commit is a few hundred bytes, so this many are some tens of megabytes, and the time is
// for a repository whose directories are large. Past either the log says how many it read, and
// lists what it found among them. A variable so a test can lower it.
var maxLogRead = 100_000

const logTime = 10 * time.Second

// errReadEnough stops a walk at maxLogRead or logTime.
var errReadEnough = errors.New("a log reads no more commits than this")

// visited is a commit the walk of a log knows of.
type visited struct {
	dated
	hash plumbing.Hash
	tree plumbing.Hash
	// parents are the ones the walk goes on to: not always all it has (simplified).
	parents []plumbing.Hash
	held    *heldAt
	// read says its fields above are filled, seen that it was in the queue, and queued that it
	// is in it now.
	read, seen, queued bool
	// out says the commit whose history is left out reaches it, and tip that it is that one.
	out, tip bool
}

// heldAt is what a commit has at a path: its kind and content, and neither where it has nothing.
type heldAt struct {
	mode filemode.FileMode
	hash plumbing.Hash
}

// logWalk goes through what a commit reaches as `git rev-list` does: the newest first, and of
// those made in one second the one it met first.
//
// **Its own, since go-git's compares a commit with the wrong one.** With a path, that one
// compared each commit with the next in the list, which is its parent only where a history is
// one line: across two branches, a commit was listed for what the other one had changed.
type logWalk struct {
	commits *commitStore
	path    string // "" for every commit
	met     map[plumbing.Hash]*visited
	queue   newestFirst[*visited]
	order   int
	// open is how many of the queue are not left out, and limited says that any may be.
	open    int
	limited bool
	// more is asked before each commit is read, and says why no more is to be.
	more  func() error
	reads int
	// ended says a commit was read that a shallow clone's history ends at, and lost is one of
	// the history left out that is not here.
	ended bool
	lost  error
	// found is what the log lists so far, oldest the date of the oldest of them, and skewed how
	// many commits were gone through since nothing was left that is newer (done).
	found  []*visited
	oldest time.Time
	skewed int
}

func newLogWalk(ctx context.Context, commits *commitStore, path string) *logWalk {
	w := &logWalk{commits: commits, path: path, met: map[plumbing.Hash]*visited{}}
	deadline := time.Now().Add(logTime)
	w.more = func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if w.reads >= maxLogRead || time.Now().After(deadline) {
			return errReadEnough
		}
		w.reads++
		return nil
	}
	return w
}

// at is what is known of h, which may be nothing yet.
func (w *logWalk) at(h plumbing.Hash) *visited {
	c := w.met[h]
	if c == nil {
		c = &visited{hash: h}
		w.met[h] = c
	}
	return c
}

func (w *logWalk) read(h plumbing.Hash) (*visited, error) {
	c := w.at(h)
	if c.read {
		return c, nil
	}
	if err := w.more(); err != nil {
		return nil, err
	}
	commit, err := object.GetCommit(w.commits, h)
	if err != nil {
		return nil, lostAs(err, "a commit it goes back to", h)
	}
	c.read, c.when, c.tree, c.parents = true, commit.Committer.When, commit.TreeHash, commit.ParentHashes
	w.ended = w.ended || w.commits.last[h]
	return c, nil
}

// enqueue puts h among the commits to go through, once.
func (w *logWalk) enqueue(h plumbing.Hash) error {
	c, err := w.read(h)
	if err != nil || c.seen {
		return err
	}
	w.order++
	c.seen, c.queued, c.order = true, true, w.order
	heap.Push(&w.queue, c)
	if !c.out {
		w.open++
	}
	return nil
}

// enqueueOut is enqueue for a commit whose history is left out. One that is not here ends that
// history and stops nothing, as in git: it is an error only where the log may be wrong for it.
func (w *logWalk) enqueueOut(h plumbing.Hash) error {
	w.leaveOut(h)
	err := w.enqueue(h)
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		w.lost = err
		return nil
	}
	for _, p := range w.at(h).parents {
		w.leaveOut(p)
	}
	return err
}

// leaveOut takes h out of the log, and what is known to be reached from it. A commit is often
// met first by the other side, and its parents gone through by then.
func (w *logWalk) leaveOut(h plumbing.Hash) {
	for todo := []plumbing.Hash{h}; len(todo) > 0; {
		c := w.at(todo[len(todo)-1])
		todo = todo[:len(todo)-1]
		if c.out {
			continue
		}
		c.out = true
		if c.queued {
			w.open--
		}
		todo = append(todo, c.parents...)
	}
}

// step goes through the newest commit of the queue, and lists it where it is to be.
func (w *logWalk) step() error {
	c := heap.Pop(&w.queue).(*visited)
	c.queued = false
	if c.out {
		for _, p := range c.parents {
			if err := w.enqueueOut(p); err != nil {
				return err
			}
		}
		return nil
	}
	w.open--
	same, err := w.simplified(c)
	if err != nil {
		return err
	}
	if !same {
		if w.found = append(w.found, c); len(w.found) == 1 || c.when.Before(w.oldest) {
			w.oldest = c.when
		}
	}
	for _, p := range c.parents {
		if err := w.enqueue(p); err != nil {
			return err
		}
	}
	return nil
}

// simplified reports whether c has at the path what its parents have there, so that a log of
// the path does not list it.
//
// A merge that took the path whole from one parent is followed to that one alone, which is
// how git tells where a file came from: what the other side did with it is not in the file.
// Not to a parent that is left out, which would end the log there, unless it is the commit the
// range begins at; and what a merge has from one like that is no news where it has another.
func (w *logWalk) simplified(c *visited) (same bool, _ error) {
	if w.path == "" {
		return false, nil
	}
	here, err := w.heldBy(c)
	if err != nil {
		return false, err
	}
	if len(c.parents) == 0 {
		return here == heldAt{}, nil
	}
	inside, news, newsOutside := false, false, false
	for _, h := range c.parents {
		p, err := w.read(h)
		if err != nil {
			return false, err
		}
		there, err := w.heldBy(p)
		if err != nil {
			return false, err
		}
		in := !p.out || p.tip
		inside = inside || in
		switch {
		case there == here && in:
			c.parents = []plumbing.Hash{h}
			return true, nil
		case there != here && in:
			news = true
		case there != here:
			newsOutside = true
		}
	}
	if inside {
		return !news, nil
	}
	return !newsOutside, nil
}

// emptyTree is the directory with nothing in it, which git does not tell from none.
var emptyTree = plumbing.ComputeHash(plumbing.TreeObject, nil)

// heldBy is what c has at the path.
func (w *logWalk) heldBy(c *visited) (heldAt, error) {
	if c.held != nil {
		return *c.held, nil
	}
	held := heldAt{filemode.Dir, c.tree}
	if w.path != "." {
		entry, err := entryAt(w.commits, &object.Commit{Hash: c.hash, TreeHash: c.tree}, w.path)
		if err != nil {
			return heldAt{}, err
		}
		if held = (heldAt{}); entry != nil {
			held = heldAt{entry.Mode, entry.Hash}
		}
	}
	switch {
	case held.hash == emptyTree:
		held = heldAt{}
	case held.mode == filemode.Deprecated: // As git wrote a file once, and reads it.
		held.mode = filemode.Regular
	}
	c.held = &held
	return held, nil
}

// listing is what a log lists.
type listing struct {
	commits []plumbing.Hash // the newest first
	// total is how many there are, where the walk came to the end of them and nothing below
	// says that there may be others.
	total int
	// more says there is another commit, past as many as were asked for.
	more bool
	// ended says a shallow clone's history ends before that of the log does.
	ended bool
	// stopped is how many commits were read, where there were more to read than a log reads.
	stopped int
}

// skewRead is how many commits a log goes on through once all that is left is older than what
// it lists, and is left out.
//
// **A commit may be older than its parent**, where a clock was wrong, and one that is listed be
// reached from what is left out by way of such a one, which comes last. git goes on for five
// commits and lists what it has not come to by then. This many are read in some milliseconds.
const skewRead = 1000

// done reports whether the walk is over: where nothing is left out, once more than limit are
// found, and otherwise when what is left to go through can take none of them out.
func (w *logWalk) done(limit int) bool {
	switch {
	case len(w.queue) == 0:
		return true
	case !w.limited:
		return len(w.found) > limit
	case w.open > 0:
		return false
	case len(w.found) == 0:
		return true
	case !w.queue[0].when.Before(w.oldest):
		return false
	}
	w.skewed++
	return w.skewed > skewRead
}

// listCommits lists as many as limit of the commits head reaches, only those that changed what
// is at path where it is not "", and without the ones that without reaches where that is one.
//
// Which those are is known when nothing else is left to go through, so all of a range is read
// before the first commit of it is listed, and it is counted.
func listCommits(ctx context.Context, repo *git.Repository, commits *commitStore, head, without plumbing.Hash, path string, limit int) (listing, error) {
	w := newLogWalk(ctx, commits, path)
	var err error
	if w.limited = !without.IsZero(); w.limited {
		w.at(without).tip = true
		err = w.enqueueOut(without)
	}
	if err == nil {
		err = w.enqueue(head)
	}
	for err == nil && !w.done(limit) {
		err = w.step()
	}
	var l listing
	if errors.Is(err, errReadEnough) {
		l.stopped, err = w.reads, nil
	}
	if err != nil {
		return l, err
	}
	w.found = slices.DeleteFunc(w.found, func(c *visited) bool { return c.out })
	l.more, l.ended = len(w.found) > limit, w.ended
	switch {
	case w.limited:
		// What the last commits here go back to matters where one side alone reaches them.
		l.ended = false
		if (w.ended || w.lost != nil) && !w.at(head).out {
			if l.ended, err = endBeforeTheyMeet(ctx, repo, head, without); err == nil && l.ended {
				err = w.lost
			}
		}
	case l.more:
		l.ended, l.stopped = false, 0
	}
	if !l.ended && l.stopped == 0 && (w.limited || !l.more) {
		l.total = len(w.found)
	}
	for _, c := range w.found[:min(limit, len(w.found))] {
		l.commits = append(l.commits, c.hash)
	}
	return l, err
}
