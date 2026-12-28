package git

import (
	"fmt"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// commitStore is a repository's objects with its history ended where git ends
// it: a commit the repository's shallow list names is read as one with no
// parent.
//
// **go-git keeps that list and never reads it.** A clone made with a depth,
// which is what most CI jobs are given, holds the newest commits and lists the
// last of them in .git/shallow, and the commit itself still names the parent
// nobody fetched. go-git went to read it, so git.log failed whole with "object
// not found" in a clone git prints the commits of, before its first row in one
// of depth 1, and so did the diff of that last commit, which git shows as adding
// every file it holds.
//
// Decided by the list and not by the parent being missing, as git decides it. A
// parent missing from anywhere else is an object the repository has lost, and
// stays the error it is. And a parent may be there behind a listed commit,
// where a fetch with a depth shortened a history that was whole: git stops at
// the listed commit all the same.
type commitStore struct {
	storer.EncodedObjectStorer
	// last is the listed commits, but for a root commit once it is read: a
	// clone may be just as deep as its history, and that one ends nothing.
	last map[plumbing.Hash]bool
	// ended says a listed commit was read, and that it does name a parent: what
	// was walked is not the whole of the history.
	ended bool
}

func commitsOf(repo *git.Repository) (*commitStore, error) {
	listed, err := repo.Storer.Shallow()
	if err != nil {
		return nil, err
	}
	s := &commitStore{EncodedObjectStorer: repo.Storer, last: make(map[plumbing.Hash]bool, len(listed))}
	for _, h := range listed {
		s.last[h] = true
	}
	return s, nil
}

func (s *commitStore) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	o, err := s.EncodedObjectStorer.EncodedObject(t, h)
	if err != nil || !s.last[h] {
		return o, err
	}
	var c object.Commit
	if err := c.Decode(o); err != nil {
		return nil, err
	}
	if c.NumParents() == 0 {
		delete(s.last, h)
		return o, nil
	}
	s.ended = true
	c.ParentHashes = nil
	parentless := &plumbing.MemoryObject{}
	if err := c.Encode(parentless); err != nil {
		return nil, err
	}
	return lastCommitHere{parentless, h}, nil
}

// lastCommitHere is a commit without its parents, under the name it has with
// them, which is the one git gives it.
type lastCommitHere struct {
	*plumbing.MemoryObject
	name plumbing.Hash
}

func (c lastCommitHere) Hash() plumbing.Hash { return c.name }

// historyOf walks the commits reached from head, the newest first, only those
// that changed a path touched takes where it is not nil, and gives the store
// they are read from, which knows by the end of the walk whether the history
// goes on past what is here. go-git's Repository.Log is these two walkers over
// the repository's own store, where a shallow clone's history has no end.
func historyOf(repo *git.Repository, head plumbing.Hash, touched func(string) bool) (object.CommitIter, *commitStore, error) {
	commits, err := commitsOf(repo)
	if err != nil {
		return nil, nil, err
	}
	newest, err := object.GetCommit(commits, head)
	if err != nil {
		return nil, nil, err
	}
	iter := object.NewCommitIterCTime(newest, nil, nil)
	if touched != nil {
		iter = object.NewCommitPathIterFromIter(touched, iter, false)
	}
	return iter, commits, nil
}

// shallowHistory says that the history goes on past the last commit shown and
// that this clone does not hold the rest, in place of the total, which would say
// that the commits shown are all there are (olderCommits).
//
// Not advisory, and the table does not say it has more, where a log stopped at
// its limit is both: no input brings a row that is not here, and a surface told
// there is more offers to ask for it.
func shallowHistory() view.Error {
	return view.Error{
		Code:    "git.log.shallow",
		Message: "this is a shallow clone: the history continues past the commits it holds",
		Hint:    "`git fetch --unshallow` brings the rest of it here",
	}
}

// shallowBlame is shallowHistory for a blame, of which as many lines as it is given
// carry a commit this clone's history ends at: they are in that commit, and it may
// not be the one that wrote them.
func shallowBlame(lines int) view.Error {
	said := shallowHistory()
	said.Code = "git.blame.shallow"
	said.Message += fmt.Sprintf(", and %s may be older than the commit shown for %s",
		format.CountOf(lines, "line"), format.Plural(lines, "it", "them"))
	return said
}
