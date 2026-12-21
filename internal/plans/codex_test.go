package plans

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// rollout writes a Codex session file under home's sessions/<day>/, the
// layout codex-rs's recorder uses, with the given lines and modification
// time.
func rollout(t *testing.T, home, day, id string, modified time.Time, lines ...string) {
	t.Helper()
	dir := filepath.Join(home, "sessions", filepath.FromSlash(day))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-"+strings.ReplaceAll(day, "/", "-")+"T10-00-00-"+id+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
}

func tokenCount(at string, limits string) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count",`+
		`"info":{"total_token_usage":{"input_tokens":100,"cached_input_tokens":0,"output_tokens":10,`+
		`"reasoning_output_tokens":0,"total_tokens":110}},"rate_limits":%s}}`, at, limits)
}

const limitsNow = `{"primary":{"used_percent":9.0,"window_minutes":300,"resets_at":1766400000},` +
	`"secondary":{"used_percent":41.0,"window_minutes":10080,"resets_at":1766900000},"plan_type":"pro"}`

func TestCodexPlanIsTheNewestTokenCountsRateLimits(t *testing.T) {
	home := t.TempDir()
	base := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	rollout(t, home, "2026/12/20", "old", base.Add(-24*time.Hour),
		tokenCount("2026-12-20T10:00:05.000Z", `{"primary":{"used_percent":80.0,"window_minutes":300,"resets_at":1766300000}}`))
	rollout(t, home, "2026/12/21", "new", base,
		`{"timestamp":"2026-12-21T10:00:00.123Z","type":"turn_context","payload":{"model":"gpt-6.1-sol","cwd":"/w"}}`,
		tokenCount("2026-12-21T10:00:05.500Z", limitsNow),
		`{"timestamp":"2026-12-21T10:00:06.000Z","type":"response_item","payload":{"type":"message"}}`)
	s, ok, err := Codex(home)
	if err != nil || !ok {
		t.Fatalf("ok %v, err %v", ok, err)
	}
	if s.CLI != "codex" || s.Source != SourceHistory || s.Plan != "pro" {
		t.Errorf("snapshot %+v", s)
	}
	if want, _ := time.Parse(time.RFC3339, "2026-12-21T10:00:05.5Z"); !s.At.Equal(want) {
		t.Errorf("seen at %v, want the line's own time %v", s.At, want)
	}
	if len(s.Windows) != 2 {
		t.Fatalf("windows %+v", s.Windows)
	}
	five, week := s.Windows[0], s.Windows[1]
	if five.Name != "primary" || five.Label != "5h" || *five.Used != 9 || five.Minutes != 300 ||
		!five.Resets.Equal(time.Unix(1766400000, 0)) {
		t.Errorf("five-hour window %+v", five)
	}
	if week.Name != "secondary" || week.Label != "week" || *week.Used != 41 || !week.Resets.Equal(time.Unix(1766900000, 0)) {
		t.Errorf("weekly window %+v", week)
	}
}

func TestCodexTokenCountWithoutRateLimitsIsSkipped(t *testing.T) {
	home := t.TempDir()
	rollout(t, home, "2026/12/21", "a", time.Now(),
		tokenCount("2026-12-21T10:00:05.000Z", limitsNow),
		tokenCount("2026-12-21T10:00:09.000Z", "null"))
	s, ok, err := Codex(home)
	if err != nil || !ok || len(s.Windows) != 2 || *s.Windows[0].Used != 9 {
		t.Fatalf("snapshot %+v, ok %v, err %v; want the earlier event's figures", s, ok, err)
	}
}

func TestCodexWithNoSessionsHasNoPlan(t *testing.T) {
	for _, home := range []string{t.TempDir(), filepath.Join(t.TempDir(), "absent")} {
		if _, ok, err := Codex(home); ok || err != nil {
			t.Errorf("%s: ok %v, err %v; want neither", home, ok, err)
		}
	}
}

func TestCodexWindowLabelsComeFromTheirLength(t *testing.T) {
	for minutes, want := range map[int]string{300: "5h", 10080: "week", 1440: "day", 120: "2h", 4320: "3d", 0: "primary"} {
		if got := codexLabel("primary", minutes); got != want {
			t.Errorf("%d minutes: label %q, want %q", minutes, got, want)
		}
	}
}

func TestCodexSkipsALineItCannotRead(t *testing.T) {
	home := t.TempDir()
	rollout(t, home, "2026/12/21", "torn", time.Now(),
		tokenCount("2026-12-21T10:00:05.000Z", limitsNow),
		`{"timestamp":"2026-12-21T10:00:09.000Z","type":"event_msg","payload":{"type":"token_count","rate_li`)
	s, ok, err := Codex(home)
	if err != nil || !ok || *s.Windows[0].Used != 9 {
		t.Fatalf("snapshot %+v, ok %v, err %v; want the whole line's figures", s, ok, err)
	}
}

func TestCodexIgnoresArchivedSessions(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "archived_sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rollout-x.jsonl"),
		[]byte(tokenCount("2026-12-21T10:00:05.000Z", limitsNow)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := Codex(home); ok {
		t.Error("an archived session gave the plan's figures")
	}
}
