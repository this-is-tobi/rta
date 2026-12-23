package tui

import (
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/policy"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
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
	// idW is the ID column width, measured once from the whole catalogue so
	// the columns do not shift as the list scrolls or filters.
	idW int
	// permW is the permission column width.
	permW int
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
		idW:   lipgloss.Width(headID),
		permW: lipgloss.Width(headPermission),
		need:  need,
	}
	for _, it := range items {
		c, ok := it.(capItem)
		if !ok {
			continue
		}
		d.idW = max(d.idW, lipgloss.Width(c.c.ID))
		d.permW = max(d.permW, lipgloss.Width(permissionText(c.c, need(c.c))))
	}
	return d
}

// catalogueColumns is the table the catalogue is drawn as, measured from what the list
// holds and with what the gate says of it now. Asked at every drawing and not kept: the
// words are this machine's, and a profile or a policy written while the TUI is open
// changes them.
func (m Model) catalogueColumns() capDelegate { return newCapDelegate(m.list.Items(), m.needOf) }

func (capDelegate) Height() int                         { return 1 }
func (capDelegate) Spacing() int                        { return 0 }
func (capDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }

// columns resolves the three column widths for the available width. The ID
// and permission columns get what they measured; the summary takes the rest
// and is the only one that gives ground, because a truncated summary still
// reads and a truncated ID is not something you can type.
//
// The permission column is the last to go, not the first. It used to be
// dropped as soon as the summary fell under a comfortable sentence, on the
// grounds that its values are a closed set learned once — and at eighty
// columns, the width this pane is most often opened at, that dropped the one
// column the pane's own opening comment says it is for: "what could an agent
// do here?" is answered by looking down it. So the summary gives way first,
// down to a floor where a truncated one still starts a sentence, and only
// below that does the permission go.
func (d capDelegate) columns(width int) (id, perm, summary int) {
	id, perm = d.idW, d.permW
	summary = width - marker - id - gutter - perm - gutter
	if summary < minSummary {
		perm = 0
		summary = width - marker - id - gutter
	}
	return id, perm, max(summary, 0)
}

const (
	marker     = 4  // "  ❯ " / "    "
	gutter     = 2  // between columns
	minSummary = 16 // below this even the start of a summary stops reading

	// The headings, named once so the column widths and the header line
	// cannot disagree about how much room a heading needs.
	headID         = "CAPABILITY"
	headPermission = "PERMISSION"
	headSummary    = "SUMMARY"
)

func (d capDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	width := max(m.Width()-2, 20)
	selected := index == m.Index()

	switch it := item.(type) {
	case pluginHeader:
		// A band rather than a heading: at one line per row the group needs
		// to be visible at a glance, not merely present.
		label := " " + strings.ToUpper(it.p.Name) + " "
		count := fmt.Sprintf(" %d ", len(it.p.Capabilities))
		rule := max(width-lipgloss.Width(label)-lipgloss.Width(count)-2, 0)
		fmt.Fprint(w, theme.Subtle.Render("─")+theme.Title.Render(label)+
			theme.Subtle.Render(strings.Repeat("─", rule)+count+"─"))
	case capItem:
		idW, permW, sumW := d.columns(width)
		mark, id := "    ", theme.Key.Render(cell(it.c.ID, idW))
		if selected {
			mark, id = theme.AccentTxt.Render("  ❯ "), theme.Title.Render(cell(it.c.ID, idW))
		}
		line := mark + id
		if permW > 0 {
			line += strings.Repeat(" ", gutter) + permissionCell(it.c, d.need(it.c), permW)
		}
		if sumW > 0 {
			line += strings.Repeat(" ", gutter) +
				theme.Subtle.Render(ansi.Truncate(it.c.Summary, sumW, "…"))
		}
		fmt.Fprint(w, line)
	}
}

// browseHeader is the column header, drawn above the list so it does not
// scroll away. A table whose headings leave the screen on the first page is
// a table you have to remember the shape of.
func (m Model) browseHeader(width int) string {
	// One expression for the content width, shared with the row renderer
	// (capDelegate.Render): the count used to be right-aligned against the
	// full width while the columns resolved against two cells less, so it
	// floated past the edge of the table it counts.
	inner := max(width-2, 20)
	idW, permW, sumW := m.catalogueColumns().columns(inner)
	line := strings.Repeat(" ", marker) + cell(headID, idW)
	if permW > 0 {
		line += strings.Repeat(" ", gutter) + cell(headPermission, permW)
	}
	if sumW > 0 {
		// Unpadded: the count sits on the right of this same line, and a
		// SUMMARY heading stretched to the full column would push it off.
		line += strings.Repeat(" ", gutter) + headSummary
	}
	// The count rides on the same line rather than in a status bar of its
	// own: it is one number, and a line spent on one number is a row of the
	// catalogue nobody gets to see.
	return rightAlign(theme.Subtle.Render(line), theme.Subtle.Render(m.catalogueCount()), inner)
}

// catalogueCount says how much of the catalogue is in front of you, which
// during a filter is the only honest way to read a short list: "3 of 78" is
// a filter working, an unqualified "3" is a catalogue that lost something.
func (m Model) catalogueCount() string {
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
		// The term itself, because once the filter is applied its box is gone
		// and nothing else on the screen says what the rows were narrowed by.
		term := ""
		if q := strings.TrimSpace(m.list.FilterValue()); q != "" {
			term = "filter: " + ansi.Truncate(textclean.Terminal(q), 24, "…") + " · "
		}
		return fmt.Sprintf("%s%d of %d ", term, shown, total)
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
		return fmt.Sprintf("%d capabilities · page %d/%d ",
			total, m.list.Paginator.Page+1, pages)
	}
	return fmt.Sprintf("%d capabilities ", total)
}

// catalogueFilter is the catalogue's filter box: the dashboard search's rule,
// over the list's own targets, which capItem.FilterValue writes
// (filterTarget). A section header's target is empty and matches nothing,
// which is what drops it from a filtered list.
func catalogueFilter(term string, targets []string) []list.Rank {
	items := make([]searchItem, len(targets))
	for i, target := range targets {
		items[i] = itemOfTarget(target)
	}
	found := rankItems(term, items)
	ranks := make([]list.Rank, len(found))
	for n, i := range found {
		ranks[n] = list.Rank{Index: i}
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
	if m.height > 0 {
		m.list.SetSize(width, rows)
	}
	m.list.SetDelegate(m.catalogueColumns())
	frame := m.browseHeader(width) + "\n" + m.list.View() + "\n"
	if line {
		frame += m.selectedLine(width) + "\n"
	}
	return frame + footer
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
// in full: its summary, which the list cuts to what the columns leave it
// (some thirty cells at 80 columns, where the ID and the permission take the rest),
// and what an agent needs for it. Muted, and cut at the width with the ellipsis
// like everything else that is drawn in one. Blank when the cursor is on
// nothing, which a filter that found no match leaves it on: the row is reserved
// either way, so the list does not jump as the matches come and go.
//
// What an agent needs follows the summary, in the longest way of saying it that
// fits whole (waysToSay). Never a sentence cut in two: "an agent
// needs…" says less than the column, and the summary is what the line is for, so
// one that leaves no room for any of them has the line to itself.
func (m Model) selectedLine(width int) string {
	it, ok := m.list.SelectedItem().(capItem)
	if !ok {
		return ""
	}
	line := strings.Repeat(" ", marker) + textclean.Terminal(it.c.Summary)
	for _, said := range waysToSay(it.c, m.needOf(it.c)) {
		if joined := line + "  ·  " + said; lipgloss.Width(joined) <= width {
			line = joined
			break
		}
	}
	return theme.Subtle.Render(ansi.Truncate(line, width, "…"))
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
	if gap := w - lipgloss.Width(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return ansi.Truncate(s, w, "…")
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
		words = max(words, lipgloss.Width(permissionText(c, agentNeed{Need: toolcall.NeedOf(c, nil)})))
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
		for line := range strings.SplitSeq(ansi.Wrap(or, room, ""), "\n") {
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
	if gap := w - lipgloss.Width(text); gap > 0 {
		return permissionLabel(c, need) + strings.Repeat(" ", gap)
	}
	return permissionLabel(c, need)
}

// rightAlign pads left against right within width, measuring rendered cells so
// styling does not shift the column.
func rightAlign(left, right string, width int) string {
	gap := width - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 1 {
		return ansi.Truncate(left, max(width-ansi.StringWidth(right)-1, 1), "…") + " " + right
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
	if n := len(m.list.VisibleItems()); n > 0 && m.list.Index() >= n {
		m.list.Select(0)
	}
	step := func(forward bool) {
		if forward {
			m.list.CursorDown()
			return
		}
		m.list.CursorUp()
	}
	for _, dir := range []bool{down, !down} {
		for range len(m.list.Items()) {
			if m.onCapability() {
				return
			}
			before := m.list.Index()
			step(dir)
			if m.list.Index() == before {
				break // boundary: try the other way
			}
		}
	}
}
