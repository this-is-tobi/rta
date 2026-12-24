// Package clock is how long ago a moment of this process was, with the time the machine
// slept in it.
//
// time.Now reads two clocks, and Since, Until, Sub and Before measure by the second
// wherever both moments carry it. That one never jumps, and it stands still while the
// machine sleeps, on macOS as on Linux: a store unlocked for an hour, with the lid closed
// five minutes later, was open the next morning for fifty-five minutes more, and a tile
// that runs every hour showed last night's answer as today's for as long.
//
// The wall clock alone is no better. A person or a time server sets it back, and an hour
// that ends by it then lasts until it has caught up.
//
// So it is the one of the two that says more time has gone by. That errs one way only: a
// clock set forward ends early what would have ended later, which costs a passphrase
// typed again or a tile run once more.
//
// For what a process holds in memory and lets go of after a while. A moment that was read
// from a file has the wall clock alone, and both are then the same; a deadline on
// something that is running, a connection or a call, is rightly the time it had to run.
package clock

import "time"

// Since is how long before now then was.
func Since(then, now time.Time) time.Duration {
	return max(now.Sub(then), now.Round(0).Sub(then))
}

// Until is how long after now deadline is, and less than nothing for one that has gone by.
func Until(deadline, now time.Time) time.Duration { return -Since(deadline, now) }

// Reached reports whether deadline has come.
func Reached(deadline, now time.Time) bool { return Until(deadline, now) <= 0 }
