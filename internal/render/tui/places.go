package tui

import (
	"cmp"
	"iter"
	"maps"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/inorder"
)

// The dashboard is one canvas, as wide as the screen and as long as what is on it,
// and the screen shows a window of it that moves by lines.
//
// **One list says where everything is** (places), and the window is cut from it
// (window). The paint draws that window, a click is looked up in it, and the arrows,
// the wheel and the scroll read the list it is cut from, so none of them can put a
// tile where another does not. They used to each walk the rows of the grid by a rule
// of their own, which agreed for as long as the window started and ended between two
// rows.

// stop is one place the selection rests: a tile, or the header of a section.
type stop struct {
	tile   int
	header string
}

// place is where a stop is on the canvas, in cells and lines from its top left
// corner, and in which tracks of the grid.
type place struct {
	stop        stop
	x, y, w, h  int
	track, span int
	// block is which part of the canvas it is in: a header is one of its own, and so
	// are the tiles of a section and each run of tiles in none.
	block int
}

// bottom is the first line under the place.
func (p place) bottom() int { return p.y + p.h }

// takes is whether the place is in track.
func (p place) takes(track int) bool { return track >= p.track && track < p.track+p.span }

// tileCutHeight is the least that is drawn of a tile that crosses an edge of the
// window: its head, two lines and its bottom border. Less of it is left blank, since
// a box with one line in it that says there is more is a line nobody can use, and
// the next notch of the wheel brings the rest.
const tileCutHeight = 4

// roomUnknown is the room for the tiles while the terminal has not said how tall it
// is: enough for all of them. Model.View paints nothing in that state and this is
// still reached, since a key can land before the first size does.
const roomUnknown = 1 << 30

// restingRoom is the room the tiles have while nothing is passing through it: the search
// closed and the footer as tall as it gets. A tile takes its height from this and not
// from the lines there are at the moment (tilesRoom), so a key that opens the search or
// says something in the footer moves the window over the tiles and never the tiles.
func (m Model) restingRoom() int {
	if m.height <= 0 {
		return roomUnknown
	}
	above := m.gridTop() - m.searchHeight() + searchBarHeight
	return m.height + m.banner - above - footerMaxLines
}

// windowTop is the line of the canvas the window starts on. It is held to what there
// is to show, because the room is not constant: the search that closes hands back
// lines, and an offset that was right with it open would leave the end of the canvas
// above an empty band until something moved it.
func (m Model) windowTop() int { return max(min(m.scroll, m.maxScroll()), 0) }

// maxScroll is the furthest the window starts, with the end of the canvas at its end.
func (m Model) maxScroll() int { return max(m.canvasHeight()-m.tilesRoom(), 0) }

// places are the headers and the tiles on the canvas, in the order they are read. The
// members of a folded section are not there, so the arrows pass through the header of
// one and skip what it holds.
//
// Which columns a tile is in comes first and from the arrangement alone (columns), then
// each is as tall as it needs, and rises to the bottom of the one above it. The other
// way to pack a page gives each tile to whichever column is shortest, and is better
// balanced; but which is shortest depends on what the tiles say, so a line more in one
// would send every tile after it to another column, and `[` and `]` would move a tile
// to where nobody could tell beforehand. Here a column can end well above another, and
// moving a tile mends that for good.
func (m Model) places() []place {
	if m.layout != nil && m.layout.places != nil {
		return *m.layout.places
	}
	out := m.columns()
	want, most := make([]int, len(out)), m.mostLines(out)
	for i, p := range out {
		out[i].h, want[i] = m.boxHeight(p, most)
	}
	if rest := m.restingRoom(); rise(out) < rest {
		lend(out, want, rest)
	} else {
		fill(out, want, rest)
	}
	if m.layout != nil {
		m.layout.places = &out
	}
	return out
}

// columns is everything on the canvas with the tracks and the cells it has across it,
// and no line yet. **Nothing in here reads an answer**, so nothing a tile says sends it
// or another to a different column: only the arrangement, the terminal's width and a
// fold do.
func (m Model) columns() []place {
	out := make([]place, 0, len(m.tiles))
	block, first := 0, true
	for _, row := range m.tileRows() {
		if row.isHeader() {
			out = append(out, place{stop: stop{header: row.header.name}, w: m.width, span: config.GridTracks, block: block})
			block, first = block+1, true
			continue
		}
		track := 0
		for k, span := range m.rowSpans(row.cells, row.last && !first) {
			x := m.edge(track)
			out = append(out, place{
				stop: stop{tile: row.cells[k]}, x: x, w: max(m.edge(track+span)-x-1, 1), track: track, span: span, block: block,
			})
			track += span
		}
		first = row.last
		if row.last {
			block++
		}
	}
	return out
}

// rowSpans is how many tracks each tile of a row is drawn over: its own (span), and its
// share of what the row leaves, so that a row a wide tile closed early reads as a
// deliberate arrangement and not as a hole beside it. What does not divide goes to the
// last tile, and a row always ends where every other does.
//
// ending says the row ends a block of several, which is short because the tiles ran
// out, and what it leaves is left: three lines about a clock were drawn over the whole
// of a wide screen for being the ninth tile of nine. Its tiles are as wide as they are
// in the rows above, so that they are under them and in their columns. Where they are
// all of one width that does not divide the grid, 5 of twelve, that is their share of
// a full row of them.
func (m Model) rowSpans(cells []int, ending bool) []int {
	spans := make([]int, len(cells))
	left, alike := config.GridTracks, true
	for k, i := range cells {
		spans[k] = m.span(i)
		left -= spans[k]
		alike = alike && spans[k] == spans[0]
	}
	sharing := len(cells)
	if ending {
		sharing, left = config.GridTracks/spans[0], config.GridTracks%spans[0]
		// A row of more than one width has no such share, and one with the room for a
		// tile yet is not full.
		if !alike || left >= m.minTracks() {
			return spans
		}
	}
	for k := range spans {
		spans[k] += left / sharing
	}
	if sharing == len(cells) {
		spans[len(spans)-1] += left % sharing
	}
	return spans
}

// boxHeight is how many lines p is, what it has to say with its borders from tileMinHeight
// to heightCap, and how many it has something for, up to most: the ones it would be lent
// (lend). Neither goes under what the box has been given before (keepBoxes).
//
// A height that is stated is not held to that cap, which is a guess, and a person who
// wrote `height: 20` has said how much room the tile gets: it is held to the screen, so
// that the whole of it can be in the window at once. It is this tile's and nobody
// else's, since no tile shares its lines with the one beside it.
func (m Model) boxHeight(p place, most int) (h, want int) {
	if p.stop.header != "" {
		return sectionHeaderHeight, sectionHeaderHeight
	}
	t := m.tiles[p.stop.tile]
	if t.height > 0 {
		h = min(t.height, max(m.restingRoom(), tileMinHeight))
		return h, h
	}
	want = cmp.Or(t.box, tileWaitHeight)
	if t.answered() {
		want = max(t.box, min(wholeHeight(m.asReturned(p.stop.tile), p.w), most))
	}
	return min(want, m.heightCap()), want
}

// mostLines is the most any tile is given for what it says: tileMostHeight, and heightCap
// until every tile on the canvas has answered, when what is on the screen is no measure yet
// of how much of it they will want.
func (m Model) mostLines(places []place) int {
	waits := func(p place) bool { return p.stop.header == "" && !m.tiles[p.stop.tile].settled() }
	if slices.ContainsFunc(places, waits) {
		return m.heightCap()
	}
	return tileMostHeight
}

// keepBoxes writes down how tall the box of each tile that keep names is, and it is no
// shorter from then on: a list that has a line more at one refresh and a line less at the
// next moved everything under it up and down for as long as the screen was open, under
// the eyes of whoever was reading there. A line that comes and goes now moves it once.
// What it costs is that a list which empties leaves its lines blank, until something
// lets the heights go (settleBoxes).
//
// The lines past heightCap are written down too, and are still a loan: a tile that comes
// to need some for itself has them back, or one that failed as the dashboard opened would
// push the end of it off the screen the moment it recovered.
func (m *Model) keepBoxes(keep func(i int) bool) {
	for _, p := range m.places() {
		if i := p.stop.tile; p.stop.header == "" && keep(i) {
			m.tiles[i].box = p.h
		}
	}
}

// settleAnswer is the layout after tile idx has answered: its box, that of any tile the
// answer let grow (lend), and the window, which nobody pressed a key to move and
// which goes with what is being read.
func (m *Model) settleAnswer(idx int, reading grip) {
	defer m.holdLayout()()
	m.keepBoxes(func(i int) bool { return i == idx || m.tiles[i].box > 0 })
	m.letGo(reading)
}

// settleBoxes lets go of the heights the boxes have kept, once the screen has changed for
// a reason that is not an answer (sameBoxes), when what is on it moves anyway and a
// blank line that an old answer left is only a blank line.
//
// **They are kept again at once, from what each tile holds**, or the next refresh would
// close the screen up a line at a time under a person who has only made the terminal
// wider. What a tile holds is not always current, though, and then it is the answer it
// is waiting for that sets its box, up or down as its first one did: that of a tile
// being run as the dashboard opens, and of every tile that follows the environment once
// that is another one.
func (m *Model) settleBoxes(was Model) {
	if m.sameBoxes(was) {
		return
	}
	reading := m.hold()
	defer m.holdLayout()()
	for i := range m.tiles {
		m.tiles[i].box = 0
	}
	moved := m.boundStamp != was.boundStamp
	m.keepBoxes(func(i int) bool {
		t := m.tiles[i]
		return t.answered() && !t.inFlight && (t.profile != "" || !moved)
	})
	m.letGo(reading)
}

// sameBoxes says the boxes are still those of was, the model as it was before a message:
// on a dashboard that was on the screen already, of the same size, with the same
// sections folded and the same tiles in the same order.
//
// Asked after every message and not in each of the ways one of those changes, since a
// way that forgot would keep the lines of another screen. The tiles are the same when
// they are the same slice: everything that moves, adds or drops one makes another or a
// shorter one, and so does drawing a view or an environment (rebuildTiles). The size is
// the terminal's, so the line for a call that waits is not another size.
func (m Model) sameBoxes(was Model) bool {
	if m.mode != modeDashboard {
		return true
	}
	return was.mode == modeDashboard &&
		m.width == was.width && m.height+m.banner == was.height+was.banner &&
		len(m.tiles) == len(was.tiles) && (len(m.tiles) == 0 || &m.tiles[0] == &was.tiles[0]) &&
		maps.Equal(m.folds, was.folds)
}

// wholeHeight is how many lines t takes to say all it has to at width, its borders with
// them. It is counted no further than anything asks, which is tileMostHeight.
func wholeHeight(t tile, width int) int {
	return len(drawTile(t, width, false, tileMostHeight).lines) + 2
}

// heightCap is the most lines a tile takes for what it says: tileHeight, and no more
// than half the room there is, so that a column shows two tiles and not one and the top
// of the next. Two cut at "… 18 more" say twice what one drawn whole does, and enter
// opens the rest of either. An odd line goes to the tile, since the footer is most often
// a line shorter than restingRoom takes it for. Never under tileWaitHeight, or a tile on
// a short terminal would be its borders and the line that says there is more.
func (m Model) heightCap() int {
	return min(tileHeight, max((m.restingRoom()+1)/2, tileWaitHeight))
}

// rise gives each place its line: right under the lowest of what is above it in any of
// the tracks it takes, so a tile two columns wide rests on both. A block starts under
// the whole of the one before. It returns how many lines all of them take.
func rise(places []place) int {
	var bottoms [config.GridTracks]int
	for i := range places {
		p := &places[i]
		if i > 0 && p.block != places[i-1].block {
			lowest := slices.Max(bottoms[:])
			for track := range bottoms {
				bottoms[track] = lowest
			}
		}
		under := bottoms[p.track : p.track+p.span]
		p.y = slices.Max(under)
		for track := range under {
			under[track] = p.bottom()
		}
	}
	return slices.Max(bottoms[:])
}

// lend gives the lines the screen has left under the canvas to the tiles that are cut, a
// line to each in turn: a list ended in "… 18 more" above an empty band, by a cap that is
// there to leave room for the tiles under it. want is how many lines each place has
// something for, and room how many all of them may take.
func lend(places []place, want []int, room int) {
	for lent := true; lent; {
		lent = false
		for i := range places {
			if places[i].h >= want[i] {
				continue
			}
			places[i].h++
			if rise(places) > room {
				// There is no more for this one: the others only ever take lines from it.
				places[i].h--
				want[i] = places[i].h
				continue
			}
			lent = true
		}
	}
	rise(places)
}

// fill gives a tile that is cut the lines nothing is drawn on under it, on a canvas that
// is longer than the screen and has none to lend: a list of nine nodes ended in "… 3 more"
// over six blank lines, because the list beside it was longer. Those lines are on the
// canvas whatever is in them, so no tile moves for it and the canvas is no longer.
//
// They end at the first tile under it in any of its tracks, or where its block does. Two
// tiles over one gap do not both have it: each takes its own tracks, and a gap is as wide
// as the tile above it. None is given more than room, or the whole of it could never be in
// the window at once.
func fill(places []place, want []int, room int) {
	ends := map[int]int{}
	for _, p := range places {
		ends[p.block] = max(ends[p.block], p.bottom())
	}
	for i := range places {
		p := &places[i]
		if p.h >= want[i] {
			continue
		}
		end := ends[p.block]
		for _, under := range places[i+1:] {
			if under.block == p.block && under.track < p.track+p.span && p.track < under.track+under.span {
				end = min(end, under.y)
			}
		}
		p.h = max(p.h, min(want[i], end-p.y, room))
	}
}

// canvasHeight is how many lines the canvas has.
func (m Model) canvasHeight() int {
	bottom := 0
	for _, p := range m.places() {
		bottom = max(bottom, p.bottom())
	}
	return bottom
}

// window is what the screen shows: the places that are in it, each with its line
// counted from the window's first. One that crosses an edge is a whole box, as tall as
// the part of it that is inside, with its head, its last line and its border, so that
// everything on the screen says what it is and nothing is a slice of something. It is
// what is painted and what is clicked.
func (m Model) window() iter.Seq[place] {
	return func(yield func(place) bool) {
		if !m.tilesFit() {
			return
		}
		top, room := m.windowTop(), m.tilesRoom()
		for _, p := range m.places() {
			from, to := max(p.y, top), min(p.bottom(), top+room)
			if shown := to - from; shown < 1 || shown < min(p.h, tileCutHeight, room) {
				continue
			}
			p.y, p.h = from-top, to-from
			if !yield(p) {
				return
			}
		}
	}
}

// stopAt is what a click on a cell of the screen lands on: the search bar, which is
// tile zero, a tile, or the header of a section. The gap between two tiles is
// neither, and so are the lines a column has nothing on.
func (m Model) stopAt(x, y int) (stop, bool) {
	line := y - m.gridTop()
	if line < 0 {
		return stop{}, line >= -m.searchHeight()
	}
	for p := range m.window() {
		if line >= p.y && line < p.bottom() && x >= p.x && x < p.x+p.w {
			return p.stop, true
		}
	}
	return stop{}, false
}

// paintWindow draws the window, a line at a time across what is on it.
func (m Model) paintWindow() string {
	shown := slices.AppendSeq(make([]place, 0, len(m.places())), m.window())
	inorder.By(shown, func(a, b place) int { return cmp.Compare(a.x, b.x) })
	rest := make([]string, len(shown))
	for i, p := range shown {
		rest[i] = m.drawPlace(p)
	}
	var b strings.Builder
	for y := range min(m.canvasHeight()-m.windowTop(), m.tilesRoom()) {
		if y > 0 {
			b.WriteByte('\n')
		}
		at := 0
		for i, p := range shown {
			if y < p.y || y >= p.bottom() {
				continue
			}
			var line string
			line, rest[i], _ = strings.Cut(rest[i], "\n")
			b.WriteString(strings.Repeat(" ", p.x-at))
			b.WriteString(line)
			at = p.x + p.w
		}
	}
	return b.String()
}

// drawPlace is one box of the window: a section's header, or a tile.
func (m Model) drawPlace(p place) string {
	if p.stop.header != "" {
		run, _ := m.sectionNamed(p.stop.header)
		return m.renderSectionHeader(run, m.onHeader(p.stop.header))
	}
	return renderTile(m.asReturned(p.stop.tile), p.w, p.h, p.stop.tile == m.selected, m.noColor)
}

// placeOf is where s is on the canvas, and false for a stop that is not on it: the
// search bar, and a tile in a section that is folded.
func (m Model) placeOf(s stop) (place, bool) {
	places := m.places()
	if i := placeIndex(places, s); i >= 0 {
		return places[i], true
	}
	return place{}, false
}

func placeIndex(places []place, s stop) int {
	return slices.IndexFunc(places, func(p place) bool { return p.stop == s })
}

// scrollRoom is the lines that have to be in the window for p to be read: its own, and
// the header of its section when it is right under it and there is room for both, since
// a window that opens under a header says nothing about which section it is showing.
func (m Model) scrollRoom(p place) (from, to int) {
	from, to = p.y, p.bottom()
	if to-from >= m.tilesRoom() {
		return from, to
	}
	for _, q := range m.places() {
		if q.stop.header != "" && q.bottom() == p.y {
			return q.y, to
		}
	}
	return from, to
}

// clampScroll brings the whole of what is selected into the window, by the shortest
// move that does, and keeps the window on the canvas. The search bar never scrolls.
func (m *Model) clampScroll() {
	defer m.holdLayout()()
	m.scroll = m.windowTop()
	p, ok := m.placeOf(m.currentStop())
	if !ok {
		return
	}
	from, to := m.scrollRoom(p)
	m.scroll = min(max(m.scroll, to-m.tilesRoom()), from)
}

// isShown is whether the window draws s, whole or cut.
func (m Model) isShown(s stop) bool {
	for p := range m.window() {
		if p.stop == s {
			return true
		}
	}
	return false
}

// scrollNotch moves the window for one notch of the wheel. On a terminal with room for a
// few lines that is less than wheelStep, or a notch would go past a tile without having
// shown it.
func (m *Model) scrollNotch(down bool) {
	defer m.holdLayout()()
	notch := min(wheelStep, max(m.tilesRoom()-tileCutHeight+1, 1))
	if !down {
		notch = -notch
	}
	m.scroll = m.windowTop() + notch
	m.scroll = m.windowTop()
	m.keepSelectionShown(down)
}

// keepSelectionShown moves the selection to the nearest thing the window draws when
// the wheel has scrolled away from what held it. The wheel moves the window and not
// the selection, and a selection nobody can see is one that enter, H and [ ] would
// still act on: the tile in front of the reader and the tile the keys answer for have
// to be the same one. It lands in the column the reader last aimed for where there is
// something in it, as moving down or up does. The search bar never scrolls, so there
// is nothing to leave behind.
func (m *Model) keepSelectionShown(down bool) {
	here, ok := m.placeOf(m.currentStop())
	if !ok || m.isShown(here.stop) {
		return
	}
	m.aimFrom(here)
	above := here.y < m.scroll
	nearer := func(a, b place) int {
		if aimed := a.takes(m.goalCol); aimed != b.takes(m.goalCol) {
			if aimed {
				return -1
			}
			return 1
		}
		if above {
			return cmp.Compare(a.y, b.y)
		}
		return cmp.Compare(b.bottom(), a.bottom())
	}
	if shown := slices.Collect(m.window()); len(shown) > 0 {
		m.selectStop(slices.MinFunc(shown, nearer).stop)
		// The footer is the keys of what is selected, and can be a line taller for this
		// one than for the last.
		if !m.isShown(m.currentStop()) {
			m.clampScroll()
		}
		return
	}
	// Room for so little that the window fell between two tiles: on to the next one in
	// the direction it was going.
	next, found := place{}, false
	for _, p := range m.places() {
		if ahead := p.y >= m.scroll; ahead != down {
			continue
		}
		if !found || down && p.y < next.y || !down && p.y > next.y {
			next, found = p, true
		}
	}
	if found {
		m.selectStop(next.stop)
	}
	m.clampScroll()
}

// aimFrom is the track the arrows and the wheel look for things in, starting from here:
// the one the reader last chose, for as long as what they are on is in it. A click, an
// edit and the wheel all put the selection somewhere without choosing a column, and
// the first track of what they put it on is what was chosen then.
//
// The column is kept and not read back off the selection each time, because a tile the
// whole screen wide is in all of them: passing through one from the right-hand column
// has to come out in the right-hand column. Every text editor solves this the same way
// and for the same reason.
func (m *Model) aimFrom(here place) {
	if !here.takes(m.goalCol) {
		m.goalCol = here.track
	}
}

// moveSelection shifts the selection by (dx, dy): the search bar sits above the
// canvas, tiles and the headers of sections are on it.
//
// Left and right walk them in the order they are read, which is what they look like
// they do. Up and down go to what is next above or below in the column the reader
// aimed for: the tile there, or the header of a section, which is in every column.
// Over the first is the search bar, and under the last is nothing.
func (m *Model) moveSelection(dx, dy int) {
	defer m.holdLayout()()
	defer m.clampScroll()
	places := m.places()
	if m.selected == 0 {
		if (dy > 0 || dx > 0) && len(places) > 0 {
			m.selectStop(places[0].stop)
		}
		m.goalCol = 0
		return
	}
	at := placeIndex(places, m.currentStop())
	if at < 0 {
		return
	}
	switch {
	case dx != 0:
		next := places[min(max(at+dx, 0), len(places)-1)]
		m.selectStop(next.stop)
		// Moving sideways is choosing a column, so it sets the one vertical movement
		// will aim for.
		m.goalCol = next.track
	case dy != 0:
		here := places[at]
		m.aimFrom(here)
		next, ok := beside(places, here, m.goalCol, dy < 0)
		switch {
		case ok:
			m.selectStop(next.stop)
		case dy < 0:
			m.selectStop(stop{})
		}
	}
}

// beside is the nearest place to here in track, above it or below.
func beside(places []place, here place, track int, above bool) (place, bool) {
	next, ok := place{}, false
	for _, p := range places {
		if !p.takes(track) || (p.y < here.y) != above || p.y == here.y {
			continue
		}
		if !ok || above == (p.y > next.y) {
			next, ok = p, true
		}
	}
	return next, ok
}

// moveBack is shift+tab, the way back along what tab walks: one stop earlier, and
// from the first of them the search bar, which is where tab left from. Tab was
// advertised as a way to select and had no return, so the only way back to the
// bar from the last tile of a long dashboard was one arrow at a time.
func (m *Model) moveBack() {
	if m.selected == 0 {
		return
	}
	defer m.holdLayout()()
	if at := placeIndex(m.places(), m.currentStop()); at > 0 {
		m.moveSelection(-1, 0)
		return
	}
	m.selectStop(stop{})
	m.goalCol = 0
	m.clampScroll()
}

// selectEdge is home and end: the selection goes to the first place it rests, or
// the last, from the search bar as from anywhere on the canvas. They are the places
// tab walks between, so the first is where tab goes from the bar and the last is
// where tab stops; on a dashboard that groups its tiles one of them can be the
// header of a section, and a folded section at the end is where the selection
// has to rest since the tiles it holds are not drawn.
//
// Not g and G, which a person coming from a pager would try: a letter is what a
// tile declares for its own actions, and a capability can still ask for those
// two. Home and end are no letter of anything, so they cannot collide with one.
func (m *Model) selectEdge(last bool) {
	defer m.holdLayout()()
	places := m.places()
	if len(places) == 0 {
		return
	}
	edge := places[0]
	if last {
		edge = places[len(places)-1]
	}
	m.selectStop(edge.stop)
	m.goalCol = edge.track
	m.clampScroll()
}

// currentStop is the stop that holds the selection, whether or not it is on the
// canvas.
func (m Model) currentStop() stop {
	if m.selected < 0 {
		return stop{header: m.header}
	}
	return stop{tile: m.selected}
}

// selectStop puts the selection on s. A header is selected as -1 with the section
// named beside it, so that everything that reads a tile's index off the selection
// finds none rather than a tile that is not the one in front of the reader. What the
// attention line brought it to a tile for is over once it leaves that tile (sought.go).
func (m *Model) selectStop(s stop) {
	if m.layout != nil {
		m.layout.room = nil
	}
	if s.header != "" || s.tile < 0 || s.tile >= len(m.tiles) || rawKey(m.tiles[s.tile]) != m.sought.tile {
		m.sought = soughtRow{}
	}
	if s.header == "" {
		m.selected, m.header = s.tile, ""
		return
	}
	m.selected, m.header = -1, s.header
}

// grip is where the window is on what a person is reading, to put it there again once
// something has moved it.
type grip struct {
	stop stop
	// line is where on the screen the stop's first line is, whole says the window has
	// all of it, and held is false when there is nothing on the screen to hold on to.
	line        int
	whole, held bool
}

// hold takes hold of the window: by what is selected, and where that is the search bar,
// by the first thing in it.
func (m Model) hold() grip {
	defer m.holdLayout()()
	top := m.windowTop()
	p, ok := m.placeOf(m.currentStop())
	if !ok {
		for _, q := range m.places() {
			if q.y >= top && (!ok || q.y < p.y) {
				p, ok = q, true
			}
		}
	}
	whole := ok && p.y >= top && p.bottom() <= top+m.tilesRoom()
	return grip{stop: p.stop, line: p.y - top, whole: whole, held: ok}
}

// letGo puts the window back where g had it, after an answer has changed how tall the
// tiles are: what is above the tile being read may have grown, and what is on the
// screen is not to move for it. At the top of the canvas it stays at the top, where
// what grew is itself on the screen. A selected tile that was in the window whole is
// whole in it still, and one that was in it is not left outside.
func (m *Model) letGo(g grip) {
	defer m.holdLayout()()
	p, ok := m.placeOf(g.stop)
	if !g.held || !ok {
		m.clampScroll()
		return
	}
	if m.scroll > 0 {
		m.scroll = p.y - g.line
	}
	m.scroll = m.windowTop()
	if m.selected != 0 && (g.whole || !m.isShown(p.stop)) {
		m.clampScroll()
	}
}
