//go:build !race

package git

import (
	"context"
	"runtime"
	"testing"
)

// The two directories at the top are read before anything is compared, and a change is made
// of each file that differs in them: a commit with too many there is refused before that.
func TestADirectoryOfTooManyFilesAtTheTopIsRefusedBeforeItIsCompared(t *testing.T) {
	const files = 30_000
	dir := beside(t, files)
	took := func(most int) uint64 {
		t.Helper()
		defer func(was int) { maxTreeEntries = was }(maxTreeEntries)
		maxTreeEntries = most
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		refused, err := describesTooMuch(runDiff(context.Background(), req(t, dir, map[string]any{"commit": "HEAD"})))
		runtime.ReadMemStats(&after)
		if want := most < files; err != nil || refused != want {
			t.Errorf("a commit of %d files at the top, held to %d, is refused: %v, %v; want %v", files, most, refused, err, want)
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	// A sixth of it, which is the two directories as they are read. Refused once they are
	// compared, it is two fifths.
	if compared, refused := took(2*files), took(files/2); refused > compared/4 {
		t.Errorf("refusing a commit allocated %d MiB, and comparing it %d MiB", refused>>20, compared>>20)
	}
}
