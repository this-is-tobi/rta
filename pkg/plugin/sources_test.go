package plugin

import (
	"maps"
	"testing"

	"github.com/this-is-tobi/rta/internal/checkout/remotes"
)

// Where a value shown before the call came from, one input a layer: a screen that
// says "from staging" beside a host names the layer that won, and an input nothing
// answers is not in the answer at all.
func TestSourcesNamesTheLayerThatWon(t *testing.T) {
	c := Capability{ID: "pg.query", Summary: "s", Safety: Read, Inputs: []Field{
		{Name: "host", Type: String, Default: "localhost", Config: "host", Local: true},
		{Name: "port", Type: Int, Default: 5432, Config: "port", Local: true},
		{Name: "user", Type: String, Config: "user", Local: true},
		{Name: "schema", Type: String, Config: "schema"},
		{Name: "password", Type: Secret, Local: true, EnvFallback: true},
		{Name: "sql", Type: String},
	}}
	t.Setenv(LocalEnvVar(c.ID, "password"), "exported")

	for _, tc := range []struct {
		name string
		in   Inputs
		want map[string]Source
	}{
		{"nothing stated", Inputs{}, map[string]Source{
			"host": {Layer: LayerDefault}, "port": {Layer: LayerDefault},
			"password": {Layer: LayerEnvironment, Name: LocalEnvVar(c.ID, "password")},
		}},
		{"the config and the caller", Inputs{
			Caller: map[string]any{"host": "typed", "sql": "select 1", "user": nil},
			Config: map[string]any{"host": "db", "user": "app"},
		}, map[string]Source{
			"host": {Layer: LayerCaller}, "sql": {Layer: LayerCaller},
			"user": {Layer: LayerConfig}, "port": {Layer: LayerDefault},
			"password": {Layer: LayerEnvironment, Name: LocalEnvVar(c.ID, "password")},
		}},
		// A profile takes the environment's layer away with it, so the password is
		// nobody's, and its allowlist of one schema is a line of the profile.
		{"a profile", Inputs{
			ProfileName: "staging", Profile: map[string]any{"host": "db.staging"},
			Config: map[string]any{"host": "db", "user": "app"},
			Fence:  Fence{"schema": {"app"}},
		}, map[string]Source{
			"host": {Layer: LayerProfile, Name: "staging"}, "schema": {Layer: LayerProfile, Name: "staging"},
			"user": {Layer: LayerConfig}, "port": {Layer: LayerDefault},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Sources(c, tc.in); !maps.Equal(got, tc.want) {
				t.Errorf("Sources = %v, want %v", got, tc.want)
			}
		})
	}
}

// The checkout is a layer of its own, over the config it beats.
func TestSourcesNamesTheCheckout(t *testing.T) {
	withCheckout(t, remotes.Remote{Host: "github.com", Path: "acme/api"})
	got := Sources(forge(), Inputs{Config: map[string]any{"repo": "acme/other"}})
	if want := (Source{Layer: LayerCheckout}); got["repo"] != want {
		t.Errorf("repo came from %v, want the checkout", got["repo"])
	}
}
