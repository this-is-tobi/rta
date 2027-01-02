package git

import (
	"context"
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
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// lostObject is an object this repository names and does not hold: one it has lost, or
// one a partial clone left with its remote, which missingWayOut tells apart. A shallow
// clone's history ends before what it lacks (commitStore), and a repository that borrows
// what it lacks from another one is refused before anything of it is read (borrowsNone).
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

// lostWayOut is what can be done about one that is lost. A plain fetch does not bring it
// back: it asks for what is newer than the branches here, which name what is lost.
const lostWayOut = "`git fsck` lists what this repository has lost, and `git fetch --refetch` may bring it back"

// missingWayOut is what can be done about an object repo names and does not hold.
//
// **In a partial clone it is not lost, and `git fsck` lists nothing.** git left it with a
// remote, and fetches it for whatever command needs it, and what git fetched is here from
// then on. It is asked only once an object is missing, since most answers need none that is.
func missingWayOut(ctx context.Context, req plugin.Request, repo *git.Repository) string {
	remotes, err := promisorsOf(ctx, req, repo)
	if err != nil || len(remotes) == 0 {
		return lostWayOut
	}
	return "this is " + partialClone(remotes) + "; asking git the same brings them here, and " +
		"`git fetch --refetch --no-filter` brings every one"
}

// partialClone is what a repository is that git fetches what it lacks for from remotes.
func partialClone(remotes []string) string {
	return "a partial clone: git fetches the objects it lacks from " + strings.Join(remotes, ", ") +
		" as it needs them, and this reader fetches nothing"
}

// stoppedBy is verr, which says that err stopped a read of repo, with what can be done about
// it where err is that an object is missing.
func stoppedBy(ctx context.Context, req plugin.Request, repo *git.Repository, err error, verr *view.Error) *view.Error {
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return verr.WithHint(missingWayOut(ctx, req, repo))
	}
	return verr
}

// unnamed is err, met reading objects without a word of which, in this reader's words where
// it is go-git's that one is missing.
func unnamed(err error) error {
	if lost := (*lostObject)(nil); errors.Is(err, plumbing.ErrObjectNotFound) && !errors.As(err, &lost) {
		return &lostObject{"an object it needs"}
	}
	return err
}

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
	// seen is how much the entries of the trees given weigh in all (tooMany).
	seen *int
	// at is how long the longest path to each directory is, of those the trees given hold.
	at map[plumbing.Hash]int
	// budget is the status's the trees are read for, nil for a diff of a commit.
	budget *statusBudget
}

func treesOf(s storage.Storer, budget *statusBudget) lostTrees {
	return lostTrees{Storer: s, why: map[plumbing.Hash]error{}, shut: map[plumbing.Hash]bool{},
		seen: new(int), at: map[plumbing.Hash]int{}, budget: budget}
}

// maxTreeEntries bounds the files and directories of the trees that one comparison of two
// commits, or of HEAD and the index, reads.
//
// **How many files a commit has is not bounded by how much space it takes.** A directory
// is one object however often it is held, and one that holds another a few thousand times,
// itself held as often, is a few kilobytes that describe millions of files. go-git makes a
// change of each: a clone of one such repository had git.status, git.diff and git.overview
// take all the memory there was. The largest repositories in the open have half this many.
// A variable so a test can lower it.
//
// A path is held whole for each change too, and a name of any length, or a few thousand
// directories each inside the last, takes as little space: a file whose path is long
// counts as several (weighs).
var maxTreeEntries = 1_000_000

// weighs is what a file or a directory at the end of a path of n bytes counts for in
// maxTreeEntries: a change with a short path takes a few hundred bytes.
func weighs(n int) int { return 1 + n/256 }

// eachName is what a name on a path takes beside its bytes, in the list of them that
// go-git keeps for a change.
const eachName = 16

// errTreeEntries is why no tree is read past maxTreeEntries.
var errTreeEntries = errors.New("more files and directories, or longer paths, than this compares")

// treeTooLarge is the code of the refusal for them, which git.overview says of the working
// tree alone.
const treeTooLarge = "git.tree.toolarge"

// tooMany is whether the trees given had more than maxTreeEntries. go-git reads a directory
// twice, once to list the one that holds it and once to list what it holds, so there are
// more only past twice as many, and the one at the top, which nothing holds, counts twice
// (count).
func (s lostTrees) tooMany() bool { return *s.seen > 2*maxTreeEntries }

// refusal is the refusal of what, whose trees were not read to the end, nil where they
// were: go-git takes one it is given no more of for an empty one.
func (s lostTrees) refusal(what string) *view.Error {
	if !s.tooMany() {
		return nil
	}
	return view.Errorf(treeTooLarge, "%s: a commit has %s", what, errTreeEntries).
		WithHint(treeTooLargeWayOut())
}

func (s lostTrees) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	if t != plumbing.TreeObject {
		return s.Storer.EncodedObject(t, h)
	}
	switch {
	case s.tooMany():
		return nil, errTreeEntries
	case s.budget.past():
		return nil, s.budget.refuse("read", "HEAD")
	}
	o, err := s.Storer.EncodedObject(t, h)
	var given object.Tree
	switch {
	case err != nil:
		s.why[h] = err
		given.Entries = []object.TreeEntry{{Name: lostMark, Mode: filemode.Regular, Hash: h}}
	// What is no tree is left for go-git to say.
	case given.Decode(o) != nil:
		return o, err
	default:
		if s.count(h, &given); s.tooMany() {
			return nil, errTreeEntries
		}
		if !s.shutIn(&given) {
			return o, err
		}
	}
	o = &plumbing.MemoryObject{}
	return o, given.Encode(o)
}

// count adds what t, the tree h names, holds to what the trees given hold in all.
func (s lostTrees) count(h plumbing.Hash, t *object.Tree) {
	above, held := s.at[h]
	for _, e := range t.Entries {
		at := above + len(e.Name) + eachName
		*s.seen += weighs(at)
		if !held {
			*s.seen += weighs(at)
		}
		if e.Mode == filemode.Dir {
			s.at[e.Hash] = max(s.at[e.Hash], at)
		}
	}
}

// shutIn gives as a file each directory in t whose name holds a control character, and by
// another name what go-git would refuse to look up by its own (standIn), and reports whether
// there is one of either.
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
		e := &t.Entries[i]
		if e.Mode == filemode.Dir && hasControlByte(e.Name) {
			e.Mode, s.shut[e.Hash], found = filemode.Regular, true, true
		}
		if name := standIn(e.Name); name != e.Name {
			e.Name, found = name, true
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

// between gives changes, those from one commit to another read through s, their true names
// (standIn), and takes out of them what is in a directory that either has lost. It gives each
// such directory, and each one given as a file (shutIn). from is nil where to has no parent.
func (s lostTrees) between(from, to *object.Commit, changes object.Changes) (object.Changes, lostDirs) {
	lost := lostDirs{}
	for _, c := range changes {
		trueSide(&c.From)
		trueSide(&c.To)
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

// warning is a status's for them, wayOut being what can be done about them.
func (l lostDirs) warning(wayOut string) view.Error {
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
		Hint: wayOut,
	}
}
