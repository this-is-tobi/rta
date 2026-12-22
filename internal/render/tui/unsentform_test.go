package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A form that could not open sent nothing, so there is nothing for r to run
// again. It ran the write all the same, on whatever the screen before it had
// been asked: a list narrowed to one user, and a rename of another refused
// while its form was filling, had r rename the first.

func TestAFormThatCouldNotOpenHasNothingToRunAgain(t *testing.T) {
	var renamed []string
	reg := registry.New()
	name := plugin.Field{Name: "user", Type: plugin.String, Positional: true, Help: "u"}
	needed := name
	needed.Required = true
	if err := reg.Register(plugin.Plugin{
		Name: "demo", Summary: "users",
		Capabilities: []plugin.Capability{
			{ID: "demo.list", Summary: "users", Safety: plugin.Read, Idempotent: true,
				Inputs:  []plugin.Field{name},
				Actions: []plugin.Action{{Key: "u", Label: "rename", Target: "demo.rename", Source: plugin.ActionRow}},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.Table{Columns: []view.Column{{Name: "User", Role: view.RoleID}},
						Rows: [][]string{{"bob"}, {"bobby"}}, Total: 2}, nil
				}},
			{ID: "demo.rename", Summary: "rename", Safety: plugin.Write, Idempotent: true,
				Inputs: []plugin.Field{needed, {Name: "to", Type: plugin.String, Help: "t"}},
				Prefill: func(context.Context, plugin.Request) (map[string]any, error) {
					return nil, view.Errorf("demo.away", "the directory did not answer")
				},
				Run: func(_ context.Context, req plugin.Request) (view.View, error) {
					renamed = append(renamed, req.String("user"))
					return view.Text{Body: "renamed"}, nil
				}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{}, nil)
	m.width, m.height = 100, 30
	m.lastValues = map[string]any{"user": "bob"}
	m = pressAll(t, answer(t, m, "demo.list", mustRun(t, reg, "demo.list")), keyDown)
	standsOn(t, m, "", 0, "bobby")

	failed := press(t, m, "u")
	if failed.mode != modeResult || failed.result.err == nil || failed.result.err.Code != "demo.away" {
		t.Fatalf("the form's failure is not on screen: mode %v, %+v", failed.mode, failed.result.err)
	}
	if bar := barOf(failed); strings.Contains(bar, "refresh") || strings.Contains(bar, "re-run") {
		t.Errorf("the bar offers to run again what never ran:\n%s", bar)
	}
	if again := pump(t, failed, pressFor("r")); again.mode != modeResult || len(renamed) > 0 {
		t.Errorf("r ran a rename nobody sent, of %q", renamed)
	}
	if failed.lastValues["user"] != "bobby" {
		t.Errorf("e would open the form on %v, want the row it was opened from", failed.lastValues)
	}
	back := press(t, failed, "esc")
	if back.current.ID != "demo.list" || back.lastValues["user"] != "bob" {
		t.Errorf("esc went to %s of %v, want the list as it was asked", back.current.ID, back.lastValues)
	}
}

func mustRun(t *testing.T, reg *registry.Registry, id string) view.View {
	t.Helper()
	v, err := mustCap(t, reg, id).Run(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	return v
}
