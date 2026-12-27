package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/match"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The command list: ctrl+k, or `:` wherever letters are commands, opens one box
// over the screen holding every verb the screen answers, the panes, the runs
// made lately, and every capability, and typing narrows it by the words the
// search bar matches on.
//
// **It teaches the keyboard rather than replacing it.** Every entry that is a
// key is run by pressing that key (runCommand), through Update, so it reaches
// the handler the key reaches and every gate behind it: the form that is a
// write's consent, the destructive confirmation, the armed answer, the aim of
// a row's action, the profile fence. No entry has a way of its own to a
// capability, and a test holds each to the key's own result. What the list
// adds is the finding, and the key it shows beside each entry is the lesson.
//
// **It is built once, when it opens, and not again while it is.** The screen
// goes on refreshing under it, and a list that reshuffled as a live page ticked
// would move the entry somebody was about to press. The stamp taken when it
// opens (screenStamp) is what stops that snapshot acting on a screen that has
// moved on.

// commandKind is what enter does with an entry.
type commandKind int

const (
	commandKey        commandKind = iota // presses its key on the screen under the list
	commandOpen                          // calls the method a pane's key, or a click on the strip, calls
	commandCapability                    // opens a capability by name, as the catalogue does
	commandRecent                        // opens a capability's form as a run already made was given it
)

// commandPlace is where an entry stands on an empty query, and what breaks a
// tie on a query. In the order of what somebody opens the list to find: what is
// waiting for an answer, what else needs attention, what the thing under the
// cursor can do, what the screen can do, what was done lately, where else to go,
// how what is shown is arranged, how to move through a form, how to leave, and
// then everything else there is.
type commandPlace int

const (
	placeAnswer commandPlace = iota
	placeAttention
	placeSelection
	placeAct
	placeRecent
	placeOpen
	placeHelp
	placeArrange
	placeMove
	placeLeave
	placeCatalogue
)

// The source words, in the list's last column: what an entry acts on.
const (
	sourceTile      = "tile"
	sourceScreen    = "screen"
	sourceDashboard = "dashboard"
	sourceRecent    = "recent"
	sourceCatalogue = "catalogue"
)

// command is one entry of the list.
type command struct {
	kind commandKind
	// key is what enter presses for a key entry, display how its key is drawn,
	// and keys every key the entry answers to, which an exact query is matched
	// against: `<` finds "move tile back" as `[` does.
	key, display string
	keys         []string
	// live is whether the key works on the screen the list is over. A pane's key
	// off the dashboard is drawn muted, to teach where it works, and never
	// matches a query exactly, since pressing it here does something else.
	live          bool
	label, detail string
	// searched is the part of the detail a query looks in, where the rest is the list's
	// own words; with none, all of it.
	searched string
	source   string
	safety   plugin.Safety
	place    commandPlace
	// cap is a catalogue entry's capability, and values what a call typed into
	// the line states for it (givenValues), set at enter. A run's are the
	// capability it was of and what it was given, and profile the connection it
	// went to.
	cap     plugin.Capability
	values  map[string]any
	profile string
	// open is the method an entry without a key of the screen calls: a pane's opener,
	// or the way to a tile.
	open func(Model) (tea.Model, tea.Cmd)
	item searchItem
}

// commandList is the open list.
type commandList struct {
	query   string
	entries []command
	// shown are the indexes of the entries the query finds, best first, and found
	// how it finds each, by the same index. An entry shown only for its key is not in it.
	shown []int
	found map[int]match.Result
	// label and keyWidth are the columns the names and the keys of shown take
	// (widest), measured when the query changes and not when the list is drawn.
	label, keyWidth int
	// closest says shown are what the query most likely misspells, and not
	// anything it found.
	closest bool
	// given are the inputs a query typed as a call states (searchCall); with
	// any, the list holds the capabilities alone, as the search bar does.
	given     [][2]string
	highlight int
	scroll    int
	stamp     screenStamp
	// subject is what the list acts on, for its border, taken when it opens.
	subject string
}

// screenStamp is what an entry acts on, taken when the list opens and compared
// when enter is pressed: the screen, the capability on it, the selected tile,
// the row under the cursor, the selected plugin and the digest `t` would
// approve, the selected profile, the environment that is on, and where the page
// is aimed. A key pressed on the screen acts on what is shown now; an entry has
// to act on what was shown when the list opened, and a screen that differs from
// the stamp runs nothing.
//
// The row is held by what names it (rowHold) and not by its index, for the
// reason the cursor is: a refresh that parked a call above it moves the index,
// and the cursor stays on the row, so the entry may as well. Only the row
// leaving refuses. And by what its keys decide on (decidedOn), since several
// grants are called by one name.
type screenStamp struct {
	mode                mode
	current             string
	selected            int
	tile, header        string
	searching           bool
	query               string
	searchSel           int
	held                bool
	section, cell       string
	acts                string
	heading, folded     bool
	filters             string
	filtering           filterBox
	finding             textFind
	inspected           inspectShape
	keyed               bool
	field               fieldRef
	item                string
	filter              list.FilterState
	plugin, digest      string
	profile, connection string
	active, aim         string
}

func (m Model) stampNow() screenStamp {
	s := screenStamp{mode: m.mode, current: m.current.ID, active: m.active, aim: aimText(m.aimedElsewhere(m.current))}
	switch m.mode {
	case modeDashboard:
		s.selected, s.header = m.selected, m.header
		if m.selected >= 0 && m.selected < len(m.tiles) {
			s.tile = m.tiles[m.selected].cap.ID
		}
		s.searching, s.query, s.searchSel = m.searchEditing, m.query, m.searchSel
	case modeResult, modeConfirm:
		tables := m.result.stopsIn(m.result.raw)
		h := holdAt(tables, min(m.row, walkedRowCount(tables)-1))
		s.held, s.section, s.cell, s.acts = h.held, h.section, h.cell, m.decidedOn(m.row)
		cur, _ := m.onHeading()
		s.heading, s.folded = cur.heading, m.result.folded(cur.at)
		s.filters, s.filtering, s.finding = fmt.Sprint(m.result.lens.filters), m.filter, m.result.lens.find
		s.inspected, _, _ = m.inspectLayout()
		s.keyed, s.field = m.inspect.focus, m.inspect.field
	case modeBrowse:
		if it, ok := m.list.SelectedItem().(capItem); ok {
			s.item = it.c.ID
		}
		s.filter = m.list.FilterState()
	case modePlugins:
		if m.pluginSel < len(m.plugins) {
			s.plugin, s.digest = m.plugins[m.pluginSel].plugin.Name, m.plugins[m.pluginSel].origin.Digest
		}
	case modeProfiles:
		if m.profileSel < len(m.profiles) {
			s.profile = m.profiles[m.profileSel].name
		}
	case modeProfilePlugins:
		s.profile = m.profileOpen
		if row, ok := m.openProfile(); ok && m.connSel < len(row.conns) {
			s.connection = row.conns[m.connSel].key
		}
	}
	return s
}

// aimText is the aim in one comparable string, in a fixed order.
func aimText(aim map[string]any) string {
	parts := make([]string, 0, len(aim))
	for k, v := range aim {
		parts = append(parts, k+"="+fmt.Sprint(v))
	}
	slices.Sort(parts)
	return strings.Join(parts, "\x00")
}

// commandsOffered is whether the list opens over screen now. Not over the three
// gates whose rule is that any other key cancels — a question, an armed answer,
// an armed delete — since a list there would turn a cancel into a place from
// which enter runs something; and not while a call runs, whose answer lands
// under the list and leaves it acting on a screen that is gone. There ctrl+k is
// any other key.
func (m Model) commandsOffered(screen mode) bool {
	if screen == modeRunning {
		return false
	}
	return screen != m.mode || (m.dialog == nil && m.armed == nil && m.armedDelete == "")
}

// opensCommands is whether msg opens the list: ctrl+k, and `:` wherever a bare
// letter is a command — the screens `?` is offered on, which is where k9s and
// vim teach the key. In a box `:` is a letter of what is typed.
func (m Model) opensCommands(msg tea.KeyPressMsg) bool {
	key := msg.String()
	return (key == "ctrl+k" || (key == ":" && m.helpOffered(m.mode))) && m.commandsOffered(m.mode)
}

// carriedQuery is what the list opens on: the words typed into the search box or
// the catalogue's filter, which are a search the list answers too, so taking
// ctrl+k from the middle of one loses nothing typed.
func (m Model) carriedQuery() string {
	switch {
	case m.mode == modeDashboard && m.searchEditing:
		return m.query
	case m.mode == modeBrowse && m.list.FilterState() == list.Filtering:
		return m.list.FilterValue()
	}
	return ""
}

// commandGate is whether screen is one whose keys are its own business: a form,
// the theme editor, a picker, the destructive confirmation. Over one the list
// holds the gate's keys alone, all of them, so leaving goes through the gate's
// own esc and its question, and nothing opened from the list skips the form or
// the confirmation it was in the middle of.
func commandGate(screen mode) bool {
	switch screen {
	case modeForm, modeTheme, modePick, modeConfirm:
		return true
	}
	return false
}

func (m Model) openCommands(query string) Model {
	l := &commandList{query: query, entries: m.commandEntries(), stamp: m.stampNow(), subject: m.commandsSubject()}
	l.narrow()
	m.commands = l
	return m
}

// commandEntries are the list's entries: what the screen's bar, its `?` overlay
// and the drift tests read (footerItems), without the keys that only move a
// cursor, which an entry replayed after the list closes would make mean nothing,
// unless the key names each way it goes (verb), as a record's next row does; the
// answer, where a call waits and no key of the screen says so; what is on the strip,
// on the dashboard; the runs made lately; the panes, off the dashboard; and every
// capability.
func (m Model) commandEntries() []command {
	gate := commandGate(m.mode)
	items := m.footerItems(m.mode)
	var out []command
	for _, it := range items {
		if len(it.keys) == 0 || slices.Contains(it.keys, bindCommands.keys[0]) {
			continue
		}
		if !gate && it.group == groupNavigate && it.rank > rankLeave && len(it.verbs) == 0 {
			continue
		}
		out = append(out, m.keyCommands(it)...)
	}
	if !gate {
		out = append(out, m.answerCommands(items)...)
		if m.mode == modeDashboard {
			out = append(out, m.attentionCommands()...)
		}
		out = append(out, m.recentCommands()...)
		out = append(out, m.dashboardCommands()...)
		out = append(out, m.catalogueCommands()...)
	}
	inorder.By(out, func(a, b command) int { return cmp.Compare(a.place, b.place) })
	return out
}

// keyCommands are the entries one hint becomes: one, or one per verb of a hint
// that teaches two (binding.verbs).
func (m Model) keyCommands(it hintItem) []command {
	if len(it.verbs) == 0 {
		return []command{m.keyCommand(it, it.display, it.keys, it.label)}
	}
	out := make([]command, 0, len(it.verbs))
	for _, v := range it.verbs {
		out = append(out, m.keyCommand(it, cmp.Or(glyphOfKey[v.keys[0]], v.keys[0]), v.keys, v.label))
	}
	return out
}

func (m Model) keyCommand(it hintItem, display string, keys []string, label string) command {
	// A toggle's label carries the mark of the way it points, styled; the list
	// draws its own label and matches on words.
	label = ansi.Strip(label)
	c := command{
		kind: commandKey, key: replayKey(keys), display: display, keys: keys, live: true,
		label: label, detail: it.detail, source: sourceScreen, safety: it.safety, place: placeOf(it),
	}
	switch {
	case it.target == queueCapability && slices.Contains(keys, "w"):
		c.place = placeAnswer
		c.detail = "→ " + it.target + " · " + format.CountOf(len(m.waiting), "call")
	case it.target != "":
		c.place = placeSelection
		c.detail = "→ " + it.target
		switch {
		case m.mode == modeDashboard:
			c.source = sourceTile
		case it.onRow:
			c.source = m.line()
			c.detail += ", this " + c.source
		}
	case c.detail == "":
		if also := hiddenKeys(hintItem{display: display, keys: keys}); len(also) > 0 {
			c.detail = "also " + strings.Join(also, " ")
		}
	}
	c.item = searchItem{ID: label, Summary: c.detail, Keywords: it.words}
	return c
}

// placeOf is where a key's entry stands by what the key does.
func placeOf(it hintItem) commandPlace {
	switch it.group {
	case groupAct:
		return placeAct
	case groupOpen:
		if slices.Contains(it.keys, bindHelp.keys[0]) {
			return placeHelp
		}
		return placeOpen
	case groupArrange:
		return placeArrange
	}
	if it.rank <= rankLeave {
		return placeLeave
	}
	return placeMove
}

// replayKey is the key an entry presses: the first of its keys the keyboard
// reports by that name. The space bar is spelled " " beside "space" in the
// vocabulary, and the terminal reports it as "space" alone.
func replayKey(keys []string) string {
	for _, k := range keys {
		if pressFor(k).String() == k {
			return k
		}
	}
	return keys[0]
}

// answerCommands is the queue, where calls wait and nothing the screen's keys
// teach opens it: a plugin's page that takes `w` for itself, a tile whose own
// `w` is something else, or a box where `w` is a letter. The entry has no key
// there and calls what `w` calls where it works.
func (m Model) answerCommands(items []hintItem) []command {
	if len(m.waiting) == 0 || m.onQueue() || slices.ContainsFunc(items, func(it hintItem) bool { return it.target == queueCapability }) {
		return nil
	}
	if _, ok := m.reg.Capability(queueCapability); !ok {
		return nil
	}
	detail := "→ " + queueCapability + " · " + format.CountOf(len(m.waiting), "call")
	return []command{{
		kind: commandOpen, label: "answer", detail: detail, source: sourceScreen, place: placeAnswer,
		open: func(m Model) (tea.Model, tea.Cmd) {
			nm, cmd, _ := m.openQueue()
			return nm, cmd
		},
		item: searchItem{ID: "answer", Summary: detail, Keywords: []string{"queue", "waiting", "approve", "deny"}},
	}}
}

// dashboardCommands are the dashboard's panes from anywhere else, and the
// dashboard itself, each by the method its key calls there. On the dashboard
// they are its own keys and in the list as such.
func (m Model) dashboardCommands() []command {
	if m.mode == modeDashboard {
		return nil
	}
	panes := []struct {
		it    hintItem
		lands mode
		open  func(Model) (tea.Model, tea.Cmd)
	}{
		{item(bindProfile), modeProfiles, Model.openProfilesPane},
		{item(bindPlugin), modePlugins, Model.openPluginsPane},
		{item(bindTheme), modeTheme, Model.startThemeForm},
		{item(bindBrowse), modeBrowse, Model.openCatalogue},
		{m.unlockItem(), -1, Model.unlockStore},
		{hintItem{label: "dashboard", detail: "the tiles, and the search over everything", group: groupOpen}, modeDashboard, Model.openDashboard},
	}
	var out []command
	for _, p := range panes {
		if p.lands == m.mode {
			continue
		}
		key := ""
		if len(p.it.keys) > 0 {
			key = p.it.keys[0]
		}
		out = append(out, command{
			kind: commandOpen, key: key, display: p.it.display, label: p.it.label, detail: p.it.detail,
			source: sourceDashboard, place: placeOf(p.it), open: p.open,
			item: searchItem{ID: p.it.label, Summary: p.it.detail, Keywords: p.it.words},
		})
	}
	return out
}

// catalogueCommands are every capability, in the catalogue's order, opened as
// the catalogue opens one.
func (m Model) catalogueCommands() []command {
	var out []command
	for _, li := range catalogueItems(m.reg) {
		ci, ok := li.(capItem)
		if !ok {
			continue
		}
		c := ci.c
		out = append(out, command{
			kind: commandCapability, label: c.ID, detail: c.Summary, source: sourceCatalogue,
			safety: c.Safety, place: placeCatalogue, cap: c, item: itemOf(c),
		})
	}
	return out
}

// narrow is the entries the query finds, and the columns they are drawn in.
func (l *commandList) narrow() {
	l.choose()
	l.label, l.keyWidth = l.widest(l.shown)
}

// widest is the cells the longest name among the entries takes, its safety mark
// included, and the longest key, up to the ten the column of the keys has.
func (l *commandList) widest(entries []int) (label, key int) {
	label, key = 12, 6
	for _, i := range entries {
		c := l.entries[i]
		label = max(label, measure.Width(c.label+safetyGlyph(c.safety)))
		key = max(key, min(measure.Width(c.display), 10))
	}
	return label, key
}

// choose is the entries the query finds. An entry whose key is the query comes
// first, so `x` then enter is `x`; then the search bar's ranking over the
// entries' words, ties in the order the list keeps; and a query that finds
// nothing and is long enough to be a misspelling, what it most likely
// misspells. A call typed as `id key=value` finds capabilities alone. With no
// query it is every entry, and of the runs the last few (recentShown): the rest
// are for somebody who has a word to find one by.
func (l *commandList) choose() {
	l.highlight, l.scroll, l.closest, l.given, l.found = 0, 0, false, nil, nil
	query := strings.TrimSpace(l.query)
	if query == "" {
		l.shown = make([]int, 0, len(l.entries))
		runs := 0
		for i, c := range l.entries {
			if c.kind == commandRecent {
				if runs++; runs > recentShown {
					continue
				}
			}
			l.shown = append(l.shown, i)
		}
		return
	}
	find, given := searchCall(query)
	var pool []int
	for i, c := range l.entries {
		if len(given) == 0 || c.kind == commandCapability {
			pool = append(pool, i)
		}
	}
	var exact []int
	if len(given) == 0 {
		for _, i := range pool {
			if c := l.entries[i]; c.live && slices.Contains(c.keys, query) {
				exact = append(exact, i)
			}
		}
	}
	items := make([]searchItem, len(pool))
	for n, i := range pool {
		items[n] = l.entries[i].item
	}
	found, nearest := rankedItems(find, items)
	if nearest && len(exact) > 0 {
		found, nearest = nil, false
	}
	l.shown, l.found = exact, make(map[int]match.Result, len(found))
	for _, r := range found {
		i := pool[r.Index]
		l.found[i] = r
		if !slices.Contains(exact, i) {
			l.shown = append(l.shown, i)
		}
	}
	l.closest, l.given = nearest, given
}

// commandKeys are the list's own keys. Typing narrows it, the arrows and their
// readline and tab spellings move the highlight as they do in the search box,
// enter runs, and esc and ctrl+k close it with nothing run. esc leaves at once
// rather than first clearing the words: ctrl+u clears them.
func (m Model) commandKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	l := *m.commands
	switch msg.String() {
	case "ctrl+c":
		// Pressed on the screen under the list, which knows whether quitting
		// asks first: a form with something typed in it does.
		m.commands = nil
		nm, cmd := m.Update(pressFor("ctrl+c"))
		return nm, cmd, true
	case "esc", "ctrl+k":
		m.commands = nil
		return m, nil, true
	case "enter":
		nm, cmd := m.runHighlighted()
		return nm, cmd, true
	case "up", "ctrl+p", "shift+tab":
		l.highlight--
	case "down", "ctrl+n", "tab":
		l.highlight++
	case "pgup":
		l.highlight -= m.commandRows()
	case "pgdown":
		l.highlight += m.commandRows()
	case "home":
		l.highlight = 0
	case "end":
		l.highlight = len(l.shown) - 1
	case "backspace":
		if l.query == "" {
			m.commands = nil
			return m, nil, true
		}
		r := []rune(l.query)
		l.query = string(r[:len(r)-1])
		l.narrow()
	case "alt+backspace", "ctrl+w":
		l.query = trimLastWord(l.query)
		l.narrow()
	case "ctrl+u":
		l.query = ""
		l.narrow()
	default:
		if msg.Text != "" && !strings.ContainsFunc(msg.Text, func(r rune) bool { return !unicode.IsPrint(r) }) {
			l.query += msg.Text
			l.narrow()
		}
	}
	// Before the rows are counted: the bar under the box says what enter does to
	// the highlighted entry, so counting them reads it.
	l.clamp()
	m.commands = &l
	m.commands.settle(m.commandRows())
	return m, nil, true
}

// clamp keeps the highlight on an entry.
func (l *commandList) clamp() {
	l.highlight = max(min(l.highlight, len(l.shown)-1), 0)
}

// settle keeps the highlight on an entry and in the rows the box shows.
func (l *commandList) settle(rows int) {
	l.clamp()
	if l.highlight < l.scroll {
		l.scroll = l.highlight
	}
	if l.highlight >= l.scroll+rows {
		l.scroll = l.highlight - rows + 1
	}
	l.scroll = max(min(l.scroll, len(l.shown)-rows), 0)
}

// runHighlighted is enter: the list closes, and the highlighted entry runs on
// the screen under it if that screen is still the one the list was opened over.
func (m Model) runHighlighted() (tea.Model, tea.Cmd) {
	l := m.commands
	c, ok := l.highlighted()
	if !ok {
		return m, nil
	}
	if c.kind == commandCapability && len(l.given) > 0 {
		// Refused with the line kept open on what was typed, as the search box
		// keeps it: a secret is never taken from a line that shows what is typed.
		values, refused := givenValues(c.cap, l.given)
		if refused != "" {
			m.refuse(refused)
			return m, nil
		}
		c.values = values
	}
	m.commands = nil
	if m.stampNow() != l.stamp {
		m.refuse("the screen changed under the list — nothing ran")
		return m, nil
	}
	return m.runCommand(c)
}

// runCommand does what the entry is.
//
// A key entry is the key, pressed through update as the keyboard presses it, so
// the flash is reset and the press goes to the handler the key goes to, gate and
// guard included. Update is around this already, and what it does after every
// message is done once: a page that arms a tick as it opens (watchGate) armed
// two. A capability is opened as a name typed into the search bar
// opens one, with a fresh trail and nothing of the page under the list carried:
// the trail and the last run's values are also what aim a row's actions at
// another server, and a capability picked by name must never inherit an aim
// from the page the list happened to be opened over.
//
// A run already made is opened the same way and always on its form (formOf),
// whatever its capability does when it is picked from the catalogue: the
// person made it once, and once is not every time they look for it. Its
// connection is asked about again here, since the one that is on can lapse
// while the list is open and no key of the screen is told.
func (m Model) runCommand(c command) (tea.Model, tea.Cmd) {
	if c.kind == commandRecent {
		if !m.offersRun(c.cap, c.profile, c.values) {
			m.refuse("the environment changed under the list — nothing opened")
			return m, nil
		}
		c.values = formOf(c)
	}
	switch c.kind {
	case commandOpen:
		return c.open(m)
	case commandCapability, commandRecent:
		m.origin = modeDashboard
		if m.mode == modeBrowse {
			m.origin = modeBrowse
		}
		m.trail, m.backQuery, m.formBehind = nil, "", false
		m.lastValues, m.lastYes = nil, false
		return m.openByName(c.cap, c.values)
	}
	return m.update(pressFor(c.key))
}

// commandsSubject is what the list acts on, for the right of its border: the
// row under the cursor as the table draws it, masked cells masked; the selected
// tile, plugin or profile; the capability of a form or a confirmation.
func (m Model) commandsSubject() string {
	switch m.mode {
	case modeDashboard:
		if m.selected > 0 && m.selected < len(m.tiles) {
			return m.tiles[m.selected].cap.ID
		}
		return m.header
	case modeResult:
		if cur, ok := m.cursorIn(m.result.view); ok && m.walked() {
			if cur.heading {
				return cmp.Or(oneLine(cur.title), cur.section)
			}
			return fmt.Sprintf("%s %d · %s", cur.line(), cur.row+1, rowTitle(cur.record()))
		}
		return m.current.ID
	case modeBrowse:
		if it, ok := m.list.SelectedItem().(capItem); ok {
			return it.c.ID
		}
	case modePlugins:
		if m.pluginSel < len(m.plugins) {
			return m.plugins[m.pluginSel].plugin.Name
		}
	case modeProfiles:
		if m.profileSel < len(m.profiles) {
			return m.profiles[m.profileSel].name
		}
	case modeProfilePlugins:
		if row, ok := m.openProfile(); ok && m.connSel < len(row.conns) {
			return m.profileOpen + " · " + row.conns[m.connSel].key
		}
		return m.profileOpen
	case modeForm, modeConfirm, modePick:
		return m.current.ID
	}
	return ""
}

// highlighted is the entry the cursor is on, false in a list that shows none and
// for a highlight on no entry, which nothing may end the program over.
func (l *commandList) highlighted() (command, bool) {
	if l.highlight < 0 || l.highlight >= len(l.shown) {
		return command{}, false
	}
	return l.entries[l.shown[l.highlight]], true
}

// commandItems are the bar while the list is open: its own keys, and nothing of
// the screen under it, which answers none while the list holds the keyboard.
// enter runs the entry, but for a run already made, which it only opens: said
// there, since that is the entry somebody hesitates over.
func (m Model) commandItems() []hintItem {
	enter := enterActs("run")
	if m.commands != nil {
		if c, ok := m.commands.highlighted(); ok && c.kind == commandRecent {
			enter = enterActs("open its form")
		}
	}
	return []hintItem{
		{
			display: "↑↓", label: "pick", rank: rankPrimary, group: groupNavigate,
			keys: []string{"up", "down", "ctrl+p", "ctrl+n", "tab", "shift+tab", "pgup", "pgdown", "home", "end"},
		},
		enter,
		{display: "esc", label: "close", rank: rankLeave, keys: []string{"esc", "ctrl+k", "backspace"}, group: groupNavigate},
		{display: "ctrl+c", label: "quit", rank: rankLeave, keys: []string{"ctrl+c"}, group: groupNavigate},
	}
}

// commandsBar is the list's bar, with the flash where a refusal on enter says
// why nothing ran.
func (m Model) commandsBar() string {
	items := m.commandItems()
	if m.flash != "" {
		items = append([]hintItem{m.flashItem(false)}, items...)
	}
	return fitHintBar(m.width, footerMaxLines, items...)
}

// commandRows is how many entries the box shows: the terminal's rows less ten,
// at least five and at most twenty, so a frame of the screen stays round it;
// on a terminal under fifteen rows, all the room above the bar.
func (m Model) commandRows() int {
	top, room := m.commandsRoom()
	rows := min(max(m.height-10, 5), 20)
	if m.height < 15 {
		rows = room
	}
	rows = min(rows, room-top)
	if m.commands != nil && m.commands.closest {
		rows--
	}
	return max(rows, 1)
}

// commandsRoom is the row the box's top border is drawn on, under the screen's
// header and on the dashboard its strip, and the rows above the list's bar less the
// box's four of its own: the borders, the query and the line under it.
func (m Model) commandsRoom() (top, room int) {
	if m.height >= 15 {
		top = 1
	}
	top = m.overStrip(top)
	bar := strings.Count(m.commandsBar(), "\n") + 1
	return top, m.height - bar - 4
}

// commandsBox is where the list is drawn: the box, and the screen row of its
// first entry, so a click lands on the entry somebody is looking at.
type commandsBox struct {
	lines           []string
	x, y, width     int
	first, rows     int
	bar             []string
	label, keyWidth int
}

func (m Model) commandsGeometry() commandsBox {
	l := m.commands
	g := commandsBox{width: min(m.width-4, 100), bar: strings.Split(m.commandsBar(), "\n")}
	g.x = max((m.width-g.width)/2, 0)
	g.y, _ = m.commandsRoom()
	inner := g.width - 4
	rows := m.commandRows()
	visible := l.shown[l.scroll:min(l.scroll+rows, len(l.shown))]

	body := []string{m.commandsPrompt(inner), ""}
	quoted := `"` + measure.Truncate(textclean.Terminal(l.query), max(inner/2, 8), "…") + `"`
	switch {
	case len(l.shown) == 0:
		body = append(body,
			theme.Subtle.Render("  nothing here answers to "+quoted),
			theme.Subtle.Render("  ctrl+u clears the words · esc closes"))
	case l.closest:
		body = append(body, theme.Subtle.Render("  nothing answers to "+quoted+" — closest:"))
	}
	g.first = g.y + 1 + len(body)
	g.rows = len(visible)

	// Of every entry the query finds and not of the rows on show, so the columns
	// stay where they are as the list scrolls. On a terminal where the longest name
	// leaves no detail any room, it is of the rows on show: one long name would
	// take the detail of every entry there is.
	g.label, g.keyWidth = min(l.label, inner/2), l.keyWidth
	if inner-2-g.label-g.keyWidth-m.commandSource()-2 < minCommandDetail {
		label, _ := l.widest(visible)
		g.label = min(label, inner/2)
	}
	for n, i := range visible {
		body = append(body, m.commandLine(l.entries[i], l.found[i], l.scroll+n == l.highlight, inner, g))
	}

	var right []string
	if l.subject != "" {
		right = append(right, measure.Truncate(l.subject, max(inner/2, 12), "…"))
	}
	if len(l.shown) > 0 {
		right = append(right, fmt.Sprintf("%d of %d", l.highlight+1, len(l.shown)))
	}
	box := panel(panelHead{Title: "commands", Right: strings.Join(right, " · "), Heavy: m.noColor}, strings.Join(body, "\n"), g.width, 0, true)
	g.lines = strings.Split(box, "\n")
	return g
}

// commandsPrompt is the query's line: what is typed after `›`, its end kept
// when it is longer than the line, and the cursor after it.
func (m Model) commandsPrompt(inner int) string {
	query := textclean.Terminal(m.commands.query)
	if w := inner - 4; measure.Width(query) > w {
		query = "…" + measure.TruncateLeft(query, measure.Width(query)-w+1, "")
	}
	return theme.AccentTxt.Render("›") + " " + query + theme.AccentTxt.Render("▏")
}

// safetyGlyph is the mark a write or a destructive call carries beside its
// name, as a result's head draws it (capHead).
func safetyGlyph(s plugin.Safety) string {
	switch s {
	case plugin.Write:
		return " ✎"
	case plugin.Destructive:
		return " ⚠"
	}
	return ""
}

// minCommandDetail is the fewest cells an entry's detail is drawn in.
const minCommandDetail = 16

// commandSource is the cells where an entry says it is from, and the two before them.
func (m Model) commandSource() int {
	if m.width < 40 {
		return 0
	}
	return 2 + 9
}

// commandLine is one entry: the marker, the label and its safety mark, the
// detail, the key, and the source, with what the query found the entry by marked in
// the first two. The detail goes first when the line is short, and the source on a
// terminal under forty columns.
func (m Model) commandLine(c command, by match.Result, selected bool, inner int, g commandsBox) string {
	// A row action's label is a plugin's text, drawn as its detail is.
	text := oneLine(textclean.Terminal(c.label))
	marker, style := "  ", lipgloss.NewStyle()
	if selected {
		marker, style = theme.AccentTxt.Render("▸ "), theme.Title
	}
	glyph := safetyGlyph(c.safety)
	room := max(g.label-measure.Width(glyph), 1)
	label := measure.Truncate(text, room, "…")
	if c.kind == commandCapability || c.kind == commandRecent {
		label = cutID(text, room)
	}
	name := drawMatched(label, text, by.Marks(text), style) + safetyStyle(c.safety).Render(glyph)
	left := marker + cell(name, g.label)

	keyStyle := theme.Key
	if !c.live {
		keyStyle = theme.Subtle
	}
	right := keyStyle.Render(fmt.Sprintf("%*s", g.keyWidth, c.display))
	if m.commandSource() > 0 {
		right += "  " + theme.Subtle.Render(fmt.Sprintf("%-9s", c.source))
	}

	if room := inner - measure.Width(left) - measure.Width(right) - 2; room >= minCommandDetail {
		if detail := m.commandDetail(c, by, room); detail != "" {
			left += " " + detail
		}
	}
	gap := max(inner-measure.Width(left)-measure.Width(right), 1)
	return left + strings.Repeat(" ", gap) + right
}

// commandDetail is an entry's detail in room cells. A call typed into the line has what
// it states there, which is the person's own text and nothing the query found.
func (m Model) commandDetail(c command, by match.Result, room int) string {
	clean := func(s string) string { return oneLine(textclean.Terminal(s)) }
	whole := clean(c.detail)
	cut := whole
	switch {
	case c.kind == commandCapability && len(m.commands.given) > 0:
		whole, by = clean(givenText(c.cap, m.commands.given)), match.Result{}
		cut = whole
	case c.kind == commandCapability:
		whole = clean(titled(c.cap, c.detail, room))
		cut = whole
	case c.kind == commandRecent:
		cut = clean(runDetail(c, room))
	}
	marks := marksOn(by, whole, cmp.Or(clean(c.searched), whole))
	return drawMatched(cutWords(cut, room), whole, marks, theme.Subtle)
}

// givenText is the inputs a call typed into the line states, as the detail of
// the capability it finds. A secret's value is masked: the form asks for it,
// and the line it was typed on is the one place it shows.
func givenText(c plugin.Capability, given [][2]string) string {
	parts := make([]string, 0, len(given))
	for _, kv := range given {
		value := kv[1]
		if i := slices.IndexFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == kv[0] }); i >= 0 && c.Inputs[i].Type.Sensitive() {
			value = view.Mask
		}
		parts = append(parts, kv[0]+"="+value)
	}
	return strings.Join(parts, " · ")
}

// commandsView draws the list over base, the screen under it: the screen dimmed
// to one muted colour, as a question's backdrop is, the box under its header,
// and the list's bar on the bottom rows in place of the screen's, which answers
// no key while the list is open.
func (m Model) commandsView(base string) string {
	g := m.commandsGeometry()
	lines := strings.Split(base, "\n")
	if own := strings.Count(m.footerFor(m.mode), "\n") + 1; len(lines) >= own {
		lines = lines[:len(lines)-own]
	}
	room := max(m.height-len(g.bar), 0)
	if len(lines) > room {
		lines = lines[:room]
	}
	for len(lines) < room {
		lines = append(lines, "")
	}
	dim := func(s string) string { return theme.Subtle.Render(s) }
	for i, line := range lines {
		plain := ansi.Strip(line)
		if i == stripRow && m.stripShown() {
			lines[i] = m.behindBox()
			continue
		}
		if i < g.y || i >= g.y+len(g.lines) {
			lines[i] = dim(plain)
			continue
		}
		left := measure.Truncate(plain, g.x, "")
		left += strings.Repeat(" ", max(g.x-measure.Width(left), 0))
		right := measure.TruncateLeft(plain, g.x+g.width, "")
		lines[i] = dim(left) + g.lines[i-g.y] + dim(right)
	}
	return strings.Join(append(lines, g.bar...), "\n")
}

// commandsClick is a click while the list is open. On an entry it moves the
// highlight there and runs nothing, the rule a click keeps everywhere it selects:
// a double click is not an event, and one made of two clicks would make the
// second an act. Outside the box it closes the list, a dismissal and never an
// act, and is not passed to the screen behind, which it was not aimed at.
func (m Model) commandsClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	g := m.commandsGeometry()
	x, y := msg.X, msg.Y-m.banner
	if x < g.x || x >= g.x+g.width || y < g.y || y >= g.y+len(g.lines) {
		m.commands = nil
		return m, nil
	}
	if i := y - g.first; msg.Button == tea.MouseLeft && i >= 0 && i < g.rows {
		l := *m.commands
		l.highlight = l.scroll + i
		m.commands = &l
	}
	return m, nil
}

// commandsWheel scrolls the entries, the highlight kept among the ones drawn.
func (m Model) commandsWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	l := *m.commands
	rows := m.commandRows()
	switch msg.Button {
	case tea.MouseWheelUp:
		l.scroll = max(l.scroll-1, 0)
	case tea.MouseWheelDown:
		l.scroll = max(min(l.scroll+1, len(l.shown)-rows), 0)
	}
	l.highlight = max(min(l.highlight, l.scroll+rows-1, len(l.shown)-1), l.scroll, 0)
	m.commands = &l
	return m, nil
}

// commandsPaste is a paste while the list is open: onto the query, as one line,
// and cleaned as the search box cleans one (pastedQuery).
func (m Model) commandsPaste(msg tea.PasteMsg) Model {
	l := *m.commands
	l.query += pastedQuery(msg.Content)
	l.narrow()
	m.commands = &l
	return m
}
