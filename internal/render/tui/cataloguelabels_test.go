package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/builtin/all"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/mcp"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// onlyFromATerminal is an input that nobody but the person at the terminal can give, so a
// capability that asks for it refuses every call an agent makes.
var onlyFromATerminal = plugin.Field{Name: "passphrase", Type: plugin.Secret, Required: true, Local: true}

// The words of the permission column, for everything a capability can say of itself. A read
// that needs a grant says so, because a read is what an agent has without one; a write and a
// destructive call say nothing more, because no agent has those without one.
//
// "read · grant" would be read as something the reader has been given, and it means the
// opposite.
func TestThePermissionWordsAreShortAndSayWhatAnAgentNeeds(t *testing.T) {
	for _, tc := range []struct {
		c    plugin.Capability
		want string
	}{
		{plugin.Capability{ID: "a.b", Safety: plugin.Read}, "read"},
		{plugin.Capability{ID: "a.b", Safety: plugin.Read, NeedsGrant: true}, "read by grant"},
		{plugin.Capability{ID: "a.b", Safety: plugin.Read, HumanOnly: true}, "read · yours"},
		{plugin.Capability{ID: "a.b", Safety: plugin.Write}, "write"},
		{plugin.Capability{ID: "a.b", Safety: plugin.Write, NeedsGrant: true}, "write"},
		{plugin.Capability{ID: "a.b", Safety: plugin.Write, HumanOnly: true}, "write · yours"},
		{plugin.Capability{ID: "a.b", Safety: plugin.Destructive}, "destructive"},
		{plugin.Capability{ID: "a.b", Safety: plugin.Destructive, NeedsGrant: true}, "destructive"},
		{plugin.Capability{ID: "a.b", Safety: plugin.Destructive, HumanOnly: true}, "destructive · yours"},
		// A reveal is classed write for its gates and changes nothing, so it is
		// called what it does.
		{plugin.Capability{ID: "a.b", Safety: plugin.Write, Reveals: true, NeedsGrant: true, Scope: "key"}, "reveal"},
		{plugin.Capability{ID: "a.b", Safety: plugin.Write, Reveals: true, HumanOnly: true}, "reveal · yours"},
		// Listed to every agent, and refused to every one: only a person can give what it asks for.
		{plugin.Capability{ID: "a.b", Safety: plugin.Read, Inputs: []plugin.Field{onlyFromATerminal}}, "read · yours"},
		{plugin.Capability{ID: "a.b", Safety: plugin.Write, NeedsGrant: true, Inputs: []plugin.Field{onlyFromATerminal}}, "write · yours"},
	} {
		if got := permissionText(tc.c, needAlone(tc.c)); got != tc.want {
			t.Errorf("%s grant=%v human=%v reveals=%v inputs=%d is %q, want %q",
				tc.c.Safety, tc.c.NeedsGrant, tc.c.HumanOnly, tc.c.Reveals, len(tc.c.Inputs), got, tc.want)
		}
	}
}

// The words are held to the two that decide: what a server offers an agent, and what the
// gate asks of a call. Over the whole catalogue, so that a capability marked in a new way
// is not left with words that were right for the old ones.
func TestThePermissionWordsAgreeWithTheGate(t *testing.T) {
	reg, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	offered := map[string]bool{}
	for _, c := range (mcp.Options{}).Offered(reg) {
		offered[c.ID] = true
	}
	for _, c := range reg.Capabilities() {
		text := permissionText(c, needAlone(c))
		if yours := strings.HasSuffix(text, " · yours"); yours == offered[c.ID] {
			t.Errorf("%s is %q, and an agent is offered it: %v", c.ID, text, offered[c.ID])
		}
		if free := text == "read"; free != (offered[c.ID] && !grant.Required(c, "")) {
			t.Errorf("%s is %q, and the gate asks a grant for it: %v", c.ID, text, grant.Required(c, ""))
		}
		// The one longer value is of a class that is eleven cells by itself.
		if w := lipgloss.Width(text); w > 14 && text != "destructive · yours" {
			t.Errorf("%s has %d cells in the permission column: %q", c.ID, w, text)
		}
	}
}

// The catalogue opens on its first page, and that page was seven rows of
// administration no agent can call. The plugins only the person at the keyboard can
// use come after the rest, and nothing is lost: the same capabilities, the same
// headers, in the same order among themselves.
func TestTheCatalogueEndsWithThePluginsOnlyYouCanUse(t *testing.T) {
	reg, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	var headers []string
	caps := 0
	for _, it := range catalogueItems(reg) {
		switch v := it.(type) {
		case pluginHeader:
			headers = append(headers, v.p.Name)
		case capItem:
			caps++
		}
	}
	if caps != len(reg.Capabilities()) {
		t.Errorf("the catalogue lists %d capabilities of %d", caps, len(reg.Capabilities()))
	}
	if len(headers) != len(reg.Plugins()) {
		t.Errorf("the catalogue has %d plugin headers for %d plugins", len(headers), len(reg.Plugins()))
	}
	if headers[0] == "agent" {
		t.Errorf("the catalogue still opens on the agent administration: %v", headers)
	}
	yours := []string{"agent", "grant", "lock", "operator", "pkg"}
	if tail := headers[len(headers)-len(yours):]; !slices.Equal(tail, yours) {
		t.Errorf("the catalogue ends with %v, want the plugins only you can use, %v", tail, yours)
	}
	if !slices.IsSorted(headers[:len(headers)-len(yours)]) {
		t.Errorf("the rest of the catalogue lost its order: %v", headers)
	}
}
