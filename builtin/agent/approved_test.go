package agent

import (
	"context"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	presence "github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// answeredOn is the first line of what agent.approve answers on sf, as the footer of the
// interface has it, and the answer.
func answeredOn(t *testing.T, sf plugin.Surface, values map[string]any) (string, view.View) {
	t.Helper()
	c := capability(t, "agent.approve")
	v, err := c.Run(context.Background(), plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: values}), false, true).WithSurface(sf))
	if err != nil {
		t.Fatal(err)
	}
	first := v
	if s, ok := v.(view.Sections); ok {
		first = s.Items[0].View
	}
	pair := first.(view.KeyValue).Pairs[0]
	return pair.Key + " " + pair.Value, v
}

// parkedAs parks a call of agent's, and never the same one twice.
func parkedAs(t *testing.T, agent, credential, capID string, records ...string) string {
	t.Helper()
	args := map[string]any{"value": strconv.FormatInt(time.Now().UnixNano(), 10)}
	if len(records) > 0 {
		args["key"] = records[0]
	}
	p, err := consent.Ask(consent.Call{Cap: capID, Safety: "write", Scopes: records, Agent: agent, Credential: credential,
		Args: args, Why: "no active grant"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p.Request.ID
}

// "approved note.add" was the receipt of a yes to one call, of one that stood for a day, and of
// none at all for a role ("agent.approve done"). The footer says whose call it was and what was
// given: once, until when, or which role.
func TestTheFooterSaysWhatAnApprovalGave(t *testing.T) {
	const clock = `[^)]*\d\d:\d\d`
	// Fifty letters that are more bytes than the footer has room for.
	long := strings.Repeat("\u00e9", 50)
	for name, c := range map[string]struct {
		park   func(t *testing.T) string
		values map[string]any
		want   string
	}{
		"once":            {func(t *testing.T) string { return parkedAs(t, "claude", "", "note.add") }, nil, `claude's note\.add once`},
		"of a credential": {func(t *testing.T) string { return parkedAs(t, "gateway", "ci-bot", "kv.get", "a") }, nil, `gateway \(ci-bot\)'s kv\.get a once`},
		"of no one":       {func(t *testing.T) string { return parkedAs(t, "", "", "kv.get", "a") }, nil, `kv\.get a once`},
		"until when": {func(t *testing.T) string { return parkedAs(t, "claude", "", "kv.get", "a") }, map[string]any{"ttl": "15m"},
			`claude's kv\.get a, and for the next 15m \(until ` + clock + `\)`},
		"of two records": {func(t *testing.T) string { return parkedAs(t, "claude", "", "kv.rename", "a", "b") }, map[string]any{"ttl": "15m"},
			`claude's kv\.rename a b, and for the next 15m \(until ` + clock + `\)`},
		"which role": {func(t *testing.T) string { return parkedAs(t, "claude", "", "kv.get", "db-password") }, map[string]any{"role": "dev"},
			`claude's kv\.get db-password, and issued role dev until ` + clock + ` \(.+\)`},
		"capped": {func(t *testing.T) string {
			withPolicy(t, "max-ttl: 15m\n")
			return parkedAs(t, "claude", "", "kv.get", "a")
		}, map[string]any{"ttl": "2h"},
			`claude's kv\.get a, and for the next 15m \(until ` + clock + `\), capped from the 2h you asked for`},
		"letting others on": {func(t *testing.T) string {
			servedAs(t, "claude", "note.add")
			return parkedAs(t, "claude", "", "note.add")
		}, map[string]any{"ttl": "15m"}, `claude's note\.add, and for the next 15m \(until ` + clock + `\) · 1 other call no longer waits`},
		"letting others on by a role": {func(t *testing.T) string {
			servedAs(t, "claude", "kv.get", "db-password")
			return parkedAs(t, "claude", "", "kv.get", "db-password")
		}, map[string]any{"role": "dev"}, `claude's kv\.get db-password, and issued role dev until .* · 1 other call no longer waits`},
		"of a long record": {func(t *testing.T) string { return parkedAs(t, "claude", "", "kv.get", long) }, map[string]any{"ttl": "15m"},
			`claude's kv\.get \(request [0-9a-f]{8}\), and for the next 15m \(until ` + clock + `\)`},
		"of a long credential": {func(t *testing.T) string {
			return parkedAs(t, "gateway", "system:serviceaccount:team-alpha:orbit-api-deployer-of-the-second-region", "kv.get", "a")
		}, map[string]any{"ttl": "15m"},
			`request [0-9a-f]{8}, and for the next 15m \(until ` + clock + `\)`},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ownRole(t, roleSetup(t), "  dev:\n    ttl: 2h\n    grants:\n      - kv.set\n      - kv.get db-password\n")
				if err := presence.Start(presence.Record{ID: presence.NewID(), Agent: "claude", Since: time.Now(), PID: os.Getpid()}); err != nil {
					t.Fatal(err)
				}
				values := map[string]any{"id": c.park(t)}
				for k, v := range c.values {
					values[k] = v
				}
				said, v := answeredOn(t, plugin.SurfaceTUI, values)
				if !regexp.MustCompile("^approved " + c.want + "$").MatchString(said) {
					t.Errorf("it says %q\nwant %s", said, c.want)
				}
				if len(said) > barHolds {
					t.Errorf("it is %d long, and the footer shows %d: %q", len(said), barHolds, said)
				}
				if len(view.WarningsOf(v)) != 0 {
					t.Errorf("it warns %+v", view.WarningsOf(v))
				}
			})
		})
	}
}

// Where no grant was issued after all, once is what was given.
func TestAnApprovalWhoseGrantWasNotIssuedSaysOnce(t *testing.T) {
	isolate(t)
	said, v := answeredOn(t, plugin.SurfaceTUI, map[string]any{"id": parkedAs(t, "claude", "", "kv.get", "prod/"), "ttl": "15m"})
	if said != "approved claude's kv.get prod/ once" || len(view.WarningsOf(v)) != 1 {
		t.Errorf("it says %q and warns %+v", said, view.WarningsOf(v))
	}
}

// A page names the call by itself, as every script reads it, and says until when under it.
func TestThePageOfAnApprovalSaysUntilWhen(t *testing.T) {
	isolate(t)
	said, v := answeredOn(t, plugin.SurfaceCLI, map[string]any{"id": parkedAs(t, "claude", "", "kv.get", "a"), "ttl": "15m"})
	if said != "approved kv.get a" {
		t.Errorf("it opens with %q", said)
	}
	grants, verr := grant.Load()
	if verr != nil || len(grants) != 1 {
		t.Fatal(grants, verr)
	}
	want := "this call, and kv.get a for the next 15m (until " + format.Clock(grants[0].Expires) + ")"
	if got := pairValue(v, "for"); got != want {
		t.Errorf("for = %q, want %q", got, want)
	}
}
