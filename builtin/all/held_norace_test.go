//go:build !race

// The race detector's own bookkeeping allocates, so a bound on allocations
// holds only without it.

package all

import (
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
)

// Every command builds the catalogue before it knows which of it was asked for. Reading
// the declarations through is several times that, and what the tests here do in its place.
func TestBuildingTheCatalogueReadsNoDeclarationThrough(t *testing.T) {
	built := testing.AllocsPerRun(5, func() { _, _ = Registry(nil) })
	read := testing.AllocsPerRun(5, func() {
		reg := registry.New()
		for _, p := range plugins(reg, nil) {
			_ = reg.Register(p)
		}
	})
	if built > read/3 {
		t.Errorf("building the catalogue makes %.0f allocations, and %.0f with every declaration read through", built, read)
	}
}
