package tui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/match"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Laying the dashboard out and painting it: which tracks of the grid each tile
// has at a width, what one tile renders as — including tile zero, the search
// bar — and the frame around them. Where each one is on the screen is places.go.

// The dashboard's grid is config.GridTracks wide and a tile is some number of
// tracks: its width, in twelfths of the screen. Everything below that decides a
// tile's place is arithmetic on the terminal's width and those numbers, in one
// spot, so that painting, hit-testing, scrolling and moving the selection read the
// same layout.

// minColWidth is the narrowest a tile gets before its summaries stop being
// readable. It is derived from where the dashboard already stood: two columns from
// 80 cells up, which is 39 cells and a gap.
const minColWidth = 40

// minTileCells is the least a tile is drawn at, in cells: a width that would give
// less is read as the least that gives this, which is how one file holds on a
// terminal of any size. At 80 cells that is half the screen, at 120 a third.
const minTileCells = minColWidth - 1

// maxCols caps the automatic grid. Past four the tiles are narrow enough that
// the eye stops scanning columns and starts hunting, and a dashboard you hunt
// through is a dashboard you stop opening.
const maxCols = 4

// edge is the cell track j starts at: the screen's width and the gap cell after
// each tile shared out over the tracks, so that a tile's width is the distance
// between its two edges less its gap, tiles of equal width differ by at most a
// cell, and the last one ends exactly at the right edge. Rounded down, so the
// remainder falls on the right of the row and not in the middle of it.
func (m Model) edge(track int) int {
	return track * (m.width + 1) / config.GridTracks
}

// cellsOf is how wide, in cells, the narrowest tile of span tracks is drawn.
func (m Model) cellsOf(span int) int { return m.edge(span) - 1 }

// tracksFor is the least number of tracks that draws a tile at least cells wide:
// a capability's MinWidth, or the floor below which nothing is readable.
func (m Model) tracksFor(cells int) int {
	for span := 1; span < config.GridTracks; span++ {
		if m.cellsOf(span) >= cells {
			return span
		}
	}
	return config.GridTracks
}

// minTracks is the least width any tile has: the terminal's own floor, one whole
// row when the terminal is narrower than a tile can be.
func (m Model) minTracks() int {
	if m.width < minColWidth {
		return config.GridTracks
	}
	return m.tracksFor(minTileCells)
}

// autoSpan is the width a tile gets when nothing states one: as many columns as
// the terminal has room for, to a most of four, each a whole number of tracks
// (twelve divides by 1, 2, 3 and 4), so the dashboard of a screen that states no
// width is the dashboard it always was.
//
// The dashboard was two columns at every width, so a 200-cell terminal drew two
// 100-cell tiles of a six-line summary — half the screen spent on whitespace,
// with the tiles that did not fit pushed below the fold.
func (m Model) autoSpan() int {
	return config.GridTracks / max(min(m.width/minColWidth, maxCols), 1)
}

// span is how many tracks tile i is wide at the current width of the terminal.
//
// A width the tile's own entry states is a demand and is kept, but for the floor
// every tile has. One a section or the screen states is a default, and it yields
// to the capability's own minimum (MinWidth) exactly as a pace yields to a
// declared one: the default was never about the tile that needs more room. With
// none stated the tile has the width the terminal makes of it.
func (m Model) span(i int) int {
	if i <= 0 || i >= len(m.tiles) {
		return 1
	}
	t := m.tiles[i]
	floor := m.minTracks()
	stated := t.width
	if stated > 0 && stated < floor {
		stated = m.evenSpan(i, floor)
	}
	if t.widthFrom == fromTile {
		return min(max(stated, floor), config.GridTracks)
	}
	s := m.autoSpan()
	if stated > 0 {
		s = stated
	}
	s = max(s, m.tracksFor(t.cap.MinWidth), floor)
	return min(s, config.GridTracks)
}

// evenSpan is how wide tile i is drawn where the width stated for it is less than floor,
// the least the terminal has: floor, or wider where that leaves none of the tiles it
// stands with alone on a row.
//
// Four quarters are one row on 160 cells. On 120 the least is a third, which put three
// of them on a row and the fourth under them, by itself beside a hole two tiles wide;
// they are two rows of two there, which is what the row was meant to be, folded once,
// with its edges under those of the halves above and below. It costs no row, since the
// fourth took one. Tiles that fill their rows as thirds stay thirds, and so do five,
// which no width divides.
//
// The tiles it stands with are the ones beside it in its section that state the same,
// so what another width does to the row is not guessed at.
func (m Model) evenSpan(i, floor int) int {
	t, alike := m.tiles[i], 1
	same := func(j int) bool { return m.tiles[j].width == t.width && m.tiles[j].section == t.section }
	for j := i - 1; j > 0 && same(j); j-- {
		alike++
	}
	for j := i + 1; j < len(m.tiles) && same(j); j++ {
		alike++
	}
	for across := config.GridTracks / floor; across > 1; across-- {
		if alike%across == 0 && config.GridTracks%across == 0 {
			return config.GridTracks / across
		}
	}
	return floor
}

// tileRows groups the capability tiles into the rows that fill the grid: a
// wide tile takes a row to itself, the rest share theirs. A section is a
// header row and, unless it is folded, the rows of its tiles on the grid it
// states; the tiles in no section are laid out on the dashboard's, and a header
// ends the row before it, so a section never shares a line with a stranger.
//
// This is the one place that decides which columns a tile is in, and it reads no
// answer. Which line the tile is on follows from it and from how tall the ones above
// it are (places), so two tiles of a row are sure to start on one line only when it is
// the first of its block.
func (m Model) tileRows() []gridRow {
	if m.layout != nil && m.layout.rows != nil {
		return *m.layout.rows
	}
	rows := m.packTileRows()
	if m.layout != nil {
		m.layout.rows = &rows
	}
	return rows
}

// layoutMemo is the dashboard's layout while one paint, or one move of the window,
// asks for it: which tile sits on which row, where on the canvas that is and the
// room the window has. A nil field is not asked yet.
//
// **Asked dozens of times a paint, and the same each time.** The window, the
// furthest it may start and what is in it all read every tile's height, a height
// is a tile drawn in full, and the room rendered the footer. Twelve tiles, four of
// them lists of five hundred pods, took tens of milliseconds a frame, and a held
// arrow key, which paints and scrolls on every repeat, lagged behind the hand.
// Nothing it holds moves while a paint is drawn, or while the window moves, which is
// the one thing that changes there and none of these read; so it lives on a copy of
// the model for the one (withLayout), and is dropped on the way out of the other
// (holdLayout), and no answer, key or resize ever finds it. The room is the one
// thing a selection that moves changes, since the footer is its keys, and selectStop
// drops it.
type layoutMemo struct {
	rows   *[]gridRow
	places *[]place
	room   *int
	items  *[]stripItem
}

// withLayout is m with a layout to fill as it is asked: for a paint, which
// draws from a copy of the model that no answer outlives.
func (m Model) withLayout() Model {
	m.layout = &layoutMemo{}
	return m
}

// holdLayout gives m a layout to fill as it is asked, until the function it hands back
// is called: for something that moves the window or the selection and asks where
// everything is at each step of it. One that is there already is left to whoever put
// it there.
func (m *Model) holdLayout() (drop func()) {
	if m.layout != nil {
		return func() {}
	}
	m.layout = &layoutMemo{}
	return func() { m.layout = nil }
}

// packTileRows is tileRows worked out from the tiles.
func (m Model) packTileRows() []gridRow {
	runs := m.sectionRuns()
	var rows []gridRow
	block := func(lo, hi int) {
		rows = append(rows, m.packRows(lo, hi)...)
		rows[len(rows)-1].last = true
	}
	next := 0
	for i := 1; i < len(m.tiles); {
		if next < len(runs) && runs[next].lo == i {
			run := runs[next]
			next++
			rows = append(rows, gridRow{header: run})
			if !m.collapsed(run.name) {
				block(run.lo, run.hi)
			}
			i = run.hi
			continue
		}
		end := len(m.tiles)
		if next < len(runs) {
			end = runs[next].lo
		}
		block(i, end)
		i = end
	}
	return rows
}

// tilesRoom is how many lines the tiles have between what is above them and the
// footer, which is how tall the window over them is. Of the whole terminal, since the
// dashboard has all of it: measured from under the line another screen has above it,
// the window would have moved by the time the dashboard was back.
func (m Model) tilesRoom() int {
	if m.height <= 0 {
		return roomUnknown
	}
	if m.layout != nil && m.layout.room != nil {
		return *m.layout.room
	}
	room := m.height + m.banner - m.gridTop() - lipgloss.Height(m.dashFooter())
	if m.layout != nil {
		m.layout.room = &room
	}
	return room
}

// tilesFit is whether the room under the search holds the least a tile is drawn at
// (tileMinHeight). When it does not, none is: one drawn without the room for it was
// cut by the screen's own edge, which left a box with its top border and the line that
// says there is more, and nothing a person could read — and a click on it opened a tile
// that was not there.
func (m Model) tilesFit() bool { return m.tilesRoom() >= tileMinHeight }

// returned is what a tile's capability handed back, before cleaning.
type returned struct {
	view view.View
	err  *view.Error
	// from is whose answer it is (tile.from), and refused how many runs in a row had
	// refused the tile's credential once it had, which the tile itself forgets when
	// another environment is bound (resume).
	from    subject
	refused int
	// at is when this answer arrived.
	at time.Time
	// recalled says that it arrived in an earlier run of the TUI (Model.recall).
	recalled bool
	// good is the last answer that was not an error, and goodAt when it arrived:
	// what a tile falls back on, dimmed, while its runs fail (keepAnswer). Carried
	// across the failures that follow it and replaced by the next good one.
	good   view.View
	goodAt time.Time
	// trend is the readings of each figure the good answers named, oldest
	// first, the last trendKeep of them (trendWith): what the panel draws
	// beside the line that names the figure.
	trend map[string][]float64
	// read is what the last good answer says of itself (gradedFacts), read as it
	// arrives and never again.
	read *reading
	// drawings is what this answer has been drawn as, a fresh one for each.
	drawings *tileDrawings
}

// answeredWith is what a tile holds once an answer arrives, given what it held
// before: the answer itself, and the last good one, which an error leaves alone
// with the readings that led to it.
func answeredWith(prev returned, v view.View, err *view.Error, now time.Time) returned {
	r := returned{view: v, err: err, from: prev.from, at: now, good: prev.good, goodAt: prev.goodAt, trend: prev.trend, read: prev.read, drawings: &tileDrawings{}}
	if err == nil && v != nil {
		r.good, r.goodAt = v, now
		r.trend, r.read = trendWith(prev.trend, v), gradedFacts(v)
	}
	return r
}

// heldFor is what was held before an answer of the subject arrives, as far as the subject
// gave it: the last good answer and the readings of another environment, or of the
// connection before it was edited, are neither what a failure here falls back on nor the
// start of how a figure here moves.
func (r returned) heldFor(of subject) returned {
	if r.from != of {
		return returned{from: of}
	}
	return r
}

// trendKeep is how many readings of a figure a tile keeps: an hour of a tile
// that runs every minute, five minutes of one that runs every five seconds,
// and more than the widest tile has cells to draw.
const trendKeep = 60

// trendWith is the readings once a good answer v arrives: each figure a line
// of v names (view.Pair.Figure) with v's number added, the oldest past
// trendKeep let go, and no figure v does not name, which has nothing to
// continue.
//
// Only a key/value page names figures, and only as it would be drawn: a line
// that is masked has no figure (view.Redact), so a number that is the masked
// value in another form is never kept to be drawn. In memory and for as long as
// the tile is on the dashboard, as the rest of what it returned is: nothing is
// written anywhere. And rebuilt, never appended in place, since a copy of the
// model taken before this answer still reads the slices it holds.
func trendWith(prev map[string][]float64, v view.View) map[string][]float64 {
	kv, ok := view.Redact(v).(view.KeyValue)
	if !ok {
		return nil
	}
	var out map[string][]float64
	for _, p := range kv.Pairs {
		n, ok := kv.Numbers[p.Figure]
		if p.Figure == "" || !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			continue
		}
		if out == nil {
			out = map[string][]float64{}
		}
		old := prev[p.Figure]
		old = old[max(len(old)+1-trendKeep, 0):]
		out[p.Figure] = append(slices.Clip(slices.Clone(old)), n)
	}
	return out
}

// rawKey names a tile in Model.tileRaw: its key and the values it runs with.
// The key alone is not a tile's identity — a config listing obj.get twice,
// once per host, holds two tiles of one key (question says so), and
// keyed by it alone each panel drew whichever host had answered last.
// fmt prints a map with its keys sorted, so equal values name one tile.
//
// One that runs on demand is another tile than one of the same entry that runs: it takes
// over no answer from it, which it would draw for good, and hands it none of its silence.
func rawKey(t tile) string {
	key := t.key() + "\x00" + fmt.Sprint(t.values)
	if t.onDemand {
		key += "\x00on demand"
	}
	return key
}

// asReturned is tile i carrying what its capability returned in place of the
// cleaned copy the tile holds, for cli.Render, which draws the panel and
// cleans its own. A tile with nothing on it yet is left as it is, whatever an
// earlier tile of the same name once returned: it is drawn as loading.
//
// A tile can hold something that nothing returned: the refusal of a capability
// this rta does not run, which it is built with (statedTiles). That tile is drawn
// from its cleaned copy, which is safe — Terminal gives the same answer twice, so
// cleaning it again changes nothing — and drawing is all the fallback is safe
// for. Anything that hands a value on reads tileReturned, which has no fallback.
//
// Either of them can be another environment's than the one the tile is about, and then
// says so and is drawn as it was there (keptFromAnother).
func (m Model) asReturned(i int) tile {
	t := m.tiles[i]
	if t.view == nil && t.err == nil {
		return t
	}
	env := t.asks.of.env
	if r, ok := m.tileRaw[rawKey(t)]; ok {
		t.view, t.err, t.from = r.view, r.err, r.from
		if t.from.env != env {
			t.refused = r.refused
		}
		t.kept = keepAnswer(t, r, time.Now())
		t.trend, t.read = r.trend, r.read
		if r.recalled {
			t.recalledFrom = r.at
		}
		t.drawings, t.room = r.drawings, m.height
	}
	if t.from.env != env {
		t.kept = t.keptFromAnother()
	}
	return t
}

// tileReturned is the view tile i's capability returned for the inputs the
// tile runs with, and nil while it holds none — for the copy key, which puts
// a value on the clipboard, and the footer's offer of it. The cleaned copy
// asReturned falls back to is a display spelling: a password holding an
// override would be copied as the backslash-u escape Terminal writes for
// it, a string that was never the password. Nothing to copy until the tile
// answers again is the honest answer, and the footer says so by offering
// nothing. The same goes for the value of another environment, which is dimmed
// and named on the tile and is neither on the clipboard.
func (m Model) tileReturned(i int) view.View {
	t := m.tiles[i]
	if t.view == nil && t.err == nil || m.asReturned(i).fromAnother() {
		return nil
	}
	return m.tileRaw[rawKey(t)].view
}

// keyPromised is the tile's view with one sentence made true while the tile is
// not the selection: an empty list that says "press a to add one", where `a` is
// one of the keys the capability declares for its own tile.
//
// Those keys answer on the selected tile (dispatch.go, selectedAction) and
// nowhere else. The sentence is read first on the first screen of a fresh
// install, where only the search line is selected, and "press a" there pressed a
// key that does nothing. The plugin cannot say it right for both places: the
// same sentence is the whole of the opened list, where the key answers at once,
// so the tile qualifies it when it is drawn.
//
// Keyed on the keys the capability declares and not on the shape of a sentence,
// so a sentence naming a key nothing answers is left as its plugin wrote it. A
// sentence that already says to select is left as it is as well: a plugin that
// words it for the tile has nothing to be told twice, and "select a tile, then
// select this tile, then press a" is no instruction.
//
// The sentence is read, and not parsed: a capability whose declared key is `a`
// and whose empty list says "press a name to narrow" is read as naming the key,
// and the Action doc says the wording is the plugin's to keep clear of that.
func keyPromised(t tile, selected bool) view.View {
	tbl, ok := t.view.(view.Table)
	if selected || !ok || len(tbl.Rows) > 0 || saysToSelect(tbl.Empty) {
		return t.view
	}
	for _, a := range t.cap.Actions {
		at, named := pressIndex(tbl.Empty, a.Key)
		if !named {
			continue
		}
		lead := "select this tile, then "
		if tbl.Empty[at] == 'P' {
			lead = "Select this tile, then "
		}
		tbl.Empty = tbl.Empty[:at] + lead + "press " + tbl.Empty[at+len(pressVerb):]
		return tbl
	}
	return t.view
}

// pressVerb is how an empty list's sentence tells the reader to press a key.
const pressVerb = "press "

// pressIndex is where text tells the reader to press key: the verb in either
// case, on a word boundary, then the key, which does not run into the word that
// follows it when it ends in a letter. A key that is a symbol, `+`, has no word
// to run into and is named wherever it stands, which is what a `\b` after it
// could not say: no boundary lies between a symbol and the space beside it.
//
// Scanned by hand, because the rewrite runs for every empty tile on every frame
// and a pattern compiled from each declared key each time was the most
// expensive thing a frame did for a tile with nothing in it. The characters on
// either side are read as characters: a dash or an ellipsis before the verb is
// punctuation, and a letter of another script after the key is a word.
func pressIndex(text, key string) (int, bool) {
	if key == "" {
		return 0, false
	}
	lastOfKey, _ := utf8.DecodeLastRuneInString(key)
	for i := 0; i+len(pressVerb)+len(key) <= len(text); i++ {
		if !strings.EqualFold(text[i:i+len(pressVerb)], pressVerb) || !strings.HasPrefix(text[i+len(pressVerb):], key) {
			continue
		}
		if before, _ := utf8.DecodeLastRuneInString(text[:i]); i > 0 && isWordRune(before) {
			continue
		}
		after := i + len(pressVerb) + len(key)
		if next, _ := utf8.DecodeRuneInString(text[after:]); after < len(text) && isWordRune(lastOfKey) && isWordRune(next) {
			continue
		}
		return i, true
	}
	return 0, false
}

// saysToSelect is whether text already tells the reader to select something: the
// word, and not "selected" or "selection", which a sentence about an empty list
// has its own reasons to use.
func saysToSelect(text string) bool {
	const verb = "select"
	lower := strings.ToLower(text)
	for from := 0; ; {
		i := strings.Index(lower[from:], verb)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(verb)
		before, _ := utf8.DecodeLastRuneInString(lower[:start])
		after, _ := utf8.DecodeRuneInString(lower[end:])
		if (start == 0 || !isWordRune(before)) && (end == len(lower) || !isWordRune(after)) {
			return true
		}
		from = end
	}
}

// isWordRune is a character that is part of a word: a letter or a digit of any
// script, or an underscore.
func isWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// renderTile draws one preview panel in a box of the given width and height. The
// panel primitive guarantees exactly those cells, so overflowing content can never
// make a tile taller than the lines the canvas keeps for it: what does not fit is
// counted in the box's last line.
func renderTile(t tile, width, height int, selected, heavy bool) string {
	lines := drawTile(t, width, selected, height).within(t, height-2)
	// The profile beside the capability, not in a corner the panel drops
	// when it is short of room: two tiles of one capability against two
	// clusters are the same panel twice without it, and a tile about
	// production is the one panel whose name must not be the first thing
	// to go (tileHead.fit).
	head := t.head(time.Now()).fit(width)
	head.NoteColor, head.Heavy = t.color, heavy
	// The border says how bad the tile's answer is, in the two colours a folded
	// section's header uses for the same grade and for the same reason: the row
	// that carries the verdict is not always one the tile has room for, and a
	// border that was one grey in every state left the person reading each tile
	// to find out. It is the grade of the whole answer, cut rows included, and
	// the head and the cells say it in words for a terminal that shows no colour. A
	// grade the theme's `status:` setting quiets leaves the border grey: the grade
	// is the same, and the words still say it.
	if g, _ := tileGrade(t); g >= gradeWarn && theme.Coloured(g.kind()) {
		head.Attention, head.Severe = true, g == gradeBad
	}
	// A tile that says calls are parked is the one panel on the screen with a
	// clock on it, and it is not always on the first row of a dashboard somebody
	// arranged: the badge is in the border, where the eye is on the way past, and
	// not only in a line the tile has to be read to find. It is a request and no
	// grade, so the setting leaves it its colour.
	if waitingCalls(t.view) > 0 && !t.fromAnother() {
		head.Attention = true
	}
	head.Old = t.kept != nil && !t.kept.failed
	return panel(head, strings.Join(lines, "\n"), width, height, selected)
}

// searchResults filters the registry live, best match first. Every match is
// returned — the window is a rendering decision, made once, in
// renderSearchTile.
func (m Model) searchResults() []plugin.Capability {
	caps, _ := m.searchFound()
	return caps
}

// searchFound is searchResults with how each was found, which is what its row is
// marked by.
func (m Model) searchFound() ([]plugin.Capability, []match.Result) {
	// Straight from the registry rather than from the browse list: the two
	// answer the same question and only one of them has section headers in it.
	caps := m.reg.Capabilities()
	items := make([]searchItem, len(caps))
	for i, c := range caps {
		items[i] = itemOf(c)
	}
	find, _ := searchCall(m.query, m.reg.Capability)
	found := rankItems(find, items)
	out := make([]plugin.Capability, len(found))
	for n, r := range found {
		out[n] = caps[r.Index]
	}
	return out, found
}

// searchHint answers a query that names something that is not on the
// dashboard's search because it is not a capability, or is one that is not
// running: a first-run person typing pg or postgres into a dashboard that has
// neither is told what to run, not shown "no matches" or, worse, only the one
// unrelated capability whose name contains those letters.
//
// For a plugin it is the sentence the command line gives for the same word
// (plugindist.WordHint), so the two surfaces cannot disagree: an installed
// plugin that is waiting for approval is told to be approved and one that failed
// to start is told where the reason is, and neither is sent to an install that
// answers "already installed". It reads the registry for what is running, so a
// plugin that is never gets told to install itself.
//
// The plugin is the first word of the query, or the part before its first dot:
// a person reaching for a capability types `redis.key.list` or `mysql query`,
// and only the bare name was recognised, so those were answered with fuzzy
// matches for unrelated capabilities and, for `mysql query`, "no matches".
func (m Model) searchHint() string {
	word := strings.TrimSpace(m.query)
	if i := strings.IndexAny(word, " ."); i > 0 {
		word = word[:i]
	}
	if word == "" {
		return ""
	}
	if hint := panesHint(word); hint != "" {
		return hint
	}
	caps := m.reg.Capabilities()
	loaded := func(namespace string) bool {
		return slices.ContainsFunc(caps, func(c plugin.Capability) bool {
			return plugin.Namespace(c.ID) == namespace
		})
	}
	if hint, ok := plugindist.WordHint(word, loaded, m.untrusted, m.failed); ok {
		return hint
	}
	// The name is half typed for as long as it is being typed. No "did you mean" in
	// front, as the command line has: this is a line of results, each of them a guess,
	// and the command has to fit in a window of 80 columns.
	_, hint, _ := plugindist.WordGuess(word, loaded, m.untrusted, m.failed)
	return hint
}

// panesHint says where the two things a first-run person has to set up live,
// for the words they type for them. Plugins and profiles are panes and not
// capabilities, so the search found nothing for "plugin" or "profile" and, for
// "install plugin", the one capability whose summary says both, which reads as
// the install feature and is a package manager. The panes open on a key that is
// a letter of the query while the box is open (typing.go), so the way to them
// starts with leaving the box, which is the part nobody can guess from the box.
//
// The four words are the ones a first-run person reaches for, singular or
// plural. `index` is not one of them: it names a plugin index, which is a
// command and not a pane, and it is the first word of a search that is about
// something else entirely — `index bloat` on a database — where the line would
// answer a question nobody asked and take one of the few result rows.
func panesHint(word string) string {
	switch strings.TrimSuffix(strings.ToLower(word), "s") {
	case "plugin", "install":
		return "plugins: esc, then press p · or `rta plugin install <name>`"
	case "profile", "environment":
		return "profiles: esc, then press f · or `rta profile set <name>`"
	}
	return ""
}

// searchSlots is how many lines the open box has for what it answers: a fifth of
// the terminal's height, at least searchMatches and at most searchMatchesMax. It
// was three at every size, so a terminal sixty lines high showed three results
// and a hint over forty lines of tiles the person had stopped looking at: while
// the box is open the search is what they are doing, and the count in its
// border, which says how many more there are, is the part that stays honest at
// any size.
//
// It is read off the height the model draws in, and everything that measures
// the dashboard under the box reads the same number through gridTop.
func (m Model) searchSlots() int {
	return min(max(m.height/searchHeightShare, searchMatches), searchMatchesMax)
}

// searchTileHeight is the open box: its result lines and what surrounds them.
func (m Model) searchTileHeight() int { return searchChrome + m.searchSlots() }

// searchRows is how many matches the box shows right now: searchSlots, and one
// fewer while a hint keeps a line of its own. A query that names a plugin that is
// not running scores the capabilities of every other plugin on the words that are
// left (`qdrant.collection.list` found 56), and with the hint drawn only in a
// window with room, those unrelated rows pushed out the one line that said why
// qdrant was not among them.
func (m Model) searchRows() int {
	if m.searchHint() != "" {
		return m.searchSlots() - 1
	}
	return m.searchSlots()
}

// searchWindow returns the visible slice of matches and where it starts,
// keeping the selection inside it. The offset is derived rather than stored,
// so it cannot drift out of step with a selection the keys just moved.
func (m Model) searchWindow(results []plugin.Capability) ([]plugin.Capability, int) {
	rows := m.searchRows()
	if len(results) <= rows {
		return results, 0
	}
	sel := min(m.searchSel, len(results)-1)
	// The window follows the selection by the shortest move that keeps it
	// visible, which is one line per keypress once you are past the last row.
	first := max(0, sel-rows+1)
	return results[first : first+rows], first
}

// searchOpen reports whether the search has the keyboard or a query to show,
// which is when its box is drawn instead of the one-line bar.
func (m Model) searchOpen() bool { return m.searchEditing || m.query != "" }

// searchHeight is the lines the search takes right now, which is what the tiles
// under it are measured from (gridTop).
func (m Model) searchHeight() int {
	if m.searchOpen() {
		return m.searchTileHeight()
	}
	return searchBarHeight
}

// renderSearchBar is the search as it sits when nobody is using it: one line,
// with the inventory it would search. Selecting it moves the glyph and the
// colour, and not a border, because there is none to move — the glyph is what
// carries the selection on a terminal that shows no colour.
func (m Model) renderSearchBar(width int, selected bool) string {
	info := m.searchInfo + " — " + m.searchStartHint()
	glyph, text := theme.AccentTxt.Render(" ⌕ "), theme.Subtle.Render(info)
	if selected {
		glyph, text = theme.AccentTxt.Render(" ❯ "), theme.Key.Render(info)
	}
	return measure.Truncate(glyph+text, max(width, 1), "…")
}

// searchStartHint says what starts a search from where the selection is: the
// slash from anywhere, and enter as well when the line itself is selected.
func (m Model) searchStartHint() string {
	if m.selected == 0 {
		return "press / or enter to search"
	}
	return "press / to search"
}

// searchEmptyHints are what the open box says while nothing is typed, longest
// first: three words that find something on a first run, and the shape of an
// exact answer. The box is drawn at the width of the terminal, down to forty
// columns, so the line gives up its tail before it is cut.
var searchEmptyHints = []string{
	"try: password · dns · trust · or an ID such as sys.cpu",
	"try: password · dns · trust · sys.cpu",
	"try: password · dns · sys.cpu",
}

// searchEmptyHint is the longest of them that fits in width cells.
func searchEmptyHint(width int) string {
	for _, h := range searchEmptyHints {
		if measure.Width(h) <= width {
			return h
		}
	}
	return measure.Truncate(searchEmptyHints[len(searchEmptyHints)-1], max(width, 1), "…")
}

// renderSearchTile draws the full-width live search box: a query line and a
// window over the matches, updating on every keystroke.
func (m Model) renderSearchTile(width int, selected bool) string {
	prompt := theme.AccentTxt.Render("❯ ")
	switch {
	case m.searchEditing:
		prompt += m.query + theme.AccentTxt.Render("▌")
	case m.query != "":
		prompt += m.query
	default:
		prompt += theme.Subtle.Render(m.searchInfo)
	}

	lines := []string{prompt}
	results, found := m.searchFound()
	window, first := m.searchWindow(results)
	inner := width - 4 // what panel() leaves for a body line
	for i, c := range window {
		marker, style := "  ", theme.Subtle
		if first+i == min(m.searchSel, len(results)-1) {
			marker, style = theme.AccentTxt.Render("❯ "), theme.Key
		}
		tail := permissionLabel(c, m.needOf(c)) + " "
		line := marker + searchRow(c, found[first+i], style, inner-measure.Width(marker+tail)-2)
		// A caret on the first and last visible line says the list continues
		// in that direction — the same language the tile grid uses. It sits
		// against the right edge, where a scrollbar would be, so it reads as
		// a scroll position rather than as part of the summary.
		more := " "
		switch {
		case i == 0 && first > 0:
			more = theme.Subtle.Render("↑")
		case i == len(window)-1 && first+len(window) < len(results):
			more = theme.Subtle.Render("↓")
		}
		// What it is allowed to do rides in the same right-hand column the
		// catalogue uses, so the answer is in the same place on both screens.
		if inner > 0 {
			line = rightAlign(line, tail+more, inner)
		}
		lines = append(lines, line)
	}
	switch hint := m.searchHint(); {
	case hint != "":
		lines = append(lines, theme.Subtle.Render(measure.Truncate("  "+hint, max(inner, 1), "…")))
	case m.query != "" && len(results) == 0:
		lines = append(lines, theme.Subtle.Render("  no matches"))
	case m.query == "":
		// An empty query matches nothing (rankItems), so the rows the matches
		// would take are empty and the box was a prompt over blank lines.
		lines = append(lines, theme.Subtle.Render("  "+searchEmptyHint(max(inner-2, 1))))
	}

	// The border keeps to the box's own business; what `+` and the rest do while
	// it is open is the footer's to say (searchEditingItems), once.
	right := "press /"
	if m.searchEditing {
		right = "↑↓ pick · enter run · esc clear"
	}
	// The count is the honest part: it says three of eleven, so a match that
	// is not on screen is a known thing rather than a missing one.
	if n := len(results); n > m.searchRows() {
		right = fmt.Sprintf("%d/%d · ", min(m.searchSel, n-1)+1, n) + right
	}
	return panel(panelHead{Title: "⌕ search", Right: right, Heavy: m.noColor},
		strings.Join(lines, "\n"), width, m.searchTileHeight(), selected)
}

// searchRow is what the search box says of a capability it found, in room cells: its ID,
// cut in its middle where it is longer than that, and what it is for in what is left,
// where that is enough to say anything.
func searchRow(c plugin.Capability, by match.Result, style lipgloss.Style, room int) string {
	const between = "  "
	line := drawMatched(cutID(c.ID, max(room, 1)), c.ID, by.Marks(c.ID), style)
	left := room - measure.Width(line+between)
	if left < minSearchSummary {
		return line
	}
	summary := titled(c, c.Summary, left)
	return line + between + drawMatched(cutWords(summary, left), summary, by.Marks(summary), theme.Subtle)
}

// minSearchSummary is the fewest cells of a summary the search box draws.
const minSearchSummary = 8

// dashFooterItems is every key the dashboard answers: what enter does where the
// selection is, then the selected tile's own verbs, then the dashboard's, all
// from the one vocabulary in keys.go.
//
// In that order because it is the bar's (leads): opening what is selected is what
// the screen is for, and after it a verb of the tile's own, which no other tile
// has. The search leads on a tile that has none.
func (m Model) dashFooterItems() []hintItem {
	if m.searchEditing {
		return searchEditingItems()
	}
	own := m.dashOwnItems()
	items, own := own[:1:1], own[1:]
	if m.selected > 0 && m.selected < len(m.tiles) {
		t := m.tiles[m.selected]
		for _, a := range m.offeredTileActions(m.selected) {
			items = append(items, leads(a.hint()))
		}
		if hint, ok := copyHint(t.cap, m.tileReturned(m.selected)); ok {
			items = append(items, leads(hint))
		}
		if t.paused() {
			items = append(items, leads(labelled(bindRerun, "ask again")))
		}
		if t.deferred(time.Now()) {
			items = append(items, leads(labelled(bindRerun, "run")))
		}
		if o := m.signInHere(); o != nil {
			items = append(items, signInItem(o))
		}
		if t.withdraws() {
			for i, h := range own {
				if h.display == bindHide.display {
					own[i] = labelled(bindHide, "remove")
				}
			}
		}
	}
	return append(items, own...)
}

// searchEditingItems is the bar while the search box holds the keyboard, which
// is a different vocabulary from the dashboard's: `q`, `f`, `p`, `t`, `H`, `b`
// and the brackets are letters of a query there, so advertising them told
// somebody mid-search that `q quit` and `p plugins` work when they only type.
// What the box answers is what updateSearch handles, and nothing else.
func searchEditingItems() []hintItem {
	return []hintItem{
		leads(hintItem{
			display: "↑↓", label: "pick", rank: rankPrimary, group: groupNavigate,
			keys: []string{"up", "down", "ctrl+p", "ctrl+n", "tab", "pgup", "pgdown"},
		}),
		leads(enterActs("run")), leads(item(bindAddResult)), labelled(bindBack, "clear"),
		{display: "ctrl+c", label: "quit", rank: rankLeave, keys: []string{"ctrl+c"}, group: groupNavigate},
	}
}

// dashOwnItems are the keys the dashboard answers to whatever is selected: enter
// first, then moving around, the panes, and the ways out. Separate from
// dashFooterItems because the claimed-key set in offeredTileActions has to be
// exactly these and not the tile actions standing beside them.
//
// A dashboard with sections adds the two keys that fold, and nothing else is
// different about one that has none. On a header, enter folds instead of
// opening — there is no tile to open — and H is not offered, since it hides a
// tile and a header is not one.
func (m Model) dashOwnItems() []hintItem {
	open := labelled(bindOpen, "details")
	switch {
	case m.selected < 0:
		open = hintItem{
			display: bindOpen.display, label: m.foldVerb(m.header), rank: bindOpen.rank, group: groupArrange,
			keys: []string{"enter", " ", "space"},
		}
	case m.selected == 0:
		open = alias(labelled(bindOpen, "search"), bindSearch.keys...)
	case m.selected < len(m.tiles) && m.tiles[m.selected].refusal != nil:
		open = labelled(bindOpen, "why")
	case m.selected < len(m.tiles) && m.tiles[m.selected].onDemand:
		open = item(bindOpen)
	}
	items := []hintItem{
		leads(open), item(bindSelect),
		item(bindProfile), item(bindPlugin), item(bindTheme),
	}
	if m.offersNextProblem() {
		items = append(items, item(bindNextProblem))
	}
	// The search line is neither moved nor hidden: both keys do nothing on it,
	// and a bar that offered them taught two keys that were not answered.
	if m.selected != 0 {
		items = append(items, item(bindMove))
	}
	if m.selected > 0 {
		items = append(items, item(bindSize), item(bindHide))
	}
	if i := m.lastChange(); i >= 0 {
		undo := item(bindUndo)
		undo.detail = m.changes[i].offer
		items = append(items, undo)
	}
	items = append(items, item(bindView))
	items = append(items, item(bindAdd))
	items = append(items, m.unlockItem())
	if m.hasSections() {
		all := item(bindFoldAll)
		if m.selected < 0 {
			all = leads(all)
		}
		items = append(items, item(bindFold), all)
	}
	// Beside the search line, the other way to find a capability.
	browse := item(bindBrowse)
	if m.selected == 0 {
		browse = leads(browse)
	}
	items = append(items, browse)
	if m.selected != 0 {
		items = append(items, leads(item(bindSearch)))
	}
	return append(items, item(bindQuit))
}

// offeredTileActions are the selected tile's actions the dashboard can
// actually run, which is not all of the ones it declares.
//
// dashboardKeys answers `t`, `f`, `p` and the rest of the pane keys in its own
// switch and returns handled, so the `default:` branch that consults
// selectedAction is never reached for them. note.list declares `t to-do/note`
// and the dashboard claims `t` for the theme form, and the bar used to print
// both — `t to-do/note` among the tile's actions and `t theme` among the pane
// keys, two verbs for one key on two lines of the same footer, with only the
// theme form ever opening.
//
// The action is not lost, only the tile's one-key shortcut to it: `enter`
// opens the tile and the same action is there on the result pane, which claims
// no pane keys of its own. Filtering here rather than moving note.list's key
// off `t` keeps the note toggle spelled the same way in the list and on a
// note's own page, which is the point of one table driving every surface.
//
// The claimed set is derived from dashOwnItems rather than listed again here,
// so it cannot drift from the bar when a pane key moves. `!` is claimed at any time,
// and is on the bar only while something needs attention: pressed with nothing wrong
// it says so, and an action offered on it would be that press.
//
// A key once, with every label it has: several lists of a page may bind one
// key (plugin.Action.Section), and a tile has no row to say which list it is
// for, so offered once per action, the footer read "o show · o open".
//
// And none that acts on a record while the tile says it has nothing to ask about here
// (quietSentence): there is no row to pick, on the tile or on the page the key opens.
func (m Model) offeredTileActions(i int) []capAction {
	_, quiet := quietSentence(m.tiles[i])
	claimed := map[string]bool{}
	for _, h := range append(m.dashOwnItems(), item(bindNextProblem)) {
		for _, k := range h.keys {
			claimed[k] = true
		}
	}
	var offered []capAction
	for _, a := range m.tiles[i].actions {
		if a.key == "enter" {
			continue // enter opens the tile itself
		}
		if quiet && a.src != srcNone {
			continue
		}
		if claimed[a.key] {
			continue
		}
		claimed[a.key] = true
		a.label = labelsOf(m.tiles[i].actions, a.key)
		offered = append(offered, a)
	}
	return offered
}

// dashFooter renders it.
//
// A method rather than an expression inside dashboardView because the row
// budget has to know how tall it came out — a footer that wraps to two lines
// and a grid that still reserves one is how a tile row ends up drawn under the
// terminal's last line.
func (m Model) dashFooter() string { return m.footerFor(modeDashboard) }

// dashboardView lays the search bar and uniform preview tiles out.
func (m Model) dashboardView() string {
	m = m.withLayout()
	header := theme.Title.Render(" rta") + theme.Subtle.Render("  dashboard")
	// Where am I. The one fact worth spending header space on: every tile below
	// is showing that environment, and every command run from this screen lands
	// in it. A person who has to press a key to find that out will find it out
	// after the command.
	if badge := m.activeBadge(); badge != "" {
		header += " " + m.paintBadge(badge)
	}
	// And which screen of the dashboard this is, when it is not the one every
	// machine has: tiles below are the view's, and H, + and [ ] write to it.
	//
	// The name is a key in a config file, which a drop-in or a repository can
	// bring, and so it is shown as every listed name is (plugin.ListedName):
	// as it is when it reads as itself, quoted with each character a person
	// would not see written out when it does not. Drawn raw, a name carried an
	// escape that coloured the rest of the line, an OSC 8 that made the word
	// beside it a link, a one-byte CSI the terminal acts on, and a newline that
	// started a second header line.
	if m.view != "" {
		header += theme.Subtle.Render("  view " + plugin.ListedName(m.view))
	}
	// And whether the secret store is open in this process — the other fact
	// about "where am I" that changes what the next keystroke can reach.
	if badge := m.storeBadge(); badge != "" {
		header += " " + badge
	}
	footer := m.dashFooter()
	if len(m.tiles) == 0 {
		return header + "\n" + m.withStrip(theme.Subtle.Render("  no tiles available")) + "\n" + footer
	}

	search := m.renderSearchBar(m.width, m.selected == 0)
	if m.searchOpen() {
		search = m.renderSearchTile(m.width, m.selected == 0)
	}
	search = m.withStrip(search)

	if len(m.places()) == 0 {
		frame := header + "\n" + search + "\n" + footer
		// Said when there is room, for a dashboard with nothing under the search
		// bar looks like one that failed to load, and its footer offers to
		// select, move and hide what is not there.
		if m.height-lipgloss.Height(frame) >= 1 {
			note := "  no tiles — p brings hidden ones back, + adds one"
			frame = header + "\n" + search + "\n" + theme.Subtle.Render(measure.Truncate(note, max(m.width, 1), "…")) + "\n" + footer
		}
		return frame
	}

	if !m.tilesFit() {
		return m.tooSmallFrame(header, search, footer)
	}

	switch above, below := m.windowTop() > 0, m.windowTop() < m.maxScroll(); {
	case above && below:
		header += m.moreHint(header, "↕")
	case above:
		header += m.moreHint(header, "↑")
	case below:
		header += m.moreHint(header, "↓")
	}
	return aboveFooter(header+"\n"+search+"\n"+m.paintWindow(), footer, m.height)
}

// tooSmallNote is what the tile area says when no tile fits in it.
const tooSmallNote = "terminal too small, enlarge it to see tiles"

// tooSmallNotes are what it says when the terminal is too narrow for that, whole
// words at a time: the sentence, the part of it that says what is the matter, and
// the least that does. A sentence cut where the edge falls is "terminal too smal…"
// on the terminals that most need it.
var tooSmallNotes = []string{tooSmallNote, "terminal too small", "too small"}

// tooSmallLine is the longest of tooSmallNotes that fits, drawn muted and
// indented as the other notes under the search are.
func (m Model) tooSmallLine() string {
	for _, note := range tooSmallNotes {
		if line := "  " + note; m.width <= 0 || measure.Width(line) <= m.width {
			return theme.Subtle.Render(line)
		}
	}
	return theme.Subtle.Render(measure.Truncate("  "+tooSmallNotes[len(tooSmallNotes)-1], max(m.width, 1), "…"))
}

// tooSmallFrame is the dashboard on a terminal with no room for a row of tiles:
// the header, the search and the footer, and one muted line where the tiles
// would be, when the terminal has a line to spare, that says why they are not
// there. A dashboard that draws nothing under its search looks like one that
// failed to load, which is what the note for a dashboard with no tiles is for.
func (m Model) tooSmallFrame(header, search, footer string) string {
	top := header + "\n" + search
	if m.height-lipgloss.Height(top+"\n"+footer) >= 1 {
		top += "\n" + m.tooSmallLine()
	}
	return aboveFooter(top, footer, m.height)
}

// moreHint is the header's pointer to what is off the screen, in the direction
// of arrow: the arrow and the word, or the arrow alone when the word does not
// fit after what the header already says, or nothing when not even that does.
// The terminal cuts a line at its edge wherever the edge falls, and "↓ mo" says
// less than the arrow did.
func (m Model) moreHint(header, arrow string) string {
	for _, hint := range []string{"  " + arrow + " more", "  " + arrow} {
		if m.width <= 0 || measure.Width(header)+measure.Width(hint) <= m.width {
			return theme.Subtle.Render(hint)
		}
	}
	return ""
}

// aboveFooter puts footer under top, and cuts top from its bottom when the two
// together are taller than the terminal: the window is as tall as the room there is,
// but the header and the open search are the height they are, and on a terminal a few
// rows high the footer, which is where "q quit" is, was the part that fell off.
func aboveFooter(top, footer string, height int) string {
	if height > 0 {
		lines := strings.Split(top, "\n")
		if room := max(height-lipgloss.Height(footer), 0); len(lines) > room {
			if room == 0 {
				return footer
			}
			top = strings.Join(lines[:room], "\n")
		}
	}
	return top + "\n" + footer
}
