package mcp

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Options is the operator's policy for one MCP session: which environment
// bounds the reach, which roots confine a path, who is on the other end —
// and every question the bridge asks it.
//
// What is *not* here any more is an exposure allowlist. A capability that
// changes anything costs a grant a person issued (internal/grant.Required),
// and there is no flag that stands in for one.
type Options struct {
	// guardPin is the guard state NewServer observed at startup, checked
	// before any grant is honoured — see the comment beside grant.Reserve in
	// bridge.go. Unexported on purpose: it is this package's own snapshot,
	// not a knob, and a caller who could set it could also set it wrong.
	guardPin guard.Pin

	// locks is this process's live view of the frozen principals, checked
	// before every other gate on every call — see the comment at the top of
	// call(). Unexported for guardPin's reason; set by NewServer.
	locks *lockdown.Pin
	// refusals slows a caller that keeps being refused — see backoff. Set
	// by NewServer unless a test supplied one; unexported for locks' reason.
	refusals *backoff
	// refused writes the rows of refused calls, at the speed refusals allows. Set by
	// NewServer.
	refused *refusedRows
	// pace holds a caller whose calls keep succeeding to a rate the record can
	// keep up with — see pacer. Set by NewServer unless a test supplied one.
	pace *pacer
	// underway bounds what one caller has under way — see underway. Set by NewServer unless a
	// test supplied one.
	underway *underway
	// ended remembers the grants this server has run calls on, to word a
	// refusal for one that has run out — see endedGrants. Set by NewServer.
	ended *endedGrants
	// read is the operator's connections as the config file last read, which
	// is what a read that fails answers — see lastRead. Set by NewServer.
	read *lastRead
	// tools is the capability IDs this server offers, so that a description
	// naming one can say what a model calls it (nameTools). Set by NewServer;
	// nil in a unit test that builds one tool, where nothing is renamed.
	tools map[string]bool

	// Session is the id this process stamps on every ledger entry, and
	// Connected is told the announced name of the first client, once, when its
	// MCP handshake completes or at a tool call that comes without that — wired
	// by the command that starts the server, so that "this server records its
	// presence" is a line somebody typed.
	Session   string
	Connected func(client string)

	// Stderr is the server's log, as Log makes it: what it says there it says in the
	// middle of a call. nil is standard error as it is, for a test.
	Stderr io.Writer

	// Consent turns on just-in-time consent: a call the grant
	// gate refuses for want of a grant is parked, the operator is asked,
	// and it proceeds or is refused with the answer they gave, or with the
	// news that nobody gave one (core.consent.expired).
	//
	// Off by default, and the default is the important half: a parked call
	// in a server nobody is watching is worse than a refusal, and an
	// operator running headless has said by their absence that there is
	// nobody to ask. With it off, every refusal is the gate's own.
	//
	// It never widens the surface. A HumanOnly capability is not a tool at
	// all, and no amount of asking makes it one; this answers the grant
	// question and nothing else.
	Consent bool
	// ConsentWait bounds how long a parked call waits. Zero means
	// consent.DefaultWait.
	ConsentWait time.Duration
	// ConsentNotify rings this machine's desktop notification when a call
	// parks, because a control nobody notices is a control that times out.
	//
	// Separately off by default, and not folded into Consent: a background
	// process that raises OS notifications without having been asked to is
	// behaving like malware, and the operator who wants consent on a server
	// they watch through its log is not asking for their screen to be
	// interrupted. What it shows is rta's own words only — see
	// ringDoorbell.
	ConsentNotify bool
	// Origin answers where a namespace came from. It is the registry's
	// method, passed in rather than a map built beside it, so the gate and
	// the catalogue cannot disagree about what is registered — which they
	// did, once, and once was enough: a plugin that stayed registered while
	// dropping out of the plugin host's bookkeeping was read here as a
	// built-in, and a built-in needs no digest pin.
	//
	// nil means every namespace is treated as unknown, which artifact reads
	// as "no digest" — so a grant issued against a real artifact stops
	// covering the call. That is the right zero for a security gate: a
	// caller who forgets to wire it authorizes nothing rather than
	// everything.
	Origin func(namespace string) (registry.Origin, bool)
	// Config answers what the operator stated for a namespace, already
	// matched to the artifact by internal/pluginconf. nil means nothing is
	// configured, which is the right zero here for the opposite reason to
	// Origin's: forgetting to wire it withholds values rather than granting
	// any, so the failure is a capability that asks for an argument it could
	// have had, not one that reaches somewhere nobody authorised.
	Config func(namespace string) map[string]any
	// ConfigSection answers the heading Config's values were written under,
	// so a refusal of one names the line to change. nil names the bare
	// namespace, which is right for every built-in.
	ConfigSection func(namespace string) string
	// Withheld answers why the operator's section for a namespace was not
	// applied when none of its sections was (pluginconf.Resolver.Withheld):
	// every call of that plugin is refused before any gate. nil withholds
	// nothing.
	Withheld func(namespace string) (pluginconf.Problem, bool)
	// Displaced answers whether this run dropped a namespace's section for
	// another artifact than the one it is pinned to — a `plugin dev` build
	// serving in place of the installed copy — which keeps the ambient
	// credentials off a call that names no endpoint (plugin.Inputs.HoldAmbient).
	Displaced func(namespace string) bool
	// Secrets fetches a `secrets:` reference for a profile. nil means this
	// server resolves none, which withholds credentials rather than granting
	// any — a profile that needs one then fails to connect, saying so.
	//
	// Injected rather than imported so this package never depends on the
	// store, and so a caller has to decide, in one line somebody typed, that
	// this server may open it.
	//
	// A refusal it returns never reaches an agent: the bridge answers one with
	// a sentence naming neither the entry nor the store, and puts the refusal
	// itself, hint included, in the record's note, which is the operator's to
	// read. So the hint is worded for the operator, not for a caller to relay.
	Secrets profile.Reader
	// Profiles is the operator's configured connections, as read when the
	// server was built. The zero value has none, which withholds reach rather
	// than granting it: with no profiles configured, no tool advertises the
	// property, `additionalProperties: false` refuses the name outright, and
	// every capability behaves exactly as it did before profiles existed.
	//
	// It is the *schema's* answer, and only that. What a call resolves through
	// comes from Reload — see there.
	Profiles config.Config
	// ProfilesErr is why Profiles is empty when the config did not read at
	// startup, and nil when it did.
	//
	// **Empty is not the same as unknown.** A server that started over a file
	// that would not parse had no snapshot to fall back on, and a call that
	// names no profile then ran on the base connection: the rule that keeps it
	// off that connection once profiles exist (takeProfile) had nothing to hold
	// until the file read again, and a typo an editor left behind could be left
	// alone for as long as nobody looked at stderr. While the file still does
	// not read, a call to a plugin that profiles may govern is refused, and the
	// server keeps serving every capability a profile has no say over; the
	// first read that succeeds ends it, with no restart.
	ProfilesErr error
	// Reload answers the operator's connections as the config file has them
	// now. nil falls back to the startup snapshot.
	//
	// **Because a snapshot made the operator's own file stop being the truth,
	// and a pin turned that from a curiosity into a lockout.** A grant is
	// issued by `rta grant allow`, which reads the file; it is compared
	// against the connection this server would resolve. While that came from a
	// snapshot, editing a profile under a running server put the two beyond
	// reach of each other permanently: the re-issued grant carried the file's
	// stamp, the server kept computing the startup one, and every call was
	// refused with the sentence an ungranted call gets — while `rta grant
	// list` and `rta doctor`, which also read the file, reported the grant
	// healthy. The operator followed the documented remedy, watched it not
	// work, and had nothing anywhere to tell them why.
	//
	// Reading per call is what every other input to this decision already
	// does: grants are loaded per call, and so is the operator's selection.
	// The schema stays a snapshot because it is sent once, so a profile added
	// after startup is not advertised until a restart — and a call naming it
	// is refused rather than mis-resolved, which is the right direction.
	//
	// **A file that will not read is not a file with no profiles in it.** It
	// answered an empty set, and with no profile configured for a plugin a
	// call that names none is let through (takeProfile): a typo an editor left
	// in the config, a mode changed under the server, lifted the rule that
	// keeps an unprofiled call off the base connection and the ambient kubectl
	// context for as long as the file stayed broken, on reads that need no
	// grant. The error is Reload's to return, and profileSet answers the last
	// read that succeeded — the startup snapshot only until a later one has
	// (lastRead): what the server last knew of the operator's connections is
	// what holds until the file reads again.
	Reload func() (config.Config, error)
	// Active answers which environment the operator has switched on, read per
	// call so that switching takes effect in a server that has been running for
	// hours. nil means the real selection (internal/profile.Active) — the
	// default is the enforcement, and a test that wants none says so.
	//
	// It can only *narrow*. While something is on, a call naming any other
	// profile is refused with the same sentence an ungranted one gets. It never
	// supplies a profile to a call that named none, never satisfies R5, and
	// never turns a refusal into an approval. That direction is the entire
	// reason session state is admissible here at all: an expanding session
	// input would let a person's consent and the connection actually touched
	// disagree, while a subtracting one cannot.
	Active func() string
	// Untrusted names the plugin artifacts discovery found on $PATH and
	// refused to launch, because nothing has approved them.
	//
	// Names rather than the pluginhost type, so this package keeps depending
	// on nothing that spawns a process. It exists for one reason: `rta mcp
	// serve` is the surface where nobody sees the startup line — it is written
	// to a pipe the client owns — and an agent reporting "no such tool" is
	// indistinguishable from a plugin that was never installed. The operator
	// is present at the command that starts this server, and is the only one
	// who can act on it.
	Untrusted []string
	// Paths confines every caller-supplied path argument. Nil allows
	// everything, which is what the tests that predate it do and what no
	// server should.
	Paths *pathguard.Guard
	// Agent is the name this server was launched under (`--as claude-desktop`),
	// empty when the operator did not name it.
	//
	// **It is the operator's word, not the client's.** An MCP client announces
	// a name for itself in the initialize handshake and rta records that too
	// — beside this, never instead of it, because a name a thing chooses for
	// itself is not an identity. This one is typed where the operator
	// wired the client up, in the same argv as --root, and is trusted exactly
	// as much as that flag is.
	//
	// It reaches the gate as grant.Caller.Agent, where it can only subtract:
	// a named server matches only grants issued to that name, and an unnamed
	// one matches only grants issued to no name. See grant.Grant.Agent.
	Agent string
	// Remote marks a server reached over the HTTP transport rather than
	// stdio — a caller on a different machine from the one rta runs on.
	//
	// It narrows what exposed already narrowed: a capability marked
	// plugin.Capability.HostSpecific describes the machine rta happens to
	// run on, which is the operator's own machine under stdio (the client
	// launched this process) and is not under HTTP (a network caller is
	// never the machine). False for stdio, which is every server this field
	// existed before and changes nothing for.
	Remote bool
	// Areas limits the tools this server lists to those of the named areas, an
	// area being the namespace a tool is named for (kv for kv_get, kube for
	// kube_pod_list). Empty lists every area, which is every server this field
	// existed before and changes nothing for.
	//
	// **An allowlist, and it only narrows.** It sits in front of registration
	// beside HumanOnly and the locality gate, as a third reason a capability is
	// not a tool, and it adds nothing the other two withheld. Everything else
	// follows from the tool not existing, not from a check made for it: the
	// handshake names the areas that are offered and no others, so a model is
	// not left to guess at a spelling for a tool that is absent; a call naming
	// one is an unknown tool, written to the record and answered with a
	// suggestion drawn from the tools offered and from nothing else; and the
	// gate, the locks, the roles and consent run per call as before, never
	// seeing a tool they were not asked about. A grant on an area left out is
	// inert, not revoked: it lapses with its own clock and covers the area
	// again if the filter is lifted.
	//
	// An allowlist and not a list of what to leave out, because a plugin
	// installed tomorrow is offered by a denylist without anybody having
	// decided it should be, and the point of the field is that the operator
	// decided what a client is shown. It is the operator's, typed where the
	// client is registered (rta mcp serve --area) like Paths is, and no agent
	// argument widens it.
	//
	// Names as plugin.Namespace spells them, compared without regard to case.
	// One that no tool of this registry belongs to is Problems' to say, not a
	// reason to stop: the server serves the rest.
	Areas []string
	// MaxResult is the most a result may be, in bytes, before it is withheld
	// as core.result.toolarge. Zero is plugin.DefaultResultLimit: a result is
	// always bounded, since what an unbounded one costs is not the caller's to
	// choose (rta mcp serve --max-result is the operator's).
	MaxResult int
	// Shutdown ends when the server is asked to stop (a signal), and every call
	// in flight is cancelled with it. nil means a call is cancelled only by its
	// client.
	//
	// **The SDK does not do this.** A handler's context is deliberately cut
	// loose from the one the server runs under (its jsonrpc2 layer wraps it
	// so that cancelling the connection's context does not reach a request),
	// so a SIGTERM stopped the server taking new calls and then waited for the
	// ones in flight to end on their own: a plugin call of thirty seconds was
	// thirty seconds of a server that had been told to stop, still doing what
	// an agent had asked, and one that never returned held it until a second
	// signal. Cancelled here, a call that honours its context ends at once, and
	// a plugin's returns whatever the plugin does (pluginhost's call).
	Shutdown context.Context
}

// resultLimit is the most a result may be: what the operator set, and the
// default where they set nothing.
func (o Options) resultLimit() int {
	if o.MaxResult > 0 {
		return o.MaxResult
	}
	return plugin.DefaultResultLimit
}

// active is the profile switched on right now, or "" — or profile.Unverified
// where the selection file is there and cannot be believed, which no profile
// is, so that every grant naming one stops covering a call until `rta use`
// writes the file again: a fence that cannot be read is held shut, not lifted.
func (o Options) active() string {
	if o.Active == nil {
		return profile.Fence()
	}
	return o.Active()
}

// frozen is the lock on the agent or on the credential of the caller, or nil.
//
// The one way a call asks. That something tampered with the locks is said once, to whichever
// check is the first to find it (lockdown.Pin), and a check that drops it is the last anybody
// hears of it.
func (o Options) frozen(credential string) *lockdown.Lock {
	l, alarm := o.locks.Check(o.Agent, credential)
	if alarm != "" {
		o.logf("%s", alarm)
	}
	return l
}

// connectionsRead is one read of the operator's connections, carried on a
// tools/call's context from the middleware that made it (followProfiles) to the
// handler that judges and runs the call.
type connectionsRead struct {
	cfg   config.Config
	known bool
}

type connectionsKey struct{}

// connectionsFor is the read a call is judged and filled from: the one the
// middleware made for this request when it made one, and a read of its own
// otherwise.
//
// **One read per call, and the reason is not the parse it saves.** The gate's
// pin, takeProfile's rule and the connection the call is filled from were each
// read from the file separately, so an edit landing between two of them — an
// agent with a shell flipping a host in a loop is enough — had a grant pinned
// to staging's connection judged against one read and a call filled from the
// next, against whatever staging named a moment later. From one read, a
// mismatch can mean only what the pin is for: this grant was issued against a
// different connection.
func (o Options) connectionsFor(ctx context.Context) (config.Config, bool) {
	if r, ok := ctx.Value(connectionsKey{}).(connectionsRead); ok {
		return r.cfg, r.known
	}
	return o.profileSet()
}

// profileSet is the operator's connections as the file has them now, with
// whether they are known at all: false only when the file has not read since
// the server started and did not read at startup either, which is the one
// state with no read to answer from.
func (o Options) profileSet() (config.Config, bool) {
	if o.Reload != nil {
		seq := o.read.begin()
		if live, err := o.Reload(); err == nil {
			o.read.keep(seq, live)
			return live, true
		}
		if last, ok := o.read.last(); ok {
			return last, true
		}
	}
	return o.Profiles, o.ProfilesErr == nil
}

// lastRead is the operator's connections as the config file last read, for
// the calls that arrive while it does not.
//
// **Because the snapshot a server started with is not what it knows.** A read
// that failed was answered from the startup read, and a server started before
// the operator wrote any profile started with none: once profiles were adopted
// under the running server, an editor's half-saved file put back the empty set
// takeProfile reads as "no profile configured", and an unprofiled call ran on
// the base connection — on reads that need no grant — until the file read
// again. The last read that succeeded is what the server knew of the
// connections a moment ago, so that is what holds; the lock list keeps its last
// verified set for the same reason (lockdown.Pin). It also keeps a grant issued
// after startup matching while the file is broken, since the grant's pin was
// taken from that read and not from the startup one.
//
// **Ordered by when a read began, not when it ended.** Calls read
// concurrently, so a slow read of the file as it was before profiles existed
// can finish after a quick read of the file with them; kept in the order they
// finished, the older read would be the one a broken file answers, which is
// the hole this closes. A read that began later saw the file at least as late.
//
// Nil-safe, so an Options built without NewServer keeps answering the startup
// read as before.
type lastRead struct {
	next atomic.Uint64
	mu   sync.Mutex
	seq  uint64
	cfg  *config.Config
}

func (l *lastRead) begin() uint64 {
	if l == nil {
		return 0
	}
	return l.next.Add(1)
}

func (l *lastRead) keep(seq uint64, cfg config.Config) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if seq > l.seq {
		l.seq, l.cfg = seq, &cfg
	}
}

func (l *lastRead) last() (config.Config, bool) {
	if l == nil {
		return config.Config{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cfg == nil {
		return config.Config{}, false
	}
	return *l.cfg, true
}

// pluginAuthored reports whether the words a capability declares were written
// by a plugin rather than by rta, which is what puts them inside the frame
// agentText draws around a plugin's text.
//
// Answered by the registry's record of where the namespace was loaded from and
// nothing the capability declares: only a namespace known to be compiled into
// this binary is rta's own, and one that is unknown, as when no lookup was
// wired, is framed.
func (o Options) pluginAuthored(c plugin.Capability) bool {
	origin, known := o.origin(plugin.Namespace(c.ID))
	return !known || origin.External()
}

// origin resolves a namespace, treating an unwired lookup as "nothing is
// known", which is the fail-closed direction.
func (o Options) origin(ns string) (registry.Origin, bool) {
	if o.Origin == nil {
		return registry.Origin{}, false
	}
	return o.Origin(ns)
}

// pluginConfig is the operator's stated values for the plugin a capability
// belongs to.
//
// An agent's call gets them, and that is the point rather than an oversight:
// the operator configured this plugin, so `pg.query` reaching the configured
// database is what they asked for, and an MCP surface where config silently
// does not apply would be the same asymmetry rta keeps removing. Nothing
// sensitive rides here — pkg/plugin refuses Config on a Secret input — and
// Local inputs are still stripped from incoming arguments and resolved from
// the server's own environment.
//
// A nil Config is "none", which is the correct and safe zero: an Options
// nobody filled in hands every plugin nothing, rather than handing every
// plugin everything.
func (o Options) pluginConfig(c plugin.Capability) map[string]any {
	if o.Config == nil {
		return nil
	}
	words := c.Words()
	if len(words) == 0 {
		return nil
	}
	return o.Config(words[0])
}

// connectionStamp is what the record says of where a call of c leads (agentlog.Entry.Pin):
// what this server's own configuration decides of it, which is what the call would have run
// with whatever the file says by then, and where it names a profile the connection as well,
// by pin, which the gate judged it by. cfg is the read of the connections that pin is from.
func (o Options) connectionStamp(cfg config.Config, inst profile.Installed, c plugin.Capability, profileName, pin string, args map[string]any) string {
	if profileName == "" {
		stamp, _ := profile.SectionStamp(c, o.pluginConfig(c), args)
		return stamp
	}
	conn, verr := profile.Lookup(cfg, c, profileName, inst)
	if verr != nil {
		return pin
	}
	return profile.CallStamp(pin, c, conn, o.pluginConfig(c), args)
}

// configSection is the heading pluginConfig's values were written under.
func (o Options) configSection(c plugin.Capability) string {
	words := c.Words()
	if o.ConfigSection == nil || len(words) == 0 {
		return ""
	}
	return o.ConfigSection(words[0])
}

// withheld is Withheld asked of c's plugin.
func (o Options) withheld(c plugin.Capability) (pluginconf.Problem, bool) {
	if o.Withheld == nil {
		return pluginconf.Problem{}, false
	}
	return o.Withheld(plugin.Namespace(c.ID))
}

// displaced is Displaced asked of c's plugin.
func (o Options) displaced(c plugin.Capability) bool {
	return o.Displaced != nil && o.Displaced(plugin.Namespace(c.ID))
}

// Problems reports what this server could not honour, and why.
//
// Reported rather than fatal, and at startup rather than per call: the
// operator is present at `rta mcp serve` and is the only one who can act on
// it. A plugin installed on another machine is an ordinary state for a
// shared MCP client config, exactly as it is for the plugins section of the
// config file (internal/pluginconf).
func (o Options) Problems(reg *registry.Registry) []string {
	if reg == nil {
		return nil
	}
	var out []string
	// An artifact discovery found and declined to launch. This is the only
	// place `rta mcp serve` can say it: an agent reporting "no such tool" is
	// indistinguishable from a plugin that was never installed.
	for _, ns := range o.Untrusted {
		// Shown as a listed name, never as it is. It is the part of a file
		// name after the prefix, in any directory on $PATH, and nothing
		// approved that file: a repository whose direnv adds its own bin/ can
		// put one there. `rta mcp serve` prints these lines to stderr as they
		// are, so an escape sequence in the name reached the operator's
		// terminal raw inside the remedy and was acted on there, by an
		// artifact whose whole point is that it has not been allowed to do
		// anything yet. %q did not cover the other mention either: strconv
		// leaves a Hangul filler or a variation selector as it is, and the
		// name read as one without it. Quoted with each such character
		// written out, the name also tells the reader it is odd, where
		// stripping would show another name.
		name := plugin.ListedName(ns)
		// A name something already answers to is a different problem, and
		// saying "none of its capabilities are exposed" about it would be
		// false — the registered plugin's tools are in tools/list.
		if o.knows(ns) {
			out = append(out, fmt.Sprintf(
				"an artifact on $PATH named %s was found and not run, and %s is already "+
					"registered — trusting it would collide rather than add anything; remove "+
					"the file or rename it", name, name))
			continue
		}
		out = append(out, fmt.Sprintf(
			"plugin %s is installed and was not run, so none of its capabilities are exposed"+
				" — `rta plugin trust %s` approves it, and the next server start loads it", name, name))
	}
	// A capability a loaded plugin declares and rta refuses to run, for the
	// reason the artifact above is said: it is not in tools/list, and an agent
	// can only report that there is no such tool.
	for _, f := range reg.Refused() {
		if o.inAreas(f.Capability) {
			verr := f.Refusal()
			out = append(out, verr.Message+", so it is not exposed; "+verr.Hint)
		}
	}
	out = append(out, o.areaProblems(reg)...)

	return out
}

// areaProblems says, of each area the operator limited this server to, that it
// offers no tool: the area is not one this registry has, or every tool of it
// is for the person at the terminal, or the locality gate hides them all.
//
// Said and not refused, for the reason Problems is. A registration is typed
// once and read by a server nobody is watching, and a plugin installed on
// another machine is an ordinary state for a shared client config; a server
// that stopped on an area it could not find would be one the client reports
// as broken, where this one serves what it has and says on the one stream the
// operator reads why the list is shorter than they asked for. The agent is no
// better placed: a list that lacks the area it was told about reads as a
// plugin that was never installed.
//
// An area an untrusted artifact would have supplied is left to the line that
// already says so (Untrusted), which has the remedy.
func (o Options) areaProblems(reg *registry.Registry) []string {
	var out []string
	known := Areas(reg)
	for _, area := range o.Areas {
		ns := strings.ToLower(area)
		var owned, human, hidden int
		for _, c := range reg.Capabilities() {
			if plugin.Namespace(c.ID) != ns {
				continue
			}
			owned++
			switch {
			case c.HumanOnly:
				human++
			case !o.remoteExposed(c):
				hidden++
			}
		}
		name := plugin.ListedName(area)
		switch {
		case owned == 0 && slices.Contains(o.Untrusted, ns):
		case owned == 0:
			line := fmt.Sprintf("--area %s names no area this server has, so it offers nothing for it", name)
			if guess := near.Word(ns, known); guess != "" {
				line += " — did you mean " + guess + "?"
			} else if len(known) > 0 {
				line += "; the areas are " + strings.Join(known, ", ")
			}
			out = append(out, line)
		case human == owned:
			out = append(out, fmt.Sprintf("--area %s is never a tool: every capability in it answers to the person at the terminal", name))
		case human+hidden == owned:
			out = append(out, fmt.Sprintf("--area %s offers nothing over HTTP: what it describes is the machine this server runs on, "+
				"which a remote caller is never", name))
		}
	}
	return out
}

// Areas are the areas a server over reg can offer a tool from, sorted: the
// namespaces with a capability that is not for the person at the terminal
// alone. What --area names, what its completion lists and what an install
// refuses against, from the one definition of a tool that Options.exposed is.
func Areas(reg *registry.Registry) []string {
	if reg == nil {
		return nil
	}
	var offered []plugin.Capability
	for _, c := range reg.Capabilities() {
		if !c.HumanOnly {
			offered = append(offered, c)
		}
	}
	return offeredAreas(offered)
}

// Offered is the capabilities this server lists as tools, in the registry's
// order: the one place the three reasons a capability is not a tool meet
// (exposed, remoteExposed, Areas), asked by the server that registers them and
// by the banner that counts them, so that the number the operator is told is the
// number the client is sent.
func (o Options) Offered(reg *registry.Registry) []plugin.Capability {
	if reg == nil {
		return nil
	}
	offered := make([]plugin.Capability, 0, len(reg.Capabilities()))
	for _, c := range reg.Capabilities() {
		if o.exposed(c) && o.remoteExposed(c) {
			offered = append(offered, c)
		}
	}
	return offered
}

func (o Options) knows(ns string) bool {
	_, known := o.origin(ns)
	return known
}

// exposed reports whether a capability is a tool on this server at all.
//
// A capability for the person at the terminal is never a tool, and one in an
// area the operator left out (Areas) is not on this server; everything else
// is, and what it costs to *call* is a grant (internal/grant.Required) rather
// than a flag typed once into a client's config file. The safety class still
// decides that price — a read is free, a write is not — it just no longer
// decides visibility, and neither does the area: leaving one out takes tools
// off the list and gives no call a way past a gate.
func (o Options) exposed(c plugin.Capability) bool {
	return !c.HumanOnly && o.inAreas(c)
}

// inAreas reports whether c belongs to an area this server was limited to, or
// to any area when it was limited to none.
func (o Options) inAreas(c plugin.Capability) bool {
	if len(o.Areas) == 0 {
		return true
	}
	ns := plugin.Namespace(c.ID)
	return slices.ContainsFunc(o.Areas, func(area string) bool { return strings.EqualFold(area, ns) })
}

// artifact is the digest of the plugin behind a namespace, empty for a
// built-in — what a grant issued against this namespace has to match.
//
// A namespace this registry does not know also answers empty, and that is
// fail-closed rather than a hole: a grant issued while the plugin *was*
// known carries its digest, so the mismatch refuses the call. The reverse
// drift refuses too. See grant.Grant.Digest.
func (o Options) artifact(ns string) string {
	origin, known := o.origin(ns)
	if !known || !origin.External() {
		return ""
	}
	return origin.Digest
}

// remoteExposed reports whether a capability passes the locality gate: a
// second, independent question from exposed's safety-class one.
//
// Registration-time, like exposed, and for the same reason: a capability
// that fails this is absent from tools/list, not present-and-refusing, so an
// agent behind a remote instance never sees sys_overview or git_status as
// something to try. Nothing widens this — Areas only narrows — and an operator
// who wants a HostSpecific capability from the box rta runs on has SSH.
func (o Options) remoteExposed(c plugin.Capability) bool {
	return !o.Remote || !c.HostSpecific
}

// RemoteBlocked lists every capability the locality gate hides, for the
// startup banner: what Remote actually did, named, rather than left for an
// operator to infer from a shorter tools/list or an agent to discover as a
// tool that quietly is not there.
//
// Scoped to what would otherwise be visible — a HostSpecific capability the
// safety gate was already refusing (an unallowed destructive one, say) is
// not this gate's doing, and naming it here would double-count a different
// refusal as if Remote had caused it. The same goes for an area the operator
// left out: `--area kube` over HTTP names no `sys` capability as hidden by
// locality, since the list never held it.
func (o Options) RemoteBlocked(reg *registry.Registry) []string {
	if !o.Remote || reg == nil {
		return nil
	}
	var out []string
	for _, c := range reg.Capabilities() {
		if c.HostSpecific && o.exposed(c) {
			out = append(out, c.ID)
		}
	}
	sort.Strings(out)
	return out
}
