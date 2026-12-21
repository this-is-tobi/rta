package lock

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A lock is read by the name it holds, and "agent" above every block says what
// the kind is on each of them. The kind stays a field.
func TestALockIsHeadedByWhatItHoldsAndNotByItsKind(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if _, err := capByID(t, "lock.add").Run(context.Background(),
		req(map[string]any{"kind": "agent", "name": "claude", "note": "an incident that is still being looked into"})); err != nil {
		t.Fatal(err)
	}
	v, err := capByID(t, "lock.list").Run(context.Background(), req(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := v.(view.Table); !ok {
		t.Fatalf("list = %+v", v)
	}
	var out bytes.Buffer
	if err := cli.Render(&out, v, cli.Options{Format: cli.Pretty, NoColor: true, Width: 30}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "  claude\n") {
		t.Errorf("the block is not headed by the name:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "    kind") {
		t.Errorf("the kind is no longer said:\n%s", out.String())
	}
}
