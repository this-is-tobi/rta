// Command newerplugin is a plugin built on an SDK later than this rta: it
// declares a restriction, a hint and answers with a kind of view that were all
// added to the contract since. The SDK beside it cannot say any of that, so it
// speaks the contract itself, and adds under numbers nothing here has yet the
// bytes a later SDK would send.
package main

import (
	"context"
	"fmt"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// later is a tag no message of this contract has a field for.
const later = 98

// release is set by the linker (-X main.release=before) to build the release before
// this one, which had no newer.item.wipe, or the one after, which has it without
// the restriction (after), or with the restriction set to something else (looser).
var release string

func declared() plugin.Plugin {
	p := plugin.Plugin{
		Name: "newer", Summary: "built on a later SDK", Version: "9.0.0",
		Capabilities: []plugin.Capability{
			{ID: "newer.item.list", Summary: "list the items", Safety: plugin.Read, Idempotent: true,
				Actions: []plugin.Action{
					{Key: "x", Label: "wipe", Target: "newer.item.wipe", Source: plugin.ActionRow},
					{Key: "enter", Label: "map", Target: "newer.item.map", Source: plugin.ActionRow},
				}},
			{ID: "newer.item.map", Summary: "answer with a map", Safety: plugin.Read, Idempotent: true},
			{ID: "newer.item.page", Summary: "answer with a map among sections", Safety: plugin.Read, Idempotent: true},
			{ID: "newer.item.wipe", Summary: "wipe an item, with two people", Safety: plugin.Destructive,
				Inputs: []plugin.Field{
					{Name: "key", Type: plugin.String, Help: "which item", Positional: true, Required: true},
					{Name: "tool", Type: plugin.String, Help: "the program that wipes", Local: true, Config: "tool"},
				}},
		},
		// In every release, and in this one behind a setting only newer.item.wipe reads.
		Runs: []plugin.Program{{Name: "shredder", Setting: "tool"}},
	}
	switch release {
	case "before":
		p.Version = "8.0.0"
		p.Capabilities = p.Capabilities[:3]
		p.Capabilities[0].Actions = nil
		p.Runs[0].Setting = ""
	case "after", "looser":
		p.Version = "10.0.0"
	}
	return p
}

// with is m as a later SDK sends it: with a field this contract does not have.
func with[M proto.Message](m M) M { return saying(m, "said later") }

func saying[M proto.Message](m M, what string) M {
	raw := protowire.AppendTag(nil, later, protowire.BytesType)
	m.ProtoReflect().SetUnknown(protowire.AppendString(raw, what))
	return m
}

type server struct {
	rtav1.UnimplementedPluginServiceServer
}

func (server) Describe(context.Context, *rtav1.DescribeRequest) (*rtav1.DescribeResponse, error) {
	p := wire.PluginToProto(declared())
	with(p.Capabilities[0])
	for _, wipe := range p.Capabilities[3:] {
		people := "two"
		if release == "looser" {
			people = "one will do"
		}
		if release != "after" {
			saying(wipe, people).Requires = append(wipe.Requires, "two_person")
		}
	}
	return &rtav1.DescribeResponse{Plugin: p}, nil
}

func (server) Call(_ context.Context, req *rtav1.CallRequest) (*rtav1.CallResponse, error) {
	answer := func(v *rtav1.View) (*rtav1.CallResponse, error) {
		return &rtav1.CallResponse{Result: &rtav1.CallResponse_View{View: v}}, nil
	}
	switch req.GetCapabilityId() {
	case "newer.item.map":
		return answer(with(&rtav1.View{}))
	case "newer.item.page":
		page := wire.ViewToProto(view.Sections{Items: []view.Section{
			{ID: "head", Title: "head", View: view.Text{Body: "before it"}},
			{ID: "map", Title: "map", View: view.Text{Body: "replaced below"}},
			{ID: "tail", Title: "tail", View: view.Text{Body: "after it"}},
		}})
		page.GetSections().Items[1].View = with(&rtav1.View{})
		return answer(page)
	case "newer.item.list", "newer.item.wipe":
		return answer(wire.ViewToProto(view.Text{Body: req.GetCapabilityId() + " ran"}))
	}
	return nil, fmt.Errorf("no capability %q", req.GetCapabilityId())
}

type served struct {
	goplugin.NetRPCUnsupportedPlugin
}

func (served) GRPCServer(_ *goplugin.GRPCBroker, s *grpc.Server) error {
	rtav1.RegisterPluginServiceServer(s, server{})
	return nil
}

func (served) GRPCClient(context.Context, *goplugin.GRPCBroker, *grpc.ClientConn) (any, error) {
	return nil, fmt.Errorf("the host dials the service itself")
}

func main() {
	goplugin.Serve(&goplugin.ServeConfig{
		HandshakeConfig: sdk.Handshake,
		Plugins:         goplugin.PluginSet{sdk.PluginSetName: served{}},
		GRPCServer:      goplugin.DefaultGRPCServer,
	})
}
