package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// pressing is m after key, and what that started delivered.
func pressing(t *testing.T, m Model, key string) Model {
	t.Helper()
	msg := tea.KeyPressMsg{Text: key, Code: []rune(key)[0]}
	switch key {
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	case "down":
		msg = tea.KeyPressMsg{Code: tea.KeyDown}
	}
	next, cmd := m.Update(msg)
	return delivered(t, next.(Model), cmd)
}

// A tile pinned to prod is about prod whatever is switched on, and shows what it was asked.
// Its key was about neither: it opened a form about staging, and a read it runs at once
// read staging, under a panel that says prod.
func TestAKeyOfAPinnedTileGoesWhereTheTileIs(t *testing.T) {
	var read []string
	host := plugin.Field{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true}
	namespace := plugin.Field{Name: "namespace", Type: plugin.String, Help: "where"}
	run := func(_ context.Context, req plugin.Request) (view.View, error) {
		read = append(read, req.String("namespace")+" at "+req.String("host"))
		return view.Text{Body: "up"}, nil
	}
	site := plugin.Plugin{Name: "site", Summary: "sites", Capabilities: []plugin.Capability{
		{ID: "site.status", Summary: "status", Safety: plugin.Read, Inputs: []plugin.Field{host, namespace}, Run: run,
			Actions: []plugin.Action{
				{Key: "u", Label: "units", Target: "site.units", Bare: true},
				{Key: "a", Label: "add", Target: "site.add"},
			}},
		{ID: "site.units", Summary: "units", Safety: plugin.Read, Inputs: []plugin.Field{host, namespace}, Run: run},
		{ID: "site.add", Summary: "add", Safety: plugin.Write, Flash: true, Run: run, Inputs: []plugin.Field{host, namespace,
			{Name: "unit", Type: plugin.String, Help: "which", Required: true, Positional: true}}},
	}}
	m := pinnedModel(t, config.Config{Profiles: map[string]config.Profile{
		"prod":    {Plugins: map[string]config.Connection{"site": conn(map[string]any{"host": "prod.internal"})}},
		"staging": {Plugins: map[string]config.Connection{"site": conn(map[string]any{"host": "staging.internal"})}},
	}}, config.Dashboard{Tiles: []config.Tile{{ID: "site.status", Profile: "prod", With: map[string]any{"namespace": "shop"}}}}, site)
	switchTo(t, "staging")
	m = tickedOver(t, m)
	m.selected = slices.IndexFunc(m.tiles, func(tl tile) bool { return tl.cap.ID == "site.status" })
	read = nil

	if pressing(t, m, "u"); !slices.Equal(read, []string{"shop at prod.internal"}) {
		t.Errorf("the tile of prod about shop read %q", read)
	}
	form := pressing(t, m, "a")
	if form.mode != modeForm {
		t.Fatalf("a left mode %v", form.mode)
	}
	if got := form.form.values(); got[profileInput] != "prod" || got["namespace"] != "shop" {
		t.Errorf("the form of the tile's key is about %v in %v, want prod and shop", got[profileInput], got["namespace"])
	}
	// And comes back to the tiles with what was done, as on a page, where a screen that
	// held that one line stood in between.
	read = nil
	form = typed(t, pressEnter(t, pressEnter(t, form)), "web-1")
	next, cmd := form.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	done := delivered(t, next.(Model), cmd)
	if done.mode != modeDashboard || !strings.Contains(done.flash, "up") || !slices.Contains(read, "shop at prod.internal") {
		t.Errorf("the form left mode %v saying %q, and ran %q", done.mode, done.flash, read)
	}
}
