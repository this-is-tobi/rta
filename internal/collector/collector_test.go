//go:build linux || darwin

package collector

import (
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"testing"
	"time"
)

// pace is the collector's percentage as the runtime holds it now.
func pace() uint64 {
	sample := []metrics.Sample{{Name: "/gc/gogc:percent"}}
	metrics.Read(sample)
	return sample[0].Value.Uint64()
}

// paced sets the pace a test starts from, once the start of the test's own program is
// over.
//
// The package put the collector off as it was initialized, here as in rta, and the first
// collection hands that back. Left to come with the one a test asks for, it was one of two
// that ran in no order, and a test read the pace of whichever was last.
func paced(t *testing.T, percent int) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); pace() == startPercent; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the start of the test's own program is not over")
		}
		runtime.GC()
	}
	usual := debug.SetGCPercent(percent)
	t.Cleanup(func() { debug.SetGCPercent(usual) })
}

// A server and the TUI run for days, so what a start is given ends with the first
// collection.
func TestTheFirstCollectionHandsThePaceBack(t *testing.T) {
	t.Setenv("GOGC", "")
	paced(t, 70)
	putOff()
	if got := pace(); got != startPercent {
		t.Fatalf("a start collects at %d%%, want %d%%", got, startPercent)
	}
	for deadline := time.Now().Add(10 * time.Second); pace() != 70; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the pace is %d%% long after a collection, want the 70%% it was", pace())
		}
		runtime.GC()
	}
}

// Whoever set GOGC keeps what they set.
func TestAPaceTheOperatorSetIsKept(t *testing.T) {
	t.Setenv("GOGC", "70")
	paced(t, 70)
	putOff()
	if got := pace(); got != 70 {
		t.Errorf("the pace is %d%% with GOGC set, want the 70%% it says", got)
	}
}
