package tui

import (
	"fmt"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/view"
)

// scrollTiles is a dashboard whose tiles are not all one height: tall ones first,
// short ones after.
func scrollTiles(ids ...string) config.Dashboard {
	var tiles []config.Tile
	for _, id := range ids {
		tiles = append(tiles, config.Tile{ID: id})
	}
	return config.Dashboard{Tiles: tiles}
}

// End brings the last tile into the window, whatever is above it and however little
// room there is: the window moves by lines, so it ends where that tile does.
func TestEndSelectsATileTheWindowDraws(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	for name, dash := range map[string]config.Dashboard{
		"two tall tiles then short ones": scrollTiles("tall.info", "tall.info", "short.info", "short.info", "short.info"),
		"two mid tiles then short ones":  scrollTiles("mid.info", "mid.info", "short.info", "short.info", "short.info"),
		"tall, mid, then four short":     scrollTiles("tall.info", "mid.info", "short.info", "short.info", "short.info", "short.info"),
	} {
		for h := 12; h <= 40; h++ {
			m := filled(t, New(heightRegistry(t), dash, nil), 60, h)
			m.selectEdge(true)
			if !selectionIsWhole(m) || m.scroll > m.maxScroll() {
				t.Errorf("%s at 60x%d: end selects tile %d, which is not in the window: %s", name, h, m.selected, canvasOf(m))
				break
			}
		}
	}
}

// Shrinking the terminal is the other way to get there: the selection sits on the
// last tile of a screen that held everything, and the smaller one has to bring it into
// view, in tiles as tall as they are at the new width.
func TestShrinkingTheTerminalKeepsTheSelectionDrawn(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	// At 160 columns the six tiles share a few rows and all of them are drawn; at
	// sixty cells they are one column.
	dash := scrollTiles("tall.info", "mid.info", "short.info", "short.info", "short.info", "short.info")
	m := filled(t, New(heightRegistry(t), dash, nil), 160, 50)
	m.selectEdge(true)
	if !selectionIsWhole(m) {
		t.Fatal("the selection is not drawn at 160x50, before anything was shrunk")
	}
	for _, size := range []struct{ w, h int }{{80, 24}, {60, 24}, {60, 30}, {60, 36}, {44, 14}} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		if small := next.(Model); !selectionIsWhole(small) {
			t.Errorf("160x50 shrunk to %dx%d leaves the selection out of the window: %s", size.w, size.h, canvasOf(small))
		}
	}
}

// The wheel moves the window and not the selection, so a selection the window left
// stayed where nobody could see it, with enter, H and [ ] still acting on it. It is
// left where it is for as long as the window draws it, and goes to the nearest thing
// that is drawn when it does not.
func TestTheWheelBringsTheSelectionToTheNearestTileItDraws(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	m := filled(t, New(heightRegistry(t), scrollTiles("tall.info", "tall.info", "short.info", "short.info", "short.info"), nil), 60, 24)
	m.selected = 1
	m.clampScroll()
	if m.windowTop() != 0 || m.maxScroll() < 2*wheelStep {
		t.Fatalf("the fixture drifted: %s", canvasOf(m))
	}

	down := wheeled(t, m, tea.MouseWheelDown)
	if down.windowTop() != wheelStep || down.selected != 1 {
		t.Errorf("one notch down selects %d in window line %d, want the first tile still, %d lines on", down.selected, down.windowTop(), wheelStep)
	}
	for range 20 {
		down = wheeled(t, down, tea.MouseWheelDown)
	}
	if first := inWindow(down)[0].stop; down.windowTop() != down.maxScroll() || down.selected != first.tile || first.tile == 1 {
		t.Errorf("at the end of the canvas tile %d is selected, want the first the window draws: %s", down.selected, canvasOf(down))
	}

	// Up from the end with the selection on the last tile.
	m.selectEdge(true)
	up := m
	for range 20 {
		up = wheeled(t, up, tea.MouseWheelUp)
	}
	if drawn := inWindow(up); up.windowTop() != 0 || up.selected != drawn[len(drawn)-1].stop.tile || up.selected == 5 {
		t.Errorf("at the top of the canvas tile %d is selected, want the last the window draws: %s", up.selected, canvasOf(up))
	}

	// Of two columns it stays in the one the selection was in.
	two := filled(t, New(heightRegistry(t), scrollTiles("tall.info", "tall.info", "tall.info", "tall.info", "tall.info", "tall.info"), nil), 80, 24)
	two.selected = 2
	for range 20 {
		two = wheeled(t, two, tea.MouseWheelDown)
		if placed(t, two, two.selected).x == 0 {
			t.Fatalf("the wheel took the selection from the second column to tile %d: %s", two.selected, canvasOf(two))
		}
	}
	if two.selected == 2 {
		t.Errorf("the wheel never left the tile, so this proves nothing: %s", canvasOf(two))
	}

	// The search bar never scrolls, so nothing leaves it behind.
	bar := m
	bar.selected = 0
	if got := wheeled(t, bar, tea.MouseWheelDown); got.selected != 0 {
		t.Errorf("the wheel moved the selection off the search bar to tile %d", got.selected)
	}
}

// Whatever the wheel does from wherever the selection is, what is selected is on the
// screen, and every tile comes onto it on the way: with sections, whose headers can be
// the selection, and on a terminal with room for a few lines, where a notch of the
// usual size would go past a tile it never showed.
func TestTheWheelShowsEveryTileAndNeverLosesTheSelection(t *testing.T) {
	var tiles []config.Tile
	for i := range 8 {
		tiles = append(tiles, config.Tile{ID: "alpha.status", Profile: fmt.Sprintf("p%d", i), Section: fmt.Sprintf("s%d", i/2)})
	}
	starts := map[string]func(Model) Model{
		"the first stop": func(m Model) Model { m.selectEdge(false); return m },
		"the last tile":  func(m Model) Model { m.selectEdge(true); return m },
		"a header":       func(m Model) Model { m.selectStop(stop{header: "s1"}); return m },
	}
	for _, size := range []struct{ w, h int }{{40, 7}, {40, 8}, {40, 9}, {40, 10}, {40, 16}, {100, 8}, {100, 12}} {
		base := sectioned(t, config.Dashboard{Tiles: tiles}, size.w, size.h)
		if !base.tilesFit() {
			t.Fatalf("at %dx%d no tile is drawn, so this proves nothing", size.w, size.h)
		}
		for name, start := range starts {
			for _, button := range []tea.MouseButton{tea.MouseWheelDown, tea.MouseWheelUp} {
				m := start(base)
				m.clampScroll()
				if button == tea.MouseWheelUp {
					m.scroll = m.maxScroll()
					m.keepSelectionShown(true)
				}
				// One that starts part of the way along has some of them behind it.
				whole := m.windowTop() == 0 && button == tea.MouseWheelDown || button == tea.MouseWheelUp
				seen := map[stop]bool{}
				for {
					for _, p := range inWindow(m) {
						seen[p.stop] = true
					}
					next := wheeled(t, m, button)
					if !selectionIsShown(next) {
						t.Fatalf("%dx%d from %s, %v: %+v is selected and not on the screen: %s", size.w, size.h, name, button, next.currentStop(), canvasOf(next))
					}
					if next.windowTop() == m.windowTop() {
						break
					}
					m = next
				}
				for _, p := range base.places() {
					if whole && !seen[p.stop] {
						t.Errorf("%dx%d, %v: %+v was never on the screen: %s", size.w, size.h, button, p.stop, canvasOf(base))
					}
				}
			}
		}
	}
}

// An answer that makes a tile taller moves what is under it, and nobody pressed a key
// for that: scrolled down, the tile being read stays on the line of the screen it is
// on, whatever the ones above it come to say.
func TestAnAnswerAboveDoesNotMoveWhatIsBeingRead(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	var tiles []config.Tile
	for i := range 8 {
		tiles = append(tiles, config.Tile{ID: "short.info", Profile: fmt.Sprintf("p%d", i)})
	}
	base := filled(t, New(heightRegistry(t), config.Dashboard{Tiles: tiles}, nil), 60, 30)
	answer := func(m Model, i, lines int) Model {
		v := view.KeyValue{}
		for n := range lines {
			v.Pairs = append(v.Pairs, view.Pair{Key: fmt.Sprint("line", n), Value: "x"})
		}
		return sent(t, m, tileMsg{key: m.tiles[i].key(), idx: i, v: v})
	}
	line := func(m Model, s stop) int {
		p, _ := m.placeOf(s)
		return p.y - m.windowTop()
	}

	m := base
	m.selected = 5
	m.clampScroll()
	reading := stop{tile: 5}
	before := line(m, reading)
	if m.windowTop() == 0 {
		t.Fatalf("the window is not scrolled, so this proves nothing: %s", canvasOf(m))
	}
	// The three that grow are above the selected one, one of them on the screen.
	for _, i := range []int{1, 3, 4} {
		m = answer(m, i, 7)
		if got := line(m, reading); got != before {
			t.Errorf("tile %d grew and the selected one went from line %d of the screen to %d: %s", i, before, got, canvasOf(m))
		}
	}

	// On the search bar, what is read is what the window starts with.
	m = onSearchLine(base)
	m.scroll = 4
	top := inWindow(m)[1].stop
	before = line(m, top)
	if m = answer(m, 1, 7); line(m, top) != before {
		t.Errorf("the first tile grew and the window that starts under it moved from line %d to %d: %s", before, line(m, top), canvasOf(m))
	}

	// A window the wheel left on part of the selected tile is not pulled back to all of
	// it by a tile that merely answers.
	m = answer(base, 1, 7)
	m.selected = 1
	m.clampScroll()
	m = wheeled(t, m, tea.MouseWheelDown)
	if m.selected != 1 || m.windowTop() == 0 {
		t.Fatalf("one notch does not leave the window on part of the selected tile: %s", canvasOf(m))
	}
	if got := answer(m, 7, 1).windowTop(); got != m.windowTop() {
		t.Errorf("an answer moved the window from line %d to %d", m.windowTop(), got)
	}

	// At the top it stays at the top, and a selected tile that was whole is whole.
	m = base
	m.selected = 2
	m.clampScroll()
	if m = answer(m, 1, 7); m.windowTop() != 0 || !selectionIsWhole(m) {
		t.Errorf("the first tile grew, and the window at the top: %s", canvasOf(m))
	}
	m = base
	m.selected = 4
	m.clampScroll()
	m.scroll = 0
	if !selectionIsWhole(m) {
		t.Fatalf("four short tiles do not fit: %s", canvasOf(m))
	}
	if m = answer(m, 1, 7); !selectionIsWhole(m) {
		t.Errorf("the first tile grew and pushed the selected one out of the window: %s", canvasOf(m))
	}
}
