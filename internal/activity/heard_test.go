package activity

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLastHeardSaysWhenEachHookLastSpokeAndHowMuchToday(t *testing.T) {
	dir := t.TempDir()
	for _, e := range []Event{
		ev(at(14, 9, 0), "copilot", "c1", EventSessionStart, nil),
		ev(at(17, 23, 0), "claude", "s0", EventTurnEnd, nil),
		ev(at(18, 9, 0), "claude", "s1", EventSessionStart, nil),
		ev(at(18, 9, 1), "claude", "s1", EventCall, nil),
		// Grok Build's payload, through Claude Code's hook: the hook that
		// received it is the one that was heard.
		ev(at(18, 9, 2), "grok", "g1", EventCall, func(e *Event) { e.Via = "claude" }),
	} {
		if err := Append(dir, e); err != nil {
			t.Fatal(err)
		}
	}
	now := at(18, 15, 0)

	heard, err := LastHeard(dir, []string{"claude", "copilot", "codex"}, at(1, 0, 0), now)
	if err != nil {
		t.Fatal(err)
	}
	if got := heard["claude"]; !got.Last.Equal(at(18, 9, 2)) || got.Today != 3 {
		t.Errorf("claude = %+v, want last at 09:02 today and 3 events today", got)
	}
	if got := heard["copilot"]; !got.Last.Equal(at(14, 9, 0)) || got.Today != 0 {
		t.Errorf("copilot = %+v, want last on the 14th and none today", got)
	}
	if got := heard["codex"]; !got.Last.IsZero() || got.Today != 0 {
		t.Errorf("codex = %+v, want never heard", got)
	}

	// No further back than asked: what the record keeps is what was heard.
	heard, err = LastHeard(dir, []string{"copilot"}, at(15, 0, 0), now)
	if err != nil || !heard["copilot"].Last.IsZero() {
		t.Errorf("copilot from the 15th = %+v (%v), want not heard", heard["copilot"], err)
	}
}

func TestLastHeardSkipsWhatItCannotRead(t *testing.T) {
	dir := t.TempDir()
	if err := Append(dir, ev(at(18, 9, 0), "claude", "s1", EventCall, nil)); err != nil {
		t.Fatal(err)
	}
	day := filepath.Join(Dir(dir), "2026-12-18.jsonl")
	f, err := os.OpenFile(day, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	// A cut line naming the CLI, and one somebody else wrote with no time.
	_, _ = f.WriteString(`{"v":1,"at":"2026-12-18T10:00:00Z","cli":"claude"` + "\n")
	_, _ = f.WriteString(`{"v":1,"cli":"claude","session":"x","event":"call"}` + "\n")
	_ = f.Close()
	heard, err := LastHeard(dir, []string{"claude"}, at(1, 0, 0), at(18, 15, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got := heard["claude"]; !got.Last.Equal(at(18, 9, 0)) || got.Today != 1 {
		t.Errorf("claude = %+v, want the one line that reads", got)
	}
}

func BenchmarkLastHeardOfAHookNeverHeard(b *testing.B) {
	dir := b.TempDir()
	start := time.Date(2026, time.December, 1, 9, 0, 0, 0, time.Local)
	for d := 0; d < 20; d++ {
		for i := 0; i < 2000; i++ {
			e := call(start.AddDate(0, 0, d).Add(time.Duration(i)*time.Second), "s", "go test ./internal/app/ -run Hook")
			if err := Append(dir, e); err != nil {
				b.Fatal(err)
			}
		}
	}
	now := start.AddDate(0, 0, 19).Add(12 * time.Hour)
	b.ResetTimer()
	for range b.N {
		if _, err := LastHeard(dir, []string{"copilot"}, start, now); err != nil {
			b.Fatal(err)
		}
	}
}
