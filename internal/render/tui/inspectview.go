package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// How the record of the inspected row is drawn (inspect.go): what the row's keys
// do and the notice of a row that left, held at the top, and under them the
// record, scrolled, with what is still below it named on the last line.

// recordPane is a record laid out in the room it has.
type recordPane struct {
	// table is the inspected row's, as returned: what its columns are.
	table view.Table
	// head is held over the record while it scrolls: what the row's keys do is
	// read at any line of it.
	head []string
	// lines are the record's, and fields where each field is in them.
	lines  []string
	fields []cli.FieldSpan
	// at is the field the cursor is on, or -1 for a row that has none.
	at int
	// w is the width it is drawn in, and room the lines it has under head.
	w, room int
}

// last is the furthest the record is scrolled: its end on the pane's last line.
func (p recordPane) last() int { return max(len(p.lines)-p.room, 0) }

// shown is how many of its lines the pane shows from line top. One fewer until
// its end is on screen, where the last line names what is below, and as many as
// there are on a pane too short to give a line to that.
func (p recordPane) shown(top int) int {
	if p.room < 3 || top >= p.last() {
		return p.room
	}
	return p.room - 1
}

// endOf is the last line of field i.
func (p recordPane) endOf(i int) int { return p.fields[i].Line + p.fields[i].Lines - 1 }

// onScreen reports whether any line of field i is shown from line top.
func (p recordPane) onScreen(top, i int) bool {
	return p.endOf(i) >= top && p.fields[i].Line < top+p.shown(top)
}

// standOn is the field for the cursor to stand on once the record is shown from
// line top: the nearest to field from among those whose first line is shown,
// which is where the cursor is drawn, or the one the pane is in the middle of
// where none is, and at the foot of a record its last. -1 for a record with no
// field.
func (p recordPane) standOn(top, from int) int {
	best, over := -1, -1
	for i, f := range p.fields {
		switch {
		case f.Line < top:
			over = i
		case f.Line < top+p.shown(top) && (best < 0 || abs(i-from) < abs(best-from)):
			best = i
		}
	}
	if best >= 0 {
		return best
	}
	return over
}

// reveal is the line to scroll to from top for field i to be whole on the pane,
// moving as little as shows it, and the record's own top for its first field,
// whose heading is above it. A field taller than the pane fills it, from the
// end it is reached by.
func (p recordPane) reveal(top, i int) int {
	first, last := p.fields[i].Line, p.endOf(i)
	// The highest line that shows the field's last.
	ends := last - p.room + 1
	if p.room >= 3 {
		ends++
	}
	ends = min(max(ends, 0), p.last())
	switch {
	case i == 0 && ends == 0:
		return 0
	case first < top && last >= top+p.shown(top):
		return top
	case first < top:
		return min(max(first, ends), p.last())
	case last >= top+p.shown(top):
		return min(max(min(ends, first), 0), p.last())
	}
	return top
}

// text is the pane as drawn from line top of the record.
func (p recordPane) text(top int) string {
	top = min(max(top, 0), p.last())
	shown := p.shown(top)
	body := append(slices.Clone(p.head), p.lines[top:min(top+shown, len(p.lines))]...)
	if shown < p.room && top < p.last() {
		body = append(body, p.below(top+shown))
	}
	return strings.Join(body, "\n")
}

// below is what the pane's last line says of a record that goes on: the names
// of the fields that start from line on, as many as the width has room for,
// and how many it leaves unnamed. A count and not a cut, since a name cut short
// is a field nobody finds.
func (p recordPane) below(from int) string {
	var names []string
	for _, f := range p.fields {
		if f.Line >= from {
			names = append(names, strings.ToLower(oneLine(textclean.Terminal(p.table.Columns[f.Column].Name))))
		}
	}
	said := "↓ more below"
	for n := len(names); n > 0; n-- {
		list := strings.Join(names[:n], ", ")
		if left := len(names) - n; left > 0 {
			list += fmt.Sprintf(" and %d more", left)
		}
		if line := "↓ " + list + " below"; lipgloss.Width(line)+2 <= p.w {
			said = line
			break
		}
	}
	return "  " + theme.Subtle.Render(ansi.Truncate(said, max(p.w-2, 1), "…"))
}

// record is the record on screen, laid out in its panel.
func (m Model) record() recordPane {
	_, _, recordW := m.inspectLayout()
	return m.recordIn(max(recordW-4, 1), m.viewport.Height())
}

// recordIn is the record of the cursor's row laid out in h lines of w cells.
//
// Read from the answer as returned and drawn by cli.Inspect, which cleans and
// masks the one row it is handed: nothing here reads a cell of it.
func (m Model) recordIn(w, h int) recordPane {
	cur, ok := m.cursorIn(m.result.raw)
	tbl, row := cur.record()
	p := recordPane{table: tbl, at: -1, w: w}
	p.head = m.recordHead(w, h)
	p.room = max(h-len(p.head), 1)
	if ok && cur.heading {
		p.lines = m.headingSaid(cur)
		return p
	}
	if !ok {
		return p
	}
	fates := m.rowFates(cur)
	opts := cli.InspectOptions{Width: w, Fates: fates, Cursor: true, Field: -1, ASCII: spelledOut(), Spell: spelledOut()}
	drawn, err := cli.Inspect(tbl, row, opts)
	if err != nil {
		return p
	}
	if m.inspect.focus && len(drawn.Fields) > 0 {
		p.at = fieldAmong(m.inspect.field.column(tbl), drawn.Fields, fates)
		opts.Field = drawn.Fields[p.at].Column
		if marked, err := cli.Inspect(tbl, row, opts); err == nil {
			drawn = marked
		}
	}
	p.lines, p.fields = strings.Split(drawn.Text, "\n"), drawn.Fields
	return p
}

// rowFates is what the list did with each column of the row at cur, from the
// plan it is drawn with. Over the list, the list behind the sheet. Nothing of a node,
// which a tree draws whole.
func (m Model) rowFates(cur rowCursor) []cli.Fate {
	plan, tbl, ok := m.result.drawn.planFor(m.result.raw, cur.section, m.resultOptions())
	if !ok {
		return nil
	}
	fates := make([]cli.Fate, len(tbl.Columns))
	for i := range fates {
		fates[i] = plan.Fate(tbl, cur.row, i)
	}
	return fates
}

// fieldAmong is which of fields the cursor on column col stands on: the field
// itself, or the next one drawn where this row holds nothing in the column,
// which the record folds away with the other empty ones, and the last where
// nothing follows. With no column, the first field the list left out or cut,
// which is what a record is opened for, or the first of all.
func fieldAmong(col int, fields []cli.FieldSpan, fates []cli.Fate) int {
	if col < 0 {
		return max(slices.IndexFunc(fields, func(f cli.FieldSpan) bool {
			return f.Column < len(fates) && fates[f.Column] != cli.FateWhole
		}), 0)
	}
	if i := slices.IndexFunc(fields, func(f cli.FieldSpan) bool { return f.Column >= col }); i >= 0 {
		return i
	}
	return len(fields) - 1
}

// recordScrolls is whether the record is taller than its pane at its tallest,
// asked as scrolls asks it of the list: of the record and the window, and not of
// the pane as it is, which the bar decides.
func (m Model) recordScrolls() bool {
	p := m.record()
	return m.height > 3 && len(p.head)+len(p.lines) > m.height-3
}

// recordHead is what is held over the record: the row's keys, and the notice of
// the row that left while its place is what is shown (leftNotice), then a blank
// line. A short pane goes without the blank, and then without the keys, which
// `?` lists, so that a line of the record is always on it.
func (m Model) recordHead(w, h int) []string {
	most := min(3, max(h/4, 1))
	head := m.actionLines(w, most)
	var notice []string
	if m.leftHere() {
		warn := theme.WarnText
		// The width of a bar's line, which leads each with a cell of its own.
		notice = sentenceRows(hintItem{display: "⚠", label: m.left.text, style: &warn}, w+1, most, 0)
	}
	if len(head)+len(notice) > max(h-2, 0) {
		head = nil
	}
	if head = append(head, notice...); len(head) > max(h-1, 0) {
		return nil
	}
	if len(head) > 0 && h >= 8 {
		head = append(head, "")
	}
	return head
}

// actionLines are the row's keys as the record's first lines, wrapped to w and
// never cut: the ones the list offers on the row (offeredActions), each write and
// destructive call marked as a result's head marks one. Past most lines the last
// ends in an ellipsis, as a bar that dropped something does, and `?` lists them
// all.
func (m Model) actionLines(w, most int) []string {
	offered := m.offeredActions()
	if len(offered) == 0 {
		return nil
	}
	for i, it := range offered {
		if glyph := safetyGlyph(it.safety); glyph != "" {
			offered[i].label += safetyStyle(it.safety).Render(glyph)
		}
	}
	lines := strings.Split(fitBar(w+1, most, false, offered...), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimPrefix(line, " ")
	}
	return lines
}

// leftHere reports whether the row the cursor is on took the place of one a
// refresh no longer lists (leftNotice).
func (m Model) leftHere() bool {
	return m.left.text != "" && m.left.row == m.row && m.walked()
}

// recordTitle is the inspected row's name for its panel's border, or its place
// in the list where it has none, and on a heading the section's.
func (m Model) recordTitle() string {
	cur, ok := m.cursorIn(m.result.raw)
	if !ok {
		return ""
	}
	if cur.heading {
		return cmp.Or(oneLine(cur.title), cur.section)
	}
	return cmp.Or(rowTitle(cur.record()), fmt.Sprintf("(%s %d)", cur.line(), cur.row+1))
}

// recordView is the record's panel, w by h cells.
//
// Beside its list it says which list the row is of where the page has several,
// and how far down it is. Over the list it says for the list what its panel
// said: the capability, the row among how many, and where the answer went when
// that was somewhere stated here (adHocNote).
func (m Model) recordView(shape inspectShape, w, h int) string {
	cur, _ := m.cursorIn(m.result.raw)
	p := m.recordIn(max(w-4, 1), max(h-2, 1))
	head := panelHead{Title: m.recordTitle(), Heavy: m.noColor}
	list := ""
	if len(walkedLists(m.result.raw)) > 1 && !cur.heading {
		list = cmp.Or(cur.title, cur.section)
	}
	top, far := min(m.inspect.top, p.last()), ""
	if p.last() > 0 {
		far = scrollPercent(top == 0, top == p.last(), float64(top)/float64(p.last()))
	}
	if shape == inspectSheet {
		head.Note, head.Right = m.current.ID, fmt.Sprintf("%d/%d", cur.row+1, cur.stops())
		// The line that says so is on the list, which is under this.
		if all, ok := listAt(m.result.returned, cur.section); ok && m.result.lens.filters[cur.section] != "" {
			head.Right += fmt.Sprintf(", filtered from %d", all.stops())
		}
		if list != "" {
			head.Note += " › " + list
		}
		if far != "" {
			head.Right += " · " + far
		}
		if where := m.adHocNote(); where != "" {
			head.Right = markedRight(head, w, where, head.Right)
		}
	} else {
		head.Note, head.Right = list, far
	}
	return panel(head, p.text(top), w, h, m.inspect.focus)
}
