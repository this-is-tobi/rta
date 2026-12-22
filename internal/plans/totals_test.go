package plans

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAntigravityStatusReadsItsTotals(t *testing.T) {
	r, ok := FromAntigravity(fixture(t, "antigravity-statusline.json"))
	if !ok {
		t.Fatal("the payload did not read")
	}
	if r.In == nil || *r.In != 88244 || r.Out == nil || *r.Out != 61074 {
		t.Fatalf("totals in %v, out %v, want 88244 and 61074", r.In, r.Out)
	}
	if r.Cwd != "/home/user/my-project" {
		t.Errorf("cwd %q", r.Cwd)
	}
}

func TestClaudeStatusCarriesNoTotals(t *testing.T) {
	r, _ := FromClaude(fixture(t, "claude-statusline.json"))
	if r.In != nil || r.Out != nil {
		t.Errorf("Claude Code's tokens are read from its transcripts, and its status line gives them again: in %v, out %v", r.In, r.Out)
	}
}

func totalsReading(session string, in, out int64, usd float64) Reading {
	return Reading{Session: session, Model: "Gemini 4 Argon (Medium)", Cwd: "/work/x", In: &in, Out: &out, Cost: &usd}
}

func totalsLines(t *testing.T, dataDir string, at time.Time) []TotalsLine {
	t.Helper()
	f, err := os.Open(TotalsFile(dataDir, at))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []TotalsLine
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var l TotalsLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatalf("%q: %v", sc.Text(), err)
		}
		out = append(out, l)
	}
	return out
}

func TestRecordTotalsWritesOnlyWhenTheyMove(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for i, r := range []Reading{
		totalsReading("c-1", 100, 10, 0.5),
		totalsReading("c-1", 100, 10, 0.5),
		totalsReading("c-1", 150, 12, 0.75),
	} {
		if err := RecordTotals(dir, "antigravity", at.Add(time.Duration(i)*time.Minute), r); err != nil {
			t.Fatal(err)
		}
	}
	lines := totalsLines(t, dir, at)
	if len(lines) != 2 {
		t.Fatalf("%d lines, want 2: a reading that brings nothing new writes nothing", len(lines))
	}
	first, second := lines[0], lines[1]
	if first.CLI != "antigravity" || first.Session != "c-1" || first.Model != "Gemini 4 Argon (Medium)" || first.Cwd != "/work/x" ||
		first.Totals != (Totals{In: 100, Out: 10, USD: 0.5}) || first.Was != nil {
		t.Errorf("first line %+v", first)
	}
	if second.Totals != (Totals{In: 150, Out: 12, USD: 0.75}) || second.Was == nil || *second.Was != (Totals{In: 100, Out: 10, USD: 0.5}) {
		t.Errorf("second line %+v, want 150/12 after 100/10", second)
	}
}

// A reading that carries tokens and no cost keeps the cost the session had:
// the status line can leave the figure out, and a cost that went to nothing
// would read as a session that started over.
func TestRecordTotalsCarriesTheCostOfAReadingWithoutOne(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	noCost := totalsReading("c-1", 150, 12, 0)
	noCost.Cost = nil
	for i, r := range []Reading{totalsReading("c-1", 100, 10, 0.5), noCost, noCost} {
		if err := RecordTotals(dir, "antigravity", at.Add(time.Duration(i)*time.Minute), r); err != nil {
			t.Fatal(err)
		}
	}
	lines := totalsLines(t, dir, at)
	if len(lines) != 2 || lines[1].Totals != (Totals{In: 150, Out: 12, USD: 0.5}) {
		t.Fatalf("lines %+v, want a second of 150/12 at the $0.50 the session had", lines)
	}
}

func TestRecordTotalsSkipsAReadingWithoutThem(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for _, r := range []Reading{{Session: "c-1"}, {In: new(int64), Out: new(int64)}} {
		if err := RecordTotals(dir, "antigravity", at, r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(TotalsDir(dir)); !os.IsNotExist(err) {
		t.Errorf("a reading with no totals or no session wrote something: %v", err)
	}
}

func TestRecordTotalsFilesEachMonthApart(t *testing.T) {
	dir := t.TempDir()
	dec := time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)
	jan := time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC)
	if err := RecordTotals(dir, "antigravity", dec, totalsReading("c-1", 100, 10, 0)); err != nil {
		t.Fatal(err)
	}
	if err := RecordTotals(dir, "antigravity", jan, totalsReading("c-1", 130, 11, 0)); err != nil {
		t.Fatal(err)
	}
	if got := filepath.Base(TotalsFile(dir, jan)); got != "statusline-2027-01.jsonl" {
		t.Errorf("January's file is %q", got)
	}
	january := totalsLines(t, dir, jan)
	if len(january) != 1 || january[0].Was == nil || january[0].Was.In != 100 {
		t.Fatalf("January's first line %+v, want it to carry December's 100 as where it started", january)
	}
}

func TestRecordTotalsRemembersTheLatestSessionsOnly(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for i := range rememberedTotals + 4 {
		if err := RecordTotals(dir, "antigravity", at.Add(time.Duration(i)*time.Second), totalsReading(fmt.Sprintf("c-%d", i), 10, 1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	last := readLastTotals(dir)
	if len(last) != rememberedTotals {
		t.Fatalf("%d sessions remembered, want %d", len(last), rememberedTotals)
	}
	for _, l := range last {
		if l.Session == "c-0" {
			t.Errorf("the oldest session is still remembered")
		}
	}
}

func TestRecordTotalsKeepsTheFilesPrivate(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	if err := RecordTotals(dir, "antigravity", at, totalsReading("c-1", 10, 1, 0)); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(TotalsDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s is %v, want 0600", e.Name(), info.Mode().Perm())
		}
		if !strings.HasPrefix(e.Name(), TotalsPrefix) {
			t.Errorf("%s does not start %q", e.Name(), TotalsPrefix)
		}
	}
}

// A line cut short by a full disk has no newline, and a session's totals
// written on the end of it would be lost with it: for good when they are the
// last that session gives.
func TestTotalsAfterALineCutShortAreOnALineOfTheirOwn(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	if err := RecordTotals(dir, "antigravity", at, totalsReading("c-1", 100, 10, 0.5)); err != nil {
		t.Fatal(err)
	}
	path := TotalsFile(dir, at)
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(whole, whole[:len(whole)/2]...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RecordTotals(dir, "antigravity", at.Add(time.Minute), totalsReading("c-2", 30, 3, 0.1)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	var last TotalsLine
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil || last.Session != "c-2" || last.Totals != (Totals{In: 30, Out: 3, USD: 0.1}) {
		t.Errorf("the last line is %q (%v), want c-2's totals alone", lines[len(lines)-1], err)
	}
}
