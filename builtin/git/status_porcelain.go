package git

import (
	"iter"
	"os"
	"path"
	"sort"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
)

// markIntentToAdd tells a path `git add -N` recorded as git tells it: " A",
// not yet in the index with any content, and the whole file new on the
// working-tree side. go-git compares the index entry, which holds the empty
// blob a path recorded this way is given, with HEAD and the disk, and reports
// a staged add with the working copy modified: "AM", which says the file is
// staged and its content is part of the next commit, which it is not.
func markIntentToAdd(idx *index.Index, status git.Status) {
	for _, e := range idx.Entries {
		s, ok := status[e.Name]
		if !e.IntentToAdd || !ok || s.Worktree == git.Deleted {
			continue
		}
		status[e.Name] = &git.FileStatus{Staging: git.Unmodified, Worktree: git.Added}
	}
}

// markTakenOut gives each untracked file its other half where HEAD has a file at
// its path: the deletion that is staged.
//
// **go-git writes the untracked file over the deletion.** `git rm --cached` with
// the file kept is two changes of one path, and git prints both, `D ` for what
// the next commit does and `??` for what is on disk. go-git's status has one
// place for the two and keeps the second, so a commit about to remove a file was
// listed as nothing staged; and where an ignore file covers the path, which is
// what most files are taken out for, as nothing at all.
//
// Both are kept as a D and a ?, a pair git prints for nothing, and read back as
// the two they are (changesOf). It stops where the call's budget runs out, which
// the status is then refused for.
func markTakenOut(repo *git.Repository, status git.Status, budget *statusBudget) {
	head := headFilesOf(repo)
	for p, s := range status {
		if budget.tick() {
			return
		}
		if s.Worktree != git.Untracked {
			continue
		}
		if e := head.entry(p); e != nil && e.Mode != filemode.Dir {
			s.Staging = git.Deleted
		}
	}
}

// takenOut reports whether s is both a staged deletion and an untracked file
// (markTakenOut).
func takenOut(s *git.FileStatus) bool {
	return s.Staging == git.Deleted && s.Worktree == git.Untracked
}

// changesOf is each change status has for paths, in their order: the one of a
// path, or both of one taken out of the index and kept, in the order git prints
// them.
func changesOf(status git.Status, paths []string) iter.Seq2[string, *git.FileStatus] {
	return func(yield func(string, *git.FileStatus) bool) {
		for _, p := range paths {
			s := status[p]
			if takenOut(s) {
				if !yield(p, &git.FileStatus{Staging: git.Deleted, Worktree: git.Unmodified}) {
					return
				}
				s = &git.FileStatus{Staging: git.Untracked, Worktree: git.Untracked}
			}
			if !yield(p, s) {
				return
			}
		}
	}
}

// indexModes is a working tree whose execute bits git is told not to trust
// (trustsFileMode): a tracked file has the one the index records, which is how
// git reads it.
//
// **Given to go-git's status with the file, not taken out of what it lists.**
// A mode that differs has it read the whole file to compare, and on a
// filesystem that keeps no such bit, which is where git turns core.fileMode off,
// that is every file there is.
type indexModes struct {
	billy.Filesystem
	entryOf func(path string) *index.Entry
}

func (f indexModes) ReadDir(dir string) ([]os.FileInfo, error) {
	infos, err := f.Filesystem.ReadDir(dir)
	for i, info := range infos {
		infos[i] = f.asIndexed(path.Join(dir, info.Name()), info)
	}
	return infos, err
}

func (f indexModes) Lstat(name string) (os.FileInfo, error) {
	info, err := f.Filesystem.Lstat(name)
	if err != nil {
		return nil, err
	}
	return f.asIndexed(name, info), nil
}

func (f indexModes) asIndexed(name string, info os.FileInfo) os.FileInfo {
	switch e := f.entryOf(name); {
	case e == nil:
		return info
	case e.Mode == filemode.Executable:
		return fileOfMode{info, info.Mode() | 0o111}
	default:
		return fileOfMode{info, info.Mode() &^ 0o111}
	}
}

// fileOfMode is a file on disk with another mode than its own.
type fileOfMode struct {
	os.FileInfo
	mode os.FileMode
}

func (f fileOfMode) Mode() os.FileMode { return f.mode }

// pairRenames folds a staged delete and a staged add of the same content into
// the one row `git status` shows, "R", with the old name in Extra, as git
// pairs a rename. go-git has no rename detection, so a `git mv` was two rows,
// a D and an A, and read as a file removed and an unrelated one added.
//
// **Only an exact rename is paired.** git pairs a file that was renamed and
// edited too when the two are at least half alike, which takes a diff of
// every candidate pair; what is staged as an identical blob is the common
// case (`git mv`), costs a lookup by hash, and is never wrong, where a
// similarity score is a judgement this table would then have to defend. A
// rename with edits stays a D and an A, as it was.
//
// Each side pairs once: with several candidates of one content, the one with the
// same file name wins, as git prefers it, and then the first in path order. A
// file still at the old name is no part of the move, and stays listed as the
// untracked file it is.
func pairRenames(repo *git.Repository, status git.Status) {
	var added, deleted []string
	for p, s := range status {
		switch {
		case s.Staging == git.Added && s.Worktree != git.Untracked:
			added = append(added, p)
		case s.Staging == git.Deleted && s.Worktree == git.Unmodified, takenOut(s):
			deleted = append(deleted, p)
		}
	}
	if len(added) == 0 || len(deleted) == 0 {
		return
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return
	}
	head, entryOf := headFilesOf(repo), indexLookup(idx)
	sort.Strings(added)
	sort.Strings(deleted)
	gone := map[string][]string{}
	for _, p := range deleted {
		if e := head.entry(p); e != nil && (e.Mode == filemode.Regular || e.Mode == filemode.Executable) {
			gone[e.Hash.String()] = append(gone[e.Hash.String()], p)
		}
	}
	for _, p := range added {
		e := entryOf(p)
		if e == nil || (e.Mode != filemode.Regular && e.Mode != filemode.Executable) {
			continue
		}
		candidates := gone[e.Hash.String()]
		if len(candidates) == 0 {
			continue
		}
		pick := 0
		for i, c := range candidates {
			if path.Base(c) == path.Base(p) {
				pick = i
				break
			}
		}
		old := candidates[pick]
		gone[e.Hash.String()] = append(candidates[:pick:pick], candidates[pick+1:]...)
		status[p] = &git.FileStatus{Staging: git.Renamed, Worktree: status[p].Worktree, Extra: old}
		if takenOut(status[old]) {
			status[old] = &git.FileStatus{Staging: git.Untracked, Worktree: git.Untracked}
			continue
		}
		delete(status, old)
	}
}

// statusPath is how a row names a path: as `git status --porcelain` does, the
// old name first for a rename.
func statusPath(p string, s *git.FileStatus) string {
	if s.Staging == git.Renamed && s.Extra != "" {
		return s.Extra + " -> " + p
	}
	return p
}
