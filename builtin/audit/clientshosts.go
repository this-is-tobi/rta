package audit

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/pathin"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
)

// Where looking a path up calls another host.
//
// A repository chooses the target of its links, and the paths that its files name. Under /net the
// automounter takes the next name for a host's and asks that host, so an audit of the repository
// would be what tells its author that somebody has it. The clients do go there: that is what the
// audit is to say, and not to do.

const (
	// maxLinkHops is as many links as filepath.EvalSymlinks follows, and several times what a
	// kernel does.
	maxLinkHops = 255
	// maxLinkPath is the longest path that Linux opens, and macOS's is shorter.
	maxLinkPath = 4096
	// maxLinkShown is how much of a path a row has: a target may be a thousand characters.
	maxLinkShown = 300
	// mostLinkReads is how many bytes of names and targets a run remembers.
	mostLinkReads = 4 << 20
)

// hostDirs are the directories that an automounter has a host's files in by the host's name, as
// lower case has them, and the one of macOS's that is inside another in front of that. Each is there
// only where somebody set it up.
var hostDirs = []string{"/net", "/network/servers", "/network", "/afs"}

// volumeNames is how many names each way takes that macOS has to the first directory of a volume, by
// the first of them: /.nofollow/<path>, /.resolve/<number>/<path> and /.vol/<device>/2/<path>.
var volumeNames = map[string]int{"/.nofollow": 1, "/.resolve": 2, "/.vol": 3}

// isVolumeName reports whether at is the first name of one of those. Nothing there is followed: which
// volume a number is, and whose directory a file's own number is, no text says, and a repository
// that spells its path like that is not to be read by the name behind it either.
func isVolumeName(at string) bool { return volumeNames[strings.ToLower(at)] > 0 }

// fromRoot is path without a name of macOS's for the root directory in front of it, by its text alone.
func fromRoot(path string) string {
	const data = "/System/Volumes/Data"
	if len(path) > len(data) && path[len(data)] == '/' && strings.EqualFold(path[:len(data)], data) {
		return path[len(data):]
	}
	if !strings.HasPrefix(path, "/.") {
		return path
	}
	parts := strings.Split(path, "/")
	if names := volumeNames[strings.ToLower("/"+parts[1])]; names > 0 && len(parts) > names+1 {
		return "/" + strings.Join(parts[names+1:], "/")
	}
	return path
}

// hostDirOf is the one of hostDirs that path is or is in, however path is spelled, and the name of the
// host that it is on, "" for the directory itself. Both are "" for what is on none.
func hostDirOf(path string) (dir, host string) {
	low := strings.ToLower(fromRoot(path))
	for _, dir := range hostDirs {
		if rest, is := strings.CutPrefix(low, dir); is && (rest == "" || rest[0] == '/') {
			host, _, _ = strings.Cut(strings.TrimPrefix(rest, "/"), "/")
			return dir, host
		}
	}
	return "", ""
}

// callsAHost reports whether path is in a directory where looking a name up has the automounter ask
// for the host of that name, or is that directory.
func callsAHost(path string) bool {
	dir, _ := hostDirOf(path)
	return dir != ""
}

// hostOf is the directory of the host that path is on, "" for none.
func hostOf(path string) string {
	dir, host := hostDirOf(path)
	if host == "" {
		return ""
	}
	return dir + "/" + host
}

// namesHosts reports whether every name in dir is a host's, so that looking there for a file of a
// client's would call the host of that file's name. The way up from a project that is on another
// host goes by it.
func namesHosts(dir string) bool { return callsAHost(dir) && hostOf(dir) == "" }

// localFiles are the files of c for a session in wd, without the ones it would have where every name
// is a host's. Nobody named those, so nothing is to be said of them.
func localFiles(c *aicli.Client, env aicli.Env, wd string) []aicli.File {
	return slices.DeleteFunc(c.FilesIn(env, wd), func(f aicli.File) bool {
		return f.Place == aicli.InProject && namesHosts(strings.TrimSuffix(f.At, "/"+f.Path))
	})
}

// refusedPath is what rta does not open, and why.
type refusedPath struct{ path, why string }

func (e *refusedPath) Error() string {
	return textclean.Name(format.Clip(e.path, maxLinkShown)) + " " + e.why
}

// isRefused reports whether err is rta's own refusal and not the machine's: a client opens the
// file all the same, so whoever looks for what is in it has to say that it was not looked at.
func isRefused(err error) bool {
	var refused *refusedPath
	return errors.As(err, &refused)
}

// followed is a link on the way to a file: the directory it is in, and what it leads to.
type followed struct{ in, to string }

// linkReads is what is at each name on the way to a file, read once: the files that a run of the
// audit looks for are in a few directories, and each of those is many names away from the root.
//
// It belongs to one run and ends with it. A dashboard and an MCP server audit for days, and more than
// once at a time, and what is remembered past a run would hide a link that somebody has changed since.
//
// It has what was read, and never that it may be read: that is asked each time and in front of it,
// since it depends on who asks and on the way there (followedTo).
type linkReads struct {
	had map[string]linkRead
	// room is what is left of mostLinkReads. A repository says how many names there are and how long
	// they get, and past that each is read again.
	room     int
	readlink func(string) (string, error)
}

type linkRead struct {
	target string
	err    error
}

// readAnew has no room and so remembers nothing, for whoever looks for a file or two and is no run of
// the audit. nil is the same.
var readAnew = &linkReads{readlink: os.Readlink}

func newLinkReads() *linkReads {
	return &linkReads{had: map[string]linkRead{}, room: mostLinkReads, readlink: os.Readlink}
}

// link is the target of the link at at, or why there is none.
func (l *linkReads) link(at string) (string, error) {
	if l == nil {
		l = readAnew
	}
	link, had := l.had[at]
	if !had {
		link.target, link.err = l.readlink(at)
		if size := len(at) + len(link.target); size <= l.room {
			l.room -= size
			l.had[at] = link
		}
	}
	return link.target, link.err
}

// asksAHost is the refusal to open path where that has a host called, by its own name or by a
// link on the way to it: a file of a repository can be a link, and so can a directory it is in.
// Nil for one that calls none, or one that is called for anyway (isCalledFor). A way that is too
// long to follow is refused as well, since nobody can say what it calls, and so is one by another name
// of the root's (isVolumeName).
//
// named are directories that the person's own files name: whoever reads for one of those files has
// them read on the hosts they are on.
func (l *linkReads) asksAHost(path string, named ...string) error {
	_, err := l.followedTo(path, func(at string, way []followed) bool {
		return l.isCalledFor(at, way) || slices.ContainsFunc(named, func(dir string) bool { return hostOf(dir) == hostOf(at) })
	})
	return err
}

// followedTo is where path leads, or the refusal to go there: at each step to a name of a host's,
// called says whether that one is called for anyway.
//
// path is taken as it is written, as the kernel takes it, and not as filepath.Clean has it:
// behind a link to a directory, `..` is where that directory is.
func (l *linkReads) followedTo(path string, called func(at string, way []followed) bool) (string, error) {
	if !filepath.IsAbs(path) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		path = wd + "/" + path
	}
	var way []followed
	at, rest := "/", strings.Split(path, "/")
	for steps := 0; len(rest) > 0; steps++ {
		if steps > maxLinkPath || len(rest) > maxLinkPath || len(way) > maxLinkHops {
			return "", &refusedPath{path, "has more links and directories on the way to it than rta follows"}
		}
		name := rest[0]
		rest = rest[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			at = filepath.Dir(at)
			continue
		}
		in := at
		at = filepath.Join(in, name)
		refused := func(why string) (string, error) {
			// With what is behind it, which says whose host it is.
			return "", &refusedPath{strings.Join(append([]string{at}, rest...), "/"), why}
		}
		if isVolumeName(at) {
			return refused("goes by a name that macOS has for the root directory, which rta does not follow")
		}
		if namesHosts(at) {
			// It can be a link itself, and what is in it is told by this name alone.
			continue
		}
		if callsAHost(at) && !called(at, way) {
			return refused("is on another host, which rta does not call for a file that names it")
		}
		target, err := l.link(at)
		if err != nil {
			continue
		}
		if at = in; filepath.IsAbs(target) {
			at = "/"
		}
		way = append(way, followed{in, filepath.Join(at, target)})
		rest = append(strings.Split(target, "/"), rest...)
	}
	return at, nil
}

// isCalledFor reports whether the host that at is on is one that is gone to whatever a repository
// says. It is a host and not a directory that this is about: once one is called, a repository has
// nobody told anything by a second file of it.
func (l *linkReads) isCalledFor(at string, way []followed) bool {
	if isNear(at, way) {
		return true
	}
	// A client's own directory can be a link, and that can be a repository's.
	home, _ := os.UserHomeDir()
	return slices.ContainsFunc(clientsDirs(machine(home)), func(dir string) bool {
		to, err := l.followedTo(dir, isNear)
		return err == nil && hostOf(to) == hostOf(at)
	})
}

// isNear reports whether at is on the host of the person's home directory, of the directory rta is
// run in, of one that a client keeps its own files in as the person's variables have it, or of
// what a link of the person's own on the way leads to: they keep a file of theirs on another host,
// and it is theirs to have it read there.
func isNear(at string, way []followed) bool {
	isOn := func(dir string) bool { return hostOf(dir) == hostOf(at) }
	home, _ := os.UserHomeDir()
	wd, _ := os.Getwd()
	homes, wds := withResolved(home), withResolved(wd)
	return slices.ContainsFunc(homes, isOn) || slices.ContainsFunc(wds, isOn) ||
		slices.ContainsFunc(clientsDirs(machine(home)), isOn) ||
		slices.ContainsFunc(way, func(link followed) bool { return isOn(link.to) && isTheirs(link.in, homes, wds[0]) })
}

// isTheirs reports whether what is in dir is the person's own and not of something they have in
// front of them, for a session in wd. What is in a repository came with it. An archive has none
// that says so, and somebody can be anywhere in what they unpacked: so what is around wd is
// theirs from the home directory on, or from one of a client's in it.
func isTheirs(dir string, homes []string, wd string) bool {
	clients := make([]string, 0, 2*len(aicli.Clients())*len(homes))
	for _, home := range homes {
		clients = append(clients, clientsDirs(aicli.Env{Home: home})...)
	}
	isOwn := func(dir string) bool {
		return slices.Contains(clients, dir) || slices.ContainsFunc(homes, func(home string) bool { return isUnder(dir, home) })
	}
	if root := repositoryOf(os.Lstat, dir); root != "" && !isOwn(root) {
		return false
	}
	for ; !isOwn(dir); dir = filepath.Dir(dir) {
		if dir == "/" || isUnder(dir, wd) {
			return false
		}
	}
	return true
}

// clientsDirs are the directories that the clients keep their own files in on env's machine.
func clientsDirs(env aicli.Env) []string {
	var dirs []string
	for _, c := range aicli.Clients() {
		for _, dir := range []string{c.HomeIn(env), c.DataIn(env)} {
			if dir != "" {
				dirs = append(dirs, dir)
			}
		}
	}
	return dirs
}

// withResolved is dir with its links resolved, where it has any, and as given. It asks nobody first,
// and is for the directories that isNear goes by.
func withResolved(dir string) []string {
	if resolved, err := filepath.EvalSymlinks(dir); err == nil && resolved != dir {
		return []string{resolved, dir}
	}
	return []string{dir}
}

// These are what the clients' files are read with, whoever wrote them, and what one of them names.

func (l *linkReads) stat(path string, named ...string) (fs.FileInfo, error) {
	if err := l.asksAHost(path, named...); err != nil {
		return nil, err
	}
	return os.Stat(path)
}

func (l *linkReads) read(path string, most int) ([]byte, error) {
	if err := l.asksAHost(path); err != nil {
		return nil, err
	}
	return pathin.ReadFile(path, most)
}

func (l *linkReads) open(path string, named ...string) (*os.File, error) {
	if err := l.asksAHost(path, named...); err != nil {
		return nil, err
	}
	f, _, err := pathin.OpenFile(path)
	return f, err
}

func (l *linkReads) list(path string, named ...string) ([]os.DirEntry, error) {
	if err := l.asksAHost(path, named...); err != nil {
		return nil, err
	}
	return os.ReadDir(path)
}

// resolved is path with its links resolved.
func (l *linkReads) resolved(path string, named ...string) (string, error) {
	if err := l.asksAHost(path, named...); err != nil {
		return "", err
	}
	// Most of the places that a client reads are not there, which is one question and not one for
	// each directory on the way.
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}
