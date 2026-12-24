package tui

import tea "charm.land/bubbletea/v2"

// onTile is m as if the page of t were open, for a key of the tile that reads no row: what
// the tile was asked goes along as what a page was, the profile it is pinned to with it.
func (m Model) onTile(t tile) Model {
	m.origin = modeDashboard
	m.trail = nil
	m.backQuery, m.formBehind = "", false
	m.current = t.cap
	m.lastValues, m.lastYes = t.runValues(), false
	m.toFirstRow()
	return m
}

// runsOnATile is a key of the selected tile that reads no row, as on the tile's page: what
// it runs or opens, or its question, which is asked over the tiles it was pressed on.
func (m Model) runsOnATile(a capAction) (tea.Model, tea.Cmd) {
	t := m.tiles[m.selected]
	next, cmd := m.onTile(t).runSeeded(a, map[string]any{})
	if asked, ok := next.(Model); ok && asked.armed != nil {
		m.armed = asked.armed
		m.armed.line.tile = &t
		return m, cmd
	}
	return next, cmd
}
