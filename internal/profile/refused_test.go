package profile

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// partlyRegistry holds a plugin this rta reads in part: app.status, which reads
// `region`, runs. Refused are app.wipe, which reads `window`, a namespace as its
// scope, an address a forward fills and a credential, and app.move, which takes the
// region app.status is set to as its scope. The build renamed `span` and `ns`.
func partlyRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "app", Summary: "app",
		Renamed: map[string]string{"span": "window", "ns": "namespace"}, Capabilities: []plugin.Capability{{
			ID: "app.status", Summary: "status", Safety: plugin.Read, Run: run,
			Inputs: []plugin.Field{{Name: "region", Type: plugin.String, Config: "region"}},
		}}}, registry.Origin{}, registry.Refused{
		Capability: plugin.Capability{
			ID: "app.move", Summary: "move", Safety: plugin.Write, Scope: "region",
			Inputs: []plugin.Field{{Name: "region", Type: plugin.String, Config: "region"}},
		},
		Unknown: []string{`the restriction "two_person"`},
	}, registry.Refused{
		Capability: plugin.Capability{
			ID: "app.wipe", Summary: "wipe", Safety: plugin.Destructive, Scope: "namespace",
			Inputs: []plugin.Field{
				{Name: "namespace", Type: plugin.String, Config: "namespace"},
				{Name: "window", Type: plugin.Int, Config: "window", Min: 1, Max: 9},
				{Name: "url", Type: plugin.String, Config: "url", Local: true, Endpoint: plugin.EndpointURL},
				{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true},
			},
		},
		Unknown: []string{`the restriction "two_person"`},
	}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// A profile written for the whole of a plugin is one for the part of it this rta
// runs: what only a refused capability reads is stated for that capability, and
// waits for the rta that runs it. Withholding the profile over it would take the
// rest of the plugin away for a connection nobody misspelled.
func TestWhatOnlyARefusedCapabilityReadsLeavesTheProfileUsable(t *testing.T) {
	reg := partlyRegistry(t)
	status := mustCap(t, reg, "app.status")
	for name, entry := range map[string]string{
		"set":     "        set:\n          region: eu\n          window: 90 days\n",
		"only":    "        set:\n          region: eu\n        only:\n          window: [1, two]\n",
		"secrets": "        secrets:\n          password: kv:app-password\n",
		"kube":    "        kube: lab/app/svc/app:443\n",
		"tls":     "        kube: lab/app/svc/app:443\n        tunnel-tls: true\n",
	} {
		cfg := load(t, fenceHead+entry)
		if _, verr := Lookup(cfg, status, "staging", reg); verr != nil {
			t.Errorf("%s: the profile is refused: %s (%s)", name, verr.Message, verr.Hint)
		}
		if problems := Check(cfg, reg); len(problems) != 0 {
			t.Errorf("%s: the profile is reported: %s", name, reasons(problems))
		}
		if notes := Notes(cfg, reg); len(notes) != 0 {
			t.Errorf("%s: the profile is noted: %s", name, reasons(notes))
		}
	}
}

// What a line of a profile does not reach is said of the calls somebody can make.
func TestARefusedCapabilityIsNoCallALineMisses(t *testing.T) {
	reg := partlyRegistry(t)
	for _, key := range []string{"region", "namespace"} {
		if note := ScopeNote("app", reg, key); note != "" {
			t.Errorf("%s: %q", key, note)
		}
	}
}

// What is wrong with a profile whichever rta reads it is still said: a key
// nothing declares, one the refused capability takes as its scope, which no
// profile fills, and a value the capabilities that run cannot use.
func TestARefusedCapabilityExcusesNoMistake(t *testing.T) {
	reg := partlyRegistry(t)
	status := mustCap(t, reg, "app.status")
	for entry, want := range map[string]string{
		"        set:\n          windw: 3\n":                  `nothing in app reads "windw"`,
		"        only:\n          windw: [3]\n":               `nothing in app reads "windw"`,
		"        set:\n          namespace: staging\n":        "a profile may not fill it",
		"        set:\n          region: 3\n":                 "`set: region`",
		"        secrets:\n          passwrd: kv:app\n":       "which app does not offer",
		"        set:\n          window: 3\n          a: 1\n": `nothing in app reads "a"`,
	} {
		_, verr := Lookup(load(t, fenceHead+entry), status, "staging", reg)
		if verr == nil || !strings.Contains(verr.Message, want) {
			t.Errorf("%q answers %v, want %q", entry, verr, want)
		}
	}
}

// A line under a key the plugin renamed is told the new one though only a refused
// capability reads it, and not when that one would refuse it from a profile.
func TestALineRenamedToWhatARefusedCapabilityReadsSaysSo(t *testing.T) {
	reg := partlyRegistry(t)
	status := mustCap(t, reg, "app.status")
	const said = `app reads "window" in its place`
	for entry, want := range map[string]bool{
		"        set:\n          span: 3\n":     true,
		"        only:\n          span: [3]\n":  true,
		"        set:\n          ns: staging\n": false,
	} {
		_, verr := Lookup(load(t, fenceHead+entry), status, "staging", reg)
		if verr == nil || strings.Contains(verr.Error()+verr.Hint, said) != want ||
			!want && strings.Contains(verr.Error()+verr.Hint, "in its place") {
			t.Errorf("%q answers %+v", entry, verr)
		}
	}
}
