package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/plans"
	"github.com/this-is-tobi/rta/internal/usage"
	"github.com/this-is-tobi/rta/pkg/view"
)

// appendJSONL adds one JSON line to path, making its directory.
func appendJSONL(t *testing.T, path string, v any) {
	t.Helper()
	line, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		t.Fatal(err)
	}
}

func stamp(at time.Time) string { return at.UTC().Format("2006-01-02T15:04:05.000Z") }

// claudeSpent writes one Claude Code reply, with invented values, to a
// transcript under home.
func claudeSpent(t *testing.T, home string, at time.Time, id, model string, in, out int64) {
	t.Helper()
	claudeReplyIn(t, home, "s-claude", at, id, model, map[string]any{"input_tokens": in, "output_tokens": out})
}

// claudeReplyIn writes one reply of a Claude Code session, with the usage
// given as the transcript spells it.
func claudeReplyIn(t *testing.T, home, session string, at time.Time, id, model string, u map[string]any) {
	t.Helper()
	appendJSONL(t, filepath.Join(home, ".claude", "projects", "-work-app", session+".jsonl"), map[string]any{
		"type": "assistant", "sessionId": session, "cwd": projectIn(t, home, "app"), "timestamp": stamp(at), "requestId": "req_" + id,
		"message": map[string]any{"id": "msg_" + id, "model": model, "content": []any{}, "usage": u},
	})
}

// projectIn makes a repository named name under home and answers its path,
// for a transcript's cwd: a project's root is found by looking for .git up
// from the cwd, and a cwd outside the test's own directory would be looked
// for on the machine running the test.
func projectIn(t *testing.T, home, name string) string {
	t.Helper()
	dir := filepath.Join(home, "work", name)
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// copilotSpent writes one Copilot CLI call, on its plan or on an own key.
func copilotSpent(t *testing.T, home string, at time.Time, id, model string, in, out int64, ownKey bool) {
	t.Helper()
	u := map[string]any{"model": model, "inputTokens": in, "cacheReadTokens": 0, "cacheWriteTokens": 0,
		"outputTokens": out, "reasoningTokens": 0, "accounting": map[string]any{"usageId": id}}
	if ownKey {
		u["isByok"] = true
	}
	copilotEvent(t, home, at, "session.usage_record", map[string]any{"usage": u})
}

func copilotEvent(t *testing.T, home string, at time.Time, kind string, data map[string]any) {
	t.Helper()
	appendJSONL(t, filepath.Join(home, ".copilot", "session-state", "s-copilot", "events.jsonl"),
		map[string]any{"type": kind, "data": data, "id": "ev-" + kind + at.String(), "timestamp": stamp(at)})
}

// copilotCreditsIn writes a Copilot CLI session, started in root, that had
// used total credits by at.
func copilotCreditsIn(t *testing.T, home, session, root string, at time.Time, total float64) {
	t.Helper()
	path := filepath.Join(home, ".copilot", "session-state", session, "events.jsonl")
	appendJSONL(t, path, map[string]any{"type": "session.start", "id": session + "-start", "timestamp": stamp(at.Add(-time.Second)),
		"data": map[string]any{"context": map[string]any{"cwd": root, "gitRoot": root}}})
	appendJSONL(t, path, map[string]any{"type": "session.usage_checkpoint", "id": session + "-checkpoint", "timestamp": stamp(at),
		"data": map[string]any{"totalNanoAiu": total * 1e9}})
}

// allowCredits states a Copilot allowance of n credits a month in the
// configuration file roleSetup made.
func allowCredits(t *testing.T, configDir string, n int) {
	t.Helper()
	body := fmt.Sprintf("hooks:\n  plans:\n    copilot: %d credits\n", n)
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func usagePageSections(t *testing.T, values map[string]any) map[string]view.View {
	t.Helper()
	v, err := run(t, "agent.usage", values)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]view.View{}
	for _, s := range v.(view.Sections).Items {
		out[s.ID] = s.View
	}
	return out
}

func spendTitle(t *testing.T, values map[string]any) string {
	t.Helper()
	v, err := run(t, "agent.usage", values)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range v.(view.Sections).Items {
		if s.ID == "spend" {
			return s.Title
		}
	}
	t.Fatal("no spend section")
	return ""
}

// rowWith is the row of tbl whose column col reads text.
func rowWith(t *testing.T, tbl view.Table, col, text string) map[string]string {
	t.Helper()
	at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == col })
	for _, r := range tbl.Rows {
		if at >= 0 && r[at] == text {
			out := map[string]string{}
			for i, c := range tbl.Columns {
				out[c.Name] = r[i]
			}
			return out
		}
	}
	t.Fatalf("no row with %s %q in %v", col, text, tbl.Rows)
	return nil
}

// The page names a project as the session list does, and --project takes that name on both: a
// directory can be called anything, and a line break in its name began a line of the page.
func TestAProjectIsNamedAlikeOnTheUsagePage(t *testing.T) {
	home, at := planHome(t), recent()
	const odd, shown = "evil\nstatus  fail", `"evil\nstatus  fail"`
	appendJSONL(t, filepath.Join(home, ".claude", "projects", "-work-odd", "s1.jsonl"), map[string]any{
		"type": "assistant", "sessionId": "s1", "cwd": projectIn(t, home, odd), "timestamp": stamp(at), "requestId": "req_a",
		"message": map[string]any{"id": "msg_a", "model": "claude-opus-5-5", "content": []any{}, "usage": map[string]any{"input_tokens": 1000}},
	})
	recordActivity(t, hookEvent(at, "claude", "s1", activity.EventSessionStart, func(e *activity.Event) { e.Cwd = filepath.Join(home, "work", odd) }))
	if got := cellOf(t, listSessions(t, nil), 0, "Project"); got != shown {
		t.Fatalf("the list says %q", got)
	}
	tbl, _ := usagePageSections(t, map[string]any{"project": shown, "detail": true})["spend"].(view.Table)
	if len(tbl.Rows) != 1 || cellOf(t, tbl, 0, "Project") != shown {
		t.Errorf("--project %s shows %q", shown, tbl.Rows)
	}
}

func TestUsagePageSpendsByCLIAndModel(t *testing.T) {
	home := planHome(t)
	now := time.Now()
	claudeSpent(t, home, now.Add(-time.Hour), "a", "claude-opus-5-5", 200_000, 20_000)
	copilotSpent(t, home, now.Add(-2*time.Hour), "use-1", "gpt-6.1-sol", 200_000, 20_000, false)

	page := usagePageSections(t, nil)
	tbl := page["spend"].(view.Table)
	claude := rowWith(t, tbl, "Model", "claude-opus-5-5")
	if claude["CLI"] != "Claude Code" || claude["Input"] != "200K" || claude["Output"] != "20K" || claude["Cost"] != "$1.20" {
		t.Errorf("Claude Code's row %v", claude)
	}
	copilot := rowWith(t, tbl, "Model", "gpt-6.1-sol")
	if copilot["CLI"] != "GitHub Copilot CLI" || copilot["Cost"] != "$0.60" {
		t.Errorf("Copilot CLI's row %v", copilot)
	}
	if tbl.Rows[0][1] != "claude-opus-5-5" {
		t.Errorf("rows %v, want the costliest first", tbl.Rows)
	}
	title := spendTitle(t, nil)
	if !strings.Contains(title, "$1.80") || !strings.Contains(title, usage.PricesChecked) {
		t.Errorf("title %q, want the total and the day the prices were checked", title)
	}
}

func TestSpendSaysWhichModelsHaveNoPrice(t *testing.T) {
	home := planHome(t)
	now := time.Now()
	claudeSpent(t, home, now.Add(-time.Hour), "a", "claude-unreleased-9", 1000, 100)
	copilotSpent(t, home, now.Add(-time.Hour), "use-1", "mirai/code", 1000, 100, true)

	tbl := usagePageSections(t, nil)["spend"].(view.Table)
	for model, shown := range map[string]string{"claude-unreleased-9": "claude-unreleased-9", "mirai/code": "mirai/code (own key)"} {
		if row := rowWith(t, tbl, "Model", shown); row["Cost"] != "" {
			t.Errorf("%s costs %q, want nothing", model, row["Cost"])
		}
		var said []string
		for _, w := range tbl.Warnings {
			if strings.Contains(w.Message, model) {
				said = append(said, w.Message)
				if !w.Advisory || !strings.Contains(w.Message, "hooks.prices") {
					t.Errorf("warning %+v", w)
				}
			}
		}
		if len(said) != 1 {
			t.Errorf("%s: %d warnings %q, want one", model, len(said), said)
		}
	}
	if title := spendTitle(t, nil); strings.Contains(title, "$") {
		t.Errorf("title %q counts a model with no price", title)
	}
}

func TestUsageSinceKeepsTheWindow(t *testing.T) {
	home := planHome(t)
	now := time.Now()
	claudeSpent(t, home, now.Add(-49*time.Hour), "old", "claude-opus-5-5", 9_000, 1)
	claudeSpent(t, home, now.Add(-time.Hour), "new", "claude-opus-5-5", 1_000, 1)

	tbl := usagePageSections(t, map[string]any{"since": "1d"})["spend"].(view.Table)
	if row := rowWith(t, tbl, "Model", "claude-opus-5-5"); row["Input"] != "1K" {
		t.Errorf("input %q, want only the reply within the day", row["Input"])
	}
	tbl = usagePageSections(t, map[string]any{"since": "3d"})["spend"].(view.Table)
	if row := rowWith(t, tbl, "Model", "claude-opus-5-5"); row["Input"] != "10K" {
		t.Errorf("input %q over three days, want both replies", row["Input"])
	}
}

// The tally counts by the hour, and a window starts anywhere in one: the hour that holds the
// start is counted whole, and the one that ends as the window starts is not in it. A day starts
// on the hour, so `--since today` held the last hour of yesterday, and Spend said more than the
// overview's today and than the lines of By day.
func TestAnHourThatEndsAsTheWindowStartsIsNotInIt(t *testing.T) {
	midnight := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		since time.Time
		hour  time.Time
		want  bool
	}{
		{"the hour before a day", midnight, midnight.Add(-time.Hour), false},
		{"the first hour of a day", midnight, midnight, true},
		{"the hour a span starts in", midnight.Add(-20 * time.Minute), midnight.Add(-time.Hour), true},
		{"the hour before a span", midnight.Add(20 * time.Minute), midnight.Add(-time.Hour), false},
		{"any hour, with no start", time.Time{}, midnight, true},
	} {
		if got := spentSince(usage.Row{Hour: tc.hour}, tc.since); got != tc.want {
			t.Errorf("%s: counted %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestByDayDrawsALinePerCLI(t *testing.T) {
	home := planHome(t)
	now := time.Now()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	today := midnight.Add(now.Sub(midnight) / 2)
	noon := func(back int) time.Time { return midnight.AddDate(0, 0, -back).Add(12 * time.Hour) }
	claudeSpent(t, home, noon(2), "a", "claude-opus-5-5", 100_000, 0)
	claudeSpent(t, home, noon(1), "b", "claude-opus-5-5", 100_000, 0)
	claudeSpent(t, home, today, "c", "claude-opus-5-5", 100_000, 0)
	copilotSpent(t, home, noon(2), "use-1", "gpt-6.1-sol", 100_000, 0, false)
	copilotSpent(t, home, today, "use-2", "gpt-6.1-sol", 100_000, 0, false)

	since := midnight.AddDate(0, 0, -2).Format("2006-01-02")
	chart, ok := usagePageSections(t, map[string]any{"since": since})["byday"].(view.Chart)
	if !ok {
		t.Fatal("no by-day chart")
	}
	if chart.Kind != view.ChartLine || chart.Unit != "$" || len(chart.Series) != 2 {
		t.Fatalf("chart %+v", chart)
	}
	byName := map[string][]float64{}
	for _, s := range chart.Series {
		byName[s.Name] = s.Points
	}
	if c := byName["Claude Code"]; len(c) != 3 || c[0] <= 0 || c[1] <= 0 || c[2] <= 0 {
		t.Errorf("Claude Code %v, want three days spent", c)
	}
	if c := byName["GitHub Copilot CLI"]; len(c) != 3 || c[0] <= 0 || c[1] != 0 || c[2] <= 0 {
		t.Errorf("GitHub Copilot CLI %v, want the first and the last day", c)
	}
}

// By day draws what the Spend total adds up and nothing more: a model the
// table shows no cost for, because some of its calls have no price, is left out
// of the lines as it is out of "at least $X", or the chart would sum above
// the total beside it.
func TestByDayLeavesOutWhatTheTotalLeavesOut(t *testing.T) {
	one := 1.0
	prices := usage.NewPrices(map[string]config.Price{"mirai/code": {Input: &one}})
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	own := usage.Key{CLI: "copilot", Model: "mirai/code", Provider: usage.ProviderOwnKey}
	rows := []usage.Row{
		{Hour: now.Add(-48 * time.Hour), Key: own, Counts: usage.Counts{Calls: 1, Input: 1_000_000}},
		{Hour: now.Add(-24 * time.Hour), Key: own, Counts: usage.Counts{Calls: 1, Input: 1_000_000, Output: 500}},
		{Hour: now.Add(-24 * time.Hour), Key: usage.Key{CLI: "claude", Model: "claude-opus-5-5"}, Counts: usage.Counts{Calls: 1, Input: 1_000_000}},
	}
	section, ok := byDaySection(spendFigures{prices: prices}, rows, now.Add(-72*time.Hour), false, now, time.UTC)
	if !ok {
		t.Fatal("no chart")
	}
	for _, s := range section.View.(view.Chart).Series {
		if s.Name == labelOf("copilot") {
			t.Errorf("a model whose cost the total leaves out has a line: %v", s.Points)
		}
	}
}

// A line that drops to nothing on the day a new model came out reads as a day
// off, and the table that says the model has no price is a screen above it. So
// the chart says in its own heading what is not in its lines.
func TestByDaySaysWhatIsNotInItsLines(t *testing.T) {
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	call := func(cli, model, provider string) usage.Row {
		return usage.Row{Hour: now.Add(-24 * time.Hour), Key: usage.Key{CLI: cli, Model: model, Provider: provider},
			Counts: usage.Counts{Calls: 1, Input: 1_000_000}}
	}
	priced := call("claude", "claude-opus-5-5", "")
	for _, c := range []struct {
		name string
		rows []usage.Row
		want string
	}{
		{"every model priced", []usage.Row{priced}, "By day — Dec 18 to Dec 21"},
		{"one without a price", []usage.Row{priced, call("claude", "claude-opus-9", "")},
			"By day — Dec 18 to Dec 21, without claude-opus-9, which has no price"},
		{"one, in two CLIs", []usage.Row{priced, call("claude", "claude-opus-9", ""), call("copilot", "claude-opus-9", "")},
			"By day — Dec 18 to Dec 21, without claude-opus-9, which has no price"},
		{"two", []usage.Row{priced, call("claude", "claude-opus-9", ""), call("copilot", "gpt-9", "")},
			"By day — Dec 18 to Dec 21, without 2 models that have no price"},
	} {
		section, ok := byDaySection(spendFigures{}, c.rows, now.Add(-72*time.Hour), false, now, time.UTC)
		if !ok {
			t.Fatalf("%s: no chart", c.name)
		}
		if section.Title != c.want {
			t.Errorf("%s: titled %q, want %q", c.name, section.Title, c.want)
		}
	}
}

// A line a day says nothing of which day without an axis, so the chart names
// each one it plots: the days from the window's start to today, in the time
// zone the days are cut in, whether or not anything was spent on them.
func TestByDayNamesEachDayItPlots(t *testing.T) {
	one := 1.0
	prices := usage.NewPrices(map[string]config.Price{"mirai/code": {Input: &one}})
	own := usage.Key{CLI: "copilot", Model: "mirai/code", Provider: usage.ProviderOwnKey}
	spent := func(at time.Time) usage.Row {
		return usage.Row{Hour: at, Key: own, Counts: usage.Counts{Calls: 1, Input: 1_000_000}}
	}
	for _, c := range []struct {
		name  string
		now   time.Time
		zone  *time.Location
		since time.Time
		rows  []time.Time
		days  []string
		spent []bool
	}{
		{"a day nothing was spent on", time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC), time.UTC,
			time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC),
			[]time.Time{time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC), time.Date(2026, 12, 20, 22, 0, 0, 0, time.UTC)},
			[]string{"Dec 18", "Dec 19", "Dec 20", "Dec 21"}, []bool{true, false, true, false}},
		{"a zone ahead of UTC, where today began", time.Date(2026, 12, 21, 20, 0, 0, 0, time.UTC), time.FixedZone("ahead", 9*3600),
			time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
			[]time.Time{time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC)},
			[]string{"Dec 21", "Dec 22"}, []bool{false, true}},
		{"a window across the new year", time.Date(2027, 1, 2, 8, 0, 0, 0, time.UTC), time.UTC,
			time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC),
			[]time.Time{time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)},
			[]string{"Dec 30", "Dec 31", "Jan 1", "Jan 2"}, []bool{false, true, true, false}},
	} {
		var rows []usage.Row
		for _, at := range c.rows {
			rows = append(rows, spent(at))
		}
		section, ok := byDaySection(spendFigures{prices: prices}, rows, c.since, false, c.now, c.zone)
		if !ok {
			t.Fatalf("%s: no chart", c.name)
		}
		chart := section.View.(view.Chart)
		if !slices.Equal(chart.Labels, c.days) {
			t.Errorf("%s: labels %q, want %q", c.name, chart.Labels, c.days)
		}
		points := chart.Series[0].Points
		if len(points) != len(chart.Labels) {
			t.Fatalf("%s: %d points for %d labels", c.name, len(points), len(chart.Labels))
		}
		for i, want := range c.spent {
			if (points[i] > 0) != want {
				t.Errorf("%s: %s holds %v, spent=%v", c.name, chart.Labels[i], points[i], want)
			}
		}
		if want := "By day — " + c.days[0] + " to " + c.days[len(c.days)-1]; section.Title != want {
			t.Errorf("%s: title %q, want %q", c.name, section.Title, want)
		}
	}
}

// theCLI is the CLI of the registry named name.
func theCLI(t *testing.T, name string) hook.CLI {
	t.Helper()
	c, ok := hook.Find(name)
	if !ok {
		t.Fatalf("no CLI %s in the registry", name)
	}
	return c
}

func TestCopilotCreditsResetOnTheFirstInUTC(t *testing.T) {
	credit := func(at time.Time, credits float64) usage.Row {
		return usage.Row{Hour: at.Truncate(time.Hour), Key: usage.Key{CLI: "copilot", Provider: usage.ProviderPlan},
			Counts: usage.Counts{NanoAIU: int64(credits * 1e9)}}
	}
	rows := []usage.Row{
		credit(time.Date(2026, 11, 30, 23, 30, 0, 0, time.UTC), 400),
		credit(time.Date(2026, 12, 1, 0, 30, 0, 0, time.UTC), 250),
	}
	// What another CLI bills in the same units is on another plan.
	other := credit(time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC), 90)
	other.CLI, other.Premium = "codex", 5
	rows = append(rows, other)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	row, ok := creditsRow(theCLI(t, "copilot"), rows, nil, now)
	if !ok || row.Used != nil || !strings.Contains(row.Text, "250 credits") || !strings.Contains(row.Source, "hooks.plans.copilot") {
		t.Errorf("without an allowance: %+v", row)
	}
	row, _ = creditsRow(theCLI(t, "copilot"), rows, map[string]config.Allowance{"copilot": {N: 1000, Unit: config.AllowanceCredits}}, now)
	if row.Used == nil || *row.Used != 25 {
		t.Errorf("used %v of a 1000-credit allowance, want 25%%", row.Used)
	}
	if want := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC); !row.Resets.Equal(want) || row.Window != "credits" {
		t.Errorf("row %+v, want credits resetting %v", row, want)
	}
	row, _ = creditsRow(theCLI(t, "copilot"), []usage.Row{other, {Hour: now.Add(-time.Hour), Key: usage.Key{CLI: "copilot"}, Counts: usage.Counts{Premium: 7}}},
		map[string]config.Allowance{"copilot": {N: 300, Unit: config.AllowanceRequests}}, now)
	if row.Window != "premium requests" || row.Used == nil || fmt.Sprintf("%.2f", *row.Used) != "2.33" {
		t.Errorf("premium requests %+v", row)
	}
}

// Copilot's credits are the account's, whatever project the page is narrowed
// to: one project's share read against the whole allowance would say there
// is room left when there is not.
func TestCreditsHeadroomIsTheAccountsUnderAProjectFilter(t *testing.T) {
	configDir := roleSetup(t)
	t.Setenv("PATH", t.TempDir())
	home := os.Getenv("HOME")
	at := time.Now().Add(-10 * time.Second)
	copilotCreditsIn(t, home, "s-one", "/work/rta", at, 50)
	copilotCreditsIn(t, home, "s-two", "/work/other", at, 750)
	allowCredits(t, configDir, 1000)

	plansTable := usagePageSections(t, map[string]any{"project": "rta"})["plans"].(view.Table)
	if used := rowWith(t, plansTable, "Window", "credits")["Used"]; used != "80%" {
		t.Errorf("credits used %q under --project rta, want the account's 80%%", used)
	}
}

// A tally that read fine and could not be saved says so, not that it was
// counted again: the fix for a full disk is not the fix for a damaged file.
func TestATallyThatCouldNotBeSavedSaysSo(t *testing.T) {
	now := time.Now()
	fig := spendFigures{tally: usage.New(), prices: usage.NewPrices(nil)}
	var said []string
	for _, s := range spendPage(fig, errors.New("no space left on device"), nil, now.Add(-time.Hour), "", false, now) {
		if tbl, ok := s.View.(view.Table); ok {
			for _, w := range tbl.Warnings {
				said = append(said, w.Message)
			}
		}
	}
	all := strings.Join(said, "\n")
	if !strings.Contains(all, "could not be saved") || strings.Contains(all, "counted again") {
		t.Errorf("warnings %q, want the save named and no recount", all)
	}
}

// A history file this account may not read is not counted, and nothing else
// would say so: its calls are simply missing from Spend.
func TestTheUsagePageSaysWhatInTheHistoryCouldNotBeRead(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		n    int
		want string
	}{
		{1, "1 file or directory of the CLIs' history could not be read: what it holds is not counted"},
		{3, "3 files or directories of the CLIs' history could not be read: what they hold is not counted"},
	} {
		fig := spendFigures{tally: usage.New(), prices: usage.NewPrices(nil), progress: usage.Progress{Unreadable: tc.n}}
		var said []view.Error
		for _, s := range spendPage(fig, nil, nil, now.Add(-time.Hour), "", false, now) {
			if tbl, ok := s.View.(view.Table); ok {
				said = append(said, tbl.Warnings...)
			}
		}
		if !slices.ContainsFunc(said, func(w view.Error) bool {
			return w.Code == codeUsageHistory && w.Advisory && w.Message == tc.want
		}) {
			t.Errorf("%d unreadable: warnings %+v, want an advisory %q", tc.n, said, tc.want)
		}
	}
}

// The tally that could not be read is kept aside rather than written over, and
// the page says where, since what only it held can be got out of it by hand.
func TestAnUnreadableTallySaysWhereItWasKept(t *testing.T) {
	now := time.Now()
	fig := spendFigures{tally: usage.New(), prices: usage.NewPrices(nil)}
	err := fmt.Errorf("usage.json: %w", usage.ErrUnreadable)
	var said []string
	for _, s := range spendPage(fig, err, nil, now.Add(-time.Hour), "", false, now) {
		if tbl, ok := s.View.(view.Table); ok {
			for _, w := range tbl.Warnings {
				said = append(said, w.Message)
			}
		}
	}
	all := strings.Join(said, "\n")
	if !strings.Contains(all, "counted again") || !strings.Contains(all, "kept as usage.json.unreadable") {
		t.Errorf("warnings %q, want the recount and where the unreadable one was kept", all)
	}
}

// A Copilot quota refusal stands until a later call on the plan goes
// through: credits bought since or an allowance raised end it before the
// month does, and the credits counted since are the figure again.
func TestACopilotRefusalEndsWithALaterPlanCall(t *testing.T) {
	planHome(t)
	now := time.Now()
	env := hook.HostEnv()
	var root string
	for _, c := range hook.CLIs() {
		if c.Name == "copilot" {
			root = c.HomeIn(env)
		}
	}
	tally := usage.New()
	tally.Refuse(usage.Refusal{CLI: "copilot", Root: root, Window: "quota", At: now.Add(-3 * time.Hour), Resets: now.Add(24 * time.Hour)})
	usedUp := func() bool {
		rows := withTallyRows(nil, spendFigures{tally: tally}, tally.Rows(time.Time{}), "copilot", env, now)
		return slices.ContainsFunc(rows, func(r planRow) bool { return r.Window == "credits" && r.Used != nil && *r.Used == 100 })
	}
	if !usedUp() {
		t.Fatal("a quota refusal alone shows no used-up credits")
	}
	tally.Add(0, now.Add(-time.Hour), usage.Key{CLI: "copilot", Model: "gpt-6.1-sol", Provider: usage.ProviderOwnKey}, usage.Counts{Calls: 1, Input: 10})
	if !usedUp() {
		t.Error("a call on an own key ended a refusal of the plan's credits")
	}
	tally.Add(0, now.Add(-time.Hour), usage.Key{CLI: "copilot", Model: "gpt-6.1-sol", Provider: usage.ProviderPlan}, usage.Counts{Calls: 1, Input: 10})
	if usedUp() {
		t.Error("a later call on the plan went through, and the credits still read used up")
	}
}

// Claude Code goes on through a window that is used up when the plan has extra
// usage, so a call after a refusal says nothing of the window, whatever its
// history says the call was billed to: it stays used up until it resets.
func TestAClaudeRefusalOutlivesALaterCall(t *testing.T) {
	planHome(t)
	now := time.Now()
	env, c := hook.HostEnv(), theCLI(t, "claude")
	for _, provider := range []string{"", usage.ProviderPlan} {
		tally := usage.New()
		tally.Refuse(usage.Refusal{CLI: "claude", Root: c.HomeIn(env), Window: "five_hour",
			At: now.Add(-3 * time.Hour), Resets: now.Add(time.Hour)})
		tally.Add(0, now.Add(-time.Hour), usage.Key{CLI: "claude", Model: "claude-opus-5-5", Provider: provider}, usage.Counts{Calls: 1, Input: 10})
		rows := withTallyRows(nil, spendFigures{tally: tally}, tally.Rows(time.Time{}), "", env, now)
		if !slices.ContainsFunc(rows, func(r planRow) bool {
			return r.CLI == "Claude Code" && r.Window == "5h" && r.Used != nil && *r.Used == 100
		}) {
			t.Errorf("a later call billed to %q ended the refusal: %+v", provider, rows)
		}
	}
}

func TestAClaudeLimitRefusalShowsUntilItsReset(t *testing.T) {
	day := time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local)
	refused := usage.Refusal{CLI: "claude", Root: "/home/x/.claude", Window: "five_hour",
		At: day.Add(14*time.Hour + 2*time.Minute), Resets: day.Add(16*time.Hour + 40*time.Minute)}

	rows := refusalRows([]usage.Refusal{refused}, nil, "/home/x/.claude", "Claude Code", day.Add(15*time.Hour))
	if len(rows) != 1 {
		t.Fatalf("rows %+v", rows)
	}
	r := rows[0]
	if r.Window != "5h" || r.Used == nil || *r.Used != 100 || !r.Resets.Equal(refused.Resets) || r.State != plans.StateCurrent ||
		!strings.Contains(r.Source, "refused a request at 14:02") {
		t.Errorf("at 15:00: %+v", r)
	}
	if r := refusalRows([]usage.Refusal{refused}, nil, "/home/x/.claude", "Claude Code", day.Add(17*time.Hour)); r[0].State != plans.StateResetSince {
		t.Errorf("at 17:00: %+v, want reset since", r[0])
	}
	newer := []plans.Snapshot{{CLI: "claude", Root: "/home/x/.claude", At: day.Add(14*time.Hour + 30*time.Minute)}}
	if r := refusalRows([]usage.Refusal{refused}, newer, "/home/x/.claude", "Claude Code", day.Add(15*time.Hour)); len(r) != 0 {
		t.Errorf("a refusal older than the status line's figures still shows: %+v", r)
	}
}

func TestUsageWithNothingSaysWhatWouldFillIt(t *testing.T) {
	planHome(t)
	page := usagePageSections(t, nil)
	tbl := page["spend"].(view.Table)
	if len(tbl.Rows) != 0 || !strings.Contains(tbl.Empty, "No history from Claude Code, Codex or Copilot CLI") ||
		!strings.Contains(tbl.Empty, "rta hook install antigravity") {
		t.Errorf("empty spend: %q", tbl.Empty)
	}
	if _, ok := page["byday"]; ok {
		t.Error("a by-day chart with nothing priced")
	}
	if _, ok := page["when"]; ok {
		t.Error("a When grid with no calls")
	}
}

func TestSpendUnderDetailSplitsByProjectAndSaysItsPrices(t *testing.T) {
	home := planHome(t)
	claudeSpent(t, home, time.Now().Add(-time.Hour), "a", "claude-opus-5-5", 1000, 10)
	tbl := usagePageSections(t, map[string]any{"detail": true})["spend"].(view.Table)
	row := rowWith(t, tbl, "Model", "claude-opus-5-5")
	if row["Project"] != "app" || !strings.Contains(row["Prices"], "rta's table") || !strings.Contains(row["Prices"], "$4") {
		t.Errorf("detail row %v", row)
	}
}

func TestMoneyAndTokensReadAtAGlance(t *testing.T) {
	for v, want := range map[float64]string{0: "$0.00", 0.004: "<$0.01", 3.2: "$3.20", 99.996: "$100", 180.4: "$180", 1234.5: "$1,235"} {
		if got := dollars(v); got != want {
			t.Errorf("dollars(%v) = %q, want %q", v, got, want)
		}
	}
	for n, want := range map[float64]string{1: "1 credit", 12.54: "12.5 credits", 6049.4: "6,049 credits"} {
		if got := amount(n, "credit"); got != want {
			t.Errorf("amount(%v) = %q, want %q", n, got, want)
		}
	}
	for n, want := range map[int64]string{0: "0", 950: "950", 1_000: "1K", 1_234: "1.2K", 41_000: "41K", 1_200_000: "1.2M", 3_400_000_000: "3.4B"} {
		if got := tokens(n); got != want {
			t.Errorf("tokens(%d) = %q, want %q", n, got, want)
		}
	}
}
