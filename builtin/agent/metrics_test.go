package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	presence "github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/internal/usage"
	"github.com/this-is-tobi/rta/pkg/view"
)

// metricsBody renders the exposition. Every test that does reads the CLIs'
// history too, so each isolates the home as well as the data directory
// (planHome): a scrape that read the developer's own transcripts would pass
// or fail by what they happened to have spent.
func metricsBody(t *testing.T) string {
	t.Helper()
	v, err := run(t, "agent.metrics", nil)
	if err != nil {
		t.Fatal(err)
	}
	txt, ok := v.(view.Text)
	if !ok {
		t.Fatalf("want Text, got %s", view.TypeOf(v))
	}
	return txt.Body
}

// **One unescaped quote makes the whole file unparseable, not one series
// wrong.**
//
// An agent name is a word the operator typed and a capability id comes from
// a plugin, so either can carry a quote, a backslash or a newline. A textfile
// collector that cannot parse the file drops all of it, and the dashboard
// goes blank in exactly the way a dashboard goes blank when nothing is
// happening — which is the failure this format is worst at telling you about.
func TestALabelValueCannotBreakTheFile(t *testing.T) {
	planHome(t)
	hostile := `claude" injected="yes`
	if err := agentlog.Append(agentlog.Entry{
		Cap: "sys.cpu", Agent: hostile, Outcome: agentlog.Ran, Auth: agentlog.Open,
	}); err != nil {
		t.Fatal(err)
	}
	body := metricsBody(t)
	if strings.Contains(body, `agent="claude" injected="yes"`) {
		t.Errorf("a quote in an agent name escaped its label:\n%s", body)
	}
	if !strings.Contains(body, `agent="claude\" injected=\"yes"`) {
		t.Errorf("the name is not escaped the way the exposition format requires:\n%s", body)
	}
	// Every line is either a comment or `name{labels} value`. A broken escape
	// shows up here as a line with no value on the end.
	for _, line := range strings.Split(strings.TrimSpace(body), "\n") {
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		if i := strings.LastIndex(line, " "); i < 0 || strings.TrimSpace(line[i+1:]) == "" {
			t.Errorf("line is not a sample: %q", line)
		}
	}
}

// **The total has to survive retention or it is not a counter.**
//
// Counting the retained record alone falls every time a segment is dropped,
// Prometheus reads a fall as a process restart, and the graph loses the gap.
// The ledger already tracks what it retired, so the true total is the sum —
// and the retired count is published beside it so the gap is visible rather
// than merely handled.
func TestTheTotalIncludesWhatRetentionDropped(t *testing.T) {
	planHome(t)
	for range 3 {
		if err := agentlog.Append(agentlog.Entry{
			Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open,
		}); err != nil {
			t.Fatal(err)
		}
	}
	body := metricsBody(t)
	if !strings.Contains(body, "rta_agent_calls_total 3") {
		t.Errorf("total is not the number of calls:\n%s", body)
	}
	if !strings.Contains(body, "# TYPE rta_agent_calls_retired_total counter") {
		t.Errorf("nothing publishes what retention dropped:\n%s", body)
	}

	// The arithmetic on its own, because the case that matters cannot be
	// reached from a small fixture: a record only retires anything after
	// eight megabytes, and until it does, "everything ever" and "everything
	// still here" are the same number and a wrong sum passes.
	if got := callsEver(agentlog.Report{Entries: 12, Retired: 400}); got != 412 {
		t.Errorf("callsEver with 400 retired = %v, want 412 — the counter falls at the next rotation", got)
	}
}

// A family with no series still declares itself. An empty result is a fact —
// "no grants are active" — and a panel that goes blank because a series
// vanished looks identical to one that broke.
func TestAFamilyWithNothingInItStillDeclaresItself(t *testing.T) {
	planHome(t)
	body := metricsBody(t)
	for _, want := range []string{
		"# TYPE rta_grants_active gauge",
		"# TYPE rta_agent_calls_recorded_total counter",
		"# TYPE rta_record_intact gauge",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q from an empty record:\n%s", want, body)
		}
	}
}

// The metric worth alerting on: a record that stops verifying is either a bug
// or somebody editing it, and both are things to hear about in minutes.
func TestABrokenChainIsReportedAsZero(t *testing.T) {
	planHome(t)
	if err := agentlog.Append(agentlog.Entry{
		Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open,
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(metricsBody(t), "rta_record_intact 1") {
		t.Fatal("an untouched record does not verify")
	}
	segs, err := agentlog.Segments()
	if err != nil || len(segs) == 0 {
		t.Fatalf("no segments: %v", err)
	}
	// One character changed in a recorded argument: the quiet single-line edit
	// the chain exists to make visible.
	raw, err := os.ReadFile(segs[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(segs[0], []byte(strings.Replace(string(raw), "sys.cpu", "sys.mem", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(metricsBody(t), "rta_record_intact 0") {
		t.Errorf("an edited record still reports as intact:\n%s", metricsBody(t))
	}
}

// The gauge an alert watches to know whether rta_agent_pending is trustworthy
// right now, the same way rta_record_intact says so for the call counters.
// Before this, consent.Pending()'s error was discarded and a queue rta could
// not read published rta_agent_pending 0 with nothing to tell an alert that
// the number is not "nothing is parked" but "the read failed".
func TestPendingReadableGoesToZeroWhenTheQueueCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("file modes do not deny the owner here")
	}
	planHome(t)
	if !strings.Contains(metricsBody(t), "rta_agent_pending_readable 1") {
		t.Fatalf("an untouched queue does not report readable:\n%s", metricsBody(t))
	}
	if err := os.MkdirAll(consent.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(consent.Dir(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(consent.Dir(), 0o700) })
	if !strings.Contains(metricsBody(t), "rta_agent_pending_readable 0") {
		t.Errorf("an unreadable queue still reports readable:\n%s", metricsBody(t))
	}
}

// A grant bound to a plugin build that no longer answers covers nothing, and
// the gauge of grants in force counted it all the same: a plugin upgrade
// left rta_grants_active where it was while every call those grants were
// issued for was refused. It is judged as grant list judges it
// (Grant.ArtifactNow), through the same registry lookup.
func TestAGrantOnAReplacedPluginIsNotInForce(t *testing.T) {
	roleSetup(t)
	now := time.Now()
	for _, g := range []grant.Grant{
		{Target: "kv.get", Agent: "claude", Issued: now, Expires: now.Add(time.Hour)},
		{Target: "hello.wipe", Agent: "claude", Digest: "5dae737f8845", Issued: now, Expires: now.Add(time.Hour)},
	} {
		if verr := grant.Issue(g, true); verr != nil {
			t.Fatal(verr)
		}
	}
	answering := func(hello string) func(string) (string, bool) {
		return func(ns string) (string, bool) {
			if ns != "hello" {
				return "", true
			}
			return hello, hello != ""
		}
	}
	for _, c := range []struct {
		name, hello string
		counted     bool
	}{
		{"the build it was issued against", "5dae737f8845", true},
		{"a rebuilt plugin", "9f1c2e3d4b5a", false},
		{"a plugin that does not load", "", false},
	} {
		body, err := Exposition(answering(c.hello))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(body, `rta_grants_active{capability="kv.get",agent="claude"} 1`) {
			t.Errorf("with %s the built-in grant is not counted:\n%s", c.name, body)
		}
		if got := strings.Contains(body, `rta_grants_active{capability="hello.wipe",agent="claude"} 1`); got != c.counted {
			t.Errorf("with %s the hello.wipe grant counted = %v, want %v:\n%s", c.name, got, c.counted, body)
		}
	}
	// Reach is what a server lets through, and one that was open through the upgrade has the build
	// before it.
	if err := presence.Start(presence.Record{ID: presence.NewID(), Agent: "claude", Since: now, PID: 4242,
		Plugins: map[string]string{"hello": "5dae737f8845"}}); err != nil {
		t.Fatal(err)
	}
	body, err := Exposition(answering("9f1c2e3d4b5a"))
	if err != nil || !strings.Contains(body, `rta_grants_active{capability="hello.wipe",agent="claude"} 1`) {
		t.Errorf("a grant that an open server honours is not counted: %v\n%s", err, body)
	}
}

// The agent namespace is for the person at the terminal, and the numbers are
// about the caller's own behaviour — so the scrape target is never a tool.
func TestMetricsAreNotServedOverMCP(t *testing.T) {
	if !capability(t, "agent.metrics").HumanOnly {
		t.Fatal("agent.metrics is reachable over MCP")
	}
}

// claudeReply writes one Claude Code reply, with invented values, whose usage
// is exactly usageFields, to the transcript of session in project's directory.
func claudeReply(t *testing.T, home, project, session string, at time.Time, id, model string, usageFields map[string]any) {
	t.Helper()
	appendJSONL(t, filepath.Join(home, ".claude", "projects", "-work-"+project, session+".jsonl"), map[string]any{
		"type": "assistant", "sessionId": session, "cwd": projectIn(t, home, project), "timestamp": stamp(at), "requestId": "req_" + id,
		"message": map[string]any{"id": "msg_" + id, "model": model, "content": []any{}, "usage": usageFields},
	})
}

// seriesValue is the value of the one sample whose name and labels read
// exactly series, in an exposition body.
func seriesValue(t *testing.T, body, series string) (float64, bool) {
	t.Helper()
	for _, line := range strings.Split(body, "\n") {
		if rest, ok := strings.CutPrefix(line, series+" "); ok {
			v, err := strconv.ParseFloat(rest, 64)
			if err != nil {
				t.Fatalf("%q does not end in a number: %v", line, err)
			}
			return v, true
		}
	}
	return 0, false
}

func wantSeries(t *testing.T, body, series string, want float64) {
	t.Helper()
	got, ok := seriesValue(t, body, series)
	if !ok {
		t.Errorf("no %s in:\n%s", series, body)
		return
	}
	if diff := got - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("%s = %v, want %v", series, got, want)
	}
}

// **A kind of token is a label, and what a call was for is not.**
//
// Two sessions in two projects spend on one model, and the scrape adds them
// into one series per kind: a project or a session id in a label is a series
// per working directory, which is the cardinality a metrics store pays for
// and a dashboard of a person's spend never asks for. Reasoning has no series
// either, being a part of output.
func TestMetricsCountTokensByKind(t *testing.T) {
	home := planHome(t)
	at := time.Now().Add(-time.Hour)
	claudeReply(t, home, "app", "s-one", at, "a", "claude-opus-5-5", map[string]any{
		"input_tokens": 1000, "cache_read_input_tokens": 3000, "output_tokens": 200,
		"cache_creation":        map[string]any{"ephemeral_5m_input_tokens": 400, "ephemeral_1h_input_tokens": 50},
		"output_tokens_details": map[string]any{"thinking_tokens": 120},
	})
	claudeReply(t, home, "tool", "s-two", at.Add(10*time.Minute), "b", "claude-opus-5-5", map[string]any{
		"input_tokens": 500, "cache_read_input_tokens": 2000, "output_tokens": 100,
	})

	body := metricsBody(t)
	series := func(kind string) string {
		return `rta_cli_tokens_total{cli="claude",model="claude-opus-5-5",provider="",kind="` + kind + `"}`
	}
	for kind, want := range map[string]float64{
		"input": 1500, "cache_write_5m": 400, "cache_write_1h": 50, "cache_read": 5000, "output": 300,
	} {
		wantSeries(t, body, series(kind), want)
	}
	if strings.Contains(body, `kind="reasoning"`) || strings.Contains(body, "s-one") || strings.Contains(body, "/work/") {
		t.Errorf("reasoning, a session or a project is a label:\n%s", body)
	}
}

// **The dollars are the ones the usage page would show, and only those.**
//
// A call on the person's own key has tokens and no price rta could know, and
// a dollar figure that counted it as free would read as a saving. It is
// counted in tokens and left out of the dollars; the page says the same under
// Spend.
func TestMetricsPriceOnlyWhatHasAPrice(t *testing.T) {
	home := planHome(t)
	now := time.Now()
	claudeSpent(t, home, now.Add(-time.Hour), "a", "claude-opus-5-5", 200_000, 20_000)
	copilotSpent(t, home, now.Add(-time.Hour), "use-1", "mirai/code", 1000, 100, true)
	copilotSpent(t, home, now.Add(-time.Hour), "use-2", "gpt-6.1-sol", 200_000, 20_000, false)

	body := metricsBody(t)
	wantSeries(t, body, `rta_cli_cost_dollars_total{cli="claude",model="claude-opus-5-5"}`, 1.2)
	wantSeries(t, body, `rta_cli_cost_dollars_total{cli="copilot",model="gpt-6.1-sol"}`, 0.6)
	wantSeries(t, body, `rta_cli_tokens_total{cli="copilot",model="mirai/code",provider="own key",kind="input"}`, 1000)
	wantSeries(t, body, `rta_cli_tokens_total{cli="copilot",model="mirai/code",provider="own key",kind="output"}`, 100)
	if strings.Contains(body, `rta_cli_cost_dollars_total{cli="copilot",model="mirai/code"`) {
		t.Errorf("a call with no price has a cost:\n%s", body)
	}
}

// Rows that hold nothing to count — Copilot's credit rows carry credits and
// no tokens, no model — are the plans' and make no series of either kind.
func TestMetricsLeaveOutRowsWithNoTokens(t *testing.T) {
	hour := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	rows := []usage.Row{
		{Hour: hour, Key: usage.Key{CLI: "copilot", Provider: usage.ProviderPlan}, Counts: usage.Counts{NanoAIU: 4e9, Premium: 3}},
		{Hour: hour, Key: usage.Key{CLI: "claude", Model: "claude-opus-5-5"}, Counts: usage.Counts{Calls: 2, Searches: 2}},
	}
	if got := tokenSamples(rows); len(got) != 0 {
		t.Errorf("token series from rows with no tokens: %+v", got)
	}
	got := costSamples(rows, usage.NewPrices(nil))
	if len(got) != 1 || got[0].labels[1].value != "claude-opus-5-5" || got[0].value != 0.02 {
		t.Errorf("cost series %+v, want the two searches of the one model that made them", got)
	}
}

// **A counter never falls because the tally let an old day go.**
//
// The tally keeps hooks.usage_keep of hours and folds what is older into a
// total a day. A sum of what is left would fall every hour the oldest goes,
// and Prometheus reads a counter that falls as a restart: the whole sum would
// be counted as spent again, once an hour.
func TestMetricsDoNotFallWhenTheTallyLetsADayGo(t *testing.T) {
	ty := usage.New()
	start := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	for h := range 48 {
		ty.Add(0, start.Add(time.Duration(h)*time.Hour), usage.Key{CLI: "claude", Model: "claude-opus-5-5", Project: "/p", Session: "s" + strconv.Itoa(h)},
			usage.Counts{Calls: 1, Input: 1000, Read: 4000, Output: 100, Searches: 1})
	}
	ty.Add(0, start, usage.Key{CLI: "copilot", Model: "gpt-6.1-sol", Tier: usage.TierLong}, usage.Counts{Calls: 1, Input: 300_000, Output: 1000})
	prices := usage.NewPrices(nil)
	tokens, cost := tokenSamples(countedRows(ty)), costSamples(countedRows(ty), prices)

	ty.Compact(start.Add(366*24*time.Hour), 30*24*time.Hour, 365*24*time.Hour)
	if left := len(ty.Rows(time.Time{})); left != 24 {
		t.Fatalf("the tally kept %d rows, want the second day's 24", left)
	}
	if got := tokenSamples(countedRows(ty)); !reflect.DeepEqual(got, tokens) {
		t.Errorf("token series after a day went:\n got %+v\nwant %+v", got, tokens)
	}
	if got := costSamples(countedRows(ty), prices); !reflect.DeepEqual(got, cost) {
		t.Errorf("cost series after a day went:\n got %+v\nwant %+v", got, cost)
	}
}

// A sum of many priced hours is written as the dollars it is, not as the
// float a long run of additions leaves behind.
func TestMetricsWriteDollarsWithoutFloatNoise(t *testing.T) {
	start := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	var rows []usage.Row
	for h := range 10 {
		rows = append(rows, usage.Row{
			Hour:   start.Add(time.Duration(h) * time.Hour),
			Key:    usage.Key{CLI: "claude", Model: "claude-opus-5-5"},
			Counts: usage.Counts{Calls: 1, Searches: 1},
		})
	}
	got := costSamples(rows, usage.NewPrices(nil))
	if len(got) != 1 || got[0].value != 0.1 {
		t.Fatalf("cost series %+v, want one series of exactly 0.1", got)
	}
}

// A price a person states is applied to the figure the scrape publishes as
// it is to the page's: one number, wherever it is read.
func TestMetricsPriceWithWhatThePersonStated(t *testing.T) {
	configDir := roleSetup(t)
	t.Setenv("PATH", t.TempDir())
	copilotSpent(t, os.Getenv("HOME"), time.Now().Add(-time.Hour), "use-1", "mirai/code", 1_000_000, 1_000_000, true)
	body := "hooks:\n  prices:\n    mirai/code:\n      input: 1\n      output: 3\n"
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	wantSeries(t, metricsBody(t), `rta_cli_cost_dollars_total{cli="copilot",model="mirai/code"}`, 4)
}

// A plan window is three gauges, because a window is three facts: how much of
// it is used, when it comes back and when anybody last saw the figure — which
// is what lets an alert tell "62% used" from "62% used, as of last Tuesday".
func TestMetricsCarryThePlanWindows(t *testing.T) {
	home := planHome(t)
	resets := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	seen := time.Now().Add(-time.Minute).Truncate(time.Second)
	savePlanSeen(t, "claude", filepath.Join(home, ".claude"), seen, window("five_hour", "5h", 62, resets))

	body := metricsBody(t)
	wantSeries(t, body, `rta_cli_plan_used_ratio{cli="claude",window="5h"}`, 0.62)
	wantSeries(t, body, `rta_cli_plan_resets_timestamp_seconds{cli="claude",window="5h"}`, float64(resets.Unix()))
	wantSeries(t, body, `rta_cli_plan_observed_timestamp_seconds{cli="claude",window="5h"}`, float64(seen.Unix()))
}

// A window that reset since its figure was seen has no used share to publish:
// what is used of it now is not known, and an alert on 0.95 would fire on a
// figure from before the reset until the CLI is next used. When it resets and
// when it was seen still stand.
func TestMetricsDoNotCarryAFigureThatResetSince(t *testing.T) {
	home := planHome(t)
	resets := time.Now().Add(-time.Hour).Truncate(time.Second)
	savePlanSeen(t, "claude", filepath.Join(home, ".claude"), time.Now().Add(-3*time.Hour), window("five_hour", "5h", 95, resets))

	body := metricsBody(t)
	if strings.Contains(body, "rta_cli_plan_used_ratio{") {
		t.Errorf("a used share for a window that reset:\n%s", body)
	}
	wantSeries(t, body, `rta_cli_plan_resets_timestamp_seconds{cli="claude",window="5h"}`, float64(resets.Unix()))
}

// Two Claude Code accounts keep two plans, and a family keyed by CLI and
// window can show one: the account rta reads for the CLI, which is listed
// first. A series twice in one exposition would be a parse error that blanks
// the whole file.
func TestMetricsShowOnePlanPerCLIAndWindow(t *testing.T) {
	home := planHome(t)
	savePlan(t, "claude", filepath.Join(home, ".claude"), window("five_hour", "5h", 62, time.Now().Add(time.Hour)))
	savePlan(t, "claude", "/x/.claude-work", window("five_hour", "5h", 30, time.Now().Add(time.Hour)))

	body := metricsBody(t)
	if n := strings.Count(body, "rta_cli_plan_used_ratio{"); n != 1 {
		t.Errorf("%d used shares for one CLI and window:\n%s", n, body)
	}
	wantSeries(t, body, `rta_cli_plan_used_ratio{cli="claude",window="5h"}`, 0.62)
}

// Copilot's month has a share only against an allowance a person stated:
// without one it is a count of credits the plans section says in words, and
// a ratio made up from it would be the guess a plan's page refuses to make.
func TestMetricsCopilotCreditsHaveARatioOnlyAgainstAnAllowance(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	rows := []usage.Row{{Hour: now.Add(-time.Hour), Key: usage.Key{CLI: "copilot"}, Counts: usage.Counts{NanoAIU: 250e9}}}

	without, _ := creditsRow(theCLI(t, "copilot"), rows, nil, now)
	if used, _, _ := planSamples([]planRow{without}); len(used) != 0 {
		t.Errorf("a ratio with no allowance: %+v", used)
	}
	with, _ := creditsRow(theCLI(t, "copilot"), rows, map[string]config.Allowance{"copilot": {N: 1000, Unit: config.AllowanceCredits}}, now)
	used, resets, _ := planSamples([]planRow{with})
	if len(used) != 1 || used[0].value != 0.25 || used[0].labels[0].value != "copilot" || used[0].labels[1].value != "credits" {
		t.Errorf("used %+v, want a quarter of the credits", used)
	}
	if len(resets) != 1 || resets[0].value != float64(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).Unix()) {
		t.Errorf("resets %+v, want the 1st of next month", resets)
	}
}

// A model id is whatever a CLI wrote, and the families that carry it take the
// escaping the others do: one quote in a transcript must not blank every
// panel.
func TestMetricsEscapeAModelName(t *testing.T) {
	home := planHome(t)
	claudeSpent(t, home, time.Now().Add(-time.Hour), "a", `evil" injected="yes`, 10, 1)
	body := metricsBody(t)
	if strings.Contains(body, `model="evil" injected="yes"`) || !strings.Contains(body, `model="evil\" injected=\"yes"`) {
		t.Errorf("a model id escaped its label:\n%s", body)
	}
}
