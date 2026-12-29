package tui

import (
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/view"
)

// told is m once what is wrong with its configuration has landed.
func told(t *testing.T, m Model, found ConfigProblems) Model {
	t.Helper()
	next, cmd := m.Update(configMsg{print: "these", found: found})
	if cmd != nil {
		t.Error("learning of the config started something")
	}
	return next.(Model)
}

// A dashboard that is not the one its file asks for does not say that nothing needs
// attention, and what it says is enough to go on: how much of the file does nothing, and
// what names it.
func TestTheStripSaysThatTheConfigStatesWhatDoesNothing(t *testing.T) {
	quiet := board(t, 80, 24, nil, troubled()[2])
	for name, tc := range map[string]struct {
		found ConfigProblems
		says  string
	}{
		"nothing":            {says: " nothing needs attention · 1 tile"},
		"a line":             {found: ConfigProblems{Idle: 1}, says: " ● config 1 line does nothing — rta config check"},
		"lines":              {found: ConfigProblems{Idle: 3}, says: " ● config 3 lines do nothing — rta config check"},
		"a file not to read": {found: ConfigProblems{Unreadable: true}, says: " ● config does not read — rta config check"},
	} {
		m := told(t, quiet, tc.found)
		if got := stripSays(t, m); got != tc.says {
			t.Errorf("%s: the strip says %q, want %q", name, got, tc.says)
		}
		if m = told(t, m, ConfigProblems{}); stripSays(t, m) != " nothing needs attention · 1 tile" {
			t.Errorf("%s: put right, the strip says %q", name, stripSays(t, m))
		}
	}
}

// One thing among the others: after what is worse and after the first thing of each tile,
// which are of the machine now, and before the second of any.
func TestTheConfigIsOneThingOnTheStripAmongTheOthers(t *testing.T) {
	disk := boardTile{id: "sys.disk", title: "Disk", v: pairsOf("status", "ok", "root", "warn — 91% of 1.0 TB", "home", "warn — 88% of 2.0 TB")}
	m := told(t, board(t, 260, 40, nil, disk, troubled()[4]), ConfigProblems{Idle: 1})
	var order []string
	for _, it := range m.stripItems() {
		order = append(order, it.source+" "+it.subject)
	}
	if want := []string{"pg staging ", "Disk root", "config 1 line does nothing", "Disk home"}; !slices.Equal(order, want) {
		t.Errorf("the strip goes %q, want %q", order, want)
	}
	if m = told(t, m, ConfigProblems{Unreadable: true}); m.stripItems()[1].source != "config" {
		t.Errorf("a config that does not read is as bad as a tile that failed, and stands after %q", m.stripItems()[1].source)
	}
}

// What is drawn of it is a command that runs, wherever the line has room for one: never
// the start of it.
func TestTheStripNeverCutsTheCommandThatSaysTheRest(t *testing.T) {
	short := 0
	for _, tiles := range [][]boardTile{{troubled()[2]}, troubled()} {
		m := board(t, 80, 24, nil, tiles...)
		for width := 30; width <= 200; width++ {
			for _, found := range []ConfigProblems{{Idle: 12}, {Unreadable: true}} {
				line := stripSays(t, told(t, sizedModel(t, m, width, 24), found))
				if ansi.StringWidth(line) > width {
					t.Fatalf("%d columns: the strip takes %d: %q", width, ansi.StringWidth(line), line)
				}
				if strings.Contains(line, "rta") && !strings.Contains(line, configCommand) {
					t.Errorf("%d columns: %q", width, line)
				}
				if strings.Contains(line, "config: "+configCommand) {
					short++
				}
			}
		}
	}
	if short == 0 {
		t.Error("premise: no width is too narrow for the whole of it")
	}
}

// A tile that needs the file refuses with what is wrong in it, which is more than the
// strip has to say of the same thing.
func TestTheStripDoesNotRepeatATileThatSaysTheConfigDoesNotRead(t *testing.T) {
	refused := boardTile{id: "pg.overview", title: "Postgres", profile: "staging", installed: true,
		err: view.Errorf("config.invalid", "config.yaml: [2:12] the list that [ opens here is not closed with ]")}
	m := told(t, board(t, 200, 24, nil, refused), ConfigProblems{Unreadable: true})
	if got := stripSays(t, m); strings.Contains(got, configCommand) || !strings.Contains(got, "pg staging") {
		t.Errorf("the strip says %q", got)
	}
	m = told(t, m, ConfigProblems{Idle: 1})
	if got := stripSays(t, m); !strings.Contains(got, configCommand) {
		t.Errorf("a line that does nothing is not what the tile says, and the strip says %q", got)
	}
}

// There is no tile to go to, so the ways to the things on the strip name the command and
// leave the selection where it is.
func TestTheWaysToTheConfigNameTheCommand(t *testing.T) {
	const says = "`rta config check` in a shell says what is wrong with the config"
	answers := func(name string, m Model, next tea.Model, cmd tea.Cmd) {
		t.Helper()
		got := next.(Model)
		if cmd != nil || got.flash != says || got.flash != got.flashGuide || got.selected != m.selected || got.mode != modeDashboard {
			t.Errorf("%s: says %q on tile %d, mode %v, want %q on tile %d", name, got.flash, got.selected, got.mode, says, m.selected)
		}
	}
	m := told(t, board(t, 120, 24, map[string]config.DashboardSection{"later": {Collapsed: true}},
		troubled()[2], boardTile{id: "note.list", title: "Notes", section: "later", v: troubled()[2].v}), ConfigProblems{Idle: 1})
	onHeader := m
	onHeader.selectStop(stop{header: "later"})
	if onHeader.strip().line != m.strip().line {
		t.Errorf("with no tile selected the config is drawn as the selected one's:\n\t%q\n\t%q", onHeader.strip().line, m.strip().line)
	}
	for name, m := range map[string]Model{"on a tile": m, "on the header of a section": onHeader} {
		next, cmd := m.Update(at(t, m, "config 1 line"))
		answers("a click, "+name, m, next, cmd)
		next, cmd = m.Update(pressFor("!"))
		answers("the key, "+name, m, next, cmd)
		if strings.Contains(stripOf(t, m), "next") {
			t.Errorf("%s: the strip teaches a key that selects nothing: %q", name, stripSays(t, m))
		}
	}
	open := press(t, m, "ctrl+k")
	i := entryNamed(t, open, "config: 1 line does nothing", sourceScreen)
	if c := open.commands.entries[i]; c.place != placeAttention || c.detail != "rta config check says which" {
		t.Errorf("the entry is %q in place %v", c.detail, c.place)
	}
	next, cmd := highlight(t, open, i).Update(pressFor("enter"))
	answers("the command list", m, next, cmd)

	// With tiles to go to the key goes to them, and the last of them is not the last
	// thing on the strip.
	m = told(t, board(t, 120, 24, nil, troubled()[0], troubled()[2]), ConfigProblems{Idle: 1})
	m.selected = 2
	if got := press(t, m, "!"); got.selected != 1 || got.flash == says {
		t.Errorf("! went to tile %d and says %q", got.selected, got.flash)
	}
	m.selected = 1
	next, cmd = m.Update(pressFor("!"))
	answers("the key on the only tile with something to say", m, next, cmd)
}

// The item goes away when the file is put right, without a word from the person who did
// it: the files are looked at with every other read of them, and asked about only when
// they are others than the last time.
func TestTheConfigIsAskedAboutAgainOnlyWhenItsFilesChange(t *testing.T) {
	m := board(t, 80, 24, nil, troubled()[2])
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(config.Path(), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	asked := 0
	WithConfigProblems(func() ConfigProblems {
		asked++
		data, err := os.ReadFile(config.Path())
		if err != nil {
			t.Fatal(err)
		}
		return ConfigProblems{Idle: strings.Count(string(data), "dashbord")}
	})(&m)
	look := func(m Model) Model {
		t.Helper()
		cmd := m.syncTiles()
		if cmd == nil {
			t.Fatal("the tick does not look at the config")
		}
		msg := cmd()
		if msg == nil {
			return m
		}
		next, _ := m.Update(msg)
		return next.(Model)
	}
	write("dashbord: {}\n")
	if m = look(m); asked != 1 || !strings.Contains(stripSays(t, m), "config 1 line does nothing") {
		t.Fatalf("asked %d times, and the strip says %q", asked, stripSays(t, m))
	}
	if m = look(m); asked != 1 {
		t.Errorf("the same files were asked about %d times", asked)
	}
	write("dashboard: {}\n")
	if m = look(m); asked != 2 || strings.Contains(stripSays(t, m), "config") {
		t.Errorf("asked %d times, and with the file put right the strip says %q", asked, stripSays(t, m))
	}
	if New(m.reg, config.Dashboard{}, nil).lookAtConfig() != nil {
		t.Error("a session that was given nobody to ask reads the config anyway")
	}
}

// And it is there from the start, not from the first tick: Init asks, off the update
// loop.
func TestTheConfigIsAskedAboutAsTheSessionOpens(t *testing.T) {
	m := board(t, 80, 24, nil, troubled()[2])
	m.tiles = nil
	WithConfigProblems(func() ConfigProblems { return ConfigProblems{Idle: 2} })(&m)
	var found bool
	for _, cmd := range m.Init()().(tea.BatchMsg) {
		if cmd == nil {
			continue
		}
		msg, _ := resolveCmd(cmd)
		if batch, is := msg.(configMsg); is {
			found = batch.found.Idle == 2
		}
	}
	if !found {
		t.Error("the session opens without asking what is wrong with its config")
	}
}
