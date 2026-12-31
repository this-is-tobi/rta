package pluginhost

import (
	"context"
	"errors"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/spelling"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// The plugin is told which profile a call came through and the kind of
// forward opened on it, for a receipt that names the connection again once
// the call is over, with whether that is there while a stopped call is not
// answered — and nothing else about the profile: the values it filled
// travel as values, like any other layer's, and nothing names where they came
// from.
func TestACallCarriesItsProfileAndTunnelToThePlugin(t *testing.T) {
	for _, tc := range []struct {
		profile string
		tunnel  plugin.Tunnel
		want    rtav1.Tunnel
	}{
		{"", plugin.TunnelNone, rtav1.Tunnel_TUNNEL_UNSPECIFIED},
		{"direct", plugin.TunnelNone, rtav1.Tunnel_TUNNEL_UNSPECIFIED},
		{"homelab", plugin.TunnelKube, rtav1.Tunnel_TUNNEL_KUBE},
		{"bastion", plugin.TunnelSSH, rtav1.Tunnel_TUNNEL_SSH},
	} {
		req := plugin.ResolveRequest(plugin.Capability{ID: "db.status"}, plugin.Inputs{
			Caller: map[string]any{"host": "127.0.0.1"}, ProfileName: tc.profile, Tunnel: tc.tunnel,
		}, false, false).WithSurface(plugin.SurfaceCLI)
		got := callRequest("db.status", req)
		if got.GetProfile() != tc.profile || got.GetTunnel() != tc.want || got.GetTunnelStays() != (tc.tunnel != plugin.TunnelNone) {
			t.Errorf("profile %q, tunnel %q: sent profile %q, tunnel %s that stays: %v", tc.profile, tc.tunnel,
				got.GetProfile(), got.GetTunnel(), got.GetTunnelStays())
		}
		if got.GetCapabilityId() != "db.status" || got.GetSurface() != rtav1.Surface_SURFACE_CLI ||
			got.GetValues()["host"].GetStringValue() != "127.0.0.1" {
			t.Errorf("the rest of the call went missing: %v", got)
		}
	}
}

// What the operator trusted for the server a call reaches is sent to the
// plugin, and the coordinate of the forward it reaches that server through is
// not: the plugin is told the profile's name and never where it points.
func TestACallCarriesWhatWasTrustedAndNeverTheCoordinate(t *testing.T) {
	coordinate := "kube:homelab/vault/svc/vault:8200"
	req := plugin.ResolveRequest(plugin.Capability{ID: "vault.kv.get"}, plugin.Inputs{
		Caller: map[string]any{"url": "https://127.0.0.1:5000"}, ProfileName: "homelab", Tunnel: plugin.TunnelKube,
		Coordinate: coordinate,
	}, false, false).WithSurface(plugin.SurfaceMCP).WithTrusted([][]byte{[]byte("trusted")})
	if req.Coordinate() != coordinate {
		t.Fatalf("the request lost its coordinate: %q", req.Coordinate())
	}
	got := callRequest("vault.kv.get", req)
	if len(got.GetTrusted()) != 1 || string(got.GetTrusted()[0]) != "trusted" {
		t.Errorf("sent trusted %q", got.GetTrusted())
	}
	wired, err := proto.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(wired), "homelab/vault") {
		t.Errorf("the coordinate crossed to the plugin: %q", wired)
	}
	// A coordinate without a forward is none: nothing was opened on it.
	direct := plugin.ResolveRequest(plugin.Capability{ID: "vault.kv.get"}, plugin.Inputs{
		ProfileName: "homelab", Coordinate: coordinate}, false, false)
	if direct.Coordinate() != "" {
		t.Errorf("a direct call carried coordinate %q", direct.Coordinate())
	}
}

// A plugin that speaks the protocol itself can answer a call with an Error that
// holds nothing, and the caller was shown ERROR and not one word more. It is
// named for what it is, and says what to do, in the words of its reader: the
// plugin's own upgrade at a terminal, and to an agent the operator's to run. Any
// other failure crosses as the plugin wrote it.
func TestAnEmptyFailureFromAPluginIsNamedForWhatItIs(t *testing.T) {
	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceCLI: "— `rta plugin upgrade qdrant` moves it",
		plugin.SurfaceTUI: "— `rta plugin upgrade qdrant` moves it",
		plugin.SurfaceMCP: "— ask the operator to run `rta plugin upgrade qdrant`, which moves it",
	} {
		got := failure("qdrant.collection.list", sf, &rtav1.Error{})
		if got.Code != "plugin.error.empty" || !strings.Contains(got.Message, "qdrant.collection.list") ||
			!strings.Contains(got.Hint, want) {
			t.Errorf("over %s, an empty failure reads %+v", sf, got)
		}
		if hits := spelling.ForPlugin(plugin.Plugin{Name: "qdrant"}).Find(got.Hint, false); sf == plugin.SurfaceMCP && len(hits) > 0 {
			t.Errorf("the hint an agent reads spells a terminal's: %q", hits)
		}
	}
	written := &rtav1.Error{Code: "qdrant.conn.failed", Message: "could not reach", Hint: "is it up?", Retryable: true}
	if got := failure("qdrant.overview", plugin.SurfaceMCP, written); got.Code != "qdrant.conn.failed" || got.Message != "could not reach" ||
		got.Hint != "is it up?" || !got.Retryable {
		t.Errorf("a written failure crossed as %+v", got)
	}
	// A code alone, or a message alone, is still the plugin's own word.
	if got := failure("qdrant.overview", plugin.SurfaceCLI, &rtav1.Error{Code: "qdrant.x"}); got.Code != "qdrant.x" {
		t.Errorf("a coded failure with no message was replaced: %+v", got)
	}
}

// answering is a plugin process that gives every call one answer.
type answering struct {
	stubbed
	resp *rtav1.CallResponse
}

func (a answering) Call(context.Context, *rtav1.CallRequest, int) (*rtav1.CallResponse, error) {
	return a.resp, nil
}

// registered is capability demo.thing.show as a surface gets it: declared by a
// plugin whose process is stub, wired by attach, and read back off the registry.
func registered(t *testing.T, stub process) plugin.Capability {
	t.Helper()
	dst := plugin.Capability{ID: "demo.thing.show", Summary: "show it", Safety: plugin.Read}
	(&Client{proc: stub}).attach(&dst, &rtav1.Capability{})
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "demo", Summary: "d", Capabilities: []plugin.Capability{dst}},
		registry.Origin{Path: "/demo", Digest: strings.Repeat("d", 64)}); err != nil {
		t.Fatal(err)
	}
	c, _ := reg.Capability(dst.ID)
	return c
}

// An answer this rta cannot read is the failure of its call, on every surface:
// each of them reads a failure from the handler's error, and each was handed no
// view and no error, which is a call that had nothing to show.
func TestAnAnswerThisHostCannotReadFailsItsCall(t *testing.T) {
	for name, resp := range map[string]*rtav1.CallResponse{
		"a view with no kind": {Result: &rtav1.CallResponse_View{View: &rtav1.View{}}},
	} {
		v, err := registered(t, answering{resp: resp}).Run(context.Background(), plugin.NewRequest(nil, false, false))
		var verr *view.Error
		if v != nil || !errors.As(err, &verr) || verr.Code != "plugin.view.unknown" {
			t.Errorf("%s: the call came back as (%#v, %v), want plugin.view.unknown", name, v, err)
		}
		if verr != nil {
			if hits := spelling.ForPlugin(plugin.Plugin{Name: "demo"}).Find(verr.Hint, false); len(hits) > 0 {
				t.Errorf("the hint an agent reads spells a terminal's: %q", hits)
			}
		}
	}
	// A handler with nothing to show still has nothing to show.
	if v, err := registered(t, answering{resp: &rtav1.CallResponse{}}).
		Run(context.Background(), plugin.NewRequest(nil, false, false)); v != nil || err != nil {
		t.Errorf("a call with nothing to show came back as (%#v, %v)", v, err)
	}
}

// A plugin's failure that carries its answer reaches a terminal with it, as a built-in's
// does, and every other surface as the answer.
func TestAPluginsAnsweredFailureKeepsItsAnswer(t *testing.T) {
	table := view.Table{Columns: []view.Column{{Name: "host"}}, Rows: [][]string{{"a"}, {"b: ERROR"}}}
	partly := answering{resp: &rtav1.CallResponse{
		Result: &rtav1.CallResponse_Error{Error: wire.ErrorToProto(
			view.Errorf("demo.check.failed", "open /srv/b.pem: permission denied"))},
		Answered: wire.ViewToProto(table),
	}}
	run := func(sf plugin.Surface) (view.View, error) {
		return registered(t, partly).Run(context.Background(), plugin.NewRequest(nil, false, false).WithSurface(sf))
	}

	v, err := run(plugin.SurfaceCLI)
	var answered *plugin.AnsweredError
	if v != nil || !errors.As(err, &answered) || answered.Err.Code != "demo.check.failed" {
		t.Fatalf("at a terminal the call came back as (%#v, %v)", v, err)
	}
	if got, ok := answered.View.(view.Table); !ok || len(got.Rows) != 2 {
		t.Errorf("at a terminal the answer is %#v", answered.View)
	}
	for _, sf := range []plugin.Surface{plugin.SurfaceMCP, plugin.SurfaceTUI} {
		v, err := run(sf)
		if got, ok := v.(view.Table); !ok || len(got.Rows) != 2 || err != nil {
			t.Errorf("surface %q: the call came back as (%#v, %v), want the table", sf, v, err)
		}
	}

	// Where the host has better words for the failure, the answer stays beside them.
	none := func(string) bool { return false }
	told := explainDenied("demo.check", plugin.SurfaceCLI, err, none, none, func(string) plugin.Need { return "" })
	if !errors.As(told, &answered) || !strings.Contains(answered.Err.Hint, "confine: strict") || answered.View == nil {
		t.Errorf("reworded, the failure is %#v", told)
	}
}
