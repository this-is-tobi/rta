// Package grant is consent for AI agents: which capabilities an MCP caller
// may invoke, on which records, until when.
//
// It is the whole of the authorisation model rather than half of it. A read
// is free; anything that changes something costs a grant, which names one
// capability — optionally one record — carries a deadline, and can only be
// issued by a person at a terminal. An agent that could grant itself access
// would make the whole mechanism theatre, so the capabilities that issue
// grants are never MCP tools at all (plugin.Capability.HumanOnly).
//
// There used to be a second, coarser gate beside this one: `--allow-write`
// and an allowlist of destructive IDs, decided once when the server was
// launched, for every call it would ever make. Two vocabularies answering one
// question is what made the documented quickstart grant do nothing — see
// Required.
//
// This started as a kv-only feature, because a leaked password is the most
// obvious harm. It is not the only one: an agent that empties a task list or
// repoints /etc/hosts has also done something nobody asked for. So the gate
// lives here, next to the surface it defends, and is enforced once in the MCP
// bridge rather than by each plugin remembering to ask.
//
// The file is plaintext on purpose. It holds no secret — capability names,
// record names and timestamps — and it must be readable *without* unlocking
// anything, so "what is the agent allowed to do right now?" stays answerable
// in a hurry.
package grant

import (
	"encoding/json"
	"fmt"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/policy"
	"github.com/this-is-tobi/rta/internal/seal"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	file = "grants.json"
	// DefaultTTL is short on purpose: a grant is for the task at hand.
	DefaultTTL = 15 * time.Minute
	// MaxTTL caps how long a grant can last. A day is already generous for
	// something whose entire point is that it expires.
	MaxTTL = 24 * time.Hour
)

// Grant authorizes one kind of call until it expires.
type Grant struct {
	// Target is a capability ID ("kv.get") or a plugin name ("kv"), which
	// covers every capability in it.
	Target string `json:"target"`
	// Scope narrows the grant to one record — the key, task or hostname the
	// capability names. Empty means every record the target can reach, which
	// is the wider and rarer thing to want.
	Scope string `json:"scope,omitempty"`
	// Profile narrows the grant to one of the operator's named connections.
	//
	// Empty means the call must name NO profile — the operator's base
	// configuration — and nothing else. **It is not a wildcard, and there is
	// no wildcard.**
	//
	// Scope's empty-means-every-record deliberately does not transfer. That is
	// a *record* wildcard inside a connection the operator already chose,
	// which is what makes it tolerable; a profile wildcard would be a
	// *connection* wildcard — one grant issued while pointed at a scratch
	// database authorizing the identical call against production. That is
	// the credential-redirect hole rebuilt from the grant side: the operator's
	// credential paired with a destination somebody else chose.
	//
	// It is also the only reading under which this field's arrival is safe for
	// grants already on disk: they unmarshal with Profile empty and keep
	// covering exactly the unprofiled calls they cover today, gaining nothing.
	// Under "empty means any" every one of them would silently widen to every
	// connection added afterwards.
	//
	// omitempty is load-bearing for the seal, not decoration. canonical() is
	// json.Marshal over the parsed []Grant, so a field that is the zero string
	// on every stored grant is omitted and re-encodes byte-identically, and
	// every existing seal still verifies. Without it old rows re-encode with
	// "profile":"", fail hmac.Equal, and rta reports its own file as forged.
	Profile string `json:"profile,omitempty"`
	// ProfilePin fingerprints the connection this grant was issued against:
	// profile.ConnStamp of the entry for this grant's namespace.
	//
	// **Because Profile is a name, and a name is not a connection.** Editing
	// an environment's `host`, `endpoint` or `secrets:` mapping repoints every
	// live grant naming it, silently: the operator consented to a call
	// reaching staging, and the identical grant now authorizes it against
	// whatever that name means afterwards. That became required the moment a
	// connection could also carry cluster coordinates and a credential read
	// out of that cluster.
	//
	// It is the same rule the rest of rta already follows for artifacts:
	// Digest below and `plugins.<ns>@<digest>` bind an authorization to a
	// thing rather than to a label. This binds it to a *connection* for the
	// same reason and by the same means.
	//
	// **Required exactly when Profile is set.** An unprofiled grant keeps an
	// empty profile and an empty pin and is untouched, which is also what
	// leaves the field free for the seal. Both other readings are wrong:
	// "empty matches anything" rebuilds the hole for every grant issued before
	// this and makes the empty pin the default a blind-writing attacker
	// produces — the no-wildcard argument, one field along — and
	// "empty matches nothing" would refuse every live profiled grant on
	// upgrade. Fail-closed, self-healing within one TTL.
	//
	// Not re-stamped at load to smooth that upgrade, for legacy()'s own
	// reason: a migration that re-seals what it finds is the same hole with
	// more steps, because re-stamping binds the grant to whatever the config
	// says *now*, which is precisely the repoint this exists to catch.
	//
	// **What it can and cannot promise.** It is content-addressed, so it
	// answers "this differs from what was consented to" and not "this has been
	// edited since": a profile changed and changed back matches again. It
	// binds content and never provenance — Lookup's Trusted() check still
	// stands in front of it. And no hash over a config file can see
	// `RTA_PROFILE_<NAME>_<INPUT>`, so the claim is scoped to the configured
	// connection. See profile.ConnStamp.
	//
	// omitempty for the seal, exactly as Profile above documents: canonical()
	// is json.Marshal over the parsed []Grant, so a field that is the zero
	// string on every stored grant re-encodes byte-identically and every
	// existing seal still verifies.
	ProfilePin string `json:"profilePin,omitempty"`
	// Agent narrows the grant to one of the operator's named agents — the
	// name `rta mcp serve --as` was launched under.
	//
	// **Because consent is about a conversation, and rta could not tell two
	// of them apart.** Every MCP client on this machine reads the same grant
	// file, so a grant issued while talking to one agent authorized every
	// other one, including any installed afterwards, with nothing in the
	// record to say which had spent it. The operator who typed `rta grant
	// allow kv.get prod/db-password` was thinking of the agent in front of
	// them; what they got was every agent.
	//
	// **It is not a wildcard, and there is no wildcard** — Profile's rule,
	// one field along, for Profile's reasons. Under "empty means any agent"
	// every grant already on disk would silently widen to cover each agent
	// added later; and it would make the empty field the default a
	// blind-writing attacker produces.
	//
	// Empty therefore authorizes nothing at all, and cannot be issued: `rta
	// mcp serve` requires --as, so there is no unnamed server for such a
	// grant to cover, and `rta grant allow` fills the name in when this
	// machine knows exactly one agent and asks when it does not.
	//
	// **What it is not is authentication.** The name is the operator's own
	// word, written where they wired the client up, and it is trusted exactly
	// as much as `--root` beside it in the same argv. The name a client
	// asserts for *itself* over the wire is a different thing and never
	// reaches this field: a name a thing chooses for itself is not an
	// identity. See agentlog.Entry.Client, which records the claim as
	// provenance and never as authorization.
	//
	// omitempty is load-bearing for the seal, exactly as Profile documents:
	// canonical() is json.Marshal over the parsed []Grant, so a field that is
	// the zero string on every stored grant is omitted, re-encodes
	// byte-identically, and every existing seal still verifies.
	Agent string `json:"agent,omitempty"`
	// Digest is the artifact behind this grant's plugin when it was issued:
	// the registry's recorded digest for an external plugin, empty for a
	// built-in, which has no separate artifact to name.
	//
	// **Because a plugin is a file that can be replaced under the same
	// name.** This is the rule `--allow-destructive <id>@<digest>` used to
	// carry, moved to the thing that now does the authorizing. Without it,
	// deleting a trusted `rta-plugin-hello` and dropping another binary in
	// its place would inherit every grant standing on the name — the one
	// place in rta where a permission would attach to a name rather than to
	// an artifact, on the surface with no human present.
	//
	// Exact in both directions, with no wildcard, for Profile's and Agent's
	// reason one field along: a grant that was issued when the namespace was
	// built in carries no digest and covers a built-in, and a grant issued
	// against an artifact covers that artifact. Both directions of drift —
	// the registry losing track of a plugin's provenance, or gaining it —
	// end in a refusal rather than in an inherited authorization.
	//
	// The cost is that upgrading a plugin invalidates the grants standing on
	// it. That is the same cost `--allow-destructive` charged, bounded the
	// same way: MaxTTL is a day, and re-consenting is one command.
	//
	// omitempty is load-bearing for the seal, exactly as Profile documents:
	// canonical() is json.Marshal over the parsed []Grant, so a field that is
	// the zero string on every stored grant is omitted, re-encodes
	// byte-identically, and every existing seal still verifies.
	Digest string `json:"digest,omitempty"`
	// Role names the role `rta grant issue` issued this grant under, so
	// `grant list` can show the bundle and `grant revoke --role` take it
	// back as one. Bookkeeping, not a bound: the gate never reads it, and
	// the bundle has no id of its own — the role and the agent name it,
	// because Issue keeps one row per target, record, connection and agent.
	// Inside the signed bytes all the same, so a guard-signed grant cannot
	// be re-filed under a role it was not issued under. omitempty, for the
	// seal's reason Digest gives.
	Role    string    `json:"role,omitempty"`
	Issued  time.Time `json:"issued"`
	Expires time.Time `json:"expires"`
	// From is where this grant was issued: a form, a terminal with somebody
	// at it, or a command with nobody there.
	//
	// **It is detection and not prevention, and the difference is the whole
	// point of the field.** An agent that can run commands can run `rta grant
	// allow` and issue itself anything — the seal stops a process that cannot
	// read the key from forging a line, and stops nothing that can simply ask
	// rta to write one. Nothing here changes that. What it changes is that
	// such a grant no longer looks identical to one the operator issued: a
	// row saying it arrived from a non-interactive command, minutes ago, is a
	// row somebody can recognise as not theirs.
	//
	// It can be defeated — a shell can allocate a pty and claim to be a
	// terminal — and it is worth having anyway, for the same reason the
	// record's hash chain is: against something running as you, making the
	// ordinary case visible is the most that is honest, and the ordinary case
	// is the one that actually happens.
	//
	// Empty on every grant sealed before this field existed, which is why the
	// vocabulary has no empty member: unknown and non-interactive are
	// different facts and a display that conflated them would accuse an old
	// grant of something.
	From string `json:"from,omitempty"`
	Note string `json:"note,omitempty"`
	// TTL is the window as the operator typed it ("15m", "1h"), so renew can
	// extend by the same amount rather than guess at one.
	//
	// Empty on every grant sealed before this field existed; renew falls back
	// to Expires.Sub(Issued), which for a grant that has never been renewed is
	// exactly the window it was issued with.
	TTL string `json:"ttl,omitempty"`
	// MaxUses caps how many calls this grant authorizes before it is spent,
	// on top of Expires: every call that reaches the capability's handler,
	// whether or not the handler then succeeds. Zero means unlimited within
	// the TTL — the behavior of every grant issued before this field existed,
	// and the common case today: "for the next 15 minutes" needs no counting.
	MaxUses int `json:"maxUses,omitempty"`
	// Uses counts what has been spent so far. Reserve increments it *before*
	// the call runs, under the lock that authorized it, and hands back a
	// release() that gives the use back only for a call that was refused
	// after the gate and before the handler — a profile that would not
	// resolve or fenced the call out, a credential it could not fill, a
	// forward that would not open, an input the host refused once the profile
	// and the config had filled the rest. A lock gives nothing back because it
	// refuses before the use is reserved, and so does consent, which spends no
	// use. Once the handler has run the use stays spent, an error included: a
	// use used to come back on any failure, which made a use limit mean
	// nothing for the capabilities whose failure is the information
	// (internal/mcp, where the call is made). Incrementing afterwards was the
	// obvious ordering and the wrong one: it left the decision and the spend
	// in different critical sections, so two concurrent calls both read
	// Uses=0 and both ran.
	Uses int `json:"uses,omitempty"`
	// RateMax and RateWindow bound how *often* this grant may be spent:
	// "10 calls an hour" rather than "10 calls ever". Zero and empty mean no
	// rate limit, which is every grant issued before these fields existed.
	//
	// MaxUses answers "how much of this may happen at all" and a rate
	// answers "how fast", and the difference is what a leaked session turns
	// on. A MaxUses budget an agent can spend in one second is a budget that
	// buys the operator nothing: the whole point of a bound here is that a
	// session which has gone wrong degrades into something slow enough to be
	// noticed and stopped, rather than draining at machine speed. They
	// compose — a grant may carry both, and a call needs room under each.
	RateMax    int    `json:"rateMax,omitempty"`
	RateWindow string `json:"rateWindow,omitempty"`
	// Recent is when the uses inside the current window happened, oldest
	// first. Bounded by RateMax: a true rolling window rather than a
	// tumbling one, because a tumbling window lets twice the limit through
	// across a boundary and the storage a rolling one costs is exactly
	// proportional to the limit the operator chose.
	Recent []time.Time `json:"recent,omitempty"`
	// Server is the canonical URL of the machine this grant was issued FOR,
	// set exactly when a remote operator issued it and part of the signed
	// authority. It is what stops a fleet sharing one roster from becoming
	// one trust domain: without it, a signature made for staging would be
	// byte-for-byte valid on prod, and a same-uid agent on either machine
	// could transplant the row. guardcheck.go verifies it against the local
	// guard state's own bound URL, never against anything the row says.
	Server string `json:"server,omitempty"`
	// Sig is the guard's signature over this grant's authority fields —
	// present exactly when the operator passphrase guard was on at issuance,
	// see guardcheck.go for what it covers, what it leaves to the seal, and
	// the all-or-nothing rule loadAll applies to it.
	//
	// omitempty is load-bearing for the seal, exactly as Profile documents:
	// on every grant issued with the guard off the field is the zero string,
	// re-encodes byte-identically, and every existing seal still verifies.
	Sig string `json:"sig,omitempty"`
}

// MaxRate bounds what --rate will accept.
//
// Recent holds one timestamp per use in the window, so the limit is also
// the storage. Past this the control has stopped being a brake anyway: a
// thousand calls an hour is not a session anybody is degrading.
const MaxRate = 1000

// rateRoom answers how many more times this grant may be spent right now,
// and when the next opportunity comes if the answer is none.
//
// limited is false for a grant with no rate at all, which is the common case
// and the one that must stay free: it takes no lock, keeps no timestamps,
// and behaves exactly as it did before this existed.
//
// A window that will not parse means no room and no answer about when. That
// is a hand-edited file, and the fail-closed reading is the only safe one —
// the alternative is that corrupting one string turns a throttled grant into
// an unthrottled one.
// RateRoom is rateRoom for the surfaces that display a grant.
func (g Grant) RateRoom(now time.Time) (room int, next time.Time, limited bool) {
	return g.rateRoom(now)
}

func (g Grant) rateRoom(now time.Time) (room int, next time.Time, limited bool) {
	if g.RateMax == 0 && g.RateWindow == "" {
		return 0, time.Time{}, false
	}
	d, err := format.ParseDuration(g.RateWindow)
	if err != nil || d <= 0 || g.RateMax <= 0 || g.RateMax > MaxRate {
		return 0, time.Time{}, true
	}
	cut := now.Add(-d)
	used, oldest := 0, time.Time{}
	for _, t := range g.Recent {
		if t.After(cut) {
			if used == 0 {
				oldest = t
			}
			used++
		}
	}
	if room = g.RateMax - used; room < 0 {
		room = 0
	}
	if room == 0 && !oldest.IsZero() {
		next = oldest.Add(d)
	}
	return room, next, true
}

// room is how many uses of this grant one call may still take, across both
// budgets, or -1 for "as many as it likes".
//
// A call needs room under every budget the grant carries, so the answer is
// the smaller of them — and a grant carrying neither is not counted at all,
// which is what keeps the unlimited case off the lock.
func (g Grant) room(now time.Time) int {
	left := -1
	if g.MaxUses > 0 {
		if left = g.MaxUses - g.Uses; left < 0 {
			left = 0
		}
	}
	if rr, _, limited := g.rateRoom(now); limited && (left < 0 || rr < left) {
		left = rr
	}
	return left
}

// counted reports whether spending this grant has to be written down, which
// is also whether deciding about it needs the lock.
func (g Grant) counted() bool { return g.MaxUses > 0 || g.RateMax != 0 || g.RateWindow != "" }

// mark records n uses at now, and forgets what has left the window.
//
// The pruning is here rather than on a timer because this and Save, which
// forgets the same for every grant it writes, are the code with a reason to
// look, and it is what keeps Recent bounded by the limit the operator chose
// rather than by how long the grant has existed.
func (g *Grant) mark(now time.Time, n int) {
	if _, _, limited := g.rateRoom(now); !limited {
		return
	}
	for i := 0; i < n; i++ {
		g.Recent = append(g.Recent, now.UTC().Truncate(time.Second))
	}
	g.Recent = g.inWindow(now)
}

// inWindow is Recent less the uses that have left the rate's window at now,
// in a slice of its own, so the caller's file as read is not rewritten under
// it. Recent as it is when the window does not parse: rateRoom reads that as
// no room at all, and forgetting uses would not change it.
func (g Grant) inWindow(now time.Time) []time.Time {
	d, err := format.ParseDuration(g.RateWindow)
	if err != nil || d <= 0 {
		return g.Recent
	}
	cut := now.Add(-d)
	// nil rather than an empty slice when nothing is left: canonical() is
	// json.Marshal over the parsed grants and `"recent":[]` is not the same
	// bytes as an omitted field, so an empty one left behind would change
	// the seal of a grant nothing had happened to.
	var kept []time.Time
	for _, t := range g.Recent {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	return kept
}

// unmark takes back the n most recent timestamps, for a call that failed.
func (g *Grant) unmark(n int) {
	if n >= len(g.Recent) {
		g.Recent = nil
		return
	}
	g.Recent = g.Recent[:len(g.Recent)-n]
}

// Active reports whether the grant still stands at now: its TTL has not
// passed, and — if it names a use limit — it has not been spent.
func (g Grant) Active(now time.Time) bool {
	// MaxTTL is applied here and not only where a grant is issued. Checking it
	// at issue alone means the cap lives in the CLI and the file is trusted to
	// have been written by it — so a grant claiming to expire in 2099 was
	// honoured for seventy years by a rule that reads "a day is already
	// generous". Enforcing it on the way out makes the cap a property of what
	// a grant can *do* rather than of how one is asked for, which is the only
	// version that survives the file being written by something else.
	return now.Before(g.Expires) && now.Before(g.Issued.Add(MaxTTL)) &&
		(g.MaxUses == 0 || g.Uses < g.MaxUses)
}

// Window is the lifetime this grant was issued with, for renew to extend by
// the same amount rather than guess.
//
// TTL when it is recorded; otherwise Expires-Issued, which for a grant that
// has never been renewed is exactly the window it was issued with, and is the
// only answer available for one sealed before TTL existed. Clamped to MaxTTL
// so a hand-edited file cannot turn a renewal into a longer grant than any
// person could have asked for.
func (g Grant) Window() time.Duration {
	if g.TTL != "" {
		if d, err := format.ParseDuration(g.TTL); err == nil && d > 0 {
			return min(d, MaxTTL)
		}
	}
	if d := g.Expires.Sub(g.Issued); d > 0 {
		return min(d, MaxTTL)
	}
	return DefaultTTL
}

// StartingAt is g with its window moved to start at now and its width kept, a
// ceiling's cap included. A builder stamps the window when it runs, and a person
// can take minutes to answer the question or type the passphrase that comes
// after it; a receipt that says "for the next 15m" means from when the grant
// stands. Moved before the grant is signed, so the signature covers the window
// as issued.
func (g Grant) StartingAt(now time.Time) Grant {
	g.Issued, g.Expires = now, now.Add(g.Expires.Sub(g.Issued))
	return g
}

// Caller is who is asking and through what.
//
// The four travel together because they are one decision, and because four
// bare strings in a row at a call site is a transposition that compiles: the
// old signature was already `Reserve(c, values, profile, pin, active)`, and
// most of its callers read `Reserve(c, values, "", "", "")`. Swapping the pin
// and the profile there is a security bug no reviewer can see and no type
// checker can catch. Named fields make the same mistake visible.
//
// Every field can only *subtract* authority — see reachable — which is what
// makes it admissible for the MCP server to fill any of them from its own
// session state rather than from the operator's typing.
type Caller struct {
	// Agent is the name `rta mcp serve --as` was launched under, empty for a
	// server launched without one. Compared exactly against Grant.Agent.
	Agent string
	// Profile is the connection this call names, empty for the operator's
	// base configuration. Compared exactly against Grant.Profile.
	Profile string
	// Pin is profile.ConnStamp of the connection this call will actually be
	// filled from, so a grant issued against a different one for the same
	// *name* stops covering it.
	Pin string
	// Digest is the artifact behind the capability's own plugin right now,
	// empty for a built-in. Compared exactly against Grant.Digest, so a
	// grant stops covering a plugin binary that has been replaced since it
	// was issued.
	Digest string
	// Active is the environment the operator has switched on, empty when they
	// have not switched. While they are working in one place, a grant naming
	// any other profile does not count.
	Active string
}

// covers reports whether this grant authorizes a call of capID on scope, made
// by this caller.
func (g Grant) covers(capID, scope string, by Caller) bool {
	if g.Target != capID && g.Target != Namespace(capID) {
		return false
	}
	// Exact, in both directions, with no g.Agent == "" escape hatch, for the
	// reason Profile's own check below gives: a grant issued before anybody
	// was named authorizes the unnamed server it was issued to, and does not
	// widen to cover an agent added afterwards.
	if g.Agent != by.Agent {
		return false
	}
	// The artifact, exactly, in both directions and with no wildcard. See
	// the field: authority in rta binds to a thing, never to a label a
	// replacement would inherit.
	if g.Digest != by.Digest {
		return false
	}
	// Exact, in both directions, with no g.Profile == "" escape hatch. A grant
	// for "staging" does not authorize a call naming no profile, and a grant
	// naming no profile does not authorize a call on "staging". See the field
	// comment: this is what makes the arrival of Profile safe for every grant
	// already sealed on disk.
	if g.Profile != by.Profile {
		return false
	}
	return ScopeCovers(g.Scope, scope)
}

// ScopeCovers reports whether a grant naming scope covers a call naming
// record: every record when it names none, that record, or one under it when
// it names a folder (coversFolder).
//
// A scoped grant authorizes that record and nothing else — including a call
// that names no record at all, which is by definition wider.
//
// Exported for what has to answer the gate's question without being the
// gate: a role line is a grant not yet issued, and the hint offering a role
// for a parked call has to cover exactly the calls the grants it issues
// would. A second copy of the rule was the hint's, byte-exact, and a line
// on prod/ was never offered for a call on prod/db.
func ScopeCovers(scope, record string) bool {
	return scope == "" || scope == record || coversFolder(scope, record)
}

// IsFolderScope reports whether a scope names a folder rather than a record.
//
// Exported because the surfaces have to say so: a folder grant and an exact
// grant are different widths, and a row reading "on prod/" looks like one
// record with an odd name.
func IsFolderScope(scope string) bool {
	return strings.HasSuffix(scope, "/") && scope != "/"
}

// MaxAgentName bounds a name the operator invents for themselves. Generous
// for anything readable, and short enough that a row in `grant list` stays a
// row.
const MaxAgentName = 64

// CheckAgent refuses an agent name that could be mistaken for another one.
//
// **The charset is the control, and homoglyphs are the reason.** An agent name
// is compared byte-exactly and displayed to a person, which is the exact
// combination that makes lookalikes dangerous: `claude-desktop` with a
// non-breaking hyphen (U+2011) renders identically to the one with an ASCII
// hyphen in every terminal, so an operator reading `grant list` cannot tell a
// grant for their own agent from a grant for something else. Restricting the
// set to characters that cannot collide removes the whole class rather than
// trying to detect it — and costs nothing, because this is a name the operator
// invents and types twice: once where they wire the client up, once here.
//
// Refused at issue *and* at `rta mcp serve --as`, deliberately the same
// function. A server that accepted a name the grant command refuses could
// never be granted anything, and would say so nowhere.
func CheckAgent(name string) *view.Error {
	if name == "" {
		return nil
	}
	if len(name) > MaxAgentName {
		return view.Errorf("grant.agent.long", "an agent name is at most %d characters", MaxAgentName).
			WithHint("it is a label you choose, not a description")
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return view.Errorf("grant.agent.charset",
				"%q is not allowed in an agent name (found %q)", name, string(r)).
				WithHint("letters, digits, - _ and . only — so that two names cannot " +
					"look identical and mean different things")
		}
	}
	return nil
}

// BlankRecord reports whether scope is white space and nothing else: not
// the empty record, which is every record, and not a record padded with
// white space, which names that padded record exactly. Such a record names
// nothing, so no grant is issued on it (CheckScope), no revoke or renew
// takes one as given, and no refusal offers a command granting it.
// strings.TrimSpace's white space, a no-break space included, which is what
// the commands trimmed a record by before they took it as given.
func BlankRecord(scope string) bool {
	return scope != "" && strings.TrimSpace(scope) == ""
}

// CheckScope refuses a scope that cannot mean what it appears to mean.
//
// A grant is issued once and consulted many times, so a scope that reads like
// a boundary and is not one is worth refusing at the moment somebody types it
// rather than discovering later that it authorized more or less than it
// looked like. "/" alone is refused because a grant over everything is what
// omitting the scope already says, and spelling it as a folder hides that.
//
// A record that is only white space is refused here too, and here rather
// than only where a person types one: builtin/grant refuses it on every
// command that takes a record, worded for the argument, but not every
// issuing path reads a record a person typed — an answer given with --ttl
// issues the record the agent's call named, and the operator channel's
// issue verb the one a submitted grant carries. Stored, it was a grant that
// grant revoke and renew could never name, since they take a record as
// given and refuse this one; only a revoke of every record on the target
// took it back.
func CheckScope(scope string) *view.Error {
	if BlankRecord(scope) {
		return view.Errorf("grant.scope.blank", "the record %s is only white space, which names no record",
			textclean.Record(scope)).
			WithHint("a grant names a record by what it says, and this one says nothing — allow such a call " +
				"as it is asked, or grant every record of the target on purpose")
	}
	if scope == "/" {
		return view.Errorf("grant.scope.root", "%q would cover every record", scope).
			WithHint("omit the scope entirely to allow the whole target — a grant that " +
				"wide should look wide")
	}
	if !IsFolderScope(scope) {
		return nil
	}
	// The same reading coversFolder gives a call: a folder holding a
	// segment it would refuse in a call is one no call under it could ever
	// be covered by, which is a grant that never works and never says why.
	if seg := dotSegment(scope); seg != "" {
		return view.Errorf("grant.scope.traversal",
			"%q contains a %q segment, so what it covers depends on who resolves it", scope, seg).
			WithHint("name the folder as it appears in a listing")
	}
	return nil
}

// coversFolder is the one relaxation of byte-exact scope matching: a scope
// ending in "/" is a folder, and covers the records under it.
//
// **It exists because the granularity had no middle.** A kv store is one
// namespace, so an operator could authorize `kv.get` on one key or on every
// secret they own, and nothing between — which is exactly the pressure that
// makes people type the everything-grant "so it stops failing", the same
// pressure just-in-time consent was written against. Most scope
// dimensions in the catalogue are already slash-separated (kv keys, S3 object
// keys, Vault paths, URLs), so the folder is a boundary the operator can
// already see in a listing.
//
// **The trailing slash is not sugar, it is the security rule.** A bare prefix
// match is the classic boundary bug: a grant for "https://api.example.com"
// would cover "https://api.example.com.evil.com/x", and one for "prod" would
// cover "prod-adjacent". Requiring the separator makes the boundary a real
// one, and leaves a scope without it byte-exact — "prod" still means the
// record named exactly "prod" and nothing else.
//
// **A traversal segment is never covered**, which is the other half and the
// one that is easy to miss. `https://api.example.com/v1/../admin` starts with
// `https://api.example.com/v1/` and a server resolves it to `/admin`, so a
// literal prefix would authorize precisely what the operator scoped away
// from. The same is true of any store that canonicalises a path. A call
// naming such a scope can still be authorized — by an exact grant, where the
// operator has typed that whole strange string themselves and no inference is
// being made on their behalf. What it cannot be is swept in by a folder.
//
// **And a traversal is judged as the target reads it, not as it is spelled.**
// Only a literal "." or ".." segment was refused once, and
// `https://api.example.com/v1/%2e%2e/admin` walked through a grant on /v1/:
// Go's client sends an escape as written, and the server — any that follows
// the URL standard, which counts %2e%2e as a dot segment — decodes it and
// serves /admin. dotSegment has the spellings.
//
// Empty segments are deliberately *not* refused: "https://host/a" splits to
// ["https:", "", "host", "a"], so a blanket rule against them would refuse
// every URL.
func coversFolder(prefix, scope string) bool {
	return IsFolderScope(prefix) && strings.HasPrefix(scope, prefix) && dotSegment(scope) == ""
}

// maxDecodeRounds bounds how many times dotSegment decodes a scope. A
// string still decoding to something new after this many is one nobody
// types by accident, and it is answered as a traversal.
const maxDecodeRounds = 8

// dotSegment returns the first segment of scope that a target on the way
// could resolve as "." or "..", or "" when there is none.
//
// What a target does to a path before it resolves one is not rta's to know:
// a scope is a string, and the capability behind it hands it to a web
// server, a proxy in front of one, or a store with rules of its own. So the
// scope is read the ways a common one reads it, and any of them finding a
// climb is enough:
//
//   - percent-decoded, and decoded again for as long as that changes it: a
//     proxy that decodes in front of a server that decodes again is how
//     %252e%252e comes to be "..";
//   - leniently, a "%" that starts no escape kept as it is, since that is
//     what a forgiving decoder does, and "%%32%65" is "%2e" to one and "."
//     after a second round — and %u002e, IIS's spelling of a dot, decoded
//     with the rest;
//   - with an overlong UTF-8 sequence read as the ASCII character it spells
//     in too many bytes, as a lenient decoder reads it: %c0%ae is "." and
//     %c0%af is "/" to one, and "..%c0%af" is how a request climbed out of
//     IIS's web root;
//   - with each character replaced by its compatibility decomposition, as
//     NFKC and NFKD begin, which a store or a framework does to a name
//     before comparing it: a fullwidth full stop, solidus or percent sign,
//     a two-dot leader and their kin become the ASCII they look like, and a
//     hand-kept list of them had already missed two — see foldCompat;
//   - split on "\" as well as "/": the URL standard reads one as the other
//     in an http(s) URL, and a Windows server does too — and on what
//     Windows' best-fit conversion turns into either, see pathSeparator;
//   - cut at ";", "?", "#" and NUL: `..;/admin` is ".." to a server that
//     drops a path parameter, `/v1/..?page=1` resolves before its query,
//     and a C string ends at the NUL;
//   - a segment made only of dots and what a target drops counts as dots:
//     Windows ignores a trailing dot or space, and a "+" is a space to a
//     server that form-decodes its path, so "..+" is ".." to the two in
//     turn; a default-ignorable code point, a joiner, a variation selector
//     or a filler, is dropped by a normaliser folding a name for comparison
//     as NFKC_Casefold and IDNA do; and a byte that is still not UTF-8 is
//     whatever a decoder looser than foldOverlong makes of it.
//
// Each reading feeds the next round, so an escape the decomposition makes
// of a fullwidth "%" is decoded in the round after it.
//
// Wide on purpose, and only ever against an inference: a scope refused here
// is still reachable by an exact grant, where the operator typed the whole
// string and nothing is decided on their behalf. A record a folder fails to
// sweep in costs a prompt; one it sweeps in wrongly is the escape.
func dotSegment(scope string) string {
	for range maxDecodeRounds {
		for _, seg := range strings.FieldsFunc(scope, pathSeparator) {
			if onlyDots(seg) {
				return seg
			}
		}
		decoded := foldCompat(foldOverlong(percentDecode(scope)))
		if decoded == scope {
			return ""
		}
		scope = decoded
	}
	return scope
}

// pathSeparator reports whether r divides a path for a target on the way:
// "/" and "\", and the characters Windows' best-fit conversion turns into
// one of them. A program handed a path in a legacy code page, rather than
// in UTF-16, gets the nearest character the page has, and nothing is
// nearer a division slash than "/": "..¥admin" is "..\admin" to one
// running in Japanese. foldCompat folds none of these, since none of them
// decomposes to a slash.
func pathSeparator(r rune) bool {
	switch r {
	case '/', '\\',
		0x2044, 0x2215, // fraction and division slash: "/" in code page 1252
		0x2216,       // set minus: "\" in code page 1252
		0xA5, 0x20A9: // yen and won sign: "\" in code pages 932 and 949
		return true
	}
	return false
}

// onlyDots reports whether seg, up to where a target would stop reading it,
// is dots and nothing a target keeps besides — see dotSegment.
func onlyDots(seg string) bool {
	if i := strings.IndexFunc(seg, func(r rune) bool {
		return r == ';' || r == '?' || r == '#' || r == 0
	}); i >= 0 {
		seg = seg[:i]
	}
	dots := false
	for _, r := range seg {
		switch {
		// The full stop, and the rune a byte that is not UTF-8 ranges as.
		// A lookalike of a dot is one by the next round, once foldCompat
		// has folded it.
		case r == '.', r == utf8.RuneError:
			dots = true
		case unicode.IsSpace(r), unicode.IsControl(r), r == '+',
			unicode.Is(unicode.Cf, r),
			unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r),
			unicode.Is(unicode.Variation_Selector, r):
		default:
			return false
		}
	}
	return dots
}

// percentDecode decodes every escape in s that is one, %2e and %u002e alike,
// and keeps every other byte as it stands — a forgiving decoder's reading,
// which never fails.
func percentDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			hi, okHi := hexDigit(s[i+1])
			lo, okLo := hexDigit(s[i+2])
			if okHi && okLo {
				// A byte, not a rune: %c0 is the byte an overlong
				// sequence starts with, and writing it as U+00C0 would
				// hide exactly what foldOverlong looks for.
				b.WriteByte(hi<<4 | lo)
				i += 2
				continue
			}
		}
		if s[i] == '%' && i+5 < len(s) && (s[i+1] == 'u' || s[i+1] == 'U') {
			var r rune
			ok := true
			for _, c := range []byte(s[i+2 : i+6]) {
				d, isHex := hexDigit(c)
				ok = ok && isHex
				r = r<<4 | rune(d)
			}
			if ok {
				b.WriteRune(r)
				i += 5
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// foldOverlong replaces every overlong UTF-8 sequence in s — an ASCII
// character written in two to six bytes, which a strict decoder refuses and
// a lenient one decodes — with the character it spells, and keeps every
// other byte as it stands. A sequence of a character above ASCII is left
// alone: it spells no separator and no dot.
func foldOverlong(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if c, n := overlongASCII(s[i:]); n > 0 {
			b.WriteByte(c)
			i += n
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// overlongASCII reads an overlong sequence at the start of s: the ASCII
// character it spells and its length in bytes, or a length of 0 when s does
// not start with one. The lead byte's run of ones is the length, and a
// value below 0x80 in more than one byte is overlong by definition, since
// UTF-8 spells it in one.
func overlongASCII(s string) (byte, int) {
	n := bits.LeadingZeros8(^s[0])
	if n < 2 || n > 6 || len(s) < n {
		return 0, 0
	}
	v := uint32(s[0] & (0xFF >> (n + 1)))
	for i := 1; i < n; i++ {
		if s[i]&0xC0 != 0x80 {
			return 0, 0
		}
		v = v<<6 | uint32(s[i]&0x3F)
	}
	if v >= 0x80 {
		return 0, 0
	}
	return byte(v), n
}

// foldCompat replaces every character in s that has a compatibility
// decomposition with that decomposition, and keeps every other byte as it
// stands, invalid UTF-8 included.
//
// NFKC without its second half: composing afterwards only joins a letter
// and the marks after it into one character, which never makes a dot, a
// slash or an escape, and a character NFKC turns into one of them this
// turns into the same. Not norm.NFKC itself, for the binary's sake: a
// decomposition is read from tables already linked for the CLI's case
// handling (golang.org/x/text/cases, through fang), where running the
// normaliser brings its composition machinery in as well, some thirty-five
// kilobytes for a check that has no use for it.
func foldCompat(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		p := norm.NFKD.PropertiesString(s[i:])
		n := max(p.Size(), 1)
		if d := p.Decomposition(); d != nil {
			b.Write(d)
		} else {
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}

// hexDigit is the value of one hex digit.
func hexDigit(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// Covering returns the first grant in grants that would authorize a call to
// capID on scope, or nil if none does.
//
// It is covers() made visible outside the package, for the one caller that
// legitimately needs to ask the question in the other direction: not "is
// this call allowed" but "after I remove some grants, is this target still
// allowed by what's left". grant.revoke uses it to say so honestly — a row
// naming exactly the target it was asked to revoke can be gone while a
// wider grant still authorizes every call that target would ever make, and
// "No active grant for X" is the wrong thing to print when that is true.
func Covering(grants []Grant, capID, scope string, by Caller) *Grant {
	for i := range grants {
		if grants[i].covers(capID, scope, by) {
			return &grants[i]
		}
	}
	return nil
}

// Namespace is the plugin part of a capability ID: the coarsest thing a grant
// may name.
//
// Delegates to plugin.Namespace rather than deriving it again. Two copies of
// "the part before the first dot" is one too many once internal/profile needs
// the same answer to decide which plugin a profile configures.
func Namespace(capID string) string { return plugin.Namespace(capID) }

// Normalize accepts the forms people type for a target — "kv", "kv.*",
// "kv.get" — and returns the stored one.
func Normalize(target string) string {
	return strings.TrimSuffix(strings.TrimSpace(target), ".*")
}

// Path is where grants are kept.
func Path() string { return filepath.Join(paths.Data(), file) }

// Stamp is one word for the grant file as it is, and another once something was written to it:
// what to look at five times a second instead of reading the grants (internal/mcp). Every
// write is a new file under the old name, so it is told by which file it is as well as by its
// time, which two writes can share.
func Stamp() string {
	info, err := os.Stat(Path())
	if err != nil {
		return "none"
	}
	var id uint64
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		id = st.Ino
	}
	return fmt.Sprintf("%d.%d.%d", id, info.ModTime().UnixNano(), info.Size())
}

// Ceiling is the team's policy in force right now.
//
// **Read on every call rather than cached, and that was measured rather than
// assumed**: the walk costs 7.7µs from a directory six deep, against a Load
// that already reads and HMAC-verifies the grant file on the same path. A
// cache would have bought that back and cost two things worth more — test
// isolation, and the surprise of an operator editing a policy while a running
// server ignores it.
//
// Re-reading is also the better behaviour *because* a ceiling only subtracts:
// a team can tighten one and every running server picks it up on its next
// call, with no restart, and with no way for the change to widen anything.
func Ceiling() (policy.Ceiling, *view.Error) { return policy.Load() }

// CheckCeiling refuses a grant the team's policy does not allow, in words
// that name both the rule and the file.
//
// **A ceiling that applies has to say so out loud.** A silent clamp — issuing
// the 2h grant the operator asked for and quietly storing 15m — teaches them
// to distrust the number they typed, and a grant that vanishes with no
// explanation sends them to debug the agent instead of the policy.
func CheckCeiling(target, scope, profile string) *view.Error {
	c, verr := Ceiling()
	if verr != nil {
		return verr
	}
	why := c.Forbids(target, scope, profile)
	if why == "" {
		return nil
	}
	return view.Errorf("grant.policy.refused", "%s — %s", why, c.Where()).WithHint(CeilingHint)
}

// CeilingHint is what a refusal by the team's ceiling tells its reader to do,
// for the callers that word the refusal themselves — an issue that skips what
// the ceiling forbids and refuses only when nothing is left.
const CeilingHint = "this is a ceiling, and a ceiling only ever narrows: edit that " +
	"file, or ask whoever shares it"

// ClampTTL brings a requested window under the team's ceiling, and reports
// whether it had to. Returning the fact rather than only the value is the
// same rule CheckCeiling states: the caller has a sentence to write.
func ClampTTL(d time.Duration) (time.Duration, bool, string) {
	c, verr := Ceiling()
	if verr != nil || c.MaxTTL <= 0 || d <= c.MaxTTL {
		return d, false, ""
	}
	return c.MaxTTL, true, c.Where()
}

// Suppressed counts the stored grants that would be standing if the team's
// ceiling did not forbid them.
//
// **A ceiling that applies has to say so out loud**, and this is the half
// that is easy to leave out: `grant list` on a machine whose policy has just
// tightened reads "no active grants", which is true of what may happen and
// deeply misleading about what is on disk. An operator reading that goes to
// look for a grant they are sure they issued.
//
// Expired and spent grants are not counted — those are gone on their own
// terms, and reporting them here would make the ceiling look responsible for
// the ordinary passage of time.
func Suppressed() int { return suppressed(func(Grant) bool { return true }) }

// SuppressedFor is Suppressed over the grants naming agent: the count a
// server's operator channel answers beside a listing of its own agent's
// grants, which is all that listing shows.
func SuppressedFor(agent string) int {
	return suppressed(func(g Grant) bool { return g.Agent == agent })
}

func suppressed(counted func(Grant) bool) int {
	ceiling, verr := Ceiling()
	if verr != nil || ceiling.Empty() {
		return 0
	}
	all, verr := loadAll()
	if verr != nil {
		return 0
	}
	now := time.Now()
	n := 0
	for _, g := range all {
		if !g.Active(now) || !counted(g) {
			continue
		}
		if ceiling.Forbids(g.Target, g.Scope, g.Profile) != "" ||
			(ceiling.MaxTTL > 0 && !now.Before(g.Issued.Add(ceiling.MaxTTL))) {
			n++
		}
	}
	return n
}

// ceilingActive reports whether g may still authorize anything: not
// expired, not fully spent, and not forbidden by ceiling. This is the one
// place that decides it — Load, and Reserve's reachableNow below, both
// call this rather than each keeping their own copy of the rule.
func ceilingActive(g Grant, ceiling policy.Ceiling, now time.Time) bool {
	if !g.Active(now) {
		return false
	}
	if ceiling.Empty() {
		return true
	}
	if ceiling.Forbids(g.Target, g.Scope, g.Profile) != "" {
		return false
	}
	if ceiling.MaxTTL > 0 && !now.Before(g.Issued.Add(ceiling.MaxTTL)) {
		return false
	}
	return true
}

// Load returns the grants that are still active; expired and fully-spent ones
// are dropped on read, so nothing has to sweep them.
func Load() ([]Grant, *view.Error) {
	all, verr := loadAll()
	if verr != nil {
		return nil, verr
	}
	// The team's ceiling is applied here, on the way *out*, for exactly the
	// reason Active() gives for MaxTTL in ceilingActive: checking it only
	// where a grant is issued leaves the cap in the CLI and trusts the file to
	// have been written by it. Applied here it is a property of what a grant
	// can do, which is the version that survives a policy tightening after the
	// grant was issued — and the grant is not deleted, so relaxing the policy
	// brings it back rather than having thrown it away.
	//
	// loadAll deliberately does not do this: the refund path has to find a
	// grant in order to give a use back to it, and a use spent under yesterday's
	// policy must still be refundable under today's. Reserve's locked write
	// path has the same requirement for the same reason — see reachableNow.
	ceiling, verr := Ceiling()
	if verr != nil {
		return nil, verr
	}
	now := time.Now()
	active := make([]Grant, 0, len(all))
	for _, g := range all {
		if ceilingActive(g, ceiling, now) {
			active = append(active, g)
		}
	}
	sort.Slice(active, func(i, j int) bool { return active[i].Expires.Before(active[j].Expires) })
	return active, nil
}

// loadAll returns every stored grant, including the ones Load hides.
//
// A grant spent to its last use stops being Active, so Load can no longer see
// it — which is right for every caller that asks "what is allowed" and wrong
// for the one that has to give a use back after a failed call. Refunding
// needs the record Load has already filtered away.
func loadAll() ([]Grant, *view.Error) {
	data, err := atomicfile.ReadCapped(Path(), maxGrantFile)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, view.Errorf("core.grant.unreadable", "reading %s: %v", Path(), err)
	}
	if legacy(data) {
		// A grant file from before the seal. Every grant in it is dropped and
		// nothing is refused — see seal.go for why that is neither honouring
		// it nor erroring on it.
		return nil, nil
	}
	var doc sealed
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, view.Errorf("core.grant.corrupt", "parsing %s: %v", Path(), err).
			WithHint("delete the file to clear every grant")
	}
	key, verr := sealKey(false)
	if verr != nil {
		return nil, verr
	}
	// Refused loudly rather than treated as no grants. Falling back to empty
	// would be safe for authorization and wrong for the operator: a tampered
	// file would look exactly like "you have not issued any", so the one
	// moment worth noticing would present as the ordinary case.
	canon, err := canonical(doc.Grants)
	if err != nil {
		return nil, view.Errorf("core.grant.corrupt", "re-encoding %s: %v", Path(), err)
	}
	if !seal.Equal(doc.Seal, sealOf(key, canon)) {
		// Nothing is honoured either way; only the sentence differs. A file
		// carrying fields this build never declared fails the seal because
		// canonical() re-encodes what it parsed and drops them — which is what
		// an ordinary downgrade looks like from here, and accusing the
		// operator's own newer rta of forgery while telling them to delete
		// every grant is the wrong reading of it. See unknown().
		if extra := unknown(data); len(extra) > 0 {
			return nil, view.Errorf("core.grant.unknownfields",
				"%s carries grant fields this rta does not know (%s), so its seal cannot be "+
					"checked — it was written by a newer rta, or it has been modified",
				Path(), strings.Join(extra, ", ")).
				WithHint("no grant is honoured either way; upgrade rta to read it, or `rm " +
					Path() + "` to clear every grant and re-issue what you still need")
		}
		return nil, view.Errorf("core.grant.forged",
			"%s does not match its seal — it was written by something other than rta", Path()).
			WithHint("no grant is honoured until this is resolved; `rm " + Path() +
				"` clears every grant, and any that were legitimate can be re-issued")
	}
	// After the seal, so the guard's verdict is about rows the seal already
	// vouched for — the seal keeps the last word on authorship, and a guard
	// statement about bytes the seal disowns would be a statement about
	// nothing. Same all-or-nothing stance, see guardcheck.go.
	if verr := guardChecked(doc.Grants); verr != nil {
		return nil, verr
	}
	return doc.Grants, nil
}

// Save replaces the grant file.
//
// Written atomically (temp file, then rename over the target): the grant lock
// only ever serializes the writers, and a reader — Load, called from Reserve's
// unlocked fast path on every gated MCP call — can still land mid-write
// against a plain os.WriteFile, which truncates before it writes.
// A reader that races a torn file sees valid JSON either way: the old
// complete grants, or the new ones, never a half-written one.
//
// A grant whose time has passed is not written back. Nothing reads one again —
// Load hides it, renew and refund skip it — so keeping it only grew the file,
// and the file has a ceiling: loadAll refuses anything over maxGrantFile, and
// refuses it on every gated call, not just on the one that grew it. Before
// this, a store that took many short grants over many weeks was written past
// that ceiling by an issue that succeeded, and then no call was honoured until
// somebody found out why and removed the file. A spent grant stays until it
// expires: the call that spent its last use may still be in flight, and refund
// needs the row.
//
// Nor is a use that has left its rate's window. mark forgets those only for
// the grant a call spends, so a rate-limited grant nobody called again kept
// its last window's uses until it expired, up to a day: counted by nothing,
// since rateRoom reads only the window, and written back by every other
// grant's spend, where they filled the file for every counted call while
// core.grant.full said the history empties as calls leave their windows.
// Recent is the seal's to vouch for and not the guard's (guardcheck.go), so
// it is rewritten here as freely as mark rewrites it on every call.
//
// What cannot be made to fit is refused here, where a person is standing, and
// not discovered on the next call: a file that is written is a file that reads.
func Save(grants []Grant) *view.Error {
	dir, err := paths.EnsureData()
	if err != nil {
		return view.Errorf("core.grant.write", "creating %s: %v", dir, err)
	}
	now := time.Now()
	grants = withoutExpired(grants, now)
	for i := range grants {
		grants[i].Recent = grants[i].inWindow(now)
	}
	canon, err := canonical(grants)
	if err != nil {
		return view.Errorf("core.grant.write", "encoding grants: %v", err)
	}
	key, verr := sealKey(true)
	if verr != nil {
		return verr
	}
	// Not indented. The pace history is one timestamp per call still inside
	// a rate's window, up to MaxRate a grant, and four levels deep each one
	// cost 32 bytes, most of them spaces: about 8,000 across every
	// rate-limited grant filled the file, nine grants at a thousand calls a
	// day, and from then on every counted call was refused, the call being
	// what could not be written down. The seal is over canonical(), the
	// grants and not these bytes, so how the file is laid out is free to
	// change, and a file written either way reads either way.
	mac := sealOf(key, canon)
	data, err := json.Marshal(sealed{Seal: mac, Grants: grants})
	if err != nil {
		return view.Errorf("core.grant.write", "encoding grants: %v", err)
	}
	if len(data) > maxGrantFile {
		if verr := paceFull(grants, mac, len(data)); verr != nil {
			return verr
		}
		return view.Errorf("core.grant.full",
			"%d grants stand, and %s would be %d KiB with them, more than the %d KiB rta reads back",
			len(grants), Path(), (len(data)+1023)>>10, maxGrantFile>>10).
			WithHint("`rta grant list` shows what stands and `rta grant revoke` takes some back; " +
				"the grants in the file are unchanged")
	}
	// 0600 enforced, not requested: this file is what an agent's authority
	// is read from, so it must not become readable — or writable — because
	// of a permissive umask.
	if err := atomicfile.Write(Path(), data, 0o600); err != nil {
		return view.Errorf("core.grant.write", "writing %s: %v", Path(), err)
	}
	return nil
}

// paceFull is core.grant.full for a file the pace history fills: the grants
// would fit without it, and the timestamps of the calls still inside their
// rates' windows are what does not. nil when that is not so, and the plain
// refusal stands. mac is the seal the file would carry and size its length.
//
// Said apart because the plain refusal's advice is wrong here. It counts the
// grants and says to revoke some, to an operator holding a handful whose
// calls are what grew the file — and the call that met it was refused for
// want of room to write it down. What helps is a rate with fewer calls or a
// shorter window, and time, as the calls leave their windows.
func paceFull(grants []Grant, mac string, size int) *view.Error {
	paced, stamps, longest, window := 0, 0, time.Duration(0), ""
	bare := slices.Clone(grants)
	for i, g := range grants {
		if len(g.Recent) == 0 {
			continue
		}
		paced++
		stamps += len(g.Recent)
		if d, err := format.ParseDuration(g.RateWindow); err == nil && d > longest {
			longest, window = d, g.RateWindow
		}
		bare[i].Recent = nil
	}
	if paced == 0 {
		return nil
	}
	without, err := json.Marshal(sealed{Seal: mac, Grants: bare})
	if fits := err == nil && len(without) <= maxGrantFile; !fits {
		return nil
	}
	return view.Errorf("core.grant.full",
		"%s would be %d KiB, more than the %d KiB rta reads back, and %d KiB of it is the pace history of %s: "+
			"%d timestamps, one for each call still inside its rate's window",
		Path(), (size+1023)>>10, maxGrantFile>>10, (size-len(without)+1023)>>10,
		format.Count(paced, "rate-limited grant", "rate-limited grants"), stamps).
		WithHint("the history empties as calls leave their windows, the longest here " + window +
			"; issue a grant again with fewer calls or a shorter window in --rate, and it keeps less of it; " +
			"the grants in the file are unchanged")
}

// withoutExpired is grants less the ones whose time has passed, by the same
// two clocks Active reads — the deadline and MaxTTL from issue — and not by
// its use count.
func withoutExpired(grants []Grant, now time.Time) []Grant {
	kept := make([]Grant, 0, len(grants))
	for _, g := range grants {
		if now.Before(g.Expires) && now.Before(g.Issued.Add(MaxTTL)) {
			kept = append(kept, g)
		}
	}
	return kept
}

// Issue stores g, replacing any grant it is equivalent to.
//
// write=false previews: the file is still read, and an unreadable one is
// still reported, so a preview cannot promise a grant that would have
// failed.
//
// One grant per target+scope+profile: re-allowing extends the deadline
// rather than stacking two grants whose earlier expiry means nothing.
// Profile is part of the key, and leaving it out would make this
// destructive — `grant allow pg --profile b` would delete the grant for
// profile a while reporting only that b had been allowed, silently
// revoking access nobody asked to revoke. The key has to be exactly what
// covers() distinguishes, or "replace the equivalent grant" replaces one
// that is not equivalent.
//
// Here rather than in builtin/grant because a second caller arrived —
// answering a parked request with --ttl issues exactly the grant the
// operator would have typed — and two implementations of "what counts as
// the same grant" is how the two come to disagree.
func Issue(g Grant, write bool) *view.Error {
	_, verr := IssueReplacing(g, write)
	return verr
}

// IssueReplacing is Issue, handing back the standing grant the new one
// replaced — same target, record, connection and agent — so the caller can
// say so. A hand-issued grant with an hour left that a role line re-files
// under the role's twelve is a widening the operator did not type, and
// the one place to see it is the receipt. Captured inside the locked
// callback: a row found by a Load beforehand is advisory, because an
// issue or a revoke can land between the two reads.
func IssueReplacing(g Grant, write bool) (*Grant, *view.Error) {
	return issueBy(Mutate, g, write)
}

// issueBy is IssueReplacing by the round trip it is given: Mutate, or that of a lock already held.
func issueBy(mutate func(func([]Grant) ([]Grant, bool)) *view.Error, g Grant, write bool) (*Grant, *view.Error) {
	// Refused where somebody is standing and can fix it. Load already stops a
	// forbidden grant authorizing anything, so this is not the enforcement —
	// it is the difference between a grant that never works and never says
	// why, and a refusal naming the rule and the file it came from.
	if verr := CheckCeiling(g.Target, g.Scope, g.Profile); verr != nil {
		return nil, verr
	}
	// The scope, for the same reason, and here because not every issuing
	// path reads a scope a person typed: answering a parked call with --ttl
	// issues the record the agent named, and it never passed through
	// CheckScope. A folder no call under it could be covered by is a row
	// that never works and never says why.
	if verr := CheckScope(g.Scope); verr != nil {
		return nil, verr
	}
	// Only when something will be written: a preview mints nothing, so it
	// must not demand the passphrase a real issuance would — the dry run is
	// how the TUI and --dry-run describe the grant before anyone commits.
	// Checked *inside* the locked callback rather than out here, so a guard
	// transition cannot interleave: a `guard on` landing between an outside
	// check and the write would persist an unsigned row the next read then
	// refuses as forgery — a false alarm this ordering is cheaper than.
	var guardErr *view.Error
	var replaced *Grant
	now := time.Now()
	verr := mutate(func(stored []Grant) ([]Grant, bool) {
		if write {
			if verr := guardIssuable(g); verr != nil {
				guardErr = verr
				return stored, false
			}
		}
		kept := stored[:0]
		for _, existing := range stored {
			// Agent is part of the key for the reason stated above: it is one
			// of the things covers() distinguishes, so two grants that differ
			// only by who may spend them are two decisions. Leaving it out
			// would make `grant allow kv.get --agent ci` silently revoke the
			// grant the operator's desktop agent was already holding — the
			// exact failure this rule was written after.
			if existing.Target != g.Target || existing.Scope != g.Scope ||
				existing.Profile != g.Profile || existing.Agent != g.Agent {
				kept = append(kept, existing)
				continue
			}
			// Only a row that still authorizes something is a replacement
			// worth a word; an expired one dropping out is housekeeping.
			if existing.Active(now) {
				old := existing
				replaced = &old
			}
		}
		return append(kept, g), write
	})
	if guardErr != nil {
		return nil, guardErr
	}
	if verr != nil {
		return nil, verr
	}
	return replaced, nil
}

// Mutate rewrites the grant file under the lock: it hands f every stored
// grant and saves what f gives back, unless f declines.
//
// It exists because grant.allow and grant.revoke did the same Load-mutate-Save
// round trip with no lock at all, on the file that decides what an AI agent may
// do. A revoke landing inside Reserve's post-lock Load..Save was read, filtered
// and written by the revoker, then written back by Reserve from the snapshot it
// had taken a moment earlier — so `rta grant revoke kv.get` said "revoked 1
// grant(s)" and the grant was in the file again a millisecond later, still
// authorizing calls, still listed by `grant list`. The window is small and
// needs a --max-uses grant to exist at all, which is not a reason to keep it.
// The lock lives here rather than around each caller's round trip so the
// discipline is a property of the package: a capability that edits grants
// tomorrow cannot forget it, because there is no other way to write the file.
//
// f sees loadAll's answer, not Load's. A grant spent to its last use is no
// longer Active, so Load hides it — and a writer that round-trips through Load
// deletes every row it was not shown, merely by saving. That row is exactly the
// one refund reaches for when a call is refused after the gate, so the use would
// never come back and a one-time grant that never reached the capability would
// stay spent.
// Deciding over the whole file also means f drops a dead row because it meant
// to, not because of what it happened to be handed.
//
// Returning false stores nothing, which is how --dry-run and "there was nothing
// to revoke" get their answer: what the person is told is decided under the
// same lock as the write it declines, so the message and the file cannot
// disagree.
func Mutate(f func([]Grant) ([]Grant, bool)) *view.Error {
	unlock, verr := acquireLock()
	if verr != nil {
		return verr
	}
	defer unlock()
	return rewrite(f)
}

// rewrite is Mutate with the lock held.
func rewrite(f func([]Grant) ([]Grant, bool)) *view.Error {
	stored, verr := loadAll()
	if verr != nil {
		return verr
	}
	next, save := f(stored)
	if !save {
		return nil
	}
	return Save(next)
}

// Held is the lock of the grants, kept over several that are issued together.
//
// Each waits for the lock by itself otherwise, and whoever holds something meanwhile that others
// need holds it for as long as all of those waits: `agent approve --role` kept the queue of the
// calls that wait for an answer (consent.Held). Under this the wait comes once and before the
// first grant, so that grants which stay in use are a refusal with nothing issued.
//
// Still one grant and one write at a time, each on what the file holds by then. For the writes
// alone: every counted call waits for the same lock, so nobody is asked anything under it. Nor is
// anything else waited for under it, the queue included, for more than a moment: a call or a
// revoke that waits longer than lockTimeout is refused, and a use that a failed call gives back
// is lost (refund).
type Held struct{ release func() }

// Hold waits for the grants as every write of them does, and refuses where they stay in use.
func Hold() (*Held, *view.Error) {
	release, verr := acquireLock()
	if verr != nil {
		if verr.Hint == "" {
			verr = verr.WithHint("nothing was issued, so it can be run again as it was")
		}
		return nil, verr
	}
	return &Held{release: release}, nil
}

// Release lets the grants go. It does nothing the second time, nor on none.
func (h *Held) Release() {
	if h != nil && h.release != nil {
		h.release()
		h.release = nil
	}
}

// Issue is IssueReplacing under the lock h holds, or under one of its own where it holds none.
func (h *Held) Issue(g Grant) (*Grant, *view.Error) {
	if h == nil || h.release == nil {
		return IssueReplacing(g, true)
	}
	return issueBy(rewrite, g, true)
}

// ClearFor empties the grant file and then runs transition — a change of
// the guard — under the one grant lock, and puts the grants back if the
// transition fails.
//
// Every row is signed, or not, for the guard that stood when it was written,
// so the guard cannot change over rows it did not write: enabling over
// unsigned ones reads as forgery, disabling under signed ones as an orphaned
// file. Clearing and changing the guard used to be two writes under two
// locks, and a `grant allow` landing between them was checked against the
// guard that was about to go — passed, wrote its row, and the next read
// refused the whole file with every grant-gated call behind it. Issuance
// checks the guard inside its own locked write (guardIssuable), so holding
// that lock across both steps is what closes the window.
//
// Clear first, change second, for the crash: dying between the two leaves an
// empty file under the old guard, which reads fine and which a retry
// finishes. The other order leaves the new guard over the old rows, which is
// the alarm above raised by the recovery. The writes happen in that order for
// unlocked readers too, the fast path of every gated call: old rows, then
// none, then the new guard over none. A single unlocked read can still
// straddle the change, because loadAll reads the rows and then asks the guard
// about them separately (guardChecked): it pairs the old rows with the new
// guard and is refused, as forged or orphaned, and the next read is not. It
// fails closed, as every refusal here does: no row is ever honoured under a
// guard that did not write it.
//
// And back if the transition fails, because what it checks — a roster small
// enough to read back, a passphrase, a state file nobody else wrote — is
// checked when it writes, after the clear, and a refusal must not have taken
// every grant on its way out. Restoring under the same lock puts back exactly
// the rows read, beside the guard they were written for, which is still the
// one standing.
func ClearFor(transition func() *view.Error) *view.Error {
	unlock, verr := acquireLock()
	if verr != nil {
		return verr
	}
	defer unlock()
	stored, verr := loadAll()
	if verr != nil {
		return verr
	}
	if verr := Save(nil); verr != nil {
		return verr
	}
	terr := transition()
	if terr == nil {
		return nil
	}
	if verr := Save(stored); verr != nil {
		return view.Errorf(terr.Code, "%s — and the %s it cleared could not be put back: %s",
			terr.Message, format.Count(len(stored), "grant", "grants"), verr.Message).
			WithHint(terr.Hint)
	}
	return terr
}

// Required reports whether a capability needs a grant before an agent may
// call it, given the profile the call names.
//
// **Reads are free and everything else costs a grant.** That is the whole
// authorisation model, and it used to be two: a `--allow-write` /
// `--allow-destructive` allowlist decided once at startup for every call a
// server would ever make, and a grant decided per record and per quarter
// hour. Two vocabularies competing to answer one question is what made the
// quickstart's own grant do nothing — `rta grant allow kv.get db-password`
// issued a perfectly good row for a capability the server had never exposed,
// and the agent was told the tool did not exist. Whichever gate an operator
// had learned, the other one was the one refusing them.
//
// Collapsing them is strictly stronger rather than a relaxation, which is
// the part worth stating plainly. A write used to be reachable for a whole
// server's lifetime on the strength of one flag typed into a client's config
// file months ago, with nothing per call and no expiry; now it costs a grant
// a person issued, which the guard can price, the team ceiling can cap, the
// record shows being spent, and the clock takes back. What is lost is the
// standing allowlist, and a standing allowlist is precisely what consent
// should not be.
//
// NeedsGrant still exists for the case the safety class understates: kv.get
// is a read by the letter of the model and a leak in practice.
//
// **Naming a profile is itself enough**, and that clause is the whole of the
// profiles feature. plugins/pg declares no NeedsGrant and all six of its
// capabilities are Safety: Read — honestly, since pg.query runs inside a READ
// ONLY transaction — so without it a profile-aware covers() would do nothing
// for pg at all, and "read the database the operator configured" would
// quietly become "read any database the operator has configured".
//
// The alternative was marking pg's capabilities NeedsGrant, which is wrong in
// the other direction: it would gate `rta pg status` against the operator's
// own localhost, where nobody consented to anything because nothing left the
// machine. The requirement belongs to the connection, not to the capability —
// so the zero-config path stays exactly as frictionless as it is today, and
// consent is required at precisely the moment a call reaches somewhere else.
//
// **A grant naming a plugin covers every capability in it, destructive ones
// included**, and that is deliberate rather than an oversight of the
// collapse. `--allow-destructive` refused a wildcard because it was a
// permanent, per-server switch with no deadline and nothing in the record
// when it was spent; `rta grant allow kv --ttl 15m` is a different object —
// a person typed it, it names a deadline, every call against it is a line in
// the record, and the guard can price it. The alternative would be a grant
// that `grant list` shows and the gate silently ignores for one class of
// capability, which is exactly the "granted but still refused" dead end this
// change exists to remove. An operator who wants less names the capability.
func Required(c plugin.Capability, profile string) bool {
	return profile != "" || c.NeedsGrant || c.Safety != plugin.Read
}

// Scopes is the records a call names, as a grant would have to name them.
//
// Exported for the consent prompt: the operator is being asked
// about one call, and "which record" is the whole of what distinguishes
// `kv.get db-password` from `kv.get` — the same question a grant answers,
// so it has to be the same answer, from the same code.
func Scopes(c plugin.Capability, values map[string]any) []string { return scopes(c, values) }

// scopes reads the records a call names, from the input the capability
// declared as its scope. A capability with no scope, or a call that names no
// record, yields one empty scope: the call is about the capability itself.
//
// Deduplicated, not just collected: a record named twice in one call (a
// StringSlice-typed scope repeating a value, by mistake or on purpose) used
// to make spend() walk that scope twice in the same call, incrementing
// MaxUses' Uses counter once per occurrence rather than once per record —
// letting a --max-uses 1 grant authorize itself twice within a single call
// that named the same key two ways. Found by review and
// reproduced directly against Reserve.
func scopes(c plugin.Capability, values map[string]any) []string {
	own, also := records(c, values)
	return append(own, also...)
}

// records is scopes in its two parts: the records the call acts on, read
// from Scope, and the further ones ScopeAlso names — where a rename moves its
// key to. Every one of them needs cover (plugin.Capability.ScopeAlso says
// why); allocate spends differently on the second part, and needs to know
// where it starts. A call naming none of Scope's records is about the
// capability itself whatever else it names, so it keeps the empty scope only
// an unscoped grant covers.
//
// **A record is judged as the handler will be handed it, byte for byte.**
// Each one was trimmed of white space here once, while the handler got the
// value as sent, so an exact grant on a record covered the same name with a
// space before it or a no-break space after it: another key to a store, and
// to http.get another path on the host, one the operator never named. A
// padded name is a record of its own, which an exact grant covers only when
// it names it padded, as the answer to a consent prompt for it does. Trimming
// the value on its way to the handler instead would have rewritten what the
// caller asked for, and a key or an object name may carry a space in earnest.
func records(c plugin.Capability, values map[string]any) (own, also []string) {
	if c.Scope == "" {
		return []string{""}, nil
	}
	seen := map[string]bool{}
	read := func(input string) []string {
		var out []string
		add := func(s string) {
			if s != "" && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
		switch v := values[input].(type) {
		case string:
			add(v)
		case []string:
			for _, s := range v {
				add(s)
			}
		case []any:
			for _, raw := range v {
				if s, ok := raw.(string); ok {
					add(s)
				}
			}
		case nil:
		default:
			add(numericScope(v))
		}
		return out
	}
	own = read(c.Scope)
	for _, input := range c.ScopeAlso {
		also = append(also, read(input)...)
	}
	if len(own) == 0 {
		own = []string{""}
	}
	return own, also
}

// numericScope renders a non-string scope value (an Int-typed Scope field,
// e.g. note.rm's id) the way an operator would type it, not the way Go's
// %v verb does — fmt.Sprint(float64(1000000)) is "1e+06", which a grant
// issued for the operator-typed string "1000000" (rta grant allow note.rm
// 1000000) would never match. The bridge hands Reserve resolved values, in
// which an Int field already holds an int, but a map a caller builds itself
// can still carry a JSON number as float64, and this is the one place that
// turns a value into the string a grant compares — so it normalises here
// rather than trust every caller to have. A whole-number float is printed
// as a plain integer; anything with a fractional part falls back to %v,
// since no Field.Type this package scopes against is ever a genuine Float.
// Found by review, which demonstrated the mismatch
// directly rather than only asserting it existed.
func numericScope(v any) string {
	if f, ok := v.(float64); ok && f == math.Trunc(f) {
		return strconv.FormatInt(int64(f), 10)
	}
	return fmt.Sprint(v)
}

// allocate walks the scopes a call names and, for each, greedily picks the
// first grant that covers it and can still afford one more use in this same
// call — a grant already spoken for elsewhere in the call, right up to its
// MaxUses, no longer counts as covering a further scope, so allocation falls
// through to the next grant that does cover it. It returns, per grant index
// touched, how many additional uses this call would spend, and the scopes
// nothing with budget left covers.
//
// checkAgainst and spend used to walk scopes independently — checkAgainst
// asking only "does anything cover this", spend incrementing whatever it
// found with no memory of what earlier scopes in the same call had already
// claimed. A single MaxUses:1 grant with no Scope (or a Scope wide enough to
// cover several records) covered every scope a multi-record call like
// `kv.env key=[a,b,c]` named, so checkAgainst approved the whole call and
// spend then walked the same grant three times in the one Save it made — a
// grant issued to reveal one secret once revealing three, with the budget it
// was capped at blown past in a call that never touched the lock twice.
// Sharing one walk and one tally is what keeps the authorization decision
// and the spend decision looking at the same arithmetic.
func allocate(c plugin.Capability, values map[string]any, grants []Grant, by Caller) (tally map[int]int, covering []int, missing []string, throttled *Grant) {
	tally = map[int]int{}
	seen := map[int]bool{}
	now := time.Now()
	// Whether every scope this call could not get covers *has* a grant that
	// merely ran out of pace, versus at least one scope nothing covers at
	// all. Only the first case is something waiting can fix — see below.
	allThrottled := true
	own, also := records(c, values)
	for n, scope := range append(own, also...) {
		covered, scopeThrottled := false, false
		// A record ScopeAlso names is where the call's own record goes, not
		// a second act: a grant this call already spends on, and which
		// covers it too, covers it at no further use. Spending again made a
		// `kv.rename prod/ --max-uses 1` grant refuse every rename inside
		// prod/, both ends of it being under the one folder. When no grant
		// the call already spends on covers it, it is spent on like any
		// record: a grant naming only the destination is one the call leans
		// on as much as the one naming the source.
		if n >= len(own) && slices.ContainsFunc(covering, func(i int) bool {
			return grants[i].covers(c.ID, scope, by)
		}) {
			continue
		}
		for i, g := range grants {
			if !g.covers(c.ID, scope, by) {
				continue
			}
			if room := g.room(now); room >= 0 && tally[i] >= room {
				// This grant's budget is spoken for — by an earlier scope of
				// this same call, or by the window it is inside. Try another,
				// and remember the first one that was merely *out of pace*:
				// a call refused because a rate limit is full is a different
				// answer to the operator than one refused because nobody
				// allowed it, and it is the only one that can say when to
				// come back.
				scopeThrottled = true
				if throttled == nil {
					if _, _, limited := g.rateRoom(now); limited {
						g := g
						throttled = &g
					}
				}
				continue
			}
			if g.counted() {
				tally[i]++
			}
			// Named whether or not it is counted: an unlimited grant covers a
			// call as much as a metered one does, and the record wants its
			// role either way.
			if !seen[i] {
				seen[i] = true
				covering = append(covering, i)
			}
			covered = true
			break
		}
		if !covered {
			missing = append(missing, scope)
			// A scope with no covering grant at all is not something a wait
			// fixes, whatever some OTHER scope in this same call found. One
			// such scope is enough to make "try again later" the wrong
			// answer for the whole refusal — see checkAgainst.
			if !scopeThrottled {
				allThrottled = false
			}
		}
	}
	if len(missing) == 0 || !allThrottled {
		throttled = nil
	}
	return tally, covering, missing, throttled
}

// checkAgainst answers "is this call authorized" against a set of grants
// already in hand, so that the authorization decision can be made under the
// same lock that spends the use.
//
// Every record a call names needs its own cover — `kv env a b c` with a grant
// for `a` is two thirds of a leak, not a partial success.
//
// **Unexported, and it stays that way.** There used to be a Check() wrapping
// this that did its own Load, and it was the package's second gate: it applied
// the pin filter but not the active bound, so the two exported entry points
// answered differently about the same call. Nothing called it — the bridge has
// always called Reserve — but its own doc comment claimed it was "the whole
// enforcement", which is the sentence that would have sent the next caller to
// the weaker of the two. A gate reachable only through the function that
// spends the use cannot drift from it.
func checkAgainst(c plugin.Capability, values map[string]any, grants []Grant, by Caller) *view.Error {
	_, _, missing, throttled := allocate(c, values, grants, by)
	if len(missing) == 0 {
		return nil
	}
	// A grant that covers this call and is merely out of pace gets its own
	// answer, and the difference matters twice over. To the operator,
	// because "no active grant" sends them to `grant allow` for a grant they
	// already issued. And to the agent, because this is the one refusal that
	// can say *when to come back* — a model told to wait twelve minutes
	// waits, where one told it has no permission retries, and a retry loop
	// against a rate limit is the same flood the consent queue is capped
	// against.
	//
	// It is deliberately not a consent question either: consent asks only on
	// core.grant.required, so an agent cannot spend its way past a budget the
	// operator set by making them answer the same prompt ten more times.
	if throttled != nil {
		return refuseThrottled(c, *throttled)
	}
	// The hint has to name the profile, because a grant that does not name it
	// authorizes nothing: covers() matches the profile exactly, so
	// `rta grant allow pg.status --ttl 15m` issued for a call on "prod"
	// produces a row that looks right in `grant list` and refuses every call it
	// was issued for. A refusal that hands somebody a command which does not
	// fix the problem is worse than one that hands them nothing — they run it,
	// see success, and go looking for the cause somewhere else.
	//
	// The subject is the capability, with a profile as without one. The grant
	// on the whole plugin is the bridge's to offer beside it (WithPluginWide),
	// since only the bridge has the catalogue that says what that grant covers.
	return refuseMissing(c, missing, by.Profile, by.Agent)
}

// samePin compares two connection fingerprints.
//
// **An empty pin matches nothing, including another empty pin**, and that
// asymmetry with ordinary string equality is the whole control. Two ways of
// arriving at empty had to be closed, and `==` closed neither:
//
//   - A profiled grant issued before this field existed carries no pin. Left
//     equal to an empty computed stamp it would be honoured, which is exactly
//     the "empty means any" reading Profile's own comment rejects one field up.
//   - ConnStampFor answers empty for a profile that has been deleted, renamed,
//     or stripped of the plugin. A grant naming a connection that no longer
//     exists must authorize nothing rather than everything.
//
// The same load-bearing zero value plugintrust.Set.Trusts uses, for the same
// reason: a caller that could not compute the thing being compared must not
// get "yes" by default.
func samePin(a, b string) bool { return a != "" && a == b }

// reachable drops the grants this call cannot be authorized by, and reports
// each survivor's position in the set it came from.
//
// Two subtractions, and they were two functions until the second one made the
// case for merging them:
//
//   - **active** — the environment the operator has switched on. While they are
//     working in one place, a grant naming any other profile does not count.
//   - **pin** — the connection this call will actually be filled from. A grant
//     issued against a different one does not count, because the name it
//     consented to now resolves somewhere else.
//
// **Both are filters on the grant set, not checks beside it**, and that is the
// whole design. The active bound started as a short-circuit in internal/mcp
// that refused before Reserve, and it was wrong in two ways at once. It
// compared `profileName != active` without excluding the empty profile, so
// switching *anything* on refused every call that named no profile — most of
// the catalogue — and blacked out the whole agent surface with a hint telling
// the operator to issue grants that could not help. And even correct, it
// produced its own refusal, which named every scope the call carried while the
// real check names only the uncovered ones: an agent holding a partial grant
// could tell the two apart and read "the operator is working somewhere else"
// off the difference.
//
// The pin has the same shape and a sharper version of the same leak. A second
// refusal saying "this profile changed since you were granted" separates
// "granted, then edited" from "never granted", disclosing to an agent both that
// the profile exists and that consent was once given for it. Filtering removes
// the second refusal by construction, so the sentence an agent sees is the
// identical one a call with no grant at all gets, out of the same allocate()
// over the same tally.
//
// **It can only subtract**: nothing here adds a grant, widens one, or changes
// which connection a call is filled from. A call naming no profile still
// matches the grants that name none, because covers() already compares the two
// exactly. A grant with a profile and no pin is one issued before the field
// existed, and it is dropped rather than honoured — fail-closed, and it heals
// when the operator re-consents, which is within one TTL because MaxTTL is a
// day.
//
// pin is the stamp of the connection *this call resolves through*, computed by
// the caller from the same config the fill will read. That matters where the
// two can differ: `rta mcp serve` snapshots profiles at startup (so that a
// profile removed from the file stops being reachable at the next start), and
// a pin taken from a fresh read would refuse every call on an environment
// edited since — with "re-issue the grant" as a remedy that could never work,
// because the server would keep computing the older stamp. Computed from what
// the call will use, a mismatch means what it says.
//
// **The positions are the point.** The decision is made over what is left — but
// the *write* goes back to the whole file, and a caller that saved the filtered
// slice would delete every row the filters dropped. That is not hypothetical:
// Reserve did exactly that, so one use-limited call erased the operator's other
// grants, including the stale-pinned row `rta grant list` and `rta doctor`
// exist to show them. The hazard is the one Mutate's own comment names — "a
// writer that round-trips through Load deletes every row it was not shown,
// merely by saving" — reached through two filters instead of one.
//
// Returning positions rather than a filtered copy makes the mistake hard to
// repeat: there is no subset to hand to Save. Merging the two filters into one
// function is the other half of it — the pair used to be callable separately,
// and the one caller that applied only one of them was the package's second,
// weaker gate.
func reachable(grants []Grant, by Caller) (view []Grant, at []int) {
	for i, g := range grants {
		if !callerReachable(g, by) {
			continue
		}
		view = append(view, g)
		at = append(at, i)
	}
	return view, at
}

// callerReachable is reachable's per-grant rule: the profile fence and the
// stale-pin check. Factored out so reachableNow can apply it in the same
// pass as ceilingActive instead of chaining two separately-filtered views —
// see reachableNow for why that chaining is exactly the hazard this
// function's sibling exists to avoid.
func callerReachable(g Grant, by Caller) bool {
	if !insideActive(g, by) {
		return false
	}
	if by.Profile != "" && g.Profile == by.Profile && !samePin(g.ProfilePin, by.Pin) {
		return false
	}
	return true
}

// insideActive is callerReachable's fence half, split out so RefusedStale
// can apply everything the gate applies except the pin.
func insideActive(g Grant, by Caller) bool {
	return InsideActive(g.Profile, by.Active)
}

// InsideActive is the one answer to "is this profile reference inside the
// environment the operator switched on", for everything that has to agree on
// it: which grants a call can use, whether a refusal is the switch's doing,
// and whether a refused call may be put to the operator as a question.
//
// By the name half: the switch is the whole environment, so an active
// `staging` keeps `staging/analytics` inside — the instance is in the place
// the operator switched on, and dropping it would make activating an
// environment revoke consent for its own databases, and refuse unasked a call
// the operator would be asked about were it spelled `staging`.
//
// A reference that names no environment — a note, a stored secret, a file —
// is in none and has none to cross, so it is inside whatever is switched on.
// Nothing switched on fences nothing.
func InsideActive(ref, active string) bool {
	return active == "" || ref == "" || config.RefName(ref) == active
}

// RefusedStale reports whether a refusal this call just received was caused
// by a grant that covers it and was issued against a different connection.
//
// **Two failures share one sentence, and only one of them is fixed by
// issuing a grant.** refuseMissing says "no active grant" whether nothing
// was ever granted or a live grant's ProfilePin no longer matches the
// connection this server resolves, and that sameness is deliberate: the
// refusal tells an agent nothing about the operator's configuration, so it
// cannot be used to enumerate which profiles exist or which were once
// consented to. What it costs is that the operator's own screens cannot tell
// the two apart either — `grant list` shows the row, `doctor` calls it
// healthy, and the call keeps being refused — so the remedy they reach for
// is to re-issue a grant they already hold.
//
// This answers the question for the surfaces where a person is reading: the
// record the bridge writes. It is the same filter the gate just applied,
// minus the pin, so it cannot call a refusal stale that the gate refused for
// some other reason — a scope, an agent name, an artifact digest.
//
// False on anything it cannot establish, including a grant file it fails to
// read: this decides nothing, it only explains, and an explanation that
// guesses is worse than none.
func RefusedStale(c plugin.Capability, values map[string]any, by Caller) bool {
	if by.Profile == "" {
		return false
	}
	grants, verr := Load()
	if verr != nil {
		return false
	}
	var ignoringPin []Grant
	for _, g := range grants {
		if insideActive(g, by) {
			ignoringPin = append(ignoringPin, g)
		}
	}
	_, _, missing, _ := allocate(c, values, ignoringPin, by)
	return len(missing) == 0
}

// RefusedBySwitch reports whether a refusal this call just received was caused
// by the environment the operator has switched on: the call names another
// profile, and a grant covers it that would count if nothing were switched on.
//
// **The third of three failures that share one sentence**, beside a call nobody
// granted and a grant issued against a connection that has since moved
// (RefusedStale). `rta use staging` is the operator working in one place, and
// every grant naming another environment stays issued, stays on the roster and
// covers nothing until they switch back; the agent hears an ungranted call's
// words for all three, for the reason grant.reachable gives, and the operator's
// own screens did not tell the third apart either — the record said "no grant"
// beside a roster that held the very grant, and the remedy it pointed at,
// issuing one, could not help.
//
// The same filter the gate applied, minus the switch, so it cannot call a
// refusal the switch's that the gate made for another reason: a scope, an agent
// name, a plugin build or a stale pin still count against the grant here. False
// on anything it cannot establish, including a grant file it fails to read: this
// decides nothing, it only explains.
func RefusedBySwitch(c plugin.Capability, values map[string]any, by Caller) bool {
	if by.Active == "" || by.Profile == "" || config.RefName(by.Profile) == by.Active {
		return false
	}
	grants, verr := Load()
	if verr != nil {
		return false
	}
	unswitched := by
	unswitched.Active = ""
	var counting []Grant
	for _, g := range grants {
		if callerReachable(g, unswitched) {
			counting = append(counting, g)
		}
	}
	_, _, missing, _ := allocate(c, values, counting, unswitched)
	return len(missing) == 0
}

// HeldBySwitch reports whether the environment switched on is what keeps g from
// covering anything: it names a profile that is not that environment, or any
// profile while the selection cannot be believed (active is the name
// profile.Fence answers). For the screens that list grants, which show every
// one that stands and so cannot say which of them work.
func HeldBySwitch(g Grant, active string) bool {
	return !insideActive(g, Caller{Active: active})
}

// reachableNow is reachable(Load(), by) — but computed in one pass over
// loadAll's complete result, with at indexing straight back into it, rather
// than by calling reachable on Load's already ceiling-and-active-filtered
// slice.
//
// **That chaining was the bug.** Reserve's locked write path used to do
// exactly that — grants, _ := Load(); view, at := reachable(grants, by) —
// which reads as "the write goes back to everything Load returned" and
// sounds like the fix reachable's own doc comment describes for the
// profile/pin filter. It is not: Load already dropped every grant the
// team's ceiling currently forbids before reachable ever saw it, so `at`
// indexed into a slice that was missing those rows from the start, and
// Save(grants) wrote the file back without them — a ceiling-suppressed but
// still-active grant deleted from disk the moment any unrelated
// rate/use-limited grant was spent, silently defeating Load's own
// documented promise that a ceiling "only ever subtracts" and relaxing it
// "brings the grant back rather than having thrown it away".
//
// Composing both filters over all in one pass, the way this function does,
// is what keeps at valid against the slice Reserve actually saves.
func reachableNow(all []Grant, ceiling policy.Ceiling, now time.Time, by Caller) (view []Grant, at []int) {
	for i, g := range all {
		if !ceilingActive(g, ceiling, now) || !callerReachable(g, by) {
			continue
		}
		view = append(view, g)
		at = append(at, i)
	}
	// Same order Load promises everywhere else it is read: soonest-expiring
	// first, so a call two grants could both cover spends the one closer to
	// going to waste rather than whichever happened to load first.
	sort.Sort(byExpiry{view, at})
	return view, at
}

// byExpiry sorts view by expiry while keeping at in step with it — the two
// slices name the same grants, position for position, so a plain
// sort.Slice(view, ...) that moved only view would leave at pointing at the
// wrong rows of the file reachableNow's caller is about to write back to.
type byExpiry struct {
	view []Grant
	at   []int
}

func (b byExpiry) Len() int           { return len(b.view) }
func (b byExpiry) Less(i, j int) bool { return b.view[i].Expires.Before(b.view[j].Expires) }
func (b byExpiry) Swap(i, j int) {
	b.view[i], b.view[j] = b.view[j], b.view[i]
	b.at[i], b.at[j] = b.at[j], b.at[i]
}

// identity names a grant across a reload.
//
// The fields runApprove dedupes on, plus the moment of consent — which together
// are what makes two rows the same decision rather than two decisions that
// happen to look alike. Needed because a refund runs after the grant file has
// been written and re-read, so an index means nothing by then, and matching by
// "the first row that covers this" is what let a refund give back a use it
// never spent.
type identity struct {
	target, scope, profile, pin, agent string
	issued                             time.Time
}

func (g Grant) identity() identity {
	return identity{g.Target, g.Scope, g.Profile, g.ProfilePin, g.Agent, g.Issued}
}

// spentUse records that this call took n uses from one specific grant, so the
// refund can give back exactly that and nothing else.
type spentUse struct {
	who identity
	n   int
}

// Stale reports whether this grant names a connection that no longer matches
// the one it was issued against.
//
// For the surfaces where a *person* is looking — `rta grant list`, `rta
// doctor` — which is where the remedy belongs, because the remedy names the
// profile and the agent-facing refusal deliberately does not. Computed by
// asking the same filter the gate asks, so a row cannot be marked stale by one
// rule and refused by another.
func (g Grant) Stale(pin string) bool {
	return g.Profile != "" && !samePin(g.ProfilePin, pin)
}

// refuseMissing is the sentence a call gets when nothing authorizes it.
//
// **The sentence names the tool and the command names the capability.** The
// only caller this gate has is the MCP bridge, so the call that was refused is
// one an agent made, by a tool name (plugin.ToolName), and a sentence that
// called it by its dotted ID named something nothing on the agent's side of the
// wire is called. What the operator types is another matter and keeps the ID
// the terminal knows it by: `rta grant allow kv.get`, in the hint. The ledger
// row and the consent page carry this sentence as well, beside the capability
// column that still reads the ID.
func refuseMissing(c plugin.Capability, missing []string, profile, agent string) *view.Error {
	if len(missing) == 0 {
		missing = []string{""}
	}
	tool := plugin.ToolName(c.ID)
	// No command for a record that is only white space, because none would
	// work: grant allow refuses the record (CheckScope), so the one the hint
	// used to hand on — `grant allow kv.get ' ' --ttl 15m` — was a second
	// refusal passed along as the fix. What does cover the call is said
	// instead, neither of which is a command to relay: a grant on every
	// record, which is a wider decision than the call asks for, and an
	// answer to the call itself where the server parks calls for a person.
	if BlankRecord(missing[0]) {
		return view.Errorf("core.grant.required", "no active grant for %s", describe(tool, missing)).
			WithHint("a person has to allow this, and no grant can name a record that is only white space — " +
				"only one on every record of " + c.ID + " covers it, or a person allowing this call itself " +
				"when it is parked for them")
	}
	// The hint has to name the profile, because a grant that does not name it
	// authorizes nothing: covers() matches the profile exactly, so
	// `rta grant allow pg.status --ttl 15m` issued for a call on "prod"
	// produces a row that looks right in `grant list` and refuses every call it
	// was issued for. A refusal that hands somebody a command which does not
	// fix the problem is worse than one that hands them nothing — they run it,
	// see success, and go looking for the cause somewhere else.
	//
	// **And it names the capability, profile or not.** It named the plugin
	// whenever a profile was in play, so the command an agent relayed for a
	// read was one that let it delete as well; see WithPluginWide, which is
	// where the plugin is offered now, second and with what it covers.
	//
	// One command for each record the call names that nothing covers, because
	// a grant covers one record: handed only the first of a rename's two keys
	// or of three certificate hosts, the operator ran it, the agent retried and
	// was refused again for the next, one round trip per record. Bounded, since
	// a call may name hundreds; the rest are counted, and the message above
	// has named every one.
	commands := make([]string, 0, min(len(missing), maxHintCommands))
	for _, record := range missing[:min(len(missing), maxHintCommands)] {
		commands = append(commands, plugin.AskOperator(allowCommand(c.ID, record, profile, agent)))
	}
	hint := "a person has to allow this first — " + strings.Join(commands, ", and ")
	if rest := len(missing) - len(commands); rest > 0 {
		hint += fmt.Sprintf(", and the same for the other %d %s the call names", rest, format.Plural(rest, "record", "records"))
	}
	// **A record spelled as a list draws a name is said to be one first.** An
	// agent is shown a name only as its cell, and the cell of one that does not
	// read as itself is the name in quotes, as a JSON string. Copied as it
	// reads, the quotes and escapes are the record, and a grant on the name
	// itself — the exact one an operator who narrows grants issues — does not
	// cover it: this refusal is all the agent hears, with a command that asks
	// a person to grant the drawing. Said before the command, because the call
	// the agent meant needs no new grant, and a person asked for one on the
	// drawing is asked about a record nobody meant, which on a store that holds
	// a name spelled that way is another object.
	if slices.ContainsFunc(missing, drawsAnotherName) {
		hint = "a record the call names opens with a quotation mark, the way a list draws a name that does not " +
			"read as itself, as a JSON string: if that name is meant, call again with the string decoded — " +
			"otherwise " + hint
	}
	// The one command line an agent is handed, and in the one form that
	// hands it on (plugin.AskOperator): only a person issues a grant.
	return view.Errorf("core.grant.required", "no active grant for %s", describe(tool, missing)).WithHint(hint)
}

// drawsAnotherName reports whether record is the quoted drawing a list of
// names makes of another name (plugin.ReadListedName), rather than a name
// drawn as it is.
func drawsAnotherName(record string) bool {
	name, ok := plugin.ReadListedName(record)
	return ok && name != record
}

// allowCommand is the `grant allow` a refusal hands on for target, after
// "rta", naming the record, the profile and the agent the call came with.
//
// Quoted only when it has to be: kv places no restriction on a key's
// characters, so a scope like "db password" built into this hint by plain
// concatenation produces a command that is not the one command it looks like —
// a shell splits it into an extra argument. Quoting only the scopes that need
// it keeps the common case (a bare word) reading exactly as it always has.
//
// **Spelled by Call, because the record is the agent's.** A word that opens on
// a dash is a flag wherever it stands in a command line, and the hint put the
// record where the target goes: `grant allow kv.get --agent=other --agent
// claude` is a grant on every record, not the one refused, and a key of
// --note=… wrote the agent's words into the grant's note. Call puts the flags
// first and `--` before the words that may read as flags, and leaves every
// other command in the order it always had.
func allowCommand(target, record, profile, agent string) string {
	args := []plugin.Arg{{Name: "target", Value: target, Positional: true}}
	if record != "" {
		args = append(args, plugin.Arg{Name: "record", Value: record, Positional: true})
	}
	if profile != "" {
		args = append(args, plugin.Arg{Name: "profile", Value: profile})
	}
	// And the agent, for the same reason as the profile: covers() matches it
	// exactly, so on a server started `--as claude` the command without
	// `--agent claude` issues a row that authorizes nothing.
	if agent != "" {
		args = append(args, plugin.Arg{Name: "agent", Value: agent})
	}
	args = append(args, plugin.Arg{Name: "ttl", Value: "15m"})
	return strings.TrimPrefix(plugin.SurfaceCLI.Call("grant.allow", args...), "rta ")
}

// maxHintCommands is how many grant commands a refusal spells out before it
// counts the rest.
const maxHintCommands = 4

// refuseThrottled is the answer for a call a grant covers and a budget will
// not let through yet.
//
// It names the pace rather than the grant's identity: an agent that has been
// using this grant already knows it exists, and what it does not know — and
// what turns a retry loop into a wait — is how long to leave it. The code is
// its own, so nothing downstream mistakes a full budget for a missing grant:
// `rta doctor` reads it, and consent deliberately does not ask about it.
func refuseThrottled(c plugin.Capability, g Grant) *view.Error {
	_, next, _ := g.rateRoom(time.Now())
	e := view.Errorf("core.grant.rate",
		"the grant for %s allows %d %s per %s and that is spent",
		plugin.ToolName(g.Target), g.RateMax, format.Plural(g.RateMax, "call", "calls"), g.RateWindow)
	if next.IsZero() {
		// A window that would not parse: the grant cannot say when, and
		// guessing would be worse than admitting it.
		return e.WithHint(plugin.AskOperator("grant allow "+g.Target) + " to re-issue it")
	}
	wait := time.Until(next).Truncate(time.Second)
	if wait < time.Second {
		wait = time.Second
	}
	return e.WithHint(fmt.Sprintf("try again in %s — this is a pace the operator set, not a missing permission", wait))
}

// describe names what was refused, the call by name (the tool, as the agent
// that made it knows it) and each record as the gate compares it: the command
// to type is the hint's, spelled for a shell, and this is the sentence read
// beside it.
func describe(name string, scopes []string) string {
	if len(scopes) == 1 && scopes[0] == "" {
		return name
	}
	named := make([]string, 0, len(scopes))
	for _, s := range scopes {
		if s == "" {
			named = append(named, name)
			continue
		}
		// As compared, byte for byte (textclean.Record): this sentence is
		// also why a parked call is being asked, on the page the operator
		// answers from, and a record with a no-break space after it read
		// there as the record without.
		named = append(named, name+" "+textclean.Record(s))
	}
	return strings.Join(named, ", ")
}

// Reserve authorizes a call and spends its use in one atomic step, returning
// a release to call if the call is then refused before the capability runs.
//
// **This is the gate.** Not one of two — the only exported way to ask whether
// a call is authorized, and the only thing that spends a use. It has to be one
// step. The sequence it replaces was check -> Run -> consume, with the lock
// held only by the consume: two concurrent tool calls both read Uses=0 against
// MaxUses=1, both cleared the check, and both ran. The go-sdk dispatches every
// tools/call in its own goroutine, so an agent pipelining two requests is the
// normal case rather than an exotic one — and the outcome was that a grant
// documented as "read this value exactly once" delivered the secret twice,
// then recorded a single use, leaving no trace in `grant list` that it had
// happened.
//
// Spending before the call and refunding a call that was refused before the
// capability ran keeps the property the old ordering was protecting — a
// one-time grant must not be burnt by a call that never reached the
// capability — while closing the window, because the decision and the spend
// now happen under the same lock. A call the capability itself fails keeps its
// use spent.
//
// Grants with no use limit (MaxUses == 0, everything issued before the field
// existed, and the overwhelming common case) never take the lock: there is
// nothing to spend, and the unlocked checkAgainst is a correct and complete
// answer for them.
//
// active is the environment the operator currently has switched on, or "", and
// pin is the connection this call resolves through. Both only ever subtract —
// see reachable().
func Reserve(c plugin.Capability, values map[string]any, by Caller) (release func(), verr *view.Error) {
	release, _, verr = ReserveNaming(c, values, by)
	return release, verr
}

// ReserveNaming is Reserve, naming the grants that covered the call. The
// bridge writes their role on the record row, so "what did the dev role
// do today" is one column rather than a join of the roster against the
// record across a time window. Provenance only: the answer is exactly
// Reserve's, and nothing decides on the names.
func ReserveNaming(c plugin.Capability, values map[string]any, by Caller) (release func(), covering []Grant, verr *view.Error) {
	return reserve(c, values, by, lockTimeout)
}

// ReserveAtOnce is ReserveNaming for a caller that others wait for while it asks: where the
// grants are in use it is refused with core.grant.lock at once, which says nothing about
// whether one covers the call. Unlocked is when to ask again.
func ReserveAtOnce(c plugin.Capability, values map[string]any, by Caller) (release func(), covering []Grant, verr *view.Error) {
	// Under zero, since at zero it still watches a lock that looks abandoned for as long as it
	// takes to be sure (filelock.Acquire).
	return reserve(c, values, by, -1)
}

func reserve(c plugin.Capability, values map[string]any, by Caller, patience time.Duration) (release func(), covering []Grant, verr *view.Error) {
	if !Required(c, by.Profile) {
		return func() {}, nil, nil
	}
	grants, verr := Load()
	if verr != nil {
		return nil, nil, verr
	}
	view, _ := reachable(grants, by)
	if !anyLimited(view) {
		// Checked against this same snapshot — checkAgainst, not Check, which
		// would Load again. A second, independent read here reopened exactly
		// the window this function exists to close: a MaxUses grant created
		// in the gap between the two reads would be invisible to the
		// snapshot that decided nothing needed spending, yet visible (and
		// authorizing) to a fresh reload, so the call would run on a grant
		// that never recorded the use — "read this once" delivering the
		// secret for free. One read, reused for both the spend decision and
		// the authorization decision, makes that impossible: whatever this
		// call is authorized against is exactly what it already knows has
		// nothing to spend.
		if verr := checkAgainst(c, values, view, by); verr != nil {
			return nil, nil, verr
		}
		_, covered, _, _ := allocate(c, values, view, by)
		return func() {}, pick(view, covered), nil
	}

	unlock, verr := acquireLockWithin(patience)
	if verr != nil {
		return nil, nil, verr
	}
	defer unlock()

	// Re-read under the lock: the unlocked Load above is only a fast path for
	// deciding whether a lock is needed at all. loadAll here, not Load — the
	// write below goes back to everything the file holds, and reachableNow is
	// what keeps at indexing correctly into that full slice rather than into
	// a copy Load has already dropped rows from. See reachableNow's doc
	// comment for the incident that made this the rule.
	all, verr := loadAll()
	if verr != nil {
		return nil, nil, verr
	}
	ceiling, verr := Ceiling()
	if verr != nil {
		return nil, nil, verr
	}
	view, at := reachableNow(all, ceiling, time.Now(), by)
	if verr := checkAgainst(c, values, view, by); verr != nil {
		return nil, nil, verr
	}
	// The tally is over the view; the write is over everything loadAll
	// returned. Saving the view instead — or a view whose positions were
	// computed against anything less than the full file — is how one call
	// came to erase the operator's other grants; see reachableNow.
	tally, covered, missing, _ := allocate(c, values, view, by)
	covering = pick(view, covered)
	if len(missing) > 0 || len(tally) == 0 {
		// checkAgainst just approved every scope, so missing is unreachable
		// here; a scope that could not be covered must not silently spend the
		// ones that could.
		return func() {}, covering, nil
	}
	now := time.Now()
	spent := make([]spentUse, 0, len(tally))
	for i, n := range tally {
		all[at[i]].Uses += n
		all[at[i]].mark(now, n)
		spent = append(spent, spentUse{who: all[at[i]].identity(), n: n})
	}
	if verr := Save(all); verr != nil {
		return nil, nil, verr
	}
	return func() { _ = refund(spent) }, covering, nil
}

func pick(grants []Grant, idx []int) []Grant {
	out := make([]Grant, 0, len(idx))
	for _, i := range idx {
		out = append(out, grants[i])
	}
	return out
}

// refund gives back the uses a call spent, for a call that then failed.
//
// **It gives back what was taken, from the grants it was taken from.** The
// first version recomputed: it walked the call's scopes and, for each, gave a
// use back to the first grant that covered it, restarting the search every
// time. Where one call had spent uses on two different grants — an ordinary
// multi-record call against a wide grant and a narrow one — that walked into
// the same grant twice, giving back a use the call never took there and
// leaving the narrow grant paid for a call that failed. The operator's budget
// stayed the same size and moved: a use they had scoped to one record became a
// use on any record.
//
// Recomputing was wrong for a second reason, too. The state it recomputes
// against is the state *after* the spend, and other calls may have run in
// between — so "the first covering grant with a use to give" is a question
// about now, and the only correct question is what this call took.
func refund(spent []spentUse) *view.Error {
	if len(spent) == 0 {
		return nil
	}
	unlock, verr := acquireLock()
	if verr != nil {
		return verr
	}
	defer unlock()
	// loadAll, not Load: spending the last use makes a grant inactive, so the
	// record that needs the refund is exactly the one Load hides.
	grants, verr := loadAll()
	if verr != nil {
		return verr
	}
	changed := false
	for _, s := range spent {
		for i := range grants {
			if grants[i].identity() != s.who {
				continue
			}
			// Never below zero: a concurrent revoke-and-reissue could put a
			// fresh row here, and a refund must not mint uses.
			if give := min(s.n, grants[i].Uses); give > 0 {
				grants[i].Uses -= give
				// And the pace with it. A call that failed did not spend the
				// operator's minute any more than it spent their use, and
				// leaving the timestamps behind would make a flaky capability
				// look like a busy agent.
				grants[i].unmark(give)
				changed = true
			}
			break
		}
	}
	if !changed {
		return nil
	}
	// Everything loadAll returned goes back, spent rows included, and Save's
	// own withoutExpired is the only pruning — so nothing that expired while
	// the call ran comes back, and nothing else is lost either. This used to
	// keep only the Active rows, which drops every row spent to its last use:
	// a refund for one call deleted the row another call had just spent, and
	// when that call then failed before reaching its capability, its refund
	// found nothing to give back to and a one-time grant stayed spent for a
	// call that never ran. Save's rule is the one this has to agree with: a
	// spent grant stays until it expires, because a refund may still need it.
	return Save(grants)
}

func anyLimited(grants []Grant) bool {
	for _, g := range grants {
		if g.counted() {
			return true
		}
	}
	return false
}

const (
	lockFile    = "grants.json.lock"
	lockRetry   = 10 * time.Millisecond
	lockTimeout = 2 * time.Second
)

// lockStale reclaims a lock left behind by a process that crashed while
// holding it, rather than waiting on it forever. A variable, so that a test need
// not wait out a share of it.
var lockStale = 5 * time.Second

// acquireLock serializes read-modify-write access to the grant file across
// processes and goroutines: two MCP tool calls spending the same one-time
// grant at once — plausible under `rta mcp serve --http`, or two `rta mcp
// serve` processes sharing one data directory — must not both see it
// unspent and both succeed. A plain Load-then-Save round trip has no such
// guarantee. Every writer takes it: the belief that a person issuing or
// revoking a grant at a terminal is serialized by there being one person
// typing one command at a time is true of the other people and false of the
// MCP server, which is spending uses in another process the whole time — that
// assumption is what let grant.revoke's unlocked round trip lose a revocation
// to a concurrent Reserve. Writes go through Mutate, Reserve, refund or Held, and
// all four hold this.
//
// The lock is a sentinel file, not flock(2): creating a name that cannot
// already exist behaves identically on Linux and macOS.
//
// **The lock is held by identity, not by name.** Every operation on the
// sentinel used to be by path — release removed whatever was there, and a
// waiter that judged the lock stale removed whatever was there — and a name
// is not the file you looked at. Two waiters both finding a crashed holder's
// lock both removed it and both created their own, so both held it; a holder
// whose lock had been broken as stale removed its successor's on the way out.
// Either way two processes are inside a read-modify-write the lock exists to
// serialize, which puts back exactly the lost revocation described above. So
// the sentinel now carries a token, acquiring it is a Publish that reports
// whose token won, releasing it is a no-op unless the token is still ours,
// and breaking a stale one moves the file first and confirms by identity that
// it moved the one it judged.
func acquireLock() (release func(), verr *view.Error) { return acquireLockWithin(lockTimeout) }

// acquireLockWithin is acquireLock with a patience of the caller's own.
func acquireLockWithin(patience time.Duration) (release func(), verr *view.Error) {
	path := filepath.Join(paths.Data(), lockFile)
	release, err := filelock.Acquire(path, lockStale, lockRetry, patience)
	if err != nil {
		return nil, filelock.Failed(err, "core.grant.lock", "acquiring the grant file lock")
	}
	return release, nil
}

// Unlocked reports whether the grants are free to be written now, for whoever was refused by
// ReserveAtOnce and holds nothing by the time it asks. Not a promise about the next moment.
//
// It takes the lock to find out, and so takes away one that a process left behind as it died,
// which ReserveAtOnce does not stay for: asked by that alone, a call would find the grants in
// use for as long as it asks.
func Unlocked() bool {
	release, verr := acquireLockWithin(0)
	if verr != nil {
		return false
	}
	release()
	return true
}

// RevokeProfile drops every grant naming an environment, and reports how many
// of them were still standing.
//
// Called wherever a profile stops existing. A grant for a name nothing can
// look up authorizes nothing — internal/profile.Lookup refuses it — so leaving
// it behind is a row in `rta grant list` that reads like access and is not,
// which is the one thing a record of consent must never contain.
//
// Here rather than in the surface that deletes, because there are now two of
// them: the TUI's delete action and `rta profile rm`. A rule about what
// happens to a grant belongs with the grants.
func RevokeProfile(name string, now time.Time) int {
	revoked := 0
	_ = Mutate(func(stored []Grant) ([]Grant, bool) {
		revoked = 0
		kept := make([]Grant, 0, len(stored))
		for _, g := range stored {
			// By the name half: deleting an environment deletes its
			// instances, so a grant naming `staging/analytics` must not
			// outlive `staging` as a row that reads like access.
			if config.RefName(g.Profile) == name {
				if g.Active(now) {
					revoked++
				}
				continue
			}
			kept = append(kept, g)
		}
		return kept, revoked > 0 || len(kept) != len(stored)
	})
	return revoked
}

// Where a grant can come from. Three values and no more: the question a
// reader has is "was somebody there", and finer provenance would be a claim
// about identity that nothing here can back.
const (
	// FromForm is a TUI form — a person, unambiguously.
	FromForm = "form"
	// FromTerminal is the CLI with a terminal on the other end.
	FromTerminal = "terminal"
	// FromOperatorPrefix marks a grant issued over the remote operator
	// channel; the rest of the value is the enrolled roster label whose key
	// signed it. A prefix rather than a bare word because the label is the
	// attribution — on a multi-operator server, "operator" alone would name
	// a role, and the roster promised a person.
	FromOperatorPrefix = "operator:"
	// FromCommand is the CLI with nobody there: a provisioning script, a CI
	// job, or an agent's shell tool. All three are legitimate and only one of
	// them is a surprise, which is why this is reported and never refused.
	FromCommand = "command"
)

// Origin names where a request to issue a grant came from.
//
// A TUI request is a form. Everything else is the CLI, and the question that
// remains is whether a person is on the other end of it — the same test
// builtin/kv uses before it decides whether it may ask for a passphrase, and
// for a related reason: both are asking "is anybody there".
func Origin(surface plugin.Surface, interactive bool) string {
	switch {
	case surface == plugin.SurfaceTUI:
		return FromForm
	case interactive:
		return FromTerminal
	default:
		return FromCommand
	}
}

// Watched reports whether a person was present when this grant was issued.
// An old grant with no origin recorded answers false, and callers say
// "unknown" rather than "nobody" — see From.
func (g Grant) Watched() bool { return g.From == FromForm || g.From == FromTerminal }
