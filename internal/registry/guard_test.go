package registry

import (
	"context"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A value the host refuses never reaches the handler, which would act on what
// its accessor makes of it, and one it accepts does.
func TestARefusedValueNeverReachesTheHandler(t *testing.T) {
	ran := false
	guarded := GuardInputs(plugin.Capability{ID: "net.ping", Summary: "pings", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "timeout", Type: plugin.Int, Default: 10, Min: 1, Max: 300}},
		Run:    func(context.Context, plugin.Request) (view.View, error) { ran = true; return nil, nil },
	})
	for _, timeout := range []any{0, 9000, "30", true} {
		_, err := guarded(context.Background(), plugin.NewRequest(map[string]any{"timeout": timeout}, false, false))
		if verr := view.AsError(err, "test"); err == nil || verr.Code != "core.input.range" {
			t.Errorf("timeout %#v: err = %v, want core.input.range", timeout, err)
		}
	}
	if ran {
		t.Error("the handler ran on a refused value")
	}
	if _, err := guarded(context.Background(), plugin.NewRequest(map[string]any{"timeout": 30}, false, false)); err != nil || !ran {
		t.Errorf("a value in range: err = %v, ran %v", err, ran)
	}
}

// A required input with no value reaches no handler, on any surface — absent,
// nil, empty text or an empty list, each of which the handler would read as
// nobody having given it. A form that forgot to ask for it is held here.
func TestAMissingRequiredInputIsRefusedBeforeTheHandler(t *testing.T) {
	ran := false
	c := plugin.Capability{ID: "demo.pick", Summary: "picks", Safety: plugin.Read,
		Inputs: []plugin.Field{
			{Name: "kinds", Type: plugin.StringSlice, Required: true, Options: []string{"table", "view"}},
			{Name: "limit", Type: plugin.Int, Required: true},
		},
		Run: func(context.Context, plugin.Request) (view.View, error) { ran = true; return nil, nil },
	}
	guarded := GuardInputs(c)
	for _, s := range []plugin.Surface{plugin.SurfaceUnknown, plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
		for _, kinds := range []any{nil, []string{}, []any{}, ""} {
			values := map[string]any{"limit": 3}
			if kinds != nil {
				values["kinds"] = kinds
			}
			_, err := guarded(context.Background(), plugin.NewRequest(values, false, false).WithSurface(s))
			if verr := view.AsError(err, "test"); err == nil || verr.Code != "core.input.missing" || verr.Input != "kinds" {
				t.Errorf("%q, kinds %#v: err = %v, want core.input.missing naming kinds", s, kinds, err)
			}
		}
	}
	if ran {
		t.Error("the handler ran without an input it requires")
	}
	// 0 is a number somebody gave, not the absence of one.
	if _, err := guarded(context.Background(), plugin.NewRequest(map[string]any{"kinds": "view", "limit": 0}, false, false)); err != nil {
		t.Errorf("a zero was read as missing: %v", err)
	}
	if !ran {
		t.Error("the handler did not run with every input given")
	}
}

// What must be there is asked before what each value declares, so a call
// missing an input and carrying a bad value elsewhere is told what it lacks.
func TestCheckRequestAsksForWhatIsMissingFirst(t *testing.T) {
	c := plugin.Capability{ID: "demo.token", Summary: "demo", Safety: plugin.Read, Inputs: []plugin.Field{
		{Name: "encoding", Type: plugin.String, Default: "hex", Options: []string{"hex", "base64"}},
		{Name: "name", Type: plugin.String, Required: true},
	}}
	verr := CheckRequest(c, plugin.NewRequest(map[string]any{"encoding": "b64"}, false, false))
	if verr == nil || verr.Code != "core.input.missing" {
		t.Errorf("err = %v, want core.input.missing", verr)
	}
	verr = CheckRequest(c, plugin.NewRequest(map[string]any{"encoding": "b64", "name": "x"}, false, false))
	if verr == nil || verr.Code != "core.input.option" {
		t.Errorf("err = %v, want core.input.option once nothing is missing", verr)
	}
}

func TestGuardInputsLeavesAnUnguardedHandlerAlone(t *testing.T) {
	if GuardInputs(plugin.Capability{ID: "demo.none"}) != nil {
		t.Error("a nil handler became non-nil")
	}
}
