package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestWhatOneCallerHasUnderWayIsCountedUntilItIsAnswered(t *testing.T) {
	u := newUnderway(3, load{100, 20})
	begin := func(key string, size int) func() {
		t.Helper()
		done, why := u.begin(key, load{bytes: size})
		if why != "" {
			t.Fatalf("a call of %d bytes is refused: %s", size, why)
		}
		return done
	}
	refused := func(key string, size int, want string) {
		t.Helper()
		if _, why := u.begin(key, load{bytes: size}); !strings.Contains(why, want) {
			t.Errorf("a call of %d bytes more: %q, want %q", size, why, want)
		}
	}
	// Too heavy for the bound, and nothing it could wait for.
	begin("a", 500)()

	first := begin("a", 60)
	second := begin("a", 40)
	refused("a", 1, "more than 100 B")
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

// A value takes two bytes at least, and some two hundred once it is read.
func TestTheValuesACallerHasUnderWayAreCountedToo(t *testing.T) {
	u := newUnderway(30, load{1 << 20, 20})
	first, _ := u.begin("a", load{100, 15})
	if _, why := u.begin("a", load{12, 6}); !strings.Contains(why, "more than 20 JSON values") {
		t.Errorf("six values more are answered %q", why)
	}
	if _, why := u.begin("a", load{10, 5}); why != "" {
		t.Errorf("as many as there may be are refused: %s", why)
	}
	first()
	if _, why := u.begin("a", load{30, 15}); why != "" {
		t.Errorf("as many as the first had are refused once it is over: %s", why)
	}
}

func TestACallerWithNothingUnderWayIsForgotten(t *testing.T) {
	u := newUnderway(3, load{100, 20})
	done, _ := u.begin("a", load{10, 10})
	done()
	if len(u.callers) != 0 {
		t.Errorf("%d callers are remembered", len(u.callers))
	}
}

// unread is the end of a stream that nobody is at.
type unread struct{ io.Writer }

func (unread) Close() error { return nil }

// What a client sends beside the arguments is held for as long as they are, whether the protocol
// knows it or not. Each message of a batch is taken for its largest.
func TestACallWeighsWhatItsClientSent(t *testing.T) {
	// Longer than what is read at once.
	arguments := `{"params":{"arguments":{"a":"` + strings.Repeat("x", 3*bodyPart/2) + `"}}}`
	unknown := `{"params":{"junk":` + lists(500) + `}}`
	for what, c := range map[string]struct{ sent, heaviest string }{
		"its arguments":      {arguments, arguments},
		"its id":             {`{"id":"` + strings.Repeat("x", 1000) + `"}`, `{"id":"` + strings.Repeat("x", 1000) + `"}`},
		"unknown to all":     {unknown, unknown},
		"white space":        {`{"params":{` + strings.Repeat(" ", 1000) + `}}`, `{"params":{` + strings.Repeat(" ", 1000) + `}}`},
		"lists in a call":    {`{"a":[[],[]],"b":[]}`, `{"a":[[],[]],"b":[]}`},
		"a batch":            {`[{},` + unknown + `,{"b":[1,2,3]},{}]`, unknown},
		"a batch at its end": {`[{},{},` + arguments + `]`, arguments},
	} {
		t.Run(what, func(t *testing.T) {
			var got load
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(c.sent))
			req.Header.Set("Mcp-Session-Id", "s")
			req.Header[loadHeader] = []string{"1 1", "0 0"}
			newBodyLimit().read(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = loadOf(&sdk.RequestExtra{Header: r.Header})
			})).ServeHTTP(httptest.NewRecorder(), req)
			// The comma before a message of a batch is taken for a part of it.
			if want := loadOfText(c.heaviest); got != want && got != (load{want.bytes + 1, want.values}) {
				t.Errorf("weighs %+v, want %+v", got, want)
			}
		})
	}
}

func loadOfText(text string) load {
	var c valueCount
	return load{bytes: len(text), values: c.add([]byte(text))}
}

func TestACallOverStdioWeighsWhatItsClientSent(t *testing.T) {
	long := strings.Repeat("x", 1000)
	for what, c := range map[string]struct{ id, params string }{
		"its id":      {long, `{}`},
		"its params":  {"1", `{"junk":` + lists(500) + `}`},
		"white space": {"1", `{` + strings.Repeat(" ", 1000) + `}`},
	} {
		t.Run(what, func(t *testing.T) {
			sent := `{"jsonrpc":"2.0","id":"` + c.id + `","method":"tools/call","params":` + c.params + "}\n"
			conn, err := weighed{&sdk.IOTransport{Reader: io.NopCloser(strings.NewReader(sent)), Writer: unread{io.Discard}}}.Connect(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			msg, err := conn.Read(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			extra, _ := msg.(*jsonrpc.Request).Extra.(*sdk.RequestExtra)
			want := loadOfText(c.params)
			want.bytes += len(c.id)
			if got := loadOf(extra); got != want {
				t.Errorf("weighs %+v, want %+v", got, want)
			}
		})
	}
}

// Calls that were not weighed would be one at a time, each being taken for the largest.
func TestCallsOverStdioAreUnderWayTogether(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	room, in, letGo := waitingRoom(t)
	server := NewServer(registryOf(t, room), "test", Options{})
	r, w := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- Run(context.Background(), server, &sdk.IOTransport{Reader: r, Writer: unread{io.Discard}}, 0, nil)
	}()
	t.Cleanup(func() { letGo(); _ = w.Close(); <-done })
	_, _ = io.WriteString(w, initialize+"\n"+`{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	for id := range 3 {
		_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"many_look","arguments":{}}}`+"\n", id+10)
	}
	until(t, "three calls are under way", func() bool { return in.Load() == 3 })
}

// What nobody weighed is not taken for nothing.
func TestACallThatNobodyWeighedIsTheLargest(t *testing.T) {
	for what, extra := range map[string]*sdk.RequestExtra{
		"nothing said": nil,
		"no header":    {},
		"no numbers":   {Header: http.Header{loadHeader: {"few"}}},
		"one number":   {Header: http.Header{loadHeader: {"12"}}},
	} {
		if got := loadOf(extra); got != mostLoad {
			t.Errorf("%s: weighs %+v", what, got)
		}
	}
}

// A refused call waits for its row, and is under way for nobody meanwhile.
func TestACallPastTheBoundIsNotHeldWhileItsRowWaits(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	opts := Options{underway: newUnderway(1, mostLoad)}
	done, _ := opts.underway.begin(refusalKey(t.Context(), opts), load{})
	defer done()
	r := &sdk.CallToolRequest{Params: &sdk.CallToolParamsRaw{Name: "many_look", Arguments: json.RawMessage(`{}`), Meta: sdk.Meta{"a": 1}}}
	res, err := boundCalls(nil, opts)(nil)(t.Context(), "tools/call", r)
	if err != nil || !strings.Contains(contentText(t, res.(*sdk.CallToolResult)), "many_look was not run") {
		t.Fatalf("answered %+v, %v", res, err)
	}
	if r.Params.Arguments != nil || r.Params.Meta != nil {
		t.Errorf("%+v is held", r.Params)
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
		"of calls":     {newUnderway(3, load{1000, 1000}), nil, "3 calls of this client are under way"},
		"of arguments": {newUnderway(30, load{1000, 1000}), map[string]any{"at": strings.Repeat("x", 900)}, "more than 1000 B as they were sent"},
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
	s, hangUp := onAPipe(t, registryOf(t, p), Options{Agent: "claude", underway: newUnderway(1, load{1000, 1000}),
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
			addr := startRemote(t, Options{Remote: true, pace: pace, underway: newUnderway(most, load{1 << 20, 1000})}, StaticTokenVerifier(map[string]string{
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
