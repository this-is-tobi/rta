package sdk

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// A plugin's Suggest is told which surface is asking.
//
// It was not, and the consequence was precise: a SuggestRequest carried no
// surface, so pkg/sdk built the request with none, which decodes to
// SurfaceUnknown — documented by pkg/plugin as "a direct in-process caller
// (tests, embedding code), which is inside the trust boundary". Built-ins were
// handed SurfaceCompletion by both surfaces that ask; every external plugin
// could not tell a keystroke from a unit test. So the rule pkg/plugin offers as
// the way to be safe on this path — "anything that would prompt, confirm, or
// take a visible moment must not run here" — was unavailable to exactly the
// plugins that reach off the machine.
func TestAnExternalPluginsSuggestIsToldItIsAKeystroke(t *testing.T) {
	var saw plugin.Surface
	p := plugin.Plugin{
		Name: "demo", Summary: "d",
		Capabilities: []plugin.Capability{{
			ID: "demo.run", Summary: "r", Safety: plugin.Read,
			Inputs: []plugin.Field{{Name: "name", Type: plugin.String,
				Suggest: func(_ context.Context, req plugin.Request) []string {
					saw = req.Surface()
					return []string{"one"}
				}}},
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
		}},
	}
	s := newServer(p)

	for _, want := range []plugin.Surface{plugin.SurfaceCompletion, plugin.SurfaceTUI, plugin.SurfaceCLI} {
		saw = ""
		resp, err := s.Suggest(context.Background(), &rtav1.SuggestRequest{
			CapabilityId: "demo.run", Field: "name",
			Surface: wire.SurfaceToProto(want),
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(resp.GetValues()) != 1 {
			t.Fatalf("no suggestions came back for %s", want)
		}
		if saw != want {
			t.Errorf("Suggest saw surface %q, want %q", saw, want)
		}
	}

	// An unset surface still means an in-process caller, which is what an
	// older host on the other end of the wire is.
	saw = ""
	if _, err := s.Suggest(context.Background(), &rtav1.SuggestRequest{
		CapabilityId: "demo.run", Field: "name",
	}); err != nil {
		t.Fatal(err)
	}
	if saw != plugin.SurfaceUnknown {
		t.Errorf("an unset surface decoded to %q, want the in-process zero", saw)
	}
}

// The Suggest of a Live list is handed the element being typed, as the string
// the host sends under the field's own name: it reads it as a string, or as the
// list of that one element, and an empty one as no element at all.
func TestAnExternalPluginsLiveListSuggestIsHandedTheElementBeingTyped(t *testing.T) {
	var asString string
	var asList []string
	p := plugin.Plugin{
		Name: "demo", Summary: "d",
		Capabilities: []plugin.Capability{{
			ID: "demo.run", Summary: "r", Safety: plugin.Read,
			Inputs: []plugin.Field{{Name: "bucket", Type: plugin.StringSlice, Live: true,
				Suggest: func(_ context.Context, req plugin.Request) []string {
					asString, asList = req.String("bucket"), req.StringSlice("bucket")
					return []string{"media"}
				}}},
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
		}},
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("a Live list was refused: %v", err)
	}
	s := newServer(p)

	for typed, want := range map[string][]string{"me": {"me"}, "": nil} {
		asString, asList = "?", nil
		if _, err := s.Suggest(context.Background(), &rtav1.SuggestRequest{
			CapabilityId: "demo.run", Field: "bucket",
			Values:  wire.ValuesToProto(map[string]any{"bucket": typed}),
			Surface: wire.SurfaceToProto(plugin.SurfaceCompletion),
		}); err != nil {
			t.Fatal(err)
		}
		if asString != typed {
			t.Errorf("req.String = %q for %q typed", asString, typed)
		}
		if !slices.Equal(asList, want) {
			t.Errorf("req.StringSlice = %q for %q typed, want %q", asList, typed, want)
		}
	}
}

// A completion that is not text could not be given to the call, and the wire refuses the
// others with it: one file somebody named in another encoding left the box with none.
func TestASuggestionThatIsNotTextLeavesTheOthers(t *testing.T) {
	kept := []string{"one", "caf\xe9", "two"}
	s := newServer(plugin.Plugin{Name: "demo", Summary: "d", Capabilities: []plugin.Capability{{
		ID: "demo.run", Summary: "r", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "name", Type: plugin.String, Suggest: func(context.Context, plugin.Request) []string { return kept }}},
		Run:    func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
	}}})
	resp, err := s.Suggest(context.Background(), &rtav1.SuggestRequest{CapabilityId: "demo.run", Field: "name"})
	if err != nil || !slices.Equal(resp.GetValues(), []string{"one", "two"}) {
		t.Errorf("the suggestions came back as %q (%v)", resp.GetValues(), err)
	}
	if !slices.Equal(kept, []string{"one", "caf\xe9", "two"}) {
		t.Errorf("the slice the handler keeps is %q now", kept)
	}
}

// What a form opens on is what it saves, so a value that is not text is named and never
// shown as another. Sent, it was refused by the wire as an error about talking to the plugin.
func TestAFormDoesNotOpenOnAValueThatIsNotText(t *testing.T) {
	for name, tc := range map[string]struct {
		current map[string]any
		said    string
	}{
		"a text": {map[string]any{"title": "fine", "body": "caf\xe9"}, "the current body holds bytes that are not text"},
		"a list": {map[string]any{"title": "fine", "tags": []string{"a", "caf\xe9"}}, "the current tags holds bytes that are not text"},
		"none":   {map[string]any{"title": "fine", "tags": []string{"a", "café"}, "count": 3}, ""},
	} {
		s := newServer(plugin.Plugin{Name: "demo", Summary: "d", Capabilities: []plugin.Capability{{
			ID: "demo.edit", Summary: "e", Safety: plugin.Write,
			Inputs:  []plugin.Field{{Name: "title", Type: plugin.String}, {Name: "body", Type: plugin.String}, {Name: "tags", Type: plugin.StringSlice}, {Name: "count", Type: plugin.Int}},
			Prefill: func(context.Context, plugin.Request) (map[string]any, error) { return tc.current, nil },
			Run:     func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
		}}})
		resp, err := s.Prefill(context.Background(), &rtav1.PrefillRequest{CapabilityId: "demo.edit"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := proto.Marshal(resp); err != nil {
			t.Errorf("%s: the wire refuses it: %v", name, err)
		}
		if said := resp.GetError().GetMessage(); (tc.said == "") != (said == "") || !strings.Contains(said, tc.said) {
			t.Errorf("%s: said %q, want %q", name, said, tc.said)
		}
		if tc.said == "" && len(resp.GetValues()) != len(tc.current) {
			t.Errorf("%s: the form opened on %v", name, resp.GetValues())
		}
	}
}
