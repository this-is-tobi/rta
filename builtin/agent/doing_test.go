package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func toolCall(at time.Time, cli, session, id, tool, kind, subject string) activity.Event {
	return hookEvent(at, cli, session, activity.EventCall, func(e *activity.Event) {
		e.Call, e.Tool, e.Kind, e.Subject = id, tool, kind, subject
	})
}

func toolResult(at time.Time, cli, session, id string) activity.Event {
	return hookEvent(at, cli, session, activity.EventResult, func(e *activity.Event) {
		e.Call, e.Outcome = id, activity.OutcomeOK
	})
}

func startedIn(at time.Time, cli, session, dir string) activity.Event {
	return hookEvent(at, cli, session, activity.EventSessionStart, func(e *activity.Event) { e.Cwd = dir })
}

// The last thing a session's CLI reported is what it is doing: the state first,
// then how long, then what, so that a narrow tile cuts the what.
func TestWhatASessionIsDoingIsTheLastThingItsCLIReported(t *testing.T) {
	now := time.Date(2026, 3, 4, 15, 0, 0, 0, time.Local)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	prompt := hookEvent(ago(90*time.Second), "claude", "s", activity.EventPrompt, nil)
	turnEnd := func(reason string) activity.Event {
		return hookEvent(ago(4*time.Minute), "claude", "s", activity.EventTurnEnd, func(e *activity.Event) { e.Reason = reason })
	}
	call := func(tool, kind, subject string) activity.Event {
		return toolCall(ago(12*time.Second), "claude", "s", "c1", tool, kind, subject)
	}
	for name, tc := range map[string]struct {
		events []activity.Event
		want   string
	}{
		"a call with no result yet":   {[]activity.Event{prompt, call("Bash", activity.KindShell, "go test ./...")}, "running 12s · go test ./..."},
		"a call that ended":           {[]activity.Event{prompt, call("Bash", activity.KindShell, "go test ./..."), toolResult(ago(3*time.Second), "claude", "s", "c1")}, "3s ago · go test ./..."},
		"a file read":                 {[]activity.Event{call("Read", activity.KindRead, "internal/app/run.go")}, "running 12s · read internal/app/run.go"},
		"a file edited":               {[]activity.Event{call("Edit", activity.KindEdit, "a.go")}, "running 12s · edit a.go"},
		"a search":                    {[]activity.Event{call("Grep", activity.KindSearch, "TODO")}, "running 12s · search TODO"},
		"a page fetched":              {[]activity.Event{call("WebFetch", activity.KindWeb, "https://example.com/docs")}, "running 12s · fetch https://example.com/docs"},
		"a server's tool":             {[]activity.Event{call("mcp__rta__sys_cpu", activity.KindMCP, "rta/sys_cpu")}, "running 12s · rta/sys_cpu"},
		"another agent":               {[]activity.Event{call("Task", activity.KindAgent, "Explore: find it")}, "running 12s · subagent Explore: find it"},
		"a tool rta has no kind for":  {[]activity.Event{call("TodoWrite", activity.KindOther, "")}, "running 12s · TodoWrite"},
		"a call that says nothing":    {[]activity.Event{call("", "", "")}, "running 12s"},
		"a read with no path":         {[]activity.Event{call("Read", activity.KindRead, "")}, "running 12s · Read"},
		"a prompt and nothing since":  {[]activity.Event{prompt}, "thinking 2m"},
		"a turn that ended":           {[]activity.Event{prompt, turnEnd("")}, "your turn · finished 4m ago"},
		"a turn the person cut short": {[]activity.Event{prompt, turnEnd(activity.ReasonInterrupt)}, "your turn · stopped 4m ago"},
		"a session just opened":       {[]activity.Event{startedIn(ago(5*time.Second), "claude", "s", "")}, "your turn · started 5s ago"},
		"a subagent at work":          {[]activity.Event{prompt, hookEvent(ago(20*time.Second), "claude", "s", activity.EventSubagentStart, func(e *activity.Event) { e.Agent = "Explore" })}, "running 20s · subagent Explore"},
		"a subagent that ended":       {[]activity.Event{prompt, hookEvent(ago(20*time.Second), "claude", "s", activity.EventSubagentEnd, nil)}, "20s ago · subagent"},
	} {
		sessions := activity.Sessions(tc.events)
		if len(sessions) != 1 {
			t.Fatalf("%s: %d sessions", name, len(sessions))
		}
		got := doingOf(sessions[0], "", false, now)
		if got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
		if kind := theme.ClassifyStatus(got); kind != theme.StatusNeutral {
			t.Errorf("%s: %q is drawn as a verdict (%v), and what an agent is at is none", name, got, kind)
		}
	}
}

// Which CLI is said after the state, so that the state still leads the row.
func TestTheCLIIsNamedAfterTheState(t *testing.T) {
	now := time.Now()
	at := now.Add(-12 * time.Second)
	for want, e := range map[string]activity.Event{
		"running 12s in Codex · go vet":         toolCall(at, "codex", "s", "c", "shell", activity.KindShell, "go vet"),
		"your turn in Codex · finished 12s ago": hookEvent(at, "codex", "s", activity.EventTurnEnd, nil),
		"thinking 12s in Codex":                 hookEvent(at, "codex", "s", activity.EventPrompt, nil),
	} {
		if got := doingOf(activity.Sessions([]activity.Event{e})[0], "Codex", false, now); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// How long an agent has been waiting for the person is what the row is glanced at
// for, and a tile cut it: "your turn · finished 4m ago" is eight cells longer than
// the line has. There the age is beside the state, where a call's is.
func TestATilesRowSaysHowLongBeforeWhatHappened(t *testing.T) {
	now := time.Now()
	at := now.Add(-4 * time.Minute)
	for want, tc := range map[string]struct {
		who string
		e   activity.Event
	}{
		"your turn 4m · finished":          {"", hookEvent(at, "claude", "s", activity.EventTurnEnd, nil)},
		"your turn 4m in Codex · finished": {"Codex", hookEvent(at, "codex", "s", activity.EventTurnEnd, nil)},
		"your turn 4m · started":           {"", startedIn(at, "claude", "s", "")},
		"running 4m · go vet":              {"", toolCall(at, "claude", "s", "c", "Bash", activity.KindShell, "go vet")},
		"thinking 4m":                      {"", hookEvent(at, "claude", "s", activity.EventPrompt, nil)},
	} {
		got := doingOf(activity.Sessions([]activity.Event{tc.e})[0], tc.who, true, now)
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
		if kind := theme.ClassifyStatus(got); kind != theme.StatusNeutral {
			t.Errorf("%q is drawn as a verdict (%v), and what an agent is at is none", got, kind)
		}
	}
}

func TestATileSaysWhatEachLiveSessionIsDoing(t *testing.T) {
	isolate(t)
	at := recent()
	recordActivity(t,
		startedIn(at, "claude", "s1", repoDir(t, "rta")),
		toolCall(at, "claude", "s1", "c1", "Bash", activity.KindShell, "go test ./internal/app"),
		startedIn(at, "claude", "s2", repoDir(t, "homelab")),
		hookEvent(at, "claude", "s2", activity.EventTurnEnd, nil),
		startedIn(at, "claude", "s3", repoDir(t, "website")),
		hookEvent(at, "claude", "s3", activity.EventSessionEnd, nil),
	)
	pairs := pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))
	if got := valueOf(t, pairs, "in your CLIs"); got != "2 live · 3 today · 1 call/h" {
		t.Errorf("in your CLIs = %q", got)
	}
	if got := valueOf(t, pairs, "in rta"); !strings.HasPrefix(got, "running ") || !strings.HasSuffix(got, " · go test ./internal/app") {
		t.Errorf("in rta = %q, want the call it is in", got)
	}
	if got := valueOf(t, pairs, "in homelab"); !strings.HasPrefix(got, "your turn ") || !strings.HasSuffix(got, " · finished") {
		t.Errorf("in homelab = %q, want that its turn is over and since when", got)
	}
	if slices.Contains(keysOf(pairs), "in website") {
		t.Errorf("rows = %v, want none for a session that ended", keysOf(pairs))
	}
	want := []string{"status", "waiting on you", "in your CLIs", "in rta", "in homelab"}
	if got := keysOf(pairs); !slices.Equal(got, want) {
		t.Errorf("rows = %v, want %v: with nothing attached to rta's own server, the rows about it say nothing", got, want)
	}
}

// The rows that say a server has no client and no calls give way only to
// something better to say, and only on a tile.
func TestTheRowsOfAnIdleServerStayWhereTheySaySomething(t *testing.T) {
	isolate(t)
	quiet := []string{"needs grant", "connected now", "last hour", "last call"}
	missing := func(pairs []view.Pair) (out []string) {
		for _, k := range quiet {
			if !slices.Contains(keysOf(pairs), k) {
				out = append(out, k)
			}
		}
		return out
	}
	if got := missing(pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))); got != nil {
		t.Errorf("no session today: the tile leaves out %v, want them on a tile that has nothing else to show", got)
	}
	recordActivity(t, startedIn(recent(), "claude", "s1", repoDir(t, "rta")))
	if got := missing(pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))); !slices.Equal(got, quiet) {
		t.Errorf("a session today: the tile leaves out %v, want %v", got, quiet)
	}
	for name, pairs := range map[string][]view.Pair{
		"CLI": pairsOf(t, overviewOn(t, plugin.SurfaceCLI, nil)), "page": activityOf(t, plugin.SurfaceTUI),
	} {
		if got := valueOf(t, pairs, "connected now"); !strings.Contains(got, "rta mcp install") {
			t.Errorf("%s: connected now = %q, want what attaches a client", name, got)
		}
		for _, key := range []string{"needs your grant", "calls in the last hour"} {
			if got := valueOf(t, pairs, key); got != "0" {
				t.Errorf("%s: %s = %q, want the zero where there is room for it", name, key, got)
			}
		}
	}

	if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
		t.Fatal(err)
	}
	pairs := pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))
	if got := valueOf(t, pairs, "last hour"); got != "1" {
		t.Errorf("last hour = %q after a call", got)
	}
	if got := valueOf(t, pairs, "last call"); !strings.HasSuffix(got, " · sys.cpu ran") {
		t.Errorf("last call = %q after a call", got)
	}

	openSession(t, "claude")
	if got := valueOf(t, pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil)), "connected now"); !strings.HasPrefix(got, "claude (") {
		t.Errorf("connected now = %q with a client attached", got)
	}
}

// A machine whose agents use rta all day has its last calls to show as well, and
// they are the first to give their line up: the sessions at work say more.
func TestTheLastCallsGiveWayToTheLiveSessions(t *testing.T) {
	isolate(t)
	at := recent()
	recordActivity(t,
		startedIn(at, "claude", "s1", repoDir(t, "rta")),
		startedIn(at, "claude", "s2", repoDir(t, "homelab")),
		startedIn(at, "claude", "s3", repoDir(t, "website")),
	)
	claudeSpent(t, os.Getenv("HOME"), at, "a", "claude-opus-5-5", 1000, 0)
	openSession(t, "claude")
	park(t, "kv.get", "db-password")
	if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
		t.Fatal(err)
	}
	want := []string{"status", "waiting on you", "connected now", "in your CLIs", "in rta", "in homelab", "in website", "last hour"}
	if got := keysOf(pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))); !slices.Equal(got, want) {
		t.Errorf("rows = %v, want %v", got, want)
	}
}

// The dashboard says an ok verdict in the tile's head and draws no line for it,
// so the tile has one more fact than an answer whose verdict is a row.
func TestATileHasALineMoreWhileTheVerdictIsOK(t *testing.T) {
	isolate(t)
	at := recent()
	recordActivity(t,
		startedIn(at, "claude", "s1", repoDir(t, "rta")),
		startedIn(at, "claude", "s2", repoDir(t, "homelab")),
		startedIn(at, "claude", "s3", repoDir(t, "website")),
	)
	claudeSpent(t, os.Getenv("HOME"), at, "a", "claude-opus-5-5", 1000, 0)
	openSession(t, "claude")
	if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
		t.Fatal(err)
	}
	want := []string{"status", "waiting on you", "connected now", "in your CLIs", "in rta", "in homelab", "in website", "last hour", "last call"}
	if got := keysOf(pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))); !slices.Equal(got, want) {
		t.Errorf("tile: rows = %v, want %v", got, want)
	}
	if got := pairsOf(t, overviewOn(t, plugin.SurfaceCLI, nil)); len(got) != compactRows {
		t.Errorf("CLI: %d rows, want %d: %v", len(got), compactRows, keysOf(got))
	}
}

// A plan or a cost is something to show too, on a day without a session.
func TestAPlanOrACostTakesTheLinesOfAnIdleServer(t *testing.T) {
	for key, record := range map[string]func(home string){
		"plans": func(home string) {
			savePlan(t, "claude", filepath.Join(home, ".claude"), window("five_hour", "5h", 42, time.Now().Add(time.Hour)))
		},
		"at API price": func(home string) { claudeSpent(t, home, recent(), "a", "claude-opus-5-5", 1000, 0) },
	} {
		record(planHome(t))
		if got, want := keysOf(pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))), []string{"status", "waiting on you", key}; !slices.Equal(got, want) {
			t.Errorf("rows = %v, want %v", got, want)
		}
	}
}

// A command is kept to hundreds of characters, of which a glance needs the start.
func TestALongCommandIsCutInTheAnswerAndWholeOnThePage(t *testing.T) {
	isolate(t)
	at, command := recent(), "go test "+strings.Repeat("./internal/app ", 12)+"-count=1"
	recordActivity(t,
		startedIn(at, "claude", "s1", repoDir(t, "rta")),
		toolCall(at, "claude", "s1", "c1", "Bash", activity.KindShell, command),
	)
	if got := valueOf(t, pairsOf(t, overviewOn(t, plugin.SurfaceCLI, nil)), "in rta"); utf8.RuneCountInString(got) != doingLine || !strings.HasSuffix(got, "…") {
		t.Errorf("in rta = %q, want it cut at %d characters", got, doingLine)
	}
	if got := valueOf(t, activityOf(t, plugin.SurfaceCLI), "in rta"); !strings.HasSuffix(got, command) {
		t.Errorf("page: in rta = %q, want the command whole", got)
	}
}

// A CLI is named on the rows when the live sessions are of more than one, and
// always where there is a page's width to say it in.
func TestTheRowsNameTheCLIWhenThereIsMoreThanOne(t *testing.T) {
	isolate(t)
	at := recent()
	recordActivity(t,
		startedIn(at, "claude", "s1", repoDir(t, "rta")),
		toolCall(at, "claude", "s1", "c1", "Bash", activity.KindShell, "go vet"),
	)
	if got := valueOf(t, pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil)), "in rta"); strings.Contains(got, "Claude") {
		t.Errorf("tile: in rta = %q, naming the one CLI there is", got)
	}
	cli := pairsOf(t, overviewOn(t, plugin.SurfaceCLI, nil))
	if got := valueOf(t, cli, "in rta"); !strings.Contains(got, " in Claude Code · go vet") {
		t.Errorf("CLI: in rta = %q, want the CLI named", got)
	}
	if got := valueOf(t, cli, "in your CLIs"); !strings.HasPrefix(got, "1 Claude Code session today, 1 live · ") {
		t.Errorf("CLI: in your CLIs = %q, want how many are live, which the rows may not all be", got)
	}
	recordActivity(t, startedIn(at, "codex", "s2", repoDir(t, "homelab")))
	if got := valueOf(t, pairsOf(t, overviewOn(t, plugin.SurfaceCLI, nil)), "in your CLIs"); !strings.HasPrefix(got, "2 sessions today, 2 live · ") {
		t.Errorf("CLI: in your CLIs = %q", got)
	}
	pairs := pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))
	for key, name := range map[string]string{"in rta": " in Claude Code", "in homelab": " in Codex"} {
		if got := valueOf(t, pairs, key); !strings.Contains(got, name) {
			t.Errorf("tile: %s = %q, want it to say%s", key, got, name)
		}
	}
}

// Past the room there is, the sessions at work come before those that wait for
// a prompt, and the page has every one of them.
func TestTheSessionsAtWorkComeFirstAndThePageHasThemAll(t *testing.T) {
	isolate(t)
	at := recent()
	var events []activity.Event
	for i := range 5 {
		id, dir := "s"+strconv.Itoa(i), repoDir(t, "p"+strconv.Itoa(i))
		events = append(events, startedIn(at.Add(time.Duration(i)*time.Second), "claude", id, dir))
		if i == 0 {
			events = append(events, toolCall(at.Add(time.Minute), "claude", id, "c", "Bash", activity.KindShell, "make"))
		}
	}
	recordActivity(t, events...)

	var live []string
	for _, k := range keysOf(pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))) {
		if strings.HasPrefix(k, "in p") {
			live = append(live, k)
		}
	}
	if want := []string{"in p0", "in p4", "in p3"}; !slices.Equal(live, want) {
		t.Errorf("tile: %v, want %v: the one at work, then the newest", live, want)
	}

	live = nil
	for _, k := range keysOf(activityOf(t, plugin.SurfaceTUI)) {
		if strings.HasPrefix(k, "in p") {
			live = append(live, k)
		}
	}
	if want := []string{"in p0", "in p4", "in p3", "in p2", "in p1"}; !slices.Equal(live, want) {
		t.Errorf("page: %v, want %v", live, want)
	}
}

// What asks something of a person keeps its rows on a busy tile: the sessions
// take the room that is left.
func TestTheLiveSessionsGiveWayToWhatAsksSomething(t *testing.T) {
	isolate(t)
	at := recent()
	recordActivity(t,
		startedIn(at, "claude", "s1", repoDir(t, "rta")),
		startedIn(at, "claude", "s2", repoDir(t, "homelab")),
		startedIn(at, "claude", "s3", repoDir(t, "website")),
	)
	openSession(t, "claude")
	refuse(t, "kv.get", "core.grant.required", "api/stripe")
	refuse(t, "fs.tree", "core.path.outside")
	pairs := pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))
	if len(pairs) > compactRows {
		t.Errorf("%d rows, past %d: %v", len(pairs), compactRows, keysOf(pairs))
	}
	for _, key := range []string{"waiting on you", "needs grant", "refused", "connected now", "in your CLIs"} {
		if !slices.Contains(keysOf(pairs), key) {
			t.Errorf("rows = %v, want %s among them", keysOf(pairs), key)
		}
	}
}

// The key column is as wide as its longest key, so a project's name gives way
// on a tile, where the values need the room.
func TestALongProjectNameIsCutOnATileAlone(t *testing.T) {
	isolate(t)
	recordActivity(t, startedIn(recent(), "claude", "s1", repoDir(t, "a-very-long-project-name")))
	if keys := keysOf(pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))); !slices.Contains(keys, "in a-very-lon…") {
		t.Errorf("tile: rows = %v", keys)
	}
	if keys := keysOf(pairsOf(t, overviewOn(t, plugin.SurfaceCLI, nil))); !slices.Contains(keys, "in a-very-long-project-name") {
		t.Errorf("CLI: rows = %v", keys)
	}
}

// The record is a file any program run as the person can append to, and a row
// is one line of it whatever that line holds.
func TestARowOnASessionIsOneLine(t *testing.T) {
	now := time.Now()
	at := now.Add(-12 * time.Second)
	for name, e := range map[string]activity.Event{
		"a subject":  toolCall(at, "claude", "s", "c", "Bash", activity.KindShell, "echo a\nstatus  fail"),
		"a tool":     toolCall(at, "claude", "s", "c", "Own\nstatus  fail", activity.KindOther, ""),
		"a subagent": hookEvent(at, "claude", "s", activity.EventSubagentStart, func(e *activity.Event) { e.Agent = "x\nstatus  fail" }),
	} {
		got := doingOf(activity.Sessions([]activity.Event{e})[0], "", false, now)
		if strings.Contains(got, "\n") || !strings.Contains(got, `\nstatus`) {
			t.Errorf("%s: %q, want its line break written out", name, got)
		}
	}
}

// Antigravity and a payload without a directory leave a session with no
// project: its row is still there, under a name that claims none.
func TestASessionWithNoDirectoryStillHasItsRow(t *testing.T) {
	isolate(t)
	recordActivity(t, toolCall(recent(), "claude", "s1", "c", "Bash", activity.KindShell, "make"))
	if got := valueOf(t, pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil)), "one session"); !strings.HasSuffix(got, " · make") {
		t.Errorf("one session = %q", got)
	}
}
