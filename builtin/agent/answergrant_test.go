package agent

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/policy"
	presence "github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The grant a --ttl answer issues stands when the call is released, not some
// time after. The answer was written first, and whoever was waiting read it on
// their next poll: a call that has to know at that moment whether a grant covers
// it was told by how long the file took to write.
func TestAGrantGivenWithAnAnswerStandsWhenTheCallIsReleased(t *testing.T) {
	isolate(t)
	r := park(t, "kv.get", "db-password")
	decided := decide
	t.Cleanup(func() { decide = decided })
	standing := -1
	decide = func(held *consent.Held, id string, allow bool, by string) error {
		grants, verr := grant.Load()
		if verr != nil {
			t.Error(verr)
		}
		standing = len(grants)
		return decided(held, id, allow, by)
	}
	if _, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "15m"}); err != nil {
		t.Fatal(err)
	}
	if standing != 1 {
		t.Fatalf("%d grants stood when the call was released, want the one the answer issues", standing)
	}
}

// A grant issued for a call that then could not be released is said, with the
// call that takes it back, as a role issued the same way is: the answer failed,
// and what it did first still stands.
func TestAGrantIssuedForACallThatCouldNotBeReleasedIsStillReported(t *testing.T) {
	synctest.Test(t, aGrantIssuedForACallNotReleased)
}

func aGrantIssuedForACallNotReleased(t *testing.T) {
	isolate(t)
	r := park(t, "kv.rename", "prod/db", "scratch/db")
	decided := decide
	t.Cleanup(func() { decide = decided })
	decide = func(*consent.Held, string, bool, string) error {
		return errors.New("no request \"" + r.ID + "\" is waiting")
	}

	v, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "15m"})
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "agent.approve.unreleased" {
		t.Fatalf("answered %+v, %v — want agent.approve.unreleased", v, err)
	}
	for _, want := range []string{"kv.rename prod/db scratch/db was not released", "no request",
		"the grants on kv.rename prod/db and kv.rename scratch/db were issued and stand"} {
		if !strings.Contains(ve.Message, want) {
			t.Errorf("message = %q, want it to say %q", ve.Message, want)
		}
	}
	for _, want := range []string{"rta grant revoke kv.rename prod/db --exact", "rta grant revoke kv.rename scratch/db --exact"} {
		if !strings.Contains(ve.Hint, want) {
			t.Errorf("hint = %q, want the call that takes the grant back, %q", ve.Hint, want)
		}
	}
	if grants, verr := grant.Load(); verr != nil || len(grants) != 2 {
		t.Fatalf("grants = %+v, %v — want the two issued", grants, verr)
	}
}

// A confirmation lasts as long as the person reading takes, and so does typing a
// passphrase. A call that stopped waiting meanwhile is not one to issue a grant in
// answer to.
func TestNoGrantIsIssuedForACallThatStoppedWaitingWhileThePersonRead(t *testing.T) {
	isolate(t)
	p, err := consent.Ask(consent.Call{Cap: "kv.get", Safety: "write", Scopes: []string{"db-password"}, Why: "no active grant"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	terminal(t, "y")
	yes := putQuestion
	putQuestion = func(card, prompt string) (string, error) {
		p.Close()
		return yes(card, prompt)
	}
	v, err := allowAt(t, map[string]any{"id": p.Request.ID, "ttl": "15m"}, false, false)
	if err == nil || codeOfErr(t, err) != "agent.request.unknown" {
		t.Fatalf("answered %+v, %v — want agent.request.unknown", v, err)
	}
	if grants, verr := grant.Load(); verr != nil || len(grants) != 0 {
		t.Fatalf("grants = %+v, %v — want none for a call nobody was waiting on", grants, verr)
	}
}

// onAnyGrant is a call's gate that lets it through as soon as a grant stands.
type onAnyGrant struct{}

func (onAnyGrant) Moved() bool { return true }

func (onAnyGrant) Open() (func(), bool) {
	grants, verr := grant.Load()
	return func() {}, verr == nil && len(grants) > 0
}

// A person who approves a call and issues a grant with the answer approved it, and the call
// goes on by that however long the two take to write: let through by the grant in between,
// it was recorded as one nobody had answered, and the answer said the call was gone.
// servedAs is parkedAs for a call that a server waits with, which any grant lets on, and what
// its Wait comes to.
func servedAs(t *testing.T, agent, capID string, records ...string) (string, <-chan consent.Answer) {
	t.Helper()
	return servedTimes(t, 1, agent, capID, records...)
}

// servedTimes is servedAs for n identical calls, which wait on one request.
func servedTimes(t *testing.T, n int, agent, capID string, records ...string) (request string, _ <-chan consent.Answer) {
	t.Helper()
	args := map[string]any{"value": strconv.FormatInt(time.Now().UnixNano(), 10)}
	ctx, stop := context.WithCancel(context.Background())
	var calls sync.WaitGroup
	t.Cleanup(func() { stop(); calls.Wait() })
	answered := make(chan consent.Answer, n)
	for range n {
		p, err := consent.Ask(consent.Call{Cap: capID, Safety: "write", Scopes: records, Agent: agent, Args: args, Sent: args, Why: "no active grant"}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		p.Gate, request = onAnyGrant{}, p.Request.ID
		calls.Go(func() {
			defer p.Close()
			answered <- p.Wait(ctx)
		})
	}
	// The next one is asked later, and is another call.
	time.Sleep(time.Second)
	return request, answered
}

func TestACallApprovedWithAGrantGoesOnByTheApproval(t *testing.T) {
	for name, answer := range map[string]map[string]any{
		"a grant": {"ttl": "15m"},
		"a role":  {"role": "dev"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ownRole(t, roleSetup(t), "  dev:\n    grants:\n      - kv.get\n")
				id, answered := servedAs(t, "claude", "kv.get", "db-password")
				other, _ := servedAs(t, "claude", "kv.get", "db-password")
				decided := decide
				t.Cleanup(func() { decide = decided })
				decide = func(held *consent.Held, id string, allow bool, by string) error {
					time.Sleep(time.Second)
					return decided(held, id, allow, by)
				}
				answer["id"] = id
				began := time.Now()
				v, err := run(t, "agent.approve", answer)
				if err != nil {
					t.Fatal(err)
				}
				if got := <-answered; !got.Allowed || !got.Answered || got.Granted {
					t.Errorf("the call went on by %+v, want the person's own answer", got)
				}
				// The receipt names the call that the grant is an answer to, and not the one
				// answered, and looks for it once the queue is let go: held, it goes nowhere.
				want := "1 other call that this covers no longer waits:\n  claude's kv.get db-password (request " + other + ")"
				if got := goesOnLine(v); got != want || len(view.WarningsOf(v)) != 0 || time.Since(began) > 2*time.Second {
					t.Errorf("after %s the receipt says %q and warns %+v, want %q", time.Since(began), got, view.WarningsOf(v), want)
				}
			})
		})
	}
}

// One that should have gone on and still waits is a warning of the answer, whatever was issued.
func TestAnApprovalWarnsOfACallThatStays(t *testing.T) {
	for name, answer := range map[string]map[string]any{
		"a grant": {"ttl": "15m"},
		"a role":  {"role": "dev"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ownRole(t, roleSetup(t), "  dev:\n    grants:\n      - kv.get\n")
				answer["id"], _ = servedAs(t, "claude", "kv.get", "db-password")
				stays := parkFor(t, "claude")
				v, err := run(t, "agent.approve", answer)
				if err != nil {
					t.Fatal(err)
				}
				if warned := view.WarningsOf(v); len(warned) != 1 || warned[0].Code != "grant.still.waiting" ||
					!strings.HasPrefix(warned[0].Message, "1 other call should have gone on with this and still waits: ") || !strings.Contains(warned[0].Message, stays.ID) {
					t.Errorf("it warns %+v, want of %s", warned, stays.ID)
				}
			})
		})
	}
}

// The grant that was written before an answer that could not be is an answer too, so the call
// runs a moment later: told that it was not released, a person has it asked again. Nor is it
// the only one that the grant is an answer to, and each of the others runs as well.
func TestAnAnswerThatCouldNotBeWrittenSaysWhatBecameOfTheCall(t *testing.T) {
	const line = "\n  claude's kv.get db-password (request "
	// What kept the answer from being written can keep another in the queue as well, so the client is
	// to be connected again only where its server is known to be the reason.
	stuck := func(_ string, others []string) string {
		return "\n1 call should have gone on with this and still waits: claude's kv.get db-password (request " + others[0] + ")"
	}
	behind := func(id string, others []string) string {
		return stuck(id, others) + " — reconnect the client that asked: " +
			"its server goes by the plugins and the guard it started with. `rta doctor` names a server that runs another build of rta"
	}
	for path, c := range map[string]struct {
		answer map[string]any
		stands string
	}{
		"a grant": {map[string]any{"ttl": "15m"}, "the grant on kv.get db-password was issued and stands"},
		"a role":  {map[string]any{"role": "dev"}, "role dev was issued to claude and stands"},
	} {
		for name, waits := range map[string]struct {
			// stays says that no server waits with the call, and stay with the others beside it.
			// times is how many are identical to it, itself among them, and uses how many the
			// role lets on.
			stays, stay         bool
			others, times, uses int
			want                func(id string, others []string) string
			// server is one that is open, no Agent for none.
			server presence.Record
		}{
			"alone": {false, false, 0, 1, 0, func(string, []string) string { return "" }, presence.Record{}},
			"another beside it": {false, false, 1, 1, 0, func(id string, others []string) string {
				return "\n2 calls that this covers no longer wait:" + line + id + ")" + line + others[0] + ")"
			}, presence.Record{}},
			"identical ones": {false, false, 0, 3, 0, func(id string, _ []string) string {
				return "\n3 calls that this covers no longer wait:" + line + id + ", 3 identical calls)"
			}, presence.Record{}},
			"identical ones, and a use for one": {false, false, 0, 3, 1, func(id string, _ []string) string {
				return "\n3 calls that this covers no longer wait; there was room for 1 of them:" + line + id + ", 3 identical calls)"
			}, presence.Record{}},
			"it stays": {true, false, 0, 1, 0, func(string, []string) string { return "" }, presence.Record{}},
			"it stays, and another goes": {true, false, 1, 1, 0, func(_ string, others []string) string {
				return "\n1 of 2 calls that this covers no longer waits:" + line + others[0] + ")"
			}, presence.Record{}},
			"it goes, and another stays":                           {false, true, 1, 1, 0, stuck, presence.Record{}},
			"it stays, and so does another":                        {true, true, 1, 1, 0, stuck, presence.Record{}},
			"another stays, with a server on another build of rta": {false, true, 1, 1, 0, behind, presence.Record{Agent: "claude", Version: "v0.21.1"}},
			"another stays, with one on another build of the plugin": {false, true, 1, 1, 0, behind, presence.Record{Agent: "claude", Version: "v0.22.0",
				Plugins: map[string]string{"kv": strings.Repeat("a", 64)}}},
			"another stays, with one that has another guard":         {false, true, 1, 1, 0, behind, presence.Record{Agent: "claude", Version: "v0.22.0", Guard: "0badc0de"}},
			"another stays, with one that is as this rta is":         {false, true, 1, 1, 0, stuck, presence.Record{Agent: "claude", Version: "v0.22.0"}},
			"another stays, and another agent's is on another build": {false, true, 1, 1, 0, stuck, presence.Record{Agent: "cursor", Version: "v0.21.1"}},
			"as many as one agent has": {false, false, consent.MaxEach - 1, 1, 0, func(id string, others []string) string {
				return fmt.Sprintf("\n%d calls that this covers no longer wait:", consent.MaxEach) + line + id + ")" + line + others[0] + ")" + line + others[1] +
					fmt.Sprintf(")\n  and %d more", consent.MaxEach-3)
			}, presence.Record{}},
		} {
			if waits.uses > 0 && c.answer["role"] == nil {
				continue
			}
			t.Run(path+"/"+name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					entry := "kv.get"
					if waits.uses > 0 {
						entry += " --max-uses " + strconv.Itoa(waits.uses)
					}
					ownRole(t, roleSetup(t), "  dev:\n    grants:\n      - "+entry+"\n")
					if open := waits.server; open.Agent != "" {
						presence.SetSelf("v0.22.0")
						t.Cleanup(func() { presence.SetSelf("") })
						open.ID, open.Since, open.PID = presence.NewID(), time.Now(), 17188
						if err := presence.Start(open); err != nil {
							t.Fatal(err)
						}
					}
					var id string
					if waits.stays {
						id = parkFor(t, "claude").ID
						time.Sleep(time.Second)
					} else {
						id, _ = servedTimes(t, waits.times, "claude", "kv.get", "db-password")
					}
					var others []string
					for range waits.others {
						if waits.stay {
							others = append(others, parkedAs(t, "claude", "", "kv.get", "db-password"))
							continue
						}
						other, _ := servedAs(t, "claude", "kv.get", "db-password")
						others = append(others, other)
					}
					decided := decide
					t.Cleanup(func() { decide = decided })
					decide = func(*consent.Held, string, bool, string) error { return errors.New("no space left on device") }
					answer := maps.Clone(c.answer)
					answer["id"] = id
					_, err := run(t, "agent.approve", answer)
					code, want := "agent.approve.unwritten", "kv.get db-password no longer waits, though the answer to it could not be written: no space left on device; "+c.stands+", and lets on what it covers"
					if waits.stays {
						code, want = "agent.approve.unreleased", "kv.get db-password was not released and still waits: no space left on device; "+c.stands
					}
					want += waits.want(id, others)
					if ve := view.AsError(err, ""); ve.Code != code || ve.Message != want || !strings.Contains(ve.Hint, "rta grant revoke") {
						t.Errorf("it says %s: %s\nwant %s: %s\nwith the hint %s", ve.Code, ve.Message, code, want, ve.Hint)
					}
				})
			})
		}
	}
}

// A queue that nothing can be written in holds the answer and the other calls up alike, whose
// servers are fine: they go on by themselves once it can be.
func TestACallHeldUpByWhatHeldTheAnswerUpHasNoFaultyServer(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes in any directory")
	}
	synctest.Test(t, func(t *testing.T) {
		ownRole(t, roleSetup(t), "  dev:\n    grants:\n      - kv.get\n")
		id := parkedAs(t, "claude", "", "kv.get", "db-password")
		other, answered := servedAs(t, "claude", "kv.get", "token")
		if err := os.Chmod(consent.Dir(), 0o500); err != nil {
			t.Fatal(err)
		}
		writable := func() { _ = os.Chmod(consent.Dir(), 0o700) }
		t.Cleanup(writable)
		_, err := run(t, "agent.approve", map[string]any{"id": id, "role": "dev"})
		ve := view.AsError(err, "")
		if ve.Code != "agent.approve.unreleased" || !strings.HasSuffix(ve.Message, "\n1 call should have gone on with this and still waits: claude's kv.get token (request "+other+")") {
			t.Errorf("it says %s: %s\nwant that the other call still waits, and nothing of its server", ve.Code, ve.Message)
		}
		writable()
		if a := <-answered; !a.Allowed || !a.Granted {
			t.Errorf("the other call came to %+v, want that it went on by the grant", a)
		}
	})
}

// Where the answer was refused for the call being gone, everything can be written and what keeps
// another is its server, as on a receipt.
func TestACallThatStaysWhereTheAnswerCameTooLateHasItsRemedy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ownRole(t, roleSetup(t), "  dev:\n    grants:\n      - kv.get\n")
		id, other := parkedAs(t, "claude", "", "kv.get", "db-password"), parkedAs(t, "claude", "", "kv.get", "token")
		decided := decide
		t.Cleanup(func() { decide = decided })
		decide = func(held *consent.Held, id string, allow bool, by string) error {
			files, err := filepath.Glob(filepath.Join(consent.Dir(), id+".*"))
			if err != nil || len(files) != 1 {
				t.Fatalf("the call waits as %v, %v", files, err)
			}
			if err := os.Remove(files[0]); err != nil {
				t.Fatal(err)
			}
			return decided(held, id, allow, by)
		}
		_, err := run(t, "agent.approve", map[string]any{"id": id, "role": "dev"})
		if ve := view.AsError(err, ""); !strings.Contains(ve.Message, "kv.get token (request "+other+") — reconnect the client that asked: ") {
			t.Errorf("it says %s: %s\nwant what to do about the other call", ve.Code, ve.Message)
		}
	})
}

// laterGate is onAnyGrant of a server that is held up until from.
type laterGate struct{ from time.Time }

func (laterGate) Moved() bool { return true }

func (g laterGate) Open() (func(), bool) {
	if time.Now().Before(g.from) {
		return nil, false
	}
	return onAnyGrant{}.Open()
}

// The refusal says of the call what is so as it is written, and nobody reads that a call was
// not released which runs: not of one that went on late, and of one that still waits that it
// does, since what was issued may let it on yet.
func TestAnAnswerThatCouldNotBeWrittenSaysWhereTheCallIsByThen(t *testing.T) {
	for name, tc := range map[string]struct {
		late time.Duration
		want string
	}{
		"it goes on late":          {8 * consent.PollEvery, "kv.get db-password no longer waits, though the answer to it could not be written: "},
		"later than anybody looks": {30 * consent.PollEvery, "kv.get db-password was not released and still waits: "},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ownRole(t, roleSetup(t), "  dev:\n    grants:\n      - kv.get\n")
				p, err := consent.Ask(consent.Call{Cap: "kv.get", Safety: "write", Scopes: []string{"db-password"}, Agent: "claude", Why: "no active grant"}, time.Minute)
				if err != nil {
					t.Fatal(err)
				}
				began := time.Now()
				p.Gate = laterGate{began.Add(tc.late)}
				var calls sync.WaitGroup
				defer calls.Wait()
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				calls.Go(func() { defer p.Close(); p.Wait(ctx) })
				decided := decide
				t.Cleanup(func() { decide = decided })
				decide = func(*consent.Held, string, bool, string) error { return errors.New("no space left on device") }
				_, err = run(t, "agent.approve", map[string]any{"id": p.Request.ID, "ttl": "15m"})
				if ve := view.AsError(err, ""); !strings.HasPrefix(ve.Message, tc.want) {
					t.Errorf("it says %s\nwant %s…", ve.Message, tc.want)
				}
				if took := time.Since(began); took > 12*consent.PollEvery {
					t.Errorf("a refusal took %s", took)
				}
			})
		})
	}
}

// The answer whose grants were not all issued is a receipt with a warning, and says of the calls
// that wait what the one with all of them says.
func TestAnAnswerWithSomeOfItsGrantsSaysWhatTheyLetOn(t *testing.T) {
	for name, waits := range map[string]struct {
		times int
		want  string
	}{
		"nothing waits":  {0, ""},
		"one":            {1, "1 other call that this covers no longer waits:\n  claude's kv.rename a (request %s)"},
		"identical ones": {3, "3 other calls that this covers no longer wait:\n  claude's kv.rename a (request %s, 3 identical calls)"},
	} {
		for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI} {
			t.Run(name+"/"+string(sf), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					isolate(t)
					id, _ := servedAs(t, "claude", "kv.rename", "a", "b")
					want := waits.want
					if waits.times > 0 {
						other, _ := servedTimes(t, waits.times, "claude", "kv.rename", "a")
						want = fmt.Sprintf(waits.want, other)
					}
					issue := issueGrant
					t.Cleanup(func() { issueGrant = issue })
					issueGrant = func(held *grant.Held, g grant.Grant) (*grant.Grant, *view.Error) {
						if g.Scope != "a" {
							return nil, view.Errorf("core.grant.full", "no room for another")
						}
						return issue(held, g)
					}
					c := capability(t, "agent.approve")
					v, err := c.Run(t.Context(), plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: map[string]any{"id": id, "ttl": "15m"}}), false, false).WithSurface(sf))
					if err != nil {
						t.Fatal(err)
					}
					if warned := view.WarningsOf(v); len(warned) != 1 || warned[0].Message != "not every grant was issued: no room for another" {
						t.Errorf("it warns %+v", warned)
					}
					if got := goesOnLine(v); got != want {
						t.Errorf("it says\n%s\nwant\n%s", got, want)
					}
				})
			})
		}
	}
}

// A grant can fail and then the answer too. A person told only of the grant that stands takes the
// next such call for allowed, and it is asked about again.
func TestAnAnswerThatCouldNotBeWrittenNamesTheGrantThatWasNotIssued(t *testing.T) {
	isolate(t)
	id := parkedAs(t, "claude", "", "kv.rename", "a", "b")
	issue, decided := issueGrant, decide
	t.Cleanup(func() { issueGrant, decide = issue, decided })
	issueGrant = func(held *grant.Held, g grant.Grant) (*grant.Grant, *view.Error) {
		if g.Scope != "a" {
			return nil, view.Errorf("core.grant.full", "no room for another")
		}
		return issue(held, g)
	}
	decide = func(*consent.Held, string, bool, string) error { return errors.New("no space left on device") }

	_, err := run(t, "agent.approve", map[string]any{"id": id, "ttl": "15m"})

	const want = "kv.rename a b was not released and still waits: no space left on device; " +
		"not every grant was issued: no room for another; the grant on kv.rename a was issued and stands"
	if ve := view.AsError(err, ""); ve.Code != "agent.approve.unreleased" || ve.Message != want || !strings.Contains(ve.Hint, "rta grant revoke") {
		t.Errorf("it says %s: %s\nwant %s\nwith the hint %s", ve.Code, ve.Message, want, ve.Hint)
	}
}

// A role that is issued in part beside an answer leaves the call unanswered, and waiting like any
// other for what stands of it: whoever is told that the role failed is told which calls ran.
func TestARoleIssuedInPartSaysWhatItLetOn(t *testing.T) {
	const line = "\n  claude's kv.get db-password (request "
	for name, waits := range map[string]struct {
		stays         bool
		others, times int
		want          func(id string, others []string) string
	}{
		"nothing goes on": {true, 0, 1, func(string, []string) string { return "" }},
		"the call itself": {false, 0, 1, func(id string, _ []string) string {
			return "\n1 call that this covers no longer waits:" + line + id + ")"
		}},
		"identical ones": {false, 0, 3, func(id string, _ []string) string {
			return "\n3 calls that this covers no longer wait:" + line + id + ", 3 identical calls)"
		}},
		"another, and it stays": {true, 1, 1, func(_ string, others []string) string {
			return "\n1 of 2 calls that this covers no longer waits:" + line + others[0] + ")"
		}},
	} {
		for sf, back := range map[plugin.Surface]string{
			plugin.SurfaceCLI: "`rta grant revoke --role dev --agent claude`",
			plugin.SurfaceTUI: "`grant.revoke role=dev agent=claude`",
		} {
			t.Run(name+"/"+string(sf), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					ownRole(t, roleSetup(t), "  dev:\n    grants:\n      - kv.get\n      - kv.set\n")
					var id string
					if waits.stays {
						id = parkFor(t, "claude").ID
						time.Sleep(time.Second)
					} else {
						id, _ = servedTimes(t, waits.times, "claude", "kv.get", "db-password")
					}
					var others []string
					for range waits.others {
						other, _ := servedAs(t, "claude", "kv.get", "db-password")
						others = append(others, other)
					}
					lacks, err := consent.Ask(consent.Call{Cap: "kv.set", Safety: "write", Agent: "claude", Why: "no active grant"}, time.Minute)
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(lacks.Close)
					forbiddenMeanwhile(t, "kv.set")
					c := capability(t, "agent.approve")
					_, err = c.Run(t.Context(), plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: map[string]any{"id": id, "role": "dev"}}), false, false).WithSurface(sf))
					ve := view.AsError(err, "")
					said, went, _ := strings.Cut(ve.Message, "\n")
					if ve.Code != "grant.policy.refused" || !strings.HasPrefix(said, `1 of 2 grants issued, then "kv.set" failed: "kv.set" is not grantable here`) || ve.Hint != back+" takes the issued ones back" {
						t.Errorf("it says %+v", ve)
					}
					if want := waits.want(id, others); went != strings.TrimPrefix(want, "\n") {
						t.Errorf("of the calls that wait it says\n%s\nwant%s", went, want)
					}
				})
			})
		}
	}
}

// forbiddenMeanwhile has the team's policy, which is pulled in another terminal, forbid target
// while the first grant of an issuance is written: that one waits for the file, which is let go
// once the policy is there, and the grant on target is refused after it.
func forbiddenMeanwhile(t *testing.T, target string) {
	t.Helper()
	release, err := filelock.Acquire(filepath.Join(paths.Data(), "grants.json.lock"), filelock.DefaultStale, filelock.DefaultRetry, filelock.DefaultTimeout)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(time.Millisecond)
		if err := os.WriteFile(policy.RepoFile, []byte("never: ["+target+"]\n"), 0o600); err != nil {
			t.Error(err)
		}
		release()
	}()
}

func goesOnLine(v view.View) string {
	switch v := v.(type) {
	case view.KeyValue:
		return pairValue(v, "waiting")
	case view.Sections:
		for _, item := range v.Items {
			if got := goesOnLine(item.View); got != "" {
				return got
			}
		}
	}
	return ""
}

// The queue is a screen that stays open for days, and the server that asks may have started with
// another build of the plugin than the one a grant issued there is for: it goes on asking, and the
// answer said that it would not.
func TestAnApprovalWarnsOfAServerThatItsGrantIsNotFor(t *testing.T) {
	for name, c := range map[string]struct {
		answer map[string]any
		warned bool
	}{
		"a grant":        {map[string]any{"ttl": "15m"}, true},
		"this call only": {map[string]any{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			if err := presence.Start(presence.Record{ID: presence.NewID(), Agent: "claude", Since: time.Now(), PID: 4242,
				Plugins: map[string]string{"kv": strings.Repeat("a", 64)}}); err != nil {
				t.Fatal(err)
			}
			c.answer["id"] = parkFor(t, "claude").ID
			v, err := run(t, "agent.approve", c.answer)
			if err != nil {
				t.Fatal(err)
			}
			warned := view.WarningsOf(v)
			if !c.warned {
				if len(warned) != 0 {
					t.Errorf("it warns %+v of an answer that issued nothing", warned)
				}
				return
			}
			if len(warned) != 1 || warned[0].Code != "core.grant.older.plugin" || warned[0].Hint != "reconnect the client: claude (pid 4242, kv)" {
				t.Errorf("it warns %+v, want of the server that has another build", warned)
			}
		})
	}
}

// And of a server on another build of rta itself, in the words of grant issue: the grant is listed
// as good, and that server can refuse the call it is for. A dry run says it as well, before
// anything is issued. A yes to one call depends on no grant, and one that issues none names none.
func TestAnApprovalWarnsOfAnOlderServerBesideTheGrantItIssues(t *testing.T) {
	want := view.Error{
		Code: "core.grant.older.server",
		Message: "1 server is open on another build of rta, and a server decides by the build it started with, " +
			"so a grant listed here can still be refused",
		Hint:     "reconnect the client: claude (pid 17188)",
		Advisory: true,
	}
	for name, c := range map[string]struct {
		ttl  string
		want []view.Error
	}{
		"a grant":        {"15m", []view.Error{want}},
		"this call only": {"", nil},
	} {
		for _, dry := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, dry run %v", name, dry), func(t *testing.T) {
				isolate(t)
				presence.SetSelf("v0.22.0")
				t.Cleanup(func() { presence.SetSelf("") })
				if err := presence.Start(presence.Record{ID: presence.NewID(), Agent: "claude", Since: time.Now(), PID: 17188, Version: "v0.21.1"}); err != nil {
					t.Fatal(err)
				}
				approve := capability(t, "agent.approve")
				values := map[string]any{"id": parkedAs(t, "claude", "", "kv.get", "db-password"), "ttl": c.ttl}
				v, err := approve.Run(t.Context(), plugin.NewRequest(
					plugin.Resolve(approve, plugin.Inputs{Caller: values}), dry, false).WithSurface(plugin.SurfaceCLI))
				if err != nil {
					t.Fatal(err)
				}
				if got := view.WarningsOf(v); !slices.EqualFunc(got, c.want, func(a, b view.Error) bool { return reflect.DeepEqual(a, b) }) {
					t.Errorf("it warns\n%+v, want\n%+v", got, c.want)
				}
			})
		}
	}
}
