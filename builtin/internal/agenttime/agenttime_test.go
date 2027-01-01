package agenttime

import (
	"context"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

func TestOnlyAnAgentsCallHasAnEnd(t *testing.T) {
	for _, surface := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
		ctx, stop := Within(context.Background(), plugin.NewRequest(nil, false, false).WithSurface(surface), 0)
		if ended, want := ctx.Err() != nil, surface == plugin.SurfaceMCP; ended != want || Over(ctx) != want {
			t.Errorf("at the %s: ended %v, over %v, want %v of both", surface, ended, Over(ctx), want)
		}
		stop()
		if got, want := Over(ctx), surface == plugin.SurfaceMCP; got != want {
			t.Errorf("at the %s, once it is done: over %v, want %v", surface, got, want)
		}
	}
}

// The caller that gave up is told so, and not that what it asked for takes too long.
func TestACallersOwnEndIsNotTheAgents(t *testing.T) {
	agent := plugin.NewRequest(nil, false, false).WithSurface(plugin.SurfaceMCP)
	gone, leave := context.WithCancel(context.Background())
	leave()
	brief, end := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer end()
	for name, caller := range map[string]context.Context{"gave up": gone, "had less time": brief} {
		ctx, stop := Within(caller, agent, time.Hour)
		if ctx.Err() == nil || Over(ctx) {
			t.Errorf("a caller that %s: %v, over %v", name, ctx.Err(), Over(ctx))
		}
		stop()
	}
}
