package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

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

// cursorIn is the table of v the cursor is in and its row there. A cursor past
// the last row stands on the last row, as a list's cursor always has.
func (m Model) cursorIn(v view.View) (rowCursor, bool) {
	tables := m.walkedIn(v)
	return cursorAt(tables, min(m.row, walkedRowCount(tables)-1))
}

// actionsHere are the actions of the view on screen that the cursor's place
// answers, in declaration order: an action naming a section while the cursor
// is in that section's list, an action naming none that reads a row while at
// most one list is walked, and every other action.
//
// A row action naming no section reads the page's one table, and on a page
// holding several, one of them walked, it reads no list: which table its
// columns are would be a guess, and a wrong guess seeds one list's record from
// another's row. Left off, it is neither offered nor run. Several anywhere on
// the page and not several walked, because one list walked beside a table no
// action names is as much a guess, made by which lists the page's other
// actions happen to name. Any action is kept while no row is walked at all,
// so that its key says the page has no row to act on (runAction) rather than
// nothing.
func (m Model) actionsHere() []capAction {
	tables := m.walkedIn(m.result.raw)
	cur, onRow := cursorAt(tables, min(m.row, walkedRowCount(tables)-1))
	all := capActions(m.reg, m.current.ID)
	out := make([]capAction, 0, len(all))
	for _, a := range all {
		switch {
		case a.section != "" && onRow && a.section != cur.section:
			continue
		case a.section == "" && a.src == srcRow && len(tables) > 0 && severalTables(m.result.raw):
			continue
		}
		out = append(out, a)
	}
	return out
}

// severalTables reports whether v is a page holding more than one table,
// nested pages included: one where no row is a row of the page's one table
// (rowTable).
func severalTables(v view.View) bool {
	page, isPage := v.(view.Sections)
	if !isPage {
		return false
	}
	_, _, one := rowTable(page)
	return !one && holdsTable(page)
}

// keyElsewhere is what key says when an action of the view binds it and the
// cursor's place answers none (actionsHere): where it acts, which is a row of
// another list, or of a page holding one list. Said, and not passed on to the
// keys after the view's own, because next in line is the pane's pager: a key
// that paged in one list and acted in the next acted on whatever row the
// cursor had crossed into while paging — d, half a page down, is a plugin's to
// bind.
func (m Model) keyElsewhere(key string) (string, bool) {
	bound := m.boundTo(key)
	if len(bound) == 0 {
		return "", false
	}
	if bound[0].section == "" {
		return fmt.Sprintf("%s %s acts on a row of a page's only list, and this page holds several", key, bound[0].label), true
	}
	tables := m.walkedIn(m.result.raw)
	cur, _ := cursorAt(tables, min(m.row, walkedRowCount(tables)-1))
	return fmt.Sprintf("%s acts on %s; the cursor is in %s",
		keyWithLabel(key, bound), rowsOfLists(listsOf(tables, bound)), cmp.Or(cur.title, cur.section)), true
}

// noRowSaid is what a's key says on a page of lists none of which has a row:
// which lists it acts on, and that they are empty. The words for a page with
// no list said the list was on its own screen, on the screen that shows it.
func (m Model) noRowSaid(a capAction) string {
	bound := m.boundTo(a.key)
	switch lists := listsOf(m.walkedIn(m.result.raw), bound); len(lists) {
	case 0:
		return fmt.Sprintf("%s acts on %s", keyWithLabel(a.key, bound), rowsOfLists(nil))
	case 1:
		return fmt.Sprintf("%s acts on a row of %s, which has none", keyWithLabel(a.key, bound), lists[0])
	default:
		return fmt.Sprintf("%s acts on %s, and none of them has one", keyWithLabel(a.key, bound), rowsOfLists(lists))
	}
}

// boundTo are the actions of the view on screen that key runs somewhere.
func (m Model) boundTo(key string) []capAction {
	var out []capAction
	for _, a := range capActions(m.reg, m.current.ID) {
		if a.key == key {
			out = append(out, a)
		}
	}
	return out
}

// listsOf are the titles, in page order, of the walked lists the actions bound
// act on.
func listsOf(tables []rowCursor, bound []capAction) []string {
	var out []string
	for _, t := range tables {
		if slices.ContainsFunc(bound, func(a capAction) bool { return a.section == t.section }) {
			out = append(out, cmp.Or(t.title, t.section))
		}
	}
	return out
}

// rowsOfLists says where a key acts, given the titles of its lists on the
// page: a row of one, or of either, or of a list the page does not hold.
func rowsOfLists(lists []string) string {
	if len(lists) == 0 {
		return "a row of a list this page does not hold"
	}
	return "a row of " + orJoined(lists)
}

// keyWithLabel is key with the label of its one action, or key alone where it
// binds several.
func keyWithLabel(key string, bound []capAction) string {
	if len(bound) == 1 {
		return key + " " + bound[0].label
	}
	return key
}

// orJoined is words as a sentence lists alternatives: a, a or b, a, b or c.
func orJoined(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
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
