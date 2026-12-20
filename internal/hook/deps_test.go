package hook

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The receiver is a process an AI CLI starts for every event it reports, and
// what it costs is what its package pulls in: one import of the command tree,
// the plugin host or the renderers would put every built-in's package state in
// front of each tool call an agent makes. cmd/rta dispatches to it before the
// registry exists; this keeps the package from reaching for one.
func TestReceiverIsCheap(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	deps := strings.Fields(string(out))
	for _, heavy := range []string{"internal/registry", "internal/app", "internal/pluginhost", "internal/render"} {
		if slices.Contains(deps, "github.com/this-is-tobi/rta/"+heavy) {
			t.Errorf("internal/hook depends on %s", heavy)
		}
	}
}
