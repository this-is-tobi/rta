package tui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
)

func frameLines(m Model) []string {
	return strings.Split(plain(m.View().Content), "\n")
}

// The search box with room for three results sat on the landing screen at all
// times, and on an 80x24 terminal its four empty lines were what kept the tiles
// that matter off the first screen. Idle it is one line that says it is there;
// it opens to the box when it takes the keyboard and closes when it is left.
func TestAnIdleSearchIsOneLineAndOpensToTheBox(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	m := New(heightRegistry(t), config.Dashboard{Tiles: []config.Tile{{ID: "short.info"}}}, nil)
	m = filled(t, m, 80, 30)

	const row = stripRow + 1 // the search is under the strip
	idle := frameLines(m)
	if !strings.Contains(idle[row], "press / to search") {
		t.Errorf("the line under the strip does not say how to search: %q", idle[row])
	}
	if !strings.HasPrefix(idle[row+1], "╭") {
		t.Errorf("the first tile does not start right under the one-line search: %q", idle[row+1])
	}
	if strings.Contains(strings.Join(idle, "\n"), "⌕ search") {
		t.Errorf("the idle search draws its box:\n%s", strings.Join(idle, "\n"))
	}
	if got := m.tileAt(5, row); got != 0 {
		t.Errorf("a click on the one-line search lands on tile %d, want the search (0)", got)
	}
	if got := m.tileAt(5, row+1); got != 1 {
		t.Errorf("a click on the first tile's border lands on tile %d, want 1", got)
	}

	m = press(t, m, "/")
	open := frameLines(m)
	if !strings.Contains(open[row], "⌕ search") {
		t.Errorf("the box did not open when the search took the keyboard: %q", open[row])
	}
	if !strings.HasPrefix(open[row+m.searchTileHeight()], "╭") {
		t.Errorf("the first tile is not under the open box (%d lines): %q", m.searchTileHeight(), open[row+m.searchTileHeight()])
	}
	if got := m.tileAt(5, row+m.searchTileHeight()); got != 1 {
		t.Errorf("a click under the open box lands on tile %d, want 1", got)
	}

	m = press(t, m, "esc")
	closed := frameLines(m)
	if !strings.Contains(closed[row], "press / or enter to search") || !strings.HasPrefix(closed[row+1], "╭") {
		t.Errorf("leaving the search did not give its lines back:\n%s", strings.Join(closed, "\n"))
	}

	m = press(t, m, "down")
	if away := frameLines(m); !strings.Contains(away[row], "press / to search") {
		t.Errorf("with a tile selected the line does not say that a letter is its command: %q", away[row])
	}
}

// The first screen is the point of the dashboard, and a short terminal is where
// a newcomer is most likely to open it. On 80x24 the machine, the agents, the
// grants and the network are all there, and they are the first four of its tiles.
func TestTheLandingDashboardShowsFourTilesOnEightyByTwentyFour(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	m, _ := realModel(t, 80, 24)
	m = filled(t, m, 80, 24)
	frame := frameLines(m)
	if len(frame) > 24 {
		t.Fatalf("the frame is %d lines on a 24-line terminal", len(frame))
	}
	var titles []string
	for _, line := range frame {
		// The id is the one word of a head with a dot in it, whatever the tile has
		// room to say beside it.
		for _, head := range strings.Split(line, "╭─ ")[1:] {
			name, _, _ := strings.Cut(head, " ─")
			titles = append(titles, slices.DeleteFunc(strings.Fields(name), func(word string) bool {
				return !strings.Contains(word, ".")
			})...)
		}
	}
	for i, want := range []string{"sys.overview", "agent.overview", "grant.list", "net.overview"} {
		if got := m.tiles[i+1].cap.ID; got != want {
			t.Errorf("tile %d is %s, want %s", i+1, got, want)
		}
		if !slices.Contains(titles, want) {
			t.Errorf("the first screen shows %v and not %s:\n%s", titles, want, strings.Join(frame, "\n"))
		}
	}
}

// A tile takes no more than half the room, so a column shows two of them: at a cap of
// its own the first took more than half of a terminal 24 lines high and the second did
// not fit. Two cut at "… 18 more" show twice the tiles of one drawn whole, and enter
// opens the rest of either.
func TestAShortTerminalShowsTwoTilesInAColumn(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	tiles := make([]config.Tile, 4)
	for i := range tiles {
		tiles[i] = config.Tile{ID: "tall.info"}
	}
	m := New(heightRegistry(t), config.Dashboard{Tiles: tiles}, nil)

	m = filled(t, m, 80, 24)
	short := plain(m.View().Content)
	if got := strings.Count(short, "╭"); got != 4 {
		t.Errorf("a 24-line terminal shows %d tiles of four tall ones, want all 4:\n%s", got, short)
	}
	if got := strings.Count(short, " more "); got != 4 {
		t.Errorf("%d tiles say how much more there is, want 4:\n%s", got, short)
	}

	// One shorter still gives each of them less than the cap, and the second is a line past
	// the screen at most, where the footer needs both of its lines.
	m = filled(t, m, 60, 20)
	if first, second := placed(t, m, 1), placed(t, m, 2); first.h >= tileHeight || second.bottom() > m.tilesRoom()+1 {
		t.Errorf("a 20-line terminal does not hold two tall tiles: %s", canvasOf(m))
	}

	// A tall one has lines to spare, and the tiles that are cut take them.
	m = filled(t, m, 80, 60)
	tall := plain(m.View().Content)
	for i, want := range map[int]int{1: tileMostHeight, 2: tileMostHeight, 3: tileMostHeight, 4: tileMostHeight} {
		if got := placed(t, m, i).h; got != want {
			t.Errorf("on a 60-line terminal tile %d is %d lines, want %d", i, got, want)
		}
	}
	if got := strings.Count(tall, "╭"); got != 4 {
		t.Errorf("a 60-line terminal shows %d tiles, want 4:\n%s", got, tall)
	}
}

// The geometry the idle search line, the capped tiles and the glanced tables
// all lean on has to hold at every size, not at the three the tests above name:
// a frame never taller than the terminal, the footer kept where there is room
// for it, and no tile drawn with a border that does not close or in any other
// place than a click finds it. Answers are taken
// once from the real tiles and delivered to a model at each size, so the sweep
// is of the layout and not of how fast sys.overview reads the machine.
func TestTheLandingDashboardHoldsTogetherAtEverySize(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	_, reg := realModel(t, 100, 40)
	seed := filled(t, New(reg, config.Dashboard{}, nil), 100, 40)
	answers := map[string]tileMsg{}
	for i, tl := range seed.tiles {
		if !tl.search {
			answers[tl.key()] = tileMsg{key: tl.key(), idx: i, v: seed.tileReturned(i), err: tl.err}
		}
	}
	for _, searching := range []bool{false, true} {
		for w := 40; w <= 200; w += 20 {
			for h := 8; h <= 60; h += 4 {
				m := New(reg, config.Dashboard{}, nil)
				next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
				m = next.(Model)
				for i, tl := range m.tiles {
					if msg, ok := answers[tl.key()]; ok {
						msg.idx = i
						next, _ = m.Update(msg)
						m = next.(Model)
					}
				}
				if searching {
					m = press(t, m, "/")
				}
				frame := frameLines(m)
				where := fmt.Sprintf("%dx%d searching=%v", w, h, searching)
				if len(frame) > h {
					t.Errorf("%s: the frame is %d lines", where, len(frame))
				}
				if h >= 9 && !strings.Contains(strings.Join(frame, "\n"), "ctrl+k commands") {
					t.Errorf("%s: the footer is gone", where)
				}
				if m.tilesFit() {
					assertWholeFrame(t, where, m, w, h)
				}
			}
		}
	}
}
