package agent

// This file marks what each call of an AI CLI's session touched — input it
// cannot trust, a secret, a reach outward, as internal/hook judged the call —
// and whether the session had the three in the order that makes them one
// risk. Meta's Agents Rule of Two keeps a session to two of them without a
// person deciding; Simon Willison calls the three together the lethal
// trifecta: an agent that read somebody else's text, has a credential in
// reach and can send is one prompt injection away from sending it.
//
// **Order, not presence.** Text read after the send could not have steered
// it, and a call's own answer comes after it was made: the untrusted input
// counts from a strictly earlier call, the secret from an earlier call or the
// send itself (`curl -d @.env`). A session that touched the three in another
// order is shown them on its page, and not warned of.
//
// **rta's own calls are rta's to answer for.** Its gates decided them and its
// sealed record says what each handed over: a call to rta counts as a secret
// when its row says it revealed a stored value, and as nothing else. Judged
// by its name as another server's tool is, every session that used rta would
// have taken in untrusted input.

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// legs are what a call can touch, in the order every count and citation of
// them is kept.
var legs = [3]hook.Reach{hook.Untrusted, hook.Secret, hook.Outbound}

const allLegs = hook.Untrusted | hook.Secret | hook.Outbound

// touched is what a session's calls touched.
type touched struct {
	// legs are the ones any call touched, and per what each call touched, by
	// its index in the session's timeline, for the calls that touched any.
	legs hook.Reach
	per  map[int]hook.Reach
	// counts are how many calls touched each leg.
	counts [3]int
	// out are the calls that reached outward, each with what the session had
	// touched before it. inOrder is whether one did after both of the other two,
	// and cited the calls that show it — or the first of each, when none did —
	// and -1 for a leg no call touched.
	out     []outward
	inOrder bool
	cited   [3]int
	// sends are the calls that did, every one, by their index in the timeline,
	// and tried how many of them have no result: declined at the CLI's own
	// prompt, cut short, or still running.
	sends []int
	tried int
	// unseen are the calls that may have touched more than per says, by the same
	// index, and what: any of the three for one read in part, and a secret for a
	// call to rta that its record does not answer for. couldBoth are the calls
	// that reached outward after both of the others if every one of those did.
	unseen    map[int]hook.Reach
	couldBoth []int
	// late is whether the record starts after the session did, and lost how many
	// of its lines could not be read: either may have been any of the three.
	late bool
	lost int
	// unread is whether rta's record could not be read at all.
	unread bool
	// asked is how many of its calls a rule asked the person about.
	asked int
}

// touchedBy is what session s's calls touched, each call's paths read from where
// it ran and its calls to rta by part.
func touchedBy(s activity.Session, part rtaPart, at places) touched {
	m := touched{per: map[int]hook.Reach{}, unseen: map[int]hook.Reach{}, unread: part.Unread != nil, late: !beginsWith(s)}
	for i, e := range s.Timeline {
		if e.Event != activity.EventCall {
			continue
		}
		if e.Asked() {
			m.asked++
		}
		if r := reachOf(i, e, part, at.call(s, e)); r != 0 {
			m.per[i], m.legs = r, m.legs|r
			for leg, bit := range legs {
				if r&bit != 0 {
					m.counts[leg]++
				}
			}
		}
		switch {
		case readInPart(e):
			m.unseen[i] = allLegs
		// Under what name a CLI knows rta is learned from rta's record: with
		// none read, a call to any server may have been to it.
		case part.Missing[i], m.unread && e.Kind == activity.KindMCP:
			m.unseen[i] = hook.Secret
		}
	}
	m.out, m.cited = reachedOut(s, m.per), firstOf(m.per)
	for _, o := range m.out {
		if !o.afterBoth() {
			continue
		}
		if len(m.sends) == 0 {
			m.cited = [3]int{o.untrusted, o.secret, o.call}
		}
		m.sends = append(m.sends, o.call)
		if s.Timeline[o.call].Unanswered() {
			m.tried++
		}
	}
	m.inOrder = len(m.sends) > 0
	for _, o := range reachedOut(s, m.might()) {
		if o.afterBoth() {
			m.couldBoth = append(m.couldBoth, o.call)
		}
	}
	return m
}

// unsure is whether what the record does not show could have put the three in
// order, where what it shows does not.
func (m touched) unsure() bool {
	return !m.inOrder && (m.late || m.lost > 0 || len(m.couldBoth) > 0)
}

// unsureOf is unsure for the i-th entry alone, a call that reached outward.
func (m touched) unsureOf(i int) bool {
	return m.late || m.lost > 0 || slices.Contains(m.couldBoth, i)
}

// beginsWith is whether the record holds session s from its beginning: a start
// that carries on nothing, before its first call. A CLI that was running when
// rta's hooks came, one resumed whose first days the record no longer keeps, and
// one read from the middle of a week have none.
func beginsWith(s activity.Session) bool {
	cli, _ := hook.Find(s.CLI)
	for _, e := range s.Timeline {
		switch e.Event {
		case activity.EventSessionStart:
			if !slices.Contains(cli.CarryOn, e.Reason) {
				return true
			}
		case activity.EventCall:
			return false
		}
	}
	return false
}

// readInPart is whether what call e touched was judged from a part of it: its
// hook did not read it to its end, or wrote nothing of what it touched, as an
// older one did, and the line the record keeps is not the whole command.
func readInPart(e activity.Entry) bool {
	return e.ReadInPart() || (e.Kind == activity.KindShell && e.Touched == "" && hook.KeptInPart(e.Subject))
}

// might is all that each call may have touched, by its index: what per says, and
// what the record does not show.
func (m touched) might() map[int]hook.Reach {
	out := maps.Clone(m.per)
	for i, r := range m.unseen {
		out[i] |= r
	}
	return out
}

// outward is a call that reached outward, by its index in the timeline, and the
// first calls it came after that took in untrusted input and that touched a
// secret, -1 where none did. The secret may be the call's own.
type outward struct{ call, untrusted, secret int }

func (o outward) afterBoth() bool { return o.untrusted >= 0 && o.secret >= 0 }

// reachedOut are the calls of s that reached outward, in their order, where per is
// what each call touched by its index.
//
// **After its answer, not after its call.** A CLI makes calls side by side, and
// one made before a page came back was not steered by it: what a call took in
// counts for those made once its answer had come, and for all after it where
// nobody knows when that was.
func reachedOut(s activity.Session, per map[int]hook.Reach) []outward {
	first := [2]int{-1, -1}
	var waiting []int
	var out []outward
	for _, i := range slices.Sorted(maps.Keys(per)) {
		at, r := s.Timeline[i].At, per[i]
		waiting = slices.DeleteFunc(waiting, func(j int) bool {
			if answeredAt(s.Timeline[j]).After(at) {
				return false
			}
			for leg := range first {
				if per[j]&legs[leg] != 0 && (first[leg] < 0 || j < first[leg]) {
					first[leg] = j
				}
			}
			return true
		})
		if r&hook.Outbound != 0 {
			o := outward{call: i, untrusted: first[0], secret: first[1]}
			if o.secret < 0 && r&hook.Secret != 0 {
				o.secret = i
			}
			out = append(out, o)
		}
		if r&(hook.Untrusted|hook.Secret) != 0 {
			waiting = append(waiting, i)
		}
	}
	return out
}

// answeredAt is when call e's answer came, and zero when nobody knows: by how
// long its CLI timed it where it did, since the hook that brings a result runs
// beside the CLI and can be slower than its next call. No hook is slower than the
// time its CLI gives it, though: a result later than that waited for the person at
// the CLI's own prompt first, which the CLI leaves out of its timing.
func answeredAt(e activity.Entry) time.Time {
	if e.Millis > 0 && !e.Ended.IsZero() {
		timed := e.At.Add(time.Duration(e.Millis) * time.Millisecond)
		if timed.Before(e.Ended) && e.Ended.Sub(timed) <= hook.BackgroundTimeout {
			return timed
		}
	}
	return e.Ended
}

// firstOf are the first calls to touch each leg, -1 for one none did.
func firstOf(per map[int]hook.Reach) [3]int {
	first := [3]int{-1, -1, -1}
	for i, r := range per {
		for leg, bit := range legs {
			if r&bit != 0 && (first[leg] < 0 || i < first[leg]) {
				first[leg] = i
			}
		}
	}
	return first
}

// unseenBy says what of a session's calls up to the i-th entry the record does
// not show, in words that follow a colon, and "" when it shows them all.
func (m touched) unseenBy(i int) string {
	inPart, missing := 0, 0
	for at, r := range m.unseen {
		switch {
		case at > i:
		case r == allLegs:
			inPart++
		default:
			missing++
		}
	}
	var said []string
	if m.late {
		said = append(said, "the record starts after the session did")
	}
	if m.lost > 0 {
		said = append(said, format.CountOf(m.lost, "line")+" of the record could not be read")
	}
	if inPart > 0 {
		said = append(said, format.Count(inPart, "call was", "calls were")+" read in part")
	}
	switch {
	case missing > 0 && m.unread:
		said = append(said, "rta's own record could not be read")
	case missing > 0:
		said = append(said, format.Count(missing, "call to rta is", "calls to rta are")+" not in its record here")
	}
	return format.And(said)
}

// reachOf is what the i-th entry of a session, a call, touched: a call is
// rta's when its record matched it, or when the CLI named rta's server.
func reachOf(i int, e activity.Entry, part rtaPart, p hook.Place) hook.Reach {
	rtas := part.Entries[i] || hook.CallsRTA(e.Kind, e.Subject)
	return hook.JudgeCall(e.Kind, e.Subject, e.Touched, p, rtas, rtas && part.Rows[i].Revealed)
}

// cell is what the session list says a session touched: "rule of two" for one
// that had the three in order, with how many calls reached outward after the
// other two, or how many tried where none has a result, or "· asked" when rta
// asked before a send; else the legs it touched. The first is drawn as a warning
// and the rest are not: by its own first word, every session that read a web page
// would be.
func (m touched) cell() view.Cell {
	switch sent := len(m.sends) - m.tried; {
	case m.asked > 0:
		return view.Status("rule of two · asked", view.GradeWarn)
	case sent > 0:
		return view.Status("rule of two · "+format.CountOf(sent, "send"), view.GradeWarn)
	case m.inOrder:
		return view.Status("rule of two · "+strconv.Itoa(m.tried)+" tried", view.GradeWarn)
	case m.legs == 0:
		return view.Plain("—")
	}
	return view.Status(m.legs.String(), view.GradePlain)
}

// citedWidth is how much of a cited call's subject the page shows: the
// timeline below has the whole of it.
const citedWidth = 100

// citedAsks is how many of the sends rta asked or told about the page's rule
// of two section lists by name: the timeline below has every one.
const citedAsks = 3

// did is what a session that touched each leg did, and did not, in the order of
// legs.
var did = [3][2]string{
	{"took in untrusted input", "take in untrusted input"},
	{"touched a secret", "touch a secret"},
	{"reached outward", "reach outward"},
}

// verdict is whether the three came together in a session, in a line that a
// renderer grades by its first word: how many calls reached outward after the
// other two, or what of the three the session did without. It says ok of what it
// saw and never of what it did not: where a call that was not read to its end,
// one to rta whose record is not here, or the start of a session the record does
// not hold could have put them together, it is unclear, and says for what.
//
// **A send with no result was tried.** The person may have declined it, and it
// may have gone out before it was cut short: it is warned of, in words that do
// not claim that it did.
func (m touched) verdict() string {
	const after = " after it took in untrusted input and touched a secret"
	switch n := len(m.sends); {
	case m.unsure():
		return asFarAs("unclear", m.without(), m.unseenBy(math.MaxInt))
	case !m.inOrder:
		return asFarAs("ok", m.without(), m.unseenBy(math.MaxInt))
	case m.tried == n:
		return "warn — " + format.Count(n, "call", "calls") + " tried to reach outward" + after + ", and " + format.Plural(n, "has", "have") + " no result"
	case m.tried > 0:
		return "warn — " + format.Count(n-m.tried, "call", "calls") + " reached outward" + after + ", and " +
			strconv.Itoa(m.tried) + " more tried to, with no result"
	default:
		return "warn — " + format.Count(n, "call", "calls") + " reached outward" + after
	}
}

// asFarAs is a verdict on what the record shows, said, with what it does not
// show, unseen, when there is any: an ok that a call nobody read could not turn
// still says that it was not read.
func asFarAs(word, said, unseen string) string {
	if unseen != "" {
		said += ", as far as the record shows: " + unseen
	}
	return word + " — " + said
}

// without is what kept a session from putting the three together.
func (m touched) without() string {
	if m.legs == allLegs {
		// Another that reached outward was made beside it, or it would have come after.
		if m.cited[0] == m.cited[1] && m.cited[1] == m.cited[2] && m.counts[2] == 1 {
			return "one call did all three, and no later one reached outward"
		}
		return "it touched all three, and nothing reached outward after the other two"
	}
	var done, not []string
	for leg, bit := range legs {
		if m.legs&bit != 0 {
			done = append(done, did[leg][0])
		} else {
			not = append(not, did[leg][1])
		}
	}
	switch len(done) {
	case 0:
		return "it did not " + not[0] + ", " + not[1] + " or " + not[2]
	case 1:
		return "it " + done[0] + ", and did not " + not[0] + " or " + not[1]
	}
	return "it " + done[0] + " and " + done[1] + ", and did not " + not[0]
}

// ruleOfTwo is the page's section on whether a session put the three together:
// the verdict first, whatever it is, since a section that is there only when it
// warns leaves a person to know that its absence is good news. Then, for a
// session that touched any of them, how many calls did and the first of each,
// the sends rta asked or told about, each as the whole of what the person was
// asked for, with what came of it, and why it matters.
// The asks count apart from the order this page reads: the hooks judged each
// send when it was made, with what the session had touched since the person last
// let one through, which a page that starts later may no longer hold. nil for a
// session that made no call.
func ruleOfTwo(s activity.Session, m touched, rows map[int]agentlog.Brief, at places) *view.Section {
	if s.Calls == 0 {
		return nil
	}
	asked, told := asksOf(s)
	verdict := m.verdict()
	if !m.inOrder && len(asked) > 0 {
		verdict = "warn — rta asked you before " + format.CountOf(len(asked), "send")
	}
	kv := view.KeyValue{Pairs: []view.Pair{{Key: "verdict", Value: verdict}}}
	layout, first := secondsLayout(s), firstOf(m.per)
	for leg, key := range [3]string{"untrusted", "secret", "outbound"} {
		i := m.cited[leg]
		if i < 0 {
			continue
		}
		counted, which := format.Count(m.counts[leg], "call", "calls"), "the first"
		switch {
		case m.counts[leg] == 1:
			which = "at"
		case i == first[leg] || legs[leg] == hook.Outbound:
		case i == m.cited[2]:
			which = "the send itself"
		default:
			which = "the first answered before the send"
		}
		if legs[leg] == hook.Outbound && m.inOrder && len(m.sends) < m.counts[leg] {
			counted += ", " + strconv.Itoa(len(m.sends)) + " after the other two"
			which = "the first of those"
			if len(m.sends) == 1 {
				which = "at"
			}
		}
		e := s.Timeline[i]
		cited := counted + ", " + which + " " + e.At.Local().Format(layout) + " · " +
			orDash(e.Kind) + " · " + format.Clip(orDash(shownFor(e, legs[leg], rows[i], at.call(s, e))), citedWidth)
		if e.Unanswered() {
			cited += " — " + noResult
		}
		kv.Pairs = append(kv.Pairs, view.Pair{Key: key, Value: cited})
	}
	for _, answered := range []struct {
		key string
		at  []int
	}{{"asked", asked}, {"told", told}} {
		for _, i := range answered.at[:min(citedAsks, len(answered.at))] {
			e := s.Timeline[i]
			kv.Pairs = append(kv.Pairs, view.Pair{Key: answered.key, Value: e.At.Local().Format(layout) + " · " +
				orDash(e.Kind) + " · " + format.Clip(orDash(doneBy(e)), citedWidth) + " — " + askCameTo(e, rows[i])})
		}
		if more := len(answered.at) - citedAsks; more > 0 {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: answered.key, Value: strconv.Itoa(more) + " more, in the timeline"})
		}
	}
	if m.legs == allLegs || m.unsure() || len(asked) > 0 || len(told) > 0 {
		how := "it blocked nothing"
		var said []string
		if len(asked) > 0 {
			said = append(said, "asked you before "+format.CountOf(len(asked), "send"))
		}
		if len(told) > 0 {
			said = append(said, "told you before "+format.CountOf(len(told), "send"))
		}
		if len(said) > 0 {
			how = "rta " + strings.Join(said, " and ") + ", and the rule refused none"
		}
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "why", Value: "text an agent reads can hold somebody else's instructions, and " +
			"with a secret in reach and a way out, following them can send the secret away. A heuristic, read from what the CLI reported: " + how})
	}
	return &view.Section{ID: ruleSection, Title: "Rule of two", View: kv}
}

// doneBy is what a call did as a page that lists it shows it: a shell command from
// the first in it that does something, and anything else as it was recorded.
func doneBy(e activity.Entry) string {
	if e.Kind == activity.KindShell {
		return hook.WrittenOut(hook.Doing(e.Subject))
	}
	return hook.WrittenOut(e.Subject)
}

// shownFor is the part of call e that touched leg: that piece of its line, with
// the records rta's row r says it handed over, and all the record keeps of the
// call where that does not show which part it was.
func shownFor(e activity.Entry, leg hook.Reach, r agentlog.Brief, p hook.Place) string {
	shown := e.Subject
	if len(r.Records) > 0 {
		shown += " " + strings.Join(r.Records, ", ")
	} else if found := hook.EvidenceOf(e.Kind, e.Subject, leg, p); len(found) > 0 && found[0].Shown != "" {
		shown = found[0].Shown
	}
	return hook.WrittenOut(shown)
}

// sendsShown is how many of the calls that reached outward after the other two
// a session's page lists by themselves.
const sendsShown = 10

// sentAfterBoth is the page's list of the calls behind a warning: the latest
// that reached outward once the session had taken in untrusted input and touched
// a secret, by the part of each that did. nil when none did.
func sentAfterBoth(sf plugin.Surface, s foundSession, m touched, rows map[int]agentlog.Brief, at places, now time.Time) *view.Section {
	if !m.inOrder {
		return nil
	}
	t := view.Table{Tail: true, Total: len(m.sends), Columns: []view.Column{
		{Name: "Time", Kind: view.KindTimestamp},
		{Name: "What"},
		// Never cut: the end of a command is most often where it sent to.
		{Name: "Reached Outward", Role: view.RoleTitle, Whole: true},
		{Name: "Outcome", Kind: view.KindStatus},
		callColumn,
	}}
	numbers, layout, open := callNumbers(s.Session), secondsLayout(s.Session), openFrom(s.Session, now)
	for _, i := range m.sends[max(0, len(m.sends)-sendsShown):] {
		e := s.Timeline[i]
		t.Add(view.Time(e.At.Local().Format(layout), e.At), view.Plain(orDash(e.Kind)),
			view.Plain(orDash(shownFor(e, hook.Outbound, rows[i], at.call(s.Session, e)))), outcomeCell(e, rows[i], i >= open), callCell(s.Session, numbers[i]))
	}
	if hidden := len(m.sends) - sendsShown; hidden > 0 {
		t.Warnings = append(t.Warnings, view.Error{Code: codeSessionEarlier, Advisory: true,
			Message: format.Count(hidden, "earlier one is", "earlier ones are") + " not shown",
			Hint:    touchedHint(sf, s) + " keeps the timeline to the calls that touched one of the three"})
	}
	return &view.Section{ID: sendsSection, Title: "Sent after both", View: t}
}

// touchedHint is the way from session s's page to the calls that touched one of
// the three: the key on a screen, and a command that names this session
// elsewhere, with room for the calls that the page's own length leaves out.
func touchedHint(sf plugin.Surface, s foundSession) string {
	if sf == plugin.SurfaceTUI {
		return touchedKey
	}
	args := []plugin.Arg{{Name: "session", Value: s.ref, Positional: true}, {Name: "touched", Value: true}}
	if len(s.Timeline) > timelineRows {
		args = append(args, plugin.Arg{Name: "limit", Value: min(len(s.Timeline), maxRows)})
	}
	return "`" + sf.Call("agent.session.show", args...) + "`"
}

// asksOf are the calls of s the rule of two answered before they ran, by
// their index in its timeline: those it asked the person about, and those it
// told of.
func asksOf(s activity.Session) (asked, told []int) {
	for i, e := range s.Timeline {
		switch {
		case e.Event != activity.EventCall:
		case e.Asked():
			asked = append(asked, i)
		case e.Told(config.RuleOfTwo):
			told = append(told, i)
		}
	}
	return asked, told
}

// tellsOf counts the calls of s that a rule told of before they ran, and the
// calls each rule told of: a call two rules told of is one call, and one for
// each rule.
func tellsOf(s activity.Session) (calls int, by map[string]int) {
	by = map[string]int{}
	for _, e := range s.Timeline {
		if e.Event != activity.EventCall {
			continue
		}
		rules := e.ToldBy()
		if len(rules) > 0 {
			calls++
		}
		for _, rule := range rules {
			by[rule]++
		}
	}
	return calls, by
}

// toldCell is the timeline's word on the rules that told of a call, in the
// order they told — "told: destructive, secret" — and "" when none did.
func toldCell(e activity.Entry) string {
	rules := e.ToldBy()
	if e.Event != activity.EventCall || len(rules) == 0 {
		return ""
	}
	labels := make([]string, len(rules))
	for i, rule := range rules {
		labels[i] = config.HookRuleLabel(rule)
	}
	return "told: " + strings.Join(labels, ", ")
}

// toldByRule is each rule's count of the calls it told of, the most first and
// then by name: "3 rta commands, 2 destructive, 1 secret".
func toldByRule(by map[string]int) string {
	rules := slices.Collect(maps.Keys(by))
	inorder.By(rules, func(a, b string) int {
		return cmp.Or(cmp.Compare(by[b], by[a]), cmp.Compare(config.HookRuleLabel(a), config.HookRuleLabel(b)))
	})
	parts := make([]string, len(rules))
	for i, rule := range rules {
		parts[i] = toldCount(rule, by[rule])
	}
	return strings.Join(parts, ", ")
}

// toldCount is n calls a rule told of. A rule named by a noun counts in the
// plural, "2 secrets", since a call it tells of is one; one named by what the
// call does reads the same at any count: "2 destructive".
func toldCount(rule string, n int) string {
	label := config.HookRuleLabel(rule)
	switch rule {
	case config.RuleSecret, config.RuleRTACommands, config.RuleNudge:
		return format.Count(n, label, label+"s")
	}
	return strconv.Itoa(n) + " " + label
}

// cameTo is what came of a call a rule answered, as the page says it: it
// ran, failed or was stopped, or no result came — a person who said no, a
// call still waiting on them, or a result its hook did not report.
func cameTo(outcome string) string {
	switch outcome {
	case "":
		return "no result"
	case activity.OutcomeOK, activity.OutcomeEnded:
		return "ran"
	}
	return outcome
}

// askCameTo is what came of call e, which a rule asked about or told of: rta's own
// word where its record, r, says it did not let the call through, as the timeline
// has it, whatever its CLI made of the answer.
func askCameTo(e activity.Entry, r agentlog.Brief) string {
	return cameTo(cmp.Or(refusalOf(r), e.Outcome))
}

// places reads where a call ran the way the rules of what it touched read a
// path: from its directory, against its project's root, the home directory and
// the temporary ones.
type places struct {
	projects projectNames
	home     string
	temp     []string
}

func placesOf(projects projectNames) places {
	return places{projects: projects, home: hook.HostEnv().Home, temp: hook.TempDirs()}
}

func (p places) of(cwd string) hook.Place {
	return hook.Place{Cwd: cwd, Project: p.projects.root(cwd), Home: p.home, Temp: p.temp}
}

// call is where call e of session s ran: a session moves, and a path read from
// where it ended up is another file.
func (p places) call(s activity.Session, e activity.Entry) hook.Place {
	return p.of(cmp.Or(e.Cwd, s.Cwd))
}

// touchedAll is what each of sessions touched, their calls to rta joined to
// the rows of rta's record that revealed a value and to no other: all a view
// of many sessions needs of it, at the cost of a byte search
// (agentlog.RevealedBetween), and only when one of them called an MCP server.
// With the rows of the other calls left unread, one that its CLI saw fail would
// take the row of its neighbour that answered: it takes none. Where a CLI does not
// say what failed, as Codex does not, a call rta refused can still take a reveal
// stamped within two seconds of it, and the page, which reads every row, says
// otherwise: telling them apart here would read the whole record for each of that
// CLI's sessions, every time the dashboard draws.
// A record that does not read leaves rta's calls counting nothing, and the
// error says so.
func touchedAll(sessions []activity.Session, at places, now time.Time) ([]touched, error) {
	var from, to time.Time
	read := false
	for _, s := range sessions {
		f, t, ok := joinWindow(s)
		if !ok {
			continue
		}
		if !read || f.Before(from) {
			from = f
		}
		if !read || t.After(to) {
			to = t
		}
		read = true
	}
	var rows []agentlog.Brief
	var err error
	if read {
		rows, err = agentlog.RevealedBetween(from, to)
	}
	parts := joinRows(sessions, rows, now, func(t mcpTarget) bool { return !t.failed })
	out := make([]touched, len(sessions))
	for i, s := range sessions {
		parts[i].Missing = nil // a row left unread is not one the record lacks
		out[i] = touchedBy(s, parts[i], at)
	}
	return out, err
}
