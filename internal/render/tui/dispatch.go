package tui

import (
	"cmp"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Input dispatch: every key press and wheel event, routed to the open pane.
//
// One handler per mode rather than one 380-line switch inside Update — the
// carve deliberately left out of the pure-move commits, because the
// bool these handlers return is new logic: it says whether the pane consumed
// the key. False hands the key to the pane's passthrough at the bottom of
// Update — the embedded list, form or viewport — and **promises m was not
// changed on the way**: the passthrough updates Update's own copy of the
// model, so a mutation made on this one would be silently lost. Every
// handler that returns false anywhere must mutate nothing before doing so.

// keyPress routes one key press to the open pane's handler.
func (m Model) keyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	// A question over the screen takes every key before anything else does,
	// the help overlay and the armed answers included: it is modal.
	if m.dialog != nil {
		return m.dialogKeys(msg)
	}
	if m.help {
		return m.helpKeys(msg)
	}
	// The open list holds the keyboard as the overlay does. It is never open
	// over the gates below it in this order, which is what keeps them gates:
	// commandsOffered refuses to open it over an armed answer or an armed
	// delete, so ctrl+k there is any other key.
	if m.commands != nil {
		return m.commandKeys(msg)
	}
	// Before the pane's own handler, and after the delete gate's claim on
	// every key: while a removal is armed any key but `y` disarms it, and
	// `?` is any key. helpOffered is the same predicate the footer asks.
	if m.armed != nil {
		return m.armedKeys(msg)
	}
	if msg.String() == "?" && m.armedDelete == "" && m.helpOffered(m.mode) {
		m.help, m.helpScroll = true, 0
		return m, nil, true
	}
	// Before the screen's own handler, which in a form or a filter would take
	// ctrl+k as a box's key: the list is the way to the keys a box hides.
	if m.opensCommands(msg) {
		return m.openCommands(m.carriedQuery()), nil, true
	}
	if msg.String() == "w" && m.answersWaiting() {
		return m.openQueue()
	}
	switch m.mode {
	case modeDashboard:
		return m.dashboardKeys(msg)
	case modePlugins:
		return m.pluginsKeys(msg)
	case modeProfiles:
		return m.profilesKeys(msg)
	case modeProfilePlugins:
		return m.profilePluginsKeys(msg)
	case modeBrowse:
		return m.browseKeys(msg)
	case modeForm:
		return m.formKeys(msg)
	case modeTheme:
		return m.themeKeys(msg)
	case modePick:
		return m.pickKeys(msg)
	case modeResult:
		return m.resultKeys(msg)
	case modeRunning:
		return m.runningKeys(msg)
	case modeConfirm:
		return m.confirmKeys(msg)
	}
	return m, nil, false
}

func (m Model) dashboardKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	if m.searchEditing {
		nm, cmd := m.updateSearch(msg)
		return nm, cmd, true
	}
	// Before the switch: enter on a header folds it and does not open a tile.
	if next, handled := m.sectionKeys(msg.String()); handled {
		return next, nil, true
	}
	switch msg.String() {
	case "q", "ctrl+c":
		return m.quit()
	case "b":
		nm, cmd := m.openCatalogue()
		return nm, cmd, true
	case "/":
		// Focus the live search bar.
		m.selected = 0
		m.searchEditing = true
		m.clampScroll()
		return m, nil, true
	case "left", "h":
		m.moveSelection(-1, 0)
	case "right", "l", "tab":
		m.moveSelection(1, 0)
	case "shift+tab":
		m.moveBack()
	case "home":
		m.selectEdge(false)
	case "end":
		m.selectEdge(true)
	case "!":
		return m.toNextProblem(), nil, true
	case "up", "k":
		m.moveSelection(0, -1)
	case "down", "j":
		m.moveSelection(0, 1)
	case "enter":
		nm, cmd := m.openTile(m.selected)
		return nm, cmd, true
	case "H":
		// Curating the dashboard belongs on the dashboard, not in a
		// text editor: the arrangement is a visual thing.
		m.flash = m.hideSelected()
		return m, nil, true
	case "ctrl+z":
		cmd := m.undo()
		return m, cmd, true
	case "V":
		// Another screen of the dashboard: the default, then each view in
		// turn. Session-only, so looking at the databases' screen does not
		// switch environment, and a switch (u) undoes it.
		cmd := m.cycleView(1)
		return m, cmd, true
	case "v":
		// The same walk the other way round, as shift+tab is tab's: a person
		// who went one screen too far is one key from where they were.
		cmd := m.cycleView(-1)
		return m, cmd, true
	case "U":
		// The encrypted store, for this session: tiles that read a profile's
		// credential from it fail every tick until somebody opens it, and this
		// is where a person does (kvunlock.go).
		nm, cmd := m.unlockStore()
		return nm, cmd, true
	case "+":
		// The other half of H, from the screen it is about: what to add
		// is chosen in the catalogue, where + on a row is the add itself.
		m.mode = modeBrowse
		m.guide("pick a capability — + on its row puts it on the dashboard")
		return m, nil, true
	case "p":
		nm, cmd := m.openPluginsPane()
		return nm, cmd, true
	case "f":
		nm, cmd := m.openProfilesPane()
		return nm, cmd, true
	case "t":
		nm, cmd := m.startThemeForm()
		return nm, cmd, true
	case "[", "<":
		m.flash = m.moveSelected(-1)
		return m, nil, true
	case "]", ">":
		m.flash = m.moveSelected(1)
		return m, nil, true
	case "{":
		m.flash = m.resizeSelected(-1)
		return m, nil, true
	case "}":
		m.flash = m.resizeSelected(1)
		return m, nil, true
	case "r":
		// Asks a paused tile again, or runs one that was left for its first pace,
		// and nothing else: a tile that is running needs no key, and the footer
		// offers this one only on a tile that has stopped or has not started. `r`
		// is the key every screen answers to re-run (plugin.ReservedActionKeys),
		// so no tile's action can have it.
		//
		// A tile whose run is overdue is one somebody presses it on as well, and is
		// told that there is nothing to start.
		if m.selected > 0 && m.selected < len(m.tiles) {
			t := &m.tiles[m.selected]
			if t.paused() || t.deferred(time.Now()) {
				t.resume()
				m.tickGen++
				return m, refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor), true
			}
			if why := t.runs.overdue(t.asks, t.cap.ID, time.Now()); why != nil {
				m.refuse(why.Message)
			}
		}
		return m, nil, true
	case "c":
		// A tile's own declared Copy value, straight off its current
		// preview — the same "c" a result already open answers to
		// (resultKeys), reached here without opening the tile first.
		if m.selected > 0 && m.selected < len(m.tiles) {
			t := m.tiles[m.selected]
			if spec, ok := copySpecFor(t.cap); ok {
				nm, cmd := m.copyOrPick(spec, t.cap, m.tileReturned(m.selected), modeDashboard)
				return nm, cmd, true
			}
		}
		// And the tile's action where it has no Copy, which a capability
		// cannot declare beside an action on c (plugin.Validate): kv.list
		// binds c to copy a row's value, the bar said so, and this answered
		// nothing.
		return m.tileAction(msg.String())
	default:
		return m.tileAction(msg.String())
	}
	return m, nil, true
}

// The places the dashboard's own keys open, each one method that the key calls
// and that anything else opening the same place calls as well, so the two
// cannot come to differ in what they set up.

// openCatalogue is every capability, by plugin.
func (m Model) openCatalogue() (tea.Model, tea.Cmd) {
	m.mode = modeBrowse
	return m, nil
}

// openPluginsPane is what is installed, and what it puts on the dashboard —
// including the way back for anything H took off.
func (m Model) openPluginsPane() (tea.Model, tea.Cmd) {
	m.plugins = m.pluginInventory()
	m.pluginSel, m.pluginScroll = 0, 0
	m.mode = modePlugins
	return m, nil
}

// openProfilesPane is the environments, and which one this machine is in. `f`
// opens it because `p` is the plugin inventory: a profile is a place, not a
// plugin, and one key for both would be a lie about what they are.
func (m Model) openProfilesPane() (tea.Model, tea.Cmd) {
	m.profiles = m.profileRows()
	// The inventory too, though this pane never shows it: the plugin editor one
	// level in is built from it — its `plugin:` completions and every config
	// field it offers. Opening the profiles pane without passing through `p`
	// first used to reach an editor with no fields and nothing to complete.
	m.plugins = m.pluginInventory()
	m.profileSel, m.profileScroll = 0, 0
	m.mode = modeProfiles
	return m, nil
}

// openDashboard is the dashboard from wherever the command list was opened. The
// way back from the page left is spent, as the queue's key spends it
// (openQueue): esc from the dashboard goes nowhere, and a trail kept for a page
// nobody is on would aim the next one's actions with it.
func (m Model) openDashboard() (tea.Model, tea.Cmd) {
	m.origin = modeDashboard
	m.trail, m.backQuery, m.formBehind = nil, "", false
	return m.backToDashboard()
}

// tileAction runs the selected tile's action on key: one key opens a sibling
// capability (e.g. `a` on the note tile opens the add form), as the key on the
// tile's page does, with what the tile was asked and the profile it is pinned to.
// It used to open what it leads to and nothing more, so the key of a tile about
// prod opened a form about whichever environment was switched on. A key that is no
// action of the tile does nothing.
func (m Model) tileAction(key string) (tea.Model, tea.Cmd, bool) {
	a, ok := m.selectedAction(key)
	if !ok {
		return m, nil, true
	}
	if a.src != srcNone {
		m.origin = modeDashboard
		m.trail = nil
		m.backQuery, m.formBehind = "", false
		nm, cmd := m.rowActionOnATile(a)
		return nm, cmd, true
	}
	nm, cmd := m.runsOnATile(a)
	return nm, cmd, true
}

func (m Model) pluginsKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m.quit()
	case "esc", "p":
		m.mode = modeDashboard
		m.tickGen++
		return m, refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor), true
	case "up", "k":
		m.pluginSel = max(m.pluginSel-1, 0)
		m.clampPluginScroll(m.pluginBodyHeight())
		return m, nil, true
	case "down", "j":
		m.pluginSel = min(m.pluginSel+1, len(m.plugins)-1)
		m.clampPluginScroll(m.pluginBodyHeight())
		return m, nil, true
	case " ", "space", "x", "enter":
		if msg.String() != "enter" {
			m.flash = m.toggleShown(m.pluginSel)
			return m, nil, true
		}
		// Enter is about the capabilities rather than the tile: drop
		// the namespace into the search bar, which is where every one
		// of them is a keystroke away.
		if m.pluginSel < len(m.plugins) {
			// An artifact that was never launched declared nothing, so
			// the search would open on a namespace with no rows under
			// it — a dead end that reads as a broken catalogue rather
			// than as a decision waiting to be made.
			if row := m.plugins[m.pluginSel]; !row.usable() {
				m.refuse(untrustedNote(row))
				return m, nil, true
			}
			m.mode = modeDashboard
			m.selected = 0
			m.searchEditing = true
			m.query = m.plugins[m.pluginSel].plugin.Name + "."
			m.searchSel = 0
			m.clampScroll()
		}
		m.tickGen++
		return m, refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor), true
	case "t":
		// The trust decision, taken where the digest and the artifact
		// path are already on the screen.
		m.flash = m.trustSelected()
		return m, nil, true
	case "a":
		// The credential decision, one permission further along than `t`
		// and deliberately not shaped like it: this opens a form rather
		// than acting, because a plugin declares several locations and a
		// bare key would hand over every one of them from a cursor
		// position. See pluginallow.go.
		if m.pluginSel < len(m.plugins) {
			nm, cmd := m.startAllowForm(m.plugins[m.pluginSel])
			return nm, cmd, true
		}
		return m, nil, true
	case "c":
		if m.pluginSel < len(m.plugins) {
			// The form is built from the inputs a plugin declares, and
			// an untrusted one has declared nothing — so this would
			// open an empty form and write a `plugins:` section that
			// nothing reads.
			if row := m.plugins[m.pluginSel]; !row.usable() {
				m.refuse(untrustedNote(row))
				return m, nil, true
			}
			nm, cmd := m.startConfigForm(m.plugins[m.pluginSel])
			return nm, cmd, true
		}
		return m, nil, true
	}
	return m, nil, true
}

func (m Model) profilesKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	// The armed half of the delete gate — see Model.armedDelete. Only `y`
	// fires; every other key disarms and is *spent* doing so, because a
	// cancel that also moved the cursor or opened a form would make the safe
	// answer do something. Swallowing everything is also what freezes the
	// selection between the two presses, so what `y` deletes is exactly what
	// the bar named. ctrl+c stays an exit rather than a cancel: an emergency
	// key that sometimes means "no, the other thing" is not an emergency key.
	if m.armedDelete != "" {
		if msg.String() == "ctrl+c" {
			return m.quit()
		}
		fire := msg.String() == "y"
		m.armedDelete = ""
		if fire {
			m.flash = m.deleteSelectedProfile()
			m.profiles = m.profileRows()
			m.profileSel = min(m.profileSel, max(len(m.profiles)-1, 0))
			m.clampProfileScroll(m.profileBodyHeight(modeProfiles))
			return m, m.syncActive(), true
		}
		return m, nil, true
	}
	switch msg.String() {
	case "q", "ctrl+c":
		return m.quit()
	case "esc", "f":
		nm, cmd := m.backToDashboard()
		return nm, cmd, true
	case "up", "k":
		m.profileSel = max(m.profileSel-1, 0)
		m.clampProfileScroll(m.profileBodyHeight(modeProfiles))
		return m, nil, true
	case "down", "j":
		m.profileSel = min(m.profileSel+1, max(len(m.profiles)-1, 0))
		m.clampProfileScroll(m.profileBodyHeight(modeProfiles))
		return m, nil, true
	case "u":
		// The switch is the one action here that changes what every
		// other screen shows, so it re-binds and re-runs the tiles
		// rather than waiting for the next visit to the dashboard.
		m.flash = m.useSelectedProfile()
		m.profiles = m.profileRows()
		return m, m.syncActive(), true
	case "n":
		nm, cmd := m.startProfileForm("")
		return nm, cmd, true
	case "enter", "right", "l":
		if m.profileSel < len(m.profiles) {
			m.profileOpen = m.profiles[m.profileSel].name
			m.connSel, m.connScroll = 0, 0
			m.mode = modeProfilePlugins
		}
		return m, nil, true
	case "c", "e":
		if m.profileSel < len(m.profiles) {
			nm, cmd := m.startProfileForm(m.profiles[m.profileSel].name)
			return nm, cmd, true
		}
		return m, nil, true
	case "d":
		if m.profileSel < len(m.profiles) {
			m.armedDelete = m.profiles[m.profileSel].name
		}
		return m, nil, true
	case "y":
		// The same predicate the footer offers the key on, so the two cannot
		// disagree — a key that answers where nothing advertises it is what
		// TestEveryKeyAScreenAnswersToIsAdvertised exists to catch, and a key
		// whose only answer is "there was nothing to do" is the dead key this
		// app keeps removing. The band above has already said whether this
		// environment needs a credential.
		if !m.selectedProfileHasUnsetCredential() {
			return m, nil, true
		}
		flash, cmd := m.copyExportLine()
		m.flash = flash
		return m, cmd, true
	}
	return m, nil, true
}

func (m Model) profilePluginsKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	// Same two-press gate as profilesKeys, one level down; the reasoning
	// lives there and on Model.armedDelete.
	if m.armedDelete != "" {
		if msg.String() == "ctrl+c" {
			return m.quit()
		}
		fire := msg.String() == "y"
		m.armedDelete = ""
		if fire {
			m.flash = m.deleteSelectedConn()
			m.profiles = m.profileRows()
			row, _ := m.openProfile()
			m.connSel = min(m.connSel, max(len(row.conns)-1, 0))
			m.clampConnScroll(m.profileBodyHeight(modeProfilePlugins))
			return m, m.syncActive(), true
		}
		return m, nil, true
	}
	row, open := m.openProfile()
	switch msg.String() {
	case "q", "ctrl+c":
		return m.quit()
	case "esc", "left", "h":
		m.profileOpen = ""
		m.mode = modeProfiles
		return m, nil, true
	case "up", "k":
		m.connSel = max(m.connSel-1, 0)
		m.clampConnScroll(m.profileBodyHeight(modeProfilePlugins))
		return m, nil, true
	case "down", "j":
		m.connSel = min(m.connSel+1, max(len(row.conns)-1, 0))
		m.clampConnScroll(m.profileBodyHeight(modeProfilePlugins))
		return m, nil, true
	case "n":
		nm, cmd := m.startConnForm("")
		return nm, cmd, true
	case "c", "e", "enter":
		if open && m.connSel < len(row.conns) {
			nm, cmd := m.startConnForm(row.conns[m.connSel].key)
			return nm, cmd, true
		}
		return m, nil, true
	case "s":
		nm, cmd := m.startCredentialForm()
		return nm, cmd, true
	case "d":
		if open && m.connSel < len(row.conns) {
			m.armedDelete = row.conns[m.connSel].key
		}
		return m, nil, true
	}
	return m, nil, true
}

func (m Model) browseKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	// While filtering, every key belongs to the filter input.
	if m.list.FilterState() == list.Filtering {
		return m, nil, false
	}
	switch msg.String() {
	case "q", "ctrl+c":
		return m.quit()
	case "esc":
		// Back to the dashboard; restart its refresh loop. With a filter
		// applied, esc belongs to the list, which clears it.
		if m.list.FilterState() == list.Unfiltered {
			m.mode = modeDashboard
			m.tickGen++
			return m, refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor), true
		}
	case "enter":
		if item, ok := m.list.SelectedItem().(capItem); ok {
			m.origin = modeBrowse
			nm, cmd := m.openByName(item.c, nil)
			return nm, cmd, true
		}
	case "+":
		if item, ok := m.list.SelectedItem().(capItem); ok {
			nm, cmd := m.offerAdd(item.c, modeBrowse)
			return nm, cmd, true
		}
	}
	return m, nil, false
}

func (m Model) formKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	switch msg.String() {
	case "esc":
		// A picker with a filter open or applied answers esc itself, the way a
		// combobox closes its popup before the dialog around it.
		if m.form != nil && filterHoldsEsc(m.form.form) {
			nm, cmd := m.clearPickerFilter()
			return nm, cmd, true
		}
		// The second stage of a form that asks in two goes back to the first,
		// which is a step of the same form and not a way out of it.
		if m.form != nil && m.form.firstStage != nil {
			if m.form.stepTouched() {
				return m.openDialog(discardStepDialog()), nil, true
			}
			nm, cmd := m.backToStageOne()
			return nm, cmd, true
		}
		if m.form != nil && m.form.touched() {
			return m.openDialog(discardFormDialog()), nil, true
		}
		nm, cmd := m.closeForm()
		return nm, cmd, true
	case "ctrl+c":
		// Asks first like esc, and quits from the question as it does from any
		// other: a second ctrl+c is the answer for somebody who meant to leave.
		if m.form != nil && m.form.touched() {
			return m.openDialog(discardFormDialog()), nil, true
		}
		return m.quit()
	case "shift+enter", "alt+enter", "ctrl+s":
		nm, cmd := m.fastSubmitForm()
		return nm, cmd, true
	case "enter":
		// A required box that answers the last of them finishes the form, as
		// ctrl+s does (enterFinishes); every other enter is the form's own,
		// which moves on.
		if m.form != nil && m.form.enterFinishes() {
			nm, cmd := m.fastSubmitForm()
			return nm, cmd, true
		}
	case "tab":
		// Tab is the app's one completion key. On the completing fields it
		// may open a socket — the one place a form may, and only because
		// there was nothing left to accept. Everywhere else
		// this hands the key straight to the form, which is what happened
		// before the case existed.
		nm, cmd := m.completeFromCluster(msg)
		return nm, cmd, true
	case "up", "down":
		// The arrows browse the offer from an empty box (browse.go); on a
		// box somebody typed in they are the widget's, cycling its matches.
		nm, cmd := m.browseOffers(msg, msg.String() == "down")
		return nm, cmd, true
	}
	return m, nil, false
}

func (m Model) themeKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	// The choice of whose palette comes first, and answers to the keys a
	// picker does: it has no box to complete or browse.
	if m.themePick != nil {
		switch msg.String() {
		case "esc":
			if filterHoldsEsc(m.themePick.form) {
				m.themePick.form = clearFilter(m.themePick.form)
				return m, nil, true
			}
			nm, cmd := m.leaveThemeEditor()
			return nm, cmd, true
		case "ctrl+c":
			return m.quit()
		case "shift+enter", "alt+enter", "ctrl+s":
			nm, cmd := m.fastSubmitThemePick()
			return nm, cmd, true
		}
		return m, nil, false
	}
	switch msg.String() {
	case "esc":
		// Asks first when a colour was typed, as a capability form does: esc
		// threw ten boxes of edits away without a word.
		if m.themeForm != nil && m.themeForm.touched() {
			return m.openDialog(discardFormDialog()), nil, true
		}
		nm, cmd := m.leaveThemeEditor()
		return nm, cmd, true
	case "ctrl+c":
		if m.themeForm != nil && m.themeForm.touched() {
			return m.openDialog(discardFormDialog()), nil, true
		}
		return m.quit()
	case "shift+enter", "alt+enter", "ctrl+s":
		nm, cmd := m.fastSubmitThemeForm()
		return nm, cmd, true
	case "tab":
		// Same key, same rule as the capability form (tabOn): complete what
		// there is to complete, say what is on offer to a box too empty to
		// show a ghost, and otherwise move on.
		nm, cmd := m.tabInTheme(msg)
		return nm, cmd, true
	case "up", "down":
		nm, cmd := m.browseInTheme(msg, msg.String() == "down")
		return nm, cmd, true
	}
	return m, nil, false
}

func (m Model) resultKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	// The box a filter or a search is typed into has every key while it is open
	// (filter.go, textfind.go).
	if m.filter.open {
		if m.filter.find {
			return m.findKeys(msg)
		}
		return m.filterKeys(msg)
	}
	// The keys that fold, which no plugin can bind (resultfold.go): before the
	// record's, which space opens, since on a heading there is no row to open.
	if nm, ok := m.pageFoldKeys(msg.String()); ok {
		return nm, nil, true
	}
	// The record of the cursor's row first: with the keys, it has the arrows
	// the list would walk by (inspect.go).
	if nm, ok := m.inspectKeys(msg.String()); ok {
		return nm, nil, true
	}
	// The rows of any list are walked, whether or not its capability acts on
	// them. At the first row up, and at the last row down, are the pane's, which
	// scrolls a line as it did before a list without actions had a cursor: a
	// page with prose around a short list reads as it always has, and the
	// cursor stays on its row.
	if m.walked() {
		switch msg.String() {
		case "up", "k":
			if m.row <= 0 {
				return m.turn(-1), nil, true
			}
			m.goTo(m.row - 1)
			m.renderResult()
			return m, nil, true
		case "down", "j":
			last := m.lastWalkedRow(m.result.raw)
			if m.row >= last {
				return m.turn(1), nil, true
			}
			m.goTo(m.row + 1)
			m.renderResult()
			return m, nil, true
		}
	}
	// An actionable view: its actions one key away whether or not it has a
	// row — adding to an empty list must not require finding a non-empty one
	// first.
	if m.atTop() {
		cur, _ := m.cursorIn(m.result.raw)
		for _, a := range m.actionsHere() {
			if a.key == msg.String() {
				nm, cmd := m.runAction(a, cur)
				return nm, cmd, true
			}
		}
	}
	if nm, cmd, ok := m.recordKeys(msg.String()); ok {
		return nm, cmd, true
	}
	if m.atTop() {
		cur, _ := m.cursorIn(m.result.raw)
		if said, ok := m.keyElsewhere(msg.String()); ok {
			m.refuse(said)
			return m, nil, true
		}
		if nm, cmd, ok := m.answerKeys(msg.String(), cur); ok {
			return nm, cmd, true
		}
		if t, ok := m.toggleFor(msg.String()); ok {
			nm, cmd := m.toggleView(t)
			return nm, cmd, true
		}
	}
	if m.recordKeyed() {
		if nm, ok := m.turnRecord(msg); ok {
			return nm, nil, true
		}
	}
	// After the view's own keys, which win a letter the pager also has (d on a
	// list of notes).
	if step, ok := m.pageStep(msg); ok && m.walked() && !m.recordKeyed() {
		return m.turn(step), nil, true
	}
	switch msg.String() {
	case "home", "end":
		return m.toEnd(msg.String() == "end"), nil, true
	case "/":
		// A search that is on is the one to correct, on a page with a list as well.
		if _, ok := m.filterList(); ok && !m.finding() {
			return m.openFilter(), nil, true
		}
		if searchable(m.result.returned) {
			return m.openFind(), nil, true
		}
	case "n", "tab", "N", "shift+tab":
		// After the view's own actions, which may bind either letter (bindMatch).
		if m.finding() {
			by := 1
			if key := msg.String(); key == "N" || key == "shift+tab" {
				by = -1
			}
			return m.stepFound(by), nil, true
		}
	case "S":
		// Any table, not only a list with actions: a leaf result's rows are
		// read in an order as much as an actionable view's are.
		if m.sortable() {
			nm, cmd := m.startSortPick()
			return nm, cmd, true
		}
	case "C":
		if _, ok := m.columnsTable(); ok {
			nm, cmd := m.startColumnPick()
			return nm, cmd, true
		}
	case "W":
		if m.wrappable() {
			m.wrap = !m.wrap
			m.renderResult()
			return m, nil, true
		}
	case "+":
		if offered, wide := m.widens(); offered {
			return m.widened(!wide), nil, true
		}
	case "[", "<":
		if _, _, ok := m.turnable(); ok {
			nm, cmd := m.turned(-1)
			return nm, cmd, true
		}
	case "]", ">":
		if _, _, ok := m.turnable(); ok {
			nm, cmd := m.turned(1)
			return nm, cmd, true
		}
	case "M":
		if limit, ok := m.moreRows(); ok {
			return m, m.runRaised(limit), true
		}
	case "q":
		return m.quit()
	case "esc":
		if m.finding() {
			return m.endFind(), nil, true
		}
		if m.filtered() {
			return m.clearFilters(), nil, true
		}
		if leaf := !m.atTop() && len(m.trail) > 0; leaf || len(m.trail) > 1 {
			// A leaf result: back to the view it was opened from. A level of the
			// trail: up to the one above it. The page left is let go of first,
			// because the view it goes back to can be the same capability, and
			// would land as this page run again (heldState).
			if !leaf {
				m.trail = m.trail[:len(m.trail)-1]
			}
			m.result = resultMsg{}
			nm, cmd := m.reopenTop()
			return nm, cmd, true
		}
		m.trail = nil
		// One screen back is the form that sent this, open on what it sent;
		// esc on that form goes on to where the flow began.
		if m.formBehind && m.current.Run != nil && hasInputs(m.current) {
			m.formBehind = false
			nm, cmd := m.startForm(m.current, m.lastValues)
			return reached(nm, m.byName), cmd, true
		}
		nm, cmd := m.closeToOrigin()
		return nm, cmd, true
	case "r":
		if m.canRerun() {
			// Re-run with the same inputs; destructive confirmation
			// carries over from the original explicit approval.
			return m, m.runAgain(m.lastValues), true
		}
	case "e":
		// Edit inputs and run again: the boxes open on what this
		// result was produced with, and the view toggles the form has
		// no field for travel beside them.
		if m.editable(m.current) {
			refused := m.result.err
			nm, cmd := m.startForm(m.current, m.lastValues)
			nm = reached(nm, m.byName)
			// The result stays held under the form, and esc comes back to it.
			if opened, ok := nm.(Model); ok && opened.form != nil {
				opened.form.fromResult = true
				// And a refusal that names one of the boxes opens it there,
				// as the form that sent the call would have been (reopenOn):
				// a run of a tile, a quick run and `r` reach this page with
				// no form behind them.
				// The walk moves the cursor itself, so what is asked of the
				// event loop after it is the form's start and no move of
				// firstFocus's on top.
				if f, named := opened.current.ErrorInput(refused); named && opened.form.asks(f.Name) {
					opened.form.answerAgain(f.Name, refusalLine(refused), m.lastValues)
					cmd = opened.form.form.Init()
				}
				nm = opened
			}
			return nm, cmd, true
		}
	case "y":
		if text, ok := m.textShown(); ok {
			return m, tea.Batch(copyInBackground(text, copiedText), tea.SetClipboard(text)), true
		}
		if m.result.view != nil {
			// Redact, like every other path that turns a view into
			// bytes somebody can read. This one wrote the raw view,
			// so a field the screen was masking went to the system
			// clipboard in full — and a clipboard is read by more
			// things than a terminal is, and outlives the session.
			// copyInView does, before it narrows the copy to the
			// columns shown.
			inView, what := m.copyInView()
			// Without the file of a picture, which is megabytes of base64 in a
			// clipboard and, through a terminal's own (OSC 52), more than most take.
			if m.result.pictures != nil {
				inView, what = view.WithoutImageData(inView), cmp.Or(what, "the answer")+" without its pictures"
			}
			raw, err := view.MarshalIndent(view.Envelope{View: inView}, "", "  ")
			if err == nil {
				// Both ways at once. OSC 52 alone is silent when the
				// terminal does not take it — Terminal.app never does, and
				// iTerm2 and tmux only when told to — while saying "copied"
				// regardless, so the first paste found nothing. The system
				// clipboard is the one that cannot fail quietly, and OSC 52
				// is the only one that reaches the local machine over ssh, so
				// the value goes to both and the flash says which is certain.
				text := string(raw)
				return m, tea.Batch(copyInBackground(text, copiedJSONOf(what)), tea.SetClipboard(text)), true
			}
		}
	case "c":
		// Unlike "y", this is not available everywhere — only a
		// capability that declares Copy, with a result shaped the way
		// it declares, has a value to copy at all.
		if spec, ok := copySpecFor(m.current); ok {
			nm, cmd := m.copyOrPick(spec, m.current, m.result.raw, modeResult)
			return nm, cmd, true
		}
	case "ctrl+c":
		return m.quit()
	}
	// Nothing left over goes to the pager of the list, which a record with the
	// keys stands beside or over.
	if m.recordKeyed() {
		return m, nil, true
	}
	if step, ok := m.pageStep(msg); ok {
		return m.turn(step), nil, true
	}
	return m, nil, false
}

// quit ends the program, cancelling whatever run is in flight first.
// Quitting used to leave the run's context alive: the program ended, and a
// tunnelled run's kubectl — in its own process group, so that it outlives a
// parent that merely dies — was orphaned with nothing left to end the
// context that would have killed it. Best effort, since the process is
// leaving and the kill runs on a goroutine the exit races; it is still the
// only thing that makes the forward's teardown reachable from ctrl+c at
// all. One helper for every screen and every quit key, q as much as ctrl+c,
// rather than a line in runningKeys: a live view refreshes under the result
// screen and is still answering on the screen esc went to, and a dry run is
// in flight under a confirmation, so a run can be in flight on any of them.
func (m Model) quit() (tea.Model, tea.Cmd, bool) {
	if m.cancelRun != nil {
		m.cancelRun()
	}
	return m, tea.Quit, true
}

func (m Model) runningKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	switch msg.String() {
	case "ctrl+c":
		return m.quit()
	case "esc", "q":
		// Stopping a slow run has to be possible without leaving the app:
		// a traceroute is thirty hops of two seconds, and since an
		// asked-for run carries no deadline (startRun) this is the only
		// thing that ends one short of quitting.
		if m.cancelRun != nil {
			m.cancelRun()
			m.cancelRun = nil
		}
		m.runSeq++ // whatever arrives now belongs to nobody
		m.submitted = nil
		m.refreshPending, m.subjectGone = false, false
		m.said = ""
		m.previewing = false
		m.flash = "cancelled"
		if len(m.trail) > 0 {
			nm, cmd := m.reopenTop()
			return nm, cmd, true
		}
		nm, cmd := m.closeToOrigin()
		return nm, cmd, true
	}
	return m, nil, true
}

// wheel scrolls whatever is under it. People try it before they look for a
// key, and a pane that ignores it reads as stuck. Every mode that sets
// MouseMode in View needs a case here, or it has claimed the events
// precisely so it can throw them away.
func (m Model) wheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if m.dialog != nil {
		return m, nil
	}
	switch m.mode {
	case modeDashboard:
		if msg.Button == tea.MouseWheelUp || msg.Button == tea.MouseWheelDown {
			m.scrollNotch(msg.Button == tea.MouseWheelDown)
		}
		return m, nil
	case modeForm, modeTheme:
		if l := m.boxesOnScreen(); l != nil {
			switch msg.Button {
			case tea.MouseWheelUp:
				l.scroll(-wheelStep)
			case tea.MouseWheelDown:
				l.scroll(wheelStep)
			}
		}
		return m, nil
	case modeResult, modeConfirm:
		if nm, ok := m.wheelRecord(msg); ok {
			return nm, nil
		}
		step := 0
		switch msg.Button {
		case tea.MouseWheelUp:
			step = -wheelStep
		case tea.MouseWheelDown:
			step = wheelStep
		}
		if m.mode == modeResult && step != 0 {
			return m.turn(step), nil
		}
		switch msg.Button {
		case tea.MouseWheelUp:
			m.viewport.ScrollUp(wheelStep)
		case tea.MouseWheelDown:
			m.viewport.ScrollDown(wheelStep)
		}
		return m, nil
	case modeBrowse:
		// The catalogue was the one pane that turned mouse reporting on
		// and then had no case here, which is the worst of both: the
		// terminal hands the wheel to us because we asked for it, we drop
		// it, and the terminal will not scroll its own scrollback either
		// because we took the events. Eighty-five rows, four pages, and a
		// wheel that does nothing at all.
		catalogue := m.changedList()
		for range wheelStep {
			switch msg.Button {
			case tea.MouseWheelUp:
				catalogue.CursorUp()
			case tea.MouseWheelDown:
				catalogue.CursorDown()
			}
		}
		m.settleCursor(msg.Button == tea.MouseWheelDown)
		return m, nil
	case modePlugins:
		switch msg.Button {
		case tea.MouseWheelUp:
			m.pluginSel = max(m.pluginSel-1, 0)
		case tea.MouseWheelDown:
			m.pluginSel = min(m.pluginSel+1, max(len(m.plugins)-1, 0))
		}
		m.clampPluginScroll(m.pluginBodyHeight())
		return m, nil
	case modeProfiles:
		switch msg.Button {
		case tea.MouseWheelUp:
			m.profileSel = max(m.profileSel-1, 0)
		case tea.MouseWheelDown:
			m.profileSel = min(m.profileSel+1, max(len(m.profiles)-1, 0))
		}
		m.clampProfileScroll(m.profileBodyHeight(modeProfiles))
		return m, nil
	case modeProfilePlugins:
		row, _ := m.openProfile()
		switch msg.Button {
		case tea.MouseWheelUp:
			m.connSel = max(m.connSel-1, 0)
		case tea.MouseWheelDown:
			m.connSel = min(m.connSel+1, max(len(row.conns)-1, 0))
		}
		m.clampConnScroll(m.profileBodyHeight(modeProfilePlugins))
		return m, nil
	}
	return m, nil
}

// updateSearch handles keys while the live search bar is focused: printable
// input builds the query, matches update on every keystroke, enter opens the
// selected match.
func (m Model) updateSearch(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		nm, cmd, _ := m.quit()
		return nm, cmd
	case "esc":
		m.searchEditing = false
		m.query = ""
		m.searchSel = 0
		return m, nil
	case "enter":
		results := m.searchResults()
		if len(results) == 0 {
			return m, nil
		}
		c := results[min(m.searchSel, len(results)-1)]
		m.searchEditing = false
		// Cleared on launch, so the next `/` starts empty. It used to stay:
		// open net.dns from the bar, come back, press `/` and type note.add,
		// and the bar read `net.dnsnote.add` — the old query was still there
		// with the cursor at its end, and nothing on screen said so until
		// "no matches". A launcher's query is spent by launching; the result
		// screen already names what was picked. It is kept apart for esc,
		// which walks back to the box open on it, where it is on screen.
		// A call typed as the hints write one opens its form with what it
		// stated, for the person to read and send: nothing runs from the bar
		// that would not have run before, it only arrives filled in.
		_, given := searchCall(m.query)
		stated, refused := givenValues(c, given)
		if refused != "" {
			m.searchEditing = true
			m.refuse(refused)
			return m, nil
		}
		m.backQuery, m.backSel = m.query, m.searchSel
		m.query, m.searchSel = "", 0
		m.origin = modeDashboard
		m.trail = nil
		if len(given) == 0 {
			stated = nil
		}
		return m.openByName(c, stated)
	case "+":
		// The match onto the dashboard rather than opened: the one key a
		// query never needs, since no capability ID carries it.
		results := m.searchResults()
		if len(results) == 0 {
			return m, nil
		}
		c := results[min(m.searchSel, len(results)-1)]
		m.searchEditing = false
		m.query, m.searchSel = "", 0
		return m.offerAdd(c, modeDashboard)
	case "up", "ctrl+p":
		m.searchSel = max(m.searchSel-1, 0)
		return m, nil
	case "down", "ctrl+n", "tab":
		// Past the third match the window scrolls rather than stopping: the
		// bar shows three lines, not three results.
		if n := len(m.searchResults()); n > 0 {
			m.searchSel = min(m.searchSel+1, n-1)
		}
		return m, nil
	case "pgup":
		m.searchSel = max(m.searchSel-m.searchRows(), 0)
		return m, nil
	case "pgdown":
		if n := len(m.searchResults()); n > 0 {
			m.searchSel = min(m.searchSel+m.searchRows(), n-1)
		}
		return m, nil
	case "backspace":
		if m.query == "" {
			m.searchEditing = false
			return m, nil
		}
		r := []rune(m.query)
		m.query = string(r[:len(r)-1])
		m.searchSel = 0
		return m, nil
	case "alt+backspace", "ctrl+w":
		// Option+Delete on macOS arrives as alt+backspace, and ctrl+w is the
		// same stroke at every readline prompt. A query box that ignores both
		// makes somebody erase a mistyped capability name one letter at a
		// time. Deleting stops at the dots IDs are built from, not only at
		// spaces, so one press on "kube.metrics.pre" leaves "kube.metrics."
		// rather than nothing — the way word-delete walks any path-shaped
		// value.
		if m.query == "" {
			m.searchEditing = false
			return m, nil
		}
		m.query = trimLastWord(m.query)
		m.searchSel = 0
		return m, nil
	case "ctrl+u":
		m.query = ""
		m.searchSel = 0
		return m, nil
	default:
		if msg.Text != "" {
			m.query += msg.Text
			m.searchSel = 0
		}
		return m, nil
	}
}

// trimLastWord removes the query's trailing word and the separators that led
// to it, treating the dot and dash of a capability ID as separators alongside
// the space a summary match may carry.
func trimLastWord(s string) string {
	sep := func(r rune) bool { return r == ' ' || r == '.' || r == '-' }
	r := []rune(s)
	i := len(r)
	for i > 0 && sep(r[i-1]) {
		i--
	}
	for i > 0 && !sep(r[i-1]) {
		i--
	}
	return string(r[:i])
}
