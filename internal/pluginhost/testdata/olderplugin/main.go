// Command olderplugin is a plugin built before rta gave each one its connection
// (internal/frames): it serves gRPC through go-plugin, set up as the SDK of that time
// set it up, and refuses to run for anybody who does not say go-plugin's word.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"syscall"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

func declared() plugin.Plugin {
	return plugin.Plugin{
		Name: "hello", Summary: "built on an earlier SDK", Version: "0.1.0",
		Capabilities: []plugin.Capability{{
			ID: "hello.greet", Summary: "greet somebody, at length", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{
				{Name: "name", Type: plugin.String, Positional: true, Required: true, Help: "who"},
				{Name: "lang", Type: plugin.String, Help: "language code",
					Suggest: func(context.Context, plugin.Request) []string { return nil }},
				{Name: "bytes", Type: plugin.Int, Help: "answer with that many bytes"},
			},
			Prefill: func(context.Context, plugin.Request) (map[string]any, error) { return nil, nil },
		}, {
			ID: "hello.languages", Summary: "what it can greet in", Safety: plugin.Read, Idempotent: true,
		}},
	}
}

func describe(context.Context, *rtav1.DescribeRequest) (*rtav1.DescribeResponse, error) {
	return &rtav1.DescribeResponse{Plugin: wire.PluginToProto(declared())}, nil
}

func call(_ context.Context, q *rtav1.CallRequest) (*rtav1.CallResponse, error) {
	values := wire.ValuesFromProto(q.GetValues())
	req := plugin.NewRequest(values, false, false)
	switch req.String("name") {
	case "nobody":
		return &rtav1.CallResponse{Result: &rtav1.CallResponse_Error{Error: wire.ErrorToProto(
			view.Errorf("hello.nobody", "there is nobody to greet").WithHint("name somebody"))}}, nil
	case "the end":
		// Past os.Stderr, which go-plugin has replaced with a stream nobody reads.
		_, _ = syscall.Write(syscall.Stderr, []byte("[ERROR] dying words\n"))
		os.Exit(3)
	}
	body := "Hello, " + req.String("name") + "!"
	return wire.AnswerToProto(view.Text{Body: body + strings.Repeat("!", req.Int("bytes"))}), nil
}

func prefill(context.Context, *rtav1.PrefillRequest) (*rtav1.PrefillResponse, error) {
	return &rtav1.PrefillResponse{Values: wire.ValuesToProto(map[string]any{"name": "somebody"})}, nil
}

func suggest(context.Context, *rtav1.SuggestRequest) (*rtav1.SuggestResponse, error) {
	return &rtav1.SuggestResponse{Values: []string{"en\tHello"}}, nil
}

func method[Q, A any](name string, handle func(context.Context, *Q) (*A, error)) grpc.MethodDesc {
	return grpc.MethodDesc{MethodName: name,
		Handler: func(_ any, ctx context.Context, decode func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
			q := new(Q)
			if err := decode(q); err != nil {
				return nil, err
			}
			return handle(ctx, q)
		}}
}

type served struct {
	goplugin.NetRPCUnsupportedPlugin
}

func (served) GRPCServer(_ *goplugin.GRPCBroker, s *grpc.Server) error {
	s.RegisterService(&grpc.ServiceDesc{ServiceName: "rta.v1.PluginService", HandlerType: (*any)(nil),
		Methods: []grpc.MethodDesc{
			method("Describe", describe), method("Call", call), method("Prefill", prefill), method("Suggest", suggest),
		}}, struct{}{})
	return nil
}

func (served) GRPCClient(context.Context, *goplugin.GRPCBroker, *grpc.ClientConn) (any, error) {
	return nil, fmt.Errorf("the host calls the service itself")
}

func main() {
	goplugin.Serve(&goplugin.ServeConfig{
		HandshakeConfig: goplugin.HandshakeConfig{ProtocolVersion: 1, MagicCookieKey: "RTA_PLUGIN", MagicCookieValue: "rule-them-all"},
		Plugins:         goplugin.PluginSet{"rta": served{}},
		GRPCServer:      goplugin.DefaultGRPCServer,
	})
}
