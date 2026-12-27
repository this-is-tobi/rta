package usage

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"
)

type fakeInfo struct {
	size int64
	st   *syscall.Stat_t
}

func (f fakeInfo) Name() string       { return "f" }
func (f fakeInfo) Size() int64        { return f.size }
func (f fakeInfo) Mode() os.FileMode  { return 0o600 }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return false }
func (f fakeInfo) Sys() any           { return f.st }

func info(size int64, ino uint64) os.FileInfo {
	return fakeInfo{size: size, st: &syscall.Stat_t{Dev: 1, Ino: ino}}
}

func fixed(h uint32) Head { return func(int) (uint32, error) { return h, nil } }

var hour0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func total(rows []Row) Counts {
	var c Counts
	for _, r := range rows {
		c.Add(r.Counts)
	}
	return c
}

func resolve(t *testing.T, ty *Tally, path string, fi os.FileInfo, h Head) (*File, bool) {
	t.Helper()
	f, replaced, err := ty.Resolve("claude", path, fi, h)
	if err != nil {
		t.Fatalf("Resolve(%s): %v", path, err)
	}
	return f, replaced
}

func TestRowsSumAcrossFilesByHourAndKey(t *testing.T) {
	ty := New()
	a, _ := resolve(t, ty, "/x/a.jsonl", info(10, 1), fixed(1))
	b, _ := resolve(t, ty, "/x/b.jsonl", info(10, 2), fixed(2))
	k := Key{CLI: "claude", Model: "m", Session: "s"}
	ty.Add(a.ID, hour0.Add(5*time.Minute), k, Counts{Calls: 1, Input: 10})
	ty.Add(b.ID, hour0.Add(50*time.Minute), k, Counts{Calls: 2, Input: 5})
	ty.Add(b.ID, hour0.Add(70*time.Minute), k, Counts{Calls: 1})

	got := ty.Rows(hour0)
	want := []Row{
		{Hour: hour0, Key: k, Counts: Counts{Calls: 3, Input: 15}},
		{Hour: hour0.Add(time.Hour), Key: k, Counts: Counts{Calls: 1}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Rows(hour0) = %+v, want %+v", got, want)
	}
	if got := ty.Rows(hour0.Add(time.Hour)); len(got) != 1 || got[0].Calls != 1 {
		t.Fatalf("Rows from the second hour = %+v, want its one row", got)
	}
}

func TestARewrittenFileIsCountedOnce(t *testing.T) {
	ty := New()
	k := Key{CLI: "claude", Model: "m"}
	path := "/x/a.jsonl"

	f, replaced := resolve(t, ty, path, info(100, 1), fixed(7))
	if replaced {
		t.Fatal("a file seen for the first time was called replaced")
	}
	ty.Add(f.ID, hour0, k, Counts{Calls: 10})
	ty.Advance(f, 100, 0, nil)

	shrunk, replaced := resolve(t, ty, path, info(40, 1), fixed(7))
	if !replaced || shrunk.ID != f.ID || shrunk.Offset != 0 {
		t.Fatalf("a file that shrank: replaced %v, id %d (was %d), offset %d; want replaced, same id, offset 0", replaced, shrunk.ID, f.ID, shrunk.Offset)
	}
	if c := total(ty.Rows(time.Time{})); c.Calls != 0 {
		t.Fatalf("the rewritten file's earlier rows are still counted: %d calls", c.Calls)
	}
	ty.Add(shrunk.ID, hour0, k, Counts{Calls: 10})
	ty.Advance(shrunk, 40, 0, nil)
	if c := total(ty.Rows(time.Time{})); c.Calls != 10 {
		t.Fatalf("after reading the rewritten file again: %d calls, want 10", c.Calls)
	}

	if _, replaced := resolve(t, ty, path, info(40, 2), fixed(7)); !replaced {
		t.Fatal("a new inode at the same path was not called replaced")
	}
	ty.Advance(shrunk, 40, 0, nil)
	if _, replaced := resolve(t, ty, path, info(80, 2), fixed(8)); !replaced {
		t.Fatal("a file that grew with another start was not called replaced")
	}
	if c := total(ty.Rows(time.Time{})); c.Calls != 0 {
		t.Fatalf("rows of a replaced file are still counted: %d calls", c.Calls)
	}
}

func TestAFileThatGrowsPastItsHeadIsTheSameFile(t *testing.T) {
	content := bytes.Repeat([]byte("0123456789abcdef"), 200) // 3200 bytes
	ty := New()
	path := "/x/a.jsonl"
	f, _ := resolve(t, ty, path, info(300, 1), HeadOf(bytes.NewReader(content[:300])))
	ty.Advance(f, 300, 0, nil)
	if f.HeadLen != 300 {
		t.Fatalf("HeadLen of a 300-byte file = %d, want 300", f.HeadLen)
	}
	grown, replaced := resolve(t, ty, path, info(3200, 1), HeadOf(bytes.NewReader(content)))
	if replaced || grown.Offset != 300 {
		t.Fatalf("a file that only grew: replaced %v, offset %d; want the same file at 300", replaced, grown.Offset)
	}
	if grown.HeadLen != headLen {
		t.Fatalf("the head was not widened as the file grew: HeadLen %d, want %d", grown.HeadLen, headLen)
	}
}

func TestAPrunedFileKeepsItsTotals(t *testing.T) {
	ty := New()
	k := Key{CLI: "claude", Model: "m"}
	a, _ := resolve(t, ty, "/x/a.jsonl", info(10, 1), fixed(1))
	b, _ := resolve(t, ty, "/x/b.jsonl", info(10, 2), fixed(2))
	ty.Add(a.ID, hour0, k, Counts{Calls: 5})
	ty.Add(b.ID, hour0, k, Counts{Calls: 1})

	ty.Retire(func(path string) bool { return path == "/x/b.jsonl" })

	if c := total(ty.Rows(time.Time{})); c.Calls != 6 {
		t.Fatalf("after the file went: %d calls, want 6", c.Calls)
	}
	if len(ty.Files) != 1 || ty.Files[0].Path != "/x/b.jsonl" {
		t.Fatalf("cursors after Retire = %+v, want only b's", ty.Files)
	}
}

func TestANewFileOnAReusedInodeIsReadAsNew(t *testing.T) {
	dir := t.TempDir()
	gone := filepath.Join(dir, "a.jsonl")
	ty := New()
	k := Key{CLI: "claude", Model: "m"}
	a, _ := resolve(t, ty, gone, info(10, 7), fixed(1))
	ty.Add(a.ID, hour0, k, Counts{Calls: 3})
	ty.Advance(a, 10, 0, nil)

	before, _ := resolve(t, ty, filepath.Join(dir, "c.jsonl"), info(50, 7), fixed(2))
	if before.ID == a.ID || before.Offset != 0 {
		t.Fatalf("a file on a gone file's inode with another start continued it: id %d (gone %d), offset %d", before.ID, a.ID, before.Offset)
	}

	ty.Retire(func(path string) bool { return path != gone })
	after, replaced := resolve(t, ty, filepath.Join(dir, "b.jsonl"), info(50, 7), fixed(3))
	if replaced || after.ID == a.ID || after.Offset != 0 {
		t.Fatalf("a new file on a retired file's inode: replaced %v, id %d, offset %d; want a new cursor at 0", replaced, after.ID, after.Offset)
	}
	if c := total(ty.Rows(time.Time{})); c.Calls != 3 {
		t.Fatalf("the retired file's totals: %d calls, want 3", c.Calls)
	}
}

func TestAMovedFileContinuesWhereItWas(t *testing.T) {
	dir := t.TempDir()
	from := filepath.Join(dir, "sessions", "rollout.jsonl")
	to := filepath.Join(dir, "archived_sessions", "rollout.jsonl")
	ty := New()
	k := Key{CLI: "codex", Model: "m"}
	f, _ := resolve(t, ty, from, info(100, 9), fixed(5))
	ty.Add(f.ID, hour0, k, Counts{Calls: 4})
	ty.Advance(f, 100, 0, nil)

	moved, replaced := resolve(t, ty, to, info(150, 9), fixed(5))
	if replaced || moved.ID != f.ID || moved.Offset != 100 || moved.Path != to {
		t.Fatalf("a moved file: replaced %v, id %d (was %d), offset %d, path %s; want the same cursor at 100 under the new path", replaced, moved.ID, f.ID, moved.Offset, moved.Path)
	}
	if len(ty.Files) != 1 {
		t.Fatalf("a move left %d cursors, want 1", len(ty.Files))
	}
	ty.Retire(func(path string) bool { return path == to })
	if len(ty.Files) != 1 || total(ty.Rows(time.Time{})).Calls != 4 {
		t.Fatalf("after Retire: %d cursors, %d calls; want 1 and 4", len(ty.Files), total(ty.Rows(time.Time{})).Calls)
	}
}

func TestCompactForgetsSessionsAfterKeepAndRowsAfterUsageKeep(t *testing.T) {
	ty := New()
	now := hour0
	day := 24 * time.Hour
	f, _ := resolve(t, ty, "/x/a.jsonl", info(10, 1), fixed(1))
	ty.Add(f.ID, now.Add(-40*day), Key{CLI: "c", Session: "s1"}, Counts{Calls: 1})
	ty.Add(f.ID, now.Add(-40*day), Key{CLI: "c", Session: "s2"}, Counts{Calls: 2})
	ty.Add(f.ID, now.Add(-401*day), Key{CLI: "c", Session: "s0"}, Counts{Calls: 4})
	ty.Add(f.ID, now.Add(-time.Hour), Key{CLI: "c", Session: "s3"}, Counts{Calls: 8})
	ty.Refuse(Refusal{CLI: "claude", Root: "/r", Window: "five_hour", At: now.Add(-402 * day), Resets: now.Add(-401 * day)})

	ty.Compact(now, 30*day, 400*day)

	got := ty.Rows(time.Time{})
	want := []Row{
		{Hour: now.Add(-40 * day), Key: Key{CLI: "c"}, Counts: Counts{Calls: 3}},
		{Hour: now.Add(-time.Hour), Key: Key{CLI: "c", Session: "s3"}, Counts: Counts{Calls: 8}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("after Compact: %+v, want %+v", got, want)
	}
	if len(ty.Refusals) != 0 {
		t.Fatalf("a refusal older than usage_keep was kept: %+v", ty.Refusals)
	}
}

// What Compact lets go of past usage_keep is kept as a day's totals of each
// CLI, model, provider and tier: no view shows a day that old, but a counter
// summed over the whole tally (the metrics) would fall by it every hour, and a
// counter that falls is read as a restart.
func TestCompactKeepsWhatItLetsGoOfAsDaysGone(t *testing.T) {
	ty := New()
	now := hour0
	day := 24 * time.Hour
	start := now.Add(-401 * day).Truncate(day)
	k := Key{CLI: "claude", Model: "m", Provider: ProviderPlan, Tier: TierFast}
	withSession := func(project, session string) Key {
		x := k
		x.Project, x.Session = project, session
		return x
	}
	bySubagent := withSession("/q", "s2")
	bySubagent.Caller, bySubagent.Prompt = CallerSubagent, PromptTo200K
	ty.Add(settled, start.Add(3*time.Hour), withSession("/p", "s1"), Counts{Calls: 1, Input: 10})
	ty.Add(settled, start.Add(20*time.Hour), bySubagent, Counts{Calls: 2, Input: 20})
	ty.Add(settled, start.Add(-time.Hour), withSession("/p", "s0"), Counts{Calls: 4, Input: 40})
	ty.Add(settled, now.Add(-time.Hour), withSession("/p", "s3"), Counts{Calls: 8, Input: 80})
	before := total(append(ty.Rows(time.Time{}), ty.Gone()...))

	ty.Compact(now, 30*day, 400*day)

	want := []Row{
		{Hour: start.Add(-day), Key: k, Counts: Counts{Calls: 4, Input: 40}},
		{Hour: start, Key: k, Counts: Counts{Calls: 3, Input: 30}},
	}
	if got := ty.Gone(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Gone() = %+v, want %+v", got, want)
	}
	if got := ty.Rows(time.Time{}); len(got) != 1 || got[0].Calls != 8 {
		t.Fatalf("Rows after Compact = %+v, want the recent hour only", got)
	}
	if after := total(append(ty.Rows(time.Time{}), ty.Gone()...)); after != before {
		t.Fatalf("rows and days gone add to %+v after Compact, %+v before", after, before)
	}
}

// **A file read again from the start does not count its let-go days twice.**
//
// A home restored or moved to another disk is the same path on another
// inode, which Resolve takes for the file written again: its rows are
// dropped and it is read again, old hours included. Those hours are already
// in Gone; folding them in a second time would make every counter summed
// over Gone rise by them for good.
func TestAFileReadAgainDoesNotCountItsDaysGoneTwice(t *testing.T) {
	ty := New()
	now := hour0
	day := 24 * time.Hour
	old := now.Add(-500 * day)
	k := Key{CLI: "claude", Model: "m"}
	readAll := func(f *File) {
		ty.Add(f.ID, old, k, Counts{Calls: 1, Input: 10})
		ty.Add(f.ID, now.Add(-time.Hour), k, Counts{Calls: 2, Input: 20})
		ty.Advance(f, 100, 0, nil)
	}
	f, _ := resolve(t, ty, "/x/a.jsonl", info(100, 1), fixed(11))
	readAll(f)
	ty.Compact(now, 30*day, 400*day)
	want := total(append(ty.Rows(time.Time{}), ty.Gone()...))

	f, replaced := resolve(t, ty, "/x/a.jsonl", info(100, 2), fixed(11))
	if !replaced {
		t.Fatal("a file on another inode was not read again")
	}
	readAll(f)
	ty.Compact(now, 30*day, 400*day)
	if got := total(append(ty.Rows(time.Time{}), ty.Gone()...)); got != want {
		t.Fatalf("after reading the file again: %+v, want %+v", got, want)
	}

	g, _ := resolve(t, ty, "/x/b.jsonl", info(100, 3), fixed(22))
	ty.Add(g.ID, old, k, Counts{Calls: 4, Input: 40})
	ty.Compact(now, 30*day, 400*day)
	if got := total(ty.Gone()); got.Calls != 5 {
		t.Fatalf("days gone %+v, want a new file's old day added to the first's", got)
	}
}

func TestARefusalKeepsTheNewestPerWindow(t *testing.T) {
	ty := New()
	older := Refusal{CLI: "claude", Root: "/r", Window: "five_hour", At: hour0, Resets: hour0.Add(5 * time.Hour)}
	newer := older
	newer.At, newer.Resets = hour0.Add(6*time.Hour), hour0.Add(11*time.Hour)
	other := older
	other.Window = "seven_day"

	ty.Refuse(newer)
	ty.Refuse(older)
	ty.Refuse(other)

	if len(ty.Refusals) != 2 {
		t.Fatalf("refusals = %+v, want one per window", ty.Refusals)
	}
	for _, r := range ty.Refusals {
		if r.Window == "five_hour" && !r.At.Equal(newer.At) {
			t.Fatalf("five_hour kept the refusal at %s, want the newer one at %s", r.At, newer.At)
		}
	}
}

func TestAPromptFallsInTheClassItsSizeIsIn(t *testing.T) {
	for _, tc := range []struct {
		tokens int64
		want   string
	}{
		{0, ""}, {1, PromptTo100K}, {100_000, PromptTo100K}, {100_001, PromptTo200K}, {200_000, PromptTo200K},
		{200_001, PromptTo500K}, {500_000, PromptTo500K}, {500_001, PromptOver500K},
	} {
		if got := PromptOf(tc.tokens); got != tc.want {
			t.Errorf("a prompt of %d tokens is in %q, want %q", tc.tokens, got, tc.want)
		}
	}
}

func TestJoinTierSortsAndDropsBlanks(t *testing.T) {
	if got := JoinTier(TierUS, "", TierFast, TierUS); got != "fast+us" {
		t.Fatalf("JoinTier = %q, want %q", got, "fast+us")
	}
	if got := JoinTier(); got != "" {
		t.Fatalf("JoinTier() = %q, want empty", got)
	}
}
