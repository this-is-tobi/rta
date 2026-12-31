package sdk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/frames"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// A client that a library made reads the proxy by itself, and so does a program the plugin
// starts. Where rta started the process, one that does not read is refused to both.
func TestNoCallOfAPluginGoesPastAProxyThatDoesNotRead(t *testing.T) {
	const value = "http://user:50%@proxy.corp:3128"
	if os.Getenv("SDK_TEST_PROXY") != "" {
		proxy, err := http.ProxyFromEnvironment(&http.Request{URL: &url.URL{Scheme: "https", Host: "a.example"}})
		said, runErr := exec.Command("/bin/sh", "-c", `echo "$HTTPS_PROXY"`).Output()
		fmt.Printf("%v %v %s", proxy, errors.Join(err, runErr), said)
		os.Exit(0)
	}
	const refused = "http://https-proxy-does-not-read.invalid:0/@"
	for how, tc := range map[string]struct{ variable, want string }{
		"by rta":  {frames.Variable + "=" + frames.Value, refused + " <nil> " + refused + "\n"},
		"by hand": {frames.Variable + "=", "<nil> <nil> " + value + "\n"},
	} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestNoCallOfAPluginGoesPastAProxyThatDoesNotRead$")
		cmd.Env = []string{"SDK_TEST_PROXY=1", "HTTPS_PROXY=" + value, tc.variable}
		// Only what it was asked for: a test binary built for coverage has a warning of its
		// own on the other stream.
		if out, err := cmd.Output(); err != nil || string(out) != tc.want {
			t.Errorf("started %s, it said %q (%v), want %q", how, out, err, tc.want)
		}
	}
}

// The host reads a pipe up to plugin.MaxPiped: a document the plugin's own bound on a
// request (maxCall) is under was read whole and then refused by the transport, as a
// plugin that could not be talked to.
func TestACallAsLargeAsAPipeMayBeReachesTheHandler(t *testing.T) {
	p := plugin.Plugin{Name: "demo", Summary: "d", Capabilities: []plugin.Capability{{
		ID: "demo.count", Summary: "count", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "text", Type: plugin.Text, Positional: true, Piped: true}},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			return view.Text{Body: strconv.Itoa(len(req.String("text")))}, nil
		},
	}}}
	ours, theirs, err := frames.Pair()
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = frames.Serve(theirs, maxCall, newServer(p)) }()
	host := frames.NewClient(ours)
	t.Cleanup(host.Close)

	resp, err := host.Call(context.Background(), &rtav1.CallRequest{
		CapabilityId: "demo.count",
		Values:       map[string]*rtav1.Value{"text": wire.ValueToProto(strings.Repeat("a", plugin.MaxPiped))},
	}, 0)
	if err != nil {
		t.Fatalf("a call holding the most a pipe may: %v", err)
	}
	if got, _ := wire.ViewFromProto(resp.GetView()).(view.Text); got.Body != strconv.Itoa(plugin.MaxPiped) {
		t.Errorf("the handler was handed %s bytes, want %d", got.Body, plugin.MaxPiped)
	}
}

// A plugin says what it is before it serves, and may run a program to find out. That
// one has no part in the connection either, which is there from the start.
func TestWhatAPluginRunsBeforeItServesHasNoConnection(t *testing.T) {
	if os.Getenv("SDK_TEST_PLUGIN") != "" {
		said, err := exec.Command("/bin/sh", "-c", "if (: <&3) 2>/dev/null; then echo held; else echo not held; fi").CombinedOutput()
		fmt.Fprintf(os.NewFile(frames.Descriptor, "rta"), "%s%v", said, err)
		os.Exit(0)
	}
	ours, theirs, err := frames.Pair()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ours.Close() }()
	cmd := exec.Command(os.Args[0], "-test.run=^TestWhatAPluginRunsBeforeItServesHasNoConnection$")
	cmd.Env = append(os.Environ(), "SDK_TEST_PLUGIN=1", frames.Variable+"="+frames.Value)
	cmd.ExtraFiles = []*os.File{theirs}
	err = cmd.Start()
	_ = theirs.Close()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(ours)
	if err := errors.Join(err, cmd.Wait()); err != nil {
		t.Fatal(err)
	}
	if got := string(raw); got != "not held\n<nil>" {
		t.Errorf("a program it ran first said %q", got)
	}
}
