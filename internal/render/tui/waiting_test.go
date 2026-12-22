package tui

import (
	"strings"
	"testing"
	"time"
	"unicode"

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

// A hosted server answers several credentials under one name, and two of them can answer one
// credential, so the line, the question and the receipts name both. The line above a screen
// leaves room for the call, and cuts a long credential in its middle: the end of a subject an
// identity provider gives is what tells it from the next one, and so is the hash rta ends the
// longest ones in. The question and the receipts say who was answered, and cut nothing.
func TestTheLineAndTheReceiptsNameWhoAsked(t *testing.T) {
	const account, repository = "system:serviceaccount:team-a:deployer", "repo:acme/orbit-api:ref:refs/heads/a-long-branch-of~0123456789"
	for _, c := range []struct{ agent, credential, asks, whose string }{
		{"claude", "", "claude asks note.rm 2", "claude's note.rm 2"},
		{"gateway", "ci-bot", "gateway (ci-bot) asks note.rm 2", "gateway (ci-bot)'s note.rm 2"},
		{"gateway", "claude", "gateway (claude) asks note.rm 2", "gateway (claude)'s note.rm 2"},
		{"", "ci-bot", "ci-bot asks note.rm 2", "ci-bot's note.rm 2"},
		{"", "", "note.rm 2", "note.rm 2"},
		{"gateway", account, "gateway (system:s…team-a:deployer) asks note.rm 2", "gateway (" + account + ")'s note.rm 2"},
		{"gateway", repository, "gateway (repo:acm…h-of~0123456789) asks note.rm 2", "gateway (" + repository + ")'s note.rm 2"},
	} {
		w := callOf(consent.Request{Agent: c.agent, Credential: c.credential, Cap: "note.rm", Scopes: []string{"2"}})
		for got, want := range map[string]string{
			w.describe(): c.asks, w.deniedLine(): "denied " + c.whose,
			w.approvedLine(): "approved " + c.whose + " once", w.approveLine(): "approve " + c.whose + " once",
		} {
			if got != want {
				t.Errorf("it says %q, want %q", got, want)
			}
		}
	}
}

// parkFrom parks the removal of a note, sent to the server agent with credential.
func parkFrom(t *testing.T, agent, credential string) string {
	t.Helper()
	parked, err := consent.Ask(consent.Call{
		Cap: "note.rm", Safety: "destructive", Scopes: []string{"3"}, Agent: agent, Credential: credential,
		Preview: "would remove note 3: postgres 17 upgrade runbook", Why: "no grant",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(parked.Close)
	return parked.Request.ID
}

// The queue is where one of several calls is picked. Two servers that answer a credential of
// one name are told apart by the agent, and two service accounts, or two servers of one
// platform, by the middle of theirs, so neither is given up to a pane too narrow for the
// whole table, nor cut to it.
func TestTheQueueOnTheScreenTellsTheCallsApart(t *testing.T) {
	const alpha, bravo = "system:serviceaccount:team-alpha:orbit-api-deployer", "system:serviceaccount:team-bravo:orbit-api-deployer"
	for _, c := range []struct {
		calls [][2]string
		apart []string
	}{
		{[][2]string{{"prod", "alice"}, {"staging", "alice"}}, []string{"prod", "staging"}},
		{[][2]string{{"gateway", "alice"}, {"claude", ""}, {"cursor", ""}}, []string{"gateway", "claude", "cursor"}},
		{[][2]string{{"gateway", alpha}, {"gateway", bravo}}, []string{"team-alpha", "team-bravo"}},
		{[][2]string{{"rta-mcp-prod-gateway", "alice"}, {"rta-mcp-stag-gateway", "alice"}}, []string{"mcp-prod", "mcp-stag"}},
	} {
		t.Setenv("RTA_DATA_DIR", t.TempDir())
		for _, call := range c.calls {
			parkFrom(t, call[0], call[1])
		}
		queue := screenOf(t, "agent.pending", nil)
		for _, width := range []int{80, 100, 120} {
			sized, _ := queue.Update(tea.WindowSizeMsg{Width: width, Height: 24})
			screen := plain(sized.(Model).View().Content)
			for _, name := range c.apart {
				if !strings.Contains(screen, name) {
					t.Errorf("at %d columns nothing on the queue says %s:\n%s", width, name, screen)
				}
			}
		}
	}
}

// longestSubject is as long as the bridge lets a credential be, in one word.
const longestSubject = "system:serviceaccount:team-alpha:orbit-api-deployer-of-the-cluster"

// What enter approves is on the screen when it is pressed, whoever asked and however narrow
// the terminal is: a subject cut to a row read the same for two of them. What the call would
// do is the part that gives way, and how to leave stays.
func TestTheQuestionNeverCutsWhoAsked(t *testing.T) {
	for _, width := range []int{120, 100, 80, 60, 44, 30} {
		t.Setenv("RTA_DATA_DIR", t.TempDir())
		id := parkFrom(t, "gateway", longestSubject)
		queue := screenOf(t, "agent.pending", nil)
		sized, _ := queue.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		armed := press(t, sized.(Model), "a")
		if armed.armed == nil || armed.armed.base["id"] != id {
			t.Fatalf("at %d columns a armed %+v", width, armed.armed)
		}
		bar := armed.footerFor(modeResult)
		if want := "approve gateway (" + longestSubject + ")'s note.rm 3 once"; !strings.Contains(unwrapped(bar), unwrapped(want)) {
			t.Errorf("at %d columns the question does not say %q:\n%s", width, want, plain(bar))
		}
		if !strings.Contains(plain(bar), "esc cancel") {
			t.Errorf("at %d columns the question does not say how to leave it:\n%s", width, plain(bar))
		}
		framedIn(t, armed, width, 24)
	}
}

// A terminal too small for the whole question keeps half of itself for the list it was asked
// over, and the question starts with whom it is about.
func TestTheQuestionLeavesASmallTerminalItsList(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	parkFrom(t, "gateway", longestSubject)
	for _, height := range []int{8, 10, 12} {
		queue := screenOf(t, "agent.pending", nil)
		sized, _ := queue.Update(tea.WindowSizeMsg{Width: 24, Height: height})
		armed := press(t, sized.(Model), "a")
		if rows := armed.armedItems()[0].rows; len(rows) == 0 || len(rows) > height/2 || !strings.HasPrefix(rows[0], "approve gateway") {
			t.Errorf("on %d lines the question takes %d: %q", height, len(rows), rows)
		}
		framedIn(t, armed, 24, height)
	}
}

// And the receipt is the proof of which call that was, after its row has left the list.
func TestTheReceiptNeverCutsWhoAsked(t *testing.T) {
	for _, width := range []int{120, 80, 60, 44, 30} {
		t.Setenv("RTA_DATA_DIR", t.TempDir())
		parkFrom(t, "gateway", longestSubject)
		queue := screenOf(t, "agent.pending", nil)
		sized, _ := queue.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		denied := pump(t, sized.(Model), pressFor("d"))
		if want := "denied gateway (" + longestSubject + ")'s note.rm 3"; !strings.Contains(unwrapped(denied.View().Content), unwrapped(want)) {
			t.Errorf("at %d columns the receipt does not say %q:\n%s", width, want, plain(denied.View().Content))
		}
		framedIn(t, denied, width, 24)
	}
}

// Whatever the width, the start that is not to be cut is there to its last letter, and one
// row is all a line takes where that start fits in one.
func TestALineInRowsKeepsItsStartWhole(t *testing.T) {
	const whole = "approve gateway (" + longestSubject + ")'s note.rm 3 once"
	it := hintItem{display: "enter", label: whole + " — would remove note 3: postgres 17 upgrade runbook"}
	for w := 8; w < 160; w++ {
		m := Model{width: w + 8, height: 200}
		rows := m.inRows(it, whole, w)
		said := rows.rows
		if len(said) == 0 {
			said = []string{rows.label}
		}
		if got := unwrapped(strings.Join(said, " ")); !strings.HasPrefix(got, unwrapped(whole)) {
			t.Fatalf("in rows of %d the line says %q", w, said)
		}
		if w > len(whole) && len(rows.rows) > 0 {
			t.Fatalf("a start of %d cells took %d rows of %d", len(whole), len(rows.rows), w)
		}
		for _, row := range said {
			if lipgloss.Width(row) > w {
				t.Fatalf("a row of %d cells is %d wide: %q", w, lipgloss.Width(row), row)
			}
		}
	}
}

// A grant names an agent, and every credential a server answers is that one agent: the form
// that issues one is opened on the call of a client, and says that its answer is not to that
// client alone.
func TestTheFormForAWhileSaysTheGrantIsForEveryCredential(t *testing.T) {
	for _, c := range []struct{ agent, credential, want string }{
		{"gateway", longestSubject, "for every credential gateway is called with, not only " + longestSubject},
		{"", "ci-bot", "for every credential that server is called with, not only ci-bot"},
		{"claude", "", ""},
	} {
		t.Setenv("RTA_DATA_DIR", t.TempDir())
		parkFrom(t, c.agent, c.credential)
		form := press(t, screenOf(t, "agent.pending", nil), "A")
		if form.mode != modeForm {
			t.Fatalf("A left %v", form.mode)
		}
		noted := 0
		for _, f := range form.form.fields {
			if !strings.Contains(f.Help, "every credential") {
				continue
			}
			if noted++; !strings.HasSuffix(f.Help, " — "+c.want) {
				t.Errorf("the box %s says %q, want it to end in %q", f.Name, f.Help, c.want)
			}
		}
		if want := map[bool]int{true: 2}[c.credential != ""]; noted != want {
			t.Errorf("%d boxes of the form for %q (%q) speak of its credentials, want %d", noted, c.agent, c.credential, want)
		}
		if view := unwrapped(form.View().Content); c.want != "" && !strings.Contains(view, unwrapped(c.want)) {
			t.Errorf("the form does not say %q:\n%s", c.want, plain(form.View().Content))
		}
	}
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	id := parkFrom(t, "gateway", "ci-bot")
	queue := screenOf(t, "agent.pending", nil)
	approve := mustCap(t, queue.reg, approveCapability)
	queue.grantNotes(approve, map[string]any{"id": id})
	for _, f := range approve.Inputs {
		if strings.Contains(f.Help, "credential") {
			t.Errorf("what was said of one call stayed on the capability: %s: %s", f.Name, f.Help)
		}
	}
}

// unwrapped is what s says with nothing of how it was laid out in it: no blank, no side of
// a frame, no bar beside the box that is open.
func unwrapped(s string) string {
	return strings.Join(strings.FieldsFunc(plain(s), func(r rune) bool {
		return unicode.IsSpace(r) || r == '│' || r == '┃'
	}), "")
}

// framedIn fails unless the screen is no larger than its terminal.
func framedIn(t *testing.T, m Model, width, height int) {
	t.Helper()
	lines := strings.Split(m.View().Content, "\n")
	if len(lines) > height {
		t.Errorf("a terminal of %d lines was drawn %d", height, len(lines))
	}
	for _, line := range lines {
		if w := lipgloss.Width(line); w > width {
			t.Errorf("a terminal of %d columns has a line of %d: %q", width, w, plain(line))
		}
	}
}
