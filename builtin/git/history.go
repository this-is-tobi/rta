package git

import (
	"container/heap"
	"context"
	"errors"
	"slices"
	"time"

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
	// read says its fields above are filled, and seen that it was in the queue.
	read, seen bool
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
	queued  int
	// more is asked before each commit is read, and says why no more is to be.
	more  func() error
	reads int
	// ended says a commit was read that a shallow clone's history ends at.
	ended bool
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
	w.queued++
	c.seen, c.order = true, w.queued
	heap.Push(&w.queue, c)
	return nil
}

// step goes through the newest commit of the queue, and gives it where the log lists it. It
// gives one beside an error as well: that one was found before its parents were read.
func (w *logWalk) step() (*visited, error) {
	c := heap.Pop(&w.queue).(*visited)
	same, err := w.simplified(c)
	if err != nil {
		return nil, err
	}
	listed := c
	if same {
		listed = nil
	}
	for _, p := range c.parents {
		if err := w.enqueue(p); err != nil {
			return listed, err
		}
	}
	return listed, nil
}

// simplified reports whether c has at the path what its parents have there, so that a log of
// the path does not list it.
//
// A merge that took the path whole from one parent is followed to that one alone, which is
// how git tells where a file came from: what the other side did with it is not in the file.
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
	for _, h := range c.parents {
		p, err := w.read(h)
		if err != nil {
			return false, err
		}
		there, err := w.heldBy(p)
		if err != nil {
			return false, err
		}
		if there == here {
			c.parents = []plumbing.Hash{h}
			return true, nil
		}
	}
	return false, nil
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
	// more says there is another commit, past as many as were asked for.
	more bool
	// ended says it goes on past the commits a shallow clone holds.
	ended bool
	// stopped is how many commits were read, where there were more to read than a log reads.
	stopped int
}

// listCommits lists as many as limit of the commits head reaches, only those that changed
// what is at path where it is not "".
func listCommits(ctx context.Context, commits *commitStore, head plumbing.Hash, path string, limit int) (listing, error) {
	w := newLogWalk(ctx, commits, path)
	var l listing
	err := w.enqueue(head)
	for err == nil && len(w.queue) > 0 && len(l.commits) <= limit {
		var c *visited
		if c, err = w.step(); c != nil {
			l.commits = append(l.commits, c.hash)
		}
	}
	if errors.Is(err, errReadEnough) {
		l.stopped, err = w.reads, nil
	}
	if l.more = len(l.commits) > limit; l.more {
		l.commits = slices.Clip(l.commits[:limit])
	}
	l.ended = w.ended
	return l, err
}
