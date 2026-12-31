package tunnel

import (
	"errors"
	"os/exec"
	"runtime"
	"sync"
	"time"
)

// startPinned starts cmd and waits for it, from one goroutine that keeps its
// OS thread until the command has exited, and returns a channel that closes
// when it has.
//
// **Linux ties a child's parent-death signal to the thread that started it,
// not to the process** (prctl(2), PR_SET_PDEATHSIG), and Go starts a child
// from whichever thread the goroutine happens to be on: one that goes away
// takes the child with it. harden asks for that signal, so that a kubectl or
// ssh whose parent was killed outright — a SIGKILL, the OOM killer — does not
// go on listening on a loopback port into the operator's cluster with nothing
// watching it; holding the thread is what makes the signal mean the process
// died and nothing less. Elsewhere pinning costs nothing and the thread goes
// back to the pool when the command is done.
//
// track says the child is a listener that outlives the call that opened it and
// is to be remembered (remember) for the platforms with no parent-death
// signal, to be stopped by the next start if this process cannot. An exit of
// this process ends it either way (HangUp).
func startPinned(cmd *exec.Cmd, track bool) (<-chan struct{}, error) {
	exited := make(chan struct{})
	started := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(exited)
		gone, err := out.start(cmd)
		if err != nil {
			started <- err
			return
		}
		if track {
			remember(cmd)
			defer forget(cmd)
		}
		// First of all once it has ended: its number may be another program's then.
		defer gone()
		started <- nil
		_ = cmd.Wait()
	}()
	return exited, <-started
}

// out is what this process has to see to as it exits.
var out = newOutgoing()

// outgoing is every kubectl and ssh that is there, and who calls through one, for HangUp.
type outgoing struct {
	mu sync.Mutex
	// over is an exit that waits for no call any more. Nothing is started from then on, and
	// nothing calls through what there is.
	over bool
	// starting is how many are being started.
	starting int
	forwards map[*exec.Cmd]bool
	callers  map[*caller]bool
}

type caller struct{ end func() }

func newOutgoing() *outgoing {
	return &outgoing{forwards: map[*exec.Cmd]bool{}, callers: map[*caller]bool{}}
}

var errLeaving = errors.New("rta is closing")

// start starts cmd as one that is there until gone is called, which is for right after its Wait.
//
// **A child is there before Start returns**, for as long as it takes to become the program:
// milliseconds, and more for one that macOS has not seen before. An exit that came to its
// list in between ended all but that one, and a kubectl that nobody ended listens for good
// where the system does not tie it to this process. So a start is known of from before it
// begins, and HangUp waits for it.
func (o *outgoing) start(cmd *exec.Cmd) (gone func(), err error) {
	o.mu.Lock()
	if o.over {
		o.mu.Unlock()
		return nil, errLeaving
	}
	o.starting++
	o.mu.Unlock()

	err = cmd.Start()

	o.mu.Lock()
	defer o.mu.Unlock()
	o.starting--
	if err != nil {
		return nil, err
	}
	o.forwards[cmd] = true
	return func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		delete(o.forwards, cmd)
	}, nil
}

// Through is for a call that a program of its own makes through a forward, as a plugin does. The
// call is under way until done is called, and end ends that program. The error is an rta that is
// closing, for which no call is made any more.
//
// **Such a program is not to outlive the forward.** It was told that the forward stays while it
// stops what the call began, and logs in there once more to do so. Once the forward is gone the
// port is anybody's, who would be sent the password.
func Through(end func()) (done func(), err error) { return out.through(end) }

func (o *outgoing) through(end func()) (done func(), err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.over {
		return nil, errLeaving
	}
	c := &caller{end}
	o.callers[c] = true
	return func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		delete(o.callers, c)
	}, nil
}

// insisted is how long HangUp waits for the calls that go through a forward. One that was stopped
// takes some seven round trips to stop what it began, and whoever is waiting has asked for the
// exit a second time. A variable for a test on a machine slower than that.
var insisted = 500 * time.Millisecond

// startable is how long it then waits for what is being started, which is on its way by itself.
const startable = time.Second

// HangUp ends every forward this process still has, and starts no other from then on. It is for
// the exit of the process.
//
// A call closes its own forward, but rta does not always wait for its calls: the TUI is left with
// a tile in the middle of one, and a second ^C waits for no command. Only Linux ends a kubectl or
// an ssh with the process that started it, and an ssh does not end with its standard input, which
// is rta: it passes that on, and stays until the server it reaches is done.
//
// What calls through one is given a moment to be done, and is ended ahead of it (Through). An ssh
// is started for each connection, so the ones that such a call makes meanwhile still get theirs.
// The forwards themselves are asked to end, and not waited for.
func HangUp() { out.hangUp() }

func (o *outgoing) hangUp() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.await(insisted, func() bool { return len(o.callers) == 0 })
	for c := range o.callers {
		c.end()
	}
	o.over = true
	o.await(startable, func() bool { return o.starting == 0 })
	for cmd := range o.forwards {
		reap(cmd)
	}
}

// await waits for reached, which is asked with o.mu held, for at most as long as within. It is
// called with o.mu held, and lets go of it in between.
func (o *outgoing) await(within time.Duration, reached func() bool) {
	for until := time.Now().Add(within); !reached() && time.Now().Before(until); {
		o.mu.Unlock()
		time.Sleep(time.Millisecond)
		o.mu.Lock()
	}
}
