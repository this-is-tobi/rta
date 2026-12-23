package usage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// caughtAt is the day the catch-up tests run on, so that the fixtures' calls
// stay within what the tally keeps however late the tests are run.
var caughtAt = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

// fixtureRoots is a copy of each CLI's fixtures, which a test may append to.
func fixtureRoots(t *testing.T) Roots {
	t.Helper()
	cp := func(cli string) string {
		dst := filepath.Join(t.TempDir(), cli)
		if err := os.CopyFS(dst, os.DirFS(filepath.Join("testdata", cli))); err != nil {
			t.Fatal(err)
		}
		return dst
	}
	return Roots{"claude": cp("claude"), "codex": cp("codex"), "copilot": cp("copilot")}
}

func catchUpOptions(budget time.Duration) Options {
	return Options{Budget: budget, Keep: 30 * 24 * time.Hour, UsageKeep: 400 * 24 * time.Hour, Now: caughtAt}
}

func totalOf(t *Tally) Counts {
	var c Counts
	for _, r := range t.Rows(time.Time{}) {
		c.Add(r.Counts)
	}
	return c
}

func mustCatchUp(t *testing.T, dataDir string, r Roots, o Options) (*Tally, Progress) {
	t.Helper()
	tally, p, err := CatchUp(dataDir, r, o)
	if err != nil {
		t.Fatal(err)
	}
	return tally, p
}

func appendTo(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func TestCatchUpReadsOnlyWhatWasAppended(t *testing.T) {
	data, roots := t.TempDir(), fixtureRoots(t)
	first, p := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if !p.Done() || p.Note() != "" {
		t.Fatalf("progress %+v, note %q after a whole reading", p, p.Note())
	}
	before := totalOf(first)
	if before.Calls == 0 {
		t.Fatal("the fixtures counted no call")
	}

	transcript := filepath.Join(roots["claude"], "projects", "-work-app", claudeSession+".jsonl")
	appendTo(t, transcript, claudeReply("z", "claude-opus-5-5", `{"input_tokens":5,"output_tokens":9}`))
	second, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	after := totalOf(second)
	if after.Calls != before.Calls+1 || after.Input != before.Input+5 || after.Output != before.Output+9 {
		t.Fatalf("after one reply appended: %+v, before %+v", after, before)
	}

	past := caughtAt.Add(-time.Hour)
	if err := os.Chtimes(Path(data), past, past); err != nil {
		t.Fatal(err)
	}
	third, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if got := totalOf(third); got != after {
		t.Fatalf("a catch-up with nothing new changed the totals: %+v, want %+v", got, after)
	}
	if info, err := os.Stat(Path(data)); err != nil || !info.ModTime().Equal(past) {
		t.Errorf("a catch-up with nothing new wrote the tally again (%v)", err)
	}
}

func TestTwoCatchUpsAtOnceCountEachReplyOnce(t *testing.T) {
	roots := fixtureRoots(t)
	one, _ := mustCatchUp(t, t.TempDir(), roots, catchUpOptions(time.Minute))
	want := totalOf(one)

	data := t.TempDir()
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if _, _, err := CatchUp(data, roots, catchUpOptions(time.Minute)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	kept, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := totalOf(kept); got != want {
		t.Fatalf("two catch-ups at once kept %+v, one reading is %+v", got, want)
	}
}

// Listing the history is a part of what a budget pays for: on a home on a
// network volume with thousands of transcripts, a look at each one can take
// longer than a view redrawn every second has. A budget spent before the
// listing ended leaves the rest of it to the next catch-up, which finds it.
func TestABudgetPaysForTheListingToo(t *testing.T) {
	data, roots := t.TempDir(), fixtureRoots(t)
	short, p := mustCatchUp(t, data, roots, catchUpOptions(time.Nanosecond))
	if len(short.Files) != 0 || p.Done() {
		t.Fatalf("progress %+v and %d cursors: a budget spent before the listing began went on listing", p, len(short.Files))
	}
	if note := p.Note(); note != "counting your history — 0% read" {
		t.Errorf("note %q", note)
	}
	whole, p := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if !p.Done() || totalOf(whole).Calls == 0 {
		t.Fatalf("progress %+v, %+v: the next catch-up did not find the rest", p, totalOf(whole))
	}
}

func TestABudgetLeavesTheRestForNextTime(t *testing.T) {
	roots := fixtureRoots(t)
	whole, _ := mustCatchUp(t, t.TempDir(), roots, catchUpOptions(time.Minute))

	data := t.TempDir()
	_, p := mustCatchUp(t, data, roots, catchUpOptions(time.Nanosecond))
	if p.Done() {
		t.Fatalf("progress %+v: a budget spent before the first file read it all", p)
	}
	if note := p.Note(); !strings.HasPrefix(note, "counting your history — ") || !strings.HasSuffix(note, "% read") {
		t.Errorf("note %q", note)
	}
	rest, p := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if !p.Done() {
		t.Fatalf("progress %+v after a budget long enough", p)
	}
	if got, want := totalOf(rest), totalOf(whole); got != want {
		t.Fatalf("read in two goes %+v, in one %+v", got, want)
	}
}

// How far the history is read is asked of the files this catch-up found: a
// cursor left partway by a catch-up of another home (another
// CLAUDE_CONFIG_DIR) is not this one's to finish, and would hold the count
// under 100% for good.
func TestProgressIsOfTheFilesThisCatchUpFound(t *testing.T) {
	data, other, roots := t.TempDir(), fixtureRoots(t), fixtureRoots(t)
	if _, p := mustCatchUp(t, data, Roots{"claude": other["claude"]}, catchUpOptions(time.Nanosecond)); p.Done() {
		t.Fatalf("progress %+v: a budget spent before the first file read it all", p)
	}
	_, p := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if !p.Done() || p.Note() != "" {
		t.Fatalf("progress %+v, note %q: the other home's cursors held it back", p, p.Note())
	}
}

func TestARecentSaveIsNotRedoneWithinEvery(t *testing.T) {
	data, roots := t.TempDir(), fixtureRoots(t)
	o := catchUpOptions(time.Minute)
	o.Every = 15 * time.Second
	first, _ := mustCatchUp(t, data, roots, o)

	transcript := filepath.Join(roots["claude"], "projects", "-work-app", claudeSession+".jsonl")
	appendTo(t, transcript, claudeReply("z", "claude-opus-5-5", `{"input_tokens":5,"output_tokens":9}`))
	soon, p := mustCatchUp(t, data, roots, o)
	if totalOf(soon) != totalOf(first) {
		t.Fatal("a catch-up within Every of the last one read the history again")
	}
	if !p.Done() {
		t.Errorf("progress %+v: the catch-up it stands on read everything", p)
	}
	o.Every = 0
	now, _ := mustCatchUp(t, data, roots, o)
	if totalOf(now).Calls != totalOf(first).Calls+1 {
		t.Fatal("a catch-up without Every did not read what was appended")
	}
}

func TestACatchUpBehindAnotherShowsWhatThatOneSaved(t *testing.T) {
	data, roots := t.TempDir(), fixtureRoots(t)
	saved, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	transcript := filepath.Join(roots["claude"], "projects", "-work-app", claudeSession+".jsonl")
	appendTo(t, transcript, claudeReply("z", "claude-opus-5-5", `{"input_tokens":5,"output_tokens":9}`))

	release, err := Lock(data, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	shown, p := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if !p.Busy || p.Done() || p.Note() != "another view is counting your history" {
		t.Errorf("progress %+v, note %q", p, p.Note())
	}
	if totalOf(shown) != totalOf(saved) {
		t.Error("a catch-up that did not hold the tally read the history")
	}
}

// A lock given back between the end of the wait for it and the look at its
// file is another catch-up that just finished: the view shows what that one
// saved, as it does while one runs, and not an error.
func TestALockGivenBackAfterTheWaitIsBusy(t *testing.T) {
	data, roots := t.TempDir(), fixtureRoots(t)
	saved, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	lockTally = func(string, time.Duration) (func(), error) {
		return nil, errors.New("timed out waiting for another call to finish using the tally")
	}
	t.Cleanup(func() { lockTally = Lock })

	shown, p, err := CatchUp(data, roots, catchUpOptions(time.Minute))
	if err != nil {
		t.Fatalf("a lock given back as the wait ended is an error: %v", err)
	}
	if !p.Busy || totalOf(shown) != totalOf(saved) {
		t.Fatalf("progress %+v; want busy, with the totals the other catch-up saved", p)
	}
}

// A data directory rta cannot write is said as such, not shown as another
// view counting: nothing will ever finish that count.
func TestATallyInADirectoryNobodyCanWriteSaysSo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write a directory whatever its mode")
	}
	ro := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o700) })

	_, p, err := CatchUp(filepath.Join(ro, "rta"), fixtureRoots(t), catchUpOptions(time.Minute))
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "core.dir.unwritable" || p.Busy {
		t.Fatalf("err = %v, progress %+v; want the unwritable directory error", err, p)
	}
}

func TestAMovedRolloutKeepsWhatItCounted(t *testing.T) {
	data, roots := t.TempDir(), fixtureRoots(t)
	before, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	name := "rollout-2026-12-20T10-00-00-5a6b7c8d-3333-4e5f-a0b1-000000000003.jsonl"
	from := filepath.Join(roots["codex"], "sessions", "2026", "12", "20", name)
	if err := os.Rename(from, filepath.Join(roots["codex"], "archived_sessions", name)); err != nil {
		t.Fatal(err)
	}
	after, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if got, want := totalOf(after), totalOf(before); got != want {
		t.Fatalf("after Codex archived a rollout: %+v, before %+v", got, want)
	}
}

// A home that is not there for one catch-up (moved aside, on a volume not
// mounted, outside the container the view runs in) is not a home whose files
// were all deleted: its cursors stay, and the files are continued where they
// were when it comes back, not read again as new on top of what they counted.
func TestAHomeAwayForACatchUpIsCountedOnce(t *testing.T) {
	data, roots := t.TempDir(), fixtureRoots(t)
	whole, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	for _, home := range []string{roots["claude"], roots["codex"], roots["copilot"]} {
		if err := os.Rename(home, home+".away"); err != nil {
			t.Fatal(err)
		}
	}
	away, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if got, want := totalOf(away), totalOf(whole); got != want {
		t.Fatalf("with the homes away: %+v, want %+v", got, want)
	}
	for _, home := range []string{roots["claude"], roots["codex"], roots["copilot"]} {
		if err := os.Rename(home+".away", home); err != nil {
			t.Fatal(err)
		}
	}
	back, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if got, want := totalOf(back), totalOf(whole); got != want {
		t.Fatalf("with the homes back: %+v, want each call once, %+v", got, want)
	}
}

func TestAPrunedTranscriptStaysCounted(t *testing.T) {
	data, roots := t.TempDir(), fixtureRoots(t)
	before, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if err := os.RemoveAll(filepath.Join(roots["claude"], "projects")); err != nil {
		t.Fatal(err)
	}
	after, _ := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if got, want := totalOf(after), totalOf(before); got != want {
		t.Fatalf("after Claude Code pruned its transcripts: %+v, before %+v", got, want)
	}
}

// A tally that cannot be read is counted again from the history still there,
// and kept aside rather than written over: what only it held, from
// transcripts already deleted, may still be got out of it by hand.
func TestAnUnreadableTallyIsCountedAgainAndKeptAside(t *testing.T) {
	data, roots := t.TempDir(), fixtureRoots(t)
	whole, _ := mustCatchUp(t, t.TempDir(), roots, catchUpOptions(time.Minute))
	if err := os.MkdirAll(filepath.Dir(Path(data)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(asidePath(data), []byte("an older one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(data), []byte("{not a tally"), 0o600); err != nil {
		t.Fatal(err)
	}
	tally, _, err := CatchUp(data, roots, catchUpOptions(time.Minute))
	if !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err = %v, want one wrapping ErrUnreadable", err)
	}
	if tally == nil || totalOf(tally) != totalOf(whole) {
		t.Fatal("the history still there was not counted again")
	}
	if aside, err := os.ReadFile(asidePath(data)); err != nil || string(aside) != "{not a tally" {
		t.Errorf("kept aside: %q, %v; want the tally that could not be read", aside, err)
	}
	if _, _, err := CatchUp(data, roots, catchUpOptions(time.Minute)); err != nil {
		t.Errorf("the tally written in place of the damaged one does not read: %v", err)
	}
}

// One larger than any rta writes is kept aside as well, and not read again
// at every catch-up.
func TestAnOversizedTallyIsKeptAside(t *testing.T) {
	data, roots := t.TempDir(), fixtureRoots(t)
	if err := os.MkdirAll(filepath.Dir(Path(data)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(data), []byte(`{"v":1,"keys":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(Path(data), int64(largestTally)+1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := CatchUp(data, roots, catchUpOptions(time.Minute)); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err = %v, want one wrapping ErrUnreadable", err)
	}
	if info, err := os.Stat(asidePath(data)); err != nil || info.Size() != int64(largestTally)+1 {
		t.Errorf("kept aside: %v; want the oversized tally whole", err)
	}
	if _, _, err := CatchUp(data, roots, catchUpOptions(time.Minute)); err != nil {
		t.Errorf("the tally written in place of the oversized one does not read: %v", err)
	}
}

// A tally a newer rta wrote is left as it is, and nothing is counted into
// another: the error says why the figures are missing.
func TestATallyANewerRtaWroteIsLeftAsItIs(t *testing.T) {
	data, roots := t.TempDir(), fixtureRoots(t)
	if err := os.MkdirAll(filepath.Dir(Path(data)), 0o700); err != nil {
		t.Fatal(err)
	}
	newer := []byte(`{"v":2,"what":"a newer rta's"}`)
	if err := os.WriteFile(Path(data), newer, 0o600); err != nil {
		t.Fatal(err)
	}
	tally, _, err := CatchUp(data, roots, catchUpOptions(time.Minute))
	if tally != nil || !errors.Is(err, ErrNewer) {
		t.Fatalf("CatchUp = %v, %v; want no tally and ErrNewer", tally, err)
	}
	if kept, err := os.ReadFile(Path(data)); err != nil || string(kept) != string(newer) {
		t.Errorf("the newer tally now reads %q, %v", kept, err)
	}
	if _, err := os.Stat(asidePath(data)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the newer tally was set aside: %v", err)
	}
}

func TestACLIWithNoHomeIsNoError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none")
	_, p, err := CatchUp(t.TempDir(), Roots{"claude": missing, "codex": missing, "copilot": missing}, catchUpOptions(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if p.Unreadable != 0 {
		t.Errorf("a home that is not there counted as unreadable: %+v", p)
	}
}

// What the history holds and rta cannot open is counted, so that a view can
// say its figures are short of it: a transcript, or a directory of them,
// this account may not read.
func TestWhatCouldNotBeReadIsCounted(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
	data, roots := t.TempDir(), fixtureRoots(t)
	closed := []string{
		filepath.Join(roots["claude"], "projects", "-work-app", claudeSession+".jsonl"),
		filepath.Join(roots["codex"], "sessions"),
		filepath.Join(roots["copilot"], "session-state"),
	}
	for _, path := range closed {
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o700) })
	}
	tally, p := mustCatchUp(t, data, roots, catchUpOptions(time.Minute))
	if p.Unreadable != len(closed) {
		t.Fatalf("unreadable %d, want %d: %+v", p.Unreadable, len(closed), p)
	}
	if totalOf(tally).Calls == 0 {
		t.Error("what could be read was not counted")
	}
}
