package activity

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// cutTail takes the last n bytes off the day file of when: what a full disk,
// or a hook killed in the middle of its write, leaves of a line.
func cutTail(t *testing.T, dir string, when time.Time, n int64) {
	t.Helper()
	path := dayFile(dir, when)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, info.Size()-n); err != nil {
		t.Fatal(err)
	}
}

func TestALineCutShortCostsItselfAndNotTheNextEvent(t *testing.T) {
	dir := t.TempDir()
	when := at(19, 10, 0)
	if err := Append(dir, call(when, "cut", "ls")); err != nil {
		t.Fatal(err)
	}
	cutTail(t, dir, when, 10)
	for _, session := range []string{"two", "three"} {
		if err := Append(dir, call(when, session, "ls")); err != nil {
			t.Fatal(err)
		}
	}
	events, skipped, err := Read(dir, at(19, 0, 0), at(19, 23, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Session != "two" || events[1].Session != "three" || skipped != 1 {
		t.Errorf("read %+v and %d skipped, want the two events written whole and the cut line counted once", events, skipped)
	}
}

// The newline can be all that is missing, and then the line before it is whole
// too: an event started on the same line would take both.
func TestALineThatLostOnlyItsNewlineIsKept(t *testing.T) {
	dir := t.TempDir()
	when := at(19, 10, 0)
	if err := Append(dir, call(when, "one", "ls")); err != nil {
		t.Fatal(err)
	}
	cutTail(t, dir, when, 1)
	if err := Append(dir, call(when, "two", "ls")); err != nil {
		t.Fatal(err)
	}
	events, skipped, err := Read(dir, at(19, 0, 0), at(19, 23, 0))
	if err != nil || len(events) != 2 || skipped != 0 {
		t.Errorf("read %+v, %d skipped, %v; want both events and nothing skipped", events, skipped, err)
	}
}

// Two hooks that find the same cut line each start with a newline of their
// own, and there is no lock file to say which of them should: the blank line
// that leaves is nothing to any reader.
func TestParallelAppendsAfterACutLineAllArriveWhole(t *testing.T) {
	dir := t.TempDir()
	when := at(19, 12, 0)
	if err := Append(dir, call(when, "cut", "ls")); err != nil {
		t.Fatal(err)
	}
	cutTail(t, dir, when, 10)
	const writers = 20
	var wg sync.WaitGroup
	start := make(chan struct{})
	for g := range writers {
		wg.Go(func() {
			<-start
			if err := Append(dir, call(when, "s1", fmt.Sprintf("%02d-", g)+strings.Repeat("y", 3000))); err != nil {
				t.Error(err)
			}
		})
	}
	close(start)
	wg.Wait()
	events, skipped, err := Read(dir, at(19, 0, 0), at(19, 23, 0))
	if err != nil || len(events) != writers || skipped != 1 {
		t.Errorf("read %d events and %d skipped (%v), want %d and the one line that was cut", len(events), skipped, err, writers)
	}
}

func TestABlankLineIsNotALineRtaCouldNotRead(t *testing.T) {
	dir := t.TempDir()
	when := at(19, 10, 0)
	if err := Append(dir, call(when, "one", "ls")); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(dayFile(dir, when), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\n\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Append(dir, call(when, "two", "ls")); err != nil {
		t.Fatal(err)
	}
	for name, read := range map[string]func() ([]Event, int, error){
		"Read":        func() ([]Event, int, error) { return Read(dir, at(19, 0, 0), at(19, 23, 0)) },
		"ReadSession": func() ([]Event, int, error) { return ReadSession(dir, "", at(19, 0, 0), at(19, 23, 0)) },
	} {
		if events, skipped, err := read(); err != nil || len(events) != 2 || skipped != 0 {
			t.Errorf("%s = %d events, %d skipped, %v; want both events and nothing skipped", name, len(events), skipped, err)
		}
	}
	heard, err := LastHeard(dir, []string{"claude"}, at(19, 0, 0), at(19, 23, 0))
	if err != nil || heard["claude"].Today != 2 {
		t.Errorf("LastHeard = %+v, %v; want the two events", heard, err)
	}
}
