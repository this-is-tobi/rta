package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/this-is-tobi/rta/internal/frames"
	"github.com/this-is-tobi/rta/internal/procgroup"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// process is one run of a plugin, from its start to its end. Each of the four
// calls takes the size of the largest answer it accepts, 0 for any.
type process interface {
	Describe(ctx context.Context, q *rtav1.DescribeRequest, most int) (*rtav1.DescribeResponse, error)
	Call(ctx context.Context, q *rtav1.CallRequest, most int) (*rtav1.CallResponse, error)
	Prefill(ctx context.Context, q *rtav1.PrefillRequest, most int) (*rtav1.PrefillResponse, error)
	Suggest(ctx context.Context, q *rtav1.SuggestRequest, most int) (*rtav1.SuggestResponse, error)

	// alive reports whether there is somebody to call.
	alive() bool
	// gone reports whether the process has ended, and not because rta killed it,
	// waiting for it to at most as long as within. How it ended is known by then,
	// and all it wrote is read.
	gone(within time.Duration) bool
	// told is how it ended, when it has and not cleanly, and what it said at
	// error: the end of rta's own word on its failure (lastWords.told).
	told() string
	// end ends the process and everything it started.
	end()
	// kill is end without asking the plugin first, and without waiting.
	kill()
}

// spawned is a process that was given its connection as it was started
// (internal/frames): one end of a pair of sockets that has no name and no address,
// so that nothing is left on the disk and nobody else can be on it.
type spawned struct {
	*frames.Client
	cmd *exec.Cmd
	// words is what it says on its stdout and stderr.
	words *lastWords
	// temp is the temporary directory made for this process alone, or "".
	temp string
	// over is closed once the process has ended and been collected.
	over chan struct{}
	// killed is a process that rta ended, so that the signal is not told as the
	// plugin's own way out.
	killed atomic.Bool
}

// spawn starts cmd, the command buildCmd assembled for the plugin id, with the
// descriptors kept of those rta was itself started with (onlyWith).
func spawn(id Identity, cmd *exec.Cmd, deny DenySet, kept ...int) (*spawned, error) {
	p := &spawned{cmd: cmd, words: &lastWords{}, over: make(chan struct{})}
	// Here rather than in buildCmd, which makes nothing: the directory is this
	// launch's, and a command built to be inspected would leave one behind every
	// time.
	if needsTemp(cmd, deny) {
		var err error
		if p.temp, err = tempDir("rta-plugin-"); err != nil {
			return nil, err
		}
		confineLaunch(cmd, deny, p.temp)
	}
	ours, theirs, err := frames.Pair()
	if err != nil {
		removeTemp(p.temp)
		return nil, fmt.Errorf("starting plugin %s: %w", id.Path, err)
	}
	cmd.ExtraFiles = onlyWith(theirs, kept)
	cmd.Env = append(cmd.Env, frames.Variable+"="+frames.Value)
	// Both kept and neither shown. A plugin answers on its connection, so what it
	// prints is something it says, and the one line a program that is no plugin
	// leaves behind may be on either.
	cmd.Stdout, cmd.Stderr = p.words, p.words
	cmd.WaitDelay = procgroup.WaitDelay
	err = cmd.Start()
	// The plugin has them now. With its end of the connection kept here too, the end
	// of the plugin would never be the end of the connection.
	for _, f := range cmd.ExtraFiles {
		_ = f.Close()
	}
	if err != nil {
		_ = ours.Close()
		removeTemp(p.temp)
		return nil, fmt.Errorf("starting plugin %s: %w", id.Path, err)
	}
	p.Client = frames.NewClient(ours)
	go p.collect()
	go p.follow()
	return p, nil
}

// exitSettle is how long the connection of a process that has ended is given to
// end by itself, with what the process said last still on it.
const exitSettle = 200 * time.Millisecond

// collect waits for the process to end, and sees to it that its connection does.
//
// The two are not one. A program the plugin started may hold the plugin's end of
// the connection for as long as it lives, when it was started by anything but the
// SDK, so the end of the process is what says that nobody will answer. The same
// program holds its output, which is what WaitDelay bounds.
//
// Whatever it started that is still in its group is ended with it, here and not when
// somebody next has use for the plugin, which may be never: a process group is known
// by the number of the process that made it, which is anybody's once the group is
// empty, so the later it is signalled the less it is known to be this one.
func (p *spawned) collect() {
	_ = p.cmd.Wait()
	reap(p.cmd)
	close(p.over)
	select {
	case <-p.Over():
	case <-time.After(exitSettle):
		p.Close()
	}
}

// follow ends the process once its connection has, for whichever reason: it was told
// to end, it hung up, or it did what no plugin does and is not listened to any more.
// Nobody will call it again, and one that goes on running would do so for as long as
// rta does.
func (p *spawned) follow() {
	<-p.Over()
	if !p.ended(grace) {
		p.kill()
	}
}

// kill ends the process and what is in its group with it, without asking.
func (p *spawned) kill() {
	if p.ended(0) {
		return
	}
	// One that has ended may not have been collected, with something it started
	// holding its output. The signal is for that one then, and how the plugin ended
	// is its own doing, which nobody would be told if it were taken for rta's.
	if !errors.Is(p.cmd.Process.Signal(syscall.Signal(0)), os.ErrProcessDone) {
		p.killed.Store(true)
	}
	reap(p.cmd)
}

func (p *spawned) alive() bool { return p.Err() == nil && !p.ended(0) }

func (p *spawned) gone(within time.Duration) bool {
	if !p.ended(within) {
		return false
	}
	// One that ended as it was being killed did so by itself, unless it is by the
	// signal rta sends.
	status, ok := p.cmd.ProcessState.Sys().(syscall.WaitStatus)
	return !p.killed.Load() || !ok || status.Signal() != syscall.SIGKILL
}

// ended reports whether the process has been collected, however it came to end.
func (p *spawned) ended(within time.Duration) bool {
	// Looked at first: with both ready a select picks either.
	select {
	case <-p.over:
		return true
	default:
	}
	if within <= 0 {
		return false
	}
	select {
	case <-p.over:
		return true
	case <-time.After(within):
		return false
	}
}

func (p *spawned) told() string {
	status := ""
	if p.gone(0) && !p.cmd.ProcessState.Success() {
		status = p.cmd.ProcessState.String()
	}
	return p.words.told(status)
}

// grace is how long a plugin has to end once it is told to, which is the protocol's to
// say, and killTimeout how long rta waits for one it has killed. removeTimeout is for its
// temporary directory.
const (
	grace         = frames.Grace
	killTimeout   = 3 * time.Second
	removeTimeout = 10 * time.Second
)

// end closes the connection, which is how a plugin is told to end, and waits for the
// process to: by itself within grace, or by the signal it is sent then (follow), and
// with everything it started (collect). A signal alone would deny every plugin a clean
// end.
//
// The wait is bounded, for the one thing the signal cannot end: a descendant that left
// the plugin's process group (setsid).
//
// The directory goes last, whichever way the wait ended: it is rta's to remove
// whatever the plugin did or did not clean up in it.
func (p *spawned) end() {
	p.Close()
	p.ended(grace + killTimeout)
	removeTemp(p.temp)
}

// unanswered is rta's account of a plugin that did not say what it declares, err
// being what asking it came to: said after the plugin's path, in rta's words, with
// how the process ended and the last lines it wrote at any level, which is all
// that anyone learns of why. A binary that stops at once, a script that prints its
// usage, one the macOS sandbox wrapper cannot run at all, all end here.
//
// How it ended is said only of one that did so by itself. This is asked before
// anything is done to the process, so a signal rta sends is never reported as the
// plugin's way out.
func (p *spawned) unanswered(id Identity, err error) error {
	var (
		ended *frames.GoneError
		over  *frames.TooLargeError
	)
	switch {
	case errors.As(err, &over):
		return tooLarge(id, over.Size)
	case errors.As(err, &ended) && p.gone(killTimeout):
		if verr := older(id.Path, p.words); verr != nil {
			return verr
		}
		return fmt.Errorf("%s exited before it answered: %s%s", id.Path, p.cmd.ProcessState, p.words.wrote(true))
	case ended != nil:
		return fmt.Errorf("%s closed its connection to rta before it answered%s", id.Path, p.words.wrote(true))
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s did not answer within %s%s", id.Path, startTimeout, p.words.wrote(true))
	}
	return fmt.Errorf("describing plugin %s: %w%s", id.Path, err, p.words.wrote(true))
}

// tempDir makes a directory for one plugin process alone, which goes with it.
// 0700, as os.MkdirTemp makes it.
//
// A TMPDIR that cannot hold it — one that does not exist, or that this user cannot
// write to — is refused by name. Left as os.MkdirTemp's own error it reached the
// operator as "stat …: no such file or directory" folded into a plugin that had
// gone, which named neither TMPDIR nor the fix.
//
// An rta killed outright (SIGKILL) removes nothing. Nothing sweeps what it leaves:
// a directory with this name cannot say whether the rta that made it is gone or is
// another one, still running, whose plugin is writing in it.
func tempDir(pattern string) (string, error) {
	base := os.TempDir()
	dir, err := os.MkdirTemp(base, pattern)
	if err != nil {
		return "", view.Errorf("plugin.tmpdir.unusable",
			"TMPDIR (%s) cannot hold the directory rta makes for a plugin: %v", base, err).
			WithHint("point TMPDIR at a directory that exists and that only you can write to")
	}
	return dir, nil
}

// removeTemp removes what tempDir made, if it made one. Nothing is said when it
// cannot: the process is gone either way.
//
// A directory that its owner may not write to keeps what is in it from its owner too,
// so a plugin that made one, as unpacking an archive does, left it here for good. Those
// are opened up and the removal tried again.
//
// It is waited for, but not for ever. A process of the plugin's that left its group may
// have outlived it, and can go on filling the directory as fast as it is emptied.
func removeTemp(dir string) {
	if dir == "" {
		return
	}
	done := make(chan struct{})
	until := time.Now().Add(removeTimeout)
	go func() {
		defer close(done)
		if os.RemoveAll(dir) == nil {
			return
		}
		openUp(dir, until)
		_ = os.RemoveAll(dir)
	}()
	select {
	case <-done:
	case <-time.After(removeTimeout):
	}
}

// openUp lets the owner into dir and into every directory below it, or into as many as
// it comes to by then: how deep they go is the plugin's to say, and each costs more
// than the one it is in.
//
// A process of the plugin's may put something else where a directory was, dir included,
// between the moment it is seen and the moment it is opened. So all of it goes through
// a root: a link leads to nothing outside, where it would have rta change a directory of
// the operator's.
func openUp(dir string, until time.Time) {
	parent, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return
	}
	defer func() { _ = parent.Close() }()
	name := filepath.Base(dir)
	_ = parent.Chmod(name, 0o700)
	root, err := parent.OpenRoot(name)
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	// Nor to a directory beside it, which is another plugin's.
	named, err := parent.Lstat(name)
	if err != nil {
		return
	}
	if opened, err := root.Stat("."); err != nil || !os.SameFile(named, opened) {
		return
	}
	openBelow(root, ".", until)
}

func openBelow(root *os.Root, name string, until time.Time) {
	if time.Now().After(until) {
		return
	}
	// Only a directory opens so. A pipe would wait for somebody to write to it.
	d, err := root.OpenFile(name, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return
	}
	entries, _ := d.ReadDir(-1)
	_ = d.Close()
	for _, e := range entries {
		if e.IsDir() {
			below := filepath.Join(name, e.Name())
			_ = root.Chmod(below, 0o700)
			openBelow(root, below, until)
		}
	}
}
