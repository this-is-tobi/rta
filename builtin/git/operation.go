package git

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// operation is something git is in the middle of: a rebase that stopped on a
// conflict, a merge nobody has committed.
type operation struct {
	name  string // "rebase", and "" where nothing is half done
	doing string // "rebasing", as it is said beside the branch it is done to
	next  string // the command that goes on, and the one that gives up
	// branch is the branch it is done to, where HEAD does not say: a rebase and a
	// bisect take HEAD off it. "" where HEAD is on it, or it is no branch.
	branch string
	// step is which of the of commits it is at, 0 of 0 where git does not say.
	step, of int
}

// said is the operation as it stands beside the branch: "rebasing 1 of 2".
func (o operation) said() string {
	if o.of == 0 {
		return o.doing
	}
	return fmt.Sprintf("%s %d of %d", o.doing, o.step, o.of)
}

var (
	rebasing    = operation{name: "rebase", doing: "rebasing", next: "git rebase --continue, or --abort to give up"}
	applying    = operation{name: "git am", doing: "applying patch", next: "git am --continue, or --abort to give up"}
	picking     = operation{name: "cherry-pick", doing: "cherry-picking", next: "git cherry-pick --continue, or --abort to give up"}
	reverting   = operation{name: "revert", doing: "reverting", next: "git revert --continue, or --abort to give up"}
	merging     = operation{name: "merge", doing: "merging", next: "git merge --continue, or --abort to give up"}
	bisecting   = operation{name: "bisect", doing: "bisecting", next: "git bisect good or bad, or reset to give up"}
	sequencerOf = map[string]operation{"pick": picking, "p": picking, "revert": reverting}
)

// operationOf is the operation this repository is in the middle of, if any.
//
// It is the fact most worth surfacing and the one least visible: an
// interrupted rebase changes what every other command means, and nothing about
// a branch name, a commit or a file list says it is happening. `git status`
// puts it first for that reason.
//
// Told by the files git leaves, in an order, because more than one can be there:
// a rebase that stopped on a conflict has both a rebase directory and MERGE_HEAD,
// and the useful word is the outer one — "continue the rebase", not "finish the
// merge". `git am` keeps its patches in the directory one of the two ways of
// rebasing does, and marks it as its own: taken for a rebase, it was answered with
// a command git refuses there. And a sequence of picks whose conflict was
// committed by hand has no CHERRY_PICK_HEAD any more, and has the rest of its list,
// which is what `git status` goes by.
//
// Read from the repository directory through go-git's own filesystem handle,
// which is how it stays correct for a worktree or a submodule — where the
// markers are not under the `.git` beside the checkout — and absent for a
// repository cloned into memory, which has no directory and no operation
// either.
func operationOf(repo *git.Repository) operation {
	store, ok := repo.Storer.(*filesystem.Storage)
	if !ok {
		return operation{}
	}
	dir := store.Filesystem()
	line := func(name string) string { return gitDirLine(dir, name) }
	there := func(name string) bool {
		_, err := dir.Stat(name)
		return err == nil
	}
	switch {
	case there("rebase-merge"):
		o := rebasing
		o.branch = branchNamed(line("rebase-merge/head-name"))
		o.step, o.of = stepOf(line("rebase-merge/msgnum"), line("rebase-merge/end"))
		return o
	case there("rebase-apply"):
		o := rebasing
		if there("rebase-apply/applying") {
			o = applying
		} else {
			o.branch = branchNamed(line("rebase-apply/head-name"))
		}
		o.step, o.of = stepOf(line("rebase-apply/next"), line("rebase-apply/last"))
		return o
	case there("CHERRY_PICK_HEAD"):
		return picking
	case there("REVERT_HEAD"):
		return reverting
	case there("MERGE_HEAD"):
		return merging
	}
	if verb, _, _ := strings.Cut(line("sequencer/todo"), " "); sequencerOf[verb].name != "" {
		return sequencerOf[verb]
	}
	if there("BISECT_LOG") {
		o := bisecting
		// The branch's short name, or the commit it began at where it began on none.
		if from := line("BISECT_START"); !isObjectName(from) {
			o.branch = branchNamed("refs/heads/" + strings.TrimPrefix(from, "refs/heads/"))
		}
		return o
	}
	return operation{}
}

// branchNamed is the branch ref names in full, and "" where it is not a name git
// lets a branch have: "detached HEAD", which git writes where a rebase began on no
// branch, and anything else somebody put in the file, which would otherwise be
// said as the name of a branch.
func branchNamed(ref string) string {
	branch, ok := strings.CutPrefix(ref, "refs/heads/")
	if !ok || !refnameInRefspec(branch, false) {
		return ""
	}
	return branch
}

// stepOf is step and of read as the numbers git writes, and 0 of 0 where they are
// not two that go together: either is missing until the first commit is taken up.
func stepOf(step, of string) (n, total int) {
	n, err := strconv.Atoi(step)
	if err != nil {
		return 0, 0
	}
	if total, err = strconv.Atoi(of); err != nil || n < 1 || n > total {
		return 0, 0
	}
	return n, total
}

// gitDirLine is the first line of name, a file of the git directory dir that holds
// a name or a number, and "" where there is none to read or it does not end within
// what a line of one holds (maxHeadBytes). dir opens nothing but a regular file
// (regularFiles), and what is in it is whatever somebody wrote there, so each
// caller reads the line as the one thing it may be.
func gitDirLine(dir billy.Filesystem, name string) string {
	f, err := dir.Open(name)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxHeadBytes))
	if err != nil {
		return ""
	}
	line, _, ended := strings.Cut(string(b), "\n")
	if !ended && len(b) == maxHeadBytes {
		return ""
	}
	return strings.TrimSpace(line)
}
