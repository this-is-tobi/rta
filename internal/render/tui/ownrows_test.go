package tui

import (
	"context"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A row can open its own capability: a folder's row lists the folder, and a
// line of the agent record shows the call. The list and the page then share an
// id, and the page still opens over the list: esc goes back to it as it was
// left, one level at a time.

var folders = map[string][]string{
	"":      {"etc", "srv", "usr"},
	"srv":   {"srv/a", "srv/b"},
	"srv/b": {"srv/b/x"},
}

func folderRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{
		Name: "demo", Summary: "folders",
		Capabilities: []plugin.Capability{{
			ID: "demo.ls", Summary: "a folder", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{
				{Name: "path", Type: plugin.String, Positional: true, Help: "p"},
				{Name: "scope", Type: plugin.String, Config: "scope", Help: "s"},
			},
			Actions: []plugin.Action{
				{Key: "enter", Label: "open", Target: "demo.ls", Source: plugin.ActionRow, Bare: true},
				{Key: "H", Label: "home", Target: "demo.ls", Bare: true},
			},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				t := view.Table{Columns: []view.Column{{Name: "Path", Role: view.RoleID}, {Name: "Scope"}}}
				for _, p := range folders[req.String("path")] {
					t.Rows = append(t.Rows, []string{p, p})
				}
				t.Total = len(t.Rows)
				return t, nil
			},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// runLanded is m with the run under way answered by its own capability.
func runLanded(t *testing.T, m Model) Model {
	t.Helper()
	if m.mode != modeRunning {
		t.Fatalf("nothing is running: mode %v, %s", m.mode, m.current.ID)
	}
	v, err := m.current.Run(context.Background(), plugin.NewRequest(m.lastValues, false, false).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	next, _ := m.Update(resultMsg{cap: m.current, view: v, seq: m.runSeq})
	return next.(Model)
}

func foldersOn(t *testing.T, values map[string]any) Model {
	t.Helper()
	m := New(folderRegistry(t), config.Dashboard{}, nil)
	sized, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	sm := sized.(Model)
	sm.current, sm.lastValues = mustCap(t, sm.reg, "demo.ls"), values
	sm.startRun(sm.current, values, false)
	return runLanded(t, sm)
}

func pathOn(m Model) string { s, _ := m.lastValues["path"].(string); return s }

func TestEscFromARowOfTheSameCapabilityGoesBackToItsList(t *testing.T) {
	m := pressAll(t, foldersOn(t, nil), keyDown)
	standsOn(t, m, "", 0, "srv")

	in := runLanded(t, press(t, m, "enter"))
	if pathOn(in) != "srv" {
		t.Fatalf("enter opened %q, want srv", pathOn(in))
	}
	standsOn(t, in, "", 0, "srv/a")

	deeper := runLanded(t, press(t, press(t, in, "down"), "enter"))
	if pathOn(deeper) != "srv/b" {
		t.Fatalf("enter opened %q, want srv/b", pathOn(deeper))
	}

	up := runLanded(t, press(t, deeper, "esc"))
	if pathOn(up) != "srv" {
		t.Fatalf("esc went to %q, want srv", pathOn(up))
	}
	standsOn(t, up, "", 0, "srv/b")

	top := runLanded(t, press(t, up, "esc"))
	if pathOn(top) != "" {
		t.Fatalf("esc went to %q, want the first list", pathOn(top))
	}
	standsOn(t, top, "", 0, "srv")

	if out := press(t, top, "esc"); out.mode != modeDashboard {
		t.Errorf("esc from the first list left the screen on %v, want the dashboard", out.mode)
	}
}

// Only opening a row goes a level down: the page read again is the same page,
// with its cursor where it was, and one esc leaves it.
func TestReadingAPageOfTheSameCapabilityAgainStaysOnIt(t *testing.T) {
	m := runLanded(t, press(t, pressAll(t, foldersOn(t, nil), keyDown), "enter"))
	m = pressAll(t, m, keyDown)
	for range 2 {
		m = runLanded(t, press(t, m, "r"))
		if pathOn(m) != "srv" {
			t.Fatalf("r left the page for %q", pathOn(m))
		}
		standsOn(t, m, "", 0, "srv/b")
	}
	back := runLanded(t, press(t, m, "esc"))
	if pathOn(back) != "" {
		t.Fatalf("esc after r went to %q, want the list", pathOn(back))
	}
	standsOn(t, back, "", 0, "srv")
}

// Nor does a key that acts on no row: it changes what the page on screen asks.
func TestAKeyThatOpensNoRowStaysOnItsLevel(t *testing.T) {
	m := runLanded(t, press(t, pressAll(t, foldersOn(t, nil), keyDown), "enter"))
	home := runLanded(t, press(t, m, "H"))
	if pathOn(home) != "" {
		t.Fatalf("H opened %q, want the first folder", pathOn(home))
	}
	back := runLanded(t, press(t, home, "esc"))
	if out := press(t, back, "esc"); out.mode != modeDashboard {
		t.Errorf("H went a level down: a second esc left the screen on %v, want the dashboard", out.mode)
	}
}

// A page that never came leaves the list where it was, and nothing under way
// to take the next answer for it.
func TestCancellingARowOfTheSameCapabilityKeepsItsList(t *testing.T) {
	m := pressAll(t, foldersOn(t, nil), keyDown)
	back := runLanded(t, press(t, press(t, m, "enter"), "esc"))
	if pathOn(back) != "" {
		t.Fatalf("a cancelled run went to %q, want the list", pathOn(back))
	}
	standsOn(t, back, "", 0, "srv")
	if out := press(t, back, "esc"); out.mode != modeDashboard {
		t.Errorf("the list came back a level down: esc left the screen on %v, want the dashboard", out.mode)
	}
}

// Nor does one refused before it ran, which a row outside the fence of the
// environment its list was read from is: esc from what it says goes back to the
// list, and r asks for that page again and not for the list.
func TestARowOfTheSameCapabilityRefusedBeforeItRanGoesBackToItsList(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	if err := config.Write(config.Config{Profiles: map[string]config.Profile{
		"box": {Plugins: map[string]config.Connection{"demo": {Only: map[string]any{"scope": []any{"srv"}}}}},
	}}); err != nil {
		t.Fatal(err)
	}
	m := pressAll(t, foldersOn(t, map[string]any{profileInput: "box", "path": "srv", "scope": "srv"}), keyDown)
	standsOn(t, m, "", 0, "srv/b")

	refused := press(t, m, "enter")
	if refused.mode != modeResult || refused.result.err == nil || refused.result.err.Code != "core.profile.fenced" {
		t.Fatalf("a folder outside the fence was not refused before it ran: mode %v, %+v", refused.mode, refused.result.err)
	}
	if again := press(t, refused, "r"); pathOn(again) != "srv/b" {
		t.Errorf("r on the refusal asked for %q, want srv/b", pathOn(again))
	}
	back := runLanded(t, press(t, refused, "esc"))
	if pathOn(back) != "srv" {
		t.Fatalf("esc from the refusal went to %q, want the list", pathOn(back))
	}
	standsOn(t, back, "", 0, "srv/b")
	if out := press(t, back, "esc"); out.mode != modeDashboard {
		t.Errorf("the list came back a level down: esc left the screen on %v, want the dashboard", out.mode)
	}
}
