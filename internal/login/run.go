package login

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/procgroup"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/pkg/view"
)

// patience is how long a program is given to answer, a renewal over the network
// and a keychain that asks its owner among what it may be doing. A call with less
// time of its own stops waiting sooner.
var patience = time.Minute

// inherited is what a program asked for a login is started with, of what rta's own
// environment holds.
//
// **A list of what crosses, because of what must not.** Each of these programs
// answers with a token of its environment before the login it holds, and gh answers
// so for any server it is asked about: with GH_ENTERPRISE_TOKEN set, a token made
// for one server is what it prints for every other. The variables that do this
// today can be named, and the next version's cannot, so a variable crosses by being
// here and not by being left off a list. The server either program is pointed at,
// and the CI job token glab takes one from, are left behind the same way.
//
// What is here is where the program finds its login (its home and its own
// directory, the session's keyring) and how it reaches the server that renews it
// (the proxy and the certificates a network needs, as a plugin is given them).
var inherited = []string{
	"PATH", "HOME", "USER", "LOGNAME", "TMPDIR", "TZ", "LANG",
	"XDG_CONFIG_HOME", "XDG_CONFIG_DIRS", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR",
	"DBUS_SESSION_BUS_ADDRESS",
	"GH_CONFIG_DIR", "GLAB_CONFIG_DIR",
	"SSL_CERT_FILE", "SSL_CERT_DIR",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
}

func environment(own []string) []string {
	out := make([]string, 0, len(inherited))
	for _, kv := range own {
		name, _, _ := strings.Cut(kv, "=")
		if slices.Contains(inherited, name) || strings.HasPrefix(name, "LC_") {
			out = append(out, kv)
		}
	}
	return out
}

// ask is what the program prints for args with the server after them.
func (p program) ask(ctx context.Context, server string, args ...string) (string, *view.Error) {
	return p.askWith(ctx, append(slices.Clone(args), server), server)
}

// askWith starts the program with args and answers what it printed.
//
// In `/`, since both read a file of the repository they are started in, and that
// file is whoever wrote the repository's: glab takes a server from it. With nothing
// to read and no terminal's signals of its own, so that ctrl-c at the terminal is
// rta's to act on and not the end of a renewal.
func (p program) askWith(ctx context.Context, args []string, server string) (string, *view.Error) {
	path, err := exec.LookPath(p.name)
	if err != nil {
		return "", view.Errorf("core.login.missing", "%s is not on $PATH, and its login for %s was to be used", p.name, server).
			WithHint("install " + p.name + ", then " + p.signsIn(server))
	}
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = "/"
	cmd.Env = append(environment(os.Environ()), p.quiet...)
	printed, complained := &capped{}, &capped{}
	cmd.Stdout, cmd.Stderr = printed, complained
	procgroup.Harden(cmd)
	cmd.Cancel = func() error { procgroup.Signal(cmd, syscall.SIGKILL); return nil }
	cmd.WaitDelay = procgroup.WaitDelay
	// ErrWaitDelay is a program that ended and left something holding its output.
	// What it printed says itself whether it is whole: a token ends its line.
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		if ctx.Err() != nil {
			return "", p.stopped(ctx.Err(), server)
		}
		// Read to tell one failure from another and never repeated: nothing says a
		// program does not print a token beside its complaint.
		if strings.Contains(strings.ToLower(complained.String()), "no oauth token") {
			return "", p.signedOut(server)
		}
		return "", view.Errorf("core.login.failed", "%s failed when it was asked for its login for %s", p.name, server).
			WithHint("`" + p.typed(p.status, server) + "` by hand says why; " + p.signsIn(server))
	}
	return printed.String(), nil
}

// whole does work that may renew the login the program holds, which nothing may cut
// short: a renewal ends the stored login and stores the next one, and one stopped
// between the two leaves neither, so the person has to sign in again.
//
// One at a time, by a lock every rta on the machine takes, since two renewals of one
// login end each other's. Not cancelled with the call that asked for it, which goes
// on without waiting; not cut by rta's own exit, which waits (internal/shutdown); and
// under a deadline of its own, since nothing else would end it. A call that is over
// before it starts has no renewal to leave to itself, and takes no lock.
//
// Without a lock where the data directory cannot be written, as on the read-only disk of a
// container: it holds off a second renewal, and is no part of having the login.
//
// The lock is given back before the answer is handed over. The answer may be the last
// thing a command was waiting for, and one that exited on it left the lock behind for
// the next call to wait out.
func (p program) whole(ctx context.Context, server string,
	work func(context.Context) (string, *view.Error),
) (string, *view.Error) {
	if ctx.Err() != nil {
		return "", p.stopped(ctx.Err(), server)
	}
	type answer struct {
		text string
		verr *view.Error
	}
	answered := make(chan answer, 1)
	go func() {
		text, verr := func() (string, *view.Error) {
			release, err := filelock.Acquire(filepath.Join(paths.Data(), "login-"+p.name+".lock"),
				filelock.DefaultStale, filelock.DefaultRetry, patience)
			// Held until after the lock is given back, which an exit let go in between
			// would leave on the disk.
			defer shutdown.Hold()()
			switch {
			case filelock.Unwritable(err) != nil:
			case err != nil:
				return "", filelock.Failed(err, "core.login.lock", "waiting for the call "+p.name+" is answering")
			default:
				defer release()
			}
			if ctx.Err() != nil {
				return "", p.stopped(ctx.Err(), server)
			}
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), patience)
			defer cancel()
			return work(ctx)
		}()
		answered <- answer{text, verr}
	}()
	select {
	case a := <-answered:
		return a.text, a.verr
	case <-ctx.Done():
		return "", p.stopped(ctx.Err(), server)
	}
}

// capped keeps the first of what is written to it, more than any answer rta reads is
// long, so that a program that prints without end costs no memory.
type capped struct {
	mu   sync.Mutex
	kept bytes.Buffer
}

func (c *capped) Write(p []byte) (int, error) {
	const most = 64 << 10
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := most - c.kept.Len(); room > 0 {
		c.kept.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (c *capped) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.kept.String()
}
