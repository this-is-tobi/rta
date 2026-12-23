package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// boundTally makes n the most a tally may take, for what holds at 64 MiB to be
// tried without writing them.
func boundTally(t *testing.T, n int) {
	t.Helper()
	old := largestTally
	largestTally = n
	t.Cleanup(func() { largestTally = old })
}

func replyAt(id string, at time.Time) string {
	return strings.Replace(claudeReply(id, "claude-opus-5-5", `{"input_tokens":5,"output_tokens":9}`),
		"2026-12-20T09:00:00.000Z", at.UTC().Format(time.RFC3339Nano), 1)
}

func writtenAt(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// oldTranscripts is a home with n transcripts of one reply each, one a day
// back from yesterday, last written as that reply ended. The first is the
// latest.
func oldTranscripts(t *testing.T, n int) (Roots, []string) {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, "projects", "-work-app")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	paths := make([]string, n)
	for i := range n {
		at := caughtAt.Add(-time.Duration(i+1) * 25 * time.Hour)
		paths[i] = filepath.Join(dir, fmt.Sprintf("%08d-1111-4a2b-8c3d-000000000001.jsonl", i))
		if err := os.WriteFile(paths[i], []byte(replyAt(fmt.Sprintf("a%d", i), at)), 0o600); err != nil {
			t.Fatal(err)
		}
		writtenAt(t, paths[i], at)
	}
	return Roots{"claude": home}, paths
}

func tallySize(t *testing.T, dataDir string) int {
	t.Helper()
	info, err := os.Stat(Path(dataDir))
	if err != nil {
		t.Fatal(err)
	}
	return int(info.Size())
}

// catchUpAfresh is a catch-up in a process that has not read the tally yet.
func catchUpAfresh(t *testing.T, dataDir string, r Roots) (*Tally, Progress) {
	t.Helper()
	if _, err := loadFresh(dataDir); err != nil {
		t.Fatal(err)
	}
	return mustCatchUp(t, dataDir, r, catchUpOptions(time.Minute))
}

// A tally larger than Load accepts was written all the same, and then taken for
// damaged by the next catch-up, which counted the whole history again, wrote as
// large a one, and so on for good. What it grows with is a cursor for every
// transcript on disk, so the transcripts not written to for longest are the
// ones no longer followed, and what they spent stays in the totals.
func TestATallyThatWouldNotReadBackLetsGoOfTheOldestCursors(t *testing.T) {
	roots, paths := oldTranscripts(t, 40)
	whole := t.TempDir()
	full, _ := mustCatchUp(t, whole, roots, catchUpOptions(time.Minute))
	want := totalOf(full)
	if want.Calls != 40 {
		t.Fatalf("the fixture counted %d calls, want 40", want.Calls)
	}
	boundTally(t, tallySize(t, whole)*2/3)

	data := t.TempDir()
	first, p := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if got := totalOf(first); got != want || !p.Done() {
		t.Fatalf("the catch-up that let go of cursors counted %+v (%+v), want %+v", got, p, want)
	}
	if size := tallySize(t, data); size > largestTally {
		t.Fatalf("wrote %d bytes, over the %d Load reads", size, largestTally)
	}
	followed := len(first.Files)
	if followed == 0 || followed == len(paths) {
		t.Fatalf("%d of %d transcripts still followed, want some of them", followed, len(paths))
	}
	for _, f := range first.Files {
		if f.Path == paths[len(paths)-1] {
			t.Error("the transcript not written to for longest is still followed")
		}
	}

	past := caughtAt.Add(-time.Hour)
	writtenAt(t, Path(data), past)
	second, p := catchUpAfresh(t, data, roots)
	if got := totalOf(second); got != want || len(second.Files) != followed || !p.Done() {
		t.Fatalf("the next catch-up counted %+v in %d cursors (%+v), want %+v in %d", got, len(second.Files), p, want, followed)
	}
	if info, err := os.Stat(Path(data)); err != nil || !info.ModTime().Equal(past) {
		t.Errorf("a catch-up with nothing new read the transcripts let go of and wrote the tally again (%v)", err)
	}

	// A session of long ago gone on with: what it spends now is counted, and
	// what it had spent is not counted again.
	resumed := paths[len(paths)-1]
	appendTo(t, resumed, replyAt("again", caughtAt.Add(-time.Hour)))
	writtenAt(t, resumed, caughtAt.Add(-time.Hour))
	want.Add(Counts{Calls: 1, Input: 5, Output: 9})
	if third, _ := catchUpAfresh(t, data, roots); totalOf(third) != want {
		t.Fatalf("one more reply in a transcript no longer followed makes %+v, want %+v", totalOf(third), want)
	}
	// And so is it when the home was moved to another disk since, which reads
	// every transcript in it again.
	body, err := os.ReadFile(resumed)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(resumed, resumed+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(resumed, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if fourth, _ := catchUpAfresh(t, data, roots); totalOf(fourth) != want {
		t.Fatalf("read again on another disk it makes %+v, want %+v", totalOf(fourth), want)
	}
}

// What is let go of is let go of in the home it was found in: another home,
// read for the first time later, holds transcripts as old that nobody has
// counted.
func TestAHomeNotListedIsNotTakenForCounted(t *testing.T) {
	roots, paths := oldTranscripts(t, 40)
	other, _ := oldTranscripts(t, 40)
	whole := t.TempDir()
	mustCatchUp(t, whole, roots, catchUpOptions(time.Minute))
	size := tallySize(t, whole)
	boundTally(t, size*2/3)
	data := t.TempDir()
	mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	largestTally = 4 * size
	both, _ := catchUpAfresh(t, data, other)
	if got, want := totalOf(both).Calls, int64(2*len(paths)); got != want {
		t.Errorf("a home first read after the cursors were let go counts to %d calls, want %d", got, want)
	}
}

// ofAnotherProject adds a transcript to home as old as the last of
// oldTranscripts' forty, in a project directory of its own.
func ofAnotherProject(t *testing.T, home string) string {
	t.Helper()
	at := caughtAt.Add(-40 * 25 * time.Hour)
	path := filepath.Join(home, "projects", "-work-other", "99999999-1111-4a2b-8c3d-000000000001.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(replyAt("other", at)), 0o600); err != nil {
		t.Fatal(err)
	}
	writtenAt(t, path, at)
	return path
}

// ofTheLastHour adds n transcripts beside the one at path, written to too lately
// to be let go of: what makes a tally that fitted too large again.
func ofTheLastHour(t *testing.T, path string, n int) {
	t.Helper()
	for i := range n {
		at := caughtAt.Add(-time.Duration(i+1) * time.Minute)
		added := filepath.Join(filepath.Dir(path), fmt.Sprintf("1%07d-1111-4a2b-8c3d-000000000001.jsonl", i))
		if err := os.WriteFile(added, []byte(replyAt(fmt.Sprintf("n%d", i), at)), 0o600); err != nil {
			t.Fatal(err)
		}
		writtenAt(t, added, at)
	}
}

// closeTo takes path away from this account until the function it returns is
// called.
func closeTo(t *testing.T, path string) (open func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root reads a path whatever its mode")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	open = func() {
		if err := os.Chmod(path, info.Mode().Perm()); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(open)
	return open
}

// A transcript nobody could look at has no cursor, and neither has one that was
// let go of. Taken for one of those, it was passed over once it could be read,
// with nothing left to say that its calls are missing.
func TestATranscriptThatCouldNotBeReadIsCountedOnceItCan(t *testing.T) {
	for name, closes := range map[string]func(transcript string) string{
		"the transcript": func(path string) string { return path },
		"its directory":  filepath.Dir,
	} {
		t.Run(name, func(t *testing.T) {
			roots, paths := oldTranscripts(t, 40)
			other := ofAnotherProject(t, roots["claude"])
			open := closeTo(t, closes(other))
			whole := t.TempDir()
			mustCatchUp(t, whole, roots, catchUpOptions(time.Minute))
			boundTally(t, tallySize(t, whole)*2/3)

			data := t.TempDir()
			first, p := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
			if got := totalOf(first).Calls; got != 40 || p.Unreadable != 1 || len(first.Files) >= 40 {
				t.Fatalf("%d calls in %d cursors and %d unreadable, want 40 in fewer and 1", got, len(first.Files), p.Unreadable)
			}
			open()
			after, p := catchUpAfresh(t, data, roots)
			if got := totalOf(after).Calls; got != 41 || p.Unreadable != 0 {
				t.Fatalf("%d calls and %d unreadable once it can be read, want 41 and 0", got, p.Unreadable)
			}

			// From then on it is a transcript like any other, let go of in its turn
			// and not read again for having once been closed.
			const more = 20
			ofTheLastHour(t, paths[0], more)
			if after, _ = catchUpAfresh(t, data, roots); after.byPath[other] != nil {
				t.Fatal("it is still followed, so this proves nothing about letting go of it")
			}
			if after, _ = catchUpAfresh(t, data, roots); totalOf(after).Calls != 41+more {
				t.Errorf("%d calls once it was let go of too, want %d", totalOf(after).Calls, 41+more)
			}
		})
	}
}

// Nobody looked at what is in a directory that is closed either: a transcript
// that could not be read is as uncounted when the directory around it is what
// closes next, and was taken for counted with the directory.
func TestATranscriptThatCouldNotBeReadStaysUncountedWhenItsDirectoryCloses(t *testing.T) {
	roots, paths := oldTranscripts(t, 40)
	other := ofAnotherProject(t, roots["claude"])
	openFile := closeTo(t, other)
	whole := t.TempDir()
	mustCatchUp(t, whole, roots, catchUpOptions(time.Minute))
	boundTally(t, tallySize(t, whole)*3/4)
	data := t.TempDir()
	first, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if len(first.Files) >= 40 {
		t.Fatal("nothing was let go of, so this proves nothing about what is remembered of it")
	}

	openDir := closeTo(t, filepath.Dir(other))
	const more = 20
	ofTheLastHour(t, paths[0], more)
	second, p := catchUpAfresh(t, data, roots)
	if len(second.Files) >= len(first.Files)+more || p.Unreadable != 1 {
		t.Fatalf("%d cursors after %d and %d unreadable, want some let go of again and 1", len(second.Files), len(first.Files), p.Unreadable)
	}
	openDir()
	openFile()
	if after, p := catchUpAfresh(t, data, roots); totalOf(after).Calls != 41+more || p.Unreadable != 0 {
		t.Errorf("%d calls and %d unreadable once both are open again, want the %d there are and 0", totalOf(after).Calls, p.Unreadable, 41+more)
	}
}

// And one that was let go of before its directory closed was counted then: what
// the directory was counted to stands for it, however much later the rest of
// the home has come to be.
func TestATranscriptLetGoOfBeforeItsDirectoryClosedIsNotCountedAgain(t *testing.T) {
	roots, paths := oldTranscripts(t, 40)
	other := ofAnotherProject(t, roots["claude"])
	whole := t.TempDir()
	mustCatchUp(t, whole, roots, catchUpOptions(time.Minute))
	boundTally(t, tallySize(t, whole)*2/3)
	data := t.TempDir()
	first, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if first.byPath[other] != nil {
		t.Fatal("the oldest transcript is still followed, so this proves nothing about one that is not")
	}

	open := closeTo(t, filepath.Dir(other))
	const more = 20
	ofTheLastHour(t, paths[0], more)
	second, p := catchUpAfresh(t, data, roots)
	if len(second.Files) >= len(first.Files)+more || p.Unreadable != 1 {
		t.Fatalf("%d cursors after %d and %d unreadable, want some let go of again and 1", len(second.Files), len(first.Files), p.Unreadable)
	}
	open()
	if after, _ := catchUpAfresh(t, data, roots); totalOf(after).Calls != 41+more {
		t.Errorf("%d calls once the directory is open again, want the %d there are", totalOf(after).Calls, 41+more)
	}
}

// Transcripts written to in the last day are of sessions that may be open, and
// each is followed whatever it takes. What still does not fit is not written:
// the tally kept before stays, and the figures of this catch-up are whole.
func TestATallyThatCannotBeMadeToFitLeavesTheLastOne(t *testing.T) {
	roots, paths := oldTranscripts(t, 12)
	data := t.TempDir()
	before, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	kept, err := os.ReadFile(Path(data))
	if err != nil {
		t.Fatal(err)
	}
	for i, path := range paths {
		at := caughtAt.Add(-time.Duration(i+1) * time.Hour)
		appendTo(t, path, replyAt(fmt.Sprintf("b%d", i), at))
		writtenAt(t, path, at)
	}
	boundTally(t, len(kept)/2)
	loaded.Lock()
	loadedBefore := loaded.t
	loaded.Unlock()
	if loadedBefore == nil {
		t.Fatal("the last tally is not the one this process holds, and the bound would refuse it")
	}
	after, _, err := CatchUp(data, roots, catchUpOptions(time.Minute))
	if err == nil || !strings.Contains(err.Error(), "hooks.usage_keep") {
		t.Fatalf("err = %v, want one that says the totals do not fit and what keeps fewer of them", err)
	}
	if got, want := totalOf(after).Calls, totalOf(before).Calls+12; got != want {
		t.Errorf("the figures hold %d calls, want %d", got, want)
	}
	if now, err := os.ReadFile(Path(data)); err != nil || string(now) != string(kept) {
		t.Errorf("the tally kept before was replaced (%v)", err)
	}
}

// What was not listed whole, or was not read to the end it had, may hold calls
// nobody has counted, and what was read past that end holds later ones: letting
// go of any of them would lose calls or count them twice.
func TestOnlyWhatIsKnownToBeCountedIsLetGo(t *testing.T) {
	old := caughtAt.Add(-10 * 24 * time.Hour)
	for name, tc := range map[string]struct {
		read     int64
		mod      time.Time
		unlisted []string
		want     bool
	}{
		"read to its end":       {read: 100, mod: old, want: true},
		"read in part":          {read: 60, mod: old},
		"written to since":      {read: 140, mod: old},
		"of a session today":    {read: 100, mod: caughtAt.Add(-time.Hour)},
		"in a root cut halfway": {read: 100, mod: old, unlisted: []string{"/h"}},
	} {
		t.Run(name, func(t *testing.T) {
			ty := New()
			f, _ := resolve(t, ty, "/h/a.jsonl", info(100, 1), fixed(11))
			ty.Advance(f, tc.read, 0, nil)
			ty.Add(f.ID, old, Key{CLI: "claude", Model: "m"}, Counts{Calls: 1})
			got := settleOldest(ty, []found{{root: "/h", file: f, mod: tc.mod, size: 100}}, tc.unlisted, nil, 1, caughtAt)
			if got != tc.want || (len(ty.Files) == 0) != tc.want || (len(ty.counted) > 0) != tc.want {
				t.Errorf("let go = %v with %d cursors and %v left, want %v", got, len(ty.Files), ty.counted, tc.want)
			}
			if total(ty.Rows(time.Time{})).Calls != 1 {
				t.Error("the calls it had counted went with the cursor")
			}
		})
	}
}

// The time a root is counted to is kept in seconds, so the files last written
// in one second go together: one left with no room to go would be passed over
// by the next catch-up if its cursor was ever lost, and never read again.
func TestTranscriptsOfTheSameSecondAreLetGoTogether(t *testing.T) {
	ty := New()
	at := caughtAt.Add(-10 * 24 * time.Hour)
	var todo []found
	for i, mod := range []time.Time{at.Add(time.Minute), at.Add(300 * time.Millisecond), at} {
		f, _ := resolve(t, ty, fmt.Sprintf("/h/%d.jsonl", i), info(100, uint64(i+1)), fixed(uint32(i)))
		ty.Advance(f, 100, 0, nil)
		todo = append(todo, found{root: "/h", file: f, mod: mod, size: 100})
	}
	if !settleOldest(ty, todo, nil, nil, 1, caughtAt) {
		t.Fatal("nothing was let go of")
	}
	if len(ty.Files) != 1 || ty.Files[0].Path != "/h/0.jsonl" {
		t.Errorf("still followed: %+v, want the one written a minute later", files(ty))
	}
}
