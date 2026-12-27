package tui

import (
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/policy"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/internal/toolcall"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The capability catalogue.
//
// Dozens of capabilities in one flat list is a phone book: everything is
// there and nothing is findable. Two things fix it, and neither is a feature
// so much as an admission of what the list is *for*.
//
// Grouping: capabilities belong to plugins, and the plugin is the unit people
// think in ("what can net do?"). IDs already sort into those groups; what was
// missing was saying so on screen.
//
// Permissions: the safety class decides whether an AI agent can call
// something at all, and it was rendered as a glyph glued to the ID (`kv.rm ⚠`)
// which reads as decoration. It is now a column of its own, in the same
// vocabulary the rest of the system uses — so "what could an agent do here?" is
// answered by looking down one column. A word or two for each row and no
// sentence: the sentences took twenty-four cells of an eighty-column terminal to
// say the same three things on every page, and left seventeen to the summary,
// which is what a person picks a row by.

// pluginHeader is a section title inside the capability list. It is a real
// list item because bubbles lists are flat: headers rendered from inside a
// delegate would break the fixed-height scrolling math.
type pluginHeader struct {
	p plugin.Plugin
}

// FilterValue is empty on purpose: while filtering, section headers are noise
// — the answer is the matches, and a header for a group of none is worse than
// no header at all. An empty value drops it from filtered results.
func (h pluginHeader) FilterValue() string { return "" }

// catalogueItems builds the list: one header per plugin, then its
// capabilities. Capabilities arrive sorted by ID, which is already grouped by
// namespace.
//
// The plugins that are only for the person at the keyboard — agent, grant,
// lock, operator, pkg: every capability of them is HumanOnly — come after the
// rest. The catalogue opens on its first page, and the first page was seven
// rows of administration no agent can call, the one set of entries a newcomer
// browsing for what an agent can reach has no use for. They are all still here,
// in the same order among themselves, one page-down from the end.
func catalogueItems(reg *registry.Registry) []list.Item {
	byNS := map[string][]plugin.Capability{}
	for _, c := range reg.Capabilities() {
		ns := grant.Namespace(c.ID)
		byNS[ns] = append(byNS[ns], c)
	}
	items := make([]list.Item, 0, len(reg.Capabilities())+len(reg.Plugins()))
	var yours []list.Item
	for _, p := range reg.Plugins() { // already sorted by name
		section := []list.Item{pluginHeader{p: p}}
		for _, c := range byNS[p.Name] {
			section = append(section, capItem{c: c})
		}
		if onlyForYou(byNS[p.Name]) {
			yours = append(yours, section...)
			continue
		}
		items = append(items, section...)
	}
	return append(items, yours...)
}

// onlyForYou reports whether no capability of a plugin is one an agent can
// call. A plugin with nothing in it is not "only for you", just empty.
func onlyForYou(caps []plugin.Capability) bool {
	for _, c := range caps {
		if !c.HumanOnly {
			return false
		}
	}
	return len(caps) > 0
}

// capDelegate renders the catalogue as a table: one line per capability,
// columns that line up down the whole list, and a band per plugin.
//
// It used to be two lines per entry plus a blank one — ID and permission on
// the first, summary indented under it — which is a card, not a catalogue.
// Sixty-seven capabilities at three rows each is two hundred rows of
// scrolling to read a list whose whole purpose is answering "what can this
// thing do", and eleven of them visible at a time on a forty-row terminal.
// One row each shows thirty-four, and the columns are what make that
// readable rather than merely dense: the eye goes down a column to compare
// permissions instead of tracking a right-aligned value across ragged rows.
//
// It stays a bubbles list rather than becoming a real table widget, and that
// is the deliberate part. Filtering, cursor movement and scrolling are the
// list's, and they work on a flat slice of items; a table widget would mean
// reimplementing all three to gain nothing the columns below do not already
// give. What was asked for was a table to read, not a table type.
type capDelegate struct {
	// idW is the longest ID of the rows that are listed and permW the longest
	// permission, headings included. Of the whole list and not of the page on
	// screen, so the columns do not shift as it scrolls; and of what a filter
	// left, so a list of short IDs gives its summaries what the long ones took.
	idW, permW int
	// need is what an agent needs for a capability here, with the profiles and the
	// policy this machine has (Model.needOf).
	need func(plugin.Capability) agentNeed
}

func newCapDelegate(items []list.Item, need func(plugin.Capability) agentNeed) capDelegate {
	// Seeded from the headings, because a column narrower than its own
	// heading is a column whose heading is a lie: `CAPABILI…` over a
	// catalogue of eight-cell ids, and `PERM…` whenever nothing installed
	// happens to be destructive. The data widens it from there.
	d := capDelegate{
		idW:   measure.Width(headID),
		permW: measure.Width(headPermission),
		need:  need,
	}
	for _, it := range items {
		c, ok := it.(capItem)
		if !ok {
			continue
		}
		d.idW = max(d.idW, measure.Width(c.c.ID))
		d.permW = max(d.permW, measure.Width(permissionText(c.c, need(c.c))))
	}
	return d
}

// catalogueColumns is the table the catalogue is drawn as, measured from the rows
// that are listed and with what the gate says of them now. Measured for each frame and
// not kept: a filter changes the rows, and a profile or a policy written while the TUI
// is open changes the words. Once for the frame, and passed to what draws a part of it
// (browseView), since it reads every row there is.
func (m Model) catalogueColumns() capDelegate {
	return newCapDelegate(m.list.VisibleItems(), m.needOf)
}

func (capDelegate) Height() int                         { return 1 }
func (capDelegate) Spacing() int                        { return 0 }
func (capDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }

// columns resolves the three column widths for the available width, all of which
// they use. The ID and the permission have what they measured, and the summary
// everything else.
//
// The summary gives ground first, because one that is cut still reads, down to a
// floor where it still starts a sentence. Then the ID does, down to a floor of its
// own, and the permission goes last: "what could an agent do here?" is what the
// pane is for, and answered by looking down that column.
//
// Two things are measured and not followed. An ID can be sixty-four characters,
// and the column is never more than two fifths of the table, or one plugin with a
// long name took the summary of every row there is; the row that is cut keeps
// both its ends (cutID) and is whole on the line above the bar. And a permission
// longer than the rest has a column of its length only where the summaries can
// spare it: elsewhere its own row alone starts its summary later (Render), since
// what it says cannot be cut.
func (d capDelegate) columns(width int) (id, perm, summary int) {
	room := width - marker - gutter
	id, perm = min(d.idW, max(minID, width*2/5)), d.permW
	if room-id-perm-gutter < easySummary {
		perm = min(perm, maxPermission)
	}
	if left := room - perm - gutter - minSummary; left >= min(id, minID) {
		id = min(id, left)
		return id, perm, room - id - perm - gutter
	}
	// Too narrow for the three: what is left is a name and as much of what it does
	// as there is, which is never less than its heading.
	id = min(d.idW, max(room-measure.Width(headSummary), 1))
	return id, 0, room - id
}

// tableWidth is the cells the catalogue's rows and its headings are drawn in, on a
// screen of width cells. The one sum: the count used to be right-aligned against the
// full width while the columns resolved against two cells less, so it floated past the
// edge of the table it counts.
func tableWidth(width int) int { return max(width-2, 20) }

const (
	marker = 4 // "  ❯ " / "    "
	gutter = 2 // between columns

	minSummary    = 16 // below this even the start of a summary stops reading
	easySummary   = 40 // and from this on it has cells to spare
	minID         = 20 // the fewest an ID column is cut to for the permission beside it
	maxPermission = 14 // "reveal · yours", the longest but one

	// The headings, named once so the column widths and the header line
	// cannot disagree about how much room a heading needs.
	headID         = "CAPABILITY"
	headPermission = "PERMISSION"
	headSummary    = "SUMMARY"
)

func (d capDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	width := tableWidth(m.Width())
	selected := index == m.Index()

	switch it := item.(type) {
	case pluginHeader:
		// A band rather than a heading: at one line per row the group needs
		// to be visible at a glance, not merely present.
		count := fmt.Sprintf(" %d ", len(it.p.Capabilities))
		label := measure.Truncate(" "+strings.ToUpper(it.p.Name), width-measure.Width(count)-3, "…") + " "
		rule := max(width-measure.Width(label)-measure.Width(count)-2, 0)
		fmt.Fprint(w, theme.Subtle.Render("─")+theme.Title.Render(label)+
			theme.Subtle.Render(strings.Repeat("─", rule)+count+"─"))
	case capItem:
		idW, permW, sumW := d.columns(width)
		mark, style := "    ", theme.Key
		if selected {
			mark, style = theme.AccentTxt.Render("  ❯ "), theme.Title
		}
		idMarks, sumMarks := rowMarks(&m, it.c)
		line := mark + drawMatched(cell(cutID(it.c.ID, idW), idW), it.c.ID, idMarks, style)
		if permW > 0 {
			need := d.need(it.c)
			line += strings.Repeat(" ", gutter) + permissionCell(it.c, need, permW)
			sumW -= max(measure.Width(permissionText(it.c, need))-permW, 0)
		}
		fmt.Fprint(w, line+strings.Repeat(" ", gutter)+
			drawMatched(cutWords(it.c.Summary, sumW), it.c.Summary, sumMarks, theme.Subtle))
	}
}

// browseHeader is the column header, drawn above the list so it does not
// scroll away. A table whose headings leave the screen on the first page is
// a table you have to remember the shape of.
func (m Model) browseHeader(width int, cols capDelegate) string {
	inner := tableWidth(width)
	idW, permW, _ := cols.columns(inner)
	line := strings.Repeat(" ", marker) + cell(headID, idW)
	if permW > 0 {
		line += strings.Repeat(" ", gutter) + cell(headPermission, permW)
	}
	// Unpadded: the count sits on the right of this same line, and a SUMMARY
	// heading stretched to the full column would push it off.
	line += strings.Repeat(" ", gutter) + headSummary
	// The count rides on the same line rather than in a status bar of its
	// own: it is one number, and a line spent on one number is a row of the
	// catalogue nobody gets to see. It has what the headings leave, in the
	// longest form that fits, and no form of it takes a heading's place: it
	// stood where SUMMARY belongs at eighty columns, over the one column
	// nobody could then name.
	count := m.catalogueCount(inner - measure.Width(line) - gutter)
	if count == "" {
		return theme.Subtle.Render(line)
	}
	return rightAlign(theme.Subtle.Render(line), theme.Subtle.Render(count), inner)
}

// catalogueCount says how much of the catalogue is in front of you, which
// during a filter is the only honest way to read a short list: "3 of 78" is
// a filter working, an unqualified "3" is a catalogue that lost something.
// In the longest way of saying it that room cells hold, each shorter one giving
// up what is missed least, and "" where they hold none.
func (m Model) catalogueCount(room int) string {
	for _, form := range m.catalogueCounts(room) {
		if measure.Width(form) <= room {
			return form
		}
	}
	return ""
}

// minTerm is the fewest cells of what the filter holds that still say what it was.
const minTerm = 5

// catalogueCounts is the ways of saying it, the longest first.
func (m Model) catalogueCounts(room int) []string {
	total := 0
	for _, it := range m.list.Items() {
		if _, isCap := it.(capItem); isCap {
			total++
		}
	}
	if m.list.FilterState() != list.Unfiltered {
		shown := 0
		for _, it := range m.list.VisibleItems() {
			if _, isCap := it.(capItem); isCap {
				shown++
			}
		}
		found := fmt.Sprintf("%d of %d ", shown, total)
		// The term itself, because once the filter is applied its box is gone
		// and nothing else on the screen says what the rows were narrowed by. So
		// it is cut to the room there is before it is left out, and the word in
		// front of it and the total go first.
		var counts []string
		if q := strings.TrimSpace(textclean.Terminal(m.list.FilterValue())); q != "" {
			for _, around := range [][2]string{
				{"filter: ", " · " + found}, {"", " · " + found}, {"", fmt.Sprintf(" · %d ", shown)},
			} {
				if left := room - measure.Width(around[0]+around[1]); left >= min(minTerm, measure.Width(q)) {
					counts = append(counts, around[0]+cutWords(q, min(left, 24))+around[1])
				}
			}
		}
		return append(counts, found)
	}
	// Where you are, not just how much there is.
	//
	// The list holds eighty-five rows and shows twenty-seven, and it advances
	// a page at a time rather than a row at a time — so pressing down at the
	// bottom replaces the whole screen, including the row the cursor was on.
	// With the list's own pagination switched off there was nothing anywhere
	// saying a second page existed, which is what makes a catalogue that
	// moves perfectly well read as one that is stuck.
	if pages := m.list.Paginator.TotalPages; pages > 1 {
		page := fmt.Sprintf("%d/%d ", m.list.Paginator.Page+1, pages)
		return []string{
			fmt.Sprintf("%d capabilities · page %s", total, page),
			fmt.Sprintf("%d · page %s", total, page),
			"page " + page,
			page,
		}
	}
	return []string{fmt.Sprintf("%d capabilities ", total), fmt.Sprintf("%d ", total)}
}

// catalogueFilter is the catalogue's filter box: the dashboard search's rule,
// over the list's own targets, which capItem.FilterValue writes
// (filterTarget). A section header's target is empty and matches nothing,
// which is what drops it from a filtered list. Which characters were matched is not
// in the answer, though the list has a place for it: a row says that itself when it
// is drawn (rowMarks).
func catalogueFilter(term string, targets []string) []list.Rank {
	items := make([]searchItem, len(targets))
	for i, target := range targets {
		items[i] = itemOfTarget(target)
	}
	found := rankItems(term, items)
	ranks := make([]list.Rank, len(found))
	for n, r := range found {
		ranks[n] = list.Rank{Index: r.Index}
	}
	return ranks
}

// browseView frames the catalogue: column headings, the list, and the same
// hint bar every other screen uses. The list's own help line is switched off
// in New — it speaks a different vocabulary ("↑/k up", "/ filter") from the
// rest of the app, which is exactly the kind of seam a person has to stop
// and read rather than recognise.
func (m Model) browseView() string {
	width := m.width
	if width <= 0 {
		width = 80
	}
	footer := m.browseFooter()
	// Sized from the footer drawn in this frame, not the one the window had
	// when it was last resized. A flash makes the bar two lines (the add flow
	// opens with one), and a list sized for one pushed the frame a row past the
	// terminal, which cut the bar's second line: the one with esc and q. The
	// list keeps its cursor across a resize, so the page it lands on follows.
	rows, line := m.catalogueRows(footer)
	catalogue := m.changedList()
	if m.height > 0 {
		catalogue.SetSize(width, rows)
	}
	cols := m.catalogueColumns()
	catalogue.SetDelegate(cols)
	frame := m.browseHeader(width, cols) + "\n" + catalogue.View() + "\n"
	if line {
		frame += m.selectedLine(width, cols) + "\n"
	}
	return frame + footer
}

// changedList is the list for the caller to change: a copy, which m holds from here on, so
// that the Models m was copied from keep theirs as it was (Model.list).
func (m *Model) changedList() *list.Model {
	l := *m.list
	m.list = &l
	return m.list
}

// minCatalogueRows is the fewest rows the list keeps when the line for the
// selected row is drawn. Below it the line gives way and the list does not: at 44
// columns by 14 lines the list has eleven rows, and a twelfth that said one of
// them in full would be taken from the rows there are to choose from.
const minCatalogueRows = 12

// catalogueRows is how the window is divided: the height of the list, and
// whether the line for the selected row is drawn between it and the bar. The one
// sum, because the list is sized after every message (fitCatalogue) and the frame
// is drawn from it, and two that disagreed made a frame a line taller than the
// terminal, which cuts the bar off.
func (m Model) catalogueRows(footer string) (rows int, line bool) {
	rows = max(m.height-1-lipgloss.Height(footer), 3)
	if m.height > 0 && rows-1 >= minCatalogueRows {
		return rows - 1, true
	}
	return rows, false
}

// selectedLine is the one line above the bar that says the row under the cursor
// in full: its summary, which the list cuts to what the other columns leave it
// (some thirty-five cells at 80 columns, where the ID and the permission take the
// rest), and what an agent needs for it. Muted, and cut after a word like
// everything else that is drawn in one line. Blank when the cursor is on nothing,
// which a filter that found no match leaves it on: the row is reserved either way,
// so the list does not jump as the matches come and go.
//
// What an agent needs follows the summary, in the longest way of saying it that
// fits whole (waysToSay). Never a sentence cut in two: "an agent needs…" says less
// than the column, and the summary is what the line is for, so one that leaves no
// room for any of them has the line to itself.
//
// An ID the list had to cut leads it, whole: it is what the row is called, and
// nothing else on the screen has it. What a filter matched is marked in both, as on
// the row, and here the mark is there when the row had to cut the word that found it.
func (m Model) selectedLine(width int, cols capDelegate) string {
	it, ok := m.list.SelectedItem().(capItem)
	if !ok {
		return ""
	}
	const between = "  ·  "
	line := strings.Repeat(" ", marker)
	idMarks, sumMarks := rowMarks(m.list, it.c)
	summary := textclean.Terminal(it.c.Summary)
	if idW, _, _ := cols.columns(tableWidth(width)); measure.Width(it.c.ID) > idW {
		line += drawMatched(cutID(it.c.ID, width-marker), it.c.ID, idMarks, theme.Subtle)
		if width-measure.Width(line)-measure.Width(between) < min(measure.Width(summary), minSummary) {
			return line
		}
		line += theme.Subtle.Render(between)
	}
	line += drawMatched(cutWords(summary, width-measure.Width(line)), it.c.Summary, sumMarks, theme.Subtle)
	for _, said := range waysToSay(it.c, m.needOf(it.c)) {
		if measure.Width(line)+measure.Width(between+said) <= width {
			return line + theme.Subtle.Render(between+said)
		}
	}
	return line
}

// browseFooter is the catalogue's hint bar, in the app's own vocabulary.
func (m Model) browseFooter() string {
	width := m.width
	if width <= 0 {
		width = 80
	}
	m.width = width
	return m.footerFor(modeBrowse)
}

// cell left-aligns s in a column of w rendered cells.
func cell(s string, w int) string {
	if gap := w - measure.Width(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return measure.Truncate(s, w, "…")
}

// agentNeed is what an agent needs for a capability on this machine: what the gate asks of
// a call to it, and, for one that takes a grant where nobody can issue it, what refuses
// the grant.
type agentNeed struct {
	toolcall.Need
	noGrant
}

// noGrant is why no grant can be had, and where a person goes to change that. Empty for a
// capability a grant can be issued for, and for one that takes none.
type noGrant struct{ why, where string }

// needOf is what an agent needs for c with the profiles and the policy this machine has. A
// plugin's reads are free until the first profile that connects it, and from then on each
// call has to name one and costs a grant for it, so a column that knew the capability and
// not the profiles said `read` of every query of a production database. And one that knew
// no policy said "a grant you issue first" of a capability the policy lets nobody issue
// one for.
func (m Model) needOf(c plugin.Capability) agentNeed {
	need := agentNeed{Need: toolcall.NeedOf(c, m.connected[plugin.Namespace(c.ID)])}
	if m.barred[c.ID] {
		need.noGrant = m.noGrant
	}
	return need
}

// noteGate keeps what the gate has to say of a capability beyond what it declares, from a
// read of the config file the caller made for more than this, and one of the policy.
//
// Read with the tiles on the dashboard, and by the catalogue itself while it is the page
// on the screen (watchGate). Once for all the rows and not in needOf, which every drawing
// asks of every row.
func (m *Model) noteGate(s stamps) {
	m.noteConnected(s)
	m.noteCeiling(grant.Ceiling())
}

// noteConnected keeps the connections of each plugin, as a grant names them. A file that
// does not read changes nothing: the gate refuses the calls that could name a profile
// until it does, and none becomes free.
func (m *Model) noteConnected(s stamps) {
	if s.err != nil {
		return
	}
	m.connected = map[string][]string{}
	for _, p := range m.reg.Plugins() {
		var refs []string
		for _, name := range s.cfg.ProfilesFor(p.Name) {
			refs = append(refs, profile.InstanceRefs(s.cfg.Profiles[name], name, p.Name)...)
		}
		if len(refs) > 0 {
			m.connected[p.Name] = refs
		}
	}
}

// noteCeiling keeps which of the capabilities that take a grant nobody can issue one for.
//
// A policy that does not read is every one of them, because it is at the gate: no grant is
// taken without the policy it has to be under, neither one that stands nor one a person
// tries to issue (grant.Load, grant.CheckCeiling). What takes no grant is as free as it
// was.
func (m *Model) noteCeiling(ceiling policy.Ceiling, verr *view.Error) {
	m.barred = map[string]bool{}
	m.noGrant = noGrant{why: "the policy refuses every grant", where: textclean.Terminal(ceiling.Where())}
	if verr != nil {
		m.noGrant = noGrant{why: "every grant is refused until the policy is put right", where: "rta policy show"}
	}
	for _, c := range m.reg.Capabilities() {
		refs := m.connected[plugin.Namespace(c.ID)]
		switch toolcall.NeedOf(c, refs) {
		case toolcall.NeedsProfileGrant:
		case toolcall.NeedsGrant:
			refs = nil
		default:
			continue
		}
		if verr != nil || ceiling.ForbidsEveryGrant(c, refs) {
			m.barred[c.ID] = true
		}
	}
}

// watchGate reads the profiles and the policy as the catalogue comes on the screen, and
// arms the tick that reads them again while it is there: a person who writes a profile in
// another terminal and looks at the catalogue to see what an agent can now do was answered
// from the file as it was before.
//
// Asked after every message and not in each of the ways in, for forgetLeft's reason: the
// key, the command list, a form or a run that is left, a dialog that is closed. The
// dashboard's own tick is retired by it (tickGen), and going back there starts another, so
// one is alive however often a person goes from one to the other.
func (m Model) watchGate(from mode) (Model, tea.Cmd) {
	if m.mode != modeBrowse || from == modeBrowse {
		return m, nil
	}
	m.noteGate(readStamps())
	return m, m.liveTick()
}

// cutID is an ID in cells at the most, cut in its middle: the start says which plugin it
// is of and the last segment what it does. Cut at their end, the capabilities of a plugin
// with a long name were one row drawn as many times as there are of them.
func cutID(id string, cells int) string {
	wide := measure.Width(id)
	if wide <= cells {
		return id
	}
	room := max(cells-1, 0)
	leaf := id[strings.LastIndexByte(id, '.')+1:]
	end := min(measure.Width(leaf), room*2/3)
	return measure.Truncate(id, room-end, "") + "…" + measure.TruncateLeft(id, wide-end, "")
}

// permissionText is the permission column's value, unstyled — what the
// column is measured against: the class, and after it what the class leaves
// open. That is two things. A write and a destructive call always cost an agent
// a grant, so their class says it, and a read costs one only sometimes; and no
// class says that a capability is the person's alone, which one that no grant can
// be issued for is too, whatever the reason.
//
// Phrased from the reader's side: a bare "grant" in a column of permissions
// reads as something this reader has been given, and "by grant" is how the read
// is come by. What each word means is a sentence (permissionSentence), on the
// line above the bar and in the page of `?` (permissionLegend).
func permissionText(c plugin.Capability, need agentNeed) string {
	class := classWord(c)
	switch {
	case need.Need == toolcall.NeverAgents || need.why != "":
		return class + " · yours"
	case need.Need != toolcall.NeedsNothing && c.Safety == plugin.Read:
		return class + " by grant"
	}
	return class
}

// classWord is the safety class as a person reads it in the catalogue: the
// class, except for a capability that reveals a value another view masks,
// which is classed write so that every gate treats it as the act it is
// (plugin.Capability.Reveals) and changes nothing. "write" beside kv.get told
// the reader the store changes when it is called; "reveal" says what it does,
// and the colour and the grant beside it still say what it costs.
func classWord(c plugin.Capability) string {
	if c.Reveals && c.Safety == plugin.Write {
		return "reveal"
	}
	return string(c.Safety)
}

// permissionSentence is permissionText said out for the row under the cursor, in
// the words the docs use for the column: a capability an agent can call at once,
// one it can call once a person has issued a grant, and one it can never call.
func permissionSentence(c plugin.Capability, need agentNeed) string {
	return classWord(c) + " · " + needSentence(need)
}

// waysToSay is every way the line above the bar has of saying what an agent needs, the
// longest first: the class and the sentence, the sentence, which the column beside it has
// the class of, and a few words. A refusal goes without where it comes from before it is
// cut to those.
func waysToSay(c plugin.Capability, need agentNeed) []string {
	ways := []string{permissionSentence(c, need), needSentence(need)}
	if need.why != "" {
		ways = append(ways, need.why)
	}
	return append(ways, needWords(need))
}

func needSentence(need agentNeed) string {
	if need.why != "" {
		return need.why + " — " + need.where
	}
	switch need.Need {
	case toolcall.NeverAgents:
		return "never for an agent — yours alone"
	case toolcall.NeedsGrant:
		return "an agent needs a grant you issue first"
	case toolcall.NeedsProfileGrant:
		return "an agent needs a grant for the profile it names"
	}
	return "an agent can call it at once"
}

// needWords is needSentence for a line that has no room for it.
func needWords(need agentNeed) string {
	if need.why != "" {
		return "refused by policy"
	}
	switch need.Need {
	case toolcall.NeverAgents:
		return "not for agents"
	case toolcall.NeedsGrant, toolcall.NeedsProfileGrant:
		return "agents need a grant"
	}
	return "agents can call it"
}

// permissionKinds is a capability of each kind the permission column has a word for,
// in the order the legend explains them: from what an agent has at once to what it
// never has. The last stands for its class and the others alike.
var permissionKinds = []plugin.Capability{
	{Safety: plugin.Read},
	{Safety: plugin.Read, NeedsGrant: true},
	{Safety: plugin.Write},
	{Safety: plugin.Write, NeedsGrant: true, Reveals: true},
	{Safety: plugin.Destructive},
	{Safety: plugin.Write, HumanOnly: true},
}

// permissionLegend is what the words of the permission column mean, for the
// catalogue's `?` page: each word as the column draws it, beside its sentence, on as
// many lines as avail cells make of it. Made from the two functions that say them on
// the catalogue, so it cannot explain a word the column does not have.
//
// The last word has a second meaning where the policy leaves something here no grant, and
// this is where the file is always named whole: the line above the bar has seldom the room
// for a path after a summary. Broken wherever the width ends, since a path is one word.
func (m Model) permissionLegend(avail int) []string {
	words := 0
	for _, c := range permissionKinds {
		words = max(words, measure.Width(permissionText(c, agentNeed{Need: toolcall.NeedOf(c, nil)})))
	}
	room := max(avail-words-gutter, 1)
	lines := []string{theme.PanelTitle.Render("Permission — what an agent needs")}
	for _, c := range permissionKinds {
		need := agentNeed{Need: toolcall.NeedOf(c, nil)}
		word := permissionCell(c, need, words)
		for _, line := range wrapWords(needSentence(need), room) {
			lines = append(lines, word+strings.Repeat(" ", gutter)+line)
			word = strings.Repeat(" ", words)
		}
	}
	if len(m.barred) > 0 {
		or := "or " + needSentence(agentNeed{noGrant: m.noGrant})
		for line := range strings.SplitSeq(measure.Wrap(or, room, ""), "\n") {
			lines = append(lines, strings.Repeat(" ", words+gutter)+line)
		}
	}
	return lines
}

// permissionLabel is the styled permission value: what this capability is
// allowed to do, and what an agent needs before it may. The search tile
// shows it right-aligned; the catalogue pads it into a column.
func permissionLabel(c plugin.Capability, need agentNeed) string {
	return safetyStyle(c.Safety).Render(permissionText(c, need))
}

// safetyStyle is the colour of a safety class where read is the majority and the
// safe one, and a screen where everything is coloured says nothing: muted for read,
// and the status colours for the two classes that change something. It is a cue
// (theme.Cue) and no grade, so no setting of how status is drawn quiets it: a
// destructive call is as red under "off" as under "all".
func safetyStyle(s plugin.Safety) lipgloss.Style {
	if s != plugin.Read {
		if style, ok := theme.Cue(string(s)); ok {
			return style
		}
	}
	return theme.Subtle
}

// permissionCell is permissionLabel padded to a column width, with the
// padding left unstyled so the column still lines up.
func permissionCell(c plugin.Capability, need agentNeed, w int) string {
	text := permissionText(c, need)
	if gap := w - measure.Width(text); gap > 0 {
		return permissionLabel(c, need) + strings.Repeat(" ", gap)
	}
	return permissionLabel(c, need)
}

// rightAlign pads left against right within width, measuring rendered cells so
// styling does not shift the column.
func rightAlign(left, right string, width int) string {
	gap := width - measure.Width(left) - measure.Width(right)
	if gap < 1 {
		return measure.Truncate(left, max(width-measure.Width(right)-1, 1), "…") + " " + right
	}
	return left + strings.Repeat(" ", gap) + right
}

// onCapability reports whether the cursor is on something enter can open.
//
// It asks that rather than "is this a header" because there is a third
// state, and it is the one that bit: a filter narrows the list under the
// cursor, the index is left past the end of what survived, and SelectedItem
// returns nothing at all. A check written as "not a header" is satisfied by
// nothing, so the cursor was left pointing at no row and enter had nothing
// to open — filter for a capability, press enter, and the catalogue simply
// did not respond. It predates the table rewrite.
func (m Model) onCapability() bool {
	_, ok := m.list.SelectedItem().(capItem)
	return ok
}

// settleCursor puts the cursor back on a row enter can act on: a section
// header is a label rather than a destination, and an index left past the
// end of a freshly filtered list is not a row at all.
//
// The clamp and the predicate above guard different things — landing on a
// header while walking the list, and pointing past the end of one that just
// got shorter — and for the filter case either would be enough on its own.
// Both are kept because only one of them is about filtering: remove the
// clamp and a filtered list still works by accident, through a check that
// was never written with it in mind.
//
// It carries on in the direction of travel, then reverses if that runs out —
// the first item in the list *is* a header, so pressing up at the top has
// nowhere further to go and must come back down rather than stick.
func (m *Model) settleCursor(down bool) {
	// Clamp first. Walking from an out-of-range index would step through the
	// whole list without ever landing anywhere.
	catalogue := m.changedList()
	if n := len(catalogue.VisibleItems()); n > 0 && catalogue.Index() >= n {
		catalogue.Select(0)
	}
	step := func(forward bool) {
		if forward {
			catalogue.CursorDown()
			return
		}
		catalogue.CursorUp()
	}
	for _, dir := range []bool{down, !down} {
		for range len(catalogue.Items()) {
			if m.onCapability() {
				return
			}
			before := catalogue.Index()
			step(dir)
			if catalogue.Index() == before {
				break // boundary: try the other way
			}
		}
	}
}
