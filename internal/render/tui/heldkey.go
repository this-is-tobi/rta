package tui

import (
	"fmt"
	"slices"
	"strings"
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
// **A row that came under the cursor by itself has come up for every key** (Model.came), and not
// only for the one that is down. A page is read again while a person reads it, the call they
// are on leaves by its deadline or by a grant, and the key that was on its way denied the one
// that moved up, or asked about it and had its yes. So nothing is decided on such a row until
// it has been on the screen for as long as a key has to be up. Nor on one that is gone to from
// it meanwhile: the arrow was aimed from the row that left, and lands one further. The row a
// person goes to on a page that stood still is one they have seen.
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
	// down is when it went down, the first of the presses that may be one.
	down time.Time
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
	next := heldKey{key: key, last: now, from: shown, down: now}
	if h != nil && h.key == key && now.Sub(h.last) < heldFor {
		next.from, next.late, next.decided, next.down = h.from, h.from != shown, h.decided, h.down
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
	if m.keyDown == nil || !personsAlone(c) {
		return m
	}
	down := *m.keyDown
	down.decided = true
	m.keyDown = &down
	return m
}

// personsAlone is whether running c is a decision that no agent can take.
func personsAlone(c plugin.Capability) bool { return c.HumanOnly && c.Safety != plugin.Read }

// justCame is why the key being answered does not do a on the row under the cursor, "" where it
// does. By when the key went down and not by this press of it, so that one held down since
// before the row came, or pressed on and on, is let go of first, as it is told to be.
//
// Any key that leads to such a decision, one that opens a form or asks first among them: what
// it puts up names the row, and it is put up over the one the person meant.
func (m Model) justCame(a capAction) string {
	if m.came.IsZero() || m.keyDown == nil || !a.src.picks() || !personsAlone(a.cap) ||
		m.keyDown.down.Sub(m.came) >= heldFor {
		return ""
	}
	return tooSoon(a.pressed())
}

// decidedOn is what the keys of the row at the cursor's index i that take a decision act on, ""
// for a row that has none. It is what makes two rows one: the name of a row (rowHold) is one
// that several grants have, and x revokes the grant and not the name.
func (m Model) decidedOn(i int) string {
	cur, on := cursorAt(m.result.stopsIn(m.result.raw), i)
	if !on || cur.heading {
		return ""
	}
	var acts strings.Builder
	all := capActions(m.reg, m.result.cap.ID)
	for _, a := range all {
		if a.src.picks() && personsAlone(a.cap) && m.answersAt(a, all, cur, on) {
			base, _, _ := m.actionSeed(a, cur)
			// Quoted, or what an agent wrote in one cell could read as another.
			fmt.Fprintf(&acts, "%s %#v\n", a.cap.ID, base)
		}
	}
	return acts.String()
}

// decidedNext is decidedOn for the row that takes the place of the cursor's in its list once
// that one has gone: the one below it, or above it where it is the last.
func (m Model) decidedNext() string {
	stops := m.result.stopsIn(m.result.raw)
	cur, on := cursorAt(stops, m.row)
	for _, i := range []int{m.row + 1, m.row - 1} {
		if next, there := cursorAt(stops, i); on && there && next.at == cur.at {
			return m.decidedOn(i)
		}
	}
	return ""
}

// rowDecidedOn is the index of the row whose keys act on acts, and i where there is none or the
// row there is one.
func (m Model) rowDecidedOn(acts string, i int) int {
	if acts == "" || m.decidedOn(i) == acts {
		return i
	}
	for j := range walkedRowCount(m.result.stopsIn(m.result.raw)) {
		if m.decidedOn(j) == acts {
			return j
		}
	}
	return i
}

// cameFrom is Model.came for a page that was read again, or come back to, and was left as was.
// A row that is still the same record keeps the time there is. After the person's own write
// (own) the next one down is what they saw would come.
func (m Model) cameFrom(was runRef, own bool) time.Time {
	switch acts := m.decidedOn(m.row); {
	case acts == was.acts:
		return m.came
	case acts == "", own && acts == was.next:
		return time.Time{}
	}
	return keysClock()
}

// seesRow is m with that time as it is after a message that found the screen as was: begun again
// where what was over the page is gone, which is read again under it.
func (m Model) seesRow(was Model) Model {
	if !m.came.IsZero() && was.pageCovered() && !m.pageCovered() {
		m.came = keysClock()
	}
	return m
}

// pageCovered is whether something lies over the page that it is read again under.
func (m Model) pageCovered() bool { return m.help || m.commands != nil || m.dialog != nil }

// pressed is m with msg taken for what it says of the key that is down.
func (m Model) pressed(msg tea.Msg, now time.Time) Model {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		m.keyDown = m.keyDown.press(key.String(), now, m.onShow())
	}
	return m
}
