package git

import (
	"encoding/hex"
	"errors"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// nestedRepositories tells which directories of the working tree at root hold a repository
// of their own.
//
// **One that is not tracked is one thing to git, and its files are not listed.** A clone or
// a worktree kept inside a checkout is that, and each of its files was untracked here, and
// shown by git.diff: another project's, in the answer about this one. It is decided as
// git's is_nonbare_repository_dir decides it, by what its .git holds or leads to, so that a
// directory with a .git that is no repository keeps its files listed.
//
// Each place is put to the gate before it is looked at, as openAt does for one that is
// opened, and none is opened here: a .git may lead anywhere, and a caller may write it.
// Where it is not known what is there, since the gate refuses the place, the directory is
// taken for a repository: it is listed either way, and its files are not where git may
// not list them.
type nestedRepositories struct {
	root string
	look *beneathRoots
}

// at reports whether dir, by its path in the working tree, holds one.
func (n nestedRepositories) at(dir string) bool {
	dir = filepath.Join(n.root, filepath.FromSlash(dir))
	dot, verr := n.look.req.Confine("path", filepath.Join(dir, gitDirName))
	if verr != nil {
		return true
	}
	info, err := n.look.Stat(dot)
	if err != nil {
		return !nothingThere(err)
	}
	if !info.Mode().IsRegular() {
		return n.gitDir(dot)
	}
	pointer, err := n.read(dot, maxPointerBytes)
	if err != nil {
		// Whatever it is, git says of one it cannot read.
		return true
	}
	named, isPointer := strings.CutPrefix(pointer, "gitdir: ")
	if named = strings.TrimRight(named, "\r\n"); !isPointer || named == "" || len(named) > maxNamedPath || info.Size() > maxPointerBytes {
		return false
	}
	if dot, verr = n.look.req.Confine("path", against(dir, named)); verr != nil {
		return true
	}
	return n.gitDir(dot)
}

// gitDir reports whether dir, which the gate judged, is what git takes for a git directory
// (is_git_directory): a HEAD that names a branch, there yet or not, or a commit, and the
// objects and the refs, which may be in the directory a worktree's commondir names.
func (n nestedRepositories) gitDir(dir string) bool {
	head, err := n.look.Lstat(filepath.Join(dir, "HEAD"))
	if err != nil {
		return !nothingThere(err)
	}
	if head.Mode()&os.ModeSymlink != 0 {
		in, name, err := n.look.under(filepath.Join(dir, "HEAD"))
		if err != nil {
			return true
		}
		if to, err := in.Readlink(name); err != nil || !strings.HasPrefix(to, "refs/") {
			return false
		}
	} else {
		content, err := n.read(filepath.Join(dir, "HEAD"), 256)
		if err != nil {
			return false
		}
		ref, isRef := strings.CutPrefix(content, "ref:")
		_, notHex := hex.DecodeString(content[:min(len(content), 40)])
		branch := isRef && strings.HasPrefix(strings.TrimLeft(ref, " \t\r\n\v\f"), "refs/")
		if !branch && (len(content) < 40 || notHex != nil) {
			return false
		}
	}
	in, verr := n.look.req.Confine("path", filepath.Join(dir, "commondir"))
	if verr != nil {
		return true
	}
	switch named, err := n.read(in, maxPointerBytes); {
	case err == nil:
		if named = strings.TrimRight(named, "\r\n"); len(named) > maxNamedPath {
			return false
		}
		if dir, verr = n.look.req.Confine("path", against(dir, named)); verr != nil {
			return true
		}
	case !nothingThere(err):
		return true
	}
	for _, sub := range []string{"objects", "refs"} {
		at, verr := n.look.req.Confine("path", filepath.Join(dir, sub))
		if verr != nil {
			return true
		}
		if info, err := n.look.Stat(at); err != nil && nothingThere(err) || err == nil && !info.IsDir() {
			return false
		}
	}
	return true
}

// read is the first limit bytes of the regular file p. Of nothing else: a pipe or a
// terminal in its place is read for as long as somebody writes there, which no deadline
// ends.
func (n nestedRepositories) read(p string, limit int64) (string, error) {
	f, err := n.look.open(p)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", errors.Join(errNotAFile, err)
	}
	content, err := io.ReadAll(io.LimitReader(f, limit))
	return string(content), err
}

// maxNamedPath is the longest path a .git or a commondir can name: no system opens a
// longer one, so git finds nothing there, and the gate is not asked of it.
const maxNamedPath = 4096

// nothingThere reports whether err is that git would find nothing there either, and not
// that this may not look.
func nothingThere(err error) bool {
	return errors.Is(err, iofs.ErrNotExist) || errors.Is(err, iofs.ErrPermission) || errors.Is(err, syscall.ENOTDIR) ||
		errors.Is(err, syscall.ENAMETOOLONG)
}
