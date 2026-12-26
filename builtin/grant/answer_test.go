package grant

import (
	"slices"
	"testing"

	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// callCatalog is envCatalog beside what the calls below name: a store whose rename
// names two records, a tool that takes an argument no grant looks at, and one that is
// never a tool.
func callCatalog() []plugin.Capability {
	key := plugin.Field{Name: "key", Type: plugin.String}
	return append(envCatalog(),
		plugin.Capability{ID: "kv.get", Safety: plugin.Write, NeedsGrant: true, Reveals: true, Scope: "key", Inputs: []plugin.Field{key}},
		plugin.Capability{ID: "kv.rename", Safety: plugin.Write, Scope: "key", ScopeAlso: []string{"to"},
			Inputs: []plugin.Field{key, {Name: "to", Type: plugin.String}}},
		plugin.Capability{ID: "kv.each", Safety: plugin.Write, Scope: "key", Inputs: []plugin.Field{{Name: "key", Type: plugin.StringSlice}}},
		plugin.Capability{ID: "kv.env", Safety: plugin.Write, NeedsGrant: true, Reveals: true},
		plugin.Capability{ID: "kv.dump", Safety: plugin.Write, HumanOnly: true, Scope: "key", Inputs: []plugin.Field{key}},
		plugin.Capability{ID: "net.send", Safety: plugin.Write, Scope: "host",
			Inputs: []plugin.Field{{Name: "host", Type: plugin.String}, {Name: "payload", Type: plugin.String},
				{Name: "wait", Type: plugin.Int, Default: 3, Config: "send.wait"}}},
		plugin.Capability{ID: "s3.get", Safety: plugin.Write, Scope: "key", Inputs: []plugin.Field{key,
			{Name: "address", Type: plugin.String, Config: "address", Local: true, Endpoint: plugin.EndpointAddress}, {Name: "bucket", Type: plugin.String, Config: "bucket"}}},
		plugin.Capability{ID: "s3.list", Safety: plugin.Write, Inputs: []plugin.Field{{Name: "limit", Type: plugin.Int, Config: "limit"}}},
	)
}

// callCapability is one of callCatalog's, for a test that asks the gate itself.
func callCapability(t *testing.T, id string) plugin.Capability {
	t.Helper()
	for _, c := range callCatalog() {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("the catalogue has no %s", id)
	return plugin.Capability{}
}

// **A grant that answers a call names what the call named, byte for byte**, whichever
// command issues it. The builder forgives a person white space round a profile and an
// agent; from a call, "staging " is a profile nobody has, and the grant built for it
// was one on staging.
func TestAnAnswerNamesWhatTheCallNamed(t *testing.T) {
	envSetup(t)
	answer := func(call Asked) ([]core.Grant, string) {
		grants, _, verr := Answer(plugin.SurfaceCLI, callCatalog, builtIn, noneRefused, call, Terms{}, core.FromTerminal)
		if verr != nil {
			return grants, verr.Code
		}
		return grants, ""
	}
	nbsp := string(rune(0xa0))
	for name, call := range map[string]Asked{
		"a padded profile":           {Cap: "vault.get", Records: []string{"token"}, Profile: "staging ", Agent: "claude"},
		"one padded with a no-break": {Cap: "vault.get", Records: []string{"token"}, Profile: "staging" + nbsp, Agent: "claude"},
		"a padded agent":             {Cap: "vault.get", Records: []string{"token"}, Profile: "staging", Agent: " claude"},
		"an agent of white space":    {Cap: "vault.get", Records: []string{"token"}, Agent: " "},
	} {
		if grants, code := answer(call); code != "grant.answer.inexact" || grants != nil {
			t.Errorf("%s: answered %+v, refused with %q", name, grants, code)
		}
	}
	// An empty record is every record: alone it is a call about the capability, which is
	// what it says, and beside a name it is one that did not come through.
	if grants, code := answer(Asked{Cap: "kv.rename", Records: []string{"a", ""}, Agent: "claude"}); code != "grant.answer.empty" || grants != nil {
		t.Errorf("an empty record beside another: answered %+v, refused with %q", grants, code)
	}
	if grants, code := answer(Asked{Cap: "kv.env", Records: []string{""}, Agent: "claude"}); code != "" || len(grants) != 1 {
		t.Errorf("a call about the capability itself: answered %+v, refused with %q", grants, code)
	}
	grants, code := answer(Asked{Cap: "kv.rename", Records: []string{" a", "b/c"}, Agent: "claude", Pin: "pin"})
	if code != "" || len(grants) != 2 || !slices.Equal([]string{grants[0].Scope, grants[1].Scope}, []string{" a", "b/c"}) || grants[0].ProfilePin != "pin" {
		t.Errorf("two records: answered %+v, refused with %q", grants, code)
	}
}
