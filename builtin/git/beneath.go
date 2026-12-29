package git

import (
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// boundDir is a directory one call reads in: over MCP through an *os.Root, so
// that nothing read through it leaves the directory, and anywhere else by
// name, as git reads.
//
// **A path the gate judged is a name, and what a name leads to can change
// before it is opened.** Every path this package derives — the repository a
// walk found, the git directory a .git file names, its common directory, the
// hooks directory, core.excludesFile, a file an include names — is put to the
// host (plugin.Request.Confine) and then opened by name: go-git through
// go-billy's osfs, this package's own reads through the os package. A caller
// who can write inside the roots, with its own file tools, can swap a
// directory or a file on that path for a link out of them after the
// judgement and before the open, and the open followed it: a git directory
// swapped for a link to another repository's the moment the gate had judged
// it answered git.log, git.diff and git.config from that repository.
// go-billy's chroot resolves the links under its directory itself, and
// refuses one leading out, but opens by name after, and a link swapped in
// between is followed as well; the directory itself it resolves once, when
// it is made, and never again. Its bound mode, osfs.WithBoundOS, is no
// better: it resolves a name in the process with securejoin and opens the
// name it reached, which a swap in between leads out of again, and it reads
// an absolute link inside the directory as though the directory were the top
// of the filesystem, which is not where git reads it.
//
// An *os.Root opens each part of a name from the directory the part before
// it opened, refusing a link that leads out of the directory the root was
// opened on whatever the link says by the time it is read, and holds that
// directory open: a swap of the directory itself, once it is opened, changes
// nothing read through it. The root is opened from the directory of the
// server's roots the path lies under (rootAbove), which a caller cannot swap,
// and the directory from that, so the opening is bounded as well.
//
// **And what is opened through one is held to rta's own state by identity.**
// The gate refuses the state by name, and a hard link under a root to a file
// of it, or the file itself moved onto a name the gate judged, is another
// name for it: git.diff showed an untracked link to the age identity whole,
// and an include of one was read as the repository's config. Each file
// opened through a root is put to the call's bounds (plugin.Bounds.Refuse)
// with its own Stat, taken from the open file, and refused as the gate
// refuses the state's own name (withhold).
type boundDir struct {
	// path is the directory as it was judged, which messages name it by.
	path string
	// root reads it, nil where it is read by name.
	root *os.Root
	// refuse is the call's bounds' refusal of rta's own state, nil where
	// the call has none.
	refuse func(string, iofs.FileInfo) error
}

// bounded reports whether req's reads are bounded to the roots: over MCP,
// where the host confines the paths a call reaches. A terminal reads as git
// reads, by name, wherever a link leads.
func bounded(req plugin.Request) bool { return req.Surface() == plugin.SurfaceMCP }

// inRoot is name as an *os.Root takes it: relative to its directory, "." for
// the directory itself. go-billy hands a name relative to the directory it
// was opened on, and may spell it with a leading separator.
func inRoot(name string) string {
	name = strings.TrimLeft(filepath.ToSlash(name), "/")
	if name == "" {
		return "."
	}
	return name
}

// join is name, as go-billy and a working tree's paths spell it, with a
// forward slash, under d.
func (d boundDir) join(name string) string { return filepath.Join(d.path, filepath.FromSlash(name)) }

func (d boundDir) Stat(name string) (os.FileInfo, error) {
	if d.root == nil {
		return os.Stat(d.join(name))
	}
	return d.root.Stat(inRoot(name))
}

func (d boundDir) Lstat(name string) (os.FileInfo, error) {
	if d.root == nil {
		return os.Lstat(d.join(name))
	}
	return d.root.Lstat(inRoot(name))
}

func (d boundDir) Readlink(name string) (string, error) {
	if d.root == nil {
		return os.Readlink(d.join(name))
	}
	return d.root.Readlink(inRoot(name))
}

// OpenFile opens name with flag, which is only ever a read here.
func (d boundDir) OpenFile(name string, flag int) (*os.File, error) {
	if d.root == nil {
		return os.OpenFile(d.join(name), flag, 0)
	}
	f, err := d.root.OpenFile(inRoot(name), flag, 0)
	if err != nil || d.refuse == nil {
		return f, err
	}
	if err := d.withhold(name, f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// withhold is the call's bounds' refusal of f, opened as name under d, or
// nil: rta's own state, by the identity the open file's own Stat gives,
// whatever name it was opened by. A file that cannot be described is refused
// with the reason, as one that cannot be opened is.
//
// A directory is let through. What is refused is what rta's state holds, and
// a listing is names: git.status and git.diff name the files of rta's state
// inside a versioned home directory, the diff as the gate refuses them, and
// go-git's walk of the working tree, refused the directory, failed the whole
// status. Every file in it is refused when it is opened.
func (d boundDir) withhold(name string, f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() {
		return nil
	}
	return d.refuse(d.join(name), info)
}

// elsewhere reports whether f, the directory name under d, is a directory
// of rta's own state under a name that is not its own — rta's data directory
// moved under a root by another name, or reached by a spelling of its name
// in another case — whose listing is then empty: git sees nothing of it.
//
// Let through by withhold for the walk's sake, such a directory was listed,
// and every file in it that rta had written since the server started was
// diffed whole as a new file: the guard knows those by nothing but where the
// directory was (internal/pathguard's ownState). Refused instead, it would
// fail every status of the tree, as the data directory in its place did.
// The data directory where rta keeps it is listed, as git.status and
// git.diff name what it holds, each file refused as it is opened. What
// cannot be described is not listed.
func (d boundDir) elsewhere(name string, f *os.File) bool {
	if d.refuse == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return true
	}
	path := d.join(name)
	return d.refuse(path, nil) == nil && d.refuse(path, info) != nil
}

// ReadDir is the entries of the directory name, sorted by name, as
// os.ReadDir gives them.
//
// Opened without waiting, as every file here is. os.ReadDir opens a
// directory as one, which a named pipe refuses at once, and an *os.Root
// opens a name as whatever is there: a pipe where a directory was named — a
// core.hooksPath naming one — held open(2) until a writer came, which no
// context can interrupt. It is refused as not a directory instead. Each
// entry's own information is read from the directory the listing opened, not
// by name, where it is read through a root.
func (d boundDir) ReadDir(name string) ([]os.DirEntry, error) {
	f, err := d.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if d.elsewhere(name, f) {
		return nil, nil
	}
	entries, err := f.ReadDir(-1)
	inorder.By(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, err
}

// sub is the directory name under d, read as d is. A root's is opened from
// d's, and closed by whoever closes it.
func (d boundDir) sub(name string) (boundDir, error) {
	if d.root == nil {
		return boundDir{path: d.join(name)}, nil
	}
	root, err := d.root.OpenRoot(onlyADirectory(inRoot(name)))
	if err != nil {
		return boundDir{}, err
	}
	return boundDir{path: d.join(name), root: root, refuse: d.refuse}, nil
}

// Close lets go of the directory a root holds open.
func (d boundDir) Close() {
	if d.root != nil {
		_ = d.root.Close()
	}
}

// onlyADirectory is name, a directory to open as a root, spelled so that it
// opens only if it is one: with the directory itself, ".", after it, a slash
// between them.
//
// **os.OpenRoot and Root.OpenRoot open the last part of a name as whatever
// is there**, and a named pipe waits in open(2) for a writer that never
// comes, which no context can interrupt: a .git file naming a pipe as its
// git directory, or a directory swapped for one as it was opened, held the
// call for good. Every part of a name but the last is opened as a directory,
// which a pipe refuses at once, and "." after it makes it one of those.
func onlyADirectory(name string) string { return name + "/." }

// rootAbove is the directory of the server's roots p lies under: the first
// of the directories on p's way, from the top of the filesystem down, that
// the gate holds in bounds, p itself where that is the first. Where there is
// none, verr is the gate's refusal of p.
//
// **From the top down, and not up from p.** Walking up, the last directory the
// gate holds before it refuses one is the root only while nothing on the way
// changes: a directory under the root that a caller swaps for a link out as
// the walk passes it is refused, and ends the walk below it, at a directory
// the caller can swap again once it is opened by name. The directories above
// a root are no caller's to write, so the first one the gate holds, coming
// down, is the root itself, whatever is done under it meanwhile.
//
// p is taken a part at a time as it is spelled, not cleaned: the gate resolves
// a .. after a link as the kernel does, where cleaning would take the .. off
// the name first. A relative one is taken from the working directory, as the
// gate takes it.
func rootAbove(req plugin.Request, p string) (_ string, verr *view.Error) {
	p = fromWorkingDir(p)
	cur := "/"
	var parts []string
	for _, part := range strings.Split(p, "/") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	for i := 0; ; i++ {
		if _, verr = req.Confine("path", cur); verr == nil {
			return cur, nil
		}
		if i == len(parts) {
			return "", verr
		}
		cur = strings.TrimSuffix(cur, "/") + "/" + parts[i]
	}
}

// fromWorkingDir is p taken from the working directory where it is
// relative, as the gate takes it, and not cleaned: a .. after a link means
// what it means to the kernel (rootAbove).
func fromWorkingDir(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	cwd, err := os.Getwd()
	if err != nil {
		return p
	}
	return cwd + "/" + p
}

// beneathRoots looks at paths the gate judged for one call, each from the
// directory of the server's roots it lies under (rootAbove), opened once for
// the call and closed when it is done, as the call's reads are bounded
// (bounded); by name where they are not.
//
// From the root, and not from the directory each path is in: a walk that
// looks for a repository (repoRoot) asks what git's discovery asks, which
// follows a link at .git wherever it leads, and reading it from a root held
// open at the directory would refuse a link to a sibling that git follows,
// and send the walk on up to a repository above it.
type beneathRoots struct {
	req    plugin.Request
	opened []boundDir
}

// under is the directory p is looked at from, and p's name in it.
//
// A root drawn around a file alone leaves no directory to open it from, and
// the name is no caller's to swap, the directory holding it being outside the
// roots: it is looked at by name.
func (b *beneathRoots) under(p string) (boundDir, string, error) {
	if !bounded(b.req) {
		return boundDir{}, p, nil
	}
	for _, d := range b.opened {
		if rel, err := filepath.Rel(d.path, p); err == nil && !climbsOut(rel) {
			return d, rel, nil
		}
	}
	top, verr := rootAbove(b.req, p)
	if verr != nil {
		return boundDir{}, "", verr
	}
	root, err := os.OpenRoot(onlyADirectory(top))
	if errors.Is(err, syscall.ENOTDIR) && top == p {
		return boundDir{}, p, nil
	}
	if errors.Is(err, iofs.ErrPermission) {
		return b.inner(p, top, err)
	}
	if err != nil {
		return boundDir{}, "", err
	}
	d := boundDir{path: top, root: root, refuse: b.req.Bounds().Refuse}
	b.opened = append(b.opened, d)
	rel, err := filepath.Rel(top, p)
	return d, rel, err
}

// inner is where p is looked at from when top, the outermost root on its
// way, cannot be opened: os.Root goes down a directory by opening it, so a
// root the server may search but not list (mode --x) opens nothing under it.
// A root the operator drew inside that one may still open, and the gate opens
// a path from the deepest root it lies under (plugin.Bounds.Root), so p is
// looked at from that one — only a root the operator named, never a
// directory under the unreadable one that a caller might swap. Where none
// opens, the answer names the root that would not: taken for "no repository
// here", the walk went on up past the root, and the refusal it met named the
// directory above it as outside, which sent the reader the wrong way.
func (b *beneathRoots) inner(p, top string, opening error) (boundDir, string, error) {
	root, _, err := b.req.Bounds().Root(p)
	var refused *view.Error
	if errors.As(err, &refused) {
		return boundDir{}, "", refused
	}
	if err == nil {
		rel, rerr := filepath.Rel(root.Name(), p)
		if rerr == nil && !climbsOut(rel) {
			d := boundDir{path: root.Name(), root: root, refuse: b.req.Bounds().Refuse}
			b.opened = append(b.opened, d)
			return d, rel, nil
		}
		_ = root.Close()
	}
	reason := opening
	var pathErr *iofs.PathError
	if errors.As(opening, &pathErr) {
		reason = pathErr.Err
	}
	return boundDir{}, "", view.Errorf("git.root.unreadable",
		"the root %s cannot be read (%v), so no repository under it can be opened", top, reason).
		WithHint("make it readable to the user this server runs as, or " +
			plugin.AskOperator("mcp serve --root <dir>") + " to serve a directory it can open")
}

func (b *beneathRoots) Stat(p string) (os.FileInfo, error) {
	d, name, err := b.under(p)
	if err != nil {
		return nil, err
	}
	return d.Stat(name)
}

func (b *beneathRoots) Lstat(p string) (os.FileInfo, error) {
	d, name, err := b.under(p)
	if err != nil {
		return nil, err
	}
	return d.Lstat(name)
}

// dir opens the directory p, held open where it is read through a root, and
// closed by the caller.
func (b *beneathRoots) dir(p string) (boundDir, error) {
	d, name, err := b.under(p)
	if err != nil {
		return boundDir{}, err
	}
	sub, err := d.sub(name)
	sub.path = p
	return sub, err
}

// open opens the file p to read it, without waiting on a named pipe.
func (b *beneathRoots) open(p string) (*os.File, error) {
	d, name, err := b.under(p)
	if err != nil {
		return nil, err
	}
	return d.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK)
}

// close lets go of every directory the call opened.
func (b *beneathRoots) close() {
	for _, d := range b.opened {
		d.Close()
	}
	b.opened = nil
}

// openBoundDir opens judged, a directory the gate put back for req, as req's
// reads are bounded (bounded): beneath the root it lies under, over MCP, and
// by name anywhere else. The caller closes it.
func openBoundDir(req plugin.Request, judged string) (boundDir, error) {
	b := beneathRoots{req: req}
	defer b.close()
	return b.dir(judged)
}

// openBoundFile opens judged, a file the gate put back for req, to read it,
// as req's reads are bounded (bounded), without waiting on a named pipe.
func openBoundFile(req plugin.Request, judged string) (*os.File, error) {
	b := beneathRoots{req: req}
	defer b.close()
	return b.open(judged)
}

// openBeneath opens judged, a file inside the roots (readBeneath), as
// openBoundFile does; ledOut is an open refused because the name leads out of
// the roots, which says nothing of the file but that the caller's name is not
// one to read (notRead). err is why it could not be opened otherwise: not
// there, under something that is not a directory, not this user's to read,
// or the gate's refusal for anything but lying outside the roots.
//
// **A link out of the roots to nothing is judged inside them.** The gate
// resolves the links on a name as far as they lead somewhere, and one leading
// nowhere leaves the name as it is spelled, inside the roots; the open,
// following it, is refused for leading out. Where it leads somewhere the gate
// finds the file outside, and it is not read (placeOf): the two had better
// answer alike, or which of them a link names tells whether its far end
// exists.
func openBeneath(req plugin.Request, judged string) (_ *os.File, ledOut bool, _ error) {
	f, err := openBoundFile(req, judged)
	switch verr := refusedByTheGate(err); {
	case err == nil, errors.Is(err, iofs.ErrNotExist), errors.Is(err, syscall.ENOTDIR),
		errors.Is(err, iofs.ErrPermission):
		return f, false, err
	case verr != nil && verr.Code != outsideTheRoots:
		return nil, false, verr
	}
	return nil, true, err
}

// filePlace is where a file of config, or a file config names, lies for one
// call, which decides whether it is read, and how (placeOf).
type filePlace int

const (
	// readByName is every file at a terminal, and over MCP a file outside the
	// roots whose name, and every link on its way, stays outside them all the
	// way to it (throughRoots): the operator's, read by name, as git reads it.
	readByName filePlace = iota
	// readBeneath is a file inside the roots over MCP, by whatever name it
	// was reached: one a caller can write, read where the gate judged it,
	// from the directory of the roots it lies under (openBoundFile).
	readBeneath
	// notRead is a file outside the roots over MCP named through a directory
	// inside them, as it is spelled or where a link on the way leads, a link
	// there among them: a name the caller can make lead anywhere, so what it
	// leads to is not looked at. So is one the caller's own config names.
	notRead
	// refused is a file the gate refuses for anything but lying outside the
	// roots — rta's own state or configuration among them — which refuses
	// the call, as the gate refuses the path however little of the file an
	// answer would show.
	refused
)

// placeOf is where the file p lies for req, and the name to read it by: the
// gate's judgement of p, its links resolved, for a file inside the roots, and
// p as it is named otherwise. refusal is the gate's refusal of p, over MCP,
// for every place but readBeneath.
//
// **Where the name lies counts as much as where the file does.** A file
// outside the roots reached through a directory inside them, ~/.gitconfig
// a link to elsewhere under a root drawn around the home directory, is at
// the far end of a link the caller can remake to lead anywhere, and reading
// what it leads to told whether any file on the machine exists and parses as
// config, as an include of that file did.
//
// writes is whether the caller can write the config that names p, whose word opens nothing
// outside the roots, however it is reached. So how it is reached is not looked at: that
// asks the gate about each part of p, and a line the caller had written of a few thousand
// held the call for as long as it was made to be.
func placeOf(req plugin.Request, p string, writes bool) (read string, where filePlace, refusal *view.Error) {
	if !bounded(req) {
		return p, readByName, nil
	}
	judged, verr := req.Confine("path", p)
	switch {
	case verr == nil:
		return judged, readBeneath, nil
	case verr.Code != outsideTheRoots:
		return p, refused, verr
	}
	if writes || throughRoots(req, p) {
		return p, notRead, verr
	}
	return p, readByName, verr
}

// maxLinks is how many links a name is followed through before throughRoots
// stops following it, as Linux's open(2) stops (MAXSYMLINKS): past them the
// open fails anyway, and a loop is not followed for good.
const maxLinks = 40

// throughRoots reports whether the name p, followed as open(2) follows it,
// passes through a directory inside the server's roots on its way: a part of
// p itself, or of what a link on the way says.
//
// **The directories on p's own spelling are not all of it.** ~/.gitconfig a
// link to the copy a dotfiles repository keeps under ~/work, served with a
// root of ~/work, is outside the roots all the way as it is spelled, and led
// into them by the operator's own link: the copy there, which the caller can
// write, swapped for a link to any file on the machine, had the gate find
// ~/.gitconfig outside the roots, and it was read by name as the operator's,
// wherever the caller's link led, a file that did not parse as config
// refusing every call. What the operator's links say, and every directory
// outside the roots, no caller can change, so a name that stays outside them
// all the way now stays so when it is opened; one that enters them at any
// point is the caller's to lead anywhere from there.
func throughRoots(req plugin.Request, p string) bool {
	p = fromWorkingDir(p)
	cur := "/"
	pending := strings.Split(p, "/")
	for links := 0; len(pending) > 0; {
		part := pending[0]
		pending = pending[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		if _, verr := req.Confine("path", cur); verr == nil {
			return true
		}
		next := filepath.Join(cur, part)
		target, err := os.Readlink(next)
		if err != nil {
			cur = next
			continue
		}
		if links++; links > maxLinks {
			return false
		}
		if filepath.IsAbs(target) {
			cur = "/"
		}
		pending = append(strings.Split(target, "/"), pending...)
	}
	return false
}

// repoFiles opens the directories one call reads a repository from (openAt),
// as the call's reads are bounded (bounded), and closes those it holds open
// when the call is done.
type repoFiles struct {
	req    plugin.Request
	mu     sync.Mutex
	opened []boundDir
}

// at is judged, a directory of the repository the gate put back, as go-git
// reads it: through an *os.Root over MCP (rootFiles), and by name anywhere else
// (hostFiles).
func (o *repoFiles) at(judged string) (billy.Filesystem, error) {
	if !bounded(o.req) {
		return hostFilesAt(judged), nil
	}
	d, err := openBoundDir(o.req, judged)
	if err != nil {
		return nil, err
	}
	o.keep(d)
	return rootFiles{dir: d, files: o}, nil
}

func (o *repoFiles) keep(d boundDir) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.opened = append(o.opened, d)
}

// close lets go of every directory the call opened.
func (o *repoFiles) close() {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, d := range o.opened {
		d.Close()
	}
	o.opened = nil
}

// hostFiles is go-billy's osfs, but for a listing that something goes from while it is
// made.
//
// **osfs answers that the whole directory is not there.** It asks for each entry's
// information once it has the names, and one that has gone by then fails the listing with
// the error a directory that is missing has. go-git reads that as a directory with nothing in
// it: beside a build, whose temporary files come and go, git.status said that every file of
// the project was deleted, and a branch or a pack may be missed in the same way while git
// writes the lock file next to it. What is still there is listed, as git lists it.
type hostFiles struct{ billy.Filesystem }

func hostFilesAt(dir string) hostFiles { return hostFiles{osfs.New(dir)} }

func (f hostFiles) ReadDir(name string) ([]os.FileInfo, error) {
	infos, err := f.Filesystem.ReadDir(name)
	if !errors.Is(err, iofs.ErrNotExist) {
		return infos, err
	}
	// By name, a link and all: osfs refuses one that leads out of the directory it was opened
	// on before it lists anything, and not as one that is not there.
	entries, err := boundDir{path: f.Root()}.ReadDir(name)
	if err != nil {
		return nil, err
	}
	return infosOf(entries)
}

// Chroot is the directory name under f, listed as f is.
func (f hostFiles) Chroot(name string) (billy.Filesystem, error) {
	below, err := f.Filesystem.Chroot(name)
	if err != nil {
		return nil, err
	}
	return hostFiles{below}, nil
}

// infosOf is the information of each of entries, but for what has gone since they were
// listed.
func infosOf(entries []os.DirEntry) ([]os.FileInfo, error) {
	infos := make([]os.FileInfo, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		switch {
		case errors.Is(err, iofs.ErrNotExist):
			continue
		case err != nil:
			return nil, err
		}
		infos = append(infos, info)
	}
	return infos, nil
}

// rootFiles is a go-billy filesystem over a boundDir read through an
// *os.Root: what go-git reads a repository through over MCP, in place of
// osfs. It writes nothing, as regularFiles, which it is read through, writes
// nothing either.
type rootFiles struct {
	dir   boundDir
	files *repoFiles
}

func (f rootFiles) Open(name string) (billy.File, error) { return f.OpenFile(name, os.O_RDONLY, 0) }

func (f rootFiles) OpenFile(name string, flag int, _ os.FileMode) (billy.File, error) {
	if flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0 {
		return nil, &iofs.PathError{Op: "open", Path: name, Err: errReadOnly}
	}
	file, err := f.dir.OpenFile(name, flag)
	if err != nil {
		return nil, err
	}
	return rootFile{File: file, name: name}, nil
}

func (f rootFiles) Stat(name string) (os.FileInfo, error)  { return f.dir.Stat(name) }
func (f rootFiles) Lstat(name string) (os.FileInfo, error) { return f.dir.Lstat(name) }
func (f rootFiles) Readlink(name string) (string, error)   { return f.dir.Readlink(name) }
func (f rootFiles) Join(elem ...string) string             { return filepath.Join(elem...) }
func (f rootFiles) Root() string                           { return f.dir.path }

// ReadDir is what go-billy's osfs gives for a listing: each entry's
// information, sorted by name.
func (f rootFiles) ReadDir(name string) ([]os.FileInfo, error) {
	entries, err := f.dir.ReadDir(name)
	if err != nil {
		return nil, err
	}
	return infosOf(entries)
}

// Chroot is the directory name under f, opened from f's own: a git
// directory's modules/ holds a submodule's repository, which go-git opens
// this way.
func (f rootFiles) Chroot(name string) (billy.Filesystem, error) {
	d, err := f.dir.sub(name)
	if err != nil {
		return nil, err
	}
	f.files.keep(d)
	return rootFiles{dir: d, files: f.files}, nil
}

func (f rootFiles) Create(name string) (billy.File, error) {
	return nil, &iofs.PathError{Op: "create", Path: name, Err: errReadOnly}
}

func (f rootFiles) TempFile(dir, _ string) (billy.File, error) {
	return nil, &iofs.PathError{Op: "createtemp", Path: dir, Err: errReadOnly}
}

func (f rootFiles) Rename(from, _ string) error {
	return &iofs.PathError{Op: "rename", Path: from, Err: errReadOnly}
}

func (f rootFiles) Remove(name string) error {
	return &iofs.PathError{Op: "remove", Path: name, Err: errReadOnly}
}

func (f rootFiles) MkdirAll(name string, _ os.FileMode) error {
	return &iofs.PathError{Op: "mkdir", Path: name, Err: errReadOnly}
}

func (f rootFiles) Symlink(_, link string) error {
	return &iofs.PathError{Op: "symlink", Path: link, Err: errReadOnly}
}

// rootFile is a file rootFiles opened, named as go-billy's own files are
// named, by the name it was opened by. Nothing here writes, and the lock git
// takes only to write is refused with it.
type rootFile struct {
	*os.File
	name string
}

func (f rootFile) Name() string  { return f.name }
func (f rootFile) Lock() error   { return &iofs.PathError{Op: "lock", Path: f.name, Err: errReadOnly} }
func (f rootFile) Unlock() error { return nil }

// worktreeDir is the directory the working tree wt of a repository openAt
// opened is read from, for this package's own reads of it beside go-git's:
// the directory it is held open by over MCP, and its name anywhere else.
//
// go-git hands a working tree back wrapped in a filesystem of its own, which
// passes on no method of the one it wraps but Chroot: the directory itself,
// asked for through that, is the rootFiles openAt made, opened once more from
// the directory it holds. Over MCP anything else is refused rather than read
// by name, which is the read this exists to replace.
func worktreeDir(req plugin.Request, wt *git.Worktree) (boundDir, error) {
	if !bounded(req) {
		return boundDir{path: wt.Filesystem.Root()}, nil
	}
	fs, err := wt.Filesystem.Chroot(".")
	if err != nil {
		return boundDir{}, err
	}
	for {
		switch f := fs.(type) {
		case regularFiles:
			fs = f.Filesystem
		case rootFiles:
			return f.dir, nil
		default:
			return boundDir{}, fmt.Errorf("the working tree at %s is not read from the directory the gate judged",
				wt.Filesystem.Root())
		}
	}
}
