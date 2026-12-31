package pluginhost

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/internal/frames"
	"github.com/this-is-tobi/rta/pkg/plugin"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// exampleBuilds is where each example in another language is built (`make examples`).
var exampleBuilds = map[string]string{
	"TypeScript on Bun":  "../../examples/plugin-hello-typescript/dist/bun/rta-plugin-hello",
	"TypeScript on Node": "../../examples/plugin-hello-typescript/dist/node/rta-plugin-hello",
	"Rust":               "../../examples/plugin-hello-rust/target/release/rta-plugin-hello",
	"Python":             "../../examples/plugin-hello-python/dist/rta-plugin-hello",
}

// The example is one plugin in four languages. Each is held to the one in Go, message by
// message, since the ones in the other three owe nothing to the SDK: what they agree on is
// the protocol, and what the page says of it is enough to write one.
//
// They are built by tools that a Go developer need not have, so this is asked for
// (`make examples-test`), and one that was not built then is a failure.
func TestTheExampleIsTheSamePluginInEveryLanguage(t *testing.T) {
	if os.Getenv("RTA_EXAMPLES") == "" {
		t.Skip("`make examples-test` builds the examples in other languages and runs this")
	}
	// Of its own, so that no declaration is kept from the last run and each is started here.
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	_, inGo := open(t)
	for language, build := range exampleBuilds {
		t.Run(language, func(t *testing.T) {
			path, err := filepath.Abs(build)
			if err != nil {
				t.Fatal(err)
			}
			h := New()
			t.Cleanup(h.CloseAll)
			c, err := h.Open(context.Background(), path)
			if err != nil {
				t.Fatal(err)
			}
			if _, now := c.proc.(*spawned); !now {
				t.Fatalf("it was started as %T, and not the way the page is about", c.proc)
			}
			sameDeclaration(t, inGo, c)
			sameAnswers(t, inGo, c)
			holdsToTheConnection(t, c)
			passesOverAStop(t, path)
		})
	}
}

// answered is a context for one call. A plugin that lost its place in what it reads answers
// nothing more, and would be waited for until the whole run is given up.
func answered(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func sameDeclaration(t *testing.T, want, got *Client) {
	t.Helper()
	declared := func(c *Client) *rtav1.DescribeResponse {
		d, err := c.proc.Describe(answered(t), &rtav1.DescribeRequest{Protocol: frames.Protocol}, mostDeclared)
		if err != nil {
			t.Fatal(err)
		}
		if d.Plugin.Version == "" {
			t.Error("it has no version")
		}
		d.Plugin.Version = ""
		return d
	}
	same(t, "what it declares", declared(want), declared(got))
}

func sameAnswers(t *testing.T, want, got *Client) {
	t.Helper()
	for id, asked := range map[string][]map[string]any{
		"hello.greet": {
			{"name": "world", "lang": "en"},
			{"name": "you", "lang": "fr", "shout": true},
			{"name": "はじめまして", "lang": "ja", "shout": false},
			{"name": "nobody", "lang": "xx"},
			// What JavaScript finds in every object and Python in every class.
			{"name": "nobody", "lang": "constructor"},
			// Larger than a socket holds, so it comes and goes in pieces.
			{"name": strings.Repeat("a long name ", 1<<17), "lang": "es"},
		},
		"hello.languages": {{}},
	} {
		for _, values := range asked {
			q := callRequest(id, plugin.NewRequest(values, false, false))
			call := func(c *Client) *rtav1.CallResponse {
				a, err := c.proc.Call(answered(t), q, 0)
				if err != nil {
					t.Fatalf("%s of %.40v: %v", id, values, err)
				}
				return a
			}
			same(t, fmt.Sprintf("%s of %.40v", id, values), call(want), call(got))
		}
	}
	suggested := func(c *Client) *rtav1.SuggestResponse {
		a, err := c.proc.Suggest(answered(t), &rtav1.SuggestRequest{CapabilityId: "hello.greet", Field: "lang"}, mostUnasked)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	same(t, "what it suggests", suggested(want), suggested(got))
}

func same(t *testing.T, what string, want, got proto.Message) {
	t.Helper()
	if !proto.Equal(want, got) {
		t.Errorf("%s is\n%.3000s\nand in Go it is\n%.3000s", what, protojson.Format(got), protojson.Format(want))
	}
}

func holdsToTheConnection(t *testing.T, c *Client) {
	t.Helper()
	// It has no use for a prefill, so it is a kind it does not know, and says so.
	_, err := c.proc.Prefill(answered(t), &rtav1.PrefillRequest{CapabilityId: "hello.greet"}, mostUnasked)
	if !errors.As(err, new(*frames.FaultError)) || !strings.Contains(err.Error(), "does not know a request of kind 3") {
		t.Errorf("a kind it does not know came to %v", err)
	}
	// Nor a capability it does not have: that is an answer, for somebody to read.
	a, err := c.proc.Call(answered(t), &rtav1.CallRequest{CapabilityId: "hello.nothing"}, 0)
	if err != nil || a.GetError().GetCode() != "hello.nothing.failed" {
		t.Errorf("a capability it does not have came to %v, %v", a, err)
	}

	var asked sync.WaitGroup
	for i := range 100 {
		asked.Go(func() {
			ctx, cancel := context.WithCancel(answered(t))
			defer cancel()
			if i%5 == 0 {
				cancel()
			}
			name := fmt.Sprint("number ", i)
			a, err := c.proc.Call(ctx, callRequest("hello.greet", plugin.NewRequest(map[string]any{"name": name, "lang": "en"}, false, false)), 0)
			if i%5 != 0 && (err != nil || a.GetView().GetText().GetBody() != "Hello, "+name+"!") {
				t.Errorf("one of many calls at once, %s, came to %v, %v", name, a, err)
			}
		})
	}
	asked.Wait()

	p := c.proc.(*spawned)
	p.Close()
	if !p.gone(grace + killTimeout) {
		t.Error("it did not end when rta closed the connection, and was killed")
	}
	if !p.cmd.ProcessState.Success() {
		t.Errorf("told to end, it ended with %s%s", p.cmd.ProcessState, p.told())
	}
}

// passesOverAStop sends what the host sends only when a call is slower than the one who
// waits for it: a stop, which is the one frame that has no answer.
func passesOverAStop(t *testing.T, path string) {
	t.Helper()
	ours, theirs, err := frames.Pair()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path)
	cmd.Env = append(Environ(), frames.Variable+"="+frames.Value)
	cmd.ExtraFiles = []*os.File{theirs}
	err = cmd.Start()
	_ = theirs.Close()
	if err != nil {
		t.Fatal(err)
	}
	overdue := time.AfterFunc(30*time.Second, func() { _ = cmd.Process.Kill() })
	defer overdue.Stop()

	const describe, stop, answer = 1, 5, 0x80
	var asked []byte
	for _, f := range [][2]byte{{describe, 1}, {stop, 1}, {stop, 9}, {describe, 2}, {describe, 3}} {
		asked = append(asked, 0, 0, 0, 0, f[0], 0, 0, 0, f[1])
	}
	if _, err := ours.Write(asked); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		head := make([]byte, 9)
		if _, err := io.ReadFull(ours, head); err != nil {
			t.Fatalf("it answers no more: %v", err)
		}
		if head[4] != describe|answer {
			t.Errorf("call %d was answered with a frame of kind %d", head[8], head[4])
		}
		if _, err := io.CopyN(io.Discard, ours, int64(binary.BigEndian.Uint32(head))); err != nil {
			t.Fatal(err)
		}
	}
	_ = ours.Close()
	if err := cmd.Wait(); err != nil {
		t.Errorf("told to end, it ended with %v", err)
	}
}

// What the page shows of the example is what is run.
func TestTheProtocolPageShowsTheExampleThatIsRun(t *testing.T) {
	page, err := os.ReadFile(protocolPage)
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(string(page), "\n```ts\n")
	shown, _, ok := strings.Cut(after, "\n```\n")
	if !ok {
		t.Fatal("the page shows no TypeScript; if it moved, move this test with it")
	}
	source, err := os.ReadFile("../../examples/plugin-hello-typescript/src/connection.ts")
	if err != nil {
		t.Fatal(err)
	}
	for part := range strings.SplitSeq(shown, "\n\n// ...\n\n") {
		if !strings.Contains(string(source), part) {
			t.Errorf("the page shows this, which connection.ts does not say:\n%s", part)
		}
	}
}

// The limits on the page are the ones a plugin meets.
func TestTheProtocolPageGivesTheLimitsAPluginIsHeldTo(t *testing.T) {
	raw, err := os.ReadFile(protocolPage)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		fmt.Sprintf("| `DescribeResponse` | %d KiB |", mostDeclared>>10),
		fmt.Sprintf("| `PrefillResponse`, `SuggestResponse` | %d MiB |", mostUnasked>>20),
		fmt.Sprintf("| `CallResponse` to an agent | %d MiB,", plugin.DefaultResultLimit>>20),
		fmt.Sprintf("| A request, which carries what somebody piped in | %d MiB |", 4+plugin.MaxPiped>>20),
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the page does not say: %s", want)
		}
	}
	if grace != 2*time.Second {
		t.Errorf("a plugin has %s to end, and the page says two seconds", grace)
	}
}

const protocolPage = "../../docs/40-plugins/26-the-plugin-protocol.md"
