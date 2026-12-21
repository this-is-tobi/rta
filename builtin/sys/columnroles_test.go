package sys

import (
	"bytes"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A process is read by its name and keyed by its PID. A block drawn for a
// narrow terminal was headed "pid 4242", and the name was a field beneath it.
// Over invented rows: the columns are the point, and the real process table is
// not for a test to read.
func TestAProcessIsHeadedByItsNameAndFollowedByItsPID(t *testing.T) {
	tbl := view.Table{Columns: psColumns()}
	tbl.Add(view.Count(4242), view.Plain("orbit-api"), view.Number("12.5", 12.5), view.Number("3.1", 3.1), view.Bytes(512<<20))

	var out bytes.Buffer
	if err := cli.Render(&out, tbl, cli.Options{Format: cli.Pretty, NoColor: true, Width: 24}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "  orbit-api · 4242\n") {
		t.Errorf("the block is not headed by the name and the PID:\n%s", out.String())
	}
	if strings.Contains(out.String(), "pid") {
		t.Errorf("the PID is also a field of its own block:\n%s", out.String())
	}
}
