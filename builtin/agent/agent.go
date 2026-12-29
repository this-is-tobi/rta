// Package agent is the operator's view of what AI agents are doing with
// rta: what they asked for and got (the ledger), what they are asking for
// right now (parked requests), and the answer.
//
// **None of it is reachable by an agent.** Every capability here is
// HumanOnly — never registered as an MCP tool, reads included — and that is
// stronger than NeedsGrant on purpose. An agent that could approve its own parked request would make
// the mechanism theatre — the precedent grant.allow/grant.revoke already
// set — and one that could read the ledger could enumerate the operator's
// other agents, their profiles and their records, which is the inventory
// disclosure InputSchema already refuses to hand out. The right answer to
// both is not "with permission" but "not here".
//
// It is its own namespace rather than more of `grant` because the objects
// differ. A grant is a standing policy a person writes; a pending request
// is a question an agent asked; the ledger is history. `rta grant list`
// answers what may happen, `rta agent log` answers what did.
package agent

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	rtagrant "github.com/this-is-tobi/rta/builtin/grant"
	"github.com/this-is-tobi/rta/builtin/internal/agentcall"
	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/builtin/internal/timefmt"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/lockdown"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// maxRows bounds a listing. The ledger is append-only and unbounded; a
// table is a thing somebody reads.
const maxRows = 500

// Plugin returns the agent plugin declaration.
// Plugin takes the catalogue, the artifact lookup and what the plugins declare
// that this rta refuses, for one verb: answering a parked call with a grant or a
// whole role goes through grant's own issue flow.
func Plugin(catalog func() []plugin.Capability, artifact func(string) (string, bool), refused rtagrant.RefusedBy) plugin.Plugin {
	return plugin.Plugin{
		Name:    "agent",
		Summary: "What AI agents asked rta for and got, what is waiting on you, and what your AI CLIs did",
		Capabilities: append([]plugin.Capability{
			{
				ID:      "agent.overview",
				Title:   "Agents",
				Summary: "Agent activity at a glance: recent calls, refusals, anything waiting",
				Description: "A verdict first (ok, warn or fail, a record that no longer verifies the worst of " +
					"them), then the last hour of calls that " +
					"arrived over MCP, the refusals told apart " +
					"by who can act on them — what needs your grant, what the agent got wrong — " +
					"how many requests are parked waiting for you to answer right now, and what each " +
					"live session of your AI CLIs is doing, as their hooks report it. The lines " +
					"that say nothing is the matter (nothing locked, no role standing) are left out " +
					"until they do, and `detail` lists them. With " +
					"`agent`: one agent's part of it. With " +
					"`detail`: the calls that wait, the grants the refusals of the hour ask for, who is " +
					"connected, and the chain's integrity, where the record lives and how big it is.",
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				Inputs:     []plugin.Field{agentField("only this agent's calls, servers and waiting requests")},
				HumanOnly:  true,
				// The tile says how many calls are waiting; these are the places to go
				// from there. `g` because l is navigation and every other letter in "log"
				// is spoken for. `w` is bare for the tile's own promise — "w to answer"
				// has to land on the queue, not on a form asking which remote
				// server this machine's own waiting calls are on. `L` opens the lock form
				// from the same screen you notice you need it on: another plugin's
				// capability, which is why it is never bare — what another plugin runs is
				// always read before it runs. `s` opens the sessions the
				// AI CLIs ran, bare like `w`: the list needs nothing a form would ask.
				//
				// The page holds the queue itself, so its rows answer there as they do on
				// `agent.pending`, whose declaration says why denying is one key and
				// approving is not. And a row of the grants the refusals ask for opens the
				// form that issues one, filled from the row: a grant is a decision a person
				// reads first, and how long it stands is theirs to say.
				Actions: []plugin.Action{
					{Key: "w", Label: "waiting", Target: "agent.pending", Bare: true},
					{Key: "g", Label: "log", Target: "agent.log"},
					{Key: "s", Label: "sessions", Target: "agent.session.list", Bare: true},
					{Key: "L", Label: "lock", Target: "lock.add"},
					{Key: "enter", Label: "show", Target: "agent.show", Source: plugin.ActionRow, Bare: true, Section: waitingSection},
					{Key: "a", Label: "approve", Target: "agent.approve", Source: plugin.ActionRow, Section: waitingSection},
					{Key: "d", Label: "deny", Target: "agent.deny", Source: plugin.ActionRow, Bare: true, Section: waitingSection},
					{Key: "a", Label: "allow", Target: "grant.allow", Source: plugin.ActionRow, Section: needsGrantSection,
						Seed: map[string]string{"from": "call", "scope": "record"}},
				},
				Run: runOverview(catalog),
			},
			{
				ID:      "agent.log",
				Title:   "Agent calls",
				Summary: "The record of what agents did — one line per call, refusals included",
				Description: "Every call that arrived over MCP: the capability, the records it named, " +
					"exactly as the call spelled them, the arguments (secrets masked), the profile, " +
					"what happened, and how it was authorized — no " +
					"grant needed, a standing grant, or you answering live. At a terminal each call " +
					"is one line — its number, when, what, the record, what became of it; `seq` opens " +
					"the call of that number as a page of its own, and `detail`, a pipe or a " +
					"machine format gives every field of every call. The file is chained, so " +
					"an edited or missing line is visible: `detail` verifies it and says where it " +
					"breaks. A call that handed the agent a stored value says `revealed`, never the " +
					"value, and `revealed` keeps only those. This is history and not policy; " +
					"`grant.list` is what may happen next.",
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				NoPreview:  true, // agent.overview is the tile; this is the page
				Inputs: []plugin.Field{
					{Name: "limit", Type: plugin.Int, Default: 30, Min: 1, Max: maxRows,
						Help: "how many of the most recent calls to show"},
					{Name: "refused", Type: plugin.Bool, Help: "only the calls rta would not make"},
					{Name: "revealed", Type: plugin.Bool, Help: "only the calls that handed the agent a stored value"},
					agentField("only this agent's calls"),
					{Name: "role", Type: plugin.String,
						Help: "only calls a grant of this role covered — what the dev role did today"},
					{Name: "session", Type: plugin.String,
						Help: "only one server's calls — the id `agent.overview` shows beside each connected client",
						Suggest: func(context.Context, plugin.Request) []string {
							open, _ := session.List()
							out := make([]string, 0, len(open))
							for _, s := range open {
								out = append(out, s.ID+"\t"+s.Agent+" "+s.Client)
							}
							return out
						}},
					{Name: "since", Type: plugin.String, Suggest: suggestSince,
						Help: "only calls after this: `today`, `yesterday`, a span like `2h` or `3d`, or a date like 2026-08-30"},
					{Name: "after", Type: plugin.Int, Min: 0,
						Help: "only calls after this `seq` — an exact cursor, for shipping the record somewhere"},
					{Name: "seq", Type: plugin.Int, Positional: true, Min: 1, Suggest: suggestCalls,
						Help: "one call, by its number: what was asked, what became of it and why"},
				},
				HumanOnly: true,
				// `a` is a parked call's letter and the overview's, and means here what it
				// means there: the grant this call lacked, read before it is issued. By the
				// call's number and not by its row, whose cells are an agent's words masked
				// and cut to be read (grant.allow's `from`). A call that lacked none answers
				// it with why.
				Actions: []plugin.Action{
					{Key: "enter", Label: "show", Target: "agent.log", Source: plugin.ActionRow, Bare: true},
					{Key: "a", Label: "allow", Target: "grant.allow", Source: plugin.ActionRow, Seed: map[string]string{"from": "seq"}},
				},
				Run: func(_ context.Context, req plugin.Request) (view.View, error) {
					return runLog(req, func(sf plugin.Surface, seq int64) bool {
						_, verr := rtagrant.Missing(sf, catalog, artifact, refused, seq, "")
						return verr == nil
					})
				},
			},
			{
				ID:      "agent.metrics",
				Summary: "The record as Prometheus metrics, for a dashboard and an alert",
				Description: "One command, the standard text exposition format, no listener and no " +
					"port: its output written to /var/lib/node_exporter/textfile_collector/rta.prom " +
					"on a timer is the whole integration. Calls by capability, agent, outcome and " +
					"how they were authorized; grants in force; calls parked waiting for you; and " +
					"whether the record's hash chain still verifies — which is the one worth an " +
					"alert, because a record that stops verifying is either a bug or somebody " +
					"editing it. Nothing is kept: every number is derived from the record, so it " +
					"is a number you could recompute. The Grafana stack's other half needs nothing " +
					"here — `agent.log` with `after`, as JSON, is already a cursor over an " +
					"append-only record, which is what a log shipper wants.",
				Safety:     plugin.Read,
				Idempotent: true,
				NoPreview:  true, // a full pass over the record is not a tile
				HumanOnly:  true,
				Run:        runMetrics(artifact),
			},
			{
				ID:      "agent.pending",
				Title:   "Waiting calls",
				Summary: "Calls parked right now, waiting for you to approve or deny",
				Description: "With `rta mcp serve --consent`, a call that needs a grant nobody " +
					"issued is parked instead of refused, and waits for you. Each row is one such " +
					"call: its id, what it wants, against which connection, and how long it will " +
					"keep waiting. Answer with `agent.approve` or `agent.deny`; a grant that covers it " +
					"lets it go on as well. " +
					"With `server` (a name from remotes.yaml): the same queue read from a " +
					"remote rta server as a signed operator call, your operator key's passphrase " +
					"asked first.",
				Safety:     plugin.Read,
				Idempotent: true,
				Inputs: []plugin.Field{
					{Name: "server", Type: plugin.String, Local: true, Remote: true,
						Help: "read a remote server's parked queue instead of this machine's (a name from remotes.yaml)"},
					operatorid.PassphraseField.OnlyWith("server"),
				},
				HumanOnly: true,
				// The consent queue, answerable from the screen the operator is already
				// looking at: a parked call is a question with exactly two answers, and
				// until now both of them lived in another terminal.
				//
				// `a` and `d` are the verbs' own initials, and the asymmetry between them
				// is the point. Deny is bare, so it runs on the keypress — the safe answer
				// is one key, and a denial the operator did not mean costs the agent a
				// retry. Approve is not, so the TUI opens its form (--ttl above all):
				// granting access stops for a confirmation, which is the direction that
				// cannot be taken back once a secret has been read. The asymmetry used to
				// fall out of the declarations alone — deny had no second input — until the
				// remote consent flow gave deny `--server` and a passphrase; now it is
				// declared here and pinned by the TUI's consent tests.
				//
				// `d` also means "done" on the task lists, and net.hosts.list avoided
				// exactly that overlap. It is deliberate here: this screen is a security
				// prompt rather than another list, both keys spell their own verb, and the
				// mistake the overlap could produce — denying a call meant to be approved —
				// is the recoverable one.
				//
				// enter is "show" on every list, and a parked call has more to show than a
				// row can hold — what it would actually do, most of all. Reading before
				// answering is the point, so the key that opens the detail is the one
				// already in everybody's fingers — and bare, because a form between the
				// list and the reading would teach people to answer without the reading.
				// `L` is the instant no: it opens the lock form beside the call that made
				// you want it, the agent filled in from the queue's own column so the name
				// the gate verifies is the one the call carried, not one retyped under
				// pressure. The TUI offers the credential of a call that has one beside it
				// (lockChoices), which one input read from one column cannot say.
				//
				// Live: a call parks, another expires, and the queue used to be current
				// only as a dashboard tile — opened, it showed the moment it was opened
				// until `r`.
				Actions: []plugin.Action{
					{Key: "enter", Label: "show", Target: "agent.show", Source: plugin.ActionRow, Bare: true},
					{Key: "a", Label: "approve", Target: "agent.approve", Source: plugin.ActionRow},
					{Key: "d", Label: "deny", Target: "agent.deny", Source: plugin.ActionRow, Bare: true},
					{Key: "L", Label: "lock", Target: "lock.add", Source: plugin.ActionRow, Seed: map[string]string{"name": "agent"}},
				},
				Live: true,
				Run:  runPending(catalog),
			},
			{
				ID:      "agent.show",
				Summary: "Everything about one parked call, including what it would do",
				Description: "The request in full: which capability, which record, against which " +
					"connection, every argument, and — for a destructive call rta could preview — " +
					"what running it would actually do, taken from the capability's own dry run. " +
					"That last part is the difference between approving an intention and approving " +
					"an outcome. For a kv call it also says when this shell has nothing that opens the " +
					"store, since approving would then release a call that fails. Answer with " +
					"`agent.approve` or `agent.deny`.",
				Safety:     plugin.Read,
				Idempotent: true,
				Inputs: []plugin.Field{
					{Name: "id", Type: plugin.String, Positional: true, Suggest: suggestPending(catalog),
						Help: "the request id from `agent.pending`; left out when exactly one call is waiting"},
					{Name: "server", Type: plugin.String, Local: true, Remote: true,
						Help: "the request is parked on this remote server (a name from remotes.yaml)"},
					operatorid.PassphraseField.OnlyWith("server"),
				},
				HumanOnly: true,
				// The two answers again from the detail page, so reading it does not mean
				// going back to the list to act on what you read.
				Actions: []plugin.Action{
					{Key: "a", Label: "approve", Target: "agent.approve", Source: plugin.ActionSelf},
					{Key: "d", Label: "deny", Target: "agent.deny", Source: plugin.ActionSelf, Bare: true},
					{Key: "L", Label: "lock", Target: "lock.add", Source: plugin.ActionSelf, Seed: map[string]string{"name": "agent"}},
				},
				Run: runShow(catalog),
			},
			{
				ID:      "agent.approve",
				Flash:   true,
				Summary: "Approve one parked call",
				Description: "Authorizes exactly the call the request names, and nothing else — " +
					"the agent's call proceeds, and no standing state is created. When the agent " +
					"sent the same call several times, one of them runs. At a terminal it " +
					"shows the call first — the capability, the record, the arguments and what its " +
					"dry run says it would do — and asks; `yes` and anything that is not a " +
					"terminal answer without asking. With `ttl` it " +
					"also issues the grants you would have typed (same target, same connection, one " +
					"for each record the call names and none wider), which is worth doing when the " +
					"same question is about to be asked five more times. Never reachable over MCP: " +
					"an agent that could answer its own request would make the whole mechanism " +
					"theatre. With `server`: answers " +
					"a call parked on a remote rta server as a signed operator call — every remote " +
					"answer costs your operator key's passphrase, one-shot included, because the " +
					"local one-shot's shell-equivalence argument does not travel a network.",
				Safety: plugin.Write,
				Scope:  "id",
				Inputs: []plugin.Field{
					{Name: "id", Type: plugin.String, Positional: true, Suggest: suggestPending(catalog),
						Help: "the request id from `agent.pending`; left out when exactly one call is waiting"},
					{Name: "ttl", Type: plugin.Duration, Min: "1s", Max: plugin.FormatDuration(grant.MaxTTL),
						Help: "also issue a standing grant for this long, such as 15m"},
					{Name: "role", Type: plugin.String, Suggest: rtagrant.SuggestRoles,
						Help: "also issue this whole role to the asking agent — the day's grants under one passphrase, then this call"},
					// One passphrase field serves both gates that can ask: the
					// local guard's (with --ttl), and — with --server — the
					// operator key's. Same name, same channels, same argv refusal.
					guard.PassphraseField,
					{Name: "server", Type: plugin.String, Local: true, Remote: true,
						Help: "the request is parked on this remote server (a name from remotes.yaml)"},
				},
				HumanOnly: true,
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return runApprove(ctx, req, catalog, artifact, refused)
				},
			},
			{
				ID:      "agent.deny",
				Flash:   true,
				Summary: "Deny one parked call",
				Description: "The agent's call is refused with your answer rather than with a " +
					"timeout, which is the difference between a model that stops and one that " +
					"retries. Never reachable over MCP. With `server`: denies a call parked " +
					"on a remote rta server, as a signed operator call.",
				Safety: plugin.Write,
				Scope:  "id",
				Inputs: []plugin.Field{
					{Name: "id", Type: plugin.String, Positional: true, Suggest: suggestPending(catalog),
						Help: "the request id from `agent.pending`; left out when exactly one call is waiting"},
					{Name: "server", Type: plugin.String, Local: true, Remote: true,
						Help: "the request is parked on this remote server (a name from remotes.yaml)"},
					operatorid.PassphraseField.OnlyWith("server"),
				},
				HumanOnly: true,
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return runDeny(ctx, req, catalog)
				},
			},
		}, append(sessionCapabilities(), usageCapabilities()...)...),
	}
}

// agentField is the filter every listing of this namespace offers for "what
// did claude do", completing from the names this machine has seen.
func agentField(help string) plugin.Field {
	return plugin.Field{Name: "agent", Type: plugin.String, Suggest: rtagrant.SuggestAgents, Help: help}
}

// suggestSince offers the spans a person asks the record for, beside the
// spellings the flag's help describes.
func suggestSince(context.Context, plugin.Request) []string {
	return []string{
		"1h\tthe last hour",
		"today\tsince midnight",
		"yesterday\tsince the start of yesterday",
		"3d\tthe last three days",
	}
}

func suggestPending(catalog func() []plugin.Capability) func(context.Context, plugin.Request) []string {
	return func(context.Context, plugin.Request) []string {
		reqs, err := consent.Pending()
		if err != nil || len(reqs) == 0 {
			return nil
		}
		return choices(catalog, reqs, "\t")
	}
}

// Connected is one short line naming every server a client has open right
// now — its --as name and how many calls it has made — and how many there
// are. Short on purpose: it sits on a dashboard tile forty cells wide, and
// a glance wants "claude is attached and has called twice", not a
// paragraph. What the client called itself, since when, and the session id
// are the detail page's table (connectedTable) and `rta agent log`'s column.
// Shared with `rta doctor`, so the two never describe presence in different
// words.
//
// Returns the error rather than folding it into "nothing connected" the way
// an empty session store also would: session.List failing (the store's
// permissions changed, a transient I/O error) and it succeeding with no
// server open are not the same fact, and "is anything attached" is the one
// question an operator opens this during an incident to ask.
func Connected() (string, int, error) { return connectedFor("") }

// connectedFor is Connected narrowed to one agent's servers, or to all of them
// for an empty name.
//
// Servers that run under one name are one entry: three windows of the same
// client are `claude ×3`, which is what an operator counting their clients
// means, and their session ids are the detail page's table. Written one
// "claude (1 call)" after another it read as three agents, or as one repeated
// by mistake.
func connectedFor(agent string) (string, int, error) {
	open, calls, err := openSessions()
	if err != nil {
		return "", 0, err
	}
	if agent != "" {
		open = slices.DeleteFunc(open, func(s session.Record) bool { return s.Agent != agent })
	}
	if len(open) == 0 {
		return "", 0, nil
	}
	type group struct{ servers, calls int }
	var order []string
	by := map[string]*group{}
	for _, s := range open {
		name := agentOf(s)
		g := by[name]
		if g == nil {
			g = &group{}
			by[name] = g
			order = append(order, name)
		}
		g.servers++
		g.calls += calls[s.ID]
	}
	parts := make([]string, 0, len(order))
	for _, name := range order {
		g := by[name]
		if g.servers > 1 {
			name += " ×" + strconv.Itoa(g.servers)
		}
		parts = append(parts, fmt.Sprintf("%s (%d %s)", name, g.calls, format.Plural(g.calls, "call", "calls")))
	}
	return fmt.Sprintf("%d — %s", len(open), strings.Join(parts, "; ")), len(open), nil
}

func openSessions() ([]session.Record, map[string]int, error) {
	open, err := session.List()
	if err != nil {
		return nil, nil, err
	}
	calls := map[string]int{}
	if len(open) > 0 {
		// Since the oldest open server started: every call of every open
		// session is inside that window, and nothing older matters here.
		// A second early: the record stamps entries to the second, and a
		// server's first call can land inside the second it started in.
		if entries, err := agentlog.Recent(open[0].Since.Add(-time.Second)); err == nil {
			for _, e := range entries {
				if e.Session != "" {
					calls[e.Session]++
				}
			}
		}
	}
	return open, calls, nil
}

func agentOf(s session.Record) string {
	if s.Agent == "" {
		return "(unnamed)"
	}
	return s.Agent
}

// connectedTable is presence in full, one row per open server. The record
// column is the file that server writes to: when it is not the one this
// process reads, that is the whole explanation for an empty log.
func connectedTable(agent string) (view.Table, error) {
	open, calls, err := openSessions()
	if err != nil {
		return view.Table{}, err
	}
	if agent != "" {
		open = slices.DeleteFunc(open, func(s session.Record) bool { return s.Agent != agent })
	}
	t := view.Table{Columns: []view.Column{
		{Name: "Agent"}, {Name: "Client"}, {Name: "Since", Kind: view.KindTimestamp},
		{Name: "Calls"}, {Name: "No Grant"}, {Name: "Roots"}, {Name: "Session"},
		{Name: "Directory"}, {Name: "Record"},
	}}
	for _, s := range open {
		// "asks" or "refuses" is the whole answer to "why did that call not
		// park", and it was in the client's config file and nowhere rta showed.
		missing := "refuses"
		if s.Consent {
			missing = "asks"
		}
		t.Add(view.Plain(agentOf(s)), view.Plain(s.Client), view.Ago(s.Since),
			view.Plain(strconv.Itoa(calls[s.ID])), view.Plain(missing), view.Plain(strings.Join(s.Roots, ", ")),
			view.Plain(s.ID), view.Plain(s.Dir), view.Plain(s.Ledger))
	}
	t.Total = len(t.Rows)
	if len(t.Rows) == 0 {
		t.Empty = "nothing is connected — a client with an rta server open appears here"
	}
	return t, nil
}

// nothingWaiting is the empty queue's sentence, with the call that answers
// the next one as sf, the surface showing it, makes it.
func nothingWaiting(sf plugin.Surface) string {
	return "nothing is waiting — a parked call appears here, and `" +
		sf.Call("agent.approve", plugin.Arg{Name: "id", Value: plugin.Placeholder("id"), Positional: true}) + "` releases it"
}

// connectedView and waitingView are the overview's sections, which a screen
// shows as a sentence when empty for the reason `agent pending` does: an
// empty bordered table under a heading reads as a screen that failed to load.
// The tables carry that sentence themselves (view.Table.Empty), so a parser
// reading the page still meets a table.
func connectedView(agent string) view.View {
	t, err := connectedTable(agent)
	if err != nil {
		return view.Text{Body: view.CouldNotRead(err.Error())}
	}
	return t
}

func waitingView(sf plugin.Surface, reqs []consent.Request, err error, declares func(string) declared, screen bool) view.View {
	if err != nil {
		return view.Text{Body: view.CouldNotRead(err.Error())}
	}
	return pendingTable(sf, reqs, declares, screen)
}

// activityRow is one line of the overview. quiet marks a line that says nothing
// is the matter — nothing locked, no role in force, nothing approved live — which
// the compact answer leaves out, because a zero on a tile reads as a thing
// somebody is meant to watch. The detail page keeps every line, so that moving
// the quiet ones out of the glance loses none of them.
//
// spare marks a line the compact answer keeps only while it has room: past
// compactRows, the answer is a busy hour, and what it holds then — calls
// waiting, refusals — is what a person acts on before anything spare. The room
// there is goes to the lowest number first, and among equals to the first row.
//
// none marks a line that counts nothing: no refusal a grant would answer, no
// client attached, no call. On a tile that has only rta's own server to speak of
// it is what there is to say, and it gives its line up once what the CLIs did,
// their plans or their cost has something in its place.
type activityRow struct {
	view.Pair
	quiet bool
	spare int
	none  bool
}

const (
	spareSession = iota + 1 // what a live session is doing
	spareCall               // what rta's own server was last asked, on a tile
	spareCost               // what the CLIs spent
)

// compactRows is the most lines the compact answer holds with its spare ones:
// a tile a third of the screen wide shows about that many under its title. A
// tile has one more while the verdict is ok, a line the dashboard then says in
// the tile's head and does not draw.
const compactRows = 8

// waitingLine is how many calls wait for an answer, how long is left to give the
// first of them one, and where to give it: the one line of the overview that is
// about the present rather than the past, and the only one that asks for anything.
// A bare count reads as another statistic beside the others; the number, the clock
// and the key to press together are what turn a tile somebody glances at into a
// queue somebody clears.
//
// The time left is the soonest one's, and past one call the line says so. A call
// nobody answered is refused when its time is up, so without it the line read the
// same with an hour to go and with ten seconds.
//
// The dashboard reads the count off the front of this line, up to the comma
// (internal/render/tui, waitingKey).
func waitingLine(waiting []consent.Request, sf plugin.Surface, tile bool, now time.Time) string {
	count := strconv.Itoa(len(waiting))
	if len(waiting) == 0 {
		return count
	}
	soonest := slices.MinFunc(waiting, func(a, b consent.Request) int { return a.Deadline.Compare(b.Deadline) })
	left := format.Left(soonest.Deadline.Sub(now)) + " left"
	if tile {
		// Nineteen cells are what a tile has beside this key, and "w to answer"
		// would be cut to a word of it: the key is the part that is pressed.
		return count + ", " + left + " — w"
	}
	if len(waiting) > 1 {
		left = "the soonest with " + left
	}
	if sf == plugin.SurfaceTUI {
		return count + ", " + left + " — w to answer"
	}
	// A key is the TUI's, and a terminal command line has none: the same line
	// printed there told somebody to press a key their shell does not bind, in the
	// one place that should name the command that answers.
	return count + ", " + left + " — see " + sf.CapabilityName("agent.pending")
}

// waitingVerdict and needsGrantVerdict are the verdict's words for the two things
// that ask something of the operator. A tile's are shorter: the room beside the
// key is the room the verdict has, and the row under it says the rest.
func waitingVerdict(n int, tile bool) string {
	if tile {
		return strconv.Itoa(n) + " waiting"
	}
	return format.CountOf(n, "call") + " waiting on you"
}

func needsGrantVerdict(n int, tile bool) string {
	if tile {
		return strconv.Itoa(n) + " need grant"
	}
	return format.CountOf(n, "call") + " " + format.Plural(n, "needs", "need") + " your grant"
}

// tileKeys are the shorter words a tile calls the keys that are long. The key
// column is as wide as the longest key, and a tile has about thirty-five cells:
// beside "malformed or unknown calls" a value has room for nothing, so every row
// hung its value under its key and a tile showed three rows in eight lines. The
// keys that stay (waiting on you, connected now) are the ones other screens read
// or the docs name.
var tileKeys = map[string]string{
	"needs your grant":           "needs grant",
	"refused otherwise":          "refused",
	"malformed or unknown calls": "malformed",
	"calls in the last hour":     "last hour",
	"you approved live":          "approved live",
	"permission checks off":      "checks off",
}

// couldNotRead is a row the page could not fill, in the words every overview
// uses for one, which the theme draws as a warning.

// runOverview answers what an operator glances at: the verdict first, then what
// asks something of them (a call waiting, a refusal only a grant would answer),
// who is attached, and what happened in the last hour. A tile is cut from the
// bottom, so the order is the order of what is worth acting on.
func runOverview(catalog func() []plugin.Capability) plugin.Handler {
	return func(_ context.Context, req plugin.Request) (view.View, error) {
		return overview(req, catalog)
	}
}

func overview(req plugin.Request, catalog func() []plugin.Capability) (view.View, error) {
	agent := strings.TrimSpace(req.String("agent"))
	hour := time.Now().Add(-time.Hour)
	// Bounded by time, not by a display-sized window: a busy hour has more
	// than five hundred calls, and the tile said 500.
	entries, err := agentlog.Recent(hour)
	if err != nil {
		return nil, view.Errorf("agent.log.unreadable", "%v", err)
	}
	queue, pendingErr := consent.Scan()
	// The queue keeps a call for a minute past its deadline, for an answer already on
	// its way. A person looking now has none on its way, and an answer they start is
	// one to a call that has stopped waiting.
	now := time.Now()
	waiting := slices.DeleteFunc(queue.Waiting, func(r consent.Request) bool { return now.After(r.Deadline) })
	if agent != "" {
		entries = slices.DeleteFunc(entries, func(e agentlog.Entry) bool { return e.Agent != agent })
		waiting = slices.DeleteFunc(waiting, func(r consent.Request) bool { return r.Agent != agent })
	}

	// The refusals told apart by who can act on them, because "refused 6" mixed
	// the three kinds a person reads three different ways: a call waiting on a
	// grant only they can issue, a call the agent got wrong and will fix, and a
	// gate that did its job. The split is read from the codes the record already
	// carries (kindOf), never stored.
	var recent, approved int
	var needsGrant, malformed, other []agentlog.Entry
	for _, e := range entries {
		recent++
		if e.Outcome == agentlog.Refused {
			switch kindOf(agentcall.Code(e)) {
			case refusedNeedsGrant:
				needsGrant = append(needsGrant, e)
			case refusedMalformed:
				malformed = append(malformed, e)
			default:
				other = append(other, e)
			}
		}
		if e.Auth == agentlog.Live {
			approved++
		}
	}

	sf, tile, screen := req.Surface(), compact.Tile(req), compact.Screen(req)
	var found view.Verdict
	// Ahead of everything the page goes on to say, most of which is read from this
	// record or from this queue.
	rep, recordErr := verdictOnRecord(req.Bool("detail"))
	rows := recordRows(rep, recordErr, tile, &found)
	if n := len(queue.Tampered); n > 0 {
		rows = append(rows, activityRow{Pair: view.Pair{Key: "rewritten", Value: rewrittenLine(n, tile, sf)}})
		found.Warn(format.CountOf(n, "waiting call") + " rewritten")
	}
	nowWaiting := waitingLine(waiting, sf, tile, now)
	if pendingErr != nil {
		nowWaiting = view.CouldNotRead(pendingErr.Error())
		found.Warn("waiting queue could not be read")
	}
	if len(waiting) > 0 {
		found.Warn(waitingVerdict(len(waiting), tile))
	}

	// Which of the refusals only a grant would answer is the operator's to act
	// on, so it leads with warn, which the theme draws amber, as every
	// overview's row that asks for something does, and then says what happened
	// to them. It led with "pending", for that word's colour, and pending is the
	// queue `agent pending` shows: the row said "pending 2" while that command
	// said nothing was waiting. A tile does not spend its lines on where to read
	// them: `g` opens the log from it. Nor does the page send anybody to the log for the ones it
	// lists itself (allowsBelow).
	listed, why := sf.CapabilityWith("agent.log", "refused")+" lists them", sf.CapabilityWith("agent.log", "refused", "detail")+" says why"
	listing := 4
	if tile {
		listed, why, listing = "", "", 0
	}
	// A grant that could not be read leaves only the retries to tell what was
	// answered, which errs towards asking: the row is a prompt, not the gate.
	standing, _ := grant.Load()
	needsGrant, answered := unanswered(needsGrant, entries, standing, time.Now())
	if needed, _, _ := grantsNeeded(needsGrant, standing, time.Now()); req.Bool("detail") && len(needed) > 0 {
		listed = allowsBelow(sf)
	}
	needs := "0"
	if len(needsGrant) > 0 {
		needs = "warn — " + refusedLine(needsGrant, listed, listing)
		found.Warn(needsGrantVerdict(len(needsGrant), tile))
	}
	// Not on a tile beside a warning: that is two lines in a tile, and the
	// refusals still to answer are the part to act on. With none left, the
	// count is what says the zero is not a refusal forgotten.
	if answered > 0 && (!tile || len(needsGrant) == 0) {
		needs += fmt.Sprintf(" · %d answered", answered)
	}
	rows = append(rows,
		activityRow{Pair: view.Pair{Key: "waiting on you", Value: nowWaiting}},
		activityRow{Pair: view.Pair{Key: "needs your grant", Value: needs}, none: needs == "0"})
	// Only when there are some: a zero on a tile is read as a thing that is
	// watched, and these are not what an operator watches for. Beside the grant
	// row, since they are the same question asked of the same hour.
	if len(other) > 0 {
		// With where the reason is: this bucket is every refusal that is neither a
		// grant nor a malformed call — a lock, a path outside the roots, a pace, a
		// connection or credential the server could not use — and the compact log
		// keeps each to a few words. The last of those is the operator's to fix and
		// the sentence that says what is only under --detail.
		rows = append(rows, activityRow{Pair: view.Pair{Key: "refused otherwise", Value: refusalCount(other, why, listing)}})
	}
	if len(malformed) > 0 {
		rows = append(rows, activityRow{Pair: view.Pair{Key: "malformed or unknown calls", Value: refusalCount(malformed, "", listing)}})
	}

	// A record that cannot be written is the state in which every call that needs
	// a grant is refused, and the one a tile must not leave to be found by an
	// agent's refusal: it outranks a call waiting.
	if agentlog.Started() {
		if err := agentlog.Writable(); err != nil {
			recording := "fail — cannot be written"
			if !tile {
				recording += " — a call that needs a grant is refused until it can, and the rest are not recorded"
			}
			rows = append(rows, activityRow{Pair: view.Pair{Key: "recording", Value: recording}})
			found.Fail("recording cannot be written")
		}
	}

	// The AI CLIs' own hooks, a source of their own: left out of one agent's
	// overview, since an MCP client's name is not a CLI's.
	var clis cliRows
	if agent == "" {
		clis = readCLIRows(sf, tile, req.Bool("detail"), time.Now(), &found)
	}
	rows = append(rows, clis.warns...)

	// Presence before activity: "is anything attached" is the question
	// every zero below raises, and it is the one the ledger cannot answer.
	connected, n, connErr := connectedFor(agent)
	switch {
	case connErr != nil:
		connected = view.CouldNotRead(connErr.Error())
		found.Warn("connected clients could not be read")
	case n == 0 && tile:
		connected = "none"
	case tile:
		// The names and their calls; how many there are is the number of names.
		_, connected, _ = strings.Cut(connected, " — ")
	case n == 0 && agent != "":
		connected = "none — no server named " + agent + " has an rta server open"
	case n == 0:
		connected = "none — no client has an rta server open; `rta mcp install claude`, then restart the client"
	}
	rows = append(rows, activityRow{Pair: view.Pair{Key: "connected now", Value: connected}, none: connErr == nil && n == 0})
	if clis.activity != nil {
		rows = append(rows, *clis.activity)
	}
	rows = append(rows, clis.doing...)
	// Whether a tile has more to show than what rta's own server was asked.
	more := clis.numbers != nil
	numbers := clis.numbers
	var fig spendFigures
	var tallyErr error
	if agent == "" {
		fig, tallyErr = tallyFor(req, time.Now(), glanceBudget)
		if row, used, counted, ok := plansRow(tile, req.Bool("detail"), time.Now(), fig, &found); ok {
			rows, more = append(rows, row), true
			if counted {
				if numbers == nil {
					numbers = map[string]float64{}
				}
				numbers["plan_used"] = used
			}
		}
	}
	if agent == "" {
		if row, today, ok := overviewCost(fig, tallyErr, tile, time.Now()); ok {
			rows, more = append(rows, row), true
			if row.Figure != "" {
				if numbers == nil {
					numbers = map[string]float64{}
				}
				numbers[row.Figure] = today
			}
		}
	}
	if clis.told != nil {
		rows = append(rows, *clis.told)
	}

	locked, lockErr := lockedLine(sf, tile)
	switch {
	case lockErr != nil:
		locked = view.CouldNotRead(lockErr.Message)
		found.Warn("locks could not be read")
	case locked == "":
		locked = "nothing"
	}
	rows = append(rows, activityRow{Pair: view.Pair{Key: "locked", Value: locked}, quiet: locked == "nothing"})

	roles, rolesErr := rolesLine()
	switch {
	case rolesErr != nil:
		roles = view.CouldNotRead(rolesErr.Message)
		found.Warn("roles could not be read")
	case roles == "":
		roles = "none"
	}
	rows = append(rows, activityRow{Pair: view.Pair{Key: "roles in force", Value: roles}, quiet: roles == "none"})

	last, spareCalls := lastCallOn(agent, tile), 0
	if tile {
		spareCalls = spareCall
	}
	rows = append(rows,
		activityRow{Pair: view.Pair{Key: "calls in the last hour", Value: fmt.Sprintf("%d", recent)}, spare: spareCalls, none: recent == 0},
		activityRow{Pair: view.Pair{Key: "you approved live", Value: fmt.Sprintf("%d", approved)}, quiet: approved == 0},
		activityRow{Pair: view.Pair{Key: "last call", Value: last}, spare: spareCalls, none: last == noCallYet})

	all := []view.Pair{found.Line()}
	compact := slices.Clone(all)
	room := compactRows - len(compact)
	if tile && found.OK() {
		room++
	}
	kept := make([]bool, len(rows))
	for rank := 0; rank <= spareCost; rank++ {
		for i, r := range rows {
			if r.spare != rank || r.quiet || r.none && tile && more {
				continue
			}
			kept[i] = rank == 0 || room > 0
			room--
		}
	}
	for i, r := range rows {
		all = append(all, r.Pair)
		if !kept[i] {
			continue
		}
		if short, ok := tileKeys[r.Key]; ok && tile {
			r.Key = short
		}
		compact = append(compact, r.Pair)
	}
	if !req.Bool("detail") {
		return view.KeyValue{Pairs: compact, Numbers: numbers}, nil
	}

	// What asks something of a person before what only informs, and of the two the
	// one on a clock first: a call that waits is refused when its time is up, and a
	// refusal can still be answered an hour later.
	return view.Sections{Items: []view.Section{
		{ID: "activity", Title: "Activity", View: view.KeyValue{Pairs: all, Numbers: numbers}},
		{ID: waitingSection, Title: "Waiting on you", View: waitingView(sf, waiting, pendingErr, declarer(catalog), screen)},
		{ID: needsGrantSection, Title: "Needs your grant", View: neededTable(sf, needsGrant, standing, time.Now(), screen)},
		{ID: "connected", Title: "Connected now", View: connectedView(agent)},
		{ID: "record", Title: "The record", View: view.KeyValue{Pairs: recordPairs(rep, recordErr)}},
	}}, nil
}

// lastCallOn is lastCall as the page and a terminal say it, "note.rm refused, 3m
// ago", or a tile, which opens with how long ago it was: that is what says whether
// an agent is at work, and a line there is cut from its end. An empty record is
// "none yet" on a tile, and not a sentence.
func lastCallOn(agent string, tile bool) string {
	e, found := lastCall(agent)
	switch {
	case !found && tile:
		return noCallYet
	case !found && agent != "":
		return "nothing recorded yet from " + agent
	case !found:
		return "nothing recorded yet"
	case tile:
		return fmt.Sprintf("%s · %s %s", format.Ago(e.At), e.Cap, e.Outcome)
	}
	return fmt.Sprintf("%s %s, %s", e.Cap, e.Outcome, format.Ago(e.At))
}

// noCallYet is a tile's last call on an empty record.
const noCallYet = "none yet"

// lastCall is the newest call on the record, or the newest one an agent made
// when the overview is that agent's: a line about another agent's call, under
// a heading that says whose overview this is, reads as the answer to it. False
// where the record has none.
func lastCall(agent string) (agentlog.Entry, bool) {
	most := maxRows
	if agent == "" {
		most = 1
	}
	calls, err := agentlog.Read(most)
	if err != nil {
		return agentlog.Entry{}, false
	}
	for _, e := range slices.Backward(calls) {
		if agent == "" || e.Agent == agent {
			return e, true
		}
	}
	return agentlog.Entry{}, false
}

// refusalCount is how many refusals of one kind the hour held, which calls they
// were (the first few, most; none on a tile, which has no room for names beside
// a count and opens the log on `g`), and — beside the kinds the operator can act
// on — where to read them.
// refusedLine is refusalCount for the refusals a grant would answer, said as
// what happened to them: "2 refused: kv.get db-password, net.dns example.org;
// where", or "2 refused" on a tile.
func refusedLine(entries []agentlog.Entry, where string, most int) string {
	line := fmt.Sprintf("%d refused", len(entries))
	if most == 0 {
		return line
	}
	line += ": " + callList(entries, most)
	if where != "" {
		line += "; " + where
	}
	return line
}

func refusalCount(entries []agentlog.Entry, where string, most int) string {
	if len(entries) == 0 || most == 0 {
		return strconv.Itoa(len(entries))
	}
	line := fmt.Sprintf("%d — %s", len(entries), callList(entries, most))
	if where != "" {
		line += "; " + where
	}
	return line
}

// lockedLine says which principals are frozen, on the one screen an operator
// glances at, and "" when none is. A lock used to be visible on `lock list` and
// nowhere else, so an agent frozen during an incident and forgotten stayed
// frozen with nothing on the dashboard saying so. A tile leaves out where the
// reasons are: `L` and the lock list are one key away.
func lockedLine(sf plugin.Surface, tile bool) (string, *view.Error) {
	locks, verr := lockdown.Load()
	if verr != nil || len(locks) == 0 {
		return "", verr
	}
	names := make([]string, 0, len(locks))
	for _, l := range locks {
		names = append(names, l.Label())
	}
	line := strings.Join(names, ", ")
	if !tile {
		line += " — " + sf.CapabilityName("lock.list") + " says why"
	}
	return line, nil
}

// rolesLine is which roles stand for which agents, the way the roster says it,
// and "" when none does — the overview is the screen the dashboard tile opens
// onto, and "is dev still issued to claude" belongs beside connected and locked.
func rolesLine() (string, *view.Error) {
	force, verr := rtagrant.RolesInForce()
	if verr != nil {
		return "", verr
	}
	return strings.ReplaceAll(force, "\n", "; "), nil
}

// recordChecked is how old the verdict on the record may be on a screen that is drawn
// again every few seconds.
const recordChecked = 5 * time.Minute

// verdictOnRecord is whether the record still verifies: walked now for the page, which
// is where somebody goes to ask, and within recordChecked for the glance.
func verdictOnRecord(detail bool) (agentlog.Report, error) {
	if detail {
		return agentlog.Verify()
	}
	return agentlog.VerifyWithin(recordChecked)
}

// recordRows is what the record has against it, graded as `rta doctor` grades it, and
// nothing for one that verifies: its own section says that. A break is a failure here
// and a warning there, where the word for the worst is error and means that rta itself
// does not work.
func recordRows(rep agentlog.Report, err error, tile bool, found *view.Verdict) []activityRow {
	row := func(value string) []activityRow {
		return []activityRow{{Pair: view.Pair{Key: "record", Value: value}}}
	}
	switch {
	case filelock.Unwritable(err) != nil:
		// The recording line says it, with what it stops.
		return nil
	case err != nil:
		found.Warn("the record could not be checked")
		return row(view.CouldNotRead(err.Error()))
	case rep.Broken != 0:
		at := strconv.FormatInt(rep.Broken, 10)
		if tile {
			found.Fail("record broken at " + at)
			return row("fail — broken at entry " + at)
		}
		found.Fail("the record of agent calls breaks at entry " + at)
		return row(brokenLine(rep))
	case len(rep.Foreign) > 0:
		n := format.CountOf(len(rep.Foreign), "file")
		found.Warn(n + " posing as the record")
		if tile {
			return row("warn — " + n + " not rta's")
		}
		return row("warn — " + n + " named like it and not written by rta: " + strings.Join(rep.Foreign, ", "))
	}
	return nil
}

// brokenLine is where the record breaks and why, for the lines that say it.
func brokenLine(rep agentlog.Report) string {
	return fmt.Sprintf("fail — broken at entry %d: %s", rep.Broken, rep.Why)
}

// rewrittenLine is the requests on the queue that do not describe the call they are
// bound to, which no screen offers for an answer.
func rewrittenLine(n int, tile bool, sf plugin.Surface) string {
	line := "warn — " + format.CountOf(n, "request")
	if tile {
		return line + ", not offered"
	}
	return line + " changed after rta parked " + format.Plural(n, "it", "them") + ", and not offered for an answer — " +
		sf.CapabilityName("audit.doctor") + " names " + format.Plural(n, "it", "them") + OtherBuildParks()
}

func recordPairs(rep agentlog.Report, verr error) []view.Pair {
	pairs := []view.Pair{
		{Key: "file", Value: agentlog.Path()},
		{Key: "entries", Value: fmt.Sprintf("%d", rep.Entries)},
		{Key: "size", Value: format.Bytes(rep.Size)},
	}
	if rep.Files > 1 {
		pairs = append(pairs, view.Pair{Key: "files",
			Value: fmt.Sprintf("%d, rolled at 8 MB apiece", rep.Files)})
	}
	if rep.Missed > 0 {
		pairs = append(pairs, view.Pair{Key: "not recorded",
			Value: format.CountOf(int(rep.Missed), "call") +
				" rta could not write down — the entries after them say where"})
	}
	if len(rep.MarkLost) > 0 {
		pairs = append(pairs, view.Pair{Key: "end mark",
			Value: fmt.Sprintf("was missing before %s %s — anything removed from the end before then cannot be detected; everything after can",
				format.Plural(len(rep.MarkLost), "entry", "entries"), joinSeqs(rep.MarkLost))})
	}
	if len(rep.Foreign) > 0 {
		// Named here and not only in `rta doctor`, because this is the
		// screen somebody opens to ask whether the record is sound. A file
		// sitting in the data directory under a segment name whose last
		// entry does not verify is not part of the record and is not treated
		// as one — but something put it there, and that is worth knowing
		// whatever it failed to achieve.
		pairs = append(pairs, view.Pair{Key: "not rta's",
			Value: fmt.Sprintf("%s in the data directory %s named like the record and %s not written by rta: %s",
				format.Plural(len(rep.Foreign), "file", "files"),
				format.Plural(len(rep.Foreign), "is", "are"),
				format.Plural(len(rep.Foreign), "was", "were"),
				strings.Join(rep.Foreign, ", "))})
	}
	if rep.Retired > 0 {
		pairs = append(pairs, view.Pair{Key: "retired",
			Value: fmt.Sprintf("the first %s, dropped %s — the chain still verifies across the gap",
				format.CountOf(int(rep.Retired), "call"), format.Clock(rep.RetiredAt))})
	}
	switch {
	case verr != nil:
		pairs = append(pairs, view.Pair{Key: "chain", Value: view.CouldNotRead(verr.Error())})
	case rep.Broken != 0:
		pairs = append(pairs, view.Pair{Key: "chain", Value: brokenLine(rep), Status: view.GradeFail})
	default:
		pairs = append(pairs, view.Pair{Key: "chain", Status: view.GradeOK,
			Value: "whole — every entry follows the one before it, matches its seal, and the record ends where rta last left it"})
	}
	return pairs
}

// logFilter is what `agent log` keeps of the calls it read.
type logFilter struct {
	refused, revealed    bool
	agent, session, role string
	since                time.Time
	after                int64
}

// picks reports whether the filter keeps a scattered subset of the record, as
// opposed to a suffix of it. --after and --since keep a suffix: the newest
// thirty that pass them are the newest thirty that pass them, whether thirty
// or five hundred were read to find them. The others can come up short.
func (f logFilter) picks() bool {
	return f.refused || f.revealed || f.agent != "" || f.session != "" || f.role != ""
}

func (f logFilter) any() bool {
	return f.picks() || f.after > 0 || !f.since.IsZero()
}

// keeps reports whether e passes every filter given. An agent and a session are
// matched as the list shows them too, so that a filter copied from a row, or
// filled from one, keeps that row: a server started without a name is shown by
// what its client called itself, in parentheses.
func (f logFilter) keeps(e agentlog.Entry) bool {
	switch {
	case f.refused && e.Outcome != agentlog.Refused:
	case f.revealed && !e.Revealed:
	case f.agent != "" && e.Agent != f.agent && whoCalled(e) != f.agent:
	case f.session != "" && sessionCell(e) != f.session:
	case f.role != "" && !roleCovers(e.Role, f.role):
	case e.Seq <= f.after:
	case !f.since.IsZero() && e.At.Before(f.since):
	default:
		return true
	}
	return false
}

// runLog answers the record's calls, or one of them. grantable reports whether a grant
// can be issued for the call of a number, and is asked of a call shown on its own page.
func runLog(req plugin.Request, grantable func(plugin.Surface, int64) bool) (view.View, error) {
	limit := req.Int("limit")
	if limit <= 0 {
		limit = 30
	}
	since, sinceNote, sinceErr := parseSince(req.String("since"), "agent.log.since")
	if sinceErr != nil {
		return nil, sinceErr.WithInput("since")
	}
	f := logFilter{
		refused:  req.Bool("refused"),
		revealed: req.Bool("revealed"),
		agent:    strings.TrimSpace(req.String("agent")),
		session:  strings.TrimSpace(req.String("session")),
		role:     strings.TrimSpace(req.String("role")),
		since:    since,
		after:    int64(req.Int("after")),
	}
	if seq := req.Int("seq"); seq > 0 {
		return runLogEntry(int64(seq), f, req, grantable)
	}
	// Read more than asked for when filtering, so `--refused --limit 10`
	// answers with ten refusals rather than the refusals among the last ten
	// calls — which is the same number for a quiet server and nothing at
	// all for a busy one.
	//
	// --after and --since deliberately do not widen it, and the difference is
	// worth stating because the first draft widened all three. Those two keep
	// a *suffix* of the record: the newest thirty entries that pass them are
	// the newest thirty that pass them, whether thirty or five hundred were
	// read to find them. --refused keeps a scattered subset, which is the
	// only one of the three that can come up short.
	//
	// Selected newest-first, shown oldest-first. The selection walks back
	// from the end because "the last thirty" is what a limit means on a
	// log; the table is then put back in time order, newest at the bottom,
	// because that is where a log is read from — the terminal ends on the
	// latest call and the eye walks up into the past, and the TUI opens on
	// the last row for the same reason (view.Table.Tail).
	want := limit
	if f.picks() {
		want = maxRows
	}
	var entries []agentlog.Entry
	var err error
	more := false
	switch {
	case f.after > 0:
		// A cursor reads forward: the rows just past it, not the newest
		// rows that happen to be past it. The difference is the whole
		// shipping recipe — an archive appended from the newest end skips
		// whatever a burst wrote between two runs. One more than wanted is
		// read, which is how a page knows there is another.
		entries, err = agentlog.ReadAfter(f.after, want+1)
		if more = len(entries) > want; more {
			entries = entries[:want]
		}
	case !since.IsZero():
		// Bounded by the clock, not by a count: the calls since a time are all
		// of them, whatever else is asked of them, and the footer can then say
		// how many there are.
		entries, err = agentlog.Recent(since)
	default:
		entries, err = agentlog.Read(want)
	}
	if err != nil {
		return nil, view.Errorf("agent.log.unreadable", "%v", err)
	}
	matched := make([]agentlog.Entry, 0, min(len(entries), limit))
	for i := len(entries) - 1; i >= 0; i-- {
		if e := entries[i]; f.keeps(e) {
			matched = append(matched, e)
		}
	}
	shown := slices.Clone(matched[:min(limit, len(matched))])
	slices.Reverse(shown)

	// How many calls the rows were chosen from. A listing that stops at its
	// limit and does not say so reads as the whole record, and for an audit
	// view "I do not see it" reads as "it did not happen".
	//
	// The newest-first read is bounded by what it was asked for, so when it
	// came back full there may be more behind it: the record is counted then,
	// a line at a time and decoding none (agentlog.Count), and only then.
	total, reachedBack := len(matched), true
	behind := f.after == 0 && since.IsZero() && len(entries) >= want
	if behind {
		reachedBack = false
		if !f.picks() {
			if n, err := agentlog.Count(); err == nil {
				total, reachedBack = n, true
			}
		}
	}

	terse := compact.For(req)
	cols := logColumns(shown, terse, req.Bool("detail"))
	stamp := stampFormat(shown, time.Now())
	columns := make([]view.Column, len(cols))
	for i, c := range cols {
		columns[i] = c.Column
	}
	table := view.Table{Columns: columns, Total: total, Tail: true}
	for _, e := range shown {
		row := make([]view.Cell, len(cols))
		for i, c := range cols {
			row[i] = c.valued(e, stamp)
		}
		table.Add(row...)
	}
	if more && len(shown) > 0 {
		table.Page = &view.Cursor{Next: strconv.FormatInt(shown[len(shown)-1].Seq, 10)}
	}
	if sinceNote != "" {
		table.Warnings = append(table.Warnings, view.Error{Code: "agent.log.since", Message: sinceNote})
	}
	sf := req.Surface()
	matching := ""
	if f.any() {
		matching = "matching "
	}
	if hidden := total - len(shown); hidden > 0 && reachedBack && f.after == 0 {
		table.Warnings = append(table.Warnings, view.Error{Code: "agent.log.older", Advisory: true,
			Message: format.Count(hidden, "older "+matching+"call is", "older "+matching+"calls are") + " not shown",
			Hint:    moreHint(sf, total, "since", "agent", "refused")})
	}
	if !reachedBack && f.picks() {
		table.Warnings = append(table.Warnings, view.Error{Code: "agent.log.window", Advisory: true,
			Message: fmt.Sprintf("only the newest %d calls were searched, so an older one that matches is not here", len(entries)),
			Hint:    sf.InputName("since") + " searches as far back as it names"})
	}

	// A sentence for a screen, as `agent pending` has: the record's columns
	// with nothing under them read as a listing that failed, and what a filter
	// matched nothing of is not the same news as a record with nothing in it.
	switch {
	case len(table.Rows) > 0:
	case f.any():
		table.Empty = "no recorded call matches the filters given" + unknownAgentClause(f.agent)
	default:
		table.Empty = "no call has arrived over MCP yet — what an agent asks of rta appears here, refusals included"
	}
	if !req.Bool("detail") {
		return table, nil
	}
	rep, verr := agentlog.Verify()
	return view.Sections{Items: []view.Section{
		{ID: "calls", Title: "Calls", View: table},
		{ID: "integrity", Title: "The record itself", View: view.KeyValue{Pairs: recordPairs(rep, verr)}},
	}}, nil
}

// moreHint is how to see what a listing left out: the limit that shows it, as
// far as a limit goes, and the inputs named in narrow, which make the rest
// smaller.
func moreHint(sf plugin.Surface, total int, narrow ...string) string {
	ask := min(total, maxRows)
	hint := sf.InputTo("limit", ask) + " shows "
	if total > maxRows {
		hint += "the newest " + strconv.Itoa(maxRows)
	} else {
		hint += "all of them"
	}
	if len(narrow) == 0 {
		return hint
	}
	names := make([]string, len(narrow))
	for i, n := range narrow {
		names[i] = sf.InputName(n)
	}
	return hint + "; " + format.And(names) + " narrow it"
}

// unknownAgentClause says, when --agent matched nothing, which agents the
// record does know: a name mistyped reads as an agent that did nothing.
func unknownAgentClause(agent string) string {
	if agent == "" {
		return ""
	}
	seen := map[string]bool{}
	if entries, err := agentlog.Read(maxRows); err == nil {
		for _, e := range entries {
			if e.Agent != "" {
				seen[e.Agent] = true
			}
		}
	}
	if seen[agent] {
		return ""
	}
	if len(seen) == 0 {
		return " — the record holds no call from an agent named " + strconv.Quote(agent)
	}
	return " — the record holds no call from an agent named " + strconv.Quote(agent) +
		", it knows " + strings.Join(slices.Sorted(maps.Keys(seen)), ", ")
}

// interleaved reports whether, among the rows that share a first value, a
// second one comes back after another has been seen: one agent's calls from
// two servers that were open at the same time.
//
// It is the question the compact log asks of its session column. A session
// id is a server's, and a client starts a fresh server every time it is
// restarted, so over a day one agent's rows carry a handful of ids that
// follow one another — which the time column already says, and which would
// put eight cells of hex in every row for good. Two agents with a server each
// are told apart by the agent column. The id earns its place on the day one
// agent has several servers calling in turn, which nothing else can say.
func interleaved(shown []agentlog.Entry, outer, inner func(agentlog.Entry) string) bool {
	last := map[string]string{}
	left := map[string]map[string]bool{}
	for _, e := range shown {
		o, i := outer(e), inner(e)
		if prev, ok := last[o]; ok && prev != i {
			if left[o] == nil {
				left[o] = map[string]bool{}
			}
			left[o][prev] = true
		}
		if left[o][i] {
			return true
		}
		last[o] = i
	}
	return false
}

// logColumn is one column of the log with the way to fill it.
type logColumn struct {
	view.Column
	cell func(e agentlog.Entry, stamp string) string
}

// valued is the column's cell for e with its value (view.Table.Values): the
// record's own instant for the one timestamp column, `at`, whichever way its
// text is written.
func (c logColumn) valued(e agentlog.Entry, stamp string) view.Cell {
	text := c.cell(e, stamp)
	if c.Kind == view.KindTimestamp {
		return view.Time(text, e.At)
	}
	return view.Plain(text)
}

// logColumns decides which columns the rows shown carry, and in which order.
//
// **Lower case, unlike every other table.** The column names here are the
// record's own fields, and `--after` exists so that a shipper can read them
// from a cursor: renaming one to match the Title Case the rest of the catalogue
// uses would break whatever reads the log by name, for the sake of a header the
// pretty renderer upper-cases for a person anyway. The tables beside it in this
// package — who is connected, what is waiting — carry no such contract and are
// in Title Case with the rest.
//
// **Two shapes.** The compact one is what a person scans on a terminal: the
// number that opens the call (runLogEntry), when, what, the record it named and
// what became of it, in a row that fits eighty cells. Its columns that say who —
// agent, credential, session — join it only when the rows shown have more than
// one to tell apart, because a column of one constant value says nothing and
// takes a fifth of the width, and a column of em dashes on the screen an
// operator opens in a hurry is a column they learn to skip.
//
// The whole table, every field of the entry, is what a script and `--detail`
// read, and its columns are the record's own. **It is the same columns in the
// same order whatever the rows hold**: a column that appeared only once a row
// could fill it put `outcome` at index 7 in one batch and at 8 in the next, and
// an archive appended run after run from `--after` was a file whose lines could
// not be read by position — nor by name, from `.rows[]`, which drops them. Its
// `at` is the record's own instant, RFC 3339 in UTC: a bare time of day, or a
// date only when the rows were not all from today, is what a person wants to
// read minutes later and what an archive cannot be read by, a month on.
func logColumns(shown []agentlog.Entry, terse, detail bool) []logColumn {
	has := func(f func(agentlog.Entry) bool) bool { return slices.ContainsFunc(shown, f) }
	several := func(f func(agentlog.Entry) string) bool {
		var first string
		for i, e := range shown {
			if i == 0 {
				first = f(e)
			} else if f(e) != first {
				return true
			}
		}
		return false
	}
	recorded := has(func(e agentlog.Entry) bool { return len(e.Records) > 0 })

	seq := logColumn{view.Column{Name: "seq", Kind: view.KindNumber, Role: view.RoleID},
		func(e agentlog.Entry, _ string) string { return strconv.FormatInt(e.Seq, 10) }}
	at := logColumn{view.Column{Name: "at", Kind: view.KindTimestamp},
		func(e agentlog.Entry, stamp string) string { return e.At.Local().Format(stamp) }}
	atUTC := logColumn{view.Column{Name: "at", Kind: view.KindTimestamp},
		func(e agentlog.Entry, _ string) string { return e.At.UTC().Format(time.RFC3339) }}
	capability := logColumn{view.Column{Name: "capability", Role: view.RoleTitle},
		func(e agentlog.Entry, _ string) string { return e.Cap }}
	agent := logColumn{view.Column{Name: "agent"},
		func(e agentlog.Entry, _ string) string { return whoCalled(e) }}
	credential := logColumn{view.Column{Name: "credential"},
		func(e agentlog.Entry, _ string) string { return credentialCell(e) }}
	session := logColumn{view.Column{Name: "session"},
		func(e agentlog.Entry, _ string) string { return sessionCell(e) }}
	record := logColumn{view.Column{Name: "record"},
		func(e agentlog.Entry, _ string) string { return recordsCell(e.Records) }}

	if terse {
		cols := []logColumn{seq, at, capability}
		if several(whoCalled) {
			cols = append(cols, agent)
		}
		if several(credentialCell) {
			cols = append(cols, credential)
		}
		if interleaved(shown, whoCalled, sessionCell) {
			cols = append(cols, session)
		}
		if recorded {
			cols = append(cols, record)
		}
		return append(cols, logColumn{view.Column{Name: "result", Kind: view.KindStatus},
			func(e agentlog.Entry, _ string) string { return resultPhrase(e) }})
	}

	// The rows a log shipper reads, so each field has one spelling of nothing,
	// the em dash the roster gives a name nobody set, and seq is a number: the
	// shipping recipe's `jq '.records[]'` met "—" in two fields, "" in profile
	// and "-" in revealed, and a seq of "1" it had to cast before comparing.
	cols := []logColumn{seq, atUTC, capability, agent}
	// What the client called itself, beside the name the operator gave it: the
	// pair the docs describe, one a person chose and one that only the client
	// asserts. Only on the full page, so that the exact rows a log shipper reads
	// do not grow a field they were not written against.
	if detail {
		cols = append(cols, logColumn{view.Column{Name: "client"},
			func(e agentlog.Entry, _ string) string { return dashed(e.Client) }})
	}
	cols = append(cols, credential, session,
		logColumn{view.Column{Name: "role"}, func(e agentlog.Entry, _ string) string { return dashed(e.Role) }},
		// The records as the call named them, shown as every other surface
		// shows a record (textclean.Record): the arguments beside them are
		// kept cleaned, and a record padded with a zero-width character read
		// there as the bare one.
		record,
		logColumn{view.Column{Name: "arguments"}, func(e agentlog.Entry, _ string) string { return argsLine(e.Args) }},
		logColumn{view.Column{Name: "profile"}, func(e agentlog.Entry, _ string) string { return dashed(e.Profile) }},
		logColumn{view.Column{Name: "outcome", Kind: view.KindStatus},
			func(e agentlog.Entry, _ string) string { return string(e.Outcome) }},
		logColumn{view.Column{Name: "authorized"}, func(e agentlog.Entry, _ string) string { return string(e.Auth) }},
		// Which calls put a stored value in front of the agent.
		logColumn{view.Column{Name: "revealed"}, func(e agentlog.Entry, _ string) string {
			if e.Revealed {
				return "yes"
			}
			return "no"
		}},
		// New rows carry the code exactly, which is the cell a shipped copy of
		// this table gets matched on; old rows keep their glued "code: message"
		// in why, from before the code/reason split.
		logColumn{view.Column{Name: "code"}, func(e agentlog.Entry, _ string) string { return e.Code }},
		logColumn{view.Column{Name: "why"}, func(e agentlog.Entry, _ string) string { return whyLine(e) }})
	return cols
}

func runPending(catalog func() []plugin.Capability) plugin.Handler {
	return func(ctx context.Context, req plugin.Request) (view.View, error) {
		if server := strings.TrimSpace(req.String("server")); server != "" {
			return remotePending(ctx, req, server)
		}
		reqs, err := consent.Pending()
		if err != nil {
			return nil, view.Errorf("agent.pending.unreadable", "%v", err)
		}
		return pendingTable(req.Surface(), reqs, declarer(catalog), compact.Screen(req)), nil
	}
}

// pendingTable is the queue as a table. declares says what this machine's catalogue
// has of a capability, that it hands the agent a stored value first (declarer); a
// queue read from another server passes nil, since what this catalogue says of
// a capability is not what that server runs.
//
// What a script reads is the request's own safety class, "write" for kv.get as
// every gate and the consent digest have it, and what the call does beside it in
// a column of its own, there only when a call in the queue reveals, as the agent
// column is only when one asks under a name. A Safety cell that read "reveal"
// there would be a different value in every record a script selects on.
//
// On a screen (compact.Screen) it is the other way round. A person answering
// reads "write" as something about to be changed, whatever a column beside it
// says, so the class is the word the catalogue has (classRead), and that the call
// reveals is said where what a call would do is read (outcomeRead). A column of its
// own for it took the width of the preview.
//
// The record is never cut to its column (view.Column.Whole): it wraps. It is the
// one cell of the row an agent writes, and what the call is approved on, so any
// rule that picks which part of it to show is one the agent can write around, by
// how long it makes the record or by what it parks beside it. The preview is cut
// instead: it is a sentence the capability wrote, read from its first word.
//
// What a narrow screen gives up first is how long the question has left. The
// page of the call has it, an answer that comes too late is refused and says so,
// and the ten cells it takes are what the preview is read in. A screen of a
// hundred columns has room for both, the preview cut for the time (cli.Fit). In
// the TUI the id goes before it: the keys there answer the row under the cursor,
// and nothing asks for the id the way `rta agent approve <id>` does.
func pendingTable(sf plugin.Surface, reqs []consent.Request, declares func(string) declared, screen bool) view.Table {
	// Shown only when something is asking under a name. The queue is the one
	// screen where the answer is a decision, so "which of my agents is this"
	// belongs beside the capability rather than one command away — and where
	// nobody has named an agent there is only ever one asker.
	asking := slices.ContainsFunc(reqs, func(r consent.Request) bool { return r.Agent != "" })
	// The same of the credential a call came with, on a server that answers several.
	proved := slices.ContainsFunc(reqs, func(r consent.Request) bool { return r.Credential != "" })
	// Where every call came through that one server, the agent is a word each row repeats,
	// and the first column a narrow screen gives up. It is not once two of them differ: a
	// call with no credential has only its agent to say who asked, and two servers can
	// answer credentials of one name.
	repeated := !slices.ContainsFunc(reqs, func(r consent.Request) bool { return r.Agent != reqs[0].Agent })
	has := make([]declared, len(reqs))
	if declares != nil {
		for i, r := range reqs {
			has[i] = declares(r.Cap)
		}
	}
	beside := !screen && slices.ContainsFunc(has, func(d declared) bool { return d.reveals })
	rows := make([][]view.Cell, 0, len(reqs))
	for i, r := range reqs {
		left := time.Until(r.Deadline).Truncate(time.Second)
		if left < 0 {
			left = 0
		}
		// The dry run's answer: a call with none listed its arguments here,
		// which said again what the record column beside it had
		// (`key=app/db-password` beside `app/db-password`), and read as a
		// preview it was not. On a screen a call with no record either has the
		// first of them, said as what they are (outcomeRead), and `agent show`
		// has every one.
		//
		// The record as the gate compares it, byte for byte: a padded or
		// invisible character in it is shown quoted and named, or the
		// operator reads the bare record while answering for another
		// (textclean.Record).
		class, outcome, record := view.Plain(r.Safety), r.Preview, recordsCell(r.Scopes)
		if screen {
			class, outcome = view.Plain(classRead(r, has[i].reveals)), outcomeRead(r, has[i], declares != nil)
			record = clipRecord(record)
		}
		row := []view.Cell{
			view.Plain(r.ID), view.Plain(r.Cap), view.Plain(record), class,
			view.Plain(r.Profile), view.Plain(clip(outcome)), view.Duration(format.Left(left), left),
		}
		if beside {
			said := ""
			if has[i].reveals {
				said = revealsCell
			}
			row = slices.Insert(row, 4, view.Plain(said))
		}
		if proved {
			row = slices.Insert(row, 1, view.Plain(r.Credential))
		}
		if asking {
			row = slices.Insert(row, 1, view.Plain(r.Agent))
		}
		rows = append(rows, row)
	}
	id := view.Column{Name: "ID", Role: view.RoleID}
	if sf == plugin.SurfaceTUI {
		id.Priority = 2
	}
	cols := []view.Column{
		id, {Name: "Capability", Role: view.RoleTitle}, {Name: "Record", Whole: true}, {Name: "Safety", Kind: view.KindStatus},
		{Name: "Profile"}, {Name: "Would Do"}, {Name: "Expires In", Kind: view.KindDuration, Priority: 1},
	}
	if beside {
		cols = slices.Insert(cols, 4, view.Column{Name: "Reveals"})
	}
	// Who asked is whole, as the record is: the names of the servers of one platform are long
	// and differ in the middle, as those a gateway checks tokens for do, so two of them cut to
	// one row can be the same word.
	agent := view.Column{Name: "Agent", Whole: true}
	if proved {
		cols = slices.Insert(cols, 1, view.Column{Name: "Credential", Whole: true})
		if repeated {
			agent.Priority = 3
		}
	}
	if asking {
		cols = slices.Insert(cols, 1, agent)
	}
	t := view.Table{Columns: cols}
	for _, row := range rows {
		t.Add(row...)
	}
	t.Total = len(t.Rows)
	if said := identicalNote(reqs); said != "" {
		t.Warnings = append(t.Warnings, view.Error{Code: "agent.pending.identical", Advisory: true, Message: said})
	}
	// A sentence on a screen, not an empty bordered table: the queue is the
	// screen `w to answer` lands on. The table under it all the same,
	// for everything that parses it — see view.Table.Empty.
	if len(rows) == 0 {
		t.Empty = nothingWaiting(sf)
	}
	return t
}

// identicalNote says which rows of a queue stand for several identical calls, and
// what an answer to one of those does.
//
// One sentence for the whole queue and no column: on a terminal too narrow for
// every column the table drops some, and one that appeared once an agent sent a
// call twice would take the place of what a call would do. A queue holds eight
// questions at most (consent.MaxParked), so the sentence is bounded as well.
func identicalNote(reqs []consent.Request) string {
	var said []string
	for _, r := range reqs {
		if n := r.Identical(); n != "" {
			said = append(said, r.ID+" is "+n)
		}
	}
	switch len(said) {
	case 0:
		return ""
	case 1:
		return said[0] + " identical calls: approving runs one of them, denying refuses them all"
	}
	return "some rows are several identical calls — " + strings.Join(said, ", ") +
		": approving runs one of a row's, denying refuses them all"
}

// recordsCell is a row's records, each as textclean.Record shows one, or a
// dash for a call that named none.
func recordsCell(records []string) string {
	if shown := textclean.CallRecords(records); shown != "" {
		return shown
	}
	return "—"
}

// longRecord is how many characters of what a call names the queue draws on a
// screen: more than a URL or a key is long, and a few lines of a cell.
const longRecord = 240

// clipRecord bounds what a call names on a screen, where it is drawn whole
// however many lines that takes and an agent decides how long it is: without a
// bound one call pushes the others off the screen. Both its ends are kept, since
// a URL is read from its host and a key by the name it ends on, and how much is
// missing is said between them, so that a record cut here never reads as a
// shorter one.
func clipRecord(shown string) string {
	all := []rune(shown)
	left := len(all) - longRecord
	if left <= 0 {
		return shown
	}
	return string(all[:longRecord/2]) + "… (" + format.Count(left, "more character", "more characters") + ") …" +
		string(all[len(all)-longRecord/2:])
}

// roleCovers reports whether a row's role column names the role asked
// for — one of several, when several grants covered one call.
func roleCovers(cell, want string) bool {
	for _, r := range strings.Split(cell, ",") {
		if strings.TrimSpace(r) == want {
			return true
		}
	}
	return false
}

func dashed(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func sessionCell(e agentlog.Entry) string {
	if e.Session == "" {
		return "—"
	}
	return e.Session
}

// whoCalled is the one cell that answers "which agent was this".
//
// **Two fields, and the rendering keeps them apart.** e.Agent is the operator's
// own name for this server and is what the grant was compared against; e.Client
// is what the caller announced for itself, which anything speaking the protocol
// can set to anything. So a name the operator chose is printed plainly, and a
// name only the client asserts is printed in parentheses — the parentheses mean
// "nobody checked this". Printing them the same way would be the more readable
// table and the dishonest one.
func whoCalled(e agentlog.Entry) string {
	switch {
	case e.Agent != "":
		return e.Agent
	case e.Client != "":
		return "(" + e.Client + ")"
	default:
		return "—"
	}
}

// credentialCell is which bearer credential authenticated this call — a
// static token's label or an OIDC subject — distinct from whoCalled: --as
// names one principal per server, e.Client is whatever a caller claims about
// itself, and neither says which of possibly several valid tokens for that
// one server actually authenticated this particular row. Empty for every
// call served over stdio, where nothing on the wire verified an identity.
func credentialCell(e agentlog.Entry) string {
	if e.Credential == "" {
		return "—"
	}
	return e.Credential
}

func runShow(catalog func() []plugin.Capability) plugin.Handler {
	return func(ctx context.Context, req plugin.Request) (view.View, error) {
		id, verr := requestNamed(req, "agent.show", catalog)
		if verr != nil {
			return nil, verr
		}
		if server := strings.TrimSpace(req.String("server")); server != "" {
			return remoteShow(ctx, req, server, id)
		}
		r, ok := consent.Find(id)
		if !ok {
			return nil, unknownRequest(req.Surface(), id)
		}
		var local []view.Pair
		if w := kvWarning(r); w != "" {
			local = append(local, view.Pair{Key: "warning", Value: w})
		}
		return showView(req.Surface(), r, revealsValue(catalog, r.Cap), "", compact.Screen(req), local...), nil
	}
}

// showView renders one request in full, wherever it was fetched from — the
// local queue and a remote server's answer the same question, and two
// renderings would drift apart exactly where an operator compares them. sf
// is the surface showing it, for the calls the page names; extra is what only
// the machine holding the queue can say about it, which a remote server's
// answer has no way to carry, and reveals is whether this machine's catalogue
// says the capability hands over a stored value (revealsValue), false for a
// remote server's call for the same reason. server is that server, "" for this
// machine's own queue.
//
// The reveals line is the one under the capability, the thing it says of it:
// after when the call was asked and when it runs out, it was below the fold of
// an 80x24 screen, on the page that exists to be read before answering. On a
// screen the class under it is the word a person reads it by (classRead), and the
// line is there for another server's call too, to say what is not known of it
// (revealsRead). Everything else reads the request as it is, in the same words
// whoever parked it.
func showView(sf plugin.Surface, r consent.Request, reveals bool, server string, screen bool, extra ...view.Pair) view.View {
	left := time.Until(r.Deadline).Truncate(time.Second)
	if left < 0 {
		left = 0
	}
	pairs := []view.Pair{{Key: "capability", Value: r.Cap}}
	class, handsOver, missing := r.Safety, revealsRead(reveals, ""), notPreviewed(r, "is a "+r.Safety)
	if screen {
		class, handsOver = classRead(r, reveals), revealsRead(reveals, server)
		switch {
		case server != "":
			missing = notPreviewed(r, "is not")
		case reveals:
			missing = notPreviewed(r, "hands over a stored value")
		}
	}
	if handsOver != "" {
		pairs = append(pairs, view.Pair{Key: "reveals", Value: handsOver})
	}
	if n := r.Identical(); n != "" {
		pairs = append(pairs, view.Pair{Key: "identical calls", Value: n + " wait — approving runs one of them, denying refuses them all"})
	}
	pairs = append(pairs, view.Pair{Key: "safety", Value: class})
	// What the agent wrote is plain on this page whatever it says: a person decides
	// by it, and a record called "validators" was drawn in the green of a check
	// that passed.
	if shown := textclean.CallRecords(r.Scopes); shown != "" {
		pairs = append(pairs, view.Pair{Key: "record", Value: shown, Status: view.GradePlain})
	}
	if r.Profile != "" {
		pairs = append(pairs, view.Pair{Key: "connection", Value: r.Profile, Status: view.GradePlain})
	}
	if line := r.Unread(); line != "" {
		pairs = append(pairs, view.Pair{Key: "masked", Value: line})
	}
	// Which agent asked, on the page where the operator decides. Omitted when
	// nothing was named, because "agent: —" on a detail page reads as a fact
	// about this request rather than as an absence of configuration.
	if r.Agent != "" {
		pairs = append(pairs, view.Pair{Key: "agent", Value: r.Agent, Status: view.GradePlain})
	}
	if r.Credential != "" {
		pairs = append(pairs, view.Pair{Key: "credential", Value: r.Credential, Status: view.GradePlain})
	}
	if hint := roleHint(sf, r); hint != "" {
		pairs = append(pairs, view.Pair{Key: "role", Value: hint})
	}
	// The reason is the refusal the agent was sent, which names the call by the
	// tool name the agent called (internal/grant's refuseMissing): "no active
	// grant for note_add", two lines under "capability note.add", on the page
	// of a person who never types the first spelling. Said here by the ID.
	why := r.Why
	if r.Cap != "" {
		why = strings.ReplaceAll(why, plugin.ToolName(r.Cap), r.Cap)
	}
	pairs = append(pairs,
		view.Pair{Key: "why you are being asked", Value: why, Status: view.GradePlain},
		view.Pair{Key: "asked", Value: format.Ago(r.AskedAt)},
		view.Pair{Key: "expires in", Value: format.Left(left)},
	)
	pairs = append(pairs, extra...)
	sections := []view.Section{
		{ID: "request", Title: "The request", View: view.KeyValue{Pairs: pairs}},
	}
	if len(r.Args) > 0 {
		arg := make([]view.Pair, 0, len(r.Args))
		keys := make([]string, 0, len(r.Args))
		for k := range r.Args {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			arg = append(arg, view.Pair{Key: k, Value: argValue(r.Args[k]), Status: view.GradePlain})
		}
		sections = append(sections, view.Section{
			ID: "arguments", Title: "Arguments", View: view.KeyValue{Pairs: arg}})
	}
	// The preview, and the sentence that bounds it. An operator reading
	// "would remove task 4" has to know whether they are reading a fact
	// about this call or a guess — and for a capability rta will not
	// preview, silence would read as "it would do nothing".
	body := r.Preview
	if body == "" {
		body = missing
	}
	sections = append(sections, view.Section{
		ID: "outcome", Title: "What it would do", View: view.Text{Body: body}})
	return view.Sections{Items: sections}
}

// notPreviewed says why there is no preview, in the caller's terms: what is what
// the call is instead of a destructive one.
func notPreviewed(r consent.Request, what string) string {
	switch {
	case r.Safety != string(plugin.Destructive):
		return "no preview: rta previews destructive calls, and this one " + what +
			" — the capability and its arguments above are the whole of it" + r.Less()
	case r.Profile != "":
		return "no preview: this call names a connection, and rta resolves connections only " +
			"after you answer — a preview run without one would describe the wrong place convincingly"
	default:
		return "no preview: either this capability comes from an external plugin, whose dry run " +
			"is a promise rta cannot check, or its preview did not finish in time"
	}
}

// answeredBy names the surface that answered, for the decision file and the
// ledger. It was the literal "cli" once, which the TUI inherited by
// dispatching this same capability — a label, not a lie, but a wrong one.
// answeredBy is measured, not asserted: the same origin a grant records,
// so a one-shot answer typed at a terminal reads as such and one issued by
// a process with no terminal — an agent with a shell answering its own
// question — reads as "command", the way a self-issued grant does.
func answeredBy(req plugin.Request) string {
	return grant.Origin(req.Surface(), term.IsTerminal(int(stdio.Real().Fd())))
}

// decide is how an approval is written, a var so a test can refuse it after a
// role was issued: the one failure that has something already done to report
// in it, and one a test cannot reach in time by waiting out a deadline.
var decide = (*consent.Held).Decide

// issueGrant is how a grant beside an answer is written, a var so that a test can refuse one
// after another stood.
var issueGrant = (*grant.Held).Issue

const (
	// queueTry is how long the queue is waited for with the grants held, well under what anybody
	// waits for those.
	queueTry = 200 * time.Millisecond
	// queuePause is how long both are free before the next try, several looks of whoever waits
	// for the grants.
	queuePause = 100 * time.Millisecond
)

// holdBoth holds the grants and then the queue, for the answer to id from the first grant that
// goes with it (consent.Held), or refuses where the call stopped waiting while the card was read
// or a passphrase typed: a grant is not left behind for a call that is gone.
//
// **A queue in use is waited for a moment at a time, with both free in between.** The grants are
// taken first so that nobody waits for them under the queue, and held through the whole wait for
// it they were kept from everybody else for longer than those wait: a counted call and a revoke
// were refused, and the use that a failed call gives back was lost. What was prepared can have
// become unissuable while the grants were free, as it can have before they were first taken: a
// grant is checked as it is written (grant.Held).
func holdBoth(sf plugin.Surface, id string) (*grant.Held, *consent.Held, *view.Error) {
	var until time.Time
	for {
		grants, verr := grant.Hold()
		if verr != nil {
			return nil, nil, verr
		}
		// From the first wait for the queue: the one for the grants has a patience of its own.
		if until.IsZero() {
			until = time.Now().Add(consent.Patience)
		}
		held, err := consent.Hold(id, queueTry)
		if err == nil {
			return grants, held, nil
		}
		grants.Release()
		if errors.Is(err, consent.ErrBusy) && time.Now().Add(queuePause).Before(until) {
			time.Sleep(queuePause)
			continue
		}
		if _, ok := consent.Find(id); !ok {
			return nil, nil, unknownRequest(sf, id)
		}
		return nil, nil, view.Errorf("agent.approve.failed", "%v", err)
	}
}

func runApprove(ctx context.Context, req plugin.Request, catalog func() []plugin.Capability, artifact func(string) (string, bool), refused rtagrant.RefusedBy) (view.View, error) {
	// As given, never trimmed, in show and deny too: the id is the one value
	// in an answer that says which question it answers, and approve and deny
	// declare it their record. An id is eight hex digits, so one with white
	// space around it names nothing waiting, and unknownRequest says so.
	id, verr := requestNamed(req, "agent.approve", catalog)
	if verr != nil {
		return nil, verr
	}
	if server := strings.TrimSpace(req.String("server")); server != "" {
		return remoteAnswer(ctx, req, server, id, true)
	}
	r, ok := consent.Find(id)
	if !ok {
		return nil, unknownRequest(req.Surface(), id)
	}
	// The whole role the call's line belongs to, issued through grant's own
	// flow — lines printed, ceiling per line, one passphrase, the team-role
	// rule — and then this call decided. Explicit, never a default: a
	// question about one call must not quietly become a day's authority.
	roleName := strings.TrimSpace(req.String("role"))
	if roleName != "" && strings.TrimSpace(req.String("ttl")) != "" {
		return nil, view.Errorf("agent.approve.either", "%s issues the whole role; %s issues this one line — pick one",
			req.Surface().InputName("role"), req.Surface().InputName("ttl")).WithInput("ttl")
	}
	ttl := strings.TrimSpace(req.String("ttl"))
	// The team's ceiling binds a live "yes" exactly as it binds `grant allow`:
	// `never`/`never-profile` are documented as needing nobody's agreement, not
	// as a default a rushed answer can override. Without this, a capability or
	// connection the policy forbids outright still reached internal/mcp's
	// askConsent — Reserve's refusal for "ceiling-suppressed" and "simply
	// ungranted" is deliberately the same core.grant.required, so an agent
	// cannot tell the two apart — and a bare `agent approve <id>` approved it
	// with no ceiling check anywhere in the path. Checked here, at the one
	// place a live approval is minted, rather than duplicated where the call
	// gets parked — a second gate that could disagree with this one is the
	// mistake checkAgainst's own comment (internal/grant/grant.go) already
	// names.
	//
	// First, before anything is asked or issued, and on every path: dry runs,
	// --yes and the TUI included. It ran here only for a person at a terminal
	// and otherwise after --role had issued the whole role, so a call the
	// policy forbids was refused with every line of the role already standing
	// and nothing in the answer to say so; and a preview promised a role and a
	// release that the ceiling was going to refuse.
	if verr := checkCeiling(r); verr != nil {
		return nil, verr
	}
	// A person at a terminal is shown what they are about to release, and asked
	// (confirmApprove). After the refusals that need no answer from anybody, so a
	// yes is never followed by a no the ceiling already knew.
	asked := !req.DryRun && !req.Yes && atTerminal(req)
	if asked {
		if !confirmApprove(r, roleName, ttl, revealsValue(catalog, r.Cap), "", letsOn(req, r, catalog, artifact, refused).Said()) {
			return declined(req.Surface(), r), nil
		}
	}
	var held *consent.Held
	defer func() { held.Release() }()
	// Which others go on by what is issued, read while the queue is held, since none goes on by
	// a grant meanwhile, and looked at again once it is let go (rtagrant.GoingOn).
	var goesOn rtagrant.GoingOn
	var issued view.View
	if roleName != "" {
		// Asked again, because a confirmation lasts as long as the person
		// reading the card takes, and a call that stopped waiting meanwhile
		// is not one to issue a day's authority in answer to. And once more as the
		// first grant is written (holdBoth), which can be a passphrase later.
		if _, ok := consent.Find(id); !ok {
			return nil, unknownRequest(req.Surface(), id)
		}
		v, err := rtagrant.IssueRole(ctx, roleFor(req, r), catalog, artifact, refused, id, func(issuing []grant.Grant) (grants *grant.Held, release func(), verr *view.Error) {
			if grants, held, verr = holdBoth(req.Surface(), id); verr == nil {
				goesOn = rtagrant.WouldGoOn(catalog, artifact, refused, id, issuing)
			}
			return grants, held.Release, verr
		})
		if err != nil {
			return nil, err
		}
		issued = v
	}
	if req.DryRun {
		if issued != nil {
			return issued, nil
		}
		what := r.Cap
		if shown := textclean.CallRecords(r.Scopes); shown != "" {
			what += " (" + shown + ")"
		}
		would := view.Text{Body: fmt.Sprintf("would approve %s for the agent waiting on request %s", what, id)}
		if goesOn := letsOn(req, r, catalog, artifact, refused).Said(); goesOn != "" {
			would.Body += ", and keep allowing it for " + ttl + "\n" + goesOn
		}
		if ttl != "" {
			if grants, _, verr := grantsFor(req, r, catalog, artifact, refused); verr == nil {
				for _, line := range rtagrant.WouldReplace(grants...) {
					would.Body += "\n" + line
				}
				would.Warnings = rtagrant.IssuedTogether(grants...)
			}
		}
		return would, nil
	}
	// The guard, before the decision and not after: answering consumes the
	// parked request, so a passphrase refused past that point would release
	// the call, lose the standing grant, and leave nothing to retry against.
	// Refused here, the request stays parked and the retry costs a rerun.
	// The one-shot answer itself stays passphrase-free on purpose — it
	// releases a single call an agent with a shell could have run directly,
	// while --ttl mints authority that outlives this conversation, which is
	// exactly what the guard exists to price.
	//
	// Nor is the passphrase asked for a grant that will not be issued: whether one
	// narrow grant can stand for this call is known before anybody types
	// anything, and a passphrase spent on a refusal buys nothing.
	var unissued *view.Error
	var prepared []grant.Grant
	var capped string
	if ttl != "" {
		prepared, capped, unissued = grantsFor(req, r, catalog, artifact, refused)
	}
	var signer *guard.Signer
	if ttl != "" && unissued == nil && guard.Enabled() {
		// The card had them, where one was shown.
		if !asked && req.Surface() == plugin.SurfaceCLI {
			rtagrant.BeforePassphrase(os.Stderr, rtagrant.WouldGoOn(catalog, artifact, refused, id, prepared).Said())
		}
		s, verr := guard.UnlockPrompted(req)
		if verr != nil {
			return nil, verr
		}
		signer = &s
	}
	// The grants, and then the call. Releasing it is what whoever waits is
	// looking for, and one that needs to know whether a grant covers it asks as
	// soon as it sees the answer (internal/mcp): written after the answer, the
	// grant was there or not by how long two files take to write.
	var standing []grant.Grant
	var note string
	if ttl != "" && unissued == nil {
		// Waited for ahead of the queue (consent.Held), and refused with the call unanswered
		// where they stay in use: the grant is part of what was asked, and the same command
		// issues it a moment later.
		grants, queue, verr := holdBoth(req.Surface(), id)
		if verr != nil {
			return nil, verr
		}
		held = queue
		defer grants.Release()
		standing, note, unissued = alsoGrant(grants, prepared, capped, signer)
		grants.Release()
		goesOn = rtagrant.WouldGoOn(catalog, artifact, refused, id, standing)
	}
	err := decide(held, id, true, answeredBy(req))
	_, waits := consent.Find(id)
	held.Release()
	if err != nil {
		if len(standing) == 0 && issued == nil {
			return nil, view.Errorf("agent.approve.failed", "%v", err)
		}
		// What was issued stands and is an answer of its own: a call that still waited for
		// this one goes on by that, and "was not released" of one that ran is not so. The same
		// lets the others on, and there is no receipt to say it. Whether it is gone is looked
		// for after them, who are given the time to go: seen to wait before, it was said to in
		// one refusal with the calls that had gone meanwhile, itself among them.
		went, fate := goesOn.Unanswered(ctx, waits), notReleased
		if waits {
			fate = goneAnyway
			if _, still := consent.Find(id); still {
				fate = stillWaits
			}
		}
		if len(standing) > 0 {
			return nil, unreleased(req.Surface(), r, err, fate, standing, unissued, went)
		}
		// The role was issued a moment ago and stands, whatever became of
		// the call: issuing it can take a passphrase and as long as typing
		// it takes, and a call's deadline can pass meanwhile. Still a
		// failure, because releasing the call is what was asked and it did
		// not happen — `agent approve <id> --role dev --yes && next` must not
		// run next — but one that names the role, who it went to and the
		// call that takes it back, as grant issue names the grants it wrote
		// before one failed. The bare agent.approve.failed this was hid every
		// grant just written. The agent and the take-back are the receipt's,
		// read from it rather than worked out again here: issuing resolved
		// the agent, which for a call made by the unnamed server is not the
		// request's empty one.
		agent, back := receiptPair(issued, "agent"), receiptPair(issued, "take back")
		verr := answerLost(r, err, fate, "role "+roleName+" was issued to "+agent+" and stands", went)
		if back != "" {
			verr = verr.WithHint("`" + back + "` takes the role back")
		}
		return nil, verr
	}
	pairs := []view.Pair{
		approved(req.Surface(), r, once, ""),
		{Key: "for", Value: "this call only"},
	}
	goesOn, stuck := goesOn.After(ctx)
	locks, _ := lockdown.NewPin().Covering(r.Agent, r.Credential)
	here := func(l lockdown.Lock) string { return "`" + l.LiftCall(req.Surface()) + "`" }
	warnings := append(lockedWarnings(req.Surface(), locks, here), stuck...)
	if len(standing) > 0 {
		warnings = append(warnings, rtagrant.IssuedTogether(standing...)...)
	}
	if issued != nil {
		warnings = append(warnings, view.WarningsOf(issued)...)
	}
	if w := kvWarning(r); w != "" {
		pairs = append(pairs, view.Pair{Key: "warning", Value: w})
	}
	if said := goesOn.Said(); said != "" {
		pairs = append(pairs, view.Pair{Key: "waiting", Value: said})
	}
	if ttl != "" {
		if unissued != nil {
			// The call is already approved; a bad --ttl must not read as if
			// nothing happened. With its hint, since the grant that was not
			// issued is often one the operator can still issue on purpose, and
			// the hint is how. A note beside a failure is the grants issued
			// before one failed, which stand.
			failed := *unissued
			failed.Message = "no grant was issued: " + unissued.Message
			if note != "" {
				pairs[0] = approved(req.Surface(), r, lasting(standing), "")
				pairs[1] = view.Pair{Key: "for", Value: note}
				failed.Message = "not every grant was issued: " + unissued.Message
			}
			return view.KeyValue{Pairs: pairs, Warnings: append(warnings, failed)}, nil //nolint:nilerr // the call is already approved; the grant that failed is reported in the answer, not as one
		}
		pairs[0] = approved(req.Surface(), r, lasting(standing), cappedFrom(ttl, capped)+goesOn.InBar())
		pairs[1] = view.Pair{Key: "for", Value: note}
	}
	if issued != nil {
		pairs[0] = approved(req.Surface(), r, withRole(roleName, issued), goesOn.InBar())
		pairs[1] = view.Pair{Key: "for", Value: "this call, and the whole of role " + roleName + " issued to " + r.Agent}
		items := []view.Section{{ID: "answer", Title: "Answered", View: view.KeyValue{Pairs: pairs}}}
		if s, ok := issued.(view.Sections); ok {
			items = append(items, s.Items...)
		}
		return view.Sections{Items: items, Warnings: warnings}, nil
	}
	return view.KeyValue{Pairs: pairs, Warnings: warnings}, nil
}

// What became of a call whose answer could not be written, as the refusal says it: that it had
// left the queue before the answer, that it waits as before, or that it is gone from there once
// what was issued beside the answer stood.
//
// The last was not approved, which its record says, and a person who is told that it was not
// released asks the agent to run it a second time. One that still waits may go on yet, by what
// stands.
const (
	notReleased = "was not released"
	stillWaits  = "was not released and still waits"
	goneAnyway  = "no longer waits, though the answer to it could not be written"
)

// answerLost is the refusal of an answer to r that could not be written after what was issued
// beside it, which stands. fate is what became of the call, and went the lines about the calls
// that went on meanwhile, or should have (rtagrant.GoingOn.Unanswered).
func answerLost(r consent.Request, err error, fate, issued, went string) *view.Error {
	code := "agent.approve.unreleased"
	if fate == goneAnyway {
		code, issued = "agent.approve.unwritten", issued+", and lets on what it covers"
	}
	return view.Errorf(code, "%s %s: %v; %s%s", agentcall.Named(r.Cap, r.Scopes), fate, err, issued, went)
}

// unreleased is answerLost for the grants of --ttl, naming them and the calls that take them
// back: the counterpart of what a role issued for such a call says. unissued is why the rest of
// them were not issued, nil when they all were.
func unreleased(sf plugin.Surface, r consent.Request, err error, fate string, standing []grant.Grant, unissued *view.Error, went string) *view.Error {
	names, back := make([]string, len(standing)), make([]string, len(standing))
	for i, g := range standing {
		names[i], back[i] = grantNamed(g), "`"+rtagrant.TakeBack(sf, g)+"`"
	}
	grants, them := "the grant on "+names[0]+" was issued and stands", "takes it back"
	if len(names) > 1 {
		grants, them = "the grants on "+format.And(names)+" were issued and stand", "take them back"
	}
	if unissued != nil {
		grants = "not every grant was issued: " + unissued.Message + "; " + grants
	}
	return answerLost(r, err, fate, grants, went).WithHint(format.And(back) + " " + them)
}

// checkCeiling holds a parked call to the team's ceiling as a grant for it
// would be held: record by record, every one it names. It was asked with the
// call's record when there was one and with none otherwise, so a call naming
// two — every kv.rename, whose ScopeAlso names where the key goes — was read
// as a grant naming no record, and `require-scope: [kv.rename]` refused a
// call that named both of its own.
func checkCeiling(r consent.Request) *view.Error {
	for _, scope := range records(r) {
		if verr := grant.CheckCeiling(r.Cap, scope, r.Profile); verr != nil {
			return verr
		}
	}
	return nil
}

// records is what a parked call names, as grants would name it: each record,
// or the empty one a call about the capability itself names.
func records(r consent.Request) []string {
	if len(r.Scopes) == 0 {
		return []string{""}
	}
	return r.Scopes
}

// grantNamed is a grant as an answer names it: its target, and its record as the
// gate compares one.
func grantNamed(g grant.Grant) string {
	if g.Scope == "" {
		return g.Target
	}
	return g.Target + " " + textclean.Record(g.Scope)
}

// alsoGrant issues the grants rtagrant.Answer built, signed with signer when the
// guard is on, and hands back the ones it issued beside the words for them. held is the lock
// of the grants.
//
// One at a time, as a role's lines are issued: internal/grant writes a grant
// at a time. Should one fail after another stood, the note names those that
// stand beside the refusal, so the answer never claims a grant it did not
// issue nor hides one it did. What a grant took the place of is said after them
// (rtagrant.Replaces): one that stood and did not cover the call, for a plugin
// upgraded since, is replaced by what was typed here. capped is the builder's word on a window
// shorter than asked, and which ceiling bit: "capped" with no source sends the
// operator to change a flag that was never the problem.
func alsoGrant(held *grant.Held, prepared []grant.Grant, capped string, signer *guard.Signer) (issued []grant.Grant, note string, _ *view.Error) {
	// Named as narrowly as each grant is: "note.rm 6 for the next 15m", not
	// "note.rm for the next 15m", which promised the next note.rm too — and
	// that one parked and expired, to an operator who had just been told
	// it would not.
	var names, replaced []string
	said := func() string {
		return strings.Join(append([]string{"this call, and " + format.And(names) + " " + forTheNext(prepared[0])}, replaced...), "; ")
	}
	// The window starts now, as each grant is written, and not when the builder
	// ran before the passphrase was asked for (Grant.StartingAt).
	now := time.Now()
	for i := range prepared {
		prepared[i] = prepared[i].StartingAt(now)
	}
	for _, g := range prepared {
		// Signed after the Grant is fully built, so the signature covers the
		// struct as issued; Issue's own backstop refuses if the guard is on and
		// no signer reached this far.
		if signer != nil {
			grant.SignWith(*signer, &g)
		}
		old, verr := issueGrant(held, g)
		if verr != nil {
			if len(issued) == 0 {
				return nil, "", verr
			}
			return issued, said(), verr
		}
		if old != nil {
			replaced = append(replaced, rtagrant.Replaces(*old))
		}
		issued, names = append(issued, g), append(names, grantNamed(g))
	}
	if capped != "" {
		return issued, said() + "; " + capped, nil
	}
	return issued, said(), nil
}

func runDeny(ctx context.Context, req plugin.Request, catalog func() []plugin.Capability) (view.View, error) {
	id, verr := requestNamed(req, "agent.deny", catalog)
	if verr != nil {
		return nil, verr
	}
	if server := strings.TrimSpace(req.String("server")); server != "" {
		return remoteAnswer(ctx, req, server, id, false)
	}
	r, ok := consent.Find(id)
	if !ok {
		return nil, unknownRequest(req.Surface(), id)
	}
	if req.DryRun {
		return view.Text{Body: "would deny " + r.Cap + " for request " + id}, nil
	}
	if err := consent.Decide(id, false, answeredBy(req)); err != nil {
		return nil, view.Errorf("agent.deny.failed", "%v", err)
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "denied", Value: agentcall.Named(r.Cap, r.Scopes)},
		{Key: "the agent", Value: "gets your answer rather than a timeout"},
	}}, nil
}

// unknownRequest is the answer when an id names nothing answerable.
//
// Every capability here that takes an id funnels through it — show, approve and
// deny — so that the one case worth distinguishing is distinguished in one
// place. That case is a request that *is* on disk and does not describe the
// call it is bound to: something rewrote it after rta parked it, which is an
// attempt to have the operator approve one call while reading another. It is
// refused either way, and reporting it as "no request is waiting" would file
// an attack on the consent prompt under housekeeping — the operator would
// shrug at a stale id and never learn that something on their machine is
// writing into rta's data directory.
//
// sf is the surface asking, for the capability its refusal names.
func unknownRequest(sf plugin.Surface, id string) *view.Error {
	q, err := consent.Scan()
	if err == nil {
		for _, bad := range q.Tampered {
			if bad != id {
				continue
			}
			return view.Errorf("agent.request.tampered",
				"request %q does not describe the call it is bound to, so it cannot be answered", id).
				WithHint("something rewrote it after rta parked it — the call it really names was " +
					"never released, and " + sf.CapabilityName("audit.doctor") + " reports this; whatever can write " +
					"rta's data directory is the thing to look at" + OtherBuildParks())
		}
	}
	e := view.Errorf("agent.request.unknown", "no request %q is waiting", id).WithInput("id")
	if err != nil || len(q.Waiting) == 0 {
		return e.WithHint("nothing is waiting — a parked call expires on its own, and the agent is told")
	}
	ids := make([]string, 0, len(q.Waiting))
	for _, r := range q.Waiting {
		ids = append(ids, r.ID)
	}
	sort.Strings(ids)
	return e.WithHint("waiting right now: " + strings.Join(ids, ", "))
}

// OtherBuildParks is what a request that does not describe its call can be besides
// rewritten, "" unless a server open now runs another build of rta. A server keeps the
// code it started with, and how a call is bound to its request is that code's: after an
// upgrade that changed it, a call the old server parks reads here as one that something
// rewrote. Said only then, so that the alarm is the alarm alone where it can be nothing else.
//
// Shared with `rta doctor`, which reports the same requests.
func OtherBuildParks() string {
	if len(session.OtherBuilds(session.Self())) == 0 {
		return ""
	}
	return "; a call parked by a server open on another build of rta can read this way too — " +
		"reconnect its client, and have the agent ask again"
}

// whyLine is the last column: the refusal or error, and — where there was
// one — the admission that calls just before this one went unrecorded.
//
// On the row rather than in a footnote, because the gap has a position: an
// operator reading down this column to find out what happened at 14:32 has
// to be able to see that something at 14:32 is missing.
func whyLine(e agentlog.Entry) string {
	why := e.Reason
	// What the host knew and did not say to the agent (agentlog.Entry.Note),
	// beside the sentence the agent heard: it is written for the person who
	// reads this column, and a column that drops it leaves the only place that
	// says why a grant that looks healthy was refused as a field of the file.
	if e.Note != "" {
		if why == "" {
			why = e.Note
		} else {
			why += " — " + e.Note
		}
	}
	if e.Missed == 0 {
		return why
	}
	note := "(" + format.CountOf(int(e.Missed), "call") + " before this one could not be recorded)"
	if why == "" {
		return note
	}
	return why + " " + note
}

// choices is the waiting calls where a person picks one of several, one to a line: the id,
// apart from the rest by between, the call, who asked and how long ago. The same call from two
// clients of one server is two entries, and who asked is what tells them apart; two that name
// no record are told apart by what they were called with. One wording for the list a command
// answers with and for what a shell completes, which are the same choice.
func choices(catalog func() []plugin.Capability, waiting []consent.Request, between string) []string {
	declares := declarer(catalog)
	out := make([]string, len(waiting))
	for i, r := range waiting {
		out[i] = r.ID + between + agentcall.Named(r.Cap, r.Scopes)
		var d declared
		if declares != nil {
			d = declares(r.Cap)
		}
		if given := r.Given(d.inputs); given != "" {
			out[i] += " — " + given
		}
		if who := r.Who(); who != "" {
			out[i] += "  (" + who + ", " + format.Ago(r.AskedAt) + ")"
		}
	}
	return out
}

// argValue is one argument as a person reads it beside the record: a string
// as textclean.Record shows one, since an argument is where the record came
// from, and anything else as it prints.
//
// The arguments are the text the call runs with, exactly (the bridge masks
// credentials and changes nothing else), so a character that draws as nothing
// is in the value and Record names it: an argument can no longer read as the
// bare record. The records the call named are kept beside them, a ledger row's
// Records and a request's Scopes, and those are what the record column and pair
// show.
//
// A list element by element, in the brackets Go prints one in, since a list
// is where a capability taking several records names them — net hosts add's
// hostnames — and printed whole it showed a padded one as the bare one. The
// two types are the two a list arrives as: []string from the bridge, []any
// once a request or a ledger line is read back from its JSON.
func argValue(v any) string {
	switch t := v.(type) {
	case string:
		return textclean.Record(t)
	case []string:
		return "[" + textclean.Records(t) + "]"
	case []any:
		shown := make([]string, len(t))
		for i, e := range t {
			shown[i] = argValue(e)
		}
		return "[" + strings.Join(shown, " ") + "]"
	}
	return fmt.Sprintf("%v", v)
}

// argsLine renders arguments for one table cell: compact, ordered, and
// never wider than a person will read.
func argsLine(args map[string]any) string { return clip(strings.Join(argsGiven(args), " ")) }

// argsGiven is each argument with its value, whole and in the arguments' order.
func argsGiven(args map[string]any) []string {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+argValue(args[k]))
	}
	return parts
}

// clip bounds one table cell.
//
// Counted in runes, and cut on a rune boundary. A byte slice through text an
// agent chose ends in a replacement character whenever it is not ASCII — in
// the column a person reads while deciding whether to approve the call, which
// is the last place to put a mystery character.
func clip(line string) string { return format.Clip(line, 60) }

// parseSince reads what "since" means to a person: a span back from now, a
// day by its name or its date, or an exact instant.
//
// Several spellings because several questions ask it — "the last two hours"
// while something is going wrong, "today" or "yesterday" when writing it up,
// and an exact timestamp when joining this record against another system's. Refused rather
// than guessed at when it is none of them: a filter that silently matched
// everything would report an empty record as a quiet one.
//
// **A time of day the clock showed twice or never is said, not picked.** One
// it never showed (the night the clocks went forward) is refused, as `time at`
// refuses it: Go moves it an hour on, which drops the calls of the first half
// hour from an audit filter without a word. One it showed twice (the night they
// went back) is read as the earlier of the two, the reading that keeps every
// call the person could have meant, and the second return is the sentence the
// listing carries to say so and to name the other.
func parseSince(raw, code string) (time.Time, string, *view.Error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, "", nil
	}
	zone := timefmt.Zone()
	// A day by its name starts at the midnight the clock showed, so the
	// calls of yesterday evening are in "yesterday" and not in a span
	// counted back from this minute. Built from the date and not by
	// subtracting a day's hours, which a clock change makes an hour out.
	switch strings.ToLower(raw) {
	case "today", "yesterday":
		y, m, d := time.Now().In(zone).Date()
		if strings.EqualFold(raw, "yesterday") {
			d--
		}
		return time.Date(y, m, d, 0, 0, 0, 0, zone), "", nil
	}
	if d, err := format.ParseWindow(raw); err == nil {
		if d < 0 {
			d = -d
		}
		return time.Now().Add(-d), "", nil
	}
	if t, ok := timefmt.ParseInstant(raw, zone); ok {
		if wall, skipped := timefmt.SkippedWallClock(raw, zone); skipped {
			return time.Time{}, "", view.Errorf(code,
				"%q never showed on this machine's clock — the clocks went forward over it", raw).
				WithHint("name the instant with an offset (" + timefmt.SkippedExample(wall, t) +
					"), or write a time the clock did show")
		}
		if first, second, twice := timefmt.AmbiguousWallClock(raw, zone); twice {
			return first, fmt.Sprintf("%q is a time the clock showed twice that day: listing from the earlier, %s, "+
				"and the later one is %s — add an offset to name the one meant",
				raw, first.Format(time.RFC3339), second.Format(time.RFC3339)), nil
		}
		return t, "", nil
	}
	if field := timefmt.OutOfRange(raw, zone); field != "" {
		return time.Time{}, "", view.Errorf(code,
			"%q is written as a date, but its %s is out of range", raw, field).WithHint(timefmt.RangeHint)
	}
	wrong := "is not a time this understands"
	if _, err := format.ParseWindow(raw); errors.Is(err, format.ErrNoUnit) {
		wrong = "is a number with no unit"
	}
	return time.Time{}, "", view.Errorf(code, "%q %s", raw, wrong).
		WithHint("`today` or `yesterday`, a span back from now (`2h`, `15m`, `3d`), a day (`2026-08-30`), " +
			"or an exact instant (`2026-08-30T14:00:00Z`)")
}

// stampFormat decides how much of an instant a row has to carry.
//
// It is the compact listing's: "what did it touch while I was in that
// meeting" is read on a terminal minutes later, where a date on every row is
// width taken from the arguments column. So the date appears exactly when it
// is load-bearing: when the rows are not all from today. What an archive is
// read from months later carries the record's own instant instead (logColumns).
//
// The same shape as the agent column beside it, which appears only once a row
// can fill it — a column that says nothing is a column people learn to skip.
//
// Today is now's, passed in rather than read here: a test that makes its rows
// "from today" and this reading the clock again a moment later disagreed on
// which day it was whenever midnight fell between the two readings.
func stampFormat(entries []agentlog.Entry, now time.Time) string {
	const timeOnly, dated = "15:04:05", "2006-01-02 15:04:05"
	today := now.Local().Format("2006-01-02")
	for _, e := range entries {
		if e.At.Local().Format("2006-01-02") != today {
			return dated
		}
	}
	return timeOnly
}

func joinSeqs(seqs []int64) string {
	parts := make([]string, 0, len(seqs))
	for _, s := range seqs {
		parts = append(parts, strconv.FormatInt(s, 10))
	}
	return strings.Join(parts, ", ")
}
