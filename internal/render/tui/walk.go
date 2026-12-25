package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Which rows of a result the cursor walks, and where it stands among them.
//
// Every table of a result is walked, and every tree (walkedTree): the one that is
// the result, or each one a page holds as one of its own sections, in page order,
// and the cursor is one index over their rows and nodes together. Up and down
// cross from one list to the next with no special case, and the highlight names
// the section it is in (cli.RowMark). A forge's morning page is several lists — the pull requests
// waiting on you, the red runs, the open incidents — and fs.usage's detail page
// is two, and a row of any of them is as much worth reaching as a row of a
// list on its own.
//
// Whether the capability can act on a row is another question, answered
// elsewhere (atTop, actionsHere): a cursor is the way into a row, and not only
// the way to act on one. The cursor used to come with an action. A capability
// with none, sys ps or git log, answered rows nobody could stand on, and a
// page was walked only through the lists its actions named, so fs.usage's
// detail page was drawn whole and never walked.
//
// The top level only. A section names its list by its key (cli.RowMark), keys
// repeat across the levels of a nested page, and a table two levels down is
// another capability's answer composed into a detail page, walked on that
// capability's own page. The first list of each key only, because that is
// the one a render marks under it: a second one was a cursor on a row no
// highlight showed.

// rowCursor is a table the cursor walks, and a row of it: the section the
// table is in ("" for a result that is the table), its title, its place among
// the page's sections (-1 for a result that is the table), and the row.
//
// Or a tree, and a node of it (walkedTree): row counts its nodes, and table is empty,
// which is what whoever asks for a cell is to find.
//
// Or it is the heading of a section, which is one place with no row and no table on it,
// so that nothing asked of the row under the cursor finds one there (stopsIn): list says
// the section is the list its key names, and nth which section of that key it is.
type rowCursor struct {
	table          view.Table
	tree           *walkedTree
	section, title string
	at, row        int
	heading, list  bool
	nth            int
}

// stops is how many places t has for the cursor.
func (t rowCursor) stops() int {
	switch {
	case t.heading:
		return 1
	case t.tree != nil:
		return t.tree.size
	}
	return len(t.table.Rows)
}

// walkedLists are the lists of v the cursor walks, in page order, each at its first
// place: v itself when it is a table or a tree, or the ones a page holds as its own
// sections, the first of each key. Each keyed and titled as the page is drawn
// (drawnKey).
func walkedLists(v view.View) []rowCursor {
	if list, ok := asList(v); ok {
		list.at = -1
		return []rowCursor{list}
	}
	page, _ := v.(view.Sections)
	var out []rowCursor
	seen := map[string]bool{}
	for i, it := range page.Items {
		key := drawnKey(it)
		list, ok := asList(it.View)
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		list.section, list.title, list.at = key, textclean.Terminal(it.Title), i
		out = append(out, list)
	}
	return out
}

// asList is v as a list the cursor walks, and false where it is none.
func asList(v view.View) (rowCursor, bool) {
	switch t := v.(type) {
	case view.Table:
		return rowCursor{table: t}, true
	case view.Tree:
		return rowCursor{tree: treeOf(t)}, true
	}
	return rowCursor{}, false
}

// walkedTables are the ones of walkedLists that are tables, for what is asked of cells:
// an order, the columns to show. A page with several sorts any of them: fs.usage's detail
// page holds its biggest entries and its largest files, and with the key reaching one
// table alone, neither could be sorted.
//
// By the same keys, because an order names its table by key to the render that marks its
// heading, and the render marks the first list of a key. Keyed as returned, a key with a
// terminal control in it marked no heading; offered the second table of a key, a sort by
// one of its columns sorted the first, or nothing.
func walkedTables(v view.View) []rowCursor {
	return slices.DeleteFunc(walkedLists(v), func(t rowCursor) bool { return t.tree != nil })
}

// drawnKey is the key of section it as a render draws the page, which is the
// key a mark names a list by: cli.Render draws a copy of what it is handed
// cleaned of terminal controls (textclean.Terminal), keys included, so a key
// returned with one in it is drawn, and marked, without it. Walked by the key
// as returned, a list whose key held a BEL was out of the walk an action reads
// and in the one the highlight reads, and enter on it opened another list's
// row.
func drawnKey(it view.Section) string { return textclean.Terminal(it.Key()) }

// cursorIn is the list of v the cursor is in and its row there, or the heading it is
// on. A cursor past the last row stands on the last row, as a list's cursor always has.
//
// v is the answer as drawn (m.result.view) or as returned (m.result.raw), and
// the walk is the same in both, keys and titles read as drawn: only the cells
// differ, and a row's action reads them as returned (actionSeed).
func (m Model) cursorIn(v view.View) (rowCursor, bool) {
	tables := m.result.stopsIn(v)
	return cursorAt(tables, min(m.row, walkedRowCount(tables)-1))
}

// toFirstRow is the cursor where an answer opens, on its first row with the pane
// at its top.
func (m *Model) toFirstRow() {
	m.row, m.resting = firstRow(m.result.stopsIn(m.result.view)), true
	m.viewport.GotoTop()
}

// goTo puts the cursor on row i of the answer, which the pane follows from then
// on.
func (m *Model) goTo(i int) {
	m.row = i
	m.attend()
}

// attend has the pane follow the cursor's row again (rests).
func (m *Model) attend() { m.resting, m.adrift = false, false }

// readsOlder reports whether an older row than the newest is being read in the log on
// screen: the cursor is on one, or the pane was turned past the log.
func (m Model) readsOlder() bool {
	lists := walkedLists(m.result.view)
	if len(lists) != 1 || !lists[0].table.Tail || len(lists[0].table.Rows) == 0 {
		return false
	}
	return m.adrift || m.row < m.lastWalkedRow(m.result.view)
}

// showNewest scrolls the pane to the newest row of a log, which is its last: to the end
// of the answer, and where more is under the log than the pane holds, to the row, with
// the ones before it over it. The end of the page was where such a log opened, on the
// text under it with no row of it in sight.
func (m *Model) showNewest() {
	m.viewport.GotoBottom()
	if span, found := m.rowSpan(m.resultOptions()); found && !m.shows(span) {
		m.viewport.SetYOffset(m.keeping(span, 0))
	}
}

// follow is the pane brought to the cursor's row where it rests, for what is asked
// of the row without moving to another.
func (m *Model) follow() {
	if m.rests() {
		m.attend()
		m.renderResult()
	}
}

// rests reports whether the pane is left where the reader has it and not scrolled
// to the cursor's row: on a page of sections whose cursor nobody has moved.
//
// **A page is read from its first line, and a list from its first row.** The two
// are the same line of a list, and on a page they are as far apart as whatever the
// page leads with: the facts that sum it up, which is what it leads with them for.
// The pane went to the row, so the machine's page opened halfway down on the first
// of its sensors, with its load and its memory scrolled off the top, and nothing
// on the screen said there was anything above.
//
// Until the cursor moves, and not until the pane does: a page is turned by its
// pager without the cursor, and one drawn again under a reader who has turned it,
// by a refresh or a bar a line taller, is not to be pulled to a row they have not
// reached. What the reader asks of the row brings the pane to it: a step to
// another, a sort or a filter of its list, its record, a key that acts on it.
//
// And where the pager has turned the pane past the cursor's row (adrift), for the
// same reason and until the same moment: what stands between two lists, or after the
// last, is read there, and a live page drawn again every few seconds went back to
// the list each time.
func (m Model) rests() bool {
	_, page := m.result.raw.(view.Sections)
	return m.resting && page || m.adrift
}

// actionsHere are the actions of the view on screen that the cursor's place
// answers, in declaration order: an action that reads a row or a node where the
// cursor is on one of the list it acts on (readsList), and every other action.
//
// A node its tree calls nothing (view.Node.Ref) is not one a key acts on, so a folder
// offers none, and enter there opens its record as it does on any list that has no
// page for its rows (entersRecord).
//
// Any action is kept while no list is walked at all, so that its key says the page has
// no row to act on (runAction) rather than nothing. Of a key bound both ways, plain and
// on a section, the one that could read this answer says so.
//
// The heading of a folded section is in that section for this, so that a row's key
// says why there is no row there to act on, and not that it acts somewhere else.
func (m Model) actionsHere() []capAction {
	all := capActions(m.reg, m.current.ID)
	cur, on := m.cursorIn(m.result.raw)
	out := make([]capAction, 0, len(all))
	for _, a := range all {
		a = m.onPageOf(a)
		if !a.src.picks() || m.answersAt(a, all, cur, on) {
			out = append(out, a)
		}
	}
	return out
}

// answersAt is actionsHere for a, one of all that acts on a line of a list, with the
// cursor at cur, or nowhere.
func (m Model) answersAt(a capAction, all []capAction, cur rowCursor, on bool) bool {
	switch {
	case on && !cur.heading:
		return m.readsList(a, all, cur) && (a.src != srcNode || cur.ref() != "")
	case a.section == "":
		return m.plainReads(a, all)
	case on:
		return a.section == cur.section
	}
	return !slices.ContainsFunc(all, func(b capAction) bool {
		return b.key == a.key && b.section == "" && b.src.picks() && m.plainReads(b, all)
	})
}

// readsList reports whether a, one of all, acts on the lines of the list at: a table's
// for an action that reads a row and a tree's for one that reads a node, in the section
// it names, or where it names none on the page's only one (plainReads). A page's one
// table is read from its own rows, and not from the tree beside it.
func (m Model) readsList(a capAction, all []capAction, at rowCursor) bool {
	switch {
	case !a.src.picks() || (a.src == srcNode) != at.onNode():
		return false
	case a.section == "":
		return m.plainReads(a, all)
	}
	return a.section == at.section
}

// plainReads reports whether a, one of all that names no section, has a list here.
//
// It reads the page's one table, or its one tree for a key on a node, and on a page
// holding several it reads none: which table its columns are would be a guess, and a
// wrong guess seeds one list's record from another's row. Left off, it is neither
// offered nor run. Several anywhere on the page, a nested page's included, and not only
// the ones walked: one list walked beside a table in a page nested under it is as much a
// guess.
//
// A key bound both ways, plain and on a section, is answered by the most specific
// binding, and by one (plugin.Action.Section): the section's on its own rows, which is
// where the plain one would read too on a page whose only table sits in that section; the
// plain one on a table that is the whole result, which no section names.
func (m Model) plainReads(a capAction, all []capAction) bool {
	lists := m.listsRead(a.src)
	switch {
	case len(lists) > 0 && m.holdsSeveral(a.src):
		return false
	case len(lists) != 1 || lists[0].section == "":
		return true
	}
	return !slices.ContainsFunc(all, func(b capAction) bool {
		return b.key == a.key && b.src == a.src && b.section == lists[0].section
	})
}

// listsRead are the walked lists an action of source src could read: tables for one
// that reads a row, trees for one that reads a node.
func (m Model) listsRead(src actionSource) []rowCursor {
	return slices.DeleteFunc(walkedLists(m.result.raw), func(t rowCursor) bool { return (t.tree != nil) != (src == srcNode) })
}

// holdsSeveral reports whether the page on screen holds more than one list an action of
// source src could read, nested pages included.
func (m Model) holdsSeveral(src actionSource) bool {
	if src == srcNode {
		return countTrees(m.result.raw) > 1
	}
	return severalTables(m.result.raw)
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

// countTrees is how many trees there are in v, nested pages included.
func countTrees(v view.View) int {
	n := 0
	switch t := v.(type) {
	case view.Tree:
		return 1
	case view.Sections:
		for _, it := range t.Items {
			n += countTrees(it.View)
		}
	}
	return n
}

// keyElsewhere is what key says when an action of the view binds it and the
// cursor's place answers none (actionsHere): where it acts, which is a row of
// another list, or of a page holding one list, or nowhere on this page; or that the node
// under the cursor has nothing for it. Said, and not passed on to the
// keys after the view's own, because next in line is the pane's pager: a key
// that paged in one list and acted in the next acted on whatever row the
// cursor had crossed into while paging — d, half a page down, is a plugin's to
// bind.
func (m Model) keyElsewhere(key string) (string, bool) {
	bound := m.boundTo(key)
	return m.actsElsewhere(keyWithLabel(key, bound), bound)
}

// actsElsewhere is keyElsewhere for the actions bound, called what.
func (m Model) actsElsewhere(what string, bound []capAction) (string, bool) {
	if len(bound) == 0 {
		return "", false
	}
	src := bound[0].src
	cur, _ := m.cursorIn(m.result.raw)
	switch {
	case cur.onNode() && len(m.listsOf([]rowCursor{cur}, bound)) > 0:
		return fmt.Sprintf("%s has nothing for %s to act on", m.recordTitle(), what), true
	case bound[0].section == "" && len(m.listsRead(src)) > 0 && m.holdsSeveral(src):
		return fmt.Sprintf("%s acts on a %s of a page's only %s, and this page holds several", what, src.line(), src.list()), true
	}
	said := what + " acts on " + linesSaid(m.listsOf(walkedLists(m.result.raw), bound), src)
	if name := cmp.Or(cur.title, cur.section); name != "" {
		said += "; the cursor is in " + name
	}
	return said, true
}

// headingRefusal is what a row's key says on the heading of a section, where there is no
// row for it: which one it is on, and how to have its rows where it has any.
func headingRefusal(a capAction, at rowCursor) string {
	said := fmt.Sprintf("%s acts on a highlighted %s, and the cursor is on the heading of %s",
		a.named(), a.src.line(), cmp.Or(at.title, at.section))
	if at.list {
		said += " — enter unfolds it"
	}
	return said
}

// noRowSaid is what a's key says on a page of lists none of which has a row:
// which lists it acts on, and that they are empty. The words for a page with
// no list said the list was on its own screen, on the screen that shows it.
func (m Model) noRowSaid(a capAction) string {
	bound := m.boundTo(a.key)
	what := keyWithLabel(a.key, bound)
	if a.as != "" {
		bound, what = []capAction{a}, a.named()
	}
	lists := m.listsOf(walkedLists(m.result.raw), bound)
	said := what + " acts on " + linesSaid(lists, a.src)
	switch len(lists) {
	case 0:
		return said
	case 1:
		return said + ", which has none"
	}
	return said + ", and none of them has one"
}

// boundTo are the actions of the view on screen that key runs somewhere: its
// bindings on sections where it has any and the screen is a page, since a
// binding naming none reads no list there that a section of the same key does
// not (actionsHere), and every binding of it otherwise.
func (m Model) boundTo(key string) []capAction {
	var all, sectioned []capAction
	for _, a := range capActions(m.reg, m.current.ID) {
		if a.key == key {
			all = append(all, a)
			if a.section != "" {
				sectioned = append(sectioned, a)
			}
		}
	}
	if _, page := m.result.raw.(view.Sections); page && len(sectioned) > 0 {
		return sectioned
	}
	return all
}

// listsOf are the ones of lists that the actions bound act on.
func (m Model) listsOf(lists []rowCursor, bound []capAction) []rowCursor {
	all := capActions(m.reg, m.current.ID)
	var out []rowCursor
	for _, t := range lists {
		if slices.ContainsFunc(bound, func(a capAction) bool { return m.readsList(a, all, t) }) {
			out = append(out, t)
		}
	}
	return out
}

// linesSaid says where a key acts, given its lists on the page: a row of one, or of
// either, or a node of a tree, and for none, a line of a list the page does not hold,
// as an action of source src reads one.
func linesSaid(lists []rowCursor, src actionSource) string {
	var said []string
	for _, kind := range []actionSource{srcRow, srcNode} {
		var titles []string
		for _, t := range lists {
			if (t.tree != nil) == (kind == srcNode) {
				titles = append(titles, cmp.Or(t.title, t.section))
			}
		}
		if len(titles) > 0 {
			said = append(said, "a "+kind.line()+" of "+orJoined(titles))
		}
	}
	if len(said) == 0 {
		return "a " + src.line() + " of a " + src.list() + " this page does not hold"
	}
	return strings.Join(said, " or ")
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

// lastWalkedRow is the index of the last place the cursor can stand in v, 0 when
// it has none.
func (m Model) lastWalkedRow(v view.View) int {
	return max(walkedRowCount(m.result.stopsIn(v))-1, 0)
}

// walkedRowCount is how many places the cursor can stand in, the headings of
// folded sections (stopsIn) counted with the rows.
func walkedRowCount(tables []rowCursor) int {
	n := 0
	for _, t := range tables {
		n += t.stops()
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
		if i < t.stops() {
			if !t.heading {
				t.row = i
			}
			return t, true
		}
		i -= t.stops()
	}
	return rowCursor{}, false
}

// flatIndex is the cursor's index of row of the table in section, the row
// kept inside that table, or of its heading while it is folded; -1 when no walked
// table is in section.
func flatIndex(tables []rowCursor, section string, row int) int {
	offset := 0
	for _, t := range tables {
		if t.section == section && (!t.heading || t.list) {
			return offset + min(max(row, 0), max(t.stops()-1, 0))
		}
		offset += t.stops()
	}
	return -1
}
