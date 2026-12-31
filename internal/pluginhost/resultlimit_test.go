package pluginhost

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/this-is-tobi/rta/internal/frames"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

var (
	bigOnce sync.Once
	bigPath string
	bigErr  error
)

// big builds the plugin that answers with as many bytes as it is asked for.
func big(t *testing.T) string {
	t.Helper()
	bigOnce.Do(func() {
		dir, err := os.MkdirTemp(builtDir, "big-*")
		if err != nil {
			bigErr = err
			return
		}
		bigPath = filepath.Join(dir, BinaryName("big"))
		if out, err := exec.Command("go", "build", "-o", bigPath, "./testdata/bigplugin").CombinedOutput(); err != nil {
			bigErr = err
			t.Logf("building the big plugin: %s", out)
		}
	})
	if bigErr != nil {
		t.Fatalf("building the big plugin: %v", bigErr)
	}
	return bigPath
}

func dump(t *testing.T, bytes, limit int) (view.View, error) {
	t.Helper()
	h := New()
	t.Cleanup(h.CloseAll)
	c, err := h.Open(context.Background(), big(t))
	if err != nil {
		t.Fatalf("opening the plugin: %v", err)
	}
	var run plugin.Capability
	for _, cap := range c.Declared.Capabilities {
		if cap.ID == "big.dump" {
			run = cap
		}
	}
	req := plugin.NewRequest(map[string]any{"bytes": bytes}, false, false).WithResultLimit(limit)
	return run.Run(context.Background(), req)
}

// A plugin that answered with 100 MB took the server to 1.68 GB, because the
// host held the answer whole as it arrived and again at every step that followed.
// The limit a call is given goes to the connection with it, which refuses from the
// length the frame declares: the answer is not allocated, and what the caller is
// told is its size and how to ask for less.
func TestAnAnswerOverTheLimitIsRefusedBeforeItIsHeld(t *testing.T) {
	const answer = 64 << 20
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, err := dump(t, answer, 1<<20)
	runtime.ReadMemStats(&after)

	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "core.result.toolarge" {
		t.Fatalf("an answer of 64 MiB over a 1 MiB limit came back as %v, want core.result.toolarge", err)
	}
	if verr.Hint == "" {
		t.Error("the refusal says nothing of how to ask for less")
	}
	if held := after.TotalAlloc - before.TotalAlloc; held > 16<<20 {
		t.Errorf("the host allocated %d MiB for an answer it refused", held>>20)
	}
}

func TestAnAnswerUnderTheLimitIsReturned(t *testing.T) {
	v, err := dump(t, 100<<10, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if body := v.(view.Text).Body; len(body) != 100<<10 {
		t.Fatalf("the answer is %d bytes, want %d", len(body), 100<<10)
	}
}

// A surface that gave the call no limit, the CLI, is not bounded by this.
func TestACallGivenNoLimitIsNotBounded(t *testing.T) {
	v, err := dump(t, 6<<20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if body := v.(view.Text).Body; len(body) != 6<<20 {
		t.Fatalf("the answer is %d bytes, want %d", len(body), 6<<20)
	}
}

// talker is a plugin process that answers whatever is asked of it but a call with 64 MiB.
type talker struct {
	said string
}

func (s talker) Describe(context.Context, *rtav1.DescribeRequest) (*rtav1.DescribeResponse, error) {
	return &rtav1.DescribeResponse{Plugin: &rtav1.Plugin{Name: "big", Summary: s.said}}, nil
}

func (talker) Call(context.Context, *rtav1.CallRequest) (*rtav1.CallResponse, error) {
	return nil, errors.New("not a call")
}

func (s talker) Prefill(context.Context, *rtav1.PrefillRequest) (*rtav1.PrefillResponse, error) {
	return &rtav1.PrefillResponse{Values: map[string]*rtav1.Value{"text": {Kind: &rtav1.Value_StringValue{StringValue: s.said}}}}, nil
}

func (s talker) Suggest(context.Context, *rtav1.SuggestRequest) (*rtav1.SuggestResponse, error) {
	return &rtav1.SuggestResponse{Values: []string{s.said}}, nil
}

// Only the answer to a call was held to a limit. A declaration is read of a plugin that
// nobody has looked at yet, and a form and a completion ask while somebody types, so each
// could take the host's memory with no call made at all.
func TestWhatNoCallAskedForIsBoundedToo(t *testing.T) {
	served := func(size int) (*Client, *spawned) {
		ours, theirs, err := frames.Pair()
		if err != nil {
			t.Fatal(err)
		}
		go func() { _ = frames.Serve(theirs, mostUnasked, talker{said: strings.Repeat("x", size)}) }()
		p := &spawned{Client: frames.NewClient(ours), over: make(chan struct{})}
		t.Cleanup(p.Close)
		return &Client{proc: p, Identity: Identity{Path: "/plugins/big"}}, p
	}

	// Less of it than of the others: nobody has decided anything about who declares it.
	c, p := served(1 << 20)
	_, err := c.declaration(context.Background(), startTimeout)
	if err == nil {
		t.Fatal("a declaration of 1 MiB was read")
	}
	if err = p.unanswered(c.Identity, err); !strings.Contains(err.Error(), "declares 1.0 MiB, over the 512.0 KiB") {
		t.Errorf("a declaration of 1 MiB: %v", err)
	}
	c, _ = served(64 << 20)
	req := plugin.NewRequest(nil, false, false)
	if values, err := c.prefill(context.Background(), "big.dump", req); err == nil {
		t.Errorf("a form was handed %d bytes", len(values["text"].(string)))
	}
	if got := c.suggest(context.Background(), "big.dump", "text", req); got != nil {
		t.Errorf("a completion was handed %d bytes", len(got[0]))
	}
}
