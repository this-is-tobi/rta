package pluginhost

import (
	"context"
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// A plugin runs in its own process and never sees the CLI's standard input, so what its
// declaration says is all the host has to read the pipe by: the marker reaches it, and
// the input is optional on the CLI, where the pipe is, and required everywhere else.
func TestAPluginsPipedInputIsTakenAsABuiltInsIs(t *testing.T) {
	c := &Client{Identity: Identity{Path: "/plugins/rta-plugin-demo"}}
	if err := c.adopt(wire.PluginToProto(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{{
		ID: "demo.decode", Summary: "decode", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return nil, nil },
		Inputs: []plugin.Field{
			{Name: "token", Type: plugin.Secret, Positional: true, Piped: true, Help: "the token"},
		},
	}}})); err != nil {
		t.Fatalf("a plugin with a Piped input was refused: %v", err)
	}
	f := c.Declared.Capabilities[0].Inputs[0]
	if !f.Piped || f.Required {
		t.Errorf("it arrived as Piped %v, Required %v", f.Piped, f.Required)
	}
	for s, required := range map[plugin.Surface]bool{
		plugin.SurfaceCLI: false, plugin.SurfaceMCP: true, plugin.SurfaceTUI: true,
	} {
		if got := f.RequiredOn(s); got != required {
			t.Errorf("surface %q requires it: %v, want %v", s, got, required)
		}
	}
}

// uncalled is a plugin process no call may reach.
type uncalled struct {
	rtav1.PluginServiceClient
	t *testing.T
}

func (u uncalled) Call(context.Context, *rtav1.CallRequest, ...grpc.CallOption) (*rtav1.CallResponse, error) {
	u.t.Error("the plugin was called")
	return &rtav1.CallResponse{}, nil
}

// The connection carries text alone. Bytes that are none were refused by the transport,
// as a plugin that could not be talked to, and the input that held them was not named.
func TestAValueThatIsNoTextIsRefusedByItsInput(t *testing.T) {
	inputs := []plugin.Field{
		{Name: "text", Type: plugin.Text, Positional: true, Piped: true},
		{Name: "tag", Type: plugin.StringSlice},
		{Name: "limit", Type: plugin.Int},
	}
	run := func(stub rtav1.PluginServiceClient, values map[string]any, s plugin.Surface) error {
		dst := plugin.Capability{ID: "demo.seal", Summary: "seal", Safety: plugin.Read, Inputs: inputs}
		(&Client{stub: stub}).attach(&dst, wire.CapabilityToProto(dst))
		_, err := dst.Run(context.Background(), plugin.NewRequest(values, false, false).WithSurface(s))
		return err
	}
	picture := string([]byte{0x89, 'P', 'N', 'G', 0xff})
	for _, tc := range []struct {
		values map[string]any
		s      plugin.Surface
		input  string
		says   []string
	}{
		{map[string]any{"text": picture}, plugin.SurfaceCLI, "text", []string{"<text> is not text", "`rta codec b64`"}},
		{map[string]any{"text": picture}, plugin.SurfaceTUI, "text", []string{"is not text", "`codec.b64`"}},
		{map[string]any{"text": "a", "tag": []string{"b", picture}}, plugin.SurfaceCLI, "tag", []string{"--tag is not text"}},
	} {
		err := run(uncalled{t: t}, tc.values, tc.s)
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "core.input.text" || verr.Input != tc.input {
			t.Errorf("%s over %q: %v, want core.input.text naming %s", tc.input, tc.s, err, tc.input)
			continue
		}
		for _, want := range tc.says {
			if !strings.Contains(verr.Message+" "+verr.Hint, want) {
				t.Errorf("%s over %q: %q (%q) does not say %q", tc.input, tc.s, verr.Message, verr.Hint, want)
			}
		}
		if strings.Contains(verr.Message, "PNG") {
			t.Errorf("the refusal repeats the value: %q", verr.Message)
		}
	}
	good := map[string]any{"text": "caf\u00e9\n\x00", "tag": []string{"b"}, "limit": int64(3)}
	if err := run(answering{resp: &rtav1.CallResponse{}}, good, plugin.SurfaceCLI); err != nil {
		t.Errorf("text was refused: %v", err)
	}
}
