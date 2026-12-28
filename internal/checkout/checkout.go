// Package checkout reads the git checkout rta was started in: which remotes
// its configuration names, the one the current branch tracks first. It is
// what lets an input declaring plugin.Field.Checkout be filled — `rta github
// pr list` run inside a clone lists that clone's pull requests.
//
// **It reads three small files and opens nothing else.** The `.git` entry
// that marks a checkout's root, the HEAD that says which branch is checked
// out, and the config that names the remotes — never an object, a ref or the
// index, and never git itself, since a repository's config can name programs
// git runs. The decoder is go-git's, which parses and executes nothing.
//
// **And it opens them the way builtin/git does, for the reasons it does.**
// This runs inside every surface, the TUI's included, whenever a capability
// declaring the field is resolved, in whatever directory rta was started in —
// a clone somebody else wrote. So a file is opened only if it is a regular
// one, without blocking: open(2) on a named pipe with no writer waits for one
// for good, and a `.git/config` that is a pipe would have hung rta on its
// first GitHub call. Each is read up to a bound. And every directory the walk
// considers, the git directory a `.git` file points at and the common
// directory a worktree's `commondir` names, is put to allow before anything
// in it is read: over MCP that is the server's path gate, so a checkout
// outside its roots, or a pointer leading out of them, is a checkout this
// server does not know of.
package checkout

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"

	gitconfig "github.com/go-git/go-git/v5/plumbing/format/config"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/this-is-tobi/rta/internal/checkout/remotes"
)

// maxFileBytes bounds what is read of HEAD, a `.git` file, `commondir` and
// the config. A config is a few kilobytes; one that is not is not read.
const maxFileBytes = 1 << 20

// Remotes is a reader of the remotes of the checkout dir is in, for
// remotes.Set: read on its first call and remembered for the life of
// the process, since rta's working directory does not move under it and the
// reader is asked on every resolve of an input that declares the field —
// a TUI form asks on every keystroke.
//
// allow says whether a path may be read; nil allows every one, which is the
// CLI and the TUI, where the person running rta can read their own clone.
func Remotes(dir string, allow func(path string) bool) func() []remotes.Remote {
	if allow == nil {
		allow = func(string) bool { return true }
	}
	return sync.OnceValue(func() []remotes.Remote { return read(dir, allow) })
}

// read is Remotes' answer, uncached: the tracked remote first, then origin,
// then the rest by name, each once and only those whose URL names a
// repository on a server. Nothing at all when dir is in no checkout or the
// checkout cannot be read; a checkout is a convenience, and a broken one is
// a call that names its repository as it would anywhere else.
func read(dir string, allow func(string) bool) []remotes.Remote {
	gitDir, ok := find(dir, allow)
	if !ok {
		return nil
	}
	common := gitDir
	if named, ok := readFile(filepath.Join(gitDir, "commondir"), allow); ok {
		common = against(gitDir, strings.TrimSpace(string(named)))
		if !allow(common) {
			return nil
		}
	}
	raw, ok := readFile(filepath.Join(common, "config"), allow)
	if !ok {
		return nil
	}
	cfg := gitconfig.New()
	if err := gitconfig.NewDecoder(bytes.NewReader(raw)).Decode(cfg); err != nil {
		return nil
	}
	urls := map[string]string{}
	var names []string
	for _, s := range cfg.Section("remote").Subsections {
		if u := s.Option("url"); u != "" {
			if _, seen := urls[s.Name]; !seen {
				names = append(names, s.Name)
			}
			urls[s.Name] = u
		}
	}
	slices.Sort(names)
	order := []string{}
	if b := branch(gitDir, allow); b != "" {
		order = append(order, cfg.Section("branch").Subsection(b).Option("remote"))
	}
	order = append(order, "origin")
	order = append(order, names...)
	var out []remotes.Remote
	seen := map[string]bool{}
	for _, name := range order {
		u, ok := urls[name]
		if !ok || seen[name] {
			continue
		}
		seen[name] = true
		if r, ok := parse(u); ok {
			out = append(out, r)
		}
	}
	return out
}

// find walks up from dir to the first directory holding a `.git`, and
// answers the git directory it names: the `.git` directory itself, or the one
// a `.git` file points at, as a linked worktree's and a submodule's do. The
// walk stops at the first directory allow refuses, as git's own discovery
// stops at a filesystem boundary: a checkout above what may be read is none.
func find(dir string, allow func(string) bool) (string, bool) {
	cur, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	for {
		if !allow(cur) {
			return "", false
		}
		marker := filepath.Join(cur, ".git")
		if info, err := os.Lstat(marker); err == nil {
			switch {
			case info.IsDir():
				return marker, true
			case info.Mode().IsRegular():
				raw, ok := readFile(marker, allow)
				if !ok {
					return "", false
				}
				named, found := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir:")
				if !found {
					return "", false
				}
				gitDir := against(cur, strings.TrimSpace(named))
				return gitDir, allow(gitDir)
			}
			// A .git that is a link, a pipe or anything else is no checkout
			// root git would read without following it somewhere.
			return "", false
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		cur = parent
	}
}

// branch is the branch HEAD has checked out, or "" for a detached HEAD or one
// that cannot be read.
func branch(gitDir string, allow func(string) bool) string {
	raw, ok := readFile(filepath.Join(gitDir, "HEAD"), allow)
	if !ok {
		return ""
	}
	ref, found := strings.CutPrefix(strings.TrimSpace(string(raw)), "ref:")
	if !found {
		return ""
	}
	b, _ := strings.CutPrefix(strings.TrimSpace(ref), "refs/heads/")
	return b
}

// segment is one level of a repository's path, as GitHub and GitLab allow one:
// letters, digits, dot, dash and underscore. Anything else — a space, a
// percent sign, a control character a hostile config could carry — fills
// nothing, rather than reaching a plugin that puts it into a URL.
var segment = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// parse is the server and the repository path a remote URL names, in every
// spelling git takes: https://host/owner/name.git, ssh://git@host:2222/…, and
// the scp-like git@host:owner/name. A local path names no server, and a user
// or a password in the URL is never kept.
func parse(raw string) (remotes.Remote, bool) {
	ep, err := transport.NewEndpoint(strings.TrimSpace(raw))
	if err != nil || ep.Protocol == "file" || ep.Host == "" {
		return remotes.Remote{}, false
	}
	path := strings.Trim(ep.Path, "/")
	path = strings.TrimSuffix(path, ".git")
	if path == "" {
		return remotes.Remote{}, false
	}
	for _, s := range strings.Split(path, "/") {
		if s == "." || s == ".." || !segment.MatchString(s) {
			return remotes.Remote{}, false
		}
	}
	return remotes.Remote{Host: strings.ToLower(ep.Host), Path: path}, true
}

// against is p as a path, resolved against dir when it is relative, as git
// resolves `gitdir:` and `commondir`.
func against(dir, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(dir, p)
}

// readFile reads path if allow lets it and it is a regular file, up to
// maxFileBytes. O_NONBLOCK is what makes the check hold: a pipe opened
// without it blocks before anything can look at what was opened, and a check
// made on the name before opening it judges whatever was there a moment ago.
func readFile(path string, allow func(string) bool) ([]byte, bool) {
	if !allow(path) {
		return nil, false
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxFileBytes {
		return nil, false
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil && !errors.Is(err, io.EOF) || len(raw) > maxFileBytes {
		return nil, false
	}
	return raw, true
}
