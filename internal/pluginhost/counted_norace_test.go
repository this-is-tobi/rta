//go:build !race

package pluginhost

import "testing"

// A declaration over the limits costs its refusal and nothing for each thing it lists:
// it is read of a plugin nobody has approved.
func TestADeclarationOverTheLimitsIsNotDecoded(t *testing.T) {
	c := &Client{Identity: Identity{Path: "/plugins/rta-plugin-demo"}}
	for name, raw := range map[string]struct{ caps, runs int }{"capabilities": {100_000, 1}, "programs": {2, 50_000}} {
		declared := declaring(raw.caps, raw.runs, true)
		if cost := testing.AllocsPerRun(5, func() { _ = c.adopt(declared) }); cost > 20 {
			t.Errorf("refusing too many %s took %v allocations", name, cost)
		}
	}
}
