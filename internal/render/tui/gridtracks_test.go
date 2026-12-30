package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The grid is twelve tracks wide and a tile is some number of them. These hold
// what that has to be to read like the grid it replaced where nothing is stated,
// and like a web grid where something is.

// With nothing stated the dashboard is the columns it always was: two from 80
// cells, three from 120, four from 160, one below 80, and never past four.
func TestWithNoWidthStatedTheTerminalMakesTheColumns(t *testing.T) {
	for width, columns := range map[int]int{60: 1, 79: 1, 80: 2, 119: 2, 120: 3, 160: 4, 240: 4} {
		m := sectioned(t, config.Dashboard{Tiles: []config.Tile{
			{ID: "alpha.status"}, {ID: "beta.status"}, {ID: "gamma.status"}, {ID: "delta.status"}, {ID: "epsilon.status"},
		}}, width, 60)
		if got := len(m.tileRows()[0].cells); got != columns {
			t.Errorf("%d cells draw %d tiles to a row, want %d", width, got, columns)
		}
	}
}

// A row that is not cut short by the end of the tiles is exactly the screen wide
// however the tracks divide into cells, and tiles of one width differ by no more than
// a cell: the remainder falls at the right edge and not in the middle of the row.
func TestEveryRowIsExactlyTheScreenWideAtEveryWidth(t *testing.T) {
	made := sectioned(t, config.Dashboard{Width: 4, Tiles: []config.Tile{
		{ID: "alpha.status"}, {ID: "beta.status"}, {ID: "gamma.status", Width: 8},
		{ID: "delta.status", Width: 3}, {ID: "epsilon.status", Width: 9}, {ID: "zeta.status", Width: 12},
	}}, 80, 60)
	for width := 40; width <= 250; width++ {
		m := sizedModel(t, made, width, 60)
		for r, row := range m.tileRows() {
			total := len(row.cells) - 1
			for _, i := range row.cells {
				total += placed(t, m, i).w
			}
			if total != width {
				t.Fatalf("%d cells: row %d draws %d", width, r, total)
			}
		}
	}
}

// Tiles of one width differ by a cell at most.
func TestTilesOfOneWidthAreAsAlikeAsTheirCellsAllow(t *testing.T) {
	for width := 80; width <= 250; width += 7 {
		m := sectioned(t, config.Dashboard{Width: 3, Tiles: []config.Tile{
			{ID: "alpha.status"}, {ID: "beta.status"}, {ID: "gamma.status"}, {ID: "delta.status"},
		}}, width, 60)
		lo, hi := 1<<30, 0
		for _, i := range m.tileRows()[0].cells {
			w := placed(t, m, i).w
			lo, hi = min(lo, w), max(hi, w)
		}
		if hi-lo > 1 {
			t.Errorf("%d cells: four quarters are %d to %d wide", width, lo, hi)
		}
	}
}

// A width the tile's own entry states is a demand, and the screen's or a section's
// is a default that a capability's own minimum beats.
func TestADefaultWidthYieldsToACapabilitysMinimumAndADemandDoesNot(t *testing.T) {
	m := sectioned(t, config.Dashboard{
		Width:    3,
		Sections: map[string]config.DashboardSection{"wide": {Width: 6}},
		Tiles: []config.Tile{
			{ID: "alpha.status"},
			{ID: "beta.status", Section: "wide"},
			{ID: "gamma.status", Section: "wide", Width: 4},
		},
	}, 160, 60)
	for i, want := range map[int]int{1: 3, 2: 6, 3: 4} {
		if got := m.span(i); got != want {
			t.Errorf("tile %d is %d twelfths, want %d", i, got, want)
		}
	}
	m.tiles[1].cap.MinWidth = 100 // wants more than a quarter of 160 cells
	if got := m.span(1); got != 8 {
		t.Errorf("a quarter of 160 cells under a capability that needs 100 is %d twelfths, want the 8 that fit", got)
	}
	m.tiles[1].widthFrom = fromTile // the same width, asked for by the tile itself
	if got := m.span(1); got != 3 {
		t.Errorf("a width the tile asked for is %d twelfths, want the 3 it said", got)
	}
}

// A width no terminal could draw is read as the least that it can, so one file
// holds on a small terminal: a quarter is not twenty cells.
func TestAWidthTooNarrowForTheTerminalIsTheLeastThatReads(t *testing.T) {
	m := sectioned(t, config.Dashboard{Width: 3, Tiles: []config.Tile{{ID: "alpha.status"}, {ID: "beta.status"}}}, 80, 60)
	if got := m.span(1); got != 6 {
		t.Errorf("a quarter on 80 cells is %d twelfths, want half", got)
	}
	for _, i := range []int{1, 2} {
		if w := placed(t, m, i).w; w < minTileCells {
			t.Errorf("tile %d is %d cells wide, under the %d no tile is drawn at", i, w, minTileCells)
		}
	}
	// Narrower than a tile can be: one whole row.
	tiny := sectioned(t, config.Dashboard{Width: 3, Tiles: []config.Tile{{ID: "alpha.status"}, {ID: "beta.status"}}}, 30, 60)
	if got := tiny.span(1); got != config.GridTracks {
		t.Errorf("on 30 cells a tile is %d twelfths, want the whole row", got)
	}
}

// Tiles that state a width the terminal cannot draw are as many to a row as leaves none of
// them alone on the last one, where there is such a number: four quarters are two rows of
// two on 120 cells, and not three and one.
func TestTilesTooWideForTheirRowFoldEvenly(t *testing.T) {
	names := []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta"}
	tiles := func(widths ...int) config.Dashboard {
		var dash config.Dashboard
		for i, w := range widths {
			dash.Tiles = append(dash.Tiles, config.Tile{ID: names[i] + ".status", Section: "one", Width: w})
		}
		return dash
	}
	bySection := func(n int) config.Dashboard {
		dash := tiles(make([]int, n)...)
		dash.Sections = map[string]config.DashboardSection{"one": {Width: 3}}
		return dash
	}
	for name, c := range map[string]struct {
		dash  config.Dashboard
		width int
		want  string
	}{
		"four quarters that fit":        {tiles(3, 3, 3, 3), 160, "#one [1 2 3 4]"},
		"four quarters":                 {tiles(3, 3, 3, 3), 120, "#one [1 2] [3 4]"},
		"four, of the section's width":  {bySection(4), 120, "#one [1 2] [3 4]"},
		"four on a small terminal":      {tiles(3, 3, 3, 3), 80, "#one [1 2] [3 4]"},
		"four on a smaller one":         {tiles(3, 3, 3, 3), 60, "#one [1] [2] [3] [4]"},
		"three quarters fill a row":     {tiles(3, 3, 3), 120, "#one [1 2 3]"},
		"two under two halves":          {tiles(6, 6, 3, 3), 120, "#one [1 2] [3 4]"},
		"six fill two":                  {tiles(3, 3, 3, 3, 3, 3), 120, "#one [1 2 3] [4 5 6]"},
		"five, which nothing divides":   {tiles(3, 3, 3, 3, 3), 120, "#one [1 2 3] [4 5]"},
		"six sixths":                    {tiles(2, 2, 2, 2, 2, 2), 160, "#one [1 2 3] [4 5 6]"},
		"quarters over halves":          {tiles(3, 3, 3, 3, 6, 6), 120, "#one [1 2] [3 4] [5 6]"},
		"two quarters beside a half":    {tiles(3, 3, 6), 160, "#one [1 2 3]"},
		"three thirds, two at the most": {tiles(4, 4, 4), 80, "#one [1 2] [3]"},
	} {
		if got := shape(sectioned(t, c.dash, c.width, 60)); got != c.want {
			t.Errorf("%s, on %d cells: %s, want %s", name, c.width, got, c.want)
		}
	}
	// Under halves two quarters are halves, with no hole beside them.
	m := sectioned(t, tiles(6, 6, 3, 3), 120, 60)
	if above, under := placed(t, m, 2), placed(t, m, 4); above.x != under.x || above.w != under.w {
		t.Errorf("a half is %+v and the quarter under it %+v", above, under)
	}
	// The tiles of another section are another row, whatever they state.
	apart := tiles(3, 3, 3, 3)
	apart.Tiles[3].Section = "two"
	if got := shape(sectioned(t, apart, 120, 60)); got != "#one [1 2 3] #two [4]" {
		t.Errorf("three quarters and one of another section: %s", got)
	}
}

// Halves, thirds and the rest are sentences of widths that add to twelve.
func TestWidthsThatAddToTwelveShareARow(t *testing.T) {
	m := sectioned(t, config.Dashboard{Tiles: []config.Tile{
		{ID: "alpha.status", Width: 4}, {ID: "beta.status", Width: 8},
		{ID: "gamma.status", Width: 3}, {ID: "delta.status", Width: 3}, {ID: "epsilon.status", Width: 6},
	}}, 160, 60)
	if got := shape(m); got != "[1 2] [3 4 5]" {
		t.Fatalf("rows = %s", got)
	}
	if a, b := placed(t, m, 1).w, placed(t, m, 2).w; a*2 > b || b > a*2+3 {
		t.Errorf("a third and two thirds are %d and %d cells", a, b)
	}
}

// A row a wide tile closed early shares the rest out, and the share is even. So does
// the only row there is, of a dashboard or of a section.
func TestAShortRowSharesWhatIsLeftEvenly(t *testing.T) {
	m := sectioned(t, config.Dashboard{Tiles: []config.Tile{
		{ID: "alpha.status"}, {ID: "beta.status"}, {ID: "gamma.status", Width: 12},
		{ID: "delta.status", Section: "two"}, {ID: "epsilon.status", Section: "two"},
	}}, 132, 60) // three to a row
	if got := shape(m); got != "[1 2] [3] #two [4 5]" {
		t.Fatalf("rows = %s", got)
	}
	for _, row := range [][]int{{1, 2}, {4, 5}} {
		if a, b := placed(t, m, row[0]).w, placed(t, m, row[1]).w; a+1+b != 132 || a-b > 1 || b-a > 1 {
			t.Errorf("the two tiles of the row %v are %d and %d cells, want the 132 shared evenly", row, a, b)
		}
	}
}

// The last row of several is short because the tiles ran out, and its tiles stay as
// wide as the ones above them, in the same columns: one line about a clock was drawn
// over the whole of a wide screen for being the last. What the widths leave over where
// they do not add to twelve is shared as it is in the rows above, so the columns go on
// lining up.
func TestTheLastRowOfSeveralIsNotStretched(t *testing.T) {
	tiles := func(widths ...int) (out []config.Tile) {
		for i, w := range widths {
			out = append(out, config.Tile{ID: "alpha.status", Profile: string(rune(97 + i)), Width: w})
		}
		return out
	}
	for name, c := range map[string]struct {
		screen int
		tiles  []config.Tile
		// spans are the tracks each tile is drawn over.
		spans []int
	}{
		"one left of three to a row":    {132, tiles(0, 0, 0, 0), []int{4, 4, 4, 4}},
		"two left of four to a row":     {200, tiles(0, 0, 0, 0, 0, 0), []int{3, 3, 3, 3, 3, 3}},
		"widths that leave two tracks":  {200, tiles(5, 5, 5, 5, 5), []int{6, 6, 6, 6, 6}},
		"a last row as full as it gets": {200, tiles(12, 5, 5), []int{12, 6, 6}},
		"room for no other tile":        {80, tiles(12, 8), []int{12, 12}},
		"room for a narrower tile":      {200, tiles(12, 8), []int{12, 8}},
		"a wider one after another":     {120, tiles(0, 0, 0, 0, 6), []int{4, 4, 4, 4, 6}},
		"two widths and three tracks":   {120, tiles(0, 0, 0, 5, 4), []int{4, 4, 4, 5, 4}},
		"all of them on one row":        {200, tiles(0, 0), []int{6, 6}},
	} {
		m := sectioned(t, config.Dashboard{Tiles: c.tiles}, c.screen, 60)
		for i, want := range c.spans {
			if got := placed(t, m, i+1); got.span != want {
				t.Errorf("%s: tile %d is over %d tracks, want %d: %s", name, i+1, got.span, want, canvasOf(m))
			}
		}
	}
}

// `height:` is the height of the tile that states it and of no other, whatever the
// tile has to say and whatever room is left under it.
func TestAStatedHeightIsThatTilesAlone(t *testing.T) {
	build := func(tall, other int) Model {
		m := New(heightRegistry(t), config.Dashboard{Width: 6, Tiles: []config.Tile{
			{ID: "tall.info", Height: tall}, {ID: "short.info", Height: other},
		}}, nil)
		sized, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 60})
		sm := sized.(Model)
		sm.tiles[1].view = view.Text{Body: strings.Repeat("line\n", 40)}
		sm.tiles[2].view = view.Text{Body: "short"}
		return sm
	}
	for _, c := range []struct{ tall, other, wantTall, wantOther int }{
		{0, 0, tileMostHeight, tileMinHeight}, // the forty lines grow into the screen, as far as a tile does
		{26, 0, 26, tileMinHeight},
		{0, 20, tileMostHeight, 20},
		{8, 14, 8, 14},
		{config.MinHeight, config.MinHeight, config.MinHeight, config.MinHeight},
	} {
		m := build(c.tall, c.other)
		if got := placed(t, m, 1).h; got != c.wantTall {
			t.Errorf("forty lines with height %d stated, beside %d, are %d lines tall, want %d", c.tall, c.other, got, c.wantTall)
		}
		if got := placed(t, m, 2).h; got != c.wantOther {
			t.Errorf("one line with height %d stated, beside %d, is %d lines tall, want %d", c.other, c.tall, got, c.wantOther)
		}
	}
	// Before it has answered as after.
	waiting := New(heightRegistry(t), config.Dashboard{Tiles: []config.Tile{{ID: "tall.info", Height: 14}}}, nil)
	if got := placed(t, sizedModel(t, waiting, 100, 60), 1).h; got != 14 {
		t.Errorf("a tile that states 14 lines and has not answered is %d", got)
	}
}

// A height a section or the screen states is the default of the tiles under it,
// and the nearest wins, as a width does.
func TestHeightFollowsTheSameCascadeAsWidth(t *testing.T) {
	m := sectioned(t, config.Dashboard{
		Height:   10,
		Sections: map[string]config.DashboardSection{"tall": {Height: 16}},
		Tiles: []config.Tile{
			{ID: "alpha.status"},
			{ID: "beta.status", Section: "tall"},
			{ID: "gamma.status", Section: "tall", Height: 8},
		},
	}, 100, 60)
	for i, want := range map[int]int{1: 10, 2: 16, 3: 8} {
		if got := m.tiles[i].height; got != want {
			t.Errorf("tile %d is %d lines, want %d", i, got, want)
		}
	}
}

// A stated height is held to the screen it is drawn on: a tile never outgrows it.
func TestAStatedHeightNeverOutgrowsTheScreen(t *testing.T) {
	m := sectioned(t, config.Dashboard{Tiles: []config.Tile{{ID: "alpha.status", Height: config.MaxHeight}}}, 100, 24)
	if got, room := placed(t, m, 1).h, m.tilesRoom(); got > room || got < room-footerMaxLines {
		t.Errorf("a tile that asks for more than the screen is %d lines, on one with room for %d", got, room)
	}
}

// What a person typed is what is drawn: the tile's box is its stated number of lines.
func TestAStatedHeightIsTheNumberOfLinesTheBoxIsDrawnAt(t *testing.T) {
	m := sectioned(t, config.Dashboard{Width: 6, Tiles: []config.Tile{{ID: "alpha.status", Height: 12}}}, 100, 60)
	m.tiles[1].view = view.Text{Body: "one"}
	frame := m.View().Content
	lines := 0
	for _, l := range strings.Split(frame, "\n") {
		if strings.Contains(l, "│") || strings.Contains(l, "╭") || strings.Contains(l, "╰") {
			lines++
		}
	}
	if lines < 12 {
		t.Errorf("a tile that says 12 lines is drawn in %d box lines:\n%s", lines, frame)
	}
}
