package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The row inspector: the record of the row under the cursor, every field of it
// whole (cli.Inspect), beside the list where the terminal has the room for both
// and over it where it has not.
//
// A list is drawn to be read down, a row a line, and what does not fit is cut or
// left off and named. The way to the rest was a page of the plugin's own, on the
// lists that declare one, and nothing on the others. Space is that way on every
// list, declared or not: no plugin can bind it (plugin.Action), so it means the
// same everywhere.
//
// **It shows the row the list returned and runs nothing.** Not to fetch more of
// the record either: a row's actions can reveal what the row only names, kv.list's
// v among them, and a record that followed the cursor with a call would make one
// a keystroke, on whatever server the list was aimed at, with no key pressed for
// any of them. Only a declared action's own key runs anything, through runAction
// and its gates, from the record as from the list.
//
// Two sides can have the keys, the list and the record. Beside the list the list
// keeps them, so the record follows the arrows; `tab` hands them over, and there
// the arrows walk the fields and left and right the rows. Over the list the
// record always has them, being all there is on screen.

// inspector is the state of it: whether the record is shown, whether it has the
// keys, and where in it the person is.
type inspector struct {
	// open is the record beside the list, where the width allows (splitFrom).
	// The session's, like wrap and the folds, and never written: how this
	// person reads lists for now.
	open bool
	// focus is that the record has the keys. A sheet is a record with the keys
	// on a terminal too narrow for a split.
	focus bool
	// field is the column under the field cursor, held by its name so that a
	// refresh, another row and other columns leave it where it was. The zero
	// value is none yet: the first field the list left out (firstMarked).
	field fieldRef
	// top is the first line of the record drawn.
	top int
	// laid is what the record was last laid out as, which is how a change of
	// row or of room is told from any other message (fitInspect).
	laid laidRecord
}

// fieldRef is a column of a table by its name as returned and which one of
// that name it is, counted from 1 since a table may repeat a name and a cursor
// held by the name alone would never pass the first. The zero value is none.
type fieldRef struct {
	name string
	nth  int
}

// fieldOf is the reference to column col of t.
func fieldOf(t view.Table, col int) fieldRef {
	f := fieldRef{name: t.Columns[col].Name}
	for _, c := range t.Columns[:col+1] {
		if c.Name == f.name {
			f.nth++
		}
	}
	return f
}

// column is where t has the column f refers to, or -1.
func (f fieldRef) column(t view.Table) int {
	nth := 0
	return slices.IndexFunc(t.Columns, func(c view.Column) bool {
		if c.Name == f.name {
			nth++
		}
		return f.nth > 0 && nth == f.nth
	})
}

// laidRecord is a record as it was laid out: which row, in which room.
type laidRecord struct {
	drawn                 *keptDrawing
	row                   int
	section, column, cell string
	w, room               int
}

// sameRow reports whether o is the record of the same row: the same place in
// the same answer, or in another answer of it, a refresh or a sort, the row of
// the same name (rowHold), which is how the cursor finds it there.
func (l laidRecord) sameRow(o laidRecord) bool {
	if l.drawn == o.drawn {
		return l.row == o.row
	}
	return l.section == o.section && l.column == o.column && l.cell == o.cell && (l.cell != "" || l.row == o.row)
}

// inspectShape is how the record is on screen.
type inspectShape int

const (
	inspectClosed inspectShape = iota
	inspectSplit               // beside its list
	inspectSheet               // over it
)

// The split starts where a list keeps a title, a status, an id and a time
// beside a record whose labels leave its values a line to be read on. The
// record has two fifths of the width: the list is the overview, and the record
// is beside it and not over it. No narrower than a value can be read in, and no
// wider than one uses, past which every cell is worth more to the list. By the
// terminal alone and not by the row, since a pane as wide as its row would
// refit the list at every step of the cursor.
const (
	splitFrom  = 120
	recordMin  = 48
	recordMost = 80
)

// inspectLayout is how the record is on screen, and the widths of the panels of
// the list and of the record. A split narrowed below splitFrom hides its record
// while its list has the keys, and is the sheet while its record has them; open
// is kept, so widening the terminal brings the split back.
//
// No record stands beside a list that has a page beside it (beside.go), where listW is the
// width of whichever of the two has the keys. With `|` the record is the sheet on a wide
// terminal too.
func (m Model) inspectLayout() (shape inspectShape, listW, recordW int) {
	alone := m.full || m.width < splitFrom
	switch {
	case m.split():
		return inspectClosed, m.ownWidth(), 0
	case !m.walked():
	case m.inspect.open && !alone:
		recordW = min(max(m.width*2/5, recordMin), recordMost)
		return inspectSplit, m.width - recordW, recordW
	case m.inspect.focus && alone && m.onRow():
		return inspectSheet, m.width, m.width
	}
	return inspectClosed, m.width, 0
}

// inspecting reports whether the record of the cursor's row is on screen.
func (m Model) inspecting() bool {
	shape, _, _ := m.inspectLayout()
	return shape != inspectClosed
}

// recordKeyed reports whether the record is on screen and has the keys.
func (m Model) recordKeyed() bool { return m.inspecting() && m.inspect.focus && m.onRow() }

// openRecord shows the record of the cursor's row: beside the list, which keeps
// the keys, or over it with the keys in it where there is no room beside. In the place of
// a page that was beside the list, whose place is the one there is.
func (m Model) openRecord() Model {
	m = m.withoutPage()
	if m.full || m.width < splitFrom {
		return m.takeKeys()
	}
	m.follow()
	m.inspect.open = true
	return m
}

// takeKeys gives the record the keys, opened if it was not. The field cursor
// starts over on the first field the list left out, which is what a person
// steps into the record for.
func (m Model) takeKeys() Model {
	m = m.withoutPage()
	m.follow()
	m.inspect.open, m.inspect.focus, m.inspect.field = true, true, fieldRef{}
	return m
}

// landed is the inspector as an answer finds it, was being what this answer's
// capability was left in (heldState): a refresh, a live tick and the way back
// from a row's page are the same record read again, and keep the keys and the
// place in it. A list nobody has stood in was left in nothing, so it is walked
// before it is stepped into. Whether the record is open is the session's, as it
// is now and not as it was then. An answer with no row has no record to hold
// the keys, and a call that parks later must not find them over it.
func (in inspector) landed(was inspector, rows bool) inspector {
	was.open = in.open
	was.focus = was.focus && in.open && rows
	return was
}

// inspectKeys are the inspector's own keys, asked before the view's: a plugin
// can bind none of them, so nothing it declared is out of reach. False, with
// nothing changed, for a key that is not one of them where the keys are.
func (m Model) inspectKeys(pressed string) (Model, bool) {
	if !m.walked() {
		return m, false
	}
	shape, _, _ := m.inspectLayout()
	if pressed == " " || pressed == "space" || shape != inspectClosed && pressed == "esc" {
		if shape != inspectClosed {
			m.inspect.open, m.inspect.focus = false, false
			return m, true
		}
		return m.openRecord(), true
	}
	if shape == inspectSplit && (pressed == "tab" || pressed == "shift+tab") {
		if !m.onRow() {
			return m, true // the heading of a section is beside it, and no field
		}
		if !m.inspect.focus {
			return m.takeKeys(), true
		}
		m.inspect.focus = false
		return m, true
	}
	if !m.recordKeyed() {
		return m, false
	}
	switch pressed {
	case "up", "k":
		return m.stepField(-1), true
	case "down", "j":
		return m.stepField(1), true
	case "home":
		return m.toField(0), true
	case "end":
		p := m.record()
		m = m.toField(len(p.fields) - 1)
		m.inspect.top = p.last()
		return m, true
	case "left", "h":
		return m.stepRow(-1), true
	case "right", "l":
		return m.stepRow(1), true
	}
	return m, false
}

// entersRecord is enter where the cursor's list declares none (actionsHere):
// the record, with the keys in it. On a page of several lists that is the lists
// no action's enter is of, too: enter opens the row, by the page its list has
// for one or by its record.
func (m Model) entersRecord() bool {
	return m.onRow() && !slices.ContainsFunc(m.actionsHere(), func(a capAction) bool { return a.key == "enter" })
}

// stepRow is the row before or after, read from the record: the keys and the
// field stay, so that two rows are compared a field at a time, and the heading of a
// folded section, which has none, is stepped over.
func (m Model) stepRow(by int) Model {
	stops := m.result.stopsIn(m.result.raw)
	for to := m.row + by; to >= 0 && to < walkedRowCount(stops); to += by {
		if at, _ := cursorAt(stops, to); !at.heading {
			m.goTo(to)
			m.renderResult()
			break
		}
	}
	return m
}

// stepField moves the field cursor by one field, by being 1 or -1, once the end
// of the field on that side is on screen, and the record by a line until it is:
// a field taller than the pane is read to its end before it is left. Past the
// last field the record goes on to its end, and before the first to its
// heading, which hold no field.
func (m Model) stepField(by int) Model {
	p, top := m.record(), m.inspect.top
	to := p.at + by
	if p.at < 0 || to < 0 || to >= len(p.fields) || by > 0 && p.endOf(p.at) >= top+p.shown(top) || by < 0 && p.fields[p.at].Line < top {
		m.inspect.top = min(max(top+by, 0), p.last())
		return m
	}
	return m.toField(to)
}

// toField puts the field cursor on field i of the record and scrolls it whole
// into the pane.
func (m Model) toField(i int) Model {
	p := m.record()
	if i < 0 || i >= len(p.fields) {
		return m
	}
	m.inspect.field = fieldOf(p.table, p.fields[i].Column)
	m.inspect.top = p.reveal(m.inspect.top, i)
	return m
}

// scrollRecord moves the record by that many lines. The field cursor goes with
// it once its mark is off the pane, to the nearest one on it: the next key acts
// on something being looked at.
func (m Model) scrollRecord(by int) Model {
	p := m.record()
	m.inspect.top = min(max(m.inspect.top+by, 0), p.last())
	if i := p.standOn(m.inspect.top, p.at); m.inspect.focus && i >= 0 {
		m.inspect.field = fieldOf(p.table, p.fields[i].Column)
	}
	return m
}

// turnRecord turns the record for a pager's key, the field cursor going to the
// first field on the page, and says false for a key that is not one. By the
// lines it shows and not by the pane's height: the line that names what is
// below covers one, which a page by the height would pass without showing.
func (m Model) turnRecord(msg tea.KeyPressMsg) (Model, bool) {
	p, keys, top := m.record(), m.viewport.KeyMap, m.inspect.top
	half := max(p.room/2, 1)
	switch {
	case key.Matches(msg, keys.PageDown):
		top += p.shown(top)
	case key.Matches(msg, keys.PageUp):
		top -= max(p.room-1, 1)
	case key.Matches(msg, keys.HalfPageDown):
		top += half
	case key.Matches(msg, keys.HalfPageUp):
		top -= half
	default:
		return m, false
	}
	if top = min(max(top, 0), p.last()); top == m.inspect.top {
		return m, true
	}
	m.inspect.top = top
	if i := p.standOn(top, 0); i >= 0 {
		m.inspect.field = fieldOf(p.table, p.fields[i].Column)
	}
	return m, true
}

// wheelRecord is the wheel over the record, which scrolls it, and false where
// the pointer is over the list. Told by the column, since the two panels stand
// side by side: rolled over the record and handed to the list, the wheel walked
// the cursor and put another row under the eyes of whoever was reading this one.
func (m Model) wheelRecord(msg tea.MouseWheelMsg) (Model, bool) {
	shape, listW, _ := m.inspectLayout()
	if shape == inspectClosed || shape == inspectSplit && msg.X < listW {
		return m, false
	}
	switch msg.Button {
	case tea.MouseWheelUp:
		return m.scrollRecord(-wheelStep), true
	case tea.MouseWheelDown:
		return m.scrollRecord(wheelStep), true
	}
	return m, true
}

// fitInspect lays the record out in the room it has, after every message and
// after fitResult, which sizes that room: what a key, a refresh, a resize, a
// step of the cursor or a notice changed is settled here, once.
//
// Another row beside a list with the keys is shown from its top. With the keys
// in the record the field stays and is scrolled whole into the pane, as it is
// when the room changes; otherwise the lines stay where they were, and only a
// field that another answer put off the pane is brought back. A field cursor
// that has no column of this answer starts on the first field the list left
// out.
func (m Model) fitInspect() Model {
	if m.mode != modeResult || !m.inspecting() {
		return m
	}
	p := m.record()
	hold := holdAt(m.result.stopsIn(m.result.raw), m.row)
	now := laidRecord{
		drawn: m.result.drawn, row: m.row, section: hold.section, column: hold.column.Name, cell: hold.cell,
		w: p.w, room: p.room,
	}
	in, was := &m.inspect, m.inspect.laid
	sameRow, sameRoom := now.sameRow(was), now.w == was.w && now.room == was.room
	in.laid = now
	if !in.focus {
		if !sameRow {
			in.top = 0
		}
		in.top = min(max(in.top, 0), p.last())
		return m
	}
	if in.field.column(p.table) < 0 {
		in.field, sameRow = fieldRef{}, false
		if p.at >= 0 {
			in.field = fieldOf(p.table, p.fields[p.at].Column)
		}
	}
	in.top = min(max(in.top, 0), p.last())
	if p.at >= 0 && (!sameRow || !sameRoom || now.drawn != was.drawn && !p.onScreen(in.top, p.at)) {
		in.top = p.reveal(in.top, p.at)
	}
	return m
}

// inspectHint is the entry that opens the record from its list, enter beside
// space where enter does it too (entersRecord).
func (m Model) inspectHint() hintItem {
	inspect := leads(item(bindInspect))
	if m.entersRecord() {
		return alias(inspect, "enter")
	}
	return inspect
}

// inspectFooterItems is every key beside a record: what the keys do on the side
// that has them, which leads the bar, then the rest of what the result answers,
// then how to close. The row's actions are the record's to teach (actionLines).
//
// The rest is read off the list's own entries and not written again, so a key a
// result gains is offered beside a record without anybody remembering to.
func (m Model) inspectFooterItems() []hintItem {
	shape, _, _ := m.inspectLayout()
	alone := m
	alone.inspect, alone.beside = inspector{}, nil
	offered, listed := m.offeredActions(), alone.resultFooterItems()
	rest := make([]hintItem, 0, len(listed))
	// What the record copies, in the place of the list's own two copies: a `c`
	// the view declares is as much the key of what is under the cursor there, so
	// it leads from the same place.
	var copies, steps []hintItem
	if m.copiesField() {
		copies = append(copies, leads(item(bindCopyField)))
	}
	for _, it := range listed {
		is := func(key string) bool { return slices.Contains(it.keys, key) }
		switch {
		case is("/"):
		case is("N") && m.finding():
			// Beside the record tab is the way into it, and the letters alone step.
			if it = without(it, []string{"tab", "shift+tab"}); len(it.keys) == 2 {
				it.lead = !m.inspect.focus
				steps = append(steps, it)
			}
			continue
		case it.group == groupNavigate || is("space"):
			continue
		case m.inspect.focus && is("y"):
			it = item(bindCopyRecord)
		case m.inspect.focus && is("c"):
			if !m.copiesField() {
				copies = append(copies, leads(it))
			}
			continue
		case slices.ContainsFunc(it.keys, func(k string) bool { return teachesKey(offered, k) }):
			it.inPane = true
		}
		rest = append(rest, it)
	}
	if !m.inspect.focus {
		keys := append(steps, leads(alias(labelled(bindColumn, m.line()), "home", "end")))
		if cur, ok := m.onHeading(); ok {
			keys = append(keys, m.headingHint(cur, "enter"))
		} else {
			fields := leads(item(bindFields))
			if m.entersRecord() {
				fields = alias(fields, "enter")
			}
			keys = append(keys, fields)
		}
		keys = append(keys, rest...)
		if m.fills() {
			keys = append(keys, m.fullHint())
		}
		closes := inGroup(groupNavigate, alias(labelled(bindInspect, "close"), "esc"))
		closes.rank = rankLeave
		if m.scrolls() {
			keys = append(keys, m.pagingHint(append(slices.Clone(keys), closes)))
		}
		return append(keys, closes, item(bindQuit))
	}
	keys := append([]hintItem{alias(labelled(bindColumn, "field"), "home", "end"), leads(labelled(bindStep, m.line()))}, copies...)
	keys = append(append(keys, steps...), rest...)
	if shape == inspectSplit {
		keys = append(keys, labelled(bindFields, "list"))
	}
	if m.fills() {
		keys = append(keys, m.fullHint())
	}
	closes := alias(labelled(bindBack, "close"), "space", " ")
	if m.recordScrolls() {
		keys = append(keys, m.pagingHint(append(slices.Clone(keys), closes)))
	}
	return append(keys, closes, item(bindQuit))
}

// hiddenHint is what follows the names of the columns a list left out: how to
// read them. The row whole while no record is open, which is every one of
// them; the picker once one is, since the record already shows them. Where no
// row is walked, C where it picks this answer's columns, and nothing where it
// does not.
func (m Model) hiddenHint() string {
	shape, _, _ := m.inspectLayout()
	switch {
	case m.walked() && shape != inspectSplit:
		return "space shows the row whole"
	case choosable(m.result.raw):
		return "C picks columns"
	}
	return ""
}

// rowTitle is the name of row i of t as a list draws it, its title masked where
// the table masks it, on one line: what heads its record and names it on the
// command list.
func rowTitle(t view.Table, i int) string {
	one := maskedRow(t, i)
	if cells := one.Rows[0]; len(cells) > 0 {
		return strings.TrimSpace(oneLine(textclean.Terminal(cells[min(one.TitleColumn(), len(cells)-1)])))
	}
	return ""
}

// maskedRow is row i of t as a table of its own, masked: what anything of a row
// that reaches a screen or a clipboard is read from. A copy of the one row, for
// view.Redact masks a table whole and a list can be thousands.
func maskedRow(t view.Table, i int) view.Table {
	one := view.Table{Columns: t.Columns, Rows: [][]string{t.Rows[i]}, Redacted: t.Redacted}
	if i < len(t.Values) && t.Values[i] != nil {
		one.Values = [][]string{t.Values[i]}
	}
	masked, _ := view.Redact(one).(view.Table)
	return masked
}
