package git

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// submoduleDepth is how many submodules deep a status follows one inside
// another. Past it the inner one is compared by the commit it is at, and is said not
// to be compared beyond that.
const submoduleDepth = 4

// checkout is what a submodule's directory holds, beside the commit the index records.
type checkout struct {
	// at is the commit checked out, zero where none is: nothing is committed yet, or
	// there is nothing to read it from.
	at plumbing.Hash
	// moved says that this is not the commit the index records, changed that it holds a
	// change of what it tracks, and untracked that it holds a file it does not track.
	moved, changed, untracked bool
	// dirty says that git's diff shows it as changed inside: an untracked file is no
	// reason for it but where git is told to ignore nothing.
	dirty bool
	// unread is why what has changed in it cannot be told, where it cannot.
	unread readThrough
	lost   lostDirs
}

// submodules reads the submodules of one working tree, root, for a status held to budget.
type submodules struct {
	budget  *statusBudget
	req     plugin.Request
	files   *repoFiles
	configs []scopedConfig
	root    string
	disk    *workingFiles
	// depth is how many submodules down root is.
	depth int
}

// compare has status say of each submodule the index records what git says of what is
// on disk: T where that is no directory, M where it is at another commit or holds a
// change, and nothing where there is no checkout in it, which is how a clone leaves one
// until it is initialised, or where git is told to leave it out.
//
// **A submodule is a directory with a repository in it, whoever names it.** `git add .`
// makes one of a checkout inside a checkout, with no .gitmodules, and older git kept a
// submodule's repository in its own directory. go-git knows only one that .gitmodules
// names and .git/modules holds: it read the first as a directory whose submodule was
// deleted and whose files are all untracked, and git.diff showed them, and the second as
// being where the index has it. And of the ones it knows it compares the commit and
// nothing more, so one edited in place read as clean, where `git status` lists ` M lib`.
//
// Each is opened where it is, through files and the gate like the repository holding it
// (openAt), and its own status is taken, held to the same deadline. One that cannot be
// read is said not to be compared, as is one whose HEAD cannot be, and one that has lost a
// directory of its own HEAD, on which git fails, comes with that directory.
//
// git's own switches for it are honoured where this reads them (submoduleIgnore): all
// leaves out whatever is on disk, dirty what is in the checkout, and untracked the files
// nothing tracks in it.
func (s submodules) compare(idx *index.Index, status git.Status, declared map[string]declaredSubmodule) (statusNotes, error) {
	told := statusNotes{through: map[string]readThrough{}, lost: lostDirs{}, checkouts: map[string]checkout{}}
	for _, e := range idx.Entries {
		if _, seen := told.checkouts[e.Name]; seen || e.Mode != filemode.Submodule {
			continue
		}
		if s.budget.past() {
			return told, nil
		}
		ignore := submoduleIgnore(s.configs, declared[e.Name])
		found := s.disk.at(e.Name)
		var c checkout
		replaced := false
		switch {
		case ignore == "all":
		case found == nil:
			// Deleted, which go-git says.
			continue
		case !found.IsDir():
			replaced = true
		case s.disk.checkedOut(e.Name):
			var err error
			if c, err = s.read(e, ignore); err != nil {
				return told, err
			}
		}
		told.checkouts[e.Name] = c
		for dir, why := range c.lost {
			told.lost[e.Name+"/"+dir] = notDiffable("in the submodule " + e.Name + ", " + unreadable(why))
		}
		if e.Stage != 0 {
			// Unmerged, which is what the status says of it.
			continue
		}
		if status[e.Name] == nil {
			status[e.Name] = &git.FileStatus{Staging: git.Unmodified}
		}
		switch {
		case replaced:
			status[e.Name].Worktree = typeChanged
		case c.moved, c.changed, c.untracked:
			status[e.Name].Worktree = git.Modified
		case c.unread != readThrough{}:
			status[e.Name].Worktree = notCompared
			told.through[e.Name] = c.unread
		default:
			unmodified(status, e.Name)
		}
	}
	return told, nil
}

// read is what the checkout of the submodule e holds, ignore being what git is told to
// leave out of it. The error is a refusal of the call.
func (s submodules) read(e *index.Entry, ignore string) (checkout, error) {
	var c checkout
	at := filepath.Join(s.root, filepath.FromSlash(e.Name))
	sub, verr := openAt(s.budget.ctx, s.req, s.files, at, at, readsObjects)
	if verr != nil {
		c.unread.repository = notReadHere(at, verr)
		return c, nil
	}
	defer release(sub)
	if head, err := sub.Head(); err == nil {
		c.at, c.moved = head.Hash(), head.Hash() != e.Hash
	}
	switch {
	case ignore == "dirty":
		return c, nil
	case s.depth >= submoduleDepth:
		// In words that hold for each submodule on the way up to the one that is listed.
		c.unread.repository = fmt.Sprintf("submodules are followed %d deep, and one is deeper than that", submoduleDepth)
		return c, nil
	}
	wt, err := worktreeOf(sub)
	if err != nil {
		c.unread.repository = err.Error()
		return c, nil
	}
	inner, notes, err := worktreeStatusAt(s.budget.ctx, s.budget.deadline, sub, wt, s.req, s.depth+1)
	var refused *view.Error
	if errors.As(err, &refused) {
		return c, err
	}
	// What is missing may be where git finds it and this does not look, and is then
	// not lost.
	elsewhere := ""
	if len(notes.lost) > 0 || errors.Is(err, plumbing.ErrObjectNotFound) {
		if verr := objectsAllHere(sub, at); verr != nil {
			elsewhere = notReadHere(at, verr)
		} else if remotes, err := promisorsOf(s.budget.ctx, s.req, sub); err == nil && len(remotes) > 0 {
			elsewhere = "it is " + partialClone(remotes)
		}
	}
	switch {
	case elsewhere != "":
		c.unread.repository = elsewhere
	case err != nil:
		c.unread.repository = statusFailed("git.status.failed", err).Message
	default:
		c.lost = notes.lost
	}
	for path, fs := range inner {
		deeper := notes.checkouts[path]
		switch {
		case fs.Worktree == git.Unmodified && fs.Staging == git.Unmodified:
		case fs.Staging == git.Untracked,
			fs.Staging == git.Unmodified && deeper.untracked && !deeper.moved && !deeper.changed:
			c.untracked = c.untracked || ignore != "untracked"
		case fs.Staging == git.Unmodified && fs.Worktree == notCompared:
			c.unread = notes.through[path]
		default:
			c.changed = true
		}
	}
	c.dirty = c.changed || c.untracked && ignore == "none"
	return c, nil
}

// notReadHere is why the repository at at, a submodule's, is not read, after the name of
// the submodule: not the path it has on this machine, nor where the gate found it to lead.
func notReadHere(at string, verr *view.Error) string {
	if refusedByTheGate(verr) != nil {
		return refusedBy(verr)
	}
	if why, found := strings.CutPrefix(verr.Message, at+" "); found {
		return "it " + why
	}
	return verr.Message
}
