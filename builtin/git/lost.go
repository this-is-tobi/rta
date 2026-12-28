package git

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
)

// lostObject is an object this repository names and does not hold, where it is no
// part of what a clone leaves out on purpose: a shallow clone's history ends before
// what it lacks (commitStore), and a partial clone, of which git fetches the rest as
// it needs it, is refused before anything of it is read (notPartial).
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

// lostDirs is each directory of a tree that could not be read, by its path, and why.
type lostDirs map[string]error

// hold reports whether path is in one of them.
//
// Cut at each slash rather than walked up with path.Dir, which never comes to an
// end from a path that begins with one. No file git tracks has such a path, and a
// tree written by hand may: git.diff of a repository holding one never answered.
func (l lostDirs) hold(path string) bool {
	for i := strings.LastIndexByte(path, '/'); i >= 0; i = strings.LastIndexByte(path[:i], '/') {
		if l[path[:i]] != nil {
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
