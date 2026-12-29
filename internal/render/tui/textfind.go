package tui

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Searching a page: `/` on an answer with no list to filter, a text, fields, or a page of
// them, opens the line a filter is typed in on a table (filter.go), enter goes to the first
// match, and n and N to the next one and the one before, round past either end. Such a page
// has no rows to leave out, and what is around the line somebody looks for is why they read
// it here, so nothing of it is hidden: the matches are marked where they are and the pane
// is taken from one to the next.
//
// **On a page with a list too, `/` filters it, and tab makes the same line a search of the
// whole page**, and back, with what is typed kept (searchInstead, filterInstead). One key
// opens the line whatever the page holds, and whoever typed a word into the wrong one of
// the two has it said on the bar what to press. Only where the page has more to search than
// the rows of its one list (searchable): a tab that finds in a table what its filter does
// is a second way to say one thing.
//
// **A step to a match in a row puts the cursor on that row**, as a click there does, so that
// the keys of a row act on the one that was found. A match anywhere else moves the pane and
// leaves the cursor, and a key pressed then acts on no row that is not on the screen
// (rowInSight).
//
// **What is searched is what is drawn**, the lines the pane has, without the codes that
// colour them: a word that a document's colours part in two is one word to whoever reads
// it, and so is a phrase the end of the pane came in the middle of (runsOn). So a masked
// value is searched as its mask, and nothing here is ever handed what is behind one: a
// count that went up as a secret is typed would spell it.
//
// **A fold hides nothing from it.** The rows a folded section keeps off the page are
// searched with the ones on it, in their place under its heading, and a step to one opens
// the section, as a filter opens the one its list is in. It folds again when the search
// ends. Nothing opens as a query is typed: the page would move under somebody reading it.
//
// **The answer is drawn once and read once.** What a search looks in is kept beside the
// drawing (keptDrawing), and what it finds with it. So a key typed looks for the text and
// a step only goes somewhere, and neither gives the pane its lines again: its own line and
// the marks are put over the lines on the screen as those are drawn (paneView). A log of
// ten thousand lines is otherwise measured at every key.
//
// **It is the reader's, and stays with the page** as a filter does (lens), through a run of
// it again and the way back to it.

// textFind is the search of the text on screen: what is looked for, "" for nothing, and the
// match the pane was last taken to, counted from one and 0 before there is any. round is
// which end the step to it went past: 1 the last match, -1 the first.
type textFind struct {
	query     string
	at, round int
}

// foundStyle is how a match is drawn, and the one the search is at the other way round, so
// that it is told from the others on a terminal with no colour.
func foundStyle(at bool) lipgloss.Style { return markStyle().Reverse(at) }

// textFinds is a drawn text as a search reads it, and what the last one found. filterable
// says how many rows a filter finds where the search has found nothing, "" for none: it reads
// the whole of a value the drawing cut, and the columns there was no room for.
type textFinds struct {
	// exact is the rows as they are and small the same in small letters, each made when
	// the first search that wants it is.
	exact, small *readRows
	query        string
	in           *readRows
	matches      []matchSpan
	filterable   string
}

// matchSpan is where one match is in the rows it was found in (readRows.said), in bytes.
type matchSpan struct{ from, to int }

// readRow is where a row of the drawing is in what is read: from up to to, without the
// indent it is drawn with where it goes on with the row before. line is the line of the
// drawing it is. A row that a fold hides is on none and has that of the heading it is
// under, and behind is the place of its section, counted from 1.
type readRow struct{ from, to, indent, line, behind int }

// readRows is every row of a drawing in one text, without its colours, and what parts a row
// from the next: a line break, or what runsOn says.
type readRows struct {
	said string
	rows []readRow
}

// partedBy says which of n lines begin something of their own, by the marks of what is
// drawn on them. A row of a grid ends where the pane does as often as not, whatever is under
// it, and by the room there was (runsOn) it would go on in the next one.
func partedBy(marks []cli.Mark, n int) []bool {
	parted := make([]bool, n+1)
	for _, mark := range marks {
		parted[min(mark.Line, n)], parted[min(mark.Line+mark.Lines, n)] = true, true
	}
	return parted
}

// read makes the drawing, which is of raw, what a search looks in: its lines, and under the
// heading of each folded section the ones the fold hides.
func (d *keptDrawing) read(raw view.View, small bool) *readRows {
	in := pageReader{width: d.under.opts.Width, small: small}
	own, behind := partedBy(d.drawing.Marks, len(d.lines)), d.behindFolds(raw)
	for i, line := range d.lines {
		in.add(line, own[i], readRow{line: i})
		for j, hidden := range behind[i].lines {
			in.add(hidden, behind[i].own[j], readRow{line: i, behind: behind[i].place + 1})
		}
	}
	return &readRows{said: in.said.String(), rows: in.rows}
}

// pageReader reads the lines of a drawing width cells wide, in small letters or as they are.
type pageReader struct {
	width  int
	small  bool
	said   strings.Builder
	rows   []readRow
	before string
}

// add reads line, which is where at says. own says it begins something of its own.
func (p *pageReader) add(line string, own bool, at readRow) {
	row := ansi.Strip(line)
	if p.small {
		row = strings.ToLower(row)
	}
	if len(p.rows) > 0 {
		parted, on := "\n", false
		if !own {
			parted, on = runsOn(p.before, row, p.width)
		}
		if on {
			at.indent = len(row) - len(strings.TrimLeft(row, " "))
		}
		p.said.WriteString(parted)
	}
	at.from = p.said.Len()
	p.said.WriteString(row[at.indent:])
	at.to, p.before = p.said.Len(), row
	p.rows = append(p.rows, at)
}

// foldedPart is what a fold hides of the section at place: the lines it is drawn on under
// its heading, and which of them begin something of their own.
type foldedPart struct {
	place int
	lines []string
	own   []bool
}

// behindFolds is what the folds of the drawing hide of raw, each by the line its heading is
// on, drawn as it is once it is open. Drawn when a search first asks, and once: most pages
// are never searched, and most of those have no fold.
func (d *keptDrawing) behindFolds(raw view.View) map[int]foldedPart {
	page, is := raw.(view.Sections)
	folds := d.under.opts.Folds
	if d.behind != nil || !is || folds == nil || len(*folds) == 0 {
		return d.behind
	}
	page.Items, page.Warnings = slices.Clone(page.Items), nil
	for i := range page.Items {
		if _, folded := (*folds)[i]; !folded {
			page.Items[i].View = nil
		}
	}
	opts := d.under.opts
	opts.Folds = &cli.Folds{}
	drawing, _ := cli.Draw(page, opts)
	d.count(drawing)
	lines := strings.Split(drawing.Text, "\n")
	own := partedBy(drawing.Marks, len(lines))
	d.behind = map[int]foldedPart{}
	for place := range *folds {
		here, _ := headingMark(d.drawing.Marks, place)
		from, found := headingMark(drawing.Marks, place)
		to := len(lines)
		if next, more := headingMark(drawing.Marks, place+1); more {
			to = next.Line - 1 // the blank line that parts the two
		}
		if found && from.Line+1 < to {
			d.behind[here.Line] = foldedPart{place: place, lines: lines[from.Line+1 : to], own: own[from.Line+1 : to]}
		}
	}
	return d.behind
}

// runsOn is what is between row and next, the row drawn under it, and whether they are one
// line of the text, that the width broke there: the space the line was broken at, nothing
// where the break is in a word longer than the pane is wide, and otherwise a line break,
// which no query holds.
//
// Told by the room there was. A line is broken only where its next word did not fit, so a
// row with room left for the first word of the next one ended there by itself.
func runsOn(row, next string, width int) (parted string, on bool) {
	words := strings.TrimLeft(next, " ")
	first, _, _ := strings.Cut(words, " ")
	if first == "" || strings.TrimSpace(row) == "" {
		return "\n", false
	}
	last := row[strings.LastIndexByte(row, ' ')+1:]
	switch cells := measure.Width(first); {
	case measure.Width(last)+cells >= width:
		return "", true
	case measure.Width(row)+1+len(next)-len(words)+cells > width:
		return " ", true
	}
	return "\n", false
}

// all is every match of query, in order and none over another.
//
// A space of the query is as many as are drawn there. What is between a field's name and
// its value, or between two columns, is the drawing's and not the answer's, and `no match`
// for the words a person has under their eyes would be believed.
func (r *readRows) all(query string) []matchSpan {
	first, rest := query, ""
	if i := strings.IndexByte(query, ' '); i >= 0 {
		first, rest = query[:i+1], query[i+1:]
	}
	var out []matchSpan
	for at := 0; ; {
		i := strings.Index(r.said[at:], first)
		if i < 0 {
			return out
		}
		from := at + i
		to, found := r.goesOn(from+len(first), rest)
		if !found {
			at = from + 1
			continue
		}
		out, at = append(out, matchSpan{from, to}), to
	}
}

// goesOn is where rest ends in what is said from at on, which a space of the query is
// before, and false where it is not there.
func (r *readRows) goesOn(at int, rest string) (int, bool) {
	for rest != "" {
		word, after, more := strings.Cut(rest, " ")
		if word != "" {
			at += len(r.said[at:]) - len(strings.TrimLeft(r.said[at:], " "))
		}
		if more {
			word += " "
		}
		if !strings.HasPrefix(r.said[at:], word) {
			return at, false
		}
		at, rest = at+len(word), after
	}
	return at, true
}

// rowsOf is the rows m is on, the first and the last.
func (r *readRows) rowsOf(m matchSpan) (first, last readRow) {
	holding := func(at int) readRow {
		return r.rows[sort.Search(len(r.rows), func(i int) bool { return r.rows[i].to > at })]
	}
	return holding(m.from), holding(m.to - 1)
}

// rowOn is the row on a line of the drawing, and false for a line it does not have.
func (r *readRows) rowOn(line int) (readRow, bool) {
	i := sort.Search(len(r.rows), func(i int) bool { return r.rows[i].line >= line })
	if i == len(r.rows) || r.rows[i].line != line {
		return readRow{}, false
	}
	return r.rows[i], true
}

// find is what query finds in the drawing, which is of raw: in any case, and in its own
// where it has a capital, which nobody types who does not mean it.
func (d *keptDrawing) find(raw view.View, query string) *textFinds {
	if d.finds == nil {
		d.finds = &textFinds{}
	}
	f := d.finds
	if f.in != nil && f.query == query {
		return f
	}
	kept, small := &f.small, true
	if strings.ContainsFunc(query, unicode.IsUpper) {
		kept, small = &f.exact, false
	}
	if *kept == nil {
		*kept = d.read(raw, small)
	}
	f.query, f.in, f.matches, f.filterable = query, *kept, (*kept).all(query), ""
	if len(f.matches) == 0 {
		f.filterable = filterFinds(raw, query)
	}
	return f
}

// filterFinds is how many rows of the lists of v a filter finds query in, or nodes where
// they are all trees, and "" where it finds none.
func filterFinds(v view.View, query string) string {
	n, trees := 0, true
	for _, list := range walkedLists(v) {
		n, trees = n+list.found(query), trees && list.tree != nil
	}
	if n == 0 {
		return ""
	}
	return format.CountOf(n, lineWord(trees))
}

// marked is line, which is the drawing's at index on, with the matches on it drawn as ones,
// and the match at index at as the one the search is at. in is how many cells further in
// than the drawing has it the line is drawn.
func (f *textFinds) marked(line string, on, at, in int) string {
	r, found := f.in.rowOn(on)
	if !found {
		return line
	}
	text := f.in.said[r.from:r.to]
	var ranges []lipgloss.Range
	done := 0
	for i := sort.Search(len(f.matches), func(i int) bool { return f.matches[i].to > r.from }); i < len(f.matches) && f.matches[i].from < r.to; i++ {
		start, end := wholeCharacters(text, max(f.matches[i].from-r.from, 0), min(f.matches[i].to, r.to)-r.from)
		if start = max(start, done); start >= end {
			continue
		}
		ranges = append(ranges, lipgloss.NewRange(
			in+r.indent+measure.Width(text[:start]), in+r.indent+measure.Width(text[:end]), foundStyle(i == at)))
		done = end
	}
	return lipgloss.StyleRanges(line, ranges...)
}

// searchable reports whether v is a page to search: one with something to read on it that is
// not the rows of its one list, which are what a filter is for, and no picture.
func searchable(v view.View) bool {
	page, is := v.(view.Sections)
	if !is {
		switch v.(type) {
		case nil, view.Table, view.Tree, view.Image:
			return false
		}
		return holdsAnything(v)
	}
	lists := 0
	for _, it := range page.Items {
		switch t := it.View.(type) {
		case view.Table:
			if len(t.Rows) > 0 {
				lists++
				continue
			}
		case view.Tree:
			if len(t.Roots) > 0 {
				lists++
				continue
			}
		}
		if holdsAnything(it.View) {
			return true
		}
	}
	return lists > 1
}

// finding reports whether the page on screen is being searched, or a search typed.
//
// By the answer as returned: a filter that leaves no row of one of a page's lists takes
// nothing from what there is to search.
func (m Model) finding() bool {
	return (m.filter.open && m.filter.find || m.result.lens.find.query != "") && searchable(m.result.returned)
}

// finds is what the search of the page on screen found, and nil where there is none.
func (m Model) finds() *textFinds {
	if query := m.result.lens.find.query; query != "" && m.finding() && m.result.drawn != nil {
		return m.result.drawn.find(m.result.raw, query)
	}
	return nil
}

// foundAt is the match the search is at, by index, and how many there are. The one before
// may have been past the last there is now, where the text was read again.
func (m Model) foundAt() (at, of int) {
	if f := m.finds(); f != nil {
		of = len(f.matches)
	}
	return min(m.result.lens.find.at, of) - 1, of
}

// openFind gives the keys to the line a search is typed in, on the one that is on to be
// corrected. A record gives them up, as it does to a filter (openFilter).
func (m Model) openFind() Model {
	m.inspect.focus = false
	m.filter = filterBox{open: true, find: true, text: m.result.lens.find.query}
	m.renderResult()
	return m
}

// searchInstead is the page searched for what was typed to filter a list, which has all its
// rows again, and is being read where it was when the line was opened: the filter had taken
// the pane and the cursor to a row that the word was not meant for.
func (m Model) searchInstead() Model {
	was := m.filter
	m.filter = filterBox{open: true, find: true}
	m = m.typeFind(was.text)
	m = m.refiltered(m.result.lens.filteredWith(was.section, ""))
	if at := m.readAt; at != nil {
		m.row, _ = rowNamedIn(m.result.stopsIn(m.result.raw), at.cursor, m.row)
		m.resting, m.adrift = at.resting, true
		m.renderResult()
		m.viewport.SetYOffset(at.top)
		m.adrift = m.strayed()
	}
	return m
}

// filterInstead is the list `/` filters, filtered by what was typed to search the page.
func (m Model) filterInstead() Model {
	text := m.filter.text
	return m.endFind().openFilter().typeFilter(text)
}

// typeFind is the line holding text. The page stays where it is until a match is gone to.
func (m Model) typeFind(text string) Model {
	m.filter.text = text
	m.result.lens.find = textFind{}
	if strings.TrimSpace(text) != "" {
		m.result.lens.find.query = text
	}
	return m
}

// endFind takes the search off the page, and leaves the page where it is: at the heading of
// what it folds again (foldedNow), where that is what was being read.
func (m Model) endFind() Model {
	l := m.result.lens
	l.find, l.opened = textFind{}, nil
	m.filter, m.result.lens.find = filterBox{}, textFind{}
	if len(m.result.lens.opened) == 0 {
		m.renderResult()
		return m
	}
	place, under := m.sectionOn(m.viewport.YOffset())
	m = m.unfoldedAs(l)
	if first, _, found := m.sectionLines(place); found && place >= 0 {
		if m.result.folded(place) {
			under = 0
		}
		m.viewport.SetYOffset(first + under)
		m.adrift = m.strayed()
	}
	return m
}

// unfoldedAs is the page with its sections as l has them, for a search that opens one or is
// done with the ones it opened, and the pane where it was: only the search says where the
// pane goes.
func (m Model) unfoldedAs(l lens) Model {
	resting, top := m.resting, m.viewport.YOffset()
	m.result.drawn = &keptDrawing{}
	m = m.viewedIn(l)
	m.resting = resting
	m.viewport.SetYOffset(top)
	m.adrift = m.strayed()
	return m
}

// sectionOn is the place of the section that line of the answer is in, -1 above them all,
// and how far under its heading that is.
func (m Model) sectionOn(line int) (place, under int) {
	place, under = -1, line
	for _, mark := range m.result.drawn.marksFor(m.result.raw, m.resultOptions()) {
		if mark.Row != cli.TitleRow {
			continue
		}
		if mark.Line+metaLines > line {
			break
		}
		place, under = place+1, line-mark.Line-metaLines
	}
	return place, under
}

// findKeys is the line's turn at a key, which is all of them, as a filter's (filterKeys).
func (m Model) findKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	switch msg.String() {
	case "ctrl+c":
		return m.quit()
	case "esc":
		return m.endFind(), nil, true
	case "enter":
		if at, _ := m.foundAt(); at < 0 {
			m = m.stepFound(1)
		}
		return m.closeFilter(), nil, true
	case "up", "ctrl+p":
		return m.stepFound(-1), nil, true
	case "down", "ctrl+n":
		return m.stepFound(1), nil, true
	case "tab":
		if _, ok := m.filterList(); ok {
			m = m.filterInstead()
		}
		return m, nil, true
	}
	if msg.String() == "backspace" && m.filter.text == "" {
		return m.closeFilter(), nil, true
	}
	if text, typed := retyped(m.filter.text, msg); typed {
		return m.typeFind(text), nil, true
	}
	return m, nil, true
}

// stepFound takes the pane to the match after the one the search is at, or for a by of -1
// to the one before, and round to the other end past the last of them and the first.
//
// From the match only while it is on the pane. Turned past it, the reader is somewhere
// else, and it is the first match from there on that comes after what they read.
//
// A record with the keys gives them back, and one over the page goes with them: what is
// stepped through is the page.
func (m Model) stepFound(by int) Model {
	f := m.finds()
	if f == nil || len(f.matches) == 0 {
		return m
	}
	if m.inspect.focus {
		m.inspect.focus = false
		m.renderResult()
		f = m.finds()
	}
	at, of := m.foundAt()
	top := m.viewport.YOffset()
	over, below := top+len(m.pinnedAt(top)), top+m.viewport.Height()
	switch {
	case at >= 0 && m.foundInSight(f, at):
		at += by
	case by > 0:
		at = sort.Search(of, func(i int) bool {
			first, _ := f.in.rowsOf(f.matches[i])
			return first.line+metaLines >= over
		})
	default:
		at = sort.Search(of, func(i int) bool {
			_, last := f.in.rowsOf(f.matches[i])
			return last.line+metaLines >= below
		}) - 1
	}
	round := 0
	switch {
	case at >= of:
		at, round = 0, 1
	case at < 0:
		at, round = of-1, -1
	}
	if row, _ := f.in.rowsOf(f.matches[at]); row.behind > 0 {
		if m, at = m.openedOver(at, row.behind-1); at < 0 {
			return m
		}
	}
	m.result.lens.find.at, m.result.lens.find.round = at+1, round
	f = m.finds()
	first, _ := f.in.rowsOf(f.matches[at])
	if row, on := m.rowMarked(m.markOn(first.line + metaLines)); on && !m.standsOn(row) {
		m = m.pointTo(row)
	}
	m.showFound(f, at)
	return m
}

// openedOver is the page with the section at place open, whose fold hides the match at index
// at, and where that match is among the ones of the page as it is then.
//
// By which of the section's it is, and not by its index: the words a heading says of what
// is folded under it are a match too, as long as they are on the page.
func (m Model) openedOver(at, place int) (Model, int) {
	f := m.finds()
	nth := at - slices.IndexFunc(f.matches, func(found matchSpan) bool {
		row, _ := f.in.rowsOf(found)
		return row.behind == place+1
	})
	page, _ := foldable(m.result.returned)
	l := m.result.lens
	l.opened = maps.Clone(l.opened)
	if l.opened == nil {
		l.opened = map[sectionSpot]bool{}
	}
	l.opened[sectionSpots(page)[place]] = true
	m = m.unfoldedAs(l)
	f = m.finds()
	heading, _, _ := m.sectionLines(place)
	under := sort.Search(len(f.matches), func(i int) bool {
		row, _ := f.in.rowsOf(f.matches[i])
		return row.line+metaLines > heading
	})
	return m, min(under+nth, len(f.matches)-1)
}

// foundInSight says whether the match at index at is on the pane, the whole of it, under
// what the pane keeps over its top or in that: the names of the columns of a long list are
// on the screen while its rows are.
func (m Model) foundInSight(f *textFinds, at int) bool {
	first, last := f.in.rowsOf(f.matches[at])
	top := m.viewport.YOffset()
	if first.behind > 0 {
		return false
	}
	over := m.pinnedAt(top)
	return first.line+metaLines >= top+len(over) && last.line+metaLines < top+m.viewport.Height() ||
		slices.Contains(over, first.line+metaLines) && slices.Contains(over, last.line+metaLines)
}

// showFound scrolls the pane for the match at index at to be on it, with a third of the
// pane above it, since what led to a line of a log is what it is read with. Not where it is
// on the pane already: the eye finds the mark that moved, and loses its place on a page
// that did.
//
// A page with a place for the cursor is turned away from it, as its pager turns it, and is
// not brought back to it when it is drawn again (rests).
func (m *Model) showFound(f *textFinds, at int) {
	if !m.foundInSight(f, at) {
		first, _ := f.in.rowsOf(f.matches[at])
		line := first.line + metaLines
		m.viewport.SetYOffset(min(line-m.viewport.Height()/3, m.showing(line)))
	}
	m.adrift = m.strayed()
}

// findLine is the line under the meta line while a page is searched: the box, or where in
// what was found the page is. One line always, and in the place of the filter's, so that
// opening it, closing it and leaving it on move no line of the text.
//
// The count first and what was looked for last, which is what a narrow pane cuts. A page
// with a list says that it is the whole of it that is searched, since the same line is the
// list's filter a key away, and that a filter is on, which has the line otherwise: the rows
// it leaves out look like rows there are not.
func (m Model) findLine() string {
	width := max(m.viewport.Width()-2, 1)
	said, count := m.foundSaid()
	beside := m.roundSaid()
	if on := len(m.listFilters()); on > 0 {
		beside += " · " + format.CountOf(on, "filter") + " on"
	}
	if !m.filter.open {
		line := said.Render(count) + theme.Subtle.Render(beside+" · ")
		return " " + measure.Truncate(line+`"`+endOf(m.result.lens.find.query, width-measure.Width(line)-2)+`"`, width, "…")
	}
	lead := theme.AccentTxt.Render("/") + " "
	if _, ok := m.filterList(); ok {
		lead += theme.Subtle.Render("whole page › ")
	}
	tail := said.Render(count) + theme.Subtle.Render(beside)
	if m.result.lens.find.query == "" {
		tail = ""
	}
	room := width - measure.Width(lead) - 1 - 2 - measure.Width(tail)
	return " " + measure.Truncate(lead+endOf(m.filter.text, room)+theme.AccentTxt.Render("▏")+"  "+tail, width, "…")
}

// foundSaid is how many matches there are, or which of them the page is at, in the style it
// is said in. Where there is none and a filter finds rows it says so: `no match` for a name
// that is there with its end cut to the column is believed.
func (m Model) foundSaid() (lipgloss.Style, string) {
	at, of := m.foundAt()
	switch {
	case of == 0:
		if f := m.finds(); f != nil && f.filterable != "" {
			return theme.WarnText, "no match · a filter finds " + f.filterable
		}
		return theme.WarnText, "no match"
	case at >= 0:
		return lipgloss.NewStyle(), fmt.Sprintf("%d of %d", at+1, of)
	case of == 1:
		return lipgloss.NewStyle(), "1 match"
	}
	return lipgloss.NewStyle(), fmt.Sprintf("%d matches", of)
}

// roundSaid says that the last step went round, past the end it came to: the count alone
// has gone from the last to the first, which a page that jumped the other way does not
// explain.
func (m Model) roundSaid() string {
	switch m.result.lens.find.round {
	case 1:
		return " · from the top again"
	case -1:
		return " · from the bottom again"
	}
	return ""
}

// findOver is the pane's drawn lines, the first of them the answer's line top, with the
// search over them: its own line where the pane shows it, and the matches marked. held is
// the lines of the answer the pane keeps over its top (pinnedAt).
func (m Model) findOver(drawn []string, top int, held []int) []string {
	if !m.finding() {
		return drawn
	}
	f, steered := m.finds(), m.steeredLine()
	at, _ := m.foundAt()
	for i, line := range drawn {
		is := top + i
		if i < len(held) {
			is = held[i]
		}
		switch {
		case is == metaLines-1:
			one := m.viewport
			one.SetHeight(1)
			one.SetContentLines([]string{m.findLine()})
			drawn[i] = one.View()
		case is >= metaLines && f != nil:
			in := 0
			if is-metaLines == steered {
				in = steeredSign
			}
			drawn[i] = f.marked(line, is-metaLines, at, in)
		}
	}
	return drawn
}

// steeredSign is the cells of the sign an open section's heading has before its title while
// the cursor is on it (cli.RowMark.Item).
const steeredSign = 2

// steeredLine is the line of the drawing that heading is on, and -1 where the cursor is on
// none: the one line whose words are drawn further in for the cursor being there, where any
// other has the cells its mark is drawn in.
func (m Model) steeredLine() int {
	cur, on := m.onHeading()
	if !on || m.result.folded(cur.at) {
		return -1
	}
	mark, found := headingMark(m.result.drawn.marksFor(m.result.raw, m.resultOptions()), cur.at)
	if !found {
		return -1
	}
	return mark.Line
}

// findItems is the bar while a search is typed.
func (m Model) findItems() []hintItem {
	var keys []hintItem
	at, of := m.foundAt()
	if of > 0 {
		keys = append(keys, leads(hintItem{display: "↑↓", label: "match", rank: rankPrimary, keys: []string{"up", "down"}, group: groupNavigate}))
	}
	enter := "go to it"
	if at >= 0 || of == 0 {
		enter = "keep"
	}
	keys = append(keys, leads(enterActs(enter)))
	if list, ok := m.filterList(); ok {
		keys = append(keys, leads(labelled(bindSearchPage, "filter "+list.line()+"s")))
	}
	return append(keys, labelled(bindBack, "end search"),
		hintItem{display: "ctrl+c", label: "quit", rank: rankLeave, keys: []string{"ctrl+c"}, group: groupNavigate})
}

// matchHint is the entry for a step from match to match, while there is one to go to, on
// the keys that nothing else on the page answers to. tab and shift+tab are such on a screen
// with one answer, since no action may bind them. Where there are two they go from one to the
// other, and the step has its letters or no key: ↑↓ in the line of the search are left.
func (m Model) matchHint(others []hintItem) (hintItem, bool) {
	if _, of := m.foundAt(); of == 0 {
		return hintItem{}, false
	}
	hint := leads(without(item(bindMatch), m.keysTaken(others)))
	switch {
	case !slices.Contains(hint.keys, "tab"):
		return hint, len(hint.keys) == 2
	case len(hint.keys) < len(bindMatch.keys):
		hint.display = "tab"
	}
	return hint, true
}
