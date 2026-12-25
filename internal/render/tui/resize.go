package tui

import (
	"fmt"
	"slices"

	"github.com/this-is-tobi/rta/internal/config"
)

// { and } on the dashboard, which make the selected tile narrower and wider.

// tileSpans are the widths the keys go through, the ones a row can be made of: the third
// and the half of it, what is beside each of them, and the whole. The grid has every
// twelfth (config.GridTracks), and one written in the file is kept until a key moves it.
var tileSpans = []int{3, 4, 6, 8, 9, config.GridTracks}

// spanWords is a width as a person says it.
func spanWords(span int) string {
	switch span {
	case 3:
		return "a quarter of the row"
	case 4:
		return "a third of the row"
	case 6:
		return "half the row"
	case 8:
		return "two thirds of the row"
	case 9:
		return "three quarters of the row"
	case config.GridTracks:
		return "the whole row"
	}
	return fmt.Sprintf("%d twelfths of the row", span)
}

// nextSpan is the width a step of 1 or -1 goes to from span, and 0 at the end of them.
//
// Only one that leaves a tile room beside it, or takes the whole row: two thirds of 80
// cells is a tile with a hole next to it, which the row then gives it (rowSpans), so the
// key would move the number in the file and nothing on the screen.
func (m Model) nextSpan(span, step int) int {
	floor := m.minTracks()
	here := slices.DeleteFunc(slices.Clone(tileSpans), func(n int) bool {
		return n < floor || n < config.GridTracks && config.GridTracks-n < floor
	})
	if step < 0 {
		slices.Reverse(here)
	}
	for _, n := range here {
		if (n-span)*step > 0 {
			return n
		}
	}
	return 0
}

// resizeSelected makes the selected tile a step wider or narrower and writes the width
// to its entry, from the width it is drawn at: what a person makes wider is what is in
// front of them, whoever states it.
//
// **An automatic tile is given an entry.** The file has no line for one, and an `add:`
// entry of its key is the tile, in its place (joinTiles), which is what `rta dashboard
// add <capability> --width` writes. It is said, since H on it then takes the entry out
// and p no longer has the tile.
//
// The panels an entry expanded into are as wide as the entry says, all of them.
func (m *Model) resizeSelected(step int) string {
	if m.selected < 0 && m.header != "" {
		m.refuse(bindSize.display + " size one tile at a time — select a tile under " + sectionLabel(m.header))
		return m.flash
	}
	if m.selected < 1 || m.selected >= len(m.tiles) {
		return ""
	}
	t, now := m.tiles[m.selected], m.span(m.selected)
	next := m.nextSpan(now, step)
	if next == 0 {
		end := "the widest a tile is"
		if step < 0 {
			end = "the narrowest a tile is on this terminal"
		}
		return m.refused(t.entryKey() + " has " + spanWords(now) + ", " + end)
	}

	was := m.aboutTile(m.selected)
	subject, verb := t.entryKey(), " takes "
	if t.expanded {
		subject = "each panel of " + subject
	}
	was.offer, was.done = "give "+t.entryKey()+" "+spanWords(now)+" again", subject+verb+spanWords(now)+" again"
	switch t.source {
	case tileStated:
		m.dash.Tiles = widened(m.dash.Tiles, t, next)
	case tileAdded:
		m.dash.Add = widened(m.dash.Add, t, next)
	default:
		m.dash.Add = append(m.dash.Add, config.Tile{ID: t.cap.ID, Width: next})
	}
	err := m.save(was)
	m.rebuildTiles()
	m.selectChanged(was)

	said := subject + verb + spanWords(next)
	if err != nil {
		return m.refused("not saved: " + said + " (this session only: " + err.Error() + ")")
	}
	forms := []string{said}
	if p, ok := m.placeOf(m.currentStop()); ok && next < config.GridTracks && p.span == config.GridTracks {
		forms = append([]string{said + " · alone on it, so drawn over all of it"}, forms...)
	}
	if t.source == tileAuto {
		entry := said + " · its own entry in the config now"
		forms = append([]string{entry + ", in place of the automatic tile, and " + bindUndo.display + " takes it out again", entry}, forms...)
	}
	return m.fitting(forms...)
}

// widened is entries with the one the tile t was built from at that width.
func widened(entries []config.Tile, t tile, width int) []config.Tile {
	i := entryOf(entries, t)
	if i < 0 {
		return entries
	}
	entries = slices.Clone(entries)
	entries[i].Width = width
	return entries
}
