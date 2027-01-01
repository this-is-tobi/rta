package mcp

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// lockAgent is `rta lock add <name>` at a terminal.
func lockAgent(t *testing.T, name string) {
	t.Helper()
	l, verr := lockdown.Build("agent", name, "", "", "terminal")
	if verr != nil {
		t.Fatal(verr)
	}
	if verr := lockdown.Add(l); verr != nil {
		t.Fatal(verr)
	}
}

// onePassing is a pace that lets one call through and keeps the ones after it until turn,
// however long they wait, and waiting until n of them do.
func onePassing(t *testing.T) (p *pacer, waiting func(n int), turn func()) {
	t.Helper()
	// Regained too slowly for a slow machine to let another through.
	p = newPacer(1, 1e-6, 8)
	their := make(chan time.Time)
	var held atomic.Int64
	p.after = func(time.Duration) <-chan time.Time { held.Add(1); return their }
	return p, func(n int) {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); held.Load() < int64(n); time.Sleep(2 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%d calls wait for their turn, want %d", held.Load(), n)
			}
		}
	}, func() { close(their) }
}

// An agent that sends its free reads ahead of the lock has them waiting for their turn when it
// is placed.
func TestALockStopsTheCallsThatWaitForTheirTurn(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	var ran atomic.Int64
	reg := registryOf(t, plugin.Plugin{Name: "many", Summary: "test tools", Capabilities: []plugin.Capability{{
		ID: "many.look", Summary: "Look", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) {
			ran.Add(1)
			return view.Text{Body: "ok"}, nil
		},
	}}})
	pace, waiting, turn := onePassing(t)
	s := connectWith(t, reg, Options{Agent: "claude", pace: pace})
	if res := callTool(t, s, "many_look", nil); res.IsError {
		t.Fatal(contentText(t, res))
	}
	const sent = 5
	answers := identicalCallsOf(t, s, sent, "many_look", nil)
	waiting(sent)
	lockAgent(t, "claude")
	turn()
	if n := holding(answers(), "core.lock.frozen"); n != sent {
		t.Errorf("%d of the %d calls that waited were refused by the lock", n, sent)
	}
	if n := ran.Load(); n != 1 {
		t.Errorf("%d calls ran for a locked agent", n-1)
	}
	for _, e := range recorded(t, sent+1) {
		if e.Outcome != agentlog.Ran && (e.Code != "core.lock.frozen" || e.Auth != agentlog.Blocked) {
			t.Errorf("recorded as %s, %s", e.Code, e.Auth)
		}
	}
}

// From the first profile of a plugin on, no call reaches its base connection.
func TestTheFirstProfileHoldsForTheCallsThatWaitForTheirTurn(t *testing.T) {
	pace, waiting, turn := onePassing(t)
	f := newProfileFixture(t, "plugins:\n  pg:\n    host: base.internal\n", func(o *Options) { o.pace = pace })
	if res := f.call(t, map[string]any{}); res.IsError {
		t.Fatal(contentText(t, res))
	}
	*f.sawHost = ""
	answer := identicalCallsOf(t, f.session, 1, "pg_query", map[string]any{"sql": "select 1"})
	waiting(1)
	if err := writeFile(f.dir+"/config.yaml", twoProfiles); err != nil {
		t.Fatal(err)
	}
	turn()
	if got := answer()[0]; !strings.Contains(got, "core.profile.required") {
		t.Errorf("the call that waited was answered %s", got)
	}
	if *f.sawHost != "" {
		t.Errorf("it ran on %s", *f.sawHost)
	}
}

// A call through a connection waits for its store, its forward and its login after the gate,
// for as long as a minute each.
func TestWhatIsTakenBackWhileACallGetsReadyStopsIt(t *testing.T) {
	for name, tc := range map[string]struct {
		meanwhile func(t *testing.T, f *profileFixture, active *atomic.Value)
		want      string
		uses      int
		lasts     time.Duration
	}{
		"nothing": {func(*testing.T, *profileFixture, *atomic.Value) {}, itRan, 1, time.Hour},
		"its agent is locked": {func(t *testing.T, _ *profileFixture, _ *atomic.Value) { lockAgent(t, "claude") },
			"core.lock.frozen", 0, time.Hour},
		"its grant is taken back": {func(t *testing.T, _ *profileFixture, _ *atomic.Value) { revokeAll(t) },
			"core.grant.withdrawn", -1, time.Hour},
		"its grant comes to its end": {func(*testing.T, *profileFixture, *atomic.Value) { time.Sleep(2 * time.Second) },
			"core.grant.withdrawn", -1, 2 * time.Second},
		"another environment is switched on": {func(_ *testing.T, _ *profileFixture, active *atomic.Value) { active.Store("prod") },
			"core.grant.withdrawn", 0, time.Hour},
		"its profile is aimed elsewhere": {func(t *testing.T, f *profileFixture, _ *atomic.Value) {
			f.rewrite(t, strings.Replace(withALogin, "staging.internal", "elsewhere.internal", 1))
		}, "core.profile.moved", 0, time.Hour},
		"its profile is removed": {func(t *testing.T, f *profileFixture, _ *atomic.Value) { f.rewrite(t, "plugins: {}\n") },
			"core.profile.moved", 0, time.Hour},
		"another profile is edited": {func(t *testing.T, f *profileFixture, _ *atomic.Value) {
			f.rewrite(t, withALogin+"  prod:\n    plugins:\n      pg:\n        set:\n          host: prod.internal\n")
		}, itRan, 1, time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			var active atomic.Value
			active.Store("")
			var f *profileFixture
			f = newProfileFixture(t, withALogin, func(o *Options) {
				o.Agent = "claude"
				o.Active = func() string { return active.Load().(string) }
				o.Secrets = func(string) (string, *view.Error) {
					tc.meanwhile(t, f, &active)
					return "x", nil
				}
			})
			now := time.Now()
			if verr := grant.Save([]grant.Grant{{Target: "pg", Profile: "staging", ProfilePin: f.pin("staging", "pg"),
				Agent: "claude", MaxUses: 1, Issued: now, Expires: now.Add(tc.lasts)}}); verr != nil {
				t.Fatal(verr)
			}
			res := f.call(t, map[string]any{"profile": "staging"})
			if tc.want == itRan {
				if res.IsError || *f.sawHost != "staging.internal" {
					t.Errorf("it did not run: %s", contentText(t, res))
				}
				return
			}
			assertCode(t, res, tc.want)
			if *f.sawHost != "" {
				t.Errorf("it ran on %s", *f.sawHost)
			}
			if e := recorded(t, 1)[0]; e.Code != tc.want || e.Auth != agentlog.Blocked {
				t.Errorf("recorded as %s, %s", e.Code, e.Auth)
			}
			if tc.uses >= 0 && usesSpent(t) != tc.uses {
				t.Errorf("the grant has %d uses spent, want %d", usesSpent(t), tc.uses)
			}
		})
	}
}

// The person said yes to this one call, however long it takes to get ready: no grant stands
// behind it that could be taken back or end. The connection they were shown can still go, and
// they can switch to another environment, which no agent is let out of.
func TestAnApprovedCallOnItsWayIsStoppedByItsConnectionAndNotByAGrant(t *testing.T) {
	for name, tc := range map[string]struct {
		meanwhile  func(t *testing.T, f *profileFixture, active *atomic.Value)
		want, note string
	}{
		"every grant is taken back": {func(t *testing.T, _ *profileFixture, _ *atomic.Value) { revokeAll(t) }, itRan, ""},
		"its profile is aimed elsewhere": {func(t *testing.T, f *profileFixture, _ *atomic.Value) {
			f.rewrite(t, strings.Replace(withALogin, "staging.internal", "elsewhere.internal", 1))
		}, "core.profile.moved", ""},
		"another environment is switched on": {func(_ *testing.T, _ *profileFixture, active *atomic.Value) {
			active.Store("prod")
		}, "core.consent.moved", "another environment was switched on before it started; "},
		"its own environment is switched on": {func(_ *testing.T, _ *profileFixture, active *atomic.Value) {
			active.Store("staging")
		}, itRan, ""},
		"the file that says which one is on is not one rta wrote": {func(_ *testing.T, _ *profileFixture, active *atomic.Value) {
			active.Store(profile.Unverified)
		}, "core.consent.moved", "the file that says which environment is on stopped verifying before it started, " +
			"so no profile is usable — `rta doctor`, then `rta use`; "},
	} {
		t.Run(name, func(t *testing.T) {
			var active atomic.Value
			active.Store("")
			var f *profileFixture
			f = newProfileFixture(t, withALogin, func(o *Options) {
				o.Consent, o.ConsentWait = true, 20*time.Second
				o.Active = func() string { return active.Load().(string) }
				o.Secrets = func(string) (string, *view.Error) {
					tc.meanwhile(t, f, &active)
					return "x", nil
				}
			})
			now := time.Now()
			if verr := grant.Save([]grant.Grant{{Target: "pg.other", Agent: "claude", Issued: now, Expires: now.Add(time.Hour)}}); verr != nil {
				t.Fatal(verr)
			}
			_ = answerWhenAsked(t, true)
			res := f.call(t, map[string]any{"profile": "staging"})
			if tc.want == itRan {
				if res.IsError || *f.sawHost != "staging.internal" {
					t.Errorf("it did not run: %s", contentText(t, res))
				}
				return
			}
			assertCode(t, res, tc.want)
			if *f.sawHost != "" {
				t.Errorf("it ran on %s", *f.sawHost)
			}
			if e := recorded(t, 1)[0]; e.Auth != agentlog.Live ||
				e.Note != tc.note+"the approval was used by this call, and nothing ran on it" {
				t.Errorf("recorded as %s, noted %q", e.Auth, e.Note)
			}
			if told := contentText(t, res); strings.Contains(told, "environment") {
				t.Errorf("the agent is told %s", told)
			}
		})
	}
}

const withALogin = `
profiles:
  staging:
    plugins:
      pg:
        set:
          host: staging.internal
        secrets:
          password: kv:staging-db-password
`

func (f *profileFixture) rewrite(t *testing.T, yaml string) {
	t.Helper()
	if err := writeFile(f.dir+"/config.yaml", yaml); err != nil {
		t.Error(err)
	}
}

func revokeAll(t *testing.T) {
	t.Helper()
	if verr := grant.Save(nil); verr != nil {
		t.Error(verr)
	}
}
