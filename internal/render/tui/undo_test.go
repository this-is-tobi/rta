package tui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/config"
)

// ctrl+z on the dashboard: what the last key that wrote the arrangement did is
// taken back, on the screen and in the file.

// arrangedModel is dashboardModel on a file that already states dash, opened on
// its first tile as the program opens on it.
func arrangedModel(t *testing.T, dash config.Dashboard, width int) Model {
	t.Helper()
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if err := config.Write(config.Config{Dashboard: dash}); err != nil {
		t.Fatal(err)
	}
	m := New(multiRegistry(t), dash, nil)
	sized, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 40})
	return sized.(Model)
}

// stated is the block a view states in the file, in the words two of them are
// compared in.
func stated(t *testing.T, view string) string {
	t.Helper()
	cfg := savedConfig(t)
	block, _ := cfg.Block(view)
	return dashStamp(view, block)
}

// noteRoom is a terminal wide enough for the longest note H has, which gives up the
// command that puts a tile back where it would be cut.
const noteRoom = 240

func selectKey(t *testing.T, m Model, key string) Model {
	t.Helper()
	i := slices.IndexFunc(m.tiles, func(ti tile) bool { return !ti.search && ti.key() == key })
	if i < 0 {
		t.Fatalf("no %s in %v", key, tileKeys(m.tiles))
	}
	m.selectStop(stop{tile: i})
	return m
}

func refusalOf(m Model) string {
	if m.flash == "" || m.flash != m.flashBad {
		return ""
	}
	return m.flash
}

func TestUndoPutsAHiddenTileBackWhereItWasAndSelectsIt(t *testing.T) {
	m := arrangedModel(t, config.Dashboard{}, 100)
	before, file := tileIDs(m.tiles), stated(t, "")
	m = press(t, selectKey(t, m, "alpha.info"), "H")
	if slices.Contains(tileIDs(m.tiles), "alpha.info") {
		t.Fatalf("H hid nothing: %v", tileIDs(m.tiles))
	}
	m = press(t, m, "ctrl+z")
	if got := tileIDs(m.tiles); !slices.Equal(got, before) {
		t.Errorf("after ctrl+z the screen is %v, want %v", got, before)
	}
	if got := m.tiles[max(m.selected, 0)]; got.search || got.cap.ID != "alpha.info" {
		t.Errorf("the selection is on tile %d, want alpha.info", m.selected)
	}
	if got := stated(t, ""); got != file {
		t.Errorf("the file states %s, want it as it was: %s", got, file)
	}
	if m.flash != "put back alpha.info" || refusalOf(m) != "" {
		t.Errorf("note = %q", m.flash)
	}
}

// The tile an entry somebody wrote makes: the inputs, the size, the pace and the
// section are the entry's, which is what H took out of the file. In the middle of
// the screen, since an entry added again by its command goes to the end of it.
func TestUndoPutsAnEntryBackWhole(t *testing.T) {
	entry := config.Tile{
		ID: "zeta.inspect", Width: 4, Height: 6, Refresh: "5s", Section: "hosts",
		With: map[string]any{"host": "one.example.org"},
	}
	for name, dash := range map[string]config.Dashboard{
		"added": {Add: []config.Tile{entry}, Order: []string{"alpha.info", "zeta.inspect", "beta.info"}},
		"stated": {Tiles: []config.Tile{
			{ID: "alpha.info"}, entry, {ID: "beta.info"},
		}},
		"stated beside its twin": {Tiles: []config.Tile{
			{ID: "alpha.info"}, entry, {ID: "beta.info"},
			{ID: "zeta.inspect", With: map[string]any{"host": "two.example.org"}},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			m := arrangedModel(t, dash, 100)
			keys, file := tileKeys(m.tiles), stated(t, "")
			m = selectKey(t, m, "zeta.inspect")
			at, was := m.selected, m.tiles[m.selected]
			m = press(t, m, "H")
			if stated(t, "") == file {
				t.Fatal("H wrote nothing")
			}
			m = press(t, m, "ctrl+z")
			if got := tileKeys(m.tiles); !slices.Equal(got, keys) {
				t.Fatalf("after ctrl+z the screen is %v, want %v", got, keys)
			}
			if got := stated(t, ""); got != file {
				t.Errorf("the file states %s\nwant %s", got, file)
			}
			back := m.tiles[at]
			if m.selected != at || back.width != was.width || back.height != was.height || back.section != was.section ||
				back.refresh != was.refresh || !reflect.DeepEqual(back.values, was.values) {
				t.Errorf("the tile came back as %+v on %d, want %+v on %d", back.stated, m.selected, was.stated, at)
			}
		})
	}
}

// Two entries that ask the same and are drawn differently: what comes back selected is
// the one that was taken off.
func TestUndoSelectsTheTileThatWasTakenOffAndNotItsTwin(t *testing.T) {
	m := arrangedModel(t, config.Dashboard{Tiles: []config.Tile{
		{ID: "alpha.info", Width: 4}, {ID: "beta.info"}, {ID: "alpha.info", Width: 8},
	}}, 120)
	m.selectStop(stop{tile: 3})
	m = press(t, press(t, m, "H"), "ctrl+z")
	if m.selected != 3 || len(m.tiles) != 4 || m.tiles[3].width != 8 {
		t.Errorf("selected %d of %v", m.selected, tileKeys(m.tiles))
	}
}

// What was there before a change is a copy, whatever is done to the lists after it.
func TestUndoIsOfTheEntriesAsTheyWere(t *testing.T) {
	m := arrangedModel(t, config.Dashboard{
		Add: []config.Tile{{ID: "alpha.info", Width: 4}, {ID: "beta.info"}}, Order: []string{"alpha.info", "beta.info"},
	}, 120)
	file := stated(t, "")
	m = press(t, selectKey(t, m, "alpha.info"), "]")
	m.dash.Add[0], m.dash.Order[0] = config.Tile{ID: "zeta.inspect"}, "zeta.inspect"
	if m = press(t, m, "ctrl+z"); stated(t, "") != file || !slices.Equal(tileIDs(m.tiles), []string{"alpha.info", "beta.info"}) {
		t.Errorf("note %q, screen %v, file %s", m.flash, tileIDs(m.tiles), stated(t, ""))
	}
}

// One press for each change, the last first, as far back as the session goes.
func TestUndoGoesBackThroughEveryChangeOfTheSession(t *testing.T) {
	m := arrangedModel(t, config.Dashboard{Add: []config.Tile{
		{ID: "zeta.inspect", With: map[string]any{"host": "one.example.org"}},
	}}, 100)
	type state struct{ screen, file string }
	now := func(m Model) state { return state{strings.Join(tileKeys(m.tiles), " "), stated(t, "")} }
	states := []state{now(m)}
	for _, step := range []struct{ on, key string }{
		{"alpha.info", "]"}, {"zeta.inspect", "H"}, {"alpha.info", "["}, {"beta.info", "H"},
	} {
		m = press(t, selectKey(t, m, step.on), step.key)
		if next := now(m); next == states[len(states)-1] {
			t.Fatalf("%s on %s changed nothing: %+v", step.key, step.on, next)
		} else {
			states = append(states, next)
		}
	}
	for i := len(states) - 2; i >= 0; i-- {
		m = press(t, m, "ctrl+z")
		if got := now(m); got != states[i] {
			t.Fatalf("after %d of ctrl+z: %+v\nwant %+v", len(states)-1-i, got, states[i])
		}
	}
	m = press(t, m, "ctrl+z")
	if now(m) != states[0] || !strings.Contains(refusalOf(m), "nothing to undo") {
		t.Errorf("one ctrl+z more changed %+v and said %q", now(m), m.flash)
	}
}

func TestUndoOfAMoveKeepsTheSelectionOnWhatMoved(t *testing.T) {
	m := arrangedModel(t, config.Dashboard{}, 100)
	m = press(t, selectKey(t, m, "alpha.info"), "]")
	m = press(t, m, "ctrl+z")
	if got := tileIDs(m.tiles); got[0] != "alpha.info" || m.selected != 1 || m.flash != "moved alpha.info back" {
		t.Errorf("screen %v, selected %d, note %q", got, m.selected, m.flash)
	}

	m = selectHeader(sectioned(t, grouped(), 120, 60), "edge")
	before := capIDs(m)
	m = press(t, m, "[")
	if capIDs(m) == before {
		t.Fatal("[ on the header moved nothing")
	}
	m = press(t, selectKey(t, m, "alpha.status"), "ctrl+z")
	if capIDs(m) != before || !m.onHeader("edge") {
		t.Errorf("screen %s, selected %d %q, want %s with the header that moved selected", capIDs(m), m.selected, m.header, before)
	}
}

// What comes back into a folded section would come back unseen.
func TestUndoUnfoldsTheSectionOfWhatComesBack(t *testing.T) {
	m := sectioned(t, grouped(), 120, 60)
	m = press(t, selectKey(t, m, "beta.status"), "H")
	m.setCollapsed("databases", true)
	m = press(t, selectKey(t, m, "delta.status"), "ctrl+z")
	if m.collapsed("databases") || m.selected < 1 || m.tiles[m.selected].cap.ID != "beta.status" {
		t.Errorf("collapsed %v, selected %d %q", m.collapsed("databases"), m.selected, m.header)
	}
}

// The other two places that write the arrangement: + and the plugins pane.
func TestUndoTakesBackAnAddedTileAndAPluginShownOrHidden(t *testing.T) {
	m := addModel(t, twoProfileConfig(), config.Dashboard{})
	keys, file := tileKeys(m.tiles), stated(t, "")
	m, _ = plus(inCatalogue(t, m, "clock.now"))
	if slices.Equal(tileKeys(m.tiles), keys) {
		t.Fatalf("+ added nothing: %q", m.flash)
	}
	m = press(t, m, "ctrl+z")
	if got := tileKeys(m.tiles); !slices.Equal(got, keys) || stated(t, "") != file || m.flash != "took clock.now off again" {
		t.Errorf("screen %v, file %s, note %q", got, stated(t, ""), m.flash)
	}

	m = arrangedModel(t, config.Dashboard{}, 100)
	ids, file := tileIDs(m.tiles), stated(t, "")
	m = press(t, m, "p")
	m.pluginSel = slices.IndexFunc(m.plugins, func(r pluginRow) bool { return r.tile == "alpha.info" })
	m = press(t, m, "space")
	if stated(t, "") == file {
		t.Fatalf("space hid nothing: %q", m.flash)
	}
	hidden := stated(t, "")
	m = press(t, m, "space")
	m = press(t, press(t, m, "esc"), "ctrl+z")
	if got := tileIDs(m.tiles); slices.Contains(got, "alpha.info") || stated(t, "") != hidden || m.flash != "hid alpha.info again" {
		t.Errorf("after the showing is undone: %v, file %s, note %q", got, stated(t, ""), m.flash)
	}
	m = press(t, m, "ctrl+z")
	if got := tileIDs(m.tiles); !slices.Equal(got, ids) || stated(t, "") != file || m.tiles[max(m.selected, 0)].cap.ID != "alpha.info" {
		t.Errorf("after the hiding is undone: %v, selected %d, file %s", got, m.selected, stated(t, ""))
	}
}

// A change belongs to the screen it was made on. Taken back from another, it
// would be a change nobody sees being made.
func TestUndoIsOfTheScreenThatIsDrawn(t *testing.T) {
	m := viewsModel(t)
	block, view := stated(t, ""), stated(t, "only-alpha")
	m = press(t, selectKey(t, m, "beta.info"), "H")
	m = press(t, m, "V")
	m = press(t, m, "ctrl+z")
	if stated(t, "") == block || !strings.Contains(refusalOf(m), "default") {
		t.Errorf("ctrl+z on the view took back what was done on the default, or did not say where that was: %q", m.flash)
	}
	m = press(t, selectKey(t, m, "alpha.info"), "H")
	m = press(t, press(t, m, "V"), "ctrl+z")
	if got := stated(t, ""); got != block {
		t.Errorf("the block states %s, want %s", got, block)
	}
	if stated(t, "only-alpha") == view {
		t.Error("ctrl+z on the default took back what was done on the view")
	}
	m = press(t, press(t, m, "V"), "ctrl+z")
	if got := stated(t, "only-alpha"); got != view {
		t.Errorf("the view states %s, want %s", got, view)
	}
}

// Somebody else's arrangement is not this session's to write over: what the lists
// were before the change is not what they were before theirs.
func TestUndoRefusesWhenTheFileStatesAnotherArrangementSince(t *testing.T) {
	m := arrangedModel(t, config.Dashboard{}, 100)
	m = press(t, selectKey(t, m, "alpha.info"), "H")
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		cfg.Dashboard.Add = append(cfg.Dashboard.Add, config.Tile{ID: "zeta.inspect", With: map[string]any{"host": "one.example.org"}})
		return cfg, true
	}); err != nil {
		t.Fatal(err)
	}
	file, screen := stated(t, ""), tileKeys(m.tiles)
	m = press(t, m, "ctrl+z")
	if got := stated(t, ""); got != file {
		t.Errorf("the file states %s, want it as the other writer left it: %s", got, file)
	}
	if got := tileKeys(m.tiles); !slices.Equal(got, screen) {
		t.Errorf("the screen changed to %v and the file did not", got)
	}
	why := refusalOf(m)
	if !strings.HasPrefix(why, "not undone") || !strings.Contains(why, config.Path()) {
		t.Errorf("note = %q, want a refusal that names the file", m.flash)
	}
	if cut := ansi.Truncate(why, 77, ""); !strings.Contains(cut, "changed outside this session") {
		t.Errorf("at 80 columns the refusal is %q, which does not say why", cut)
	}

	// The lists as the change left them again, and it can be taken back again.
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		cfg.Dashboard.Add = nil
		return cfg, true
	}); err != nil {
		t.Fatal(err)
	}
	if m = press(t, m, "ctrl+z"); len(savedConfig(t).Dashboard.Hidden) != 0 {
		t.Errorf("note = %q, hidden = %v", m.flash, savedConfig(t).Dashboard.Hidden)
	}
}

// What the file says of anything but which tiles there are, and where, stands.
func TestUndoLeavesTheRestOfTheFileAsItIsNow(t *testing.T) {
	m := arrangedModel(t, config.Dashboard{}, 100)
	m = press(t, selectKey(t, m, "alpha.info"), "H")
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		cfg.Output, cfg.Dashboard.Width = "json", 6
		return cfg, true
	}); err != nil {
		t.Fatal(err)
	}
	m = press(t, m, "ctrl+z")
	cfg := savedConfig(t)
	if cfg.Output != "json" || cfg.Dashboard.Width != 6 || len(cfg.Dashboard.Hidden) != 0 {
		t.Errorf("note %q, output %q, width %d, hidden %v", m.flash, cfg.Output, cfg.Dashboard.Width, cfg.Dashboard.Hidden)
	}
	if m.syncTiles(); m.dash.Width != 6 {
		t.Errorf("the width written since is not adopted: %d", m.dash.Width)
	}
}

// A key pressed before the tick has read what another terminal wrote used to write this
// session's lists over it. It draws what the file says instead, says so, and does what
// it is for at the next press.
func TestAKeyDoesNotWriteOverWhatAnotherTerminalWroteSince(t *testing.T) {
	for _, tc := range []struct {
		name  string
		press func(t *testing.T, m Model) Model
	}{
		{"H", func(t *testing.T, m Model) Model { return press(t, selectKey(t, m, "alpha.info"), "H") }},
		{"]", func(t *testing.T, m Model) Model { return press(t, selectKey(t, m, "alpha.info"), "]") }},
		{"}", func(t *testing.T, m Model) Model { return press(t, selectKey(t, m, "alpha.info"), "}") }},
		{"space in the plugins", func(t *testing.T, m Model) Model {
			if m.mode != modeDashboard {
				m = press(t, m, "esc")
			}
			m = press(t, m, "p")
			m.pluginSel = slices.IndexFunc(m.plugins, func(r pluginRow) bool { return r.tile == "alpha.info" })
			m = press(t, m, "space")
			if on := slices.Contains(tileIDs(m.tiles), "alpha.info"); m.plugins[m.pluginSel].shown != on {
				t.Errorf("the pane says shown %v of a tile that is on the dashboard: %v", !on, on)
			}
			return m
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := arrangedModel(t, config.Dashboard{}, 100)
			if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
				cfg.Dashboard.Add = []config.Tile{{ID: "zeta.inspect", With: map[string]any{"host": "one.example.org"}}}
				cfg.Dashboard.Order = []string{"beta.info", "alpha.info"}
				return cfg, true
			}); err != nil {
				t.Fatal(err)
			}
			theirs := stated(t, "")
			m = tc.press(t, m)
			if got := stated(t, ""); got != theirs {
				t.Errorf("the file states %s, want what the other writer wrote: %s", got, theirs)
			}
			if got := tileIDs(m.tiles); !slices.Contains(got, "zeta.inspect") || !slices.Contains(got, "alpha.info") {
				t.Errorf("screen %v, want the other writer's", got)
			}
			if cut := ansi.Truncate(refusalOf(m), 77, ""); !strings.HasPrefix(cut, "nothing done") || !strings.Contains(cut, "changed outside this session") {
				t.Errorf("note = %q", m.flash)
			}
			if got := m.tiles[max(m.selected, 0)].key(); got != "alpha.info" {
				t.Errorf("%s is selected, want the tile the key was pressed on", got)
			}
			if m.lastChange() >= 0 {
				t.Error("ctrl+z has something to take back, and nothing was done")
			}
			m = tc.press(t, m)
			if got := stated(t, ""); got == theirs || !strings.Contains(got, "zeta.inspect") {
				t.Errorf("the second press left %s (%q)", got, m.flash)
			}
		})
	}
}

// And + in the catalogue, which lands on the dashboard: the entry it did not write is
// not on it.
func TestAddingATileDoesNotWriteOverWhatAnotherTerminalWroteSince(t *testing.T) {
	m := addModel(t, twoProfileConfig(), config.Dashboard{})
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		cfg.Dashboard.Hidden = []string{"db.status"}
		return cfg, true
	}); err != nil {
		t.Fatal(err)
	}
	theirs := stated(t, "")
	m, _ = plus(inCatalogue(t, m, "clock.now"))
	if got := stated(t, ""); got != theirs || slices.Contains(tileKeys(m.tiles), "clock.now") {
		t.Errorf("the file states %s and the screen has %v, want what the other writer wrote: %s", got, tileKeys(m.tiles), theirs)
	}
	if !strings.HasPrefix(refusalOf(m), "nothing done") {
		t.Errorf("note = %q", m.flash)
	}
	if m, _ = plus(inCatalogue(t, m, "clock.now")); !strings.Contains(stated(t, ""), "clock.now") || !slices.Equal(m.dash.Hidden, []string{"db.status"}) {
		t.Errorf("the second press wrote %s", stated(t, ""))
	}
}

// A file found in the working directory is not one the dashboard writes to, whichever
// key it is.
func TestNothingIsWrittenToAFileNobodyNamed(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("RTA_CONFIG", "")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Chdir(t.TempDir())
	if config.TrustedPath() {
		t.Skip("this machine has a config directory")
	}
	const file = "dashboard:\n  hidden:\n  - beta.info\n"
	if err := os.WriteFile(".rta.yaml", []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	m := sizedModel(t, New(multiRegistry(t), config.Dashboard{}, nil), 100, 40)
	before := tileIDs(m.tiles)
	m = press(t, selectKey(t, m, "alpha.info"), "H")
	if !strings.Contains(refusalOf(m), "session only") {
		t.Errorf("note = %q", m.flash)
	}
	m = press(t, m, "ctrl+z")
	if got := tileIDs(m.tiles); !slices.Equal(got, before) {
		t.Errorf("screen %v after ctrl+z, want %v", got, before)
	}
	if got, err := os.ReadFile(".rta.yaml"); err != nil || string(got) != file {
		t.Errorf("the file is now %q (%v)", got, err)
	}
}

// A change that could not be written is this session's alone, and so is taking it
// back: the file never had it.
func TestUndoOfAChangeThatWasNotSavedIsOfThisSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "readonly", "config.yaml"))
	if err := os.WriteFile(filepath.Join(dir, "readonly"), nil, 0o400); err != nil {
		t.Fatal(err)
	}
	m := sizedModel(t, New(multiRegistry(t), config.Dashboard{}, nil), 100, 40)
	before := tileIDs(m.tiles)
	m = press(t, selectKey(t, m, "alpha.info"), "H")
	if !strings.Contains(refusalOf(m), "session only") {
		t.Fatalf("note = %q", m.flash)
	}
	m = press(t, m, "ctrl+z")
	if got := tileIDs(m.tiles); !slices.Equal(got, before) || refusalOf(m) != "" {
		t.Errorf("screen %v, note %q", got, m.flash)
	}
}

// A file that cannot be written now: nothing is taken back on the screen either,
// and the change is still there to take back.
func TestUndoThatCannotBeWrittenChangesNothing(t *testing.T) {
	m := arrangedModel(t, config.Dashboard{}, 100)
	m = press(t, selectKey(t, m, "alpha.info"), "H")
	screen := tileIDs(m.tiles)
	good, err := os.ReadFile(config.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.Path(), []byte("dashboard: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m = press(t, m, "ctrl+z")
	if got := tileIDs(m.tiles); !slices.Equal(got, screen) || !strings.HasPrefix(refusalOf(m), "not undone") {
		t.Errorf("screen %v, note %q", got, m.flash)
	}
	if err := os.WriteFile(config.Path(), good, 0o600); err != nil {
		t.Fatal(err)
	}
	if m = press(t, m, "ctrl+z"); !slices.Contains(tileIDs(m.tiles), "alpha.info") {
		t.Errorf("screen %v, note %q", tileIDs(m.tiles), m.flash)
	}
}

// The key is on the lists of keys while it has something to take back, with what
// that is, and in the note of the key that took a tile off.
func TestTheUndoKeyIsTaughtWhileThereIsSomethingToTakeBack(t *testing.T) {
	m := arrangedModel(t, config.Dashboard{}, 80)
	offered := func(m Model) (hintItem, bool) {
		for _, it := range m.footerItems(modeDashboard) {
			if slices.Contains(it.keys, "ctrl+z") {
				return it, true
			}
		}
		return hintItem{}, false
	}
	if it, ok := offered(m); ok {
		t.Errorf("%q is offered with nothing to take back", it.label)
	}
	m = press(t, selectKey(t, m, "alpha.info"), "H")
	if !strings.Contains(m.flash, "ctrl+z") {
		t.Errorf("the note does not say the key: %q", m.flash)
	}
	it, ok := offered(m)
	if !ok || it.label != "undo" || it.group != groupArrange || !strings.Contains(it.detail, "put back alpha.info") {
		t.Fatalf("offered %v as %+v", ok, it)
	}
	for _, typed := range []string{"undo", "revert", "put back", "alpha.info"} {
		list := m.openCommands("")
		for _, r := range typed {
			next, _ := list.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			list = next.(Model)
		}
		if !slices.ContainsFunc(list.commands.shown, func(i int) bool { return list.commands.entries[i].key == "ctrl+z" }) {
			t.Errorf("%q does not find the undo in the command list", typed)
		}
	}
}

// The command that puts an entry back in a later session is in the note where it
// can be read whole, and not half of it where it cannot.
func TestTheNoteOfATileTakenOffIsAsLongAsTheFooterHasRoomFor(t *testing.T) {
	dash := config.Dashboard{Add: []config.Tile{{ID: "zeta.inspect", Width: 6, With: map[string]any{"host": "one.example.org"}}}}
	for _, width := range []int{80, 200} {
		m := arrangedModel(t, dash, width)
		m = press(t, selectKey(t, m, "zeta.inspect"), "H")
		if !strings.HasPrefix(m.flash, "removed zeta.inspect · ctrl+z puts it back") {
			t.Errorf("at %d the note is %q", width, m.flash)
		}
		if command := strings.Contains(m.flash, "`rta dashboard add zeta.inspect --width 6 --with host=one.example.org`"); command != (width == 200) {
			t.Errorf("at %d the note has the command: %v\n%s", width, command, m.flash)
		}
		if got := ansi.StringWidth(m.flash); got > width-3 {
			t.Errorf("at %d the note is %d cells", width, got)
		}
	}
}
