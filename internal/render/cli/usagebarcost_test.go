package cli

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A dashboard draws each tile more than once a frame, and most tables have no
// usage column: those are not copied row by row to find that out.
func TestATableWithNoUsageColumnIsNotCopiedForBars(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "pod"}, {Name: "share", Kind: view.KindPercent}}}
	for range 500 {
		tbl.Rows = append(tbl.Rows, []string{"web-0", "12%"})
	}
	allocs := testing.AllocsPerRun(20, func() {
		if _, ok := usageBars(tbl, unicodeGlyphs); ok {
			t.Fatal("a table with no usage column drew bars")
		}
	})
	if allocs > 0 {
		t.Errorf("usageBars allocated %.0f times for a table it draws nothing on", allocs)
	}
}
