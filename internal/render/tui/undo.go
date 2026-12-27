package tui

import (
	"errors"
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/render/measure"
)

// ctrl+z on the dashboard, which takes back the last thing a key did to the
// arrangement.
//
// Those keys write to the file at once (arrange.go), and the ways back they had were
// a command to copy from a note that the next press clears, `p` for some of the tiles
// H takes off, and a text editor for the others. A key that moves the selection on to
// the next tile as it takes one down is one to press twice by mistake.
//
// **ctrl+z and not `z`**, which is where a terminal program tends to have it: `z`
// folds a section here and on the page of an answer, on the dashboards that have
// sections, and one key that folds on one screen and writes the config on the next is
// worse than a chord. ctrl+z is what an editor has for it, and no action of a plugin
// can be on it, those being characters (plugin.Action). In raw mode it reaches the
// program as any key does, and nothing here suspends on it.

// change is one thing done to the arrangement, with what there was before it.
type change struct {
	// view is the screen it was made on, "" for the `dashboard:` block's.
	view string
	// offer is what taking it back does, for the lists of keys ("put back sys.disk"),
	// and done the same once it is done.
	offer, done string
	// tile and nth are the tile it was about, as rawKey names it and counted among the
	// tiles that are named the same, and header the section when it was about one: what
	// is selected once it is taken back. A tile that is not there then leaves the
	// selection where it is.
	tile   string
	nth    int
	header string
	// drawn is the arrangement as this session had it, and onDisk the stamp of what it
	// took the file to say (Model.dashOnDisk).
	drawn  config.Dashboard
	onDisk string
	// filed says the change was written, and then before and after are what the file
	// stated: not always what the session had, which keeps a change it could not write.
	filed         bool
	before, after config.Dashboard
}

// arranged is the part of d the keys of the dashboard write: which tiles there are and
// where. How wide and tall they are drawn when they do not say, how often they run and
// how a section starts are the file's alone.
//
// Copies, since the lists of the arrangement are grown in place.
func arranged(d config.Dashboard) config.Dashboard {
	return config.Dashboard{
		Tiles: slices.Clone(d.Tiles), Add: slices.Clone(d.Add),
		Hidden: slices.Clone(d.Hidden), Order: slices.Clone(d.Order),
	}
}

// rearranged is d with the tiles of from.
func rearranged(d, from config.Dashboard) config.Dashboard {
	from = arranged(from)
	d.Tiles, d.Add, d.Hidden, d.Order = from.Tiles, from.Add, from.Hidden, from.Order
	return d
}

// aboutTile is a change about tile i, and aboutSection one about the section called
// name, to be taken before anything is changed and handed to save after.
func (m Model) aboutTile(i int) change {
	c := m.aboutSection("")
	if i < 1 || i >= len(m.tiles) {
		return c
	}
	c.tile = rawKey(m.tiles[i])
	for _, t := range m.tiles[1:i] {
		if rawKey(t) == c.tile {
			c.nth++
		}
	}
	return c
}

func (m Model) aboutSection(name string) change {
	return change{view: m.view, header: name, drawn: arranged(m.dash), onDisk: m.dashOnDisk}
}

// errChangedSince is why save wrote nothing over an arrangement this session has not read.
var errChangedSince = errors.New("the dashboard was changed outside this session")

// save writes the arrangement back and keeps what it was, for ctrl+z. A change that
// could not be written is kept as well: it is on the screen, and is taken back there.
//
// **Not over what another terminal wrote since the last tick.** What is written is the
// lists as this session has them, whole, so an entry `rta dashboard add` had just put in
// the file was out of it again at the next key pressed here, and nobody was told. The
// change is not made then: the screen is what the file says, and the key can be pressed
// again on it (unsaved).
func (m *Model) save(was change) error {
	was.after = arranged(m.dash)
	err := writeArrangement(was.view, was.after, func(stated config.Dashboard, _ bool) error {
		if dashStamp(was.view, stated) != m.dashOnDisk {
			return errChangedSince
		}
		was.before = arranged(stated)
		return nil
	})
	if errors.Is(err, errChangedSince) {
		m.syncDashboard(readStamps())
		m.rebuildTiles()
		m.selectChanged(was)
		return err
	}
	if was.filed = err == nil; was.filed {
		// What the file says now is what this session wrote, so the next tick
		// reads it as its own rather than as an edit to adopt (syncDashboard).
		m.dashOnDisk = dashStamp(m.view, m.dash)
	}
	m.changes = append(slices.Clip(m.changes), was)
	return err
}

// unsaved is the note of a key whose change save did not write. did is what it did, which
// this session goes on with, and has not where the file had been changed since.
func (m *Model) unsaved(did string, err error) string {
	if errors.Is(err, errChangedSince) {
		return m.refused(fmt.Sprintf("nothing done — %s: here it is now", err))
	}
	return m.refused("not saved: " + did + " (this session only: " + err.Error() + ")")
}

// writeArrangement writes the tiles of next to the block of a view, leaving the rest of
// the config alone: the dashboard is one part of the file, and moving a tile must not
// rewrite anything else — including this shell's RTA_* environment, which is why it
// goes by the file rather than by the resolved config (config.Mutate). It is what every
// key writes through, and ctrl+z after it. agree is shown what the file states now,
// under the lock, and stops the write with the reason it returns.
func writeArrangement(name string, next config.Dashboard, agree func(stated config.Dashboard, there bool) error) error {
	// Refused on a path nobody named, and this is the half of the dashboard
	// gate that is not about reading. app.go draws config.TrustedDashboard(),
	// so on such a path m.dash holds the automatic arrangement rather than
	// whatever the file states — and this function copies m.dash *back into
	// the file*. Without the refusal, gating the read turns one `h` keypress
	// into "erase the dashboard: block somebody wrote", which is a worse
	// outcome than the hole the gate closes.
	if !config.TrustedPath() {
		return errors.New(config.Path() + " is not a config file rta honours, so the " +
			"arrangement was not written — set $RTA_CONFIG to name it deliberately")
	}
	var why error
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		block, there := cfg.Block(name)
		if why = agree(block, there); why != nil {
			return cfg, false
		}
		cfg.SetBlock(name, rearranged(block, next))
		return cfg, true
	}); err != nil {
		return err
	}
	return why
}

// lastChange is where in m.changes the last one made on the screen that is drawn is, -1
// with none. Each screen has its own: a change taken back on another is one nobody sees
// being taken back.
func (m Model) lastChange() int {
	for i := len(m.changes) - 1; i >= 0; i-- {
		if m.changes[i].view == m.view {
			return i
		}
	}
	return -1
}

// undo takes back the last change made on the screen that is drawn, one for each press
// as far back as the session goes.
//
// **Refused when the file's tiles are not what that change left.** Another terminal
// wrote them, or an editor, and what they were before this session's change is not what
// they were before that one's. The rest of the block may have moved: a width stated
// since is not what is taken back. The change is kept, so a file that is put as it was
// can be gone on from.
func (m *Model) undo() tea.Cmd {
	i := m.lastChange()
	if i < 0 {
		m.refuse(m.nothingToUndo())
		return nil
	}
	c := m.changes[i]
	if c.filed {
		if err := writeArrangement(c.view, c.before, func(stated config.Dashboard, there bool) error {
			if there && dashStamp("", arranged(stated)) == dashStamp("", c.after) {
				return nil
			}
			return fmt.Errorf("the dashboard was changed outside this session since, in %s", arrangementPath(c.view))
		}); err != nil {
			m.refuse("not undone — " + err.Error())
			return nil
		}
		m.dashOnDisk = c.onDisk
	}
	m.changes = slices.Delete(slices.Clone(m.changes), i, i+1)
	m.dash = rearranged(m.dash, c.drawn)
	m.rebuildTiles()
	// The selection last: what the file states beside what was written can be another
	// terminal's, adopted here and not at the next tick, and it moves tiles.
	pins := m.syncTiles()
	m.selectChanged(c)
	m.flash = c.done
	m.tickGen++
	return tea.Batch(pins, refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor))
}

// arrangementPath is the file that states the screen of that name.
func arrangementPath(name string) string {
	if name == "" {
		return config.Where("dashboard", "")
	}
	return config.Where("views", name)
}

// selectChanged puts the selection on what c was about, where that is on the screen.
func (m *Model) selectChanged(c change) {
	if c.header != "" {
		if _, ok := m.sectionNamed(c.header); ok {
			m.selectStop(stop{header: c.header})
			m.clampScroll()
		}
		return
	}
	nth := 0
	for i, t := range m.tiles {
		if t.search || rawKey(t) != c.tile {
			continue
		}
		if nth == c.nth {
			m.bringTo(i)
			return
		}
		nth++
	}
}

// nothingToUndo is what ctrl+z says with no change to take back here, and where there is
// one when it was made on another screen.
func (m Model) nothingToUndo() string {
	if len(m.changes) == 0 {
		return "nothing to undo — no change this session made to the tiles is left"
	}
	where := "the " + config.DefaultView + " screen"
	if last := m.changes[len(m.changes)-1].view; last != "" {
		where = "the view " + last
	}
	return "nothing to undo on this screen — the last change was on " + where + " (V changes screen)"
}

// fitting is the first of the forms of a note, longest first, that the footer draws
// whole, and the last where it has no room for any: half a command is no way back.
func (m Model) fitting(forms ...string) string {
	for _, form := range forms {
		if m.width <= 0 || measure.Width(form) <= m.width-3 {
			return form
		}
	}
	return forms[len(forms)-1]
}
