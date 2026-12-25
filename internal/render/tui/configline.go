package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/format"
)

// What the configuration states and rta does not do, on the strip.
//
// Every command at a terminal says it, and before this one it was said in vain: the
// notice is written to the primary buffer, and the dashboard opens on the alternate one.
// So a session with a misspelled block drew its automatic dashboard under "nothing needs
// attention", and the person who had written another one was told nothing.
//
// **Only what nothing else on the screen says.** A plugin whose section does not apply
// refuses its tiles in words of their own, and a profile that cannot be used is named on
// its row. This is one thing on the line beside what the tiles say, and never the first of
// what is as bad: a typo in a file waits longer than a full disk does.

// ConfigProblems is what a session has to say of its configuration.
type ConfigProblems struct {
	// Idle is how many lines of it do nothing.
	Idle int
	// Unreadable says its files do not read, so the session goes by what they said last.
	Unreadable bool
}

// WithConfigProblems supplies what holds the configuration to everything rta reads it for,
// as `rta config check` does. That is the CLI's own check, which imports this package.
func WithConfigProblems(ask func() ConfigProblems) Option {
	return func(m *Model) { m.askConfig = ask }
}

// configMsg is what was found, and in which files.
type configMsg struct {
	print string
	found ConfigProblems
}

// lookAtConfig asks what is wrong with the configuration, off the update loop, where its
// files are not the ones that were last asked about. It goes with every other read of
// them (syncTiles), so a file put right in an editor beside this session takes the item
// off the line at the next tick.
//
// The files are told apart before the question and not after it: an edit between the two
// is then asked about once more and never missed.
func (m Model) lookAtConfig() tea.Cmd {
	if m.askConfig == nil {
		return nil
	}
	ask, seen := m.askConfig, m.configPrint
	return func() tea.Msg {
		print, read := config.Fingerprint()
		if read && print == seen {
			return nil
		}
		return configMsg{print: print, found: ask()}
	}
}

// noTile is the tile of an item that is of none. Not -1, which is what is selected while
// the selection is on a section's header.
const noTile = -2

// configCommand is what says the rest, in a shell.
const configCommand = "rta config check"

// configItem is the configuration's own item on the strip, and false with nothing to say.
func (m Model) configItem() (stripItem, bool) {
	it := stripItem{phrase: phrase{count: 1}, tile: noTile, source: "config", short: configCommand}
	switch found := m.configFound; {
	case found.Unreadable:
		// A tile that needs the file says so itself, with the place in it.
		if slices.ContainsFunc(m.tiles, func(t tile) bool { return t.err != nil && strings.HasPrefix(t.err.Code, "config.") }) {
			return stripItem{}, false
		}
		it.grade, it.subject = gradeBad, "does not read"
	case found.Idle > 0:
		it.grade, it.subject = gradeWarn, format.Count(found.Idle, "line does nothing", "lines do nothing")
	default:
		return stripItem{}, false
	}
	it.says = "— " + configCommand
	return it, true
}

// saysOfConfig is whether the strip has that item.
func (m Model) saysOfConfig() bool {
	_, stands := m.configItem()
	return stands
}

// sayConfig is the answer to a click on it, to its entry in the command list and to `!`
// where no other tile is left to go to: there is no tile to select, and the command is a
// shell's.
func (m *Model) sayConfig() {
	m.guide("`" + configCommand + "` in a shell says what is wrong with the config")
}

// configEntry is that item in the command list.
func configEntry(it stripItem) command {
	label := it.source + ": " + it.subject
	return command{
		kind: commandOpen, label: label, detail: configCommand + " says which", searched: configCommand,
		source: sourceScreen, place: placeAttention,
		open: func(m Model) (tea.Model, tea.Cmd) { m.sayConfig(); return m, nil },
		item: searchItem{ID: label, Summary: configCommand, Keywords: []string{"attention", "problem"}},
	}
}
