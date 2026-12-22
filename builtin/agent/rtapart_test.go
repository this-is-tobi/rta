package agent

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// mcpCall is a call to an MCP server as a CLI's hooks report it, answered
// after took, or never when took is negative.
func mcpCall(at time.Time, session, id, subject string, took time.Duration) []activity.Event {
	call := hookEvent(at, "claude", session, activity.EventCall, func(e *activity.Event) {
		e.Kind, e.Subject, e.Call, e.Tool = activity.KindMCP, subject, id, "mcp__"+subject
	})
	if took < 0 {
		return []activity.Event{call}
	}
	return []activity.Event{call, hookEvent(at.Add(took), "claude", session, activity.EventResult, func(e *activity.Event) {
		e.Call, e.Outcome = id, activity.OutcomeOK
	})}
}

// row is rta's sealed record of a call, stamped as Append stamps one: in
// UTC, cut to the second.
func row(at time.Time, tool, server string) agentlog.Brief {
	return agentlog.Brief{At: at.UTC().Truncate(time.Second), Cap: tool, Tool: tool, Session: server,
		Client: "claude-code 2.1.345", Outcome: agentlog.Ran, Auth: agentlog.Open}
}

func sessionsOf(events ...[]activity.Event) []activity.Session {
	var all []activity.Event
	for _, e := range events {
		all = append(all, e...)
	}
	return activity.Sessions(all)
}

// matchedAt is the times of the rows a part matched, by the subject of the
// call each was matched to.
func matchedAt(s activity.Session, p rtaPart) map[string]time.Time {
	out := map[string]time.Time{}
	for i, r := range p.Rows {
		out[s.Timeline[i].Subject] = r.At
	}
	return out
}

func TestJoinMatchesACallToItsSealedRow(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 14, 0, 0, 400e6, time.Local)
	sessions := sessionsOf(
		mcpCall(t0, "a", "c1", "rta/kv_get", 1200*time.Millisecond),
		mcpCall(t0.Add(time.Minute), "a", "c2", "rta/sys_cpu", -1),
		mcpCall(t0.Add(2*time.Minute), "a", "c3", "github/list_issues", time.Second),
		mcpCall(t0.Add(3*time.Minute), "a", "c4", "rta/git_status", 300*time.Millisecond),
	)
	rows := []agentlog.Brief{
		row(t0.Add(1200*time.Millisecond), "kv_get", "s1"),
		// Answered half a minute later and never reported back: a call with
		// no result is still a call.
		row(t0.Add(time.Minute+30*time.Second), "sys_cpu", "s1"),
		// Stamped well after git_status's result: somebody else's.
		row(t0.Add(3*time.Minute+10*time.Second), "git_status", "s1"),
	}
	s := sessions[0]
	p := joinLedger(sessions, rows, t0.Add(time.Hour))[0]
	got := matchedAt(s, p)
	if len(got) != 2 || !got["rta/kv_get"].Equal(rows[0].At) || !got["rta/sys_cpu"].Equal(rows[1].At) {
		t.Fatalf("matched %v, want kv_get and sys_cpu to their rows", got)
	}
	if p.Calls != 3 || len(p.Missing) != 1 {
		t.Fatalf("%d calls to rta, %d not in the record; want 3 and 1 (git_status: the github call is another server's)", p.Calls, len(p.Missing))
	}
	if len(p.Servers) != 1 || p.Servers[0].ID != "s1" || p.Servers[0].Client != "claude-code 2.1.345" {
		t.Fatalf("servers %+v, want s1 and what it called itself", p.Servers)
	}
}

// The hook that reports a call runs in the background and can be written
// after rta has already recorded the call: a row stamped a little before the
// call's own time is still its row.
func TestJoinTakesARowStampedBeforeTheHookSpoke(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 14, 0, 0, 900e6, time.Local)
	sessions := sessionsOf(mcpCall(t0, "a", "c1", "rta/kv_get", 50*time.Millisecond))
	p := joinLedger(sessions, []agentlog.Brief{row(t0.Add(-1500*time.Millisecond), "kv_get", "s1")}, t0.Add(time.Hour))[0]
	if len(p.Rows) != 1 || len(p.Missing) != 0 {
		t.Fatalf("part %+v, want the row a second and a half early matched", p)
	}
}

// Two rows that fit a call: the one from the rta server this CLI session has
// already been matched to wins over a nearer one from another server.
func TestJoinPrefersTheServerSessionAlreadyTied(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 14, 0, 0, 0, time.Local)
	sessions := sessionsOf(
		mcpCall(t0, "a", "c1", "rta/kv_get", time.Second),
		mcpCall(t0.Add(time.Minute), "a", "c2", "rta/sys_cpu", 1500*time.Millisecond),
	)
	rows := []agentlog.Brief{
		row(t0.Add(time.Second), "kv_get", "s1"),
		// sys_cpu ended at 14:01:01.5: s2's row, stamped in that second, is
		// the nearer; s1's, a second and a half off, is the session's own.
		row(t0.Add(time.Minute-time.Second), "sys_cpu", "s1"),
		row(t0.Add(time.Minute+time.Second), "sys_cpu", "s2"),
	}
	p := joinLedger(sessions, rows, t0.Add(time.Hour))[0]
	for _, r := range p.Rows {
		if r.Session != "s1" {
			t.Fatalf("matched a row of %s, want every row from s1, the server already tied", r.Session)
		}
	}
	if len(p.Rows) != 2 {
		t.Fatalf("matched %d rows, want 2", len(p.Rows))
	}
}

// rta writes its row before its answer reaches the CLI: a call whose result
// came on the second is as near the row of the second before as the row of
// its own, and takes the earlier.
func TestJoinGivesATieToTheEarlierRow(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 14, 0, 0, 0, time.Local)
	sessions := sessionsOf(mcpCall(t0.Add(-300*time.Millisecond), "a", "c1", "rta/kv_get", 300*time.Millisecond))
	rows := []agentlog.Brief{row(t0.Add(-time.Second), "kv_get", "s1"), row(t0, "kv_get", "s2")}
	p := joinLedger(sessions, rows, t0.Add(time.Hour))[0]
	if len(p.Servers) != 1 || p.Servers[0].ID != "s1" {
		t.Fatalf("servers %+v, want s1's row, written the second before the result came", p.Servers)
	}
}

// Two CLI sessions calling the same tool in the same second take one row
// each, and with one row between them, one of them goes without.
func TestJoinNeverCountsARowTwice(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 14, 0, 0, 0, time.Local)
	sessions := sessionsOf(
		mcpCall(t0, "a", "c1", "rta/kv_get", 200*time.Millisecond),
		mcpCall(t0.Add(100*time.Millisecond), "b", "c1", "rta/kv_get", 200*time.Millisecond),
	)
	both := joinLedger(sessions, []agentlog.Brief{row(t0, "kv_get", "s1"), row(t0, "kv_get", "s2")}, t0.Add(time.Hour))
	if len(both[0].Rows) != 1 || len(both[1].Rows) != 1 {
		t.Fatalf("with two rows: %d and %d matched, want one each", len(both[0].Rows), len(both[1].Rows))
	}
	one := joinLedger(sessions, []agentlog.Brief{row(t0, "kv_get", "s1")}, t0.Add(time.Hour))
	if got := len(one[0].Rows) + len(one[1].Rows); got != 1 || len(one[0].Missing)+len(one[1].Missing) != 1 {
		t.Fatalf("with one row: %d matched, %d and %d unmatched; want the row used once", got, len(one[0].Missing), len(one[1].Missing))
	}
}

// Fifty calls of one tool in ten seconds take fifty rows, one each.
func TestJoinMatchesABurstOneToOne(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 14, 0, 0, 0, time.Local)
	var events [][]activity.Event
	var rows []agentlog.Brief
	for i := 0; i < 50; i++ {
		at := t0.Add(time.Duration(i) * 200 * time.Millisecond)
		events = append(events, mcpCall(at, "a", fmt.Sprintf("c%d", i), "rta/kv_get", 100*time.Millisecond))
		rows = append(rows, row(at.Add(100*time.Millisecond), "kv_get", "s1"))
	}
	p := joinLedger(sessionsOf(events...), rows, t0.Add(time.Hour))[0]
	if len(p.Rows) != 50 || p.Calls != 50 || len(p.Missing) != 0 {
		t.Fatalf("%d matched of %d calls, %d unmatched; want all 50", len(p.Rows), p.Calls, len(p.Missing))
	}
}

// A clock set back writes the record out of the order of its times: a row
// stamped before the one above it is found all the same, and the rows given
// are left in the order they came.
func TestJoinFindsARowWrittenAfterTheClockWentBack(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 14, 0, 0, 0, time.Local)
	sessions := sessionsOf(
		mcpCall(t0, "a", "c1", "rta/kv_get", time.Second),
		mcpCall(t0.Add(time.Minute), "a", "c2", "rta/sys_cpu", time.Second),
	)
	rows := []agentlog.Brief{row(t0.Add(time.Minute+time.Second), "sys_cpu", "s1"), row(t0.Add(time.Second), "kv_get", "s1")}
	p := joinLedger(sessions, rows, t0.Add(time.Hour))[0]
	if len(p.Rows) != 2 || len(p.Missing) != 0 {
		t.Fatalf("%d matched, %d unmatched; want both rows found", len(p.Rows), len(p.Missing))
	}
	if rows[0].Tool != "sys_cpu" {
		t.Fatalf("the rows given were reordered: %+v", rows)
	}
}

// A call nothing came of takes no row of a call that was answered: the row is the
// answered one's, however near the other stands. What is left is a lost result's,
// up to the end of the turn the call was made in.
func TestJoinGivesARowToTheCallThatWasAnswered(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 14, 0, 0, 0, time.Local)
	end := func(after time.Duration, event, reason string) []activity.Event {
		return []activity.Event{hookEvent(t0.Add(after), "claude", "a", event, func(e *activity.Event) { e.Reason = reason })}
	}
	declined := mcpCall(t0, "a", "c1", "rta/kv_get", -1)
	again := mcpCall(t0.Add(time.Minute), "a", "c2", "rta/kv_get", time.Second)
	answer := row(t0.Add(time.Minute+time.Second), "kv_get", "s1")
	late := row(t0.Add(5*time.Minute), "kv_get", "s1")

	p := joinLedger(sessionsOf(declined, again), []agentlog.Brief{answer}, t0.Add(time.Hour))[0]
	if !p.Rows[1].At.Equal(answer.At) || !p.Missing[0] || p.Missing[1] {
		t.Errorf("rows %v, missing %v: want the second call's row its own, and the first with none", p.Rows, p.Missing)
	}
	// Another session's answered call comes before this one's with no result too.
	both := joinLedger(sessionsOf(declined, mcpCall(t0.Add(time.Minute), "b", "c1", "rta/kv_get", time.Second)), []agentlog.Brief{answer}, t0.Add(time.Hour))
	if len(both[0].Rows)+len(both[1].Rows) != 1 || len(both[0].Missing)+len(both[1].Missing) != 1 {
		t.Fatalf("one row for two calls: %+v", both)
	}
	for _, p := range both {
		for i := range p.Rows {
			if p.Missing[i] {
				t.Errorf("a call is in the record and missing from it: %+v", p)
			}
		}
	}
	for name, over := range map[string][]activity.Event{
		"an interrupt":      end(20*time.Second, activity.EventTurnEnd, activity.ReasonInterrupt),
		"its turn's end":    end(20*time.Second, activity.EventTurnEnd, ""),
		"the next prompt":   end(20*time.Second, activity.EventPrompt, ""),
		"the session's end": end(20*time.Second, activity.EventSessionEnd, ""),
	} {
		p := joinLedger(sessionsOf(declined, over), []agentlog.Brief{late}, t0.Add(time.Minute))[0]
		if len(p.Rows) != 0 || !p.Missing[0] {
			t.Errorf("after %s: rows %v, missing %v; want no row from after it, and the call missing at once", name, p.Rows, p.Missing)
		}
	}
	if p := joinLedger(sessionsOf(declined), []agentlog.Brief{late}, t0.Add(time.Hour))[0]; len(p.Rows) != 1 {
		t.Errorf("a turn that goes on: rows %v, want the row of a consent somebody sat on", p.Rows)
	}
	// Two whose results were lost take their rows in the order they were made.
	lost := mcpCall(t0.Add(time.Minute), "a", "c2", "rta/kv_get", -1)
	early := row(t0.Add(10*time.Second), "kv_get", "s1")
	if p := joinLedger(sessionsOf(declined, lost), []agentlog.Brief{early, late}, t0.Add(time.Hour))[0]; !p.Rows[0].At.Equal(early.At) || !p.Rows[1].At.Equal(late.At) {
		t.Errorf("rows %v, want each call's the first after it", p.Rows)
	}
	// Once a session is known by its server, a lost result is not looked for in
	// another's.
	known := mcpCall(t0.Add(-time.Minute), "a", "c0", "rta/sys_cpu", time.Second)
	rows := []agentlog.Brief{row(t0.Add(-59*time.Second), "sys_cpu", "s1"), row(t0.Add(10*time.Second), "kv_get", "s2")}
	if p := joinLedger(sessionsOf(known, declined), rows, t0.Add(time.Hour))[0]; len(p.Rows) != 1 || !p.Missing[1] {
		t.Errorf("rows %v, missing %v: want nothing of the other server's", p.Rows, p.Missing)
	}
}

// rta registered by hand under another name is rta all the same, once one of
// its calls is found in the record: the next one missing from it is said.
func TestJoinLearnsAServerRegisteredUnderAnotherName(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 14, 0, 0, 0, time.Local)
	sessions := sessionsOf(
		mcpCall(t0, "a", "c1", "rta-home/kv_get", time.Second),
		mcpCall(t0.Add(time.Minute), "a", "c2", "rta-home/sys_cpu", time.Second),
	)
	p := joinLedger(sessions, []agentlog.Brief{row(t0.Add(time.Second), "kv_get", "s1")}, t0.Add(time.Hour))[0]
	if p.Calls != 2 || len(p.Missing) != 1 || len(p.Rows) != 1 {
		t.Fatalf("%d calls, %d unmatched, %d matched; want rta-home's two calls counted and sys_cpu missing", p.Calls, len(p.Missing), len(p.Rows))
	}
}

// sealRows appends calls to rta's record at the times they name, as the server
// that answered them would have.
func sealRows(t *testing.T, entries ...agentlog.Entry) {
	t.Helper()
	for _, e := range entries {
		if err := agentlog.Append(e); err != nil {
			t.Fatal(err)
		}
	}
}

// answered is a call as a CLI's hooks report it, and its result, which the
// CLI made outcome of.
func answered(at time.Time, session, id, subject string, took time.Duration, outcome string) []activity.Event {
	events := mcpCall(at, session, id, subject, took)
	events[1].Outcome = outcome
	return events
}

// The page's part of rta's record: how many of the session's calls to rta it
// holds, how rta decided them, the value it handed over, the server that
// answered and what the record here does not hold; and in the timeline, the
// call rta refused, which its CLI saw as an error.
func TestSessionPageSaysRtasPart(t *testing.T) {
	isolate(t)
	at := recent().Truncate(time.Second)
	const id, server, client = "p4rt-rta", "4f9c2a1b", "claude-code 2.1.345"
	sealRows(t,
		agentlog.Entry{At: at.Add(2 * time.Second), Cap: "kv.get", Tool: "kv_get", Session: server, Client: client,
			Outcome: agentlog.Ran, Auth: agentlog.Live, Records: []string{"db/password"}, Revealed: true},
		agentlog.Entry{At: at.Add(4 * time.Second), Cap: "sys.cpu", Tool: "sys_cpu", Session: server, Client: client,
			Outcome: agentlog.Ran, Auth: agentlog.Open},
		agentlog.Entry{At: at.Add(6 * time.Second), Cap: "kv.set", Tool: "kv_set", Session: server, Client: client,
			Outcome: agentlog.Refused, Auth: agentlog.Blocked, Code: "grant.required"},
		agentlog.Entry{At: at.Add(7 * time.Second), Cap: "kv.rm", Tool: "kv_rm", Session: server, Client: client,
			Outcome: agentlog.Refused, Auth: agentlog.Denied},
	)
	var events []activity.Event
	events = append(events, hookEvent(at, "claude", id, activity.EventPrompt, func(e *activity.Event) { e.Title = "rotate the db password" }))
	events = append(events, answered(at.Add(1500*time.Millisecond), id, "c1", "rta/kv_get", 900*time.Millisecond, activity.OutcomeOK)...)
	events = append(events, answered(at.Add(3500*time.Millisecond), id, "c2", "rta/sys_cpu", 700*time.Millisecond, activity.OutcomeOK)...)
	events = append(events, answered(at.Add(5500*time.Millisecond), id, "c3", "rta/kv_set", 600*time.Millisecond, activity.OutcomeFailed)...)
	events = append(events, answered(at.Add(6500*time.Millisecond), id, "c7", "rta/kv_rm", 700*time.Millisecond, activity.OutcomeFailed)...)
	// Answered by a server that keeps its record somewhere else.
	events = append(events, answered(at.Add(8*time.Second), id, "c4", "rta/git_status", 300*time.Millisecond, activity.OutcomeOK)...)
	// Another server's: not rta's part.
	events = append(events, answered(at.Add(9*time.Second), id, "c5", "github/list_issues", 800*time.Millisecond, activity.OutcomeOK)...)
	// Asked a couple of minutes ago and not answered: maybe still waiting on
	// somebody.
	events = append(events, mcpCall(at.Add(10*time.Second), id, "c6", "rta/kv_list", -1)...)
	recordActivity(t, events...)

	page := showSections(t, map[string]any{"session": id})
	part, ok := page["rta"].(view.KeyValue)
	if !ok {
		t.Fatalf("no part of rta's record on the page: %v", page)
	}
	for key, want := range map[string]string{
		"calls to rta":      "6 — 4 in rta's sealed record · 1 not answered yet",
		"decided":           "1 needed no grant · 1 approved by you · 1 declined by you · 1 refused",
		"revealed":          "1 call handed the agent a stored value: kv_get db/password " + at.Add(2*time.Second).Format("15:04"),
		"server":            server + " (" + client + ") — `rta agent log --session " + server + "` lists its calls",
		"not in the record": "1 call — one declined at the CLI's own prompt never reaches rta, and an rta server started with another data directory, or on another machine, keeps its own record",
	} {
		if got := pairValue(part, key); got != want {
			t.Errorf("%s: %q, want %q", key, got, want)
		}
	}
	if n := part.Numbers; n["calls"] != 6 || n["recorded"] != 4 || n["not_recorded"] != 1 || n["revealed"] != 1 {
		t.Errorf("numbers %v, want what the pairs say", n)
	}
	timeline := page["timeline"].(view.Table)
	outcomes := map[string]string{}
	for i := range timeline.Rows {
		outcomes[cellOf(t, timeline, i, "Subject")] = cellOf(t, timeline, i, "Outcome")
	}
	if outcomes["rta/kv_set"] != "refused" || outcomes["rta/kv_rm"] != "declined" || outcomes["rta/kv_get"] != activity.OutcomeOK {
		t.Errorf("timeline outcomes %v, want kv_set refused and kv_rm declined, as rta's record says, and kv_get as its CLI said", outcomes)
	}
}

// The part's lines as a count calls for them: one call, all of them, none;
// the stored values past the third counted; several servers, and the times of
// a session that ran over midnight with their day.
func TestRtasPartSaysWhatItCountsInWords(t *testing.T) {
	at := time.Date(2026, 12, 20, 23, 50, 0, 0, time.Local)
	reveal := func(n int) agentlog.Brief {
		r := row(at.Add(time.Duration(n)*time.Minute), "kv_get", "s1")
		r.Revealed, r.Records, r.Auth = true, []string{fmt.Sprintf("key-%d", n)}, agentlog.Standing
		return r
	}
	for _, c := range []struct {
		name      string
		part      rtaPart
		oneDay    bool
		key, want string
	}{
		{"one call", rtaPart{Calls: 1, Rows: map[int]agentlog.Brief{0: row(at, "kv_get", "s1")}}, true,
			"calls to rta", "1 — in rta's sealed record"},
		{"every call", rtaPart{Calls: 2, Rows: map[int]agentlog.Brief{0: row(at, "kv_get", "s1"), 1: row(at, "kv_get", "s1")}}, true,
			"calls to rta", "2 — all in rta's sealed record"},
		{"none", rtaPart{Calls: 2, Missing: map[int]bool{0: true, 1: true}}, true,
			"calls to rta", "2 — none in rta's sealed record here"},
		{"past the third", rtaPart{Calls: 5, Rows: map[int]agentlog.Brief{4: reveal(4), 0: reveal(0), 2: reveal(2), 1: reveal(1), 3: reveal(3)}}, true,
			"revealed", "5 calls handed the agent stored values: kv_get key-0 23:50 · kv_get key-1 23:51 · kv_get key-2 23:52 · 2 more"},
		{"over midnight", rtaPart{Calls: 1, Rows: map[int]agentlog.Brief{0: reveal(20)}}, false,
			"revealed", "1 call handed the agent a stored value: kv_get key-20 Dec 21 00:10"},
		{"servers", rtaPart{Calls: 2, Servers: []rtaServer{{ID: "4f9c2a1b", Client: "claude-code 2.1.345"}, {ID: "77e0d3c2"}}}, true,
			"servers", "4f9c2a1b (claude-code 2.1.345) · 77e0d3c2 — `rta agent log --session <id>` lists one's calls"},
		{"an authorization the page has no words for", rtaPart{Calls: 2, Rows: map[int]agentlog.Brief{
			0: {At: at, Tool: "kv_get", Outcome: agentlog.Ran, Auth: agentlog.Operator},
			1: {At: at, Tool: "kv_get", Outcome: agentlog.Failed, Auth: agentlog.Standing}}}, true,
			"decided", "1 failed · 1 operator"},
		{"declined", rtaPart{Calls: 1, Rows: map[int]agentlog.Brief{0: {At: at, Tool: "kv_get", Outcome: agentlog.Refused, Auth: agentlog.Denied}}}, true,
			"decided", "1 declined by you"},
	} {
		if got := pairValue(partPairs(plugin.SurfaceCLI, c.part, c.oneDay), c.key); got != c.want {
			t.Errorf("%s: %s %q, want %q", c.name, c.key, got, c.want)
		}
	}
}

// A session that called no MCP server of rta's has no part of its record to
// show, even with rta's record full of somebody else's calls at that moment.
func TestSessionPageHasNoRtaPartWithoutCallsToRta(t *testing.T) {
	isolate(t)
	at := recent().Truncate(time.Second)
	sealRows(t, agentlog.Entry{At: at.Add(time.Second), Cap: "kv.get", Tool: "kv_get", Session: "4f9c2a1b",
		Outcome: agentlog.Ran, Auth: agentlog.Open})
	recordActivity(t, answered(at, "n0-rta", "c1", "github/list_issues", time.Second, activity.OutcomeOK)...)
	recordActivity(t, hookCall(at.Add(2*time.Second), "claude", "n0-rta", activity.KindShell, "make ci", activity.OutcomeOK, 100))
	if part, ok := showSections(t, map[string]any{"session": "n0-rta"})["rta"]; ok {
		t.Fatalf("a part of rta's record for a session that never called rta: %+v", part)
	}
}

// rta's record that does not read is said where its part of the page would
// be, beside the rest of the page; for a session whose calls went to servers
// not named rta it is not, since none of them is known to be rta's without it.
func TestSessionPageSaysRtasRecordCouldNotBeRead(t *testing.T) {
	isolate(t)
	if err := os.Mkdir(agentlog.Path(), 0o700); err != nil {
		t.Fatal(err)
	}
	at := recent().Truncate(time.Second)
	recordActivity(t, answered(at, "unr3ad-a", "c1", "rta/kv_get", time.Second, activity.OutcomeOK)...)
	recordActivity(t, answered(at.Add(time.Second), "unr3ad-b", "c1", "github/list_issues", time.Second, activity.OutcomeOK)...)
	page := showSections(t, map[string]any{"session": "unr3ad-a"})
	if got := pairValue(page["rta"], "calls to rta"); !strings.HasPrefix(got, "could not be read — ") {
		t.Errorf("calls to rta: %q, want the record that could not be read said", got)
	}
	if timeline, ok := page["timeline"].(view.Table); !ok || len(timeline.Rows) != 1 {
		t.Errorf("the timeline beside it: %+v, want the call", page["timeline"])
	}
	// Which server is rta's is learned from the record: one called github may be.
	if got := pairValue(showSections(t, map[string]any{"session": "unr3ad-b"})["rta"], "calls to rta"); !strings.HasPrefix(got, "could not be read — ") {
		t.Errorf("calls to rta: %q for a session that called a server under another name, want the record said unread", got)
	}
}

// A call that has not answered yet may still be running, and its row is
// written when it ends: it is not missing from the record until it could
// have ended.
func TestACallStillRunningIsNotMissingFromTheRecord(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 14, 0, 0, 0, time.Local)
	sessions := sessionsOf(mcpCall(t0, "a", "c1", "rta/kv_get", -1))
	if p := joinLedger(sessions, nil, t0.Add(time.Minute))[0]; p.Calls != 1 || len(p.Missing) != 0 {
		t.Fatalf("a minute in: %d calls, %d unmatched; want it running, not missing", p.Calls, len(p.Missing))
	}
	if p := joinLedger(sessions, nil, t0.Add(time.Hour))[0]; len(p.Missing) != 1 {
		t.Fatalf("an hour in: %d unmatched, want it missing", len(p.Missing))
	}
}
