package tui

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/inputgroup"
	"github.com/this-is-tobi/rta/internal/ownlogin"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/picture"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The result pane: rendering what a run returned, the actions and view
// toggles a capability offers over it, and the footer that says so.

// resultMsg carries a finished capability run back into the update loop.
// Rendering happens at paint time so results adapt to the current width.
type resultMsg struct {
	cap plugin.Capability
	// view is what the screen shows, nil on error: once the result has
	// arrived (cleaned), every string in it has been through
	// textclean.Terminal, and it is what anything the TUI draws itself reads.
	view view.View
	// raw is the view as the capability returned it — see cleaned.
	raw     view.View
	elapsed time.Duration
	// via is the forward the run opened, TunnelNone when it opened none — which
	// is not what the connection said: a box typed over a coordinate is a call
	// straight to what was typed. The result pane names where a run went from
	// this, and not from the environment the picker named (adHocNote).
	via plugin.Tunnel
	// from is where the call was made, settled as it was sent (madeAt), and nil for one
	// that takes no connection; now is where the same call would be made at the last look
	// (retell), which is another place once somebody switched environments.
	from *callPlace
	now  callPlace
	// asked is what the call was given, as the title of the page says it (askedFor), and
	// empty for one that was given nothing. Kept as those words and not as the values: a
	// credential one of them holds is not on the page for having been typed.
	asked string
	// rowsAsked is the rows the run was to ask for beside that, because its pane has room
	// for them or M asked for them (paneRows), which a run of the same page asks for again.
	rowsAsked paneRows
	// at is when the answer came, on the wall clock alone (cleaned).
	at time.Time
	// missed is why the last refresh of a live page brought nothing, its rows being the
	// ones from before, and nil when it did.
	missed *view.Error
	// err is the capability's own, never cleaned here: the one thing that
	// draws it is cli.RenderError, which cleans its own copy.
	err *view.Error
	// seq identifies the run this result belongs to. A result from a run the
	// user walked away from must not appear over whatever they walked to.
	seq int
	// live marks the answer of a live view's refresh (refreshInPlace), which
	// nobody asked for by pressing anything: it lands only on the view it
	// refreshes, where seq alone let it land wherever the reader had gone.
	live bool
	// asks and fired are that refresh, as runsOut has it until this comes back.
	asks  question
	fired time.Time
	// unfilled marks a run that never started because its connection's
	// references could not be fetched (fillRefs): where the call goes failed,
	// and not the call. A live view's refresh flashes it and keeps its rows,
	// as refreshInPlace does a resolve failure, which this was until the fetch
	// moved off the update loop into the run (runCmd).
	unfilled bool
	// unsent marks why a form could not open (formError): its call was never
	// sent, so there is none for r to run again (canRerun).
	unsent bool
	// preview marks a dry run's answer, on screen under the question of whether
	// to run it (showConfirm): the run's own is not it read again (again).
	preview bool
	// returned is raw as the capability returned it, before any sort or filter,
	// which every order and filter is made from again (arranged); lens is how the
	// reader has it in view, its order and filters the ones raw and view are in;
	// rows, by the section of each table that is in one or under the other, is
	// where each of its rows came from; and hidden is the row the cursor was on
	// when a filter hid every row of its table.
	returned view.View
	lens     lens
	rows     map[string]arrangement
	hidden   hiddenRow
	// pageOf is what the run had for the inputs that a key of cap takes from the page
	// (pageOf), by the name of each.
	pageOf map[string]any
	// checkout is what the git checkout rta works in gave the run (checkoutGave), by the
	// name of each input.
	checkout map[string]any
	// offer is the login the run could have acted with (statedConfig.offer), nil for none.
	offer *ownlogin.Offer
	// columns are the columns lens leaves each table, as the pane is drawn
	// with them (lens.columnsOf), nil for every column. Made once for each
	// lens and kept, because the pane's drawing is kept by its options
	// (keptDrawing): a choice made anew for each drawing would be a pointer
	// unlike the last one, and every step of the cursor would draw the
	// whole answer.
	columns *cli.ColumnChoice
	// folds are the sections lens folds, as the pane is drawn with them, nil for an
	// answer that has none to fold, and steered the ones whose heading the cursor stays
	// on with the section open (foldedAs). Made once for each lens, for columns' reason.
	folds   *cli.Folds
	steered map[int]bool
	// pictures are the pictures in view, decoded where the run was (runCmd), nil for an
	// answer that has none.
	pictures *picture.Set
	// drawn is raw as the pane draws it, a fresh one for each raw (cleaned,
	// arranged) and for each way of folding it (refolded): see keptDrawing.
	drawn *keptDrawing
}

// again reports whether an answer of capability id is r read again: a re-run, a
// refresh or a live tick, which keep the order, the columns and the row r was
// left in.
func (r resultMsg) again(id string) bool { return r.cap.ID == id && !r.preview }

// keptDrawing is a result's answer as the pane draws it, kept with the result: its
// lines, and where its tables and rows are in them.
//
// **Kept with no row highlighted.** A highlight changes how the row it is on looks and
// not where anything is (cli.Draw), so a step of the cursor draws the row it comes to
// over the lines kept, and the row it leaves is in them as it was. And a key that asks
// where the row it moves to is, a page key or the wheel, asks the marks. Drawn whole
// for each step, a list of a few thousand rows fell behind a key held down.
//
// Nothing here says which answer it is of. One read again, in another order, under
// another filter or folded otherwise comes with a keptDrawing of its own (cleaned,
// arranged, refolded), and all else a drawing depends on is in drawnUnder.
type keptDrawing struct {
	under   drawnUnder
	kept    bool
	drawing cli.Drawing
	lines   []string
	// rows is how many rows of tables were drawn, which is what a test counts a
	// step's cost by.
	rows int
	// plan is the plan of one of the answer's tables, kept as the lines are: the
	// record beside the list is marked by it at every step (planFor), and a plan
	// measures every cell of the table.
	plan keptPlan
	// finds is the drawing as a search of it reads it, and what the last one found
	// (textfind.go), nil until there is one and once the lines are drawn again; behind is
	// what the folds of the page hide, for the search to look in, as long.
	finds  *textFinds
	behind map[int]foldedPart
}

// drawnUnder is what an answer is drawn under: the pane's options with no row
// highlighted, the palette in force (theme.Generation) and the count of the terminal.
type drawnUnder struct {
	opts    cli.Options
	palette int
	count   ansi.Method
}

func underOf(opts cli.Options) drawnUnder {
	opts.Highlight = cli.RowMark{}
	return drawnUnder{opts: opts, palette: theme.Generation(), count: measure.Method()}
}

// keptPlan is the plan the table of a section is drawn with, and that table as the
// plan measured it (cli.PlanFor).
type keptPlan struct {
	under   drawnUnder
	section string
	plan    cli.Plan
	table   view.Table
	ok      bool
}

// planFor is cli.PlanFor for the table of raw under section, kept for the next
// step of the cursor. The highlight is no part of a plan, as it is none of the
// marks.
func (d *keptDrawing) planFor(raw view.View, section string, opts cli.Options) (cli.Plan, view.Table, bool) {
	if d == nil {
		d = &keptDrawing{}
	}
	if as := underOf(opts); !d.plan.ok || d.plan.section != section || d.plan.under != as {
		plan, table, ok := cli.PlanFor(raw, section, as.opts)
		d.plan = keptPlan{under: as, section: section, plan: plan, table: table, ok: ok}
	}
	return d.plan.plan, d.plan.table, d.plan.ok
}

// draw brings d to raw drawn under opts, whichever row opts highlights: where it was
// last drawn under others the whole of it is drawn, and it is here already otherwise.
// What was drawn before a failure is kept with the failure said under it.
func (d *keptDrawing) draw(raw view.View, opts cli.Options) {
	as := underOf(opts)
	if d.kept && d.under == as {
		return
	}
	drawing, err := cli.Draw(raw, as.opts)
	d.count(drawing)
	text := drawing.Text
	if err != nil {
		var said bytes.Buffer
		_ = cli.RenderError(&said, view.AsError(err, "core.render.failed"), as.opts)
		text += said.String()
	}
	d.under, d.kept, d.drawing, d.lines, d.finds, d.behind = as, true, drawing, strings.Split(text, "\n"), nil, nil
}

// shown is the lines of raw drawn under opts, the caller's own, and its marks.
func (d *keptDrawing) shown(raw view.View, opts cli.Options) ([]string, []cli.Mark) {
	d.draw(raw, opts)
	lines := slices.Clone(d.lines)
	if row, at, ok := d.drawing.Highlighted(opts.Highlight); ok {
		d.count(row)
		copy(lines[at.Line:at.Line+at.Lines], strings.Split(row.Text, "\n"))
	}
	return lines, d.drawing.Marks
}

// count adds the rows of drawing to the ones drawn.
func (d *keptDrawing) count(drawing cli.Drawing) {
	for _, mark := range drawing.Marks {
		if mark.Row >= 0 {
			d.rows++
		}
	}
}

// marksFor is where the tables and rows of raw are drawn under opts. A nil d, a
// result nothing was kept with, draws and forgets.
func (d *keptDrawing) marksFor(raw view.View, opts cli.Options) []cli.Mark {
	if d == nil {
		d = &keptDrawing{}
	}
	d.draw(raw, opts)
	return d.drawing.Marks
}

// lineSpan is a run of lines of the answer, first to last.
type lineSpan struct{ first, last int }

// metaLines is what the pane holds above the answer's drawing: the meta line
// and the line under it, blank or the filter's (filterLine), or a search's, which is put
// over the blank one as the pane is drawn (findOver).
const metaLines = 2

// headingsOf are the headings the pane keeps over its top, one for each grid
// in marks, with the lines the pane holds above the drawing (above) added.
//
// A grid is the run of marks from its heading (cli.HeadingRow) through the rows
// numbered after it, and a table drawn as records has no heading of its own to
// keep: its blocks are pinned one at a time, as the cursor reaches them.
func headingsOf(marks []cli.Mark, above int) []pinned {
	var out []pinned
	for i := 0; i < len(marks); i++ {
		head := marks[i]
		if head.Row != cli.HeadingRow {
			continue
		}
		last := head
		for i+1 < len(marks) && marks[i+1].Row == last.Row+1 {
			i++
			last = marks[i]
		}
		out = append(out, pinned{at: head.Line + above, body: head.Line + head.Lines + above, end: last.Line + last.Lines - 1 + above})
	}
	return out
}

// cleaned is r as it arrives on screen: view cleaned once, for everything the
// TUI draws itself, and the view the capability returned kept beside it as
// raw.
//
// Two copies, because two different readers. Cleaning at ingress made the
// cell on screen and the value an action used one string, which fixed a row
// action acting on something other than what was shown — by acting on the
// display spelling instead. A key holding a bidi isolate, which i18n stacks
// insert on their own, reached kv.get as its backslash-u spelling, a key
// that does not exist; an edit form prefilled from a note handed its title
// back escaped, so saving without touching it rewrote the note. So a row
// action, a copy and `y` read raw — the record's own value — and the pane
// reads raw too, because cli.Render cleans its own copy and a string is
// cleaned once on its way to the screen, not once per layer. What is left
// for view is the TUI's own drawing around the pane: the meta line's section
// titles, a flashed one-liner.
//
// It is stamped here too, being what every answer goes through as it comes. Without the
// monotonic reading time.Now carries, which stands still while a laptop sleeps: an answer
// left open overnight was then a minute old in the morning.
func (r resultMsg) cleaned() resultMsg {
	r.raw, r.returned, r.drawn = r.view, r.view, &keptDrawing{}
	r.at = time.Now().Round(0)
	r.view = view.MapStrings(r.view, textclean.Terminal)
	return r
}

// warningsBlock renders a page's degradations beneath its content, in the
// same heading-plus-rule grammar the sections themselves use.
//
// renderResult produces the viewport content for the current result at the
// current width; a walked list gets its selected row accented.
func (m *Model) renderResult() {
	// The panel's inside, which a record beside the list narrows.
	if m.width > 0 {
		_, listW, _ := m.inspectLayout()
		m.viewport.SetWidth(listW - 4)
	}
	m.drawnW = m.viewport.Width()
	lines, above := []string{""}, 0
	var marks []cli.Mark
	opts := m.resultOptions()
	switch {
	case m.result.err != nil:
		var said bytes.Buffer
		_ = cli.RenderError(&said, m.result.err, opts)
		lines = strings.Split(said.String(), "\n")
	case m.result.raw != nil:
		if m.result.drawn == nil {
			m.result.drawn = &keptDrawing{}
		}
		lines, marks = m.result.drawn.shown(m.result.raw, opts)
	}
	// Off the lines with the cursor's row in them, and not off the ones kept: a last
	// row whose values end in lines of nothing has the band on those lines while the
	// cursor is on it.
	for len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	m.held, m.placed = nil, nil
	m.lineDrawn = m.resultMeta()
	if meta := m.lineDrawn; meta != "" {
		filter := m.filterLine()
		if filter != "" || m.finding() {
			m.held = m.heldLines()
		}
		lines, above = append(strings.Split(meta+"\n"+filter, "\n"), lines...), metaLines
	}
	m.viewport.SetContentLines(lines)
	if m.result.drawn != nil {
		for _, p := range m.result.drawn.drawing.Pictures {
			p.Line += above
			m.placed = append(m.placed, p)
		}
	}
	m.heads = headingsOf(marks, above)
	if !m.walked() {
		return
	}
	mark, found := m.cursorMark(marks)
	if !found {
		return
	}
	// Keep the selected row in view: the whole of it where it fits, and its
	// first line, below the headings pinned over it, always. A record is its
	// name and every field under it, and the pane stopped as soon as the name
	// reached its last line, which showed the record above with the selected
	// one's fields under the fold.
	row := spanOf(mark, above)
	if m.onRow() && !slices.ContainsFunc(m.heads, func(p pinned) bool { return p.body <= row.first && row.first <= p.end }) {
		m.heads = append(m.heads, pinned{at: row.first, body: row.first + 1, end: row.last, record: true})
	}
	if m.rests() {
		return // on a page nobody has moved in, or turned past the row
	}
	m.viewport.SetYOffset(m.keeping(row, m.viewport.YOffset()))
}

// keepRow scrolls the pane as far as the cursor's row takes to be in view, as every
// drawing of the answer does (renderResult), and leaves it alone where it rests.
func (m *Model) keepRow() {
	if span, found := m.rowSpan(m.resultOptions()); found && m.walked() && !m.rests() {
		m.viewport.SetYOffset(m.keeping(span, m.viewport.YOffset()))
	}
}

// keeping is where the pane goes, from top, for row to be in view.
func (m Model) keeping(row lineSpan, top int) int {
	h := m.viewport.Height()
	switch {
	case row.first < top+len(m.pinnedAt(top)):
		return m.showing(row.first)
	case row.last >= top+h-1:
		to := min(row.last-h+2, m.showing(row.first))
		return max(min(to, m.viewport.TotalLineCount()-h), 0)
	}
	return top
}

// pinned is a run of an answer's lines that the pane draws over its top while
// what it heads is scrolled under it: the lines from at up to body are the
// heading, and body to end, end counted, are what it heads. A grid's headings
// head its rows; the selected record's name heads its fields (record).
//
// **Drawn over the pane, not beside it.** A pane that set the headings above a
// shorter pane would move every line of the answer by their height whenever
// they came and went, and the pane's height is what its pager turns it by
// (pageStep), what a step keeps the cursor in view by, and what the bar is
// measured against (fitResult). Over the pane, the lines they cover are the
// ones scrolled under them, and pageStep counts only the lines under them as the
// room a page has.
type pinned struct {
	at, body, end int
	record        bool
}

// pinnedAt is the lines of the answer the pane draws over its first ones when
// it is scrolled to top, one for each line covered and none where nothing is: the
// lines that say a filter is on (heldLines), then the heading of what is under
// them, once its own first line is above that and while a line of what it heads is
// still under it.
//
// No heading that would leave no line of the pane: a pane of one line under a
// heading of one showed the heading alone, and the row the cursor was on was
// nowhere.
func (m Model) pinnedAt(top int) []int {
	var over []int
	if len(m.held) > 0 && top >= m.held[0] {
		over = slices.Clone(m.held)
	}
	from := top + len(over)
	for _, p := range m.heads {
		if k := p.body - p.at; p.at < from && from+k <= p.end && len(over)+k < m.viewport.Height() {
			for at := p.at; at < p.body; at++ {
				over = append(over, at)
			}
			break
		}
	}
	return over
}

// showing is where to scroll the pane to for line to be the first one under what
// is kept over its top there, or as near above it as that comes: scrolled any
// further, the pane would cover it.
func (m Model) showing(line int) int {
	for top := line; top > 0; top-- {
		if top+len(m.pinnedAt(top)) <= line {
			return top
		}
	}
	return 0
}

// paneView is the pane as it is drawn: the answer from where it is scrolled
// to, with what is kept over its top (pinnedAt) drawn over its first lines. Each
// is the pane's own drawing of that line, so it is padded and styled as it is
// where the answer holds it.
func (m Model) paneView() string {
	body := m.viewport.View()
	over := m.pinnedAt(m.viewport.YOffset())
	if len(over) == 0 && !m.finding() {
		return body
	}
	lines, one := strings.Split(body, "\n"), m.viewport
	one.SetHeight(1)
	for i, at := range over[:min(len(over), len(lines))] {
		one.SetYOffset(at)
		lines[i] = one.View()
	}
	return strings.Join(m.findOver(lines, m.viewport.YOffset(), over), "\n")
}

// resultOptions is how the pane draws the current result.
func (m Model) resultOptions() cli.Options {
	// Fill and Height: the pane, less the meta line over the answer and the
	// line under it, which is what a line chart is drawn to fill. Height only to
	// one that is the whole answer, which is all that is drawn to it: the bar
	// takes a line of the pane and gives it back as the keys in it change, and a
	// long list is not drawn again for that (drawnUnder).
	// Cursor: a list the cursor walks keeps the cells its mark is drawn in
	// before every row, so a row does not move when the cursor comes to it.
	// KeepGrid: and its rows stay a line each however narrow the pane, since
	// any of them is shown whole a key away (bindInspect). Not what a call would
	// do, which is read here before it is confirmed, with no row to open.
	_, listW, _ := m.inspectLayout()
	opts := cli.Options{
		Format: cli.Pretty, Width: max(listW-4, 20), Fill: true,
		Screen: true, Cursor: m.listed(), KeepGrid: m.listed(), Wrap: m.wrap, Folds: m.result.folds,
		ASCII: spelledOut(), Spell: spelledOut(),
	}
	if _, chart := m.result.raw.(view.Chart); chart {
		opts.Height = max(m.viewport.Height()-2, 0)
	}
	if cur, ok := m.cursorIn(m.result.view); ok && m.walked() {
		opts.Highlight = cli.RowMark{Section: cur.section, Row: cur.row + 1}
		if cur.heading {
			opts.Highlight = cli.RowMark{Item: cur.at + 1}
		}
	}
	if o := m.result.lens.order; o.column != "" {
		// The column as the render's own copy names it: o.column is the name
		// as returned, which an order is applied to the answer by (ordered).
		opts.Sorted = cli.SortMark{Section: o.section, Column: textclean.Terminal(o.column), Desc: o.desc}
	}
	opts.Columns = m.result.columns
	opts.Pictures = m.picturesAsked()
	// Said under a table by what the answer holds and not by which of its tables
	// the cursor is in: the line is part of what is drawn, and a drawing that
	// changed with the cursor's table would move the rows under it, which is
	// where the cursor is told to go before it gets there.
	opts.HiddenHint = m.hiddenHint()
	return opts
}

// wrappable reports whether the result on screen holds a table for W to wrap:
// a table's values are the only ones the pane cuts to a line.
func (m Model) wrappable() bool {
	return m.result.raw != nil && len(walkedTables(m.result.raw)) > 0
}

// cursorMark is the mark, in marks, of the row the cursor is on: the first one
// of its section and its row number, as the first list of a key is the one a
// page is walked by (walkedLists). False where the drawing has none, which is
// a list it drew nothing of.
func (m Model) cursorMark(marks []cli.Mark) (cli.Mark, bool) {
	cur, _ := m.cursorIn(m.result.raw)
	return rowMark(marks, cur)
}

// rowMark is cursorMark for the row at cur, or the heading.
func rowMark(marks []cli.Mark, cur rowCursor) (cli.Mark, bool) {
	if cur.heading {
		return headingMark(marks, cur.at)
	}
	for _, mark := range marks {
		if mark.Section == cur.section && mark.Row == cur.row {
			return mark, true
		}
	}
	return cli.Mark{}, false
}

// spanOf is the lines of the answer a mark covers, with above lines held over
// the drawing: the whole of a row of a grid, and the whole of a record, whose
// first line is its name.
func spanOf(mark cli.Mark, above int) lineSpan {
	return lineSpan{mark.Line + above, mark.Line + mark.Lines - 1 + above}
}

// rowSpan is the lines of the answer the cursor's row is drawn on, as the pane
// holds it: below the meta line and the one under it, the lines its mark
// says.
//
// Found in the drawing and not counted, because a row is not always a line: with
// W it is as many as its values wrap to, and a list too narrow for the columns
// asked of it (C) is drawn as records, a block of lines a row (cli's
// prettyRecords). Counted as one line a row, the cursor walked off the bottom of
// the pane while the pane stayed where it was. And asked of the
// marks, which do not depend on the row the drawing highlights (cli.Draw), so
// that the line of a row the cursor has not reached is as near as the line of
// the one it is on.
func (m Model) rowSpan(opts cli.Options) (lineSpan, bool) {
	mark, found := m.cursorMark(m.result.drawn.marksFor(m.result.raw, opts))
	return spanOf(mark, metaLines), found
}

// rowShown says whether the cursor's row is on the pane, by the rule the render
// keeps it there by: below the headings pinned over the pane's top. A record
// whose name is pinned there is not: a page key turns the pane back up to the
// name before it walks to another record.
//
// And above the pane's last line, which the render keeps under the row, except
// where the answer ends there: a grid has no border under its last row, so
// with the pane at the bottom of a list the last row is on the last line, and
// read as off the pane, the wheel and the page keys turned a pane that could
// not move and never walked the cursor back up. Nor where the pane has one line
// left for the answer, which is the row's.
//
// That is where to stop, and not what is on the screen: rowInSight is.
//
// A row the drawing has no mark for is not hidden: there is nothing to bring
// back onto the pane.
func (m Model) rowShown() bool {
	span, found := m.rowSpan(m.resultOptions())
	return !found || m.shows(span)
}

// shows is rowShown for a row drawn on span.
func (m Model) shows(span lineSpan) bool {
	line, top, h := span.first, m.viewport.YOffset(), m.viewport.Height()
	covered := len(m.pinnedAt(top))
	below := top + h - 1
	if m.viewport.AtBottom() || h-covered < 2 {
		below = top + h
	}
	return line >= top+covered && line < below
}

// rowInSight says whether the line the cursor's row is read by, its first, is on
// the screen: on any line of the pane under what is held over its top.
//
// Asked before a row's key acts, and not rowShown, which leaves out the line the
// render keeps under the row. A page that opens at its top with the first row of
// its list on the pane's last line drew that row highlighted, and its key said
// that the row was back on the screen and to press again.
func (m Model) rowInSight() bool {
	span, found := m.rowSpan(m.resultOptions())
	top := m.viewport.YOffset()
	return !found || span.first >= top+len(m.pinnedAt(top)) && span.first < top+m.viewport.Height()
}

// rowCount is the figure for what a table came back with: "N of M rows", M
// being what its producer counted.
//
// A table with rows, no total and a warning is one that could not count what it
// left out, which is how a git log stopped at its limit says the history goes
// on. "20 of 20 rows" beside that warning claims the whole of what the warning
// says is not there, so the figure is "20 rows" and the warning, which the line
// keeps whatever the width, carries the rest. A table with no total and no
// warning is the many that did not count and are whole, and keeps "N of N".
//
// One that says it goes on (view.Table.More) has a plus after what it counted:
// "20+ rows", and "20 of 45+ rows" where it counted some of what it left out.
func rowCount(t view.Table) string {
	n := len(t.Rows)
	switch {
	case t.More && t.Total <= n:
		return fmt.Sprintf("%d+ rows", n)
	case t.More:
		return fmt.Sprintf("%d of %d+ rows", n, t.Total)
	case t.Total == 0 && n > 0 && len(t.Warnings) > 0:
		return format.CountOf(n, "row")
	}
	return fmt.Sprintf("%d of %s", n, format.CountOf(max(t.Total, n), "row"))
}

// seriesCount is the figure for a chart. A heat chart's series are its rows: what a
// person counts in a grid.
func seriesCount(c view.Chart) string {
	if c.Kind == view.ChartHeat {
		return format.CountOf(len(c.Series), "row")
	}
	return fmt.Sprintf("%d series", len(c.Series))
}

// warningsHead is what the line above the fold says of the warnings under
// an answer: "⚠ partial (2 warnings)" when any of them accounts for a part
// that is missing, and "⚠ 2 warnings" when every one sits beside a whole
// answer (view.Error.Advisory). Every warning headed "partial" once, and
// the roster read partial above rows missing nothing whenever a grant was
// bound to a replaced plugin build or a server ran another build of rta —
// the heading a person reads as "you are not looking at all of it", over
// the one screen that answers what an agent may do.
//
// Counted whole either way: the number is how many warnings are under the
// answer, and partial is whether any of them says something is missing.
func warningsHead(warnings []view.Error) string {
	n := len(warnings)
	if n == 0 {
		return ""
	}
	for _, w := range warnings {
		if !w.Advisory {
			return fmt.Sprintf("⚠ partial (%s)", format.CountOf(n, "warning"))
		}
	}
	return "⚠ " + format.CountOf(n, "warning")
}

// pageWarnings collects the warnings of an answer, recursing into nested
// pages: a detail view is sections of sections, so a sensor that failed two
// levels down is exactly as absent as one that failed at the top, and just as
// worth saying out loud. Every other kind carries the same field for the same
// reason, and is as able to be partial inside a section as the page around it.
func pageWarnings(v view.View) []view.Error {
	t, ok := v.(view.Sections)
	if !ok {
		return view.WarningsOf(v)
	}
	out := append([]view.Error(nil), t.Warnings...)
	for _, item := range t.Items {
		out = append(out, pageWarnings(item.View)...)
	}
	return out
}

// flashText condenses an action result into a one-line footer notice.
//
// Only a capability that declares Flash is drawn as itself: a Text that is one line, or
// the first line of a receipt of several (receiptLine). Anything else folds to
// "<capability> done".
//
// The declaration is checked first, because the shape alone is the wrong test: a
// revealed secret is a short Text too, and gating on the shape would have painted it
// onto the list the moment a reveal happened to fit. Flash is a claim about the
// capability — "my result is a confirmation, never the value acted on" — and a Read
// capability cannot make it (Validate refuses), which is what keeps kv.get's answer on
// a page of its own.
func flashText(msg resultMsg) string {
	if msg.cap.Flash {
		var line string
		switch t := msg.view.(type) {
		case view.Text:
			line = t.Body
		case view.KeyValue:
			line = receiptLine(t)
		case view.Sections:
			// The receipt, and then the pages of what was done with it.
			if len(t.Items) > 0 {
				first, _ := t.Items[0].View.(view.KeyValue)
				line = receiptLine(first)
			}
		}
		if line != "" && !strings.Contains(line, "\n") && len(line) <= maxFlashLen {
			return line
		}
	}
	return msg.cap.ID + " done"
}

// receiptLine is the first line of a receipt as the footer says it: what was done, and to
// what, "restarted web-1" or "locked agent claude", where the name of the command and "done"
// left a person who had pressed a key on a row to find out which record that was. Taken from
// what the capability answered and not from what the form meant to ask, so a lock on every
// agent, or one placed on a server, says that.
func receiptLine(kv view.KeyValue) string {
	if len(kv.Pairs) == 0 || kv.IsRedacted(kv.Pairs[0].Key) || strings.TrimSpace(kv.Pairs[0].Value) == "" {
		return ""
	}
	return kv.Pairs[0].Key + " " + kv.Pairs[0].Value
}

// maxFlashLen bounds a flashed one-liner. Generous for an ordinary
// confirmation ("copied gh-token to the clipboard"), tight enough that a
// capability whose Text result turns out to hold something longer — a
// value, not a verdict — cannot fill the footer with it.
const maxFlashLen = 120

// toggleOn reports what a toggle is currently showing, which is not always
// what its field holds: runCmd turns `detail` on for a Detailed capability
// when nobody said otherwise, so an unset field is already on screen as on.
// Reading the raw map instead put an unticked box under a page that was
// plainly detailed, and spent the first press of D setting true on something
// that was already true — a keystroke whose entire effect was the tick mark
// appearing.
func (m Model) toggleOn(t viewToggle) bool {
	if on, given := m.lastValues[t.field].(bool); given {
		return on
	}
	return t.field == "detail" && m.current.Detailed
}

// toggleView re-runs the current view with one input flipped. The trail
// remembers the new values, so an action launched from here comes back to the
// list as the user left it rather than as it was first opened.
func (m Model) toggleView(t viewToggle) (tea.Model, tea.Cmd) {
	values := map[string]any{}
	for k, v := range m.lastValues {
		values[k] = v
	}
	values[t.field] = !m.toggleOn(t)
	m.lastValues = values
	if len(m.trail) > 0 {
		m.trail[len(m.trail)-1].values = values
	}
	m.toFirstRow()
	return m, m.runAgain(values)
}

// selectedAction finds a tile action of the selected tile bound to key.
// "enter" specs are excluded: enter opens the tile itself.
func (m Model) selectedAction(key string) (capAction, bool) {
	if m.selected < 0 || m.selected >= len(m.tiles) || key == "enter" {
		return capAction{}, false
	}
	for _, a := range m.tiles[m.selected].actions {
		if a.key == key {
			return a, true
		}
	}
	return capAction{}, false
}

// runAction executes an action of the current view. The identity of the
// record it acts on comes from the selected row, from the record the page is
// already about, or from nowhere at all (add). Mutations reload the view
// afterwards; anything still missing — edit content, a destructive
// confirmation — opens a form first.
func (m Model) runAction(a capAction, at rowCursor) (tea.Model, tea.Cmd) {
	if a.src.picks() && at.heading {
		m.refuse(headingRefusal(a, at))
		return m, nil
	}
	// The row an action acts on is one on screen. On a page with more than a
	// pane beyond its list the pager carries the pane past the list (turn),
	// and the cursor's row off it; an action pressed there acted on a row
	// nobody could see, which on the grant roster is x revoking a grant at
	// once. So the press brings the row back, and the next one acts on it.
	// The record beside the list, or over it, shows the row wherever the list
	// is scrolled to.
	if a.src.picks() && m.mode == modeResult && m.walked() && !m.rowInSight() && !m.inspecting() {
		m.attend()
		m.renderResult()
		if !m.came.IsZero() {
			m.came = keysClock()
		}
		m.guide(fmt.Sprintf("%s acts on the highlighted %s, back on screen now — press %s again", a.named(), a.src.line(), a.pressed()))
		return m, nil
	}
	if where, ok := m.follows(a); !ok {
		m.refuse(a.cap.ID + " acts on this machine only, and these " + a.src.line() + "s are " + where + "'s")
		return m, nil
	}
	if why := m.justCame(a); why != "" {
		m.sayWhole(why)
		return m, nil
	}
	base, missing, ok := m.actionSeed(a, at)
	if !ok {
		switch {
		case missing.page && missing.masked:
			m.refuse(fmt.Sprintf("this page masks its %s, and %s reads nothing masked", missing.column, a.label))
		case missing.masked:
			m.refuse(fmt.Sprintf("this row's %s is masked, and %s reads nothing masked", missing.column, a.label))
		case missing.page && missing.escaped:
			m.refuse(fmt.Sprintf("this page shows its %s escaped, and sent no name to %s with it", missing.column, a.label))
		case missing.escaped:
			m.refuse(fmt.Sprintf("this row's %s is shown escaped, and the list sent no name to %s with it", missing.column, a.label))
		case missing.garbled && missing.page:
			m.refuse(fmt.Sprintf("this page's %s does not read as what %s takes", missing.column, a.label))
		case missing.garbled:
			m.refuse(fmt.Sprintf("this row's %s does not read as what %s takes", missing.column, a.label))
		case missing.page:
			m.refuse(fmt.Sprintf("this page shows no %s to %s", missing.column, a.label))
		case missing.column != "":
			m.refuse(fmt.Sprintf("this %s has no %s to %s", a.src.line(), missing.column, a.label))
		case a.src.picks() && at.stops() == 0 && m.filtered():
			m.refuse(fmt.Sprintf("%s acts on a highlighted %s, and the filter shows none — esc clears the filter", a.named(), a.src.line()))
		case a.section != "" && at.stops() == 0:
			m.refuse(m.noRowSaid(a))
		case a.src.picks() && at.stops() == 0:
			// A page with no row has nothing for a row's key to act on, and
			// the press was dropped without a word: x on the grant page,
			// which draws the grants in a section of their own, did nothing
			// a person could see. It says so, and the footer, which leaves a
			// row action off such a page, agrees with it.
			m.refuse(fmt.Sprintf("%s acts on a highlighted %s of a %s, and this page has none — "+
				"it is on the %s's own screen", a.named(), a.src.line(), a.src.list(), a.src.list()))
		}
		return m, nil
	}
	if a.allowsCall() {
		return m.allowCall(a, base, missing, at)
	}
	a, outside := m.putBeneath(a, base)
	if outside != "" {
		m.refuse(outside)
		return m, nil
	}
	a.said = a.saidByRow(at)
	if nm, cmd, answered := m.answer(a, base); answered {
		return nm, cmd
	}
	if a.cap.ID == lockCapability {
		a.asked = m.whoAsked(a, at)
	}
	a.unread = missing != (seedGap{})
	next, cmd := m.runSeeded(a, base)
	if form, ok := next.(Model); ok && a.unread && form.mode == modeForm {
		form.guide(missing.leftToABox())
		return form, cmd
	}
	return next, cmd
}

// runSeeded is the rest of an action once the record it acts on is known: what
// the form opens with, whether it opens at all, and the run. Split from
// runAction so that a one-key answer can arm itself on the record it was
// pressed on and run on that one later, whatever the list under it has become
// by then.
func (m Model) runSeeded(a capAction, base map[string]any) (tea.Model, tea.Cmd) {
	// As it was before any of this, for a key that only asks yet.
	was, pressed := m, maps.Clone(base)
	// What the action opens is the capability without the inputs that point
	// it at another machine — see hereOnly — unless the view it was pressed
	// in was itself pointed at one.
	//
	// That exception is the whole of a real bug. A listing run with
	// `--server prod` has rows that are prod's state, and hereOnly used to
	// drop the aim from the action launched off one of them: `x` on a row of
	// `lock list --server prod` ran `lock rm` *here*, on the kind and name
	// the row seeded, with no form and no confirmation — lock.rm is Write
	// rather than Destructive, and the row supplies both inputs hereOnly
	// left, so fieldsAfter came back empty and startRun fired on one
	// keypress. So a remote server chose which local principal an operator
	// unlocked. The same shape reached grant.revoke from grant.list, and
	// agent.approve/agent.deny from agent.pending. The `profile` case just
	// below is this bug already found once and fixed for one input: "the row
	// identity from one connection, the call aimed at another".
	//
	// The aim travels, and the passphrase deliberately does not. Leaving the
	// secret unseeded keeps it in fieldsAfter, so the form opens and a signed
	// write to another machine is something the operator authorises, rather
	// than something one keypress does with a passphrase that was typed to
	// read a list.
	cap := a.cap
	aim := m.aimedElsewhere(cap)
	if len(aim) > 0 && (a.confirm || a.bare && cap.Safety != plugin.Read) {
		// A call to another machine is signed, and what unlocks the signature is a box.
		a.bare, a.confirm = false, false
	}
	if len(aim) == 0 {
		cap.Inputs = hereOnly(cap.Inputs)
	}
	switch {
	case a.awhile:
		cap.Inputs = awhileInputs(guardIdle(cap))
	case len(aim) > 0 && (cap.ID == approveCapability || cap.ID == denyCapability):
		cap.Inputs = signedInputs(cap.Inputs)
	default:
		cap.Inputs = guardIdle(cap)
	}
	cap.Inputs = m.grantNotes(cap, base)
	cap.Inputs = lockChoices(cap, base, a.asked)
	for name, v := range aim {
		base[name] = v
	}
	// Read before the profile and the store's session answer for boxes of their own,
	// which say how the call gets there and not which record it is for.
	about := aboutRecord(a, cap, base)
	// Safety != Read is the wrong proxy on its own: kv.get is Write for what
	// it discloses, not because it changes anything, and refreshPending
	// existing at all is "a mutation happened, reload the list it came
	// from" — which kv.get is not. Left as Safety alone, its result took the
	// flash-and-reload branch in tui.go's resultMsg handler: the value
	// became the flash text, painted onto the list pane instead of arriving
	// on its own result page the way kv.list's own comment promises. Flash
	// is the declaration's word for it: a mutation that answers with a
	// confirmation flashes and reloads, and anything else — a reveal, a
	// result somebody has to read — gets its own page.
	m.refreshPending = cap.Safety != plugin.Read && cap.Flash
	// Removing the very record this page is about destroys the page: the
	// reload afterwards has to land one level further back.
	m.subjectGone = a.src == srcSelf && cap.Safety == plugin.Destructive
	m.below = a.src.picks() && m.isTop(cap)
	m.opening = a.src != srcNone
	// Read before m.current moves: an action carries on from the view it was
	// pressed in, so the form has to open on that view's inputs and not on
	// the declared defaults of the capability replacing it.
	page, onScreen := m.current, m.continuing(cap)
	prev := over(over(m.suggested(cap), a.leftOpen(onScreen)), a.boxed)
	if a.awhile {
		prev = over(map[string]any{ttlInput: awhileTTL}, prev)
	}
	// The environment travels with it, and it is not one of those inputs:
	// `profile` is reserved on a capability a profile can fill, so `asked`
	// filters it out by construction. Without this, a row from a listing run
	// against prod opened its removal form on whatever happened to be switched
	// on — the row identity from one connection, the call aimed at another —
	// and the non-form branch below erased the answer from lastValues as well,
	// re-aiming the next `r` too.
	if plugin.Profilable(cap) {
		if picked, ok := m.lastValues[profileInput]; ok {
			base[profileInput] = picked
		}
	}
	m.current = cap
	// The store session answers the unlock pair before the form question is
	// asked, so a kv action in an already-unlocked TUI runs where it used
	// to open a form holding nothing but the passphrase box. Disclosing
	// capabilities are left out inside — see kvsession.go.
	base = withStoreSession(cap, base)
	// The connection travels as well, for the reason the aim and the profile
	// do: the rows on screen are the records of the server the view was read
	// from. A list whose form was given another url than the configuration's,
	// or a tile whose inputs name one, opened its rows on the configured
	// server instead, because an action that runs without its form runs on
	// what the row held and the configuration fills the rest: enter on
	// `default` in a vault overview read from B fetched A's policy of that
	// name, under a title that does not say which server it came from. The
	// call's own inputs travel by the rule beside it (goesAlong), and neither
	// replaces what the action already holds.
	//
	// A credential the view was given travels with its server or not at all.
	// The server alone would hand the credential the environment supplies to
	// the server that was typed: a call the list never made, the credential
	// of one server sent to another. So a read takes the pair, the list's own
	// connection again, under the discipline the store session's passphrase
	// keeps (kvsession.go): a caller value at the run, refused by
	// recent.Record, and stripped before it could seed a form. A write does
	// not: a credential typed to read a list is not authority for a change,
	// which is the passphrase's rule above and the reason the session stops
	// short of a reveal, so the write opens on its form with the server in
	// its box, and the person answers for what it sends.
	given, credential := connectionGiven(cap, onScreen, base)
	if credential && cap.Safety != plugin.Read {
		return m.startFormOf(a, cap, base, prev, about)
	}
	along, asked := m.goesAlong(a, cap, page, onScreen, base)
	given = over(m.signedAs(cap, aim), over(along, given))
	// A bare action waives only the optional-field form — never the
	// destructive gate, which is the confirmation screen and is reached
	// whether or not a form came first: with inputs still to ask, the form
	// collects them and hands over; with nothing left to ask, the screen
	// opens directly on what the call would do.
	//
	// The connection goes into base only on the way to a run. A form shows it
	// in its boxes instead, from prev, where it can be read and changed. Laid
	// on a copy, for withStoreSession's reason: base can be a row's identity
	// that the view keeps. connectionGiven never names what base holds, so
	// the row's keys stand either way.
	//
	// Nor does a place the view on screen named by itself run (putBeneath), or a call
	// that would leave out what only a person gives (goesAlong) or what the row shows and
	// could not say (capAction.unread): the form says where the key goes before it goes
	// there. A read that needs nothing more ran without it, so enter on the web-1 of a
	// namespace shown escaped opened the web-1 of the default one. Nor a call that destroys
	// something, where its page could not be read for a yes (pageFallsShort).
	if len(a.boxed) > 0 || asked || a.unread || a.bare && m.pageFallsShort(cap, base, given) {
		a.bare = false
	} else if a.bare {
		more := len(fieldsAfter(cap, base)) > 0
		base = over(base, given)
		if a.confirm && !a.sure {
			return was.asks(a, cap, pressed, base, more), nil
		}
	} else if values, quick := m.quickRunFrom(cap, over(base, given)); quick && !a.foreign() {
		base, a.bare = values, true
	}
	if !a.bare && len(fieldsAfter(cap, base)) > 0 {
		return m.startFormOf(a, cap, base, prev, about)
	}
	if cap.Safety == plugin.Destructive {
		return m, m.startConfirm(cap, base)
	}
	if a.foreign() && !a.sure {
		return was.asks(a, cap, pressed, base, false), nil
	}
	if why := m.unread(cap); why != "" {
		was.said = ""
		was.sayWhole(why)
		return was, nil
	}
	m = m.decided(cap)
	m.lastValues, m.lastYes = base, false
	return m, m.startRun(cap, base, false)
}

// aimedElsewhere are the values that point the view on screen at another
// machine, read off the call that produced it — `server` on the lock, grant
// and agent listings, which all spell it the same way.
//
// Empty for a listing of this machine's own state, which is what keeps
// hereOnly's shape for the common case: an action off a local queue does not
// grow a box for a server nobody named.
func (m Model) aimedElsewhere(cap plugin.Capability) map[string]any {
	aim := map[string]any{}
	for _, f := range cap.Inputs {
		if !f.Remote {
			continue
		}
		v, ok := m.lastValues[f.Name]
		if !ok {
			continue
		}
		if s, isString := v.(string); isString && s == "" {
			continue
		}
		aim[f.Name] = v
	}
	return aim
}

// signedAs is the secret that opened the server which aim points c at, as the view on screen was
// given it, for a read of the same server: its queue was read with that, and enter on one of the
// calls went out with nothing to sign it and was refused. Never for a write, which the person
// signs for by itself (runSeeded).
func (m Model) signedAs(c plugin.Capability, aim map[string]any) map[string]any {
	if c.Safety != plugin.Read {
		return nil
	}
	var given map[string]any
	for _, f := range c.Inputs {
		_, aimed := aim[f.With]
		v, _ := m.lastValues[f.Name].(string)
		if !aimed || !f.Type.Sensitive() || v == "" {
			continue
		}
		if given == nil {
			given = map[string]any{}
		}
		given[f.Name] = v
	}
	return given
}

// connectionGiven is what the view on screen was given (onScreen, read by
// continuing) that is part of the connection c is aimed at, less what base
// already answers, and whether a credential is among it.
//
// An empty value is skipped, as aimedElsewhere skips one: it names no server,
// and a credential box nobody filled is no credential to carry or ask about.
func connectionGiven(c plugin.Capability, onScreen, base map[string]any) (map[string]any, bool) {
	var given map[string]any
	credential := false
	for _, f := range c.Inputs {
		v, ok := onScreen[f.Name]
		if !ok || !inputgroup.Connection(c, f) {
			continue
		}
		if _, held := base[f.Name]; held {
			continue
		}
		if s, isString := v.(string); isString && s == "" {
			continue
		}
		if given == nil {
			given = map[string]any{}
		}
		given[f.Name] = v
		credential = credential || f.Type.Sensitive()
	}
	return given, credential
}

// follows reports whether a can go where the view it is pressed in was
// aimed, and names that place when it cannot: the aim travels to an action
// only through an input of its own (aimedElsewhere), and one without that
// input runs here. The rows of `grant list --server lab` are lab's, and n
// on one opened grant.renew, which takes no server, on this machine's
// grants of the same name — an extension, on a machine the row was never
// about. Such an action is not offered on a view aimed elsewhere
// (offeredActions), and pressed anyway it says why and opens nothing.
func (m Model) follows(a capAction) (string, bool) {
	carried := m.aimedElsewhere(a.cap)
	for name, v := range m.aimedElsewhere(m.current) {
		if _, ok := carried[name]; !ok {
			return fmt.Sprint(v), false
		}
	}
	return "", true
}

// hereOnly drops the inputs that point a call at another machine, and the
// ones only read beside them, from a form an action opens: the queue under
// the cursor is this machine's, so a box for the server it might instead be
// parked on is a box for a different call. Typing the capability's name in
// the catalogue still offers every input.
func hereOnly(fields []plugin.Field) []plugin.Field {
	remote := map[string]bool{}
	for _, f := range fields {
		if f.Remote {
			remote[f.Name] = true
		}
	}
	if len(remote) == 0 {
		return fields
	}
	out := make([]plugin.Field, 0, len(fields))
	for _, f := range fields {
		if remote[f.Name] || remote[f.With] {
			continue
		}
		out = append(out, f)
	}
	return out
}

// editable is whether e has a box worth opening over the result of c. An input
// that only points the call at another machine, and one read only beside it,
// is not one on a view of this machine: the queue's only inputs are the server
// it might be parked on and the passphrase that signs for it, and e on the
// queue opened a form asking which other machine's queue to show instead.
// Typing the capability in the search bar still offers every input. On a view
// already aimed elsewhere, the box that aimed it is the one to edit.
func (m Model) editable(c plugin.Capability) bool {
	return c.Run != nil && (len(hereOnly(c.Inputs)) > 0 || len(m.aimedElsewhere(c)) > 0)
}

// actionSeed is the identity an action acts on, read from the row at (the one
// under the cursor, in the list it is in), from the record the page is
// already about, or from nowhere at all (add).
// ok is false when the screen has nothing to act on, and missing then names
// the column of the row that could not serve as the record's identity, or
// no column when the reason is not one cell. With ok, missing names a cell that holds
// something and could not be read: the call is then made from a form (capAction.unread).
//
// **missing, because a row that names no record used to do nothing.** A dash
// or a word in a number column failed to parse, this returned false, and
// runAction returned without a word: enter on such a row was a key that did
// not work. A bare action on an empty identity ran instead, and the target
// refused it for an input the person was never shown a box for. Both now
// stop at the row, which says which of its cells it lacks.
func (m Model) actionSeed(a capAction, at rowCursor) (base map[string]any, missing seedGap, ok bool) {
	var left seedGap
	leave := func(gap seedGap) { left = cmp.Or(left, gap) }
	tbl := at.table
	base = map[string]any{}
	keys, _ := keyFields(a.cap)
	// What the page gives of the record is no line's to say.
	for _, f := range a.cap.Inputs {
		if a.seed[f.Name] != plugin.FromPage {
			continue
		}
		keys = slices.DeleteFunc(keys, func(k plugin.Field) bool { return k.Name == f.Name })
		if v := m.result.pageOf[f.Name]; says(v) {
			base[f.Name] = v
		} else if a.bare {
			return nil, seedGap{column: f.Name, page: true}, false
		}
	}
	switch a.src {
	case srcRow:
		// A row names one record, so the first positional identifies it even
		// when the capability does not insist on one: `grant revoke` accepts
		// --all instead of a target, which does not make the target any less
		// the thing a row is about.
		if len(keys) == 0 {
			keys = a.place()
		}
		keys = append(keys, seededFlags(a, true)...)
		// The optional flags Seed names a column for, where the target takes nothing else
		// that says which record: then they are what the row is about, and one the row does
		// not hold stops the key. The call would run without it, and be about another record.
		byFlag := len(keys) == 0
		if byFlag {
			keys = seededFlags(a, false)
		}
		if len(tbl.Rows) == 0 || len(keys) == 0 {
			return nil, seedGap{}, false
		}
		r := min(max(at.row, 0), len(tbl.Rows)-1)
		row := tbl.Rows[r]
		if len(row) == 0 {
			return nil, seedGap{}, false
		}
		// Every key input a column is named for, and the first column for
		// the first key otherwise. A record is not always one value: a lock
		// is a kind and a name, and a row that carries both should not open
		// a form asking for the half it is already showing. A seeded key
		// reads its own column, and is left for the form when the row has
		// none: the first column is an id, and an id is the wrong lock name.
		// A bare action has no form to leave it to, so an identity the row
		// does not hold stops it here, and so does one it shows escaped.
		for i, f := range keys {
			column := a.seed[f.Name]
			var col int
			switch {
			case column != "":
				col = columnNamed(tbl, row, column)
			default:
				column = f.Name
				if col = columnNamed(tbl, row, column); col < 0 && i == 0 && len(tbl.Columns) > 0 {
					col, column = 0, tbl.Columns[0].Name
				}
			}
			column = columnSpelled(tbl, column)
			raw, escaped := keyCell(tbl, r, col)
			masked := maskedCell(tbl, col)
			if unread := escaped || masked; unread || col < 0 || namesNone(tbl, r, col) {
				gap := seedGap{column: column, escaped: escaped, masked: masked}
				if a.bare || byFlag {
					return nil, gap, false
				}
				if unread {
					leave(gap)
				}
				continue
			}
			v, err := rowKey(f, raw)
			if err != nil {
				return nil, seedGap{column: column, garbled: true}, false
			}
			base[f.Name] = v
		}
		// And every other input the row shows a column for: a grant row
		// carries its record, agent and profile, and `x` on one of two
		// note.rm rows used to revoke both because only the target seeded.
		// The boxes still open for anything a person would change; these
		// fill them with what the row already says.
		//
		// An input Seed maps reads the column it names and no other: the
		// mapping says the column of its own name is not it.
		//
		// A cell that holds something a key cannot read leaves its box for the
		// form, and stops a key that has no form to leave it to, as the
		// identity does above. Left out, the call went without it: the line
		// asked about web-1 on a row that says shop, and the yes restarted
		// web-1 in no namespace, which is whatever the target takes for none.
		for _, f := range a.cap.Inputs {
			if _, done := base[f.Name]; done || !f.Seedable() {
				continue
			}
			column, col := a.columnFor(f, tbl, row)
			if col < 0 {
				continue
			}
			v, gap := a.besideCell(f, tbl, r, col)
			if gap.column = columnSpelled(tbl, column); gap != (seedGap{column: gap.column}) {
				if a.bare {
					return nil, gap, false
				}
				leave(gap)
				continue
			}
			if v != nil {
				base[f.Name] = v
			}
		}
		// A row on the roster is one grant, and the cells it leaves empty —
		// a record drawn "any", a profile or an agent drawn as a dash —
		// mean the grant naming none. Left out of a revoke or a renew, they
		// meant every one: x and n on a row naming no record acted on every
		// grant for its target and agent, and a renewal extended grants the
		// row never pointed at. The target's exact switch makes the row's
		// cells name it alone. Not set when a cell could not be read back:
		// its box is left for the form, and exact would read an empty box
		// as none rather than as the grant the row shows.
		if in := rowNamesOne[a.from]; in != "" && left == (seedGap{}) && hasBoolInput(a.cap, in) {
			base[in] = true
		}
	case srcNode:
		// What the tree's capability calls the node, for the input its target takes
		// by its place, whether the target insists on one or not: a node has one
		// name and nothing else to read (plugin.ActionNode).
		keys := a.place()
		if ref := at.ref(); ref != "" && len(keys) > 0 {
			v, err := rowKey(keys[0], ref)
			if err != nil {
				return nil, seedGap{column: keys[0].Name}, false
			}
			base[keys[0].Name] = v
			break
		}
		return nil, seedGap{}, false
	case srcSelf:
		// The page already knows its subject: a seeded key from the line the
		// page shows under that name, the rest from the identity it ran with.
		// The first positional stands in when none is required, as on a row:
		// `lock add` takes its agent or --all, and the agent's own page still
		// names the agent. It seeds what the page knows and requires nothing.
		// A required flag Seed names is read the same way, and a bare action
		// needs it as it needs the key (plugin.Action.Bare).
		seedKeys := keys
		if len(seedKeys) == 0 {
			seedKeys = firstPositional(a.cap)
		}
		flags := seededFlags(a, true)
		seedKeys = append(seedKeys[:len(seedKeys):len(seedKeys)], flags...)
		record := pageRecord(m.result.raw)
		unread := map[string]seedGap{}
		for _, f := range seedKeys {
			if key := a.seed[f.Name]; key != "" {
				raw, why := pageLine(record, key)
				if why != (seedGap{}) {
					unread[f.Name] = why
					continue
				}
				if raw != "" {
					v, err := rowKey(f, raw)
					if err != nil {
						unread[f.Name] = seedGap{garbled: true}
						continue
					}
					base[f.Name] = v
				}
			}
		}
		for _, f := range seedKeys {
			if _, done := base[f.Name]; done {
				continue
			}
			if v, ok := m.lastValues[f.Name]; ok {
				base[f.Name] = carried(f, v)
			}
		}
		need := keys
		if a.bare {
			need = append(need[:len(need):len(need)], flags...)
		}
		for _, f := range need {
			if _, done := base[f.Name]; !done {
				gap := unread[f.Name]
				gap.column, gap.page = cmp.Or(a.seed[f.Name], f.Name), true
				return nil, gap, false
			}
		}
		// And every other input Seed names a line for, as on a row: the page need not have
		// the line, and one that holds nothing leaves its box to the person. One that holds
		// what a key cannot read stops a key with no box, as a row's cell does.
		for _, f := range a.cap.Inputs {
			if _, done := base[f.Name]; done || a.seed[f.Name] == "" || !f.Seedable() {
				continue
			}
			raw, gap := pageLine(record, a.seed[f.Name])
			if gap == (seedGap{}) {
				if cli.NoValue(raw) {
					continue
				}
				v, err := rowKey(f, raw)
				if err == nil {
					base[f.Name] = v
					continue
				}
				gap.garbled = true
			}
			gap.column, gap.page = a.seed[f.Name], true
			if a.bare {
				return nil, gap, false
			}
			leave(gap)
		}
	}
	return base, left, true
}

// besideCell is what row r's cell in column col gives the input f, which is not the one the
// row is known by: nil for a cell that names none, and with gap for one that holds something
// a key cannot read, whose column the caller names.
//
// A cell cellReader reads is the value it is drawn from, exactly, or a gap.
func (a capAction) besideCell(f plugin.Field, tbl view.Table, r, col int) (v any, gap seedGap) {
	if maskedCell(tbl, col) {
		return nil, seedGap{masked: true}
	}
	if read := cellReader[a.from][strings.ToLower(tbl.Columns[col].Name)]; read != nil {
		value, ok := read(tbl.Rows[r][col])
		if !ok || value == "" {
			return nil, seedGap{garbled: !ok}
		}
		return value, seedGap{}
	}
	raw, escaped := keyCell(tbl, r, col)
	if escaped || namesNone(tbl, r, col) {
		return nil, seedGap{escaped: escaped}
	}
	v, err := rowKey(f, raw)
	if err != nil {
		return nil, seedGap{garbled: true}
	}
	return v, seedGap{}
}

// columnFor is the column of row that an input of a's target is read from, and its place,
// or -1 where the row has none: the one Seed maps it to and no other, or the one of its
// own name, or of the word a list shows it under (columnAlias).
func (a capAction) columnFor(f plugin.Field, tbl view.Table, row []string) (column string, col int) {
	if column = a.seed[f.Name]; column != "" {
		return column, columnNamed(tbl, row, column)
	}
	if col = columnNamed(tbl, row, f.Name); col >= 0 {
		return f.Name, col
	}
	column = columnAlias[f.Name]
	return column, columnNamed(tbl, row, column)
}

// seededFlags are the required inputs of a's target that are not positional
// and that Seed names a column or a line for: with the positional identity,
// the record a key acts on (plugin.Action.Bare).
func seededFlags(a capAction, required bool) []plugin.Field {
	var out []plugin.Field
	for _, f := range a.cap.Inputs {
		if column := a.seed[f.Name]; f.Required == required && !f.Positional && f.Seedable() &&
			column != "" && column != plugin.FromPage && column != plugin.NoColumn {
			out = append(out, f)
		}
	}
	return out
}

// seedGap is the cell of a row that could not serve as the record's
// identity: its column, as the table spells it, and whether the row shows it
// escaped — a name drawn quoted with no name beside it to act on — or masked,
// rather than not at all; or the line of a record's page that could not (page).
type seedGap struct {
	column  string
	escaped bool
	masked  bool
	// garbled is a cell that does not read as the value its input takes: a word where the
	// input is a number.
	garbled bool
	// page is a record's own page lacking the line column names, where the
	// rest is a row lacking a cell. Without it a key on the page that could
	// not say what it acts on did nothing at all, and said nothing either.
	page bool
}

// leftToABox is what the form opened for want of this cell says of it.
func (g seedGap) leftToABox() string {
	why := " does not read as what its box takes"
	switch {
	case g.escaped:
		why = " is shown escaped, and no name was sent with it"
	case g.masked:
		why = " is masked, and nothing masked is read"
	}
	return g.column + why + " — look over its box"
}

// columnSpelled is name as tbl spells its column — cellNamed matches without
// regard to case, and a refusal quotes the heading the person reads — or name
// itself where tbl has no such column.
func columnSpelled(tbl view.Table, name string) string {
	for _, c := range tbl.Columns {
		if strings.EqualFold(c.Name, name) {
			return c.Name
		}
	}
	return name
}

// carried is a value the page ran with, in the type of the input it fills on
// the capability a key opens. A note's page takes its id as a number, and the
// verbs on that note take one id or several as text, which is what a row's cell
// already gives them (rowKey): the number would be refused as no list.
func carried(f plugin.Field, v any) any {
	if f.Type != plugin.StringSlice {
		return v
	}
	switch v.(type) {
	case string, []string:
		return v
	}
	return fmt.Sprint(v)
}

// pageRecord is the pairs that say what the page v is about: v itself, or the first of its
// sections, which is the record in the page of one that has more to show than pairs. Never a
// later one. It holds what the record carries, the arguments of a waiting call for one, and
// the agent that made the call chose every name and value there.
func pageRecord(v view.View) view.KeyValue {
	if page, ok := v.(view.Sections); ok && len(page.Items) > 0 {
		v = page.Items[0].View
	}
	record, _ := v.(view.KeyValue)
	return record
}

// pageLine is the line of a record's page named key as a key reads it, and why it is not
// read where it is not: a line the page masks, or one that is a name drawn quoted.
//
// **Masked is not to be read.** The page draws the mask and holds the value, and a key
// that read it put it in the clear on the line that asks about the call, and in the title
// of the form it opened: the page said `Join key ••••••` above `restart web-1 (note
// hunter2)`.
//
// **Nor is a drawing**, by seedCell's rule for a row. A page has no value beside a line, so
// a name that does not read as itself is sent drawn, quoted and spelled out, and read back
// as that drawing the key acted on a namespace named with the quotation marks and the
// backslash in it, which nobody has. Whatever a list would draw as it is reads, a sentence
// with spaces in it included.
func pageLine(kv view.KeyValue, key string) (raw string, unread seedGap) {
	for _, p := range kv.Pairs {
		if !strings.EqualFold(p.Key, key) {
			continue
		}
		raw = strings.TrimSpace(p.Value)
		switch {
		case kv.IsRedacted(p.Key):
			return "", seedGap{masked: true}
		case !cli.NoValue(raw) && textclean.Name(raw) != raw, lostCharacter(raw):
			return "", seedGap{escaped: true}
		}
		return raw, seedGap{}
	}
	return "", seedGap{}
}

// maskedCell reports whether the cells of column col are masked, which a key reads none
// of, for pageLine's reason.
func maskedCell(tbl view.Table, col int) bool {
	return col >= 0 && col < len(tbl.Columns) && tbl.IsRedacted(tbl.Columns[col].Name)
}

// rowKey parses the selected row's identity cell to the key field's type.
// columnNamed finds the row's column whose header matches an input's name,
// case-insensitively — the convention that lets a producer mark which column
// is which identity without a second declaration. columnAlias maps an input
// to the column that shows it under another word: a grant's scope is its
// "Record" on screen, because that is what a person reads it as.
var columnAlias = map[string]string{"scope": "record"}

// cellReader reads a cell drawn for a person back into the value it shows,
// for the columns whose cells are not the value: a grant row's Record says
// "any" for a grant naming no record, "prod/ (all)" for a folder and a
// padded record quoted, and its Profile marks a connection repointed since
// issue. Seeded as drawn, x and n on such a row named a record or a
// connection no grant holds — or a grant on a key literally named any — so
// the revoke or renew they opened took back or extended another grant, or
// none. The readings are internal/grant's, beside the drawing they invert.
//
// Keyed by the capability that drew the table, because each reading is that
// drawing's inverse and nobody else's. A plugin's table may carry a Record
// or a Profile column of its own, where "any" is a record and a dash means
// none; read as the roster, its dash would seed a record named with a dash
// and its "any" no record at all.
var cellReader = map[string]map[string]func(string) (string, bool){
	"grant.list": {
		"record":  grant.RecordOfRoster,
		"profile": grant.ProfileOfRoster,
	},
}

// rowNamesOne is, by the capability that drew the table, the switch of an
// action's target that makes a row's cells name one record exactly — the
// roster's cellReader's companion, keyed the same way and for its reason: a
// row of another capability's table names what its own cells say.
var rowNamesOne = map[string]string{"grant.list": "exact"}

// hasBoolInput reports whether c declares a Bool input named name.
func hasBoolInput(c plugin.Capability, name string) bool {
	for _, f := range c.Inputs {
		if f.Name == name && f.Type == plugin.Bool {
			return true
		}
	}
	return false
}

// columnNamed is the index of the column whose header matches name, among the
// ones row reaches, or -1 where there is none.
func columnNamed(tbl view.Table, row []string, name string) int {
	if name == "" {
		return -1
	}
	for i, c := range tbl.Columns {
		if i < len(row) && strings.EqualFold(c.Name, name) {
			return i
		}
	}
	return -1
}

// seedCell is row i's cell in column col as an action reads it: a name
// column's (view.KindName) the name itself, and any other column's the text
// it shows.
//
// **A name, because its text is a drawing.** A name that does not read as
// itself is drawn quoted — `"a\nb"` for a key holding a line break — and
// seeded as drawn, the action was handed that spelling: a key nobody stored,
// or one somebody stored to be found that way, for x on the row to remove.
// So the name is the cell's value (Table.Value), and its text only where the
// text is the name as a list draws it. escaped is a name with neither: drawn
// quoted and sent with no value, which happens to a name that is not UTF-8,
// since no value can carry it. Read back, it would be a guess, which is the
// bug; the caller refuses or leaves the box to the person instead.
//
// **The text, everywhere else.** A status's value is its grade, a size's its
// bytes: readings of the cell for a program, not the record's
// identity, which is what the row shows. The roster's columns are read by
// cellReader before this is asked.
func seedCell(tbl view.Table, i, col int) (cell string, escaped bool) {
	if i < 0 || i >= len(tbl.Rows) || col < 0 || col >= len(tbl.Rows[i]) {
		return "", false
	}
	text := tbl.Rows[i][col]
	if col >= len(tbl.Columns) || tbl.Columns[col].Kind != view.KindName {
		return text, false
	}
	if v := tbl.Value(i, col); v != "" {
		return v, false
	}
	if cli.NoValue(text) || textclean.Name(text) == text {
		return text, false
	}
	return "", true
}

// keyCell is seedCell for a key that acts on the row: a cell with a character lost in it is
// no name either, in a column of any kind.
//
// U+FFFD is what stands in a plugin's answer for a byte that is not text (pkg/sdk/wire), and
// nothing says which byte it was. Taken for the name, the key acted on whatever is really
// called that.
func keyCell(tbl view.Table, i, col int) (cell string, escaped bool) {
	cell, escaped = seedCell(tbl, i, col)
	if !lostCharacter(cell) || tbl.Value(i, col) == cell {
		return cell, escaped
	}
	return "", true
}

func lostCharacter(s string) bool { return strings.Contains(s, "\ufffd") }

// namesNone reports whether row i's cell in column col names nothing: it is empty,
// or the dash a table draws for none (cli.NoValue).
//
// A name sent beside its drawing is one whatever it is spelled like. A kv key can
// be a dash, and an agent can ask for a record named one: read as none, enter on
// the key said the row had no key, and a grant opened from the refusal named no
// record, which is every record there is.
func namesNone(tbl view.Table, i, col int) bool {
	cell, _ := seedCell(tbl, i, col)
	named := col >= 0 && col < len(tbl.Columns) && tbl.Columns[col].Kind == view.KindName && tbl.Value(i, col) != ""
	return cli.NoValue(cell) && !named
}

func rowKey(f plugin.Field, raw string) (any, error) {
	switch f.Type {
	case plugin.Int:
		return strconv.Atoi(strings.TrimSpace(raw))
	case plugin.Float:
		return strconv.ParseFloat(strings.TrimSpace(raw), 64)
	default:
		return raw, nil
	}
}

// canRerun says whether `r` runs what is on this result again, for the key and for
// the footer that advertises it, which have to agree. Where it does not and the call
// was sent, the key opens the boxes as `e` does (askAgain).
//
// A result that came back is refreshed by running it again, and a call that
// failed is retried by it. What it is not is a way to do a thing twice: a
// write that succeeded, `note.add` among them, was repeated by a second press
// of the key the footer calls "refresh" — two notes, with nothing asked. Doing
// it again is `e`, which opens the boxes on what the result was made with and
// runs on a submit, so it is a decision.
//
// Nor is it for a write that is idempotent. That is a promise about running it
// twice in a row, and a receipt stays on the screen for as long as it is left
// there: a grant that had run out or was revoked since was issued again, and a
// value that was stored since was put back. What reveals a stored value is asked
// for as a write is and changes nothing, so its page is refreshed as a read's,
// unless reading it is what spends it.
//
// A failed one is still retried, a destructive one on the yes given for the
// first run, as any failure is. The number of a refused call is not (byNumber).
//
// Nor is a form that could not open, which sent nothing: `r` made the call
// there, a write among them, on inputs nobody had confirmed.
func (m Model) canRerun() bool {
	if m.current.Run == nil || m.result.unsent || (m.result.view == nil && m.result.err == nil) || m.byNumber() {
		return false
	}
	reads := m.current.Safety == plugin.Read ||
		m.current.Safety == plugin.Write && m.current.Reveals && m.current.Idempotent
	return m.result.err != nil || reads
}

// askAgain opens the boxes of the capability on screen on what its result was made
// with, for `e` and for `r` where that may not run it again. False for a capability
// that asks nothing.
func (m Model) askAgain() (tea.Model, tea.Cmd, bool) {
	if !m.editable(m.current) {
		return m, nil, false
	}
	refused := m.result.err
	nm, cmd := m.startForm(m.current, m.lastValues)
	nm = reached(nm, m.byName)
	opened, ok := nm.(Model)
	if !ok || opened.form == nil {
		return nm, cmd, true
	}
	// The result stays held under the form, and esc comes back to it.
	opened.form.fromResult = true
	if shown, cmd, ok := opened.showsFirst(m.lastValues); ok {
		return shown, cmd, true
	}
	// And a refusal that names one of the boxes opens it there, as the form that
	// sent the call would have been (reopenOn): a run of a tile, a quick run and
	// `r` reach this page with no form behind them.
	//
	// The walk moves the cursor itself, so what is asked of the event loop after it
	// is the form's start and no move of firstFocus's on top.
	if f, named := opened.current.ErrorInput(refused); named && opened.form.asks(f.Name) {
		opened.form.answerAgain(f.Name, refusalLine(refused), m.lastValues)
		cmd = opened.form.form.Init()
	}
	return opened, cmd, true
}

// moreRows is the limit M re-runs a cut table with: twice the rows it came back
// with, held to the limit input's own maximum, or false when the table is whole,
// cannot be re-run, takes no limit, or is at its most already. Cut by its count, or
// because it says that it goes on.
//
// "15 of 425 rows" over a wide terminal's empty half left one way to more:
// e, find the limit box, type a number. A web table answers the same thing
// with a "load more" under its last row; this is that, on one key, reusing the
// re-run.
//
// Of the rows returned, however few a filter shows.
func (m Model) moreRows() (int, bool) {
	t, ok := m.result.returned.(view.Table)
	if !ok || t.Total <= len(t.Rows) && !t.More || len(t.Rows) == 0 || !m.canRerun() {
		return 0, false
	}
	i := slices.IndexFunc(m.current.Inputs, func(f plugin.Field) bool {
		return f.Name == limitInput && f.Type == plugin.Int
	})
	if i < 0 {
		return 0, false
	}
	next := 2 * len(t.Rows)
	if most := whole(m.current.Inputs[i].Max); most > 0 {
		next = min(next, most)
	}
	return next, next > len(t.Rows)
}

// resultFooterItems is every key of the result pane that applies right now: the
// view's own actions first, a row's only while there is a row to act on, then
// its toggles, then what any result answers.
//
// The bar leads with the first of those a person could not guess (leads), which
// is why they are in this order: the actions, the toggles, the value a
// capability declares there is to copy, the record, the filter, the re-run, the
// sort, the answer as JSON. It is the order of every answer, one that has actions
// of its own and one that has none.
//
// The conditions here mirror the switch in Update exactly, and that is the
// whole job. `e` used to be advertised only on a scrolled-past-the-top result
// while the key itself worked at any scroll position — so on the pane where an
// operator most wants to change an input and run it again, nothing said they
// could.
func (m Model) resultFooterItems() []hintItem {
	if m.filter.open {
		if m.filter.find {
			return m.findItems()
		}
		return m.filterItems()
	}
	if m.inspecting() {
		return m.inspectFooterItems()
	}
	var keys []hintItem
	scrolls := m.scrolls()
	// home and end are the first row and the last on a list, where the
	// cursor goes with them, and the ends of the pane on a page that scrolls;
	// aliases of the arrows, which a hand reaches for and a bar need not say.
	switch {
	case m.walked():
		keys = append(keys, alias(labelled(bindColumn, m.line()), "home", "end"))
	case scrolls || !m.atTop():
		keys = append(keys, alias(item(bindScroll), "home", "end"))
	}
	// Ahead of the view's own, which on a heading are the ones that read no row.
	heading, onHeading := m.onHeading()
	if onHeading {
		keys = append(keys, m.headingHint(heading, "enter", " ", "space"), leads(item(bindFoldAll)))
	}
	// How to get to the list, before the keys of the page: beside it, or while it has given its
	// place away, when nothing else says that there is one.
	split := m.split()
	switch {
	case split:
		keys = append(keys, m.acrossHint())
	case m.full && m.fills():
		keys = append(keys, leads(m.fullHint()))
	}
	again := item(bindRerun)
	if m.atTop() {
		again = labelled(bindRerun, "refresh")
		keys = append(keys, m.offeredActions()...)
		if m.current.ID == rosterCapability && len(m.aimedElsewhere(m.current)) == 0 {
			keys = append(keys, action("X", "revoke all"))
		}
		for _, t := range m.toggles() {
			// A toggle says which way it is pointing, or half the time it
			// reads as a thing you already did.
			label := t.label
			if m.toggleOn(t) {
				label = theme.GoodText.Render("✓") + " " + label
			}
			keys = append(keys, leads(t.hint(label)))
		}
	}
	if o := m.signInHere(); o != nil {
		keys = append(keys, signInItem(o))
	}
	if !m.full && m.fills() {
		keys = append(keys, leads(m.fullHint()))
	}
	if hint, ok := copyHint(m.current, m.result.view); ok {
		keys = append(keys, leads(hint))
	}
	if _, _, ok := m.turnable(); ok {
		keys = append(keys, leads(item(bindTurn)))
	}
	if m.onRow() {
		keys = append(keys, m.inspectHint())
	}
	// Before the keys of the row it is on, whose letters it leaves to them: what a person
	// who searches presses next.
	if hint, ok := m.matchHint(keys); ok {
		keys = append([]hintItem{hint}, keys...)
	}
	switch _, lists := m.filterList(); {
	case lists && !m.finding():
		filter := leads(item(bindFilter))
		if searchable(m.result.returned) {
			filter.detail += ", or tab there to find them anywhere on the page"
		}
		keys = append(keys, filter)
	case searchable(m.result.returned):
		// First on the bar of a page that is longer than the screen, which is the one
		// somebody looks for a word of.
		find := item(bindFind)
		find.lead = scrolls || lists
		keys = append(keys, find)
	}
	if m.canRerun() {
		keys = append(keys, leads(again))
	}
	// Outside the branch, as `e` below: a leaf result's table sorts as an
	// actionable view's does.
	if m.sortable() {
		keys = append(keys, leads(item(bindSort)))
	}
	if _, ok := m.columnsTable(); ok {
		keys = append(keys, item(bindColumns))
	}
	if m.wrappable() {
		wrap := item(bindWrap)
		if m.wrap {
			wrap.label = theme.GoodText.Render("✓") + " " + wrap.label
		}
		keys = append(keys, wrap)
	}
	if offered, wide := m.widens(); offered {
		widen := item(bindWiden)
		if wide {
			widen.label = theme.GoodText.Render("✓") + " " + widen.label
		}
		keys = append(keys, widen)
	}
	if _, ok := m.moreRows(); ok {
		keys = append(keys, item(bindMore))
	}
	if m.pageFolds() {
		keys = append(keys, item(bindFold))
		if !onHeading {
			keys = append(keys, item(bindFoldAll))
		}
	}
	// Outside the branch: `e` answers at any scroll position, and a pane that
	// only advertises it halfway down is advertising it where nobody is.
	if m.editable(m.current) {
		// On a page that says why a form never opened, the form is the way on.
		edit := item(bindEdit)
		if m.result.unsent {
			edit = leads(edit)
		}
		keys = append(keys, edit)
	}
	if _, text := m.textShown(); text {
		keys = append(keys, leads(labelled(bindCopy, "copy text")))
	} else if m.result.view != nil {
		keys = append(keys, leads(item(bindCopy)))
	}
	// After every other entry, whose keys it leaves to them (pagingHint).
	if scrolls {
		keys = append(keys, m.pagingHint(keys))
	}
	// The first esc clears a filter that is on and a second one leaves, as in the
	// catalogue.
	back := item(bindBack)
	switch {
	case split && !m.beside.list:
		back = labelled(bindBack, "close page")
	case m.finding():
		back = labelled(bindBack, "end search")
	case m.filtered():
		back = labelled(bindBack, "clear filter")
	case m.leftOf() != nil && m.depth() == m.leftOf().level+1:
		back = labelled(bindBack, "close")
	}
	return append(keys, back, item(bindQuit))
}

// offeredActions are the view's declared actions that a key runs where the
// cursor is, as hints: the ones its place answers (actionsHere), less a row's
// where there is no row, less the one that issues what a refused call lacked where
// the call lacked nothing (lacksGrant), and less one that would run on this machine
// from a view aimed at another (follows), each followed by the capitals that answer
// beside it (answerHints).
//
// One list, for everything on the screen that says what can be done with a row.
// A second one would be free to offer a key the first leaves off, and the one
// left off on a view of another machine's rows is left off because pressing it
// would act here.
//
// The keys of the list the cursor is in come before the page's own, whatever order
// they are declared in: the bar shows the first two, and on a page of several lists
// those were the keys that leave it, on a row that had an answer to give.
func (m Model) offeredActions() []hintItem {
	if !m.atTop() {
		return nil
	}
	here := m.actionsHere()
	ofPage := func(a capAction) bool { return a.section == "" }
	here = append(slices.DeleteFunc(slices.Clone(here), ofPage), slices.DeleteFunc(here, func(a capAction) bool { return !ofPage(a) })...)
	var offered []hintItem
	at, _ := m.cursorIn(m.result.raw)
	for _, a := range here {
		if a.src.picks() && !m.onRow() || a.allowsCall() && !m.lacksGrant(a, at) {
			continue
		}
		if _, ok := m.follows(a); !ok {
			continue
		}
		// Every action leads the bar but enter: a list opens its row on enter
		// wherever it is, and people press it without being told.
		hint := a.hint()
		if a.key != "enter" {
			hint = leads(hint)
		}
		offered = append(offered, hint)
		offered = append(offered, m.answerHints(a)...)
	}
	return offered
}

// toEnd is home and end on a result: the pane to its top or its bottom, and on
// a list the cursor to the first row or the last. The cursor goes with the pane
// because the row an action acts on is the one under it, and a pane sent to the
// bottom with the cursor left at the top acts on a row nobody can see. The render
// keeps the row in view, which on a page with more under its table than the pane
// holds is the one case where the bottom is not where the last row is.
func (m Model) toEnd(last bool) Model {
	walked := m.walked()
	if walked {
		m.goTo(0)
		if last {
			m.goTo(m.lastWalkedRow(m.result.raw))
		}
	}
	if last {
		m.viewport.GotoBottom()
	} else {
		m.viewport.GotoTop()
	}
	if walked {
		m.renderResult()
	}
	return m
}

// pageStep is how many lines a pager's key turns the pane by: a page or half of
// one, and false for a key that is not one of them. The pane's own bindings say
// which keys those are.
//
// By the lines under the heading kept over the pane's top and not by the pane's
// height: turned by its height, a page put the lines after the last one on screen
// under a heading three lines tall, where nobody saw them, a row in every page of
// a long list. So a page down opens on the line after the last one shown, below
// the heading there, and a page up ends on the line before the first.
func (m Model) pageStep(msg tea.KeyPressMsg) (int, bool) {
	top, h := m.viewport.YOffset(), m.viewport.Height()
	keys, page := m.viewport.KeyMap, max(h-len(m.pinnedAt(top)), 1)
	switch {
	case key.Matches(msg, keys.PageDown):
		return max(m.showing(top+h)-top, 1), true
	case key.Matches(msg, keys.PageUp):
		return -page, true
	case key.Matches(msg, keys.HalfPageDown):
		return max(page/2, 1), true
	case key.Matches(msg, keys.HalfPageUp):
		return -max(page/2, 1), true
	}
	return 0, false
}

// turn moves the pane by step lines, for a pager's key and for the wheel, and takes
// the cursor of its lists along: to the row at the height on the pane the cursor's
// row was at.
//
// **The pane is what is turned, and the cursor goes with it.** It was the other way
// round: the cursor went a page of rows on, and the pane by as many lines as that
// row turned out to be away. Between two lists of a page that is all of what stands
// between them, and under W, where a row is as many lines as its values wrap to, a
// page of rows is many pages: whatever was between was never on screen. The pager
// had moved the pane alone before that, and left the cursor above it, where the
// next key acted on a row nobody could see.
//
// Past the rows, in the text between two lists or after the last, the cursor stays
// on the row it passed last, and is on the next one as soon as the pane is
// (rowAlong). The pane is not brought back to it there by an answer read again
// (adrift).
//
// A list in an answer that fits its pane keeps its cursor where it is: every row
// is on screen, and nothing turns.
func (m Model) turn(step int) Model {
	top, shown := m.viewport.YOffset(), m.rowShown()
	to := top + step
	if step > 0 {
		to = max(min(to, m.showing(top+m.viewport.Height())), top+1)
	}
	m.viewport.SetYOffset(to)
	if !m.walked() {
		return m
	}
	at := min(m.row, m.lastWalkedRow(m.result.raw))
	next := at
	if m.scrolls() {
		next = m.rowAlong(at, step, shown, m.viewport.YOffset() != top)
	}
	if next != at {
		m.goTo(next)
	}
	m.adrift = m.strayed()
	if next != at {
		m.renderResult()
	}
	return m
}

// strayed reports whether the pane is where no drawing that keeps the cursor's row in view
// would leave it.
func (m Model) strayed() bool {
	if !m.walked() {
		return false
	}
	span, found := m.rowSpan(m.resultOptions())
	return found && m.keeping(span, m.viewport.YOffset()) != m.viewport.YOffset()
}

// rowAlong is the row the cursor goes to from row at when the pane has turned by
// step lines: the furthest one that way on the pane, and no further down the answer
// than those lines take it, or, from a row that was not shown, than the edge of the
// pane the row was past.
//
// Where none of those is on the pane, the first one after them that is, as a page
// turned to a list opens on its first row, and the last of them if none is. And where the
// pane was at its end and did not turn, the next row whatever its distance: all that
// is left is on screen.
func (m Model) rowAlong(at, step int, shown, turned bool) int {
	marks, stops := m.result.drawn.marksFor(m.result.raw, m.resultOptions()), m.result.stopsIn(m.result.raw)
	spanAt := func(i int) (lineSpan, bool) {
		cur, _ := cursorAt(stops, i)
		mark, found := rowMark(marks, cur)
		return spanOf(mark, metaLines), found
	}
	from, found := spanAt(at)
	if !found {
		return at
	}
	way, reach := 1, from.first+step
	if step < 0 {
		way = -1
	}
	if top := m.viewport.YOffset(); !shown && step > 0 {
		reach = top + len(m.pinnedAt(top)) - 1
	} else if !shown {
		reach = top + m.viewport.Height()
	}
	passed, on, onPane := at, at, m.shows(from)
	for i := at + way; i >= 0 && i < walkedRowCount(stops); i += way {
		span, found := spanAt(i)
		if !found {
			break
		}
		if way*(span.first-reach) > 0 {
			if passed == at && !turned || !onPane && m.shows(span) {
				return i
			}
			if top := m.viewport.YOffset(); onPane || span.first < top || span.first >= top+m.viewport.Height() {
				break
			}
			continue // on a line of the pane that is kept clear of the cursor's row
		}
		passed = i
		if m.shows(span) {
			on, onPane = i, true
		}
	}
	if onPane {
		return on
	}
	return passed
}

// scrolls says whether the answer is taller than the pane at its tallest, which
// is the window less the panel's two borders and a bar of one line. Asked of the
// answer and not of the pane's height at the moment, which the bar decides
// (fitResult): an answer that just fits would gain the pager's keys and lose them
// as the bar took a second line and gave it back.
func (m Model) scrolls() bool {
	return m.height > 3 && m.viewport.TotalLineCount() > m.height-3
}

// pagingHint is the entry for the pager's keys, without the ones the other
// entries of the screen answer to or one of the view's own actions does. Those
// are handled first (resultKeys), so on a list of notes `d` checks one off and
// does not page.
func (m Model) pagingHint(others []hintItem) hintItem {
	return without(item(bindPageView), m.keysTaken(others))
}

// keysTaken are the keys that others of the screen's entries answer to, or one of the
// view's own actions does.
func (m Model) keysTaken(others []hintItem) []string {
	var taken []string
	for _, it := range others {
		taken = append(taken, it.keys...)
	}
	// Every key an action of the view binds, and not the ones the cursor's
	// place answers: a key bound in another list is refused there rather
	// than paging (keyElsewhere).
	for _, a := range capActions(m.reg, m.current.ID) {
		taken = append(taken, a.key)
	}
	return taken
}

// scrollMark is how far down the pane is in an answer taller than it, as the
// percentage of the way, for the top border. A percentage, and not the words
// "↓ more": it is three or four cells where the words are six, in a border that
// at forty-four columns already holds the capability's id and its summary, and
// it says where in the answer the pane is as well as that there is more of it.
// Nothing for an answer that fits, which has nowhere to be.
//
// 0% is the top and 100% the bottom and neither is anything else: a line down
// from the top is 1% however long the answer, and a line up from the bottom 99%,
// where rounding would have said the ends of a long answer when the pane was a
// line from them.
func (m Model) scrollMark() string {
	v := m.viewport
	if v.TotalLineCount() <= v.Height() {
		return ""
	}
	return scrollPercent(v.AtTop(), v.AtBottom(), v.ScrollPercent())
}

// scrollPercent is how far down a scrolled pane is, as the percentage a border
// shows: one spelling for the result pane and the overlay of keys (help.go). The
// ends are told apart from everything between them, which is never read as one.
func scrollPercent(atTop, atBottom bool, fraction float64) string {
	switch {
	case atTop:
		return "0%"
	case atBottom:
		return "100%"
	}
	return strconv.Itoa(min(max(int(fraction*100), 1), 99)) + "%"
}

// resultView frames the result in a titled panel: identity in the top
// border, how far down it the pane is on the right, contextual keys below.
//
// The identity is the capability and what it was asked, and its summary where that
// was nothing: the summary is on the screen the capability was chosen from, and is the
// same over every answer.
func (m Model) resultView() string {
	footer := m.footerFor(modeResult)
	h := m.height - lipgloss.Height(footer)
	shape, listW, recordW := m.inspectLayout()
	switch {
	case m.split():
		return m.withOther(m.beside, m.answerPanel(listW, h, true), h) + "\n" + footer
	case shape == inspectSheet:
		return m.recordView(shape, recordW, h) + "\n" + footer
	case shape == inspectSplit:
		// Two panels of exactly their widths, so that which one a pointer is
		// over is told by its column, and the one with the keys framed as the
		// dashboard frames its selected tile.
		return measure.Beside(m.answerPanel(listW, h, !m.inspect.focus), m.recordView(shape, recordW, h)) + "\n" + footer
	}
	return m.answerPanel(listW, h, false) + "\n" + footer
}

// answerPanel is the answer in its panel, w by h cells, framed as the one with the keys
// where lit says so.
func (m Model) answerPanel(w, h int, lit bool) string {
	head := capHead(m.current)
	head.Heavy = m.noColor
	head.Note = cmp.Or(m.result.asked, head.Note)
	// How far down the answer the pane is, or what a refusal cost; the ad hoc
	// marker joins them below and outlasts both on a narrow terminal.
	var right []string
	if mark := m.scrollMark(); mark != "" {
		right = append(right, mark)
	}
	if took := m.result.refusalTook(); took != "" {
		right = append(right, took)
	}
	// Two answers on the screen are read as of one moment, and one of them is not.
	if m.outdated {
		right = append(right, "before the last write")
	}
	head.Right = strings.Join(right, " · ")
	if where := m.adHocNote(); where != "" {
		head.Right = markedRight(head, w, where, head.Right)
	}
	return panel(head, m.paneView(), w, h, lit)
}

// capTitle renders a capability identity for a panel top border, with the
// same safety glyphs the browse list uses.
func capHead(c plugin.Capability) panelHead {
	id := c.ID
	switch c.Safety {
	case plugin.Write:
		id += " ✎"
	case plugin.Destructive:
		id += " ⚠"
	}
	return panelHead{Title: id, Note: c.Summary}
}
