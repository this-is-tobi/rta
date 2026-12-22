package filelock

import (
	"os"
	"testing"
	"time"
)

// lookAt has w look at a lock stamped at, as it stands at now. No time passes:
// both are what the test says they are.
func lookAt(t *testing.T, w *watch, path string, at, now time.Time) {
	t.Helper()
	stamp(t, path, at)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	w.look(info, now)
}

func watched(t *testing.T) (w *watch, path string, beat time.Duration, now time.Time) {
	t.Helper()
	path = lockPath(t)
	if err := os.WriteFile(path, []byte("1 somebody\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w = &watch{lease: time.Minute}
	return w, path, beatOf(w.lease), time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
}

func TestALockIsAbandonedOnceItsBeatsHaveBeenMissed(t *testing.T) {
	for name, off := range map[string]time.Duration{"ahead": time.Hour, "old": -time.Hour} {
		t.Run(name, func(t *testing.T) {
			w, path, beat, now := watched(t)
			at := now.Add(off)
			for i := range quietBeats {
				lookAt(t, w, path, at, now.Add(time.Duration(i)*beat))
				if w.abandoned() {
					t.Fatalf("given up for dead after %d beats of %d", i, quietBeats)
				}
			}
			lookAt(t, w, path, at, now.Add(quietBeats*beat))
			if !w.abandoned() {
				t.Error("still taken for held after every beat it owed was missed")
			}
		})
	}
}

// Another stamp is a renewal wherever it lands, and a lock dated within its
// lease is held however long it has not moved: the lease is what a holder that
// is only slow is given.
func TestALockThatIsRenewedOrWithinItsLeaseIsNeverAbandoned(t *testing.T) {
	t.Run("renewed on another clock", func(t *testing.T) {
		w, path, beat, now := watched(t)
		for i := range 20 {
			at := now.Add(time.Duration(i) * beat)
			lookAt(t, w, path, at.Add(-time.Hour), at)
			if w.abandoned() {
				t.Fatalf("a holder that renews every beat, an hour behind, was given up for dead at beat %d", i)
			}
		}
	})
	t.Run("renewed to an earlier date", func(t *testing.T) {
		w, path, beat, now := watched(t)
		for i := range quietBeats {
			lookAt(t, w, path, now.Add(time.Hour), now.Add(time.Duration(i)*beat))
		}
		lookAt(t, w, path, now, now.Add(quietBeats*beat))
		if w.abandoned() || w.quiet != 0 {
			t.Errorf("a renewal to the present left %s of silence held against the holder", w.quiet)
		}
	})
	t.Run("within its lease", func(t *testing.T) {
		w, path, beat, now := watched(t)
		for i := range beats {
			lookAt(t, w, path, now, now.Add(time.Duration(i)*beat))
			if w.abandoned() {
				t.Fatalf("a lock %d beats into its lease was given up for dead", i)
			}
		}
	})
}

// Two looks with an hour between them are not an hour of silence: a waiter the
// machine did not run comes back beside a holder it did not run either.
func TestAPauseOfTheWaiterIsNotTheHoldersSilence(t *testing.T) {
	w, path, _, now := watched(t)
	lookAt(t, w, path, now, now)
	lookAt(t, w, path, now, now.Add(time.Hour))
	if w.abandoned() {
		t.Error("a holder was given up for dead for the time its waiter was not looking")
	}
}

// A lock somebody may hold is not waited for past the deadline, and neither is
// one first seen in this state after it: only a watch already under way is seen
// through.
func TestOnlyAWatchUnderWayOutlastsTheDeadline(t *testing.T) {
	for name, tc := range map[string]struct {
		at, looked time.Duration
		want       bool
	}{
		"dated ahead, seen before it": {time.Hour, -time.Second, true},
		"long quiet, seen before it":  {-time.Hour, -time.Second, true},
		"within its lease":            {0, -time.Second, false},
		"dated ahead, seen after it":  {time.Hour, time.Second, false},
	} {
		t.Run(name, func(t *testing.T) {
			w, path, _, deadline := watched(t)
			lookAt(t, w, path, deadline.Add(tc.at), deadline.Add(tc.looked))
			lookAt(t, w, path, deadline.Add(tc.at), deadline.Add(tc.looked+time.Second))
			if got := w.undecided(deadline); got != tc.want {
				t.Errorf("undecided = %v, want %v", got, tc.want)
			}
		})
	}
	if (&watch{lease: time.Minute}).undecided(time.Now()) {
		t.Error("a waiter that has seen no lock stays past its deadline for one")
	}
}

// What the defaults promise each other: a waiter that finds an abandoned lock
// has it before its own patience runs out.
func TestAnAbandonedLockIsDecidedWithinTheDefaultWait(t *testing.T) {
	if takes := quietBeats * beatOf(DefaultStale); takes >= DefaultTimeout {
		t.Errorf("the watch takes %s, and a caller waits %s", takes, DefaultTimeout)
	}
}
