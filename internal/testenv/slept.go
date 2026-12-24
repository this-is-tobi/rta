package testenv

import (
	"testing"
	"time"
	"unsafe"
)

// Slept is at once the machine has slept for d: a time whose wall clock went on and whose
// monotonic one did not, or for less than nothing one whose wall clock was set back.
//
// Written into the time itself, since package time makes no such value: Add moves both
// clocks, and everything else that moves one drops the other. What it relies on is held
// to on every call, so a Go that lays a Time out in another way fails the test by name.
func Slept(t testing.TB, at time.Time, d time.Duration) time.Time {
	t.Helper()
	const secondsShift = 30
	after := at
	wall := (*uint64)(unsafe.Pointer(&after))      //nolint:gosec // the first field of a Time, checked below
	*wall += uint64(d/time.Second) << secondsShift //nolint:gosec // a clock set back wraps round, which takes away
	if after.Round(0).Sub(at.Round(0)) != d.Truncate(time.Second) || after.Sub(at) != 0 {
		t.Fatalf("a Time is not laid out as it was: slept %v became %v on the wall and %v awake", d,
			after.Round(0).Sub(at.Round(0)), after.Sub(at))
	}
	return after
}
