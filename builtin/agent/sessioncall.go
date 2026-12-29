package agent

// This file is one call of an AI CLI's session: the number a session's page
// gives it, and its own page, with all the record holds of it. The timeline
// keeps a call to a line, which leaves out where it ran, the prompt it answered,
// what in it touched a secret and what a rule said of it.
//
// **Nothing here is read from the CLI's own history.** The record keeps a
// command's one line, masked and cut, and this page has no more of it than
// that. It says where the CLI wrote the rest.

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/builtin/internal/timefmt"
	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The sections of a session's page whose rows are calls.
const (
	ruleSection     = "rule"
	sendsSection    = "sends"
	timelineSection = "timeline"
)

// callColumn holds each call's number in its session, valued as the name
// `agent.session.call` takes: the session is the same on every row of its page,
// so a row shows the number alone and carries both.
//
// A name (view.KindName) because that is the kind a row action reads by its
// value. The last column a narrow screen gives up: it is what the page's other
// sections cite a call by and, on a command line, what opens its page.
var callColumn = view.Column{Name: "Call", Kind: view.KindName, Role: view.RoleID, Priority: 1}

// callCell is call n of session s, and nothing for an entry that is no call.
func callCell(s activity.Session, n int) view.Cell {
	if n == 0 {
		return view.Plain("")
	}
	return view.Cell{Text: strconv.Itoa(n), Value: callName(s.ID, n)}
}

func callName(session string, n int) string { return session + "/" + strconv.Itoa(n) }

// callHint ends the session's count of calls with the command that opens one, for
// a person on a command line: in the TUI a key on the row does, and a program
// reads the name in the Call column.
func callHint(req plugin.Request, s foundSession) string {
	if req.Surface() != plugin.SurfaceCLI || !compact.For(req) {
		return ""
	}
	return " — `" + req.Surface().Call("agent.session.call", plugin.Arg{Name: "call", Value: callName(s.ref, s.Calls), Positional: true}) +
		"` opens the last"
}

// callNumbers is each entry's number among the calls of its session, from 1, and
// 0 for an entry that is no call.
//
// Counted over what the record holds, so the calls of a session that runs for
// longer than the record is kept are renumbered as its first days go.
func callNumbers(s activity.Session) []int {
	out := make([]int, len(s.Timeline))
	n := 0
	for i, e := range s.Timeline {
		if e.Event == activity.EventCall {
			n++
			out[i] = n
		}
	}
	return out
}

// openFrom is the entry from which a call with no result may still be running:
// the first after the last thing that a session with a call in hand would not have
// done, a prompt, a turn's end, its own end or another start, and past the timeline
// of one that is not live.
func openFrom(s activity.Session, now time.Time) int {
	if !s.Live(now) {
		return len(s.Timeline)
	}
	from := 0
	for i, e := range s.Timeline {
		if endsTurn(e) {
			from = i + 1
		}
	}
	return from
}

// endsTurn is whether e is what a session with a call in hand would not have done:
// the end of the turn before it, said or not.
func endsTurn(e activity.Entry) bool {
	switch e.Event {
	case activity.EventPrompt, activity.EventTurnEnd, activity.EventSessionEnd, activity.EventSessionStart:
		return true
	}
	return false
}

// outcomeCell is how call e ended, as a page's row says it: rta's own word where
// its record, r, says it refused the call, "asked → ran" where a rule asked, and
// a word for a call that has no result too, since an empty cell reads as
// something the page forgot.
func outcomeCell(e activity.Entry, r agentlog.Brief, open bool) view.Cell {
	outcome := e.Outcome
	if refused := refusalOf(r); refused != "" {
		outcome = refused
	}
	text, graded := askedOutcome(e, outcome)
	switch {
	case text != "":
		return view.Status(text, graded)
	case open:
		return view.Status("running", view.GradeRunning)
	}
	return view.Status(noResult, view.GradePlain)
}

// noResult is a call whose CLI reported nothing after it.
const noResult = "no result"

func sessionCallCapability() plugin.Capability {
	return plugin.Capability{
		ID:      "agent.session.call",
		Summary: "One call of an AI CLI's session: what it did, what it touched and why, and the prompt it answered",
		Description: "All the record holds of one call its CLI's hooks reported: its tool and subject, whole; how " +
			"it ended and how long it took; the prompt it answered; the directory, model and permission mode it " +
			"ran in; which part of it took in untrusted input, touched a secret or reached outward, and whether " +
			"the session had already done the other two; what each of rta's rules said before it ran, word for " +
			"word; and, for a call to rta, how rta's sealed record says it was decided. A call is named by its " +
			"session and its number in it, as the Call column of `agent.session.show` counts them. The record " +
			"keeps one line of a command, masked and cut, so the page says where the CLI's own history of " +
			"the session is, which has the rest. What the CLI reported is not a sealed record: anything running " +
			"as you can write to it.",
		Safety:     plugin.Read,
		Idempotent: true,
		NoPreview:  true,
		HumanOnly:  true,
		Inputs: []plugin.Field{
			{Name: "call", Type: plugin.String, Required: true, Positional: true, Suggest: suggestSessionCalls,
				Help: "the session's id or its start, a slash and the call's number, as in 7f3a9c21/42; the number alone is the latest session's"},
		},
		Run: runSessionCall,
	}
}

func runSessionCall(_ context.Context, req plugin.Request) (view.View, error) {
	now := time.Now()
	ref := strings.TrimSpace(req.String("call"))
	prefix, number := "", ref
	if i := strings.LastIndexByte(ref, '/'); i >= 0 {
		prefix, number = ref[:i], ref[i+1:]
	}
	n, err := strconv.Atoi(number)
	if err != nil || n < 1 {
		return nil, view.Errorf(codeSessionCall, "%q does not name a call", ref).
			WithHint("a call is its session's id, a slash and its number in it, as in 7f3a9c21/42: " +
				req.Surface().CapabilityName("agent.session.show") + " numbers them").
			WithInput("call")
	}
	s, verr := findSession(req.Surface(), prefix, now)
	if verr != nil {
		return nil, verr.WithInput("call")
	}
	for i, at := range callNumbers(s.Session) {
		if at == n {
			return callPage(req.Surface(), s, i, n, now), nil
		}
	}
	return nil, view.Errorf(codeSessionCall, "session %s has no call %d — the record holds %s of it",
		s.ref, n, format.CountOf(s.Calls, "call")).
		WithHint("`" + req.Surface().Call("agent.session.show", plugin.Arg{Name: "session", Value: s.ref, Positional: true}) + "` lists them").
		WithInput("call")
}

// callPage is the i-th entry of session s, its n-th call.
func callPage(sf plugin.Surface, found foundSession, i, n int, now time.Time) view.KeyValue {
	s := found.Session
	e := s.Timeline[i]
	at := placesOf(projectNames{})
	_, part := rtasPart(sf, s, now)
	marks := touchedBy(s, part, at)
	marks.lost = found.lost
	row, rtas := part.Rows[i], part.Entries[i] || hook.CallsRTA(e.Kind, e.Subject)
	env := hook.HostEnv()

	page := view.KeyValue{Numbers: map[string]float64{"call": float64(n), "calls": float64(s.Calls)}, Warnings: found.warnings()}
	add := func(key, value string) {
		if value != "" {
			page.Pairs = append(page.Pairs, view.Pair{Key: key, Value: value})
		}
	}
	// quote is add for what the session's CLI reported, which is no verdict of rta's
	// whatever it begins with.
	quote := func(key, value string) {
		if value != "" {
			page.Pairs = append(page.Pairs, view.Pair{Key: key, Value: value, Status: view.GradePlain})
		}
	}
	in := labelOf(s.CLI)
	if s.Cwd != "" {
		in += " in " + (projectNames{}).of(s.Cwd)
	}
	add("call", fmt.Sprintf("%d of %d in session %s — %s", n, s.Calls, found.ref, in))
	quote("what", strings.Trim(e.Kind+" · "+e.Tool, " ·"))
	page.Pairs = append(page.Pairs, view.Pair{Key: "subject", Value: hook.WrittenOut(e.Subject), Status: view.GradePlain})
	add("outcome", outcomeSaid(s, i, row, i >= openFrom(s, now)))
	add("at", e.At.In(timefmt.Zone()).Format("2006-01-02 15:04:05")+" ("+format.Ago(e.At)+")")
	if e.Millis > 0 {
		page.Numbers["milliseconds"] = float64(e.Millis)
		add("took", tookText(time.Duration(e.Millis)*time.Millisecond))
	}
	quote("prompt", promptOf(s, i))
	if e.Cwd != "" {
		add("directory", shownPath(env, e.Cwd))
	}
	quote("mode", e.Mode)
	quote("model", e.Model)

	for _, found := range hook.EvidenceOf(e.Kind, e.Subject, marks.per[i], at.call(s, e)) {
		add(found.Leg.String(), touchedSaid(found, rtas, e))
	}
	switch {
	case e.ReadInPart():
		add("read in part", "the hook did not read all of it or of what it runs, and what it touched is from the part that it read")
	case readInPart(e):
		add("read in part", "what it touched is read from the one line of it that the record keeps")
	}
	if marks.per[i]&hook.Outbound != 0 {
		add("before it", touchedBefore(s, marks, i))
	}
	for _, a := range e.Answers {
		key := "told"
		if a.Kind == activity.EventAsk {
			key = "asked"
		}
		add(key, config.HookRuleLabel(a.Rule)+" — "+orDash(a.Said))
	}
	if rtas {
		add("rta", decidedSaid(sf, row, part, i))
	}
	if s.History != "" {
		has := " has the rest of it"
		if e.Call != "" {
			has += ", under " + e.Call
		}
		add("history", labelOf(s.CLI)+"'s own, "+shownPath(env, s.History)+","+has)
	}
	return page
}

// outcomeSaid is how the i-th entry of s, a call, ended in the words of its page, which has the room
// to say what a word of the timeline's leaves open.
func outcomeSaid(s activity.Session, i int, r agentlog.Brief, open bool) string {
	said := outcomeCell(s.Timeline[i], r, open).Text
	switch said {
	case noResult:
		if slices.ContainsFunc(s.Timeline[i:], func(e activity.Entry) bool { return e.Event == activity.EventSessionEnd }) {
			return noResult + " — its CLI reported none: it was declined at the CLI's own prompt, or cut short"
		}
		return noResult + " — its CLI has reported none: it was declined at the CLI's own prompt or cut short, or it still runs"
	case "running":
		return "running, or waiting at the CLI's own prompt — or declined there, or cut short, while its turn went on"
	case activity.OutcomeStopped:
		if s.Timeline[i].Unanswered() {
			return said + " — no result came: it was declined at the CLI's own prompt, or cut short"
		}
	case activity.OutcomeEnded:
		return said + " — " + labelOf(s.CLI) + " does not say whether it failed"
	}
	return said
}

// promptOf is the prompt the i-th entry of a session answered: its title as the
// record keeps it, which turn it began, and when.
func promptOf(s activity.Session, i int) string {
	turn, at := 0, -1
	for j, e := range s.Timeline[:i] {
		if e.Event == activity.EventPrompt {
			turn, at = turn+1, j
		}
	}
	if at < 0 {
		return ""
	}
	p := s.Timeline[at]
	title := "its words not recorded"
	if p.Title != "" {
		title = `"` + p.Title + `"`
	}
	return title + " — turn " + strconv.Itoa(turn) + ", at " + p.At.Local().Format(secondsLayout(s))
}

// touchedMeans is what it is for a call to touch each thing.
var touchedMeans = map[hook.Reach]string{
	hook.Untrusted: "what it reads somebody else can have written",
	hook.Secret:    "a credential, or where one is kept",
	hook.Outbound:  "sends, publishes or changes something outside the project",
}

// touchedSaid is why a call counts as having touched something: the part of it
// that did, and what that means.
func touchedSaid(found hook.Evidence, rtas bool, e activity.Entry) string {
	switch {
	case rtas:
		return "rta's sealed record says it handed the agent a stored value"
	case found.Shown == "" && hook.KeptInPart(e.Subject):
		return "in a part of it past the line the record keeps — " + touchedMeans[found.Leg]
	case found.Shown == "":
		return "as its hook judged it when it ran, which the line kept does not show — " + touchedMeans[found.Leg]
	}
	return hook.WrittenOut(found.Shown) + " — " + touchedMeans[found.Leg]
}

// touchedBefore is what of the other two a session had touched when its i-th
// entry, a call, reached outward, with the first call that did each: what makes
// the reach a warning, does not, or could for all the record shows.
func touchedBefore(s activity.Session, m touched, i int) string {
	at := slices.IndexFunc(m.out, func(o outward) bool { return o.call == i })
	if at < 0 {
		return ""
	}
	numbers, layout, o := callNumbers(s), secondsLayout(s), m.out[at]
	cite := func(j int) string {
		e := s.Timeline[j]
		said := " (call " + strconv.Itoa(numbers[j]) + ", " + e.At.Local().Format(layout)
		if e.Unanswered() {
			said += ", " + noResult
		}
		return said + ")"
	}
	own := o.secret == i
	switch {
	case o.afterBoth() && own:
		return "warn — the session had taken in untrusted input" + cite(o.untrusted) + ", and it touches a secret itself"
	case o.afterBoth():
		return "warn — the session had taken in untrusted input" + cite(o.untrusted) + " and touched a secret" + cite(o.secret)
	}
	said := "the session had taken in no untrusted input and touched no secret"
	switch {
	case o.untrusted >= 0:
		said = "the session had taken in untrusted input" + cite(o.untrusted) + ", and touched no secret"
	case o.secret >= 0 && !own:
		said = "the session had touched a secret" + cite(o.secret) + ", and taken in no untrusted input"
	}
	if m.unsureOf(i) {
		return asFarAs("unclear", said, m.unseenBy(i))
	}
	return asFarAs("ok", said, m.unseenBy(i-1))
}

// decidedSaid is what rta's own record says of the i-th entry of a session, a call
// to it: r is its row.
func decidedSaid(sf plugin.Surface, r agentlog.Brief, part rtaPart, i int) string {
	switch {
	case part.Unread != nil:
		return view.CouldNotRead(part.Unread.Error())
	case r.Session == "" && !part.Missing[i]:
		return "not answered yet — rta writes its record of a call as it answers it"
	case r.Session == "":
		return "not in rta's sealed record here — a call declined at the CLI's own prompt never reaches rta, and an rta server " +
			"started with another data directory, or on another machine, keeps its own"
	}
	said := decisionOf(r)
	if r.Revealed {
		said += ", and handed the agent a stored value"
		if len(r.Records) > 0 {
			said += " (" + strings.Join(r.Records, ", ") + ")"
		}
	}
	if r.Code != "" {
		said += " (" + r.Code + ")"
	}
	return said + " — `" + sf.Call("agent.log", plugin.Arg{Name: "session", Value: r.Session}) + "` lists its server's calls"
}

// suggestSessionCalls offers the latest session's newest calls first, each with
// what it was and how it ended.
func suggestSessionCalls(_ context.Context, req plugin.Request) []string {
	now := time.Now()
	s, verr := findSession(req.Surface(), "", now)
	if verr != nil {
		return nil
	}
	numbers, open := callNumbers(s.Session), openFrom(s.Session, now)
	var out []string
	for i := len(s.Timeline) - 1; i >= 0 && len(out) < 30; i-- {
		if e := s.Timeline[i]; numbers[i] > 0 {
			out = append(out, callName(s.ref, numbers[i])+"\t"+orDash(e.Kind)+" · "+format.Clip(orDash(doneBy(e)), 60)+
				" · "+outcomeCell(e, agentlog.Brief{}, i >= open).Text+", "+format.Ago(e.At))
		}
	}
	return out
}
