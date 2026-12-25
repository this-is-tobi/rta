package tui

import (
	"fmt"
	"slices"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A key that is held down answers nothing that came up under it.
//
// A terminal sends a key that is held down as so many presses of it, so one that is down a
// moment too long is a press on whatever its first press put up: enter on `approve` in the
// command list put the question up and answered it, and an agent's call ran that nobody
// had read a word of. So a key answers what was on the screen when it went down. Of what
// went up since, a question, a form that does something once it is sent, a page whose rows
// it acts on, it answers nothing until it has been let go of.
//
// Two things on one screen count as come up since, where what they decide is a person's
// alone: the last box of a form, which the key that leaves every other box sends it from,
// and the row that moves up when the one under the key is gone. Enter on the first box of
// an approval approved the call, and `d` on a queue of four denied all of them.
//
// **By the time between two presses, and not by what the terminal says of one**
// (tea.KeyPressMsg.IsRepeat). Most terminals say nothing. Those that can are asked with two
// flags, since the one for the kinds of event leaves enter out, which goes on coming as the
// byte it has always been; and the other makes an escape code of every letter, with the
// text it types left out by whoever does not know the flag for that. All of it for an
// answer the rule would have to do without on every other terminal.
//
// Whoever presses a key twice, on purpose and too fast, is told how long to leave it, and
// loses that moment. The other way round it was a removal nobody had seen the preview of.

// heldFor is how long a key has to be up before it is pressed again: longer than any wait a
// system is set to before a key that is held down begins to repeat.
const heldFor = 2 * time.Second

// keysClock is time.Now, and a var only for the tests, which press keys faster than anybody.
var keysClock = time.Now

// onShow is what a key can be an answer to: the screen, and whatever is up on it. Two that
// are equal have the same thing for a key to act on, a list that was read again among them.
type onShow struct {
	mode mode
	// page and depth are the capability of a result and how many were opened to get there,
	// and run the call a confirmation is about.
	page       string
	depth, run int
	// on is whether the selected environment is switched on, which turns its key round,
	// last whether the box under the cursor is the one that a decision is sent from
	// (decides), and filtering whether what is typed goes to the catalogue's filter, whose
	// enter is not the one that opens what it found.
	on, last, filtering bool

	removal  string
	question *dialog
	armed    *armedAnswer
	commands *commandList
	form     *capForm
	pick     *pickForm
	palettes *themePicker
	palette  *themeForm
}

func (m Model) onShow() onShow {
	s := onShow{
		mode: m.mode, removal: m.armedDelete, question: m.dialog, armed: m.armed, commands: m.commands,
		form: m.form, pick: m.pick, palettes: m.themePick, palette: m.themeForm,
	}
	switch m.mode {
	case modeResult:
		s.page, s.depth = m.current.ID, len(m.trail)
	case modeConfirm:
		s.run = m.result.seq
	case modeProfiles:
		s.on = m.profileSel < len(m.profiles) && m.profiles[m.profileSel].active
	case modeForm:
		s.last = m.form != nil && m.decides() && (m.enterSubmits() || onLastField(m.form.form))
	case modeBrowse:
		s.filtering = m.list.FilterState() == list.Filtering
	}
	return s
}

// heldKey is the key pressed last, for as long as it may be the same press still.
type heldKey struct {
	key string
	// last is when it came last, and from what was on the screen when it went down.
	last time.Time
	from onShow
	// late says that something else is on the screen by now, for the press being answered.
	late bool
	// decided says that it took a decision about a row since it went down, one that is a
	// person's alone. The row under it now is one that moved up.
	decided bool
}

// press is h once key came at now to a screen showing shown.
//
// The time between them is the one this process ran for (time.Time.Sub), which no change of
// the machine's clock moves: a clock set forward would have let go of a key that is down.
// It stands still while a laptop sleeps, and what that costs is one more press.
func (h *heldKey) press(key string, now time.Time, shown onShow) *heldKey {
	next := heldKey{key: key, last: now, from: shown}
	if h != nil && h.key == key && now.Sub(h.last) < heldFor {
		next.from, next.late, next.decided = h.from, h.from != shown, h.decided
	}
	return &next
}

// after is h once the program was busy for took, which is no time a key was up for: what a
// key that is held down sends meanwhile is read when it is done, and a form that takes
// three seconds to open was sent by the presses that had waited for it.
func (h *heldKey) after(took time.Duration) *heldKey {
	if h == nil {
		return nil
	}
	next := *h
	next.last, next.late = h.last.Add(max(took, 0)), false
	return &next
}

// tooSoon is why key did nothing on what it had just put up.
func tooSoon(key string) string {
	return fmt.Sprintf("%s came too soon — read this, let go of it for %s, then press it", key, format.Duration(heldFor))
}

// oneEach is why key left the row that moved up under it alone.
func oneEach(key string) string {
	return fmt.Sprintf("%s did one — read the next, let go of it for %s, then press it", key, format.Duration(heldFor))
}

// notBack is why key did not turn round what it had just done: on is what it would switch
// on or off again. It is no question, and what tooSoon says to do would undo it.
func notBack(key, name string, on bool) string {
	to := "on"
	if on {
		to = "off"
	}
	return fmt.Sprintf("%s came too soon to switch %s %s again — let go of it for %s first", key, name, to, format.Duration(heldFor))
}

// stillDown takes the key being answered where it would answer something that was not on
// the screen when it went down. One that would do no harm there is left alone: it goes from
// box to box of a form it opened, down a list, and into the pages it leads to.
//
// Not ctrl+c, whose only answer is to leave: a program that is told to stop has to, however
// it is told.
func (m Model) stillDown() (Model, bool) {
	if m.keyDown == nil || !m.keyDown.late || m.keyDown.key == "ctrl+c" {
		return m, false
	}
	key := m.keyDown.key
	switch {
	case m.dialog != nil:
		if !slices.Contains(dialogAnswers, key) {
			return m, false
		}
	case m.help, m.commands != nil:
		return m, false
	case m.armed != nil, m.armedDelete != "":
		// Whichever key it is. Anything but its yes puts the question away, and the key that
		// asked it is the one most likely to be down.
	case key == "y" && (m.mode == modeResult || m.mode == modeProfiles):
		// It copies there, and was the yes to a question that is gone. What it did is what
		// the footer says, and goes on saying.
		return m, true
	case !m.answeredBy(key):
		return m, false
	case m.mode == modeProfiles:
		row := m.profiles[m.profileSel]
		m.sayWhole(notBack(key, textclean.Name(row.name), row.active))
		return m, true
	}
	m.sayWhole(tooSoon(key))
	return m, true
}

// sayWhole says in the footer why the key being answered does nothing, however many rows
// that takes.
func (m *Model) sayWhole(why string) {
	m.refuse(why)
	m.flashWhole = m.flash
}

// answeredBy is whether key, on the screen as it is, says yes to something or does it.
func (m Model) answeredBy(key string) bool {
	sends := slices.Contains(bindFastSubmit.keys, key)
	switch m.mode {
	case modeConfirm:
		return key == "enter"
	case modeForm:
		return (sends || key == "enter" && m.enterSubmits() || key == "tab" && m.tabSends()) && m.sendingDoes()
	case modePick:
		return sends || key == "enter"
	case modeTheme:
		return sends || key == "enter" && m.themePick != nil ||
			key == "enter" && m.themeForm != nil && onLastField(m.themeForm.form)
	case modeProfiles:
		return key == "u" && m.profileSel < len(m.profiles)
	case modeDashboard:
		if !m.searchEditing || key != "enter" {
			return false
		}
		results := m.searchResults()
		return len(results) > 0 && runsUnasked(results[min(m.searchSel, len(results)-1)])
	case modeBrowse:
		if m.list.FilterState() == list.Filtering {
			return false
		}
		item, ok := m.list.SelectedItem().(capItem)
		return ok && (key == "+" || key == "enter" && runsUnasked(item.c))
	}
	return false
}

// runsUnasked is whether c changes something and has neither a form nor a page to say so
// first: opened by its name, it runs.
func runsUnasked(c plugin.Capability) bool { return c.Safety == plugin.Write && !hasInputs(c) }

// decides is whether completing the form takes a decision that is a person's alone: a call
// that no agent can make, or what a plugin may read of the credentials. Walked to by a key
// that is down, its last box is a question of its own. That of any other form is not: enter
// goes down the boxes of a note as fast as anybody presses it, and sends the note.
func (m Model) decides() bool {
	return m.form.allowTarget != "" || m.sendWord() == "run" && m.sendingDoes() && m.current.HumanOnly
}

// unread is why the key being answered does not run c, "" where it does. A row's key does
// what it does at once: held down on a tile it opened the list of grants, and went on to
// revoke them one after the other. On the list itself each press is about the row it is
// pressed on, as down a list of notes, but for a decision that is a person's alone: a call
// that was denied is not asked again, and a grant is written out by hand.
func (m Model) unread(c plugin.Capability) string {
	switch {
	case m.keyDown == nil || c.Safety == plugin.Read:
		return ""
	case m.keyDown.late:
		return tooSoon(m.keyDown.key)
	case m.keyDown.decided:
		return oneEach(m.keyDown.key)
	}
	return ""
}

// decided is m with the key being answered taken for one that runs c.
func (m Model) decided(c plugin.Capability) Model {
	if m.keyDown == nil || c.Safety == plugin.Read || !c.HumanOnly {
		return m
	}
	down := *m.keyDown
	down.decided = true
	m.keyDown = &down
	return m
}

// pressed is m with msg taken for what it says of the key that is down.
func (m Model) pressed(msg tea.Msg, now time.Time) Model {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		m.keyDown = m.keyDown.press(key.String(), now, m.onShow())
	}
	return m
}
