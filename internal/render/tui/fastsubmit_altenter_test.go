package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	teatest "github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// alt+enter is a second, independent way into fast-submit —
// what a real ESC+CR byte pair (VS Code's own Claude-Code-installed
// shift+enter terminal keybinding, or "Option as Meta" on another terminal)
// actually decodes to, proven against the real decoder bubbletea uses
// rather than assumed from reading its source.
func TestAltEnterIsWhatEscThenCarriageReturnDecodesTo(t *testing.T) {
	var dec uv.EventDecoder
	n, ev := dec.Decode([]byte{0x1b, '\r'})
	if n != 2 {
		t.Fatalf("consumed %d bytes, want 2 (ESC+CR as one key event)", n)
	}
	kp, ok := ev.(uv.KeyPressEvent)
	if !ok {
		t.Fatalf("event = %T, want a KeyPressEvent", ev)
	}
	got := tea.KeyPressMsg{Code: kp.Code, Mod: kp.Mod}.String()
	if got != "alt+enter" {
		t.Errorf("ESC+CR decoded to %q, want %q", got, "alt+enter")
	}
}

func TestAltEnterRunsACapabilityWithCurrentDefaults(t *testing.T) {
	// A write, because a read with nothing required runs on enter and never
	// shows the form this test is about (quick.go).
	c := plugin.Capability{
		ID: "demo.quick", Summary: "s", Safety: plugin.Write,
		Inputs: []plugin.Field{
			{Name: "a", Type: plugin.String, Default: "x"},
			{Name: "b", Type: plugin.Int, Default: 3},
		},
		Run: func(context.Context, plugin.Request) (view.View, error) {
			return view.Text{Body: "ALT-QUICK-SUBMIT-RAN"}, nil
		},
	}
	tm := newTestModel(t, New(fastFormRegistry(t, c), config.Dashboard{}, nil), teatest.WithInitialTermSize(100, 40))
	tm.Send(tea.KeyPressMsg{Code: 'b', Text: "b"})
	waitFor(t, tm, "demo.quick")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "a")

	tm.Send(altEnter)
	waitFor(t, tm, "ALT-QUICK-SUBMIT-RAN")

	quit(t, tm)
}

func TestAltEnterOnAnEmptyThemeFormSavesNoOverrides(t *testing.T) {
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	tm := newTestModel(t, New(registry.New(), config.Dashboard{}, nil), teatest.WithInitialTermSize(100, 40))
	tm.Send(tea.KeyPressMsg{Code: 't', Text: "t"})
	waitFor(t, tm, "primary")

	tm.Send(altEnter)
	waitFor(t, tm, "reset to the built-in theme")

	quit(t, tm)
}

func TestAltEnterOnTheCopyPickerAcceptsTheDefaultChoice(t *testing.T) {
	// Without this the test asserts on whatever clipboard the machine
	// running it happens to have. A headless runner has none, and
	// clipboard.Copy then reports honestly that it could not copy — so the
	// assertion below fails for a property of the box rather than of the
	// code. Seven tests in this package already stand a fake in; these did
	// not, and passed only where pbcopy exists.
	fakeClipboard(t)
	c := plugin.Capability{
		// Off the dashboard, for the reason newTest gives.
		ID: "gen.password", Summary: "s", Safety: plugin.Read, Copy: "Password", NoPreview: true,
		Run: func(context.Context, plugin.Request) (view.View, error) {
			return view.Table{
				Columns: []view.Column{{Name: "Password"}},
				Rows:    [][]string{{"first-pw"}, {"second-pw"}},
			}, nil
		},
	}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "gen", Summary: "gen", Capabilities: []plugin.Capability{c}}); err != nil {
		t.Fatal(err)
	}
	tm := newTestModel(t, New(reg, config.Dashboard{}, nil), teatest.WithInitialTermSize(100, 40))
	tm.Send(tea.KeyPressMsg{Code: 'b', Text: "b"})
	waitFor(t, tm, "gen.password")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "first-pw")
	tm.Send(tea.KeyPressMsg{Code: 'c', Text: "c"})
	waitForCopyPicker(t, tm, "1: first-pw")

	tm.Send(altEnter)
	waitFor(t, tm, "copied value")

	quit(t, tm)
}
