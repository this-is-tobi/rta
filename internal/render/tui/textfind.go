package tui

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
)

// Searching a text: `/` on an answer that is one opens the line a filter is typed in on a
// table (filter.go), enter goes to the first match, and n and N to the next one and the one
// before, round past either end. A text has no rows to leave out, and what is around the
// line somebody looks for is why they read it here, so nothing of it is hidden: the matches
// are marked where they are and the pane is taken from one to the next.
//
// **What is searched is what is drawn**, the lines the pane has, without the codes that
// colour them: a word that a document's colours part in two is one word to whoever reads
// it, and so is a phrase the end of the pane came in the middle of (runsOn).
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

// textFinds is a drawn text as a search reads it, and what the last one found.
type textFinds struct {
	// exact is the rows as they are and folded the same in small letters, each made when
	// the first search that wants it is.
	exact, folded *readRows
	query         string
	in            *readRows
	matches       []matchSpan
}

// matchSpan is where one match is in the rows it was found in (readRows.said), in bytes.
type matchSpan struct{ from, to int }

// readRow is where a row of the drawing is in what is read: from up to to, without the
// indent it is drawn with where it goes on with the row before.
type readRow struct{ from, to, indent int }

// readRows is every row of a drawing in one text, without its colours, and what parts a row
// from the next: a line break, or what runsOn says.
type readRows struct {
	said string
	rows []readRow
}

// readLines makes lines, drawn width cells wide, what a search looks in.
func readLines(lines []string, width int, small bool) *readRows {
	r := &readRows{rows: make([]readRow, 0, len(lines))}
	var said strings.Builder
	before := ""
	for i, line := range lines {
		row, indent := ansi.Strip(line), 0
		if small {
			row = strings.ToLower(row)
		}
		if i > 0 {
			parted, on := runsOn(before, row, width)
			if on {
				indent = len(row) - len(strings.TrimLeft(row, " "))
			}
			said.WriteString(parted)
		}
		from := said.Len()
		said.WriteString(row[indent:])
		r.rows = append(r.rows, readRow{from: from, to: said.Len(), indent: indent})
		before = row
	}
	r.said = said.String()
	return r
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
	switch cells := ansi.StringWidth(first); {
	case ansi.StringWidth(last)+cells >= width:
		return "", true
	case ansi.StringWidth(row)+1+len(next)-len(words)+cells > width:
		return " ", true
	}
	return "\n", false
}

// all is every match of query, in order and none over another.
func (r *readRows) all(query string) []matchSpan {
	var out []matchSpan
	for at := 0; ; {
		i := strings.Index(r.said[at:], query)
		if i < 0 {
			return out
		}
		out = append(out, matchSpan{at + i, at + i + len(query)})
		at += i + len(query)
	}
}

// rowsOf is the rows m is on, the first and the last.
func (r *readRows) rowsOf(m matchSpan) (first, last int) {
	holding := func(at int) int { return sort.Search(len(r.rows), func(i int) bool { return r.rows[i].to > at }) }
	return holding(m.from), holding(m.to - 1)
}

// find is what query finds in the drawing: in any case, and in its own where it has a
// capital, which nobody types who does not mean it.
func (d *keptDrawing) find(query string) *textFinds {
	if d.finds == nil {
		d.finds = &textFinds{}
	}
	f := d.finds
	if f.in != nil && f.query == query {
		return f
	}
	kept, small := &f.folded, true
	if strings.ContainsFunc(query, unicode.IsUpper) {
		kept, small = &f.exact, false
	}
	if *kept == nil {
		*kept = readLines(d.lines, d.under.opts.Width, small)
	}
	f.query, f.in, f.matches = query, *kept, (*kept).all(query)
	return f
}

// marked is line, which is the row at index row of the drawing, with the matches on it
// drawn as ones, and the match at index at as the one the search is at.
func (f *textFinds) marked(line string, row, at int) string {
	if row < 0 || row >= len(f.in.rows) {
		return line
	}
	r := f.in.rows[row]
	text := f.in.said[r.from:r.to]
	var ranges []lipgloss.Range
	done := 0
	for i := sort.Search(len(f.matches), func(i int) bool { return f.matches[i].to > r.from }); i < len(f.matches) && f.matches[i].from < r.to; i++ {
		start, end := wholeCharacters(text, max(f.matches[i].from-r.from, 0), min(f.matches[i].to, r.to)-r.from)
		if start = max(start, done); start >= end {
			continue
		}
		ranges = append(ranges, lipgloss.NewRange(
			r.indent+ansi.StringWidth(text[:start]), r.indent+ansi.StringWidth(text[:end]), foundStyle(i == at)))
		done = end
	}
	return lipgloss.StyleRanges(line, ranges...)
}

// finding reports whether the text on screen is being searched, or a search typed.
func (m Model) finding() bool {
	_, text := m.textShown()
	return text && (m.filter.open && m.filter.find || m.result.lens.find.query != "")
}

// finds is what the search of the text on screen found, and nil where there is none.
func (m Model) finds() *textFinds {
	if query := m.result.lens.find.query; query != "" && m.finding() && m.result.drawn != nil {
		return m.result.drawn.find(query)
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
// corrected.
func (m Model) openFind() Model {
	m.filter = filterBox{open: true, find: true, text: m.result.lens.find.query}
	m.renderResult()
	return m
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

// endFind takes the search off the page, and leaves the page where it is.
func (m Model) endFind() Model {
	m.filter, m.result.lens.find = filterBox{}, textFind{}
	m.renderResult()
	return m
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
func (m Model) stepFound(by int) Model {
	f := m.finds()
	if f == nil || len(f.matches) == 0 {
		return m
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
			return first+metaLines >= over
		})
	default:
		at = sort.Search(of, func(i int) bool {
			_, last := f.in.rowsOf(f.matches[i])
			return last+metaLines >= below
		}) - 1
	}
	find := &m.result.lens.find
	find.round = 0
	switch {
	case at >= of:
		at, find.round = 0, 1
	case at < 0:
		at, find.round = of-1, -1
	}
	find.at = at + 1
	m.showFound(f, at)
	return m
}

// foundInSight says whether the match at index at is on the pane, the whole of it and under
// what the pane keeps over its top.
func (m Model) foundInSight(f *textFinds, at int) bool {
	first, last := f.in.rowsOf(f.matches[at])
	top := m.viewport.YOffset()
	return first+metaLines >= top+len(m.pinnedAt(top)) && last+metaLines < top+m.viewport.Height()
}

// showFound scrolls the pane for the match at index at to be on it, with a third of the
// pane above it, since what led to a line of a log is what it is read with. Not where it is
// on the pane already: the eye finds the mark that moved, and loses its place on a page
// that did.
func (m *Model) showFound(f *textFinds, at int) {
	if m.foundInSight(f, at) {
		return
	}
	first, _ := f.in.rowsOf(f.matches[at])
	line := first + metaLines
	m.viewport.SetYOffset(min(line-m.viewport.Height()/3, m.showing(line)))
}

// findLine is the line under the meta line while a text is searched: the box, or where in
// what was found the page is. One line always, and in the place of the filter's, so that
// opening it, closing it and leaving it on move no line of the text.
//
// The count first and what was looked for last, which is what a narrow pane cuts.
func (m Model) findLine() string {
	width := max(m.viewport.Width()-2, 1)
	said, count := m.foundSaid()
	if !m.filter.open {
		line := said.Render(count) + theme.Subtle.Render(m.roundSaid()+" · ")
		return " " + ansi.Truncate(line+`"`+endOf(m.result.lens.find.query, width-ansi.StringWidth(line)-2)+`"`, width, "…")
	}
	lead := theme.AccentTxt.Render("/") + " "
	tail := said.Render(count) + theme.Subtle.Render(m.roundSaid())
	if m.result.lens.find.query == "" {
		tail = ""
	}
	room := width - ansi.StringWidth(lead) - 1 - 2 - ansi.StringWidth(tail)
	return " " + ansi.Truncate(lead+endOf(m.filter.text, room)+theme.AccentTxt.Render("▏")+"  "+tail, width, "…")
}

// foundSaid is how many matches there are, or which of them the page is at, in the style it
// is said in.
func (m Model) foundSaid() (lipgloss.Style, string) {
	at, of := m.foundAt()
	switch {
	case of == 0:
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
	f := m.finds()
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
			drawn[i] = f.marked(line, is-metaLines, at)
		}
	}
	return drawn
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
	return append(keys, leads(enterActs(enter)), labelled(bindBack, "end search"),
		hintItem{display: "ctrl+c", label: "quit", rank: rankLeave, keys: []string{"ctrl+c"}, group: groupNavigate})
}

// matchHint is the entry for a step from match to match, while there is one to go to, on
// the keys that nothing else on the page answers to. tab and shift+tab always are such: no
// action may bind them.
func (m Model) matchHint(others []hintItem) (hintItem, bool) {
	if _, of := m.foundAt(); of == 0 {
		return hintItem{}, false
	}
	hint := leads(without(item(bindMatch), m.keysTaken(others)))
	if len(hint.keys) < len(bindMatch.keys) {
		hint.display = "tab"
	}
	return hint, true
}
