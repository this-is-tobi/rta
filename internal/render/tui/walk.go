package tui

import (
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Which rows of a result the cursor walks, and where it stands among them.
//
// A result used to be walked when it was a table, or a page with exactly one
// table on it (rowTable), and never otherwise: a row is a row of one table,
// and the highlight a render drew reached every table on the page. A forge's
// morning page is several lists — the pull requests waiting on you, the red
// runs, the open incidents — and each opens a different record. So a page of
// several tables is walked through the ones its capability's actions name
// (plugin.Action.Section), in page order, and the cursor is one index over
// their rows together: up and down cross from one list to the next with no
// special case, and the highlight names the section it is in (cli.RowMark).
//
// Only the named ones, so that no page shown before sections could be named
// changes: fs.usage's detail page is two tables and names neither, and is
// drawn whole and not walked, as it always was.

// rowCursor is a table the cursor walks, and a row of it: the section the
// table is in ("" for a result that is the table), its title, its place among
// the page's sections (-1 for a result that is the table), and the row.
type rowCursor struct {
	table          view.Table
	section, title string
	at, row        int
}

// sectionsNamed are the sections c's actions read rows from.
func sectionsNamed(c plugin.Capability) map[string]bool {
	named := map[string]bool{}
	for _, a := range c.Actions {
		if a.Section != "" {
			named[a.Section] = true
		}
	}
	return named
}

// walkedTables are the tables of v the cursor walks, in page order, each at
// its row 0: v itself when it is a table, a page's only table, or the tables
// of the sections named — the first section of each key, top-level only. Each
// keyed and titled as the page is drawn (drawnKey).
func walkedTables(v view.View, named map[string]bool) []rowCursor {
	switch t := v.(type) {
	case view.Table:
		return []rowCursor{{table: t, at: -1}}
	case view.Sections:
		if tbl, at, ok := rowTable(t); ok {
			return []rowCursor{{table: tbl, section: drawnKey(t.Items[at]), title: textclean.Terminal(t.Items[at].Title), at: at}}
		}
		var out []rowCursor
		seen := map[string]bool{}
		for i, it := range t.Items {
			key := drawnKey(it)
			tbl, isTable := it.View.(view.Table)
			if !isTable || !named[key] || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, rowCursor{table: tbl, section: key, title: textclean.Terminal(it.Title), at: i})
		}
		return out
	}
	return nil
}

// drawnKey is the key of section it as a render draws the page, which is the
// key a mark names a list by: cli.Render draws a copy of what it is handed
// cleaned of terminal controls (textclean.Terminal), keys included, so a key
// returned with one in it is drawn, and marked, without it. Walked by the key
// as returned, a list whose key held a BEL was out of the walk an action reads
// and in the one the highlight reads, and enter on it opened another list's
// row.
func drawnKey(it view.Section) string { return textclean.Terminal(it.Key()) }

// walkedIn are the tables of v the cursor walks, by what the capability whose
// answer is on screen names. v is that answer as drawn (m.result.view) or as
// returned (m.result.raw), and the walk is the same in both, keys and titles
// read as drawn: only the cells differ, and a row's action reads them as
// returned (actionSeed).
//
// The result's capability and not m.current, which moves to an answer's
// capability before the answer it replaces is put away (heldState): read
// through m.current, the page being left was walked by the sections of the
// record opened from it, which names none, and coming back from the record
// lost the row it was opened from.
func (m Model) walkedIn(v view.View) []rowCursor {
	return walkedTables(v, sectionsNamed(m.result.cap))
}

// cursorIn is the table of v the cursor is in and its row there.
func (m Model) cursorIn(v view.View) (rowCursor, bool) {
	return cursorAt(m.walkedIn(v), m.row)
}

// lastWalkedRow is the index of the last row the cursor can stand on in v, 0
// when it has none.
func (m Model) lastWalkedRow(v view.View) int {
	return max(walkedRowCount(m.walkedIn(v))-1, 0)
}

// walkedRowCount is how many rows the cursor can stand on.
func walkedRowCount(tables []rowCursor) int {
	n := 0
	for _, t := range tables {
		n += len(t.table.Rows)
	}
	return n
}

// cursorAt is the row the cursor's index i lands on, counted across the
// tables in order; false when there is no such row.
func cursorAt(tables []rowCursor, i int) (rowCursor, bool) {
	if i < 0 {
		return rowCursor{}, false
	}
	for _, t := range tables {
		if i < len(t.table.Rows) {
			t.row = i
			return t, true
		}
		i -= len(t.table.Rows)
	}
	return rowCursor{}, false
}

// flatIndex is the cursor's index of row of the table in section, the row
// kept inside that table; -1 when no walked table is in section.
func flatIndex(tables []rowCursor, section string, row int) int {
	offset := 0
	for _, t := range tables {
		if t.section == section {
			return offset + min(max(row, 0), max(len(t.table.Rows)-1, 0))
		}
		offset += len(t.table.Rows)
	}
	return -1
}
