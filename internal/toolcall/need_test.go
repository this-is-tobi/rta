package toolcall

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

func TestWhatAnAgentNeedsForACapability(t *testing.T) {
	host := plugin.Field{Name: "host", Type: plugin.String, Config: "host", Local: true}
	byHand := plugin.Field{Name: "passphrase", Type: plugin.Secret, Required: true, Local: true}
	profiles := []string{"staging"}
	for name, tc := range map[string]struct {
		c             plugin.Capability
		without, with Need
	}{
		"a read":                      {plugin.Capability{Safety: plugin.Read}, NeedsNothing, NeedsNothing},
		"a read of a service":         {plugin.Capability{Safety: plugin.Read, Inputs: []plugin.Field{host}}, NeedsNothing, NeedsProfileGrant},
		"a read that asks for one":    {plugin.Capability{Safety: plugin.Read, NeedsGrant: true}, NeedsGrant, NeedsGrant},
		"a write":                     {plugin.Capability{Safety: plugin.Write}, NeedsGrant, NeedsGrant},
		"a write to a service":        {plugin.Capability{Safety: plugin.Write, Inputs: []plugin.Field{host}}, NeedsGrant, NeedsProfileGrant},
		"a destructive call":          {plugin.Capability{Safety: plugin.Destructive}, NeedsGrant, NeedsGrant},
		"one for the person":          {plugin.Capability{Safety: plugin.Read, HumanOnly: true, Inputs: []plugin.Field{host}}, NeverAgents, NeverAgents},
		"one only a person can fill":  {plugin.Capability{Safety: plugin.Read, Inputs: []plugin.Field{byHand}}, NeverAgents, NeverAgents},
		"and a service's, by profile": {plugin.Capability{Safety: plugin.Write, Inputs: []plugin.Field{byHand, host}}, NeverAgents, NeverAgents},
	} {
		if got := NeedOf(tc.c, nil); got != tc.without {
			t.Errorf("%s, with no profile: %d, want %d", name, got, tc.without)
		}
		if got := NeedOf(tc.c, profiles); got != tc.with {
			t.Errorf("%s, with a profile: %d, want %d", name, got, tc.with)
		}
	}
}
