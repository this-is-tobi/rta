package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/cli"
)

// A click on a result page: it gives the side it lands on the keys, puts the
// cursor on what is under the pointer, and opens the row the cursor was on
// already; and on the heading of a section folds it, or opens it (clickHeading).
//
// **A click points and only a key acts.** A row's enter can be a write that asks
// nothing first, and a list is drawn anew under the pointer by a live tick, a
// refresh or a sort: a click aimed at one row lands on another. So a click on
// the cursor's row is space and never the enter its plugin declared, and what a
// wrong one costs is a look at the wrong row.
//
// Nor does it move what it was aimed at. A click that selects leaves the pane
// scrolled where it is, and one in the record leaves the record there, because
// two clicks on one line are one gesture: the first put the list a line higher
// to keep the row off the pane's last line, as a key does, and the second opened
// the row after it.

// resultClick answers a click on a result. It leaves the bar's message behind,
// as a key does. One over an armed answer never gets here: it is spent on the
// answer before any screen reads it (update).
//
// On the side that does not have the keys it gives it them, and does there what it does on
// any answer but open the record of the row the cursor is on: the first click on a side is
// to be on it.
func (m Model) resultClick(msg tea.MouseClickMsg) (Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	// The pane's lines as they are drawn, under the panel's top border and above
	// its bottom one, with the message that lengthened the bar still on it.
	line, room := msg.Y-m.banner-1, m.height-lipgloss.Height(m.footerFor(modeResult))-2
	m.flash = ""
	if line < -1 || line > room {
		return m, nil
	}
	if m.overOther(msg.X) {
		if m.filter.open {
			m = m.closeFilter()
		}
		m, cmd := m.across()
		if row, ok := m.rowAt(line, room); ok {
			m = m.pointTo(row)
		} else if section, ok := m.headingOn(line, room); ok {
			m = m.clickHeading(section)
		}
		return m, cmd
	}
	// Read before the box closes, which it does on a click as on enter: an empty
	// one gives its line back to the pane, and the line clicked is the one drawn.
	row, onRow := m.rowAt(line, room)
	section, onHeading := m.headingOn(line, room)
	if m.filter.open {
		m = m.closeFilter()
	}
	shape, listW, recordW := m.inspectLayout()
	if shape == inspectSheet || shape == inspectSplit && msg.X >= listW {
		return m.clickRecord(line, recordW, room), nil
	}
	m.inspect.focus = false
	switch {
	case onRow:
		return m.clickRow(row), nil
	case onHeading:
		return m.clickHeading(section), nil
	}
	return m, nil
}

// clickRow puts the cursor on row, or opens the record of the row it is on. A
// record that is open stays: closing it is for a key, or the third click of a
// quick hand would close what the second opened. So does a page beside the list.
func (m Model) clickRow(row int) Model {
	if m.standsOn(row) {
		if m.split() && !m.beside.list {
			return m
		}
		return m.openRecord()
	}
	return m.pointTo(row)
}

// standsOn reports whether row is the one the cursor is on.
func (m Model) standsOn(row int) bool { return row == min(m.row, m.lastWalkedRow(m.result.raw)) }

// pointTo puts the cursor on row and leaves the pane where it is.
func (m Model) pointTo(row int) Model {
	top := m.viewport.YOffset()
	m.goTo(row)
	m.renderResult()
	m.viewport.SetYOffset(top)
	return m
}

// rowAt is the row drawn on a line of the pane, as the cursor counts them, and
// false for a line that is no row's: a heading, also where it is kept over the
// pane's top, what is around a list, and a table the cursor does not walk.
func (m Model) rowAt(line, room int) (int, bool) { return m.rowMarked(m.markAt(line, room)) }

// rowMarked is the row the mark at index i of marks is of, as the cursor counts them, and
// false for one that is no row's or of a list the cursor does not walk.
func (m Model) rowMarked(marks []cli.Mark, i int) (int, bool) {
	if i < 0 || marks[i].Row < 0 {
		return 0, false
	}
	// By the row the cursor would stand on, asked back for its mark: a table in a
	// page of its own and the second of two that share a key have marks too, and the
	// row they name is another one or none.
	tables := m.result.stopsIn(m.result.raw)
	row := flatIndex(tables, marks[i].Section, marks[i].Row)
	cur, ok := cursorAt(tables, row)
	first, _ := rowMark(marks, cur)
	return row, ok && first == marks[i]
}

// headingOn is the section whose heading is drawn on a line of the pane, by its place
// on the page, and false for any other line.
func (m Model) headingOn(line, room int) (int, bool) { return headingAt(m.markAt(line, room)) }

// markAt is where the parts of the answer are drawn, and which of them is on a line of
// the pane, -1 for a line that is none's.
func (m Model) markAt(line, room int) ([]cli.Mark, int) {
	if line < 0 || line >= room {
		return nil, -1
	}
	at := m.viewport.YOffset() + line
	if over := m.pinnedAt(m.viewport.YOffset()); line < len(over) {
		at = over[line]
	}
	return m.markOn(at)
}

// markOn is markAt for a line of the answer.
func (m Model) markOn(at int) ([]cli.Mark, int) {
	marks := m.result.drawn.marksFor(m.result.raw, m.resultOptions())
	return marks, slices.IndexFunc(marks, func(mark cli.Mark) bool {
		span := spanOf(mark, metaLines)
		return span.first <= at && at <= span.last
	})
}

// clickRecord gives the record the keys, and puts the field cursor on the field
// drawn on a line of its pane, w cells wide with room lines in it. On a line
// that is no field's the cursor stays on the field it was on, or starts on the
// nearest one shown to where tab would put it, so that the record stays where it
// was scrolled to.
func (m Model) clickRecord(line, w, room int) Model {
	if !m.inspect.focus {
		m = m.takeKeys()
	}
	p := m.recordIn(max(w-4, 1), max(room, 1))
	i := p.fieldAt(m.inspect.top, line)
	if i < 0 {
		i = p.standOn(m.inspect.top, p.at)
	}
	if i >= 0 {
		m.inspect.field = fieldOf(p.table, p.fields[i].Column)
	}
	return m
}

// fieldAt is the field drawn on a line of the pane while the record is shown
// from line top, or -1 for a line that is none's.
func (p recordPane) fieldAt(top, line int) int {
	if line -= len(p.head); line < 0 || line >= p.shown(top) {
		return -1
	}
	return slices.IndexFunc(p.fields, func(f cli.FieldSpan) bool {
		return f.Line <= top+line && top+line < f.Line+f.Lines
	})
}
