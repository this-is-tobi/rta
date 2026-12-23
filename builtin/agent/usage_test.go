package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/plans"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// planHome isolates the test, with a PATH of its own so that no AI CLI the
// developer has installed is found, and answers the home it gave it.
func planHome(t *testing.T) string {
	t.Helper()
	isolate(t)
	t.Setenv("PATH", t.TempDir())
	return os.Getenv("HOME")
}

func window(name, label string, used float64, resets time.Time) plans.Window {
	return plans.Window{Name: name, Label: label, Used: &used, Resets: resets}
}

// savePlan keeps a snapshot of cli's plan as its status line would have.
func savePlan(t *testing.T, cli, root string, windows ...plans.Window) {
	t.Helper()
	savePlanSeen(t, cli, root, time.Now().Add(-time.Minute), windows...)
}

// savePlanSeen is savePlan for a figure its CLI last handed over at the given
// moment.
func savePlanSeen(t *testing.T, cli, root string, at time.Time, windows ...plans.Window) {
	t.Helper()
	s := plans.Snapshot{CLI: cli, Root: root, Source: plans.SourceStatusLine, Session: "s1", At: at, Windows: windows}
	if _, err := plans.Save(paths.Data(), s, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// codexRollout writes a Codex session whose last token count carries a five
// hours' and a week's windows, used as given.
func codexRollout(t *testing.T, home string, primary, secondary float64) {
	t.Helper()
	now := time.Now()
	line, err := json.Marshal(map[string]any{
		"timestamp": now.Add(-2 * time.Minute).UTC().Format("2006-01-02T15:04:05.000Z"),
		"type":      "event_msg",
		"payload": map[string]any{"type": "token_count", "rate_limits": map[string]any{
			"primary":   map[string]any{"used_percent": primary, "window_minutes": 300, "resets_at": now.Add(3 * time.Hour).Unix()},
			"secondary": map[string]any{"used_percent": secondary, "window_minutes": 10080, "resets_at": now.Add(96 * time.Hour).Unix()},
			"plan_type": "plus",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".codex", "sessions", "2026", "12", "21", "rollout-2026-12-21T10-00-00-x.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

// twoPlans is a Claude Code plan a little used and a Codex plan less so.
func twoPlans(t *testing.T, home string) {
	t.Helper()
	now := time.Now()
	savePlan(t, "claude", filepath.Join(home, ".claude"),
		window("five_hour", "5h", 62, now.Add(2*time.Hour)), window("seven_day", "week", 18, now.Add(72*time.Hour)))
	codexRollout(t, home, 9, 41)
}

func TestOverviewShowsEachPlansWorstWindow(t *testing.T) {
	twoPlans(t, planHome(t))
	kv := overviewKV(t, nil)
	row, ok := pairOf(kv, "plans")
	if !ok {
		t.Fatalf("no plans row in %v", kv.Pairs)
	}
	for _, want := range []string{"Claude Code 5h 62%", "Codex week 41%", "back "} {
		if !strings.Contains(row.Value, want) {
			t.Errorf("plans = %q, want %q in it", row.Value, want)
		}
	}
	if strings.Contains(row.Value, "18%") {
		t.Errorf("plans = %q: a plan's other windows belong on the page", row.Value)
	}
	if row.Figure != "plan_used" || kv.Numbers["plan_used"] != 62 {
		t.Errorf("figure %q, plan_used %v; want plan_used 62", row.Figure, kv.Numbers["plan_used"])
	}

	v, err := run(t, "agent.overview", map[string]any{"detail": true})
	if err != nil {
		t.Fatal(err)
	}
	page := v.(view.Sections).Items[0].View.(view.KeyValue)
	detail, _ := pairOf(page, "plans")
	for _, want := range []string{"Claude Code 5h 62%", "week 18%", "Codex 5h 9%", "week 41%"} {
		if !strings.Contains(detail.Value, want) {
			t.Errorf("the page's plans = %q, want %q in it", detail.Value, want)
		}
	}
}

// The overview's plans row says what the page's Plans say: Copilot's credits
// against a stated allowance, and a limit that refused a request when no
// status line hands Claude Code's figures over.
func TestOverviewPlansCarryCreditsAndRefusals(t *testing.T) {
	configDir := roleSetup(t)
	t.Setenv("PATH", t.TempDir())
	home := os.Getenv("HOME")
	now := time.Now()
	copilotCreditsIn(t, home, "s-one", "/work/rta", now.Add(-10*time.Second), 950)
	allowCredits(t, configDir, 1000)
	appendJSONL(t, filepath.Join(home, ".claude", "projects", "-work-app", "s-claude.jsonl"), map[string]any{
		"type": "assistant", "isApiErrorMessage": true, "sessionId": "s-claude", "cwd": projectIn(t, home, "app"), "timestamp": stamp(now.Add(-time.Minute)),
		"quotaLimits": map[string]any{"status": "rejected", "rateLimitType": "five_hour", "resetsAt": now.Add(time.Hour).Unix()},
		"message":     map[string]any{"id": "msg_limit", "model": "<synthetic>", "content": []any{}, "usage": map[string]any{"input_tokens": 0, "output_tokens": 0}},
	})

	row, ok := pairOf(overviewKV(t, nil), "plans")
	if !ok {
		t.Fatal("no plans row")
	}
	for _, want := range []string{"Copilot CLI credits 95%", "Claude Code 5h 100%"} {
		if !strings.Contains(row.Value, want) {
			t.Errorf("plans = %q, want %q in it", row.Value, want)
		}
	}
	if strings.Contains(row.Value, "as of") {
		t.Errorf("plans = %q: a figure counted now is not an old one", row.Value)
	}
	if status := overviewPair(t, mustOverview(t), "status"); !strings.HasPrefix(status, "fail") || !strings.Contains(status, "Claude Code") {
		t.Errorf("a refused request: status %q, want a failure naming the plan", status)
	}
}

func TestOverviewWarnsWhenAPlanIsNearlyUsed(t *testing.T) {
	home := planHome(t)
	savePlan(t, "claude", filepath.Join(home, ".claude"), window("five_hour", "5h", 85, time.Now().Add(time.Hour)))
	if status := overviewPair(t, mustOverview(t), "status"); !strings.HasPrefix(status, "warn") || !strings.Contains(status, "Claude Code") {
		t.Errorf("85%% used: status %q, want a warning naming the plan", status)
	}
	savePlan(t, "claude", filepath.Join(home, ".claude"), window("five_hour", "5h", 100, time.Now().Add(time.Hour)))
	if status := overviewPair(t, mustOverview(t), "status"); !strings.HasPrefix(status, "fail") || !strings.Contains(status, "Claude Code") {
		t.Errorf("100%% used: status %q, want a failure naming the plan", status)
	}
}

// The overview's row is a glance, and a figure four days old reads as the
// plan's state now unless the row says it is not: a CLI not in use hands
// nothing over, and what was used since is unknown.
func TestOverviewSaysHowOldAStaleFigureIs(t *testing.T) {
	home := planHome(t)
	root := filepath.Join(home, ".claude")
	now := time.Now()
	seen := now.Add(-4 * 24 * time.Hour)
	savePlanSeen(t, "claude", root, seen, window("five_hour", "5h", 91, now.Add(2*time.Hour)), window("seven_day", "week", 18, now.Add(72*time.Hour)))
	asOf := "as of " + format.ClockAt(seen, now)

	detailRow, _ := anyPair(overviewOn(t, plugin.SurfaceCLI, map[string]any{"detail": true}), "plans")
	for name, row := range map[string]string{"compact": overviewPair(t, mustOverview(t), "plans"), "detail": detailRow.Value} {
		if !strings.Contains(row, "Claude Code 5h 91%") || !strings.HasSuffix(row, ", "+asOf) {
			t.Errorf("%s plans = %q, want it to end in %q", name, row, ", "+asOf)
		}
	}
	if tile, ok := anyPair(overviewOn(t, plugin.SurfaceTUI, nil), "plans"); !ok || !strings.Contains(tile.Value, "91%") || strings.Contains(tile.Value, "as of") {
		t.Errorf("the tile's plans = %q (%v), want the share and no age", tile.Value, ok)
	}

	savePlanSeen(t, "claude", root, now.Add(-2*time.Minute), window("five_hour", "5h", 91, now.Add(2*time.Hour)))
	if row := overviewPair(t, mustOverview(t), "plans"); strings.Contains(row, "as of") {
		t.Errorf("plans = %q: a figure seen two minutes ago is the plan's state now", row)
	}
}

// **A plan near its limit is one a person waits for, so the tile says until when.**
// The share alone is what a tile has cells for beside a plan with room; past the
// band that warns, when it comes back is what decides what to do next. The line is
// cut from its end, so that plan is the first of it, and its figure the first of
// the plan: "warn — Claude…" was a warning with the number cut off, and another
// CLI's 9% under the colour of one is a wrong one.
func TestTheTileSaysWhenAPlanNearItsLimitComesBack(t *testing.T) {
	home := planHome(t)
	root := filepath.Join(home, ".claude")
	now := time.Now()
	resets := now.Add(2 * time.Hour)
	back := ", back " + plans.Clock(resets, now)
	onTile := func() string {
		t.Helper()
		row, ok := anyPair(overviewOn(t, plugin.SurfaceTUI, nil), "plans")
		if !ok {
			t.Fatal("no plans row on the tile")
		}
		return row.Value
	}
	codexRollout(t, home, 9, 41)
	for _, tc := range []struct {
		name  string
		plans func()
		want  string
	}{
		{"room to spare", func() { savePlan(t, "claude", root, window("five_hour", "5h", 62, resets)) }, "Claude Code 62% · Codex 41%"},
		{"graded as it is printed", func() { savePlan(t, "claude", root, window("five_hour", "5h", 79.6, resets)) }, "warn — 80% Claude Code" + back + " · Codex 41%"},
		{"near its limit", func() { savePlan(t, "claude", root, window("five_hour", "5h", 92, resets)) }, "warn — 92% Claude Code" + back + " · Codex 41%"},
		{"used up", func() { savePlan(t, "claude", root, window("five_hour", "5h", 100, resets)) }, "fail — 100% Claude Code" + back + " · Codex 41%"},
		{"no reset known", func() { savePlan(t, "claude", root, window("five_hour", "5h", 92, time.Time{})) }, "warn — 92% Claude Code · Codex 41%"},
	} {
		tc.plans()
		if got := onTile(); got != tc.want {
			t.Errorf("%s: plans = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestThePlanNearestItsLimitLeadsTheTile(t *testing.T) {
	home := planHome(t)
	now := time.Now()
	savePlan(t, "claude", filepath.Join(home, ".claude"), window("five_hour", "5h", 12, now.Add(time.Hour)))
	codexRollout(t, home, 9, 93)
	week := now.Add(96 * time.Hour)
	row, _ := anyPair(overviewOn(t, plugin.SurfaceTUI, nil), "plans")
	if want := "warn — 93% Codex, back " + plans.Clock(week, now) + " · Claude Code 12%"; row.Value != want {
		t.Errorf("plans = %q, want %q", row.Value, want)
	}
	// A page has the room for all of them, in the order it always lists them in.
	if page := overviewPair(t, mustOverview(t), "plans"); !strings.HasPrefix(page, "warn — Claude Code 5h 12%") {
		t.Errorf("a terminal's plans = %q, want the order of the page", page)
	}
}

// A window is graded as it is printed: 79.6 reads "80%", and a reader told
// 80% with no warning, or 100% with only a warning, has been told two things.
func TestOverviewGradesThePercentageItPrints(t *testing.T) {
	home := planHome(t)
	root := filepath.Join(home, ".claude")
	for _, tc := range []struct {
		used       float64
		printed    string
		prefix     string
		wantInText string
	}{
		{79.4, "79%", "", ""},
		{79.6, "80%", "warn", "Claude Code"},
		{99.6, "100%", "fail", "used up"},
	} {
		savePlan(t, "claude", root, window("five_hour", "5h", tc.used, time.Now().Add(time.Hour)))
		kv := overviewKV(t, nil)
		if row, _ := pairOf(kv, "plans"); !strings.Contains(row.Value, "5h "+tc.printed) {
			t.Errorf("%v used: plans = %q, want %q printed", tc.used, row.Value, tc.printed)
		}
		status := overviewPair(t, kv, "status")
		if tc.prefix == "" {
			if strings.HasPrefix(status, "warn") || strings.HasPrefix(status, "fail") || strings.Contains(status, "Claude Code") {
				t.Errorf("%v used: status %q, want no finding", tc.used, status)
			}
			continue
		}
		if !strings.HasPrefix(status, tc.prefix) || !strings.Contains(status, tc.wantInText) {
			t.Errorf("%v used (%s): status %q, want %q naming %q", tc.used, tc.printed, status, tc.prefix, tc.wantInText)
		}
	}
}

func mustOverview(t *testing.T) view.View {
	t.Helper()
	v, err := run(t, "agent.overview", nil)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOverviewHasNoPlansRowWithoutFigures(t *testing.T) {
	planHome(t)
	kv := overviewKV(t, nil)
	if row, ok := pairOf(kv, "plans"); ok {
		t.Errorf("a plans row with no figures: %+v", row)
	}
	if _, ok := kv.Numbers["plan_used"]; ok {
		t.Error("plan_used with no figures")
	}
}

func TestAResetWindowIsNotShownAsFull(t *testing.T) {
	home := planHome(t)
	savePlan(t, "claude", filepath.Join(home, ".claude"), window("five_hour", "5h", 95, time.Now().Add(-time.Hour)))
	kv := overviewKV(t, nil)
	row, _ := pairOf(kv, "plans")
	if !strings.Contains(row.Value, "reset since") || strings.Contains(row.Value, "95") {
		t.Errorf("plans = %q, want the window said to have reset", row.Value)
	}
	if status := overviewPair(t, kv, "status"); strings.Contains(status, "Claude Code") {
		t.Errorf("status %q: a window that reset since is not full", status)
	}
	if _, ok := kv.Numbers["plan_used"]; ok {
		t.Error("plan_used counts a window that reset since")
	}
}

// usagePage is agent.usage's sections by id.
func usagePage(t *testing.T) map[string]view.View {
	t.Helper()
	v, err := run(t, "agent.usage", nil)
	if err != nil {
		t.Fatal(err)
	}
	s, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("agent.usage is %T, want Sections", v)
	}
	out := map[string]view.View{}
	for _, item := range s.Items {
		out[item.ID] = item.View
	}
	return out
}

func TestUsagePageListsEveryWindowWithItsSource(t *testing.T) {
	home := planHome(t)
	twoPlans(t, home)
	savePlan(t, "claude", "/x/.claude-work", window("five_hour", "5h", 30, time.Now().Add(time.Hour)))
	tbl, ok := usagePage(t)["plans"].(view.Table)
	if !ok {
		t.Fatalf("no plans table")
	}
	var names []string
	for _, c := range tbl.Columns {
		names = append(names, c.Name)
	}
	if !slices.Equal(names, []string{"CLI", "Window", "Used", "Resets", "Seen", "From"}) {
		t.Errorf("columns %v", names)
	}
	if tbl.Columns[2].Kind != view.KindUsage || tbl.Columns[4].Kind != view.KindTimestamp {
		t.Errorf("Used is %q and Seen %q", tbl.Columns[2].Kind, tbl.Columns[4].Kind)
	}
	var rows []string
	for i := range tbl.Rows {
		rows = append(rows, cell(t, tbl, i, "CLI")+" "+cell(t, tbl, i, "Window")+" "+cell(t, tbl, i, "Used")+" "+cell(t, tbl, i, "From"))
	}
	want := []string{
		"Claude Code 5h 62% status line", "Claude Code week 18% status line",
		"Claude Code (/x/.claude-work) 5h 30% status line",
		"Codex 5h 9% history", "Codex week 41% history",
	}
	if !slices.Equal(rows, want) {
		t.Errorf("rows\n%q\nwant\n%q", rows, want)
	}
}

func TestUsagePageSaysHowToGetClaudesPlan(t *testing.T) {
	home := planHome(t)
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	page := usagePage(t)
	if tbl := page["plans"].(view.Table); len(tbl.Rows) != 0 || !strings.Contains(tbl.Empty, "rta hook install") {
		t.Errorf("plans: %d rows, empty %q", len(tbl.Rows), tbl.Empty)
	}
	kv, ok := page["without"].(view.KeyValue)
	if !ok {
		t.Fatalf("no section on the CLIs without figures: %v", page)
	}
	note, _ := pairOf(kv, "Claude Code")
	for _, want := range []string{"rta hook install claude", "Pro, Max and Ultra"} {
		if !strings.Contains(note.Value, want) {
			t.Errorf("Claude Code: %q, want %q in it", note.Value, want)
		}
	}
	if _, ok := pairOf(kv, "Codex"); ok {
		t.Error("a CLI that is not on this machine is named")
	}
}

func TestUsagePageSaysAnAPIKeyHasNoPlan(t *testing.T) {
	home := planHome(t)
	savePlan(t, "claude", filepath.Join(home, ".claude"))
	kv, ok := usagePage(t)["without"].(view.KeyValue)
	if !ok {
		t.Fatal("no section on the CLIs without figures")
	}
	if note, _ := pairOf(kv, "Claude Code"); !strings.Contains(note.Value, "Pro, Max and Ultra") {
		t.Errorf("Claude Code: %q", note.Value)
	}
}

func TestUsagePageWithNothingSaysWhatWouldFillIt(t *testing.T) {
	planHome(t)
	page := usagePage(t)
	tbl := page["plans"].(view.Table)
	if len(tbl.Rows) != 0 || !strings.Contains(tbl.Empty, "rta hook install") || !strings.Contains(tbl.Empty, "Codex") {
		t.Errorf("empty plans: %q", tbl.Empty)
	}
	if _, ok := page["without"]; ok {
		t.Error("a without section with no CLI here")
	}
}

func TestUsagePageIsHumanOnly(t *testing.T) {
	c := capability(t, "agent.usage")
	if !c.HumanOnly || c.Safety != plugin.Read || !c.Live || !c.NoPreview || !c.Detailed {
		t.Errorf("agent.usage: human only %v, safety %v, live %v, no preview %v, detailed %v",
			c.HumanOnly, c.Safety, c.Live, c.NoPreview, c.Detailed)
	}
	var names []string
	for _, f := range c.Inputs {
		names = append(names, f.Name)
	}
	if !slices.Equal(names, []string{"since", "cli", "project"}) {
		t.Errorf("inputs %v", names)
	}
}
