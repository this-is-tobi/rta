package all

import (
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
)

// A command of a built-in that is handed the catalogue needs every plugin loaded, and
// of any other needs none. The compiler holds the second half, since what builds those
// takes no registry; the names are what it cannot hold.
func TestTheBuiltInsHandedTheCatalogueAreTheOnesNamed(t *testing.T) {
	for _, p := range handed(registry.New(), nil) {
		if !ReadsTheOthers(p.Name) {
			t.Errorf("%s is handed the catalogue, and ReadsTheOthers does not name it", p.Name)
		}
	}
	for _, p := range apart() {
		if ReadsTheOthers(p.Name) {
			t.Errorf("ReadsTheOthers names %s, which is handed nothing", p.Name)
		}
	}
	if ReadsTheOthers("pg") {
		t.Error("ReadsTheOthers names a plugin, which is not built in")
	}
}
