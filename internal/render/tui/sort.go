package tui

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Sorting a result: `S` on a result whose table has rows to put in order opens
// a picker of the orders it can be read in — each column one way and the
// other, and as the capability returned it — the way a web table sorts on its
// header and a list on GitHub sorts from one menu. A menu rather than a key
// per column or a column cursor, because a result's keys are most of a
// keyboard already (every letter a plugin's row actions bind), and a menu
// names the orders in words: "Size — largest first" is what a header arrow
// stands for, said.
//
// **By what a cell is, not by how it is written.** A size sorts by its bytes
// and a time by its moment, read through view.Table.Value — the value a
// program gets in -o json — so 9.0 KiB comes after 10.0 GiB. A status sorts
// by how bad it is, as the theme grades it, a name the way a person reads one
// (pod-2 before pod-10). A cell with nothing to sort by — a dash, a blank, a
// measurement nobody took — goes last whichever way the column is sorted,
// and rows that tie keep the order they came in.
//
// **The order stays with the result, and the cursor with its row.** A re-run
// and a live refresh of the same capability come back in it, as a web table
// keeps its sort when it reloads, and a result held behind a drill-down is
// restored in the order it was left in. In both the cursor is put back on the
// row it was on, found by what names it in the data (rowHold), since a sorted
// refresh can put a new row above it and the next key acts on whatever row the
// cursor is on. A
// masked column is not offered: sorting by it would say how the values nobody
// may see compare.

// lens is how the reader has a result's tables in view, which a re-run, a live
// refresh and the way back from a drill-down keep (heldState): the order one of
// them is read in (S), the words the rows are filtered by (/, filter.go), and the
// columns asked for and turned off (C, columnpick.go). Anything else a reader
// narrows an answer by belongs here beside them, held the same way. The zero lens
// is the answer as the capability returned it.
//
// filters holds a table's filter by the key of its section too, its words with a
// space between them.
//
// on and off hold the columns asked for and turned off, by the key of their
// table's section (tablesOf), and not the ones shown: a column the answer grows
// later — a toggle that asks for more, a plugin that adds one — is one nobody
// turned off, and is drawn as the fit draws it. A name the answer no longer has
// is passed over, and let go of the next time that table's columns are chosen.
// Never written to in place: a lens is copied onto the trail, and a map shared
// with it would change the columns of a list somebody left.
//
// folds is what a person folded and opened of the page, and quiet the sections folded
// for having nothing to report, nil until that has been asked of the page
// (resultfold.go).
type lens struct {
	order   tableOrder
	filters map[string]string
	on      map[string][]string
	off     map[string][]string
	folds   map[sectionSpot]handFold
	quiet   map[sectionSpot]bool
}

// tableOrder is how a result's table is sorted: by the column named, either
// way. On a page, section is the key (view.Section.Key) of the section whose
// table it is, and "" for a table that is the whole result. The zero order is
// the capability's own.
type tableOrder struct {
	section string
	column  string
	desc    bool
}

// pickedOrder is a tableOrder as a picker's value carries it: JSON, since a
// section's key and a column's name are a plugin's text and may hold any
// character a separator could be.
type pickedOrder struct {
	Section string `json:"s,omitempty"`
	Column  string `json:"c"`
	Desc    bool   `json:"d,omitempty"`
}

// pickValue spells o as a sort picker's value, or "" for the capability's own
// order.
func (o tableOrder) pickValue() string {
	if o.column == "" {
		return ""
	}
	b, _ := json.Marshal(pickedOrder{o.section, o.column, o.desc})
	return string(b)
}

// orderOfPick is pickValue read back.
func orderOfPick(value string) tableOrder {
	var p pickedOrder
	if json.Unmarshal([]byte(value), &p) != nil || p.Column == "" {
		return tableOrder{}
	}
	return tableOrder{p.Section, p.Column, p.Desc}
}

// placedTable is one of a result's tables, and where it is: the key and the
// title of its section on a page, both "" for a table that is the result.
type placedTable struct {
	section, title string
	table          view.Table
}

// tablesOf is every table of v a sort can reach: v itself, or each table a
// page holds as one of its sections. A page with several tables sorts any of
// them: fs.usage's detail page holds its biggest entries and its largest files,
// and with the key reaching one table alone, neither could be sorted.
//
// Keyed and titled as the page is drawn (drawnKey), and the first table of a
// key only, because an order names its table by key to the render that marks
// its heading, and the render keys the copy it cleans for itself and marks the
// first table of a key, or none of it where a tree has the key first. Keyed as
// returned, a key with a terminal control in it marked no heading; offered the
// second table of a key, a sort by one of its columns sorted the first, or nothing.
func tablesOf(v view.View) []placedTable {
	switch t := v.(type) {
	case view.Table:
		return []placedTable{{table: t}}
	case view.Sections:
		var out []placedTable
		for _, l := range walkedTables(t) {
			out = append(out, placedTable{section: l.section, title: l.title, table: l.table})
		}
		return out
	}
	return nil
}

// tableAt is the table of v in the section keyed section (tablesOf).
func tableAt(v view.View, section string) (placedTable, bool) {
	for _, p := range tablesOf(v) {
		if p.section == section {
			return p, true
		}
	}
	return placedTable{}, false
}

// orderWords are the two ways a column of kind reads in order, the one a
// person scanning it wants first: the largest, the longest, the newest and
// the worst at the top, and names from A.
func orderWords(kind view.ColumnKind) (first, second string, firstDesc bool) {
	switch kind {
	case view.KindBytes:
		return "largest first", "smallest first", true
	case view.KindNumber, view.KindPercent, view.KindUsage:
		return "highest first", "lowest first", true
	case view.KindDuration:
		return "longest first", "shortest first", true
	case view.KindTimestamp:
		return "newest first", "oldest first", true
	case view.KindStatus:
		return "worst first", "best first", false
	}
	return "A to Z", "Z to A", false
}

// orderSaid is o as the result's line says it, naming the table by its title
// on a page that holds more than one.
func orderSaid(v view.View, o tableOrder) string {
	p, ok := tableAt(v, o.section)
	if !ok {
		return ""
	}
	t := p.table
	col := orderColumn(t, o.column)
	if col < 0 {
		return ""
	}
	first, second, firstDesc := orderWords(t.Columns[col].Kind)
	words := first
	if o.desc != firstDesc {
		words = second
	}
	// Cleaned, as the menu it was picked from is: this line is the TUI's own
	// drawing, and nothing cleans it after this.
	name := textclean.Terminal(o.column)
	if len(tablesOf(v)) > 1 {
		name = p.title + " › " + name
	}
	said := "sorted by " + name + ", " + words
	// A page of a longer list is sorted as far as it goes: the rows past it
	// are not here to be put in order, and the line says so rather than
	// letting "largest first" read as the largest of all of them.
	if isPart(t) {
		said += ", on this page"
	}
	return said
}

// isPart reports whether t is a part of a longer list: a total past its rows,
// a cursor to more of them, or no total and a warning that says something is
// missing, which is how a list stopped at its limit with nothing to count it
// says it goes on (rowCount, warningsHead). Tested on the total alone, git log
// at its limit sorted oldest first read as the repository's first commits.
func isPart(t view.Table) bool {
	if t.Total > len(t.Rows) || t.Page != nil && t.Page.Next != "" {
		return true
	}
	return t.Total == 0 && slices.ContainsFunc(t.Warnings, func(w view.Error) bool { return !w.Advisory })
}

// orderColumn is the index of the column named in t that may be sorted by, or
// -1: a masked column may not.
func orderColumn(t view.Table, name string) int {
	if name == "" || slices.Contains(t.Redacted, name) {
		return -1
	}
	return slices.IndexFunc(t.Columns, func(c view.Column) bool { return c.Name == name })
}

// valued reports whether column col has anything to sort by: a column whose
// kind sorts by value with a value in at least one row, or any other. A
// plugin's table filled through Rows alone holds its sizes as text with no
// value, and offered, a sort by one moved no row while the line said the
// table was sorted by it.
func valued(t view.Table, col int) bool {
	switch t.Columns[col].Kind {
	case view.KindNumber, view.KindBytes, view.KindPercent, view.KindUsage, view.KindDuration, view.KindTimestamp:
		for i := range t.Rows {
			if t.Value(i, col) != "" {
				return true
			}
		}
		return false
	}
	return true
}

// orderOptions are the orders v can be read in: the capability's own first,
// then each column of each of its tables with rows to put in order, the way a
// person wants it first and then the other way. On a page with several tables
// a column is named under its table's title: "largest files › Size".
func orderOptions(v view.View) []pickOption {
	options := []pickOption{{label: "as returned"}}
	tables := tablesOf(v)
	for _, p := range tables {
		if len(p.table.Rows) < 2 {
			continue
		}
		for i, c := range p.table.Columns {
			if orderColumn(p.table, c.Name) < 0 || !valued(p.table, i) {
				continue
			}
			first, second, firstDesc := orderWords(c.Kind)
			label := textclean.Terminal(c.Name)
			if len(tables) > 1 {
				label = p.title + " › " + label
			}
			options = append(options,
				pickOption{label: label + " — " + first, value: tableOrder{p.section, c.Name, firstDesc}.pickValue()},
				pickOption{label: label + " — " + second, value: tableOrder{p.section, c.Name, !firstDesc}.pickValue()})
		}
	}
	return options
}

// sortable reports whether the result on screen has a table with rows to put
// in order and a column to put them in order by.
func (m Model) sortable() bool {
	return m.result.returned != nil && len(m.sortOptions()) > 1
}

// sortOptions are the orders S offers on the result on screen: every table's,
// and on a page of several lists the cursor walks, the list the cursor is in.
// That list's rows are the ones the highlight, the keys and the count are
// about, an order is one list's, and the menu of every list's columns asked
// which list S was for on a screen that had already said it.
//
// Of the answer as returned: a table whose filter leaves one row, or none, has
// its order to keep for the rows it hides.
func (m Model) sortOptions() []pickOption {
	options := orderOptions(m.result.returned)
	section, ok := m.listHere()
	if !ok || len(walkedLists(m.result.raw)) < 2 {
		return options
	}
	return slices.DeleteFunc(options, func(o pickOption) bool {
		return o.value != "" && orderOfPick(o.value).section != section
	})
}

// startSortPick opens the sort picker on the order the result is in.
func (m Model) startSortPick() (tea.Model, tea.Cmd) {
	return m.openPick(newPickForm(pickSort, "sort by", m.result.lens.order.pickValue(), m.sortOptions(), m.current, modeResult))
}

// sortResult puts the result's table in order o, the cursor staying on the row
// it was on rather than on whatever row moved under it: the row an action acts
// on is the one the cursor shows (viewedIn). A list that was folded opens, since
// the order of its rows is what was asked about.
func (m Model) sortResult(o tableOrder) Model {
	l := m.result.lens
	l.order = o
	if o.column != "" {
		l = m.openedByHand(l, o.section)
	}
	return m.viewedIn(l)
}

// inLens is r as lens l has it: its rows in l's order and under its filters, their
// values with them (arranged), drawn with the columns l leaves (columnsOf) and the
// sections it folds (foldedAs).
// raw keeps every column: a row's action reads a cell by its column's name, and a
// column nobody looks at is still the row's. A failure, which returned nothing,
// keeps none of it.
func (r resultMsg) inLens(l lens) resultMsg {
	if r.returned == nil {
		return r
	}
	if l.order != r.lens.order || !maps.Equal(l.filters, r.lens.filters) {
		r = r.arranged(l)
	}
	r.lens.on, r.lens.off = l.on, l.off
	r.columns = l.columnsOf(r.raw)
	return r.foldedAs(l)
}

// heldState is the lens a result of capability id lands in, the row its cursor
// goes back to (rowHold) and the place in that row's record, and whether they
// came from the trail: the result on screen's when it is the same capability (a
// re-run, a refresh, a live tick), and otherwise what the trail kept for id
// when it last left the screen. The result on screen is kept on its own trail
// entry first, so that coming back to it, after the drill-down this result may
// be, finds it. A page a row opened in its list's own capability (below) lands
// in nothing: it is new, and what the trail kept is the list's.
//
// By the row and not its index. Kept by index, a refresh that sorted a newly
// parked call above the cursor moved it to another call, and a list that came
// back from a drill-down unsorted put it on another note, and the next key —
// a deny, a done — acted on that one.
func (m *Model) heldState(id string) (was runRef, back bool) {
	if !m.below && m.result.again(id) {
		return m.asLeft(), false
	}
	m.keepOnTrail()
	if i := m.levelOf(id); i >= 0 && !m.below {
		return m.trail[i], m.trail[i].cursor.held
	}
	return runRef{}, false
}

// asLeft is what the reader has the result on screen in. No record has the keys
// on one with no row, a refusal among them, whatever had them before it. The
// drawing the record was laid out from is not in it: it is as long as the list,
// and the answer it was made of is not kept either.
func (m Model) asLeft() runRef {
	tables, in := m.result.stopsIn(m.result.view), m.inspect
	in.focus = in.focus && walkedRowCount(tables) > 0
	in.laid.drawn = nil
	return runRef{lens: m.result.lens, cursor: holdAt(tables, m.row), hidden: m.hiddenHold(), inspect: in,
		resting: m.resting, adrift: m.adrift, top: m.viewport.YOffset()}
}

// keepOnTrail keeps that on the result's own trail entry, for the way back to
// it. Before anything takes its place on the screen, and not only an answer: a
// row's destructive key puts its preview there, and one refused before it ran a
// page that says why. The list was run again from under those with nothing kept
// of it, so a cancelled roll-back came back unsorted with the cursor on the
// first row, and the next key acted on that one.
func (m *Model) keepOnTrail() {
	i := m.levelOf(m.result.cap.ID)
	if i < 0 || m.result.preview {
		return
	}
	was := m.asLeft()
	m.trail[i].lens, m.trail[i].cursor, m.trail[i].inspect = was.lens, was.cursor, was.inspect
	m.trail[i].resting, m.trail[i].adrift, m.trail[i].top = was.resting, was.adrift, was.top
}

// rowHold is the walked row the cursor is on, as the next answer of its
// capability finds it again (rowNamedIn): the key of its list, the cell that
// names the row and the column it is in, its index in its list, and the keys of
// the lists walked after it.
//
// The cell is the row's identity in the data, and not whatever is drawn first:
// its id where the table declares one (view.RoleID), which is what a program
// keys the row on, else its title (view.Table.TitleColumn), which is what a
// person reads it by. It was the first cell, which is neither on a list of
// deploys led by the service each shipped: every deploy of one service shares
// it, a refresh that sorted a new deploy above the cursor's put the cursor on
// that one, and the next key acted on it. A row with a blank title and no id is
// held by its place, with no column: nothing names it to be found by, or to say
// it went.
//
// A node of a tree is held by what its capability calls it (byRef), or by the labels
// down to it where nothing opens on it (nodeName).
//
// The list, because on a page of several the same cell can name a row of two
// of them — a pull request and an issue are both #412; the index in it, for the
// row that took its place when it went, wherever the lists above it moved; the
// lists after it, for where the cursor goes when its own list went; and whether
// the list was the whole result, for an answer of the other shape, which has
// none of the lists the cursor knew.
//
// A cursor on the heading of a section is held as on the first row of its list, which
// is where it goes when the answer that replaces this one opens it, and named by
// nothing. bare says the section is no list, and nth which of its key it is, since
// nothing but the section is there to be found again.
type rowHold struct {
	held    bool
	whole   bool
	section string
	column  view.Column
	cell    string
	masked  bool // the table masks column: cell finds the row and is never shown
	node    bool
	byRef   bool
	row     int
	after   []string
	bare    bool
	nth     int
}

// of reports whether t is the list, or the heading, h was held in.
func (h rowHold) of(t rowCursor) bool {
	bare := t.heading && !t.list
	return t.section == h.section && bare == h.bare && (!bare || t.nth == h.nth)
}

// holdAt is the hold of the walked row at the cursor's index i, and holds
// nothing where there is no such row.
func holdAt(tables []rowCursor, i int) rowHold {
	offset := 0
	for k, t := range tables {
		if j := i - offset; j >= 0 && j < t.stops() {
			h := rowHold{held: true, whole: t.at < 0, section: t.section, row: j}
			switch {
			case t.heading:
				h.bare, h.nth = !t.list, t.nth
			case t.tree != nil:
				h.node, h.column = true, view.Column{Kind: view.KindName}
				h.cell, h.byRef = nodeName(t.tree.path(j))
			default:
				h.column, h.cell = rowName(t.table, j)
				h.masked = t.table.IsRedacted(h.column.Name)
			}
			for _, next := range tables[k+1:] {
				h.after = append(h.after, next.section)
			}
			return h
		}
		offset += t.stops()
	}
	return rowHold{}
}

// rowName is the column that names row j of t and its cell there: the id, else
// the title, and none where both are blank.
func rowName(t view.Table, j int) (view.Column, string) {
	cells := t.Rows[j]
	id := slices.IndexFunc(t.Columns, func(c view.Column) bool { return c.Role == view.RoleID })
	for _, c := range []int{id, t.TitleColumn()} {
		if c >= 0 && c < len(t.Columns) && c < len(cells) && cells[c] != "" {
			return t.Columns[c], cells[c]
		}
	}
	return view.Column{}, ""
}

// rowNamedIn is the cursor's index, over the walked tables, of the row h
// holds, and whether that row left. In its list, the row whose cell in h's
// column is h's, the one nearest its old place where several are, or the row at
// its place where h names none. A row that went is replaced by the one that
// took its place in its list; a list that emptied, by the first row of the next
// one, which is where a person walking down the page would have gone next; a
// list that went, by the first row of the first list after it still walked, or
// the last row where none is. An answer of the other shape, a page of tables
// where the list was the whole result or one table where it was a page, as a
// toggle for detail turns one into the other, has no list the cursor was in nor
// any around it, and is entered at i, the cursor's index, which a toggle puts
// at the first row. Holding nothing, i kept inside the rows.
//
// A row left when h named it and the answer has no row of that name where it
// was, and there is a row for the cursor to stand on instead. Not when the
// list no longer has h's column: no row could be matched to it, which says the
// answer changed shape and not that the row went, and it is held by its place.
func rowNamedIn(tables []rowCursor, h rowHold, i int) (int, bool) {
	rows := walkedRowCount(tables)
	last := max(rows-1, 0)
	if !h.held {
		return min(max(i, 0), last), false
	}
	gone := h.cell != "" && rows > 0
	offset := 0
	for _, t := range tables {
		if !h.of(t) {
			offset += t.stops()
			continue
		}
		if t.heading {
			return offset, false
		}
		found, named := h.foundIn(t)
		switch {
		case found >= 0:
			return offset + found, false
		case t.stops() == 0:
			return min(offset, last), gone
		}
		return offset + min(h.row, t.stops()-1), gone && named
	}
	if len(tables) > 0 && h.whole != (tables[0].at < 0) {
		return min(max(i, 0), last), false
	}
	for _, section := range h.after {
		if at := flatIndex(tables, section, 0); at >= 0 {
			return min(at, last), gone
		}
	}
	return last, gone
}

// foundIn is the place in t of the row or the node h names, the one nearest its old
// place where several are called that, and -1 for none. named is false where t could
// not be asked for it: a table that lost the column h was named by, a tree where h held
// a row, or a table where it held a node.
func (h rowHold) foundIn(t rowCursor) (found int, named bool) {
	if h.cell == "" || h.node != (t.tree != nil) {
		return -1, false
	}
	if h.node {
		return t.tree.named(h), true
	}
	col := slices.IndexFunc(t.table.Columns, func(c view.Column) bool { return c.Name == h.column.Name })
	found = -1
	for j, row := range t.table.Rows {
		if col >= 0 && col < len(row) && row[col] == h.cell && (found < 0 || abs(j-h.row) < abs(found-h.row)) {
			found = j
		}
	}
	return found, col >= 0
}

// leftNotice is what the footer says when a refresh no longer lists the row
// the cursor was held on (rowNamedIn): which row went, and that the cursor is
// on the one now in its place. It is about that row, at index row, and is kept
// while the cursor stays on it, through a live list's next tick, which finds
// it; it goes once the cursor moves or the result leaves the screen
// (forgetLeft).
//
// Said because the move was silent: a refresh that took the cursor's row away
// put the band on its neighbour, which looks like the row it replaced, and the
// next key — a deny, a delete — acted on a row nobody had chosen. Kept until
// the cursor moves, and not only until the next key as the flash is, because a
// live list's tick is no key, and a key that moves nothing leaves the cursor on
// the row the notice is about.
type leftNotice struct {
	text string
	row  int
}

// leftSaid is the notice for the row h held, named by its cell cut as its
// column cuts it (cli.ShapeOf) to what the footer's line leaves: an id keeps
// both its ends, so the one named is told from the ids minted beside it. A
// column the table masks names it by its mask, as the list did: the notice is
// drawn like any other cell, and this one was read from the answer unmasked, to
// find the row by.
//
// hides says the row is still in the answer and the filter no longer finds it: a
// deploy that finished under a filter of the ones that run has left the screen
// and not the list.
func (m Model) leftSaid(h rowHold, hides bool) string {
	line := lineWord(h.node)
	rest := " left the list on refresh; this is the " + line + " now in its place"
	if hides {
		rest = " no longer matches the filter; this is the " + line + " now in its place"
	}
	if h.masked {
		return view.Mask + rest
	}
	room := max(m.width-3-len(rest), 12)
	name := h.heldName()
	return cli.Shorten(name, room, cli.ShapeOf(h.column, name), false) + rest
}

func abs(n int) int { return max(n, -n) }

// ordered is v with the table o names (tablesOf) sorted by o, and where each
// of that table's rows now shown came from.
func ordered(v view.View, o tableOrder) (view.View, []int, bool) {
	p, ok := tableAt(v, o.section)
	if !ok {
		return v, nil, false
	}
	col := orderColumn(p.table, o.column)
	if col < 0 {
		return v, nil, false
	}
	sorted, perm := sortTable(p.table, col, o.desc)
	return withTable(v, o.section, sorted), perm, true
}

// withTable is v with t in the place of the table of section (tableAt). A page is
// copied and not written to: the answer as returned is what every order and every
// filter is made from again.
func withTable(v view.View, section string, t view.Table) view.View {
	page, ok := v.(view.Sections)
	if !ok {
		return t
	}
	page.Items = slices.Clone(page.Items)
	for i, it := range page.Items {
		if _, isTable := it.View.(view.Table); isTable && drawnKey(it) == section {
			page.Items[i].View = t
			break
		}
	}
	return page
}

// sortTable is t with its rows in order by column col, its values moved with
// them, and perm[i] the row that is now row i. Stable, so rows that tie keep
// the order they came in.
func sortTable(t view.Table, col int, desc bool) (view.Table, []int) {
	keys := make([]sortKey, len(t.Rows))
	for i := range t.Rows {
		keys[i] = keyOf(t, i, col)
	}
	perm := everyRow(t)
	slices.SortStableFunc(perm, func(a, b int) int { return keys[a].compare(keys[b], desc) })
	return takeRows(t, perm), perm
}

// takeRows is t with the rows at the indexes at, in that order, each with its own
// values.
func takeRows(t view.Table, at []int) view.Table {
	out := t
	out.Rows = make([][]string, len(at))
	if t.Values != nil {
		out.Values = make([][]string, len(at))
	}
	for i, row := range at {
		out.Rows[i] = t.Rows[row]
		if row < len(t.Values) {
			out.Values[i] = t.Values[row]
		}
	}
	return out
}

// sortKey is what one cell is sorted by.
type sortKey struct {
	missing bool
	number  float64
	at      time.Time
	rank    int
	text    string
	by      sortBy
}

type sortBy int

const (
	byText sortBy = iota
	byNumber
	byTime
	byGrade
)

// keyOf is the key of row i's cell in column col.
func keyOf(t view.Table, i, col int) sortKey {
	var text string
	if cells := t.Rows[i]; col < len(cells) {
		text = strings.TrimSpace(cells[col])
	}
	k := sortKey{text: text, missing: holdsNothing(text)}
	switch t.Columns[col].Kind {
	case view.KindNumber, view.KindBytes, view.KindPercent, view.KindUsage, view.KindDuration:
		n, err := strconv.ParseFloat(t.Value(i, col), 64)
		k.by, k.number, k.missing = byNumber, n, err != nil
	case view.KindTimestamp:
		at, ok := view.TimeOf(t.Value(i, col))
		k.by, k.at, k.missing = byTime, at, !ok
	case view.KindStatus:
		// By the word it is graded by and not the text, so that the order is the one
		// its colours give.
		word := t.GradeWord(i, col)
		grade := theme.ClassifyStatus(word)
		// What is over and done with (done, closed, disabled) is what neither
		// order is for: last either way, beside what has nothing to sort by.
		// Ranked above good, "best first" opened on the done to-dos.
		k.by, k.rank, k.missing = byGrade, gradeRank(grade), holdsNothing(strings.TrimSpace(word)) || grade == theme.StatusMuted
	}
	return k
}

// holdsNothing is whether a cell has nothing to sort by: empty, or a dash for none.
func holdsNothing(cell string) bool { return cell == "" || cell == "-" || cell == "—" }

// gradeRank orders the grades worst first: what is failing, then what wants a
// look, then what the theme cannot read, then what is fine.
func gradeRank(kind theme.StatusKind) int {
	switch kind {
	case theme.StatusBad:
		return 0
	case theme.StatusWarn:
		return 1
	case theme.StatusGood:
		return 3
	}
	return 2
}

// compare orders k against o, a cell with nothing to sort by after every cell
// with something whichever way the column is sorted.
func (k sortKey) compare(o sortKey, desc bool) int {
	switch {
	case k.missing && o.missing:
		return 0
	case k.missing:
		return 1
	case o.missing:
		return -1
	}
	var c int
	switch k.by {
	case byNumber:
		c = cmp.Compare(k.number, o.number)
	case byTime:
		c = k.at.Compare(o.at)
	case byGrade:
		// A tie in grade keeps the order the rows came in, which the sort is
		// stable for: broken by the text, OVERDUE · Oct 20 came before
		// OVERDUE · Sep 30, by the month's name.
		c = cmp.Compare(k.rank, o.rank)
	default:
		c = naturalCompare(k.text, o.text)
	}
	if desc {
		return -c
	}
	return c
}

// naturalCompare orders text the way a person reads it: a run of digits as the
// number it spells, so pod-2 comes before pod-10, and letters without regard
// to case.
func naturalCompare(a, b string) int {
	for a != "" && b != "" {
		if isDigit(a[0]) && isDigit(b[0]) {
			da, db := digitsOf(a), digitsOf(b)
			na, nb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if c := cmp.Or(cmp.Compare(len(na), len(nb)), strings.Compare(na, nb)); c != 0 {
				return c
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		ra, sa := utf8.DecodeRuneInString(a)
		rb, sb := utf8.DecodeRuneInString(b)
		if c := cmp.Compare(unicode.ToLower(ra), unicode.ToLower(rb)); c != 0 {
			return c
		}
		a, b = a[sa:], b[sb:]
	}
	return cmp.Compare(len(a), len(b))
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// digitsOf is the run of digits s begins with.
func digitsOf(s string) string {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return s[:i]
}
