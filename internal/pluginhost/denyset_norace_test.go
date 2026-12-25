//go:build !race

package pluginhost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every launch finds where each path of the deny set leads, and what that costs grows with
// the length of the path and not with its square: a directory that was resolved is not
// walked again for each name under it.
func TestFindingWhereADeniedPathLeadsWalksItOnce(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(root, strings.Repeat("d/", 40))
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	cost := func(at string) float64 { return testing.AllocsPerRun(20, func() { withTarget(at) }) }
	none, half, whole := cost(root), cost(filepath.Join(root, strings.Repeat("d/", 20))), cost(deep)
	if first, second := half-none, whole-half; first <= 0 || second > first*1.2 {
		t.Errorf("20 directories more cost %v allocations and the next 20 cost %v", first, second)
	}
}
