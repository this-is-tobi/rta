package usage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
)

func sample(t *testing.T) *Tally {
	t.Helper()
	ty := New()
	a, _ := resolve(t, ty, "/x/a.jsonl", info(100, 1), fixed(11))
	b, _ := resolve(t, ty, "/x/b.jsonl", info(200, 2), fixed(22))
	ty.Advance(a, 100, 2, json.RawMessage(`{"seen":["m1"]}`))
	ty.Advance(b, 150, 0, nil)
	ty.Add(a.ID, hour0, Key{CLI: "claude", Model: "claude-opus-5-5", Project: "/p", Tier: TierFast, Session: "s1", Caller: CallerSubagent, Prompt: PromptTo200K},
		Counts{Calls: 2, Input: 10, Write5m: 3, Write1h: 4, Read: 500, Output: 70, Reasoning: 20, Searches: 1})
	ty.Add(b.ID, hour0.Add(time.Hour), Key{CLI: "copilot", Provider: ProviderPlan, Session: "s2"},
		Counts{NanoAIU: 20_000_000_000_000, Premium: 1.5})
	ty.Add(b.ID, hour0.Add(2*time.Hour), Key{CLI: "antigravity", Model: "gemini-3.8-pro"},
		Counts{Calls: 1, OwnUSD: 0.123456789})
	ty.Refuse(Refusal{CLI: "claude", Root: "/r", Window: "five_hour", At: hour0, Resets: hour0.Add(5 * time.Hour)})
	ty.Add(a.ID, hour0.Add(-500*24*time.Hour), Key{CLI: "claude", Model: "claude-opus-5-5", Project: "/p", Session: "s0"}, Counts{Calls: 3, Output: 30})
	ty.Compact(hour0.Add(3*time.Hour), 30*24*time.Hour, 400*24*time.Hour)
	return ty
}

// loadFresh is Load without the copy this process kept of what it saved.
func loadFresh(dir string) (*Tally, error) {
	loaded.Lock()
	loaded.t = nil
	loaded.Unlock()
	return Load(dir)
}

func files(ty *Tally) []File {
	out := make([]File, len(ty.Files))
	for i, f := range ty.Files {
		out[i] = *f
	}
	return out
}

func TestTheTallyRoundTripsAndIsPrivate(t *testing.T) {
	dir := t.TempDir()
	saved := sample(t)
	if err := Save(dir, saved); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded.Rows(time.Time{}), saved.Rows(time.Time{})) {
		t.Fatalf("rows after a round trip:\n got %+v\nwant %+v", loaded.Rows(time.Time{}), saved.Rows(time.Time{}))
	}
	if !reflect.DeepEqual(files(loaded), files(saved)) {
		t.Fatalf("cursors after a round trip:\n got %+v\nwant %+v", files(loaded), files(saved))
	}
	if gone := saved.Gone(); len(gone) != 1 || !reflect.DeepEqual(loaded.Gone(), gone) {
		t.Fatalf("days gone after a round trip: got %+v, want %+v", loaded.Gone(), gone)
	}
	fresh, err := loadFresh(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fresh.Gone(), saved.Gone()) || !reflect.DeepEqual(fresh.Rows(time.Time{}), saved.Rows(time.Time{})) {
		t.Fatalf("read from disk:\n rows %+v, gone %+v\nwant %+v, %+v", fresh.Rows(time.Time{}), fresh.Gone(), saved.Rows(time.Time{}), saved.Gone())
	}
	if !reflect.DeepEqual(loaded.Refusals, saved.Refusals) {
		t.Fatalf("refusals after a round trip: got %+v, want %+v", loaded.Refusals, saved.Refusals)
	}
	next, _ := resolve(t, loaded, "/x/c.jsonl", info(1, 3), fixed(33))
	if next.ID <= 2 {
		t.Fatalf("a cursor made after loading reused id %d", next.ID)
	}

	st, err := os.Stat(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("the tally's mode is %v, want 0600", st.Mode().Perm())
	}
	st, err = os.Stat(filepath.Dir(Path(dir)))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o700 {
		t.Fatalf("the tally's directory mode is %v, want 0700", st.Mode().Perm())
	}
}

func TestLoadGivesACopyEachTime(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, sample(t)); err != nil {
		t.Fatal(err)
	}
	first, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	first.Add(first.Files[0].ID, hour0, Key{CLI: "claude"}, Counts{Calls: 1000})
	first.Files[0].Offset = 1
	second, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if total(second.Rows(time.Time{})).Calls != total(sample(t).Rows(time.Time{})).Calls || second.Files[0].Offset != 100 {
		t.Fatal("a change to one loaded tally reached the next Load")
	}
}

func TestANewTallyIsEmptyAndAnUnreadableOneSaysSo(t *testing.T) {
	dir := t.TempDir()
	ty, err := Load(dir)
	if err != nil || len(ty.Rows(time.Time{})) != 0 || len(ty.Files) != 0 {
		t.Fatalf("Load with no tally = %+v, %v; want an empty tally", ty, err)
	}
	if err := os.MkdirAll(filepath.Dir(Path(dir)), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`not json`, `{"v":0,"keys":[],"rows":[]}`, `{"v":1,"keys":[],"rows":[[1,0,5,1,0,0,0,0,0,0,0,0,0,0]]}`} {
		if err := os.WriteFile(Path(dir), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		ty, err := Load(dir)
		if !errors.Is(err, ErrUnreadable) || ty == nil || len(ty.Rows(time.Time{})) != 0 {
			t.Fatalf("Load(%s) = %v, %v; want an empty tally and ErrUnreadable", body, ty, err)
		}
	}
}

// **A tally written before rows said who made a call is read, and says it is not known.** It
// is not taken for a damaged one: that would count again from the transcripts still there,
// and every month only the tally still held would be lost for a figure it never had.
func TestATallyWithoutWhoMadeItsCallsIsStillRead(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(Path(dir)), 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"v":1,"keys":[["claude","claude-opus-5-5","","/p","fast","s1"]],"rows":[[3600,0,0,1,2,3,4,5,6,0,0,0,0,0]],"files":[],"next":1}`
	if err := os.WriteFile(Path(dir), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	ty, err := loadFresh(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []Row{{Hour: time.Unix(3600, 0).UTC(), Key: Key{CLI: "claude", Model: "claude-opus-5-5", Project: "/p", Tier: TierFast, Session: "s1"},
		Counts: Counts{Calls: 1, Input: 2, Write5m: 3, Write1h: 4, Read: 5, Output: 6}}}
	if got := ty.Rows(time.Time{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("rows = %+v, want %+v", got, want)
	}
}

// A tally a newer rta wrote is not a damaged one: it is said to be newer, so
// that the catch-up leaves it as it is rather than counting again over it and
// losing what only it held, and so that an older and a newer rta side by side
// do not each start the other's tally over.
func TestATallyANewerRtaWroteIsNotTakenForDamage(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(Path(dir)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(dir), []byte(`{"v":2,"keys":[],"rows":[[1,0,0]],"files":[],"next":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if ty, err := Load(dir); ty != nil || !errors.Is(err, ErrNewer) || errors.Is(err, ErrUnreadable) {
		t.Fatalf("Load of a newer tally = %v, %v; want none and ErrNewer", ty, err)
	}
	if err := os.WriteFile(Path(dir), []byte(`{"v":2,"keys":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(Path(dir), int64(largestTally)+1); err != nil {
		t.Fatal(err)
	}
	if ty, err := Load(dir); ty != nil || !errors.Is(err, ErrNewer) {
		t.Fatalf("Load of a newer tally larger than this rta reads = %v, %v; want none and ErrNewer", ty, err)
	}
}

func TestPruneLeavesTheTally(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, sample(t)); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-40 * 24 * time.Hour)
	for _, p := range []string{Path(dir), filepath.Dir(Path(dir))} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := activity.Prune(dir, activity.Retention{Keep: 24 * time.Hour, MaxBytes: 64 << 20}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(Path(dir)); err != nil {
		t.Fatalf("pruning the record took the tally: %v", err)
	}
}
