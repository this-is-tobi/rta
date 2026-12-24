package agentlog

import (
	"bytes"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// recordOf writes n calls and returns the lines they are on disk.
func recordOf(t *testing.T, n int) [][]byte {
	t.Helper()
	isolate(t)
	for range n {
		write(t, Entry{Cap: "sys.cpu", Agent: "claude", Outcome: Ran, Auth: Open})
	}
	raw, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
}

// A change to any one line of the record is found, and at the same entry, wherever the
// line falls among those that are checked together.
func TestAChangedLineIsFoundWhereverItFallsInABlock(t *testing.T) {
	const n = 13
	lines := recordOf(t, n)
	saved := blockLines
	t.Cleanup(func() { blockLines = saved })

	for _, blockLines = range []int{1, 2, 5, n - 1, n, n + 1, saved} {
		for i := range lines {
			for name, damage := range map[string]struct {
				lines  [][]byte
				broken int64
				why    string
			}{
				"nothing": {lines, 0, ""},
				"an edited line": {slices.Concat(lines[:i], [][]byte{bytes.Replace(lines[i], []byte("claude"), []byte("cursor"), 1)}, lines[i+1:]),
					int64(i + 1), "do not match its seal"},
				"a line that is not an entry": {slices.Concat(lines[:i], [][]byte{[]byte("not json at all")}, lines[i:]), 0, ""},
				"blank lines":                 {slices.Concat(lines[:i], [][]byte{nil, []byte("  ")}, lines[i:]), 0, ""},
			} {
				if err := os.WriteFile(Path(), append(bytes.Join(damage.lines, []byte("\n")), '\n'), 0o600); err != nil {
					t.Fatal(err)
				}
				var seen []int64
				rep, err := verify(func(e Entry) { seen = append(seen, e.Seq) })
				if err != nil {
					t.Fatal(err)
				}
				if rep.Broken != damage.broken || !strings.Contains(rep.Why, damage.why) {
					t.Errorf("%d lines at a time, %s at %d: broken at %d, %q; want %d, %q",
						blockLines, name, i+1, rep.Broken, rep.Why, damage.broken, damage.why)
				}
				if len(seen) != n || !slices.IsSorted(seen) {
					t.Errorf("%d lines at a time, %s at %d: the walk handed on %v, want all %d in order", blockLines, name, i+1, seen, n)
				}
				if alone, err := Verify(); err != nil || alone.Broken != rep.Broken || alone.Why != rep.Why || alone.Entries != rep.Entries {
					t.Errorf("%d lines at a time, %s at %d: %+v (%v) asked alone, %+v with the entries handed on", blockLines, name, i+1, alone, err, rep)
				}
			}
			if i == n-1 {
				continue
			}
			without := slices.Concat(lines[:i], lines[i+1:])
			swapped := slices.Clone(lines)
			swapped[i], swapped[i+1] = swapped[i+1], swapped[i]
			for name, damage := range map[string][][]byte{"a removed line": without, "two lines swapped": swapped} {
				if err := os.WriteFile(Path(), append(bytes.Join(damage, []byte("\n")), '\n'), 0o600); err != nil {
					t.Fatal(err)
				}
				if rep, err := Verify(); err != nil || rep.Broken != int64(i+2) {
					t.Errorf("%d lines at a time, %s at %d: broken at %d (%v), want %d", blockLines, name, i+1, rep.Broken, err, i+2)
				}
			}
		}
	}
}

// The lines of a block are checked by several processors at once: each of two waits here
// until the other has lines too, which one alone would do for ever.
func TestTheLinesOfABlockAreSharedOut(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(4))
	saved := takeLines
	t.Cleanup(func() { takeLines = saved })
	var both sync.WaitGroup
	both.Add(2)
	takeLines = func() { both.Done(); both.Wait() }

	lines := slices.Repeat([]string{"not json at all"}, 2*runLines)
	checked := make(chan struct{})
	go func() {
		checkBlock(make([]blockLine, len(lines)), lines, nil, true)
		close(checked)
	}()
	select {
	case <-checked:
	case <-time.After(20 * time.Second):
		t.Fatal("one processor takes every line")
	}
}
