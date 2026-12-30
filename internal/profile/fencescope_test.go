package profile

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// **A connection that states the value and fences it still refuses a call that
// does not name it, and the refusal says why.** "is blank, and profile reaches
// only: apps" beside a profile that visibly states `namespace: apps` reads as the
// tool contradicting the file; what happened is that the input is a scope, which
// a call names whatever a profile says. Told to whoever can act on it, on each
// surface in its own words for the input, with the values the call may name.
func TestAFenceRefusalSaysTheConnectionStatesWhatACallHasToName(t *testing.T) {
	reg := clusterRegistry(t)
	c := mustCap(t, reg, "cluster.pod.list")
	conn := config.Connection{
		Set:  map[string]any{"namespace": "apps"},
		Only: map[string]any{"namespace": []any{"apps", "apps-jobs"}},
	}
	for _, tc := range []struct {
		surface plugin.Surface
		input   string
	}{
		{plugin.SurfaceCLI, "--namespace"},
		{plugin.SurfaceTUI, "the namespace box"},
	} {
		verr := Fenced("staging", conn, c, plugin.Inputs{}, noEnv, tc.surface)
		if verr == nil || verr.Code != "core.profile.fenced" {
			t.Fatalf("%v: Fenced = %v", tc.surface, verr)
		}
		want := tc.input + ` is not given: profile "staging" states namespace: apps, but a call has to name it`
		if verr.Message != want {
			t.Errorf("%v: message = %q\nwant      %q", tc.surface, verr.Message, want)
		}
		for _, part := range []string{"cluster.pod.list takes it as its scope, which a profile never fills",
			"give it one of apps, apps-jobs", "rta profile set staging --plugin cluster --only namespace="} {
			if !strings.Contains(verr.Hint, part) {
				t.Errorf("%v: hint = %q, want %q", tc.surface, verr.Hint, part)
			}
		}
	}

	// A blank the connection says nothing about is the plain sentence.
	bare := config.Connection{Only: conn.Only}
	if verr := Fenced("staging", bare, c, plugin.Inputs{}, noEnv, plugin.SurfaceCLI); verr == nil ||
		!strings.Contains(verr.Message, `--namespace is blank, and profile "staging" reaches only: apps, apps-jobs`) {
		t.Errorf("a blank with nothing stated = %v", verr)
	}

	// And so is a blank sent over an input a profile does fill: the caller sent
	// the empty string, and a default of the profile's did not help it.
	filled := mustCap(t, reg, "cluster.sa.provision")
	verr := Fenced("staging", conn, filled, plugin.Inputs{Caller: map[string]any{"namespace": ""}}, noEnv, plugin.SurfaceCLI)
	if verr == nil || !strings.Contains(verr.Message, "is blank") || strings.Contains(verr.Message, "states") {
		t.Errorf("a blank sent over an input the profile fills = %v", verr)
	}
}

// Who is calling decides whether a blank scope is answered: nobody checked a grant
// for a person's own read, and an agent's was checked against the record it named.
// A surface nobody declared is not a person.
func TestABlankScopeIsAnsweredForAPersonAndNotForAnAgent(t *testing.T) {
	c := mustCap(t, clusterRegistry(t), "cluster.pod.list")
	conn := config.Connection{Only: map[string]any{"namespace": []any{"apps"}}}
	for sf, answered := range map[plugin.Surface]bool{
		plugin.SurfaceCLI: true, plugin.SurfaceTUI: true, plugin.SurfaceCompletion: true,
		plugin.SurfaceMCP: false, plugin.SurfaceUnknown: false,
	} {
		in := Hold(plugin.Inputs{ProfileName: "staging"}, conn, c, sf)
		if in.WholeScope != answered || len(in.Fence["namespace"]) != 1 {
			t.Errorf("%q: Hold = %+v, want the fence, and the scope answered: %v", sf, in, answered)
		}
		if breach := FenceBreached("staging", conn, c, plugin.Inputs{}, noEnv, sf); (breach == nil) != answered {
			t.Errorf("%q: the check says %+v, want what the run would do", sf, breach)
		}
	}
	// A caller cannot say it for itself: what the surface is decides.
	if in := Hold(plugin.Inputs{WholeScope: true}, conn, c, plugin.SurfaceMCP); in.WholeScope {
		t.Error("an agent's call kept a scope answered by whoever built it")
	}
	if in := Hold(plugin.Inputs{}, config.Connection{}, c, plugin.SurfaceCLI); in.Fence != nil || in.WholeScope {
		t.Errorf("a connection that fences nothing holds the call to %+v", in)
	}
}

// The one line a fence does not read past: a connection that states the scope under
// `set:` keeps the refusal that says so. One that states another key does not.
func TestAScopeTheConnectionStatesIsNotReadPast(t *testing.T) {
	c := mustCap(t, clusterRegistry(t), "cluster.pod.list")
	only := map[string]any{"namespace": []any{"apps"}}
	for name, tc := range map[string]struct {
		set   map[string]any
		whole bool
	}{
		"the scope":      {map[string]any{"namespace": "apps"}, false},
		"another key":    {map[string]any{"context": "lab"}, true},
		"nothing at all": {nil, true},
	} {
		if in := Hold(plugin.Inputs{}, config.Connection{Set: tc.set, Only: only}, c, plugin.SurfaceCLI); in.WholeScope != tc.whole {
			t.Errorf("%s stated: the scope is answered: %v, want %v", name, in.WholeScope, tc.whole)
		}
	}
}
