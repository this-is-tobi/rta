package mcp

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// handClock is a time that passes when a test says so.
type handClock struct {
	mu    sync.Mutex
	at    time.Time
	turns []turn
	asked int
}

type turn struct {
	at time.Time
	ch chan time.Time
}

func newClock() *handClock { return &handClock{at: time.Unix(1000, 0)} }

func (c *handClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.at }

func (c *handClock) after(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := turn{c.at.Add(d), make(chan time.Time, 1)}
	c.turns = append(c.turns, t)
	c.asked++
	return t.ch
}

func (c *handClock) waits() int { c.mu.Lock(); defer c.mu.Unlock(); return c.asked }

// next passes the time until the next turn, and says how long that was.
func (c *handClock) next() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	slices.SortFunc(c.turns, func(a, b turn) int { return a.at.Compare(b.at) })
	t := c.turns[0]
	c.turns = c.turns[1:]
	passed := t.at.Sub(c.at)
	c.at = t.at
	t.ch <- c.at
	return passed
}

// inLine is rows whose time is a test's, with a wait of a second from the third refusal on,
// then twice that, and four at most.
type inLine struct {
	*refusedRows
	*handClock
	mu       sync.Mutex
	rows     []agentlog.Entry
	answered atomic.Int64
}

func newInLine() *inLine {
	l := &inLine{handClock: newClock()}
	slow := newBackoff(2, time.Minute, time.Second, 4*time.Second)
	slow.now = l.handClock.now
	l.refusedRows = newRefusedRows(Options{refusals: slow}, nil, nil)
	l.tools = map[string]bool{"kv.get": true, "kv.rm": true, "fs.read": false}
	l.refusedRows.now, l.refusedRows.after = l.handClock.now, l.handClock.after
	l.write = func(e agentlog.Entry) { l.mu.Lock(); defer l.mu.Unlock(); l.rows = append(l.rows, e) }
	return l
}

func (l *inLine) written() []agentlog.Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.rows)
}

func until(t *testing.T, what string, so func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); !so(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never came to pass: " + what)
		}
	}
}

// send refuses a call, and returns once it has its place in the line or is answered.
func (l *inLine) send(t *testing.T, ctx context.Context, key, name string) {
	t.Helper()
	before := l.waits() + int(l.answered.Load())
	go func() {
		l.add(ctx, key, agentlog.Entry{Cap: name, Code: "core.grant.required", Outcome: agentlog.Refused, Agent: "claude"}, rowInTurn)
		l.answered.Add(1)
	}()
	until(t, name+" is in line", func() bool { return l.waits()+int(l.answered.Load()) > before })
}

// Refusals sent together were all recorded at once, and pushed what the record held out of it.
func TestRefusalsSentTogetherAreRecordedOneAtATime(t *testing.T) {
	l := newInLine()
	const sent = 50
	for i := range sent {
		l.send(t, context.Background(), "a", fmt.Sprintf("call.%d", i))
	}
	// What one caller has in line holds up nobody else.
	l.send(t, context.Background(), "b", "other.call")
	if rows := l.written(); len(rows) != 3 || rows[0].Cap != "call.0" || rows[1].Cap != "call.1" || rows[2].Cap != "other.call" {
		t.Fatalf("%d rows before any time has passed, want the two that wait for nothing and that of the other caller", len(rows))
	}
	for i, want := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 4 * time.Second, 4 * time.Second} {
		if got := l.next(); got != want {
			t.Errorf("row %d came %s after the one before it, want %s", i+1, got, want)
		}
		until(t, "one more row", func() bool { return len(l.written()) == 4+i })
	}
	rows := l.written()[3:]
	for i, e := range rows[:refusedQueue] {
		if want := fmt.Sprintf("call.%d", i+2); e.Cap != want {
			t.Errorf("row %d is of %s, want %s: in the order they came", i+1, e.Cap, want)
		}
	}
	rest := rows[refusedQueue]
	if rest.Code != "core.mcp.refusals" || rest.Calls != sent-2-refusedQueue || rest.Outcome != agentlog.Refused || rest.Agent != "claude" ||
		!strings.HasPrefix(rest.Reason, fmt.Sprintf("%d calls refused", sent-2-refusedQueue)) {
		t.Errorf("the last row does not say how many had no row of their own: %+v", rest)
	}
	until(t, "every call is answered", func() bool { return l.answered.Load() == sent+1 })
	if len(l.lines) != 0 {
		t.Errorf("%d callers are remembered with nothing in line", len(l.lines))
	}
}

// While the flood lasts the count is told at each turn, and not once it has ended.
func TestTheRefusalsPastTheLineAreCountedWhileTheyGoOn(t *testing.T) {
	l := newInLine()
	counted := 0
	for range 3 {
		for l.turnsLeft() <= refusedQueue {
			l.send(t, context.Background(), "a", "kv.get")
		}
		l.send(t, context.Background(), "a", "kv.get")
		for range refusedQueue + 1 {
			n := len(l.written())
			l.next()
			until(t, "one more row", func() bool { return len(l.written()) == n+1 })
		}
	}
	for _, e := range l.written() {
		n := 1
		if e.Code == "core.mcp.refusals" {
			if _, err := fmt.Sscanf(e.Reason, "%d calls", &n); err != nil || n != e.Calls || e.Cap != "kv.get" {
				t.Errorf("of %s: %s", e.Cap, e.Reason)
			}
		}
		counted += n
	}
	until(t, "every call is answered", func() bool { return int(l.answered.Load()) == counted })
	if counted != 2+3*(refusedQueue+2) {
		t.Errorf("the record accounts for %d refusals, want %d", counted, 2+3*(refusedQueue+2))
	}
}

func (l *inLine) turnsLeft() int {
	l.handClock.mu.Lock()
	defer l.handClock.mu.Unlock()
	return len(l.turns)
}

// A call that is sent and cancelled would otherwise have its row at once, as often as it is sent.
func TestOnlyTheEndOfTheServerCutsTheWaitOfARow(t *testing.T) {
	stopped := make(chan struct{})
	close(stopped)
	for name, tc := range map[string]struct {
		cause  error
		remote bool
		stop   chan struct{}
		want   bool
	}{
		"its client cancels it":                             {context.Canceled, false, nil, false},
		"the session of the one client ends":                {io.EOF, false, nil, true},
		"a session ends, and the server goes on for others": {io.EOF, true, nil, false},
		"the server is stopped":                             {nil, true, stopped, true},
		"it is cancelled, and the server is stopped":        {context.Canceled, true, stopped, true},
	} {
		t.Run(name, func(t *testing.T) {
			l := newInLine()
			l.one, l.stop = !tc.remote, tc.stop
			ctx, cancel := context.WithCancelCause(context.Background())
			for range 3 {
				l.send(t, ctx, "a", "kv.get")
			}
			if tc.cause != nil {
				cancel(tc.cause)
			}
			defer cancel(nil)
			if tc.want {
				until(t, "the row is written", func() bool { return len(l.written()) == 3 })
				return
			}
			time.Sleep(20 * time.Millisecond)
			if n := len(l.written()); n != 2 {
				t.Fatalf("%d rows, want the one in line to wait", n)
			}
			l.next()
			until(t, "the row is written", func() bool { return len(l.written()) == 3 })
		})
	}
}

func TestTheRowOfManyRefusalsNamesWhatTheyWere(t *testing.T) {
	refused := func(name, code string) agentlog.Entry {
		return agentlog.Entry{Cap: name, Tool: name, Code: code, Outcome: agentlog.Refused, Auth: agentlog.Blocked, Session: "s"}
	}
	rest := func(calls ...agentlog.Entry) agentlog.Entry {
		r := theRest{tools: map[string]bool{"kv.get": true, "kv.rm": true, "fs.read": false}}
		for _, e := range calls {
			r.count(e)
		}
		return r.entry()
	}
	several := func(n int, name, code string) (calls []agentlog.Entry) {
		for range n {
			calls = append(calls, refused(name, code))
		}
		return calls
	}
	if got := rest(refused("kv.get", "core.grant.required")); got.Cap != "kv.get" || got.Code != "core.grant.required" || got.Calls != 0 {
		t.Errorf("one call alone is not recorded as itself: %+v", got)
	}
	// What an agent makes up is one thing, whatever it was refused with, and is not repeated.
	made := several(3, "3 of fs.read (core.mcp.badargs)", unknownTool)
	for i := range 20 {
		made = append(made, refused(fmt.Sprintf("made_up_%d", i), "core.mcp.underway"))
	}
	for name, tc := range map[string]struct {
		calls      []agentlog.Entry
		tool, says string
	}{
		"of one tool": {several(3, "kv.get", "core.grant.required"), "kv.get", "3 of kv.get (core.grant.required)"},
		"of none":     {made, noTool, "23 of no tool there is"},
		// However few they are beside the others.
		"gated ones among others": {slices.Concat(several(4, "fs.read", "core.mcp.badargs"), made,
			several(1, "kv.rm", "core.mcp.underway"), several(2, "kv.get", "core.consent.declined"), several(1, "fs.read", "core.lock.frozen")),
			"several tools", "2 of kv.get (core.consent.declined), 1 of fs.read (core.lock.frozen), 1 of kv.rm (core.mcp.underway), " +
				"23 of no tool there is, 4 of fs.read (core.mcp.badargs)"},
	} {
		got := rest(tc.calls...)
		if want := fmt.Sprintf("%d calls refused, faster than each is written down: %s", len(tc.calls), tc.says); got.Reason != want {
			t.Errorf("%s: it says\n%s\nwant\n%s", name, got.Reason, want)
		}
		if got.Cap != tc.tool || got.Calls != len(tc.calls) || got.Session != "s" || got.Auth != agentlog.Blocked {
			t.Errorf("%s: the row is %+v", name, got)
		}
		if want := map[bool]string{true: "kv.get"}[tc.tool == "kv.get"]; got.Tool != want {
			t.Errorf("%s: the tool is %q, want %q", name, got.Tool, want)
		}
	}
}

// A call that is held back has its place whatever was sent before it, and where there are more
// of those than places, nothing else is named and the row says how many.
func TestNoGatedCallIsHiddenBehindOnesThatAreNot(t *testing.T) {
	for name, tc := range map[string]struct {
		free, gated, width int
		want               string
		named              int
	}{
		"behind more kinds than are named": {mostKinds + 9, 2, 3, ", 11 of other tools", mostKinds},
		"more of them than are named":      {3, mostKinds + 2, 3, ", 2 more gated calls, 3 of other tools", mostKinds},
		"one more than are named":          {0, mostKinds + 1, 3, ", 1 more gated call", mostKinds},
		// Though there is room for one of the others, whose names are short.
		"with names the row has no room for": {3, mostKinds, 130, ", 11 more gated calls, 3 of other tools", mostKinds - 11},
	} {
		t.Run(name, func(t *testing.T) {
			r := theRest{tools: map[string]bool{}}
			send := func(kind string, n int, gated bool) {
				for i := range n {
					id := fmt.Sprintf("%s.%d", kind, i)
					if gated {
						id = fmt.Sprintf("%s.%0*d", kind, tc.width, i)
					}
					r.tools[id] = gated
					r.count(agentlog.Entry{Cap: id, Code: "core.mcp.badargs"})
				}
			}
			send("free", tc.free, false)
			send("gated", tc.gated, true)
			if len(r.gated.of) > mostKinds || len(r.others.of) > mostKinds {
				t.Errorf("%d and %d kinds are held", len(r.gated.of), len(r.others.of))
			}
			got := r.entry().Reason
			if !strings.HasSuffix(got, tc.want) || len(got) > maxReason {
				t.Errorf("%d bytes: %s", len(got), got)
			}
			if n := strings.Count(got, "(core.mcp.badargs)"); n != tc.named {
				t.Errorf("%d kinds are named, want %d: %s", n, tc.named, got)
			}
			if n := strings.Count(got, "of gated."); n != min(tc.gated, tc.named) {
				t.Errorf("%d of the gated calls are named: %s", n, got)
			}
			if strings.Contains(got, "of free.") && strings.Index(got, "of free.") < strings.LastIndex(got, "of gated.") {
				t.Errorf("the gated calls do not come first: %s", got)
			}
		})
	}
}

// onAPipe is connect over pipes, as a client and the server it started are, and hangUp closes the
// one that the server reads, calls under way or not.
func onAPipe(t *testing.T, reg *registry.Registry, opts Options) (s *sdk.ClientSession, hangUp func()) {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	toServer, fromClient := io.Pipe()
	toClient, fromServer := io.Pipe()
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = Run(context.Background(), NewServer(reg, "test", opts),
			&sdk.IOTransport{Reader: toServer, Writer: fromServer}, 0, io.Discard)
		_ = fromServer.Close()
	}()
	s, err := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "0"}, nil).Connect(context.Background(),
		&sdk.IOTransport{Reader: toClient, Writer: fromClient}, nil)
	if err != nil {
		t.Fatal(err)
	}
	hangUp = func() {
		_ = fromClient.Close()
		select {
		case <-ended:
		case <-time.After(15 * time.Second):
			t.Fatal("the server stays up for refusals that wait for their row")
		}
	}
	return s, hangUp
}

// Through the server: what it is sent at once, and the record after it.
func TestTheRecordHoldsAFloodOfRefusalsInAFewRows(t *testing.T) {
	for name, call := range map[string]*sdk.CallToolParams{
		"of a tool that needs a grant": {Name: "demo_item_set", Arguments: map[string]any{"name": "x", "value": "y"}},
		"of a tool there is none of":   {Name: "no_such_tool"},
	} {
		t.Run(name, func(t *testing.T) {
			s, hangUp := onAPipe(t, testRegistry(t), Options{Agent: "claude", refusals: newBackoff(2, time.Hour, time.Hour, time.Hour)})
			const sent = 40
			var answered atomic.Int64
			var all sync.WaitGroup
			for range sent {
				all.Go(func() {
					_, _ = s.CallTool(context.Background(), call)
					answered.Add(1)
				})
			}
			until(t, "the ones with no place in the line are answered", func() bool {
				return answered.Load() == sent-refusedQueue-1
			})
			if rows := recorded(t, 2); len(rows) != 2 {
				t.Errorf("%d rows are written before any has had its turn", len(rows))
			}
			// The client hangs up, and the server with one client ends.
			hangUp()
			all.Wait()
			rows := recorded(t, 2+refusedQueue+1)
			if len(rows) != 2+refusedQueue+1 {
				t.Errorf("%d rows for %d calls", len(rows), sent)
			}
			if !slices.ContainsFunc(rows, func(e agentlog.Entry) bool {
				return strings.HasPrefix(e.Reason, fmt.Sprintf("%d calls refused", sent-2-refusedQueue))
			}) {
				t.Errorf("no row says how many calls have none: %+v", rows)
			}
			if rep, err := agentlog.Verify(); err != nil || rep.Broken != 0 {
				t.Errorf("the chain does not hold: %+v, %v", rep, err)
			}
		})
	}
}

// What a person answered is theirs to read back, whatever else the agent was refused.
func TestADenialIsRecordedAtOnceAndByItself(t *testing.T) {
	s, hangUp := onAPipe(t, testRegistry(t), Options{Agent: "claude", Consent: true, ConsentWait: 20 * time.Second,
		refusals: newBackoff(0, time.Hour, time.Hour, time.Hour)})
	for range refusedQueue + 1 {
		go func() { _, _ = s.CallTool(context.Background(), &sdk.CallToolParams{Name: "no_such_tool"}) }()
	}
	answer := identicalCalls(t, s, 1)
	defer hangUp()
	if err := consent.Decide(theQuestion(t).ID, false, "test"); err != nil {
		t.Fatal(err)
	}
	if got := answer()[0]; !strings.Contains(got, "core.consent.declined") {
		t.Errorf("answered %s", got)
	}
	if rows := recorded(t, 1); len(rows) != 1 || rows[0].Code != "core.consent.declined" {
		t.Errorf("recorded: %+v", rows)
	}
}

// Any number of identical calls wait on one question, each with arguments of its own to record.
func TestOneDenialIsOneRowAndACountOfTheOthers(t *testing.T) {
	s, hangUp := onAPipe(t, registryOf(t, plugin.Plugin{Name: "many", Summary: "test fixture", Capabilities: []plugin.Capability{{
		ID: "many.put", Summary: "Put", Safety: plugin.Write, Inputs: []plugin.Field{{Name: "value", Type: plugin.String, Help: "the value"}},
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil }}}}),
		Options{Agent: "claude", Consent: true, ConsentWait: 20 * time.Second})
	defer hangUp()
	const sent = refusalFree + 4
	seen := 0
	for asked := range 2 {
		value := strings.Repeat(fmt.Sprint(asked), 500)
		answer := identicalCallsOf(t, s, sent, "many_put", map[string]any{"value": value})
		if err := consent.Decide(theOneQuestion(t, sent).ID, false, "test"); err != nil {
			t.Fatal(err)
		}
		if n := holding(answer(), "core.consent.declined"); n != sent {
			t.Errorf("%d of %d calls were told of the answer", n, sent)
		}
		until(t, "every call is in the record", func() bool { _, calls := spokenFor(t); return calls == sent*(asked+1) })
		rows := recorded(t, 1)[seen:]
		seen += len(rows)
		// One count where the calls come back within refusedGather, and on a slow machine a few.
		if len(rows) < 2 || len(rows) > 5 {
			t.Fatalf("%d rows for one answer, want the call and a count", len(rows))
		}
		if e := rows[0]; e.Auth != agentlog.Denied || e.Code != "core.consent.declined" || e.Args["value"] != value {
			t.Errorf("the row of the answer is %s, %s, without what was asked", e.Auth, e.Code)
		}
		for _, e := range rows[1:] {
			if e.Calls > 1 && !strings.HasSuffix(e.Reason, fmt.Sprintf(": %d of many.put (core.consent.declined)", e.Calls)) {
				t.Errorf("another row is for %d calls: %s", e.Calls, e.Reason)
			}
		}
	}
}

// The approval went to this call, so its row is the answer's, as that of a denial is.
func TestACallRefusedAfterItsApprovalIsRecordedAtOnce(t *testing.T) {
	const slow = 20 * time.Second
	var f *profileFixture
	f = newProfileFixture(t, withALogin, func(o *Options) {
		o.Consent, o.ConsentWait, o.refusals = true, 20*time.Second, newBackoff(0, time.Hour, slow, slow)
		o.Active = func() string { return "" }
		o.Secrets = func(string) (string, *view.Error) {
			f.rewrite(t, "plugins: {}\n")
			return "x", nil
		}
	})
	_ = answerWhenAsked(t, true)
	sent := time.Now()
	assertCode(t, f.call(t, map[string]any{"profile": "staging"}), "core.profile.moved")
	if took := time.Since(sent); took > slow/2 {
		t.Errorf("it is answered after %s, and its row written no sooner", took)
	}
	if e := recorded(t, 1)[0]; e.Auth != agentlog.Live || e.Code != "core.profile.moved" {
		t.Errorf("recorded as %s, %s", e.Auth, e.Code)
	}
}

func TestTheRowsKnowWhichToolsNeedAGrant(t *testing.T) {
	all := testRegistry(t).Capabilities()
	r := newRefusedRows(Options{}, all, all)
	for id, want := range map[string]bool{"demo.item.list": false, "demo.item.set": true, "demo.item.reveal": true} {
		if got, offered := r.tools[id]; !offered || got != want {
			t.Errorf("%s: offered %v, needs a grant %v, want %v", id, offered, got, want)
		}
	}
}

// A tool that is left out (`--area`, a person's alone) is none to the agent. The person reads
// which one it asked for, in the row that counts calls as in the row of one.
func TestAToolThatIsNotOfferedIsNamedWhereItsCallsAreCounted(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	s := connectWith(t, testRegistry(t), Options{Agent: "claude", Areas: []string{"other"},
		refusals: newBackoff(0, time.Hour, 200*time.Millisecond, 200*time.Millisecond)})
	const sent = refusedQueue + 8
	var all sync.WaitGroup
	for range sent {
		all.Go(func() { _, _ = s.CallTool(t.Context(), &sdk.CallToolParams{Name: "demo_item_set"}) })
	}
	all.Wait()
	counted := 0
	for _, e := range recorded(t, 2) {
		if e.Cap != "demo_item_set" {
			t.Errorf("a row of %d calls names %q and says %q", max(1, e.Calls), e.Cap, e.Reason)
		}
		if e.Calls > 1 {
			counted++
		}
	}
	if counted == 0 {
		t.Error("no row counts calls, so this proves nothing")
	}
}

func TestToolsThatAreNotOfferedTakeNoPlaceOfAGatedCall(t *testing.T) {
	all := []plugin.Capability{{ID: "kv.rm", Safety: plugin.Destructive}}
	for i := range 2 * mostKinds {
		all = append(all, plugin.Capability{ID: fmt.Sprintf("out.rm%d", i), Safety: plugin.Destructive})
	}
	rest := theRest{tools: newRefusedRows(Options{}, all[:1], all).tools}
	for _, c := range all[1:] {
		rest.count(agentlog.Entry{Cap: plugin.ToolName(c.ID), Code: unknownTool})
	}
	rest.count(agentlog.Entry{Cap: "kv.rm", Code: "core.grant.required"})
	if got := rest.entry().Reason; !strings.Contains(got, ": 1 of kv.rm (core.grant.required), 1 of out_rm0 (core.mcp.unknown), ") {
		t.Errorf("the row says %s", got)
	}
}

func TestEachDenialHasARowOfItsOwn(t *testing.T) {
	r := newRefusedRows(Options{}, nil, nil)
	for i := range 3 * consent.MaxParked {
		id := fmt.Sprint(i)
		if r.answered(id) != rowAtOnce || r.answered(id) != rowCounted {
			t.Errorf("the first call of question %d has no row at once, or the next one has", i)
		}
	}
	if len(r.denied) != consent.MaxParked {
		t.Errorf("%d questions are remembered", len(r.denied))
	}
}
