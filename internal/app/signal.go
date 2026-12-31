package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/this-is-tobi/rta/internal/editor"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/internal/tunnel"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What a signal does to a running command.
//
// SIGINT and SIGTERM cancel the command's context, which is all main did with
// them, through signal.NotifyContext — and catching a signal is what takes its
// default action away. A handler that never reads its context kept the
// process alive for as long as it liked after being asked to stop: `timeout
// 120 rta git blame . big.txt` on a large history ran on past its two
// minutes, and so did a passphrase prompt somebody pressed ^C at. A command
// cannot be relied on to listen, so the command line does: once a signal has
// cancelled the context, the command has signalGrace to return on its own, and
// then rta exits without it, with the status a shell expects of a process a
// signal stopped — 130 for SIGINT, 143 for SIGTERM — and a coded error in the
// format asked for. A second signal exits at once, but for the half second that a
// call through a forward may take to be done with it (tunnel.HangUp).
//
// SIGHUP, a terminal that is gone, stops a command as SIGTERM does. Its default action
// ended rta there and then. The value that somebody was editing stayed on the disk in
// plaintext, and the kubectl of a call in flight, which is in a group of its own, away
// from ^C, went on listening where the system does not end it with its parent. It is
// neither the second signal nor the first of two, though it does come twice, once from the
// system and once from the shell that was in that terminal, and a SIGTERM may follow it:
// nobody is there who has lost patience.
//
// SIGQUIT, ^\, exits at once and says first where every goroutine was, which is what the
// runtime does with it. Taken here because the runtime takes nothing back on that way out.
//
// Three things are not cut by that exit. A command that stops on its own
// terms — `mcp serve`, which drains its connections, and the TUI, which hands
// the terminal back — owns its shutdown (ownShutdown) and gets no deadline, so
// neither changes. Work internal/shutdown holds — a store write between its
// temporary file and its rename, an editor's plaintext not yet removed — is
// let finish first, and what the command would have undone on its way out —
// a lock it held — is undone for it. And the terminal is put back in the mode
// rta found it in, since the exit can land inside a prompt that turned echo
// off.

// signalGrace is how long a command has, after a signal cancelled its
// context, to return on its own. Longer than the slowest cleanup a command
// does when it does listen — a plugin has two seconds to stop through a forward
// what its call began (frames.Grace), and the kubectl is asked to end after
// that — and short enough that the person who pressed ^C is not left wondering
// whether it registered.
const signalGrace = 3 * time.Second

// CodeSignal is the error a command stopped by a signal ends with, when rta
// had to exit without it: exit status 129, 130 or 143 rather than 1, since the
// command did not fail, it was stopped.
const CodeSignal = "core.signal"

// shutdownOwned is set by a command that stops on its own terms when its
// context is cancelled, however long that takes.
var shutdownOwned atomic.Bool

// ownShutdown marks the running command as one whose shutdown is its own:
// no grace applies to it, and only a second signal exits without it. For
// `mcp serve`, whose drain is bounded by its own grace and whose clean stop
// exits 0, and the TUI, which restores the terminal on the way out.
func ownShutdown() {
	shutdownOwned.Store(true)
	outliveReaders()
}

// outliveReaders has a write to a pipe that nobody reads any more fail, as one to any other
// file does. The runtime ends a process there and then that writes so to its standard output
// or standard error. That is right for `rta fs tree | head`, and not for one that has
// something to take back first, nor for a server, which has calls in flight.
//
// Caught and dropped rather than ignored, which every program that rta starts would inherit.
func outliveReaders() { signal.Notify(unread, syscall.SIGPIPE) }

// unread is where the signal for such a write goes, and nobody takes it from there.
var unread = make(chan os.Signal, 1)

// commandLine is a command tree and the arguments it was given.
type commandLine struct {
	root *cobra.Command
	args []string
}

// nestedLine is the command line `rta plugin dev` runs after `--`, in a root
// of its own, while it runs (runningNested).
var nestedLine atomic.Pointer[commandLine]

// runningNested marks root, running args, as the command line a forced exit
// reports for, until the func it returns is called.
//
// plugin dev runs the command after `--` in a root that has the plugin it
// built in it, and that root, not the one main attached, parsed the command's
// flags. Reported for main's, a forced exit named `rta plugin dev` rather
// than the command that had not returned, and drew itself in the format of
// plugin dev's flags, pretty for `rta plugin dev ./p -- probe greet -o json`,
// whose every other refusal is drawn in json (renderNested).
func runningNested(root *cobra.Command, args []string) (done func()) {
	nestedLine.Store(&commandLine{root: root, args: args})
	return func() { nestedLine.Store(nil) }
}

// Interrupts watches for the signals that ask rta to stop, on behalf of main.
type Interrupts struct {
	signals chan os.Signal
	cancel  context.CancelFunc
	grace   time.Duration
	// after starts the grace's clock: time.After, except under a test that
	// has to say when the grace ran out rather than race it.
	after func(time.Duration) <-chan time.Time
	// patience is how long Stop waits before it says that it is waiting, and how long a
	// command has to return once what it held is done (letFinish).
	patience time.Duration
	owned    func() bool
	lent     func() bool
	settle   func() (resume func())
	// busy is whether settle has something to wait for (letFinish).
	busy    func() bool
	atExit  func()
	restore func()
	// passOn tells an editor of a terminal that is gone (passHangup), once: rta gets the
	// signal that it sends as well.
	passOn func()
	passed sync.Once
	exit   func(code int)
	stderr io.Writer
	// onTTY is whether stderr is a terminal, and prompting whether a prompt
	// is waiting for its answer: either way the report starts on a line of
	// its own (report).
	onTTY     bool
	prompting func() bool
	// deafPrompt is whether a prompt is waiting that cannot hear the command's
	// context being cancelled (shutdown.DeafPromptOpen), and atPrompt that the
	// first signal found one: the exit is then at once and says it was a
	// cancellation, not that a command had not returned.
	deafPrompt func() bool
	atPrompt   bool
	// nested is the command line plugin dev is running, if it is running
	// one (runningNested).
	nested func() *commandLine

	mu       sync.Mutex
	asked    os.Signal
	root     *cobra.Command
	closeAll func()
	stopped  bool
	done     chan struct{}
	stop     sync.Once
	attached chan struct{}
	attach   sync.Once
	// over is closed as the watch ends (handOver).
	over chan struct{}
}

// WatchSignals returns parent's context cancelled by the first SIGINT, SIGTERM
// or SIGHUP, and the watch that exits the process when the command does not
// return within signalGrace of it, or at once for a SIGQUIT. main calls Attach once
// the command tree and its plugins exist, and Stop once the command has returned.
func WatchSignals(parent context.Context) (context.Context, *Interrupts) {
	ctx, cancel := context.WithCancel(parent)
	saved := savedTerminal()
	i := &Interrupts{
		signals: make(chan os.Signal, 4),
		// Marked before the context ends, and both before an editor is told (run). From here
		// on, too, what rta says goes to whoever is still there to read it: the `tee` it is
		// piped into has had the same ^C, or the same hang-up.
		cancel:   func() { shutdown.Ask(); outliveReaders(); cancel() },
		grace:    signalGrace,
		after:    time.After,
		patience: time.Second,
		owned:    shutdownOwned.Load,
		lent:     shutdown.TerminalLent,
		settle:   shutdown.Settle,
		busy:     shutdown.Held,
		atExit:   shutdown.Exiting,
		// With the terminal, the text of an editor that nobody waits for, and the forward of a
		// call that is still out, which stays for a moment after the call was stopped and has
		// nobody left to close it, and the plugin that calls through it.
		restore:    func() { editor.Scrub(); tunnel.HangUp(); stdio.GiveBack(); saved.restore() },
		passOn:     passHangup,
		exit:       os.Exit,
		stderr:     os.Stderr,
		onTTY:      stderrIsTerminal(),
		prompting:  shutdown.PromptOpen,
		deafPrompt: shutdown.DeafPromptOpen,
		nested:     nestedLine.Load,
		done:       make(chan struct{}),
		attached:   make(chan struct{}),
		over:       make(chan struct{}),
	}
	asks := []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGQUIT}
	// It is ignored in what nohup starts, which is to outlive its terminal, and to ask for
	// it would undo that.
	if !signal.Ignored(syscall.SIGHUP) {
		asks = append(asks, syscall.SIGHUP)
	}
	signal.Notify(i.signals, asks...)
	go i.run()
	return ctx, i
}

// Attach gives a forced exit what it reports with and what it closes: the
// command tree, whose flags say which format the error is written in, and the
// plugin processes, which live in process groups of their own and outlive rta
// unless something ends them.
//
// The grace runs from here, never from before: a signal that arrives while
// the plugins load cancels the load's context and waits for it, and main then
// begins no command (AskedToStop). A cancelled load ends at once, and an exit
// in the middle of it left behind every plugin it had launched to read a
// declaration, and the one still starting, since nothing yet held them to
// close.
func (i *Interrupts) Attach(root *cobra.Command, closeAll func()) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.root, i.closeAll = root, closeAll
	i.attach.Do(func() { close(i.attached) })
}

// AskedToStop is whether a signal has arrived, and the status it ends rta with:
// for main, before it begins the command, which nobody is waiting for any more.
// A command begun after its signal had a cancelled context and no other word of
// it, and most have written what they write before they read one.
func (i *Interrupts) AskedToStop() (code int, asked bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.asked == nil {
		return 0, false
	}
	return exitStatus(i.asked), true
}

// Stop tells the watch that the command has returned: its grace no longer
// applies, and a ^C or a SIGTERM after this ends rta at once (leaving). A forced
// exit already under way is let finish, so Stop does not return then.
//
// Nor while anything is held (internal/shutdown). **A command that returned may have
// left work behind it**: one that is cancelled does not wait for gh to renew its login,
// and the exit that followed at once left gh to it, with the lock that keeps a second
// renewal away still on disk and nobody to say it was held. The wait is as long as that
// work, so a person is told of it, and ^C is their way out.
func (i *Interrupts) Stop() {
	i.stop.Do(func() {
		i.mu.Lock()
		i.stopped = true
		i.mu.Unlock()
		close(i.done)
		said := time.AfterFunc(i.patience, func() {
			if i.onTTY {
				fmt.Fprintln(i.stderr, "waiting for work that must not be cut short; ctrl-c exits without waiting")
			}
		})
		i.settle()()
		said.Stop()
	})
}

// handOver ends the watch, for an rta that is about to become another program, and answers
// as AskedToStop does, of every signal that came before.
//
// One that comes later has the action it had when rta was started, for rta and for the
// program: an exec keeps a signal ignored, as ^C is for a job in the background of a script,
// and does so only where nobody has asked for it meanwhile. One that rta went on catching
// would be lost, too, with nobody left to read it.
func (i *Interrupts) handOver() (status int, asked bool) {
	signal.Stop(i.signals)
	close(i.signals)
	<-i.over
	return i.AskedToStop()
}

func (i *Interrupts) run() {
	var (
		first    os.Signal
		expired  <-chan time.Time
		settled  chan func()
		exited   chan struct{}
		attached = i.attached
	)
	// graceFrom starts the command's grace, once there is a command to give
	// it to (Attach) and one that has not taken its shutdown on itself.
	graceFrom := func() {
		if first == nil || attached != nil || i.owned() {
			return
		}
		// **A prompt that cannot hear the cancellation is not waited for.** It
		// reads the terminal with a call that does not return when a signal
		// arrives, so the grace could only run out: ^C at a passphrase, a value,
		// a seed or a yes cost three seconds and ended in an error written for a
		// command that hung. The person has just answered it. Prompts that race
		// their read against the context are left to answer for themselves
		// (shutdown.PromptingWithContext), and so are commands that own their
		// shutdown, which the check above has already let go.
		if i.deafPrompt != nil && i.deafPrompt() {
			i.atPrompt = true
			now := make(chan time.Time)
			close(now)
			expired = now
			return
		}
		expired = i.after(i.grace)
	}
	returned := func(late os.Signal) {
		// Settling when the command returned: let later writes through,
		// since the process is not exiting on this path after all.
		if settled != nil {
			go func(c chan func()) { (<-c)() }(settled)
		}
		i.leaving(late)
	}
	for {
		select {
		case <-attached:
			attached = nil
			graceFrom()
		case <-i.done:
			returned(nil)
			return
		case sig := <-i.signals:
			// Where both are there to be seen either is, and this one came later.
			select {
			case <-i.done:
				returned(sig)
				return
			default:
			}
			if (sig == os.Interrupt || sig == syscall.SIGQUIT) && i.lent() {
				continue
			}
			switch {
			case sig == syscall.SIGQUIT:
				i.quit()
				return
			case first == nil, first == syscall.SIGHUP && sig != syscall.SIGHUP:
				hungUp := first != nil
				first = sig
				i.mu.Lock()
				i.asked = sig
				i.mu.Unlock()
				i.cancel()
				// The time that the command has runs since the hang-up, if one came before.
				if !hungUp {
					graceFrom()
				}
			case sig != syscall.SIGHUP:
				i.restore()
				i.exit(exitStatus(sig))
				return
			}
			if sig == syscall.SIGHUP && i.lent() {
				i.passed.Do(i.passOn)
			}
		case <-expired:
			expired = nil
			// A command can come to own its shutdown after the signal: one
			// that arrived before `mcp serve` had begun to run.
			if i.owned() {
				continue
			}
			settled = make(chan func(), 1)
			go func(c chan func()) { c <- i.letFinish() }(settled)
		case resume := <-settled:
			settled = nil
			i.mu.Lock()
			if i.stopped {
				i.mu.Unlock()
				resume()
				i.leaving(nil)
				return
			}
			// Held from here to the exit, so a command returning now waits in
			// Stop rather than exiting 0 underneath a report that it did not.
			line, closeAll := commandLine{root: i.root, args: os.Args[1:]}, i.closeAll
			if i.nested != nil {
				if nested := i.nested(); nested != nil {
					line = *nested
				}
			}
			exited = make(chan struct{})
			go func() {
				defer close(exited)
				shutdown.LastWords(func() { i.report(line, first) })
				if closeAll != nil {
					closeAll()
				}
				i.atExit()
			}()
		case <-exited:
			i.restore()
			i.exit(exitStatus(first))
			return
		}
	}
}

// letFinish waits until nothing is held (shutdown.Settle), and where something was, a moment for
// the command as well. That was the last it had to do, as a rule: a value that was saved in an
// editor, a plugin put in its place. It returns with what came of it then, and an exit without it
// said that it had not, of an edit that was stored.
func (i *Interrupts) letFinish() (resume func()) {
	busy := i.busy != nil && i.busy()
	resume = i.settle()
	if !busy {
		return resume
	}
	resume()
	select {
	case <-i.done:
	case <-time.After(i.patience):
	}
	return i.settle()
}

// leaving is the watch once the command has returned, until the process is over, which takes
// as long as the plugins take to end. The forward of a call that nobody waited for is there
// until then, as when the TUI was left in the middle of one, and the default action of a
// signal ends rta without it. late is a signal that has come already, if one has.
//
// A closed terminal hurries nobody, and rta is ending as it is: the plugins have their time.
func (i *Interrupts) leaving(late os.Signal) {
	defer close(i.over)
	for sig, more := late, true; more; sig, more = <-i.signals {
		if sig == nil {
			continue
		}
		i.mu.Lock()
		i.asked = sig
		i.mu.Unlock()
		switch sig {
		case syscall.SIGHUP:
			continue
		case syscall.SIGQUIT:
			i.quit()
		default:
			i.restore()
			i.exit(exitStatus(sig))
		}
		return
	}
}

// quit is the exit of a SIGQUIT. Where everything was is written before anything is taken
// back, since that ends the very calls that somebody may have wanted to see hang.
func (i *Interrupts) quit() {
	// Kept to the exit, so that a command that returns as it is told waits in Stop rather than
	// ending rta with a status of its own. Taken already where the report of an exit without the
	// command is under way.
	i.mu.TryLock()
	outliveReaders()
	stacks := make([]byte, 1<<16)
	n := runtime.Stack(stacks, true)
	for n == len(stacks) {
		stacks = make([]byte, 2*len(stacks))
		n = runtime.Stack(stacks, true)
	}
	shutdown.LastWords(func() { fmt.Fprintf(i.stderr, "SIGQUIT: quit\n\n%s\n", stacks[:n]) })
	i.cancel()
	i.restore()
	i.exit(exitStatus(syscall.SIGQUIT))
}

// passHangup sends the hang-up that rta got to its process group, for the editor that has the
// terminal, when rta leads its session: it was started by the terminal itself, as in a window
// of tmux or with `ssh -t`, and not by a shell in it.
//
// The system tells the leader of a session alone that the terminal is gone, and the others
// once the leader is. One that stays to wait for them has to tell them, which is what a
// shell does. An editor that nobody told may wait for good for a key, and rta for the
// editor, with the plaintext still on the disk. Only while one is open: a server that leads a
// session may share its group with what whoever started it has running there.
func passHangup() {
	if leader, err := unix.Getsid(0); err == nil && leader == os.Getpid() {
		_ = syscall.Kill(0, syscall.SIGHUP)
	}
}

// report writes the error a forced exit ends with, naming the command line's
// command, in the format it asked for when there is a command line to ask.
func (i *Interrupts) report(line commandLine, sig os.Signal) {
	if i.atPrompt {
		// The prompt left the cursor after its own words, and the terminal
		// echoed the ^C there: the word starts a line of its own.
		fmt.Fprintln(i.stderr)
		fmt.Fprintln(i.stderr, "cancelled")
		return
	}
	what := "the command"
	if line.root != nil {
		if cmd, _, err := line.root.Find(line.args); err == nil && cmd != nil {
			what = "`" + cmd.CommandPath() + "`"
		}
	}
	verr := &view.Error{Code: CodeSignal,
		Message: fmt.Sprintf("stopped by %s: %s had not returned %s after being asked to stop",
			signalName(sig), what, i.grace)}
	// The exit lands wherever the cursor is, and on a terminal that is rarely
	// the start of a line: after the ^C the terminal echoed, or after a
	// "Passphrase: " whose prompt is still waiting with echo off, which the
	// report then ran on from. A prompt asks whenever standard input is a
	// terminal, wherever standard error goes, so an open one ends its line in
	// a file too: `rta kv get x 2>err.log` wrote "Passphrase:  ERROR …".
	if i.onTTY || i.prompting() {
		fmt.Fprintln(i.stderr)
	}
	if line.root == nil || drawError(i.stderr, verr, renderOptionsFor(line.root, line.args)) != nil {
		fmt.Fprintln(i.stderr, "rta:", verr.Message)
	}
}

// exitStatus is the status a shell reports for a process sig stopped: 128
// and the signal's number.
func exitStatus(sig os.Signal) int {
	if n, ok := sig.(syscall.Signal); ok {
		return 128 + int(n)
	}
	return 128 + int(syscall.SIGTERM)
}

func signalName(sig os.Signal) string {
	switch sig {
	case os.Interrupt:
		return "SIGINT"
	case syscall.SIGTERM:
		return "SIGTERM"
	case syscall.SIGHUP:
		return "SIGHUP"
	case syscall.SIGQUIT:
		return "SIGQUIT"
	}
	return sig.String()
}

// terminal is the mode standard input's terminal was in when rta started, to
// put back on an exit that did not wait for whatever changed it: a passphrase
// prompt turns echo off and turns it back on when it returns, and an exit
// inside it left the shell after it typing blind. A prompt asked anywhere else,
// standard input being a pipe, is put back by stdio.GiveBack.
type terminal struct {
	fd    int
	state *term.State
}

// savedTerminal reads fd 0 itself rather than stdio.Real().Fd(): Fd puts a
// descriptor the runtime polls back into blocking mode, and fd 0 is `mcp
// serve`'s request stream as well as the keyboard.
func savedTerminal() *terminal {
	fd := syscall.Stdin
	if !term.IsTerminal(fd) {
		return nil
	}
	state, err := term.GetState(fd)
	if err != nil {
		return nil
	}
	return &terminal{fd: fd, state: state}
}

// restore puts the terminal back, only while rta is in its foreground: a
// process in the background that sets a terminal's mode is stopped by
// SIGTTOU rather than exiting, and the mode it would set is no longer its own
// to decide — the foreground job's is.
func (t *terminal) restore() {
	if t == nil || !stdio.Foreground(t.fd) {
		return
	}
	_ = term.Restore(t.fd, t.state)
}
