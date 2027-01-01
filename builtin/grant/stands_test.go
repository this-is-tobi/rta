package grant

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/consent"
	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// onlyOneIsWritten has every grant after the first refused, once that took as long as takes.
func onlyOneIsWritten(t *testing.T, takes time.Duration) {
	t.Helper()
	issue, written := issueGrant, false
	t.Cleanup(func() { issueGrant = issue })
	issueGrant = func(held *core.Held, g core.Grant) (*core.Grant, *view.Error) {
		if written {
			time.Sleep(takes)
			return nil, view.Errorf("core.grant.lock", "the grants are in use")
		}
		written = true
		return issue(held, g)
	}
}

// severalGrants is an issuance that writes more than one.
type severalGrants struct {
	setUp func(t *testing.T) (issue func() (view.View, error))
	// lets is a call that the first of the grants lets on, and lacks those that want another.
	lets  func(t *testing.T) consent.Call
	lacks func(t *testing.T) []consent.Call
	// message and hint are those of the refusal where nothing waits.
	message, hint string
}

// onProfile is claude's call of capID on a connection.
func onProfile(t *testing.T, capID, conn string) consent.Call {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	c := waitingFor("claude", capID)
	c.Profile, c.Pin = conn, profile.ConnStampFor(cfg, conn, "db")
	return c
}

func everySeveral() map[string]severalGrants {
	from := func(sf plugin.Surface, takesBack string) severalGrants {
		return severalGrants{
			func(t *testing.T) func() (view.View, error) {
				envSetup(t)
				seq := refusedCall(t, agentlog.Entry{Cap: "kv.rename", Records: []string{"a", "b"}})
				m, verr := Missing(sf, callCatalog, builtIn, noneRefused, int64(seq), "")
				if verr != nil {
					t.Fatal(verr)
				}
				req := plugin.NewRequest(map[string]any{"from": seq, ShownInput: m.Shown()}, false, false).WithSurface(sf)
				return func() (view.View, error) { return allowFrom(req) }
			},
			func(*testing.T) consent.Call { return waitingFor("claude", "kv.rename", "a") },
			func(*testing.T) []consent.Call {
				return []consent.Call{waitingFor("claude", "kv.rename", "b"), waitingFor("claude", "kv.rename", "a", "b")}
			},
			`not every grant was issued: the grants are in use; these stand: claude may call kv\.rename on a for 15m \(until \d\d:\d\d\)`,
			takesBack + " takes it back",
		}
	}
	issuedThen := func(all int, failed string) string {
		return regexp.QuoteMeta(fmt.Sprintf("1 of %d grants issued, then %q failed: the grants are in use", all, failed))
	}
	return map[string]severalGrants{
		"a role": {
			func(t *testing.T) func() (view.View, error) {
				configDir, _ := roleSetup(t)
				ownRole(t, configDir, "  dev:\n    grants:\n      - kv.get\n      - kv.env\n")
				req := issueReq(map[string]any{"role": "dev", "agent": "claude"}, false, false)
				return func() (view.View, error) { return issueH(context.Background(), req) }
			},
			func(*testing.T) consent.Call { return waitingFor("claude", "kv.get", "db-password") },
			func(*testing.T) []consent.Call {
				return []consent.Call{waitingFor("claude", "kv.env"), waitingFor("ci", "kv.get", "db-password")}
			},
			issuedThen(2, "kv.env"), "`rta grant revoke --role dev --agent claude` takes the issued ones back",
		},
		"an environment": {
			func(t *testing.T) func() (view.View, error) {
				envSetup(t)
				req := issueReq(map[string]any{"profile": "staging", "safety": "write", "agent": "claude"}, false, false)
				return func() (view.View, error) { return bundleHandler(req) }
			},
			func(t *testing.T) consent.Call { return onProfile(t, "db.query", "staging") },
			func(t *testing.T) []consent.Call {
				return []consent.Call{onProfile(t, "db.query", "staging/analytics"), onProfile(t, "db.vacuum", "staging")}
			},
			issuedThen(8, "db.query"), "`rta grant revoke --profile staging --agent claude` takes the issued ones back",
		},
		"a refused call":                   from(plugin.SurfaceCLI, "`rta grant revoke kv.rename a --agent claude --exact`"),
		"a refused call, in the interface": from(plugin.SurfaceTUI, "`grant.revoke target=kv.rename scope=a agent=claude exact`"),
	}
}

// A grant that stands lets the calls that wait for it on, whatever became of the grants issued
// with it: the refusal that names it says which, as the receipt does, and of no other.
func TestARefusalSaysWhatTheGrantsThatStandLetOn(t *testing.T) {
	for path, c := range everySeveral() {
		for name, waits := range map[string]struct {
			calls, times int
			// takes is how long the grant that is refused does, as the file of another process's.
			takes time.Duration
			want  string
		}{
			"nothing":              {0, 0, 0, ""},
			"one":                  {1, 1, 0, "1 call that this covers no longer waits:"},
			"one, gone by then":    {1, 1, 4 * consent.PollEvery, "1 call that this covers no longer waits:"},
			"several identical":    {1, 3, 0, "3 calls that this covers no longer wait:"},
			"more than are listed": {consent.MaxEach, 1, 0, fmt.Sprintf("%d calls that this covers no longer wait:", consent.MaxEach)},
		} {
			t.Run(path+"/"+name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					issue := c.setUp(t)
					var lines []string
					for n := range waits.calls {
						call := c.lets(t)
						call.Args = map[string]any{"nth": n}
						if len(call.Scopes) > 0 {
							call.Args["key"] = call.Scopes[0]
						}
						call.Sent = call.Args
						request, _ := servedTimes(t, call, waits.times)
						if waits.times > 1 {
							request += fmt.Sprintf(", %d identical calls", waits.times)
						}
						line := "  claude's " + call.Cap
						if len(call.Scopes) > 0 {
							line += " " + call.Scopes[0] + " (request " + request + ")"
						} else {
							line += fmt.Sprintf(" (request %s) with nth %d", request, n)
						}
						lines = append(lines, line)
						time.Sleep(time.Second)
					}
					var stay []string
					// One agent has no more places than these.
					for _, call := range c.lacks(t)[:min(2, consent.MaxEach-waits.calls)] {
						stay = append(stay, served(t, call))
					}
					if len(lines) > 3 {
						lines = append(lines[:3], fmt.Sprintf("  and %d more", len(lines)-3))
					}
					want := c.message
					if waits.want != "" {
						want += regexp.QuoteMeta("\n" + waits.want + "\n" + strings.Join(lines, "\n"))
					}
					onlyOneIsWritten(t, waits.takes)
					began := time.Now()
					v, err := issue()
					took := time.Since(began)
					if err == nil {
						t.Fatalf("answered %+v, want a refusal", v)
					}
					ve := view.AsError(err, "")
					if !regexp.MustCompile("^" + want + "$").MatchString(ve.Message) {
						t.Errorf("it says\n%s\nwant\n%s", ve.Message, want)
					}
					if ve.Hint != c.hint {
						t.Errorf("the hint is %s\nwant %s", ve.Hint, c.hint)
					}
					if took > waits.takes+2*consent.PollEvery {
						t.Errorf("it took %s", took)
					}
					for _, request := range stay {
						if _, waits := consent.Find(request); !waits || strings.Contains(ve.Message, request) {
							t.Errorf("%s still waits: %v, and the refusal says\n%s", request, waits, ve.Message)
						}
					}
				})
			})
		}
	}
}

// One that the grant covers and that its server did not let on is not said to have gone on.
func TestARefusalDoesNotNameACallThatStays(t *testing.T) {
	for path, c := range everySeveral() {
		t.Run(path, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				issue := c.setUp(t)
				parked(t, c.lets(t))
				onlyOneIsWritten(t, 0)
				if _, err := issue(); !regexp.MustCompile("^" + c.message + "$").MatchString(view.AsError(err, "").Message) {
					t.Errorf("it says %v\nwant %s", err, c.message)
				}
			})
		})
	}
}

// The grant that could not be written would have taken the place of one that stands, which then
// stands as before and lets a call on together with the one that was.
func TestARefusalCountsTheGrantThatWasNotReplaced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		configDir, _ := roleSetup(t)
		ownRole(t, configDir, "  dev:\n    grants:\n      - kv.rename a\n      - kv.rename b\n")
		stood := core.Grant{Target: "kv.rename", Scope: "b", Agent: "claude", Issued: time.Now(), Expires: time.Now().Add(time.Hour)}
		if verr := core.Issue(stood, true); verr != nil {
			t.Fatal(verr)
		}
		request := served(t, waitingFor("claude", "kv.rename", "a", "b"))
		onlyOneIsWritten(t, 0)
		_, err := runIssue(context.Background(), issueReq(map[string]any{"role": "dev", "agent": "claude"}, false, false), callCatalog, builtIn, noneRefused)
		if want := "\n1 call that this covers no longer waits:\n  claude's kv.rename a b (request " + request + ")"; !strings.HasSuffix(view.AsError(err, "").Message, want) {
			t.Errorf("it says %v\nwant at its end%s", err, want)
		}
	})
}

// The next grant can wait for the store until the deadline of a call has passed that the first
// let on: it went on all the same, and is no call whose time was up before anybody looked.
func TestARefusalNamesACallWhoseTimeIsUpByThen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := everySeveral()["a role"]
		issue := c.setUp(t)
		call := c.lets(t)
		call.Args = argsOf(call)
		p, err := consent.Ask(call, 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		p.Gate = gateOf(call)
		answered := make(chan consent.Answer, 1)
		go func() {
			defer p.Close()
			answered <- p.Wait(context.Background())
		}()
		onlyOneIsWritten(t, 5*time.Second)
		_, err = issue()
		if a := <-answered; !a.Allowed || !a.Granted {
			t.Fatalf("the call did not go on by the grant: %+v", a)
		}
		if said := view.AsError(err, "").Message; !strings.Contains(said, "1 call that this covers no longer waits:") || !strings.Contains(said, p.Request.ID) {
			t.Errorf("request %s went on, and the refusal says\n%s", p.Request.ID, said)
		}
	})
}

// The grants of a role are written under one lock, which is let go before the calls that wait are
// looked for: one that goes on by a grant with a number of uses takes its use under the same.
func TestACallGoesOnByACountedGrantOfARole(t *testing.T) {
	for name, refused := range map[string]bool{"issued whole": false, "issued in part": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				configDir, _ := roleSetup(t)
				ownRole(t, configDir, "  dev:\n    grants:\n      - kv.get --max-uses 1\n      - kv.env\n")
				connect(t, "claude")
				request := served(t, waitingFor("claude", "kv.get", "db-password"))
				if refused {
					onlyOneIsWritten(t, 0)
				}
				v, err := issueH(context.Background(), issueReq(map[string]any{"role": "dev", "agent": "claude"}, false, false))
				var said string
				if refused {
					said = fmt.Sprint(err)
				} else if err != nil || len(view.WarningsOf(v)) != 0 {
					t.Fatalf("answered %v, and warns %+v", err, view.WarningsOf(v))
				} else {
					said = "\n" + pair(receipt(v.(view.Sections)), "waiting")
				}
				if want := "\n1 call that this covers no longer waits:\n  claude's kv.get db-password (request " + request + ")"; !strings.HasSuffix(said, want) {
					t.Errorf("it says %s\nwant at its end%s", said, want)
				}
			})
		})
	}
}
