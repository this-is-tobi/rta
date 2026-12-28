package checkout

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/checkout/remotes"
)

// Every spelling git takes for a remote names one server and one path, and
// a local path or a path no forge allows names nothing.
func TestParseReadsEverySpellingOfARemote(t *testing.T) {
	for raw, want := range map[string]remotes.Remote{
		"https://github.com/acme/api.git":              {Host: "github.com", Path: "acme/api"},
		"https://github.com/acme/api":                  {Host: "github.com", Path: "acme/api"},
		"https://github.com/acme/api/":                 {Host: "github.com", Path: "acme/api"},
		"https://user:secret@GitHub.com/acme/api.git":  {Host: "github.com", Path: "acme/api"},
		"git@github.com:acme/api.git":                  {Host: "github.com", Path: "acme/api"},
		"ssh://git@gitlab.corp:2222/group/sub/app.git": {Host: "gitlab.corp", Path: "group/sub/app"},
		"git://example.org/team/tool":                  {Host: "example.org", Path: "team/tool"},
	} {
		if got, ok := parse(raw); !ok || got != want {
			t.Errorf("parse(%q) = %+v, %v; want %+v", raw, got, ok, want)
		}
	}
	for _, raw := range []string{
		"/srv/git/api.git",
		"../api",
		"file:///srv/git/api.git",
		"https://github.com/",
		"https://github.com/acme/../secrets",
		"https://github.com/acme/a%20b",
		"https://github.com/acme/a b",
		"",
	} {
		if got, ok := parse(raw); ok {
			t.Errorf("parse(%q) = %+v, want nothing", raw, got)
		}
	}
}

// repo writes a checkout under a fresh directory: its .git, a HEAD and a
// config. Nothing of the machine's own checkouts is read, and allowed keeps
// the walk inside the test's directory, so a .git above the temporary one
// changes nothing.
func repo(t *testing.T, head, config string) (dir string, allowed func(string) bool) {
	t.Helper()
	top := t.TempDir()
	dir = filepath.Join(top, "work")
	write(t, filepath.Join(dir, ".git", "HEAD"), head)
	write(t, filepath.Join(dir, ".git", "config"), config)
	return dir, within(top)
}

func within(top string) func(string) bool {
	return func(p string) bool { return p == top || strings.HasPrefix(p, top+string(filepath.Separator)) }
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

const cloned = `[core]
	repositoryformatversion = 0
[remote "origin"]
	url = git@github.com:me/api.git
	fetch = +refs/heads/*:refs/remotes/origin/*
[remote "upstream"]
	url = https://github.com/acme/api.git
[remote "backup"]
	url = https://gitlab.com/acme/api.git
[remote "local"]
	url = /srv/git/api.git
[branch "main"]
	remote = upstream
	merge = refs/heads/main
`

// The remote the checked-out branch tracks comes first, then origin, then the
// rest by name: the repository being worked on is the one its branch pulls
// from, and in a fork that is upstream, not the fork.
func TestTheTrackedRemoteComesFirst(t *testing.T) {
	dir, allowed := repo(t, "ref: refs/heads/main\n", cloned)
	got := read(dir, allowed)
	want := []remotes.Remote{
		{Host: "github.com", Path: "acme/api"},
		{Host: "github.com", Path: "me/api"},
		{Host: "gitlab.com", Path: "acme/api"},
	}
	if len(got) != len(want) {
		t.Fatalf("remotes = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("remote %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	// A branch tracking nothing, or a detached HEAD, starts at origin.
	dir, allowed = repo(t, "3f2a9c1d0000000000000000000000000000beef\n", cloned)
	if got := read(dir, allowed); len(got) == 0 || got[0].Path != "me/api" {
		t.Errorf("detached: remotes = %+v, want origin first", got)
	}
}

// The walk goes up from where rta was started, as git's does, and stops where
// allow stops it: a checkout above what may be read is none.
func TestTheWalkGoesUpAndStopsWhereAllowStops(t *testing.T) {
	dir, allowed := repo(t, "ref: refs/heads/main\n", cloned)
	deep := filepath.Join(dir, "cmd", "api")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := read(deep, allowed); len(got) == 0 {
		t.Error("nothing found from a directory inside the checkout")
	}
	if got := read(deep, within(deep)); got != nil {
		t.Errorf("found %+v above what may be read", got)
	}
}

// A linked worktree's .git is a file naming its git directory, whose commondir
// names where the config is kept; both are followed, and both are put to
// allow first.
func TestALinkedWorktreeReadsTheCommonConfig(t *testing.T) {
	top := t.TempDir()
	main := filepath.Join(top, "main")
	write(t, filepath.Join(main, ".git", "config"), cloned)
	write(t, filepath.Join(main, ".git", "worktrees", "feat", "HEAD"), "ref: refs/heads/feat\n")
	write(t, filepath.Join(main, ".git", "worktrees", "feat", "commondir"), "../..\n")
	wt := filepath.Join(top, "feat")
	write(t, filepath.Join(wt, ".git"), "gitdir: "+filepath.Join(main, ".git", "worktrees", "feat")+"\n")
	if got := read(wt, within(top)); len(got) == 0 || got[0].Path != "me/api" {
		t.Errorf("worktree: remotes = %+v, want origin first", got)
	}
	// The same worktree, where only it may be read: its pointer leads out.
	if got := read(wt, within(wt)); got != nil {
		t.Errorf("followed a pointer out of what may be read: %+v", got)
	}
}

// A config that is a named pipe is no config: opened the way git's own files
// usually are, it would wait for a writer for good, and rta with it.
func TestAPipeForAConfigIsNoneAndDoesNotHang(t *testing.T) {
	dir, allowed := repo(t, "ref: refs/heads/main\n", "")
	config := filepath.Join(dir, ".git", "config")
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(config, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan []remotes.Remote, 1)
	go func() { done <- read(dir, allowed) }()
	select {
	case got := <-done:
		if got != nil {
			t.Errorf("remotes = %+v from a pipe", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reading a checkout whose config is a pipe did not return")
	}
}

// A .git or a config that is a link is not followed: git's discovery would
// read wherever it led, and that is a place nobody judged.
func TestALinkedConfigIsNotFollowed(t *testing.T) {
	dir, allowed := repo(t, "ref: refs/heads/main\n", "")
	elsewhere := filepath.Join(filepath.Dir(dir), "elsewhere")
	write(t, elsewhere, cloned)
	config := filepath.Join(dir, ".git", "config")
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, config); err != nil {
		t.Fatal(err)
	}
	if got := read(dir, allowed); got != nil {
		t.Errorf("remotes = %+v through a link", got)
	}
}

// A config past the bound is not read; one that does not parse is none.
func TestAConfigTooLargeOrUnreadableIsNone(t *testing.T) {
	dir, allowed := repo(t, "ref: refs/heads/main\n", cloned+strings.Repeat("#", maxFileBytes))
	if got := read(dir, allowed); got != nil {
		t.Errorf("remotes = %+v from an oversized config", got)
	}
	dir, allowed = repo(t, "ref: refs/heads/main\n", "[remote \"origin\"\n\turl = git@github.com:me/api.git\n")
	if got := read(dir, allowed); got != nil {
		t.Errorf("remotes = %+v from a config that does not parse", got)
	}
}

// Remotes reads once: rta's working directory does not move under it, and it
// is asked on every keystroke of a form.
func TestRemotesReadsOnce(t *testing.T) {
	dir, allowed := repo(t, "ref: refs/heads/main\n", cloned)
	asked := 0
	counting := func(p string) bool { asked++; return allowed(p) }
	r := Remotes(dir, counting)
	first := r()
	n := asked
	if second := r(); len(second) != len(first) || asked != n {
		t.Errorf("read again: %d asks, then %d", n, asked)
	}
}
