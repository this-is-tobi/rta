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

	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/plans"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/internal/textclean"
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
	codeSessionCall       = "agent.session.call"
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

// timelineRows is how many of a session's latest entries its page shows until it
// is asked for more, and touchedKey the key that keeps those that touched
// something.
const (
	timelineRows = 100
	touchedKey   = "T"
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
				"touched (untrusted input, a secret, a reach outward; `rule of two` and how many calls " +
				"reached outward after the other two, or tried to where none has a result, or `rule of two · asked` " +
				"when rta asked you before a send — a heuristic, which blocks nothing), and when it last " +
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
					Help: "only sessions that spoke after this: `today`, a span like `2h` or `3d`, or a date like 2026-08-30; " +
						"a row counts and marks what its session did since then"},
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
				"the model, when it ran and in which permission mode; the rule of two — whether a call " +
				"reached outward after it had taken in untrusted input and touched a secret, how many " +
				"calls did each and the first of them, the latest that reached outward after the other " +
				"two, and the sends rta asked or told you about before they ran, with what came of each " +
				"(Meta's Agents Rule of Two — a heuristic read from what the CLI reported, which blocks " +
				"nothing); what it did — its calls by kind, the files it edited most, the commands it ran " +
				"most, the hosts it reached, and how many calls each of `rta hook rules` told of; its calls to " +
				"rta's own MCP server as rta's sealed record has " +
				"them — how many the record holds, how rta decided each, the stored values they " +
				"handed the agent, the server that answered; and the timeline, each prompt's title " +
				"over the calls that answered it, with how each ended — asked first where rta asked, " +
				"refused or declined where rta's record says so — what it touched and the rules that told of " +
				"it, and how long it took. On a screen a command is shown from the first in it that does " +
				"something, past the cd and the assignments before it. The latest `limit` entries; `touched` " +
				"keeps the calls that touched one of the three, that were read in part or that a rule answered, " +
				"and `detail` adds the tool each call named. Enter opens a call. The id " +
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
				{Name: "limit", Type: plugin.Int, Default: timelineRows, Min: 1, Max: maxRows,
					Help: "how many of the timeline's latest entries to show"},
				{Name: "touched", Type: plugin.Bool,
					Help: "only the calls that took in untrusted input, touched a secret or reached outward, that were read in part or that a rule answered"},
			},
			// Bare, as the list's own is: the row is the call.
			Actions: []plugin.Action{
				{Key: "enter", Label: "show", Target: "agent.session.call", Source: plugin.ActionRow, Section: sendsSection, Bare: true},
				{Key: "enter", Label: "show", Target: "agent.session.call", Source: plugin.ActionRow, Section: timelineSection, Bare: true},
			},
			Toggles: []plugin.Toggle{{Key: touchedKey, Label: "only what touched", Input: "touched"}},
			Run:     runSessionShow,
		},
		sessionCallCapability(),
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
	all := activity.Sessions(events)
	var matching []activity.Session
	for _, s := range all {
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
	table := sessionTable(shown, refsOf(shown, all), projects, marks, costs, now, detail)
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
		table.Warnings = append(table.Warnings, skippedLines(skipped))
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

// skippedLines says that n lines of the record are missing from a view of it.
func skippedLines(n int) view.Error {
	return view.Error{Code: codeSessionSkipped,
		Message: format.CountOf(n, "line") + " of the record could not be read, and what " +
			format.Plural(n, "it said is", "they said is") + " not here"}
}

// sessionTable is the list of sessions, refs[i] being what names the i-th in it,
// marks[i] what it touched, and costs what each spent, by CLI and session id: with none for any of
// them, there is no Cost column.
func sessionTable(sessions []activity.Session, refs []string, projects projectNames, marks []touched,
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
	mode, marked := 3, 3
	if slices.ContainsFunc(sessions, checksOff) {
		mode = 1
	}
	if slices.ContainsFunc(marks, func(m touched) bool { return m.inOrder || m.asked > 0 }) {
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
		{Name: "Touched", Kind: view.KindStatus, Priority: marked},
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
			id = refs[i]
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
			view.Plain(projects.of(s.Cwd)),
			view.Count(s.Turns),
			view.Count(s.Calls),
		}
		if withCost {
			cells = append(cells, costCell(costs[[2]string{s.CLI, s.ID}]))
		}
		cells = append(cells, []view.Cell{
			failedCell(s),
			view.Plain(did),
			view.Plain(modesOf(s)),
			marks[i].cell(),
			view.Time(last, s.Last),
		}...)
		if detail {
			cwd := ""
			if s.Cwd != "" {
				cwd = shownPath(env, s.Cwd)
			}
			cells = append(cells, view.Plain(cwd), view.Plain(s.Model))
		}
		t.Add(cells...)
	}
	return t
}

func runSessionShow(_ context.Context, req plugin.Request) (view.View, error) {
	now := time.Now()
	name := strings.TrimSpace(req.String("session"))
	found, verr := findSession(req.Surface(), name, now)
	if verr != nil {
		if verr.Code == codeSessionNotFound {
			if page, ok := fromHistory(req, name, now); ok {
				return page, nil
			}
		}
		return nil, verr.WithInput("session")
	}
	s := found.Session
	limit := req.Int("limit")
	if limit <= 0 {
		limit = timelineRows
	}
	detail := req.Bool("detail")
	section, part := rtasPart(req.Surface(), s, now)
	at := placesOf(projectNames{})
	marks := touchedBy(s, part, at)
	marks.lost = found.lost
	sections := []view.Section{{ID: "session", Title: "The session", View: view.Text{Body: sessionHead(s, now, detail)}}}
	// Before what it did: whether the session is one to look into is what a
	// person opens the page to know.
	for _, rule := range []*view.Section{ruleOfTwo(s, marks, part.Rows, at), sentAfterBoth(req.Surface(), found, marks, part.Rows, at, now)} {
		if rule != nil {
			sections = append(sections, *rule)
		}
	}
	sections = append(sections, view.Section{ID: "did", Title: "What it did", View: whatItDid(s, marks, part.Rows, callHint(req, found))})
	if section != nil {
		sections = append(sections, *section)
	}
	if fig, _ := tallyFor(req, now, pageBudget); fig.tally != nil {
		snaps, _ := plans.Load(paths.Data()) // the plan line is left out when they cannot be read
		sections = append(sections, usageSections(s, fig.tally.Rows(time.Time{}), fig.prices, snaps, now)...)
	}
	only := req.Bool("touched")
	title := "Timeline"
	if only {
		title = "Timeline — only the calls that touched something"
	}
	sections = append(sections, view.Section{ID: timelineSection, Title: title,
		View: timeline(req.Surface(), s, timelineOf{limit: limit, detail: detail, only: only, whole: !compact.For(req),
			exact: stdio.MachineReadable(),
			rows:  part.Rows, per: marks.per}, now)})
	return view.Sections{Items: sections, Warnings: found.warnings()}, nil
}

// foundSession is a session the record was read for: ref is the shortest name the
// views give it that finds it and no other, and lost how many lines that name it
// could not be read.
type foundSession struct {
	activity.Session
	ref  string
	lost int
}

func (f foundSession) warnings() []view.Error {
	if f.lost == 0 {
		return nil
	}
	return []view.Error{skippedLines(f.lost)}
}

// refsOf is what names each of sessions among all of them: its short id, or the
// whole of it where that starts another's too.
func refsOf(sessions, all []activity.Session) []string {
	ids := make([]string, len(all))
	for i, s := range all {
		ids[i] = s.ID
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	out := make([]string, len(sessions))
	for i, s := range sessions {
		out[i] = short(s.ID)
		// Those that start with it stand together, from where it would.
		if at, _ := slices.BinarySearch(ids, out[i]); at+1 < len(ids) && strings.HasPrefix(ids[at+1], out[i]) {
			out[i] = s.ID
		}
	}
	return out
}

// findSession is the session an id names: the one whose id it is, else the
// one whose id it starts, and the latest when it is empty or when two CLIs gave
// theirs the same id. Whole, however it was named: its calls are numbered from its
// first, and what it touched then counts.
func findSession(sf plugin.Surface, prefix string, now time.Time) (foundSession, *view.Error) {
	dir, from := paths.Data(), now.Add(-kept())
	if prefix == "" {
		// A week first, which is where the latest is unless the CLIs have been
		// quiet for longer, and the whole record only then.
		week := now.AddDate(0, 0, -7)
		if week.Before(from) {
			week = from
		}
		events, lost, err := activity.Read(dir, week, now)
		if err == nil && len(events) == 0 && week.After(from) {
			events, lost, err = activity.Read(dir, from, now)
		}
		if err != nil {
			return foundSession{}, unreadableSession(err)
		}
		sessions := activity.Sessions(events)
		if len(sessions) == 0 {
			return foundSession{}, view.Errorf(codeSessionNotFound, "the record holds no session yet").
				WithHint("`rta hook install` puts rta's hooks into the AI CLIs found here")
		}
		latest := latestOf(sessions)
		// The week may have only the end of it, and a line that could not be read
		// may be another's: its own lines are read then, and not each time, since
		// that is the whole record searched.
		if beginsWith(latest) && lost == 0 {
			return foundSession{Session: latest, ref: refsOf([]activity.Session{latest}, sessions)[0]}, nil
		}
		prefix = latest.ID
	}
	// Read by the start of the id the views show, so that the others that start
	// alike are known and the name given back finds this one.
	events, lost, err := activity.ReadSession(dir, short(prefix), from, now)
	if err != nil {
		return foundSession{}, unreadableSession(err)
	}
	alike := activity.Sessions(events)
	matches := slices.DeleteFunc(slices.Clone(alike), func(s activity.Session) bool { return !strings.HasPrefix(s.ID, prefix) })
	if exact := slices.DeleteFunc(slices.Clone(alike), func(s activity.Session) bool { return s.ID != prefix }); len(exact) > 0 {
		matches = exact
	}
	if len(matches) > 1 && !slices.ContainsFunc(matches, func(s activity.Session) bool { return s.ID != matches[0].ID }) {
		matches = []activity.Session{latestOf(matches)}
	}
	switch len(matches) {
	case 0:
		return foundSession{}, view.Errorf(codeSessionNotFound,
			"no session in the record starts with %q", prefix).
			WithHint(sf.CapabilityName("agent.session.list") + " lists them; the record keeps " + daysOf(kept()))
	case 1:
		return foundSession{Session: matches[0], ref: refsOf(matches, alike)[0], lost: lost}, nil
	}
	names := make([]string, 0, min(len(matches), 5))
	projects := projectNames{}
	for _, s := range matches[:min(len(matches), 5)] {
		names = append(names, fmt.Sprintf("%s (%s in %s, %s)", s.ID, labelOf(s.CLI), orDash(projects.of(s.Cwd)), format.ClockAt(s.Started, now)))
	}
	if more := len(matches) - len(names); more > 0 {
		names = append(names, format.Count(more, "other", "others"))
	}
	return foundSession{}, view.Errorf(codeSessionAmbiguous,
		"%q starts %d sessions: %s", prefix, len(matches), format.And(names)).
		WithHint("give more of the id")
}

// latestOf is the one of sessions that spoke last.
func latestOf(sessions []activity.Session) activity.Session {
	return slices.MaxFunc(sessions, func(a, b activity.Session) int { return a.Last.Compare(b.Last) })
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
		line += " in " + (projectNames{}).of(s.Cwd) + " (" + shownPath(hook.HostEnv(), s.Cwd) + ")"
	}
	if s.Model != "" {
		line += " · " + s.Model
	}
	end, until := endOf(s, now), s.Last
	if s.Live(now) {
		end, until = "now", now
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

// endOf is when s last spoke, as it reads beside when it started.
func endOf(s activity.Session, now time.Time) string {
	switch {
	case sameDay(s.Started, s.Last):
		return s.Last.Local().Format("15:04")
	case sameDay(s.Last, now):
		// A time alone is today's everywhere else, and beside a start on another
		// day it reads as that day's.
		return s.Last.Local().Format("Jan 2 15:04")
	}
	return format.ClockAt(s.Last, now)
}

// whatItDid is the session in counts: its calls by kind, the files, the
// commands and the hosts it came back to most, and how many of its calls took
// in untrusted input, touched a secret and reached outward, as marks has it. rows
// are rta's record of its calls, by their index in the timeline.
func whatItDid(s activity.Session, marks touched, rows map[int]agentlog.Brief, hint string) view.KeyValue {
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
		calls += hint
	}
	kv.Pairs = append(kv.Pairs, view.Pair{Key: "calls", Value: calls, Figure: "calls"})
	kv.Pairs = append(kv.Pairs, askedPairs(s, rows, kv.Numbers)...)
	edited, ran, reached := tally{}, tally{}, tally{}
	for _, e := range s.Timeline {
		if e.Event != activity.EventCall || e.Subject == "" {
			continue
		}
		switch e.Kind {
		case activity.KindEdit:
			edited.add(e.Subject)
		case activity.KindShell:
			ran.add(hook.Program(e.Subject))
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
	return kv
}

// askedPairs are the page's lines on the calls rta asked or told about, and
// their counts into numbers: how many sends it asked about and what came of
// them, each outcome under the word the timeline gives it, and how many calls
// a rule told of, with each rule's count. The numbers are there at 0 too, for
// every rule, so that a program reads the same shape from every session.
func askedPairs(s activity.Session, rows map[int]agentlog.Brief, numbers map[string]float64) []view.Pair {
	asked, _ := asksOf(s)
	told, by := tellsOf(s)
	came := map[string]int{}
	for _, i := range asked {
		came[askCameTo(s.Timeline[i], rows[i])]++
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

// timelineOf is what a timeline is drawn from beside its session: how many of
// its latest entries, whether with the tool each call named, whether only the
// calls that touched something or that a rule answered, whether their commands
// whole, for a reader that is not a person, and whether exactly as they were
// recorded, for a program; with rta's record of the calls, and what each touched,
// by their index in the session's timeline.
type timelineOf struct {
	limit                      int
	detail, only, whole, exact bool
	rows                       map[int]agentlog.Brief
	per                        map[int]hook.Reach
}

// timeline is the session's entries, oldest first, the latest limit of them:
// each prompt a row of its own, its title quoted, over the calls that
// answered it. A turn's ordinary end is the next prompt and has no row; one
// that failed or was interrupted does. A call to rta that its record says was
// refused says so, which its CLI saw only as an error: rows are rta's record
// of the calls, by their index in the timeline. In a session that touched any
// of untrusted input, a secret or a reach outward, each call says which, from
// per by the same index, that it was read in part where it was longer than the
// hook reads or runs a script that is not in it, then the rules that told of it before it ran; a session no call
// of which touched anything has the column for either of those alone.
// A narrow screen gives it up after how long each call took and before the
// call's number, since the page's rule of two section cites the calls that
// matter, by their number, and What it did counts the tells.
func timeline(sf plugin.Surface, s activity.Session, of timelineOf, now time.Time) view.Table {
	columns := []view.Column{
		{Name: "Time", Kind: view.KindTimestamp},
		{Name: "What"},
		{Name: "Subject", Role: view.RoleTitle},
		{Name: "Outcome", Kind: view.KindStatus},
		// Given up first: the call's own page has it.
		{Name: "Took", Kind: view.KindDuration, Priority: 3},
	}
	told, _ := tellsOf(s)
	marked := len(of.per) > 0 || told > 0 || slices.ContainsFunc(s.Timeline, readInPart)
	if marked {
		c := view.Column{Name: "Touched", Priority: 2}
		if of.only {
			c.Priority = 0 // what the rows were kept for
		}
		columns = append(columns, c)
	}
	if of.detail {
		// Before how long each took: the call's own page has it too, and only the
		// whole timeline does.
		columns = append(columns, view.Column{Name: "Tool", Priority: 4})
	}
	columns = append(columns, callColumn)
	layout := secondsLayout(s)
	cli, _ := hook.Find(s.CLI)
	numbers, open := callNumbers(s), openFrom(s, now)
	cells := make([][]view.Cell, 0, len(s.Timeline))
	// The prompt over the calls kept, held until one of them is.
	var prompt []view.Cell
	for i, e := range s.Timeline {
		what, subject, outcome := e.Event, e.Subject, view.Status(e.Outcome, "")
		switch e.Event {
		case activity.EventSessionStart:
			what, subject = "start", cli.Starts.Say(e.Reason)
			if e.Title != "" {
				subject = strings.TrimSpace(subject + ` "` + e.Title + `"`)
			}
		case activity.EventPrompt:
			what = "prompt"
			if e.Title != "" {
				subject = `"` + e.Title + `"`
			}
		case activity.EventCall:
			what, outcome = e.Kind, outcomeCell(e, of.rows[i], i >= open)
			if !of.whole {
				subject = doneBy(e)
			}
		case activity.EventTurnEnd:
			switch {
			case e.Reason == activity.ReasonInterrupt:
				what, outcome = "turn", view.Plain(activity.OutcomeStopped)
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
			what, subject = "end", cli.Ends.Say(e.Reason)
		}
		if !of.exact {
			subject = hook.WrittenOut(subject)
		}
		took := view.Plain("")
		if e.Millis > 0 {
			d := time.Duration(e.Millis) * time.Millisecond
			took = view.Duration(tookText(d), d)
		}
		row := []view.Cell{
			view.Time(e.At.Local().Format(layout), e.At),
			view.Plain(what),
			view.Plain(subject),
			outcome,
			took,
		}
		if marked {
			var reach []string
			if r := of.per[i]; r != 0 {
				reach = append(reach, r.String())
			}
			if readInPart(e) {
				reach = append(reach, "read in part")
			}
			if words := toldCell(e); words != "" {
				reach = append(reach, words)
			}
			row = append(row, view.Plain(strings.Join(reach, " · ")))
		}
		if of.detail {
			row = append(row, view.Plain(e.Tool))
		}
		row = append(row, callCell(s, numbers[i]))
		if of.only {
			if e.Event == activity.EventPrompt {
				prompt = row
			}
			if e.Event != activity.EventCall || (of.per[i] == 0 && len(e.Answers) == 0 && !readInPart(e)) {
				continue
			}
			if prompt != nil {
				cells, prompt = append(cells, prompt), nil
			}
		}
		cells = append(cells, row)
	}
	t := view.Table{Columns: columns, Tail: true, Total: len(cells)}
	if of.only {
		t.Empty = "no call took in untrusted input, touched a secret, reached outward or was answered by a rule"
	}
	for _, r := range cells[max(0, len(cells)-of.limit):] {
		t.Add(r...)
	}
	if hidden := len(cells) - of.limit; hidden > 0 {
		t.Warnings = append(t.Warnings, view.Error{Code: codeSessionEarlier, Advisory: true,
			Message: format.Count(hidden, "earlier event is", "earlier events are") + " not shown",
			Hint:    moreHint(sf, len(cells))})
	}
	return t
}

// askedOutcome is the timeline's outcome for call e when a rule asked about it,
// "asked → ran" and the like, and how it is graded: by what it came to where
// it failed or rta's record refused it, which outcome says in place of the CLI's
// own word, else for the ask, which is a warning. Any other call keeps
// outcome, graded as its own text is.
func askedOutcome(e activity.Entry, outcome string) (text string, graded view.Grade) {
	switch {
	case !e.Asked():
		return outcome, ""
	case outcome == "":
		return "asked · no result", view.GradeWarn
	case outcome != e.Outcome || outcome == activity.OutcomeFailed:
		return "asked → " + outcome, view.GradeOf(outcome)
	}
	return "asked → " + cameTo(outcome), view.GradeWarn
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

// failedCell is a session's count of failed calls, or nothing when none is
// known to have failed and some ended without their CLI saying how: a 0 there
// would claim that nothing failed.
func failedCell(s activity.Session) view.Cell {
	if s.Failed == 0 && s.Untold > 0 {
		return view.Plain("")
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
	inorder.By(modes, func(a, b string) int {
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

// project is a session's: its name as a page shows it (textclean.Name), since a
// directory can be called anything, and where it starts.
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
	found := project{name: textclean.Name(filepath.Base(root)), root: root}
	p[cwd] = found
	return found
}

// shownPath is a path the record holds, as a page shows it: from ~, and quoted
// when its name would not read as it is.
func shownPath(env hook.Env, p string) string { return textclean.Name(env.Shown(p)) }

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

// orDash is s in a sentence, or the mark for none. A cell with nothing in it is left empty:
// what that is drawn as is the renderer's to say.
func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// cliRows are the overview's rows about the AI CLIs' own hooks: what asks for
// something — a session that reached outward after it took in untrusted input
// and touched a secret, one that ran with its permission checks off, hooks
// that are not what this rta wrote — the activity, what the live sessions are
// doing, and what the rules told the person of, each only when it has
// something to say; under detail the activity row also when it has not, to say
// how to start the record.
type cliRows struct {
	warns    []activityRow
	activity *activityRow
	doing    []activityRow
	told     *activityRow
	numbers  map[string]float64
}

func readCLIRows(sf plugin.Surface, tile, detail bool, now time.Time, found *view.Verdict) cliRows {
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
	var today, live []activity.Session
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
		if s.Live(now) {
			live = append(live, s)
		}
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
		value, liveNow := "", ""
		if len(live) > 0 {
			liveNow = ", " + strconv.Itoa(len(live)) + " live"
		}
		if tile {
			// The row's own trend is the calls of the hour, and the rows under it
			// say which CLI: what is left to count is short enough not to be cut.
			if len(live) > 0 {
				value = strconv.Itoa(len(live)) + " live · "
			}
			value += strconv.Itoa(len(today)) + " today · " + format.CountOf(callsHour, "call") + "/h"
		} else if len(perCLI) == 1 {
			for label := range perCLI {
				value = format.Count(len(today), label+" session", label+" sessions") + " today" + liveNow
			}
		} else {
			value = format.CountOf(len(today), "session") + " today" + liveNow + " · " + perCLICounts(perCLI)
		}
		if !tile {
			value += " · " + format.CountOf(callsToday, "call") + ", " + strconv.Itoa(callsHour) +
				" in the last hour · last " + format.Ago(last)
		}
		out.activity = &activityRow{Pair: view.Pair{Key: "in your CLIs", Value: value, Figure: "cli_calls_hour"}}
		out.numbers = map[string]float64{"cli_calls_hour": float64(callsHour)}
		out.doing = doingRows(tile, detail, live, projects, now)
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
func ruleOfTwoRow(sf plugin.Surface, tile bool, today []activity.Session, projects projectNames, now time.Time, found *view.Verdict) (activityRow, bool) {
	marks, _ := touchedAll(today, placesOf(projects), now)
	refs := refsOf(today, today)
	var names, ids []string
	var asked []bool
	nAsked, sent := 0, 0
	for i, s := range today {
		if marks[i].asked == 0 && !marks[i].inOrder {
			continue
		}
		names, ids = append(names, sessionName(s, projects, tile, now)), append(ids, refs[i])
		asked = append(asked, marks[i].asked > 0)
		switch {
		case marks[i].asked > 0:
			nAsked++
		case marks[i].tried < len(marks[i].sends):
			sent++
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
	tried := nWarned - sent
	did, counted := " reached outward", sent
	if sent == 0 {
		did, counted = " tried to reach outward", tried
	}
	did += " after " + format.Plural(counted, "it", "they") + " took in untrusted input and touched a secret"
	if sent > 0 && tried > 0 {
		did += ", and " + strconv.Itoa(tried) + " tried to"
	}
	var parts, verdicts []string
	if nAsked > 0 {
		parts = append(parts, format.CountOf(nAsked, "session")+" today asked you before a send")
		verdicts = append(verdicts, sessionsWho(nAsked)+" asked you before a send")
	}
	switch {
	case nWarned > 0 && nAsked > 0:
		parts = append(parts, strconv.Itoa(counted)+did)
		verdicts = append(verdicts, sessionsWho(counted)+did)
	case nWarned > 0:
		parts = append(parts, format.CountOf(counted, "session")+" today"+did)
		verdicts = append(verdicts, sessionsWho(counted)+did)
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
	refs := refsOf(today, today)
	by := map[string]int{}
	var names, ids []string
	for i, s := range today {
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
			names, ids = append(names, sessionName(s, projects, tile, now)), append(ids, refs[i])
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
// — hooks that are, in a CLI that ran since they last reported it, and hooks
// whose rules are in a configuration that does not read: read
// the way `rta hook status` reads them (hook.Conditions), with what fixes
// each on a page and the problem in a word on a tile. Nothing to say is no
// row: a CLI without hooks is a choice, and status is where it is listed.
func hooksRow(sf plugin.Surface, tile bool, now time.Time, found *view.Verdict) (activityRow, bool) {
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
	var problems, wrong, quiet, unruled []string
	for _, c := range conds {
		name, label := c.CLI.Name, c.CLI.Label
		var problem, fix string
		into := &wrong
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
			problem, into = "not reporting", &quiet
			fix = c.UnheardLine(used[name], heard[name].Last) + " — " + c.CLI.Install.Unheard.Hint
		case c.RulesUnread:
			problem, into = "rules not read", &unruled
		default:
			continue
		}
		*into = append(*into, label)
		if tile {
			problems = append(problems, label+" "+problem)
		} else if fix != "" {
			problems = append(problems, fix)
		}
	}
	// One file is what is wrong in all of them, so a page says it once.
	if len(unruled) > 0 && !tile {
		problems = append(problems, "the configuration does not read, so a session that starts now in "+
			format.Or(unruled)+" has none of rta's rules on: `rta config check` says why")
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
	case len(quiet) > 0:
		found.Warn(format.And(quiet) + " ran, and their hooks did not report them")
	default:
		found.Warn("which rules " + format.And(unruled) + "'s hooks answer with could not be read")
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
