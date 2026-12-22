package registry

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// refusedAs is capability id as a loader hands it over when it declares
// something this rta does not know.
func refusedAs(id string, unknown ...string) Refused {
	return Refused{Capability: plugin.Capability{ID: id, Summary: "wipe it", Safety: plugin.Destructive}, Unknown: unknown}
}

var fromPath = Origin{Path: "/bin/rta-plugin-demo", Digest: strings.Repeat("a", 64)}

// A refused capability is known to the registry and is none of its
// capabilities: every surface offers what Capability, Capabilities and Plugins
// answer, so it is on none of them, and one that has to say why asks for it.
func TestARefusedCapabilityIsNamedAndIsNoCapability(t *testing.T) {
	r := New()
	if err := r.RegisterFrom(testPlugin("demo"), fromPath,
		refusedAs("demo.wipe", `the restriction "two_person"`), refusedAs("demo.burn", "a safety class")); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Capability("demo.wipe"); ok {
		t.Error("a refused capability is served as one to run")
	}
	for _, c := range r.Capabilities() {
		if c.ID == "demo.wipe" || c.ID == "demo.burn" {
			t.Errorf("%s is among the capabilities", c.ID)
		}
	}
	for _, c := range r.Plugins()[0].Capabilities {
		if c.ID == "demo.wipe" || c.ID == "demo.burn" {
			t.Errorf("%s is among its plugin's capabilities", c.ID)
		}
	}
	if got := r.Refused(); len(got) != 2 || got[0].Capability.ID != "demo.burn" || got[1].Capability.ID != "demo.wipe" {
		t.Errorf("the refused capabilities are %+v", got)
	}
	f, ok := r.RefusedCapability("demo.wipe")
	if !ok {
		t.Fatal("the refused capability is not known by its ID")
	}
	verr := f.Refusal()
	if verr.Code != CodeRefused || !strings.Contains(verr.Message, "demo.wipe") ||
		!strings.Contains(verr.Message, `the restriction "two_person", which this rta does not know`) ||
		!strings.Contains(verr.Hint, "upgrade rta") {
		t.Errorf("it is refused with %+v", *verr)
	}
}

// How many things a declaration can name is the plugin's to choose, and the
// sentence a person reads is not.
func TestARefusalNamesAFewOfManyUnknownThings(t *testing.T) {
	why := refusedAs("demo.wipe", "a", "b", "c", "d", "e").Why()
	if want := "it declares a, b, c and 2 more, which this rta does not know"; why != want {
		t.Errorf("it reads %q, want %q", why, want)
	}
}

// One ID is one capability: a declaration naming it twice, refused once and
// runnable once, would run the one it says is refused. And a plugin speaks for
// its own namespace here as it does anywhere.
func TestARefusedCapabilityIsHeldToItsPluginsOwnIDs(t *testing.T) {
	for name, f := range map[string]Refused{
		"an ID that also runs":     refusedAs(testPlugin("demo").Capabilities[0].ID, "a safety class"),
		"another plugin's ID":      refusedAs("kv.wipe", "a safety class"),
		"an ID that is no ID":      refusedAs("", "a safety class"),
		"a namespace it begins as": refusedAs("demolition.wipe", "a safety class"),
	} {
		r := New()
		if err := r.RegisterFrom(testPlugin("demo"), fromPath, f); err == nil {
			t.Errorf("%s was registered as refused", name)
		}
		if len(r.Plugins()) != 0 || len(r.Refused()) != 0 {
			t.Errorf("%s: a registration that failed left something behind", name)
		}
	}
}

// Taking an installed plugin's place takes its refusals with it, and leaves
// another plugin's.
func TestRegisterOverDropsWhatTheDisplacedPluginWasRefused(t *testing.T) {
	r := New()
	if err := r.RegisterFrom(testPlugin("demo"), fromPath, refusedAs("demo.wipe", "a safety class")); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterFrom(testPlugin("other"), Origin{Path: "/bin/rta-plugin-other", Digest: strings.Repeat("b", 64)},
		refusedAs("other.wipe", "a safety class")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RegisterOver(testPlugin("demo"), Origin{Path: "/tmp/demo", Digest: strings.Repeat("c", 64)},
		refusedAs("demo.burn", "a safety class")); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, f := range r.Refused() {
		ids = append(ids, f.Capability.ID)
	}
	if got := strings.Join(ids, " "); got != "demo.burn other.wipe" {
		t.Errorf("the refused capabilities are %q, want demo.burn and other.wipe", got)
	}
}
