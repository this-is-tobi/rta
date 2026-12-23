package tui

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Which question a tile asks, and what of a tile outlives the dashboard being resolved
// again: a tile that asks what one asked before is that one, and no other is.

// twoHosts is a dashboard with site.status twice, about the hosts named, in that order.
func twoHosts(hosts ...string) config.Dashboard {
	var dash config.Dashboard
	for _, h := range hosts {
		dash.Tiles = append(dash.Tiles, config.Tile{ID: "site.status", With: map[string]any{"host": h}})
	}
	return dash
}

// tileHolds is what tile i holds, in words: the text it answered, its error's code, or "" for
// one that has nothing yet.
func tileHolds(m Model, i int) string {
	if err := m.tiles[i].err; err != nil {
		return err.Code
	}
	text, _ := m.tiles[i].view.(view.Text)
	return text.Body
}

// editProfile is the config file with one profile changed in place.
func editProfile(t *testing.T, name string, change func(*config.Profile)) {
	t.Helper()
	cfg := savedConfig(t)
	p := cfg.Profiles[name]
	change(&p)
	cfg.Profiles[name] = p
	if err := config.Write(cfg); err != nil {
		t.Fatal(err)
	}
}

func moveHost(host string) func(*config.Profile) {
	return func(p *config.Profile) {
		p.Plugins["site"] = conn(map[string]any{"host": host})
	}
}

// Two tiles of one capability share its key, and carried over by it, whichever came last
// gave both of them its pause, its timing and its answer: the one whose credential was
// fine stopped being run, and the one that was refused was asked again.
func TestTwoTilesOfOneCapabilityKeepTheirOwnStateOverARebuild(t *testing.T) {
	runs := &siteRuns{answer: func(host string) (view.View, error) {
		if host == "shut.internal" {
			return nil, refused()
		}
		return view.Text{Body: host}, nil
	}}
	m := siteBoardOf(t, runs, twoHosts("shut.internal", "open.internal"))
	for range credentialRefusals {
		m.tiles[1].lastFired = time.Time{}
		m = tickedOver(t, m)
	}
	// Asked for and not answered yet, which is the third thing the two do not share.
	m.tiles[2].lastFired = time.Time{}
	m, _ = tickHeld(m)
	before := slices.Clone(m.tiles)

	m.dash.Tiles = append(slices.Clone(m.dash.Tiles), config.Tile{ID: "site.clock"})
	m.rebuildTiles()
	for i, name := range map[int]string{1: "the refused tile", 2: "the other tile"} {
		got, was := m.tiles[i], before[i]
		if got.paused() != was.paused() {
			t.Errorf("%s: paused is %v after the rebuild, and was %v", name, got.paused(), was.paused())
		}
		if !got.lastFired.Equal(was.lastFired) || got.inFlight != was.inFlight {
			t.Errorf("%s: run at %v and waiting %v after the rebuild, and was %v and %v",
				name, got.lastFired, got.inFlight, was.lastFired, was.inFlight)
		}
		if a, b := tileHolds(m, i), tileHolds(Model{tiles: before}, i); a != b {
			t.Errorf("%s says %q after the rebuild, and said %q", name, a, b)
		}
	}
}

// The answers of both were on their way when the tiles changed places, and the place was
// what told them apart.
func TestAnAnswerFindsTheTileThatAskedWhereverItMoved(t *testing.T) {
	hosts := []string{"alpha.internal", "beta.internal", "gamma.internal"}
	for name, move := range map[string]func(*Model){
		"swapped":              func(m *Model) { m.tiles[1], m.tiles[2] = m.tiles[2], m.tiles[1] },
		"one of them hidden":   func(m *Model) { m.tiles = slices.Delete(slices.Clone(m.tiles), 1, 2) },
		"in the file's order":  func(m *Model) { m.dash = twoHosts("gamma.internal", "beta.internal"); m.rebuildTiles() },
		"with one before them": func(m *Model) { m.dash = twoHosts(append([]string{"new.internal"}, hosts...)...); m.rebuildTiles() },
	} {
		t.Run(name, func(t *testing.T) {
			m := siteBoardOf(t, &siteRuns{}, twoHosts(hosts...))
			m, cmd := tickHeld(m)
			move(&m)
			landed := 0
			for _, msg := range answers(cmd) {
				if _, ok := msg.(tileMsg); !ok {
					continue
				}
				next, _ := m.Update(msg)
				m = next.(Model)
			}
			for i, tl := range m.tiles[1:] {
				host, _ := tl.values["host"].(string)
				if got := tileHolds(m, i+1); got == host {
					landed++
				} else if got != "" || host != "new.internal" {
					t.Errorf("the tile about %s says %q", host, got)
				}
			}
			if landed < 2 {
				t.Errorf("%d answers reached the tile that asked", landed)
			}
		})
	}
}

// An entry whose inputs were changed asks about something else, and what it held was the
// answer to what it asked before.
func TestATileWithOtherInputsStartsOver(t *testing.T) {
	m := siteBoardOf(t, &siteRuns{}, twoHosts("old.internal"))
	m = tickedOver(t, m)
	if tileHolds(m, 1) != "old.internal" {
		t.Fatalf("the fixture's tile says %q", tileHolds(m, 1))
	}
	m.dash = twoHosts("new.internal")
	m.rebuildTiles()
	if _, body := headAndBody(m, 60); strings.Contains(body, "old.internal") || !strings.Contains(body, "loading") {
		t.Errorf("the tile about the new host is\n%s", body)
	}
	if m = tickedOver(t, m); tileHolds(m, 1) != "new.internal" {
		t.Errorf("after the next tick the tile says %q, want it run at once", tileHolds(m, 1))
	}
}

// A profile edited in place keeps its name, and so did everything a tile about it knew:
// the old connection's answer stood in full colour under the new one until that had
// answered, was what a failure of the new one was drawn as, and began its trend.
func TestAProfileEditedInPlaceStartsItsTilesOver(t *testing.T) {
	pinned := config.Dashboard{Tiles: []config.Tile{{ID: "site.status", Profile: "prod", Section: "sites"}, {ID: "site.clock"}}}
	for name, tt := range map[string]struct {
		dash config.Dashboard
		on   string
	}{
		"the environment switched on":   {siteTiles, "prod"},
		"a profile a tile is pinned to": {pinned, ""},
		"both":                          {pinned, "prod"},
	} {
		t.Run(name, func(t *testing.T) {
			m, runs := siteOn(t, tt.on, tt.dash, nil, nil)
			if _, body := headAndBody(m, 60); !strings.Contains(body, "prod.internal") {
				t.Fatalf("the fixture's tile is\n%s", body)
			}
			m, late := tickHeldNow(m)
			editProfile(t, "prod", moveHost("moved.internal"))
			m, cmd := tickHeld(m)
			if _, body := headAndBody(m, 60); strings.Contains(body, "prod.internal") || !strings.Contains(body, "loading") {
				t.Errorf("once the edit is seen the tile is\n%s", body)
			}
			if why := asksForAttention(t, m); why != "" {
				t.Errorf("what the connection said before the edit is still counted: %s", why)
			}
			if m.tiles[1].inFlight || !m.tiles[1].lastFired.IsZero() {
				t.Errorf("the edited connection has the run of the one before it: asked at %v, waiting %v",
					m.tiles[1].lastFired, m.tiles[1].inFlight)
			}
			next, _ := m.Update(siteAnswer(t, late))
			m = next.(Model)
			if _, body := headAndBody(m, 60); strings.Contains(body, "prod.internal") {
				t.Errorf("an answer asked for before the edit came in after it and the tile is\n%s", body)
			}

			failing := m
			runs.answer = func(string) (view.View, error) { return nil, timedOut() }
			failing = delivered(t, failing, cmd)
			if head, body := headAndBody(failing, 60); strings.Contains(body, "prod.internal") || strings.Contains(head, "as of") {
				t.Errorf("the edited connection failed and the tile is\n%s\n%s", head, body)
			}
			runs.answer = func(host string) (view.View, error) { return siteHealth(host), nil }
			failing.tiles[1].lastFired = time.Time{}
			failing = tickedOver(t, failing)
			if _, body := headAndBody(failing, 60); !strings.Contains(body, "moved.internal") {
				t.Errorf("the edited connection answered and the tile is\n%s", body)
			}
			if got := len(rawOf(failing).trend["disk"]); got != 1 {
				t.Errorf("the edited connection's first answer is reading %d of its trend", got)
			}
		})
	}
}

// tickHeldNow is one refresh tick with the first tile due, whatever its pace.
func tickHeldNow(m Model) (Model, tea.Cmd) {
	m.tiles[1].lastFired = time.Time{}
	return tickHeld(m)
}

// The same question asked again is not answered by what the first asking brings: a
// credential that was changed in the store leaves the connection as it is stated.
func TestAnAnswerFromBeforeTheCredentialChangedIsDropped(t *testing.T) {
	m, runs := siteOn(t, "prod", siteTiles, nil)
	runs.answer = func(string) (view.View, error) { return nil, refused() }
	m, cmd := tickHeldNow(m)
	late := siteAnswer(t, cmd)
	next, _ := m.Update(boundMsg{name: "prod", stamp: m.boundStamp, bound: map[string]envBind{
		"site.status": {values: map[string]any{"host": "rotated"}, conn: conn(map[string]any{"host": "prod.internal"})},
	}})
	next, _ = next.(Model).Update(late)
	if err := next.(Model).tiles[1].err; err != nil {
		t.Errorf("the tile took the refusal of the credential it had before: %v", err)
	}
}

// An edit that moves no connection of a tile is nothing to it.
func TestAnEditThatMovesNoConnectionLeavesTheTileAsItWas(t *testing.T) {
	for name, change := range map[string]func(*config.Profile){
		"another plugin's connection": func(p *config.Profile) { p.Plugins["db"] = conn(map[string]any{"host": "db.internal"}) },
		"how long a switch lasts":     func(p *config.Profile) { p.TTL = "2h" },
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := siteOn(t, "prod", siteTiles, nil, nil)
			before := drawn(m, 60)
			editProfile(t, "prod", change)
			m, cmd := tickHeld(m)
			if got := drawn(m, 60); got != before {
				t.Errorf("once the edit is seen the tile is\n%s\nwant it as it was\n%s", got, before)
			}
			m = delivered(t, m, cmd)
			if got := len(rawOf(m).trend["disk"]); got != 3 {
				t.Errorf("the tile's trend holds %d readings, want its two and the new one", got)
			}
		})
	}
}

// Away and back, the profile has the name the answer was given under and is another
// connection by then.
func TestAnAnswerIsNotTakenForTheOneOfAProfileEditedMeanwhile(t *testing.T) {
	m, _ := siteOn(t, "prod", siteTiles, nil)
	switchTo(t, "staging")
	m, _ = tickHeld(m)
	editProfile(t, "prod", moveHost("moved.internal"))
	switchTo(t, "prod")
	m, _ = tickHeld(m)
	if _, body := headAndBody(m, 60); strings.Contains(body, "prod.internal") {
		t.Errorf("back in the edited prod the tile is\n%s", body)
	}
}

// A tile whose runs fail has its last good answer and nothing else to go by, and an edit
// of the profile's window or a file caught in the middle of one is no reason to take it
// away: the connection it is about is the one it was.
func TestAKeptAnswerStandsForAsLongAsItsConnectionDoes(t *testing.T) {
	boards := map[string]struct {
		dash config.Dashboard
		on   string
	}{
		"following the environment":              {siteTiles, "prod"},
		"in one that says nothing of its plugin": {siteTiles, "elsewhere"},
		"pinned to a profile":                    {config.Dashboard{Tiles: []config.Tile{{ID: "site.status", Profile: "prod"}}}, ""},
		"pinned to the one that is on":           {config.Dashboard{Tiles: []config.Tile{{ID: "site.status", Profile: "prod"}}}, "prod"},
	}
	edits := map[string]func(*testing.T){
		"how long a switch lasts": func(t *testing.T) {
			for _, name := range []string{"prod", "elsewhere"} {
				editProfile(t, name, func(p *config.Profile) { p.TTL = "2h" })
			}
		},
		"a file that does not read": breakConfig,
	}
	for board, b := range boards {
		for edit, change := range edits {
			t.Run(board+", "+edit, func(t *testing.T) {
				m, runs := siteOn(t, b.on, b.dash, nil, timedOut())
				runs.answer = func(string) (view.View, error) { return nil, timedOut() }
				head, body := headAndBody(m, 60)
				if !strings.Contains(head, "· refresh failed") {
					t.Fatalf("the fixture's tile is not drawn from a kept answer: %s", head)
				}
				as := func(when string) {
					t.Helper()
					if h, b := headAndBody(m, 60); h != head || b != body {
						t.Errorf("%s the tile is\n%s\n%s\nwant it as it was\n%s\n%s", when, h, b, head, body)
					}
				}
				before := savedConfig(t)
				change(t)
				m, cmd := tickHeld(m)
				as("once the edit is seen")
				m = delivered(t, m, cmd)
				as("once it was asked again")
				if err := config.Write(before); err != nil {
					t.Fatal(err)
				}
				m, cmd = tickHeld(m)
				as("once the file reads as it did")
				m = delivered(t, m, cmd)
				as("once that was asked")
			})
		}
	}
}

// A file caught in the middle of an edit says nothing of any connection, which is not the
// same as having moved one, nor as the environment having no connections to show.
func TestAFileThatDoesNotReadLeavesTheTilesThatAreThere(t *testing.T) {
	m := pinnedModel(t, twoInstanceConfig(), config.Dashboard{Tiles: []config.Tile{{ID: "db.status"}}})
	switchTo(t, "prod")
	m = tickedOver(t, m)
	good, want := savedConfig(t), []string{"db.status@prod", "db.status@prod/analytics"}
	for _, now := range []struct {
		state string
		edit  func()
	}{
		{"reads", func() {}},
		{"does not read", func() { breakConfig(t) }},
		{"reads again", func() {
			if err := config.Write(good); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		now.edit()
		m = tickedOver(t, m)
		if got := tileKeys(m.tiles); !slices.Equal(got, want) {
			t.Fatalf("the file %s and the tiles are %v, want %v", now.state, got, want)
		}
		for i := range want {
			if v, _ := m.asReturned(i + 1).current().view.(view.Text); v.Body != "ok" {
				t.Errorf("the file %s and %s is drawn from %+v (%v)", now.state, want[i], v, m.tiles[i+1].err)
			}
		}
	}
}

// The plugin's own section states where a tile goes as much as a profile does, and what
// the tile held was about where that was: it was run on at its pace, for minutes on the
// address before the edit, and a failure of the new one was drawn as the old one's answer.
func TestAnEditOfThePluginsOwnSectionStartsItsTilesOver(t *testing.T) {
	m, runs := siteOn(t, "", siteTiles, nil)
	m, held := tickHeldNow(m)
	late := siteAnswer(t, held)
	runs.answer = func(string) (view.View, error) { return nil, timedOut() }

	m = savesSection(t, m, runs.plugin(), "host", "moved.internal")
	if _, body := headAndBody(m, 60); !strings.Contains(body, "loading") {
		t.Errorf("once the section is saved the tile is\n%s", body)
	}
	next, _ := m.Update(late)
	m = next.(Model)
	next, cmd := m.Update(pressFor("esc")) // back to the dashboard
	m = delivered(t, next.(Model), cmd)
	if got := runs.hosts[len(runs.hosts)-1]; got != "moved.internal" {
		t.Errorf("back on the dashboard the tile ran against %s", got)
	}
	if head, body := headAndBody(m, 60); strings.Contains(head, "as of") || !strings.Contains(body, "db.conn.timeout") {
		t.Errorf("the new address failed and the tile is\n%s\n%s", head, body)
	}

	runs.answer = func(host string) (view.View, error) { return siteHealth(host), nil }
	m.tiles[1].lastFired = time.Time{}
	m = tickedOver(t, m)
	before, asked := drawn(m, 60), len(runs.hosts)
	m = savesSection(t, m, runs.plugin(), "host", "moved.internal")
	m = savesSection(t, m, dbPlugin(), "host", "db.internal")
	next, cmd = m.Update(pressFor("esc"))
	m = delivered(t, next.(Model), cmd)
	if got := drawn(m, 60); got != before || len(runs.hosts) != asked {
		t.Errorf("saved as it was, and another plugin's changed, and the tile is, after %d more runs,\n%s\nwant\n%s", len(runs.hosts)-asked, got, before)
	}
}

// savesSection is the plugin's own section edited in its form, in the plugins pane.
func savesSection(t *testing.T, m Model, p plugin.Plugin, key, value string) Model {
	t.Helper()
	next, _ := m.startConfigForm(pluginRow{plugin: p})
	m = next.(Model)
	*m.form.bindings[key] = value
	next, _ = m.saveConfigForm()
	if m = next.(Model); m.mode != modePlugins || !strings.Contains(m.flash, "saved") {
		t.Fatalf("mode %v after the save, saying %q", m.mode, m.flash)
	}
	return m
}

// A tile that waits out its first pace has not been run in any environment, and a switch
// is no reason to run every slow tile at once.
func TestATileLeftForItsFirstPaceIsStillLeftInAnotherEnvironment(t *testing.T) {
	m := siteBoardOf(t, &siteRuns{}, siteTiles)
	m.tiles[1].notBefore = time.Now().Add(time.Hour)
	switchTo(t, "prod")
	m = tickedOver(t, m)
	if !m.tiles[1].deferred(time.Now()) || m.tiles[1].answered() {
		t.Errorf("after the switch the tile says %q, want it still left unrun", tileHolds(m, 1))
	}
}

// The same entry twice is two tiles, and each of them has its own run and its own answer.
func TestTheSameTileTwiceIsTwoTiles(t *testing.T) {
	m := siteBoardOf(t, &siteRuns{}, twoHosts("same.internal", "same.internal"))
	m = tickedOver(t, m)
	for i := 1; i <= 2; i++ {
		if got := tileHolds(m, i); got != "same.internal" || m.tiles[i].inFlight {
			t.Errorf("tile %d says %q, waiting %v", i, got, m.tiles[i].inFlight)
		}
	}
}

// breakConfig leaves the config file as text that is no configuration.
func breakConfig(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(os.Getenv("RTA_CONFIG"), []byte("profiles: [not, a, map"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Held against the stamp a grant is, so that what counts as the connection having moved
// is one rule and not two.
func TestTheConnectionATileAsksIsTheOneAGrantWouldName(t *testing.T) {
	m, _ := siteOn(t, "prod", siteTiles, nil)
	want := profile.ConnStampFor(savedConfig(t), "prod", plugin.Namespace("site.status"))
	if want == "" || m.tiles[1].asks.of.conn != want {
		t.Errorf("the tile asks connection %q, want %q", m.tiles[1].asks.of.conn, want)
	}
	if clock := m.tiles[2].asks.of; clock != (subject{}) {
		t.Errorf("a tile no profile speaks of asks %+v", clock)
	}
}
