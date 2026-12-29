package kv

import (
	"context"
	"errors"
	"io/fs"
	"os"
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

// **A dash for the file is not a file called that.** `rta kv get tok --out - | …` left the
// secret in one, and "wrote tok to -" was what went down the pipe.
func TestADashIsNotTheFileASecretIsWrittenTo(t *testing.T) {
	setup(t)
	set(t, "tok", "kept")
	t.Chdir(t.TempDir())
	for _, dry := range []bool{false, true} {
		r := req(map[string]any{"key": "tok", "out": "-"}, dry).WithSurface(plugin.SurfaceCLI)
		if ve := refusal(t, runGet, r); ve.Code != "kv.out.dash" || ve.Input != "out" || ve.Hint != "leave --out out to print it" {
			t.Errorf("dry run %v: %+v", dry, ve)
		}
	}
	if _, err := os.Lstat("-"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("there is a file called -: %v", err)
	}
	if _, err := runGet(context.Background(), req(map[string]any{"key": "tok", "out": "./-"}, false).WithSurface(plugin.SurfaceCLI)); err != nil {
		t.Errorf("a file that is meant to be called - is refused: %v", err)
	}
}
