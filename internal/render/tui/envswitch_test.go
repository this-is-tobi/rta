package tui

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What a tile that follows the switched-on environment says once the
// environment moved: the numbers are read beside the header's badge, so one
// left over from the previous environment is a wrong answer and not an old one.

// siteRuns is every host site.status ran against, in order.
type siteRuns struct{ hosts []string }

// plugin is site.status, which answers with the host it ran against at a pace no
// test waits out, and site.clock, which takes nothing an environment could state.
func (r *siteRuns) plugin() plugin.Plugin {
	return plugin.Plugin{Name: "site", Summary: "a site", Capabilities: []plugin.Capability{{
		ID: "site.status", Summary: "status", Safety: plugin.Read, Refresh: 10 * time.Minute,
		Inputs: []plugin.Field{{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true}},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			r.hosts = append(r.hosts, req.String("host"))
			return view.Text{Body: req.String("host")}, nil
		},
	}, {
		ID: "site.clock", Summary: "clock", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "noon"}, nil },
	}}}
}

// siteBoard is a dashboard of the two, with nothing switched on and nothing run.
func siteBoard(t *testing.T, runs *siteRuns) Model {
	t.Helper()
	return pinnedModel(t, config.Config{Profiles: map[string]config.Profile{
		"prod":    {Plugins: map[string]config.Connection{"site": conn(map[string]any{"host": "prod.internal"})}},
		"staging": {Plugins: map[string]config.Connection{"site": conn(map[string]any{"host": "staging.internal"})}},
	}}, config.Dashboard{Tiles: []config.Tile{{ID: "site.status"}, {ID: "site.clock"}}}, runs.plugin())
}

// siteModel is that dashboard with prod switched on and its answers delivered.
func siteModel(t *testing.T) Model {
	t.Helper()
	m := siteBoard(t, &siteRuns{})
	switchTo(t, "prod")
	m = tickedOver(t, m)
	if got := siteSays(t, m); got != "prod.internal" {
		t.Fatalf("with prod switched on the tile says %q", got)
	}
	return m
}

func switchTo(t *testing.T, name string) {
	t.Helper()
	if verr := profile.SaveSelection(profile.Selection{Active: name}); verr != nil {
		t.Fatal(verr)
	}
}

func siteSays(t *testing.T, m Model) string {
	t.Helper()
	text, ok := m.tiles[1].view.(view.Text)
	if !ok {
		t.Fatalf("the tile holds %T (%v), want its text", m.tiles[1].view, m.tiles[1].err)
	}
	return text.Body
}

// siteAnswer runs what a tick started and returns site.status's answer, not
// delivered.
func siteAnswer(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	for _, msg := range answers(cmd) {
		if tm, ok := msg.(tileMsg); ok && tm.key == "site.status" {
			return tm
		}
	}
	t.Fatal("the tick did not run site.status")
	return nil
}

// tickHeld is one refresh tick and what it started, not delivered.
func tickHeld(m Model) (Model, tea.Cmd) {
	next, cmd := m.Update(tickMsg{gen: m.tickGen})
	return next.(Model), cmd
}

// tickedOver is one refresh tick with everything it leads to delivered.
func tickedOver(t *testing.T, m Model) Model {
	t.Helper()
	m, cmd := tickHeld(m)
	return delivered(t, m, cmd)
}

func delivered(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	for _, msg := range answers(cmd) {
		next, more := m.Update(msg)
		m = delivered(t, next.(Model), more)
	}
	return m
}

// Binding an environment can take a second, and the tiles that follow it were run
// meanwhile against the plugin's base configuration: a call to another server,
// under the header that already named prod, at every launch and every switch.
func TestATileWaitsForItsEnvironmentToBeBound(t *testing.T) {
	t.Run("at a switch", func(t *testing.T) {
		runs := &siteRuns{}
		m := siteBoard(t, runs)
		switchTo(t, "prod")
		tickedOver(t, m)
		if !slices.Equal(runs.hosts, []string{"prod.internal"}) {
			t.Errorf("switching prod on ran the tile against %v, want prod's host alone", runs.hosts)
		}
	})
	t.Run("at launch", func(t *testing.T) {
		runs := &siteRuns{}
		m := siteBoard(t, runs)
		switchTo(t, "prod")
		m = New(m.reg, m.dash, nil)
		delivered(t, m, tea.Batch(refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor),
			bindCmd(m.reg, m.active, m.boundStamp)))
		if !slices.Equal(runs.hosts, []string{"prod.internal"}) {
			t.Errorf("opening with prod switched on ran the tile against %v, want prod's host alone", runs.hosts)
		}
	})
	t.Run("one the environment says nothing to does not wait", func(t *testing.T) {
		m := siteBoard(t, &siteRuns{})
		switchTo(t, "prod")
		m, _ = tickHeld(m)
		if !m.tiles[1].lastFired.IsZero() || m.tiles[2].lastFired.IsZero() {
			t.Errorf("before the bind landed: site.status run %v, site.clock run %v, want only the clock",
				!m.tiles[1].lastFired.IsZero(), !m.tiles[2].lastFired.IsZero())
		}
	})
}

// An environment that cannot be bound at all is what the tile says, as it is what
// enter on it would answer, and not a reason to ask the base configuration.
func TestATileOfAnEnvironmentThatCannotBeBoundSaysWhy(t *testing.T) {
	for _, tt := range []struct {
		name, code string
		breakIt    func(*testing.T)
	}{
		{"a profile that is gone", "core.profile.unknown", func(t *testing.T) { switchTo(t, "gone") }},
		{"a file that does not parse", "config.invalid", func(t *testing.T) {
			if err := os.WriteFile(os.Getenv("RTA_CONFIG"), []byte("profiles: [not, a, map"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runs := &siteRuns{}
			m := siteBoard(t, runs)
			switchTo(t, "prod")
			m = tickedOver(t, m)
			tt.breakIt(t)
			m = tickedOver(t, m)
			if !slices.Equal(runs.hosts, []string{"prod.internal"}) {
				t.Errorf("the tile ran against %v, want nothing after prod's own run", runs.hosts)
			}
			if err := m.tiles[1].err; err == nil || err.Code != tt.code {
				t.Errorf("the tile's error is %v, want %s", err, tt.code)
			}
			if err := m.tiles[2].err; err != nil {
				t.Errorf("the tile no environment speaks to fails too: %v", err)
			}
		})
	}
}

// Turning the environment off binds nothing, and the landing of a bind was the
// only thing that asked the tiles again: this one went on showing prod for the
// rest of its ten minutes, under a header that no longer named it.
func TestSwitchingTheEnvironmentOffAsksItsTilesAgain(t *testing.T) {
	m := siteModel(t)
	switchTo(t, "")
	m = tickedOver(t, m)
	if m.active != "" {
		t.Fatalf("the fixture still has %q switched on", m.active)
	}
	if got := siteSays(t, m); got != "localhost" {
		t.Errorf("with the environment off the tile says %q, want its base configuration's host", got)
	}
}

// The same tile has the same key in every environment, so the key alone cannot
// tell whose answer this is.
func TestAnAnswerAskedForBeforeTheSwitchIsDropped(t *testing.T) {
	for _, to := range []struct{ name, host string }{{"", "localhost"}, {"staging", "staging.internal"}} {
		t.Run("to "+to.host, func(t *testing.T) {
			m := siteModel(t)
			m.tiles[1].resume()
			m, slow := tickHeld(m)
			late := siteAnswer(t, slow)
			switchTo(t, to.name)
			m = tickedOver(t, m)
			if got := siteSays(t, m); got != to.host {
				t.Fatalf("after the switch the tile says %q, want %q", got, to.host)
			}
			next, _ := m.Update(late)
			if got := siteSays(t, next.(Model)); got != to.host {
				t.Errorf("the previous environment's answer came in late and the tile says %q", got)
			}
		})
	}
}

// Dropping an answer leaves the tile waiting for the run that replaced it, and
// that one is taken in.
func TestADroppedAnswerDoesNotEndTheWaitForTheNextOne(t *testing.T) {
	m := siteModel(t)
	m.tiles[1].resume()
	m, slow := tickHeld(m)
	late := siteAnswer(t, slow)
	switchTo(t, "")
	m, current := tickHeld(m)
	next, _ := m.Update(late)
	m = next.(Model)
	if !m.tiles[1].inFlight {
		t.Error("the late answer ended the wait for the run that is still out")
	}
	m = delivered(t, m, current)
	if got := siteSays(t, m); got != "localhost" {
		t.Errorf("the tile says %q, want the answer of the run after the switch", got)
	}
}
