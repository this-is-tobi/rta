package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/agentlog"
)

// clears is a record that clears the screen of a terminal that reads a byte at a time: the
// second byte of the character opens a control sequence there.
const clears = "x\u00dbH\u00db2J"

// asASCII reports what is wrong with a screen on a terminal that reads no UTF-8: a character
// outside ASCII, or a row that is wider than the window for being written otherwise.
func asASCII(t *testing.T, name string, m Model) string {
	t.Helper()
	drawn := m.View().Content
	plain := ansi.Strip(drawn)
	if strings.ContainsFunc(drawn, func(r rune) bool { return r > 0x7f }) {
		t.Errorf("%s holds a character outside ASCII:\n%s", name, plain)
	}
	for i, row := range strings.Split(plain, "\n") {
		if len(row) > m.width {
			t.Errorf("%s: row %d is %d cells of %d:\n%s", name, i+1, len(row), m.width, plain)
		}
	}
	return plain
}

func TestTheScreensAreASCIIWhereTheTerminalReadsNoUTF8(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	if err := agentlog.Append(agentlog.Entry{At: time.Now(), Agent: "claude", Cap: "kv.get", Records: []string{clears},
		Outcome: agentlog.Refused, Auth: agentlog.Blocked, Code: "core.grant.required"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LC_ALL", "C")
	log := screenOf(t, "agent.log", nil)
	window, _ := log.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	page, _ := screenOf(t, "agent.log", map[string]any{"seq": 1}).Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	opened := page.(Model)
	for name, m := range map[string]Model{"the list of calls": window.(Model), "a call": opened} {
		if plain := asASCII(t, name, m); !strings.Contains(plain, `x\u00dbH\u00db2J`) {
			t.Errorf("%s does not say what the record holds:\n%s", name, plain)
		}
	}
	asASCII(t, "the keys", press(t, opened, "?"))
	asASCII(t, "the dashboard", dashboardModel(t))
}
