//go:build !race

// The race detector's own bookkeeping allocates, so a bound on allocations
// holds only without it.

package hook

import "testing"

// Looking a CLI up, or an event or a tool of its, makes nothing each time it is
// done: a list of the CLIs or a copy of an entry built to answer would be made at
// every tool call an agent makes. AllocsPerRun runs a function once before it
// counts, so a table built by the first lookup and kept is not seen here. What
// internal/aicli would build at the start of a process is, by cmd/rta.
func TestFindingACLIAgainMakesNothing(t *testing.T) {
	var c CLI
	if n := testing.AllocsPerRun(100, func() { c, _ = Find("antigravity") }); n != 0 {
		t.Errorf("finding a CLI makes %v allocations, want none", n)
	}
	if c.Name != "antigravity" || c.Render == nil {
		t.Errorf("found %q, with a renderer %v", c.Name, c.Render != nil)
	}
	if n := testing.AllocsPerRun(100, func() { _, _ = c.Event("Stop"); _, _ = c.Tool("invoke_subagent") }); n != 0 {
		t.Errorf("finding an event and a tool makes %v allocations, want none", n)
	}
}
