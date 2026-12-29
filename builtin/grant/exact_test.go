package grant

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/mcp"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// neighbours stands the grants a roster row naming no record sits among:
// the one it is, and each grant a selector left out would sweep in beside
// it — a record, a connection, another agent, the whole plugin.
func neighbours(t *testing.T) {
	t.Helper()
	now := time.Now()
	for _, g := range []core.Grant{
		{Target: "kv.get", Agent: "claude"},
		{Target: "kv.get", Scope: "db-password", Agent: "claude"},
		{Target: "kv.get", Profile: "staging", Agent: "claude"},
		{Target: "kv.get", Agent: "cursor"},
		{Target: "kv", Agent: "claude"},
	} {
		g.Issued, g.Expires, g.TTL = now, now.Add(15*time.Minute), "15m"
		if verr := core.Issue(g, true); verr != nil {
			t.Fatal(verr)
		}
	}
}

// named is a grant as this test tells them apart.
func named(g core.Grant) string {
	return strings.Join([]string{g.Target, g.Scope, g.Profile, g.Agent}, "|")
}

// renewedTo is every standing grant renewal took to ttl, by name.
func renewedTo(t *testing.T, ttl string) []string {
	t.Helper()
	var out []string
	for _, g := range standing(t) {
		if g.TTL == ttl {
			out = append(out, named(g))
		}
	}
	slices.Sort(out)
	return out
}

func standingNames(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, g := range standing(t) {
		out = append(out, named(g))
	}
	slices.Sort(out)
	return out
}

// A renewal naming no record, with exact, extends the grant naming no
// record and no other: the grant on a record beside it, the one on another
// connection and the one on the whole plugin keep their deadlines. Without
// exact the same selectors extend every kv.get grant claude holds, which is
// what n on a roster row reading "any" did.
func TestAnExactRenewExtendsTheOneGrantNamed(t *testing.T) {
	setup(t)
	neighbours(t)
	if _, err := renew(t, map[string]any{"target": "kv.get", "agent": "claude", "ttl": "1h", "exact": true}); err != nil {
		t.Fatal(err)
	}
	if got := renewedTo(t, "1h"); !slices.Equal(got, []string{"kv.get|||claude"}) {
		t.Errorf("an exact renew extended %q, want the grant naming no record on the base connection alone", got)
	}

	if _, err := renew(t, map[string]any{"target": "kv", "agent": "claude", "ttl": "2h", "exact": true}); err != nil {
		t.Fatal(err)
	}
	if got := renewedTo(t, "2h"); !slices.Equal(got, []string{"kv|||claude"}) {
		t.Errorf("an exact renew of the plugin extended %q, want its grant on the whole plugin alone", got)
	}

	if _, err := renew(t, map[string]any{"target": "kv.get", "agent": "claude", "ttl": "4h"}); err != nil {
		t.Fatal(err)
	}
	if got := renewedTo(t, "4h"); len(got) != 3 {
		t.Errorf("a renew without exact extended %q, want every kv.get grant claude holds", got)
	}
}

// An exact revoke takes back the one grant named, a plugin name its grant
// on the whole plugin rather than everything in it; the answer for a grant
// that is not there names every part it looked for.
func TestAnExactRevokeTakesBackTheOneGrantNamed(t *testing.T) {
	setup(t)
	neighbours(t)
	before := standingNames(t)
	body := run(t, revokeH, map[string]any{"target": "kv", "agent": "claude", "exact": true}).(view.Text).Body
	if !strings.HasPrefix(body, "revoked 1 grant") {
		t.Errorf("an exact revoke said %q", body)
	}
	if got := standingNames(t); len(got) != len(before)-1 || slices.Contains(got, "kv|||claude") {
		t.Errorf("an exact revoke of kv left %q, want only the grant on the whole plugin gone", got)
	}
	run(t, revokeH, map[string]any{"target": "kv.get", "agent": "claude", "exact": true})
	if got := standingNames(t); slices.Contains(got, "kv.get|||claude") || !slices.Contains(got, "kv.get|db-password||claude") ||
		!slices.Contains(got, "kv.get||staging|claude") || !slices.Contains(got, "kv.get|||cursor") {
		t.Errorf("an exact revoke of the grant naming no record left %q", got)
	}
	verr := refusedAs(t, revokeH, req(map[string]any{"target": "kv.get", "agent": "claude", "exact": true}), "grant.notfound")
	if want := "no active grant is exactly kv.get on no record, on the base connection, for claude"; verr.Message != want {
		t.Errorf("revoking it again said %q, want %q", verr.Message, want)
	}
	verr = refusedAs(t, renewH, req(map[string]any{"target": "kv.get", "scope": "prod", "profile": "staging", "exact": true}), "grant.notfound")
	if want := "no active grant is exactly kv.get on prod, via profile staging, for no named agent"; verr.Message != want {
		t.Errorf("an exact renew of nothing said %q, want %q", verr.Message, want)
	}
	// A role still narrows, so it is part of what was not found: the grant
	// on db-password stands, under no role, and "no active grant is exactly
	// kv.get on db-password" beside it on the roster read as a revoke that
	// could not see it.
	verr = refusedAs(t, revokeH, req(map[string]any{"target": "kv.get", "scope": "db-password", "agent": "claude",
		"role": "dev", "exact": true}), "grant.notfound")
	if want := "no active grant is exactly kv.get on db-password, on the base connection, for claude, " +
		"under role dev"; verr.Message != want {
		t.Errorf("an exact revoke under a role that matched nothing said %q, want %q", verr.Message, want)
	}
	if got := standingNames(t); !slices.Contains(got, "kv.get|db-password||claude") {
		t.Errorf("an exact revoke under a role the grant does not have took it back: %q", got)
	}
}

// After an exact revoke, the grant still covering what it took back is
// named as exactly: the target alone would take back every grant on it,
// for every agent and connection, a wider decision than the one row the
// revoke was about.
func TestAnExactRevokeNamesTheGrantStillCoveringExactly(t *testing.T) {
	setup(t)
	neighbours(t)
	body := run(t, revokeH, map[string]any{"target": "kv.get", "agent": "claude", "exact": true}).(view.Text).Body
	if want := "still covered by an active grant on kv (record: any) — revoke that too: " +
		"`rta grant revoke kv --agent claude --exact`"; !strings.Contains(body, want) {
		t.Errorf("an exact revoke said %q, want %q", body, want)
	}
	body = run(t, revokeH, map[string]any{"target": "kv.get", "scope": "db-password"}).(view.Text).Body
	if want := "revoke that too: `rta grant revoke kv.get`"; !strings.Contains(body, want) {
		t.Errorf("a revoke without exact said %q, want %q", body, want)
	}
}

// A remote revoke that leaves a wider grant standing hands on the revoke
// that takes it with the server that holds it. The leftover is that
// server's grant, and the command handed on without --server named a grant
// on this machine: one of the same name, or none. Asked from the TUI, the
// surface a remote revoke takes its passphrase on, and spelled as it names
// a call.
func TestARemoteRevokeNamesTheGrantStillCoveringOnItsServer(t *testing.T) {
	setup(t)
	remoteLab(t, "claude")
	neighbours(t)
	for _, c := range []struct {
		exact bool
		want  string
	}{
		{false, "revoke that too: `grant.revoke target=kv server=lab`"},
		{true, "revoke that too: `grant.revoke target=kv agent=claude exact server=lab`"},
	} {
		values := map[string]any{"target": "kv.get", "agent": "claude", "exact": c.exact,
			"server": "lab", "passphrase": "correct horse"}
		v, err := guardCap(t, "grant.revoke").Run(context.Background(),
			plugin.NewRequest(values, true, true).WithSurface(plugin.SurfaceTUI))
		if err != nil {
			t.Fatal(err)
		}
		if body := v.(view.Text).Body; !strings.HasSuffix(body, c.want) {
			t.Errorf("exact=%v: a remote revoke said %q, want it to end %q", c.exact, body, c.want)
		}
	}
}

// The operator channel answers with a count, and a count of none fails here as it does at
// home: in a preview, for exact, and with nothing at all allowed on that server.
func TestARemoteRevokeThatNamesWhatNobodyHoldsIsAFailure(t *testing.T) {
	setup(t)
	remoteLab(t, "claude")
	h := guardCap(t, "grant.revoke").Run
	ask := func(dry bool, more map[string]any) plugin.Request {
		values := map[string]any{"server": "lab", "passphrase": "correct horse"}
		maps.Copy(values, more)
		return plugin.NewRequest(values, dry, true).WithSurface(plugin.SurfaceTUI)
	}
	for _, dry := range []bool{true, false} {
		if verr := refusedAs(t, h, ask(dry, map[string]any{"target": "kv.get"}), "grant.notfound"); verr.Message != "no active grant for kv.get, for agent claude" ||
			verr.Hint != "no grant is active there" {
			t.Errorf("dry run %v, with nothing allowed there: %q (%q)", dry, verr.Message, verr.Hint)
		}
		// Everything was asked for, which names nothing.
		if v, err := h(context.Background(), ask(dry, map[string]any{"all": true})); err != nil || !strings.HasPrefix(v.(view.Text).Body, "Nothing to revoke") {
			t.Errorf("dry run %v, everything: %+v, %v", dry, v, err)
		}
	}
	neighbours(t)
	before := standingNames(t)
	for _, dry := range []bool{true, false} {
		for _, c := range []struct {
			values  map[string]any
			message string
		}{
			{map[string]any{"target": "kv.env", "profile": "prod"}, "no active grant for kv.env, for agent claude via profile prod"},
			{map[string]any{"target": "kv.get", "scope": "nothing", "agent": "claude", "exact": true}, "no active grant is exactly kv.get on nothing, on the base connection, for claude"},
		} {
			verr := refusedAs(t, h, ask(dry, c.values), "grant.notfound")
			if verr.Message != c.message {
				t.Errorf("dry run %v, %v: %q, want %q", dry, c.values, verr.Message, c.message)
			}
		}
	}
	if got := standingNames(t); !slices.Equal(got, before) {
		t.Errorf("revokes that matched nothing left %q of %q", got, before)
	}
}

// exact names one grant, so it needs a target, which every grant has, and
// refuses --all, which names them all.
func TestAnExactSelectorThatCanNameNoGrantIsRefused(t *testing.T) {
	setup(t)
	for name, c := range map[string]struct {
		h      plugin.Handler
		values map[string]any
		code   string
	}{
		"revoke with no target": {revokeH, map[string]any{"agent": "claude", "exact": true}, "grant.exact.target"},
		"renew with no target":  {renewH, map[string]any{"exact": true}, "grant.exact.target"},
		"revoke with all":       {revokeH, map[string]any{"target": "kv.get", "all": true, "exact": true}, "grant.exact.all"},
	} {
		_, err := c.h(context.Background(), req(c.values))
		if got := code(t, err); got != c.code {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}
	if _, verr := RevokeRemote("claude", catalog)(operatorid.RevokeSpec{Exact: true, Agent: "claude"}, true); verr == nil ||
		verr.Code != "grant.exact.target" {
		t.Errorf("the operator channel's exact revoke with no target: %v, want grant.exact.target", verr)
	}
}

// exact crosses the operator channel, and the server says it matched it.
// A server that ignores the field — one older than it — would read the
// selectors left out as every grant, so the client asks first, with write
// off, and refuses when the answer does not say exact: the x on a remote
// roster's row took back each grant on its target and agent.
func TestAnExactRemoteRevokeIsRefusedByAServerThatIgnoresIt(t *testing.T) {
	setup(t)
	remoteLab(t, "claude")
	neighbours(t)
	values := map[string]any{"target": "kv.get", "agent": "claude", "exact": true,
		"server": "lab", "passphrase": "correct horse"}
	v, err := guardCap(t, "grant.revoke").Run(context.Background(), reqTUI(values))
	if err != nil {
		t.Fatal(err)
	}
	if body := v.(view.Text).Body; !strings.HasPrefix(body, "revoked 1 grant") {
		t.Errorf("an exact remote revoke said %q", body)
	}
	if got := standingNames(t); slices.Contains(got, "kv.get|||claude") || len(got) != 4 {
		t.Errorf("an exact remote revoke left %q, want the grant naming no record gone alone", got)
	}

	setup(t)
	var wrote bool
	remoteLabAs(t, mcp.OperatorConfig{Agent: "claude", Revoke: func(spec operatorid.RevokeSpec, write bool) (operatorid.RevokeOutcome, *view.Error) {
		// As an older server answers: the field unread, so no Exact said back.
		wrote = wrote || write
		spec.Exact = false
		out, verr := RevokeRemote("claude", catalog)(spec, false)
		out.Exact = false
		return out, verr
	}})
	neighbours(t)
	_, err = guardCap(t, "grant.revoke").Run(context.Background(), reqTUI(values))
	if got := code(t, err); got != "grant.remote.exact" {
		t.Fatalf("a server that ignores exact: %v, want grant.remote.exact", err)
	}
	if wrote {
		t.Error("the revoke was sent for writing after the server's answer said it ignores exact")
	}
}
