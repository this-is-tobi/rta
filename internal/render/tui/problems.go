package tui

import (
	"cmp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/render/theme"
)

// The ways to what the strip says (strip.go) without a mouse: `!`, which steps through
// the tiles that have something on it, and an entry of the command list for each thing.
// Both do what a click does and no more: they select a tile, and the page it opens is
// on what the strip said (sought.go).

// problemTiles are the tiles that have something on the strip, once each and in its
// order, so first the one of the calls that wait while some do.
func (m Model) problemTiles() []int {
	var tiles []int
	if i := m.callsTile(); i > 0 && len(m.waiting) > 0 {
		tiles = append(tiles, i)
	}
	for _, it := range m.stripItems() {
		if it.tile != noTile && !slices.Contains(tiles, it.tile) {
			tiles = append(tiles, it.tile)
		}
	}
	return tiles
}

// nextProblem is the tile `!` goes to, 0 with none: the one after the selected in that
// order, round at the end, and the first from a tile that has nothing to say. Worked
// out from the selection, so there is no place in a list to keep while the list
// changes under it.
func (m Model) nextProblem() int {
	tiles := m.problemTiles()
	if len(tiles) == 0 {
		return 0
	}
	return tiles[(slices.Index(tiles, m.selected)+1)%len(tiles)]
}

// offersNextProblem is whether `!` is one of the dashboard's keys now: while the strip
// has something on it. Asked for every bar that is measured, and so of the first tile
// that has something to say and not of the strip.
func (m Model) offersNextProblem() bool {
	if len(m.waiting) > 0 {
		return true
	}
	for i := range m.tiles {
		if _, phrases := m.tilePhrases(i); len(phrases) > 0 {
			return true
		}
	}
	return false
}

// toNextProblem is `!`, which says why where it does not move.
func (m Model) toNextProblem() Model {
	switch next := m.nextProblem(); {
	case next > 0 && next != m.selected:
		m.bringTo(next)
		m.seek(next, 0)
	case len(m.waiting) > 0 && m.callsTile() == 0:
		m.bringToCalls()
	case m.saysOfConfig():
		m.sayConfig()
	case next > 0:
		m.seek(next, 0)
		m.guide("nothing else needs attention — enter opens this tile")
	default:
		m.refuse(cmp.Or(m.quietWords(), nothingWrong))
	}
	return m
}

// nextHint is what teaches `!` at the end of the strip, "" where the key goes nowhere
// or is not the dashboard's to answer.
func (m Model) nextHint() string {
	if next := m.nextProblem(); next == 0 || next == m.selected {
		return ""
	}
	if !m.helpOffered(modeDashboard) || m.commands != nil || m.dialog != nil {
		return ""
	}
	return theme.Key.Render(bindNextProblem.display) + theme.Subtle.Render(" next")
}

// attentionCommands are the things on the strip as entries of the command list, which
// is where those it has no room for are.
//
// Named as the strip names them, a plugin's by its namespace or its id. What the plugin
// calls itself finds the entry and is not on it.
func (m Model) attentionCommands() []command {
	items := m.stripItems()
	out := make([]command, 0, len(items))
	for _, it := range items {
		if it.tile == noTile {
			out = append(out, configEntry(it))
			continue
		}
		t := m.tiles[it.tile]
		key, name := rawKey(t), strings.TrimSpace(t.cap.ID+" "+t.profile)
		if about := askedFor(t.cap, t.values); about != "" {
			name += " " + about
		}
		detail := "go to " + name
		if it.old {
			detail += ", no longer current"
		}
		whole := strings.TrimSpace(it.subject + " " + it.says)
		label := it.source + ": " + it.cut(stripForms[len(stripForms)-1].words)
		out = append(out, command{
			kind: commandOpen, label: label, detail: detail, searched: name, source: sourceTile, place: placeAttention,
			open: func(m Model) (tea.Model, tea.Cmd) { return m.toTile(key, it.nth), nil },
			item: searchItem{ID: label, Summary: whole + " " + name, Keywords: []string{"attention", "problem"}, Title: t.cap.Title},
		})
	}
	return out
}

// toTile goes to the tile of that key (rawKey) for the nth thing it says. The tile is
// not held by its place: the list the entry is of stays as it was opened, and the tiles
// do not.
func (m Model) toTile(key string, nth int) Model {
	i := slices.IndexFunc(m.tiles, func(t tile) bool { return !t.search && rawKey(t) == key })
	if i < 0 {
		m.refuse("that tile is no longer on the dashboard — nothing was selected")
		return m
	}
	m.bringTo(i)
	m.seek(i, nth)
	return m
}
