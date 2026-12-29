package tui

import (
	"cmp"
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
)

// What a key of a row opens, its page or its log, beside the list it was opened from,
// where the terminal has the room for both (splitFrom), and over it where it has not.
//
// A page over its list takes the list away, and comparing two rows was opening one,
// reading it, going back and opening the other. Beside it, the next row is a key away and
// the page is read with the rows it is one of.
//
// **One side has the keys, and it is the answer of the Model** (answerState), as it is
// when it has the screen to itself. The other side is what was kept of the answer that was
// there before, whole (otherSide), and is drawn and nothing else. Tab exchanges the two.
// So a key, a filter, a refresh, a question or a gate works on one answer, the one on the
// screen that is lit, and none of them has to ask which: a second set of rows to act on
// would be a second chance to act on the wrong one.
//
// **Nothing runs because the cursor moved, a side got the keys or the screen was laid out
// anew.** With the keys in the list the page stays the one that was opened, its border
// says of what, and enter on another row opens that one's in its place, through runAction
// and its gates. A page that followed the cursor would be a call a keystroke, as a record
// that did would be (inspect.go). Nor is a side read again while the other has the keys:
// a page that refreshes itself does it with them, and says it is live with them.
//
// Which two stand together is told by the trail and not remembered: a page is one step
// further from where the flow began than its list (depth). An answer that takes the
// screen for a moment, a failure or a question, is further still, and the two are side by
// side again when it is left.

// otherSide is the answer on the side that does not have the keys. Never changed in place:
// a Model is copied for every message, and a copy that is dropped would have moved the
// cursor of the one that is kept.
type otherSide struct {
	answerState
	// list says it stands at the left: the list, while what was opened from it has the
	// keys. Otherwise it is what was opened, and the list has them.
	list bool
	// level is how deep in the trail the list of the two is.
	level int
	// under is what stood at the left of that list, where it was itself opened from
	// another: closing what is beside it puts the two back.
	under *otherSide
}

// depth is how many answers were opened one from the other to get to the one that has the
// keys. While a call runs it is the depth its answer lands at: a write that answers in the
// footer comes back to the page it was pressed on.
func (m Model) depth() int {
	id := m.current.ID
	if m.mode == modeRunning && m.refreshPending && !m.result.preview {
		id = m.result.cap.ID
	}
	if n := len(m.trail); n > 0 && m.trail[n-1].cap.ID == id {
		return n
	}
	return len(m.trail) + 1
}

// adjoins reports whether the other side is the list of what has the keys, or what was
// opened from it, and not one of an answer further up.
func (m Model) adjoins() bool {
	switch {
	case m.beside == nil:
		return false
	case m.beside.list:
		return m.depth() == m.beside.level+1
	}
	return m.depth() == m.beside.level
}

// split reports whether two answers are on the screen. Not over the record of a row of the
// page that has the keys, which stands beside that page and in the place of its list; the
// record of a row of the list gives way to the page instead, whose key was pressed later.
func (m Model) split() bool {
	if !m.adjoins() || m.full || m.width < splitFrom || m.mode == modeRunning && m.previewing {
		return false
	}
	return !m.beside.list || !m.inspect.open || !m.walked()
}

// sideWidths are the widths of a list and of what was opened from it. The page has the
// larger part, being what the key was pressed for, and the list keeps what a name, a
// status and a time take, as a record does of the same width.
func (m Model) sideWidths() (list, page int) {
	list = min(max(m.width*2/5, recordMin), recordMost)
	return list, m.width - list
}

// ownWidth is the width of the panel of the side that has the keys, and sideX the column
// it starts at.
func (m Model) ownWidth() int {
	list, page := m.sideWidths()
	if m.beside.list {
		return page
	}
	return list
}

func (m Model) sideX() int {
	if !m.split() || !m.beside.list {
		return 0
	}
	list, _ := m.sideWidths()
	return list
}

// overOther reports whether column x of the screen is the other side's.
func (m Model) overOther(x int) bool {
	if !m.split() {
		return false
	}
	list, _ := m.sideWidths()
	return (x < list) == m.beside.list
}

// swapped is m with the two sides exchanged, and nothing else done: what a look at the
// other side, or a move of it, is made through.
func (m Model) swapped() Model {
	o := *m.beside
	o.answerState, m.answerState = m.answerState, o.answerState
	o.list = !o.list
	m.beside = &o
	return m
}

// leftOf is what stands at the left of the answer that has the keys, or stood there before
// something was opened from it.
func (m Model) leftOf() *otherSide {
	if m.beside == nil || m.beside.list {
		return m.beside
	}
	return m.beside.under
}

// staysBeside reports whether the answer on screen stays there, at the left of the one that
// is on its way: a key of its row or of its record opened that one, and it has a list to
// walk. A page with none has nothing to go on with, and is a step back away.
//
// Also where what is opened is a page that was left to get here, which is a way back: this
// list goes as that one lands (outlived).
func (m Model) staysBeside() bool {
	return m.opening && m.width >= splitFrom && m.isTop(m.result.cap) && m.walked()
}

// standAside puts the answer on screen at the left of the one that is about to take its
// place, where it stays there (staysBeside). Before anything of the new one is on the Model
// but what was called, which the trail has the list's own of.
//
// The trail is its own from here: the page's grows by a level, over the same array.
func (m *Model) standAside() bool {
	stays := m.staysBeside()
	m.opening = false
	if !stays {
		return false
	}
	m.keepOnTrail()
	o := &otherSide{answerState: m.answerState, list: true, level: len(m.trail), under: m.leftOf().shut()}
	top := m.trail[len(m.trail)-1]
	o.current, o.lastValues, o.lastYes, o.byName, o.trail = top.cap, top.values, false, top.byName, slices.Clone(m.trail)
	m.beside, m.of = o, top.cursor
	return true
}

// shut is o as it is kept once it has no place on the screen, less every answer that
// reveals: one of those is on the screen or it is nowhere, as it was when the trail was
// all there was to go back by, which keeps what was asked and runs it again.
func (o *otherSide) shut() *otherSide {
	for o != nil && discloses(o.current) {
		o = o.under
	}
	return o
}

// settleBeside lets go of the other side once it is of no page that can be come back to,
// or reveals and is not on the screen. After every message, for forgetLeft's reason: the
// terminal is resized, `|` is pressed, a list is left, another flow begins.
func (m Model) settleBeside() Model {
	for m.beside != nil && m.outlived() {
		m.beside = m.beside.under
	}
	return m
}

func (m Model) outlived() bool {
	switch {
	case len(m.trail) < m.beside.level, m.mode == modeDashboard, m.mode == modeBrowse:
		return true
	case m.mode != modeResult:
		return false // under a form or a question, and back when it is answered
	case m.beside.list && m.depth() <= m.beside.level:
		return true // the list was read again in its own right
	}
	return discloses(m.beside.current) && !m.split()
}

// fitBeside draws the other side for the room it has, after fitResult, whose lines it
// has. While a call that was opened from a list runs, that is the list, as it will stand
// once the answer is here: the screen is laid out once and not twice.
func (m Model) fitBeside() Model {
	if m.mode == modeRunning && !m.full && !m.previewing && !m.refreshPending && m.staysBeside() {
		waits := m
		if waits.beside = m.aside; waits.beside == nil {
			waits.standAside()
		}
		m.aside = waits.fitted()
		return m
	}
	m.aside = nil
	if (m.mode == modeResult || m.mode == modeRunning) && m.split() {
		m.beside = m.fitted()
	}
	return m
}

// fitted is the other side as it is drawn now, the same one where nothing about that
// changed: the room, how the session has tables drawn (W), the line over the answer.
func (m Model) fitted() *otherSide {
	room := m.viewport.Height()
	if m.mode == modeRunning {
		room = m.height - 2 - lipgloss.Height(m.footerFor(modeRunning))
	}
	o := m.swapped()
	o.mode, o.idle = modeResult, true
	if d := o.result.drawn; d != nil && d.under != underOf(o.resultOptions()) || o.resultMeta() != o.lineDrawn {
		o.drawnW = 0
	}
	if !o.fitPane(max(room, 1)) {
		return m.beside
	}
	return o.swapped().beside
}

// across hands the keys to the other side. What was on its way for the side they leave is
// let go of: it would land on the one that has them, which can be the same capability of
// another row. The record under a page is the list's again, with the keys in the list.
//
// The page's trail runs through the list, whose level there is what the way back goes by
// once the list is no longer kept: it is brought up to where the list was left.
func (m Model) across() (Model, tea.Cmd) {
	page := !m.beside.list
	if page {
		m.keepOnTrail()
	}
	above := m.trail
	m = m.swapped()
	if page {
		m.trail = append(slices.Clone(above), m.trail[len(above):]...)
	}
	m.inspect.focus = false
	return m.takenUp()
}

// takenUp is m once an answer that was kept has the keys: it is as it was left, its line
// says where a call would go now, and one that is live goes on being read.
func (m Model) takenUp() (Model, tea.Cmd) {
	if m.cancelRun != nil {
		m.releaseRun()
		m.runSeq++
	}
	m.turning, m.idle = pageTurn{}, false
	m.retell()
	if m.current.Live {
		return m, m.liveTick()
	}
	return m, nil
}

// backToList closes what has the keys and gives them, and the width, to the list it was
// opened from, as it was left. False where no list is kept, and it is run again
// (reopenTop). So is one that a write came after, since the way back from the page of a
// write shows what the write did.
func (m Model) backToList() (tea.Model, tea.Cmd, bool) {
	o := m.leftOf()
	if o == nil || m.depth() != o.level+1 {
		return m, nil, false
	}
	m.answerState, m.beside = o.answerState, o.under
	m, cmd := m.takenUp()
	if m.outdated {
		nm, cmd := m.reopenTop()
		return nm, cmd, true
	}
	return m, cmd, true
}

// withoutPage closes what stands beside the list that has the keys.
func (m Model) withoutPage() Model {
	if m.beside != nil && !m.beside.list {
		m.beside = m.beside.under
	}
	return m
}

// afterWrite is m once a call that may have changed something has answered: neither side
// is known to be what is there now, nor any list under them, until it is read again.
func (m Model) afterWrite() Model {
	m.outdated = true
	m.beside = m.beside.each(func(a *answerState) { a.outdated = true })
	return m
}

// keepsPage reports whether a call that is stopped was the page beside a list asked again,
// which stays as it was. The trail does not hold a page with no keys of its own, and going
// back to the last it does hold would close this one.
func (m Model) keepsPage() bool {
	return m.split() && m.result.again(m.current.ID) && !m.atTop()
}

// each is o with change made to a copy of every answer kept in it.
func (o *otherSide) each(change func(*answerState)) *otherSide {
	if o == nil {
		return nil
	}
	changed := *o
	change(&changed.answerState)
	changed.under = o.under.each(change)
	return &changed
}

// withoutGone closes the page beside a list that was read again after the person's own
// write and no longer has the page's row: what the page shows is what they removed.
func (m Model) withoutGone() Model {
	if m.beside == nil || m.beside.list {
		return m
	}
	if _, gone := rowNamedIn(walkedLists(m.result.returned), m.beside.of, 0); gone {
		return m.withoutPage()
	}
	return m
}

// fills reports whether `|` does something: something stands beside a list, or would if it
// did not have the screen to itself. The heading of a section has no record to fill it.
func (m Model) fills() bool {
	if m.width < splitFrom {
		return false
	}
	switch shape, _, _ := m.inspectLayout(); shape {
	case inspectSheet:
		return true
	case inspectSplit:
		return m.onRow()
	}
	return m.split() || m.full && m.beside != nil && m.beside.list && m.adjoins()
}

// filled gives what stands beside a list the whole screen, with the keys, or puts it
// beside the list again.
func (m Model) filled() (Model, tea.Cmd) {
	if m.full {
		m.full = false
		return m, nil
	}
	var cmd tea.Cmd
	switch {
	case m.inspecting():
		if !m.inspect.focus {
			m = m.takeKeys()
		}
	case !m.beside.list:
		m, cmd = m.across()
	}
	m.full = true
	return m, cmd
}

// besideKeys are the keys of two answers on the screen, asked before the record's and the
// view's own, for inspectKeys's reason. esc with the keys in the list closes what stands
// beside it before it clears a filter or leaves, as it closes a record; with the keys in
// the page, the page's own filter and search come first (resultKeys).
func (m Model) besideKeys(pressed string) (Model, tea.Cmd, bool) {
	switch {
	case pressed == "|" && m.fills():
		m, cmd := m.filled()
		return m, cmd, true
	case !m.split():
	case pressed == "tab", pressed == "shift+tab":
		m, cmd := m.across()
		return m, cmd, true
	case pressed == "esc" && !m.beside.list:
		return m.withoutPage(), nil, true
	}
	return m, nil, false
}

// fullHint is the entry for `|`, which says whether it is on.
func (m Model) fullHint() hintItem {
	hint := item(bindFull)
	if m.full {
		hint.label = theme.GoodText.Render("✓") + " " + hint.label
	}
	return hint
}

// acrossHint is the entry for the key that hands the keys to the other side.
func (m Model) acrossHint() hintItem {
	hint := leads(labelled(bindFields, "page"))
	hint.detail = "give the keys to the page beside the list"
	if m.beside.list {
		hint = leads(labelled(bindFields, "list"))
		hint.detail = "give the keys to the list, which the page stays beside"
	}
	return hint
}

// runningView is the screen while a call runs: what is asked, and how to stop it. In the
// pane its answer lands in where another answer stays on the screen beside it, so that a
// list is not taken away and put back for each row that is opened.
func (m Model) runningView() string {
	verb := "running"
	if m.previewing {
		verb = "previewing"
	}
	said := fmt.Sprintf("%s %s %s …", m.spinner.View(), verb, theme.Key.Render(m.current.ID))
	footer := m.footerFor(modeRunning)
	o := m.aside
	if o == nil && m.split() {
		o = m.beside
	}
	if o == nil {
		return measure.Center(m.width, m.height, said+"\n\n"+footer)
	}
	list, page := m.sideWidths()
	w, h := page, m.height-lipgloss.Height(footer)
	if !o.list {
		w = list
	}
	head := capHead(m.current)
	head.Note, head.Heavy = cmp.Or(askedFor(m.current, m.lastValues), head.Note), m.noColor
	return m.withOther(o, panel(head, measure.Center(w-4, h-2, said), w, h, true), h) + "\n" + footer
}

// withOther is own, the panel of the side that has the keys, beside the panel of o, each
// where it stands, h lines tall.
func (m Model) withOther(o *otherSide, own string, h int) string {
	list, page := m.sideWidths()
	m.mode, m.answerState = modeResult, o.answerState
	if o.list {
		return measure.Beside(m.answerPanel(list, h, false), own)
	}
	return measure.Beside(own, m.answerPanel(page, h, false))
}
