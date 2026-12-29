package sys

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A process is read by its name and keyed by its PID. A block drawn for a
// narrow terminal was headed "pid 4242", and the name was a field beneath it.
// Over invented rows: the columns are the point, and the real process table is
// not for a test to read.
func TestAProcessIsHeadedByItsNameAndFollowedByItsPID(t *testing.T) {
	tbl := view.Table{Columns: psColumns()}
	tbl.Add(view.Count(4242), view.Plain("orbit-api"), view.Number("12.5", 12.5), view.Number("3.1", 3.1), view.Bytes(512<<20),
		view.Plain("orbit"), view.Ago(time.Now().Add(-time.Hour)))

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

// Eighty columns beside a long name hold the process and its use as they did
// without the two columns that say whose it is and since when: those give way.
// Long is half the line here, which is what a renderer owes a row's name before
// it lets in a column the table can do without.
func TestAProcessTableIsStillAGridAtEightyColumns(t *testing.T) {
	name := "orbit-gateway-worker (reconciliation)"
	tbl := view.Table{Columns: psColumns()}
	tbl.Add(view.Count(4242), view.Plain(name), view.Number("112.5", 112.5), view.Number("13.1", 13.1), view.Bytes(3<<30),
		view.Plain("orbit-service-account"), view.Ago(time.Now().Add(-time.Hour)))

	var out bytes.Buffer
	if err := cli.Render(&out, tbl, cli.Options{Format: cli.Pretty, NoColor: true, Width: 80}); err != nil {
		t.Fatal(err)
	}
	header, _, _ := strings.Cut(out.String(), "\n")
	for _, column := range []string{"PID", "NAME", "CPU%", "MEM%", "RSS"} {
		if !strings.Contains(header, column) {
			t.Errorf("no %s in the header of the grid:\n%s", column, out.String())
		}
	}
	if !strings.Contains(out.String(), name) {
		t.Errorf("the name was cut for the columns beside it:\n%s", out.String())
	}
}
