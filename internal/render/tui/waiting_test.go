package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/consent"
)

func oneCall() []waitingCall {
	return []waitingCall{{agent: "claude", call: "note.rm 2", would: "would remove note 2: third note"}}
}

// learn is the model told what the queue held at its last look.
func learn(t *testing.T, m Model, calls []waitingCall) Model {
	t.Helper()
	next, _ := m.Update(waitingMsg{calls: calls})
	return next.(Model)
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(plain(s), "\n")
	return line
}

// The reported miss: with a call parked the dashboard said so in a tile the
// sixth of a hundred and thirty rows down, and any other view said nothing.
//
// The dashboard is the one screen without it: its strip has the call (strip_test.go).
// The list of its keys is a screen over it, and has the line.
func TestAParkedCallPutsOneLineAboveEveryScreenAndTakesItsRow(t *testing.T) {
	var done []int
	over := func(key string) func(*testing.T) Model {
		return func(t *testing.T) Model {
			m, _ := realModel(t, 80, 24)
			m.selected = 1
			return press(t, m, key)
		}
	}
	screens := map[string]func(*testing.T) Model{
		"result":                func(t *testing.T) Model { return listResult(t, listRegistry(t, &done)) },
		"plugins":               over("p"),
		"the dashboard's keys":  over("?"),
		"the catalogue":         over("b"),
		"the theme's own boxes": over("t"),
	}
	for name, build := range screens {
		t.Run(name, func(t *testing.T) {
			m := build(t)
			rows := m.height
			if got := lipgloss.Height(m.View().Content); got > rows {
				t.Fatalf("a quiet screen is %d rows in a %d-row terminal", got, rows)
			}
			m = learn(t, m, oneCall())
			if m.banner != 1 || m.height != rows-1 {
				t.Fatalf("banner %d height %d, want one row taken from %d", m.banner, m.height, rows)
			}
			content := m.View().Content
			if line := firstLine(content); !strings.Contains(line, "1 call waiting") {
				t.Errorf("the first line is %q, not the waiting call", line)
			}
			if got := lipgloss.Height(content); got > rows {
				t.Errorf("with the line the screen is %d rows in a %d-row terminal", got, rows)
			}
			m = learn(t, m, nil)
			if m.banner != 0 || m.height != rows {
				t.Errorf("the line is gone and the row did not come back: banner %d height %d", m.banner, m.height)
			}
		})
	}
}

func TestTheLineNamesTheCallWhenThereIsOneAndCountsWhenThereAreMore(t *testing.T) {
	m, _ := realModel(t, 120, 30)
	m = press(t, m, "p")
	one := firstLine(learn(t, m, oneCall()).View().Content)
	for _, want := range []string{"1 call waiting", "w to answer", "claude asks note.rm 2", "would remove note 2: third note"} {
		if !strings.Contains(one, want) {
			t.Errorf("the line for one call lacks %q: %s", want, one)
		}
	}
	two := firstLine(learn(t, m, append(oneCall(), oneCall()...)).View().Content)
	if !strings.Contains(two, "2 calls waiting") || strings.Contains(two, "note.rm") {
		t.Errorf("the line for two calls should count them and name neither: %s", two)
	}
}

// The words of the line are the same wherever they are said: how many calls wait,
// the key that answers them or how to get to a screen where it does, and the call
// when it is the only one.
func TestTheLineSaysTheKeyAsTheScreenAnswersIt(t *testing.T) {
	quiet, _ := realModel(t, 120, 30)
	call := " · claude asks note.rm 2 — would remove note 2: third note"
	for name, tc := range map[string]struct {
		m    Model
		want string
	}{
		"letters are commands":   {learn(t, press(t, quiet, "p"), oneCall()), "● 1 call waiting — w to answer" + call},
		"several calls":          {learn(t, press(t, quiet, "p"), append(oneCall(), oneCall()...)), "● 2 calls waiting — w to answer"},
		"letters are text":       {learn(t, press(t, quiet, "t"), oneCall()), "● 1 call waiting — esc, then w" + call},
		"under the command list": {press(t, learn(t, press(t, quiet, "p"), oneCall()), "ctrl+k"), "● 1 call waiting — esc, then w" + call},
		"a call is running": {learn(t, func() Model { m := quiet; m.mode = modeRunning; return m }(), oneCall()),
			"● 1 call waiting — esc to stop it, then w" + call},
		"the queue itself": {learn(t, screenOf(t, queueCapability, nil), oneCall()), "● 1 call waiting" + call},
	} {
		if got := plain(tc.m.bannerLine()); got != tc.want {
			t.Errorf("%s: the line is\n\t%s\nwant\n\t%s", name, got, tc.want)
		}
	}
}

func TestTheLineIsOneRowWhateverTheCallSays(t *testing.T) {
	m, _ := realModel(t, 60, 24)
	long := waitingCall{agent: "claude", call: "kv.set " + strings.Repeat("x", 200), would: strings.Repeat("y", 300)}
	for name, screen := range map[string]Model{"the dashboard": m, "a pane": press(t, m, "p")} {
		screen = learn(t, screen, []waitingCall{long})
		lines := strings.Split(plain(screen.View().Content), "\n")
		if line := lines[1-screen.banner]; !strings.Contains(line, "claude asks kv.set") || lipgloss.Width(line) > 60 {
			t.Errorf("%s: the call is said as %q, %d cells wide in a 60-cell terminal", name, line, lipgloss.Width(line))
		}
	}
}

func TestATerminalTooShortToSpareARowGetsNoLine(t *testing.T) {
	m, _ := realModel(t, 80, 10)
	m = learn(t, m, oneCall())
	if m.banner != 0 || m.height != 10 {
		t.Errorf("banner %d height %d, want the screen left whole", m.banner, m.height)
	}
}

// A model that was sized by hand, as many are, keeps the size it was given.
func TestTheLineTakesItsRowFromTheHeightItWasGiven(t *testing.T) {
	m := dashboardModel(t)
	m.width, m.height, m.mode = 100, 40, modePlugins
	m = learn(t, m, oneCall())
	if m.height != 39 {
		t.Errorf("height %d, want 39", m.height)
	}
	if m = learn(t, m, nil); m.height != 40 {
		t.Errorf("height %d after the call left, want 40", m.height)
	}
}

// What a click lands on is what is drawn there, with a call waiting as without.
func TestAClickLandsOnTheTileUnderItWhileACallWaits(t *testing.T) {
	m, _ := realModel(t, 120, 40)
	y := -1
	for row := range m.height {
		if m.tileAt(5, row) == 1 {
			y = row
			break
		}
	}
	if y < 0 {
		t.Fatal("no cell on screen maps to the first tile")
	}
	m = learn(t, m, oneCall())
	next, _ := m.Update(tea.MouseClickMsg{X: 5, Y: y + m.banner, Button: tea.MouseLeft})
	if got := next.(Model).selected; got != 1 {
		t.Errorf("a click on the first tile's cell selected %d", got)
	}
}

// A call that names no record reaches the queue with the empty one, and the
// row said `pg.query ""` for it: the screen a person answers by read as if the
// record had been lost.
func TestAWaitingCallThatNamesNoRecordIsSaidWithoutOne(t *testing.T) {
	for scopes, want := range map[string]string{"": "pg.query", "db-password": "pg.query db-password"} {
		if got := callOf(consent.Request{Cap: "pg.query", Scopes: []string{scopes}}).call; got != want {
			t.Errorf("a call naming %q reads %q, want %q", scopes, got, want)
		}
	}
}

// A server started with no name asks for nobody, and the line drew its empty name as a pair of
// quotes that asked.
func TestACallToAServerWithNoNameNamesNobody(t *testing.T) {
	w := callOf(consent.Request{Cap: "note.rm", Scopes: []string{"2"}})
	for got, want := range map[string]string{
		w.describe():     "note.rm 2",
		w.approveLine():  "approve note.rm 2 once",
		w.approvedLine(): "approved note.rm 2 once",
		w.deniedLine():   "denied note.rm 2",
	} {
		if got != want {
			t.Errorf("the screen says %q, want %q", got, want)
		}
	}
}
