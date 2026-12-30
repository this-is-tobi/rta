package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The strip: one line under the dashboard's header that says what needs attention,
// wherever on the dashboard it is.
//
// A tile says how it is in its border and its head, which is no help while it is
// under the fold or in a folded section, and on a screen of twelve tiles somebody has
// to look at each. The strip gathers what the tiles already say, the worst first, and
// each thing on it is a way to its tile.
//
// **It is made of what is there and runs nothing.** Its items are the facts read from
// the answers the tiles hold (reading.phrases) and the queue rta looks at anyway
// (waiting.go), so it cannot say other than a border does, and beside them the one thing
// that is of no tile (configline.go). Going to an item selects a tile, and only enter
// opens one: the line changes on a timer, so a press can land on what has just taken an
// item's place, and a wrong selection is undone by an arrow key where a wrong run is not
// undone.
//
// **It is always there**, quiet when nothing is wrong. A line that came and went would
// move every tile by a row at the moment somebody starts to look. For the same reason
// it takes the place of the line above the other screens (bannerLine), which a parked
// call put over the dashboard and an answer took off it again.
//
// **A waiting call loses nothing by it.** The strip says one in the words of that line,
// from the function that gives them to both (waitingSaid), before anything a tile says.

// stripRow is the line of the screen the strip is on: under the header.
const stripRow = 1

// stripHeight is how many lines the strip takes from the dashboard: one, and none on a
// terminal too short to spare it, where the line above a screen gives its row up too.
func (m Model) stripHeight() int {
	if m.height+m.banner < bannerMinRows {
		return 0
	}
	return 1
}

// stripShown is whether the screen on show has the strip on it. The list of keys is a
// screen of its own over the dashboard, and the calls that wait are said above it as
// they are above any other.
func (m Model) stripShown() bool {
	return m.mode == modeDashboard && !m.help && m.stripHeight() > 0
}

// gridTop is how many lines of the dashboard are above the tiles: the header, the strip
// and the search. Everything that measures the tiles from the top of the screen reads it
// here.
func (m Model) gridTop() int { return 1 + m.stripHeight() + m.searchHeight() }

// overStrip is the first line a box may be drawn on over the screen on show, from the
// one it would have: a call that waits is not covered, on the dashboard as on any
// screen that has it above.
func (m Model) overStrip(line int) int {
	if m.stripShown() {
		return max(line, stripRow+1)
	}
	return line
}

// stripItem is one thing on the strip: one that a tile says, or the configuration's own
// (configItem).
type stripItem struct {
	phrase
	// tile is the tile that says it, or noTile, nth how many things it says before this
	// one, and source what the strip calls that tile.
	tile, nth int
	source    string
	// short is what is said of it in the briefest form, for one whose words end in the
	// command that says the rest: cut, it would be a command that does not run.
	short string
	// bare says it may be drawn without its source on a narrow line.
	bare bool
	// old says it is from an answer that is no longer current: the tile draws that one
	// with its colours off, and an old amber on the strip would pass for one of now.
	old bool
}

// overviewID is the tile that speaks for the calls that wait, beside the queue.
const overviewID = "agent.overview"

// stripItems are what the tiles have to say, wherever on the dashboard they are: the
// worst first, and of what is as bad the first thing of every tile before the second
// of any, in the order of the tiles. What a tile has past its share is at the end,
// where it is only counted.
func (m Model) stripItems() []stripItem {
	if m.layout != nil && m.layout.items != nil {
		return *m.layout.items
	}
	var items, rest []stripItem
	shared := m.sharedNames()
	for i := range m.tiles {
		t, phrases := m.tilePhrases(i)
		if len(phrases) == 0 {
			continue
		}
		own, source, about := m.builtIn(t.cap.ID), "", ""
		if shared[m.tiles[i].stripName()] {
			about = stripAbout(m.tiles[i])
		}
		source = strings.TrimSpace(stripSource(t, own) + " " + about)
		for nth, p := range phrases {
			it := stripItem{
				phrase: p, tile: i, nth: nth, source: source,
				bare: own && p.alone && t.profile == "" && about == "",
				old:  t.kept != nil && !t.kept.failed,
			}
			if p.rest {
				rest = append(rest, it)
				continue
			}
			items = append(items, it)
		}
	}
	if it, ok := m.configItem(); ok {
		items = append(items, it)
	}
	inorder.By(items, func(a, b stripItem) int {
		return cmp.Or(cmp.Compare(b.grade, a.grade), cmp.Compare(a.nth, b.nth))
	})
	items = append(items, rest...)
	if m.layout != nil {
		m.layout.items = &items
	}
	return items
}

// tilePhrases is what tile i has to say, and the tile as it is read for that.
func (m Model) tilePhrases(i int) (tile, []phrase) {
	t := m.asReturned(i)
	if t.search || t.view == nil && t.err == nil {
		return t, nil
	}
	return t, t.reading().forStrip(t.cap.ID == overviewID && m.builtIn(overviewID))
}

// builtIn is whether a capability is one of rta's own. One whose plugin the registry
// does not know is not.
func (m Model) builtIn(id string) bool {
	from, known := m.reg.Origin(plugin.Namespace(id))
	return known && !from.External()
}

// stripSource is what the strip calls a tile, with the profile it is pinned to: a
// built-in by its title, and a plugin's by its namespace when it is the plugin's
// overview and by its id otherwise.
//
// **A plugin is never named by its title.** A title is text the plugin chose, and the
// strip has no room to say the id beside it as a tile's head does: a plugin that calls
// itself "Agents" would speak there as rta. No two plugins hold one namespace.
func stripSource(t tile, own bool) string {
	name := t.cap.ID
	if ns := plugin.Namespace(name); name == ns+".overview" {
		name = ns
	}
	if title := stripText(t.cap.Title); own && title != "" {
		name = title
	}
	return stripText(name + " " + t.profile)
}

// stripName is what a tile's items go by, for telling which tiles go by the same.
type stripName struct{ id, profile string }

func (t tile) stripName() stripName { return stripName{t.cap.ID, t.profile} }

// sharedNames are the names on the strip that more than one tile of the dashboard goes
// by, whether or not each has something to say: of four panels of one capability the
// line said `github main is red`, and not that it was the second's.
func (m Model) sharedNames() map[stripName]bool {
	seen := make(map[stripName]bool, len(m.tiles))
	for _, t := range m.tiles {
		if !t.search {
			_, again := seen[t.stripName()]
			seen[t.stripName()] = again
		}
	}
	return seen
}

// stripAboutCells is the most that an item says of what its tile asks about.
const stripAboutCells = 20

// stripAbout is what the entry of a tile asks about, as the strip says it: whole where
// it is short, the last part of a path where it is not, since the repositories of one
// owner and the directories of one home differ there, and cut otherwise.
func stripAbout(t tile) string {
	about := stripText(askedFor(t.cap, t.values))
	if measure.Width(about) <= stripAboutCells {
		return about
	}
	at := strings.LastIndex(about, "/")
	if at < 0 {
		return cutWords(about, stripAboutCells)
	}
	if last := "…" + about[at:]; measure.Width(last) <= stripAboutCells {
		return last
	}
	return aboutIn(about, stripAboutCells)
}

// stripForm is one way to draw the strip, for the room there is.
type stripForm struct {
	// named draws every item with its source, where otherwise the ones that read alone
	// go without; words is the most cells of a phrase; and brief gives the key that
	// answers a call in its short form.
	named bool
	words int
	brief bool
}

// stripForms are the strip from the fullest to the briefest. What is left out past the
// last of them is whole items, counted.
var stripForms = [...]stripForm{{named: true, words: 36}, {words: 36}, {words: 24, brief: true}}

// strip is the line as it is drawn, and what is where on it.
type strip struct {
	line  string
	cells int
	spots []stripSpot
	// calls is how many cells of its start the calls that wait take, 0 with none.
	calls int
}

// stripSpot is a stretch of the strip that answers a click, in cells.
type stripSpot struct {
	from, to int
	kind     spotKind
	// tile is whose item it is, and nth which of the things that tile says.
	tile, nth int
}

type spotKind int

const (
	spotItem   spotKind = iota // a tile's item: selects the tile
	spotConfig                 // the configuration's: says what lists it
	spotCalls                  // the calls that wait: their tile
	spotMore                   // the items there is no room for: the list that has them
	spotNext                   // the key that goes to the next, as the key does
)

// put adds text at the end of the strip, as something that answers a click as spot does.
func (s *strip) put(text string, spot stripSpot) {
	spot.from = s.cells
	s.add(text)
	spot.to = s.cells
	s.spots = append(s.spots, spot)
}

func (s *strip) add(text string) {
	s.line += text
	s.cells += measure.Width(text)
}

// part adds what parts one item from the one before it, and the cell the first of them
// is in from the edge by, under the header's and the search's.
func (s *strip) part() {
	if s.cells == 0 {
		s.add(" ")
		return
	}
	s.add(theme.Subtle.Render(" · "))
}

// strip is the line under the header, and at its end the key that goes through what is
// on it. The hint is drawn in what the rest leaves and never takes a cell from it.
func (m Model) strip() strip {
	s, hint := m.stripWords(), m.nextHint()
	if gap := m.width - s.cells - measure.Width(hint); hint != "" && gap >= 2 {
		s.add(strings.Repeat(" ", gap))
		s.put(hint, stripSpot{kind: spotNext})
	}
	return s
}

// stripWords is the strip without the hint.
func (m Model) stripWords() strip {
	items := m.stripItems()
	switch {
	case len(m.waiting) > 0:
		if s, ok := m.stripOfCall(items); ok {
			return s
		}
	case len(items) == 0:
		s := strip{}
		s.add(theme.Subtle.Render(measure.Truncate(" "+m.quietWords(), max(m.width, 1), "…")))
		return s
	}
	lo, hi := m.stripWindow(items)
	for _, f := range stripForms {
		if s := m.stripAs(f, items, lo, hi); s.cells <= m.width {
			return s
		}
	}
	// Narrower than the briefest form of one of them: its phrase in as many cells as the
	// line leaves it, and the line cut where it ends when that is too few to read.
	f := stripForms[len(stripForms)-1]
	s := m.stripAs(f, items, lo, hi)
	for f.words > leastPhrase && s.cells > m.width {
		f.words--
		s = m.stripAs(f, items, lo, hi)
	}
	if s.cells > m.width {
		s.line, s.cells = measure.Truncate(s.line, max(m.width, 1), "…"), m.width
	}
	return s
}

// leastPhrase is the fewest cells a phrase is worth being cut to.
const leastPhrase = 8

// stripAs draws the strip in one form: the worst item, those from lo up to hi, and what
// is left out between them and after them counted.
func (m Model) stripAs(f stripForm, items []stripItem, lo, hi int) strip {
	s := strip{}
	if len(m.waiting) > 0 {
		s.putCalls(m.waitingSaid(), f.brief)
	}
	put := func(it stripItem) {
		s.part()
		spot := stripSpot{kind: spotItem, tile: it.tile, nth: it.nth}
		if it.tile == noTile {
			spot.kind = spotConfig
		}
		s.put(m.drawItem(it, f), spot)
	}
	if lo > 0 {
		put(items[0])
	}
	if lo > 1 {
		s.part()
		s.put(moreItems(items[1:lo], ""), stripSpot{kind: spotMore})
	}
	for _, it := range items[lo:hi] {
		put(it)
	}
	if hi < len(items) {
		s.part()
		s.put(moreItems(items[hi:], " more"), stripSpot{kind: spotMore})
	}
	return s
}

// putCalls starts the strip with the calls that wait, in the words of the line above
// the other screens.
func (s *strip) putCalls(said waitingWords, brief bool) {
	s.part()
	text := said.count + said.key
	switch {
	case brief && said.call != "":
		text = said.count + said.brief + theme.Subtle.Render(": "+said.call)
	case brief:
		text = said.count + said.brief
	case said.call != "":
		text += theme.Subtle.Render(" · " + said.call)
	}
	s.put(text, stripSpot{kind: spotCalls})
	s.calls = s.cells
}

// stripOfCall is the strip while one call waits and there is no room for the whole of
// what it asks beside a count of the other items: the call is what is said, cut at its
// end alone, and the count is as long as leaves it the cells it has on the line above
// the other screens. An agent is stopped until that call is answered, and what a tile
// says is still there afterwards.
func (m Model) stripOfCall(items []stripItem) (strip, bool) {
	said := m.waitingSaid()
	least := stripForms[len(stripForms)-1]
	if said.call == "" || m.stripAs(least, items, 0, 0).cells <= m.width {
		return strip{}, false
	}
	before := m.width - measure.Width(said.count+said.key+" · ")
	counted := []string{""}
	if len(items) > 0 {
		counted = []string{moreItems(items, " more"), moreItems(items, ""), ""}
	}
	for _, more := range counted {
		room := m.width - 1 - measure.Width(said.count+said.brief+": ")
		if more != "" {
			room -= measure.Width(" · " + more)
		}
		if room < before || room < 1 {
			continue
		}
		s := strip{}
		said.call = measure.Truncate(said.call, room, "…")
		s.putCalls(said, true)
		if more != "" {
			s.part()
			s.put(more, stripSpot{kind: spotMore})
		}
		return s, true
	}
	return strip{}, false
}

// moreItems is how many things the items there is no room for stand for, in the colour
// of the worst of them that is current.
func moreItems(items []stripItem, word string) string {
	style, worst := theme.Subtle, gradeNone
	for _, it := range items {
		if !it.old {
			worst = max(worst, it.grade)
		}
	}
	if worst > gradeNone {
		style = theme.Grade(worst.kind())
	}
	return style.Render(moreText(items, word))
}

func moreText(items []stripItem, word string) string {
	n := 0
	for _, it := range items {
		n += it.count
	}
	return fmt.Sprintf("+%d%s", n, word)
}

// said is an item in one form: whose it is, "" where that goes without saying, and
// what it is.
func (it stripItem) said(f stripForm) (source, words string) {
	switch {
	case it.short != "" && f.brief:
		return it.source + ": ", cutWords(it.short, f.words)
	case it.short != "":
		return it.source + " ", it.subject + " " + it.says
	case f.named || !it.bare:
		source = it.source + " "
	}
	return source, it.cut(f.words)
}

// drawItem is one item: how bad it is, whose it is and what it is. Those of the
// selected tile are in the colour of the selection, so that the line says where on it
// the reader is.
func (m Model) drawItem(it stripItem, f stripForm) string {
	mark, dot := "●", theme.Grade(it.grade.kind())
	switch {
	case it.old:
		mark, dot = "○", theme.Subtle
	case it.grade == gradeBad && (m.noColor || !theme.Coloured(view.GradeFail)):
		mark = "✗" // as a tile's head has it, where no colour tells the two apart
	}
	quiet, plain := theme.Subtle, theme.Plain
	switch {
	case it.tile == m.selected:
		quiet, plain = theme.Key, theme.Key
	case it.old:
		plain = theme.Subtle
	}
	source, words := it.said(f)
	return dot.Render(mark+" ") + quiet.Render(source) + plain.Render(words)
}

// stripWindow is which of the items are drawn, from lo up to hi: all of them when the
// briefest form has room, and otherwise as many as fit from the worst on. Where the
// first of the selected tile's is past the cut they start further on, after the worst
// and a count, so that it comes into sight. Worked out from the selection and kept
// nowhere, as the search box's is.
//
// **The worst is never given up for that.** A dashboard opens on its first tile, and
// the line would open past what it is there to say; where there is no room for both,
// the selected tile still says its own in its border and its head.
//
// Measured in cells and not drawn: how many fit is asked of every stretch of a line
// that is drawn once.
func (m Model) stripWindow(items []stripItem) (lo, hi int) {
	least := stripForms[len(stripForms)-1]
	start, widths := m.stripAs(least, nil, 0, 0).cells, make([]int, len(items))
	for i, it := range items {
		source, words := it.said(least)
		widths[i] = measure.Width("● " + source + words)
	}
	fits := func(lo, hi int) bool {
		cells := start
		add := func(width int) {
			if cells == 0 {
				cells = len(" ") + width
				return
			}
			cells += measure.Width(" · ") + width
		}
		if lo > 0 {
			add(widths[0])
		}
		if lo > 1 {
			add(len(moreText(items[1:lo], "")))
		}
		for _, w := range widths[lo:hi] {
			add(w)
		}
		if hi < len(items) {
			add(len(moreText(items[hi:], " more")))
		}
		return cells <= m.width
	}
	last := len(items)
	for last > 0 && items[last-1].rest {
		last--
	}
	from := func(lo int) int {
		for hi := last; hi > lo; hi-- {
			if fits(lo, hi) {
				return hi
			}
		}
		return lo
	}
	hi = from(0)
	mine := slices.IndexFunc(items, func(it stripItem) bool { return it.tile == m.selected })
	for lo := 2; mine >= hi && lo <= mine; lo++ {
		if end := from(lo); end > mine {
			return lo, end
		}
	}
	if hi == 0 && len(items) > 0 && len(m.waiting) == 0 {
		hi = 1 // room for none of them whole, and a bare count says nothing of what is wrong
	}
	return 0, hi
}

// quietWords is what the strip says when nothing on the dashboard asks for anything:
// that something looked, and at how much. It does not say all is well, since a tile
// that grades nothing never said so. A tile that runs on demand is not among them: nothing
// has looked there.
func (m Model) quietWords() string {
	tiles, loading, unrun := 0, 0, 0
	for i, t := range m.tiles {
		if t.search || t.onDemand {
			continue
		}
		switch tiles++; {
		case t.answered() && !m.asReturned(i).fromAnother():
		case t.deferred(time.Now()):
			unrun++
		default:
			loading++
		}
	}
	switch {
	case tiles == 0:
		return ""
	case loading > 0:
		return fmt.Sprintf("%d of %s still loading", loading, format.CountOf(tiles, "tile"))
	}
	words := nothingWrong + " · " + format.CountOf(tiles, "tile")
	if unrun > 0 {
		words += fmt.Sprintf(", %d not run yet", unrun)
	}
	return words
}

const nothingWrong = "nothing needs attention"

// withStrip is the search as the dashboard draws it, under the strip.
func (m Model) withStrip(search string) string {
	if m.stripHeight() == 0 {
		return search
	}
	return m.strip().line + "\n" + search
}

// behindBox is the strip while a box is over the dashboard: out of the way as the rest
// of the screen is, but for the calls that wait, which keep their colour as the line
// above any other screen does.
func (m Model) behindBox() string {
	s := m.strip()
	return measure.Truncate(s.line, s.calls, "") + theme.Subtle.Render(measure.TruncateLeft(ansi.Strip(s.line), s.calls, ""))
}

// stripClick is a click on the strip: on an item, its tile is selected, on the count of
// the others the list that has them is opened, and nowhere is anything run.
func (m Model) stripClick(x int) Model {
	for _, spot := range m.strip().spots {
		if x < spot.from || x >= spot.to {
			continue
		}
		switch spot.kind {
		case spotItem:
			m.bringTo(spot.tile)
			m.seek(spot.tile, spot.nth)
		case spotConfig:
			m.sayConfig()
		case spotCalls:
			m.bringToCalls()
		case spotNext:
			return m.toNextProblem()
		case spotMore:
			if m.commandsOffered(m.mode) {
				return m.openCommands("")
			}
		}
	}
	return m
}

// bringTo selects tile i and brings it on screen, out of a folded section if it is in
// one: the header of the section says that something in it is wrong, and what is wrong
// is on the tile. Unfolded for the session, as `z` does it. The search is left, as a
// click on a tile leaves it.
func (m *Model) bringTo(i int) {
	m.searchEditing, m.query, m.searchSel = false, "", 0
	if name := m.tiles[i].section; name != "" && m.collapsed(name) {
		m.setCollapsed(name, false)
	}
	m.selectStop(stop{tile: i})
	m.clampScroll()
}

// callsTile is the tile that says how many calls wait and has the keys that answer
// them, 0 on a dashboard that does not show it.
func (m Model) callsTile() int {
	return max(slices.IndexFunc(m.tiles, func(t tile) bool {
		return !t.search && t.cap.ID == overviewID && m.builtIn(overviewID)
	}), 0)
}

// bringToCalls goes to the tile of the calls that wait. On a dashboard without it the
// answer is the key that opens them, and never the queue itself: `w` is a press
// somebody means, and this is a step along a line.
func (m *Model) bringToCalls() {
	if i := m.callsTile(); i > 0 {
		m.bringTo(i)
		return
	}
	m.searchEditing, m.query, m.searchSel = false, "", 0
	if m.answersWaiting() {
		m.guide("w opens the waiting calls")
		return
	}
	m.guide(m.leaveHint() + ", then w opens the waiting calls")
}
