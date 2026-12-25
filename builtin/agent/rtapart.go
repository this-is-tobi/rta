package agent

// This file joins what an AI CLI's hooks said of its calls to rta's own MCP
// server with rta's sealed record of the same calls: the part of a CLI session
// that was rta's, as rta recorded it and not as the CLI reported it.
//
// **Matched call by call, by tool and time.** Nothing in a hook's payload
// names the rta server process that answered, and nothing in the ledger names
// the CLI session that asked: the tool name and the moment are what both
// records hold. A call takes the row of its own tool stamped from a little
// before the call was reported to a little after its result came. The row is
// written when the call is recorded, after it ran, so its result's time is
// the moment to be near.
//
// **What was answered first.** A call whose result never came was most often
// declined at the CLI's own prompt, and never reached rta: its row, if it has one,
// is among those the answered calls left, since the next call of the same tool is
// the person letting it through the second time, and a row given to the first says
// that a declined call was approved. It is looked for up to the end of the turn
// the call was made in, or until joinOpen, which a consent the person sits on for
// a while still fits.
//
// **The server a session was matched to wins a tie.** A stdio rta server is
// started for one CLI session and answers its calls alone, so once a call has
// been matched to a server's row, the next call of the same session prefers
// that server's rows to a nearer row of another's. Over HTTP one server
// answers many sessions, and the preference then costs nothing.
//
// **Every session at once.** The calls are taken in the order they were made,
// across all the sessions given, so that two sessions calling one tool in the
// same second do not both take the one row it left.

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	// joinLead is how long before a call was reported its row may have been
	// stamped: a hook runs in the background, and may be written after rta
	// recorded the call it reports, and a row's time is cut to the second.
	joinLead = 2 * time.Second
	// joinLag is how long after a call's result its row may have been stamped.
	joinLag = 2 * time.Second
	// joinOpen is how long a call that never reported a result may have run.
	joinOpen = 10 * time.Minute
)

// rtaPart is a CLI session's calls to rta's server, beside rta's own record of
// them.
type rtaPart struct {
	// Calls is how many of the session's calls went to rta's server.
	Calls int
	// Missing are those its record here does not hold, by the call's index in the
	// session's timeline, once one could have ended. Unread is why the record
	// could not be read, and nothing else is known then.
	Missing map[int]bool
	Unread  error
	// Rows are the sealed rows matched to the session's calls, by the call's
	// index in the session's timeline.
	Rows map[int]agentlog.Brief
	// Entries are the session's calls to rta's server by the same index, the
	// ones the record does not hold too: what rta's record and gates answer
	// for, and no rule of what a call touched (internal/hook).
	Entries map[int]bool
	// Servers are the rta servers those rows came from, in the order they were
	// first matched.
	Servers []rtaServer
}

// rtaServer is one rta server process, by the id the ledger gives it, and
// what the client that called it said it was.
type rtaServer struct{ ID, Client string }

// mcpTarget is a call to an MCP server waiting for its row.
type mcpTarget struct {
	session, entry int
	server, tool   string
	at, end        time.Time
	answered       bool
	failed         bool // as its CLI reported it
}

// targetsOf is session s's calls to MCP servers, as the join takes them, s
// being the i-th session given.
func targetsOf(i int, s activity.Session) []mcpTarget {
	var out []mcpTarget
	// over is when the turn of the entry at hand ended, zero while it has not.
	var over time.Time
	for j, e := range slices.Backward(s.Timeline) {
		if endsTurn(e) {
			over = e.At
		}
		if e.Event != activity.EventCall || e.Kind != activity.KindMCP {
			continue
		}
		server, tool, ok := strings.Cut(e.Subject, "/")
		if !ok || server == "" || tool == "" {
			continue
		}
		t := mcpTarget{session: i, entry: j, server: server, tool: tool, at: e.At, answered: true,
			failed: e.Outcome == activity.OutcomeFailed}
		switch {
		case !e.Ended.IsZero():
			t.end = e.Ended
		case e.Millis > 0:
			t.end = e.At.Add(time.Duration(e.Millis) * time.Millisecond)
		default:
			t.end, t.answered = e.At.Add(joinOpen), false
			if !over.IsZero() && over.Before(t.end) {
				t.end = over
			}
		}
		out = append(out, t)
	}
	slices.Reverse(out)
	return out
}

// near is the moment a call's row is likeliest to stand by: its end, or its start
// for one that nobody knows the end of.
func (t mcpTarget) near() time.Time {
	if t.answered {
		return t.end
	}
	return t.at
}

// joinWindow is the stretch of rta's record that can hold the rows of session
// s's calls to MCP servers, and false when it made none.
func joinWindow(s activity.Session) (from, to time.Time, ok bool) {
	for _, t := range targetsOf(0, s) {
		if !ok || t.at.Before(from) {
			from = t.at
		}
		if !ok || t.end.After(to) {
			to = t.end
		}
		ok = true
	}
	return from.Add(-joinLead), to.Add(joinLag), ok
}

// joinLedger is each session's part of rows, a part per session in their
// order.
func joinLedger(sessions []activity.Session, rows []agentlog.Brief, now time.Time) []rtaPart {
	return joinRows(sessions, rows, now, func(mcpTarget) bool { return true })
}

// joinRows is joinLedger for the calls that may take one of rows, which takes
// says.
func joinRows(sessions []activity.Session, rows []agentlog.Brief, now time.Time, takes func(mcpTarget) bool) []rtaPart {
	parts := make([]rtaPart, len(sessions))
	each := make([][]mcpTarget, len(sessions))
	for i, s := range sessions {
		parts[i].Rows, parts[i].Entries, parts[i].Missing = map[int]agentlog.Brief{}, map[int]bool{}, map[int]bool{}
		each[i] = targetsOf(i, s)
	}
	targets := slices.Concat(each...)
	inorder.By(targets, func(a, b mcpTarget) int {
		if a.answered != b.answered {
			if a.answered {
				return -1
			}
			return 1
		}
		return a.at.Compare(b.at)
	})
	// The record is written in the order of its clock, which a clock set back
	// can put out of order, and a window of it is searched by halves below.
	byTime := func(a, b agentlog.Brief) int { return a.At.Compare(b.At) }
	if !slices.IsSortedFunc(rows, byTime) {
		rows = slices.Clone(rows)
		inorder.By(rows, byTime)
	}

	used := make([]bool, len(rows))
	tied := make([]map[string]bool, len(sessions))
	rta := map[string]bool{hook.RTAServer: true}
	matched := make([]bool, len(targets))
	for n, t := range targets {
		if !takes(t) {
			continue
		}
		from, to := t.at.Add(-joinLead), t.end.Add(joinLag)
		first, _ := slices.BinarySearchFunc(rows, from, func(r agentlog.Brief, at time.Time) int { return r.At.Compare(at) })
		best := -1
		for k := first; k < len(rows) && !rows[k].At.After(to); k++ {
			if used[k] || rows[k].Tool != t.tool {
				continue
			}
			// A session that is known by its server has its lost results there.
			if own := tied[t.session]; !t.answered && len(own) > 0 && !own[rows[k].Session] {
				continue
			}
			if best < 0 || better(rows[k], rows[best], tied[t.session], t.near()) {
				best = k
			}
		}
		if best < 0 {
			continue
		}
		used[best], matched[n] = true, true
		r := rows[best]
		p := &parts[t.session]
		p.Rows[t.entry] = r
		if tied[t.session] == nil {
			tied[t.session] = map[string]bool{}
		}
		if !tied[t.session][r.Session] {
			tied[t.session][r.Session] = true
			p.Servers = append(p.Servers, rtaServer{ID: r.Session, Client: r.Client})
		}
		rta[t.server] = true
	}
	for n, t := range targets {
		if !rta[t.server] {
			continue
		}
		parts[t.session].Calls++
		parts[t.session].Entries[t.entry] = true
		// A call with no result yet may still be running, and its row is
		// written when it ends: missing only once it could have ended.
		if !matched[n] && (t.answered || now.After(t.end)) {
			parts[t.session].Missing[t.entry] = true
		}
	}
	return parts
}

// better is whether row a fits a call ending at end better than row b: one
// from a server the session is already tied to first, then the nearer one.
// Equal, the earlier row stays: rta writes a row before its answer reaches the
// CLI, so a result that came on the second is likelier the previous second's.
func better(a, b agentlog.Brief, tied map[string]bool, end time.Time) bool {
	if ta, tb := tied[a.Session], tied[b.Session]; ta != tb {
		return ta
	}
	return gap(a.At, end) < gap(b.At, end)
}

// gap is how far end is from the second a row was stamped in. A row's time is
// cut to the second, so it stands for any moment of that second: measured from
// its start instead, a call ending at .9 took the next second's row as the
// nearer, and in a burst each call took the next one's, until the last calls
// had none left.
func gap(stamped, end time.Time) time.Duration {
	switch {
	case end.Before(stamped):
		return stamped.Sub(end)
	case end.Before(stamped.Add(time.Second)):
		return 0
	}
	return end.Sub(stamped.Add(time.Second))
}

// rtasPart is the section of a session's page on its calls to rta's own
// server, from rta's sealed record of them, and the part itself: nil when it
// made none, and a part that says only why when the record did not read.
func rtasPart(sf plugin.Surface, s activity.Session, now time.Time) (*view.Section, rtaPart) {
	from, to, ok := joinWindow(s)
	if !ok {
		return nil, rtaPart{}
	}
	section := &view.Section{ID: "rta", Title: "rta's part"}
	rows, err := agentlog.Between(from, to)
	if err != nil {
		// Said whichever server the calls were to: one registered under another
		// name is known to be rta by its rows, and none was read.
		section.View = view.KeyValue{Pairs: []view.Pair{{Key: "calls to rta", Value: view.CouldNotRead(err.Error())}}}
		return section, rtaPart{Unread: err}
	}
	p := joinLedger([]activity.Session{s}, rows, now)[0]
	if p.Calls == 0 {
		return nil, p
	}
	section.View = partPairs(sf, p, sameDay(s.Started, s.Last))
	return section, p
}

// decisions are the words a session's calls to rta are counted by, in the
// order the page gives them: let through, then not.
var decisions = []string{"needed no grant", "on your grant", "approved by you", "declined by you", "refused", "failed"}

// partPairs is a session's part of rta's record in the words of its page,
// the times of day alone when the session ran within one.
func partPairs(sf plugin.Surface, p rtaPart, oneDay bool) view.KeyValue {
	recorded := len(p.Rows)
	decided := tally{}
	var reveals []agentlog.Brief
	for _, i := range slices.Sorted(maps.Keys(p.Rows)) {
		r := p.Rows[i]
		decided.add(decisionOf(r))
		if r.Revealed {
			reveals = append(reveals, r)
		}
	}
	kv := view.KeyValue{Numbers: map[string]float64{"calls": float64(p.Calls), "recorded": float64(recorded),
		"not_recorded": float64(len(p.Missing)), "revealed": float64(len(reveals))}}

	calls := strconv.Itoa(p.Calls) + " — "
	switch {
	case recorded == 0:
		calls += "none in rta's sealed record here"
	case recorded == p.Calls && recorded == 1:
		calls += "in rta's sealed record"
	case recorded == p.Calls:
		calls += "all in rta's sealed record"
	default:
		calls += strconv.Itoa(recorded) + " in rta's sealed record"
	}
	// A call with no answer yet is neither: its row is written when it ends.
	if waiting := p.Calls - recorded - len(p.Missing); waiting > 0 {
		calls += " · " + strconv.Itoa(waiting) + " not answered yet"
	}
	kv.Pairs = append(kv.Pairs, view.Pair{Key: "calls to rta", Value: calls})

	if recorded > 0 {
		var parts []string
		for _, d := range decisions {
			if n := decided[d]; n > 0 {
				parts = append(parts, strconv.Itoa(n)+" "+d)
				delete(decided, d)
			}
		}
		for _, d := range slices.Sorted(maps.Keys(decided)) {
			parts = append(parts, strconv.Itoa(decided[d])+" "+d)
		}
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "decided", Value: strings.Join(parts, " · ")})
	}

	if len(reveals) > 0 {
		layout := "15:04"
		if !oneDay {
			layout = "Jan 2 15:04"
		}
		shown := make([]string, 0, 3)
		for _, r := range reveals[:min(3, len(reveals))] {
			what := cmp.Or(r.Tool, r.Cap)
			if len(r.Records) > 0 {
				what += " " + strings.Join(r.Records, ", ")
			}
			shown = append(shown, what+" "+r.At.Local().Format(layout))
		}
		if more := len(reveals) - len(shown); more > 0 {
			shown = append(shown, strconv.Itoa(more)+" more")
		}
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "revealed", Value: format.Count(len(reveals),
			"call handed the agent a stored value", "calls handed the agent stored values") + ": " + strings.Join(shown, " · ")})
	}

	switch len(p.Servers) {
	case 0:
	case 1:
		sv := p.Servers[0]
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "server", Value: serverName(sv) + " — `" +
			sf.Call("agent.log", plugin.Arg{Name: "session", Value: sv.ID}) + "` lists its calls"})
	default:
		names := make([]string, len(p.Servers))
		for i, sv := range p.Servers {
			names[i] = serverName(sv)
		}
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "servers", Value: strings.Join(names, " · ") + " — `" +
			sf.Call("agent.log", plugin.Arg{Name: "session", Value: plugin.Placeholder("id")}) + "` lists one's calls"})
	}

	if len(p.Missing) > 0 {
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "not in the record", Value: format.Count(len(p.Missing), "call", "calls") +
			" — one declined at the CLI's own prompt never reaches rta, and an rta server started with another data " +
			"directory, or on another machine, keeps its own record"})
	}
	return kv
}

// serverName is an rta server by its id, and what its client called itself
// in parentheses, as the agent log writes a name nobody checked.
func serverName(sv rtaServer) string {
	if sv.Client == "" {
		return sv.ID
	}
	return sv.ID + " (" + sv.Client + ")"
}

// decisionOf is how rta's record says a call was let through, or was not.
func decisionOf(b agentlog.Brief) string {
	switch {
	case b.Auth == agentlog.Denied:
		return "declined by you"
	case b.Outcome == agentlog.Refused:
		return "refused"
	case b.Outcome == agentlog.Failed:
		return "failed"
	case b.Auth == agentlog.Open:
		return "needed no grant"
	case b.Auth == agentlog.Standing:
		return "on your grant"
	case b.Auth == agentlog.Live:
		return "approved by you"
	}
	return string(b.Auth)
}

// refusalOf is the outcome a session's timeline gives a call rta did not let
// through, in place of whatever its CLI made of the error that came back, and
// "" for one it did.
func refusalOf(b agentlog.Brief) string {
	switch {
	case b.Auth == agentlog.Denied:
		return "declined"
	case b.Outcome == agentlog.Refused:
		return "refused"
	}
	return ""
}
