package tui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// refusedDash is a dashboard over the app plugin as this rta reads part of it:
// app.status runs, and app.wipe, which the configuration states a tile of too, is
// refused.
func refusedDash(t *testing.T, wipe config.Tile) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	reg := registry.New()
	if err := reg.RegisterFrom(statusPlugin("app", "ok"), registry.Origin{}, registry.Refused{
		Capability: plugin.Capability{ID: "app.wipe", Summary: "wipe it", Safety: plugin.Destructive},
		Unknown:    []string{`the restriction "two_person"`}}); err != nil {
		t.Fatal(err)
	}
	wipe.ID = "app.wipe"
	return filled(t, New(reg, config.Dashboard{Tiles: []config.Tile{{ID: "app.status"}, wipe}}, nil), 80, 24)
}

// The tile somebody stated is on the screen with the reason it has no answer. Left
// out, the dashboard was one tile short from the day of the upgrade, and the only
// word for it was in rta doctor.
func TestATileOfARefusedCapabilityIsDrawnWithItsRefusal(t *testing.T) {
	m := refusedDash(t, config.Tile{})
	frame := ansi.Strip(m.dashboardView())
	for _, want := range []string{"app.status", "app.wipe", "two_person", "upgrade rta"} {
		if !strings.Contains(frame, want) {
			t.Errorf("the dashboard does not say %q:\n%s", want, frame)
		}
	}
	// The line over the tiles names it once.
	line := strings.SplitN(frame, "\n", 3)[1]
	if !strings.Contains(line, "app.wipe") || strings.Count(line, "app.wipe") != 1 || !strings.Contains(line, "refused") {
		t.Errorf("the line over the tiles reads %q, want app.wipe named once and refused", line)
	}
	// It stays the same however long the screen is open: nothing runs for it.
	at := slices.IndexFunc(m.tiles, func(t tile) bool { return t.cap.ID == "app.wipe" })
	if at < 0 {
		t.Fatalf("the tiles are %s", tileKeys(m.tiles))
	}
	if m.tiles[at].cap.Run != nil || m.tiles[at].due(time.Now().Add(24*time.Hour)) {
		t.Error("the tile of a refused capability is due to run")
	}
	m.rebuildTiles()
	if after := ansi.Strip(m.dashboardView()); after != frame {
		t.Errorf("once the tiles are read again the dashboard is:\n%s", after)
	}

	// enter says the whole of it on the line under the tiles, and runs nothing.
	m.selected = at
	if keys := ansi.Strip(m.dashFooter()); !strings.Contains(keys, "enter why") || strings.Contains(keys, "enter details") {
		t.Errorf("on the tile the bar reads %q", keys)
	}
	next, cmd := m.openTile(at)
	opened := next.(Model)
	if cmd != nil || opened.mode != modeDashboard || opened.flashBad == "" ||
		!strings.Contains(opened.flash, `app.wipe is refused: it declares the restriction "two_person"`) || !strings.Contains(opened.flash, "upgrade rta") {
		t.Errorf("enter on it opened mode %v with the line %q", opened.mode, opened.flash)
	}
	// What to do comes before what the edge of an 80 column screen cuts.
	if line := ansi.Strip(opened.dashFooter()); !strings.Contains(line, "upgrade rta: app.wipe is refused") {
		t.Errorf("the line reads %q", line)
	}
}

// Pinned to a profile, it is one panel however many connections that profile has, and
// no reason to bind the profile: that would open the store for a tile that reads
// nothing.
func TestAPinnedTileOfARefusedCapabilityBindsNothing(t *testing.T) {
	m := refusedDash(t, config.Tile{Profile: "prod"})
	if len(m.pins) != 0 {
		t.Errorf("the pins are %v", m.pins)
	}
	two := func(string, string) []string { return []string{"prod", "prod/analytics"} }
	placed := Layout(m.reg, config.Dashboard{Tiles: []config.Tile{{ID: "app.wipe", Profile: "prod"}, {ID: "app.status", Profile: "prod"}}}, two)
	if len(placed) != 3 || placed[0].ID != "app.wipe" || placed[0].Profile != "prod" || placed[0].Refused == nil ||
		placed[1].Refused != nil {
		t.Errorf("the layout is %+v", placed)
	}
}

// What is no capability of anything is still left out: a typo, or a plugin that is no
// longer there, which doctor names.
func TestATileOfNoCapabilityIsStillLeftOut(t *testing.T) {
	m := refusedDash(t, config.Tile{})
	if placed := Layout(m.reg, config.Dashboard{Tiles: []config.Tile{{ID: "app.wpe"}, {ID: "app.status"}}}, nil); len(placed) != 1 {
		t.Errorf("the layout is %+v", placed)
	}
}
