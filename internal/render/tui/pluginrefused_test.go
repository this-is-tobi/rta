package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// refusedPane is the pane over one plugin that declares more than this rta
// knows, needing needs.
func refusedPane(t *testing.T, needs []plugin.Need, refused ...string) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	var fs []registry.Refused
	for _, id := range refused {
		fs = append(fs, registry.Refused{
			Capability: plugin.Capability{ID: id, Summary: "wipe it", Safety: plugin.Destructive},
			Unknown:    []string{`the restriction "two_person"`},
		})
	}
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "demo", Summary: "the demo plugin", Needs: needs,
		Capabilities: []plugin.Capability{{ID: "demo.show", Summary: "show it", Safety: plugin.Read, Idempotent: true,
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "x"}, nil }}}},
		registry.Origin{Path: "/bin/rta-plugin-demo", Digest: strings.Repeat("d", 64)}, fs...); err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{}, nil)
	m.width, m.height = 200, 40
	m.plugins = m.pluginInventory()
	return m
}

// The pane that says what is installed says what of it rta refuses to run, and
// why: nothing else on this surface has a word for it, since a refused
// capability is not among those the app lists, runs or puts on a tile.
func TestThePluginsPaneNamesARefusedCapability(t *testing.T) {
	pane := ansi.Strip(refusedPane(t, nil, "demo.wipe").pluginsView())
	for _, want := range []string{"1 capability needs a newer rta — upgrade rta: " +
		`demo.wipe declares the restriction "two_person", which this rta does not know`, "1 capability, 1 refused"} {
		if !strings.Contains(pane, want) {
			t.Errorf("the pane does not say %q:\n%s", want, pane)
		}
	}
	if pane := ansi.Strip(refusedPane(t, nil, "demo.burn", "demo.wipe").pluginsView()); !strings.Contains(pane, "demo.burn declares") ||
		!strings.Contains(pane, "; demo.wipe declares") || !strings.Contains(pane, "1 capability, 2 refused") {
		t.Errorf("the pane does not name the refused capabilities:\n%s", pane)
	}
	if pane := ansi.Strip(refusedPane(t, nil).pluginsView()); strings.Contains(pane, "refused") {
		t.Errorf("a plugin with none is said to have some:\n%s", pane)
	}
}

// The line is cut at the edge of the terminal, so what the person has to do and how
// much it is about come before the names and the reasons, which are the long part
// and are read whole in `rta plugin list`. On the narrowest screen the pane is drawn
// for, and with a plugin that has more refused than the line could ever name.
func TestTheRefusedLineSaysWhatToDoBeforeItIsCut(t *testing.T) {
	m := refusedPane(t, nil, "demo.snapshot.schedule", "demo.snapshot.wipe", "demo.volume.wipe")
	m.width = 80
	pane := ansi.Strip(m.pluginsView())
	if !strings.Contains(pane, "3 capabilities need a newer rta — upgrade rta: demo.") {
		t.Errorf("at 80 columns the pane reads:\n%s", pane)
	}
}

// A credential location nobody has allowed keeps the line, since a key on this
// pane is what answers it, and the count beside it still says the rest.
func TestAMissingAccessKeepsItsLineOverARefusedCapability(t *testing.T) {
	pane := ansi.Strip(refusedPane(t, []plugin.Need{plugin.NeedKubeconfig}, "demo.wipe").pluginsView())
	if !strings.Contains(pane, "has no access to it") || !strings.Contains(pane, "1 capability, 1 refused") {
		t.Errorf("the pane reads:\n%s", pane)
	}
}
