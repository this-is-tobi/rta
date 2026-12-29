//go:build !race

package audit

import (
	"strings"
	"testing"
	"time"
)

// The file decides how many copies a name can mean and how often one package
// repeats that name, and the two were multiplied: a few megabytes of poetry.lock
// asked for billions of lookups of edges that were already there.
func TestAnOpenEdgeIsNotDrawnAgainForEveryLineThatRepeatsIt(t *testing.T) {
	const copies, lines = 60000, 60000
	var b strings.Builder
	for i := 0; i < copies; i++ {
		b.WriteString("[[package]]\nname = \"a\"\nversion = \"1." + itoa(i) + "\"\n")
	}
	b.WriteString("[[package]]\nname = \"b\"\nversion = \"1\"\n[package.dependencies]\n" +
		strings.Repeat("a = \"*\"\n", lines))
	done := make(chan graph, 1)
	go func() { done <- tomlGraph(b.String(), "PyPI", poetryLock) }()
	select {
	case g := <-done:
		if g.edges() != copies || g.truncated {
			t.Errorf("%d edges, truncated %v, want %d and no", g.edges(), g.truncated, copies)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("one package's repeated lines did not finish")
	}
}
