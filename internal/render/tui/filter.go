package tui

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Filtering a result: `/` on a result with a table that has rows opens a line to
// type in, and the rows are the ones every word typed finds, at every key. A
// word finds a row in any of its cells, in any case, a column hidden to fit or
// turned off included: a person looks for what they know of the row, and which
// columns had room is the window's doing.
//
// **By what the screen may show.** A masked cell is matched as its mask
// (view.Redact) and never as what it holds: matched on the value, the rows that
// stay as a word grows would spell a secret out a letter at a time, on a screen
// whose whole promise is not to.
//
// **A node with the branches it is under.** A tree is filtered as a list is, and a node
// alone would not say where it is, so what is shown is each node found and the way down
// to it (walkedTree.branchesTo).
//
// **The rows returned, and no more.** A list stopped at its limit goes on past
// what is here, and a filter that finds nothing in it has not found that there
// is nothing. The line and the sentence in the place of the rows both say so.
//
// **It stays with the result, as the order and the columns do** (lens), each
// table's under its section, and the cursor stays with its row. The order and
// the filter make one arrangement of a table's rows, which is where each row
// shown came from: everything that reads the row under the cursor reads the
// arranged answer (resultMsg.raw), and nothing counts rows a second way.
//
// **The screen says it is on at every scroll.** Rows that are missing look like
// rows that do not exist. The line has the place of the blank one under the meta
// line, so that opening it, closing it and leaving it on move no row, and the
// pane keeps the two over its top while the answer is scrolled under them
// (heldLines).

// filterBox is that line while it has the keyboard: the section of the table it
// filters, and the text as typed. The lens holds the words of the same text, and
// outlives the box. find says that it searches the page instead (textfind.go).
type filterBox struct {
	open, find    bool
	section, text string
}

// readingAt is where a page is being read: the line the pane is at, the row the cursor is
// on, and whether nobody has moved it there (rests).
type readingAt struct {
	top     int
	resting bool
	cursor  rowHold
}

// arrangement is how the rows of one table are in view, or the nodes of a tree, each by
// its index in the list as returned: sorted is every row, in the order they are read in,
// and shown the ones of them the filter leaves.
type arrangement struct{ sorted, shown []int }

// near is where in shown row is, or the row shown that is nearest it in the
// order, the one after it where two are as near, or -1 where none is shown.
func (a arrangement) near(row int) int {
	place := make([]int, len(a.sorted))
	for i, r := range a.sorted {
		place[r] = i
	}
	if row < 0 || row >= len(place) {
		return min(len(a.shown), 1) - 1
	}
	best, over := -1, 0
	for i, r := range a.shown {
		if off := place[r] - place[row]; best < 0 || abs(off) <= abs(over) {
			best, over = i, off
		}
	}
	return best
}

// hiddenRow is the row the cursor was on when the filter of its table came to
// show none, and at the cursor's index since: a filter cleared or widened from
// there goes back to the row, unless the cursor has been moved in another table.
type hiddenRow struct {
	held    bool
	section string
	row, at int
}

// returnedRow is the index, in the table of section as returned, of the row
// shown at index i.
func (r resultMsg) returnedRow(section string, i int) int {
	if a, ok := r.rows[section]; ok && i >= 0 && i < len(a.shown) {
		return a.shown[i]
	}
	return i
}

// firstInOrder is the first row of the table of section in the order it is read in, by
// its index as returned.
func (r resultMsg) firstInOrder(section string) int {
	if a, ok := r.rows[section]; ok && len(a.sorted) > 0 {
		return a.sorted[0]
	}
	return 0
}

// shownRow is where row of the table of section as returned is shown, or the
// nearest one shown (arrangement.near), -1 where the filter leaves none.
func (r resultMsg) shownRow(section string, row int) int {
	if a, ok := r.rows[section]; ok {
		return a.near(row)
	}
	return row
}

// arranged is r with its tables in the order and under the filters of l, made
// from the answer as returned. An order the answer cannot take, a column it no
// longer has, is dropped; a filter of a section it no longer has is kept for the
// answer that has it again, which a toggle can bring back.
func (r resultMsg) arranged(l lens) resultMsg {
	r.raw, r.rows, r.hidden, r.drawn = r.returned, map[string]arrangement{}, hiddenRow{}, &keptDrawing{}
	r.lens.order, r.lens.filters = tableOrder{}, l.filters
	if v, perm, ok := ordered(r.returned, l.order); ok {
		r.raw, r.lens.order, r.rows[l.order.section] = v, l.order, arrangement{perm, perm}
	}
	for _, p := range walkedLists(r.raw) {
		text := l.filters[p.section]
		if text == "" || p.stops() == 0 {
			continue
		}
		a, sorted := r.rows[p.section]
		if !sorted {
			a.sorted = everyPlace(p.stops())
		}
		left, found := p.filteredBy(text)
		a.shown = make([]int, len(found))
		for i, at := range found {
			a.shown[i] = a.sorted[at]
		}
		r.rows[p.section] = a
		r.raw = withList(r.raw, p.section, left)
	}
	r.view = view.MapStrings(r.raw, textclean.Terminal)
	return r
}

// filteredBy is the list t with what the words of text leave of it, and where each of
// its places was.
func (t rowCursor) filteredBy(text string) (left view.View, found []int) {
	if t.tree != nil {
		tree, found := t.tree.branchesTo(t.tree.matching(text))
		tree.Empty = t.nothingMatches(text)
		return tree, found
	}
	found = matching(t.table, text)
	table := takeRows(t.table, found)
	// The foot of a table counts its rows against its total, and "3 of 425
	// rows" of fifteen that were returned is a search of 425 nobody made. Nor
	// are there more of the rows found, as far as anybody looked.
	table.Total, table.More, table.Empty = 0, false, t.nothingMatches(text)
	return table, found
}

// found is how many of the places of the list t the words of text find.
func (t rowCursor) found(text string) int {
	if t.tree != nil {
		return len(t.tree.matching(text))
	}
	return len(matching(t.table, text))
}

// everyPlace is the index of every place of a list of n, in order.
func everyPlace(n int) []int {
	all := make([]int, n)
	for i := range all {
		all[i] = i
	}
	return all
}

// matching is the rows of t that every word of text finds, by index: what the
// screen says of a cell is what is read, masked where the table masks it and
// cleaned as the render cleans it.
func matching(t view.Table, text string) []int {
	words, found := strings.Fields(strings.ToLower(text)), []int{}
	masked, _ := view.Redact(t).(view.Table)
	for i, row := range masked.Rows {
		cells := make([]string, len(row))
		for j, cell := range row {
			cells[j] = strings.ToLower(textclean.Terminal(cell))
		}
		if !slices.ContainsFunc(words, func(word string) bool {
			return !slices.ContainsFunc(cells, func(cell string) bool { return strings.Contains(cell, word) })
		}) {
			found = append(found, i)
		}
	}
	return found
}

// nothingMatches is what is drawn in the place of t's rows when text finds none
// of them, in the place of the sentence t has for a list with nothing in it.
func (t rowCursor) nothingMatches(text string) string {
	const clears = " — esc clears the filter"
	quoted := `"` + text + `"`
	if t.part() {
		return "none of the " + t.size() + " returned matches " + quoted +
			", and the rest were not searched" + clears
	}
	return "no " + t.line() + " matches " + quoted + clears
}

// part reports whether t is a part of a longer list: a table that goes on past its rows
// (isPart), or a tree that stops short somewhere (walkedTree.stopsShort).
func (t rowCursor) part() bool {
	if t.tree != nil {
		return t.tree.stopsShort()
	}
	return isPart(t.table)
}

// size is how many rows or nodes t has, in words.
func (t rowCursor) size() string { return format.CountOf(t.stops(), t.line()) }

// filteredWith is l with text as the filter of the table of section, none where
// it has no word. A copy, for the reason heldWith makes one.
func (l lens) filteredWith(section, text string) lens {
	l.filters = maps.Clone(l.filters)
	delete(l.filters, section)
	if words := strings.Fields(text); len(words) > 0 {
		if l.filters == nil {
			l.filters = map[string]string{}
		}
		l.filters[section] = strings.Join(words, " ")
	}
	return l
}

// viewedIn is the result in lens l, the cursor on the row it was on, or on the
// nearest one shown where the filter hides it. From the heading of a list that opens
// for it, on the first of its rows; back on it where the list folds again.
//
// Through the arrangement and by the row's place in the table as returned: an
// index into the rows shown is another row after every key typed in the box, and
// the row an action acts on is the one the cursor is on.
func (m Model) viewedIn(l lens) Model {
	cur, on := m.cursorIn(m.result.raw)
	section, row, heading := cur.section, m.result.returnedRow(cur.section, cur.row), cur.heading
	if was := m.result.hidden; was.held && was.at == m.row {
		section, row, on, heading = was.section, was.row, true, false
	}
	m.result = m.result.inLens(l)
	m.attend()
	switch {
	case on && heading:
		m = m.standAt(cur.at, 0)
	case on:
		m = m.standOn(section, row)
	}
	m.renderResult()
	return m
}

// standOn puts the cursor on row of the table of section as returned, or on the
// nearest one shown, or, where the filter of that table shows none, on the first
// row of the next list that has one.
func (m Model) standOn(section string, row int) Model {
	tables := m.result.stopsIn(m.result.raw)
	i := m.result.shownRow(section, row)
	at := flatIndex(tables, section, i)
	if at < 0 {
		return m
	}
	m.row, m.result.hidden = min(at, max(walkedRowCount(tables)-1, 0)), hiddenRow{}
	if i < 0 {
		m.result.hidden = hiddenRow{held: true, section: section, row: row, at: m.row}
	}
	return m
}

// hiddenHold is the hold of the row the cursor was on when a filter hid every
// row of its table, while it is still the row the cursor goes back to, and holds
// nothing otherwise.
func (m Model) hiddenHold() rowHold {
	was := m.result.hidden
	if !was.held || was.at != m.row {
		return rowHold{}
	}
	tables := walkedLists(m.result.returned)
	return holdAt(tables, flatIndex(tables, was.section, was.row))
}

// backOnHidden is the cursor on the row h holds, in an answer that landed in the
// place of the one h is from: the row, or where the filter still shows none, the
// row the cursor goes back to once it does. As it was where the row went.
func (m Model) backOnHidden(h rowHold) Model {
	if !h.held {
		return m
	}
	tables := walkedLists(m.result.returned)
	i, gone := rowNamedIn(tables, h, 0)
	if at := i - flatIndex(tables, h.section, 0); !gone && at >= 0 {
		return m.standOn(h.section, at)
	}
	return m
}

// refiltered is the result under the filters of l. Another set of rows is no
// place for what was said or asked of the row under the cursor before it: the
// notice of a row that left goes, and so does an answer waiting for its key, as
// it does when the cursor moves.
func (m Model) refiltered(l lens) Model {
	if !maps.Equal(l.filters, m.result.lens.filters) {
		m.left = leftNotice{}
		if m.armed != nil {
			m = m.disarm()
		}
	}
	return m.viewedIn(l)
}

// filterList is the list `/` filters, as returned: the one the cursor is in,
// or, where no row is shown for it to be in, the first that has any.
func (m Model) filterList() (rowCursor, bool) {
	if m.result.returned == nil {
		return rowCursor{}, false
	}
	if section, ok := m.listHere(); ok {
		if p, ok := listAt(m.result.returned, section); ok && p.stops() > 0 {
			return p, true
		}
	}
	lists := walkedLists(m.result.returned)
	i := slices.IndexFunc(lists, func(p rowCursor) bool { return p.stops() > 0 })
	if i < 0 {
		return rowCursor{}, false
	}
	return lists[i], true
}

// openFilter gives the keys to the box, on the filter that is on to be corrected
// and not typed again. A record gives them up, and one that is over the list goes
// with them, since the rows are what is being looked at.
func (m Model) openFilter() Model {
	p, ok := m.filterList()
	if !ok {
		return m
	}
	m.inspect.focus = false
	m.filter = filterBox{open: true, section: p.section, text: m.result.lens.filters[p.section]}
	if m.readAt = nil; m.filter.text == "" {
		m.readAt = &readingAt{m.viewport.YOffset(), m.resting, holdAt(m.result.stopsIn(m.result.raw), m.row)}
	}
	m.renderResult()
	return m
}

// closeFilter takes the keys back from the box, and leaves the filter it typed. One left
// with nothing in it to search the page for ends the search.
func (m Model) closeFilter() Model {
	if m.filter.find && m.result.lens.find.query == "" {
		return m.endFind()
	}
	m.filter = filterBox{}
	m.renderResult()
	return m
}

// typeFilter is the box holding text, and the rows it leaves.
func (m Model) typeFilter(text string) Model {
	m.filter.text = text
	return m.refiltered(m.result.lens.filteredWith(m.filter.section, text))
}

// clearFilters takes off every filter of the page.
func (m Model) clearFilters() Model {
	l := m.result.lens
	l.filters = nil
	return m.refiltered(l)
}

// filterKeys is the box's turn at a key, which is all of them: what prints is
// text, and a key the box has no use for does nothing, since the page's own
// meaning of it is what a person typing did not mean.
func (m Model) filterKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	switch msg.String() {
	case "ctrl+c":
		return m.quit()
	case "esc":
		section := m.filter.section
		m.filter = filterBox{}
		return m.refiltered(m.result.lens.filteredWith(section, "")), nil, true
	case "enter":
		return m.closeFilter(), nil, true
	case "up", "ctrl+p":
		return m.stepFiltered(-1), nil, true
	case "down", "ctrl+n":
		return m.stepFiltered(1), nil, true
	case "tab":
		if searchable(m.result.returned) {
			m = m.searchInstead()
		}
		return m, nil, true
	}
	if msg.String() == "backspace" && m.filter.text == "" {
		return m.closeFilter(), nil, true
	}
	if text, typed := retyped(m.filter.text, msg); typed {
		return m.typeFilter(text), nil, true
	}
	return m, nil, true
}

// retyped is text after a key that changes it, a character typed, one taken back, a word
// or all of it, and false for any other key.
func retyped(text string, msg tea.KeyPressMsg) (string, bool) {
	switch msg.String() {
	case "backspace":
		r := []rune(text)
		return string(r[:max(len(r)-1, 0)]), true
	case "alt+backspace", "ctrl+w":
		return trimLastWord(text), true
	case "ctrl+u":
		return "", true
	}
	if msg.Text == "" || strings.ContainsFunc(msg.Text, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return text, false
	}
	return text + msg.Text, true
}

// stepFiltered moves the cursor by a row among those of the table being
// filtered. Not on into the next list, as the arrows go on the page: the box
// would go on filtering a table the cursor had left.
func (m Model) stepFiltered(by int) Model {
	cur, ok := m.cursorIn(m.result.raw)
	if to := cur.row + by; !ok || cur.section != m.filter.section || to < 0 || to >= cur.stops() {
		return m
	}
	m.goTo(m.row + by)
	m.renderResult()
	return m
}

// pasteIntoFilter is a paste while the box is open: text of it, as pastedQuery
// takes one.
func (m Model) pasteIntoFilter(msg tea.PasteMsg) (Model, bool) {
	if !m.filter.open {
		return m, false
	}
	text := m.filter.text + pastedQuery(msg.Content)
	if m.filter.find {
		return m.typeFind(text), true
	}
	return m.typeFilter(text), true
}

// forgetFilterBox closes the box once the page it is on has gone, or the table
// it filters or what it searches has. After every message, and not in each of the ways a
// page is left: the command list opens any screen from the box, and an answer lands under
// it.
func (m Model) forgetFilterBox() Model {
	if !m.filter.open {
		return m
	}
	_, there := listAt(m.result.returned, m.filter.section)
	if m.filter.find {
		there = searchable(m.result.returned)
	}
	if there && m.mode == modeResult {
		return m
	}
	return m.closeFilter()
}

// listFilter is a list of the answer as returned with a filter on it, or the
// box open on it: the text, and how many of its rows are shown.
type listFilter struct {
	rowCursor
	text  string
	shown int
	typed bool
}

// listFilters are the filters of the answer on screen, in page order.
func (m Model) listFilters() []listFilter {
	if !m.filter.open && len(m.result.lens.filters) == 0 {
		return nil
	}
	var out []listFilter
	for _, p := range walkedLists(m.result.returned) {
		f := listFilter{rowCursor: p, text: m.result.lens.filters[p.section], shown: p.stops()}
		if m.filter.open && !m.filter.find && m.filter.section == p.section {
			f.text, f.typed = m.filter.text, true
		}
		if f.text == "" && !f.typed {
			continue
		}
		if a, ok := m.result.rows[p.section]; ok {
			f.shown = len(a.shown)
		}
		out = append(out, f)
	}
	return out
}

// filtered reports whether a filter is on a table of the answer on screen.
func (m Model) filtered() bool {
	return slices.ContainsFunc(m.listFilters(), func(f listFilter) bool { return strings.TrimSpace(f.text) != "" })
}

// count is how many of the rows the filter leaves. Of the rows returned where
// the list goes on past them, which are not all there are.
func (f listFilter) count() string {
	if f.part() {
		return fmt.Sprintf("%d of the %s returned", f.shown, f.size())
	}
	return fmt.Sprintf("%d of %s", f.shown, f.size())
}

// rest is what follows the count where the list goes on past the rows returned.
func (f listFilter) rest() string {
	if !f.part() {
		return ""
	}
	return " · the rest were not searched"
}

// filterLine is the line under the meta line while a filter is on or typed, ""
// otherwise: the box, or how many rows are shown and the words that chose them.
// Always one line, since the lines of the answer are counted from the one after
// it. What a narrow pane gives up is what the filter was said beside: the count
// stays, and so does the end of a text longer than the line, which is the one
// being typed.
func (m Model) filterLine() string {
	filters := m.listFilters()
	if len(filters) == 0 {
		return ""
	}
	width := max(m.viewport.Width()-2, 1)
	named := len(walkedLists(m.result.returned)) > 1
	i := slices.IndexFunc(filters, func(f listFilter) bool { return f.typed })
	if i < 0 {
		return " " + measure.Truncate(filtersKept(filters, named, width), width, "…")
	}
	box, others := filters[i], ""
	if len(filters) > 1 {
		others = " · " + filtersKept(slices.Delete(slices.Clone(filters), i, i+1), named, width)
	}
	return " " + measure.Truncate(box.typing(named, others, width), width, "…")
}

// typing is the box: the key that opened it, the text and the caret after it,
// then the count, and others, the filters of the page's other tables, where there
// is room for them.
func (f listFilter) typing(named bool, others string, width int) string {
	lead := theme.AccentTxt.Render("/") + " "
	if named {
		lead += theme.Subtle.Render(measure.Truncate(oneLine(f.title), max(width/3, 4), "…") + " › ")
	}
	// Room for the text and the caret, the text whole where it is short.
	enough := min(measure.Width(f.text), max(width/3, 8)) + 1
	tail := ""
	for _, tail = range []string{f.count() + f.rest() + others, f.count() + f.rest(), f.count(), fmt.Sprintf("%d/%d", f.shown, f.stops())} {
		if measure.Width(lead)+enough+2+measure.Width(tail) <= width {
			break
		}
	}
	said := theme.Subtle
	if f.shown == 0 {
		said = theme.WarnText
	}
	room := width - measure.Width(lead) - 1 - 2 - measure.Width(tail)
	return lead + endOf(f.text, room) + theme.AccentTxt.Render("▏") + "  " + said.Render(tail)
}

// filtersKept is filters as the page says them with no box open, a table named
// by its title where the page holds several.
func filtersKept(filters []listFilter, named bool, width int) string {
	say := func(quoted func(f listFilter) string, rest bool) string {
		said := make([]string, 0, len(filters))
		for _, f := range filters {
			one := f.count()
			if f.shown == 0 {
				one = theme.WarnText.Render(one)
			}
			if named {
				one = theme.Subtle.Render(oneLine(f.title)+" › ") + one
			}
			one += theme.Subtle.Render(" · ") + quoted(f)
			if rest {
				one += theme.Subtle.Render(f.rest())
			}
			said = append(said, one)
		}
		return strings.Join(said, theme.Subtle.Render(", "))
	}
	whole := func(f listFilter) string { return `"` + f.text + `"` }
	for _, rest := range []bool{true, false} {
		if line := say(whole, rest); measure.Width(line) <= width {
			return line
		}
	}
	if len(filters) > 1 {
		shown, all := 0, 0
		for _, f := range filters {
			shown, all = shown+f.shown, all+f.stops()
		}
		of := format.CountOf(all, "row")
		if slices.ContainsFunc(filters, func(f listFilter) bool { return f.tree != nil }) {
			of = strconv.Itoa(all)
		}
		return fmt.Sprintf("%d of %s · %s", shown, of, format.CountOf(len(filters), "filter"))
	}
	bare := say(func(listFilter) string { return `""` }, false)
	if room := width - measure.Width(bare); room >= 4 {
		return say(func(f listFilter) string { return `"` + endOf(f.text, room) + `"` }, false)
	}
	return filters[0].count()
}

// endOf is text cut from its start to w cells, the cut marked.
func endOf(text string, w int) string {
	if over := measure.Width(text) - w; over > 0 {
		return measure.TruncateLeft(text, over+1, "…")
	}
	return text
}

// heldLines are the lines of the answer the pane keeps over its top while a
// filter is on or typed, or the page is searched: the meta line and the filter's
// under it, and on a pane with no room for both and a row, the filter's. On a pane
// of one line the row has it, and the filter's line only while it is typed in: a key
// acts on the row, and a text is typed where it can be read.
func (m Model) heldLines() []int {
	switch h := m.viewport.Height(); {
	case h >= 5:
		return []int{0, 1}
	case h >= 2 || m.filter.open:
		return []int{1}
	}
	return nil
}

// filterItems is the bar while the box has the keyboard, as filteringItems is the
// catalogue's.
func (m Model) filterItems() []hintItem {
	var keys []hintItem
	if cur, ok := m.cursorIn(m.result.raw); ok && !cur.heading && cur.section == m.filter.section {
		keys = append(keys, leads(hintItem{display: "↑↓", label: cur.line(), rank: rankPrimary, keys: []string{"up", "down"}, group: groupNavigate}))
	}
	keys = append(keys, leads(enterActs("keep")))
	if searchable(m.result.returned) {
		keys = append(keys, leads(item(bindSearchPage)))
	}
	return append(keys, labelled(bindBack, "clear"),
		hintItem{display: "ctrl+c", label: "quit", rank: rankLeave, keys: []string{"ctrl+c"}, group: groupNavigate})
}

// filteredCopy is v, the answer in view, as a copy of it says how much of the
// answer it is: each table filtered with the total it had, or the rows it was
// returned with where it counted none and is whole, so that whatever reads the
// copy can tell its rows are not all of them. A tree has no total and says what it left
// out in its warnings (view.Tree.WithoutCuts), so what the filter hides is said there,
// after the branches that stop short, the ones hidden with them included.
func (m Model) filteredCopy(v view.View) view.View {
	for _, f := range m.listFilters() {
		p, ok := listAt(v, f.section)
		if !ok {
			continue
		}
		if p.tree != nil {
			whole, left := f.tree.WithoutCuts(), p.tree.WithoutCuts()
			left.Warnings = whole.Warnings
			if hidden := countNodes(whole.Roots) - countNodes(left.Roots); hidden > 0 {
				left.Warnings = append(slices.Clone(whole.Warnings), view.Error{
					Code: view.CutCode, Message: format.CountOf(hidden, "node") + " hidden by a filter",
				})
			}
			v = withList(v, f.section, left)
			continue
		}
		p.table.Total, p.table.More = f.table.Total, f.table.More
		if !f.part() {
			p.table.Total = len(f.table.Rows)
		}
		v = withList(v, f.section, p.table)
	}
	return v
}
