package agent

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// recordActivity writes what the CLIs' hooks would have, into the data
// directory isolate gave the test.
func recordActivity(t *testing.T, events ...activity.Event) {
	t.Helper()
	for _, e := range events {
		if err := activity.Append(paths.Data(), e); err != nil {
			t.Fatal(err)
		}
	}
}

func hookEvent(at time.Time, cli, session, event string, set func(*activity.Event)) activity.Event {
	e := activity.Event{V: 1, At: at, CLI: cli, Session: session, Event: event}
	if set != nil {
		set(&e)
	}
	return e
}

func hookCall(at time.Time, cli, session, kind, subject string, outcome string, ms int64) activity.Event {
	return hookEvent(at, cli, session, activity.EventResult, func(e *activity.Event) {
		e.Kind, e.Subject, e.Outcome, e.Millis = kind, subject, outcome, ms
	})
}

// repoDir is a directory inside a repository called name.
func repoDir(t *testing.T, name string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "internal", "app")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	return sub
}

// recent is a moment today, a little before now, so that a test run a minute
// after midnight still has its events on the day it reads.
func recent() time.Time {
	now := time.Now()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	if at := now.Add(-2 * time.Minute); at.After(midnight) {
		return at
	}
	return midnight
}

// anHourAgo is a moment an hour before recent, whose next minute is of the same day: a session of a
// few seconds that starts there does not run over midnight, where a page puts the date on each time.
func anHourAgo() time.Time {
	at := recent().Add(-time.Hour)
	if soon := at.Add(time.Minute); !sameDay(at, soon) {
		return soon
	}
	return at
}

func listSessions(t *testing.T, values map[string]any) view.Table {
	t.Helper()
	v, err := run(t, "agent.session.list", values)
	if err != nil {
		t.Fatal(err)
	}
	table, ok := v.(view.Table)
	if !ok {
		t.Fatalf("agent.session.list is %T, want a table", v)
	}
	return table
}

func cellOf(t *testing.T, table view.Table, row int, column string) string {
	t.Helper()
	for i, c := range table.Columns {
		if c.Name == column {
			return table.Rows[row][i]
		}
	}
	t.Fatalf("no column %q in %v", column, table.Columns)
	return ""
}

// twoSessions is a Claude Code session in a repository three hours ago and a
// Copilot CLI one in a plain directory a minute ago.
func twoSessions(t *testing.T) {
	t.Helper()
	now := time.Now()
	rta, homelab := repoDir(t, "rta"), filepath.Join(t.TempDir(), "homelab")
	older, newer := now.Add(-3*time.Hour), now.Add(-time.Minute)
	const claude = "7f3a9c21-aaaa-bbbb"
	recordActivity(t,
		hookEvent(older, "claude", claude, activity.EventSessionStart, func(e *activity.Event) {
			e.Cwd, e.Mode, e.Model = rta, "default", "claude-opus-5-5"
		}),
		hookEvent(older.Add(time.Second), "claude", claude, activity.EventPrompt, func(e *activity.Event) {
			e.Title = "fix the failing hook test"
		}),
		hookCall(older.Add(2*time.Second), "claude", claude, activity.KindShell, "go test ./internal/app/", activity.OutcomeFailed, 4200),
		hookCall(older.Add(3*time.Second), "claude", claude, activity.KindShell, "go test ./internal/app/", activity.OutcomeOK, 3100),
		hookCall(older.Add(4*time.Second), "claude", claude, activity.KindShell, "git status", activity.OutcomeOK, 40),
		hookCall(older.Add(5*time.Second), "claude", claude, activity.KindEdit, "internal/app/hook.go", activity.OutcomeOK, 12),
		hookCall(older.Add(6*time.Second), "claude", claude, activity.KindWeb, "https://pkg.go.dev/os", activity.OutcomeOK, 800),
		hookEvent(newer, "copilot", "c0p1-bbbb", activity.EventResult, func(e *activity.Event) {
			e.Kind, e.Subject, e.Outcome, e.Cwd = activity.KindShell, "ls -la", activity.OutcomeOK, homelab
		}),
		hookEvent(newer.Add(time.Second), "copilot", "c0p1-bbbb", activity.EventResult, func(e *activity.Event) {
			e.Kind, e.Subject, e.Outcome, e.Cwd = activity.KindShell, "kubectl get pods", activity.OutcomeOK, homelab
		}),
	)
}

func TestSessionListShowsNewestFirst(t *testing.T) {
	isolate(t)
	twoSessions(t)
	table := listSessions(t, nil)
	var names []string
	for _, c := range table.Columns {
		names = append(names, c.Name)
	}
	if got := strings.Join(names, ","); got != "Session,Started,CLI,Project,Turns,Calls,Failed,Did,Mode,Touched,Last" {
		t.Fatalf("columns = %s", got)
	}
	if len(table.Rows) != 2 {
		t.Fatalf("%d rows, want 2: %v", len(table.Rows), table.Rows)
	}
	for column, want := range map[string]string{
		"CLI": "Copilot CLI", "Project": "homelab", "Calls": "2", "Mode": "", "Touched": "", "Last": "live",
	} {
		if got := cellOf(t, table, 0, column); got != want {
			t.Errorf("the newest session's %s = %q, want %q", column, got, want)
		}
	}
	for column, want := range map[string]string{
		"Session": "7f3a9c21", "CLI": "Claude Code", "Project": "rta", "Turns": "1", "Calls": "5",
		"Failed": "1", "Did": "3 shell · 1 edit · 1 web", "Mode": "default", "Touched": "untrusted", "Last": "3h ago",
	} {
		if got := cellOf(t, table, 1, column); got != want {
			t.Errorf("the older session's %s = %q, want %q", column, got, want)
		}
	}
}

// Ten columns did not fit a terminal of a hundred and ten, and the list drew
// each session as a card of ten lines. What a list of sessions is scanned for
// — which one, which CLI, where, what it did, whether it is still going —
// stays. What another column says too goes first: the calls, which Did says
// by kind, then the turns and the start, which Last stands near. The failures
// outlast them, since no other column says a call failed — a real session at
// a hundred and ten columns showed its three calls beside "2 reads · 1 shell"
// and hid the one that failed.
//
// The mode and what a session touched outlast the failures when they warn of
// a session in the list, and go before them when they do not: a hundred
// columns kept "default" beside every session and hid the "rule of two" of
// the one the list was read for. When both warn, the mode outlasts the mark:
// a mode is what the CLI said, the mark a judgement of what it reported.
// spentInTheFirst writes a reply of twoSessions' Claude Code session to its
// transcript, so the list has a cost to show.
func spentInTheFirst(t *testing.T) {
	t.Helper()
	claudeReplyIn(t, os.Getenv("HOME"), "7f3a9c21-aaaa-bbbb", time.Now().Add(-time.Hour), "a", "claude-opus-5-5",
		map[string]any{"input_tokens": 1000})
}

func TestSessionListGivesUpWhatAnotherColumnSaysFirst(t *testing.T) {
	checksOff := func(t *testing.T) {
		recordActivity(t, hookEvent(recent(), "claude", "checks-off", activity.EventSessionStart, func(e *activity.Event) {
			e.Cwd, e.Mode = repoDir(t, "infra"), "bypassPermissions"
		}))
	}
	ruleOfTwo := func(t *testing.T) { touchedIn(t, "rule-in-order", "rta", recent(), webCall, envCall, pushCall) }
	for _, c := range []struct {
		name     string
		sessions []func(*testing.T)
		detail   bool
		want     []string
	}{
		{"neither warns", []func(*testing.T){twoSessions}, false, []string{"Calls", "Turns", "Started", "Touched", "Mode", "Failed"}},
		{"the rule of two", []func(*testing.T){twoSessions, ruleOfTwo}, false, []string{"Calls", "Turns", "Started", "Mode", "Failed", "Touched"}},
		{"checks off", []func(*testing.T){twoSessions, checksOff}, false, []string{"Calls", "Turns", "Started", "Touched", "Failed", "Mode"}},
		{"both", []func(*testing.T){checksOff, ruleOfTwo}, false, []string{"Calls", "Turns", "Started", "Failed", "Touched", "Mode"}},
		// The directory and the model go with the turns and the start: Last
		// and the session's page say both.
		{"detail", []func(*testing.T){twoSessions}, true,
			[]string{"Calls", "Model", "Directory", "Turns", "Started", "Touched", "Mode", "Failed"}},
		// What a session cost is said nowhere else in a row: it outlasts the
		// columns another says, and a mode or a mark that is not warning, and
		// goes before the failures.
		{"a cost", []func(*testing.T){twoSessions, spentInTheFirst}, false,
			[]string{"Calls", "Turns", "Started", "Touched", "Mode", "Cost", "Failed"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			isolate(t)
			for _, record := range c.sessions {
				record(t)
			}
			table := listSessions(t, map[string]any{"detail": c.detail})
			var order []string
			for _, i := range table.DropOrder() {
				order = append(order, table.Columns[i].Name)
			}
			if !slices.Equal(order, c.want) {
				t.Errorf("the list gives up %v for width, want %v", order, c.want)
			}
		})
	}
}

// Did names a session's three most made kinds of call, and ends in an
// ellipsis when it left one out: a session of four kinds, one call each, read
// "1 edit · 1 mcp · 1 read" and hid the shell command it ran. "· 2 more"
// said it too, and was wide enough to push the column that warns off a
// hundred columns. --detail names them all.
func TestSessionListSaysDidLeftKindsOut(t *testing.T) {
	isolate(t)
	touchedIn(t, "five-kinds", "app", recent(), testCall, pushCall, webCall, envCall,
		[2]string{activity.KindEdit, "main.go"}, [2]string{activity.KindSearch, "TODO"})
	if got, want := cellOf(t, listSessions(t, nil), 0, "Did"), "2 shell · 1 edit · 1 read…"; got != want {
		t.Errorf("Did = %q, want %q", got, want)
	}
	detail := listSessions(t, map[string]any{"detail": true})
	if got, want := cellOf(t, detail, 0, "Did"), "2 shell · 1 edit · 1 read · 1 search · 1 web"; got != want {
		t.Errorf("Did with detail = %q, want %q", got, want)
	}
}

func TestSessionListFiltersByCLIAndProject(t *testing.T) {
	isolate(t)
	twoSessions(t)
	if table := listSessions(t, map[string]any{"cli": "claude"}); len(table.Rows) != 1 || cellOf(t, table, 0, "CLI") != "Claude Code" {
		t.Errorf("cli claude = %v, want the Claude Code session alone", table.Rows)
	}
	if table := listSessions(t, map[string]any{"project": "homelab"}); len(table.Rows) != 1 || cellOf(t, table, 0, "Project") != "homelab" {
		t.Errorf("project homelab = %v, want the homelab session alone", table.Rows)
	}
	if table := listSessions(t, map[string]any{"project": "RTA"}); len(table.Rows) != 1 {
		t.Errorf("project RTA = %v, want the rta session: a name is not told apart by its case", table.Rows)
	}
	_, err := run(t, "agent.session.list", map[string]any{"cli": "nope"})
	if codeOfErr(t, err) != "agent.session.cli" || !strings.Contains(err.(*view.Error).Hint, "claude") {
		t.Errorf("an unknown CLI = %+v, want agent.session.cli whose hint names the ones there are", err)
	}
}

func TestSessionListSaysWhenThereIsNothingYet(t *testing.T) {
	isolate(t)
	table := listSessions(t, nil)
	if len(table.Rows) != 0 || !strings.Contains(table.Empty, "`rta hook install`") {
		t.Errorf("an empty record: rows %v, Empty %q, want none and the command that starts one", table.Rows, table.Empty)
	}
	twoSessions(t)
	table = listSessions(t, map[string]any{"cli": "grok"})
	if len(table.Rows) != 0 || strings.Contains(table.Empty, "hook install") || !strings.Contains(table.Empty, "Grok Build") {
		t.Errorf("a filter matching nothing: Empty %q, want it to say no Grok Build session, not how to install", table.Empty)
	}
}

func TestSessionListEnterOpensTheSession(t *testing.T) {
	isolate(t)
	twoSessions(t)
	var enter *plugin.Action
	for _, a := range capability(t, "agent.session.list").Actions {
		if a.Key == "enter" {
			enter = &a
		}
	}
	if enter == nil || enter.Target != "agent.session.show" || enter.Source != plugin.ActionRow || !enter.Bare {
		t.Fatalf("enter = %+v, want a bare row action opening agent.session.show", enter)
	}
	show := capability(t, "agent.session.show")
	if len(show.Inputs) == 0 || show.Inputs[0].Name != "session" || !show.Inputs[0].Positional {
		t.Fatalf("agent.session.show's first input = %+v, want the positional session the row's column seeds", show.Inputs)
	}
	table := listSessions(t, nil)
	if table.Columns[0].Name != "Session" {
		t.Fatalf("the first column is %q, want Session, which the row seeds the input from", table.Columns[0].Name)
	}
	v, err := run(t, "agent.session.show", map[string]any{"session": table.Rows[1][0]})
	if err != nil {
		t.Fatalf("show of the row's own session %q: %v", table.Rows[1][0], err)
	}
	if _, ok := v.(view.Sections); !ok {
		t.Fatalf("show is %T, want sections", v)
	}
}

func showSections(t *testing.T, values map[string]any) map[string]view.View {
	t.Helper()
	v, err := run(t, "agent.session.show", values)
	if err != nil {
		t.Fatal(err)
	}
	page, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("agent.session.show is %T, want sections", v)
	}
	out := map[string]view.View{}
	for _, s := range page.Items {
		out[s.ID] = s.View
	}
	return out
}

// Codex says that a call ended and not how, so its sessions have no count of
// failures to show, and a 0 would claim that nothing failed.
func TestASessionThatNeverSaysHowACallWentCountsNoFailures(t *testing.T) {
	isolate(t)
	at := recent()
	const codex = "019b2f4e-aaaa"
	recordActivity(t,
		hookEvent(at, "codex", codex, activity.EventCall, func(e *activity.Event) {
			e.Kind, e.Subject, e.Call = activity.KindShell, "npm test", "c1"
		}),
		hookEvent(at.Add(time.Second), "codex", codex, activity.EventResult, func(e *activity.Event) {
			e.Kind, e.Subject, e.Call, e.Outcome = activity.KindShell, "npm test", "c1", activity.OutcomeEnded
		}),
		hookCall(at.Add(2*time.Second), "codex", codex, activity.KindEdit, "src/app.ts", activity.OutcomeEnded, 0),
	)
	table := listSessions(t, nil)
	if got := cellOf(t, table, 0, "Failed"); got != "" {
		t.Errorf("Failed = %q, want nothing", got)
	}
	if got := cellOf(t, table, 0, "CLI"); got != "Codex" {
		t.Errorf("CLI = %q, want Codex", got)
	}
	page := showSections(t, map[string]any{"session": "019b"})
	did, _ := page["did"].(view.KeyValue)
	for _, p := range did.Pairs {
		if p.Key == "calls" && !strings.Contains(p.Value, "2 outcomes not reported") {
			t.Errorf("calls = %q, want it to say that 2 outcomes were not reported", p.Value)
		}
	}
	if _, ok := did.Numbers["failed_calls"]; ok {
		t.Errorf("numbers = %v: a count of failed calls nobody reported", did.Numbers)
	}
}

func TestSessionShowFindsAPrefix(t *testing.T) {
	isolate(t)
	twoSessions(t)
	page := showSections(t, map[string]any{"session": "7f3a"})
	for _, id := range []string{"session", "did", "timeline"} {
		if page[id] == nil {
			t.Errorf("no %q section in %v", id, page)
		}
	}
	did, _ := page["did"].(view.KeyValue)
	got := map[string]string{}
	for _, p := range did.Pairs {
		got[p.Key] = p.Value
	}
	if !strings.Contains(got["calls"], "5") || !strings.Contains(got["calls"], "1 failed") ||
		!strings.Contains(got["edited"], "internal/app/hook.go") || !strings.Contains(got["ran"], "go test (2)") ||
		got["reached"] != "pkg.go.dev" {
		t.Errorf("what it did = %v", got)
	}
	// Left out, it is the latest session.
	if latest := showSections(t, nil); !strings.Contains(latest["session"].(view.Text).Body, "GitHub Copilot CLI") {
		t.Errorf("show with no session = %v, want the latest, Copilot's", latest["session"])
	}
	if _, err := run(t, "agent.session.show", map[string]any{"session": "zzzz"}); codeOfErr(t, err) != "agent.session.not_found" {
		t.Errorf("an id nothing starts with = %v, want agent.session.not_found", err)
	}
}

// A short id is a session id's first eight characters, not its first eight
// bytes: an id that is not ASCII — the CLI's to choose, or anything's that
// writes the record — was cut inside a character, which no session's id
// starts with, so the row's own id did not open it.
func TestSessionListCutsAnIDByCharacters(t *testing.T) {
	isolate(t)
	const id = "aéééé-session-1234"
	recordActivity(t, hookEvent(recent(), "claude", id, activity.EventSessionStart, nil))
	short := cellOf(t, listSessions(t, nil), 0, "Session")
	if short != "aéééé-se" {
		t.Errorf("the short id = %q, want the id's first eight characters", short)
	}
	page := showSections(t, map[string]any{"session": short, "detail": true})
	if body := page["session"].(view.Text).Body; !strings.Contains(body, "session "+id) {
		t.Errorf("the short id opened %q, want the session %s", body, id)
	}
}

func TestSessionShowAmbiguousPrefixNamesTheMatches(t *testing.T) {
	isolate(t)
	at := time.Now().Add(-time.Hour)
	recordActivity(t,
		hookCall(at, "claude", "abcd1111-x", activity.KindShell, "ls", activity.OutcomeOK, 1),
		hookCall(at.Add(time.Second), "copilot", "abcd2222-y", activity.KindShell, "ls", activity.OutcomeOK, 1),
		hookCall(at.Add(2*time.Second), "claude", "abc", activity.KindShell, "pwd", activity.OutcomeOK, 1),
	)
	_, err := run(t, "agent.session.show", map[string]any{"session": "abcd"})
	if codeOfErr(t, err) != "agent.session.ambiguous" || !strings.Contains(err.Error(), "abcd1111") ||
		!strings.Contains(err.Error(), "abcd2222") {
		t.Errorf("an ambiguous prefix = %v, want agent.session.ambiguous naming both", err)
	}
	// An id that is whole is that session, whatever else starts with it.
	if page := showSections(t, map[string]any{"session": "abc"}); page["timeline"] == nil {
		t.Errorf("the exact id abc = %v, want its page", page)
	}
}

func TestSessionShowTimelineUnderTurnTitles(t *testing.T) {
	isolate(t)
	at := time.Now().Add(-time.Hour)
	const id = "t1m3-line"
	recordActivity(t,
		hookEvent(at, "claude", id, activity.EventPrompt, func(e *activity.Event) { e.Title = "fix the failing hook test" }),
		hookCall(at.Add(time.Second), "claude", id, activity.KindShell, "go test ./internal/app/", activity.OutcomeFailed, 4200),
		hookCall(at.Add(2*time.Second), "claude", id, activity.KindRead, "internal/app/hook_test.go", activity.OutcomeOK, 30),
		hookEvent(at.Add(3*time.Second), "claude", id, activity.EventTurnEnd, nil),
		hookEvent(at.Add(4*time.Second), "claude", id, activity.EventPrompt, func(e *activity.Event) { e.Title = "now the docs" }),
		hookCall(at.Add(5*time.Second), "claude", id, activity.KindEdit, "README.md", activity.OutcomeOK, 12),
	)
	timeline, ok := showSections(t, map[string]any{"session": id})["timeline"].(view.Table)
	if !ok {
		t.Fatal("no timeline table")
	}
	if !timeline.Tail || len(timeline.Rows) != 5 || timeline.Total != 5 {
		t.Fatalf("timeline: tail %v, %d rows of %d, want the five entries oldest first (a turn's end is no row)",
			timeline.Tail, len(timeline.Rows), timeline.Total)
	}
	if cellOf(t, timeline, 0, "What") != "prompt" || cellOf(t, timeline, 0, "Subject") != `"fix the failing hook test"` {
		t.Errorf("the first row = %v, want the turn's title", timeline.Rows[0])
	}
	if cellOf(t, timeline, 1, "What") != "shell" || cellOf(t, timeline, 1, "Outcome") != "failed" || cellOf(t, timeline, 1, "Took") != "4.2s" {
		t.Errorf("the failed call = %v", timeline.Rows[1])
	}
	cut, _ := showSections(t, map[string]any{"session": id, "limit": 2})["timeline"].(view.Table)
	if len(cut.Rows) != 2 || cut.Total != 5 || cellOf(t, cut, 1, "Subject") != "README.md" {
		t.Errorf("limit 2: %v of %d, want the latest two of five", cut.Rows, cut.Total)
	}
	// "2 of 5 rows" says neither which were left out nor how to see them.
	if len(cut.Warnings) != 1 || cut.Warnings[0].Code != "agent.session.earlier" || !cut.Warnings[0].Advisory ||
		cut.Warnings[0].Message != "3 earlier events are not shown" || !strings.Contains(cut.Warnings[0].Hint, "5") {
		t.Errorf("limit 2: warnings %+v, want the three earlier events counted and the limit that shows them", cut.Warnings)
	}
	if len(timeline.Warnings) != 0 {
		t.Errorf("the whole timeline: warnings %+v, want none", timeline.Warnings)
	}
}

// A CLI says why a session started and ended in codes of its own: a real
// Claude Code session's timeline ended on "other", and the docs' on
// "prompt_input_exit". The timeline says them in words, a code that says
// nothing as nothing, and a code its CLI's entry has no word for — one a
// later version sends — as it came.
func TestSessionShowSaysWhyASessionStartedAndEndedInWords(t *testing.T) {
	isolate(t)
	at := time.Now().Add(-time.Hour)
	for _, c := range []struct{ cli, id, start, end, wantStart, wantEnd string }{
		{"claude", "w0rd-exit", "startup", "prompt_input_exit", "new", "exited"},
		{"claude", "w0rd-other", "compact", "other", "compacted", ""},
		{"copilot", "w0rd-copilot", "resume", "user_exit", "resumed", "exited"},
		{"claude", "w0rd-later", "teleport", "bypass_permissions_disabled", "teleport", "bypass_permissions_disabled"},
	} {
		recordActivity(t,
			hookEvent(at, c.cli, c.id, activity.EventSessionStart, func(e *activity.Event) { e.Reason = c.start }),
			hookEvent(at.Add(time.Second), c.cli, c.id, activity.EventSessionEnd, func(e *activity.Event) { e.Reason = c.end }),
		)
		timeline, _ := showSections(t, map[string]any{"session": c.id})["timeline"].(view.Table)
		if len(timeline.Rows) != 2 {
			t.Fatalf("%s %s: timeline %v, want its start and its end", c.cli, c.id, timeline.Rows)
		}
		if got := cellOf(t, timeline, 0, "Subject"); got != c.wantStart {
			t.Errorf("%s started %q: the start row says %q, want %q", c.cli, c.start, got, c.wantStart)
		}
		if got := cellOf(t, timeline, 1, "Subject"); got != c.wantEnd {
			t.Errorf("%s ended %q: the end row says %q, want %q", c.cli, c.end, got, c.wantEnd)
		}
	}
}

func TestSessionListSaysHowManyOlderSessionsItLeftOut(t *testing.T) {
	isolate(t)
	twoSessions(t)
	table := listSessions(t, map[string]any{"limit": 1})
	var older *view.Error
	for i, w := range table.Warnings {
		if w.Code == "agent.session.older" {
			older = &table.Warnings[i]
		}
	}
	if len(table.Rows) != 1 || older == nil || !older.Advisory || older.Message != "1 older session is not shown" ||
		!strings.Contains(older.Hint, "2") {
		t.Errorf("limit 1 of two: rows %v, warnings %+v, want the older one counted and the limit that shows it",
			table.Rows, table.Warnings)
	}
}

func TestSessionShowSaysItIsNotASealedRecord(t *testing.T) {
	isolate(t)
	twoSessions(t)
	head, ok := showSections(t, map[string]any{"session": "7f3a"})["session"].(view.Text)
	if !ok {
		t.Fatal("the session section is not a text")
	}
	for _, want := range []string{"Claude Code in rta", "claude-opus-5-5", "mode default",
		"as Claude Code's hooks reported it — not a sealed record"} {
		if !strings.Contains(head.Body, want) {
			t.Errorf("the session = %q, want %q in it", head.Body, want)
		}
	}
}

func TestSessionViewsHonourRetention(t *testing.T) {
	isolate(t)
	config := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(config, []byte("hooks:\n  keep: 2d\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_CONFIG", config)
	now := time.Now()
	recordActivity(t,
		hookCall(now.AddDate(0, 0, -3), "claude", "old-session", activity.KindShell, "ls", activity.OutcomeOK, 1),
		hookCall(now.Add(-time.Hour), "claude", "new-session", activity.KindShell, "ls", activity.OutcomeOK, 1),
	)
	table := listSessions(t, map[string]any{"since": "7d"})
	if len(table.Rows) != 1 || !strings.HasPrefix(cellOf(t, table, 0, "Session"), "new") {
		t.Errorf("rows %v, want the new session alone: hooks.keep is 2d", table.Rows)
	}
	if _, err := run(t, "agent.session.show", map[string]any{"session": "old"}); codeOfErr(t, err) != "agent.session.not_found" {
		t.Errorf("the old session = %v, want not found past what the record keeps", err)
	}
	// Left out, never deleted: a read removes no file.
	if ext, err := activity.Measure(paths.Data()); err != nil || ext.Files != 2 {
		t.Errorf("after reading: %+v %v, want both day files still there", ext, err)
	}
}

func overviewKV(t *testing.T, values map[string]any) view.KeyValue {
	t.Helper()
	v, err := run(t, "agent.overview", values)
	if err != nil {
		t.Fatal(err)
	}
	kv, ok := v.(view.KeyValue)
	if !ok {
		t.Fatalf("overview is %T, want a KeyValue", v)
	}
	return kv
}

func pairOf(kv view.KeyValue, key string) (view.Pair, bool) {
	for _, p := range kv.Pairs {
		if p.Key == key {
			return p, true
		}
	}
	return view.Pair{}, false
}

func TestOverviewInYourCLIsRow(t *testing.T) {
	isolate(t)
	at := recent()
	recordActivity(t,
		hookEvent(at, "claude", "s1", activity.EventSessionStart, func(e *activity.Event) { e.Cwd = repoDir(t, "rta") }),
		hookCall(at, "claude", "s1", activity.KindShell, "go test", activity.OutcomeOK, 10),
		hookCall(at, "claude", "s1", activity.KindRead, "a.go", activity.OutcomeOK, 10),
		hookCall(at, "claude", "s1", activity.KindEdit, "a.go", activity.OutcomeOK, 10),
	)
	kv := overviewKV(t, nil)
	row, ok := pairOf(kv, "in your CLIs")
	if !ok {
		t.Fatalf("no in your CLIs row in %v", kv.Pairs)
	}
	if row.Figure != "cli_calls_hour" || kv.Numbers["cli_calls_hour"] != 3 {
		t.Errorf("figure %q = %v, want cli_calls_hour = 3", row.Figure, kv.Numbers)
	}
	if !strings.Contains(row.Value, "Claude Code") || !strings.Contains(row.Value, "3 calls") {
		t.Errorf("in your CLIs = %q, want the CLI and its calls", row.Value)
	}
	var sessions *plugin.Action
	for _, a := range capability(t, "agent.overview").Actions {
		if a.Key == "s" {
			sessions = &a
		}
	}
	if sessions == nil || sessions.Target != "agent.session.list" || !sessions.Bare {
		t.Errorf("s = %+v, want a bare key to agent.session.list", sessions)
	}
}

func TestOverviewPermissionChecksOffRow(t *testing.T) {
	for cli, named := range map[string]string{"claude": "Claude Code in rta", "codex": "Codex in rta"} {
		isolate(t)
		at := recent()
		recordActivity(t,
			hookEvent(at, cli, "bypassed", activity.EventSessionStart, func(e *activity.Event) {
				e.Cwd, e.Mode = repoDir(t, "rta"), "bypassPermissions"
			}),
			hookEvent(at, cli, "careful", activity.EventSessionStart, func(e *activity.Event) {
				e.Cwd, e.Mode = repoDir(t, "homelab"), "default"
			}),
		)
		kv := overviewKV(t, nil)
		row, ok := pairOf(kv, "permission checks off")
		if !ok || !strings.HasPrefix(row.Value, "warn — 1 session") || !strings.Contains(row.Value, named) ||
			strings.Contains(row.Value, "homelab") {
			t.Errorf("%s: permission checks off = %q (%v), want a warning naming the rta session alone", cli, row.Value, ok)
		}
		if status, _ := pairOf(kv, "status"); !strings.HasPrefix(status.Value, "warn") {
			t.Errorf("%s: status = %q, want warn", cli, status.Value)
		}
	}
}

func TestOverviewSaysNothingWithoutActivity(t *testing.T) {
	isolate(t)
	kv := overviewKV(t, nil)
	for _, key := range []string{"in your CLIs", "rule of two", "permission checks off", "hooks"} {
		if p, ok := pairOf(kv, key); ok {
			t.Errorf("%s = %q on a machine whose CLIs reported nothing, want no row", key, p.Value)
		}
	}
	v, err := run(t, "agent.overview", map[string]any{"detail": true})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range v.(view.Sections).Items {
		if s.ID != "activity" {
			continue
		}
		row, ok := pairOf(s.View.(view.KeyValue), "in your CLIs")
		if !ok || !strings.Contains(row.Value, "`rta hook install`") {
			t.Errorf("detail's in your CLIs = %q (%v), want the command that starts the record", row.Value, ok)
		}
	}
}

func TestOverviewHooksRowSaysWhatToRun(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("PATH", t.TempDir())
	p, err := hook.HostParams(true)
	if err != nil {
		t.Fatal(err)
	}
	// Hooks written by an rta at another path: rta's own files, out of date.
	p.Binary = "/opt/old/bin/rta"
	claude, _ := hook.Find("claude")
	rec := hook.Record{Files: map[string]string{}}
	if _, _, err := hook.Apply(claude, hook.HostEnv(), p, &rec); err != nil {
		t.Fatal(err)
	}
	if err := rec.Save(p.DataDir); err != nil {
		t.Fatal(err)
	}
	row, ok := pairOf(overviewKV(t, nil), "hooks")
	if !ok || !strings.HasPrefix(row.Value, "warn — ") || !strings.Contains(row.Value, "Claude Code") ||
		!strings.Contains(row.Value, "rta hook install claude") {
		t.Errorf("hooks = %q (%v), want a warning that names the CLI and the command", row.Value, ok)
	}
	c := capability(t, "agent.overview")
	tile, err := c.Run(context.Background(), plugin.NewRequest(
		plugin.Resolve(c, plugin.Inputs{Caller: nil}), false, false).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	if row, ok := pairOf(tile.(view.KeyValue), "hooks"); !ok || strings.Contains(row.Value, "rta hook install") {
		t.Errorf("the tile's hooks = %q (%v), want the problem in a word and no command", row.Value, ok)
	}
}

// The verdict names what the first warning row says. The sessions' rows came
// before the hooks' while the hooks were noted first, and a page whose first
// row said a session ran with its checks off was headed "warn — Claude Code's
// hooks are not what rta wrote".
func TestOverviewVerdictNamesTheFirstWarningRow(t *testing.T) {
	isolate(t)
	outdatedHooks(t)
	recordActivity(t, hookEvent(recent(), "claude", "bypassed", activity.EventSessionStart, func(e *activity.Event) {
		e.Cwd, e.Mode = repoDir(t, "rta"), "bypassPermissions"
	}))
	kv := overviewKV(t, nil)
	var keys []string
	for _, pair := range kv.Pairs {
		keys = append(keys, pair.Key)
	}
	if off, hooks := slices.Index(keys, "permission checks off"), slices.Index(keys, "hooks"); off < 0 || hooks < off {
		t.Fatalf("rows %v, want the permission checks off, then the hooks", keys)
	}
	if status, _ := pairOf(kv, "status"); status.Value != "warn — a session ran with its CLI's permission checks off" {
		t.Errorf("status = %q, want what the first warning row says", status.Value)
	}
}

// outdatedHooks installs Claude Code's hooks as an rta at another path wrote
// them, which the overview's hooks row warns are out of date.
func outdatedHooks(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	p, err := hook.HostParams(true)
	if err != nil {
		t.Fatal(err)
	}
	p.Binary = "/opt/old/bin/rta"
	claude, _ := hook.Find("claude")
	rec := hook.Record{Files: map[string]string{}}
	if _, _, err := hook.Apply(claude, hook.HostEnv(), p, &rec); err != nil {
		t.Fatal(err)
	}
	if err := rec.Save(p.DataDir); err != nil {
		t.Fatal(err)
	}
}

// The hooks row does not come from the CLIs' record, and a record that does
// not read leaves it, first, as the verdict.
func TestOverviewKeepsTheHooksRowWhenTheCLIsRecordCannotBeRead(t *testing.T) {
	isolate(t)
	outdatedHooks(t)
	today := filepath.Join(activity.Dir(paths.Data()), time.Now().Format("2006-01-02")+".jsonl")
	if err := os.MkdirAll(today, 0o755); err != nil {
		t.Fatal(err)
	}
	kv := overviewKV(t, nil)
	if row, ok := pairOf(kv, "hooks"); !ok || !strings.HasPrefix(row.Value, "warn — ") {
		t.Errorf("hooks = %q (%v), want the warning, which the record does not give", row.Value, ok)
	}
	if row, _ := pairOf(kv, "in your CLIs"); !strings.HasPrefix(row.Value, "could not be read") {
		t.Errorf("in your CLIs = %q, want the record that could not be read said", row.Value)
	}
	if status, _ := pairOf(kv, "status"); status.Value != "warn — Claude Code's hooks are not what rta wrote" {
		t.Errorf("status = %q, want the hooks, whose row comes first", status.Value)
	}
}

// rta's entries in a hooks file of the person's are theirs to change: the row
// names the file and the install, and never says to delete it, which would
// delete their own hooks with rta's.
func TestOverviewHooksRowNeverSaysToDeleteYourHooksFile(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("PATH", t.TempDir())
	p, err := hook.HostParams(true)
	if err != nil {
		t.Fatal(err)
	}
	// The entries an rta at another path printed, beside a hook of the
	// person's.
	p.Binary = "/opt/old/bin/rta"
	codex, _ := hook.Find("codex")
	files, err := codex.Render(codex, p)
	if err != nil {
		t.Fatal(err)
	}
	theirs := strings.Replace(string(files[0].Content), `"hooks": {`,
		`"hooks": {"PermissionRequest": [{"hooks": [{"type": "command", "command": "python3 policy.py"}]}], `, 1)
	path := filepath.Join(home, ".codex", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(theirs), 0o644); err != nil {
		t.Fatal(err)
	}
	row, ok := pairOf(overviewKV(t, nil), "hooks")
	if !ok || !strings.HasPrefix(row.Value, "warn — ") || !strings.Contains(row.Value, "~/.codex/hooks.json") ||
		!strings.Contains(row.Value, "rta hook install codex") || strings.Contains(row.Value, "delete") {
		t.Errorf("hooks = %q (%v), want a warning naming the file and the install, and no deletion", row.Value, ok)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != theirs {
		t.Errorf("the person's hooks file changed (%v)", err)
	}
}

// Hooks that are what rta wrote, in a CLI used since, that did not report it:
// the page that should show its sessions shows none, and says why to look in
// the CLI — in a word on the tile.
func TestOverviewHooksRowSaysACLIThatRanUnheard(t *testing.T) {
	isolate(t)
	home := os.Getenv("HOME")
	t.Setenv("PATH", t.TempDir())
	p, err := hook.HostParams(true)
	if err != nil {
		t.Fatal(err)
	}
	codex, _ := hook.Find("codex")
	rec := hook.Record{Files: map[string]string{}}
	if _, _, err := hook.Apply(codex, hook.HostEnv(), p, &rec); err != nil {
		t.Fatal(err)
	}
	if err := rec.Save(p.DataDir); err != nil {
		t.Fatal(err)
	}
	installed := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(filepath.Join(home, ".codex", "hooks.json"), installed, installed); err != nil {
		t.Fatal(err)
	}
	session := filepath.Join(home, ".codex/sessions/2026/12/20/rollout-2026-12-20T08-00-00-0b1c.jsonl")
	if err := os.MkdirAll(filepath.Dir(session), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(session, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	used := time.Now().Add(-20 * time.Minute)
	if err := os.Chtimes(session, used, used); err != nil {
		t.Fatal(err)
	}

	kv := overviewKV(t, nil)
	row, ok := pairOf(kv, "hooks")
	if !ok || !strings.HasPrefix(row.Value, "warn — ") || !strings.Contains(row.Value, "Codex was used 20m ago") ||
		!strings.Contains(row.Value, "trust rta's") {
		t.Errorf("hooks = %q (%v), want a warning that Codex ran unheard and where to look", row.Value, ok)
	}
	if status, _ := pairOf(kv, "status"); !strings.Contains(status.Value, "Codex ran") {
		t.Errorf("status = %q, want it to say Codex ran unheard", status.Value)
	}
	c := capability(t, "agent.overview")
	tile, err := c.Run(context.Background(), plugin.NewRequest(
		plugin.Resolve(c, plugin.Inputs{Caller: nil}), false, false).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	if row, ok := pairOf(tile.(view.KeyValue), "hooks"); !ok || row.Value != "warn — Codex not reporting" {
		t.Errorf("the tile's hooks = %q (%v), want the problem in a word", row.Value, ok)
	}

	// Heard since: the hooks run, and there is nothing to say.
	e := activity.Event{V: 1, At: time.Now().Add(-19 * time.Minute), CLI: "codex", Session: "s", Event: activity.EventCall}
	if err := activity.Append(p.DataDir, e); err != nil {
		t.Fatal(err)
	}
	if row, ok := pairOf(overviewKV(t, nil), "hooks"); ok {
		t.Errorf("heard since it was used: hooks = %q, want no row", row.Value)
	}
}

// A session that ran past midnight gives the day of its end as it does its
// start's: the time alone read as the start's own day.
func TestTheHeadDatesAnEndOnAnotherDay(t *testing.T) {
	now := time.Date(2026, 12, 22, 18, 0, 0, 0, time.Local)
	s := activity.Session{CLI: "claude", ID: "h3ad", Ended: true,
		Started: time.Date(2026, 12, 21, 1, 57, 0, 0, time.Local), Last: time.Date(2026, 12, 22, 15, 57, 0, 0, time.Local)}
	if got := sessionHead(s, now, false); !strings.Contains(got, " to Dec 22 15:57 (38h)") {
		t.Errorf("the head is %q, want the day the session ended", got)
	}
	s.Started = time.Date(2026, 12, 22, 9, 5, 0, 0, time.Local)
	if got := sessionHead(s, now, false); !strings.Contains(got, " to 15:57 (") {
		t.Errorf("the head is %q, want the time alone within a day", got)
	}
}

// reported is one call of a session and its result, as a CLI's hooks report them:
// touched is what the hook wrote it touched, and cwd where it ran.
func reported(at time.Time, session, id, kind, subject, touched, cwd string) []activity.Event {
	c := hookEvent(at, "claude", session, activity.EventCall, func(e *activity.Event) {
		e.Kind, e.Subject, e.Touched, e.Call, e.Cwd = kind, subject, touched, id, cwd
	})
	r := c
	r.Event, r.At, r.Outcome = activity.EventResult, at.Add(400*time.Millisecond), activity.OutcomeOK
	return []activity.Event{c, r}
}

// The latest session is read from its first call however long it has run, as it is
// when it is named: a row's number opens the call beside it, and what the session
// touched before last week still counts.
func TestTheLatestSessionIsReadWhole(t *testing.T) {
	isolate(t)
	now, day := time.Now(), 24*time.Hour
	var events []activity.Event
	for n, c := range []struct {
		ago                    time.Duration
		kind, subject, touched string
	}{
		{9 * day, activity.KindWeb, "https://example.com/issues/7", "untrusted"},
		{8 * day, activity.KindRead, ".env", "secret"},
		{20 * time.Minute, activity.KindShell, "git status", "none"},
		{10 * time.Minute, activity.KindShell, "git push", "outbound"},
	} {
		events = append(events, reported(now.Add(-c.ago), "l0ng-run", "t"+strconv.Itoa(n), c.kind, c.subject, c.touched, "")...)
	}
	recordActivity(t, events...)
	for name, values := range map[string]map[string]any{"the latest": nil, "by its id": {"session": "l0ng"}} {
		page := showSections(t, values)
		table := page["timeline"].(view.Table)
		if len(table.Rows) != 4 || cellOf(t, table, 3, "Call") != "4" {
			t.Fatalf("%s: %d rows, the last call %q; want all four", name, len(table.Rows), cellOf(t, table, len(table.Rows)-1, "Call"))
		}
		if got := pairValue(page["rule"], "verdict"); !strings.HasPrefix(got, "warn — 1 call reached outward") {
			t.Errorf("%s: verdict %q, want what it did last week counted", name, got)
		}
	}
	if got := pairValue(callShown(t, "3"), "subject"); got != "git status" {
		t.Errorf("call 3 of the latest session is %q, want the one its page numbers 3", got)
	}
}

// An id made from the clock starts as every other of its minute does, so it is
// shown to the end of its time: the page's own hint has to open its session.
func TestASessionIsShownByAStartOfItsOwn(t *testing.T) {
	isolate(t)
	const one, two = "019b2f4e-7c1a-7d33-9e0f-5a8b6c2d1e40", "019b2f4e-9d02-7b20-8c3d-4e5f6a7b8c9d"
	for id, want := range map[string]string{one: "019b2f4e-7c1a", "7f3a9c21-0b1e-4c7d-9a55-0123456789ab": "7f3a9c21", "019b2f4e-7c1a-7": "019b2f4e", "é2345678901": "é2345678"} {
		if got := short(id); got != want {
			t.Errorf("%s is shown as %q, want %q", id, got, want)
		}
	}
	at := anHourAgo()
	recordActivity(t, slices.Concat(reported(at, one, "t1", activity.KindShell, "echo one", "none", ""),
		reported(at.Add(time.Second), two, "t1", activity.KindShell, "echo two", "none", ""))...)
	names := suggestSessionCalls(t.Context(), plugin.Request{})
	if len(names) != 1 {
		t.Fatalf("suggested %q, want the one call of the latest", names)
	}
	name, _, _ := strings.Cut(names[0], "\t")
	if got := pairValue(callShown(t, name), "subject"); got != "echo two" {
		t.Errorf("%s opens %q, want the call it was offered for", name, got)
	}
}

// A configuration that does not read leaves which rules are on unknown, and a
// session that starts with none of them: the overview says so of the CLIs whose
// hooks carry the rules, and does not call the hooks out of date.
func TestOverviewSaysTheRulesAreNotRead(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("PATH", t.TempDir())
	cfg := filepath.Join(home, "config.yaml")
	t.Setenv("RTA_CONFIG", cfg)
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(cfg, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("hooks:\n  rules:\n    secret: tell\n")
	p, err := hook.HostParams(true)
	if err != nil {
		t.Fatal(err)
	}
	claude, _ := hook.Find("claude")
	rec := hook.Record{Files: map[string]string{}}
	if _, _, err := hook.Apply(claude, hook.HostEnv(), p, &rec); err != nil {
		t.Fatal(err)
	}
	if err := rec.Save(p.DataDir); err != nil {
		t.Fatal(err)
	}
	if row, ok := pairOf(overviewKV(t, nil), "hooks"); ok {
		t.Fatalf("while the configuration reads: %q, want nothing to say", row.Value)
	}
	write("hooks:\n  rules:\n    secret: tell\n  keep: [\n")
	kv := overviewKV(t, nil)
	row, ok := pairOf(kv, "hooks")
	if !ok || !strings.HasPrefix(row.Value, "warn — ") || !strings.Contains(row.Value, "Claude Code") ||
		!strings.Contains(row.Value, "rta config check") || strings.Contains(row.Value, "rta hook install") {
		t.Errorf("hooks = %q (%v), want the rules said not to be read, and no install", row.Value, ok)
	}
	if status, _ := pairOf(kv, "status"); status.Value != "warn — which rules Claude Code's hooks answer with could not be read" {
		t.Errorf("status = %q", status.Value)
	}
	c := capability(t, "agent.overview")
	tile, err := c.Run(context.Background(), plugin.NewRequest(
		plugin.Resolve(c, plugin.Inputs{Caller: nil}), false, false).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	if row, ok := pairOf(tile.(view.KeyValue), "hooks"); !ok || row.Value != "warn — Claude Code rules not read" {
		t.Errorf("the tile's hooks = %q (%v), want the problem in a word", row.Value, ok)
	}
}
