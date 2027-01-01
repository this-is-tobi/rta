package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestWhatOneCallerHasUnderWayIsCountedUntilItIsAnswered(t *testing.T) {
	u := newUnderway(3, 100)
	begin := func(key string, size int) func() {
		t.Helper()
		done, why := u.begin(key, size)
		if why != "" {
			t.Fatalf("a call of %d bytes is refused: %s", size, why)
		}
		return done
	}
	refused := func(key string, size int, want string) {
		t.Helper()
		if _, why := u.begin(key, size); !strings.Contains(why, want) {
			t.Errorf("a call of %d bytes more: %q, want %q", size, why, want)
		}
	}
	// Too heavy for the bound, and nothing it could wait for.
	begin("a", 500)()

	first := begin("a", 60)
	second := begin("a", 40)
	refused("a", 1, "100 B of arguments")
	begin("b", 60)
	second()
	begin("a", 20)
	begin("a", 20)
	refused("a", 0, "3 calls")
	first()
	begin("a", 60)
	refused("a", 0, "3 calls")
	if len(u.callers) != 2 {
		t.Errorf("%d callers are remembered, want 2", len(u.callers))
	}
}

func TestACallerWithNothingUnderWayIsForgotten(t *testing.T) {
	u := newUnderway(3, 100)
	done, _ := u.begin("a", 10)
	done()
	if len(u.callers) != 0 {
		t.Errorf("%d callers are remembered", len(u.callers))
	}
}

// What a client sends beside the arguments is held for as long as they are.
func TestACallWeighsAllThatItsClientPutInIt(t *testing.T) {
	long := strings.Repeat("x", 1000)
	for name, p := range map[string]*sdk.CallToolParamsRaw{
		"its arguments": {Arguments: json.RawMessage(`{"a":"` + long + `"}`)},
		"its name":      {Name: long},
		"its _meta":     {Meta: sdk.Meta{"a": long}},
		"its state":     {RequestState: long},
	} {
		if got := weight(p); got < 1000 || got > 1200 {
			t.Errorf("%s: weighs %d", name, got)
		}
	}
}

// waitingRoom is a free read that does not return until let go, and how many calls are in it.
func waitingRoom(t *testing.T) (reg plugin.Plugin, in *atomic.Int64, letGo func()) {
	t.Helper()
	in, over := &atomic.Int64{}, make(chan struct{})
	return plugin.Plugin{Name: "many", Summary: "test tools", Capabilities: []plugin.Capability{{
		ID: "many.look", Summary: "Look", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "at", Type: plugin.String, Help: "h"}},
		Run: func(context.Context, plugin.Request) (view.View, error) {
			in.Add(1)
			defer in.Add(-1)
			<-over
			return view.Text{Body: "ok"}, nil
		},
	}}}, in, sync.OnceFunc(func() { close(over) })
}

// atOnce is what a call is answered, which has to come while the others are under way.
func atOnce(t *testing.T, s *sdk.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	res, err := s.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Errorf("one more call is not answered: %v", err)
		return ""
	}
	return contentText(t, res)
}

func TestACallPastTheBoundIsRefusedAtOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		bound *underway
		extra map[string]any
		want  string
	}{
		"of calls":     {newUnderway(3, 1000), nil, "3 calls of this client are under way"},
		"of arguments": {newUnderway(30, 1000), map[string]any{"at": strings.Repeat("x", 900)}, "more than 1000 B of arguments"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			p, in, letGo := waitingRoom(t)
			defer letGo()
			s := connectWith(t, registryOf(t, p), Options{Agent: "claude", underway: tc.bound})
			answers := identicalCallsOf(t, s, 3, "many_look", nil)
			until(t, "three calls are under way", func() bool { return in.Load() == 3 })

			got := atOnce(t, s, "many_look", tc.extra)
			if !strings.Contains(got, "core.mcp.underway") || !strings.Contains(got, tc.want) || !strings.Contains(got, "wait for the answers") {
				t.Errorf("answered %s", got)
			}
			if rows := recorded(t, 1); len(rows) != 1 || rows[0].Cap != "many.look" || rows[0].Tool != "many_look" ||
				rows[0].Code != "core.mcp.underway" || rows[0].Outcome != agentlog.Refused || rows[0].Agent != "claude" {
				t.Errorf("recorded as %+v", rows)
			}
			letGo()
			if n := holding(answers(), itRan); n != 3 {
				t.Errorf("%d of the three under way ran", n)
			}
			if res := callTool(t, s, "many_look", tc.extra); res.IsError {
				t.Errorf("refused once the others were answered: %s", contentText(t, res))
			}
		})
	}
}

// One of them waits to say how many there were, and no other holds a place or an answer up.
func TestCallsPastTheBoundTakeNoPlaceInTheLine(t *testing.T) {
	p, in, letGo := waitingRoom(t)
	defer letGo()
	s, hangUp := onAPipe(t, registryOf(t, p), Options{Agent: "claude", underway: newUnderway(1, 1000),
		refusals: newBackoff(0, time.Hour, time.Hour, time.Hour)})
	defer hangUp()
	defer letGo()
	const more = 8
	var answered atomic.Int64
	send := func() {
		_, _ = s.CallTool(context.Background(), &sdk.CallToolParams{Name: "many_look"})
		answered.Add(1)
	}
	go send()
	until(t, "one is under way", func() bool { return in.Load() == 1 })
	for range more {
		go send()
	}
	until(t, "all but one of the others are answered", func() bool { return answered.Load() == more-1 })
}

// The bounds a server has leave an agent its few dozen reads at once.
func TestAnAgentMaySendAFewDozenReadsAtOnce(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	p, in, letGo := waitingRoom(t)
	defer letGo()
	s := connectWith(t, registryOf(t, p), Options{})
	const sent = 50
	answers := identicalCallsOf(t, s, sent, "many_look", map[string]any{"at": strings.Repeat("x", 10_000)})
	until(t, "all are under way", func() bool { return in.Load() == sent })
	letGo()
	if n := holding(answers(), itRan); n != sent {
		t.Errorf("%d of %d ran", n, sent)
	}
}

// Refused at once they would otherwise be rows as fast as they are sent.
func TestCallsPastTheBoundAreCountedInTheRecordAndNotListed(t *testing.T) {
	l := newInLine()
	const sent = 30
	for range sent {
		before := l.waits() + int(l.answered.Load())
		go func() {
			l.add(context.Background(), "a", agentlog.Entry{Cap: "kv.get", Code: "core.mcp.underway"}, rowCounted)
			l.answered.Add(1)
		}()
		until(t, "one more", func() bool { return l.waits()+int(l.answered.Load()) > before })
	}
	if n := l.answered.Load(); n != sent-1 {
		t.Errorf("%d of %d are answered at once, want all but the one that speaks for them", n, sent)
	}
	l.next()
	until(t, "the count is written", func() bool { return len(l.written()) == 1 })
	if e := l.written()[0]; e.Calls != sent {
		t.Errorf("it is for %d calls: %s", e.Calls, e.Reason)
	}
}

// Over HTTP a client that hangs up cancels nothing, so what it left is under way as before,
// and as many calls come in one request as it has room for.
func TestCallsLeftByTheirClientAreUnderWay(t *testing.T) {
	const most, inOne = 3, 10
	call := func(id int) string {
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"demo_item_list","arguments":{"name":"x"}}}`, id)
	}
	var many []string
	for i := range inOne {
		many = append(many, call(1000+i))
	}
	for name, requests := range map[string][]string{
		"one in each request": {call(1000), call(1001), call(1002)},
		"all in one request":  {"[" + strings.Join(many, ",") + "]"},
	} {
		t.Run(name, func(t *testing.T) {
			pace, waiting, turn := onePassing(t)
			defer turn()
			addr := startRemote(t, Options{Remote: true, pace: pace, underway: newUnderway(most, 1<<20)}, StaticTokenVerifier(map[string]string{
				"tok-a-0123456789abcdef": "alice", "tok-b-0123456789abcdef": "bob"}))
			alice := newByHand(t, "http://"+addr, "tok-a-0123456789abcdef")
			bob, err := openSession(t.Context(), t, "http://"+addr, "tok-b-0123456789abcdef")
			if err != nil {
				t.Fatal(err)
			}
			if got := alice.said(t, call(1)); strings.Contains(got, "isError") {
				t.Fatal(got)
			}
			for i, request := range requests {
				ctx, hangUp := context.WithCancel(t.Context())
				left := make(chan struct{})
				go func() {
					defer close(left)
					if res, err := alice.post(ctx, request); err == nil {
						_, _ = io.Copy(io.Discard, res.Body)
						_ = res.Body.Close()
					}
				}()
				waiting(most * (i + 1) / len(requests))
				hangUp()
				<-left
			}
			sent := strings.Count(strings.Join(requests, ""), "tools/call")
			until(t, "the ones past the bound are refused", func() bool { _, n := spokenFor(t); return n == 1+sent-most })
			if got := alice.said(t, call(2)); !strings.Contains(got, "core.mcp.underway") {
				t.Errorf("one more call of the client that hung up on %d was answered %s", most, got)
			}
			// What is hers takes no place from another.
			if res := callTool(t, bob, "demo_item_list", map[string]any{"name": "x"}); res.IsError {
				t.Errorf("the other client was refused: %s", contentText(t, res))
			}
		})
	}
}
