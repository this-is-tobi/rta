package mcp

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// owed is what the next call of key would wait, taking its token.
func owed(p *pacer, key string) time.Duration { return p.take(p.bucketFor(key), 1) }

func TestAPacerLetsABurstThroughAndThenHoldsToTheRate(t *testing.T) {
	now := time.Unix(1000, 0)
	p := newPacer(3, 2, 8)
	p.now = func() time.Time { return now }

	for i := 0; i < 3; i++ {
		if d := owed(p, "a"); d != 0 {
			t.Fatalf("call %d of the burst was held %v", i+1, d)
		}
	}
	// Empty: the next owes one token, which is half a second at two a second,
	// and the one after owes that and another.
	if d := owed(p, "a"); d != 500*time.Millisecond {
		t.Fatalf("the first call past the burst is held %v, want 500ms", d)
	}
	if d := owed(p, "a"); d != time.Second {
		t.Fatalf("the second call past the burst is held %v, want 1s", d)
	}
	// Someone else is not held for it.
	if d := owed(p, "b"); d != 0 {
		t.Fatalf("another caller was held %v for a's calls", d)
	}
	// Time repays the debt: after ten seconds the bucket is full again.
	now = now.Add(10 * time.Second)
	for i := 0; i < 3; i++ {
		if d := owed(p, "a"); d != 0 {
			t.Fatalf("call %d after the debt was repaid was held %v", i+1, d)
		}
	}
}

func TestAPacerForgetsACallerWhoseBucketRefilled(t *testing.T) {
	now := time.Unix(1000, 0)
	p := newPacer(2, 1, 4)
	p.now = func() time.Time { return now }
	owed(p, "a")
	now = now.Add(time.Minute)
	p.prune(now)
	if len(p.buckets) != 0 {
		t.Fatalf("a caller idle for a minute is still remembered: %v", p.buckets)
	}
}

func TestANilPacerHoldsNothing(t *testing.T) {
	var p *pacer
	if _, err := p.wait(context.Background(), "a", 1); err != nil {
		t.Fatalf("a nil pacer held a call: %v", err)
	}
}

// A call given up on while it waits is not run, and says so rather than
// holding the place it was waiting in.
func TestACallThatIsGivenUpOnWhileItWaitsDoesNotRun(t *testing.T) {
	p := newPacer(1, 0.5, 4)
	if _, err := p.wait(context.Background(), "a", 1); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := p.wait(ctx, "a", 1); err == nil {
		t.Fatal("a call that owed two seconds returned before its caller gave up")
	}
	if took := time.Since(started); took > time.Second {
		t.Fatalf("a call given up on at 50ms waited %v", took)
	}
	if got := len(p.buckets["a"].waiting); got != 0 {
		t.Fatalf("a call given up on kept its place: %d held", got)
	}
}

// What a call took and did not use is there for the next one: a client that gives up on its calls
// and sends them again is otherwise behind its own debt for good.
func TestACallThatIsGivenUpOnOwesNothing(t *testing.T) {
	p := newPacer(10, 1, 4)
	now := time.Now()
	p.now = func() time.Time { return now }
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	p.take(p.bucketFor("a"), 10)
	for range 20 {
		if held, err := p.wait(gone, "a", 8); !held || err == nil {
			t.Fatalf("a call that owes eight seconds did not wait: %v, %v", held, err)
		}
	}
	if got := p.take(p.bucketFor("a"), 1); got != time.Second {
		t.Errorf("the next call waits %v for one token at one a second", got)
	}
	// And no more than a caller that did nothing has.
	now = now.Add(time.Hour)
	b := p.bucketFor("a")
	p.take(b, 1)
	p.giveBack(b, 8)
	if got := p.take(b, 11); got != time.Second {
		t.Errorf("eleven tokens of a bucket of ten are a wait of %v", got)
	}
}

// Calls sent without waiting for the replies all run at once, each in a
// goroutine of its own, and a wait that came after their rows held the replies
// and nothing else: the rate held a loop that read each answer and let one that
// did not through at whatever the record's lock allowed. The wait comes first,
// and the calls past the places wait for a place, so the rate is the rate for
// both.
func TestCallsSentWithoutWaitingForRepliesAreHeldToTheRateToo(t *testing.T) {
	p := newPacer(2, 100, 4)
	const calls = 42
	started := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < calls; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = p.wait(context.Background(), "a", 1)
		}()
	}
	wg.Wait()
	// Forty calls past the burst at a hundred a second.
	if took := time.Since(started); took < 300*time.Millisecond {
		t.Fatalf("%d calls at once took %v: a flood that does not wait for replies is not held to the rate", calls, took)
	}
}

// A scripted client calling a free read in a loop wrote a row per call as fast
// as the transport carried them and replaced the record's whole history in
// minutes. Past its burst a caller is held to the rate, a call that needs a
// grant is not part of it, and a refusal has its own backoff.
func TestACallThatNeedsNoGrantIsPacedPastTheBurst(t *testing.T) {
	s := connect(t, Options{pace: newPacer(2, 20, 4)})

	started := time.Now()
	for i := 0; i < 8; i++ {
		if res := callTool(t, s, "demo_item_list", map[string]any{"name": "x"}); res.IsError {
			t.Fatalf("call %d was refused", i+1)
		}
	}
	// Six calls past a burst of two, each owing a twentieth of a second.
	if took := time.Since(started); took < 250*time.Millisecond {
		t.Fatalf("eight calls took %v: a loop of free reads is not held to the rate", took)
	}
}

// The same through the server, with the calls in flight together, and the
// measure is the record: a hold after a call's row only delays the reply, and
// every row was written at once.
func TestAPipelinedLoopOfFreeCallsWritesRowsAtTheRate(t *testing.T) {
	s := connect(t, Options{pace: newPacer(2, 40, 4)})

	var wg sync.WaitGroup
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = s.CallTool(context.Background(), &sdk.CallToolParams{
				Name: "demo_item_list", Arguments: map[string]any{"name": "x"}})
		}()
	}
	time.Sleep(250 * time.Millisecond)
	// A burst of two and ten more in a quarter of a second at forty a second;
	// the room is for a slow scheduler, and the loop it guards against wrote
	// all sixty.
	entries, err := agentlog.Read(100)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > 30 {
		t.Errorf("%d rows in a quarter of a second at 40 a second: a pipelined loop is not held to the rate", len(entries))
	}
	wg.Wait()
}

func TestACallCostsATokenForEachKiBOfItsRow(t *testing.T) {
	row := func(text int) agentlog.Entry {
		return agentlog.Entry{Cap: "codec.encode", Tool: "codec_encode", Agent: "claude", Client: "claude-code", Session: "1a2b3c4d",
			Args: map[string]any{"text": strings.Repeat("v", text)}}
	}
	for text, want := range map[int]int{0: 1, 400: 1, 10 << 10: 11, 15 << 10: 16,
		// Left out of the row, which is a small one again.
		100 << 10: 1} {
		if got := rowCost(row(text)); got != want {
			t.Errorf("a call of %d bytes costs %d tokens, want %d", text, got, want)
		}
	}
}

// passing is the pacer a server has, on a clock that only its own waits move, and how long
// those were.
func passing() (p *pacer, waited func() time.Duration) {
	var mu sync.Mutex
	start := time.Unix(1000, 0)
	now := start
	p = newPacer(openBurst, openRate, openQueue)
	p.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	p.after = func(d time.Duration) <-chan time.Time {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(d)
		over := make(chan time.Time, 1)
		over <- now
		return over
	}
	return p, func() time.Duration { return p.now().Sub(start) }
}

// texts is a free read of a text, which it says back where it fails.
func texts(t *testing.T) *registry.Registry {
	t.Helper()
	return registryOf(t, plugin.Plugin{Name: "text", Summary: "test fixture", Capabilities: []plugin.Capability{{
		ID: "text.look", Summary: "Look", Safety: plugin.Read, Inputs: []plugin.Field{{Name: "text", Type: plugin.String, Help: "the text"},
			{Name: "fails", Type: plugin.Bool, Help: "whether it does"}},
		Run: func(_ context.Context, r plugin.Request) (view.View, error) {
			if r.Bool("fails") {
				return nil, view.Errorf("text.bad", "nothing is known of %s", r.String("text"))
			}
			return view.Text{Body: "ok"}, nil
		}}}})
}

// The record is a number of bytes, and each of them is paid for whatever the calls are: what a
// caller adds is a KiB for each token, in hand or regained.
func TestALoopAddsNoMoreToTheRecordThanItPaysFor(t *testing.T) {
	for name, args := range map[string]map[string]any{
		"with the largest arguments": {"text": strings.Repeat("v", 15<<10)},
		"with errors as long":        {"text": strings.Repeat("v", 600), "fails": true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			p, waited := passing()
			p.burst = 5
			s := connectWith(t, texts(t), Options{Agent: "claude", pace: p})
			for range 15 {
				callTool(t, s, "text_look", args)
			}
			info, err := os.Stat(agentlog.Path())
			if err != nil {
				t.Fatal(err)
			}
			// What the last call owed once it had run is paid by the next.
			if paid := p.burst + waited().Seconds()*p.rate + 1; float64(info.Size()) > paid*1024 {
				t.Errorf("%d bytes are added for %.0f tokens", info.Size(), paid)
			}
		})
	}
}

// Somebody has a session of reads, and every so often a document in one of them.
func TestASessionWithAFewLargeArgumentsWaitsForNothing(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	p, waited := passing()
	s := connectWith(t, texts(t), Options{Agent: "claude", pace: p})
	document := strings.Repeat(`{"name": "a", "at": 1}`+"\n", 10<<10/23)
	for i := range 130 {
		text := "a few words"
		if i%5 == 0 {
			text = document
		}
		if res := callTool(t, s, "text_look", map[string]any{"text": text}); res.IsError {
			t.Fatal(contentText(t, res))
		}
	}
	if d := waited(); d != 0 {
		t.Errorf("it waited %s, though no time has passed between its calls", d)
	}
}

func TestAGrantedCallIsNotPaced(t *testing.T) {
	s := connect(t, Options{pace: newPacer(1, 1, 4)})
	allow(t, "demo.item.set", "")
	started := time.Now()
	for i := 0; i < 5; i++ {
		if res := callTool(t, s, "demo_item_set", map[string]any{}); res.IsError {
			t.Fatalf("call %d was refused", i+1)
		}
	}
	if took := time.Since(started); took > time.Second {
		t.Fatalf("five granted calls took %v: authority is spent per use, not paced", took)
	}
}
