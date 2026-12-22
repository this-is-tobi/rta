package app

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// laterForm is a view of a kind added to the plugin contract after this rta was
// built, as the host reads it off the wire.
func laterForm() view.View { return wire.ViewFromProto(&rtav1.View{}) }

// answering is a registry with one capability, demo.thing.show, answering v.
func answering(t *testing.T, v view.View) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "demo", Summary: "d", Capabilities: []plugin.Capability{{
		ID: "demo.thing.show", Summary: "show it", Safety: plugin.Read, Idempotent: true,
		Run: func(context.Context, plugin.Request) (view.View, error) { return v, nil },
	}}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// The command line printed nothing and exited 0 for an answer it could not
// read, which is what it does for a command with nothing to say.
func TestAnAnswerInAFormThisRtaDoesNotKnowFailsTheCommand(t *testing.T) {
	stdout, stderr, err := run(t, answering(t, laterForm()), "demo", "thing", "show")
	if ExitCode(err) != 1 {
		t.Errorf("the command exited %d, want 1", ExitCode(err))
	}
	if said := stdout + stderr + errText(err); !strings.Contains(said, "a form this rta does not know") {
		t.Errorf("the command says %q", said)
	}
}

// One section that cannot be read says so where it stands, and the page around
// it is drawn as it would have been.
func TestASectionInAFormThisRtaDoesNotKnowLeavesThePage(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{Title: "head", View: view.Text{Body: "before it"}},
		{Title: "map", View: laterForm()},
		{Title: "tail", View: view.Text{Body: "after it"}},
	}}
	for _, format := range []string{"pretty", "json", "md"} {
		stdout, _, err := run(t, answering(t, page), "demo", "thing", "show", "-o", format)
		if err != nil {
			t.Errorf("-o %s: the page failed: %v", format, err)
		}
		for _, want := range []string{"before it", "a form this rta does not know", "after it"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("-o %s: the page does not say %q:\n%s", format, want, stdout)
			}
		}
	}
}

// errText is err as a person would read it, and nothing for none.
func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
