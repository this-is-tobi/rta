package filelock

import (
	"os"
	"time"
)

// quietBeats is how many beats in a row a waiter has to see missed before it
// takes a lock dated outside its lease for an abandoned one.
//
// More than one, since a beat is a timer in a process the machine may be slow
// to run. And few enough that a waiter is done with them before its own patience
// is: three beats of the default lease are a second and a half, against the two
// seconds a caller queues.
const quietBeats = 3

// watch is what one waiter has seen of the sentinel, and how it tells a holder
// that is gone from one that is working.
//
// **A stamp is a time on the wall clock, and the wall clock is set.** Its age
// was the whole test, and it answers for the holder only while the clock runs
// evenly. Set back, or read on a machine whose date is behind, a dead holder's
// stamp is in the future and its age is negative, which is under any lease: the
// lock was never reclaimed. Set forward, or on a laptop opened again after an
// hour, a live holder's stamp is an hour old, and a waiter that looked before
// the holder's next beat broke the lock of a caller that was still working,
// which is the lost write this package exists to prevent.
//
// So the date only raises the question, and silence answers it, which is what
// a lease is about: a live holder stamps the sentinel with the present every
// beat, by a timer no clock setting moves, so a stamp outside the lease in
// either direction is replaced within a beat or belongs to nobody. The waiter
// times that silence itself, on the clock that is never set.
//
// The price is that a lock left by a crash costs the next caller a few beats,
// where a date long past used to be taken at its word.
type watch struct {
	lease time.Duration
	// seen is the sentinel as the last look found it, nil before the first.
	seen os.FileInfo
	// since is the first look that found it so, and last the latest.
	since, last time.Time
	// quiet is how long it has been watched without changing.
	quiet time.Duration
}

// look takes in the sentinel as a waiter found it at now. A lock released and
// taken again is another file, and a renewal is another stamp, earlier or
// later: either starts the watch over.
//
// The time between two looks counts for a beat at most. A waiter the machine
// did not run for a minute, a frozen container or a paused virtual machine,
// comes back beside a holder that was not run either, and what neither of them
// was there for is not the holder's silence.
func (w *watch) look(info os.FileInfo, now time.Time) {
	if w.seen == nil || !unmoved(w.seen, info) {
		w.since, w.quiet = now, 0
	} else {
		w.quiet += min(now.Sub(w.last), beatOf(w.lease))
	}
	w.seen, w.last = info, now
}

// unmoved reports whether now is the sentinel as before found it: the same file,
// with the stamp it had.
func unmoved(before, now os.FileInfo) bool {
	return os.SameFile(before, now) && before.ModTime().Equal(now.ModTime())
}

// dated reports whether the stamp last seen is one a live holder could have
// left within its lease, as of the last look.
func (w *watch) dated() bool {
	if w.seen == nil {
		return true
	}
	age := w.last.Sub(w.seen.ModTime())
	return age >= 0 && age <= w.lease
}

// abandoned reports whether nobody holds the lock last seen.
func (w *watch) abandoned() bool {
	return !w.dated() && w.quiet >= quietBeats*beatOf(w.lease)
}

// undecided reports whether a waiter whose patience ran out at deadline stays
// for the answer: it was already watching a lock no live holder should have
// left so, and the answer is due in a few beats at most.
//
// A deadline is how long to queue behind a caller that is working, and this is
// not known to be one. Left at the deadline all the same, a lock whose every
// caller has less patience than the watch takes (a page that will not wait to
// be drawn) would be looked at again and again and never reclaimed.
func (w *watch) undecided(deadline time.Time) bool {
	return !w.dated() && !w.since.After(deadline)
}
