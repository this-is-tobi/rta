package kv

import (
	"context"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// **A dash on the command line is not stored as the secret.** `echo "$NEW" | rta kv set
// tok -` wrote it over the credential and said "set tok (string, 1 B)".
func TestADashIsNotStoredForAPipe(t *testing.T) {
	setup(t)
	set(t, "tok", "kept")
	for _, dry := range []bool{false, true} {
		r := req(map[string]any{"key": "tok", "value": "-"}, dry).WithSurface(plugin.SurfaceCLI)
		if ve := refusal(t, runSet, r); ve.Code != "kv.set.dash" || ve.Input != "value" ||
			ve.Hint != "a pipe is /dev/stdin: `rta kv set tok --file /dev/stdin`" {
			t.Errorf("dry run %v: %+v", dry, ve)
		}
	}
	if got := get(t, "tok"); got != "kept" {
		t.Errorf("the entry holds %q after the refusal, want what it held", got)
	}
}

// There is no pipe beside an agent's argument or the TUI's box, so there a dash is a value.
func TestADashIsAValueWhereThereIsNoPipe(t *testing.T) {
	setup(t)
	for _, sf := range []plugin.Surface{plugin.SurfaceMCP, plugin.SurfaceTUI} {
		if _, err := runSet(context.Background(), req(map[string]any{"key": "tok", "value": "-"}, false).WithSurface(sf)); err != nil {
			t.Fatalf("%s: %v", sf, err)
		}
		if got := get(t, "tok"); got != "-" {
			t.Errorf("%s stored %q, want the dash", sf, got)
		}
	}
}
