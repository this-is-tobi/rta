package filelock

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A clock that steps moves every stamp there is against the present: set back,
// it leaves them in the future, and set forward, or a machine woken from sleep,
// it makes the freshest of them old. These set the stamp by hand, which is the
// same thing and needs no clock to be moved.

func stamp(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// Dated ahead of the clock, a lock whose holder died had a negative age, which
// is under any lease: it held every caller off until the clock caught up with
// it, which for one from a machine with the wrong date is never.
func TestAnAbandonedLockIsReclaimedWhateverItsDate(t *testing.T) {
	for name, off := range map[string]time.Duration{
		"an hour ahead":     time.Hour,
		"a year ahead":      365 * 24 * time.Hour,
		"ahead by a moment": testLease / 2,
		"an hour old":       -time.Hour,
	} {
		t.Run(name, func(t *testing.T) {
			path := lockPath(t)
			if err := os.WriteFile(path, []byte("1 abandoned\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			stamp(t, path, time.Now().Add(off))
			release, err := Acquire(path, testLease, DefaultRetry, DefaultTimeout)
			if err != nil {
				t.Fatalf("a lock nobody holds was not reclaimed: %v", err)
			}
			release()
		})
	}
}

// A holder that is alive says so within a beat of the step, and until then its
// stamp is worth nothing in either direction: judged by it, a waiter that
// looked in that beat broke the lock of a holder that was working.
func TestAClockStepDoesNotCostALiveHolderItsLock(t *testing.T) {
	// Long enough that the beat the holder owes lands well before a waiter
	// may conclude anything, on a machine that is slow about it too.
	const lease = 5 * time.Second
	for name, off := range map[string]time.Duration{
		"set back":    time.Hour,
		"set forward": -time.Hour,
	} {
		t.Run(name, func(t *testing.T) {
			path := lockPath(t)
			release, err := Acquire(path, lease, DefaultRetry, DefaultTimeout)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			held, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			stamp(t, path, time.Now().Add(off))
			second, err := Acquire(path, lease, DefaultRetry, 20*time.Millisecond)
			if err == nil {
				second()
				t.Fatal("a clock step let a second caller in beside a live holder")
			}
			if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, held) {
				t.Errorf("the lock holds %q (%v), want the live holder's own", now, err)
			}
		})
	}
}

// Set back, the clock makes the renewal of a live holder earlier than the stamp
// a waiter judged, and a renewal is any stamp but that one.
func TestBreakingALockDatedAheadLeavesARenewalToThePresentAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "resource.lock")
	token := []byte("1 still alive\n")
	if err := os.WriteFile(path, token, 0o600); err != nil {
		t.Fatal(err)
	}
	stamp(t, path, time.Now().Add(time.Hour))
	judged, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	stamp(t, path, time.Now())
	if err := breakStale(path, judged); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, token) {
		t.Errorf("a lock renewed after it was judged was broken: %q, %v", got, err)
	}
}

// A caller that will not queue for as long as the watch takes would otherwise
// never see it through, and nor would the next: each would time out behind a
// holder that is not there. The one with no patience at all is every impatient
// one on a machine slow enough that its time is over before its first look.
func TestAShortWaitStillReclaimsAnAbandonedLock(t *testing.T) {
	path := lockPath(t)
	if err := os.WriteFile(path, []byte("1 abandoned\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stamp(t, path, time.Now().Add(-time.Hour))
	release, err := Acquire(path, testLease, DefaultRetry, 0)
	if err != nil {
		t.Fatalf("a lock nobody holds was not reclaimed: %v", err)
	}
	release()
}
