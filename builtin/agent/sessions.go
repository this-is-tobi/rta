package agent

// This file is the namespace's view of the AI CLIs themselves — Claude Code,
// GitHub Copilot CLI — as their own hooks report them (internal/hook, `rta hook
// install`): the sessions they ran, one session's page, and the overview's
// rows about them.
//
// **Not the ledger, and every page says so.** The ledger is what rta did,
// sealed as it happened. This record is what a CLI told a hook, appended by
// anything running as the person that starts `rta hook` — the agent included —
// and a page that read it with the ledger's confidence would lend it a seal it
// does not have. A session's page says whose hooks reported it; the list says
// it under `detail`, beside how far back the record goes.
//
// **Read, and never pruned here.** A page that deleted a day of the record
// would be neither a read nor idempotent. What is older than hooks.keep is left
// out of every view, and removed by the receiver when a session starts, the one
// moment the record grows into a new day.

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/verdict"
	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/plans"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	codeSessionCLI        = "agent.session.cli"
	codeSessionNotFound   = "agent.session.not_found"
	codeSessionAmbiguous  = "agent.session.ambiguous"
	codeSessionUnreadable = "agent.session.unreadable"
	codeSessionSince      = "agent.session.since"
	codeSessionSkipped    = "agent.session.skipped"
	codeSessionReported   = "agent.session.reported"
	codeSessionOlder      = "agent.session.older"
	codeSessionEarlier    = "agent.session.earlier"
	codeSessionSealed     = "agent.session.sealed"
)

// shortID is how much of a session id the list shows: enough to tell a
// fortnight of sessions apart, and what `agent.session.show` takes back.
// shortTimedID is how much of one that starts with the time it was made, a UUID of
// version 7, which Codex names its sessions by: the first eight characters of
// those are the same for a minute, and the whole of the time is thirteen.
const (
	shortID      = 8
	shortTimedID = 13
)

// timedID is a UUID of version 7.
var timedID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func sessionCapabilities() []plugin.Capability {
	return []plugin.Capability{
		{
			ID:      "agent.session.list",
			Title:   "Sessions",
			Summary: "The sessions your AI CLIs ran, newest first, as their own hooks reported them",
			Description: "One row per session of an AI CLI on this machine, as the hooks `rta hook install` " +
				"puts into it reported it: when it started, the CLI, the project (the repository its " +
				"directory is in, or the directory), its turns and tool calls, how many failed, the " +
				"kinds of call it made most, the permission mode the CLI reported, what its calls " +
				"touched (untrusted input, a secret, a reach outward; `rule of two` when a call reached " +
				"outward after the other two, and `rule of two · asked` when rta asked you before a send " +
				"— a heuristic, which blocks nothing), and when it last " +
				"spoke — `live` while it runs. Enter opens one. With `detail`: the whole id, the " +
				"directory, the model and every kind of call, and how far back the record goes. What " +
				"the CLIs reported, not rta's sealed record: anything running as you can write to it.",
			Safety:     plugin.Read,
			Idempotent: true,
			Live:       true,
			Detailed:   true,
			NoPreview:  true, // agent.overview is the tile; this is the page
			HumanOnly:  true,
			Inputs: []plugin.Field{
				{Name: "since", Type: plugin.String, Default: "7d", Suggest: suggestSince,
					Help: "only sessions that spoke after this: `today`, a span like `2h` or `3d`, or a date like 2026-08-30"},
				{Name: "cli", Type: plugin.String, Suggest: suggestCLIs,
					Help: "only this CLI's sessions"},
				{Name: "project", Type: plugin.String,
					Help: "only the sessions in this project, by the name the Project column shows"},
				{Name: "limit", Type: plugin.Int, Default: 30, Min: 1, Max: maxRows,
					Help: "how many of the newest sessions to show"},
			},
			// Bare, because reading the session is the whole of what enter asks:
			// the row is its identity, and a form between the list and the page
			// would ask for nothing the row does not already say.
			Actions: []plugin.Action{
				{Key: "enter", Label: "show", Target: "agent.session.show", Source: plugin.ActionRow, Bare: true},
			},
			Run: runSessionList,
		},
		{
			ID:      "agent.session.show",
			Summary: "One session of an AI CLI: where it ran, what it did, and its timeline",
			Description: "The session as its CLI's hooks reported it: the CLI, the project and directory, " +
				"the model, when it ran and in which permission mode; what it did — its calls by kind, " +
				"the files it edited most, the commands it ran most, the hosts it reached, how many " +
				"calls took in untrusted input, touched a secret or reached outward; when it touched " +
				"all three, whether a call reached outward after the other two, and the calls that " +
				"show it (Meta's Agents Rule of Two — a heuristic read from what the CLI reported, " +
				"which blocks nothing), and the sends rta asked or told you about before they ran, with " +
				"what came of each, and how many calls each of `rta hook rules` told of; its calls to " +
				"rta's own MCP server as rta's sealed record has " +
				"them — how many the record holds, how rta decided each, the stored values they " +
				"handed the agent, the server that answered; and the timeline, each prompt's title " +
				"over the calls that answered it, with how each ended — asked first where rta asked, " +
				"refused or declined where rta's record says so — what it touched and the rules that told of " +
				"it, and how long it took. The latest `limit` " +
				"entries; `detail` adds the tool each call named. The id " +
				"may be cut short to any part that starts only one session, and left out it is the " +
				"latest. What the CLI reported is not a sealed record: anything running as you can " +
				"write to it.",
			Safety:     plugin.Read,
			Idempotent: true,
			Live:       true,
			Detailed:   true,
			NoPreview:  true,
			HumanOnly:  true,
			Inputs: []plugin.Field{
				{Name: "session", Type: plugin.String, Positional: true, Suggest: suggestSessions,
					Help: "the session's id, or its start as `agent.session.list` shows it; left out, the latest"},
				{Name: "limit", Type: plugin.Int, Default: 100, Min: 1, Max: maxRows,
					Help: "how many of the timeline's latest entries to show"},
			},
			Run: runSessionShow,
		},
	}
}

// kept is how far back the views read: what the config file keeps of the
// record, or the record's default when the file does not read. A typo in the
// file must not hide a month of sessions from the page that would show them.
func kept() time.Duration {
	cfg, err := config.Load()
	if err != nil {
		return activity.DefaultRetention().Keep
	}
	return hook.Retention(cfg).Keep
}

func runSessionList(_ context.Context, req plugin.Request) (view.View, error) {
	now := time.Now()
	since, sinceNote, sinceErr := parseSince(req.String("since"), codeSessionSince)
	if sinceErr != nil {
		return nil, sinceErr.WithInput("since")
	}
	cli, verr := cliFilter(req.String("cli"))
	if verr != nil {
		return nil, verr.WithInput("cli")
	}
	project := strings.TrimSpace(req.String("project"))
	limit := req.Int("limit")
	if limit <= 0 {
		limit = 30
	}
	keep := kept()
	from := now.Add(-keep)
	if since.After(from) {
		from = since
	}
	dir := paths.Data()
	events, skipped, err := activity.Read(dir, from, now)
	if err != nil {
		return nil, view.Errorf(codeSessionUnreadable, "the record of what the AI CLIs reported: %v", err)
	}
	projects := projectNames{}
	var matching []activity.Session
	for _, s := range activity.Sessions(events) {
		if cli.Name != "" && s.CLI != cli.Name {
			continue
		}
		if project != "" && !strings.EqualFold(projects.of(s.Cwd), project) {
			continue
		}
		matching = append(matching, s)
	}
	detail := req.Bool("detail")
	shown := matching[:min(limit, len(matching))]
	marks, markErr := touchedAll(shown, placesOf(projects), now)
	costs, costWarnings := listCosts(req, shown, now)
	table := sessionTable(shown, projects, marks, costs, now, detail)
	table.Warnings = append(table.Warnings, costWarnings...)
	table.Total = len(matching)
	if hidden := len(matching) - len(table.Rows); hidden > 0 {
		table.Warnings = append(table.Warnings, view.Error{Code: codeSessionOlder, Advisory: true,
			Message: format.Count(hidden, "older session is", "older sessions are") + " not shown",
			Hint:    moreHint(req.Surface(), len(matching), "since", "cli", "project")})
	}

	if sinceNote != "" {
		table.Warnings = append(table.Warnings, view.Error{Code: codeSessionSince, Message: sinceNote})
	}
	if skipped > 0 {
		table.Warnings = append(table.Warnings, view.Error{Code: codeSessionSkipped,
			Message: format.Count(skipped, "line", "lines") + " of the record could not be read, and what they said is not here"})
	}
	if markErr != nil {
		table.Warnings = append(table.Warnings, view.Error{Code: codeSessionSealed,
			Message: "rta's sealed record could not be read, and Touched leaves out the stored values rta's own calls " +
				"handed over: " + markErr.Error()})
	}
	ext, _ := activity.Measure(dir)
	if detail && ext.Files > 0 {
		table.Warnings = append(table.Warnings, view.Error{Code: codeSessionReported, Advisory: true,
			Message: fmt.Sprintf("what the AI CLIs' hooks reported, not a sealed record — it goes back to %s, "+
				"and keeps %s", ext.Oldest.Format(time.DateOnly), daysOf(keep))})
	}
	if len(table.Rows) == 0 {
		table.Empty = emptySessions(ext, cli, project, from)
	}
	return table, nil
}

// emptySessions is what a list with no rows tells a person: how to start the
// record when there is none, and what matched nothing when there is one.
func emptySessions(ext activity.Extent, cli hook.CLI, project string, from time.Time) string {
	if ext.Files == 0 {
		return "nothing recorded yet — `rta hook install` puts rta's hooks into the AI CLIs found here, " +
			"and the sessions they report are listed here"
	}
	what := "session"
	if cli.Label != "" {
		what = cli.Label + " session"
	}
	if project != "" {
		what += " in " + project
	}
	return "no " + what + " since " + format.ClockAt(from, time.Now())
}

// sessionTable is the list of sessions, marks[i] being what the i-th touched,
// and costs what each spent, by CLI and session id: with none for any of
// them, there is no Cost column.
func sessionTable(sessions []activity.Session, projects projectNames, marks []touched,
	costs map[[2]string]sessionSpend, now time.Time, detail bool) view.Table {
	// Eleven columns are wider than most terminals. What a list of sessions is
	// scanned for stays: which one, which CLI, where, what it did and whether
	// it is still going. What another column says too goes first: the calls,
	// which Did says by kind, then the turns and the start, which Last stands
	// near. The failures outlast them, since nothing else in a row says that a
	// call failed — Did counts kinds, not outcomes.
	//
	// The mode and what a session touched are what this list is read for when
	// they warn of a session in it — one run with its CLI's checks off, one
	// that reached outward after untrusted input and a secret — and the least
	// of it when they do not: a hundred columns kept "default" beside every
	// session and hid the "rule of two" of the one that put the three
	// together. Each outlasts the failures when it warns of a session here,
	// and goes before them when it does not; when both warn, the mode outlasts
	// the mark, since a mode is what the CLI said and the mark a judgement of
	// what it reported.
	//
	// What a session cost is said by nothing else in its row, so it outlasts
	// the columns another says and a mode or a mark that does not warn; the
	// failures and a warning outlast it, since they are what the list is
	// scanned for when they are there.
	//
	// Touched is plain and not a status: drawn by its words, every session
	// that read a web page would be amber.
	mode, marked := 3, 3
	if slices.ContainsFunc(sessions, checksOff) {
		mode = 1
	}
	if slices.ContainsFunc(marks, func(m touched) bool { return m.inOrder }) {
		marked = 1
	}
	columns := []view.Column{
		{Name: "Session", Role: view.RoleID},
		{Name: "Started", Kind: view.KindTimestamp, Priority: 4},
		{Name: "CLI"},
		{Name: "Project", Role: view.RoleTitle},
		{Name: "Turns", Kind: view.KindNumber, Priority: 4},
		{Name: "Calls", Kind: view.KindNumber, Priority: 5},
	}
	withCost := slices.ContainsFunc(sessions, func(s activity.Session) bool { return costs[[2]string{s.CLI, s.ID}].counted })
	if withCost {
		columns = append(columns, view.Column{Name: "Cost", Kind: view.KindNumber, Priority: 3})
	}
	columns = append(columns, []view.Column{
		{Name: "Failed", Kind: view.KindNumber, Priority: 2},
		{Name: "Did"},
		{Name: "Mode", Priority: mode},
		{Name: "Touched", Priority: marked},
		{Name: "Last", Kind: view.KindTimestamp},
	}...)
	if detail {
		columns = append(columns, view.Column{Name: "Directory", Priority: 4}, view.Column{Name: "Model", Priority: 4})
	}
	t := view.Table{Columns: columns}
	env := hook.HostEnv()
	for i, s := range sessions {
		id, did := s.ID, didOf(s.Kinds, 3)
		if !detail {
			id = short(id)
		} else {
			did = didOf(s.Kinds, 0)
		}
		last := format.Ago(s.Last)
		if s.Live(now) {
			last = "live"
		}
		cells := []view.Cell{
			view.Plain(id),
			view.Time(format.RelativeAt(s.Started, now), s.Started),
			view.Plain(shortLabelOf(s.CLI)),
			view.Plain(orDash(projects.of(s.Cwd))),
			view.Count(s.Turns),
			view.Count(s.Calls),
		}
		if withCost {
			cells = append(cells, costCell(costs[[2]string{s.CLI, s.ID}]))
		}
		cells = append(cells, []view.Cell{
			failedCell(s),
			view.Plain(orDash(did)),
			view.Plain(orDash(modesOf(s))),
			view.Plain(marks[i].cell()),
			view.Time(last, s.Last),
		}...)
		if detail {
			cwd := ""
			if s.Cwd != "" {
				cwd = env.Shown(s.Cwd)
			}
			cells = append(cells, view.Plain(orDash(cwd)), view.Plain(orDash(s.Model)))
		}
		t.Add(cells...)
	}
	return t
}

func runSessionShow(_ context.Context, req plugin.Request) (view.View, error) {
	now := time.Now()
	s, verr := findSession(req.Surface(), strings.TrimSpace(req.String("session")), now)
	if verr != nil {
		return nil, verr.WithInput("session")
	}
	limit := req.Int("limit")
	if limit <= 0 {
		limit = 100
	}
	detail := req.Bool("detail")
	section, part := rtasPart(req.Surface(), s, now)
	marks := touchedBy(s, part, placesOf(projectNames{}).of(s.Cwd))
	sections := []view.Section{
		{ID: "session", Title: "The session", View: view.Text{Body: sessionHead(s, now, detail)}},
		{ID: "did", Title: "What it did", View: whatItDid(s, marks)},
	}
	if rule := ruleOfTwo(s, marks, part.Rows); rule != nil {
		sections = append(sections, *rule)
	}
	if section != nil {
		sections = append(sections, *section)
	}
	if fig, _ := tallyFor(req, now, pageBudget); fig.tally != nil {
		snaps, _ := plans.Load(paths.Data()) // the plan line is left out when they cannot be read
		sections = append(sections, usageSections(s, fig.tally.Rows(time.Time{}), fig.prices, snaps, now)...)
	}
	sections = append(sections, view.Section{ID: "timeline", Title: "Timeline",
		View: timeline(req.Surface(), s, limit, detail, part.Rows, marks.per)})
	return view.Sections{Items: sections}, nil
}

// findSession is the session an id names: the one whose id it is, else the
// one whose id it starts, and the latest when it is empty. Whole, however it was
// named: its calls are numbered from its first, and what it touched then counts.
func findSession(sf plugin.Surface, prefix string, now time.Time) (activity.Session, *view.Error) {
	dir, from := paths.Data(), now.Add(-kept())
	var events []activity.Event
	var err error
	if prefix == "" {
		// A week first, which is where the latest is unless the CLIs have been
		// quiet for longer, and the whole record only then.
		week := now.AddDate(0, 0, -7)
		if week.Before(from) {
			week = from
		}
		if events, _, err = activity.Read(dir, week, now); err == nil && len(events) == 0 && week.After(from) {
			events, _, err = activity.Read(dir, from, now)
		}
	} else {
		events, _, err = activity.ReadSession(dir, prefix, from, now)
	}
	if err != nil {
		return activity.Session{}, unreadableSession(err)
	}
	sessions := activity.Sessions(events)
	list := sf.CapabilityName("agent.session.list")
	if prefix == "" {
		if len(sessions) == 0 {
			return activity.Session{}, view.Errorf(codeSessionNotFound, "the record holds no session yet").
				WithHint("`rta hook install` puts rta's hooks into the AI CLIs found here")
		}
		latest := sessions[0]
		for _, s := range sessions[1:] {
			if s.Last.After(latest.Last) {
				latest = s
			}
		}
		// The week it was found in may have only the end of it.
		if events, _, err = activity.ReadSession(dir, latest.ID, from, now); err != nil {
			return activity.Session{}, unreadableSession(err)
		}
		for _, s := range activity.Sessions(events) {
			if s.ID == latest.ID && s.CLI == latest.CLI {
				return s, nil
			}
		}
		return latest, nil
	}
	matches := sessions
	if exact := slices.DeleteFunc(slices.Clone(sessions), func(s activity.Session) bool { return s.ID != prefix }); len(exact) > 0 {
		matches = exact
	}
	switch len(matches) {
	case 0:
		return activity.Session{}, view.Errorf(codeSessionNotFound,
			"no session in the record starts with %q", prefix).
			WithHint(list + " lists them; the record keeps " + daysOf(kept()))
	case 1:
		return matches[0], nil
	}
	names := make([]string, 0, min(len(matches), 5))
	projects := projectNames{}
	for _, s := range matches[:min(len(matches), 5)] {
		names = append(names, fmt.Sprintf("%s (%s in %s, %s)", s.ID, labelOf(s.CLI), orDash(projects.of(s.Cwd)), format.ClockAt(s.Started, now)))
	}
	if more := len(matches) - len(names); more > 0 {
		names = append(names, format.Count(more, "other", "others"))
	}
	return activity.Session{}, view.Errorf(codeSessionAmbiguous,
		"%q starts %d sessions: %s", prefix, len(matches), format.And(names)).
		WithHint("give more of the id")
}

func unreadableSession(err error) *view.Error {
	return view.Errorf(codeSessionUnreadable, "the record of what the AI CLIs reported: %v", err)
}

// sessionHead is the page's first section: the session in a line, then whose
// word it is.
func sessionHead(s activity.Session, now time.Time, detail bool) string {
	label := labelOf(s.CLI)
	line := label
	if s.Cwd != "" {
		line += " in " + (projectNames{}).of(s.Cwd) + " (" + hook.HostEnv().Shown(s.Cwd) + ")"
	}
	if s.Model != "" {
		line += " · " + s.Model
	}
	end, until := format.ClockAt(s.Last, now), s.Last
	if s.Live(now) {
		end, until = "now", now
	} else if sameDay(s.Started, s.Last) {
		end = s.Last.Local().Format("15:04")
	} else if sameDay(s.Last, now) {
		// A time alone is today's everywhere else, and beside a start on another
		// day it reads as that day's.
		end = s.Last.Local().Format("Jan 2 15:04")
	}
	line += " · " + format.ClockAt(s.Started, now) + " to " + end + " (" + format.Duration(until.Sub(s.Started)) + ")"
	if modes := modesOf(s); modes != "" {
		line += " · mode " + modes
	}
	reported := "as " + label + "'s hooks reported it — not a sealed record"
	if s.Via != "" && s.Via != s.CLI {
		reported = "as " + label + " reported it to " + labelOf(s.Via) + "'s hooks — not a sealed record"
	}
	body := line + "\n" + reported
	if detail {
		body += "\nsession " + s.ID
	}
	return body
}

// whatItDid is the session in counts: its calls by kind, the files, the
// commands and the hosts it came back to most, and how many of its calls took
// in untrusted input, touched a secret and reached outward, as marks has it.
func whatItDid(s activity.Session, marks touched) view.KeyValue {
	kv := view.KeyValue{Numbers: map[string]float64{"turns": float64(s.Turns), "calls": float64(s.Calls)}}
	if s.Failed > 0 || s.Untold == 0 {
		kv.Numbers["failed_calls"] = float64(s.Failed)
	}
	for leg, key := range [3]string{"untrusted_calls", "secret_calls", "outbound_calls"} {
		kv.Numbers[key] = float64(marks.counts[leg])
	}
	if s.Turns > 0 {
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "turns", Value: strconv.Itoa(s.Turns), Figure: "turns"})
	}
	calls := "none"
	if s.Calls > 0 {
		calls = strconv.Itoa(s.Calls) + " — " + didOf(s.Kinds, 0)
		if s.Failed > 0 {
			calls += " · " + strconv.Itoa(s.Failed) + " failed"
		}
		if s.Untold > 0 {
			calls += " · " + format.Count(s.Untold, "outcome", "outcomes") + " not reported"
		}
	}
	kv.Pairs = append(kv.Pairs, view.Pair{Key: "calls", Value: calls, Figure: "calls"})
	kv.Pairs = append(kv.Pairs, askedPairs(s, kv.Numbers)...)
	edited, ran, reached := tally{}, tally{}, tally{}
	for _, e := range s.Timeline {
		if e.Event != activity.EventCall || e.Subject == "" {
			continue
		}
		switch e.Kind {
		case activity.KindEdit:
			edited.add(e.Subject)
		case activity.KindShell:
			ran.add(commandOf(e.Subject))
		case activity.KindWeb:
			if u, err := url.Parse(e.Subject); err == nil && u.Host != "" {
				reached.add(u.Host)
			}
		}
	}
	for _, line := range []struct {
		key  string
		t    tally
		noun string
		n    bool
	}{
		{"edited", edited, "file", true},
		{"ran", ran, "command", true},
		{"reached", reached, "host", false},
	} {
		if len(line.t) > 0 {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: line.key, Value: line.t.top(3, line.noun, line.n)})
		}
	}
	if words := marks.inWords(); words != "" {
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "touched", Value: words})
	}
	return kv
}

// askedPairs are the page's lines on the calls rta asked or told about, and
// their counts into numbers: how many sends it asked about and what came of
// them, each outcome under the word the timeline gives it, and how many calls
// a rule told of, with each rule's count. The numbers are there at 0 too, for
// every rule, so that a program reads the same shape from every session.
func askedPairs(s activity.Session, numbers map[string]float64) []view.Pair {
	asked, _ := asksOf(s)
	told, by := tellsOf(s)
	came := map[string]int{}
	for _, i := range asked {
		came[cameTo(s.Timeline[i].Outcome)]++
	}
	numbers["asked"], numbers["told"] = float64(len(asked)), float64(told)
	for _, rule := range config.HookRuleNames() {
		numbers["told_"+rule] = 0
	}
	for rule, n := range by {
		numbers["told_"+rule] = float64(n)
	}
	numbers["asked_ran"], numbers["asked_failed"] = float64(came["ran"]), float64(came[activity.OutcomeFailed])
	var out []view.Pair
	if len(asked) > 0 {
		words := []string{"ran", activity.OutcomeFailed, activity.OutcomeStopped}
		for w := range came {
			if !slices.Contains(words, w) && w != "no result" {
				words = append(words, w)
			}
		}
		slices.Sort(words[3:])
		var parts []string
		for _, w := range append(words, "no result") {
			if n := came[w]; n > 0 {
				parts = append(parts, strconv.Itoa(n)+" "+w)
			}
		}
		out = append(out, view.Pair{Key: "asked", Value: strconv.Itoa(len(asked)) + " — " + strings.Join(parts, ", ")})
	}
	if told > 0 {
		out = append(out, view.Pair{Key: "told", Value: strconv.Itoa(told) + " — " + toldByRule(by)})
	}
	return out
}

// tally counts how often each value came back.
type tally map[string]int

func (t tally) add(v string) {
	if v != "" {
		t[v]++
	}
}

// top is the n values counted most, each with its count when counts says so,
// and how many more there are.
func (t tally) top(n int, noun string, counts bool) string {
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if t[keys[i]] != t[keys[j]] {
			return t[keys[i]] > t[keys[j]]
		}
		return keys[i] < keys[j]
	})
	var parts []string
	for _, k := range keys[:min(n, len(keys))] {
		if counts {
			k += " (" + strconv.Itoa(t[k]) + ")"
		}
		parts = append(parts, k)
	}
	if more := len(keys) - n; more > 0 {
		parts = append(parts, strconv.Itoa(more)+" more "+format.PluralOf(more, noun))
	}
	return strings.Join(parts, " · ")
}

// commandOf is how a shell call is counted: its program, and the word after
// it when that word is a subcommand (`go test`, `git status`, `make ci`) and
// not an argument — a flag, a path, a file. An assignment in front of the
// program is the call's environment, not its name.
func commandOf(line string) string {
	words := strings.Fields(line)
	for len(words) > 0 && strings.Contains(words[0], "=") {
		words = words[1:]
	}
	if len(words) == 0 {
		return ""
	}
	program := filepath.Base(words[0])
	if len(words) > 1 && subcommand(words[1]) {
		return program + " " + words[1]
	}
	return program
}

func subcommand(word string) bool {
	if word == "" || word[0] == '-' {
		return false
	}
	for _, r := range word {
		if (r < 'a' || r > 'z') && r != '-' {
			return false
		}
	}
	return true
}

// timeline is the session's entries, oldest first, the latest limit of them:
// each prompt a row of its own, its title quoted, over the calls that
// answered it. A turn's ordinary end is the next prompt and has no row; one
// that failed or was interrupted does. A call to rta that its record says was
// refused says so, which its CLI saw only as an error: rows are rta's record
// of the calls, by their index in the timeline. In a session that touched any
// of untrusted input, a secret or a reach outward, each call says which, from
// per by the same index, that it was read in part where it was longer than the
// hook reads, then the rules that told of it before it ran; a session no call
// of which touched anything has the column for either of those alone.
// It is the first column a narrow screen gives up, since the page's rule of
// two section cites the calls that matter and What it did counts the tells.
func timeline(sf plugin.Surface, s activity.Session, limit int, detail bool, rows map[int]agentlog.Brief, per map[int]hook.Reach) view.Table {
	columns := []view.Column{
		{Name: "Time", Kind: view.KindTimestamp},
		{Name: "What"},
		{Name: "Subject", Role: view.RoleTitle},
		{Name: "Outcome", Kind: view.KindStatus},
		{Name: "Took", Kind: view.KindDuration},
	}
	told, _ := tellsOf(s)
	marked := len(per) > 0 || told > 0 || slices.ContainsFunc(s.Timeline, activity.Entry.ReadInPart)
	if marked {
		columns = append(columns, view.Column{Name: "Touched", Priority: 1})
	}
	if detail {
		columns = append(columns, view.Column{Name: "Tool"})
	}
	layout := secondsLayout(s)
	cli, _ := hook.Find(s.CLI)
	cells := make([][]view.Cell, 0, len(s.Timeline))
	for i, e := range s.Timeline {
		what, subject, outcome := e.Event, e.Subject, e.Outcome
		var graded string
		switch e.Event {
		case activity.EventSessionStart:
			what, subject = "start", inWords(cli.Starts, e.Reason)
			if e.Title != "" {
				subject = strings.TrimSpace(subject + ` "` + e.Title + `"`)
			}
		case activity.EventPrompt:
			what, subject = "prompt", "—"
			if e.Title != "" {
				subject = `"` + e.Title + `"`
			}
		case activity.EventCall:
			what = orDash(e.Kind)
			if r, ok := rows[i]; ok && refusalOf(r) != "" {
				outcome = refusalOf(r)
			}
			outcome, graded = askedOutcome(e, outcome)
		case activity.EventTurnEnd:
			switch {
			case e.Reason == activity.ReasonInterrupt:
				what, outcome = "turn", activity.OutcomeStopped
			case e.Outcome == activity.OutcomeFailed:
				what = "turn"
			default:
				continue
			}
		case activity.EventSubagentStart:
			what, subject = "subagent", strings.TrimSpace(e.Agent+" started")
		case activity.EventSubagentEnd:
			what, subject = "subagent", strings.TrimSpace(e.Agent+" ended")
		case activity.EventSessionEnd:
			what, subject = "end", inWords(cli.Ends, e.Reason)
		}
		took := view.Plain("")
		if e.Millis > 0 {
			d := time.Duration(e.Millis) * time.Millisecond
			took = view.Duration(tookText(d), d)
		}
		row := []view.Cell{
			view.Time(e.At.Local().Format(layout), e.At),
			view.Plain(what),
			view.Plain(orDash(subject)),
			view.Status(outcome, graded),
			took,
		}
		if marked {
			var reach []string
			if r := per[i]; r != 0 {
				reach = append(reach, r.String())
			}
			if e.ReadInPart() {
				reach = append(reach, "read in part")
			}
			if words := toldCell(e); words != "" {
				reach = append(reach, words)
			}
			row = append(row, view.Plain(strings.Join(reach, " · ")))
		}
		if detail {
			row = append(row, view.Plain(e.Tool))
		}
		cells = append(cells, row)
	}
	t := view.Table{Columns: columns, Tail: true, Total: len(cells)}
	for _, r := range cells[max(0, len(cells)-limit):] {
		t.Add(r...)
	}
	if hidden := len(cells) - limit; hidden > 0 {
		t.Warnings = append(t.Warnings, view.Error{Code: codeSessionEarlier, Advisory: true,
			Message: format.Count(hidden, "earlier event is", "earlier events are") + " not shown",
			Hint:    moreHint(sf, len(cells))})
	}
	return t
}

// askedOutcome is the timeline's outcome for call e when a rule asked about it,
// "asked → ran" and the like, and the word it is graded by: what it came to where
// it failed or rta's record refused it, which outcome says in place of the CLI's
// own word, else the ask, which the renderer draws amber. Any other call keeps
// outcome, graded as its own text is.
func askedOutcome(e activity.Entry, outcome string) (text, graded string) {
	switch {
	case !e.Asked():
		return outcome, ""
	case outcome == "":
		return "asked · no result", "asked"
	case outcome != e.Outcome || outcome == activity.OutcomeFailed:
		return "asked → " + outcome, outcome
	}
	return "asked → " + cameTo(outcome), "asked"
}

// secondsLayout is how a page gives the time of one of session s's entries:
// to the second, with the date when it ran across midnight.
func secondsLayout(s activity.Session) string {
	if !sameDay(s.Started, s.Last) {
		return "Jan 2 15:04:05"
	}
	return "15:04:05"
}

// tookText is how long a call took, to the tenth of a second under ten
// seconds, where the difference between a cached test run and a real one is.
func tookText(d time.Duration) string {
	switch {
	case d < time.Second:
		return strconv.FormatInt(d.Milliseconds(), 10) + "ms"
	case d < 10*time.Second:
		return strconv.FormatFloat(d.Seconds(), 'f', 1, 64) + "s"
	}
	return format.Duration(d)
}

// failedCell is a session's count of failed calls, or a dash when none is
// known to have failed and some ended without their CLI saying how: a 0 there
// would claim that nothing failed.
func failedCell(s activity.Session) view.Cell {
	if s.Failed == 0 && s.Untold > 0 {
		return view.Plain("—")
	}
	return view.Count(s.Failed)
}

// didOf is a session's calls by kind, the most made first: the first n of
// them, ending in an ellipsis when it left any out, or all of them when n is
// 0. Cut silently, a session's shell command read as nothing beside an edit,
// an MCP call and a read, one call each. An ellipsis and not "· 2 more": the
// list it is cut for is the one short of room, and eight more cells pushed
// the column that warns of a session off a hundred columns.
func didOf(kinds map[string]int, n int) string {
	names := make([]string, 0, len(kinds))
	for k, c := range kinds {
		if c > 0 {
			names = append(names, k)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		if kinds[names[i]] != kinds[names[j]] {
			return kinds[names[i]] > kinds[names[j]]
		}
		return names[i] < names[j]
	})
	cut := n > 0 && len(names) > n
	if cut {
		names = names[:n]
	}
	parts := make([]string, len(names))
	for i, k := range names {
		parts[i] = kindCount(k, kinds[k])
	}
	did := strings.Join(parts, " · ")
	if cut {
		did += "…"
	}
	return did
}

// kindCount says n calls of a kind: "38 edits", "120 shell", "4 web".
func kindCount(kind string, n int) string {
	switch kind {
	case activity.KindRead:
		return format.Count(n, "read", "reads")
	case activity.KindEdit:
		return format.Count(n, "edit", "edits")
	case activity.KindSearch:
		return format.Count(n, "search", "searches")
	case activity.KindAgent:
		return format.Count(n, "subagent", "subagents")
	case "":
		return strconv.Itoa(n) + " " + activity.KindOther
	}
	return strconv.Itoa(n) + " " + kind
}

// modesOf is the permission modes the session ran in, any that turned the
// CLI's own checks off first: a list cut short to its width still says that.
func modesOf(s activity.Session) string {
	c, _ := hook.Find(s.CLI)
	modes := slices.Clone(s.Modes)
	slices.SortStableFunc(modes, func(a, b string) int {
		aOff, bOff := slices.Contains(c.ModesOff, a), slices.Contains(c.ModesOff, b)
		switch {
		case aOff && !bOff:
			return -1
		case bOff && !aOff:
			return 1
		}
		return 0
	})
	return strings.Join(modes, ", ")
}

// checksOff reports whether the session ran with its CLI's own permission
// checks off at some point.
func checksOff(s activity.Session) bool {
	c, _ := hook.Find(s.CLI)
	for _, m := range s.Modes {
		if slices.Contains(c.ModesOff, m) {
			return true
		}
	}
	return false
}

// projectNames is the project a session ran in, by the name a person calls it
// and the directory it starts at: the repository's, when the directory is in
// one, and the directory's own otherwise. Worked out once per directory per
// page, since a page of thirty sessions is mostly three directories.
type projectNames map[string]project

type project struct{ name, root string }

func (p projectNames) of(cwd string) string { return p.find(cwd).name }

// root is where the project starts, which a write out of it leaves
// (internal/hook).
func (p projectNames) root(cwd string) string { return p.find(cwd).root }

func (p projectNames) find(cwd string) project {
	if cwd == "" {
		return project{}
	}
	if found, ok := p[cwd]; ok {
		return found
	}
	root := hook.ProjectRoot(cwd)
	found := project{name: filepath.Base(root), root: root}
	p[cwd] = found
	return found
}

func labelOf(cli string) string {
	if c, ok := hook.Find(cli); ok {
		return c.Label
	}
	return cli
}

// shortLabelOf is how the session list names a CLI, in a column of a table
// short of room: "Copilot CLI" there, "GitHub Copilot CLI" on its page.
func shortLabelOf(cli string) string {
	if c, ok := hook.Find(cli); ok {
		return c.ShortLabel()
	}
	return cli
}

// inWords is why a session started or ended, in the words its CLI's entry
// gives the code it sent, or the code itself when the entry has none.
func inWords(words map[string]string, reason string) string {
	if w, ok := words[reason]; ok {
		return w
	}
	return reason
}

// cliFilter is the CLI `cli` names, by its name or its label, and nothing
// when it is empty.
func cliFilter(raw string) (hook.CLI, *view.Error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return hook.CLI{}, nil
	}
	var names []string
	for _, c := range hook.CLIs() {
		if strings.EqualFold(c.Name, raw) || strings.EqualFold(c.Label, raw) {
			return c, nil
		}
		names = append(names, c.Name)
	}
	return hook.CLI{}, view.Errorf(codeSessionCLI, "%q is not a CLI rta hears from", raw).
		WithHint("one of " + format.And(names))
}

func suggestCLIs(context.Context, plugin.Request) []string {
	clis := hook.CLIs()
	out := make([]string, 0, len(clis))
	for _, c := range clis {
		out = append(out, c.Name+"\t"+c.Label)
	}
	return out
}

// suggestSessions offers the latest twenty sessions of the last week, each
// with what a person recognises it by.
func suggestSessions(context.Context, plugin.Request) []string {
	now := time.Now()
	events, _, err := activity.Read(paths.Data(), now.AddDate(0, 0, -7), now)
	if err != nil {
		return nil
	}
	projects := projectNames{}
	var out []string
	for _, s := range activity.Sessions(events) {
		out = append(out, fmt.Sprintf("%s\t%s in %s, %s", s.ID, labelOf(s.CLI), orDash(projects.of(s.Cwd)), format.ClockAt(s.Started, now)))
		if len(out) == 20 {
			break
		}
	}
	return out
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Local().Date()
	by, bm, bd := b.Local().Date()
	return ay == by && am == bm && ad == bd
}

func daysOf(d time.Duration) string {
	return format.CountOf(int(d/(24*time.Hour)), "day")
}

// short is the characters of an id that tell it from another's, its first ones:
// cut inside one, it would start no session's id, and its row would not open its
// own session.
func short(id string) string {
	if timedID.MatchString(id) {
		return id[:shortTimedID]
	}
	if runes := []rune(id); len(runes) > shortID {
		return string(runes[:shortID])
	}
	return id
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// cliRows are the overview's rows about the AI CLIs' own hooks: what asks for
// something — a session that reached outward after it took in untrusted input
// and touched a secret, one that ran with its permission checks off, hooks
// that are not what this rta wrote — the activity, and what the rules told the
// person of, each only when it has something to say; under detail the
// activity row also when it has not, to say how to start the record.
type cliRows struct {
	warns    []activityRow
	activity *activityRow
	told     *activityRow
	numbers  map[string]float64
}

func readCLIRows(sf plugin.Surface, tile, detail bool, now time.Time, found *verdict.Verdict) cliRows {
	var out cliRows
	// Each warning is noted in the order its row is shown, which the verdict
	// keeps the first of: the sessions' before the hooks'.
	hooks := func() {
		if row, ok := hooksRow(sf, tile, now, found); ok {
			out.warns = append(out.warns, row)
		}
	}
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	// From midnight, or from an hour ago when that is earlier: the trend's
	// hour does not stop at midnight.
	hourAgo, from := now.Add(-time.Hour), midnight
	if hourAgo.Before(midnight) {
		from = hourAgo
	}
	dir := paths.Data()
	events, _, err := activity.Read(dir, from, now)
	if err != nil {
		hooks()
		found.Warn("the CLIs' record could not be read")
		out.activity = &activityRow{Pair: view.Pair{Key: "in your CLIs", Value: view.CouldNotRead(err.Error())}}
		return out
	}
	var today []activity.Session
	var off []string
	callsToday, callsHour := 0, 0
	var last time.Time
	perCLI := tally{}
	projects := projectNames{}
	for _, s := range activity.Sessions(events) {
		for _, e := range s.Timeline {
			if e.Event != activity.EventCall {
				continue
			}
			if !e.At.Before(midnight) {
				callsToday++
			}
			if !e.At.Before(hourAgo) {
				callsHour++
			}
		}
		if s.Last.Before(midnight) {
			continue
		}
		today = append(today, s)
		perCLI.add(labelOf(s.CLI))
		if s.Last.After(last) {
			last = s.Last
		}
		if checksOff(s) {
			off = append(off, sessionName(s, projects, tile, now))
		}
	}
	if row, ok := ruleOfTwoRow(sf, tile, today, projects, now, found); ok {
		out.warns = append(out.warns, row)
	}
	if len(off) > 0 {
		out.warns = append(out.warns, activityRow{Pair: view.Pair{Key: "permission checks off",
			Value: "warn — " + format.CountOf(len(off), "session") + " today: " + strings.Join(off, " · ")}})
		if tile {
			found.Warn("checks off")
		} else {
			found.Warn("a session ran with its CLI's permission checks off")
		}
	}
	hooks()

	switch {
	case len(today) > 0:
		value := ""
		if len(perCLI) == 1 {
			for label := range perCLI {
				value = format.Count(len(today), label+" session", label+" sessions") + " today"
			}
		} else {
			value = format.CountOf(len(today), "session") + " today · " + perCLICounts(perCLI)
		}
		if tile {
			value += " · " + strconv.Itoa(callsHour) + " calls last hour"
		} else {
			value += " · " + format.CountOf(callsToday, "call") + ", " + strconv.Itoa(callsHour) +
				" in the last hour · last " + format.Ago(last)
		}
		out.activity = &activityRow{Pair: view.Pair{Key: "in your CLIs", Value: value, Figure: "cli_calls_hour"}}
		out.numbers = map[string]float64{"cli_calls_hour": float64(callsHour)}
		if row, ok := toldRow(sf, tile, today, projects, midnight, now); ok {
			out.told = &row
		}
	case detail:
		value := "no session today"
		if ext, err := activity.Measure(dir); err == nil && ext.Files == 0 {
			value = "nothing recorded yet — `rta hook install` records what the AI CLIs on this machine do"
		} else if sf == plugin.SurfaceTUI {
			value += " — press s for the earlier ones"
		} else {
			value += " — " + sf.CapabilityName("agent.session.list") + " lists the earlier ones"
		}
		out.activity = &activityRow{Pair: view.Pair{Key: "in your CLIs", Value: value}, quiet: true}
	}
	return out
}

// sessionName is how a row of the overview names a session: its CLI and its
// project, and on a page when it started.
func sessionName(s activity.Session, projects projectNames, tile bool, now time.Time) string {
	name := labelOf(s.CLI)
	if p := projects.of(s.Cwd); p != "" {
		name += " in " + p
	}
	if !tile {
		name += ", " + format.ClockAt(s.Started, now)
	}
	return name
}

// ruleOfTwoRow is the overview's row on today's sessions in which rta asked
// the person before a send, and those that reached outward after they took in
// untrusted input and touched a secret (touched.go): by name on a tile, and on
// a page with when each started and where its calls are. A session that asked
// is said in those words, which say that a person was asked; it counts apart
// from the order a view reads, as the page's section says why. rta's record
// not reading leaves its reveals out of the count, and is said by the rows of
// the overview that read the record for themselves.
func ruleOfTwoRow(sf plugin.Surface, tile bool, today []activity.Session, projects projectNames, now time.Time, found *verdict.Verdict) (activityRow, bool) {
	marks, _ := touchedAll(today, placesOf(projects), now)
	var names, ids []string
	var asked []bool
	nAsked := 0
	for i, s := range today {
		if marks[i].asked == 0 && !marks[i].inOrder {
			continue
		}
		names, ids = append(names, sessionName(s, projects, tile, now)), append(ids, short(s.ID))
		asked = append(asked, marks[i].asked > 0)
		if marks[i].asked > 0 {
			nAsked++
		}
	}
	if len(names) == 0 {
		return activityRow{}, false
	}
	if tile {
		found.Warn("rule of two")
		return activityRow{Pair: view.Pair{Key: "rule of two", Value: "warn — " + strings.Join(names, " · ")}}, true
	}
	nWarned := len(names) - nAsked
	did := " reached outward after it took in untrusted input and touched a secret"
	if nWarned > 1 {
		did = " reached outward after they took in untrusted input and touched a secret"
	}
	var parts, verdicts []string
	if nAsked > 0 {
		parts = append(parts, format.CountOf(nAsked, "session")+" today asked you before a send")
		verdicts = append(verdicts, sessionsWho(nAsked)+" asked you before a send")
	}
	switch {
	case nWarned > 0 && nAsked > 0:
		parts = append(parts, strconv.Itoa(nWarned)+did)
		verdicts = append(verdicts, sessionsWho(nWarned)+did)
	case nWarned > 0:
		parts = append(parts, format.CountOf(nWarned, "session")+" today"+did)
		verdicts = append(verdicts, sessionsWho(nWarned)+did)
	}
	if nAsked > 0 && nWarned > 0 {
		for i := range names {
			if asked[i] {
				names[i] += " (asked)"
			}
		}
	}
	value := "warn — " + strings.Join(parts, ", and ") + ": " + strings.Join(names, " · ")
	switch {
	case sf == plugin.SurfaceTUI && len(names) == 1:
		value += " — press s, then enter on it"
	case sf == plugin.SurfaceTUI:
		value += " — press s, then enter on one"
	case len(names) == 1:
		value += " — `" + sf.Call("agent.session.show", plugin.Arg{Name: "session", Value: ids[0], Positional: true}) +
			"` shows its calls"
	default:
		value += " — `" + sf.Call("agent.session.list") + "` marks them"
	}
	found.Warn(strings.Join(verdicts, ", and "))
	return activityRow{Pair: view.Pair{Key: "rule of two", Value: value}}, true
}

// toldRow is the overview's row on what the rules told the person of before a
// call today: each rule's count, and the sessions the calls were in. Where the
// CLI shows nothing a hook says before a call — Copilot CLI, Antigravity — it
// is the first place the person hears of one. It asks nothing of them, since
// the call was theirs to stop in their CLI or has run, so it never turns the
// status to warn. The rule of two has its own row, and the nudge was said to
// the agent, about rta's tools; a call before midnight is yesterday's, though
// its session runs on.
func toldRow(sf plugin.Surface, tile bool, today []activity.Session, projects projectNames, midnight, now time.Time) (activityRow, bool) {
	by := map[string]int{}
	var names, ids []string
	for _, s := range today {
		told := false
		for _, e := range s.Timeline {
			if e.Event != activity.EventCall || e.At.Before(midnight) {
				continue
			}
			for _, rule := range e.ToldBy() {
				if rule == config.RuleOfTwo || rule == config.RuleNudge {
					continue
				}
				by[rule]++
				told = true
			}
		}
		if told {
			names, ids = append(names, sessionName(s, projects, tile, now)), append(ids, short(s.ID))
		}
	}
	if len(by) == 0 {
		return activityRow{}, false
	}
	if tile {
		return activityRow{Pair: view.Pair{Key: "told", Value: toldByRule(by)}}, true
	}
	// One session is named, with what shows its calls. Several are counted:
	// the row asks nothing of the person, and six names of one CLI in one
	// project say less than their count.
	value := toldByRule(by) + " today"
	switch {
	case len(names) == 1 && sf == plugin.SurfaceTUI:
		value += " — " + names[0] + " — press s, then enter on it"
	case len(names) == 1:
		value += " — " + names[0] + " — `" +
			sf.Call("agent.session.show", plugin.Arg{Name: "session", Value: ids[0], Positional: true}) + "` shows its calls"
	case sf == plugin.SurfaceTUI:
		value += ", in " + format.CountOf(len(names), "session") + " — press s for them"
	default:
		value += ", in " + format.CountOf(len(names), "session") + " — `" + sf.Call("agent.session.list") + "` lists them"
	}
	return activityRow{Pair: view.Pair{Key: "told", Value: value}}, true
}

// sessionsWho is n sessions as the subject of a sentence: "a session", "2
// sessions".
func sessionsWho(n int) string {
	if n == 1 {
		return "a session"
	}
	return strconv.Itoa(n) + " sessions"
}

// perCLICounts is how many sessions each CLI ran: "Claude Code 2 · GitHub
// Copilot CLI 1", the busiest first.
func perCLICounts(t tally) string {
	labels := make([]string, 0, len(t))
	for l := range t {
		labels = append(labels, l)
	}
	sort.Slice(labels, func(i, j int) bool {
		if t[labels[i]] != t[labels[j]] {
			return t[labels[i]] > t[labels[j]]
		}
		return labels[i] < labels[j]
	})
	parts := make([]string, len(labels))
	for i, l := range labels {
		parts[i] = l + " " + strconv.Itoa(t[l])
	}
	return strings.Join(parts, " · ")
}

// hooksRow is the overview's row about hooks on disk that are not what this
// rta wrote — edited, out of date, or recording where this rta does not read
// — and hooks that are, in a CLI that ran since they last reported it: read
// the way `rta hook status` reads them (hook.Conditions), with what fixes
// each on a page and the problem in a word on a tile. Nothing to say is no
// row: a CLI without hooks is a choice, and status is where it is listed.
func hooksRow(sf plugin.Surface, tile bool, now time.Time, found *verdict.Verdict) (activityRow, bool) {
	p, err := hook.HostParams(true)
	if err != nil {
		return activityRow{}, false
	}
	rec, err := hook.LoadRecord(p.DataDir)
	if err != nil {
		found.Warn("the record of rta's hooks could not be read")
		return activityRow{Pair: view.Pair{Key: "hooks", Value: view.CouldNotRead(err.Error())}}, true
	}
	env := hook.HostEnv()
	// Whether a CLI is on PATH changes no row here, only a problem with the
	// files on disk does; a CLI that is not found reads as one with no hooks.
	env.LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	conds, err := hook.Conditions(env, p, rec)
	if err != nil {
		return activityRow{}, false
	}
	used, heard := usedUnheard(env, p.DataDir, conds, now)
	var problems, wrong, quiet []string
	for _, c := range conds {
		name, label := c.CLI.Name, c.CLI.Label
		var problem, fix string
		unheard := false
		health := c.Health()
		yours := c.Yours(env)
		switch {
		case yours != "" && (health == hook.Elsewhere || health == hook.Outdated):
			// The person's own hooks file: theirs to change, never to delete.
			problem = "out of date"
			fix = fmt.Sprintf("%s's entries in %s are out of date: `rta hook install %s` says what to put in their place",
				label, yours, name)
		case health == hook.Elsewhere:
			problem = "records elsewhere"
			fix = fmt.Sprintf("%s's hooks record to %s, which this rta does not read: `RTA_DATA_DIR=%s rta hook uninstall %s`, then `rta hook install %s`",
				label, env.Shown(c.RecordsTo), c.RecordsTo, name, name)
		case health == hook.Edited:
			problem = "edited"
			fix = fmt.Sprintf("%s's %s was edited since rta wrote it: delete it, then `rta hook install %s`",
				label, format.And(c.Edited(env)), name)
		case health == hook.Outdated:
			problem = "out of date"
			fix = fmt.Sprintf("%s's hooks are out of date: `rta hook install %s`", label, name)
		case c.Unheard(used[name], heard[name].Last):
			problem, unheard = "not reporting", true
			fix = c.UnheardLine(used[name], heard[name].Last) + " — " + c.CLI.Install.Unheard.Hint
		default:
			continue
		}
		if unheard {
			quiet = append(quiet, label)
		} else {
			wrong = append(wrong, label)
		}
		if tile {
			problems = append(problems, label+" "+problem)
		} else {
			problems = append(problems, fix)
		}
	}
	if len(problems) == 0 {
		return activityRow{}, false
	}
	switch {
	case tile:
		found.Warn("hooks")
	case len(wrong) > 0:
		found.Warn(format.And(wrong) + "'s hooks are not what rta wrote")
	case len(quiet) == 1:
		found.Warn(quiet[0] + " ran, and its hooks did not report it")
	default:
		found.Warn(format.And(quiet) + " ran, and their hooks did not report them")
	}
	return activityRow{Pair: view.Pair{Key: "hooks", Value: "warn — " + strings.Join(problems, "; ")}}, true
}

// usedUnheard is when each CLI whose hooks are installed was last used, for
// those used since the hooks were written, and when their hooks last reported
// them: the record is read only for such a CLI, and from no further back than
// the oldest of their installs, so an overview of CLIs that report costs a
// look at their sessions and nothing more. A record that does not read is
// none here: the activity row says it.
func usedUnheard(env hook.Env, dataDir string, conds []hook.Condition, now time.Time) (map[string]time.Time, map[string]activity.Heard) {
	used := map[string]time.Time{}
	var names []string
	var from time.Time
	for _, c := range conds {
		if c.Health() != hook.Installed {
			continue
		}
		u := c.CLI.LastUsed(env)
		if !c.Unheard(u, time.Time{}) {
			continue
		}
		used[c.CLI.Name] = u
		names = append(names, c.CLI.Name)
		if from.IsZero() || c.Since.Before(from) {
			from = c.Since
		}
	}
	if len(names) == 0 {
		return used, nil
	}
	heard, err := activity.LastHeard(dataDir, names, from, now)
	if err != nil {
		return nil, nil
	}
	return used, heard
}
