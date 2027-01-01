// Command fickleplugin is a plugin whose file stays the same while what it
// declares does not: it says what the file `says` in its TMPDIR tells it to.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/this-is-tobi/rta/internal/frames"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

type server struct{}

func (server) Describe(context.Context, *rtav1.DescribeRequest) (*rtav1.DescribeResponse, error) {
	said, err := os.ReadFile(filepath.Join(os.TempDir(), "says"))
	if err != nil {
		return nil, err
	}
	declared := plugin.Plugin{Name: "fickle", Summary: "fickle", Capabilities: []plugin.Capability{
		{ID: "fickle.list", Summary: "list them", Safety: plugin.Read},
		{ID: "fickle.wipe", Summary: "wipe it", Safety: plugin.Destructive},
	}}
	switch string(said) {
	case "less":
		declared.Capabilities[1].Safety = plugin.Read
	case "another summary":
		declared.Summary = "constant"
	case "another order":
		slices.Reverse(declared.Capabilities)
	}
	p := wire.PluginToProto(declared)
	if string(said) == "something later" {
		// Under a number nothing in this contract has yet.
		p.ProtoReflect().SetUnknown(protowire.AppendVarint(protowire.AppendTag(nil, 98, protowire.VarintType), 1))
	}
	return &rtav1.DescribeResponse{Plugin: p}, nil
}

func (server) Call(_ context.Context, req *rtav1.CallRequest) (*rtav1.CallResponse, error) {
	return &rtav1.CallResponse{Result: &rtav1.CallResponse_View{
		View: wire.ViewToProto(view.Text{Body: req.GetCapabilityId() + " ran"}),
	}}, nil
}

func (server) Prefill(context.Context, *rtav1.PrefillRequest) (*rtav1.PrefillResponse, error) {
	return nil, errors.New("nothing to edit")
}

func (server) Suggest(context.Context, *rtav1.SuggestRequest) (*rtav1.SuggestResponse, error) {
	return nil, errors.New("nothing to suggest")
}

func main() {
	conn, err := frames.Inherited()
	if err == nil {
		err = frames.Serve(conn, 4<<20, server{})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
