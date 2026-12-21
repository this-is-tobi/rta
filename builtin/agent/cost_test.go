package agent

import (
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/usage"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// spentAt is a tally row of one call that took in tokens fresh.
func spentAt(at time.Time, cli, model, provider string, in int64) usage.Row {
	return usage.Row{Hour: at.UTC().Truncate(time.Hour), Key: usage.Key{CLI: cli, Model: model, Provider: provider},
		Counts: usage.Counts{Calls: 1, Input: in}}
}

// thursday is a fixed afternoon, so that a week starting on Monday holds a
// day before today whatever day the tests run on.
var thursday = time.Date(2026, 12, 24, 15, 0, 0, 0, time.Local)

func TestCostRowSaysTodayAndTheWeek(t *testing.T) {
	monday := time.Date(2026, 12, 21, 10, 0, 0, 0, time.Local)
	rows := []usage.Row{
		spentAt(thursday.Add(-2*time.Hour), "claude", "claude-opus-5-5", usage.ProviderPlan, 1_000_000),
		spentAt(monday, "claude", "claude-opus-5-5", usage.ProviderPlan, 2_000_000),
		spentAt(monday.AddDate(0, 0, 1), "codex", "gpt-6.1-sol", usage.ProviderPlan, 1_000_000),
		spentAt(monday.AddDate(0, 0, -1), "copilot", "gpt-6.1-sol", usage.ProviderPlan, 9_000_000),
	}
	row, today, ok := costRow(false, rows, usage.Prices{}, usage.Progress{}, thursday)
	if !ok || row.Key != "at API price" || row.Figure != "cli_cost_day" || today != 4 {
		t.Fatalf("row %+v, today %v", row, today)
	}
	if want := "today $4.00 · this week $14.00 — Claude Code $12.00 · Codex $2.00"; row.Value != want {
		t.Errorf("value %q, want %q", row.Value, want)
	}
	tile, _, _ := costRow(true, rows, usage.Prices{}, usage.Progress{}, thursday)
	if tile.Value != "today $4.00 · week $14.00" {
		t.Errorf("tile %q", tile.Value)
	}
	counting, _, _ := costRow(true, rows, usage.Prices{}, usage.Progress{Read: 40, Total: 100}, thursday)
	if !strings.HasSuffix(counting.Value, " · counting 40%") || utf8.RuneCountInString(counting.Value) > 42 {
		t.Errorf("tile while counting %q", counting.Value)
	}
}

func TestCostRowSaysOwnKeyOnly(t *testing.T) {
	rows := []usage.Row{spentAt(thursday.Add(-time.Hour), "copilot", "mirai/code", usage.ProviderOwnKey, 1000)}
	row, _, ok := costRow(false, rows, usage.Prices{}, usage.Progress{}, thursday)
	if !ok || row.Value != "own key only — no price set" || row.Figure != "" {
		t.Errorf("row %+v", row)
	}
	if _, _, ok := costRow(false, nil, usage.Prices{}, usage.Progress{}, thursday); ok {
		t.Error("a row with nothing spent this week")
	}
}

func TestOverviewShowsTheCostAtAPIPrice(t *testing.T) {
	home := planHome(t)
	claudeSpent(t, home, recent(), "a", "claude-opus-5-5", 1_000_000, 0)
	kv := overviewOn(t, plugin.SurfaceCLI, nil).(view.KeyValue)
	if v := valueOf(t, kv.Pairs, "at API price"); !strings.HasPrefix(v, "today $4.00 · this week $") {
		t.Errorf("value %q", v)
	}
	if kv.Numbers["cli_cost_day"] != 4 {
		t.Errorf("numbers %v", kv.Numbers)
	}
}

// The cost is the first row to go when the compact answer would pass eight:
// what an agent is refused outranks what the CLIs spent.
func TestTheCostRowGivesWayInACrowdedAnswer(t *testing.T) {
	isolate(t)
	claudeSpent(t, os.Getenv("HOME"), recent(), "a", "claude-opus-5-5", 1000, 0)
	openSession(t, "claude")
	park(t, "kv.get", "db-password")
	refuse(t, "kv.get", "core.grant.required", "api/stripe")
	refuse(t, "fs.tree", "core.path.outside")
	refuse(t, "nosuch.tool", "core.mcp.unknown")
	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI} {
		pairs := pairsOf(t, overviewOn(t, sf, nil))
		if len(pairs) > 8 {
			t.Errorf("%v: %d rows", sf, len(pairs))
		}
		if _, ok := pairOf(view.KeyValue{Pairs: pairs}, "at API price"); ok {
			t.Errorf("%v: the cost row stayed in an answer with no room", sf)
		}
	}
	if _, ok := pairOf(view.KeyValue{Pairs: activityOf(t, plugin.SurfaceCLI)}, "at API price"); !ok {
		t.Error("the detail page lost the cost row too")
	}
}

func TestSessionListShowsEachSessionsCost(t *testing.T) {
	isolate(t)
	home := os.Getenv("HOME")
	at := recent()
	recordActivity(t,
		hookEvent(at, "claude", "aaaa1111-cost", activity.EventSessionStart, nil),
		hookEvent(at, "claude", "bbbb2222-none", activity.EventSessionStart, nil))
	claudeReplyIn(t, home, "aaaa1111-cost", at, "a", "claude-opus-5-5", map[string]any{"input_tokens": 1_000_000})
	table := listSessions(t, nil)
	for _, c := range []struct{ id, want string }{{"aaaa1111", "$4.00"}, {"bbbb2222", "—"}} {
		for i := range table.Rows {
			if strings.HasPrefix(cell(t, table, i, "Session"), c.id) {
				if got := cell(t, table, i, "Cost"); got != c.want {
					t.Errorf("%s costs %q, want %q", c.id, got, c.want)
				}
			}
		}
	}
}

func TestSessionListWithoutHistoryHasNoCostColumn(t *testing.T) {
	isolate(t)
	recordActivity(t, hookEvent(recent(), "claude", "aaaa1111", activity.EventSessionStart, nil))
	for _, c := range listSessions(t, nil).Columns {
		if c.Name == "Cost" {
			t.Fatal("a Cost column with no history to fill it")
		}
	}
}

func TestSessionPageHasAUsageSection(t *testing.T) {
	isolate(t)
	home := os.Getenv("HOME")
	at := recent()
	recordActivity(t, hookEvent(at, "claude", "s1", activity.EventSessionStart, nil))
	claudeReplyIn(t, home, "s1", at, "a", "claude-opus-5-5",
		map[string]any{"input_tokens": 1000, "cache_read_input_tokens": 9000, "output_tokens": 50})
	savePlanSeen(t, "claude", home+"/.claude", at, window("five_hour", "5h", 62, time.Now().Add(time.Hour)))
	page := showSections(t, map[string]any{"session": "s1"})
	kv, ok := page["usage"].(view.KeyValue)
	if !ok {
		t.Fatalf("no usage section in %v", page)
	}
	for key, want := range map[string]string{"cost": "at API list price", "cache hit": "90%", "plan": "5h 62%"} {
		if p, ok := pairOf(kv, key); !ok || !strings.Contains(p.Value, want) {
			t.Errorf("%s: %q, want it to say %q", key, p.Value, want)
		}
	}
	tbl := page["usage-models"].(view.Table)
	if row := rowWith(t, tbl, "Model", "claude-opus-5-5"); row["Cache Read"] != "9K" || row["Input"] != "1K" {
		t.Errorf("model row %v", row)
	}
}

func TestSessionPageWithNothingCountedHasNoUsage(t *testing.T) {
	isolate(t)
	recordActivity(t, hookEvent(recent(), "claude", "s1", activity.EventSessionStart, nil))
	if _, ok := showSections(t, map[string]any{"session": "s1"})["usage"]; ok {
		t.Error("a usage section with nothing counted")
	}
}

func TestSessionCostSaysOwnKey(t *testing.T) {
	rows := []usage.Row{spentAt(thursday, "copilot", "mirai/code", usage.ProviderOwnKey, 1000)}
	rows[0].Session = "c1"
	got := sessionCost(rows, usage.Prices{})
	if cell := costCell(got[[2]string{"copilot", "c1"}]); cell.Text != "own key" {
		t.Errorf("cell %+v", cell)
	}
}
