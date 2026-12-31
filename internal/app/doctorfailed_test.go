package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestDoctorKeepsARowForAFailedPluginInItsReport(t *testing.T) {
	withFailedPlugins(t, helloFailed)
	var found bool
	for _, r := range doctorReport(t.Context(), registry.New()).(view.Table).Rows {
		if r[0] == "plugin hello" {
			found = r[1] == "warn" && strings.Contains(r[2], "failed to start")
		}
	}
	if !found {
		t.Error("doctor has no warning row for the plugin that failed to start")
	}
}

// What rta remembers of a plugin is what it goes by until a call needs one, so a plugin
// that does not run any more is loaded as every other. Doctor is asked whether it works,
// and said ok to that on what the plugin had declared when it last ran.
func TestDoctorStartsThePluginsItReportsOn(t *testing.T) {
	var loaded []*pluginhost.Client
	for _, name := range []string{"cnpg", "hello", "pg"} {
		loaded = append(loaded, &pluginhost.Client{
			Identity: pluginhost.Identity{Path: "/bin/rta-plugin-" + name, Digest: strings.Repeat("d", 64)},
			Declared: plugin.Plugin{Name: name, Summary: "d"},
		})
	}
	prev, was := loadedPlugins, tryPlugin
	t.Cleanup(func() { SetLoadedPlugins(prev); tryPlugin = was })
	SetLoadedPlugins(loaded)
	tryPlugin = func(c *pluginhost.Client, ctx context.Context) *pluginhost.Failed {
		if ctx != t.Context() {
			t.Error("a plugin is started for a command that cannot be cancelled")
		}
		if c != loaded[1] {
			return nil
		}
		return &pluginhost.Failed{Name: "hello", Path: c.Identity.Path, Digest: c.Identity.Digest,
			Reason: "too old for this", Remedy: "replace it"}
	}
	var rows []string
	for _, r := range doctorReport(t.Context(), registry.New()).(view.Table).Rows {
		if name, isPlugin := strings.CutPrefix(r[0], "plugin "); isPlugin && slices.Contains([]string{"cnpg", "hello", "pg"}, name) {
			rows = append(rows, name+" "+r[1]+" "+r[2])
		}
	}
	want := []string{
		"hello warn /bin/rta-plugin-hello (dddddddddddd) failed to start: too old for this — replace it",
		"cnpg ok /bin/rta-plugin-cnpg (0 capabilities, dddddddddddd)",
		"pg ok /bin/rta-plugin-pg (0 capabilities, dddddddddddd)",
	}
	if !slices.Equal(rows, want) {
		t.Errorf("doctor says\n%s\nwant\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
}
