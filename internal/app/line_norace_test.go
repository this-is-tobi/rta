//go:build !race

// The race detector's own bookkeeping allocates, so a bound on allocations
// holds only without it.

package app

import "testing"

// A command that names a capability does not pay for every other command rta has:
// a process answers one line, and building the tree was the most of what an
// ordinary one did.
func TestALineThatNamesACapabilityBuildsItsPluginAlone(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	whole := testing.AllocsPerRun(5, func() { NewRoot(reg, "test") })
	line := testing.AllocsPerRun(5, func() { NewRoot(reg, "test", ForLine([]string{"gen", "uuid"})) })
	if line > whole/5 {
		t.Errorf("the commands of `rta gen uuid` are built with %.0f allocations, and all of them with %.0f", line, whole)
	}
	t.Logf("%.0f allocations for one line, %.0f for the whole tree", line, whole)
}
