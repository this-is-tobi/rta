package debug

import (
	"context"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Nothing to explain names the input to fill (view.Error.Input), so a form
// opens again on its box and an agent knows which argument to send.
func TestNoTextNamesTheInputToFill(t *testing.T) {
	c := Plugin().Capabilities[0]
	for _, s := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
		_, err := c.Run(context.Background(), req(map[string]any{"input": ""}).WithSurface(s))
		verr := view.AsError(err, "test")
		if err == nil || verr.Code != "debug.ansi.noinput" || verr.Input != "input" {
			t.Fatalf("%s: got %v, want debug.ansi.noinput naming input", s, err)
		}
		if f, ok := c.ErrorInput(verr); !ok || f.Name != "input" {
			t.Errorf("%s: %q is not an input %s declares", s, verr.Input, c.ID)
		}
	}
}
