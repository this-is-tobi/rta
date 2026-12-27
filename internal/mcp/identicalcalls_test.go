package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// itRan is what identicalCalls answers for a call that ran, in words no refusal has.
const itRan = "<ran>"

// identicalCalls sends the same call n times at once, each as a client that is
// still there, and hands back what each was answered once all of them are: itRan, or
// the refusal.
func identicalCalls(t *testing.T, s *sdk.ClientSession, n int) func() []string {
	t.Helper()
	return identicalCallsOf(t, s, n, "demo_item_reveal", map[string]any{"key": "db-password"})
}

func identicalCallsOf(t *testing.T, s *sdk.ClientSession, n int, tool string, args map[string]any) func() []string {
	t.Helper()
	var wg sync.WaitGroup
	results := make([]string, n)
	for i := range n {
		wg.Go(func() {
			res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: tool, Arguments: args})
			if err != nil {
				t.Errorf("CallTool: %v", err)
				return
			}
			results[i] = itRan
			if res.IsError {
				results[i] = contentText(t, res)
			}
		})
	}
	return func() []string { wg.Wait(); return results }
}

// theQuestion waits until one question is parked, and hands it back.
func theQuestion(t *testing.T) consent.Request {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if waiting, err := consent.Pending(); err == nil && len(waiting) > 0 {
			return waiting[0]
		}
	}
	t.Fatal("no call was ever parked")
	return consent.Request{}
}

// theOneQuestion is theQuestion once all of the sent calls wait on it: identical
// calls are one row, which says how many there are.
func theOneQuestion(t *testing.T, sent int) consent.Request {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		waiting, err := consent.Pending()
		if err != nil || len(waiting) > 1 {
			t.Fatalf("%d questions wait, %v; want one for every identical call", len(waiting), err)
		}
		if len(waiting) == 1 && waiting[0].Calls == sent {
			return waiting[0]
		}
	}
	t.Fatalf("no question ever said that %d calls wait on it", sent)
	return consent.Request{}
}

func decideOn(t *testing.T, r consent.Request, allow bool) {
	t.Helper()
	if err := consent.Decide(r.ID, allow, "test"); err != nil {
		t.Fatal(err)
	}
}

// holding counts the results that say what.
func holding(results []string, what string) int {
	n := 0
	for _, r := range results {
		if strings.Contains(r, what) {
			n++
		}
	}
	return n
}

// recorded waits for n rows of the record, which are written after the call that
// each is of has been answered.
func recorded(t *testing.T, n int) []agentlog.Entry {
	t.Helper()
	var entries []agentlog.Entry
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if entries, _ = agentlog.Read(0); len(entries) >= n {
			return entries
		}
	}
	t.Fatalf("%d calls are recorded, want %d", len(entries), n)
	return nil
}

// "Approve once" ran every identical call that was waiting: they share one
// question, and each of them read its answer. The harm is repetition — an
// http.post or a note.add as many times as the agent sent it, for one yes.
func TestOneApprovalRunsOneOfTheIdenticalCallsThatWait(t *testing.T) {
	s := connect(t, Options{Consent: true, ConsentWait: 20 * time.Second})
	const sent = 8
	answered := identicalCalls(t, s, sent)
	question := theOneQuestion(t, sent)
	decideOn(t, question, true)

	results := answered()
	if ran, spent := holding(results, itRan), holding(results, "core.consent.spent"); ran != 1 || spent != sent-1 {
		t.Fatalf("one approval ran %d calls of the %d sent, and %d were told it was used", ran, sent, spent)
	}
	for _, r := range results {
		if r != itRan && !strings.Contains(r, "asks the operator") {
			t.Errorf("a call refused as spent is not told what calling again does: %s", r)
		}
	}

	// The record tells the one that ran by the approval from the ones it did not
	// reach, and ties them all to the question the person answered.
	approved, spent := 0, 0
	for _, e := range recorded(t, sent) {
		if !strings.Contains(e.Note, question.ID) {
			t.Errorf("a row does not name the request it was answered by: %+v", e)
		}
		switch {
		case e.Outcome == agentlog.Ran && e.Auth == agentlog.Live && strings.HasPrefix(e.Reason, "approved by"):
			approved++
		case e.Outcome == agentlog.Refused && e.Auth == agentlog.Blocked && e.Code == "core.consent.spent":
			spent++
		default:
			t.Errorf("a row is neither the call that ran nor one refused as spent: %+v", e)
		}
	}
	if approved != 1 || spent != sent-1 {
		t.Fatalf("%d rows say approved and %d say spent, of %d calls", approved, spent, sent)
	}

	// And another one is another question.
	again := identicalCalls(t, s, 1)
	if next := theQuestion(t); next.ID == question.ID {
		t.Fatal("a call sent after the approval was used waits on the question it answered")
	} else {
		decideOn(t, next, false)
	}
	if results := again(); holding(results, "core.consent.declined") != 1 {
		t.Fatalf("the later call was answered %q, want its own denial", results)
	}
}

// A no is about the call, however many times it was sent.
func TestADenialRefusesEveryIdenticalCallThatWaits(t *testing.T) {
	s := connect(t, Options{Consent: true, ConsentWait: 20 * time.Second})
	answered := identicalCalls(t, s, 4)
	decideOn(t, theOneQuestion(t, 4), false)
	if results := answered(); holding(results, "core.consent.declined") != 4 {
		t.Fatalf("the calls were answered %q, want each of them declined", results)
	}
}

// A grant issued with the answer covers the calls that were waiting as it covers
// the ones sent after it: under the gate, each spending a use, and no further than
// the gate lets it.
func TestTheOtherIdenticalCallsGoOnUnderAGrantIssuedWithTheAnswer(t *testing.T) {
	s := connect(t, Options{Consent: true, ConsentWait: 20 * time.Second})
	const sent, uses = 5, 2
	answered := identicalCalls(t, s, sent)
	answerWithGrants(t, theOneQuestion(t, sent), grant.Grant{Target: "demo.item.reveal", Scope: "db-password", Role: "dev", MaxUses: uses})

	results := answered()
	if ran, spent := holding(results, itRan), holding(results, "core.consent.spent"); ran != 1+uses || spent != sent-1-uses {
		t.Fatalf("%d calls ran and %d were told the approval was used, want one on it, %d on the grant and the rest refused", ran, spent, uses)
	}
	live, standing := 0, 0
	for _, e := range recorded(t, sent) {
		switch {
		case e.Outcome != agentlog.Ran:
		case e.Auth == agentlog.Live:
			live++
		case e.Auth == agentlog.Standing && e.Role == "dev" && e.Code == "" && e.Reason == "":
			standing++
		default:
			t.Errorf("a call that ran is recorded as neither approved nor granted: %+v", e)
		}
	}
	if live != 1 || standing != uses {
		t.Fatalf("%d calls are recorded as approved and %d as granted, want 1 and %d", live, standing, uses)
	}
}

// A lock placed while calls wait stops every one of them, the ones a grant would
// have let go on as well as the one the approval was for.
func TestALockPlacedWhileIdenticalCallsWaitStopsThemAll(t *testing.T) {
	s := connect(t, Options{Consent: true, ConsentWait: 20 * time.Second, Agent: "claude"})
	answered := identicalCalls(t, s, 3)
	question := theOneQuestion(t, 3)
	l, verr := lockdown.Build("agent", "claude", "", "", "terminal")
	if verr != nil {
		t.Fatal(verr)
	}
	if verr := lockdown.Add(l); verr != nil {
		t.Fatal(verr)
	}
	answerWithGrants(t, question, grant.Grant{Target: "demo.item.reveal", Scope: "db-password", Agent: "claude"})
	if results := answered(); holding(results, "core.lock.frozen") != 3 {
		t.Fatalf("the calls of a locked agent were answered %q", results)
	}
}

// A client that gives up on a call and sends it again reads the second one, so
// that is the one an approval is for, whenever the first is found to be gone.
func TestTheRetryOfACallItsClientGaveUpOnIsTheOneThatRuns(t *testing.T) {
	s := connect(t, Options{Consent: true, ConsentWait: 20 * time.Second})
	first, giveUp := context.WithCancel(t.Context())
	defer giveUp()
	left := make(chan struct{})
	go func() {
		defer close(left)
		_, _ = s.CallTool(first, &sdk.CallToolParams{Name: "demo_item_reveal", Arguments: map[string]any{"key": "db-password"}})
	}()
	theQuestion(t)
	retried := identicalCalls(t, s, 1)
	theOneQuestion(t, 2)
	giveUp()
	<-left
	recorded(t, 1)
	decideOn(t, theQuestion(t), true)
	if results := retried(); holding(results, itRan) != 1 {
		t.Fatalf("the retry was answered %q", results)
	}
	for _, e := range recorded(t, 2) {
		if e.Outcome == agentlog.Refused && e.Code != "core.consent.abandoned" {
			t.Errorf("the call its client gave up on is recorded as %s", e.Code)
		}
	}
}

// adder sends one write past the session, so that each of several identical calls
// can have a client, and a moment before its start, of its own.
type adder struct {
	t   *testing.T
	reg *registry.Registry
	ran atomic.Int32
}

func newAdder(t *testing.T) *adder {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	return &adder{t: t, reg: testRegistry(t)}
}

// send makes the call for the client ctx is. starting is run once the gate has let
// the call through, as its run is put together.
func (a *adder) send(ctx context.Context, starting func()) <-chan *sdk.CallToolResult {
	c := plugin.Capability{
		ID: "demo.item.add", Summary: "adds an item", Safety: plugin.Write,
		Run: func(context.Context, plugin.Request) (view.View, error) {
			a.ran.Add(1)
			return view.Text{Body: "added"}, nil
		},
	}
	opts := Options{Consent: true, ConsentWait: 20 * time.Second, Displaced: func(string) bool { starting(); return false }}
	opts.locks = lockdown.NewPin()
	answered := make(chan *sdk.CallToolResult, 1)
	go func() {
		res, err := handler(c, opts, a.reg)(ctx, &sdk.CallToolRequest{
			Params: &sdk.CallToolParamsRaw{Name: "demo_item_add", Arguments: json.RawMessage(`{}`)},
		})
		if err != nil {
			a.t.Errorf("the call failed: %v", err)
		}
		answered <- res
	}()
	return answered
}

// Between the approval and the start of the work a client can still go away. The
// call is not run for nobody, and since the person was told it was released, the
// record says it was not.
func TestAnApprovedCallWhoseClientIsGoneBeforeItStartsDoesNotRun(t *testing.T) {
	a := newAdder(t)
	ctx, hangUp := context.WithCancel(t.Context())
	defer hangUp()
	answered := a.send(ctx, hangUp)
	decideOn(t, theQuestion(t), true)
	assertCode(t, <-answered, "core.mcp.cancelled")
	if a.ran.Load() != 0 {
		t.Fatal("the call ran for a client that had gone")
	}
	rec := lastRecord(t)
	if rec.Outcome != agentlog.Refused || rec.Code != "core.mcp.cancelled" || !strings.Contains(rec.Note, "nothing ran on it") {
		t.Errorf("the record does not say what became of the approval: %+v", rec)
	}
}

// The same, a moment earlier: the client goes as the person answers. What they
// were told was released is not recorded as a question nobody answered.
func TestAnApprovalGivenAsTheClientLeavesIsRecordedAsRunningNothing(t *testing.T) {
	a := newAdder(t)
	ctx, hangUp := context.WithCancel(t.Context())
	defer hangUp()
	// The answer may be collected before the client is gone, in which case the call
	// is held here until it is.
	answered := a.send(ctx, func() { <-ctx.Done() })
	decideOn(t, theQuestion(t), true)
	hangUp()
	<-answered
	rec, ran := lastRecord(t), a.ran.Load()
	if ran != 0 || rec.Outcome != agentlog.Refused || !strings.Contains(rec.Note, "nothing ran") {
		t.Fatalf("ran %d, recorded as %+v; want a row that says the approval ran nothing", ran, rec)
	}
}

// An approval rta cannot use is a yes that ran nothing, and the person who gave it
// is told that and why, beside whatever else the row has to say of the call: here,
// that a grant for it names a connection that has moved.
func TestAnApprovalThatCannotBeUsedIsRecordedWithTheReason(t *testing.T) {
	f := newProfileFixture(t, twoProfiles, func(o *Options) {
		o.Consent, o.ConsentWait = true, 3*time.Second
		o.Active = func() string { return "" }
	})
	now := time.Now()
	if verr := grant.Save([]grant.Grant{{
		Target: "pg", Profile: "staging", ProfilePin: "stamped-against-another-connection",
		Issued: now, Expires: now.Add(time.Hour),
	}}); verr != nil {
		t.Fatal(verr)
	}
	for range 5 {
		answered := identicalCallsOf(t, f.session, 1, "pg_query", map[string]any{"profile": "staging", "sql": "select 1"})
		question := theQuestion(t)
		decideOn(t, question, true)
		held := consent.Dir() + ".lock"
		if err := os.MkdirAll(filepath.Join(held, "in-the-way"), 0o700); err != nil {
			t.Fatal(err)
		}
		results := answered()
		if err := os.RemoveAll(held); err != nil {
			t.Fatal(err)
		}
		// Collected in the moment before the lock was taken away: once more.
		if holding(results, itRan) == 1 {
			continue
		}
		rec := lastRecord(t)
		if rec.Outcome != agentlog.Refused || !strings.Contains(rec.Note, question.ID) ||
			!strings.Contains(rec.Note, "could not be used") || !strings.Contains(rec.Note, "names a connection") {
			t.Fatalf("answered %q and recorded as %+v", results, rec)
		}
		return
	}
	t.Fatal("every answer was collected before the lock was taken away")
}

// approveWithAGrant answers question as `--ttl` does, the grant first, with one use.
func approveWithAGrant(t *testing.T, question consent.Request) {
	t.Helper()
	answerWithGrants(t, question, grant.Grant{Target: question.Cap, MaxUses: 1})
}

// stillGranted fails unless the grant approveWithAGrant issued has its use left: a
// spent one is no longer among the grants there are.
func stillGranted(t *testing.T) {
	t.Helper()
	if grants, verr := grant.Load(); verr != nil || len(grants) != 1 {
		t.Errorf("the grants are %+v, %v; want the use of a call that did not run left", grants, verr)
	}
}

// goneWhen is a client that has gone as soon as gone says so and tells nobody when:
// the call finds out at its next look, whichever look that is.
type goneWhen struct {
	context.Context
	gone func() bool
}

func (c goneWhen) Err() error {
	if c.gone() {
		return context.Canceled
	}
	return c.Context.Err()
}

// A client that sent a call twice reads one answer and withdraws the other call. A
// grant issued with the answer covers that one too, and runs nothing for a client
// that no longer asks for it.
func TestACallItsClientWithdrewDoesNotRunUnderTheGrantIssuedWithTheAnswer(t *testing.T) {
	a := newAdder(t)
	var asked atomic.Pointer[consent.Request]
	answered := func() bool {
		question := asked.Load()
		if question == nil {
			return false
		}
		_, waiting := consent.Find(question.ID)
		return !waiting
	}
	withdrawn := a.send(goneWhen{t.Context(), answered}, func() {})
	question := theQuestion(t)
	asked.Store(&question)
	newest := a.send(t.Context(), func() {})
	approveWithAGrant(t, theOneQuestion(t, 2))

	if res := <-newest; res.IsError {
		t.Fatalf("the newest call was refused: %s", contentText(t, res))
	}
	<-withdrawn
	if ran := a.ran.Load(); ran != 1 {
		t.Fatalf("%d calls ran, one of them for a client that had withdrawn it", ran)
	}
	stillGranted(t)
	for _, e := range recorded(t, 2) {
		if e.Outcome == agentlog.Refused && (e.Code != "core.consent.abandoned" || !strings.Contains(e.Note, question.ID)) {
			t.Errorf("the withdrawn call is recorded as %+v", e)
		}
	}
}

// The same, a moment later: the grant has let the call through, and its client goes
// before it starts.
func TestACallCancelledOnceAGrantLetItThroughDoesNotStart(t *testing.T) {
	a := newAdder(t)
	ctx, hangUp := context.WithCancel(t.Context())
	defer hangUp()
	older := a.send(ctx, hangUp)
	theQuestion(t)
	newest := a.send(t.Context(), func() {})
	approveWithAGrant(t, theOneQuestion(t, 2))

	if res := <-newest; res.IsError {
		t.Fatalf("the newest call was refused: %s", contentText(t, res))
	}
	assertCode(t, <-older, "core.mcp.cancelled")
	if ran := a.ran.Load(); ran != 1 {
		t.Fatalf("%d calls ran, one of them for a client that had gone", ran)
	}
	stillGranted(t)
}

// The call that an answer or a grant lets through can still be stopped before it starts, and the
// others have been told of it by then. What they were told is true of that one as well: there is
// no result to use, and whether the next call is asked about is the grant's to say, which has its
// use back.
func TestWhatTheOtherIdenticalCallsAreToldHoldsOfOneThatDidNotStart(t *testing.T) {
	const want = "use that call's result; if it was stopped before it ran there is none, and calling again asks the operator unless a grant covers the call by then"
	for name, tc := range map[string]struct {
		settle func(t *testing.T, question consent.Request)
		// asks is whether the operator is asked about the same call sent again.
		asks bool
	}{
		"a grant":     {func(t *testing.T, q consent.Request) { issue(t, grant.Grant{Target: q.Cap, MaxUses: 1}) }, false},
		"an approval": {func(t *testing.T, q consent.Request) { decideOn(t, q, true) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAdder(t)
			older := a.send(t.Context(), func() {})
			theQuestion(t)
			ctx, hangUp := context.WithCancel(t.Context())
			defer hangUp()
			var told *sdk.CallToolResult
			newest := a.send(ctx, func() {
				told = <-older
				hangUp()
			})
			tc.settle(t, theOneQuestion(t, 2))

			assertCode(t, <-newest, "core.mcp.cancelled")
			assertCode(t, told, "core.consent.spent")
			if said := contentText(t, told); !strings.Contains(said, want) {
				t.Errorf("the other call is told\n%s\nwant\n%s", said, want)
			}
			if a.ran.Load() != 0 {
				t.Fatal("the call ran for a client that had gone")
			}
			if !tc.asks {
				stillGranted(t)
			}
			again := a.send(t.Context(), func() {})
			if tc.asks {
				decideOn(t, theQuestion(t), true)
			}
			if res := <-again; res.IsError || a.ran.Load() != 1 {
				t.Errorf("the same call sent again is answered %s", contentText(t, res))
			}
		})
	}
}

// What stops an approved call after its answer is said beside which call the
// approval went to, and not in place of it: the rows of the others say that they
// waited on it, and one row has to say where it went.
func TestARefusalAfterTheAnswerKeepsWhichCallTheApprovalWentTo(t *testing.T) {
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "app", Summary: "app", Capabilities: []plugin.Capability{{
		ID: "app.status", Summary: "status", Safety: plugin.Read,
		Inputs: []plugin.Field{
			{Name: "host", Type: plugin.String, Config: "host", Local: true, Endpoint: plugin.EndpointHost},
			{Name: "port", Type: plugin.Int, Config: "port", Local: true, Endpoint: plugin.EndpointPort},
			{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true},
			{Name: "namespace", Type: plugin.String, Config: "namespace"},
		},
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
	}}}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("RTA_DATA_DIR", dir)
	t.Setenv("RTA_CONFIG", dir+"/config.yaml")
	// No kubectl to find, which is what stops the forward.
	t.Setenv("PATH", t.TempDir())
	if err := writeFile(dir+"/config.yaml", `
profiles:
  fenced:
    plugins:
      app:
        only:
          namespace: [reached]
  locked:
    plugins:
      app:
        secrets:
          password: kv:the-entry
  far:
    plugins:
      app:
        kube: homelab/databases/svc/app:5432
`); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	s := connectWith(t, reg, Options{
		Origin: reg.Origin, Profiles: cfg, Reload: (&config.Loader{}).Load, Active: func() string { return "" },
		Consent: true, ConsentWait: 20 * time.Second,
		Secrets: func(key string) (string, *view.Error) { return "", view.Errorf("kv.notfound", "no entry %s", key) },
	})

	for _, tc := range []struct{ profile, code, cause string }{
		{"nowhere", "core.profile.unusable", "nowhere"},
		{"fenced", "core.profile.fenced", "reached"},
		{"locked", "core.profile.secret.unavailable", "the-entry"},
		{"far", "core.profile.tunnel.unavailable", "kubectl"},
	} {
		t.Run(tc.profile, func(t *testing.T) {
			before, _ := agentlog.Read(0)
			answered := identicalCallsOf(t, s, 2, "app_status", map[string]any{"profile": tc.profile, "namespace": "asked"})
			question := theOneQuestion(t, 2)
			decideOn(t, question, true)
			answered()
			stopped := 0
			for _, e := range recorded(t, len(before)+2)[len(before):] {
				if !strings.Contains(e.Note, question.ID) {
					t.Errorf("the row of %s does not name the request: %q", e.Code, e.Note)
				}
				if e.Code == tc.code && strings.Contains(e.Note, "released this one") && strings.Contains(e.Note, tc.cause) {
					stopped++
				}
			}
			if stopped != 1 {
				t.Errorf("%d rows say that the approval went to them and why nothing ran, want 1", stopped)
			}
		})
	}
}

// One server answers several clients over HTTP, each with a credential of its own.
// Two of them sending the same call are not one retrying: with one question between
// them the approval went to whoever sent it last, and the other was told to use a
// result it had no way to read.
func TestIdenticalCallsOfTwoCredentialsAreAnsweredApart(t *testing.T) {
	addr := startRemote(t, Options{Consent: true, ConsentWait: 20 * time.Second}, StaticTokenVerifier(map[string]string{
		"tok-a-0123456789abcdef": "alice", "tok-b-0123456789abcdef": "bob"}))
	var answers []func() []string
	for i, token := range []string{"tok-a-0123456789abcdef", "tok-b-0123456789abcdef"} {
		session, err := openSession(t.Context(), t, "http://"+addr, token)
		if err != nil {
			t.Fatal(err)
		}
		answers = append(answers, identicalCalls(t, session, 1))
		for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			waiting, err := consent.Pending()
			if err == nil && len(waiting) == i+1 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d questions wait, %v; want one for each credential", len(waiting), err)
			}
		}
	}
	waiting, err := consent.Pending()
	if err != nil {
		t.Fatal(err)
	}
	for _, question := range waiting {
		decideOn(t, question, true)
	}
	for i, answered := range answers {
		if results := answered(); holding(results, itRan) != 1 {
			t.Errorf("client %d was answered %q, want its own call run", i+1, results)
		}
	}
}
