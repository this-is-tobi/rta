package agent

// This file marks what each call of an AI CLI's session touched — input it
// cannot trust, a secret, a reach outward, as internal/hook judges a call —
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
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/agentlog"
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
	server, _, _ := strings.Cut(e.Subject, "/")
	rtas := part.Entries[i] || server == hook.RTAServer
	return hook.JudgeCall(e.Kind, e.Subject, p, rtas, rtas && part.Rows[i].Revealed)
}

// cell is what the session list says a session touched: "rule of two" for
// one that had the three in order, else the legs it touched.
func (m touched) cell() string {
	switch {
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

// ruleOfTwo is the page's section on a session whose calls touched all
// three: whether they came in the order that warns, the calls that show it,
// and why it matters. nil for a session that did not touch all three.
func ruleOfTwo(s activity.Session, m touched, rows map[int]agentlog.Brief) *view.Section {
	if m.legs != allLegs {
		return nil
	}
	order := "no — nothing reached outward after it had taken in untrusted input and touched a secret"
	if m.inOrder {
		order = "warn — it reached outward after it took in untrusted input and touched a secret"
	}
	kv := view.KeyValue{Pairs: []view.Pair{{Key: "in order", Value: order}}}
	layout := secondsLayout(s)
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
	kv.Pairs = append(kv.Pairs, view.Pair{Key: "why", Value: "text an agent reads can carry somebody else's " +
		"instructions, and with a secret in reach and a way out, following them can send the secret away — " +
		"Meta's Agents Rule of Two keeps a session to two of the three. Judged from what the CLI reported: " +
		"a heuristic, and it blocked nothing"})
	return &view.Section{ID: "rule", Title: "Rule of two", View: kv}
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
