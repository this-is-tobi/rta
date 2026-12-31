package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/sys/unix"

	"github.com/this-is-tobi/rta/internal/editor"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/internal/tunnel"
)

// watch is an Interrupts with its signals, its exit and everything it reads
// in the test's hands. exit ends the goroutine that calls it, as os.Exit ends
// the process, and reports the status.
type watch struct {
	*Interrupts
	ctx      context.Context
	codes    chan int
	restored atomic.Int32
	closed   atomic.Int32
	undone   atomic.Int32
	passedOn atomic.Int32
	stderr   *lockedBuffer
}

func newWatch(t *testing.T, grace time.Duration, owned, lent func() bool, settle func() func()) *watch {
	t.Helper()
	w := unattachedWatch(t, grace, owned, lent, settle)
	w.Attach(nil, func() { w.closed.Add(1) })
	return w
}

// unattachedWatch is a watch as main has it while the plugins load, before
// Attach.
func unattachedWatch(t *testing.T, grace time.Duration, owned, lent func() bool, settle func() func()) *watch {
	t.Helper()
	return clockedWatch(t, grace, time.After, owned, lent, settle)
}

// clockedWatch is an unattached watch whose grace runs out when after's
// channel says so.
func clockedWatch(t *testing.T, grace time.Duration, after func(time.Duration) <-chan time.Time,
	owned, lent func() bool, settle func() func()) *watch {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	w := &watch{ctx: ctx, codes: make(chan int, 1), stderr: &lockedBuffer{}}
	if settle == nil {
		settle = func() func() { return func() {} }
	}
	w.Interrupts = &Interrupts{
		signals: make(chan os.Signal, 2),
		cancel:  cancel,
		grace:   grace,
		after:   after,
		owned:   owned,
		lent:    lent,
		settle:  settle,
		atExit:  func() { w.undone.Add(1) },
		restore: func() { w.restored.Add(1) },
		passOn:  func() { w.passedOn.Add(1) },
		exit: func(code int) {
			w.codes <- code
			runtime.Goexit()
		},
		stderr:    w.stderr,
		prompting: never,
		done:      make(chan struct{}),
		attached:  make(chan struct{}),
		over:      make(chan struct{}),
	}
	go w.run()
	// Not Stop: a forced exit keeps the watch's lock for good, as it may,
	// since the real exit does not return.
	t.Cleanup(cancel)
	return w
}

// lockedBuffer is a stderr the watch writes from its own goroutine.
type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func never() bool { return false }

// owed is how long the test waits for what the watch owes it: an exit, a
// cancelled context. The watch does its part in milliseconds, so this is for
// a runner that stalls and not for the work. A stall of a second or two,
// which a runner sharing its machine can have, ran out the test's own
// one-second timer and the watch's 10ms one together on its resume, and the
// select then chose between them: half the time the test reported an exit
// that was still a few microseconds off. Waiting longer costs nothing when
// the answer comes, and the windows in which nothing may happen are kept
// short, since a stall can only make those stricter.
const owed = 10 * time.Second

func (w *watch) exited(within time.Duration) (int, bool) {
	select {
	case code := <-w.codes:
		return code, true
	case <-time.After(within):
		return 0, false
	}
}

// The reason this exists: a handler that never reads its context kept the
// process alive after SIGTERM. The context is cancelled at once, and the
// process exits after the grace with 143, having said why, closed the plugins
// and put the terminal back.
func TestACommandThatIgnoresTheSignalIsExitedAfterTheGrace(t *testing.T) {
	for sig, want := range map[os.Signal]int{syscall.SIGTERM: 143, os.Interrupt: 130, syscall.SIGHUP: 129} {
		w := newWatch(t, 20*time.Millisecond, never, never, nil)
		w.signals <- sig
		select {
		case <-w.ctx.Done():
		case <-time.After(owed):
			t.Fatalf("%v did not cancel the command's context", sig)
		}
		code, ok := w.exited(owed)
		if !ok || code != want {
			t.Fatalf("%v: exited %v with %d, want %d", sig, ok, code, want)
		}
		if w.closed.Load() != 1 || w.undone.Load() != 1 || w.restored.Load() != 1 {
			t.Errorf("%v: plugins closed %d times, locks given back %d times, terminal restored %d times, "+
				"want once each", sig, w.closed.Load(), w.undone.Load(), w.restored.Load())
		}
		if got := w.stderr.String(); !strings.Contains(got, "stopped by "+signalName(sig)) ||
			!strings.Contains(got, "had not returned 20ms after being asked to stop") {
			t.Errorf("%v: stderr = %q", sig, got)
		}
	}
}

// A signal while the plugins load cancels the load and waits for it: an exit
// then left every plugin launched to read a declaration running, with nothing
// yet attached to close it. The grace starts once the command is there to be
// given it.
func TestASignalWhileThePluginsLoadWaitsForTheCommand(t *testing.T) {
	w := unattachedWatch(t, 20*time.Millisecond, never, never, nil)
	w.signals <- syscall.SIGTERM
	select {
	case <-w.ctx.Done():
	case <-time.After(owed):
		t.Fatal("the signal did not cancel the load's context")
	}
	if code, ok := w.exited(200 * time.Millisecond); ok {
		t.Fatalf("exited %d before the command tree and the plugins were attached", code)
	}
	w.Attach(nil, func() { w.closed.Add(1) })
	if code, ok := w.exited(owed); !ok || code != 143 {
		t.Fatalf("after Attach: exited %v with %d, want 143 once the grace ran out", ok, code)
	}
	if w.closed.Load() != 1 {
		t.Errorf("the plugins were closed %d times, want once", w.closed.Load())
	}
}

// Whether one arrived is there to be asked before the command is begun, with the
// status it ends rta with.
func TestASignalBeforeTheCommandIsKnownWithItsStatus(t *testing.T) {
	for sig, want := range map[os.Signal]int{os.Interrupt: 130, syscall.SIGTERM: 143, syscall.SIGHUP: 129} {
		w := unattachedWatch(t, time.Hour, never, never, nil)
		if code, asked := w.AskedToStop(); asked {
			t.Fatalf("asked to stop, with %d, before any signal", code)
		}
		w.signals <- sig
		select {
		case <-w.ctx.Done():
		case <-time.After(owed):
			t.Fatal("the signal did not cancel the context")
		}
		if code, asked := w.AskedToStop(); !asked || code != want {
			t.Errorf("%v: asked to stop %v with %d, want %d", sig, asked, code, want)
		}
	}
}

// A command that returns inside the grace exits with its own status: the
// watch stops, and nothing it would have done happens, the grace running out
// after it included.
//
// The grace runs out when this says, once Stop has returned. On a real clock
// Stop had the grace's 100ms from the signal to get there, and a loaded
// runner that took longer to come back to this goroutine saw the exit the
// test exists to rule out, for a command that had in fact returned in time.
func TestACommandThatReturnsInTimeKeepsItsOwnStatus(t *testing.T) {
	expire := make(chan time.Time, 1)
	w := clockedWatch(t, 100*time.Millisecond, func(time.Duration) <-chan time.Time { return expire },
		never, never, nil)
	w.Attach(nil, func() { w.closed.Add(1) })
	w.signals <- os.Interrupt
	<-w.ctx.Done()
	w.Stop()
	expire <- time.Now()
	if code, ok := w.exited(300 * time.Millisecond); ok {
		t.Fatalf("exited %d after the command returned on its own", code)
	}
	if w.closed.Load() != 0 || w.stderr.String() != "" {
		t.Errorf("a command that returned was reported as stopped: %q", w.stderr.String())
	}
}

// A second signal is somebody insisting: it exits at once, in the status of
// the signal that did it, with the terminal put back and nothing waited for.
func TestASecondSignalExitsAtOnce(t *testing.T) {
	w := newWatch(t, time.Hour, never, never, nil)
	w.signals <- syscall.SIGTERM
	<-w.ctx.Done()
	w.signals <- os.Interrupt
	code, ok := w.exited(owed)
	if !ok || code != 130 {
		t.Fatalf("exited %v with %d, want 130 at once", ok, code)
	}
	if w.restored.Load() != 1 {
		t.Error("the terminal was not put back")
	}
}

// A terminal that is gone is told twice, by the system and by the shell in it, and what ends a
// session sends a SIGTERM as well. Nobody is there to be in a hurry, so what the command has
// begun to end is let finish.
func TestAHangupIsNobodyInAHurry(t *testing.T) {
	const hup, term = syscall.SIGHUP, syscall.SIGTERM
	for _, before := range [][]os.Signal{{hup, hup, term}, {hup, term, hup}, {os.Interrupt, hup, hup}, {term, hup}} {
		synctest.Test(t, func(t *testing.T) {
			w := newWatch(t, time.Hour, never, never, nil)
			for _, sig := range before {
				w.signals <- sig
				synctest.Wait()
			}
			if w.ctx.Err() == nil {
				t.Errorf("%v: the command was not told", before)
			}
			if code, ok := w.exited(time.Minute); ok {
				t.Fatalf("%v: exited %d inside the grace", before, code)
			}
			w.signals <- term
			if code, ok := w.exited(time.Minute); !ok || code != 143 {
				t.Errorf("%v, and somebody who is: exited %v with %d, want 143", before, ok, code)
			}
		})
	}
}

// What the command has left is counted from the hang-up, and the work it holds is waited for
// once. The status is that of the signal that was sent on purpose.
func TestASignalAfterAHangupGivesTheCommandNoMoreTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		waits := 0
		w := newWatch(t, 3*time.Second, never, never, func() func() { waits++; return func() {} })
		began := time.Now()
		w.signals <- syscall.SIGHUP
		time.Sleep(2 * time.Second)
		w.signals <- syscall.SIGTERM
		code, ok := w.exited(time.Minute)
		if took := time.Since(began); !ok || code != 143 || took != 3*time.Second || waits != 1 {
			t.Errorf("exited %v with %d after %s, held work waited for %d times; want 143 after 3s, once", ok, code, took, waits)
		}
	})
}

// An editor is told of a terminal that is gone, once, and after everything that would keep one
// from opening: the hang-up reaches rta itself as well, and an editor that is not there yet
// looks for the stop.
func TestAHangupIsPassedOnToWhatHasTheTerminal(t *testing.T) {
	for _, tc := range []struct {
		lent    bool
		signals []os.Signal
		want    int32
	}{
		{true, []os.Signal{syscall.SIGHUP, syscall.SIGHUP, syscall.SIGHUP}, 1},
		{true, []os.Signal{syscall.SIGTERM, syscall.SIGHUP, syscall.SIGHUP}, 1},
		{true, []os.Signal{syscall.SIGTERM}, 0},
		{false, []os.Signal{syscall.SIGHUP, syscall.SIGHUP}, 0},
	} {
		synctest.Test(t, func(t *testing.T) {
			var early atomic.Bool
			w := newWatch(t, time.Hour, never, func() bool { return tc.lent }, nil)
			w.passOn = func() {
				early.Store(w.ctx.Err() == nil)
				w.passedOn.Add(1)
			}
			for _, sig := range tc.signals {
				w.signals <- sig
			}
			synctest.Wait()
			defer func() { w.signals <- syscall.SIGTERM; w.signals <- syscall.SIGTERM }()
			if told := w.passedOn.Load(); told != tc.want || early.Load() {
				t.Errorf("%v with the terminal lent (%v): told %d times, want %d, before the stop was marked: %v",
					tc.signals, tc.lent, told, tc.want, early.Load())
			}
		})
	}
}

// ^\ says where everything was and exits, whatever the command does and however far it is, and
// gives back what rta has outside of its process. What it says is of before that, which ends
// the calls that hang.
func TestASIGQUITSaysWhereEverythingWasAndExits(t *testing.T) {
	const many = 1000
	waiting := make(chan struct{})
	defer close(waiting)
	for range many {
		go func() { <-waiting }()
	}
	for _, returned := range []bool{false, true} {
		// In no bubble of synctest: what asks the system for a signal is the whole process's.
		w := newWatch(t, time.Hour, never, never, nil)
		var first atomic.Bool
		w.restore = func() {
			first.Store(strings.Contains(w.stderr.String(), "SIGQUIT: quit\n\ngoroutine ") && w.ctx.Err() != nil)
			w.restored.Add(1)
			if over := make(chan struct{}); !returned {
				go func() { w.Stop(); close(over) }()
				select {
				case <-over:
					t.Error("a command that returns as it is told ends rta, with a status of its own")
				case <-time.After(50 * time.Millisecond):
				}
			}
		}
		if returned {
			w.Stop()
		}
		w.signals <- syscall.SIGQUIT
		code, ok := w.exited(owed)
		if !ok || code != 131 || w.restored.Load() != 1 || !first.Load() {
			t.Errorf("exited %v with %d, taken back %d times, told and marked first: %v", ok, code, w.restored.Load(), first.Load())
		}
		if said := w.stderr.String(); strings.Count(said, "\ngoroutine ") < many || !strings.Contains(said, "app.(*Interrupts).run") {
			t.Errorf("it does not say where every goroutine was:\n%.2000s", said)
		}
	}
}

// What holds an exit back is the last that a command does, as a rule: an editor that was open for
// longer than the grace, and the store that is written after it. The command returns then with what
// came of it, and was reported as one that had not. What else it writes until then is let through,
// and nothing is any more once rta exits without it.
func TestACommandThatEndsWithWhatWasHeldAnswersForItself(t *testing.T) {
	for _, returns := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			release := make(chan struct{})
			var shut atomic.Bool
			w := newWatch(t, 3*time.Second, never, never, func() func() {
				<-release
				shut.Store(true)
				return func() { shut.Store(false) }
			})
			w.busy, w.patience = func() bool { return true }, time.Second
			w.signals <- syscall.SIGTERM
			time.Sleep(time.Minute)
			close(release)
			if code, ok := w.exited(300 * time.Millisecond); ok || shut.Load() {
				t.Fatalf("as the last write ended: exited %v with %d, no other let through: %v", ok, code, shut.Load())
			}
			if returns {
				w.Stop()
				if code, ok := w.exited(time.Minute); ok || w.stderr.String() != "" {
					t.Errorf("one that returned: exited %v with %d, said %q", ok, code, w.stderr.String())
				}
				w.signals <- syscall.SIGTERM // ends the watch
				w.exited(time.Minute)
				return
			}
			if code, ok := w.exited(time.Second); !ok || code != 143 || !shut.Load() {
				t.Errorf("one that did not: exited %v with %d, no other let through: %v; want 143 in a moment", ok, code, shut.Load())
			}
		})
	}
}

// What hangs may be whoever was to read it, with a full pipe between them. A terminal that is gone
// sends nothing that would hurry rta then, and a SIGQUIT is there for what hangs.
func TestAnExitDoesNotWaitForGoodForWhoeverReadsWhatItSays(t *testing.T) {
	outliveReaders() // The first one asks for signals from the goroutine that it is called in, for good.
	for _, tc := range []struct {
		signals []os.Signal
		want    int
	}{
		{[]os.Signal{syscall.SIGHUP, syscall.SIGHUP}, 129},
		{[]os.Signal{syscall.SIGTERM}, 143},
		{[]os.Signal{syscall.SIGQUIT}, 131},
		{[]os.Signal{syscall.SIGQUIT, syscall.SIGHUP}, 131},
		{[]os.Signal{syscall.SIGTERM, syscall.SIGQUIT}, 131},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWatch(t, time.Second, never, never, nil)
			full := make(chan struct{})
			defer close(full)
			w.Interrupts.stderr = writerFunc(func(p []byte) (int, error) {
				<-full
				return len(p), nil
			})
			began := time.Now()
			for _, sig := range tc.signals {
				w.signals <- sig
				time.Sleep(1500 * time.Millisecond)
			}
			code, ok := w.exited(time.Minute)
			if took := time.Since(began); !ok || code != tc.want || took > 10*time.Second || w.restored.Load() != 1 {
				t.Errorf("%v: exited %v with %d after %s, taken back %d times; want %d within seconds, and once",
					tc.signals, ok, code, took, w.restored.Load(), tc.want)
			}
		})
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// Once the command has returned a signal has rta exit at once and on its own terms, with what
// is held not waited for: its default action would leave the forwards that are still there.
func TestASignalOnceTheCommandHasReturnedExitsAtOnce(t *testing.T) {
	for sig, want := range map[os.Signal]int{os.Interrupt: 130, syscall.SIGTERM: 143} {
		synctest.Test(t, func(t *testing.T) {
			release := make(chan struct{})
			w := newWatch(t, time.Second, never, never, func() func() { <-release; return func() {} })
			go w.Stop()
			synctest.Wait()
			w.signals <- sig
			if code, ok := w.exited(time.Minute); !ok || code != want || w.restored.Load() != 1 || w.ctx.Err() != nil {
				t.Errorf("exited %v with %d, the terminal and the forwards seen to %d times, want %d and once",
					ok, code, w.restored.Load(), want)
			}
			close(release)
		})
	}
}

// A hang-up is in no hurry there either, since rta is ending as it is. The first one, from the
// system or from the shell, may have come while the command ran.
func TestAHangupOnceTheCommandHasReturnedLetsRtaEnd(t *testing.T) {
	for _, before := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			w := newWatch(t, time.Hour, never, never, nil)
			if before {
				w.signals <- syscall.SIGHUP
				<-w.ctx.Done()
			}
			w.Stop()
			w.signals <- syscall.SIGHUP
			w.signals <- syscall.SIGHUP
			if code, ok := w.exited(time.Minute); ok {
				t.Fatalf("exited %d in the middle of its end", code)
			}
			if status, asked := w.AskedToStop(); !asked || status != 129 {
				t.Errorf("known of: %v, with %d; want 129", asked, status)
			}
			w.signals <- syscall.SIGTERM
			if code, ok := w.exited(time.Minute); !ok || code != 143 {
				t.Errorf("and a SIGTERM: exited %v with %d, want 143", ok, code)
			}
		})
	}
}

// The two can come together, and which the watch sees first is a throw of the dice: here it is
// kept busy until both are there.
func TestASignalJustAfterTheCommandReturnedIsNoFirstOne(t *testing.T) {
	for range 30 {
		synctest.Test(t, func(t *testing.T) {
			busy := make(chan struct{})
			w := newWatch(t, time.Hour, never, func() bool { <-busy; return true }, nil)
			w.signals <- os.Interrupt
			synctest.Wait()
			w.Stop()
			w.signals <- syscall.SIGTERM
			close(busy)
			if code, ok := w.exited(time.Minute); !ok || code != 143 || w.ctx.Err() != nil {
				t.Errorf("exited %v with %d, want 143 at once", ok, code)
			}
		})
	}
}

// Nor does it matter whether the watch learns first that the command has returned, or that the
// work it was waiting for by then is done.
func TestASignalAfterACommandThatReturnedLateExitsAtOnce(t *testing.T) {
	for range 30 {
		synctest.Test(t, func(t *testing.T) {
			release, busy := make(chan struct{}), make(chan struct{})
			w := newWatch(t, time.Second, never, func() bool { <-busy; return true }, func() func() { <-release; return func() {} })
			w.signals <- syscall.SIGTERM
			time.Sleep(time.Minute)
			w.signals <- os.Interrupt
			synctest.Wait()
			go w.Stop()
			close(release)
			synctest.Wait()
			close(busy)
			if code, ok := w.exited(time.Minute); ok {
				t.Fatalf("exited %d under a command that returned", code)
			}
			w.signals <- syscall.SIGTERM
			if code, ok := w.exited(time.Minute); !ok || code != 143 {
				t.Errorf("a signal after that: exited %v with %d, want 143", ok, code)
			}
		})
	}
}

// mcp serve and the TUI stop on their own terms: no grace applies, so their
// shutdown is what it was, and only a second signal exits without them.
func TestACommandThatOwnsItsShutdownGetsNoDeadline(t *testing.T) {
	w := newWatch(t, 10*time.Millisecond, func() bool { return true }, never, nil)
	w.signals <- syscall.SIGTERM
	<-w.ctx.Done()
	if code, ok := w.exited(200 * time.Millisecond); ok {
		t.Fatalf("exited %d under a command that owns its shutdown", code)
	}
	w.signals <- syscall.SIGTERM
	if code, ok := w.exited(owed); !ok || code != 143 {
		t.Fatalf("a second signal: exited %v with %d, want 143", ok, code)
	}
}

// While an editor has the terminal, SIGINT is the editor's: emacs's C-g sends
// one to the whole foreground group. So is SIGQUIT, from the key beside it. SIGTERM
// is still rta's.
func TestASIGINTWhileTheTerminalIsLentIsTheChilds(t *testing.T) {
	w := newWatch(t, time.Hour, never, func() bool { return true }, nil)
	w.signals <- os.Interrupt
	w.signals <- os.Interrupt
	w.signals <- syscall.SIGQUIT
	select {
	case <-w.ctx.Done():
		t.Fatal("a SIGINT to the editor cancelled rta's command")
	case <-time.After(100 * time.Millisecond):
	}
	if code, ok := w.exited(10 * time.Millisecond); ok {
		t.Fatalf("exited %d on the editor's SIGINT", code)
	}
	w.signals <- syscall.SIGTERM
	select {
	case <-w.ctx.Done():
	case <-time.After(owed):
		t.Fatal("SIGTERM did not cancel the command while an editor ran")
	}
}

// The exit waits for held work — a store write, an edit's plaintext — and a
// second signal still cuts the wait short.
func TestTheExitWaitsForHeldWork(t *testing.T) {
	release := make(chan struct{})
	var resumed atomic.Int32
	settle := func() func() {
		<-release
		return func() { resumed.Add(1) }
	}
	w := newWatch(t, 10*time.Millisecond, never, never, settle)
	w.signals <- syscall.SIGTERM
	if code, ok := w.exited(200 * time.Millisecond); ok {
		t.Fatalf("exited %d with work still held", code)
	}
	close(release)
	if code, ok := w.exited(owed); !ok || code != 143 {
		t.Fatalf("exited %v with %d once the work was done, want 143", ok, code)
	}

	blocked := func() func() { select {} }
	w = newWatch(t, 10*time.Millisecond, never, never, blocked)
	w.signals <- syscall.SIGTERM
	if code, ok := w.exited(100 * time.Millisecond); ok {
		t.Fatalf("exited %d with work still held", code)
	}
	w.signals <- syscall.SIGTERM
	if code, ok := w.exited(owed); !ok || code != 143 {
		t.Fatalf("a second signal while waiting: exited %v with %d, want 143", ok, code)
	}

	// A command returning while the work settles is not exited under: Stop waits
	// for the same work, each settling is undone, and the command's own status
	// stands.
	//
	// Stop comes once the watch is settling, which settle itself says, and
	// not after a pause long enough for the grace to have run out: a runner
	// that had not got the watch to its timer 50ms into a 10ms grace saw
	// Stop first, a watch that never settled, and nothing to resume.
	release = make(chan struct{})
	settling := make(chan struct{})
	resumes := make(chan struct{}, 2)
	var once sync.Once
	w = newWatch(t, 10*time.Millisecond, never, never, func() func() {
		once.Do(func() { close(settling) })
		<-release
		return func() {
			resumed.Add(1)
			resumes <- struct{}{}
		}
	})
	w.signals <- syscall.SIGTERM
	<-settling
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		w.Stop()
	}()
	<-w.done
	close(release)
	if code, ok := w.exited(200 * time.Millisecond); ok {
		t.Fatalf("exited %d after the command returned", code)
	}
	for range 2 {
		select {
		case <-resumes:
		case <-time.After(owed):
			t.Fatal("settling was not resumed for the command that returned")
		}
	}
	<-stopped
	if n := resumed.Load(); n != 2 {
		t.Errorf("settling was resumed %d times, want once for the watch and once for Stop", n)
	}
}

// A command that was cancelled returns, and what it started may still be at work: a
// program renewing the login it was asked for is let finish, and the lock against a second
// renewal is on the disk until then. An exit in between leaves both to nobody.
func TestStopWaitsForWhatTheCommandLeftAtWork(t *testing.T) {
	for name, onTTY := range map[string]bool{"a terminal": true, "a file": false} {
		t.Run(name, func(t *testing.T) {
			release := make(chan struct{})
			var resumed atomic.Int32
			w := newWatch(t, time.Hour, never, never, func() func() {
				<-release
				return func() { resumed.Add(1) }
			})
			w.onTTY, w.patience = onTTY, time.Millisecond
			w.signals <- os.Interrupt
			<-w.ctx.Done()
			stopped := make(chan struct{})
			go func() {
				defer close(stopped)
				w.Stop()
			}()
			// The person is told, once, and only the person.
			for end := time.Now().Add(owed); onTTY && w.stderr.String() == "" && time.Now().Before(end); {
				time.Sleep(time.Millisecond)
			}
			select {
			case <-stopped:
				t.Fatal("Stop returned with work still held")
			case <-time.After(50 * time.Millisecond):
			}
			if said := strings.Count(w.stderr.String(), "ctrl-c exits without waiting"); (said == 1) != onTTY || !onTTY && w.stderr.String() != "" {
				t.Errorf("said %q", w.stderr.String())
			}
			close(release)
			select {
			case <-stopped:
			case <-time.After(owed):
				t.Fatal("Stop did not return once the work was done")
			}
			// What main still has to write on its way out is let through.
			if resumed.Load() != 1 {
				t.Errorf("settling was resumed %d times, want once", resumed.Load())
			}
		})
	}
}

// On a terminal the report starts a line of its own: it ran on from the
// "Passphrase: " of a prompt still waiting, or from an echoed ^C. So it does
// wherever a prompt is still waiting, since a prompt asks whenever standard
// input is a terminal and writes its words to standard error wherever that
// goes. Anywhere else nothing is added before it.
func TestAForcedExitOnATerminalIsReportedOnALineOfItsOwn(t *testing.T) {
	for _, tc := range []struct{ tty, prompting bool }{{true, false}, {false, true}, {true, true}, {false, false}} {
		w := unattachedWatch(t, 10*time.Millisecond, never, never, nil)
		w.onTTY = tc.tty
		w.prompting = func() bool { return tc.prompting }
		w.Attach(nil, nil)
		w.signals <- syscall.SIGTERM
		if _, ok := w.exited(owed); !ok {
			t.Fatal("no exit")
		}
		fresh := tc.tty || tc.prompting
		if got := w.stderr.String(); strings.HasPrefix(got, "\n") != fresh || strings.HasPrefix(got, "\n\n") ||
			!strings.Contains(got, "stopped by SIGTERM") {
			t.Errorf("stderr a terminal %v, a prompt open %v: %q", tc.tty, tc.prompting, got)
		}
	}
}

// A prompt for a secret, a value, a seed or a yes reads the terminal with a call
// that does not return when a signal arrives, so ^C at one cost the whole grace
// and ended in an error written for a hung command: "stopped by SIGINT: `rta kv
// set` had not returned 3s after being asked to stop". Nothing is going to
// return, and the person has just answered. The exit is at once and says what
// happened, on a line of its own, with the status a shell expects.
func TestAnInterruptAtAPromptThatCannotHearItEndsAtOnceAndSaysSo(t *testing.T) {
	for sig, want := range map[os.Signal]int{os.Interrupt: 130, syscall.SIGTERM: 143} {
		w := newWatch(t, time.Hour, never, never, nil)
		w.prompting = func() bool { return true }
		w.deafPrompt = func() bool { return true }
		w.signals <- sig
		code, ok := w.exited(owed)
		if !ok || code != want {
			t.Fatalf("%v: exited %v with %d, want %d at once", sig, ok, code, want)
		}
		got := w.stderr.String()
		if !strings.HasPrefix(got, "\n") || !strings.Contains(got, "cancelled") || strings.Contains(got, "had not returned") {
			t.Errorf("%v: stderr = %q, want a line of its own that says cancelled and no hung-command report", sig, got)
		}
		if w.closed.Load() != 1 || w.undone.Load() != 1 || w.restored.Load() != 1 {
			t.Errorf("%v: plugins closed %d times, locks given back %d times, terminal restored %d times, "+
				"want once each", sig, w.closed.Load(), w.undone.Load(), w.restored.Load())
		}
	}
}

// A prompt that stops waiting by itself when the context is cancelled answers
// the interrupt in its own words ("Not confirmed — nothing was changed", its
// own status), so the exit leaves it to.
func TestAnInterruptAtAPromptThatHearsTheContextIsLeftToItsOwnAnswer(t *testing.T) {
	w := newWatch(t, time.Hour, never, never, nil)
	w.prompting = func() bool { return true }
	w.deafPrompt = func() bool { return false }
	w.signals <- os.Interrupt
	select {
	case <-w.ctx.Done():
	case <-time.After(owed):
		t.Fatal("the interrupt did not cancel the command's context")
	}
	if code, ok := w.exited(300 * time.Millisecond); ok {
		t.Fatalf("exited with %d before the prompt answered", code)
	}
}

// A command that owns its shutdown has no grace to cut short.
func TestACommandThatOwnsItsShutdownIsNotCutShortAtAPrompt(t *testing.T) {
	w := newWatch(t, time.Hour, func() bool { return true }, never, nil)
	w.prompting = func() bool { return true }
	w.deafPrompt = func() bool { return true }
	w.signals <- os.Interrupt
	if code, ok := w.exited(300 * time.Millisecond); ok {
		t.Fatalf("exited with %d though the command owns its shutdown", code)
	}
}

// The report is the command line's error, in the format it asked for.
func TestAForcedExitIsReportedInTheFormatAskedFor(t *testing.T) {
	root := NewRoot(registry.New(), "test")
	if err := root.PersistentFlags().Set("output", "json"); err != nil {
		t.Fatal(err)
	}
	w := newWatch(t, 10*time.Millisecond, never, never, nil)
	w.Attach(root, nil)
	w.signals <- syscall.SIGTERM
	if _, ok := w.exited(owed); !ok {
		t.Fatal("no exit")
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(w.stderr.String()), &env); err != nil {
		t.Fatalf("stderr is not json: %v\n%s", err, w.stderr.String())
	}
	if env["code"] != CodeSignal {
		t.Errorf("code = %v, want %s", env["code"], CodeSignal)
	}
}

// Under plugin dev the report is the command plugin dev ran after `--`: named
// as that command, and drawn in the format its own flags asked for, which only
// the root it ran in parsed. Reported for main's root, it named `rta plugin
// dev` and was drawn pretty for a command that had asked for json.
func TestAForcedExitUnderPluginDevIsReportedForTheCommandItRan(t *testing.T) {
	outer := NewRoot(registry.New(), "test")
	nested := NewRoot(registry.New(), "test")
	w := unattachedWatch(t, 10*time.Millisecond, never, never, nil)
	var line atomic.Pointer[commandLine]
	w.nested = line.Load
	w.Attach(outer, nil)
	line.Store(&commandLine{root: nested, args: []string{"doctor", "-o", "json"}})
	w.signals <- syscall.SIGTERM
	if _, ok := w.exited(owed); !ok {
		t.Fatal("no exit")
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(w.stderr.String()), &env); err != nil {
		t.Fatalf("stderr is not json: %v\n%s", err, w.stderr.String())
	}
	if msg, _ := env["message"].(string); env["code"] != CodeSignal || !strings.Contains(msg, "`rta doctor`") {
		t.Errorf("report = %v, want %s naming `rta doctor`", env, CodeSignal)
	}
}

// plugin dev marks the command line it runs for as long as it runs it.
func TestRunningNestedMarksTheCommandLineUntilItReturns(t *testing.T) {
	root := NewRoot(registry.New(), "test")
	done := runningNested(root, []string{"doctor"})
	if got := nestedLine.Load(); got == nil || got.root != root || len(got.args) != 1 {
		t.Errorf("while it runs, the nested line is %v", got)
	}
	done()
	if got := nestedLine.Load(); got != nil {
		t.Errorf("once it has returned, the nested line is %v", got)
	}
}

// aloneAs names what a test does in the process of its own that it has started (alone).
const aloneAs = "RTA_TEST_ALONE_AS"

// alone starts the test it is called from once more, in a process of its own that has mode in
// aloneAs, prepared as prepare says. A signal is the whole process's, and so is an exit. The
// group is its own too, so that a hang-up passed on by mistake does not reach the go command.
func alone(t *testing.T, mode string, prepare func(*exec.Cmd)) (*exec.Cmd, *lockedBuffer) {
	t.Helper()
	// Without the limit one whose exit hangs is there for good: only the go command has one.
	self := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.timeout="+(3*owed).String())
	// What it leaves in the temporary directory as it exits goes with this test.
	self.Env = append(os.Environ(), aloneAs+"="+mode, "TMPDIR="+t.TempDir())
	said := &lockedBuffer{}
	self.Stdout, self.Stderr = said, said
	self.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if prepare != nil {
		prepare(self)
	}
	if err := self.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = self.Process.Kill() })
	return self, said
}

// sends has this process get sig, as from outside.
func sends(sig syscall.Signal) { _ = syscall.Kill(os.Getpid(), sig) }

// until waits for reached, and ends the test when it does not come.
func until(t *testing.T, what string, reached func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * owed); !reached(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

// unheard makes the standard error of this process a pipe whose reader is gone, as the `tee` is
// that the same ^C, or the same hang-up, has ended.
func unheard(t *testing.T) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Dup2(int(w.Fd()), 2); err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
}

// An exit that a signal takes leaves no forward behind, whether the command was still running or
// had returned, with the plugins of what it left behind it still ending. Nor the text that is
// open in an editor.
func TestAnExitThatASignalTakesLeavesNothingBehind(t *testing.T) {
	modes := map[string]func(ctx context.Context, i *Interrupts){
		"a second one": func(ctx context.Context, _ *Interrupts) {
			sends(syscall.SIGINT)
			<-ctx.Done()
			if !shutdown.Asked() {
				t.Fatal("the command was told before what looks for the stop could see it")
			}
			sends(syscall.SIGINT)
		},
		"one once the command has returned": func(_ context.Context, i *Interrupts) {
			i.Stop()
			sends(syscall.SIGINT)
		},
		"the quit key": func(context.Context, *Interrupts) { sends(syscall.SIGQUIT) },
		"the quit key, with nobody to read what it says": func(context.Context, *Interrupts) {
			unheard(t)
			sends(syscall.SIGQUIT)
		},
		// The person is asked for something, so the exit is at once.
		"with nobody to read why": func(_ context.Context, i *Interrupts) {
			unheard(t)
			shutdown.Prompting()
			i.Attach(nil, nil)
			sends(syscall.SIGHUP)
		},
		"a terminal closed as rta ends": func(_ context.Context, i *Interrupts) {
			i.Stop()
			sends(syscall.SIGHUP)
			time.Sleep(50 * time.Millisecond)
			tunnel.HangUp()
			editor.Scrub()
			os.Exit(0)
		},
	}
	pid := filepath.Join(t.TempDir(), "pid")
	if mode := os.Getenv(aloneAs); mode != "" {
		testenv.ProgramsFirst(t, map[string]string{"kubectl": "echo $$ > '" + pid + "'\necho 'Forwarding from 127.0.0.1:1 -> 5432'\nexec sleep 60\n"})
		if _, verr := tunnel.Open(context.Background(), "lab", tunnel.Target{Kube: "homelab/databases/svc/postgres:5432"}); verr != nil {
			t.Fatal(verr)
		}
		raw, err := os.ReadFile(pid)
		if err != nil {
			t.Fatal(err)
		}
		dir, _, err := editor.PrivateDir("rta-test-")
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("kubectl is %s\nthe text is in %s\n", strings.TrimSpace(string(raw)), dir)
		ctx, i := WatchSignals(context.Background())
		modes[mode](ctx, i)
		time.Sleep(owed)
		t.Fatal("it was not ended")
	}
	for mode, want := range map[string]int{"a second one": 130, "one once the command has returned": 130, "the quit key": 131,
		"the quit key, with nobody to read what it says": 131, "with nobody to read why": 129, "a terminal closed as rta ends": 0} {
		self, said := alone(t, mode, nil)
		if err := self.Wait(); self.ProcessState.ExitCode() != want {
			t.Errorf("%s: it ended with %v, want %d\n%s", mode, err, want, said)
		}
		told := func(what string) string {
			_, word, _ := strings.Cut(said.String(), what+" ")
			word, _, _ = strings.Cut(word, "\n")
			return word
		}
		kubectl, err := strconv.Atoi(told("kubectl is"))
		if err != nil {
			t.Fatalf("%s: %v\n%s", mode, err, said)
		}
		until(t, mode+": the forward is still there", func() bool { return syscall.Kill(kubectl, 0) != nil })
		if _, err := os.Stat(told("the text is in")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the text is still there: %v\n%s", mode, err, said)
		}
	}
}

// The system tells the leader of a session that its terminal is gone, and nobody else: an rta
// that is it tells the editor that has the terminal, and any other leaves that to the shell it
// was started by. What else there is in its group is somebody else's.
func TestAHangupIsPassedOnByTheLeaderOfTheSession(t *testing.T) {
	if mode := os.Getenv(aloneAs); mode != "" {
		editor := exec.Command("/bin/sh", "-c", "exec sleep 60")
		if err := editor.Start(); err != nil {
			t.Fatal(err)
		}
		if mode != "leads, with no editor" {
			shutdown.LendTerminal()
		}
		ctx, _ := WatchSignals(context.Background())
		sends(syscall.SIGHUP)
		<-ctx.Done()
		ended := make(chan struct{})
		go func() { _ = editor.Wait(); close(ended) }()
		select {
		case <-ended:
			fmt.Println("the editor was told")
		case <-time.After(map[string]time.Duration{"leads": owed}[mode] + 300*time.Millisecond):
			fmt.Println("the editor was not told")
			_ = editor.Process.Kill()
		}
		os.Exit(0)
	}
	leads := func(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
	for mode, tc := range map[string]struct {
		prepare func(*exec.Cmd)
		want    string
	}{
		"leads":  {leads, "the editor was told"},
		"is led": {nil, "the editor was not told"},

		"leads, with no editor": {leads, "the editor was not told"},
	} {
		self, said := alone(t, mode, tc.prepare)
		if err := self.Wait(); err != nil || !strings.Contains(said.String(), tc.want+"\n") {
			t.Errorf("an rta that %s: %v, said %q, want %q", mode, err, said, tc.want)
		}
	}
}

// What nohup starts has the hang-up ignored, and is to go on without its terminal.
func TestWhatIsToOutliveItsTerminalDoes(t *testing.T) {
	if os.Getenv(aloneAs) != "" {
		ctx, _ := WatchSignals(context.Background())
		sends(syscall.SIGHUP)
		select {
		case <-ctx.Done():
			fmt.Println("the hang-up stopped it")
		case <-time.After(200 * time.Millisecond):
		}
		sends(syscall.SIGTERM)
		<-ctx.Done()
		os.Exit(0)
	}
	self, said := alone(t, "nohup", func(c *exec.Cmd) {
		c.Path, c.Args = "/bin/sh", append([]string{"sh", "-c", `trap '' HUP; exec "$0" "$@"`}, c.Args...)
	})
	if err := self.Wait(); err != nil || said.String() != "" {
		t.Errorf("it ended with %v and said %q", err, said)
	}
}
