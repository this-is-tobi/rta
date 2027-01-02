//go:build !race

package git

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
)

// What matching a file of short lines makes takes many times what its text does, so a diff
// that held it for every file took as many times as much as it has files.
func TestADiffHoldsTheLinesOfOneFileAtATime(t *testing.T) {
	const files, lines = 12, 60_000
	dir, repo := testRepo(t)
	write := func(line string) {
		t.Helper()
		for i := range files {
			writeFile(t, dir, fmt.Sprintf("%02d.txt", i), fmt.Sprintln(i)+strings.Repeat("\n"+line+"\n", lines/2))
		}
	}
	write("x")
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if err := wt.AddWithOptions(&git.AddOptions{All: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Commit("short lines", &git.CommitOptions{Author: signature()}); err != nil {
		t.Fatal(err)
	}
	write("y")

	defer debug.SetGCPercent(debug.SetGCPercent(10))
	peak := func(f func()) uint64 {
		runtime.GC()
		held := func() uint64 {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			return m.HeapAlloc
		}
		before, top, stop, done := held(), uint64(0), make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			for {
				select {
				case <-stop:
					return
				case <-time.After(time.Millisecond):
					top = max(top, held())
				}
			}
		}()
		f()
		close(stop)
		<-done
		return max(top, before) - before
	}
	if got := peak(func() { text(t, runDiff, req(t, dir, nil)) }); got > 30<<20 {
		t.Errorf("a diff of %d files of %d short lines held %d MiB", files, lines, got>>20)
	}
}
