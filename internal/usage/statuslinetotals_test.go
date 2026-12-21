package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/plans"
)

func recordTotals(t *testing.T, dataDir string, at time.Time, session string, in, out int64, usd float64) {
	t.Helper()
	r := plans.Reading{Session: session, Model: "Gemini 4 Argon (Medium)", Cwd: "/work/agy", In: &in, Out: &out, Cost: &usd}
	if err := plans.RecordTotals(dataDir, "antigravity", at, r); err != nil {
		t.Fatal(err)
	}
}

func TestAntigravityTotalsBecomeDifferences(t *testing.T) {
	data := t.TempDir()
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	recordTotals(t, data, at, "c-1", 100, 10, 0.5)
	recordTotals(t, data, at.Add(time.Minute), "c-1", 150, 12, 0.75)
	recordTotals(t, data, at.Add(2*time.Minute), "c-1", 150, 12, 0.75)

	tally, _ := mustCatchUp(t, data, Roots{}, catchUpOptions(time.Minute))
	rows := tally.Rows(time.Time{})
	if len(rows) != 1 {
		t.Fatalf("rows %+v, want the one hour of one session", rows)
	}
	got := rows[0]
	want := Key{CLI: "antigravity", Model: "Gemini 4 Argon (Medium)", Project: "/work/agy", Session: "c-1"}
	if got.Key != want {
		t.Errorf("key %+v, want %+v", got.Key, want)
	}
	if got.Calls != 2 || got.Input != 150 || got.Output != 12 || got.OwnUSD < 0.7499 || got.OwnUSD > 0.7501 {
		t.Errorf("counts %+v, want two calls, 150 in, 12 out and $0.75", got.Counts)
	}
}

func TestAStatusLineSessionAcrossTwoMonthsCountsOnce(t *testing.T) {
	data := t.TempDir()
	recordTotals(t, data, time.Date(2026, 11, 30, 23, 50, 0, 0, time.UTC), "c-1", 100, 10, 0)
	recordTotals(t, data, time.Date(2026, 12, 1, 0, 10, 0, 0, time.UTC), "c-1", 130, 11, 0)

	tally, _ := mustCatchUp(t, data, Roots{}, catchUpOptions(time.Minute))
	if got := totalOf(tally); got.Input != 130 || got.Output != 11 {
		t.Fatalf("totals %+v, want 130 in and 11 out: December's first line counted November's again", got)
	}
}

func TestAStatusLineCountThatStartsOverIsNotNegative(t *testing.T) {
	data := t.TempDir()
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	recordTotals(t, data, at, "c-1", 500, 50, 0)
	recordTotals(t, data, at.Add(time.Minute), "c-1", 40, 4, 0)

	tally, _ := mustCatchUp(t, data, Roots{}, catchUpOptions(time.Minute))
	if got := totalOf(tally); got.Input != 540 || got.Output != 54 {
		t.Fatalf("totals %+v, want 540 in and 54 out", got)
	}
}

// **A line with no cost is not a session that started over.** The status
// line can leave its cost out; read as a cost that went back to nothing, the
// session's tokens so far would be counted again, and its cost the next time
// it came back.
func TestAStatusLineReadingWithoutACostIsNoRestart(t *testing.T) {
	data := t.TempDir()
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	recordTotals(t, data, at, "c-1", 100, 10, 0.5)
	in, out := int64(150), int64(12)
	r := plans.Reading{Session: "c-1", Model: "Gemini 4 Argon (Medium)", Cwd: "/work/agy", In: &in, Out: &out}
	if err := plans.RecordTotals(data, "antigravity", at.Add(time.Minute), r); err != nil {
		t.Fatal(err)
	}
	recordTotals(t, data, at.Add(2*time.Minute), "c-1", 200, 20, 0.7)

	tally, _ := mustCatchUp(t, data, Roots{}, catchUpOptions(time.Minute))
	if got := totalOf(tally); got.Input != 200 || got.Output != 20 || got.OwnUSD < 0.6999 || got.OwnUSD > 0.7001 {
		t.Fatalf("totals %+v, want 200 in, 20 out and $0.70", got)
	}
}

// The same, for lines already written without one, and for a session whose
// tokens start over while its cost does not: each counter is its own.
func TestEachStatusLineCounterStartsOverOnItsOwn(t *testing.T) {
	data := t.TempDir()
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	path := plans.TotalsFile(data, at)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	line := func(min, in, out int, usd string) string {
		return fmt.Sprintf(`{"at":%q,"cli":"antigravity","session":"c-1","in":%d,"out":%d%s}`+"\n", at.Add(time.Duration(min)*time.Minute).Format(time.RFC3339), in, out, usd)
	}
	body := line(0, 100, 10, `,"usd":0.5`) + line(1, 150, 12, "") + line(2, 200, 20, `,"usd":0.7`) +
		line(3, 40, 4, `,"usd":0.9`)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	tally, _ := mustCatchUp(t, data, Roots{}, catchUpOptions(time.Minute))
	if got := totalOf(tally); got.Input != 240 || got.Output != 24 || got.OwnUSD < 0.8999 || got.OwnUSD > 0.9001 {
		t.Fatalf("totals %+v, want 240 in, 24 out and $0.90", got)
	}
}

func TestStatusLineMonthsPastUsageKeepAreLetGo(t *testing.T) {
	data := t.TempDir()
	old := time.Date(2025, 9, 10, 10, 0, 0, 0, time.UTC)
	recordTotals(t, data, old, "c-old", 100, 10, 0)
	recordTotals(t, data, time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC), "c-new", 100, 10, 0)

	tally, _ := mustCatchUp(t, data, Roots{}, catchUpOptions(time.Minute))
	if _, err := os.Stat(plans.TotalsFile(data, old)); !os.IsNotExist(err) {
		t.Errorf("a month past hooks.usage_keep is still on disk: %v", err)
	}
	for _, r := range tally.Rows(time.Time{}) {
		if r.Session == "c-old" {
			t.Errorf("a row past hooks.usage_keep is still counted: %+v", r)
		}
	}
	if totalOf(tally).Input != 100 {
		t.Errorf("totals %+v, want the recent session's 100 in", totalOf(tally))
	}
}

func TestTheStatusLineTotalsAreBesideTheTally(t *testing.T) {
	data := t.TempDir()
	if got, want := filepath.Dir(plans.TotalsFile(data, caughtAt)), filepath.Dir(Path(data)); got != want {
		t.Errorf("totals in %s, the tally in %s", got, want)
	}
}
