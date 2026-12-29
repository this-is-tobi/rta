package git

import (
	"encoding/hex"
	"errors"
	"fmt"
	iofs "io/fs"
	"maps"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// treeFiles is a working tree read by whatever names are in it.
//
// **go-git holds a name it reads to what is safe to write on any system.** The filesystem it
// puts over a working tree refuses `\`, which is a separator on Windows, and `git~1`, which is
// .git there, so that no checkout can write into a repository. Nothing here writes, and git
// lists such a file as any other: one directory of that name failed the status of all the rest.
//
// What it refuses for what is on the disk is refused here as well: a path through a directory
// that is a link, which git does not follow, and which leads wherever it was made to.
type treeFiles struct{ billy.Filesystem }

// worktreeOf is the working tree of repo, read so where it is on this machine.
func worktreeOf(repo *git.Repository) (*git.Worktree, error) {
	wt, err := repo.Worktree()
	if store, ok := storageOf(repo); err == nil && ok && store.tree != nil {
		wt.Filesystem = treeFiles{store.tree}
	}
	return wt, err
}

// linked is an error where a directory on the way to name is a link, or cannot be told not to be.
func (f treeFiles) linked(op, name string) error {
	for dir := pathpkg.Dir(filepath.ToSlash(name)); dir != "." && dir != "/"; dir = pathpkg.Dir(dir) {
		info, err := f.Filesystem.Lstat(dir)
		switch {
		case errors.Is(err, iofs.ErrNotExist):
		case err != nil:
			return err
		case info.Mode()&os.ModeSymlink != 0:
			return &iofs.PathError{Op: op, Path: name, Err: fmt.Errorf("%s is a symbolic link", dir)}
		}
	}
	return nil
}

func (f treeFiles) Open(name string) (billy.File, error) {
	return f.OpenFile(name, os.O_RDONLY, 0)
}

func (f treeFiles) OpenFile(name string, flag int, perm os.FileMode) (billy.File, error) {
	if err := f.linked("open", name); err != nil {
		return nil, err
	}
	return f.Filesystem.OpenFile(name, flag, perm)
}

func (f treeFiles) Stat(name string) (os.FileInfo, error) {
	if err := f.linked("stat", name); err != nil {
		return nil, err
	}
	return f.Filesystem.Stat(name)
}

func (f treeFiles) Lstat(name string) (os.FileInfo, error) {
	if err := f.linked("lstat", name); err != nil {
		return nil, err
	}
	return f.Filesystem.Lstat(name)
}

func (f treeFiles) Readlink(name string) (string, error) {
	if err := f.linked("readlink", name); err != nil {
		return "", err
	}
	return f.Filesystem.Readlink(name)
}

func (f treeFiles) ReadDir(name string) ([]os.FileInfo, error) {
	if err := f.linked("readdir", name); err != nil {
		return nil, err
	}
	return f.Filesystem.ReadDir(name)
}

// standIn is the name go-git is given for name: another one where it would refuse to look up a
// directory called so in a tree, and name itself anywhere else.
//
// **A name is held to the same where a commit is read, and there is no other way in.** go-git
// goes into a directory of a tree by its name, and what it says of one it refuses is
// "directory not found". So whatever two sides it compares are given to it under the same
// other names, and what it answers is read back (truePath). One that starts as those do has
// one too, so that no two names are ever given as one.
//
// So has one with a slash in it, which a tree written by hand can hold: read back, its parts
// would be names of their own, and `a/rta-name-62` the `b` of the directory a.
//
// A `..` and a `.git` are left for go-git to refuse: git tracks nothing by those names.
func standIn(name string) string {
	if !strings.HasPrefix(name, standInStart) && !strings.ContainsAny(name, `\/`) && !shortNameOfGit(name) {
		return name
	}
	return standInStart + hex.EncodeToString([]byte(name))
}

const standInStart = "rta-name-"

// shortNameOfGit reports whether Windows may take name for .git: `git~1`, or either of the two
// with what it passes over at the end of a name.
func shortNameOfGit(name string) bool {
	for _, git := range []string{"git~1", gitDirName} {
		if len(name) >= len(git) && strings.EqualFold(name[:len(git)], git) {
			after := name[len(git):]
			return after == "" && git != gitDirName || after != "" && strings.IndexByte(" .:", after[0]) >= 0
		}
	}
	return false
}

// isGitDirName reports whether a system may take name for .git: in letters of another case, as
// macOS does, or with characters in it that its older disks pass over. git tracks nothing by
// any of these names, whatever the system it runs on.
func isGitDirName(name string) bool {
	if len(name) < len(gitDirName) || name[0] != '.' && name[0] < utf8.RuneSelf {
		return false
	}
	return strings.EqualFold(strings.Map(func(r rune) rune {
		if r >= 0x200c && r <= 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x206a && r <= 0x206f || r == 0xfeff {
			return -1
		}
		return r
	}, name), gitDirName)
}

// noFileOf reports whether git keeps no file by path, in any repository: one that leads into
// the git directory or out of the working tree, or that has a name of nothing in it.
//
// **An index, and a tree, can hold one all the same.** Neither is checked as it is read, by git
// or by go-git, only as a file is made of it. The diff read what is on the disk by that path,
// and showed the config of the repository, with what is secret in it, as a file that changed.
func noFileOf(path string) bool {
	for name := range strings.SplitSeq(path, "/") {
		if name == "" || name == "." || name == ".." || isGitDirName(name) {
			return true
		}
	}
	return false
}

// trueName is the name standIn gave name for.
func trueName(name string) string {
	if given, ok := strings.CutPrefix(name, standInStart); ok {
		if real, err := hex.DecodeString(given); err == nil {
			return string(real)
		}
	}
	return name
}

func standInPath(path string) string { return renamedBy(path, standIn) }

func truePath(path string) string { return renamedBy(path, trueName) }

// renamedBy is path with each name in it as of has it.
func renamedBy(path string, of func(string) string) string {
	same := true
	for name := range strings.SplitSeq(path, "/") {
		same = same && of(name) == name
	}
	if same {
		return path
	}
	names := strings.Split(path, "/")
	for i, name := range names {
		names[i] = of(name)
	}
	return strings.Join(names, "/")
}

// trueNames puts each path of status under its true name.
//
// An entry of HEAD with a slash in its name was compared as one name, and what the index and
// the disk have by that path as another: it reads as deleted, beside a file that was added or
// is not tracked. What HEAD has there, by head, and the index, by entryOf, say which it is.
func trueNames(status git.Status, head *headFiles, entryOf func(string) *index.Entry) {
	real, whole := git.Status{}, []string{}
	for path, fs := range status {
		name := truePath(path)
		if name == path {
			continue
		}
		delete(status, path)
		if strings.Count(name, "/") > strings.Count(path, "/") {
			whole = append(whole, name)
		} else {
			real[name] = fs
		}
	}
	maps.Copy(status, real)
	for _, name := range whole {
		fs, was, is := status[name], head.entry(name), entryOf(name)
		switch {
		case is == nil && fs == nil:
			status[name] = &git.FileStatus{Staging: git.Deleted, Worktree: git.Unmodified}
		case fs == nil || fs.Staging != git.Added:
			// markTakenOut has the one that is deleted and not tracked.
		case was != nil && was.Hash == is.Hash && was.Mode == is.Mode:
			if fs.Staging = git.Unmodified; fs.Worktree == git.Unmodified {
				delete(status, name)
			}
		default:
			fs.Staging = git.Modified
		}
	}
}

// trueSide is trueNames for one side of a change.
func trueSide(side *object.ChangeEntry) {
	side.Name, side.TreeEntry.Name = truePath(side.Name), trueName(side.TreeEntry.Name)
}

// standInFiles is a working tree as go-git's status is given it, each name as standIn has it.
// Lstat is left as it is: the one name go-git asks it of there is .gitmodules, which has no other.
type standInFiles struct{ billy.Filesystem }

func (f standInFiles) Open(name string) (billy.File, error) { return f.Filesystem.Open(truePath(name)) }

func (f standInFiles) Readlink(name string) (string, error) {
	return f.Filesystem.Readlink(truePath(name))
}

func (f standInFiles) ReadDir(name string) ([]os.FileInfo, error) {
	infos, err := f.Filesystem.ReadDir(truePath(name))
	for i, info := range infos {
		if name := standIn(info.Name()); name != info.Name() {
			infos[i] = renamed{info, name}
		}
	}
	return infos, err
}
