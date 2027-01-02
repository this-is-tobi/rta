package pluginhost

import (
	"testing"

	"golang.org/x/sys/unix"
)

// The kernel's own answer, and not the return value of the prctl: a control that is documented
// and that nothing sets is worse than an absent one, because somebody builds a threat model on
// the document.
//
// It is of the process, so it is put back. Left set, whether another program can read what this
// one has open depended on which test the shuffle had run before.
func TestHardenSelfClosesTheProcessToOtherPrograms(t *testing.T) {
	dumpable := func() int {
		t.Helper()
		is, err := unix.PrctlRetInt(unix.PR_GET_DUMPABLE, 0, 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		return is
	}
	before := dumpable()
	t.Cleanup(func() {
		if err := unix.Prctl(unix.PR_SET_DUMPABLE, uintptr(before), 0, 0, 0); err != nil {
			t.Errorf("the process stays closed for the tests after this one: %v", err)
		}
	})
	if before != 1 {
		t.Fatalf("the process is closed before the call: %d", before)
	}
	HardenSelf()
	if got := dumpable(); got != 0 {
		t.Errorf("dumpable is %d, want 0: any process of this user reads /proc/<pid>/environ and mem, "+
			"where the age identity and the grant seal key live", got)
	}
}
