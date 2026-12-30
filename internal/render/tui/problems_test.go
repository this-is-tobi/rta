package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// nextOf is the capability of the tile `!` goes to, by a press that may start nothing
// and has to leave the selection in sight.
func nextOf(t *testing.T, m *Model) string {
	t.Helper()
	next, cmd := m.Update(pressFor("!"))
	got := next.(Model)
	if cmd != nil || got.mode != modeDashboard || got.tickGen != m.tickGen {
		t.Errorf("! started something, or left the dashboard: mode %v", got.mode)
	}
	if got.selected < 1 || !selectionIsWhole(got) {
		t.Fatalf("! selected tile %d, which is not in sight", got.selected)
	}
	*m = got
	return got.tiles[got.selected].cap.ID
}

// `!` goes through the tiles that have something on the strip, in its order and round
// at the end, one stop each however much a tile has to say, from wherever the selection
// is. It runs none of them: not one whose credential was refused, which any other way
// of asking would ask again.
func TestTheProblemKeyStepsThroughTheTilesInTheStripsOrder(t *testing.T) {
	tiles := troubled()
	tiles[4].err = refused()
	tiles[5].section = "later"
	folded := map[string]config.DashboardSection{"later": {Collapsed: true}}
	m := board(t, 80, 24, folded, tiles...)
	for i := range m.tiles {
		if m.tiles[i].cap.ID == "pg.overview" {
			m.tiles[i].refused = credentialRefusals
		}
	}
	round := []string{"relay.deploy.list", "pg.overview", "sys.overview", "agent.overview", "note.list"}
	for name, start := range map[string]func(Model) Model{
		"the search line":           func(m Model) Model { m.selected = 0; return m },
		"a tile that says nothing":  func(m Model) Model { m.selected = 3; return m },
		"the header of the section": func(m Model) Model { m.selectStop(stop{header: "later"}); return m },
	} {
		at := start(m)
		for i := range 2 * len(round) {
			if got, want := nextOf(t, &at), round[i%len(round)]; got != want {
				t.Fatalf("from %s, press %d went to %s, want %s", name, i+1, got, want)
			}
		}
		if at.collapsed("later") || !m.collapsed("later") {
			t.Errorf("from %s: the section of a tile `!` went to is folded, or the one before the press is not", name)
		}
	}
	// While a call waits its tile comes first, as it does on the strip, and once.
	at := learn(t, m, oneCall())
	at.selected = 0
	for i, want := range []string{"agent.overview", "relay.deploy.list", "pg.overview", "sys.overview", "note.list", "agent.overview"} {
		if got := nextOf(t, &at); got != want {
			t.Fatalf("with a call waiting, press %d went to %s, want %s", i+1, got, want)
		}
	}
}

// Where there is nowhere to go the key says so and moves nothing, and it is taught
// only where it goes somewhere.
func TestTheProblemKeySaysWhenThereIsNowhereToGo(t *testing.T) {
	system, network, loading := troubled()[0], troubled()[2], boardTile{id: "grant.list", title: "Grants"}
	for name, tc := range map[string]struct {
		tiles    []boardTile
		calls    []waitingCall
		says     string
		guide    bool
		offered  bool
		selected int
	}{
		"nothing is wrong":            {tiles: []boardTile{network}, says: "nothing needs attention · 1 tile", selected: 1},
		"a tile has not answered":     {tiles: []boardTile{network, loading}, says: "1 of 2 tiles still loading", selected: 1},
		"the one tile is selected":    {tiles: []boardTile{system, network}, says: "nothing else needs attention — enter opens this tile", guide: true, offered: true, selected: 1},
		"a call waits, and no tile":   {tiles: []boardTile{network}, calls: oneCall(), says: "w opens the waiting calls", guide: true, offered: true, selected: 1},
		"a call waits, and it is not": {tiles: []boardTile{system}, calls: oneCall(), says: "w opens the waiting calls", guide: true, offered: true, selected: 1},
	} {
		m := learn(t, board(t, 80, 24, nil, tc.tiles...), tc.calls)
		m.selected = tc.selected
		next, cmd := m.Update(pressFor("!"))
		got := next.(Model)
		mark := got.flashBad
		if tc.guide {
			mark = got.flashGuide
		}
		if cmd != nil || got.selected != tc.selected || got.flash != tc.says || got.flash != mark {
			t.Errorf("%s: ! says %q on tile %d, want %q with its mark and tile %d", name, got.flash, got.selected, tc.says, tc.selected)
		}
		offered := slices.ContainsFunc(m.footerItems(modeDashboard), func(it hintItem) bool { return it.display == "!" })
		if offered != tc.offered {
			t.Errorf("%s: ! is offered: %v, want %v", name, offered, tc.offered)
		}
		if strings.Contains(stripOf(t, m), "next") {
			t.Errorf("%s: the strip teaches a key that goes nowhere: %q", name, stripSays(t, m))
		}
	}
}

// The strip teaches the key at its end, and only in cells nothing else wants: the line
// with it is the line without it, at every width and with every call.
func TestTheStripTeachesTheProblemKeyWhereThatCostsNothing(t *testing.T) {
	hint := theme.Key.Render("!") + theme.Subtle.Render(" next")
	taught := 0
	made := board(t, 80, 40, nil, troubled()...)
	for width := 20; width <= 260; width++ {
		m := sizedModel(t, made, width, 40)
		m.selected = 3
		for _, calls := range [][]waitingCall{nil, oneCall(), append(oneCall(), oneCall()...)} {
			m := learn(t, m, calls)
			with, without := m.strip(), m.stripWords()
			if !strings.HasPrefix(with.line, without.line) {
				t.Fatalf("%d columns, %d calls: the hint changed the line:\n\t%q\n\t%q", width, len(calls), plain(with.line), plain(without.line))
			}
			room := width-without.cells >= len("  ! next")
			if has := strings.HasSuffix(with.line, hint); has != room {
				t.Fatalf("%d columns, %d calls, %d cells used: the hint is there: %v", width, len(calls), without.cells, has)
			}
			if room {
				taught++
				if with.cells != width || ansi.StringWidth(with.line) != width {
					t.Fatalf("%d columns: the hint ends at %d", width, with.cells)
				}
			}
		}
	}
	if taught == 0 {
		t.Error("no width has room for the hint")
	}
	// Not where the key is a letter, or belongs to something over the dashboard.
	m := board(t, 200, 40, nil, troubled()[2], troubled()[3])
	for name, over := range map[string]Model{
		"searching": press(t, m, "/"), "the command list": press(t, m, "ctrl+k"), "a question": m.openDialog(lockStoreDialog(time.Hour)),
	} {
		if strings.Contains(plain(stripOf(t, over)), "! next") {
			t.Errorf("%s: the strip teaches a key that does not do it there: %q", name, plain(stripOf(t, over)))
		}
	}
	if got := clicked(t, m, "! next"); got.tiles[got.selected].cap.ID != "relay.deploy.list" {
		t.Errorf("a click on the hint selected tile %d", got.selected)
	}
}

// The dashboard answers `!` itself wherever it is pressed, so a tile's own action on it
// is offered nowhere on the dashboard, with nothing wrong either, when `!` is not
// offered as the dashboard's.
func TestATilesActionOnTheProblemKeyIsNotOffered(t *testing.T) {
	for name, tiles := range map[string][]boardTile{"something is wrong": {troubled()[0]}, "nothing is": {troubled()[2]}} {
		m := board(t, 120, 40, nil, tiles...)
		m.selected = 1
		m.tiles[1].actions = []capAction{{key: "!", label: "shout", cap: plugin.Capability{ID: "net.shout"}}}
		for _, it := range m.footerItems(modeDashboard) {
			if it.label == "shout" {
				t.Errorf("%s: the tile's action is offered on a key the dashboard answers", name)
			}
		}
		if next, cmd := m.Update(pressFor("!")); cmd != nil || next.(Model).mode != modeDashboard {
			t.Errorf("%s: ! ran the tile's action", name)
		}
	}
}

// Two tiles of one capability that ask about two things are told apart in the list too.
func TestAnEntryForATileSaysWhatTheTileAsksAbout(t *testing.T) {
	m := board(t, 80, 24, nil, troubled()[:2]...)
	for i := range m.tiles {
		if m.tiles[i].cap.ID == "sys.overview" {
			m.tiles[i].cap.Inputs = []plugin.Field{{Name: "repo", Type: plugin.String}}
			m.tiles[i].values = map[string]any{"repo": "acme/billing"}
		}
	}
	entries := m.attentionCommands()
	if len(entries) != 2 || entries[0].detail != "go to sys.overview repo acme/billing" || entries[1].detail != "go to agent.overview" {
		t.Errorf("the entries are %q and %q", entries[0].detail, entries[len(entries)-1].detail)
	}
}

// What is on the strip is in the command list on the dashboard, one entry each, after
// the answer to a waiting call and before what the selected tile does, and enter on one
// selects the tile and runs nothing.
func TestEverythingOnTheStripIsAnEntryOfTheCommandList(t *testing.T) {
	m := learn(t, board(t, 80, 24, nil, troubled()...), oneCall())
	m.selected = 6
	m.tiles[6].actions = []capAction{{key: "a", label: "add", cap: plugin.Capability{ID: "note.add"}}}
	open := press(t, m, "ctrl+k")
	want := []struct{ label, detail, tile string }{
		{"relay.deploy.list: 2 failed, 3 pending", "go to relay.deploy.list", "relay.deploy.list"},
		{"pg staging: db.example:5432 did not…", "go to pg.overview staging", "pg.overview"},
		{"System: memory pressure", "go to sys.overview", "sys.overview"},
		{"Agents: needs grant 4 refused", "go to agent.overview", "agent.overview"},
		{"Notes: Rotate the… soon Dec 24", "go to note.list", "note.list"},
	}
	entries := open.commands.entries
	if entries[0].place != placeAnswer || entries[len(want)+1].place != placeSelection {
		t.Errorf("the entries stand between %q and %q", entries[0].label, entries[len(want)+1].label)
	}
	for i, w := range want {
		c := entries[i+1]
		if c.label != w.label || c.detail != w.detail || c.key != "" {
			t.Errorf("entry %d is %q, %q on %q, want %q, %q and no key", i+1, c.label, c.detail, c.key, w.label, w.detail)
			continue
		}
		next, cmd := highlight(t, open, i+1).Update(pressFor("enter"))
		got := next.(Model)
		if cmd != nil || got.commands != nil || got.mode != modeDashboard || got.selected < 1 || got.tiles[got.selected].cap.ID != w.tile || !selectionIsWhole(got) {
			t.Errorf("%q selected tile %d", c.label, got.selected)
		}
	}
	// Found by what it says, whole, and by what the plugin calls itself.
	for query, tile := range map[string]string{"memory": "sys.overview", "answer in 5s": "pg.overview", "postgres": "pg.overview"} {
		got := press(t, typed(t, open, query), "enter")
		if got.selected < 1 || got.tiles[got.selected].cap.ID != tile {
			t.Errorf("typing %q and enter selected tile %d, want %s", query, got.selected, tile)
		}
	}
	// A tile that went while the list was open is not somebody else's to select.
	m.selected = 1
	gone := press(t, m, "ctrl+k")
	gone = highlight(t, gone, entryNamed(t, gone, want[4].label, sourceTile))
	gone.tiles = slices.Clone(gone.tiles)[:6]
	if got := press(t, gone, "enter"); got.selected != 1 || got.flash != got.flashBad || !strings.Contains(got.flash, "no longer on the dashboard") {
		t.Errorf("an entry of a tile that is gone selected tile %d and said %q", got.selected, got.flash)
	}
	// Off the dashboard there is no strip and no tile to select.
	pane := press(t, press(t, m, "p"), "ctrl+k")
	for _, c := range pane.commands.entries {
		if c.place == placeAttention {
			t.Errorf("the plugins pane offers %q", c.label)
		}
	}
}

// An entry of an answer that is no longer current says that it is not.
func TestAnEntryOfAnOldAnswerSaysItIsOld(t *testing.T) {
	m := board(t, 80, 40, nil, troubled()[0])
	for k, r := range m.tileRaw {
		r.at = r.at.Add(-24 * time.Hour)
		m.tileRaw[k] = r
	}
	if c := m.attentionCommands(); len(c) != 1 || c[0].detail != "go to sys.overview, no longer current" {
		t.Errorf("the entries are %+v", c)
	}
}

// What the strip has no room for is in the command list, and a click on its count opens
// that, with nothing selected and nothing run.
func TestAClickOnTheCountOpensTheCommandList(t *testing.T) {
	m := board(t, 80, 24, nil, troubled()...)
	m.selected = 3
	for name, m := range map[string]Model{"at rest": m, "searching": typed(t, press(t, m, "/"), "disk")} {
		next, cmd := m.Update(at(t, m, "+4 more"))
		got := next.(Model)
		if cmd != nil || got.commands == nil || got.commands.query != "" || got.selected != m.selected || got.mode != modeDashboard {
			t.Fatalf("%s: a click on the count opened %+v, tile %d", name, got.commands, got.selected)
		}
		if first := got.commands.entries[0]; first.place != placeAttention {
			t.Errorf("%s: the list opens on %q", name, first.label)
		}
	}
}

// The docs name the key where the others are, which the test of the table asks for only
// while something is wrong on the machine it is run on.
func TestTheDocsNameTheProblemKey(t *testing.T) {
	if !documentedKeys(t, "## The landing dashboard")["!"] {
		t.Error("the docs' table of the dashboard's keys does not list !")
	}
	ok := pairsOf("status", "ok")
	next, _ := board(t, 80, 24, nil, troubled()[0]).Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m := next.(Model)
	if !slices.ContainsFunc(m.footerItems(modeDashboard), func(it hintItem) bool { return it.display == "!" }) {
		t.Error("! is not among the keys of a dashboard with something wrong")
	}
	next, _ = m.Update(tileMsg{asks: m.tiles[1].asks, v: view.View(ok)})
	if slices.ContainsFunc(next.(Model).footerItems(modeDashboard), func(it hintItem) bool { return it.display == "!" }) {
		t.Error("! is still offered once nothing is wrong")
	}
}
