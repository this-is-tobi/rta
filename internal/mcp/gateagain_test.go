package mcp

import (
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// answerWithGrants answers question as `--ttl` and `--role` do: the grants and then the
// answer, with the queue held from the one to the other.
func answerWithGrants(t *testing.T, question consent.Request, grants ...grant.Grant) {
	t.Helper()
	held, err := consent.Hold(question.ID, consent.Patience)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	for _, g := range grants {
		issue(t, g)
	}
	if err := held.Decide(question.ID, true, "test"); err != nil {
		t.Fatal(err)
	}
}

// stillWaits fails unless question is on the queue for as long as several looks take, with
// every use of the grants there are left.
func stillWaits(t *testing.T, question consent.Request) {
	t.Helper()
	before, _ := grant.Load()
	for range 7 {
		time.Sleep(consent.LookEvery / 2)
		if _, waiting := consent.Find(question.ID); !waiting {
			t.Fatal("the call no longer waits for an answer")
		}
	}
	after, _ := grant.Load()
	for i := range after {
		if i < len(before) && after[i].Uses != before[i].Uses {
			t.Errorf("a use of %+v was spent by a call that waits", after[i])
		}
	}
}

// holdTheGrants takes the lock of the grants, as a call that spends a use of one does.
func holdTheGrants(t *testing.T) (release func()) {
	t.Helper()
	release, err := filelock.Acquire(grant.Path()+".lock", 5*time.Second, 5*time.Millisecond, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return release
}

// lockAway locks kind name out, as `rta lock add` does.
func lockAway(t *testing.T, kind, name string) {
	t.Helper()
	l, verr := lockdown.Build(kind, name, "", "", "terminal")
	if verr == nil {
		verr = lockdown.Add(l)
	}
	if verr != nil {
		t.Fatal(verr)
	}
}

// onStderr is what f writes to standard error, with every call it makes answered by the
// time it returns.
func onStderr(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = old }()
	f()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	said, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(said)
}

// A person who issues the grant has answered: the call waited out its deadline beside it, and
// the agent was told that nobody did.
func TestAGrantReleasesTheCallThatWaitsForIt(t *testing.T) {
	s := connect(t, Options{Agent: "claude", Consent: true, ConsentWait: 20 * time.Second})
	answered := identicalCalls(t, s, 1)
	question := theQuestion(t)
	issued := time.Now()
	issue(t, grant.Grant{Target: "demo.item.reveal", Scope: "db-password", Agent: "claude", Role: "dev", MaxUses: 2, Issued: issued})
	if results := answered(); holding(results, itRan) != 1 {
		t.Fatalf("the call was answered %q beside a grant that covers it", results)
	}
	if grants, verr := grant.Load(); verr != nil || len(grants) != 1 || grants[0].Uses != 1 {
		t.Errorf("the grants are %+v, %v; want one use of the two spent", grants, verr)
	}
	rec := recorded(t, 1)[0]
	if rec.Outcome != agentlog.Ran || rec.Auth != agentlog.Standing || rec.Reason != "" || rec.Code != "" || rec.Role != "dev" ||
		rec.RoleIssued != issued.UTC().Truncate(time.Second).Format(time.RFC3339) {
		t.Errorf("recorded as %+v, want a call that ran under the grant", rec)
	}
	want := "waited on request " + question.ID + " until the grant on demo.item.reveal db-password issued at " +
		issued.UTC().Truncate(time.Second).Format(time.RFC3339) + " let it through"
	if rec.Note != want {
		t.Errorf("the record says\n  %s\nwant\n  %s", rec.Note, want)
	}
}

// The decision is the gate's, whole: what does not cover a call that is made does not cover
// one that waits, and nothing is spent on finding out.
func TestAGrantForSomethingElseReleasesNothing(t *testing.T) {
	const cap, record = "demo.item.reveal", "db-password"
	for name, g := range map[string]grant.Grant{
		"another record":     {Target: cap, Scope: "db", Agent: "claude", MaxUses: 1},
		"another capability": {Target: "demo.item.write", Agent: "claude", MaxUses: 1},
		"another agent":      {Target: cap, Scope: record, Agent: "copilot", MaxUses: 1},
		"no agent":           {Target: cap, Scope: record, MaxUses: 1},
		"a connection":       {Target: cap, Scope: record, Agent: "claude", Profile: "staging", ProfilePin: "pin", MaxUses: 1},
		"another build":      {Target: cap, Scope: record, Agent: "claude", Digest: strings.Repeat("ab", 32), MaxUses: 1},
		"its uses are spent": {Target: cap, Scope: record, Agent: "claude", MaxUses: 1, Uses: 1},
		"it was over before the call was looked at": {
			Target: cap, Scope: record, Agent: "claude", MaxUses: 1,
			Issued: time.Now().Add(-25 * time.Hour), Expires: time.Now().Add(time.Hour),
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := connect(t, Options{Agent: "claude", Consent: true, ConsentWait: 20 * time.Second})
			answered := identicalCalls(t, s, 1)
			question := theQuestion(t)
			issue(t, g)
			stillWaits(t, question)
			decideOn(t, question, false)
			if results := answered(); holding(results, "core.consent.declined") != 1 {
				t.Errorf("the call was answered %q", results)
			}
		})
	}
}

// The question named a connection and carried its pin, and a grant is on a connection and not
// on its name.
func TestAGrantReleasesACallOnTheConnectionItWasAskedAbout(t *testing.T) {
	var active atomic.Value
	active.Store("")
	f := newProfileFixture(t, twoProfiles, func(o *Options) {
		o.Consent, o.ConsentWait = true, 20*time.Second
		o.Active = func() string { return active.Load().(string) }
	})
	answered := identicalCallsOf(t, f.session, 1, "pg_query", map[string]any{"profile": "staging", "sql": "select 1"})
	question := theQuestion(t)
	issue(t, grant.Grant{Target: "pg.query"})
	issue(t, grant.Grant{Target: "pg.query", Profile: "prod", ProfilePin: f.pin("prod", "pg")})
	issue(t, grant.Grant{Target: "pg.query", Profile: "staging", ProfilePin: "the connection before an edit"})
	stillWaits(t, question)

	// Issued while the operator works somewhere else, it counts for nothing until they are
	// back, which writes no grant.
	active.Store("prod")
	issue(t, grant.Grant{Target: "pg.query", Profile: "staging", ProfilePin: question.Pin})
	stillWaits(t, question)
	back := time.Now()
	active.Store("staging")
	if results := answered(); holding(results, itRan) != 1 || *f.sawHost != "staging.internal" {
		t.Fatalf("answered %q, on %q", results, *f.sawHost)
	}
	// And not at the call's last second, when the gate is asked whatever changed.
	if waited := time.Since(back); waited > 10*time.Second {
		t.Errorf("the call went on %s after the environment was switched back", waited)
	}
	if rec := lastRecord(t); rec.Auth != agentlog.Standing || !strings.Contains(rec.Note, "pg.query through staging issued at") {
		t.Errorf("recorded as %+v", rec)
	}
}

// An edit of the profile while the call waits: a grant issued since is on the connection the
// name leads to now, which is not the one the question was about.
func TestAGrantOnAnEditedProfileReleasesNoCallThatWaited(t *testing.T) {
	f := newProfileFixture(t, twoProfiles, func(o *Options) {
		o.Consent, o.ConsentWait = true, 20*time.Second
		o.Active = func() string { return "" }
	})
	answered := identicalCallsOf(t, f.session, 1, "pg_query", map[string]any{"profile": "staging", "sql": "select 1"})
	question := theQuestion(t)
	if err := writeFile(f.dir+"/config.yaml", stagingMoved); err != nil {
		t.Fatal(err)
	}
	edited, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	pin := profile.ConnStampFor(edited, "staging", "pg")
	if pin == question.Pin {
		t.Fatal("the edit moved no pin, so this proves nothing")
	}
	issue(t, grant.Grant{Target: "pg.query", Profile: "staging", ProfilePin: pin})
	stillWaits(t, question)
	// And one on the connection asked about runs nothing either, now that the name leads
	// elsewhere, and keeps its use.
	issue(t, grant.Grant{Target: "pg.query", Profile: "staging", ProfilePin: question.Pin, MaxUses: 1})
	if results := answered(); holding(results, "core.profile.moved") != 1 || *f.sawHost != "" {
		t.Fatalf("answered %q, on %q", results, *f.sawHost)
	}
	grants, verr := grant.Load()
	if verr != nil || len(grants) != 2 || grants[0].Uses+grants[1].Uses != 0 {
		t.Errorf("the grants are %+v, %v; want no use of them spent", grants, verr)
	}
}

// Two calls wait and the grant has one use: one goes on and the other is still a question.
func TestOneUseReleasesOneOfTheCallsThatWait(t *testing.T) {
	s := connect(t, Options{Agent: "claude", Consent: true, ConsentWait: 20 * time.Second})
	const sent = 4
	done := make(chan string, sent)
	for _, key := range []string{"one", "two", "three", "four"} {
		answered := identicalCallsOf(t, s, 1, "demo_item_reveal", map[string]any{"key": key})
		go func() { done <- answered()[0] }()
	}
	waitFor := func(n int) []consent.Request {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if waiting, err := consent.Pending(); err == nil && len(waiting) == n {
				return waiting
			}
		}
		t.Fatalf("there were never %d questions", n)
		return nil
	}
	waitFor(sent)
	issue(t, grant.Grant{Target: "demo.item.reveal", Agent: "claude", MaxUses: 1})
	if first := <-done; first != itRan {
		t.Fatalf("answered %q", first)
	}
	left := waitFor(sent - 1)
	stillWaits(t, left[0])
	for _, question := range waitFor(sent - 1) {
		decideOn(t, question, false)
	}
	for range sent - 1 {
		if got := <-done; !strings.Contains(got, "core.consent.declined") {
			t.Errorf("another call was answered %q for a grant with one use", got)
		}
	}
	if grants, verr := grant.Load(); verr != nil || len(grants) != 0 {
		t.Errorf("the grants are %+v, %v; want the one use spent", grants, verr)
	}
}

// Identical calls are one question, which one grant settles: with one use left, one runs, and
// the others are told what became of it and by whom not.
func TestOneUseReleasesOneOfTheIdenticalCallsThatWait(t *testing.T) {
	s := connect(t, Options{Agent: "claude", Consent: true, ConsentWait: 20 * time.Second})
	const sent = 5
	answered := identicalCalls(t, s, sent)
	question := theOneQuestion(t, sent)
	issue(t, grant.Grant{Target: "demo.item.reveal", Agent: "claude", MaxUses: 1})
	results := answered()
	if holding(results, itRan) != 1 || holding(results, "a grant let one call through") != sent-1 {
		t.Fatalf("answered %q", results)
	}
	ran := 0
	for _, e := range recorded(t, sent) {
		if !strings.Contains(e.Note, question.ID) || strings.Contains(e.Note+e.Reason, "approved") {
			t.Errorf("recorded as %+v", e)
		}
		switch {
		case e.Outcome == agentlog.Ran && e.Auth == agentlog.Standing && strings.Contains(e.Note, "one of 5 identical calls"):
			ran++
		case e.Code == "core.consent.spent" && e.Auth == agentlog.Blocked && strings.Contains(e.Note, "which a grant let one of through"):
		default:
			t.Errorf("a row is neither the call that ran nor one that found the grant used: %+v", e)
		}
	}
	if ran != 1 {
		t.Errorf("%d rows say that the grant let the call through", ran)
	}
}

// A lock stops what a grant would let on, for as long as it stands, and is no answer.
func TestALockHoldsACallThatAGrantCovers(t *testing.T) {
	s := connect(t, Options{Agent: "claude", Consent: true, ConsentWait: 20 * time.Second})
	answered := identicalCalls(t, s, 1)
	question := theQuestion(t)
	l, verr := lockdown.Build("agent", "claude", "", "", "terminal")
	if verr != nil {
		t.Fatal(verr)
	}
	if verr := lockdown.Add(l); verr != nil {
		t.Fatal(verr)
	}
	issue(t, grant.Grant{Target: "demo.item.reveal", Agent: "claude", MaxUses: 1})
	stillWaits(t, question)
	if _, _, verr := lockdown.Remove(lockdown.KindAgent, "claude"); verr != nil {
		t.Fatal(verr)
	}
	if results := answered(); holding(results, itRan) != 1 {
		t.Errorf("answered %q once the lock was lifted", results)
	}
}

// A lock wins over the grant that let the call through a moment before, as over an answer, and
// the grant is worth what it was: nothing was done with its use.
func TestALockPlacedAsAGrantLetsACallThroughStopsIt(t *testing.T) {
	var once sync.Once
	s := connect(t, Options{Agent: "claude", Consent: true, ConsentWait: 20 * time.Second,
		// Asked between the look at the locks and the grants being read, while a call waits.
		Origin: func(string) (registry.Origin, bool) {
			if grants, _ := grant.Load(); len(grants) > 0 {
				once.Do(func() {
					l, verr := lockdown.Build("agent", "claude", "", "", "terminal")
					if verr == nil {
						verr = lockdown.Add(l)
					}
					if verr != nil {
						t.Error(verr)
					}
				})
			}
			return registry.Origin{}, false
		}})
	answered := identicalCalls(t, s, 1)
	theQuestion(t)
	issue(t, grant.Grant{Target: "demo.item.reveal", Agent: "claude", MaxUses: 1})
	if results := answered(); holding(results, "core.lock.frozen") != 1 {
		t.Errorf("answered %q under a lock", results)
	}
	stillGranted(t)
}

// The pin says once that the file of the locks was tampered with, to whichever check is the
// first to find it: one made for a call that waits is as likely to be that as any other, and
// the person who runs the server was told nothing.
func TestACallThatWaitedPassesOnTheAlarmOfTheLocks(t *testing.T) {
	for name, letOn := range map[string]func(*testing.T, consent.Request){
		"an approval": func(t *testing.T, q consent.Request) { decideOn(t, q, true) },
		"a grant":     func(t *testing.T, q consent.Request) { issue(t, grant.Grant{Target: q.Cap}) },
	} {
		t.Run(name, func(t *testing.T) {
			a := newAdder(t)
			lockAway(t, "agent", "copilot")
			said := onStderr(t, func() {
				answered := a.send(t.Context(), func() {})
				question := theQuestion(t)
				// Past the gate's first look, which nothing but the call itself sets off.
				time.Sleep(100 * time.Millisecond)
				if err := os.Remove(lockdown.Path()); err != nil {
					t.Error(err)
				}
				letOn(t, question)
				if res := <-answered; res.IsError {
					t.Errorf("answered %+v", res.Content)
				}
			})
			if n := strings.Count(said, "no longer verifies or is gone while locks were in effect"); n != 1 {
				t.Errorf("the alarm was said %d times, want once:\n%s", n, said)
			}
		})
	}
}

// Whoever answers waits for the queue, and a call that spends a use of a grant holds the
// grants: a call that waits held the first until it had the second, and the no that was given
// to it meanwhile was refused.
func TestACallIsAnsweredWhileTheGrantsAreInUse(t *testing.T) {
	s := connect(t, Options{Agent: "claude", Consent: true, ConsentWait: 20 * time.Second})
	answered := identicalCalls(t, s, 1)
	question := theQuestion(t)
	holdTheGrants(t)
	issue(t, grant.Grant{Target: "demo.item.reveal", Agent: "claude", MaxUses: 1})
	// Long enough for the call to have seen that a grant was written.
	time.Sleep(300 * time.Millisecond)
	release, err := filelock.Acquire(consent.Dir()+".lock", 5*time.Second, 5*time.Millisecond, 500*time.Millisecond)
	if err != nil {
		t.Fatalf("the queue is held by a call that waits for the grants: %v", err)
	}
	release()
	decideOn(t, question, false)
	if results := answered(); holding(results, "core.consent.declined") != 1 {
		t.Errorf("answered %q", results)
	}
	stillGranted(t)
}

// Something else took the question off the queue before the call could go on by it. No other
// call had it, and the row of the one there is said that one did. It runs as the gate says of
// it: beside a grant with a use left, and not on an approval, which may have run a call.
func TestTheRecordSaysThatTheQuestionWasGone(t *testing.T) {
	grantIt := func(t *testing.T, _ *consent.Held, q consent.Request) {
		issue(t, grant.Grant{Target: q.Cap, Agent: "claude", MaxUses: 1})
	}
	approveIt := func(t *testing.T, held *consent.Held, q consent.Request) {
		if err := held.Decide(q.ID, true, "test"); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		letOn     func(*testing.T, *consent.Held, consent.Request)
		sent, ran int
		until     string
	}{
		"a grant for the one call":     {grantIt, 1, 1, "a grant covered the call"},
		"a grant for one of two calls": {grantIt, 2, 1, "a grant covered the call"},
		"an approval":                  {approveIt, 1, 0, "it was approved by test"},
	} {
		t.Run(name, func(t *testing.T) {
			s := connect(t, Options{Agent: "claude", Consent: true, ConsentWait: 20 * time.Second})
			answered := identicalCalls(t, s, tc.sent)
			question := theQuestion(t)
			if tc.sent > 1 {
				question = theOneQuestion(t, tc.sent)
			}
			held, err := consent.Hold(question.ID, consent.Patience)
			if err != nil {
				t.Fatal(err)
			}
			tc.letOn(t, held, question)
			if err := os.Remove(consent.Dir() + "/" + question.ID + ".request.json"); err != nil {
				t.Fatal(err)
			}
			held.Release()
			results := answered()
			if holding(results, itRan) != tc.ran || holding(results, "gone from the operator's queue") != tc.sent-tc.ran ||
				holding(results, "another call") != 0 {
				t.Errorf("answered %q", results)
			}
			want := "waited on request " + question.ID + " until " + tc.until + ", and the request was gone from the queue by then"
			for _, e := range recorded(t, tc.sent) {
				ran := e.Outcome == agentlog.Ran && e.Auth == agentlog.Standing
				if e.Note != want || !ran && e.Code != "core.consent.gone" {
					t.Errorf("recorded as %+v, want the note\n%s", e, want)
				}
			}
		})
	}
}

// The person says no as they had said yes to something wider, or the other way round: the no
// is about the call that waits, and the grant for the next one.
func TestADenialCountsBesideAGrantThatCoversTheCall(t *testing.T) {
	s := connect(t, Options{Agent: "claude", Consent: true, ConsentWait: 20 * time.Second})
	answered := identicalCalls(t, s, 1)
	question := theQuestion(t)
	held, err := consent.Hold(question.ID, consent.Patience)
	if err != nil {
		t.Fatal(err)
	}
	issue(t, grant.Grant{Target: "demo.item.reveal", Agent: "claude", MaxUses: 1})
	if err := held.Decide(question.ID, false, "test"); err != nil {
		t.Fatal(err)
	}
	held.Release()
	if results := answered(); holding(results, "core.consent.declined") != 1 {
		t.Errorf("answered %q", results)
	}
	stillGranted(t)
}

// Guard and grants taken away together look like a machine that never had a guard, and what
// is issued after that is honoured by no server that remembers it, for a call that waits as
// for one that is made.
func TestAGrantIssuedPastTheGuardReleasesNothing(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	old := guard.ScryptWorkFactor
	guard.ScryptWorkFactor = 10
	t.Cleanup(func() { guard.ScryptWorkFactor = old })
	if _, verr := guard.Enable("correct horse"); verr != nil {
		t.Fatal(verr)
	}
	s := connectWith(t, testRegistry(t), Options{Consent: true, ConsentWait: 20 * time.Second})
	answered := identicalCalls(t, s, 1)
	question := theQuestion(t)
	if err := os.Remove(guard.Path()); err != nil {
		t.Fatal(err)
	}
	issue(t, grant.Grant{Target: "demo.item.reveal", MaxUses: 1})
	stillWaits(t, question)
	decideOn(t, question, false)
	answered()
	stillGranted(t)
}

// What the gate is asked at each look is whether anything was written, and the gate itself
// only when something was, or when time alone may change what it says.
func TestTheGateIsAskedAgainOnceSomethingChanged(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	opts := Options{Agent: "claude", Active: func() string { return "" }}
	opts.locks = lockdown.NewPin()
	g := &gateAgain{
		c: plugin.Capability{ID: "demo.item.add", Safety: plugin.Write}, by: grant.Caller{Agent: "claude"}, opts: opts,
	}
	ask := func(what string, open bool) {
		t.Helper()
		if !g.Moved() {
			t.Fatalf("%s: the gate is not asked", what)
		}
		if _, got := g.Open(); got != open {
			t.Fatalf("%s: open is %v", what, got)
		}
	}
	quiet := func(what string) {
		t.Helper()
		if g.Moved() {
			t.Errorf("%s: the gate is asked again", what)
		}
	}
	ask("before anything", false)
	quiet("with nothing written")
	issue(t, grant.Grant{Target: "note.add", Agent: "claude"})
	ask("after a grant on something else", false)
	quiet("with nothing written since")

	// A grant that is out of pace covers the call later, and nothing is written then.
	issue(t, grant.Grant{Target: "demo.item.add", Agent: "claude", RateMax: 1, RateWindow: "1h"})
	ask("after a grant with room for one", true)
	ask("with its pace used up", false)
	ask("and again", false)
	if verr := grant.Save(nil); verr != nil {
		t.Fatal(verr)
	}
	ask("after every grant was taken back", false)
	quiet("with none left")

	// The build that answers for the plugin is the one it is now, and not the one the call
	// was refused under.
	build := "one"
	g.opts.Origin = func(string) (registry.Origin, bool) {
		return registry.Origin{Path: "/plugins/demo", Digest: build}, true
	}
	g.by.Digest = "one"
	issue(t, grant.Grant{Target: "demo.item.add", Agent: "claude", Digest: "two"})
	ask("under the build before", false)
	build = "two"
	g.seen = ""
	ask("under the build of the grant", true)
}

// waiting is the gate of a call of claude's that waits, sent with the credential ci.
func waiting(t *testing.T) *gateAgain {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	opts := Options{Agent: "claude", Active: func() string { return "" }}
	opts.locks = lockdown.NewPin()
	return &gateAgain{
		c: plugin.Capability{ID: "demo.item.add", Safety: plugin.Write}, by: grant.Caller{Agent: "claude"}, opts: opts,
		credential: "ci",
	}
}

// Whoever asks holds the queue, so the gate waits for no other call that has the grants, and
// what it did not read then is not taken for a no.
func TestTheGateIsAskedAgainOnceTheGrantsAreFree(t *testing.T) {
	g := waiting(t)
	issue(t, grant.Grant{Target: "demo.item.add", Agent: "claude", MaxUses: 1})
	release := holdTheGrants(t)
	if _, open := g.Open(); open {
		t.Fatal("a use was spent without the lock of the grants")
	}
	if g.Moved() {
		t.Error("the queue would be taken to ask for grants that are in use still")
	}
	release()
	if !g.Moved() {
		t.Fatal("the gate is not asked once the grants are free")
	}
	if _, open := g.Open(); !open {
		t.Error("a grant that covers the call does not let it through")
	}
}

// Each of the two is asked at a moment of its own, and a lock can be placed between them: one
// on the credential, which is one caller among several of an agent's, as much as one on the
// agent.
func TestTheGateIsShutUnderALock(t *testing.T) {
	for kind, name := range map[string]string{"agent": "claude", "credential": "ci"} {
		t.Run(kind, func(t *testing.T) {
			g := waiting(t)
			issue(t, grant.Grant{Target: "demo.item.add", Agent: "claude", MaxUses: 1})
			lockAway(t, kind, name)
			if g.Moved() {
				t.Error("the gate is asked for a caller that is locked out")
			}
			if _, open := g.Open(); open {
				t.Error("a grant lets a call through under a lock")
			}
			stillGranted(t)
		})
	}
}

// A grant is written while the gate reads the ones before it: what it said is about those.
func TestAGrantWrittenAsTheGateIsAskedIsLookedAt(t *testing.T) {
	g := waiting(t)
	g.opts.Origin = func(string) (registry.Origin, bool) {
		issue(t, grant.Grant{Target: "note.add", Agent: "claude"})
		return registry.Origin{}, false
	}
	if _, open := g.Open(); open {
		t.Fatal("a grant on something else lets the call through")
	}
	if !g.Moved() {
		t.Error("the gate is not asked about what was written meanwhile")
	}
}

// The words a person approves a call by are theirs, and a grant's are the grant's: what it is
// on is what somebody typed, or an agent named.
func TestTheRecordNamesAGrantAsItReads(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got := grantWords([]grant.Grant{
		{Target: "kv.rename", Scope: "prod/db", Issued: at},
		{Target: "kv.rename", Scope: "a\nb", Profile: "staging", Issued: at},
	})
	want := `the grant on kv.rename prod/db issued at 2026-01-02T03:04:05Z and the grant on kv.rename "a\nb" through staging issued at 2026-01-02T03:04:05Z`
	if got != want {
		t.Errorf("got\n  %s\nwant\n  %s", got, want)
	}
}
