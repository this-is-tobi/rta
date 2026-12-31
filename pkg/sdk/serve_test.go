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
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/frames"
	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// A plugin's own client, or a library's, goes out on the transport they all share, and a
// plugin that put a proxy of its own there before it was served has its reasons.
func TestAPluginsOwnClientReadsTheProxyVariableAsRtaDoes(t *testing.T) {
	type choice = func(*http.Request) (*url.URL, error)
	shared := http.DefaultTransport.(*http.Transport)
	before := shared.Proxy
	t.Cleanup(func() { shared.Proxy = before })
	own := http.ProxyURL(&url.URL{Scheme: "http", Host: "proxy.corp:3128"})
	for name, tc := range map[string]struct{ set, want choice }{
		"nothing of its own": {http.ProxyFromEnvironment, proxyenv.Proxy},
		"a proxy of its own": {own, own},
		"no proxy at all":    {nil, nil},
	} {
		shared.Proxy = tc.set
		if err := ServeErr(plugin.Plugin{}); err == nil {
			t.Fatal("a plugin that declares nothing was served")
		}
		if reflect.ValueOf(shared.Proxy).Pointer() != reflect.ValueOf(tc.want).Pointer() {
			t.Errorf("%s: the shared transport has another", name)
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
