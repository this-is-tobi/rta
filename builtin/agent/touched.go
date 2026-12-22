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
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/pkg/format"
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
	// inOrder is whether a call reached outward after an earlier one took in
	// untrusted input, with a secret touched before it or by it. cited are the
	// calls that show it — or the first of each, when the three came in
	// another order — and -1 for a leg no call touched.
	inOrder bool
	cited   [3]int
	// asked is how many of its calls a rule asked the person about.
	asked int
}

// touchedBy is what session s's calls touched, their paths read from where it
// ran and its calls to rta by part.
func touchedBy(s activity.Session, part rtaPart, p hook.Place) touched {
	m := touched{per: map[int]hook.Reach{}, cited: [3]int{-1, -1, -1}}
	first := [3]int{-1, -1, -1}
	for i, e := range s.Timeline {
		if e.Event != activity.EventCall {
			continue
		}
		if e.Asked() {
			m.asked++
		}
		r := reachOf(i, e, part, p)
		if r == 0 {
			continue
		}
		m.per[i], m.legs = r, m.legs|r
		// Before this call's own legs are counted: its answer came after it.
		if !m.inOrder && r&hook.Outbound != 0 && first[0] >= 0 && (first[1] >= 0 || r&hook.Secret != 0) {
			secret := first[1]
			if secret < 0 {
				secret = i
			}
			m.inOrder, m.cited = true, [3]int{first[0], secret, i}
		}
		for leg, bit := range legs {
			if r&bit == 0 {
				continue
			}
			m.counts[leg]++
			if first[leg] < 0 {
				first[leg] = i
			}
		}
	}
	if !m.inOrder && m.legs == allLegs {
		m.cited = first
	}
	return m
}

// reachOf is what the i-th entry of a session, a call, touched: a call is
// rta's when its record matched it, or when the CLI named rta's server.
func reachOf(i int, e activity.Entry, part rtaPart, p hook.Place) hook.Reach {
	rtas := part.Entries[i] || hook.CallsRTA(e.Kind, e.Subject)
	return hook.JudgeCall(e.Kind, e.Subject, e.Touched, p, rtas, rtas && part.Rows[i].Revealed)
}

// cell is what the session list says a session touched: "rule of two" for
// one that had the three in order, "· asked" after it when rta asked before
// a send, else the legs it touched.
func (m touched) cell() string {
	switch {
	case m.asked > 0:
		return "rule of two · asked"
	case m.inOrder:
		return "rule of two"
	case m.legs == 0:
		return "—"
	}
	return m.legs.String()
}

// inWords is what the session touched, in counts of calls, and "" when it
// touched nothing. The count leads: a renderer draws a line that starts with
// "untrusted" amber, which a session that read a web page is not.
func (m touched) inWords() string {
	words := [3][2]string{
		{"call took in untrusted input", "calls took in untrusted input"},
		{"call touched a secret", "calls touched a secret"},
		{"call reached outward", "calls reached outward"},
	}
	var parts []string
	for leg, n := range m.counts {
		if n > 0 {
			parts = append(parts, format.Count(n, words[leg][0], words[leg][1]))
		}
	}
	return strings.Join(parts, " · ")
}

// citedWidth is how much of a cited call's subject the page shows: the
// timeline below has the whole of it.
const citedWidth = 100

// citedAsks is how many of the sends rta asked or told about the page's rule
// of two section lists by name: the timeline below has every one.
const citedAsks = 3

// ruleOfTwo is the page's section on a session whose calls touched all three,
// or that rta answered before a send: whether they came in the order that
// warns, the calls that show it, the sends rta asked or told about and what
// came of each, and why it matters. nil for a session with neither. The asks
// count apart from the order this page reads: the hooks judged each send when
// it was made, with what the session had touched since the person last let
// one through, which a page that starts later may no longer hold.
func ruleOfTwo(s activity.Session, m touched, rows map[int]agentlog.Brief) *view.Section {
	asked, told := asksOf(s)
	if m.legs != allLegs && len(asked) == 0 && len(told) == 0 {
		return nil
	}
	var kv view.KeyValue
	layout := secondsLayout(s)
	if m.legs == allLegs {
		order := "no — nothing reached outward after it had taken in untrusted input and touched a secret"
		if m.inOrder {
			order = "warn — it reached outward after it took in untrusted input and touched a secret"
		}
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "in order", Value: order})
		for leg, key := range [3]string{"untrusted", "secret", "outbound"} {
			i := m.cited[leg]
			e := s.Timeline[i]
			subject := e.Subject
			if r, ok := rows[i]; ok && len(r.Records) > 0 {
				subject += " " + strings.Join(r.Records, ", ")
			}
			kv.Pairs = append(kv.Pairs, view.Pair{Key: key,
				Value: e.At.Local().Format(layout) + " · " + orDash(e.Kind) + " · " + format.Clip(orDash(subject), citedWidth)})
		}
	}
	for _, answered := range []struct {
		key string
		at  []int
	}{{"asked", asked}, {"told", told}} {
		for _, i := range answered.at[:min(citedAsks, len(answered.at))] {
			e := s.Timeline[i]
			kv.Pairs = append(kv.Pairs, view.Pair{Key: answered.key, Value: e.At.Local().Format(layout) + " · " +
				orDash(e.Kind) + " · " + format.Clip(orDash(e.Subject), citedWidth) + " — " + cameTo(e.Outcome)})
		}
		if more := len(answered.at) - citedAsks; more > 0 {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: answered.key, Value: strconv.Itoa(more) + " more, in the timeline"})
		}
	}
	how := "a heuristic, and it blocked nothing"
	var said []string
	if len(asked) > 0 {
		said = append(said, "asked you before "+format.CountOf(len(asked), "send"))
	}
	if len(told) > 0 {
		said = append(said, "told you before "+format.CountOf(len(told), "send"))
	}
	if len(said) > 0 {
		how = "a heuristic, and rta " + strings.Join(said, " and ") + "; it refused none itself"
	}
	kv.Pairs = append(kv.Pairs, view.Pair{Key: "why", Value: "text an agent reads can carry somebody else's " +
		"instructions, and with a secret in reach and a way out, following them can send the secret away — " +
		"Meta's Agents Rule of Two keeps a session to two of the three. Judged from what the CLI reported: " + how})
	return &view.Section{ID: "rule", Title: "Rule of two", View: kv}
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
	rules := slices.SortedFunc(maps.Keys(by), func(a, b string) int {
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

// places reads where a session ran the way the rules of what a call touched
// read a path: from its directory, against its project's root, the home
// directory and the temporary ones.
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

// touchedAll is what each of sessions touched, their calls to rta joined to
// the rows of rta's record that revealed a value and to no other: all a view
// of many sessions needs of it, at the cost of a byte search
// (agentlog.RevealedBetween), and only when one of them called an MCP server.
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
	parts := joinLedger(sessions, rows, now)
	out := make([]touched, len(sessions))
	for i, s := range sessions {
		out[i] = touchedBy(s, parts[i], at.of(s.Cwd))
	}
	return out, err
}
