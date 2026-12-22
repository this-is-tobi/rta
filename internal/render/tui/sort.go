package tui

import (
	"cmp"
	"encoding/json"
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
// them is read in (S), and the columns asked for and turned off (C,
// columnpick.go). Anything else a reader narrows an answer by belongs here
// beside them, held the same way. The zero lens is the answer as the capability
// returned it.
//
// on and off hold the columns asked for and turned off, by the key of their
// table's section (tablesOf), and not the ones shown: a column the answer grows
// later — a toggle that asks for more, a plugin that adds one — is one nobody
// turned off, and is drawn as the fit draws it. A name the answer no longer has
// is passed over, and let go of the next time that table's columns are chosen.
// Never written to in place: a lens is copied onto the trail, and a map shared
// with it would change the columns of a list somebody left.
type lens struct {
	order tableOrder
	on    map[string][]string
	off   map[string][]string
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
// first table of a key. Keyed as returned, a key with a terminal control in it
// marked no heading; offered the second table of a key, a sort by one of its
// columns sorted the first, or nothing.
func tablesOf(v view.View) []placedTable {
	switch t := v.(type) {
	case view.Table:
		return []placedTable{{table: t}}
	case view.Sections:
		var out []placedTable
		seen := map[string]bool{}
		for _, it := range t.Items {
			tbl, ok := it.View.(view.Table)
			if key := drawnKey(it); ok && !seen[key] {
				seen[key] = true
				out = append(out, placedTable{section: key, title: textclean.Terminal(it.Title), table: tbl})
			}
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
func (m Model) sortOptions() []pickOption {
	options := orderOptions(m.result.raw)
	cur, onRow := m.cursorIn(m.result.raw)
	if !onRow || len(walkedTables(m.result.raw)) < 2 {
		return options
	}
	return slices.DeleteFunc(options, func(o pickOption) bool {
		return o.value != "" && orderOfPick(o.value).section != cur.section
	})
}

// startSortPick opens the sort picker on the order the result is in.
func (m Model) startSortPick() (tea.Model, tea.Cmd) {
	return m.openPick(newPickForm(pickSort, "sort by", m.result.lens.order.pickValue(), m.sortOptions(), m.current, modeResult))
}

// sortResult puts the result's table in order o, the cursor staying on the row
// it was on rather than on whatever row moved under it: the row an action acts
// on is the one the cursor shows.
//
// Mapped through the order only when the cursor is in the list being ordered:
// an order is one table's (tableOrder.section), its perm that table's rows,
// and a cursor in another list of the page has a row the order never moved.
func (m Model) sortResult(o tableOrder) Model {
	cur, _ := m.cursorIn(m.result.view)
	returned := cur.row
	if cur.section == m.result.lens.order.section && returned < len(m.result.perm) {
		returned = m.result.perm[returned]
	}
	m.result = m.result.inOrder(o)
	shown := returned
	if cur.section == m.result.lens.order.section && m.result.perm != nil {
		shown = max(slices.Index(m.result.perm, returned), 0)
	}
	if i := flatIndex(walkedTables(m.result.view), cur.section, shown); i >= 0 {
		m.row = i
	}
	m.renderResult()
	return m
}

// inOrder is r with its table in order o: the rows, and their values with
// them, rearranged from the order the capability returned them in, and the
// screen's copy cleaned again from that. An order the table cannot take — a
// column a re-run no longer returns — leaves it as returned.
func (r resultMsg) inOrder(o tableOrder) resultMsg {
	if r.returned == nil || o == r.lens.order {
		return r
	}
	r.raw, r.lens.order, r.perm, r.drawn = r.returned, tableOrder{}, nil, &drawnMarks{}
	if v, perm, ok := ordered(r.returned, o); ok {
		r.raw, r.lens.order, r.perm = v, o, perm
	}
	r.view = view.MapStrings(r.raw, textclean.Terminal)
	return r
}

// inLens is r as lens l has it: in l's order (inOrder), and drawn with the
// columns l leaves (columnsOf). raw keeps every column: a row's action reads a
// cell by its column's name, and a column nobody looks at is still the row's.
// A failure, which returned nothing, keeps no columns, as it keeps no order
// (inOrder).
func (r resultMsg) inLens(l lens) resultMsg {
	if r.returned == nil {
		return r
	}
	r = r.inOrder(l.order)
	r.lens.on, r.lens.off = l.on, l.off
	r.columns = l.columnsOf(r.raw)
	return r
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
// on one with no row, a refusal among them, whatever had them before it.
func (m Model) asLeft() runRef {
	tables, in := walkedTables(m.result.view), m.inspect
	in.focus = in.focus && walkedRowCount(tables) > 0
	return runRef{lens: m.result.lens, cursor: holdAt(tables, m.row), inspect: in}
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
// The list, because on a page of several the same cell can name a row of two
// of them — a pull request and an issue are both #412; the index in it, for the
// row that took its place when it went, wherever the lists above it moved; the
// lists after it, for where the cursor goes when its own list went; and whether
// the list was the whole result, for an answer of the other shape, which has
// none of the lists the cursor knew.
type rowHold struct {
	held    bool
	whole   bool
	section string
	column  view.Column
	cell    string
	masked  bool // the table masks column: cell finds the row and is never shown
	row     int
	after   []string
}

// holdAt is the hold of the walked row at the cursor's index i, and holds
// nothing where there is no such row.
func holdAt(tables []rowCursor, i int) rowHold {
	offset := 0
	for k, t := range tables {
		if j := i - offset; j >= 0 && j < len(t.table.Rows) {
			h := rowHold{held: true, whole: t.at < 0, section: t.section, row: j}
			h.column, h.cell = rowName(t.table, j)
			h.masked = t.table.IsRedacted(h.column.Name)
			for _, next := range tables[k+1:] {
				h.after = append(h.after, next.section)
			}
			return h
		}
		offset += len(t.table.Rows)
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
		if t.section != h.section {
			offset += len(t.table.Rows)
			continue
		}
		col := -1
		if h.cell != "" {
			col = slices.IndexFunc(t.table.Columns, func(c view.Column) bool { return c.Name == h.column.Name })
		}
		found := -1
		for j, row := range t.table.Rows {
			if col >= 0 && col < len(row) && row[col] == h.cell && (found < 0 || abs(j-h.row) < abs(found-h.row)) {
				found = j
			}
		}
		switch {
		case found >= 0:
			return offset + found, false
		case len(t.table.Rows) == 0:
			return min(offset, last), gone
		}
		return offset + min(h.row, len(t.table.Rows)-1), gone && col >= 0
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
func (m Model) leftSaid(h rowHold) string {
	const rest = " left the list on refresh; this is the row now in its place"
	if h.masked {
		return view.Mask + rest
	}
	room := max(m.width-3-len(rest), 12)
	return cli.Shorten(h.cell, room, cli.ShapeOf(h.column, h.cell), false) + rest
}

func abs(n int) int { return max(n, -n) }

// ordered is v with the table o names (tablesOf) sorted by o, and where each
// of that table's rows now shown came from.
func ordered(v view.View, o tableOrder) (view.View, []int, bool) {
	switch t := v.(type) {
	case view.Table:
		if col := orderColumn(t, o.column); o.section == "" && col >= 0 {
			sorted, perm := sortTable(t, col, o.desc)
			return sorted, perm, true
		}
	case view.Sections:
		for i, it := range t.Items {
			tbl, ok := it.View.(view.Table)
			if !ok || drawnKey(it) != o.section {
				continue
			}
			col := orderColumn(tbl, o.column)
			if col < 0 {
				return v, nil, false
			}
			sorted, perm := sortTable(tbl, col, o.desc)
			page := t
			page.Items = slices.Clone(t.Items)
			page.Items[i].View = sorted
			return page, perm, true
		}
	}
	return v, nil, false
}

// sortTable is t with its rows in order by column col, its values moved with
// them, and perm[i] the row that is now row i. Stable, so rows that tie keep
// the order they came in.
func sortTable(t view.Table, col int, desc bool) (view.Table, []int) {
	keys := make([]sortKey, len(t.Rows))
	for i := range t.Rows {
		keys[i] = keyOf(t, i, col)
	}
	perm := make([]int, len(t.Rows))
	for i := range perm {
		perm[i] = i
	}
	slices.SortStableFunc(perm, func(a, b int) int { return keys[a].compare(keys[b], desc) })
	out := t
	out.Rows = make([][]string, len(perm))
	if t.Values != nil {
		out.Values = make([][]string, len(perm))
	}
	for i, p := range perm {
		out.Rows[i] = t.Rows[p]
		if p < len(t.Values) {
			out.Values[i] = t.Values[p]
		}
	}
	return out, perm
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
	k := sortKey{text: text, missing: text == "" || text == "-" || text == "—"}
	switch t.Columns[col].Kind {
	case view.KindNumber, view.KindBytes, view.KindPercent, view.KindUsage, view.KindDuration:
		n, err := strconv.ParseFloat(t.Value(i, col), 64)
		k.by, k.number, k.missing = byNumber, n, err != nil
	case view.KindTimestamp:
		at, ok := view.TimeOf(t.Value(i, col))
		k.by, k.at, k.missing = byTime, at, !ok
	case view.KindStatus:
		grade := theme.ClassifyStatus(text)
		// What is over and done with (done, closed, disabled) is what neither
		// order is for: last either way, beside what has nothing to sort by.
		// Ranked above good, "best first" opened on the done to-dos.
		k.by, k.rank, k.missing = byGrade, gradeRank(grade), k.missing || grade == theme.StatusMuted
	}
	return k
}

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
