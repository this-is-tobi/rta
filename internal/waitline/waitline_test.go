package waitline

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// started is a line on a terminal of the test's own, where ESC[K reads as "<".
func started(t *testing.T, free func() bool) (stop func(), written func() string) {
	t.Helper()
	var out bytes.Buffer
	if free == nil {
		free = func() bool { return true }
	}
	stop = Line{Out: &out, Free: free, Say: func(d time.Duration) string { return d.String() }}.Start(t.Context())
	return stop, func() string {
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		defer out.Reset()
		return strings.ReplaceAll(out.String(), "\x1b[K", "<")
	}
}

func wrote(t *testing.T, when string, written func() string, want string) {
	t.Helper()
	if got := written(); got != want {
		t.Errorf("%s: %q was written, want %q", when, got, want)
	}
}

func TestACommandThatIsOverSoonSaysNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stop, written := started(t, nil)
		time.Sleep(Quiet - time.Millisecond)
		stop()
		time.Sleep(time.Minute)
		wrote(t, "a command of less than Quiet", written, "")
	})
}

func TestTheLineCountsTheSecondsAndIsErasedBeforeTheAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stop, written := started(t, nil)
		time.Sleep(Quiet)
		wrote(t, "after Quiet", written, "\r1s<")
		time.Sleep(time.Second / 2)
		wrote(t, "on the second", written, "\r2s<")
		time.Sleep(2 * time.Second)
		wrote(t, "two seconds on", written, "\r3s<\r4s<")
		stop()
		wrote(t, "at the answer", written, "\r<")
		stop()
		time.Sleep(time.Minute)
		wrote(t, "after the answer", written, "")
	})
}

// Whoever writes on the terminal finds the line gone when Yield returns, and has the
// terminal to themselves for a while.
func TestTheLineGivesWayToWhoeverWrites(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stop, written := started(t, nil)
		defer stop()
		time.Sleep(Quiet)
		written()
		Yield()
		wrote(t, "at the yield", written, "\r<")
		time.Sleep(Quiet - time.Millisecond)
		wrote(t, "just after", written, "")
		time.Sleep(time.Millisecond)
		wrote(t, "a while later", written, "\r1s<")
	})
}

// A prompt can be open for minutes, and what it took is not what the command took.
func TestTheLineIsAwayForAsLongAsItIsHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stop, written := started(t, nil)
		defer stop()
		time.Sleep(Quiet)
		written()
		first, second := Hold(), Hold()
		wrote(t, "at the prompt", written, "\r<")
		time.Sleep(time.Minute)
		first()
		first()
		time.Sleep(time.Minute)
		wrote(t, "with one of two still open", written, "")
		second()
		time.Sleep(Quiet - time.Millisecond)
		wrote(t, "just after the answer", written, "")
		time.Sleep(time.Millisecond)
		wrote(t, "a while later", written, "\r1s<")
	})
}

// A program of somebody else's that asks for a password at the terminal does not say so
// here. Nothing is written then, not even what would erase the line.
func TestNothingIsWrittenOnATerminalThatIsNotFree(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		free := true
		stop, written := started(t, func() bool { return free })
		defer stop()
		time.Sleep(Quiet)
		written()
		mu.Lock()
		free = false
		mu.Unlock()
		time.Sleep(time.Minute)
		wrote(t, "while it asks", written, "")
		mu.Lock()
		free = true
		mu.Unlock()
		time.Sleep(2 * Quiet)
		if got := written(); !strings.HasPrefix(got, "\r1s<") {
			t.Errorf("after it asked: %q", got)
		}
	})
}

func TestACancelledCommandHasNoLine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		ctx, cancel := context.WithCancel(t.Context())
		stop := Line{Out: &out, Free: func() bool { return true }, Say: func(time.Duration) string { return "x" }}.Start(ctx)
		time.Sleep(Quiet)
		cancel()
		synctest.Wait()
		if got := out.String(); got != "\rx\x1b[K"+erase {
			t.Errorf("at the ctrl-c: %q", got)
		}
		time.Sleep(time.Minute)
		stop()
		if got := out.String(); got != "\rx\x1b[K"+erase {
			t.Errorf("after it: %q", got)
		}
	})
}

func TestOneLineSpeaksForACommand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stop, written := started(t, nil)
		inner, other := started(t, nil)
		time.Sleep(Quiet)
		inner()
		wrote(t, "the second line", other, "")
		wrote(t, "the first", written, "\r1s<")
		stop()
		again, third := started(t, nil)
		defer again()
		time.Sleep(Quiet)
		wrote(t, "one after it", third, "\r1s<")
	})
}

func TestALineWithNothingToSayWritesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		stop := Line{Out: &out, Free: func() bool { return true }, Say: func(time.Duration) string { return "" }}.Start(t.Context())
		time.Sleep(time.Minute)
		stop()
		if out.Len() != 0 {
			t.Errorf("%q", out.String())
		}
	})
}

// A built-in runs in this process and can write on the terminal under the line, where its
// words would go on from the line's and the next second would erase them.
func TestABuiltinThatWritesOnTheTerminalSaysSoFirst(t *testing.T) {
	// What names standard error and is no writer under a line.
	other := map[string]string{
		"agent/agent.go": "through grant.BeforePassphrase",
		"agent/watch.go": "a command of its own, which has no line",
		"grant/grant.go": "through BeforePassphrase",
		"grant/issue.go": "through BeforePassphrase",
	}
	root := filepath.Join("..", "..", "builtin")
	seen := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(src, []byte("os.Stderr")) {
			return err
		}
		seen++
		name, _ := filepath.Rel(root, path)
		if _, ok := other[filepath.ToSlash(name)]; ok || bytes.Contains(src, []byte("waitline.")) || bytes.Contains(src, []byte("shutdown.Prompting(")) {
			return nil
		}
		t.Errorf("builtin/%s writes to standard error: waitline.Yield before one line, waitline.Hold around what goes on", name)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen < len(other) {
		t.Errorf("only %d files name standard error, so this test looks in the wrong place", seen)
	}
}
