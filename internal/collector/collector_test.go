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

// A server and the TUI run for days, so what a start is given ends with the first
// collection.
func TestTheFirstCollectionHandsThePaceBack(t *testing.T) {
	t.Setenv("GOGC", "")
	usual := debug.SetGCPercent(70)
	t.Cleanup(func() { debug.SetGCPercent(usual) })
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
	usual := debug.SetGCPercent(70)
	t.Cleanup(func() { debug.SetGCPercent(usual) })
	putOff()
	if got := pace(); got != 70 {
		t.Errorf("the pace is %d%% with GOGC set, want the 70%% it says", got)
	}
}
