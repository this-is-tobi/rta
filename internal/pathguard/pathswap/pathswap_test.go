package pathswap

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A walk that looks at a directory and goes into it a moment later meets a swap only when one
// lands in that moment, and on a busy runner the walk around the moment takes hundreds of
// milliseconds. Run has to see both sides of such a call all the same.
func TestASlowCallWithAShortMomentToMeetTheSwapInIsMet(t *testing.T) {
	root := t.TempDir()
	dir, outside := filepath.Join(root, "sub"), t.TempDir()
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	isDir := func() bool {
		info, err := os.Lstat(dir)
		return err == nil && info.IsDir()
	}
	walk := func() Outcome {
		time.Sleep(100 * time.Millisecond)
		looked := isDir()
		time.Sleep(2 * time.Millisecond)
		entered := isDir()
		time.Sleep(200 * time.Millisecond)
		if looked == entered {
			return Outcome{Out: "as before"}
		}
		return Outcome{Out: "swapped under the walk"}
	}
	// As after a first call: until one is timed the long holds are short, and any call is met.
	note(300*time.Millisecond, true)
	Dir(t, dir, outside)
	Run(t, "as before", walk, func(Outcome) bool { return false })
}

// The other side of it: a call that is refused at once when it meets the swap, and that takes
// long when it does not, has to be seen whole as well.
func TestACallThatIsRefusedAtOnceIsAlsoSeenWhole(t *testing.T) {
	root := t.TempDir()
	dir, outside := filepath.Join(root, "sub"), t.TempDir()
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	refused := func() bool {
		info, err := os.Lstat(dir)
		return err != nil || !info.IsDir()
	}
	call := func() Outcome {
		for range 30 {
			time.Sleep(time.Millisecond)
			if refused() {
				return Outcome{Err: os.ErrPermission}
			}
		}
		return Outcome{Out: "as before"}
	}
	Dir(t, dir, outside)
	Run(t, "as before", call, func(Outcome) bool { return false })
}
