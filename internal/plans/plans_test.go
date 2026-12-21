package plans

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func TestClaudeStatusGivesItsPlanWindows(t *testing.T) {
	r, ok := FromClaude(fixture(t, "claude-statusline.json"))
	if !ok {
		t.Fatal("the payload did not read")
	}
	if r.Model != "Opus" || r.Session != "abc123" {
		t.Errorf("model %q, session %q", r.Model, r.Session)
	}
	if r.Context == nil || *r.Context != 8 {
		t.Errorf("context %v, want 8", r.Context)
	}
	if r.Cost == nil || !near(*r.Cost, 0.01234) {
		t.Errorf("cost %v, want 0.01234", r.Cost)
	}
	want := []struct {
		name, label string
		used        float64
		resets      int64
	}{
		{"five_hour", "5h", 23.5, 1738425600},
		{"seven_day", "week", 41.2, 1738857600},
		{"spend_limit", "spend", 62.8, 1740787200},
	}
	if len(r.Windows) != len(want) {
		t.Fatalf("windows %+v, want %d", r.Windows, len(want))
	}
	for i, w := range want {
		got := r.Windows[i]
		if got.Name != w.name || got.Label != w.label || got.Used == nil || !near(*got.Used, w.used) ||
			!got.Resets.Equal(time.Unix(w.resets, 0)) {
			t.Errorf("window %d = %+v, want %s %s %.1f at %d", i, got, w.name, w.label, w.used, w.resets)
		}
	}
}

func TestClaudeStatusWithoutRateLimitsHasNoWindows(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal(fixture(t, "claude-statusline.json"), &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc, "rate_limits")
	payload, _ := json.Marshal(doc)
	r, ok := FromClaude(payload)
	if !ok {
		t.Fatal("a payload with no rate_limits did not read")
	}
	if len(r.Windows) != 0 {
		t.Errorf("windows %+v, want none: an API key's session has no plan", r.Windows)
	}
	if r.Model != "Opus" {
		t.Errorf("model %q", r.Model)
	}
}

func TestAntigravityStatusReadsRemainingAsUsed(t *testing.T) {
	r, ok := FromAntigravity(fixture(t, "antigravity-statusline.json"))
	if !ok {
		t.Fatal("the payload did not read")
	}
	if r.Model != "Gemini 4 Argon (Medium)" || r.Session != "6f1c2a7e-0d4b-4e8a-9c3f-2b5d7e9a1c0f" {
		t.Errorf("model %q, session %q", r.Model, r.Session)
	}
	if r.Width != 111 || r.Plan != "Pro" {
		t.Errorf("width %d, plan %q", r.Width, r.Plan)
	}
	if r.Cost == nil || !near(*r.Cost, 0.4213) {
		t.Errorf("cost %v", r.Cost)
	}
	byLabel := map[string]Window{}
	for _, w := range r.Windows {
		byLabel[w.Label] = w
	}
	weekly, ok := byLabel["weekly"]
	if !ok || weekly.Name != "gemini-weekly" || weekly.Used == nil || !near(*weekly.Used, 6.22) {
		t.Errorf("weekly = %+v, want gemini-weekly at 6.22%% used", weekly)
	}
	if want, _ := time.Parse(time.RFC3339, "2026-07-06T07:50:32Z"); !weekly.Resets.Equal(want) {
		t.Errorf("weekly resets %v, want %v", weekly.Resets, want)
	}
	if five, ok := byLabel["5h"]; !ok || five.Used == nil || !near(*five.Used, 50) {
		t.Errorf("5h = %+v, want 50%% used", five)
	}
}

func TestAntigravityAmountIsLeftNotUsed(t *testing.T) {
	r, ok := FromAntigravity([]byte(`{"quota":{"credits":{"remaining_amount":42,"reset_time":"2026-07-06T07:50:32Z"}}}`))
	if !ok || len(r.Windows) != 1 {
		t.Fatalf("windows %+v", r.Windows)
	}
	w := r.Windows[0]
	if w.Used != nil || w.Left == nil || *w.Left != 42 || w.Label != "credits" {
		t.Errorf("window %+v, want 42 left and no percentage", w)
	}
}

func TestAntigravityDisabledBucketIsSkipped(t *testing.T) {
	r, ok := FromAntigravity([]byte(`{"quota":{"gemini-daily":{"remaining_fraction":0.1,"disabled":true}}}`))
	if !ok {
		t.Fatal("did not read")
	}
	if len(r.Windows) != 0 {
		t.Errorf("windows %+v, want none: the bucket is disabled", r.Windows)
	}
}

func TestAntigravityStatusNeverKeepsTheEmail(t *testing.T) {
	r, _ := FromAntigravity(fixture(t, "antigravity-statusline.json"))
	s := Snapshot{CLI: "antigravity", Session: r.Session, Plan: r.Plan, Windows: r.Windows, At: time.Now()}
	for _, v := range []any{r, s} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "example.invalid") {
			t.Errorf("%T carries the person's email: %s", v, b)
		}
	}
}

func TestAStatusPayloadThatIsNotJSONReadsAsNothing(t *testing.T) {
	for _, read := range []func([]byte) (Reading, bool){FromClaude, FromAntigravity} {
		if _, ok := read([]byte("nope")); ok {
			t.Error("a payload that is not JSON read as one")
		}
	}
}

func TestModelNameLosesItsControlCharacters(t *testing.T) {
	r, ok := FromClaude([]byte("{\"model\":{\"display_name\":\"Opus\\u001b[31m\\u0007\"}}"))
	if !ok {
		t.Fatal("did not read")
	}
	// The whole escape goes, not only its first byte: "[31m" left behind is
	// still a stray colour code to the eye.
	if r.Model != "Opus" {
		t.Errorf("model %q, want %q", r.Model, "Opus")
	}
}

// A status line is one row: a newline in a name would print the rest of the
// line on a second one, and a tab would take more columns than were counted.
func TestANameFromAPayloadStaysOnOneLine(t *testing.T) {
	r, ok := FromAntigravity([]byte(`{"model":{"display_name":"Gemini\n3\tPro"},"plan_tier":" Ultra\r\n plan ",` +
		`"quota":{"gemini-\tweekly":{"remaining_fraction":0.5}}}`))
	if !ok {
		t.Fatal("did not read")
	}
	if r.Model != "Gemini 3 Pro" || r.Plan != "Ultra plan" {
		t.Errorf("model %q, plan %q", r.Model, r.Plan)
	}
	if len(r.Windows) != 1 || r.Windows[0].Name != "gemini- weekly" || r.Windows[0].Label != "weekly" {
		t.Errorf("windows %+v", r.Windows)
	}
}

func TestAWindowPastItsResetReadsAsResetSince(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		resets time.Time
		want   WindowState
	}{
		{now.Add(-time.Minute), StateResetSince},
		{now.Add(time.Minute), StateCurrent},
		{time.Time{}, StateCurrent},
	} {
		if got := (Window{Resets: c.resets}).StateAt(now); got != c.want {
			t.Errorf("resets %v: state %v, want %v", c.resets, got, c.want)
		}
	}
}
