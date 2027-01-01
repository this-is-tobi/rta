package pluginhost

import (
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// declaring is the declaration of a plugin with so many capabilities and programs, each
// well formed, and one capability this rta does not run beside them where newer is set.
func declaring(caps, runs int, newer bool) *rtav1.Plugin {
	p := &rtav1.Plugin{Name: "demo", Summary: "demo"}
	for i := range caps {
		p.Capabilities = append(p.Capabilities, &rtav1.Capability{
			Id: fmt.Sprintf("demo.c%d", i), Summary: "show it", Safety: rtav1.Safety_SAFETY_READ,
		})
	}
	if newer {
		p.Capabilities[0].Requires = []string{"new"}
	}
	for i := range runs {
		p.Runs = append(p.Runs, &rtav1.Program{Name: fmt.Sprintf("p%d", i)})
	}
	return p
}

// A plugin may list as many as the limits say and no more, and one over them is told
// which it is over.
func TestADeclarationIsHeldToHowManyItLists(t *testing.T) {
	for _, c := range []struct {
		caps, runs int
		refusal    string
	}{
		{plugin.MaxCapabilities, plugin.MaxPrograms, ""},
		{plugin.MaxCapabilities + 1, 1, "declares 1001 capabilities, and rta takes at most 1000"},
		{1, plugin.MaxPrograms + 1, "declares 17 programs it runs, and rta takes at most 16"},
	} {
		client := &Client{Identity: Identity{Path: "/plugins/rta-plugin-demo"}}
		err := client.adopt(declaring(c.caps, c.runs, false))
		if c.refusal == "" && err != nil || c.refusal != "" && (err == nil || !strings.HasSuffix(err.Error(), c.refusal)) {
			t.Errorf("%d capabilities and %d programs: %v, want %q", c.caps, c.runs, err, c.refusal)
		}
	}
}
