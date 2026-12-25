package http

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer/noanswertest"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A request that ran out of time was told in Go's words, "context deadline
// exceeded", which say neither that nobody answered nor how long was waited.
func TestARequestThatRanOutOfTimeSaysHowLongItWaited(t *testing.T) {
	for name, c := range map[string]struct{ begun, code, want string }{
		"no answer at all":              {"", "http.request.failed", ": no answer within 300ms"},
		"an answer that stopped midway": {"half", "http.body.read", "reading response body: it did not finish within 300ms"},
	} {
		target := noanswertest.Server(t, c.begun)
		for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI} {
			_, err := doRequest(t.Context(), "GET",
				req(map[string]any{"url": target, "local-network": true, "timeout": "300ms"}).WithSurface(sf))
			verr := view.AsError(err, "x")
			if err == nil || verr.Code != c.code {
				t.Fatalf("%s: got %v, want %s", name, err, c.code)
			}
			noanswertest.Told(t, verr.Message, c.want)
			if !strings.Contains(verr.Hint, sf.InputName("timeout")+" extends the deadline") {
				t.Errorf("%s: hint %q does not name what gives it longer", name, verr.Hint)
			}
		}
	}
}

// Less time than --timeout gives is the caller's own limit, a tile's or a
// client's, and the message does not claim that the whole of it was waited.
func TestARequestEndedByItsCallerDoesNotClaimItsOwnTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := doRequest(ctx, "GET",
		req(map[string]any{"url": noanswertest.Server(t, ""), "local-network": true, "timeout": "1h"}).WithSurface(plugin.SurfaceCLI))
	noanswertest.Told(t, view.AsError(err, "x").Message, ": no answer in time")
}
