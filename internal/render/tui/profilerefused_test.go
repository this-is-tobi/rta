package tui

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The connection editor saves an entry whole, so what it could not show has to come
// back out of the save as it went in: a setting that only a capability this rta
// refuses to run reads has no box here, and neither it nor the forward opened for
// that capability is a leftover. What nothing in the plugin reads still is.
func TestSavingAConnectionKeepsWhatARefusedCapabilityReads(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	const key = "demo@dddddddddddd"
	const kube = "lab/app/svc/app:443"
	if err := config.Write(config.Config{Profiles: map[string]config.Profile{
		"staging": {Plugins: map[string]config.Connection{
			key: {Kube: kube, Set: map[string]any{"region": "eu", "window": 5, "ancient": "left"}}}},
	}}); err != nil {
		t.Fatal(err)
	}
	run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil }
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "demo", Summary: "d", Capabilities: []plugin.Capability{{
		ID: "demo.show", Summary: "show", Safety: plugin.Read, Run: run,
		Inputs: []plugin.Field{{Name: "region", Type: plugin.String, Config: "region", Help: "region"}},
	}}}, registry.Origin{Path: "/bin/rta-plugin-demo", Digest: strings.Repeat("d", 64)}, registry.Refused{
		Capability: plugin.Capability{ID: "demo.wipe", Summary: "wipe", Safety: plugin.Destructive,
			Inputs: []plugin.Field{
				{Name: "window", Type: plugin.Int, Config: "window"},
				{Name: "url", Type: plugin.String, Config: "url", Local: true, Endpoint: plugin.EndpointURL},
			}},
		Unknown: []string{`the restriction "two_person"`},
	}); err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{}, nil)
	m.width, m.height = 120, 40
	m.plugins = m.pluginInventory()
	m.profileOpen = "staging"
	m.profiles = m.profileRows()

	model, _ := m.startConnForm(key)
	model, _ = model.(Model).saveConnForm()
	flash := model.(Model).flash
	if !strings.Contains(flash, "dropped set.ancient: nothing reads it") || strings.Contains(flash, "window") {
		t.Errorf("the save says %q", flash)
	}
	onDisk, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	saved := onDisk.Profiles["staging"].Plugins[key]
	var keys []string
	for k := range saved.Set {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"region", "window"}) || saved.Kube != kube {
		t.Errorf("the entry was saved as %+v", saved)
	}
}
