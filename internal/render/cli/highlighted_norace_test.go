//go:build !race

package cli

import (
	"fmt"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Left out of the race build, which allocates more by itself and empties fmt's
// pools at random.

// What a row costs does not grow with the list it is in, which is what it is drawn
// alone for.
func TestARowDrawnAgainCostsTheSameInALongList(t *testing.T) {
	cost := func(rows int) float64 {
		tbl := view.Table{Columns: []view.Column{{Name: "Path"}, {Name: "State", Kind: view.KindStatus}, {Name: "CPU", Kind: view.KindUsage}}}
		for i := range rows {
			tbl.Rows = append(tbl.Rows, []string{fmt.Sprintf("platform/services/orbit/internal/v%d/session_handler_test.go", i), "ok", "43%"})
		}
		d, err := Draw(tbl, Options{Format: Pretty, Screen: true, Cursor: true, Width: 60})
		if err != nil {
			t.Fatal(err)
		}
		return testing.AllocsPerRun(20, func() {
			if _, _, ok := d.Highlighted(RowMark{Row: rows / 2}); !ok {
				t.Fatal("the row was not drawn")
			}
		})
	}
	// Half as many again and not the same: the pools fmt keeps its buffers in are
	// emptied by a collection, which a run may or may not hold.
	if short, long := cost(20), cost(2000); long > short*1.5 {
		t.Errorf("a row of 2000 took %.0f allocations and one of 20 took %.0f", long, short)
	}
}
