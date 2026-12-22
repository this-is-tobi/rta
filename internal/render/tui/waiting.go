package tui

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
)

// A call parked for you, shown wherever you are.
//
// With `rta mcp serve --consent` an agent's call that needs a grant nobody
// issued waits for an answer, on a clock: ten minutes at most, and the agent
// is stopped for all of them. The only place the TUI said so was the agent
// tile's body, the sixth tile at 100x30 and under the fold at 80x24, and only
// while the dashboard was the screen: open any other view and a call that
// parked while you read it was not on screen at all. Pressing `w` before that
// tile was selected did nothing, because `w` was the tile's own key.
//
// So the queue is looked at on its own clock, whatever is on screen, and one
// line above every screen says what is waiting and the key that answers it,
// with the call itself when there is exactly one. It is one row taken from the
// screen below and only while something waits, which is the same trade the
// footer makes for a message: a screen that is a row shorter for a minute is
// cheaper than a consent request that ran out unseen. The dashboard has a line
// for what needs attention at any time, which says the same first and in the
// same words (strip.go), so it gives up no row and none of its tiles move.
//
// The count is read from the queue itself and not from the agent tile, which
// is a view of the same files drawn every five seconds and only while the
// dashboard is open. The read is the one `agent pending` makes, so a request
// whose display disagrees with its digest is not counted here either.

// waitingPoll is how often the queue is looked at. A parked call can wait up
// to ten minutes and the operator is usually in another window, so what matters
// is that a notification and the line agree within a breath of each other, and
// a directory listing every two seconds costs nothing.
const waitingPoll = 2 * time.Second

// bannerMinRows is the shortest terminal that gives a row to the line. Below it
// the screen has nothing to spare, and the footer's own notice still says
// something is waiting.
const bannerMinRows = 12

// queueCapability is the screen `w` opens.
const queueCapability = "agent.pending"

// waitingCall is one parked call as the line shows it.
type waitingCall struct {
	agent string
	// call is the capability and the records it names, as the queue spells them.
	call string
	// would is what the capability said it would do, first line only.
	would string
	// capID is the capability as the request names it, to look up in this
	// machine's catalogue (told), and reveals is what the catalogue says.
	capID   string
	reveals bool
	// identical is how many identical calls wait on the question, "" for one
	// (consent.Request.Identical).
	identical string
}

// waitingMsg is the queue as it was read.
type waitingMsg struct{ calls []waitingCall }

// readWaiting reads the queue off disk.
func readWaiting() []waitingCall {
	reqs, err := consent.Pending()
	if err != nil {
		return nil
	}
	out := make([]waitingCall, 0, len(reqs))
	for _, r := range reqs {
		out = append(out, callOf(r))
	}
	return out
}

// waitingByID is the one parked call with that id, if it is still waiting.
func (m Model) waitingByID(id string) (waitingCall, bool) {
	r, ok := consent.Find(id)
	if !ok {
		return waitingCall{}, false
	}
	return m.told(callOf(r)), true
}

// told is w with what this machine's catalogue says of its capability: whether
// it hands the agent a stored value, which kv.get does under the safety class
// "write" that every gate reads. From the registry and never from the request,
// a file the agent's server wrote, as agent.show's reveals line is; and here,
// on the screen's own turn, rather than in the poll that read the queue, which
// runs beside it.
func (m Model) told(w waitingCall) waitingCall {
	if c, ok := m.reg.Capability(w.capID); ok {
		w.reveals = c.Reveals
	}
	return w
}

// callOf is a request as the screen says it. Everything in it came from an
// agent's call, so it is cleaned the way every other agent-written string is
// before it can reach the terminal.
func callOf(r consent.Request) waitingCall {
	call := textclean.Terminal(r.Cap)
	if records := textclean.CallRecords(r.Scopes); records != "" {
		call += " " + records
	}
	would, _, _ := strings.Cut(strings.TrimSpace(r.Preview), "\n")
	return waitingCall{agent: nameOrNone(r.Agent), call: call, would: textclean.Terminal(would), capID: r.Cap, identical: r.Identical()}
}

// nameOrNone is a name as a line says it, and nothing for the name of a server that was
// given none, which textclean.Name draws as a pair of quotes.
func nameOrNone(name string) string {
	if name == "" {
		return ""
	}
	return textclean.Name(name)
}

// pollWaiting reads the queue after delay and says what it found.
func (m Model) pollWaiting(delay time.Duration) tea.Cmd {
	read := m.readWaiting
	if read == nil {
		read = readWaiting
	}
	return tea.Tick(delay, func(time.Time) tea.Msg { return waitingMsg{calls: read()} })
}

// bannerRows is how many rows the line takes from the screen on show right now.
func (m Model) bannerRows() int {
	if len(m.waiting) == 0 || m.height+m.banner < bannerMinRows || m.stripShown() {
		return 0
	}
	return 1
}

// fitBanner is the screen with the line above it, or without, as the calls that wait
// and the screen on show have it now. After every message, since either changes with
// one: a page opened over the dashboard while a call waits is a row shorter than the
// terminal from its first paint.
func (m Model) fitBanner() Model {
	if m.bannerRows() == m.banner {
		return m
	}
	return m.settleBanner().fitToWindow()
}

// settleBanner takes the line's row off the screen's height, or gives it back,
// and says nothing about what that does to the panes: the caller refits them
// when the count moved. The height moves by the difference rather than being
// recomputed from the terminal's, so a model whose size was set directly keeps
// the size it was given.
func (m Model) settleBanner() Model {
	want := m.bannerRows()
	m.height += m.banner - want
	m.banner = want
	return m
}

// waitingWords is what is said of the calls that wait, in its parts.
type waitingWords struct {
	// count is how many there are, and key the key that answers them, or how to get
	// to a screen where it does; "" on the queue, which has nowhere to point. brief is
	// the key again, in the fewest cells that name it.
	count, key, brief string
	// call is who asks for what, when one waits.
	call string
}

// waitingSaid is the words for the calls that wait on the screen on show. What is
// said, and whether the key is offered as one that works here, is decided in this
// one place, so that no screen can say less of a call than another.
func (m Model) waitingSaid() waitingWords {
	said := waitingWords{count: theme.WarnText.Render("● " + format.CountOf(len(m.waiting), "call") + " waiting")}
	switch {
	case m.onQueue():
	// Not while the command list holds the keyboard, where `w` is a letter of
	// its query. answersWaiting itself stays true under the list, as the bar the
	// screen is measured against has to: a pane that lost a line of its bar
	// when the list opened and found it again when it closed would scroll under
	// the reader each time.
	case m.answersWaiting() && m.commands == nil:
		said.key = theme.Subtle.Render(" — ") + theme.Key.Render("w") + theme.Subtle.Render(" to answer")
		said.brief = theme.Subtle.Render(" (") + theme.Key.Render("w") + theme.Subtle.Render(")")
	default:
		said.key = theme.Subtle.Render(" — "+m.leaveHint()+", then ") + theme.Key.Render("w")
		said.brief = theme.Subtle.Render(" ("+m.leaveHint()+", ") + theme.Key.Render("w") + theme.Subtle.Render(")")
	}
	if len(m.waiting) == 1 {
		said.call = m.waiting[0].describe()
	}
	return said
}

// bannerLine is the line itself: how many calls wait, the key that answers
// them where it is one, and the call when it is the only one.
func (m Model) bannerLine() string {
	said := m.waitingSaid()
	line := said.count + said.key
	if said.call != "" {
		line += theme.Subtle.Render(" · " + said.call)
	}
	return ansi.Truncate(line, max(m.width, 1), "…")
}

// leaveHint is how to get to where `w` answers from a screen where it does not:
// off one that takes every letter as text, and on the dashboard itself, which
// esc does not leave, off a tile whose own key it is.
func (m Model) leaveHint() string {
	if m.mode == modeRunning {
		return "esc to stop it"
	}
	covered := m.help || m.dialog != nil || m.commands != nil || m.searchEditing
	if own, claimed := m.selectedAction("w"); m.mode == modeDashboard && !covered && claimed && own.cap.ID != queueCapability {
		return "select another tile"
	}
	return "esc"
}

// describe is the call in one phrase: who asks for what, and what it would do.
func (w waitingCall) describe() string {
	s := w.call
	if w.agent != "" {
		s = w.agent + " asks " + s
	}
	return s + w.outcome()
}

// outcome is what answering yes does, after the call: its preview's first line,
// and that it reveals the stored value when this machine's catalogue says so.
// A call to kv.get has no preview, since rta previews destructive calls, and
// it is a write to every gate, so nothing else on the line said that the
// answer is the secret.
func (w waitingCall) outcome() string {
	var said []string
	if w.would != "" {
		said = append(said, w.would)
	}
	if w.reveals {
		said = append(said, "reveals the stored value")
	}
	if len(said) == 0 {
		return ""
	}
	return " — " + strings.Join(said, " · ")
}

// among is what is said where a call is answered when it stands for several, "" for
// one: an approval runs one of them.
//
// Beside the call and never in describe or approveLine. The number goes up each time
// the agent sends the call again: in the one it would take room on the lines that name
// a waiting call from what they say after it, and in the other, which is compared with
// the call as it is when enter is pressed, sending it once more would be a way to have
// an answer refused.
func (w waitingCall) among() string {
	if w.identical == "" {
		return ""
	}
	return "one of " + w.identical + " identical calls"
}

// approvedLine is approveLine once it has been done.
func (w waitingCall) approvedLine() string {
	if w.agent != "" {
		return "approved " + w.agent + "'s " + w.call + " once"
	}
	return "approved " + w.call + " once"
}

// deniedLine is the receipt for a call that was turned down.
func (w waitingCall) deniedLine() string {
	if w.agent != "" {
		return "denied " + w.agent + "'s " + w.call
	}
	return "denied " + w.call
}

// approveLine is what pressing a would do, said as the question it answers.
func (w waitingCall) approveLine() string {
	s := "approve " + w.call + " once"
	if w.agent != "" {
		s = "approve " + w.agent + "'s " + w.call + " once"
	}
	return s + w.outcome()
}

// onQueue is whether the screen already is the waiting calls, or the page of
// one of them: the line has nothing to point at there.
func (m Model) onQueue() bool {
	return m.mode == modeResult && (m.current.ID == queueCapability || m.current.ID == "agent.show")
}

// answersWaiting is whether `w` opens the queue from the screen on show: a call
// waits, the screen's letters are commands and not text, and nothing on it has
// the key already. The forms, the pickers and the filter boxes take every
// letter as text, and a screen that is already the queue has nowhere to go.
func (m Model) answersWaiting() bool {
	if len(m.waiting) == 0 || m.help || m.dialog != nil || m.onQueue() {
		return false
	}
	if _, ok := m.reg.Capability(queueCapability); !ok {
		return false
	}
	switch m.mode {
	case modeDashboard:
		if a, claimed := m.selectedAction("w"); claimed && a.cap.ID != queueCapability {
			return false
		}
		return !m.searchEditing
	case modeResult, modeConfirm:
		return !m.filter.open && !m.wTakenHere()
	case modePlugins, modeProfiles, modeProfilePlugins:
		return m.armedDelete == ""
	case modeBrowse:
		return m.list.FilterState() != list.Filtering
	}
	return false
}

// wTakenHere is whether the capability on show gives `w` a meaning of its own,
// which a plugin may: the key is the capability's to declare, and the queue
// does not take it from one. The same goes for a selected tile, above.
func (m Model) wTakenHere() bool {
	for _, a := range capActions(m.reg, m.current.ID) {
		if a.key == "w" {
			return true
		}
	}
	_, toggled := m.toggleFor("w")
	return toggled
}

// openQueue is `w`: the queue of parked calls, from wherever the key was
// pressed, and esc from it goes back to the dashboard.
func (m Model) openQueue() (tea.Model, tea.Cmd, bool) {
	c, ok := m.reg.Capability(queueCapability)
	if !ok {
		return m, nil, false
	}
	m.origin = modeDashboard
	m.trail = nil
	m.backQuery, m.formBehind = "", false
	m.current = c
	m.lastValues, m.lastYes = nil, false
	m.toFirstRow()
	m.refreshPending = false
	m.searchEditing, m.query, m.searchSel = false, "", 0
	return m, m.startRun(c, nil, false), true
}
