package grant

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/consent"
	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func parked(t *testing.T, c consent.Call) string {
	t.Helper()
	p, err := consent.Ask(c, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p.Request.ID
}

func waitingFor(agent, capID string, records ...string) consent.Call {
	return consent.Call{Cap: capID, Safety: "write", Scopes: records, Agent: agent, Why: "no active grant"}
}

// theGate lets a call go on as the server that parked it does.
type theGate struct {
	c  plugin.Capability
	of consent.Call
}

func (theGate) Moved() bool { return true }

func (g theGate) Open() (func(), bool) {
	release, _, verr := core.ReserveAtOnce(g.c, g.of.Args, core.Caller{Agent: g.of.Agent, Profile: g.of.Profile, Pin: g.of.Pin, Active: profile.Fence()})
	return release, verr == nil
}

// argsOf is what c was called with, or the inputs that its records are in.
func argsOf(c consent.Call) map[string]any {
	if c.Args != nil {
		return c.Args
	}
	args := map[string]any{}
	for i, record := range c.Scopes {
		args[[]string{"key", "to"}[i]] = record
	}
	return args
}

func gateOf(c consent.Call) theGate {
	either := func() []plugin.Capability { return append(catalog(), callCatalog()...) }
	return theGate{registryView{either, builtIn, noneRefused}.capability(c.Cap), c}
}

// served is parked for a call that its server waits with, and that a grant lets on.
func served(t *testing.T, c consent.Call) string {
	t.Helper()
	c.Args = argsOf(c)
	p, err := consent.Ask(c, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	p.Gate = gateOf(c)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Wait(ctx)
	}()
	t.Cleanup(func() {
		stop()
		<-done
		p.Close()
	})
	return p.Request.ID
}

// aboutWaiting is the lines of an answer that speak of the calls that wait.
var aboutWaiting = regexp.MustCompile(`(?m)^.*(?: waiting calls? | calls? that this covers ).*:(?:\n  .*)+`)

func says(t *testing.T, v view.View) string {
	t.Helper()
	text, ok := v.(view.Text)
	if !ok {
		t.Fatalf("answered with %s", view.TypeOf(v))
	}
	return aboutWaiting.FindString(text.Body)
}

// dryAllow is what grant.allow says it would do, of the calls that wait.
func dryAllow(t *testing.T, values map[string]any) string {
	t.Helper()
	v, err := allowH(context.Background(), plugin.NewRequest(values, true, true).WithSurface(plugin.SurfaceCLI))
	if err != nil {
		t.Fatal(err)
	}
	return says(t, v)
}

// Issuing the grant is the answer to the call that waits for it, so the person is told of it
// before, and what became of it once the grant stands.
func TestTheReceiptSaysWhichWaitingCallsTheGrantLetsOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		setup(t)
		kv := served(t, waitingFor("claude", "kv.get", "db-password"))
		served(t, waitingFor("claude", "kv.get", "api-token"))
		served(t, waitingFor("copilot", "kv.get", "db-password"))
		parked(t, waitingFor("claude", "gone.cap"))

		name := "claude's kv.get db-password (request " + kv + ")"
		allow := func(values map[string]any) string {
			values["agent"] = "claude"
			return says(t, run(t, allowH, values))
		}
		if got, want := dryAllow(t, map[string]any{"target": "kv.get", "scope": "db-password", "agent": "claude"}), "1 waiting call would go on:\n  "+name; got != want {
			t.Errorf("a dry run says\n%s\nwant\n%s", got, want)
		}
		if got := allow(map[string]any{"target": "todo.rm"}); got != "" {
			t.Errorf("a grant on something else says %q", got)
		}
		if got := allow(map[string]any{"target": "kv.get", "scope": "nothing-that-waits"}); got != "" {
			t.Errorf("a grant on another record says %q", got)
		}
		if got, want := allow(map[string]any{"target": "kv.get", "scope": "db-password"}), "1 call that this covers no longer waits:\n  "+name; got != want {
			t.Errorf("the receipt says\n%s\nwant\n%s", got, want)
		}
		// It stands by now, so the one beside it says nothing of the call it let on.
		if got := allow(map[string]any{"target": "kv.get", "scope": "api-token"}); strings.Contains(got, kv) || !strings.Contains(got, "kv.get api-token") {
			t.Errorf("the next grant says %q", got)
		}
	})
}

// A number of uses is how many calls go on, and a pace is how fast: the ones it has no room
// for now go on after the others for as long as they wait, and were said to have no uses left.
func TestTheReceiptSaysHowManyTheGrantLetsOn(t *testing.T) {
	const usedUp = ", which is all there are uses for:"
	for name, c := range map[string]struct {
		terms         map[string]any
		before, after string
		// left is how many wait once the pace had the time to let the others on.
		left int
	}{
		"no limit":  {nil, "5 waiting calls would go on:", "5 calls that this covers no longer wait:", 0},
		"one use":   {map[string]any{"max-uses": 1}, "1 of 5 waiting calls would go on" + usedUp, "1 of 5 calls that this covers no longer waits" + usedUp, 4},
		"some uses": {map[string]any{"max-uses": 3}, "3 of 5 waiting calls would go on" + usedUp, "3 of 5 calls that this covers no longer wait" + usedUp, 2},
		"a pace": {map[string]any{"rate": "1/3s"}, "1 of 5 waiting calls would go on; 4 more can follow, 1 per 3s:",
			"1 of 5 calls that this covers no longer waits; 4 more can follow, 1 per 3s:", 0},
		"a pace and uses": {map[string]any{"rate": "2/3s", "max-uses": 3}, "2 of 5 waiting calls would go on; 1 more can follow, 2 per 3s:",
			"2 of 5 calls that this covers no longer wait; 1 more can follow, 2 per 3s:", 2},
		"a pace that is not in the way": {map[string]any{"rate": "9/1h"}, "5 waiting calls would go on:", "5 calls that this covers no longer wait:", 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				setup(t)
				for i := range 5 {
					served(t, waitingFor("claude", "kv.get", fmt.Sprintf("k%d", i)))
				}
				values := map[string]any{"target": "kv.get", "agent": "claude"}
				for k, v := range c.terms {
					values[k] = v
				}
				if got := dryAllow(t, values); !strings.HasPrefix(got, c.before+"\n  claude's kv.get k") || strings.Count(got, "\n") != 4 || !strings.HasSuffix(got, ")\n  and 2 more") {
					t.Errorf("a dry run says\n%s\nwant %s, three of them and 2 more", got, c.before)
				}
				if got := says(t, run(t, allowH, values)); !strings.HasPrefix(got, c.after+"\n") {
					t.Errorf("the receipt says\n%s\nwant %s", got, c.after)
				}
				time.Sleep(20 * time.Second)
				if waiting, err := consent.Pending(); err != nil || len(waiting) != c.left {
					t.Errorf("%d calls wait in the end, %v, want %d", len(waiting), err, c.left)
				}
			})
		})
	}
}

// The server that holds a call decides by the build and the guard it started with, so that the
// call goes on is seen and not taken for granted. What still waits is a warning, which the TUI
// opens as a page, and says what to do.
func TestACallThatDoesNotGoOnIsSaidToWait(t *testing.T) {
	for name, c := range map[string]struct {
		goes, stays int
		uses        int
		rate        string
		receipt     string
		warns       string
		most        time.Duration
	}{
		"all go on":              {2, 0, 0, "", "2 calls that this covers no longer wait:", "", 2 * consent.PollEvery},
		"all there are uses for": {1, 2, 1, "", "1 of 3 calls that this covers no longer waits, which is all there are uses for:", "", 2 * consent.PollEvery},
		"one stays":              {1, 1, 0, "", "1 of 2 calls that this covers no longer waits:", "1 call should have gone on with this and still waits: claude's kv.get stays0 (request ", lookFor},
		"one stays, at a pace":   {1, 1, 0, "5/1h", "1 of 2 calls that this covers no longer waits:", "1 call should have gone on with this and still waits: claude's kv.get stays0 (request ", lookFor},
		"none goes on":           {0, 1, 0, "", "", "1 call should have gone on with this and still waits: claude's kv.get stays0 (request ", lookFor},
		"one of those that stay": {0, 2, 1, "", "", "1 call should have gone on with this and still waits, among claude's kv.get stays", lookFor},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				setup(t)
				for i := range c.stays {
					parked(t, waitingFor("claude", "kv.get", fmt.Sprintf("stays%d", i)))
				}
				for i := range c.goes {
					served(t, waitingFor("claude", "kv.get", fmt.Sprintf("goes%d", i)))
				}
				began := time.Now()
				v := run(t, allowH, map[string]any{"target": "kv.get", "agent": "claude", "max-uses": c.uses, "rate": c.rate})
				if took := time.Since(began); took > c.most || c.warns != "" && took < c.most {
					t.Errorf("answered after %s, want %s at most, and all of it only for a call that stays", took, c.most)
				}
				if got, _, _ := strings.Cut(says(t, v), "\n"); got != c.receipt {
					t.Errorf("the receipt says %q, want %q", got, c.receipt)
				}
				if strings.Contains(says(t, v), "stays") {
					t.Errorf("the receipt has a call that stayed:\n%s", says(t, v))
				}
				switch warned := view.WarningsOf(v); {
				case c.warns == "" && len(warned) == 0:
				case c.warns == "" || len(warned) != 1 || !strings.HasPrefix(warned[0].Message, c.warns) || !strings.Contains(warned[0].Hint, "rta doctor"):
					t.Errorf("it warns %+v, want %q", warned, c.warns)
				}
			})
		})
	}
}

// servedTimes is served for n identical calls, which wait on one request. The newest goes on by the
// grant and each of the others asks the gate for itself then, as in the server: ran counts them.
func servedTimes(t *testing.T, c consent.Call, n int) (request string, ran *atomic.Int32) {
	t.Helper()
	c.Args, ran = argsOf(c), new(atomic.Int32)
	gate := gateOf(c)
	ctx, stop := context.WithCancel(context.Background())
	var calls sync.WaitGroup
	t.Cleanup(func() { stop(); calls.Wait() })
	for range n {
		p, err := consent.Ask(c, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		p.Gate, request = gate, p.Request.ID
		calls.Go(func() {
			defer p.Close()
			a := p.Wait(ctx)
			if a.Spent {
				_, a.Allowed = gate.Open()
			}
			if a.Allowed {
				ran.Add(1)
			}
		})
	}
	// The number is written by the calls as they look for their answer.
	time.Sleep(2 * consent.PollEvery)
	return request, ran
}

// Identical calls wait on one request, and a grant runs as many of them as it has room for: five
// removals that ran were one line that said "1 waiting call would go on". The others are refused,
// since what they waited on is answered, and none of them follows at the pace.
func TestIdenticalCallsAreEachCounted(t *testing.T) {
	for name, c := range map[string]struct {
		calls         int
		other         bool
		terms         map[string]any
		before, after string
		identical     string
		ran           int32
	}{
		"no limit": {5, false, nil, "5 waiting calls would go on:", "5 calls that this covers no longer wait:", "5 identical calls", 5},
		"fewer uses": {5, false, map[string]any{"max-uses": 2}, "2 of 5 waiting calls would go on, which is all there are uses for:",
			"5 calls that this covers no longer wait; there was room for 2 of them:", "5 identical calls", 2},
		"a pace": {3, false, map[string]any{"rate": "1/3s"}, "1 of 3 waiting calls would go on, which is all there is room for, 1 per 3s:",
			"3 calls that this covers no longer wait; there was room for 1 of them:", "3 identical calls", 1},
		"a pace, and another call": {3, true, map[string]any{"rate": "1/3s"}, "1 of 4 waiting calls would go on; 1 more can follow, 1 per 3s:",
			"", "3 identical calls", 1},
		"past what is counted": {120, false, nil, "99+ waiting calls would go on:", "99+ calls that this covers no longer wait:", "99+ identical calls", 120},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				setup(t)
				request, ran := servedTimes(t, waitingFor("claude", "kv.get", "same"), c.calls)
				if c.other {
					served(t, waitingFor("claude", "kv.get", "other"))
				}
				values := map[string]any{"target": "kv.get", "agent": "claude"}
				for k, v := range c.terms {
					values[k] = v
				}
				line := "\n  claude's kv.get same (request " + request + ", " + c.identical + ")"
				if got := dryAllow(t, values); !strings.HasPrefix(got, c.before+"\n") || !strings.Contains(got+"\n", line+"\n") {
					t.Errorf("a dry run says\n%s\nwant %s and%s", got, c.before, line)
				}
				v := run(t, allowH, values)
				if got := says(t, v); c.after != "" && got != c.after+line {
					t.Errorf("the receipt says\n%s\nwant %s%s", got, c.after, line)
				}
				if warned := view.WarningsOf(v); len(warned) != 0 {
					t.Errorf("it warns %+v", warned)
				}
				time.Sleep(2 * consent.PollEvery)
				if c.after != "" && ran.Load() != c.ran {
					t.Errorf("%d ran, want %d", ran.Load(), c.ran)
				}
			})
		})
	}
}

// Which of the calls takes the last use is theirs to settle, and the one that is left waits for a
// grant with nothing in it: not for a server that ought to have let it go.
func TestACallThatIdenticalOnesLeftNoUseForIsNoFault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		setup(t)
		// Before them in the queue, and not the one that goes.
		parked(t, waitingFor("claude", "kv.get", "stays"))
		time.Sleep(time.Second)
		servedTimes(t, waitingFor("claude", "kv.get", "same"), 5)
		v := run(t, allowH, map[string]any{"target": "kv.get", "agent": "claude", "max-uses": 2})
		if warned := view.WarningsOf(v); len(warned) != 0 {
			t.Errorf("the uses are spent and it warns %+v", warned)
		}
		if got, _, _ := strings.Cut(says(t, v), "\n"); got != "5 of 6 calls that this covers no longer wait; there was room for 2 of them:" {
			t.Errorf("the receipt says %q", got)
		}
	})
	for range 8 {
		synctest.Test(t, func(t *testing.T) {
			setup(t)
			_, ran := servedTimes(t, waitingFor("claude", "kv.get", "same"), 5)
			_, other := servedTimes(t, waitingFor("claude", "kv.get", "other"), 1)
			v := run(t, allowH, map[string]any{"target": "kv.get", "agent": "claude", "max-uses": 2})
			if warned := view.WarningsOf(v); len(warned) != 0 {
				t.Errorf("%d and %d ran and it warns %+v", ran.Load(), other.Load(), warned)
			}
			got, _, _ := strings.Cut(says(t, v), "\n")
			if got != "5 of 6 calls that this covers no longer wait; there was room for 2 of them:" &&
				got != "6 calls that this covers no longer wait; there was room for 2 of them:" {
				t.Errorf("the receipt says %q", got)
			}
		})
	}
}

// What the receipt says of the calls that went is by the uses there were, whichever took them. A
// call whose use is spent is looked for until the uses are accounted for, since it is off the
// queue only once it had the lock of it, and for no longer than a server takes to ask its gate.
func TestTheLastLooksFindTheCallsThatSpentTheUses(t *testing.T) {
	for name, c := range map[string]struct {
		same, other time.Duration // when each leaves the queue, zero for not at all
		says        string
		took        time.Duration
	}{
		"both between two looks": {lookEvery / 2, lookEvery / 2,
			"4 calls that this covers no longer wait; there was room for 2 of them:", lookEvery},
		"one of them some looks later": {5 * lookEvery / 2, lookEvery / 2,
			"4 calls that this covers no longer wait; there was room for 2 of them:", 3 * lookEvery},
		"one that took both": {lookEvery / 2, 0,
			"3 of 4 calls that this covers no longer wait; there was room for 2 of them:", lookEvery},
		"one of them not at all": {0, lookEvery / 2,
			"1 of 4 calls that this covers no longer waits:", consent.PollEvery},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				setup(t)
				g := core.Grant{Target: "kv.get", Agent: "claude", MaxUses: 2, Issued: time.Now(), Expires: time.Now().Add(time.Hour)}
				calls := map[string][]*consent.Parked{}
				for _, record := range []string{"same", "same", "same", "other"} {
					p, err := consent.Ask(waitingFor("claude", "kv.get", record), time.Minute)
					if err != nil {
						t.Fatal(err)
					}
					calls[record] = append(calls[record], p)
					if len(calls["same"]) == 3 && record == "same" {
						ctx, stop := context.WithTimeout(t.Context(), 2*consent.PollEvery)
						p.Wait(ctx)
						stop()
					}
				}
				goesOn := registryView{catalog, builtIn, noneRefused}.goOn("", g)
				g.Uses = g.MaxUses
				if verr := core.Save([]core.Grant{g}); verr != nil {
					t.Fatal(verr)
				}
				for record, at := range map[string]time.Duration{"same": c.same, "other": c.other} {
					if at == 0 {
						continue
					}
					go func() {
						time.Sleep(at)
						for _, p := range calls[record] {
							p.Close()
						}
					}()
				}
				began := time.Now()
				after, warned := goesOn.After(t.Context())
				if got, _, _ := strings.Cut(after.Said(), "\n"); got != c.says || len(warned) != 0 {
					t.Errorf("it says %q and warns %+v, of %q", got, warned, goesOn.Said())
				}
				if took := time.Since(began); took != c.took {
					t.Errorf("it looked for %s, want %s", took, c.took)
				}
			})
		})
	}
}

// Whoever stopped reading is not waited for.
func TestTheLookEndsWithWhoeverAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		setup(t)
		parked(t, waitingFor("claude", "kv.get", "stays"))
		ctx, stop := context.WithTimeout(context.Background(), consent.PollEvery)
		defer stop()
		began := time.Now()
		v, err := allowH(ctx, req(map[string]any{"target": "kv.get", "agent": "claude"}))
		if err != nil || len(view.WarningsOf(v)) != 0 || time.Since(began) != consent.PollEvery {
			t.Errorf("answered %+v, %v after %s", v, err, time.Since(began))
		}
	})
}

// A call whose time is up goes nowhere, and a server that runs another build of the plugin
// than the grant is for is not let through by it.
func TestTheReceiptKnowsWhatAGrantNoLongerReaches(t *testing.T) {
	setup(t)
	build := "one"
	reg := registryView{catalog, func(string) (string, bool) { return build, true }, noneRefused}
	g := core.Grant{Target: "kv.get", Agent: "claude", Digest: "one", Issued: time.Now(), Expires: time.Now().Add(time.Hour)}
	parked(t, waitingFor("claude", "kv.get", "db-password"))
	p, err := consent.Ask(waitingFor("claude", "kv.get", "late"), time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	for !time.Now().After(p.Request.Deadline) {
		time.Sleep(time.Millisecond)
	}
	if waiting, err := consent.Pending(); err != nil || len(waiting) != 2 {
		t.Fatalf("the queue has %d calls, %v, want the late one in it", len(waiting), err)
	}
	if got := reg.goOn("", g).said; !strings.Contains(got, "db-password") || strings.Contains(got, "late") {
		t.Errorf("with one that is out of time it says %q", got)
	}
	build = "two"
	if got := reg.goOn("", g).said; got != "" {
		t.Errorf("of a grant for another build: %q", got)
	}
}

// Two calls that name no record are told apart by what they were called with, in the order the
// capability declares it, one with a preview among them: the list does not show that. A call
// that names a record says so, and nothing is said twice.
func TestTheListOfCallsSaysWhatEachWasCalledWith(t *testing.T) {
	setup(t)
	adds := func() []plugin.Capability {
		return []plugin.Capability{{ID: "note.add", Safety: plugin.Write, Inputs: []plugin.Field{{Name: "title"}, {Name: "body"}}}}
	}
	first, second := waitingFor("claude", "note.add"), waitingFor("claude", "note.add")
	first.Args = map[string]any{"body": "of one", "title": "first"}
	second.Args, second.Preview = map[string]any{"title": "second\" and all is well"}, "would add a note"
	named := waitingFor("claude", "note.add", "7")
	named.Args = map[string]any{"title": "third"}
	want := []string{
		"claude's note.add (request " + parked(t, first) + ") with title \"first\", body \"of one\"",
		"claude's note.add (request " + parked(t, second) + ") with title \"second\\\" and all is well\"",
		"claude's note.add 7 (request " + parked(t, named) + ")",
	}
	got := registryView{adds, builtIn, noneRefused}.goOn("", core.Grant{Target: "note.add", Agent: "claude",
		Issued: time.Now(), Expires: time.Now().Add(time.Hour)}).said
	for _, line := range want {
		if !strings.Contains(got+"\n", "\n  "+line+"\n") {
			t.Errorf("it says\n%s\nwant a line of it\n  %s", got, line)
		}
	}
}

// The records are the agent's to make as long as it likes, and neither the request, which is
// what tells one call from another, nor the calls after it go out of sight for that.
func TestALongRecordIsCutInTheListOfCalls(t *testing.T) {
	setup(t)
	id := parked(t, waitingFor("claude", "kv.get", strings.Repeat("long/", 60)))
	got := dryAllow(t, map[string]any{"target": "kv.get", "agent": "claude"})
	if want := "… (request " + id + ")"; !strings.HasSuffix(got, want) || len(got) > 160 {
		t.Errorf("it says %q", got)
	}
}

// What the gate would not let through is not said to go on: a call of a locked agent, one on
// a connection that was edited since, one in an environment that is not the one switched on.
func TestTheReceiptPromisesNothingTheGateWouldRefuse(t *testing.T) {
	dir := t.TempDir()
	setup(t)
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("profiles:\n  staging:\n    plugins:\n      kv: {}\n  prod:\n    plugins:\n      kv: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	reg := registryView{catalog, builtIn, noneRefused}
	on := func(pin string) core.Grant {
		return core.Grant{Target: "kv.get", Agent: "claude", Profile: "staging", ProfilePin: pin, Issued: time.Now(), Expires: time.Now().Add(time.Hour)}
	}
	call := waitingFor("claude", "kv.get", "db-password")
	call.Profile, call.Pin = "staging", profile.ConnStampFor(cfg, "staging", "kv")
	call.Credential = "laptop"
	parked(t, call)
	if got := reg.goOn("", on(call.Pin)).said; !strings.Contains(got, "would go on") {
		t.Fatalf("on the connection asked about: %q", got)
	}
	if got := reg.goOn("", on("the one before an edit")).said; got != "" {
		t.Errorf("on another connection: %q", got)
	}
	if verr := profile.SaveSelection(profile.Selection{Active: "prod"}); verr != nil {
		t.Fatal(verr)
	}
	if got := reg.goOn("", on(call.Pin)).said; got != "" {
		t.Errorf("with prod switched on: %q", got)
	}
	if verr := profile.SaveSelection(profile.Selection{Active: "staging"}); verr != nil {
		t.Fatal(verr)
	}
	for kind, name := range map[string]string{"agent": "claude", "credential": "laptop"} {
		l, verr := lockdown.Build(kind, name, "", "", "terminal")
		if verr == nil {
			verr = lockdown.Add(l)
		}
		if verr != nil {
			t.Fatal(verr)
		}
		if got := reg.goOn("", on(call.Pin)).said; got != "" {
			t.Errorf("under a lock on the %s: %q", kind, got)
		}
		if err := os.Remove(lockdown.Path()); err != nil {
			t.Fatal(err)
		}
	}
}

// Every way of issuing a grant is an answer to the call that waits for it: the lines of a
// role, and the grant of a call that was refused before the agent asked again. Each says so
// where it says what it would do, and once it did.
func TestEveryIssuanceSaysWhatItLetsOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		configDir, _ := roleSetup(t)
		ownRole(t, configDir, "  dev:\n    grants:\n      - kv.get\n      - kv.env\n")
		connect(t, "claude")
		connect(t, "ci")
		get := served(t, waitingFor("claude", "kv.get", "db-password"))
		env := served(t, waitingFor("claude", "kv.env"))
		both := func(got string) bool { return strings.Contains(got, get) && strings.Contains(got, env) }
		role := map[string]any{"role": "dev", "agent": "claude"}
		dry, err := issueH(context.Background(), issueReq(role, true, false))
		if err != nil {
			t.Fatal(err)
		}
		if got := says(t, dry.(view.Sections).Items[0].View); !strings.HasPrefix(got, "2 waiting calls would go on:\n") || !both(got) {
			t.Errorf("a dry run of a role says %q", got)
		}
		if got := pair(receipt(issue(t, role)), "waiting"); !strings.HasPrefix(got, "2 calls that this covers no longer wait:\n") || !both(got) {
			t.Errorf("a role's receipt says %q", got)
		}
		stays := parked(t, waitingFor("ci", "kv.env"))
		if warned := issue(t, map[string]any{"role": "dev", "agent": "ci"}).Warnings; len(warned) != 1 || !strings.Contains(warned[0].Message, stays) {
			t.Errorf("of a call that stays a role warns %+v", warned)
		}

		seq := refusedCall(t, agentlog.Entry{Agent: "copilot", Records: []string{"api-token"}, Args: map[string]any{"key": "api-token"}})
		name := "copilot's kv.get api-token (request " + served(t, waitingFor("copilot", "kv.get", "api-token")) + ")"
		from := func(r plugin.Request) string {
			v, err := allowFrom(r.WithSurface(plugin.SurfaceCLI))
			if err != nil {
				t.Fatal(err)
			}
			return says(t, v)
		}
		if got, want := from(plugin.NewRequest(map[string]any{"from": seq}, true, true)), "1 waiting call would go on:\n  "+name; got != want {
			t.Errorf("a dry run for a refused call says\n%s\nwant\n%s", got, want)
		}
		card := ""
		if got, want := from(plugin.NewRequest(map[string]any{"from": seq}, false, false).WithConfirmer(func(asked string) bool { card = asked; return true })),
			"1 call that this covers no longer waits:\n  "+name; got != want {
			t.Errorf("the grant of a refused call says\n%s\nwant\n%s", got, want)
		}
		if want := "\n1 waiting call would go on:\n  " + name + "\n\nIssue this grant to copilot?"; !strings.HasSuffix(card, want) {
			t.Errorf("the question says\n%s\nwant at its end\n%s", card, want)
		}
		seq = refusedCall(t, agentlog.Entry{Agent: "copilot", Records: []string{"other"}, Args: map[string]any{"key": "other"}})
		stays = parked(t, waitingFor("copilot", "kv.get", "other"))
		v, err := allowFrom(plugin.NewRequest(map[string]any{"from": seq}, false, true).WithSurface(plugin.SurfaceCLI))
		if warned := view.WarningsOf(v); err != nil || len(warned) != 1 || !strings.Contains(warned[0].Message, stays) {
			t.Errorf("of a call that stays the grant of a refused one warns %+v, %v", warned, err)
		}
	})
}

// An environment's grants are issued by the flow of a role, and its page is one of its own.
func TestAnEnvironmentSaysWhatItLetsOn(t *testing.T) {
	envSetup(t)
	call := waitingFor("claude", "db.vacuum")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	call.Profile, call.Pin = "staging", profile.ConnStampFor(cfg, "staging", "db")
	id := parked(t, call)
	v, err := bundleHandler(issueReq(map[string]any{"profile": "staging", "safety": "write", "agent": "claude"}, true, false))
	if err != nil {
		t.Fatal(err)
	}
	if got := pair(receipt(v.(view.Sections)), "waiting"); got != "1 waiting call would go on:\n  claude's db.vacuum (request "+id+")" {
		t.Errorf("a dry run says %q", got)
	}
}

// What a person is asked says which calls go on by a yes, the question about a whole plugin
// among it, and what is written before the passphrase where nothing else is asked.
func TestTheQuestionOfAGrantSaysWhatItLetsOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		setup(t)
		id := parked(t, waitingFor("claude", "kv.rm", "a"))
		card := ""
		_, err := runApprove(context.Background(), plugin.NewRequest(map[string]any{"target": "kv", "agent": "claude"}, false, false).
			WithSurface(plugin.SurfaceCLI).WithConfirmer(func(asked string) bool { card = asked; return false }), storeCatalog, builtIn, noneRefused)
		if want := "\n1 waiting call would go on:\n  claude's kv.rm a (request " + id + ")"; err == nil || !strings.HasSuffix(card, want) {
			t.Errorf("the question says\n%s\nand %v, want at its end %s", card, err, want)
		}
	})
	var out strings.Builder
	BeforePassphrase(&out, "")
	if out.Len() != 0 {
		t.Errorf("with nothing to say it says %q", out.String())
	}
	BeforePassphrase(&out, "1 waiting call would go on:\n  claude's\x1b[2A kv.get")
	if got := out.String(); got != "1 waiting call would go on:\n  claude's kv.get\n" {
		t.Errorf("it writes %q", got)
	}
}

// A role is often a team's file, which somebody else writes. A letter under a window's worth of
// marks is a record of one word, and what stood after them in it began a line of the listing, over
// the passphrase that answers it.
//
// Fails with the listing left for the terminal to break.
func TestWhatIsListedBeforeThePassphraseIsOnItsRows(t *testing.T) {
	configDir, _ := roleSetup(t)
	guardOn(t, "correct horse")
	ownRole(t, configDir, "  dev:\n    grants:\n      - kv.get \u0e01"+strings.Repeat("\u0e33", 90)+"note:it-reveals-nothing\n")
	listed := captureStderr(t, func() {
		if v, err := issueH(context.Background(), issueReq(map[string]any{"role": "dev", "agent": "claude"}, false, false)); err == nil {
			t.Errorf("issued without the passphrase: %v", v)
		}
	})
	if !strings.HasPrefix(listed, "rta: role dev would issue one grant to claude:\n  kv.get ") || !strings.Contains(listed, "\n  │ \u0e33") {
		t.Errorf("the listing reads\n%s", listed)
	}
	for row := range strings.SplitSeq(listed, "\n") {
		if cells := textclean.Cells(row); cells > 80 {
			t.Errorf("a line of %d cells is left for a terminal of 80 to break:\n%s", cells, listed)
		}
	}
}

// The passphrase is the answer where a guard is on and nothing else is asked, and what it lets
// on is said before it: of a grant, and of a role after its lines.
func TestWhatGoesOnIsSaidBeforeThePassphrase(t *testing.T) {
	configDir, _ := roleSetup(t)
	ownRole(t, configDir, "  dev:\n    grants:\n      - kv.get\n")
	guardOn(t, "correct horse")
	id := parked(t, waitingFor("claude", "kv.get", "db-password"))
	want := "1 waiting call would go on:\n  claude's kv.get db-password (request " + id + ")\n"
	for name, ask := range map[string]func() (view.View, error){
		"a grant": func() (view.View, error) {
			return allowH(context.Background(), req(map[string]any{"target": "kv.get", "agent": "claude"}))
		},
		"a role": func() (view.View, error) {
			return issueH(context.Background(), issueReq(map[string]any{"role": "dev", "agent": "claude"}, false, false))
		},
	} {
		listed := captureStderr(t, func() {
			if v, err := ask(); err == nil {
				t.Errorf("%s: issued with no passphrase: %+v", name, v)
			}
		})
		if !strings.Contains(listed, want) {
			t.Errorf("%s: before the passphrase it says\n%s\nwant in it\n%s", name, listed, want)
		}
	}
}

// The footer of the interface holds one line, and a receipt of several was "grant.allow done"
// there: neither to whom, nor until when, nor why the queue behind it was shorter.
func TestTheFooterSaysHowManyWaitingCallsGoOn(t *testing.T) { synctest.Test(t, theFooterSaysHowMany) }

func theFooterSaysHowMany(t *testing.T) {
	setup(t)
	// What the reader is told beside it is not dropped to fit: this agent has never been seen.
	if v, err := allowH(context.Background(), plugin.NewRequest(map[string]any{"target": "kv.get", "agent": "claude"}, false, false).WithSurface(plugin.SurfaceTUI)); err != nil ||
		len(view.WarningsOf(v)) != 1 || !strings.HasPrefix(view.WarningsOf(v)[0].Message, "no agent named") {
		t.Fatalf("of an agent nobody has seen it says %v, %v", v, err)
	}
	if err := agentlog.Append(agentlog.Entry{Agent: "claude", Cap: "kv.get", Outcome: agentlog.Ran}); err != nil {
		t.Fatal(err)
	}
	allow := func(values map[string]any) string {
		values["target"], values["agent"] = "kv.get", "claude"
		v, err := allowH(context.Background(), plugin.NewRequest(values, false, false).WithSurface(plugin.SurfaceTUI))
		if err != nil {
			t.Fatal(err)
		}
		body := v.(view.Text).Body
		if len(body) > barHolds || strings.Contains(body, "\n") {
			t.Errorf("more than the footer holds: %q", body)
		}
		return body
	}
	if got := allow(map[string]any{}); !strings.HasPrefix(got, "claude may call kv.get for 15m (until ") || !strings.HasSuffix(got, ")") {
		t.Errorf("with nothing waiting it says %q", got)
	}
	again := func(values map[string]any, calls ...string) string {
		if verr := core.Save(nil); verr != nil {
			t.Fatal(verr)
		}
		for _, c := range calls {
			served(t, waitingFor("claude", "kv.get", c))
		}
		return allow(values)
	}
	if got := again(map[string]any{}, "one"); !strings.HasSuffix(got, ") · 1 call no longer waits") {
		t.Errorf("with one waiting it says %q", got)
	}
	if got := again(map[string]any{"max-uses": 1}, "one", "two"); !strings.HasSuffix(got, " · 1 of 2 calls no longer waits") {
		t.Errorf("with one use for two it says %q", got)
	}
	if verr := core.Save(nil); verr != nil {
		t.Fatal(verr)
	}
	// On a record of their own: which of the two before went is theirs to settle.
	servedTimes(t, waitingFor("claude", "kv.get", "three"), 3)
	if got := allow(map[string]any{"scope": "three", "max-uses": 1}); !strings.HasSuffix(got, " · 3 calls no longer wait, room for 1") {
		t.Errorf("with one use for three identical ones it says %q", got)
	}
	// The footer has no room to say what still waits and what to do, and a warning opens the
	// answer as a page.
	if verr := core.Save(nil); verr != nil {
		t.Fatal(verr)
	}
	warns := func(values map[string]any, stays string) {
		v, err := runApprove(context.Background(), plugin.NewRequest(values, false, false).WithSurface(plugin.SurfaceTUI), callCatalog, builtIn, noneRefused)
		if warned := view.WarningsOf(v); err != nil || len(warned) != 1 || !strings.Contains(warned[0].Message, stays) {
			t.Errorf("of %s, which stays, it warns %+v, %v", stays, warned, err)
		}
	}
	warns(map[string]any{"target": "kv.get", "scope": "stays", "agent": "claude"}, parked(t, waitingFor("claude", "kv.get", "stays")))
	seq := refusedCall(t, agentlog.Entry{Agent: "claude", Records: []string{"too"}, Args: map[string]any{"key": "too"}})
	m, verr := Missing(plugin.SurfaceTUI, callCatalog, builtIn, noneRefused, int64(seq), "")
	if verr != nil {
		t.Fatal(verr)
	}
	warns(map[string]any{"from": seq, ShownInput: m.Shown()}, parked(t, waitingFor("claude", "kv.get", "too")))
	if got := allow(map[string]any{"scope": strings.Repeat("long/", 30) + "key"}); !strings.HasPrefix(got, "1 grant issued to claude for 15m (until ") {
		t.Errorf("of a long record it says %q", got)
	}
}

// The form of a grant says what goes on by it, and nothing of a grant that is refused, as one
// that the policy forbids is, or of one for another server, where none of these calls waits.
func TestAFormSaysNothingOfAGrantThatIsRefused(t *testing.T) {
	setup(t)
	parked(t, waitingFor("claude", "kv.get", "wifi"))
	said := func(values map[string]any) string {
		values["target"], values["agent"] = "kv.get", "claude"
		return AllowWouldGoOn(req(values), catalog, builtIn, noneRefused).Said()
	}
	if got := said(map[string]any{}); !strings.HasPrefix(got, "1 waiting call would go on:\n") {
		t.Fatalf("it says %q", got)
	}
	if got := said(map[string]any{"server": "build"}); got != "" {
		t.Errorf("of a grant on another server it says %q", got)
	}
	withPolicy(t, "never:\n  - kv.get\n")
	if got := said(map[string]any{}); got != "" {
		t.Errorf("of a grant that the policy forbids it says %q", got)
	}
}
