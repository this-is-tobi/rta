// Package mcp bridges the capability registry to a Model Context Protocol
// server. Every capability becomes an MCP tool generated from the same
// declared inputs the CLI uses — zero per-capability work.
//
// One gate: reads are free, and everything else needs a grant a person
// issued (internal/grant). It is enforced host-side — annotations are
// advisory for clients, never our enforcement mechanism.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/internal/textclean/frame"
	"github.com/this-is-tobi/rta/internal/tlstrust"
	"github.com/this-is-tobi/rta/internal/toolcall"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// statelessRevision is the first MCP protocol revision without the initialize
// handshake: a client calls server/discover and sends its info on every
// request instead.
const statelessRevision = "2026-07-28"

// handshakeRevisions are the protocol revisions the SDK speaks that open with
// the handshake, the ones NewServer offers. Revisions are dates, so they
// order as strings.
func handshakeRevisions() []string {
	var out []string
	for _, v := range sdk.SupportedProtocolVersions() {
		if v < statelessRevision {
			out = append(out, v)
		}
	}
	return out
}

// NewServer builds an MCP server exposing the registry's capabilities.
func NewServer(reg *registry.Registry, version string, opts Options) *sdk.Server {
	// The gate reads provenance from the catalogue it is gating, and this is
	// the line that makes forgetting impossible: a caller who does not set
	// Origin gets the registry they already handed over, not a lookup that
	// answers "unknown" for everything.
	//
	// The earlier shape of this fix was a BuiltIn set the caller had to
	// populate, and it was wrong for exactly the reason this line exists — a
	// security control whose zero value silently removes functionality
	// teaches people to fill in a field rather than to be right. Defaulting
	// it here means the only way to get an unwired gate is to pass a lookup
	// on purpose.
	if opts.Origin == nil {
		opts.Origin = reg.Origin
	}
	// Snapshot the guard before serving anything — see the check beside
	// grant.Reserve for what this closes. Taken here so every handler shares
	// one observation: a server that read the state fresh per call would
	// believe the rollback the pin exists to catch.
	opts.guardPin = guard.TakePin()
	// The lock pin is the opposite temperament for the opposite reason: it
	// re-reads per call, because a lock placed mid-incident must land on the
	// next request — while remembering the last verified set, so deleting
	// the file is not an unlock for the process an attacker is talking
	// through. One pin per server, shared by every handler.
	opts.locks = lockdown.NewPin()
	if opts.refusals == nil {
		opts.refusals = newBackoff(refusalFree, refusalWindow, refusalStep, refusalMax)
	}
	if opts.pace == nil {
		opts.pace = newPacer(openBurst, openRate, openQueue)
	}
	if opts.underway == nil {
		opts.underway = newUnderway(mostUnderway, mostUnderwayBytes)
	}
	opts.ended = &endedGrants{}
	opts.read = &lastRead{}
	offered := opts.Offered(reg)
	opts.tools = map[string]bool{}
	for _, c := range offered {
		opts.tools[c.ID] = true
	}
	opts.refused = newRefusedRows(opts, offered, reg.Capabilities())
	// Once for the server, whichever way a client is first known: what Connected
	// does is a write, and a call is no place for one more.
	var met sync.Once
	meet := func(client *sdk.Implementation) {
		if opts.Connected != nil {
			met.Do(func() { opts.Connected(implementationName(client)) })
		}
	}
	server := sdk.NewServer(&sdk.Implementation{
		Name:    "rta",
		Title:   "RTA",
		Version: version,
	}, &sdk.ServerOptions{
		Instructions: handshakeInstructions(offered, opts),
		// The revisions that open with the handshake, and only those:
		// everything that knows a client is there before it calls hangs off
		// it (InitializedHandler, below), and 2026-07-28 has none. The SDK's
		// own client starts with that revision, and called tools for a whole
		// session while `agent overview` said nothing was connected, `grant
		// revoke` dropped its still-connected warning and the TUI's lock form
		// its agent. Offered these, a client falls back to the handshake.
		// Adopting the stateless revision is recording the session from the
		// first request that carries the client's info, on purpose, with
		// TestADefaultClientIsRecordedAsConnected moved to it.
		SupportedProtocolVersions: handshakeRevisions(),
		// The handshake is the moment a client exists: before it there is
		// a process nobody has spoken to, after it an agent that may call.
		// One that never sends the notice may call too (meetCallers).
		InitializedHandler: func(_ context.Context, req *sdk.InitializedRequest) {
			var info *sdk.Implementation
			if req != nil && req.Session != nil {
				if p := req.Session.InitializeParams(); p != nil {
					info = p.ClientInfo
				}
			}
			meet(info)
		},
	})

	known, ids := map[string]bool{}, map[string]string{}
	for _, c := range offered {
		server.AddTool(toolDef(c, opts), handler(c, opts, reg))
		known[plugin.ToolName(c.ID)], ids[plugin.ToolName(c.ID)] = true, c.ID
	}
	// The bound first: what is past it is refused before anything is done for it.
	server.AddReceivingMiddleware(boundCalls(ids, opts), meetCallers(meet), recordUnknownTools(known, opts), followProfiles(server, reg, opts, offered))
	return server
}

// meetCallers tells meet of the client a tools/call comes from. The notice that ends
// the handshake is the client's to send and the SDK answers calls without it, so a
// client that left it out called tools while everything that says who is connected
// said nobody was.
func meetCallers(meet func(client *sdk.Implementation)) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			if r, ok := req.(*sdk.CallToolRequest); ok {
				meet(r.ClientInfo())
			}
			return next(ctx, method, req)
		}
	}
}

// recordUnknownTools writes a row for a tools/call naming a tool the
// catalogue does not have. The SDK answers those itself, before any handler
// runs, and so before the record was written: an agent reaching for
// grant_allow or kv_rm on a server that did not expose them left no trace,
// and those are exactly the calls an operator grepping outcome=refused is
// looking for. The name is bounded and cleaned like a client's own name,
// because it is the caller's to choose. The row is written as that of any refused call is
// (refusedRows).
//
// The answer names the nearest tool this server offers, when one is close
// enough to be a slip of the keyboard (`kv_gett`, `pg_schema` for
// `pg_schema_dump`, `kv.get` for `kv_get`): the names are area_thing_action and
// easy to near-miss, and the other two surfaces already answer a misspelt
// command with its nearest, so an agent that mistyped one of two hundred names
// corrects itself instead of fetching the whole tool list again or guessing at
// a different tool. The candidates are the offered names and nothing else, and
// the answer is a function of those and the word typed, so a capability that is
// never a tool (`grant_allow`) is answered exactly as a name that does not
// exist at all is — the uniformity the docs promise for it — and no suggestion
// can lead an agent to a name that is withheld from it.
func recordUnknownTools(known map[string]bool, opts Options) sdk.Middleware {
	offered := make([]string, 0, len(known))
	for name := range known {
		offered = append(offered, name)
	}
	slices.Sort(offered)
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			if method == "tools/call" {
				if r, ok := req.(*sdk.CallToolRequest); ok && r.Params != nil && !known[r.Params.Name] {
					name := agentlog.Clip(textclean.Terminal(r.Params.Name), maxClientName)
					// Cap as well as Tool: every surface shows the
					// capability column, so a row with only the wire name
					// reads as a call to nothing at all — and this row exists
					// precisely so an operator grepping outcome=refused can
					// see what was reached for. There is no capability ID to
					// map it back to, so the name the caller chose is the
					// most honest thing to put there.
					rec := agentlog.Entry{
						Cap: name, Tool: name, Outcome: agentlog.Refused, Auth: agentlog.Blocked,
						Agent: opts.Agent, Client: clientName(r), Credential: credentialName(ctx),
						Session: opts.Session, Code: unknownTool, Reason: "no such tool on this server",
					}
					opts.recordRefused(ctx, rec, rowInTurn)
					// The bounded name, not the raw one: the work of finding the
					// nearest is the product of two lengths, and the caller
					// chooses this one.
					if nearest := nearestTool(name, offered); nearest != "" {
						return nil, &jsonrpc.Error{
							Code:    jsonrpc.CodeInvalidParams,
							Message: fmt.Sprintf("unknown tool %q — did you mean %s?", name, nearest),
						}
					}
				}
			}
			return next(ctx, method, req)
		}
	}
}

// unknownTool is the code of a call to a tool that is not offered.
const unknownTool = "core.mcp.unknown"

// nearestTool is the tool among offered that a name nobody offers was most
// likely meant to be, or "" when none is close enough to say so with the
// confidence a correction carries. offered is sorted, so a tie is the same
// answer every time.
//
// **The same area, and one slip away.** near.Word, which answers a misspelt
// command and a misspelt config key, allows a third of the word's length, and
// that is tuned for the one word of a command. A tool name is three words, and
// two names two edits apart are usually two tools: over the capabilities that
// are never tools it called `kv_edit` `kv_init` (which writes), `agent_log`
// `git_log`, `lock_list` `note_list` and `keys_restore` `kv_restore`, a person's
// verb turned into a stranger's tool with the confidence of a spelling fix.
// So a suggestion has to be in the area the word names — the word before the
// first underscore; most of what is only a person's has an area no tool has,
// and where one is shared (`kv_edit` beside `kv_init`) the two words differ by
// more than a slip — and be one letter added, dropped, changed or swapped, or
// the start of the one tool it could be the start of (`pg_schema` for
// `pg_schema_dump`; `kv_re` is the start of four, and names none). The
// spellings an agent writes out of habit from a capability's ID or a flag,
// `kv.get` and `kv-get`, read as the underscore they stand for.
//
// Case-insensitive, as near.Word is. An area with a typo in it is not
// answered: a name that matches no area gives nothing to be near.
func nearestTool(typed string, offered []string) string {
	name := strings.ToLower(strings.NewReplacer(".", "_", "-", "_").Replace(typed))
	area, _, _ := strings.Cut(name, "_")
	best, bestDistance := "", 2
	unfinished, starts := "", 0
	for _, tool := range offered {
		if toolArea, _, _ := strings.Cut(tool, "_"); toolArea != area {
			continue
		}
		if len(name) >= 3 && strings.HasPrefix(tool, name) {
			unfinished, starts = tool, starts+1
		}
		// Two names whose lengths differ by more than one are not one edit
		// apart, and the distance is the product of the two lengths.
		if len(tool)-len(name) > 1 || len(name)-len(tool) > 1 {
			continue
		}
		if d := near.Distance(name, tool); d < bestDistance {
			best, bestDistance = tool, d
		}
	}
	if best == "" && starts == 1 {
		return unfinished
	}
	return best
}

// reg is passed rather than read off Options because it is what the gate needs
// and forgetting it must not be possible: NewServer already holds the registry
// this catalogue came from, so wiring it here means there is no field a caller
// can leave nil and lose a check with.
func handler(c plugin.Capability, opts Options, reg *registry.Registry) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (res *sdk.CallToolResult, err error) {
		if opts.Shutdown != nil {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			defer cancel()
			defer context.AfterFunc(opts.Shutdown, cancel)()
		}
		// Every call is recorded, whatever becomes of it: the
		// refusals are the half an operator most wants back. The zero
		// values say "refused before anything could authorize it", which
		// is what an exit before the gate actually was.
		rec := row{Entry: agentlog.Entry{
			Cap: c.ID, Tool: plugin.ToolName(c.ID),
			Outcome: agentlog.Refused, Auth: agentlog.Blocked,
			Agent: opts.Agent, Client: clientName(req), Credential: credentialName(ctx),
			Session: opts.Session,
		}}
		// A panic anywhere in call() — in a capability's own Run, or in this
		// package — must cost this one call, not every other agent and tool
		// attached to the same `mcp serve` process. go-sdk runs each
		// tools/call in its own unrecovered goroutine, so nothing upstream of
		// this catches it: an unrecovered panic here takes the whole server
		// down mid-flight for everyone, from the least-privileged caller the
		// surface has. Recovered rather than left to crash, the same
		// direction refusedBy already treats every other failure: the record
		// still gets written, and the caller gets a refusal instead of a
		// hang-up.
		defer func() {
			if r := recover(); r != nil {
				opts.logf("%s panicked, recovered: %v\n%s", c.ID, r, debug.Stack())
				verr := view.Errorf("core.mcp.panic", "%s failed unexpectedly", plugin.ToolName(c.ID))
				refusedBy(&rec, verr)
				res, err = errResult(verr), nil
			}
			// Before the call is answered in every case, and a refusal only once it has
			// waited (refusedRows): a caller that hangs up meanwhile leaves its trace.
			if rec.Outcome == agentlog.Refused {
				if rec.Auth == agentlog.Live {
					// It had the approval, which one call has.
					rec.at = rowAtOnce
				}
				opts.recordRefused(ctx, rec.Entry, rec.at)
				return
			}
			if rec.paid > 0 {
				opts.pace.owe(refusalKey(ctx, opts), rowCost(rec.Entry)-rec.paid)
			}
			record(opts.logf, rec.Entry)
		}()
		res, err = call(ctx, c, opts, reg, req, &rec)
		if rec.Outcome == agentlog.Failed && cancelledByClient(ctx, opts) {
			// The client's own cancel, said as one. The work stopped because
			// the context it ran under was cancelled, and the capability said
			// so in its own words — `fs.hash.read: context canceled` — which
			// the record kept as the capability failing to read its file. A
			// call the client abandons while parked is recorded apart
			// already (core.consent.abandoned); one it cancels while running
			// is now too. The answer goes to a client that has stopped
			// listening, and says the same.
			verr := view.Errorf("core.mcp.cancelled", "the client cancelled the call while it ran")
			failedBy(&rec, verr)
			res, err = errResult(verr), nil
		}
		return res, err
	}
}

// cancelledByClient reports whether ctx ended because the client cancelled the
// call, and not because the server is shutting down, which cancels it too.
func cancelledByClient(ctx context.Context, opts Options) bool {
	return errors.Is(ctx.Err(), context.Canceled) && (opts.Shutdown == nil || opts.Shutdown.Err() == nil)
}

// call is the handler's body, with rec filled in as it goes so that the one
// place that writes the ledger sees what happened on every path.
func call(ctx context.Context, c plugin.Capability, opts Options, reg *registry.Registry,
	req *sdk.CallToolRequest, rec *row) (*sdk.CallToolResult, error) {
	// The frozen check comes before every other gate — validation, paths,
	// grants, consent — because it answers a different question: not "may
	// this call proceed" but "is this caller allowed to ask". A locked
	// principal is refused outright and never parked as a consent question:
	// a lock is the "stop asking me" control for an incident in progress,
	// and it covers the read tier the grant gate never touches — which is
	// exactly the surface a misbehaving agent's bearer token still opened
	// after every grant was revoked.
	if l := opts.frozen(credentialName(ctx)); l != nil {
		verr := lockdown.Refusal(l)
		refusedBy(rec, verr)
		return errResult(verr), nil
	}
	{
		values := map[string]any{}
		if raw := req.Params.Arguments; len(raw) > 0 {
			decoded, err := toolcall.Decode(raw)
			if err != nil {
				verr := view.Errorf("core.mcp.badargs", "arguments must be a JSON object").
					WithHint(err.Error())
				refusedBy(rec, verr)
				return errResult(verr), nil
			}
			values = decoded
			// `"arguments": null` is legal JSON and legal MCP — the field is
			// optional and clients do send it explicitly — and unmarshalling
			// null into a map sets the map to nil rather than leaving the
			// empty one alone. Every write below then panics, which on this
			// surface means one schema-valid call from an unprivileged agent
			// killing `rta mcp serve` for every tool attached to it. Found by
			// a test that passed nil arguments to a capability that declares
			// a default; the panic needs both, which is why four hundred
			// tests missed it.
			if values == nil {
				values = map[string]any{}
			}
		}
		rec.sent(c, values)
		// The published schema says integer, enum, array-of-string — and
		// nothing between here and the handler enforces any of that. The SDK
		// says so itself: unmarshalling and validating against the schema are
		// the caller's responsibility (go-sdk's Server.AddTool doc comment).
		// Without this, a wrong-typed argument was indistinguishable from an
		// omitted one — Request.Int and Request.String both return the zero
		// value on a type mismatch rather than reporting one — so
		// sys_ps {"limit": "3"} (schema: integer) silently returned every
		// process at the default limit instead of three, no error, no
		// warning. Checked against what the caller actually sent, before
		// defaults or Local-stripping touch the map: a default is our own
		// value and always well-typed, so only what arrived over the wire
		// needs the scrutiny.
		//
		// And before the gate, for what the declaration takes as well as for
		// its shape: an out-of-range timeout cleared the grant gate, spent
		// the one use a --max-uses 1 grant had, and was then refused by the
		// guard in front of the handler — so the corrected retry was refused
		// for want of a grant.
		//
		// Whether the call may name a connection at all is asked here too, of
		// the file as it is now: the same read takeProfile holds an unprofiled
		// call to, so what is refused as an argument the tool does not have and
		// what is refused for naming none cannot disagree about the same area. A
		// file that cannot be read says nothing of whether the area has
		// connections, so no name is refused as unknown on its strength; it goes
		// on to the gate, which refuses what nobody granted.
		//
		// It is the call's one read: the grant gate's pin is stamped from it and
		// the connection is resolved from it, so the two cannot be two moments
		// of a file somebody is editing (Options.connectionsFor). The one other
		// read is after a consent wait, and is compared with this one.
		connections, connectionsKnown := opts.connectionsFor(ctx)
		takesProfile := toolcall.TakesProfile(c, connections.ProfilesFor(plugin.Namespace(c.ID))) ||
			!connectionsKnown && plugin.Profilable(c)
		if verr := toolcall.Validate(c, takesProfile, values); verr != nil {
			refusedBy(rec, verr)
			return errResult(forAgent(rec, c, verr)), nil
		}
		// A plugin whose section in the operator's file was not applied does
		// not run on its own defaults instead (pluginconf.Resolver.Withheld),
		// here as at a terminal. Before the gate, so the call spends no grant
		// and parks no question it could only be refused after. The agent is
		// told that much, and the record which section and why, with the
		// command that fixes it: the operator's file is the operator's to read.
		if p, withheld := opts.withheld(c); withheld {
			verr := view.Errorf("core.config.unapplied",
				"%s was not run: rta did not apply the operator's configuration of %s, and it does not run without it",
				plugin.ToolName(c.ID), plugin.Namespace(c.ID)).WithHint(readTheRecord())
			refusedBy(rec, verr)
			rec.Note = agentlog.Clip(p.String(), maxReason)
			return errResult(verr), nil
		}
		// The profile comes out of the arguments here — before defaults, before
		// Local-stripping, and above all before the gate — because it is the
		// host's, not the capability's. "profile" is a reserved input name, so
		// no plugin can declare one and no handler will ever see it in its
		// Request.
		//
		// **The decoded argument is the only source.** Not config, not a
		// session file, not an environment variable: the string the gate checks
		// and the string the call is filled from have to be the same string by
		// construction, or a person's consent and the connection that was
		// actually touched can disagree. `rta use` deliberately does not reach
		// this surface for exactly that reason.
		profileName, verr := takeProfile(c, values, connections, connectionsKnown)
		if verr != nil {
			refusedBy(rec, verr)
			return errResult(verr), nil
		}
		rec.Profile = profileName
		// Local fields are dropped whatever the caller sent: they are absent
		// from the schema, so anything arriving under that name was guessed,
		// and a guessed credential is the one case worth discarding rather
		// than acting on. Validate has refused such a name already, as any
		// name the tool does not have, so this is what is left if that ever
		// stops being so: a value that reaches no handler.
		//
		// What is left is what the agent sent, and it is all that goes to
		// Resolve as the caller's layer below. Declared defaults used to be
		// filled in here as if the caller had sent them, and the caller's
		// layer beats both the profile and the operator's config — so for
		// every input declaring a Default, a configured limit, TTL, timeout
		// or encoding never reached an agent's call, a profile's `set:` did
		// not either, and a configured value outside the Options ran as the
		// default where the CLI refused it. The CLI made the same mistake by
		// reading cobra's baked-in defaults back (collectValues says so).
		for _, f := range c.Inputs {
			if f.Local {
				delete(values, f.Name)
			}
		}
		// As the client gave them, before a path is put in here as it was judged, one that
		// the operator's configuration names among them: what tells two calls apart to
		// their client is what it sent (askConsent).
		sent := maps.Clone(values)
		// What the gates below judge: the values the call will run with, as
		// far as they are known before the gate — the caller's over the
		// operator's config over the declared defaults, laid by Resolve
		// itself so the layering cannot drift from the run's. Only the
		// profile is missing, and it is resolved after consent on purpose
		// (see below); it cannot move what a grant or a root is checked
		// against, since ProfileFillable keeps it off Scope, ScopeAlso and
		// Path.
		//
		// So a required input the config fills satisfies its requirement, a
		// Path the config names is held to the root, a Scope the config
		// names is the one the grant has to cover, and the ledger and the
		// consent prompt show what will run. Local fields stay out, as they
		// stay out of everything an agent's call is judged or recorded by.
		// A required input only the profile fills is the one thing this
		// cannot judge yet, and Require leaves it to the check before the
		// handler, which runs once the profile is laid on.
		layers := plugin.Inputs{Caller: values, ProfileName: profileName, Config: opts.pluginConfig(c)}
		gated := withoutLocal(c, plugin.Resolve(c, layers))
		// Read here, since a path is written into the caller's layer once it is judged.
		sources := plugin.Sources(c, layers)
		if verr := toolcall.Require(c, gated, profileName != ""); verr != nil {
			refusedBy(rec, verr)
			return errResult(forAgent(rec, c, verr)), nil
		}
		// Recorded here, so the ledger shows the call as it would run, and
		// before the gate, so a refusal records what was asked for. Once the
		// profile is filled in, the record is brought up to date with it.
		rec.sent(c, gated)
		rec.Args = auditArgs(c, opts.runsWith(connections, reg, c, profileName, values, gated))
		// After defaults, deliberately, and this used to be before them.
		//
		// The old ordering exempted declared defaults from the root check, on
		// the grounds that a default is the plugin's own choice rather than
		// the caller's, and cited `net.hosts.list` defaulting to /etc/hosts.
		// **That capability declares no default** — /etc/hosts is a handler
		// constant (builtin/net/net.go's hostsFile), so the exemption's one
		// stated beneficiary never used it. Its only real users were three
		// inputs declaring `Default: "."` — audit.deps, fs.tree, fs.usage —
		// where "." is not a considered choice of a system file but "wherever
		// this server happened to be launched", which is the exact thing
		// --root exists to overrule.
		//
		// Reproduced: with --root elsewhere, `fs_tree {"path": "<cwd>"}` was
		// refused with core.mcp.path.outside while `fs_tree {}` read that same
		// directory and returned its contents. The guard must see the values
		// that will actually be used, not the subset the caller happened to
		// type. A default outside the root is now refused like anything else;
		// where root and cwd are the same — every run without --root — nothing
		// changes.
		//
		// The type check above stays before defaults, because its reason does
		// survive: a default is rta's own value and is always well-typed, so
		// only what arrived over the wire needs that scrutiny.
		links, verr := checkPaths(c, gated, opts.Paths)
		if verr != nil {
			refusedBy(rec, verr)
			return errResult(forAgent(rec, c, withoutConfiguredPath(c, sources, verr))), nil
		}
		// checkPaths writes the path it judged over the one it was given, and
		// the handler has to receive that one (checkPaths says why). The run
		// is built from the caller's layer, so the judged path goes into it
		// — a default's or the config's included, which is the same value
		// either way, now the resolved spelling of it.
		for _, f := range c.Inputs {
			if f.Type != plugin.Path || f.Local {
				continue
			}
			if v, judged := gated[f.Name]; judged {
				values[f.Name] = v
			}
		}
		// The records the call names, which the grant gate below judges when
		// the call needs a grant, for the ledger exactly as named: the
		// arguments are cleaned for whoever reads them next and cannot carry
		// them (namedRecords).
		rec.Records = namedRecords(c, gated)
		// The exposure gate said this agent may in principle make this kind of
		// call. A grant says a person allowed this one, on this record, now —
		// the second half of the MCP equivalent of a confirmation. Enforcing
		// it here rather than in each handler is what makes it a property of
		// the surface instead of something a plugin can forget.
		// Authorize and spend in one step. Checking first and spending after
		// the call left a window every concurrent caller fitted through: the
		// go-sdk dispatches each tools/call in its own goroutine, so two
		// pipelined requests both cleared an unlocked check against a
		// MaxUses:1 grant and both received the secret. Reserve decides and
		// increments under the same lock, and hands back a refund for the
		// case the old ordering existed to protect — a call that fails must
		// not burn a one-time grant that delivered nothing.
		// The operator's switch goes *into* the gate rather than beside it.
		//
		// While they are working in one environment, agents are in that
		// environment and nowhere else: grant.bounded drops every grant naming
		// another profile, so a grant for somewhere else stays issued and stays
		// unusable until they switch back. It is the fastest way to take reach
		// away from an agent without revoking anything.
		//
		// Passed in rather than checked here, and that is the whole lesson of
		// the first attempt: a separate check produced its own refusal, which an
		// agent holding a partial grant could tell apart from the real one — and
		// got the empty-profile case wrong, refusing every call that named no
		// profile at all. One decision, one sentence, one place.
		//
		// It can only subtract: it never supplies a profile to a call that named
		// none, never satisfies R5, and never turns a refusal into an approval.
		// That direction is the whole reason session state is admissible on this
		// surface — an expanding session input would let a person's consent and
		// the connection actually touched disagree.
		//
		// The pin goes in the same way and for the same reasons: it is the
		// fingerprint of the connection this call would be filled from, so a
		// grant issued against a different one for the same *name* stops
		// covering it. Computed from the same read profile.Lookup uses below,
		// so a mismatch means "you consented to a different connection" and
		// never "this process has not noticed your edit". A name that resolves
		// to nothing stamps as empty, which no profiled grant carries, so the
		// call is refused: an unknown profile is not a reason to skip a check.
		//
		// The agent name goes in the same way and subtracts in the same
		// direction: it is the operator's own word for the client at the far
		// end of this pipe, so a grant issued while talking to one agent no
		// longer authorizes every other one on the machine.
		//
		// Before any grant is honoured: the guard this server started under
		// must still stand. The pin lives in this process's memory, which is
		// the one place a same-uid `rm guard.json grants.json` cannot reach —
		// on disk that rollback looks exactly like a machine where the guard
		// was never enabled, but the attacker performing it is talking
		// *through* this process, and this process remembers. Checked here
		// rather than at the top of call() because it guards grant-minted
		// authority specifically: a weakened guard says nothing about the
		// read-tier surface that never needed a grant. Never parked as a
		// consent question either — a tampered state is an alarm for the
		// operator, not a request from the agent.
		if verr := opts.guardPin.Check(); verr != nil {
			// Through the same refusal path every gate uses, not a protocol
			// error: the ledger entry is half the point — the alarm belongs
			// in `rta agent log`, timestamped beside whatever the caller was
			// doing when the guard vanished. The agent is handed
			// storeRefusal's hint: the pin's own names where the operator
			// looks, as commands only the operator can run.
			refusedBy(rec, verr)
			return errResult(storeRefusal(rec, verr)), nil
		}
		// A call that needs authority is not run if it cannot be recorded.
		//
		// Asked here, before Reserve, so a refusal spends no use and parks no
		// consent question: asking the operator to approve a call that would
		// then run with no trace would have them consent to something nobody
		// can look back on.
		//
		// Only for a call that needs a grant. A free read spends nothing, and
		// refusing every one of them while the record cannot be written would
		// take sys.disk, the tool that finds the full disk, down with the rest:
		// it runs, the failed append goes to stderr (record), and the count of
		// what was lost rides on the next row that is written.
		if grant.Required(c, profileName) {
			if err := agentlog.Writable(); err != nil {
				opts.logf("refusing %s, the record of agent calls cannot be written: %v", c.ID, err)
				verr := view.Errorf("core.record.unwritable",
					"%s was not run: a call that needs a grant is not run while the record of agent calls cannot be written", plugin.ToolName(c.ID)).
					WithHint(plugin.AskOperator("doctor"))
				refusedBy(rec, verr)
				return errResult(verr), nil
			}
		}
		by := grant.Caller{
			Agent:   opts.Agent,
			Profile: profileName,
			Pin:     profile.ConnStampFor(connections, profileName, grant.Namespace(c.ID)),
			Digest:  opts.artifact(grant.Namespace(c.ID)),
			Active:  opts.active(),
		}
		release, covering, verr := grant.ReserveNaming(c, gated, by)
		// A call the gate refuses here goes on only once a person has answered, about asked.
		waited := verr != nil
		var asked map[string]any
		if verr != nil {
			verr = opts.ended.explain(verr, c, gated, by, refusalKey(ctx, opts))
			// The gate names the call's own capability; the grant on the
			// whole plugin over this profile is offered after it, counted
			// from the catalogue the gate does not have.
			verr = grant.WithPluginWide(verr, c, gated, reg.Capabilities(), by)
			// Nobody pre-authorized it. With consent enabled, that is a
			// question rather than an answer: park the call, ask the
			// person, and proceed on their word.
			// Everything about the refusal is preserved for the case where
			// the answer never comes.
			//
			// Or on a grant that is issued while the call waits, which is their
			// word as well: the gate is asked again until somebody answers.
			release = func() {}
			again := &gateAgain{c: c, values: gated, by: by, opts: opts, credential: credentialName(ctx)}
			asked = opts.runsWith(connections, reg, c, profileName, values, gated)
			allowed, decided := askConsent(ctx, c, opts, sent, asked, profileName, by.Pin, verr, rec, again)
			if again.let {
				release, covering = again.release, again.covering
			}
			spent := decided != nil && (decided.Code == "core.consent.spent" || decided.Code == "core.consent.gone")
			// Where the call led when it was made, for whoever reads the refusal
			// later. Taken before anything below reads the file again, and written
			// on the rows of the calls that end here.
			led := opts.connectionStamp(connections, reg, c, profileName, by.Pin, rec.Args)
			if !allowed && !spent {
				rec.Pin = led
				if decided == nil {
					// Never asked: the refusal is the gate's own.
					refusedBy(rec, verr)
					// And on the record only, what the sentence above will
					// not say: whether a grant covers this call and was
					// issued against a connection that has since moved. The
					// agent hears the same words either way — see
					// grant.RefusedStale — but the two are fixed
					// differently, and the person who has to fix it reads
					// this file.
					if verr.Code == "core.grant.required" && grant.RefusedStale(c, gated, by) {
						noted(rec, "a grant covers this call but names a connection "+
							"that is not the one it now resolves to — `rta doctor`")
					}
					// Or the selection file that fences the environments does
					// not verify, which closes every profile (profile.Fence):
					// the agent hears an ungranted call's sentence, and the
					// operator is told whose the fix is.
					if profileName != "" && by.Active == profile.Unverified {
						noted(rec, "the file that says which environment is on does not verify, "+
							"so no profile is usable — `rta doctor`, then `rta use`")
					}
					// Or the operator is working in another environment: a grant
					// covers this call and counts for nothing while that one is
					// switched on. The agent hears an ungranted call's words, and
					// issuing the grant again, which is what those words suggest,
					// cannot help; what does is `rta use` for this profile.
					if verr.Code == "core.grant.required" && by.Active != profile.Unverified &&
						grant.RefusedBySwitch(c, gated, by) {
						noted(rec, "a grant covers this call, but "+by.Active+" is switched on, and "+
							"while it is no agent can reach another environment — `rta use "+
							config.RefName(profileName)+"` switches, `rta use --off` switches nothing on")
					}
					return errResult(grant.WithoutConfigured(storeRefusal(rec, verr), c, gated, sources, by)), nil
				}
				return errResult(decided), nil
			}
			// The lock check at the top ran before this call parked, and a
			// call can wait in the queue for minutes — long enough for the
			// operator to lock the very principal that asked. During an
			// incident, "lock add" must poison what is already parked, not
			// only what asks next, so the pin is consulted again on the way
			// out of consent: an approval races a lock, the lock wins, and so
			// it does over a grant, whose use nothing was done with.
			if l := opts.frozen(credentialName(ctx)); l != nil {
				release()
				verr := lockdown.Refusal(l)
				refusedBy(rec, verr)
				return errResult(verr), nil
			}
			// And the connection, for the same reason. The question carried the
			// pin of the connection the profile named when the call parked, and
			// the operator answered that; the call is filled from the file as it
			// is now, since a profile they removed or re-aimed meanwhile is not
			// one to run on from memory. So the file is read again and the two
			// compared: an edit during the wait — `rta profile set staging
			// host=...` while the question sat on their screen — would otherwise
			// send the approved call to a connection nobody was asked about,
			// while `--ttl` issued a grant pinned to the one they were.
			//
			// The agent is told that much and nothing of where either connection
			// goes: it named the profile and was asked about, so that it changed
			// is no news of the operator's inventory. Its retry parks a fresh
			// question about the connection as it is now.
			asked := by.Pin
			if profileName != "" {
				connections, _ = opts.profileSet()
				by.Pin = profile.ConnStampFor(connections, profileName, grant.Namespace(c.ID))
			}
			switch {
			case spent:
				// One approval is one call's, and an answer can be more than an
				// approval: `--ttl` and `--role` issue a grant before they release
				// the call. A call sent a moment later runs under that grant, so an
				// identical one that was already waiting does too, and the gate is
				// what says whether it is covered: asked as for any call, of the
				// connection and the environment as they are now, and spending a use.
				//
				// Not covered, it is refused and not parked again. The question it
				// waited on was answered, and asking the person the same thing with
				// nothing new from the agent is what makes them stop reading.
				by.Digest, by.Active = opts.artifact(grant.Namespace(c.ID)), opts.active()
				covered := false
				if opts.guardPin.Check() == nil {
					release, covering, verr = grant.ReserveNaming(c, gated, by)
					covered = verr == nil
				}
				if !covered {
					rec.Pin = led
					refusedBy(rec, decided)
					return errResult(decided), nil
				}
				rec.Auth = agentlog.Standing
				rec.Role, rec.RoleIssued = roleOf(covering)
			case by.Pin != asked:
				release()
				verr := view.Errorf("core.profile.moved",
					"%s was not run: the connection it names changed while it waited for an answer, and the answer was about the one before",
					plugin.ToolName(c.ID)).
					WithHint("call it again, and the operator is asked about the connection as it is now")
				refusedBy(rec, verr)
				noted(rec, "the profile was edited while the call waited for an answer, so the answer was about "+
					"a connection it no longer names and the call was not run; a grant issued with the answer "+
					"is pinned to the connection before the edit")
				return errResult(verr), nil
			}
		} else if grant.Required(c, profileName) {
			rec.Auth = agentlog.Standing
			rec.Role, rec.RoleIssued = roleOf(covering)
		} else {
			// What no grant, no question and no refusal covers: the one kind
			// of call a loop can make for as long as it likes, and each is a
			// row. Held before it runs and not after its row, so that a caller
			// sending its calls without waiting for the replies is held to the
			// same rate as one that waits (pacer).
			rec.paid = rowCost(rec.Entry)
			held, err := opts.pace.wait(ctx, refusalKey(ctx, opts), rec.paid)
			if err != nil {
				verr := view.Errorf("core.mcp.cancelled",
					"%s was not run: the caller went away while it waited its turn", plugin.ToolName(c.ID))
				refusedBy(rec, verr)
				return errResult(verr), nil
			}
			if held {
				// The first profile of this plugin can have been written in that time, and
				// from then on no call reaches the connection that has no name (takeProfile).
				now, known := opts.profileSet()
				if _, verr := takeProfile(c, map[string]any{}, now, known); verr != nil {
					refusedBy(rec, verr)
					return errResult(verr), nil
				}
			}
			rec.Auth = agentlog.Open
		}
		// Only now, with consent in hand, is the profile resolved. The order
		// matters and is asserted: an unknown profile and an ungranted one must
		// produce the same refusal, so a caller cannot use the difference to
		// enumerate the operator's connections. Looking up first would answer
		// "no such profile" for a name that does not exist and "needs a grant"
		// for one that does, which is the whole inventory one call at a time.
		var filled map[string]any
		var conn config.Connection
		via, coordinate := plugin.TunnelNone, ""
		if profileName != "" {
			var verr *view.Error
			conn, verr = profile.Lookup(connections, c, profileName, reg)
			if verr != nil {
				release()
				rec.Outcome, rec.Code = agentlog.Refused, "core.profile.unusable"
				// What the agent is not told goes in the row's Note, which the
				// operator reads: a key the plugin stopped reading after an
				// upgrade, or a set: value outside its own only: list, leaves a
				// profile every call of which is refused, and a row that says only
				// "unusable" sends the operator to a ledger that has nothing in it.
				noted(rec, rec.kept(verr.Message))
				// The reason is deliberately discarded on this surface. A person
				// at a terminal gets profile.Lookup's real message and its list
				// of what would have worked; an agent gets one sentence for
				// every way a profile can be unusable, so the refusal cannot be
				// read as an inventory.
				//
				// Not the same sentence the grant gate produces, and it does not
				// need to be: this is only reachable once a grant naming this
				// profile covered the call or a person approved it, so the
				// operator has already told the agent the name. The pairing that
				// has to be indistinguishable — unknown name versus ungranted
				// name — is both refused by the gate above, in the gate's own
				// words. TestAnUnknownProfileAndAnUngrantedOneLookTheSame pins
				// exactly that.
				return errResult(unusable(c, profileName)), nil
			}
			// The connection's fence, held to the values the call resolves to —
			// after the grant gate, so a call nobody granted is refused exactly
			// as an unknown profile is and the fence is no way to learn a
			// profile exists, and before anything is fetched or opened, so a
			// call that is about to be refused costs the operator's cluster no
			// forward and their store no unlock.
			//
			// A grant says the agent may reach this connection; it does not say
			// every namespace, database or bucket the connection can see. The
			// operator who wrote `only:` said that, and `set:` could not: it
			// supplies a default and the caller wins, so an agent granted
			// `staging` could name the namespace a sibling profile pins, or send
			// an empty string over the one this one does.
			if breach := profile.FenceBreached(profileName, conn, c, plugin.Inputs{
				Caller: values, Config: opts.pluginConfig(c), ConfigSection: opts.configSection(c),
			}, os.LookupEnv, plugin.SurfaceMCP); breach != nil {
				release()
				return errResult(forAgent(rec, c, fencedRefusal(rec, c, profileName, conn, breach))), nil
			}
			// After the gate, never before: a secret must not be fetched, and a
			// port-forward must not be opened into the operator's cluster, for
			// a call that is about to be refused.
			var verr2 *view.Error
			filled, verr2 = profile.Fill(ctx, profileName, conn, c, values, os.LookupEnv, opts.Secrets)
			if verr2 != nil {
				release()
				return errResult(noCredential(rec, c, profileName, verr2)), nil
			}
			// The forward, if this connection names a cluster. Last, because it
			// is the only step that opens something, and a refusal from any step
			// above must not have cost one.
			//
			// closeTunnel is not release's twin, though they sit two lines apart.
			// release refunds a use and must run only when the call failed; this
			// tears down the forward and must run always, which is why it is
			// deferred and release is not. A forward left open is a hole in a
			// cluster's network boundary with nobody watching.
			dialled, opened, closeTunnel, verr3 := profile.Dial(ctx, profileName, conn, c, nil, plugin.SurfaceMCP)
			defer closeTunnel()
			if verr3 != nil {
				release()
				// Genericised for the reason above it: a tunnel failure names the
				// operator's cluster, namespace and service, and an agent that can
				// read "service postgres not found in namespace databases" can map
				// the cluster one refusal at a time. The operator gets the real
				// message from the record, which is where the hint sends them:
				// doctor never dials a cluster, so it has nothing to say about a
				// forward that would not open.
				agentErr := view.Errorf("core.profile.tunnel.unavailable",
					"%s could not reach the connection profile %q names", plugin.ToolName(c.ID), profileName).
					WithHint(readTheRecord())
				refusedBy(rec, agentErr)
				noted(rec, rec.kept(withRemedy(verr3)))
				return errResult(agentErr), nil
			}
			for input, v := range dialled {
				filled[input] = v
			}
			via, coordinate = opened, profile.Coordinate(conn, opened)
		}
		in := profile.Hold(plugin.Inputs{
			Caller:      values,
			Profile:     filled,
			ProfileName: profileName,
			Tunnel:      via,
			Coordinate:  coordinate,
			Config:      opts.pluginConfig(c),
			// The heading Config sits under, for a refusal to name the line.
			ConfigSection: opts.configSection(c),
			HoldAmbient:   opts.displaced(c),
		}, conn, c, plugin.SurfaceMCP)
		if profileName != "" {
			// The login of a program, where the connection names one. Asked for the
			// address the call goes to, so after everything that has a say in it, and
			// after the gate with the other credentials.
			var verr4 *view.Error
			if in, verr4 = profile.WithLogin(ctx, profileName, conn, c, in); verr4 != nil {
				release()
				return errResult(noCredential(rec, c, profileName, verr4)), nil
			}
		}
		run := plugin.ResolveRequest(c, in, false, true).WithSurface(plugin.SurfaceMCP).
			// The same guard the arguments went through, carried into the
			// handler for the paths it derives from them rather than
			// receives. checkPaths cannot see those: it walks the declared
			// inputs, and a repository reached by walking upward out of one
			// was never an argument — which is also why its refusal is
			// Derived's, and does not tell the agent to send another path.
			WithConfinement(opts.Paths.Derived).
			// And the roots themselves, for the handler's open. checkPaths
			// judged each path and substituted what it judged, but the
			// handler opens a name, and a caller who can write inside a root
			// owns the moment between the judging and the open: the file, or
			// a directory above it, swapped for a link out, and the open
			// followed it. Opened from the root instead (plugin.Bounds),
			// through nothing that changed since, it reads what was judged
			// or nothing.
			WithBounds(opts.Paths.Bounds()).
			// And the rule a named link is told by (finalLink), for the links
			// a handler comes across rather than receives: fs.tree lists a
			// directory's, each with what it holds.
			WithLinkTargets(func(dir, target string) string { return tellTarget(opts.Paths, dir, target) }).
			// And how much of an answer the host takes: a plugin's is held whole
			// as it arrives, and an answer an agent cannot read is not worth the
			// memory it costs (plugin.DefaultResultLimit).
			WithResultLimit(opts.resultLimit()).
			// And how much of it is handed on, for the answers fitResult cannot cut: a
			// tree over it used to be walked and built whole to be refused.
			WithAnswerBudget(min(maxResultBytes, opts.resultLimit()))
		for field, l := range links {
			run = run.WithLink(field, l.path, l.target)
		}
		ran := withoutLocal(c, run.Values())
		// The record said what would run as far as it was known before the
		// gate; with a profile filled in, it says what does.
		if profileName != "" {
			rec.sent(c, ran)
			rec.Args = auditArgs(c, ran)
		}
		// A person said yes to what they were shown. A grant is another matter: it is on a
		// record and a connection, which are bound above, and nobody read the rest.
		if rec.Auth == agentlog.Live {
			if input := movedFrom(c, asked, ran); input != "" {
				release()
				verr := view.Errorf("core.consent.moved",
					"%s was not run: its %s is no longer what the operator was asked about", plugin.ToolName(c.ID), input).
					WithHint("call it again, and the operator is asked about what it runs with now")
				refusedBy(rec, verr)
				noted(rec, "the approval was used by this call, and nothing ran on it")
				return errResult(verr), nil
			}
		}
		// The host's input guard, run here as well as inside c.Run, for the
		// values toolcall.Validate never saw: what the operator's config or
		// the profile supplied — and for the inputs toolcall.Require left to
		// it, a Local one and one a named profile may fill, which only the
		// finished request can say are missing. Inside c.Run its refusal came
		// back as the handler's error and was treated as one — the use kept,
		// the ledger saying failed — for a call no handler ran. It is a
		// refusal of something that never reached the handler, which is
		// exactly what the refunds above are for. The guard inside c.Run then
		// finds nothing to say.
		//
		// Here, past the gate, although the config's values are known before
		// it: the refusal quotes the value and names the key that set it, so
		// run ahead of the gate it would read the operator's config back to
		// an agent no grant covers, one refused call at a time.
		stated := statedFor(c, run)
		if verr := registry.CheckRequest(c, run); verr != nil {
			release()
			refusedBy(rec, verr)
			return errResultAs(forAgent(rec, c, verr), stated), nil
		}
		// A call that waited for an answer, and whose client then went away, runs
		// nothing: what it would do is what nobody is left to read, and a client that
		// sent the call again would have it done twice. That holds for the one the
		// approval was for and for the one a grant issued with the answer let go on.
		// An approval is not handed on, since the identical calls have been told by now
		// that it was used, so the row says where the person's answer went.
		if waited && ctx.Err() != nil {
			release()
			verr := view.Errorf("core.mcp.cancelled",
				"%s was not run: the call was cancelled between the operator's answer and its start", plugin.ToolName(c.ID))
			refusedBy(rec, verr)
			if rec.Auth == agentlog.Live {
				noted(rec, "the approval was used by this call, and nothing ran on it")
			}
			return errResult(verr), nil
		}
		// The last thing asked before the call runs, whichever way it came here: what stops
		// an agent stops its calls that were on their way too. A call that needs no grant may
		// have waited for its turn, and one through a connection for a store, a forward or a
		// program that gives it its login, each of which can take a minute. Somebody who locks
		// an agent, takes its grants back or aims a profile elsewhere in that time is told that
		// it is done, and the end somebody gave a grant is its end.
		//
		// An approval has none: it was of this one call. What takes it back is a lock, the
		// connection it was about being there no more, and a switch to another environment, which
		// is what keeps every agent out of this one whatever was said before it (askConsent).
		verr = nil
		if l := opts.frozen(credentialName(ctx)); l != nil {
			verr = lockdown.Refusal(l)
		} else if profileName != "" {
			now, _ := opts.profileSet()
			by.Active = opts.active()
			switch {
			case profile.ConnStampFor(now, profileName, grant.Namespace(c.ID)) != by.Pin:
				verr = view.Errorf("core.profile.moved",
					"%s was not run: the connection it names changed before it started", plugin.ToolName(c.ID)).
					WithHint("call it again, and it is decided about the connection as it is now")
			case rec.Auth == agentlog.Live && !grant.InsideActive(profileName, by.Active):
				verr = view.Errorf("core.consent.moved",
					"%s was not run: what the operator approved changed before it started", plugin.ToolName(c.ID)).
					WithHint("ask the operator whether it may still run")
			case grant.Withdrawn(covering, by):
				verr = view.Errorf("core.grant.withdrawn",
					"%s was not run: the grant that let it through was taken back, or came to its end, before it started",
					plugin.ToolName(c.ID)).
					WithHint("ask the operator whether it may still run")
			}
		}
		if verr != nil {
			release()
			// In the operator's row and not in what the agent is told, as where the gate refuses
			// for a switch.
			switch {
			case grant.InsideActive(profileName, by.Active):
			case by.Active == profile.Unverified:
				noted(rec, "the file that says which environment is on stopped verifying before it started, "+
					"so no profile is usable — `rta doctor`, then `rta use`")
			default:
				noted(rec, "another environment was switched on before it started")
			}
			if rec.Auth == agentlog.Live {
				noted(rec, "the approval was used by this call, and nothing ran on it")
			} else {
				rec.Auth = agentlog.Blocked
			}
			refusedBy(rec, verr)
			return errResult(verr), nil
		}
		started := time.Now()
		// What trust did during the call — a certificate trusted as it arrived
		// through a forward, or one kept for the operator — goes on the record,
		// where the operator reads it: the agent is told none of it but that a
		// certificate waits, and never which server's.
		var trust []string
		v, err := c.Run(tlstrust.Noting(ctx, func(note string) { trust = append(trust, note) }), run)
		rec.Millis = time.Since(started).Milliseconds()
		if len(trust) > 0 {
			noted(rec, strings.Join(trust, "; "))
		}
		opts.ended.spentOn(refusalKey(ctx, opts), covering)
		if err != nil {
			// No refund: the handler ran. A use used to come back on any
			// error, which made --max-uses and --rate mean nothing for the
			// capabilities they exist for — net.probe, net.port, http.*,
			// audit.web carry NeedsGrant because the failure *is* the
			// information ("connection refused" is a port map), and a
			// runaway loop is by definition one that is failing. What is
			// refunded is what never reached the handler, and each of those
			// releases sits above: a profile that would not resolve, a call
			// outside its fence, a credential it could not fill, a forward
			// that would not open, an input the host refused once the profile
			// and the config had filled the rest, and a lock placed as a grant
			// let a waiting call through. A flaky capability burning a one-time grant costs the
			// operator a re-issue, which is the honest outcome.
			ve := view.AsError(err, c.ID+".failed")
			// A handler's own policy gate — localOnly, humanOnly, a
			// credential-minting verb refusing agents — says so on the error
			// (view.Error.Refusal), and its no is a refusal in the ledger,
			// not an execution failure: an operator grepping outcome=refused
			// is asking what their agent tried that policy would not let it
			// do, and these gates are the exact half of that answer that used
			// to be filed under "the work broke". Auth deliberately keeps
			// whatever the call earned above: blocked means it never cleared
			// the authority gate, open or grant means authority allowed it
			// and the handler's own policy still said no — the pair tells a
			// reader where in the stack the refusal happened.
			switch {
			case ve.Code == "core.result.toolarge":
				// A plugin's answer the host would not receive (pluginhost's
				// overLimit): the call ran, what it changed is changed, and the
				// row says so beside the reason the answer was withheld.
				withheld(rec, ve)
			case ve.Refusal:
				refusedBy(rec, ve)
			default:
				failedBy(rec, ve)
			}
			return errResultAs(forAgent(rec, c, ve), stated), nil
		}
		rec.Outcome = agentlog.Ran
		// A built-in's answer is measured whole, before it is cut to what a
		// model can hold: it is already in memory, so what this saves the agent
		// is the answer, which a model cannot read at that size and an SDK would
		// encode a second time for the structured copy. The operator's limit is
		// on what the call produced, not on what is left once it is shortened.
		//
		// Encoded once, here, and that encoding is what is measured against
		// both limits and what is sent when it fits: every answer used to be
		// encoded three times over, twice only to be measured.
		cleaned := cleanedView(c.HeldWarnings(v, func(f plugin.Field) bool { return !f.Local }))
		raw, err := encoded(cleaned)
		if err != nil {
			return nil, err
		}
		if limit := opts.resultLimit(); limit > 0 && len(raw) > limit {
			ve := plugin.ResultTooLarge(c.ID, len(raw), limit)
			withheld(rec, ve)
			return errResult(ve), nil
		}
		res, tooLarge, err := fittedResult(cleaned, raw, narrowingFor(c))
		if err != nil {
			return nil, err
		}
		// What a model can hold is the other bound, and a view it cannot be cut
		// to — a tree, a table whose first row is over it — is withheld the same
		// way the operator's limit withholds one.
		if tooLarge != nil {
			withheld(rec, tooLarge)
			return errResult(tooLarge), nil
		}
		// After both limits, so a value either held back is not recorded as one
		// that went out.
		rec.Revealed = c.Reveals
		return res, nil
	}
}

// withheld records a call that ran and whose result was not handed over: the
// outcome is the call's, ran, and the code and the reason say what happened to
// the answer.
func withheld(e *row, verr *view.Error) {
	e.Outcome, e.Code, e.Reason = agentlog.Ran, agentlog.Clip(verr.Code, maxCode), agentlog.Clip(e.kept(verr.Message), maxReason)
}

// fencedRefusal is what an agent is told when a call goes outside the fence of
// the connection it names, and the record of it.
//
// **The agent hears that the call went outside and which input did, and
// nothing else.** Not what the connection reaches: an allowlist is the
// operator's inventory — the namespaces of a cluster, the databases of a
// server — and a refusal that listed it would hand an agent the map one call
// at a time, which is exactly what `ungranted` refuses to do for profile names.
// Not the profile's name either, though the agent supplied it: the rule is
// that this surface says nothing about a connection that it did not have to.
// Which input is named, because the agent chose it and the schema publishes
// it, and a refusal that did not say which would be a refusal it could only
// answer by guessing.
//
// **A blank is said as one.** Leaving a fenced input out, or sending it empty,
// is not a value outside the list — the schema tells the agent an omitted
// namespace is the context's own, so it is the natural call — and "lies outside"
// would charge the agent with something it did not do, under a hint ("a grant
// on another one") that is no answer to it. The two need different action: a
// blank asks which, a value outside says that one is not covered. Whether the
// call left the input blank is the agent's own doing and says nothing about what
// the connection holds, so it costs the operator nothing to say.
//
// The row says what the agent was not told, in Note, where only a person reads
// it: the sentence the operator would have been given at a terminal, with the
// profile and what it reaches. That is the half of the ledger that lets
// somebody see an agent probing a boundary — a call that was refused here has
// spent no grant (the caller released it) and reached nothing.
func fencedRefusal(rec *row, c plugin.Capability, ref string, conn config.Connection,
	breach *plugin.FenceBreach,
) *view.Error {
	person := profile.FenceRefusal(ref, conn, c, breach, plugin.SurfaceCLI)
	input := profile.FenceInput(breach.Input, plugin.SurfaceMCP)
	// The call is named as the tool the agent called, as it is in every
	// sentence this bridge says to an agent: the dotted ID is what a person
	// types at a terminal, and no name at all on this side of the wire. A
	// command in a hint keeps the ID, since that one is the operator's to run.
	tool := plugin.ToolName(c.ID)
	hint := "name only what that connection covers, or ask the operator what it covers and for a grant on another one"
	agent := view.Errorf(person.Code, "%s was not run: %s lies outside what the connection it names reaches", tool, input)
	switch {
	case breach.Widened():
		agent = view.Errorf(person.Code, "%s was not run: %s reads past what the connection it names reaches in %s",
			tool, profile.FenceInput(breach.Switch, plugin.SurfaceMCP), input)
	case breach.Blank:
		agent = view.Errorf(person.Code, "%s was not run: %s is blank, and the connection it names has to be told which one",
			tool, input)
		hint = "name a value for it, or ask the operator which one that connection covers"
	}
	// The input the person's refusal names, which the agent's words are
	// rebuilt from rather than copied, and which the call site holds to the
	// tool's schema (forAgent).
	agent = agent.WithHint(hint).WithInput(person.Input)
	refusedBy(rec, agent)
	noted(rec, rec.kept(person.Message))
	return agent
}

// takeProfile removes the host-owned "profile" argument from what the caller
// sent and returns it, refusing anything that is not a well-formed name.
//
// Refused rather than ignored: a caller that named a profile meant to reach
// somewhere other than the default, and silently running against the default
// instead is the one outcome nobody asked for.
//
// cfg is the operator's connections as the file has them now, and known says
// whether they could be read at all (Options.profileSet); the caller reads
// them once, so that what Validate let through as an argument and what is held
// against a call that names none are decided from one reading.
func takeProfile(c plugin.Capability, values map[string]any, cfg config.Config, known bool) (string, *view.Error) {
	// Only where the host owns the name. A capability with nothing a profile
	// could fill may legitimately declare its own input called "profile" —
	// builtin/grant does, because a profile name is the data it operates on —
	// and stripping that would leave the one command that issues profile
	// grants unable to name one. Capability.validate holds the other half of
	// this rule, so the two sets cannot drift apart.
	if !plugin.Profilable(c) {
		return "", nil
	}
	raw, given := values["profile"]
	delete(values, "profile")
	if !given {
		// R5. Once an operator has configured any profile for this namespace,
		// a call that names none is refused rather than run against the base
		// connection. Without it the feature is one-sided: an operator who
		// carefully grants "staging" leaves production sitting in plugins.pg:,
		// reachable by any agent with no grant at all, and adopting profiles
		// would have made their posture no better.
		//
		// Scoped to namespaces that actually have profiles, so it costs nothing
		// until an operator opts in by writing one, and it has no config key to
		// turn it off — a fail-closed rule with an off switch is a fail-open
		// rule with extra steps.
		//
		// **From the file, not from the startup snapshot.** Writing the first
		// profile for a namespace is the moment R5 starts protecting it, and it
		// is also the moment the operator believes they have protected it: the
		// base connection in `plugins.pg:` is production often enough that "I
		// have adopted profiles" and "production is still ungated" is the exact
		// pair this rule exists to prevent. Deciding from a snapshot meant the
		// rule switched on at the next restart, with nothing anywhere saying
		// so — the same defect as the connection stamp above, one field along.
		// Every other input to this decision is already read per call.
		if !known {
			// Not "no profiles": the file that says which plugins have
			// them has not read since before this server started, so a call
			// that names none cannot be told from one that must. Said as the
			// operator's to fix, in the words every other unreadable store
			// uses, and not with the file's own error, which names a path.
			return "", view.Errorf("core.profile.unreadable",
				"%s cannot be judged: the connections this server was configured with could not be read", plugin.ToolName(c.ID)).
				WithHint(plugin.AskOperator("doctor"))
		}
		if toolcall.TakesProfile(c, cfg.ProfilesFor(plugin.Namespace(c.ID))) {
			return "", view.Errorf("core.profile.required",
				"%s has configured connections, so a call must name which one", plugin.ToolName(c.ID)).
				WithHint(`pass "profile" naming a connection: ask the operator which one to use and for a grant naming ` +
					`it; if the tool lists no "profile" argument, fetch the tool list again, or have the operator ` +
					`restart this server`)
		}
		return "", nil
	}
	name, ok := raw.(string)
	if !ok {
		return "", view.Errorf("core.profile.invalid", "profile must be a string")
	}
	// Trimmed, never case-folded. Folding would map "Prod" onto "prod" and
	// make a grant for one authorize a call naming the other; a name is either
	// the name or it is not.
	name = strings.TrimSpace(name)
	if name == "" {
		return "", view.Errorf("core.profile.invalid", "profile must not be empty")
	}
	// A reference, not just a name: `staging/analytics` addresses one of
	// several connections to the same plugin, and it must be expressible
	// here because a grant can name exactly that. Same grammar as the CLI
	// flag, so the string in the grant record, the call argument and the
	// audit line stay one string.
	if !config.ValidRef(name) {
		return "", view.Errorf("core.profile.invalid", "%q is not a valid profile reference", name)
	}
	return name, nil
}

// storeRefusal is a refusal the grant gate returned, as the agent that met it
// is handed it. Most are about the call — no grant covers it, or its budget
// is spent — and are worded for an agent already. The rest are about the
// grants file or the policy behind it: unreadable, forged, a guard removed
// underneath it, or changed since this server pinned it at startup. Their
// hints are the operator's remedy, `rm` the file and re-arm the guard with
// `rta grant guard on`, or `rta doctor` and `rta agent log` as the places to
// look, which told an agent to delete rta's own state or run commands it has
// no terminal for. The message stays, since it says why nothing is allowed;
// the hint says whose the fix is, in the one form that hands a command on
// (plugin.AskOperator).
func storeRefusal(rec *row, verr *view.Error) *view.Error {
	switch verr.Code {
	case "core.grant.required":
		return withoutCredentialedCommand(rec, verr)
	case "core.grant.rate":
		return verr
	}
	out := *verr
	out.Hint = "this is about the grants rta keeps rather than this call, and only the operator " +
		"can fix it — " + plugin.AskOperator("doctor")
	return &out
}

// readTheRecord is the hint of a refusal whose reason the agent is not told: the
// credential a connection reads and the cluster it dials are the operator's to
// know, and an agent that read "no entry staging-db-password" or "service
// postgres not found in namespace databases" could map them one refusal at a
// time. The reason is on the record, which only the operator reads, and the
// sentence says the row is there so that whoever relays it knows what to look
// for in a log that holds every call.
//
// The record and not `rta doctor`, which this used to name: doctor answers for
// the profile file and for this shell, and a server's refusal comes from the
// environment the server was started in, which it cannot see. `--detail`
// because the compact log keeps a refusal to a few words ("connection
// unusable") and leaves the sentence for it.
func readTheRecord() string {
	return plugin.AskOperator("agent log --detail") + " — the row for this call says why"
}

// noCredential is what an agent is told where a credential its profile names cannot be
// read, whichever source it is in: the store, a cluster, or the login of a program.
//
// Genericised the way Lookup's reason is, and for the same reason one layer along: the
// message of a refusal names the store entry the operator mapped ("reading
// prod-db-password for password"), and builtin/kv.Reveal already refuses to list entry
// names to anything that might be an agent. Handing one over in a failure would undo
// that from the other side.
//
// The operator is sent to the record, where the real message is, and not to `rta
// doctor`: doctor reads the profile file and, when its own shell can open the store,
// the entries in it, but it cannot see the environment this server was started in, and
// the commonest cause is exactly that — a passphrase store whose passphrase the server
// was never given. An operator who followed the old hint found every row green and a
// refusal that would not go away.
func noCredential(rec *row, c plugin.Capability, profileName string, why *view.Error) *view.Error {
	agentErr := view.Errorf("core.profile.secret.unavailable",
		"%s could not resolve a credential for profile %q", plugin.ToolName(c.ID), profileName).
		WithHint(readTheRecord())
	// On the record, where only a person reads it: the sentence the agent heard in the
	// row's own fields, and in Note what it was not told, with what to do about it when
	// the refusal says.
	refusedBy(rec, agentErr)
	noted(rec, rec.kept(withRemedy(why)))
	return agentErr
}

// withRemedy is a refusal's message for the record's Note, with its hint after
// it when it has one: what went wrong, and the operator's next step, in the
// one row they were sent to read. The hint is the refusal's own, so it is only
// ever as specific as the code that wrote it, and it is worded for the reader
// of this row only because the reader the server was given (Options.Secrets)
// words it so: a hint written for an agent says "ask the operator to run", and
// the operator is the one who is reading.
func withRemedy(verr *view.Error) string {
	if verr.Hint == "" {
		return verr.Message
	}
	return verr.Message + " — " + verr.Hint
}

// withoutCredentialedCommand is a refusal for a call that needs a grant, with
// the command that would issue it left out when it names a credential.
//
// The record a grant names is compared byte for byte, so the command for a URL
// that carries a token is the one with the token in it, and the agent is handed
// every error with such shapes masked (errResult): the command it came out with
// was one that issues a grant for a URL nobody sent, and authorizes nothing. A
// command that does not fix the problem is worse than none. A standing grant
// would also have to keep the credential in the clear in the grants file, which
// is the reason to keep it out of the URL, so that is what the agent is told.
func withoutCredentialedCommand(rec *row, verr *view.Error) *view.Error {
	if !rec.recordMasked() && textclean.Credentials(verr.Hint) == verr.Hint {
		return verr
	}
	out := *verr
	out.Message = rec.withoutSent(verr.Message)
	out.Hint = "a person has to allow this first, but the record it names carries what looks like a credential, " +
		"which a grant would have to keep in the clear and a command would show — send the credential in an input " +
		"made for one (a bearer, a basic login, a header), not in the record, and ask again with the record " +
		"without it"
	return &out
}

// unusable is the refusal an agent gets for a profile it was let through on
// that cannot be used as it is configured: a key the plugin does not read, a
// `set:` value outside its own `only:` list, a file rta does not trust.
//
// One sentence for every cause, on purpose. Which one it is goes on the row
// this call wrote, which the operator reads (readTheRecord), and an agent told
// which would learn the operator's configuration one refusal at a time. The
// name the caller supplied is echoed so a person reading the transcript can
// see a typo in one line.
//
// **It used to answer as a missing grant**, core.grant.required with "agents
// may not use pg_query on profile "prod" without a person's consent" and
// `rta grant allow pg --profile prod` to relay. A call reaches this only once
// a grant covered it or a person approved it, so the operator ran the command,
// saw it succeed, and the next call was refused in the same words: the command
// that does not fix the problem, which refuseMissing calls worse than none.
// Now it carries the code the row carries, so the agent and the record agree
// on what happened, and the hint sends the operator to the row.
func unusable(c plugin.Capability, name string) *view.Error {
	return view.Errorf("core.profile.unusable",
		"%s was not run: profile %q cannot be used as it is configured", plugin.ToolName(c.ID), name).
		WithHint(readTheRecord())
}

// ValidateArgs checks every argument the caller actually supplied
// against its declared Field — type, and closed-set membership when the
// field declares Options — and refuses any name the schema does not offer.
// checkPaths confines every caller-supplied path argument to the guard.
//
// The hook is Field.Type == Path, which is what makes it worth having had a
// closed and mandatory type: the declaration already says which
// inputs name files, so the host does not have to guess from the value. The
// alternative — treating any argument that looks absolute as a path — was
// tried and is wrong: base64's alphabet contains "/", so `codec.b64` decoding
// a JPEG ("/9j/4AAQ...") would be refused as an escape attempt.
//
// That hook is also the limit of what this can see. A built-in that opens a
// path from a field declared String is outside it, which is why cert's file
// input was changed to say what it is rather than guarded as a special case:
// a control that needs a list of exceptions is a control with a list of holes.
// TestEveryPathInputIsConfined walks the catalogue so a new Path input is
// covered the day it lands.
//
// links holds, by field, each path given that was a symbolic link, for the
// handler to be told what was named (plugin.Request.Link).
func checkPaths(c plugin.Capability, values map[string]any, g *pathguard.Guard) (links map[string]namedLink, _ *view.Error) {
	if g == nil {
		return nil, nil
	}
	for _, f := range c.Inputs {
		if f.Type != plugin.Path || f.Local {
			continue
		}
		v, given := values[f.Name]
		if !given {
			continue
		}
		s, ok := v.(string)
		if !ok {
			// Refused, not skipped. A `continue` here is a silent pass in the
			// one function whose failure mode must be a refusal — it says
			// "the type check has already refused this", which is true for a
			// declared Path and is a promise about a different function. If
			// that ever stops holding, this is the line that turns it into an
			// unconfined read rather than an error.
			return nil, view.Errorf("core.mcp.path.unresolvable",
				"%s: expected a path, got %s", f.Name, toolcall.JSONKind(v)).WithInput(f.Name)
		}
		resolved, verr := g.Check(f.Name, s)
		if verr != nil {
			return nil, verr.WithInput(f.Name)
		}
		if l, ok := finalLink(g, f.Name, s); ok {
			if links == nil {
				links = map[string]namedLink{}
			}
			links[f.Name] = l
		}
		// Substituted, not merely approved. The guard resolves the caller's
		// string — tilde, symlinks, "..", the lot — decides on the result,
		// and this used to hand the *original* spelling to the handler. Two
		// readers of one string, and whether they agreed was luck: builtin/fs
		// happens to call filepath.Abs and therefore Clean the same way the
		// guard did, so it survived the ".." escape this accompanies, while
		// builtin/net opens the raw value and did not.
		//
		// Writing the judged path back makes them the same string by
		// construction. Worth doing on its own terms and not only as part of
		// that fix: it is what turns the next resolve() bug from an escape
		// into a handler opening a path that is not there.
		values[f.Name] = resolved
	}
	return links, nil
}

// namedLink is a symbolic link a caller named: where it is, and what it holds.
type namedLink struct{ path, target string }

// outsideRoots is what a handler is told a link holds when what it holds
// names a place the caller may not look (tellTarget).
const outsideRoots = "a path outside this server's roots"

// finalLink reports whether the last component of the path raw spells is a
// symbolic link, in a directory g lets a caller name, and if so where it is
// and what it holds.
//
// What the substitution in checkPaths costs, given back as a fact rather
// than as a path to open. The handler receives the link's resolution, and a
// handler whose answer is about the name — net.resolver.list, for which a
// resolv.conf linked into /run is how systemd-resolved says it owns the file
// — cannot see the link from the far end of it: over MCP it told an agent
// "nothing — safe to edit" about the file the CLI said gets overwritten.
//
// Split by hand rather than with filepath.Dir, which cleans: "link/.." would
// lose the link before the filesystem was asked about it, the mistake
// pathguard's resolve describes. The directory goes through the guard like
// any path a caller gives, so a link is described only where the caller may
// look, and nothing here is opened: Readlink reads the link itself, never
// what it points at.
//
// What a link holds is its first hop, and the guard judged only where the
// chain ends. A link inside the root may hold the name of a link outside it
// that leads back in: the guard allows it, since the file is inside, and the
// handler was told the outside name, which it says — a caller who may not
// look outside the roots learned what is there by naming a link. So what the
// link holds is told as written only when every step of it names a place
// under the roots, or above one on the way down to it; otherwise the handler
// is told outsideRoots, which says the link leads out without saying where.
func finalLink(g *pathguard.Guard, field, raw string) (namedLink, bool) {
	p := strings.TrimRight(pathguard.ExpandTilde(strings.TrimSpace(raw)), string(filepath.Separator))
	dir, base := ".", p
	if i := strings.LastIndexByte(p, filepath.Separator); i >= 0 {
		dir, base = p[:i+1], p[i+1:]
	}
	if base == "" || base == "." || base == ".." {
		return namedLink{}, false
	}
	parent, verr := g.Check(field, dir)
	if verr != nil {
		return namedLink{}, false
	}
	path := filepath.Join(parent, base)
	target, err := os.Readlink(path)
	if err != nil {
		return namedLink{}, false
	}
	return namedLink{path: path, target: tellTarget(g, parent, target)}, true
}

// tellTarget is what a caller is told a symbolic link in dir holds: target
// as written when it names only places under the roots (namesOnlyInside),
// and outsideRoots otherwise. One rule for a link the caller named
// (finalLink) and one a handler came across (plugin.Request.LinkTarget), so
// fs.tree cannot list the outside name net.resolver.list withholds. No guard
// confines nothing, and withholds nothing either.
func tellTarget(g *pathguard.Guard, dir, target string) string {
	if g == nil || namesOnlyInside(g.Roots(), dir, target) {
		return target
	}
	return outsideRoots
}

// namesOnlyInside reports whether target, held by a link in dir, names only
// places under one of roots: each step of it, as written, is under a root or
// above one, and the last is under one.
//
// As written and nothing followed, which is the point: the question is what
// the text says, and a step that is itself a link resolves wherever it
// points, which is how an outside name came to pass the guard. A step above
// a root — the "/" an absolute target starts from, the ".." that climbs to
// the root's parent and back down into it — names only what the roots
// themselves already say. The roots are resolved, so a target spelling a root
// through a link above it (/var for /private/var on macOS) reads as outside:
// the neutral phrase, where a name nothing checked would be the leak.
func namesOnlyInside(roots []string, dir, target string) bool {
	under := func(p string) bool {
		return slices.ContainsFunc(roots, func(r string) bool { return nameUnder(r, p) })
	}
	above := func(p string) bool {
		return slices.ContainsFunc(roots, func(r string) bool { return nameUnder(p, r) })
	}
	cur := dir
	if filepath.IsAbs(target) {
		cur = string(filepath.Separator)
	}
	for _, seg := range strings.Split(target, string(filepath.Separator)) {
		switch seg {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
		default:
			cur = filepath.Join(cur, seg)
		}
		if !under(cur) && !above(cur) {
			return false
		}
	}
	return under(cur)
}

// nameUnder reports whether p is root or lives under it, by name alone.
func nameUnder(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// viewResult encodes a result for a model.
//
// One copy, in the text content. The result also used to carry the same
// map as structuredContent, and a client that hands a model both fields —
// several do, since the specification asks a server to send the text for
// the clients that read no structure — paid for every row twice: a 500-row
// git.log was 140 KB of text and 140 KB of structure. No output schema is
// published, so nothing a client could validate the structure against was
// promised, and a program that wants the object parses the text, which is
// the JSON envelope the structure was built from. The masking and cleaning
// below happen before the encoding, so there is exactly one place a value
// could escape them rather than two.
//
// textclean.Model, not only Redact. Redact answers "may the caller see this
// value"; it says nothing about what the value does when a model reads it. A
// result is per-call, large and attacker-influenced — `http.get` returns
// an arbitrary internet body straight into a model's context, and that is true
// today with no plugin installed — so the same neutralising the terminal
// renderers do is owed here, plus the invisible characters a terminal does not
// care about and a model reads as text.
//
// The contract used to say json was "lossless and safe at once, and it
// is what the MCP bridge encodes". The first half is true against a terminal,
// because the encoder escapes the byte. It was never true against a model,
// which reads the decoded string.
//
// And bounded (fitResult): unbounded is what a result may be to a person at a
// terminal, who scrolls, and what a model's context is not.
func viewResult(v view.View) (*sdk.CallToolResult, error) {
	cleaned := cleanedView(v)
	raw, err := encoded(cleaned)
	if err != nil {
		return nil, err
	}
	res, tooLarge, err := fittedResult(cleaned, raw, narrowingFor(plugin.Capability{}))
	if tooLarge != nil {
		return errResult(tooLarge), nil
	}
	return res, err
}

// cleanedView is v masked and made safe to read, whole: what the operator's
// limit on an answer is measured against (the call), before anything is cut.
// A table's cursor is the one string kept as it came, and made safe where it
// is encoded instead (handedOn), and a picture's bytes are left out, since what
// is measured is what would be sent.
//
// A handler with nothing to show may return no view, which is legal and which
// the encoding writes as {"type":"unknown"}: a shape the handshake tells a
// model nothing about, sent as a success. It is told the one it does know, an
// empty text, so that "nothing to show" reads the same as an answer whose body
// is empty.
func cleanedView(v view.View) view.View {
	if v == nil {
		v = view.Text{}
	}
	// The operator's own places are named by what they are in a result as they
	// are in an error (operatorPaths): kv.status says where the store is, and
	// that is for the person who runs it.
	names := operatorNames()
	cleaned := view.MapStringsExceptCursors(v, func(s string) string { return names(textclean.Model(s)) })
	return view.Redact(handedOn(cleaned, names))
}

// handedOn is v with each table's cursor kept where an agent can be handed it
// exact, at whatever depth a page holds one. Every other string is cleaned;
// the cursor is left as it came (view.MapStringsExceptCursors says why) and
// written with its escapes once encoded (encoded), and some cursors have no
// exact spelling an agent can be sent.
//
// One that is not UTF-8 is not a JSON string: encoding/json would write
// U+FFFD in place of each stray byte, and no argument an agent sends can hold
// the byte either, so what came back would be another cursor. Escaping hides
// nothing a reader can see, so a cursor holding what the cleaning removes from
// every other string for what it says rather than how it looks — the
// operator's own places (operatorPaths), and a line reading as the one that
// closes a plugin's words (frame.Strip) — would hand that over intact,
// and changed it is not the cursor.
//
// Those are withheld, and the table says that the list goes on: a cursor is
// how an answer says there is more, and rows with none read as the whole
// list.
func handedOn(v view.View, names func(string) string) view.View {
	switch t := v.(type) {
	case view.Table:
		if t.Page == nil {
			return t
		}
		var why string
		switch next := t.Page.Next; {
		case !utf8.ValidString(next):
			why = "it holds bytes that are not text, which no argument can carry"
		case names(next) != next:
			why = "it names a place of the operator's on this machine"
		case frame.Strip(next) != next:
			why = "it holds the line rta closes a plugin's words with"
		default:
			return t
		}
		t.Page, t.More = nil, true
		t.Warnings = append(append([]view.Error(nil), t.Warnings...), view.Error{
			Code:    "core.mcp.cursor.withheld",
			Message: "the list goes on past these rows, and where it stopped is not handed on: " + why,
			Hint:    "ask for the rest by what is in it rather than by where this page stopped: a narrower prefix or filter, so what is left fits one answer",
		})
		return t
	case view.Sections:
		items := make([]view.Section, len(t.Items))
		for i, s := range t.Items {
			s.View = handedOn(s.View, names)
			items[i] = s
		}
		t.Items = items
		return t
	case view.Image:
		// What the picture is and what it shows, and never its bytes: in base64 a
		// page of a document is more than the whole of what a model may be sent
		// (maxResultBytes), and none of it is anything the model can look at. Said,
		// because an answer with a picture in it that nobody mentions reads as one
		// that failed to arrive. The advice is the only one there is to give: the
		// words, and the person, who has a screen.
		t.Warnings = append(append([]view.Error(nil), t.Warnings...), view.Error{
			Code:     "core.mcp.image.unsent",
			Message:  "this is a picture, and only what it is and what it shows in words is sent here; a person sees it where they run the same thing",
			Hint:     "go by alt, and ask the person for what alt leaves out",
			Advisory: true,
		})
		return view.WithoutImageData(t)
	}
	return v
}

// fittedResult is a cleaned view cut to what a model can hold (fitResult) and
// encoded as the one JSON text a result is sent as, or the refusal of a view
// that cannot be cut. raw is v encoded (encoded), which is what is sent when it
// fits, so an answer that fits is encoded once.
//
// The refusal comes back on its own and not as a result already made of it,
// because the caller has a record to keep: a call whose answer was refused here
// ran and handed over nothing, which the row has to say (withheld). Folded into
// an error result, it was indistinguishable from an answer that went out, and a
// Reveals capability's row said a value had been revealed that never was.
func fittedResult(v view.View, raw []byte, narrow narrowing) (*sdk.CallToolResult, *view.Error, error) {
	if len(raw) > maxResultBytes {
		cut, tooLarge := fitResult(v, len(raw), narrow)
		if tooLarge != nil {
			return nil, tooLarge, nil
		}
		var err error
		if raw, err = encoded(cut); err != nil {
			return nil, nil, err
		}
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(raw)}}}, nil, nil
}

func errResult(e *view.Error) *sdk.CallToolResult { return errResultAs(e, nil) }

// forAgent is verr as an agent is told it: naming the input it is about only
// when that input is an argument of the tool. One c does not declare names
// nothing (plugin.Capability.ErrorInput), and a Local one is the operator's
// to set, which the schema hides and the bridge drops unread: named, it would
// send the agent to pass an argument it does not have, the dead end
// MissingInput's own words for a Local input are written to avoid.
//
// The two arguments the host adds to a tool's schema are arguments of the tool
// as much as its own inputs are: detail on a Detailed one, and profile on one a
// connection can be named for, which the argument check refuses naming.
//
// And it is told without the credentials in what the call sent, as the row keeps it (row).
func forAgent(rec *row, c plugin.Capability, verr *view.Error) *view.Error {
	if verr != nil {
		told := *verr
		told.Message, told.Hint = rec.withoutSent(verr.Message), rec.withoutSent(verr.Hint)
		verr = &told
	}
	if verr == nil || verr.Input == "" {
		return verr
	}
	if f, ok := c.ErrorInput(verr); ok && !f.Local {
		return verr
	}
	if (verr.Input == "detail" && c.Detailed) || (verr.Input == "profile" && plugin.Profilable(c)) {
		return verr
	}
	return verr.WithInput("")
}

// mostToldOfAFailure is the most an agent is sent of the message of a failure, and
// of its hint.
const mostToldOfAFailure = 8 << 10

// briefly is s with its middle left out where it is longer than that.
//
// A refusal names what it refuses, and a hint that is a command holds it again: an
// agent that sent a whole document as the name of a key was sent it back twice, in
// the context it pays for, and a result is bounded where an error was not. The two
// ends are the sentence around it. Last of what is done to a text, since a
// credential cut in half is one that nothing masks.
func briefly(s string) string {
	if len(s) <= mostToldOfAFailure {
		return s
	}
	const head, tail = mostToldOfAFailure * 3 / 4, mostToldOfAFailure / 4
	return fmt.Sprintf("%s … (%s left out) … %s", strings.ToValidUTF8(s[:head], ""),
		format.Bytes(len(s)-head-tail), strings.ToValidUTF8(s[len(s)-tail:], ""))
}

// errResultAs is errResult for a call that ran against a connection the operator
// stated (statedFor): what the error says of where it went is told by the
// profile or the input that holds it, and a hint that probes it is not told.
func errResultAs(e *view.Error, stated *statedValues) *sdk.CallToolResult {
	e = stated.agentError(e)
	// AsError puts a foreign error's own text into Message, so an error is as
	// much a channel from elsewhere as a result body is. It is also written
	// for the person at a terminal, who is told where things are: what an agent
	// is told of the operator's own places is their names (operatorPaths), and
	// of the connection they pointed the call at, theirs too (stated), and
	// what it sent in a URL or a header is not repeated to it with its secrets.
	told := view.MapErrorStrings(e, func(s string) string {
		return briefly(withoutOperatorPaths(textclean.Credentials(stated.mask(textclean.Model(s)))))
	})
	// The input is a name from the tool's own schema, which forAgent holds it
	// to, and never a value: read for the operator's stated values, a setting
	// whose value is a word equal to an input's name would rename the argument
	// the agent is told to send again. It is cleaned as any text is, and no
	// further.
	if told != nil && told.Input != textclean.Model(e.Input) {
		named := *told
		named.Input = textclean.Model(e.Input)
		told = &named
	}
	raw, _ := view.Marshal(view.Envelope{View: told})
	return &sdk.CallToolResult{
		IsError: true,
		Content: []sdk.Content{&sdk.TextContent{Text: string(raw)}},
	}
}
