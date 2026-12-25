package sdk

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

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

// The host reads a pipe up to plugin.MaxPiped, and gRPC takes 4 MiB of a call unless it
// is told otherwise: a document between the two was read whole and then refused by the
// transport, as a plugin that could not be talked to.
func TestACallAsLargeAsAPipeMayBeReachesTheHandler(t *testing.T) {
	p := plugin.Plugin{Name: "demo", Summary: "d", Capabilities: []plugin.Capability{{
		ID: "demo.count", Summary: "count", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "text", Type: plugin.Text, Positional: true, Piped: true}},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			return view.Text{Body: strconv.Itoa(len(req.String("text")))}, nil
		},
	}}}
	srv := grpcServer(nil)
	rtav1.RegisterPluginServiceServer(srv, newServer(p))
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient("passthrough:///demo", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	resp, err := rtav1.NewPluginServiceClient(conn).Call(context.Background(), &rtav1.CallRequest{
		CapabilityId: "demo.count",
		Values:       map[string]*rtav1.Value{"text": wire.ValueToProto(strings.Repeat("a", plugin.MaxPiped))},
	})
	if err != nil {
		t.Fatalf("a call holding the most a pipe may: %v", err)
	}
	if got, _ := wire.ViewFromProto(resp.GetView()).(view.Text); got.Body != strconv.Itoa(plugin.MaxPiped) {
		t.Errorf("the handler was handed %s bytes, want %d", got.Body, plugin.MaxPiped)
	}
}
