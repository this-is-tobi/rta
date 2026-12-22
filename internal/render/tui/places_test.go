package tui

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/view"
)

// tileAt is the tile a click on a cell of the screen lands on, the search bar being
// tile zero, and -1 for a click on none.
func (m Model) tileAt(x, y int) int {
	s, ok := m.stopAt(x, y)
	if !ok || s.header != "" {
		return -1
	}
	return s.tile
}

// placed is where tile i is on the canvas, which it has to be on.
func placed(t *testing.T, m Model, i int) place {
	t.Helper()
	p, ok := m.placeOf(stop{tile: i})
	if !ok {
		t.Fatalf("tile %d is not on the canvas: %s", i, canvasOf(m))
	}
	return p
}

// inWindow is what the window draws, in the order it is read.
func inWindow(m Model) []place { return slices.Collect(m.window()) }

// selectionIsShown is whether the window draws what is selected, whole or cut, which is
// what the selected tile's border, the footer's keys and enter all take for granted.
func selectionIsShown(m Model) bool { return m.selected == 0 || m.isShown(m.currentStop()) }

// selectionIsWhole is whether the window draws all of what is selected, or as much of
// it as there is room for.
func selectionIsWhole(m Model) bool {
	p, ok := m.placeOf(m.currentStop())
	if !ok {
		return m.selected == 0
	}
	top, room := m.windowTop(), m.tilesRoom()
	return p.y >= top && p.y+min(p.h, room) <= top+room
}

// canvasOf is the model's window and places as a line a stop, for a test that failed.
func canvasOf(m Model) string {
	return fmt.Sprintf("window %d+%d of %d", m.windowTop(), m.tilesRoom(), m.canvasHeight()) + canvasPlaces(m)
}

func canvasPlaces(m Model) string {
	out := ""
	for _, p := range m.places() {
		out += fmt.Sprintf("\n%+v at %d,%d, %dx%d", p.stop, p.x, p.y, p.w, p.h)
	}
	return out
}

func wheeled(t *testing.T, m Model, button tea.MouseButton) Model {
	t.Helper()
	return sent(t, m, tea.MouseWheelMsg{Button: button})
}

// randomDashboard is an arrangement nobody would write and the file allows: tiles in
// sections and in none, of any width and height, some of the sections folded.
func randomDashboard(r *rand.Rand) config.Dashboard {
	pick := func(from ...int) int { return from[r.IntN(len(from))] }
	names := []string{"", "", "", "one", "two", "three"}
	dash := config.Dashboard{Width: pick(0, 0, 0, 4, 6), Height: pick(0, 0, 0, 0, 0, 9), Sections: map[string]config.DashboardSection{}}
	for _, name := range names[3:] {
		dash.Sections[name] = config.DashboardSection{Collapsed: r.IntN(4) == 0, Width: pick(0, 0, 3, 6, 12)}
	}
	for i := range 1 + r.IntN(14) {
		dash.Tiles = append(dash.Tiles, config.Tile{
			ID: "alpha.status", Profile: fmt.Sprintf("p%d", i), Section: names[r.IntN(len(names))],
			Width: pick(0, 0, 0, 0, 3, 4, 5, 6, 8, 12), Height: pick(0, 0, 0, 0, 0, 0, 5, 14, 40),
		})
	}
	return dash
}

// linesOf is an answer of n lines.
func linesOf(n int) view.View {
	v := view.KeyValue{}
	for i := range n {
		v.Pairs = append(v.Pairs, view.Pair{Key: fmt.Sprint("line", i), Value: "x"})
	}
	return v
}

// answeredBy is m once tile i has answered v.
func answeredBy(t *testing.T, m Model, i int, v view.View) Model {
	t.Helper()
	return sent(t, m, tileMsg{key: m.tiles[i].key(), idx: i, v: v})
}

// randomAnswers is m once each of its tiles but a few has answered something of any
// length.
func randomAnswers(t *testing.T, r *rand.Rand, m Model) Model {
	t.Helper()
	for i := 1; i < len(m.tiles); i++ {
		if r.IntN(12) > 0 {
			m = answeredBy(t, m, i, linesOf(r.IntN(30)))
		}
	}
	return m
}

// canvasSizes are the terminals the canvas is tried on, down to one with room for a
// few lines of one tile, which is less than any the frames are taken at.
var canvasSizes = []struct{ w, h int }{{30, 7}, {60, 9}, {90, 12}, {80, 24}, {130, 30}, {200, 50}}

// overCanvases runs try on arrangements and answers nobody chose, at every size, and
// the same ones each time.
func overCanvases(t *testing.T, try func(t *testing.T, name string, m Model)) {
	t.Helper()
	for seed := range uint64(6) {
		for _, size := range canvasSizes {
			r := rand.New(rand.NewPCG(seed, 1))
			m := randomAnswers(t, r, sizedModel(t, sectioned(t, randomDashboard(r), size.w, size.h), size.w, size.h))
			if !m.tilesFit() {
				t.Fatalf("no tile is drawn at %dx%d", size.w, size.h)
			}
			try(t, fmt.Sprintf("seed %d at %dx%d", seed, size.w, size.h), m)
		}
	}
}

// Every cell of the screen that a box is drawn on is a click on that box, and every
// other cell under the search is a click on nothing. The boxes never overlap, on the
// canvas or on the screen, wherever the window is.
func TestAClickLandsOnTheBoxDrawnUnderIt(t *testing.T) {
	overCanvases(t, func(t *testing.T, name string, m Model) {
		places := m.places()
		for i, p := range places {
			if p.x < 0 || p.x+p.w > m.width || p.y < 0 || p.w < 1 || p.h < 1 {
				t.Fatalf("%s: %+v is outside the canvas: %s", name, p, canvasOf(m))
			}
			for _, q := range places[:i] {
				if p.x < q.x+q.w && q.x < p.x+p.w && p.y < q.bottom() && q.y < p.bottom() {
					t.Fatalf("%s: %+v and %+v overlap: %s", name, p.stop, q.stop, canvasOf(m))
				}
			}
		}
		for _, at := range []int{0, 1, 2, m.maxScroll() / 2, m.maxScroll() - 1, m.maxScroll()} {
			m.scroll = max(at, 0)
			assertWholeFrame(t, fmt.Sprintf("%s from line %d", name, m.scroll), m, m.width, m.height)
			m, room := m.withLayout(), m.tilesRoom()
			owner := make([]stop, m.width*room)
			for _, p := range inWindow(m) {
				if p.y < 0 || p.bottom() > room {
					t.Fatalf("%s: %+v is drawn outside the window: %s", name, p, canvasOf(m))
				}
				for y := p.y; y < p.bottom(); y++ {
					for x := p.x; x < p.x+p.w; x++ {
						owner[y*m.width+x] = p.stop
					}
				}
			}
			for y := range room {
				for x := range m.width {
					want := owner[y*m.width+x]
					got, ok := m.stopAt(x, m.gridTop()+y)
					if got != want || ok != (want != stop{}) {
						t.Fatalf("%s: a click at (%d, %d) of the window from line %d lands on %+v, %v, and %+v is drawn there", name, x, y, m.scroll, got, ok, want)
					}
				}
			}
		}
	})
}

// Every tile and every header that is on the canvas can be selected with tab and with
// the arrows, forward and back, and is on the screen when it is.
func TestTheKeysReachEveryPlaceAndKeepItOnTheScreen(t *testing.T) {
	overCanvases(t, func(t *testing.T, name string, m Model) {
		m.selected, m.header, m.scroll, m.goalCol = 0, "", 0, 0
		var all []stop
		for _, p := range m.places() {
			all = append(all, p.stop)
		}
		walk := func(m Model, key tea.KeyPressMsg) (Model, []stop) {
			var seen []stop
			for {
				next := sent(t, m, key)
				if next.currentStop() == m.currentStop() {
					return next, seen
				}
				m = next
				if !selectionIsWhole(m) || !selectionIsShown(m) {
					t.Fatalf("%s: %s selects %+v, which is not in the window: %s", name, key, m.currentStop(), canvasOf(m))
				}
				seen = append(seen, m.currentStop())
			}
		}
		end, seen := walk(m, tea.KeyPressMsg{Code: tea.KeyTab})
		if !slices.Equal(seen, all) {
			t.Fatalf("%s: tab walks %v, want %v", name, seen, all)
		}
		_, back := walk(end, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		if want := append([]stop{{}}, all[:len(all)-1]...); !slices.Equal(back, reversed(want)) {
			t.Fatalf("%s: shift+tab walks %v, want %v", name, back, reversed(want))
		}

		// Down each column from the top, and up from its end: between them they pass
		// through every place there is, and only ever go the way they were sent.
		reached := map[stop]bool{}
		for track := range config.GridTracks {
			if !slices.ContainsFunc(m.places(), func(p place) bool { return p.track == track }) {
				continue
			}
			down := m
			down.goalCol = track
			down.selected = 0
			first, ok := beside(m.places(), place{y: -1}, track, false)
			if !ok {
				continue
			}
			down.selectStop(first.stop)
			down.clampScroll()
			reached[first.stop] = true
			bottom, seen := walk(down, tea.KeyPressMsg{Code: tea.KeyDown})
			y := first.y
			for _, s := range seen {
				p, _ := m.placeOf(s)
				if p.y <= y || !p.takes(track) {
					t.Fatalf("%s: down in track %d goes to %+v: %s", name, track, p, canvasOf(m))
				}
				y, reached[s] = p.y, true
			}
			top, up := walk(bottom, tea.KeyPressMsg{Code: tea.KeyUp})
			if want := append([]stop{{}, first.stop}, seen...); !slices.Equal(up, reversed(want[:len(want)-1])) || top.selected != 0 {
				t.Fatalf("%s: up track %d walks %v, want %v back: %s", name, track, up, want, canvasOf(m))
			}
		}
		if len(reached) != len(all) {
			t.Fatalf("%s: up and down reach %v of %v: %s", name, slices.Collect(maps.Keys(reached)), all, canvasOf(m))
		}
	})
}

func reversed(s []stop) []stop {
	s = slices.Clone(s)
	slices.Reverse(s)
	return s
}

// The wheel shows every place on its way down and on its way back, and what is selected
// is on the screen after every notch of it.
func TestTheWheelShowsEveryPlace(t *testing.T) {
	overCanvases(t, func(t *testing.T, name string, m Model) {
		m.selectEdge(false)
		m.scroll = 0
		for _, button := range []tea.MouseButton{tea.MouseWheelDown, tea.MouseWheelUp} {
			seen := map[stop]bool{}
			for {
				for _, p := range inWindow(m) {
					seen[p.stop] = true
				}
				next := wheeled(t, m, button)
				if !selectionIsShown(next) {
					t.Fatalf("%s, %v: %+v is selected and not on the screen: %s", name, button, next.currentStop(), canvasOf(next))
				}
				if next.windowTop() == m.windowTop() {
					break
				}
				m = next
			}
			for _, p := range m.places() {
				if !seen[p.stop] {
					t.Fatalf("%s, %v: %+v was never on the screen: %s", name, button, p.stop, canvasOf(m))
				}
			}
		}
	})
}

// What passes through the screen moves the window over the tiles and never the tiles:
// the search that opens, a word in the footer, the line that says a call is waiting and
// the selection, whose keys can take the footer to a second line.
func TestWhatPassesThroughTheScreenLeavesTheTilesAlone(t *testing.T) {
	overCanvases(t, func(t *testing.T, name string, m Model) {
		want := canvasPlaces(m)
		for what, passing := range map[string]func(Model) Model{
			"the search opens":  func(m Model) Model { m.searchEditing, m.query = true, "a"; return m },
			"the footer speaks": func(m Model) Model { m.flash = "saved the new order"; return m },
			"a call waits":      func(m Model) Model { return learn(t, m, oneCall()) },
			"end is pressed":    func(m Model) Model { m.selectEdge(true); return m },
			"the wheel turns":   func(m Model) Model { return wheeled(t, m, tea.MouseWheelDown) },
		} {
			if got := passing(m); canvasPlaces(got) != want {
				t.Errorf("%s: once %s the canvas is %s\nand was%s", name, what, canvasOf(got), want)
			}
		}
	})
}
