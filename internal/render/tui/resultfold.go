package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/grading"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Folding a section of a result page: `z` folds the section the cursor is in to its
// heading, or opens it again, `Z` folds every section, or opens them all when none is
// open, and a click on a heading is `z` on that one, as on the dashboard (sections.go).
//
// **What has nothing to report starts folded.** A page of a machine is twenty-one
// sensors that are all ok around the one disk that is full, and read from its top it
// was the sensors. A list whose every row says ok is its heading, which says so, and
// the page is what is left (startsFolded). Anything that says something else, or that
// cannot be told, is open: a fold may hide rows and never that one of them is wrong,
// and it says what is wrong when a person folds a section that has it.
//
// **It is how the page is shown, and no change to the answer.** `y` copies the whole
// of it, a row's action reads its row as ever, and the CLI has no fold at all. It
// stays with the result, as the order and the filters do (lens): a refresh, W and
// another width leave what a person folded or opened as they left it.
//
// **The heading of a folded section is a place for the cursor**, as a header is on the
// dashboard: one stop, with no row on it, so the cursor is never on a row nobody sees
// and a key that acts on a row has none to act on there (rowCursor.heading).

// sectionSpot is a section of a page as another answer of the same page has it: its
// key as drawn (drawnKey), and which of the sections of that key it is, since a page
// may hold a key twice.
type sectionSpot struct {
	key string
	nth int
}

// handFold is what a person did to a section: folded it or opened it, and the row the
// cursor was on in it when it was folded, for a second press to go back to: its place in
// the list as returned, counted from 1, and 0 for none. steered says it was opened from
// its own heading, which the cursor is still on (stopsIn).
type handFold struct {
	folded, steered bool
	row             int
}

// foldFrom is the fewest rows of a list that starts folded.
//
// A fold is worth the look it costs where the rows are more of the screen than they
// say. A terminal of eighty columns by twenty-four rows shows an answer nineteen lines,
// and eight rows under their heading and the names of their columns, with the line
// that parts them from the next section, are eleven: more than half of it. Below that
// the rows are read as fast as the line that would stand for them.
const foldFrom = 8

// sectionSpots are the sections of page, in its order.
func sectionSpots(page view.Sections) []sectionSpot {
	spots, seen := make([]sectionSpot, len(page.Items)), map[string]int{}
	for i, it := range page.Items {
		key := drawnKey(it)
		spots[i] = sectionSpot{key: key, nth: seen[key]}
		seen[key]++
	}
	return spots
}

// foldable is v as a page whose sections fold: one with two of them or more. The one
// section of a page is the page.
func foldable(v view.View) (view.Sections, bool) {
	page, ok := v.(view.Sections)
	return page, ok && len(page.Items) > 1
}

// startsFolded are the places of the sections of page that start folded: each list with
// nothing to report (allFine), long enough to be worth it (foldFrom), on a page with
// another list on it. None where that would be every section with anything in it: a page
// opens on something to read.
//
// **The only list of a page never starts folded.** The facts above it are about it, and
// it is what the page was opened for: the hops of a route that never arrived, which the
// facts say and no hop does, the members of the one cluster asked about. Beside another
// list it is one of the parts of a page, and one with nothing to report gives way to the
// rest. A list with no row is no other list, and nor is one in a page inside this one,
// which is a section of its own with its own facts.
//
// Read from the kinds of the columns and never from whose page it is, so a plugin nobody
// here has seen folds by the same rule; and from the answer and never from the size of
// the pane, so a page opens the same on every terminal and stays as it is when one is
// made taller.
func startsFolded(page view.Sections) map[int]bool {
	quiet, lists, toRead := map[int]bool{}, 0, false
	for i, it := range page.Items {
		t, _ := it.View.(view.Table)
		if len(t.Rows) > 0 {
			lists++
		}
		if len(t.Rows) >= foldFrom && allFine(t) {
			quiet[i] = true
			continue
		}
		toRead = toRead || holdsAnything(it.View)
	}
	if lists < 2 || !toRead {
		return nil
	}
	return quiet
}

// holdsAnything reports whether there is anything of v to read under its heading.
func holdsAnything(v view.View) bool {
	if len(view.WarningsOf(v)) > 0 {
		return true
	}
	switch v := v.(type) {
	case nil:
		return false
	case view.Table:
		return len(v.Rows) > 0
	case view.KeyValue:
		return len(v.Pairs) > 0
	case view.Text:
		return strings.TrimSpace(v.Body) != ""
	case view.Tree:
		return len(v.Roots) > 0
	case view.Chart:
		return len(v.Series) > 0
	case view.Sections:
		return slices.ContainsFunc(v.Items, func(it view.Section) bool { return holdsAnything(it.View) })
	case view.Image:
		return len(v.Data) > 0 || v.Alt != ""
	}
	return true // an error
}

// allFine reports whether v is a list with nothing to report: the whole of one, with no
// warning, whose every row says "ok" in every status it has and has room to spare in
// every usage. An advisory warning is something to report as any other is: it is beside
// the rows to be read with them.
//
// **That one word, and the whole of the cell.** What the theme draws green is a colour
// and no verdict (view.GradeOf): it reads how a value begins, so
// "Ready,SchedulingDisabled", "Up 2 days (unhealthy)" and "ok — 3 of 5 replicas missing"
// are as green as a row that is fine, and so are a to-do that is open, which is one not
// done, a line of a file that is active, which is one not commented out, and what a call
// may do. A fold is a claim about every row of a list, made to somebody who will not see
// them, and "ok" is the one word that makes it.
//
// A producer makes it as well by declaring view.GradeOK for a cell that says it otherwise,
// "success" (view.Status), and takes it back by declaring another grade for a cell
// that says "ok". Not for a cell that goes on after its verdict: "ok — 3 of 5 replicas
// missing" is there to be read whatever it was declared.
//
// So a row with no status, or a masked one, keeps its list open as well, and a usage
// nobody can read does.
func allFine(v view.View) bool {
	t, isList := v.(view.Table)
	if !isList || len(t.Rows) == 0 || len(t.Warnings) > 0 || isPart(t) {
		return false
	}
	shown, _ := view.Redact(t).(view.Table)
	for r, row := range shown.Rows {
		said := false
		for i, c := range shown.Columns[:min(len(shown.Columns), len(row))] {
			cell, declared := textclean.Terminal(row[i]), shown.Declared(r, i)
			if declared == "" && cli.NoValue(cell) {
				continue
			}
			switch c.Kind {
			case view.KindUsage:
				if gradeAsDrawn(c.Kind, declared, cell) != view.GradeOK {
					return false
				}
			case view.KindStatus:
				if _, more := grading.Split(strings.TrimSpace(cell)); more != "" || !saysOK(declared, cell) {
					return false
				}
				said = true
			}
		}
		if !said {
			return false
		}
	}
	return true
}

// factsFine reports whether a page of facts sums itself up as fine, in the line an
// overview opens with and in the word allFine takes for it: written, or declared of a
// line that says nothing after it.
func factsFine(kv view.KeyValue) bool {
	shown, _ := view.Redact(kv).(view.KeyValue)
	i := slices.IndexFunc(shown.Pairs, func(p view.Pair) bool { return textclean.Terminal(p.Key) == view.StatusKey })
	if i < 0 {
		return false
	}
	said := textclean.Terminal(shown.Pairs[i].Value)
	_, more := grading.Split(strings.TrimSpace(said))
	return more == "" && saysOK(shown.Declared(i), said)
}

// foldedSaid is what the heading of a folded section says of what is in it: how much
// there is, and what it says of itself, the worst of it in its own words where something
// is wrong. "all ok" is said of a list with nothing to report and of no other, so one
// that says anything else of its rows says only how long it is.
//
// Each of the three that read it for this read it masked and cleaned (gradedFacts,
// allFine, factsFine), as everything a person sees of an answer is.
func foldedSaid(v view.View) cli.Folded {
	f, read := cli.Folded{Size: sizeOf(v)}, gradedFacts(v)
	if len(read.phrases) == 0 {
		kv, _ := v.(view.KeyValue)
		switch {
		case allFine(v):
			f.State, f.Grade = "all ok", view.GradeOK
		case factsFine(kv):
			f.State, f.Grade = "ok", view.GradeOK
		}
		return f
	}
	worst := read.phrases[0]
	f.State, f.Grade = "● "+worst.cut(foldedWords), worst.grade.kind()
	if more := len(read.phrases) - 1; more > 0 {
		f.State += fmt.Sprintf(" and %d more", more)
	}
	return f
}

// foldedWords is the most cells of what is wrong a folded heading says, which leaves
// the title of the section whole beside it on a pane of eighty columns.
const foldedWords = 36

// sizeOf is how much there is of v, in the words the line above an answer counts it in
// (resultMeta), and "" for what has no count.
func sizeOf(v view.View) string {
	switch v := v.(type) {
	case view.Table:
		if n := len(v.Rows); v.Total <= n && !v.More {
			return format.CountOf(n, "row")
		}
		return rowCount(v)
	case view.KeyValue:
		return format.CountOf(len(v.Pairs), "field")
	case view.Tree:
		return format.CountOf(countNodes(v.Roots), "node")
	case view.Chart:
		return seriesCount(v)
	case view.Sections:
		return format.CountOf(len(v.Items), "section")
	case view.Text:
		return format.CountOf(strings.Count(strings.TrimRight(v.Body, "\n"), "\n")+1, "line")
	case view.Image:
		// The first of what it is (cli's prettyImage), spelled as it is there.
		if info, err := v.Info(); err == nil {
			return fmt.Sprintf("%s %dx%d", strings.ToUpper(info.Format), info.Width, info.Height)
		}
	}
	return ""
}

// foldedNow reports whether the section at spot is folded under l: what a person did to
// it, or the rule. listed says it is the list its key names, whose filter keeps it open
// while it is on: the rows it finds are what was asked for, and a fold would hide them. So
// does a search that found something in it (openedOver).
func (l lens) foldedNow(spot sectionSpot, listed bool) bool {
	if listed && l.filters[spot.key] != "" || l.opened[spot] {
		return false
	}
	if hand, ok := l.folds[spot]; ok {
		return hand.folded
	}
	return l.quiet[spot]
}

// folding is l with the section at spot as f has it, whatever a search did to it. A copy,
// for heldWith's reason.
func (l lens) folding(spot sectionSpot, f handFold) lens {
	if l.opened[spot] {
		l.opened = maps.Clone(l.opened)
		delete(l.opened, spot)
	}
	folds := maps.Clone(l.folds)
	if folds == nil {
		folds = map[sectionSpot]handFold{}
	}
	folds[spot] = f
	l.folds = folds
	return l
}

// foldedAs is r with its sections folded as l has them.
//
// The rule is asked once for a page, and after that it only opens: a refresh in which a
// sensor failed opens the sensors nobody folded by hand, and one in which the last
// failure went leaves the list it was in open, since it is being read. What it opens is a
// list with something to report (allFine) and no other: a list that is a row shorter, or
// that the others of its page left as the only one, would not have started folded and
// has nothing to tell a person who is reading something else. l.quiet is nil where the
// rule has not been asked.
func (r resultMsg) foldedAs(l lens) resultMsg {
	r.lens.folds, r.lens.quiet, r.lens.opened, r.folds, r.steered = l.folds, l.quiet, l.opened, nil, nil
	page, ok := foldable(r.returned)
	if !ok {
		return r
	}
	starts, spots, listed, places := startsFolded(page), sectionSpots(page), map[int]bool{}, map[int]int{}
	for _, t := range walkedLists(page) {
		listed[t.at], places[t.at] = true, t.stops()
	}
	quiet, folds, steered := map[sectionSpot]bool{}, cli.Folds{}, map[int]bool{}
	for i, spot := range spots {
		if quiet[spot] = starts[i]; l.quiet != nil {
			quiet[spot] = l.quiet[spot] && allFine(page.Items[i].View)
		}
	}
	r.lens.quiet = quiet
	for i, spot := range spots {
		it := page.Items[i]
		if it.View == nil {
			continue
		}
		if r.lens.foldedNow(spot, listed[i]) {
			folds[i] = foldedSaid(it.View)
			continue
		}
		steered[i] = (r.lens.folds[spot].steered || r.lens.opened[spot]) && places[i] == 0
	}
	r.folds, r.steered = &folds, steered
	return r
}

// folded reports whether the section at place at of the page is folded.
func (r resultMsg) folded(at int) bool {
	if r.folds == nil {
		return false
	}
	_, ok := (*r.folds)[at]
	return ok
}

// stopsIn are the places of v the cursor walks, in page order: the rows of each open
// list and the nodes of each open tree (walkedLists), and the heading of each folded section, which is one stop with
// no row on it.
//
// And the heading of a section with no row to stand on that was opened from it: the
// cursor stays where the key was pressed, and the same key folds it again. And of one a
// search has open, which was such a place and is again. Nowhere else, or every heading of
// a page would be a step on the way down its rows.
//
// v is the answer on screen, as drawn, as arranged or as returned.
func (r resultMsg) stopsIn(v view.View) []rowCursor {
	lists := walkedLists(v)
	page, ok := v.(view.Sections)
	if !ok || r.folds == nil {
		return lists
	}
	spots, out := sectionSpots(page), make([]rowCursor, 0, len(page.Items))
	for i, it := range page.Items {
		list := slices.IndexFunc(lists, func(t rowCursor) bool { return t.at == i })
		switch {
		case r.folded(i) || r.steered[i]:
			out = append(out, rowCursor{
				section: spots[i].key, nth: spots[i].nth, title: textclean.Terminal(it.Title),
				at: i, row: -1, heading: true, list: list >= 0,
			})
		case list >= 0:
			out = append(out, lists[list])
		}
	}
	return out
}

// firstRow is the first of stops with a row on it, and the first stop where none has:
// where a page opens, since the heading of a section folded for having nothing to
// report is not what it is opened for.
func firstRow(stops []rowCursor) int {
	i := 0
	for _, t := range stops {
		if !t.heading && t.stops() > 0 {
			return i
		}
		i += t.stops()
	}
	return 0
}

// onHeading is the heading the cursor is on, and false where it is on a row or nowhere.
func (m Model) onHeading() (rowCursor, bool) {
	cur, ok := m.cursorIn(m.result.raw)
	return cur, ok && cur.heading && m.walked()
}

// onRow reports whether the cursor is on a row or a node, which is what its keys and its
// record ask, where walked asks for any place of its own.
func (m Model) onRow() bool {
	cur, ok := m.cursorIn(m.result.raw)
	return ok && !cur.heading && m.walked()
}

// listHere is the section of the list the cursor is in or on the folded heading of,
// which is the list `/`, S and C are about.
func (m Model) listHere() (string, bool) {
	cur, ok := m.cursorIn(m.result.raw)
	return cur.section, ok && (!cur.heading || cur.list)
}

// pageFolds reports whether the page on screen has sections that fold.
func (m Model) pageFolds() bool {
	_, ok := foldable(m.result.returned)
	return ok && m.result.folds != nil
}

// headingVerb is what enter does to the heading cur, in the dashboard's words
// (foldVerb).
func (m Model) headingVerb(cur rowCursor) string {
	if m.result.folded(cur.at) {
		return "unfold"
	}
	return "fold"
}

// headingHint is the footer's entry for that, under each of keys.
func (m Model) headingHint(cur rowCursor, keys ...string) hintItem {
	return leads(hintItem{display: bindOpen.display, label: m.headingVerb(cur), rank: bindOpen.rank, group: groupArrange, keys: keys})
}

// pageFoldKeys answers the keys that fold a page, before the view's own and the
// record's: z and Z on a page that folds, and enter and space on a heading, which has
// no row to open. Not space with the record beside the list, which it closes there from
// any place. False for any other key and any other answer.
func (m Model) pageFoldKeys(pressed string) (Model, bool) {
	if !m.pageFolds() {
		return m, false
	}
	switch pressed {
	case "enter", " ", "space":
		cur, on := m.onHeading()
		if !on || pressed != "enter" && m.inspecting() {
			return m, false
		}
		return m.foldHere(cur.at).showSection(cur.at), true
	case "z":
		if at, ok := m.sectionHere(); ok {
			m = m.foldHere(at).showSection(at)
		}
		return m, true
	case "Z":
		return m.foldPage(), true
	}
	return m, false
}

// sectionHere is the section z folds, by its place on the page: the one the cursor is
// in, or the one at the top of the pane while the cursor is not on it. False on a page
// with nothing under any heading.
//
// A page nobody has moved in has its cursor on the first row of its first list, below
// the pane as often as not (rests), and one with no list has none. A key that went by the
// cursor alone would fold a section that is not on the screen and take the pane to it,
// away from the one being read, which only the mouse could fold.
func (m Model) sectionHere() (int, bool) {
	if cur, on := m.cursorIn(m.result.raw); on && m.rowShown() {
		return cur.at, true
	}
	return m.sectionAtTop()
}

// sectionAtTop is the section drawn on the first line of the pane, or the next where
// that is the blank line between the two: the first of the page where the pane is at the
// top of it. A heading with nothing under it is passed over.
func (m Model) sectionAtTop() (at int, ok bool) {
	page, _ := foldable(m.result.returned)
	i := -1
	for _, mark := range m.result.drawn.marksFor(m.result.raw, m.resultOptions()) {
		if mark.Row != cli.TitleRow {
			continue
		}
		if i++; ok && mark.Line+metaLines-1 > m.viewport.YOffset() {
			break
		}
		if page.Items[i].View != nil {
			at, ok = i, true
		}
	}
	return at, ok
}

// heldOpen reports whether the filter of the section at place at keeps it open.
func (m Model) heldOpen(at int) bool {
	page, _ := foldable(m.result.returned)
	return at < len(page.Items) && m.result.lens.filters[drawnKey(page.Items[at])] != "" &&
		slices.ContainsFunc(walkedLists(page), func(t rowCursor) bool { return t.at == at })
}

// foldHere folds the section at place at, or opens it, with the cursor on its heading
// or in it.
func (m Model) foldHere(at int) Model {
	page, _ := foldable(m.result.returned)
	if m.heldOpen(at) {
		m.guide("the filter keeps " + oneLine(textclean.Terminal(page.Items[at].Title)) + " open — esc clears it")
		return m
	}
	spot, l := sectionSpots(page)[at], m.result.lens
	was := l.folds[spot].row
	return m.refolded(l.folding(spot, m.byHand(at, !m.result.folded(at), true))).standAt(at, was)
}

// byHand is the fold of the section at place at for the key or the click that asked for
// it, with the row the cursor was on in it, or the one it was on when it was last folded.
func (m Model) byHand(at int, folded, steered bool) handFold {
	page, _ := foldable(m.result.returned)
	f := handFold{folded: folded, steered: steered && !folded, row: m.result.lens.folds[sectionSpots(page)[at]].row}
	if cur, ok := m.cursorIn(m.result.raw); ok && !cur.heading && cur.at == at {
		f.row = m.result.returnedRow(cur.section, cur.row) + 1
	}
	return f
}

// foldPage folds every section of the page, or opens them all when none is open: one
// key that can be pressed again to undo itself, and in the dashboard's words (foldAll).
// A section a filter keeps open is left out of it, and of the count.
//
// It asks nothing of the section the cursor is in, so a page nobody has moved in is still
// one after it (rests): the second press would leave the pane at a row further down than
// the page had been read to.
func (m Model) foldPage() Model {
	page, _ := foldable(m.result.returned)
	var places []int
	fold := false
	for i, it := range page.Items {
		if it.View != nil && !m.heldOpen(i) {
			places = append(places, i)
			fold = fold || !m.result.folded(i)
		}
	}
	cur, on := m.cursorIn(m.result.raw)
	l, was, resting := m.result.lens, 0, m.resting
	for _, i := range places {
		f := m.byHand(i, fold, false)
		if i == cur.at {
			was = f.row
		}
		l = l.folding(sectionSpots(page)[i], f)
	}
	m = m.refolded(l)
	if on {
		m = m.standAt(cur.at, was)
	} else {
		m = m.standAt(0, 0)
	}
	m.resting = resting
	m.renderResult()
	m.flash = foldSaid(fold, len(places))
	return m
}

// foldSaid is the answer to the key that folds every section, or opens them all.
func foldSaid(fold bool, n int) string {
	verb := "unfolded"
	if fold {
		verb = "folded"
	}
	return verb + " " + format.Count(n, "section", "sections")
}

// refolded is the page with its sections as l has them. What was said of the row under
// the cursor is of a page with other rows on it, the keys leave a record the fold may
// have put away, and an answer waiting for its key was asked of a row.
func (m Model) refolded(l lens) Model {
	m.result = m.result.foldedAs(l)
	m.result.drawn = &keptDrawing{}
	m.left, m.result.hidden, m.inspect.focus = leftNotice{}, hiddenRow{}, false
	if m.armed != nil {
		m = m.disarm()
	}
	return m
}

// standAt puts the cursor in the section at place at: on row of its list, as handFold
// counts it and its first where that is none, or on its heading, or at the first place
// after it where it holds neither.
func (m Model) standAt(at, row int) Model {
	i := 0
	for _, t := range m.result.stopsIn(m.result.raw) {
		n := t.stops()
		if t.at == at && !t.heading {
			if row--; row < 0 {
				row = m.result.firstInOrder(t.section)
			}
			m.attend()
			return m.standOn(t.section, row)
		}
		if n > 0 && t.at >= at {
			m.goTo(i)
			return m
		}
		i += n
	}
	m.goTo(max(i-1, 0))
	return m
}

// showSection draws the page with the section at place at on the pane: as much of it
// under its heading as there is room for, moving no further than that, so a section
// opened on the last line of the pane is not a heading and one row.
func (m Model) showSection(at int) Model {
	m.renderResult()
	first, last, ok := m.sectionLines(at)
	if top, h := m.viewport.YOffset(), m.viewport.Height(); ok && m.rowShown() && last >= top+h {
		m.viewport.SetYOffset(max(min(last-h+1, first), top))
		m.renderResult()
	}
	return m
}

// sectionLines are the lines of the answer the section at place at is drawn on, from
// its heading to the last of it, as the pane holds them.
func (m Model) sectionLines(at int) (first, last int, ok bool) {
	last = m.viewport.TotalLineCount() - 1
	for _, mark := range m.result.drawn.marksFor(m.result.raw, m.resultOptions()) {
		if mark.Row != cli.TitleRow {
			continue
		}
		if ok {
			return first, mark.Line + metaLines - 2, true // the blank line that parts the two is neither's
		}
		if at--; at < 0 {
			first, ok = mark.Line+metaLines, true
		}
	}
	return first, last, ok
}

// headingMark is the mark, in marks, of the heading of the section at place at.
func headingMark(marks []cli.Mark, at int) (cli.Mark, bool) {
	for _, mark := range marks {
		if mark.Row == cli.TitleRow {
			if at--; at < 0 {
				return mark, true
			}
		}
	}
	return cli.Mark{}, false
}

// headingAt is the place of the section whose heading is the mark at index i of marks,
// and false for a mark that is no heading.
func headingAt(marks []cli.Mark, i int) (int, bool) {
	if i < 0 || marks[i].Row != cli.TitleRow {
		return 0, false
	}
	at := -1
	for _, mark := range marks[:i+1] {
		if mark.Row == cli.TitleRow {
			at++
		}
	}
	return at, true
}

// clickHeading folds the section whose heading was clicked, or opens it, and leaves the
// pane where it is: the heading stays under the pointer, and a second click undoes the
// first.
func (m Model) clickHeading(at int) Model {
	page, _ := foldable(m.result.returned)
	if page.Items[at].View == nil {
		return m
	}
	top := m.viewport.YOffset()
	m = m.foldHere(at)
	m.renderResult()
	m.viewport.SetYOffset(top)
	return m
}

// openedByHand is l with the list of section open for what was just asked of its rows,
// an order or its columns, where it is folded.
func (m Model) openedByHand(l lens, section string) lens {
	page, _ := foldable(m.result.returned)
	for _, t := range walkedTables(page) {
		if t.section == section && m.result.folded(t.at) {
			return l.folding(sectionSpots(page)[t.at], handFold{})
		}
	}
	return l
}

// readingOpen is l with the list the cursor is in kept open, for another question of the
// page asked from there: what the page folds afresh is what nobody is reading. Nothing of
// a page nobody has moved in, or from the heading of a folded section.
func (m Model) readingOpen(l lens) lens {
	page, ok := foldable(m.result.returned)
	if cur, on := m.cursorIn(m.result.raw); ok && on && !cur.heading && !m.resting {
		return l.folding(sectionSpots(page)[cur.at], handFold{})
	}
	return l
}

// headingSaid is what the record beside a list says while the cursor is on a heading:
// what the heading says of the section, and the key that opens it.
func (m Model) headingSaid(cur rowCursor) []string {
	lines := []string{theme.Subtle.Render("enter " + m.headingVerb(cur) + "s it")}
	if !m.result.folded(cur.at) {
		return lines
	}
	f := (*m.result.folds)[cur.at]
	said := theme.Subtle.Render(f.Size)
	if f.State != "" {
		said = joinSummary(said, theme.Grade(f.Grade).Render(f.State))
	}
	return append([]string{said, ""}, lines...)
}
