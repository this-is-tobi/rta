package git

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// lostObject is an object this repository names and does not hold, where it is no
// part of what a clone leaves out on purpose: a shallow clone's history ends before
// what it lacks (commitStore), and a partial clone, of which git fetches the rest as
// it needs it, is refused before anything of it is read (notPartial), as is one that
// borrows what it lacks from another repository (borrowsNone).
//
// **What is lost is not what was never there.** A missing object was read as a path
// HEAD has nothing at, and a repository that had lost the content of one file showed
// that file as a new one.
type lostObject struct{ what string }

func (e *lostObject) Error() string { return e.what + " is missing from this repository" }

func (e *lostObject) Unwrap() error { return plumbing.ErrObjectNotFound }

// lostAs is err, met reading the object h, with what that object is where err is
// that it is missing.
func lostAs(err error, what string, h plumbing.Hash) error {
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return &lostObject{fmt.Sprintf("%s, object %s,", what, h)}
	}
	return err
}

// lostWayOut is what can be done about one. A plain fetch does not bring it back:
// it asks for what is newer than the branches here, which name what is lost.
const lostWayOut = "`git fsck` lists what this repository has lost, and `git fetch --refetch` may bring it back"

// lostMark is the one entry a tree that cannot be read is given (lostTrees), under a
// name git gives none.
const lostMark = "/"

// lostTrees is a repository's objects, with each tree that cannot be read given as one
// that holds lostMark and nothing else.
//
// **go-git reads a directory it has no tree for as the end of the one it is in.** That
// directory and all that is sorted after it went unread, and no error said so: a commit's
// diff left them out, or showed them as added where its parent had lost the tree. With a
// tree in its place the walk goes on, and comes back with a change of lostMark in each
// directory that is lost and that differs, git reading no other. A status is the same walk
// from HEAD to the index, and listed as added what HEAD has.
type lostTrees struct {
	storage.Storer
	// why is why each could not be read, by which the entry it was given is told from
	// one of the same name in a tree written by hand.
	why map[plumbing.Hash]error
	// shut is the tree of each directory given as a file (shutIn).
	shut map[plumbing.Hash]bool
}

func treesOf(s storage.Storer) lostTrees {
	return lostTrees{Storer: s, why: map[plumbing.Hash]error{}, shut: map[plumbing.Hash]bool{}}
}

func (s lostTrees) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	o, err := s.Storer.EncodedObject(t, h)
	if t != plumbing.TreeObject {
		return o, err
	}
	var given object.Tree
	switch {
	case err != nil:
		s.why[h] = err
		given.Entries = []object.TreeEntry{{Name: lostMark, Mode: filemode.Regular, Hash: h}}
	// What is no tree is left for go-git to say.
	case given.Decode(o) != nil || !s.shutIn(&given):
		return o, err
	}
	o = &plumbing.MemoryObject{}
	return o, given.Encode(o)
}

// shutIn gives as a file each directory in t whose name holds a control character, and
// reports whether there is one.
//
// **One such directory stopped the whole walk, which did not say which.** go-git takes
// the name for a file, and to go into a directory looks it up by its name, which it then
// holds to what is safe to write to disk: a status and a commit's diff failed with
// "directory not found". As a file it is one change where it differs, whose name the call
// is refused by (firstControlPath), and in nobody's way where the diff is narrowed to
// another file.
func (s lostTrees) shutIn(t *object.Tree) bool {
	found := false
	for i := range t.Entries {
		if e := &t.Entries[i]; e.Mode == filemode.Dir && hasControlByte(e.Name) {
			e.Mode, s.shut[e.Hash], found = filemode.Regular, true, true
		}
	}
	if found {
		sort.Sort(object.TreeEntrySorter(t.Entries))
	}
	return found
}

// gaveAsFile reports whether e is a directory shutIn gave as a file. By its name as well
// as by its tree: in a tree written by hand that may be the hash of nothing, which is
// what the side of a change that is not there has.
func (s lostTrees) gaveAsFile(e object.TreeEntry) bool {
	return s.shut[e.Hash] && hasControlByte(e.Name)
}

// errShut is why a directory shutIn gives as a file is not compared.
var errShut = errors.New("its name holds a control character")

// between takes out of changes, those from one commit to another read through s, what is
// in a directory that either has lost, and gives each such directory, and each one given
// as a file (shutIn). from is nil where to has no parent.
func (s lostTrees) between(from, to *object.Commit, changes object.Changes) (object.Changes, lostDirs) {
	lost := lostDirs{}
	for _, c := range changes {
		for _, side := range []struct {
			object.ChangeEntry
			of *object.Commit
		}{{c.From, from}, {c.To, to}} {
			if s.gaveAsFile(side.TreeEntry) {
				lost[side.Name] = errShut
				continue
			}
			dir, marked := strings.CutSuffix(side.Name, "/"+lostMark)
			if err := s.why[side.TreeEntry.Hash]; marked && err != nil {
				lost[dir] = lostAs(err, "what "+shortHash(side.of.Hash)+" has in it", side.TreeEntry.Hash)
			}
		}
	}
	if len(lost) == 0 {
		return changes, lost
	}
	return slices.DeleteFunc(changes, func(c *object.Change) bool {
		return s.gaveAsFile(c.From.TreeEntry) || s.gaveAsFile(c.To.TreeEntry) || lost.hold(changePath(c))
	}), lost
}

// takeLost takes out of status, read through lostTrees, what it says is staged of a
// directory of HEAD that could not be read, and gives each such directory to lost.
//
// Every file the index holds there reads as added, with nothing to compare it to. What
// is changed on disk since is still said: that is compared with the index.
func (h *headFiles) takeLost(status git.Status, lost lostDirs) {
	if h == nil {
		return
	}
	for path := range status {
		if dir, marked := strings.CutSuffix(path, "/"+lostMark); marked && h.tree(dir) == nil {
			delete(status, path)
		}
	}
	for path, fs := range status {
		switch {
		case fs.Staging != git.Added || isUnmerged(fs) || !h.lost.hold(path):
		case fs.Worktree == git.Unmodified:
			delete(status, path)
		default:
			fs.Staging = git.Unmodified
		}
	}
	maps.Copy(lost, h.lost)
}

// lostDirs is each directory of a tree that could not be read, by its path, and why.
type lostDirs map[string]error

// hold reports whether path is in one of them.
func (l lostDirs) hold(path string) bool { return beneathAny(l, path) }

// beneathAny reports whether path is in one of dirs.
//
// Cut at each slash rather than walked up with path.Dir, which never comes to an
// end from a path that begins with one. No file git tracks has such a path, and a
// tree written by hand may: git.diff of a repository holding one never answered.
func beneathAny[V any](dirs map[string]V, path string) bool {
	for i := strings.LastIndexByte(path, '/'); i >= 0; i = strings.LastIndexByte(path[:i], '/') {
		if _, found := dirs[path[:i]]; found {
			return true
		}
	}
	return false
}

// String is the tail of a diff naming them, once each, since what changed in one
// cannot be said.
func (l lostDirs) String() string {
	var b strings.Builder
	for _, dir := range slices.Sorted(maps.Keys(l)) {
		fmt.Fprintf(&b, "%s/ not compared: %s\n", dir, unreadable(l[dir]))
	}
	return b.String()
}

// warning is a status's for them.
func (l lostDirs) warning() view.Error {
	var named []string
	for _, dir := range slices.Sorted(maps.Keys(l)) {
		named = append(named, dir+"/ ("+unreadable(l[dir])+")")
	}
	more := ""
	if n := len(named); n > 5 {
		named, more = named[:5], fmt.Sprintf(" and %d more", n-5)
	}
	return view.Error{
		Code: "git.status.lost",
		Message: fmt.Sprintf("%s not compared with HEAD, so what is staged in %s is not listed: %s%s",
			format.CountOf(len(l), "directory"), format.Plural(len(l), "it", "them"), strings.Join(named, ", "), more),
		Hint: lostWayOut,
	}
}
