package sdk

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// A handler whose error is a *view.Error variable that stayed nil has
// succeeded, and the host is told so with the view it returned.
//
// Go makes that pointer a non-nil error the moment it is returned as one,
// and the path out read it as a failure: view.AsError unwrapped it to a nil
// *view.Error, which encoded as an Error with nothing in it, and the host
// printed "ERROR" with no code and no message for a call that had worked.
// qdrant.collection.list shipped that way, returning its helper's
// (view.Table, *view.Error) straight from Run.
func TestAHandlersNilViewErrorIsNoFailure(t *testing.T) {
	var none *view.Error
	table := view.Table{Columns: []view.Column{{Name: "name"}}, Rows: [][]string{{"docs"}}}
	p := plugin.Plugin{
		Name: "demo", Summary: "d",
		Capabilities: []plugin.Capability{{
			ID: "demo.list", Summary: "l", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) { return table, none },
			Prefill: func(context.Context, plugin.Request) (map[string]any, error) {
				return map[string]any{"name": "docs"}, none
			},
		}},
	}
	s := newServer(p)

	resp, err := s.Call(context.Background(), &rtav1.CallRequest{CapabilityId: "demo.list"})
	if err != nil {
		t.Fatal(err)
	}
	// Across the wire, since what the host reads is what the bytes say.
	resp = roundTrip(t, resp)
	if e := resp.GetError(); e != nil {
		t.Fatalf("a call that worked came back as a failure: %+v", wire.ErrorFromProto(e))
	}
	got, ok := wire.ViewFromProto(resp.GetView()).(view.Table)
	if !ok || len(got.Rows) != 1 || got.Rows[0][0] != "docs" {
		t.Errorf("the view did not come back: %#v", wire.ViewFromProto(resp.GetView()))
	}

	pre, err := s.Prefill(context.Background(), &rtav1.PrefillRequest{CapabilityId: "demo.list"})
	if err != nil {
		t.Fatal(err)
	}
	pre = roundTrip(t, pre)
	if e := pre.GetError(); e != nil {
		t.Fatalf("a prefill that worked came back as a failure: %+v", wire.ErrorFromProto(e))
	}
	if v := wire.ValuesFromProto(pre.GetValues())["name"]; v != "docs" {
		t.Errorf("the prefilled value did not come back: %v", v)
	}
}

// An Error handed back as the view crosses as the call's failure, which is what
// a host reads off the answer: as a view, it was one the host drew and called
// a success.
func TestAnErrorHandedBackAsTheViewCrossesAsTheFailure(t *testing.T) {
	p := plugin.Plugin{
		Name: "demo", Summary: "d",
		Capabilities: []plugin.Capability{{
			ID: "demo.list", Summary: "l", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Errorf("demo.gone", "the server went away"), nil
			},
		}},
	}
	resp, err := newServer(p).Call(context.Background(), &rtav1.CallRequest{CapabilityId: "demo.list"})
	if err != nil {
		t.Fatal(err)
	}
	if got := wire.ErrorFromProto(roundTrip(t, resp).GetError()); got == nil || got.Code != "demo.gone" {
		t.Errorf("the failure crossed as %+v, in %v", got, resp)
	}
}

// A handler with nothing to show sends no view, and not a view that says
// nothing: that one is what an answer the host does not know arrives as.
func TestACallWithNothingToShowSendsNoView(t *testing.T) {
	p := plugin.Plugin{
		Name: "demo", Summary: "d",
		Capabilities: []plugin.Capability{{
			ID: "demo.list", Summary: "l", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) { return nil, nil },
		}},
	}
	resp, err := newServer(p).Call(context.Background(), &rtav1.CallRequest{CapabilityId: "demo.list"})
	if err != nil {
		t.Fatal(err)
	}
	if got := roundTrip(t, resp); got.GetResult() != nil {
		t.Errorf("nothing to show crossed as %v", got)
	}
}

// An error of the handler's own wrapping a nil *view.Error is the failure its
// words describe, and reaches the host coded and worded: read through to the
// nil pointer inside it, it crossed as an Error with nothing in it.
func TestAnErrorWrappingANilViewErrorIsItsWrappersFailure(t *testing.T) {
	var none *view.Error
	p := plugin.Plugin{
		Name: "demo", Summary: "d",
		Capabilities: []plugin.Capability{{
			ID: "demo.list", Summary: "l", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return nil, fmt.Errorf("listing collections: %w", none)
			},
		}},
	}
	resp, err := newServer(p).Call(context.Background(), &rtav1.CallRequest{CapabilityId: "demo.list"})
	if err != nil {
		t.Fatal(err)
	}
	got := wire.ErrorFromProto(roundTrip(t, resp).GetError())
	if got == nil || got.Code != "demo.list.failed" || !strings.HasPrefix(got.Message, "listing collections: ") {
		t.Errorf("the wrapper's failure crossed as %#v", got)
	}
}

// A handler's failure with no code or no message in it leaves the process
// coded and worded: with neither, all the host can say is that the plugin said
// nothing about it. What the handler did give is kept.
func TestAFailureWithNothingInItCrossesCodedAndWorded(t *testing.T) {
	for _, tc := range []struct {
		returned            *view.Error
		code, message, hint string
	}{
		{&view.Error{}, "demo.list.failed", "demo.list failed, and its handler gave no message", "a bug in the plugin"},
		{&view.Error{Hint: "check the host"}, "demo.list.failed", "demo.list failed, and its handler gave no message",
			"check the host"},
		{&view.Error{Code: "demo.gone"}, "demo.gone", "demo.list failed, and its handler gave no message", "a bug in the plugin"},
		{&view.Error{Message: "the server went away"}, "demo.list.failed", "the server went away", ""},
		{&view.Error{Refusal: true}, "demo.list.failed", "demo.list failed, and its handler gave no message",
			"a bug in the plugin"},
	} {
		returned := tc.returned
		before := *returned
		p := plugin.Plugin{
			Name: "demo", Summary: "d",
			Capabilities: []plugin.Capability{{
				ID: "demo.list", Summary: "l", Safety: plugin.Read,
				Run: func(context.Context, plugin.Request) (view.View, error) { return nil, returned },
				Prefill: func(context.Context, plugin.Request) (map[string]any, error) {
					return nil, returned
				},
			}},
		}
		s := newServer(p)
		resp, err := s.Call(context.Background(), &rtav1.CallRequest{CapabilityId: "demo.list"})
		if err != nil {
			t.Fatal(err)
		}
		pre, err := s.Prefill(context.Background(), &rtav1.PrefillRequest{CapabilityId: "demo.list"})
		if err != nil {
			t.Fatal(err)
		}
		for what, e := range map[string]*rtav1.Error{
			"call": roundTrip(t, resp).GetError(), "prefill": roundTrip(t, pre).GetError(),
		} {
			got := wire.ErrorFromProto(e)
			code, message := tc.code, tc.message
			if what == "prefill" {
				code = strings.Replace(code, "demo.list.failed", "demo.list.prefill.failed", 1)
				message = strings.Replace(message, "demo.list failed", "demo.list's prefill failed", 1)
			}
			switch {
			case got == nil:
				t.Errorf("%+v: the %s crossed as no failure", before, what)
			case got.Code != code || !strings.HasPrefix(got.Message, message) ||
				!strings.Contains(got.Hint, tc.hint) || got.Refusal != before.Refusal:
				t.Errorf("%+v: the %s crossed as %+v, want code %s, a message opening %q and a hint holding %q",
					before, what, *got, code, message, tc.hint)
			}
		}
		if !reflect.DeepEqual(*returned, before) {
			t.Errorf("the handler's own error was changed to %+v", *returned)
		}
	}
}

// A refusal of one input names it across the process, on a call and on the
// prefill a form asks before its second stage: the host reopens the form on that
// box, and it can only do that with the name the handler wrote.
func TestARefusalOfOneInputCrossesNamingIt(t *testing.T) {
	refused := view.Errorf("demo.nosuchitem", "no item 7").WithInput("id")
	p := plugin.Plugin{
		Name: "demo", Summary: "d",
		Capabilities: []plugin.Capability{{
			ID: "demo.item.show", Summary: "s", Safety: plugin.Read,
			Inputs:  []plugin.Field{{Name: "id", Type: plugin.String, Positional: true, Required: true}},
			Run:     func(context.Context, plugin.Request) (view.View, error) { return nil, refused },
			Prefill: func(context.Context, plugin.Request) (map[string]any, error) { return nil, refused },
		}},
	}
	s := newServer(p)
	resp, err := s.Call(context.Background(), &rtav1.CallRequest{CapabilityId: "demo.item.show"})
	if err != nil {
		t.Fatal(err)
	}
	pre, err := s.Prefill(context.Background(), &rtav1.PrefillRequest{CapabilityId: "demo.item.show"})
	if err != nil {
		t.Fatal(err)
	}
	for what, e := range map[string]*rtav1.Error{
		"call": roundTrip(t, resp).GetError(), "prefill": roundTrip(t, pre).GetError(),
	} {
		if got := wire.ErrorFromProto(e); got == nil || got.Input != "id" || got.Code != "demo.nosuchitem" {
			t.Errorf("the %s crossed as %+v, want demo.nosuchitem naming id", what, got)
		}
	}
}

// A handler that wrapped its empty Error in words of its own described the
// failure, and those words are the message: view.AsError hands back the
// Error inside, and read alone, a failure the handler said something about
// was one it said nothing about.
func TestAnEmptyFailureWrappedInWordsCrossesInThem(t *testing.T) {
	p := plugin.Plugin{
		Name: "demo", Summary: "d",
		Capabilities: []plugin.Capability{{
			ID: "demo.list", Summary: "l", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return nil, fmt.Errorf("listing shop: %w", &view.Error{Code: "demo.gone"})
			},
		}},
	}
	resp, err := newServer(p).Call(context.Background(), &rtav1.CallRequest{CapabilityId: "demo.list"})
	if err != nil {
		t.Fatal(err)
	}
	got := wire.ErrorFromProto(roundTrip(t, resp).GetError())
	if got == nil || got.Code != "demo.gone" || got.Message != "listing shop" || got.Hint != "" {
		t.Errorf("the wrapped failure crossed as %+v, want demo.gone, \"listing shop\" and no hint", got)
	}
}

func roundTrip[M proto.Message](t *testing.T, m M) M {
	t.Helper()
	raw, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	out := m.ProtoReflect().New().Interface().(M)
	if err := proto.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
	return out
}

// A handler in the plugin process is told the profile its call came through
// and the kind of forward the host opened on it, as a built-in is; and a
// host older than those fields, which sends neither, reads as a call no
// profile touched.
func TestAnExternalPluginsHandlerIsToldItsProfile(t *testing.T) {
	var profile string
	var tunnel plugin.Tunnel
	var stays bool
	p := plugin.Plugin{
		Name: "demo", Summary: "d",
		Capabilities: []plugin.Capability{{
			ID: "demo.dump", Summary: "d", Safety: plugin.Read,
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				profile, tunnel, stays = req.Profile(), req.Tunnel(), req.TunnelStays()
				return view.Text{}, nil
			},
		}},
	}
	s := newServer(p)
	for _, tc := range []struct {
		sent        *rtav1.CallRequest
		wantProfile string
		wantTunnel  plugin.Tunnel
		wantStays   bool
	}{
		{&rtav1.CallRequest{CapabilityId: "demo.dump"}, "", plugin.TunnelNone, false},
		{&rtav1.CallRequest{CapabilityId: "demo.dump", Profile: "direct"}, "direct", plugin.TunnelNone, false},
		// A host that closes the forward as it stops the call says nothing about it.
		{&rtav1.CallRequest{CapabilityId: "demo.dump", Profile: "homelab", Tunnel: rtav1.Tunnel_TUNNEL_KUBE},
			"homelab", plugin.TunnelKube, false},
		{&rtav1.CallRequest{CapabilityId: "demo.dump", Profile: "bastion", Tunnel: rtav1.Tunnel_TUNNEL_SSH, TunnelStays: true},
			"bastion", plugin.TunnelSSH, true},
		// A tunnel without a profile is none: the host opens a forward only on
		// a profile's connection.
		{&rtav1.CallRequest{CapabilityId: "demo.dump", Tunnel: rtav1.Tunnel_TUNNEL_KUBE, TunnelStays: true}, "", plugin.TunnelNone, false},
	} {
		profile, tunnel, stays = "unset", "unset", !tc.wantStays
		if _, err := s.Call(context.Background(), roundTrip(t, tc.sent)); err != nil {
			t.Fatal(err)
		}
		if profile != tc.wantProfile || tunnel != tc.wantTunnel || stays != tc.wantStays {
			t.Errorf("sent %v: the handler saw profile %q, tunnel %q that stays: %v", tc.sent, profile, tunnel, stays)
		}
	}
}

// What the operator trusted for the server a call reaches is handed to its
// handler, and what the server presented when its check failed is handed back,
// both whole: the host remembers what crosses and nothing else.
func TestTrustCrossesToAHandlerAndWhatAServerPresentedCrossesBack(t *testing.T) {
	trusted, presented := [][]byte{[]byte("first"), []byte("its CA")}, [][]byte{[]byte("leaf"), []byte("issuer")}
	var seen [][]byte
	p := plugin.Plugin{
		Name: "demo", Summary: "d",
		Capabilities: []plugin.Capability{{
			ID: "demo.dump", Summary: "d", Safety: plugin.Read,
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				seen = req.Trusted()
				return nil, view.Errorf("demo.tls.untrusted", "nothing trusts it").WithPresented(presented)
			},
		}},
	}
	resp, err := newServer(p).Call(context.Background(),
		roundTrip(t, &rtav1.CallRequest{CapabilityId: "demo.dump", Trusted: trusted}))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(seen, trusted) {
		t.Errorf("the handler was handed %q, want %q", seen, trusted)
	}
	if got := wire.ErrorFromProto(roundTrip(t, resp).GetError()); got == nil || !reflect.DeepEqual(got.Presented, presented) {
		t.Errorf("the refusal crossed back as %+v, want it presenting %q", got, presented)
	}
}

// The server's roots are not sent to a plugin, so a plugin cannot check a
// path it worked out from the ones it was given — the repository a walk up
// from a directory finds — against them, or tell whether a link it came
// across leads out of them. Request.Confine passed every such path and
// LinkTarget told every link as it is, on the claim that the plugin's sandbox
// bounds it, which nothing does: on Linux a plugin is not confined, and on
// macOS its sandbox knows nothing of the roots. Over MCP both fail closed; at
// a terminal both are as they were, since a person can read their own files.
func TestAPluginRefusesAPathItDerivedOverMCPAndTellsNoLinkTarget(t *testing.T) {
	var confined, told string
	var refused *view.Error
	p := plugin.Plugin{
		Name: "demo", Summary: "d",
		Capabilities: []plugin.Capability{{
			ID: "demo.walk", Summary: "d", Safety: plugin.Read,
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				confined, refused = req.Confine("repository", "/home/you/.git")
				told = req.LinkTarget("/home/you/work", "../.ssh/id_ed25519")
				return view.Text{}, nil
			},
		}},
	}
	s := newServer(p)
	call := func(surface rtav1.Surface) {
		t.Helper()
		confined, told, refused = "unset", "unset", nil
		if _, err := s.Call(context.Background(), roundTrip(t,
			&rtav1.CallRequest{CapabilityId: "demo.walk", Surface: surface})); err != nil {
			t.Fatal(err)
		}
	}

	call(rtav1.Surface_SURFACE_MCP)
	if refused == nil || refused.Code != "core.mcp.path.derived" || confined != "" {
		t.Errorf("over MCP a derived path was let through: %q, %v", confined, refused)
	}
	if strings.Contains(told, ".ssh") {
		t.Errorf("over MCP a link's target was told as it is: %q", told)
	}

	for _, surface := range []rtav1.Surface{rtav1.Surface_SURFACE_CLI, rtav1.Surface_SURFACE_TUI} {
		call(surface)
		if refused != nil || confined != "/home/you/.git" || told != "../.ssh/id_ed25519" {
			t.Errorf("%v: the path came back %q (%v) and the link as %q, want both as they are",
				surface, confined, refused, told)
		}
	}
}

// A failure that carries its answer crosses with it, to the surface whose status the
// failure is for, and is the answer alone to every other. The failure is the result
// and the answer beside it, so that a host that does not know the field reads what it
// always did, a failure.
func TestAnAnsweredFailureCrossesWithItsAnswer(t *testing.T) {
	table := view.Table{Columns: []view.Column{{Name: "host"}}, Rows: [][]string{{"a"}, {"b: ERROR"}}}
	p := plugin.Plugin{
		Name: "demo", Summary: "d",
		Capabilities: []plugin.Capability{{
			ID: "demo.check", Summary: "c", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return nil, &plugin.AnsweredError{View: table,
					Err: view.Errorf("demo.check.failed", "1 of 2 hosts could not be checked").WithHint("see the rows")}
			},
		}},
	}
	call := func(sf plugin.Surface) *rtav1.CallResponse {
		resp, err := newServer(p).Call(context.Background(),
			&rtav1.CallRequest{CapabilityId: "demo.check", Surface: wire.SurfaceToProto(sf)})
		if err != nil {
			t.Fatal(err)
		}
		return roundTrip(t, resp)
	}

	atATerminal := call(plugin.SurfaceCLI)
	if got := wire.ErrorFromProto(atATerminal.GetError()); got == nil || got.Code != "demo.check.failed" || got.Hint != "see the rows" {
		t.Errorf("at a terminal the failure crossed as %+v", got)
	}
	if got, ok := wire.ViewFromProto(atATerminal.GetAnswered()).(view.Table); !ok || len(got.Rows) != 2 {
		t.Errorf("at a terminal the answer beside it crossed as %#v", atATerminal.GetAnswered())
	}
	for _, sf := range []plugin.Surface{plugin.SurfaceMCP, plugin.SurfaceTUI, plugin.SurfaceUnknown} {
		resp := call(sf)
		got, ok := wire.ViewFromProto(resp.GetView()).(view.Table)
		if !ok || len(got.Rows) != 2 || resp.GetError() != nil || resp.GetAnswered() != nil {
			t.Errorf("surface %q is sent %v, want the table alone", sf, resp)
		}
	}
}
