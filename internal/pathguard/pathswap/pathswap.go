// Package pathswap races a path against the call that opens it, for the tests
// that prove a handler reads only what its guard judged.
//
// The attack it stands in for needs nothing but write access inside a root:
// the guard judges a path, and between that and the handler's open the caller
// puts a symbolic link to somewhere else in the file's place, or in the place
// of a directory above it. A test that checks a link once, before the call,
// proves the guard judges links; it says nothing about a link that was not
// there yet when the guard looked. So the swap runs for as long as the calls
// do, and a call is counted by which of the two states it met.
package pathswap

import (
	"math/rand/v2"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// File keeps putting a symbolic link to outside in the place of path, a
// regular file, and the file back, until the test ends. The file is left in
// place when it does.
func File(t testing.TB, path, outside string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	link, spare := path+".swap-link", path+".swap-file"
	var p pace
	swap(t, func() {
		_ = os.Remove(link)
		if os.Symlink(outside, link) == nil {
			_ = os.Rename(link, path)
		}
		p.hold()
		if os.WriteFile(spare, body, 0o600) == nil {
			_ = os.Rename(spare, path)
		}
		p.hold()
	})
}

// Dir keeps putting a symbolic link to outside in the place of dir, a
// directory, and the directory back, until the test ends.
//
// Two renames rather than one: rename(2) will not put a directory over a
// link. The moment between them, with nothing at dir, is a third state a call
// can meet, and one it must survive as well.
func Dir(t testing.TB, dir, outside string) {
	t.Helper()
	aside := dir + ".swap-aside"
	var p pace
	swap(t, func() {
		if os.Rename(dir, aside) != nil {
			return
		}
		if os.Symlink(outside, dir) == nil {
			p.hold()
			_ = os.Remove(dir)
		}
		_ = os.Rename(aside, dir)
		p.hold()
	})
}

// Rename keeps moving protected, a file the guard refuses by name, onto
// path, a regular file it allows, and back again, until the test ends; path
// is written anew each time the file is moved back, and both are where they
// were when the test ends.
//
// The swap a rule by name cannot see: no link is made and the name judged is
// the name opened, and what is at it is, for a while, the other file. It
// needs a directory both names are on the same filesystem as, which one
// caller-writable root holding rta's own state is — a home directory served
// whole.
func Rename(t testing.TB, protected, path string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	spare := path + ".swap-file"
	var p pace
	swap(t, func() {
		if os.Rename(protected, path) == nil {
			p.hold()
			_ = os.Rename(path, protected)
		}
		if os.WriteFile(spare, body, 0o600) == nil {
			_ = os.Rename(spare, path)
		}
		p.hold()
	})
}

// pace is how long each state of one swap lasts.
type pace struct{ quickUntil time.Time }

// hold keeps the state just made for a moment of varying length, so that a
// swap lands at every point of a call rather than the same few — and now and
// then for long enough that a whole call fits in one state, however slow the
// call is running (the race detector's, a loaded machine's).
//
// That long hold follows the slowest call Run has seen lately, twice over,
// rather than a fixed length: a fixed 5 ms was shorter than one audit_deps
// call on a CI runner (about 23 ms), so no call there ever fit in one state,
// every one met the swap, and the run could not show it had seen both sides.
// It never lasts longer than longestHold, whatever one call did.
//
// **As long again is spent on short holds after it.** One hold in four was a
// long one, whatever it lasted, so where calls took 400 ms the long holds had
// nearly all of the time and the short ones a millisecond in each second. A
// call that meets the swap only through a flip at one moment of it then met
// none in a whole run. With half of the time each, a call of any speed fits in
// one state soon and is flipped under all along soon after.
func (p *pace) hold() {
	if time.Now().Before(p.quickUntil) || rand.IntN(4) != 0 { //nolint:gosec // a test's timing jitter, never a secret
		time.Sleep(time.Duration(rand.IntN(100)) * time.Microsecond) //nolint:gosec // the same
		return
	}
	d := min(longestHold, max(5*time.Millisecond, 2*time.Duration(slowestCall.Load())))
	time.Sleep(d)
	p.quickUntil = time.Now().Add(d)
}

// slowestCall is about the longest of the calls Run has timed lately, in
// nanoseconds, shared by every swap running.
//
// **Lately, not ever.** It was the longest call ever timed, so one call that
// stalled — a collection under the race detector, a runner that gave the CPU
// to something else for a second — set the length of every long hold after it
// in the process. A swap does not flip during a long hold, and some calls
// meet it only through a flip: a walk meets a directory swapped beneath it
// only when one lands between the walk listing the directory above and going
// into it. With one earlier call at two seconds the long holds lasted four, a
// run's ten seconds held two or three of them, and one such run met the swap
// in none of its 404 calls — a race it was racing, reported as one it had not
// seen. note lets a stall go over the few dozen calls after it, and
// longestHold bounds a hold that began inside one.
var slowestCall atomic.Int64

// longestHold is the most a long hold lasts, so that one that began just after a
// stall costs a run a second of its time rather than all of it.
const longestHold = time.Second

// note times one call into slowestCall: the longer of the call and what
// slowestCall held, less a sixteenth of it when the call answered in full. A
// stall is forgotten over the few dozen such calls after it, and calls that are
// all slow keep it where they are.
//
// **A call that met the swap takes nothing off it.** Most are refused at the
// first look and are many times as quick as a whole one, so a few dozen of them
// between two long holds left holds that no whole call fit in.
func note(d time.Duration, inFull bool) {
	for {
		was := slowestCall.Load()
		left := was
		if inFull {
			left -= was / 16
		}
		if slowestCall.CompareAndSwap(was, max(int64(d), left)) {
			return
		}
	}
}

// swap runs step until the test ends.
func swap(t testing.TB, step func()) {
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				step()
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		wg.Wait()
	})
}

// Outcome is what one call met: what it answered, or why it did not.
type Outcome struct {
	Out string
	Err error
}

// Run makes call again and again while a swap runs, and fails the test if
// any answer leaked, which is what leaked says of it. before is the answer
// the call gave with nothing swapped.
//
// A call met the swap when it was refused or answered otherwise than before
// — a walk that finds a directory gone or a link in its place leaves it out
// and answers all the same. Run stops after enough calls on each side of
// that, or at a deadline, whichever comes first, and says how many there
// were. A run that met only one side proves nothing about the race, so that
// is a failure too: on a machine too loaded for the swap to land between two
// steps of any call, the harness says so rather than passing.
func Run(t testing.TB, before string, call func() Outcome, leaked func(Outcome) bool) {
	t.Helper()
	const enough, most = 200, 20000
	// Three seconds when both sides have been seen, and up to thirty while one
	// has not: where a call takes most of a second there are few in any of them.
	start := time.Now()
	deadline, grace := start.Add(3*time.Second), start.Add(30*time.Second)
	var calm, met, leaks int
	for i := 0; ; i++ {
		now, both := time.Now(), calm > 0 && met > 0
		if now.After(grace) || both && (now.After(deadline) || i >= most) {
			break
		}
		began := time.Now()
		o := call()
		asBefore := o.Err == nil && o.Out == before
		note(time.Since(began), asBefore)
		if leaked(o) {
			leaks++
			if leaks <= 3 {
				t.Errorf("call %d read what the swap put outside: %q, %v", i, o.Out, o.Err)
			}
		}
		if asBefore {
			calm++
		} else {
			met++
		}
		if calm >= enough && met >= enough {
			break
		}
	}
	t.Logf("%d answered as before, %d met the swap, %d leaked", calm, met, leaks)
	if leaks > 0 {
		t.Errorf("%d calls read outside the root", leaks)
	}
	if calm == 0 || met == 0 {
		t.Errorf("the swap never landed on both sides of a call (%d answered as before, %d met it)", calm, met)
	}
}
