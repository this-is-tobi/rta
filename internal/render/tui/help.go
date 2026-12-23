package tui

import (
	"slices"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/theme"
)

// The key overlay: `?` on any screen where a bare key is a command lists
// every key that screen answers.
//
// The footer is honest but small. It shows five of the keys a screen answers
// at most (barItems), and it never has room for aliases — `q` also answers to
// ctrl+c on every screen, `esc` to the letter that opened a pane, the arrows to
// hjkl. A k9s or lazygit hand reaches for `?` before reading a footer at all.
// What it finds here is generated from the same footerItems the bar is picked
// from, so the overlay cannot disagree with the bar, and a key added to a screen
// is listed here without anybody remembering to.
//
// It lists them in groups (Act, Navigate, Open, Arrange), the order of which is
// a decision and not a sort: the act keys differ from screen to screen and are
// what somebody opens the overlay to find, so they come first. Each key declares
// its group where it is declared (keys.go), and a plugin's actions and toggles
// are sorted by what they are.

// helpOffered says whether `?` opens the overlay on this screen right now:
// where a bare key is a command, and not while a field holds the keyboard —
// a form types `?` into a box, and so do the dashboard's search bar, the
// catalogue's filter and a result's while they are being edited. The footer and
// keyPress both ask this, which is what keeps a screen from advertising `?` and
// swallowing it, or answering it unannounced.
func (m Model) helpOffered(screen mode) bool {
	switch screen {
	case modeForm, modeTheme, modePick:
		return false
	case modeDashboard:
		return !m.searchEditing
	case modeBrowse:
		return m.list.FilterState() != list.Filtering
	case modeResult:
		return !m.filter.open
	}
	return true
}

// helpKeys is the overlay's own vocabulary: the key that opened it and esc
// close it, ctrl+c still quits, the keys of a pager scroll a list taller than
// the terminal, and nothing else does anything — a key pressed while reading
// what keys do should not act on the screen underneath.
func (m Model) helpKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	switch msg.String() {
	case "ctrl+c":
		return m.quit()
	case "esc", "?":
		m.help = false
	case "ctrl+k":
		// From the list of what the keys are to the list that runs them, over
		// the screen the overlay was describing. Nothing else this overlay hides
		// is a key the screen under it would take.
		m.help = false
		if m.commandsOffered(m.mode) {
			return m.openCommands(""), nil, true
		}
	case "up", "k":
		m.scrollHelp(-1)
	case "down", "j":
		m.scrollHelp(1)
	case "pgup":
		_, visible := m.helpList()
		m.scrollHelp(-visible)
	case "pgdown":
		_, visible := m.helpList()
		m.scrollHelp(visible)
	case "home":
		m.helpScroll = 0
	case "end":
		lines, _ := m.helpList()
		m.scrollHelp(len(lines))
	}
	return m, nil, true
}

// scrollHelp moves the overlay's window by that many lines, and never past
// either end of the list: a counter left beyond the last line would take as
// many presses to come back from as it had overshot.
func (m *Model) scrollHelp(by int) {
	lines, visible := m.helpList()
	m.helpScroll = min(max(m.helpScroll+by, 0), max(len(lines)-visible, 0))
}

// screenName is how the overlay names the screen under it, in the words
// the docs use.
func screenName(screen mode) string {
	switch screen {
	case modeDashboard:
		return "dashboard"
	case modeBrowse:
		return "catalogue"
	case modeForm:
		return "form"
	case modeRunning:
		return "running screen"
	case modeResult:
		return "result"
	case modePlugins:
		return "plugin inventory"
	case modeProfiles:
		return "profiles"
	case modeProfilePlugins:
		return "profile plugins"
	case modeTheme:
		return "theme editor"
	case modePick:
		return "picker"
	case modeConfirm:
		return "confirmation"
	}
	return "screen"
}

// glyphOfKey is the symbol a display may spell a key with in place of its name.
var glyphOfKey = map[string]string{"up": "↑", "down": "↓", "left": "←", "right": "→", "shift+tab": "⇧tab"}

// hiddenKeys are the keys an entry answers to beyond what its display says:
// the aliases the bar has no room for.
func hiddenKeys(it hintItem) []string {
	// Whole names, not substrings: the display "pgup/pgdn" holds the letters u and
	// d, and the page keys u and d went unlisted for it.
	shown := strings.FieldsFunc(it.display, func(r rune) bool { return r == '/' || unicode.IsSpace(r) })
	var out []string
	for _, k := range it.keys {
		// A key that is only whitespace is the space bar under the name a
		// terminal reports it by, and its own entry is "space": listed bare it
		// drew as a gap, "also   x".
		if strings.TrimSpace(k) == "" {
			continue
		}
		// An arrow the display draws is not an alias of itself: "↑↓←→ select also
		// up down left right" named each arrow twice, once as a glyph and once as
		// the word the terminal reports it by.
		if glyph, ok := glyphOfKey[k]; ok && strings.Contains(it.display, glyph) {
			continue
		}
		if k != it.display && !slices.Contains(shown, k) {
			out = append(out, k)
		}
	}
	return out
}

// wrapWords breaks a run of key names into lines of at most width cells,
// never splitting a name: a half-shown key is the one thing this screen
// exists to avoid.
func wrapWords(s string, width int) []string {
	var lines []string
	line := ""
	for _, w := range strings.Fields(s) {
		switch {
		case line == "":
			line = w
		case lipgloss.Width(line)+1+lipgloss.Width(w) <= width:
			line += " " + w
		default:
			lines = append(lines, line)
			line = w
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

// helpGutter is the space between the two columns of the overlay.
const helpGutter = 3

// helpEntries are the lines each key the screen answers takes, in the bar's
// order: its row, with the aliases beside it in the muted colour or, when avail
// has no room for that, on lines of their own beneath it. An entry is never
// split, so a key's aliases stay with it wherever the layout breaks the list.
func helpEntries(items []hintItem, keyW, avail int) [][]string {
	entries := make([][]string, 0, len(items))
	for _, it := range items {
		row := theme.Key.Render(it.display) + strings.Repeat(" ", keyW-lipgloss.Width(it.display)+2) + it.label
		entry := []string{row}
		if also := hiddenKeys(it); len(also) > 0 {
			suffix := "also " + strings.Join(also, " ")
			if lipgloss.Width(row)+2+lipgloss.Width(suffix) <= avail {
				entry[0] += "  " + theme.Subtle.Render(suffix)
			} else {
				indent := strings.Repeat(" ", keyW+2)
				for _, chunk := range wrapWords(suffix, avail-len(indent)) {
					entry = append(entry, indent+theme.Subtle.Render(chunk))
				}
			}
		}
		entries = append(entries, entry)
	}
	return entries
}

// helpLines is the entries one after the other.
func helpLines(entries [][]string) []string {
	var lines []string
	for _, e := range entries {
		lines = append(lines, e...)
	}
	return lines
}

// helpBlocks sorts the entries into the overlay's groups, in their order: one
// block of lines for each group that has any, led by its name. A block is what
// the columns are split between and never inside, so a header cannot be left at
// the foot of one column with its first key at the head of the next.
//
// An entry that has no group is not dropped, since a list of some of the keys is
// what this screen exists to avoid: it follows the others, under no name. The
// group test is what keeps that from happening.
func helpBlocks(items []hintItem, keyW, avail int) [][]string {
	var blocks [][]string
	for _, g := range append(slices.Clone(groups), groupNone) {
		var members []hintItem
		for _, it := range items {
			if it.group == g || (g == groupNone && !slices.Contains(groups, it.group)) {
				members = append(members, it)
			}
		}
		if len(members) == 0 {
			continue
		}
		block := helpLines(helpEntries(members, keyW, avail))
		if g != groupNone {
			block = append([]string{theme.PanelTitle.Render(g.String())}, block...)
		}
		blocks = append(blocks, block)
	}
	return blocks
}

// stackBlocks is the blocks one under the other, a blank line between.
func stackBlocks(blocks [][]string) []string {
	var lines []string
	for i, b := range blocks {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, b...)
	}
	return lines
}

// helpColumns lays the groups out in two columns, for a terminal with fewer rows
// than the list has lines.
//
// The split is the one that leaves the shorter tall column, among those that
// fit the terminal's width, and falls to the narrower of two equally tall ones.
// It falls between groups. Aliases wrap inside their column, since half the
// width is what each has. It reports false when no split fits the width.
//
// The columns need not fit the height: a list that still does not is scrolled
// (helpView), and two columns scroll over fewer lines than one.
func (m Model) helpColumns(items []hintItem, keyW int) ([]string, bool) {
	if m.width <= 0 {
		return nil, false
	}
	blocks := helpBlocks(items, keyW, (m.width-4-helpGutter)/2)
	widest := func(lines []string) int {
		w := 0
		for _, l := range lines {
			w = max(w, lipgloss.Width(l))
		}
		return w
	}
	best, bestRows, bestWidth := 0, 0, 0
	for k := 1; k < len(blocks); k++ {
		left, right := stackBlocks(blocks[:k]), stackBlocks(blocks[k:])
		rows, width := max(len(left), len(right)), widest(left)+helpGutter+widest(right)
		if width+4 > m.width {
			continue
		}
		if best == 0 || rows < bestRows || (rows == bestRows && width < bestWidth) {
			best, bestRows, bestWidth = k, rows, width
		}
	}
	if best == 0 {
		return nil, false
	}
	left, right := stackBlocks(blocks[:best]), stackBlocks(blocks[best:])
	leftW := widest(left)
	lines := make([]string, bestRows)
	for i := range lines {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		lines[i] = l + strings.Repeat(" ", leftW-lipgloss.Width(l)+helpGutter) + r
	}
	return lines, true
}

// helpList is the whole list as the terminal lays it out, a line to each row of
// the box, and how many rows of it the box has room for.
//
// It is read from a copy of the model with the overlay shut. answersWaiting says
// no while the help flag is set, since a key pressed over the overlay is the
// overlay's, so a list built from the model as it stands while open would never
// hold `w answer`, in the very moments the line above the screen points at it.
//
// One column where the list fits the rows there are; two, split between groups,
// where that is shorter and the width allows. A list taller than the terminal
// even so is the window's to scroll: this returns all of it, and visible says
// how much of it shows at once.
//
// The catalogue's ends with what the words of its permission column mean, across
// the whole width under the columns: they are sentences, and half of an
// eighty-column terminal would take each to a second line.
func (m Model) helpList() (lines []string, visible int) {
	closed := m
	closed.help = false
	items := closed.footerItems(m.mode)
	keyW := 0
	for _, it := range items {
		keyW = max(keyW, lipgloss.Width(it.display))
	}
	avail := m.width - 4 // panel's own chrome: "│ " and " │"
	if m.width <= 0 {
		avail = 200
	}
	var legend []string
	if m.mode == modeBrowse {
		legend = append([]string{""}, m.permissionLegend(avail)...)
	}
	keys := stackBlocks(helpBlocks(items, keyW, avail))
	if m.height <= 0 {
		lines = append(keys, legend...)
		return lines, len(lines)
	}
	visible = max(m.height-2, 1)
	if len(keys)+len(legend) > visible {
		if columns, ok := m.helpColumns(items, keyW); ok && len(columns) < len(keys) {
			keys = columns
		}
	}
	return append(keys, legend...), visible
}

// helpView draws the overlay in the panel grammar of every other pane: the keys
// the screen answers in their groups, one line per key, its aliases beside it in
// the muted colour or, when the terminal is too narrow for that, on their own
// line beneath — a label the bar could not show must not be truncated here too.
//
// A terminal shorter than the list scrolls it: the keys that move a pager move
// the window (helpKeys), and the bottom border says how far down it is, as a
// result does. The list used to be cut at the last row instead, and the part
// cut was the end of it, where esc, q and ? are — the keys that say how to
// leave. That is why how to close the overlay is in the top border, which
// scrolling does not touch, and not on a line of the body.
func (m Model) helpView() string {
	lines, visible := m.helpList()
	foot := ""
	// The box is as wide as the whole list, not as the part of it on show, so it
	// does not change width as it scrolls.
	wide := strings.Join(lines, "\n")
	if m.height > 0 && len(lines) > visible {
		top := min(max(m.helpScroll, 0), len(lines)-visible)
		foot = scrollPercent(top == 0, top == len(lines)-visible, float64(top)/float64(len(lines)-visible))
		lines = lines[top : top+visible]
	}
	body := strings.Join(lines, "\n")
	on := screenName(m.mode)
	if m.mode == modeResult && m.recordKeyed() {
		on = "record"
	}
	name := "keys on the " + on
	if m.mode == modePick && m.pick != nil {
		name = "keys on the " + m.pick.kind.noun()
	}
	head := panelHead{Title: name, Right: "esc or ? closes", Foot: foot}
	width := max(lipgloss.Width(wide)+4, lipgloss.Width(head.Title)+lipgloss.Width(head.Right)+9)
	if m.width > 0 && width > m.width {
		// Too narrow for the screen's name and the way out together: the way
		// out gets shorter, and then the name goes, before the way out does.
		head.Right = "esc closes"
		width = max(lipgloss.Width(wide)+4, lipgloss.Width(head.Title)+lipgloss.Width(head.Right)+9)
		if width > m.width {
			head = panelHead{Title: "keys · esc closes", Foot: foot}
		}
		width = min(width, m.width)
	}
	height := 0 // natural, unless the terminal has less
	if m.height > 0 && len(lines)+2 > m.height {
		height = m.height
	}
	box := panel(head, body, width, height, true)
	if m.width > 0 && m.height > 0 {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
	}
	return box
}
