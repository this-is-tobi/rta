package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/passkey"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Asking first.
//
// A key that costs something to undo asks before it acts, in the shape a person
// already knows from every web page that has put a question over its content:
// a box over the screen, a title that is the question, a sentence saying what
// will happen, and two buttons named for what they do. The conventions are the
// platform's (the <dialog> element and the alertdialog role, the APG's modal
// dialog pattern) and are kept whole because they are what people expect of a
// modal and not because the terminal needs them:
//
//   - It is modal. While it is up every key goes to it, a wheel turn or a paste
//     does nothing underneath, and the screen behind is drawn dimmed. A stray
//     letter is ignored and does not dismiss it: a web dialog does not close
//     because a key was pressed, and the one that did would cancel an answer the
//     person had not given.
//   - esc cancels, enter takes the focused button, tab and the arrows move the
//     focus, and y and n answer without moving it, the keys the command line's
//     own prompt has taught. ctrl+c still quits, because the key that leaves the
//     program must not become a "no".
//   - The buttons are verbs, `Lock store` and `Cancel`, never OK and Yes.
//   - Focus starts on the answer that cannot lose anything the person cares
//     about: the action itself where it is the fail-safe direction, as locking
//     is, and Cancel where it is not.
//   - There is no "don't ask again". The questions are few, each is rare and
//     costs something, and a setting that turned the consent step off would be
//     writable by anything running as the user.
//
// The dialog holds data and not closures, the way the armed answer does
// (answers.go): which question it is, the words, the focus. What a yes does is
// the switch in answerDialog, where the next question joins it.

type dialogID int

const (
	dialogLockStore dialogID = iota + 1
	dialogDiscardForm
	dialogDiscardStep
	dialogNewStore
	dialogSignIn
)

const (
	focusConfirm = iota
	focusCancel
)

// dialogWidth is the widest the box is drawn: wide enough for a sentence to be
// read at a glance and narrow enough to leave the dimmed screen visible around it.
const dialogWidth = 62

// dialogGap is the space between the two buttons.
const dialogGap = 3

type dialog struct {
	id              dialogID
	title, body     string
	confirm, cancel string
	focus           int
	// back is a question whose two buttons are both ways forward, asked over a
	// form: esc closes it and goes back to the form, as it closes a dialog over
	// a web page, rather than taking the second button the way it takes Cancel.
	back bool
	// came is when a question came up by itself, a while after the key that asked for it:
	// no yes is taken before it could be read (noYesYet). Zero for one that a key put up.
	came time.Time
	// whole says that the body is what a yes agrees to, and not what explains the title:
	// none is taken while the window has no room for all of it.
	whole bool
	// elsewhere is where the same question can be read in full, said where it is cut.
	elsewhere string
}

// dialogAnswers are the keys that close a dialog, whichever way they answer it.
var dialogAnswers = []string{"enter", " ", "space", "y", "Y", "n", "N", "esc"}

// openDialog puts a question over the current screen. The dialog is replaced
// whole and never edited in place, so a copy of the model taken before it
// opened does not see it change.
func (m Model) openDialog(d dialog) Model {
	m.dialog = &d
	return m
}

// dialogKeys is every key press while a dialog is up. It always reports the key
// handled: nothing falls through to the screen underneath.
func (m Model) dialogKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	d := *m.dialog
	switch msg.String() {
	case "ctrl+c":
		return m.quit()
	case "enter", " ", "space":
		nm, cmd := m.answerDialogBy(msg.String(), d.focus == focusConfirm)
		return nm, cmd, true
	case "y", "Y":
		nm, cmd := m.answerDialogBy(msg.String(), true)
		return nm, cmd, true
	case "esc":
		if d.back {
			nm, cmd := m.dialogBack()
			return nm, cmd, true
		}
		nm, cmd := m.answerDialog(false)
		return nm, cmd, true
	case "n", "N":
		nm, cmd := m.answerDialog(false)
		return nm, cmd, true
	case "tab", "right", "l", "shift+tab", "left", "h":
		d.focus = 1 - d.focus
		m.dialog = &d
	}
	return m, nil, true
}

// noYesYet is why a yes given by key is none yet, "" for one that is.
func (m Model) noYesYet(key string) string {
	d := m.dialog
	switch {
	case !d.came.IsZero() && keysClock().Sub(d.came) < heldFor:
		if key == byClick {
			return "that click came too soon — read this first, then click it"
		}
		return tooSoon(key)
	case d.whole && m.dialogGeometry().cut:
		return "there is no yes while part of this is cut — make the window larger" + d.elsewhere
	}
	return ""
}

// byClick is the key of an answer that was given with the mouse.
const byClick = "click"

// answerDialogBy is answerDialog for an answer a person gave with key, and holds back a yes
// to what they cannot have read.
func (m Model) answerDialogBy(key string, yes bool) (tea.Model, tea.Cmd) {
	if yes {
		if why := m.noYesYet(key); why != "" {
			m.sayWhole(why)
			return m, nil
		}
	}
	return m.answerDialog(yes)
}

// answerDialog closes the dialog and does what the answer says.
func (m Model) answerDialog(yes bool) (tea.Model, tea.Cmd) {
	d := *m.dialog
	m.dialog = nil
	switch d.id {
	case dialogLockStore:
		return m.lockStoreAnswer(yes)
	case dialogDiscardForm:
		return m.discardFormAnswer(yes)
	case dialogDiscardStep:
		return m.discardStepAnswer(yes)
	case dialogNewStore:
		return m.newStoreAnswer(yes)
	case dialogSignIn:
		return m.signInAnswer(yes)
	}
	return m, nil
}

// dialogBack is esc on a question asked over a form (dialog.back): the question
// closes and the form it was asked over is back, its answers in their boxes.
func (m Model) dialogBack() (tea.Model, tea.Cmd) {
	d := *m.dialog
	m.dialog = nil
	if d.id == dialogNewStore && m.newStore != nil && m.mode == modeForm && m.form != nil {
		ask := m.newStore
		m.newStore = nil
		m.form = m.stageOne(m.form, &firstStage{
			carry: m.form.base, answers: ask.base, about: m.form.about, touched: m.form.touched(),
		})
		m.fitForm()
		return m, m.firstFocus()
	}
	return m, nil
}

// dialogItems is the bar while a dialog is up: its own vocabulary and nothing of
// the screen underneath, whose keys are not answered. Each key is named for what
// it does on this question: n for the second button, by its own words, and esc
// for going back where it goes back (dialog.back) and for the second button
// where it answers with it.
func (m Model) dialogItems() []hintItem {
	d := *m.dialog
	no := strings.ToLower(d.cancel)
	answers := []hintItem{{display: "n/esc", label: no, rank: rankPrimary, keys: []string{"n", "N", "esc"}, group: groupAct}}
	if d.back {
		answers = []hintItem{
			{display: "n", label: no, rank: rankPrimary, keys: []string{"n", "N"}, group: groupAct},
			{display: "esc", label: "back", rank: rankPrimary, keys: []string{"esc"}, group: groupNavigate},
		}
	}
	rest := slices.Concat(answers, []hintItem{
		{
			display: "tab", label: "switch", rank: rankExtra, group: groupNavigate,
			keys: []string{"tab", "shift+tab", "left", "right", "h", "l"},
		},
		{display: "ctrl+c", label: "quit", rank: rankLeave, keys: []string{"ctrl+c"}, group: groupNavigate},
	})
	// With the focus on Cancel, enter says no and y is the only way to the other
	// button without moving, so it is named then and only then; on the confirming
	// button enter and y are one answer and are named once.
	if d.focus == focusCancel {
		return append([]hintItem{
			{display: "enter", label: strings.ToLower(d.cancel), rank: rankNotice, keys: []string{"enter", " ", "space"}, group: groupAct},
			{display: "y", label: strings.ToLower(d.confirm), rank: rankPrimary, keys: []string{"y", "Y"}, group: groupAct},
		}, rest...)
	}
	return append([]hintItem{{
		display: "enter", label: strings.ToLower(d.confirm), rank: rankNotice,
		keys: []string{"enter", " ", "space", "y", "Y"}, group: groupAct,
	}}, rest...)
}

// dialogGeometry is where a dialog is drawn: the box, and the cells of its two
// buttons, in screen coordinates. Drawing and click-testing both ask it, so a
// click lands on the button the person is looking at.
type dialogGeometry struct {
	lines           []string
	x, y            int
	buttonRow       int
	confirm, cancel [2]int // [from, to) columns within the screen
	boxWidth        int
	// cut says that the screen has no room for the whole body.
	cut bool
}

func (m Model) dialogGeometry() dialogGeometry {
	d := *m.dialog
	width := min(dialogWidth, max(m.width-4, 10))
	inner := width - 4

	styles := theme.Form(true)
	if m.noColor {
		styles = theme.FormMono(true)
	}
	button := func(label string, focused bool) string {
		style := styles.Focused.BlurredButton
		if focused {
			style = styles.Focused.FocusedButton
		}
		return style.Render(label)
	}
	confirm := button(textclean.Terminal(d.confirm), d.focus == focusConfirm)
	cancel := button(textclean.Terminal(d.cancel), d.focus == focusCancel)
	buttons := measure.Width(confirm) + dialogGap + measure.Width(cancel)
	pad := max((inner-buttons)/2, 0)
	buttonLine := strings.Repeat(" ", pad) + confirm + strings.Repeat(" ", dialogGap) + cancel

	body := strings.Split(measure.Wrap(textclean.Terminal(d.body), inner, " "), "\n")
	// The buttons are the one thing a short terminal may not lose, so the body
	// gives way first: the question is already in the title. What the body has
	// is the screen less the bar, which overlayDialog keeps clear, and less the
	// box's own four lines: two borders, the gap above the buttons, the buttons.
	bar, top := lipgloss.Height(m.footerFor(m.mode)), m.overStrip(0)
	room := m.height - bar - top - 4
	cut := len(body) > room
	if cut && room > 0 {
		body = append(body[:max(room-1, 0)], "…")
	}
	rows := append(append(body, ""), buttonLine)

	esc := "esc cancels"
	if d.back {
		esc = "esc goes back"
	}
	box := panel(panelHead{Title: textclean.Terminal(d.title), Right: esc}, strings.Join(rows, "\n"), width, 0, true)
	lines := strings.Split(box, "\n")
	g := dialogGeometry{lines: lines, boxWidth: width, cut: cut}
	g.x = max((m.width-width)/2, 0)
	g.y = max((m.height-bar-len(lines))/2, top)
	g.buttonRow = g.y + 1 + len(body) + 1
	g.confirm = [2]int{g.x + 2 + pad, g.x + 2 + pad + measure.Width(confirm)}
	g.cancel = [2]int{g.confirm[1] + dialogGap, g.confirm[1] + dialogGap + measure.Width(cancel)}
	return g
}

// dialogClick answers a click while a dialog is up. A button focuses and takes
// the answer, as a click does on a web page; anywhere else does nothing, since
// a backdrop that dismissed the dialog would cancel it for a click aimed at the
// screen behind.
func (m Model) dialogClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	g := m.dialogGeometry()
	x, y := msg.X, msg.Y-m.banner
	if y != g.buttonRow {
		return m, nil
	}
	switch {
	case x >= g.confirm[0] && x < g.confirm[1]:
		return m.answerDialogBy(byClick, true)
	case x >= g.cancel[0] && x < g.cancel[1]:
		return m.answerDialog(false)
	}
	return m, nil
}

// overlayDialog draws the dialog over the screen that is behind it: the
// screen dimmed to one muted colour, as a backdrop is, and the box centred above
// the key bar.
//
// **The bar is moved to the bottom row of the screen, and the box is centred on
// what is above it.** The dialog's keys are on the bar, and a screen whose
// content is shorter than the terminal draws its bar right under the content, not
// on the last row: the box, centred on the whole height, sat on it at 80x14 and
// 44x14 and left the first word of the bar showing beside it. Pinning the bar
// makes the rows the box may have the same on every screen and every terminal
// (dialogGeometry), and the click test the same as the paint.
func (m Model) overlayDialog(base string) string {
	g := m.dialogGeometry()
	lines := strings.Split(base, "\n")
	if bar := lipgloss.Height(m.footerFor(m.mode)); len(lines) >= bar {
		keys := slices.Clone(lines[len(lines)-bar:]) // padding below appends over these slots
		lines = lines[:len(lines)-bar]
		for len(lines) < m.height-bar {
			lines = append(lines, "")
		}
		lines = append(lines, keys...)
	}
	for len(lines) < m.height {
		lines = append(lines, "")
	}
	dim := func(s string) string { return theme.Subtle.Render(s) }
	for i, line := range lines {
		plain := ansi.Strip(line)
		inBox := i >= g.y && i < g.y+len(g.lines)
		if i == stripRow && m.stripShown() {
			lines[i] = m.behindBox()
			continue
		}
		if !inBox {
			lines[i] = dim(plain)
			continue
		}
		left := measure.Truncate(plain, g.x, "")
		left += strings.Repeat(" ", max(g.x-measure.Width(left), 0))
		right := measure.TruncateLeft(plain, g.x+g.boxWidth, "")
		lines[i] = dim(left) + g.lines[i-g.y] + dim(right)
	}
	return strings.Join(lines, "\n")
}

// lockStoreDialog is the question behind U while the store is unlocked.
//
// The default is the lock itself. Locking is the direction that narrows what
// is open, so a reflex enter lands on the safe state; what it costs is the
// passphrase again, and the sentence says so, along with what stops working.
func lockStoreDialog(left time.Duration) dialog {
	remaining := ""
	if left > 0 {
		remaining = " (" + format.Left(left) + " left)"
	}
	return dialog{
		id:    dialogLockStore,
		title: "Lock the store?",
		body: "This forgets the passphrase held for this sitting" + remaining + ". Tiles that read a credential " +
			"from the store fail on their next refresh, and kv actions ask for the passphrase again. " +
			"Unlocking takes the passphrase.",
		confirm: "Lock store",
		cancel:  "Cancel",
		focus:   focusConfirm,
	}
}

// discardFormDialog is the question behind esc and ctrl+c on a form where
// something differs from what it opened with.
//
// The focus starts on Keep editing, the answer that loses nothing: unlike the
// lock, discarding is not the direction that narrows what is open. The sentence
// says what the key does and not what it costs, since the cost is whatever was
// typed and is on the screen behind the question.
// discardStepDialog is discardFormDialog for esc on the second stage of a form
// that asks in two, which goes back to the first rather than closing: the
// question is the same and so is its answer, and only where it leads differs.
func discardStepDialog() dialog {
	return dialog{
		id:    dialogDiscardStep,
		title: "Discard what you typed?",
		body: "Going back to the first step forgets what you entered on this one, and nothing is run " +
			"or saved. Keep editing returns to the form as you left it.",
		confirm: "Discard",
		cancel:  "Keep editing",
		focus:   focusCancel,
	}
}

// kvSet is the capability whose first write makes the store.
const kvSet = "kv.set"

// newStoreAsk is the first write's form between its stages, held while the
// question is up: the key it was given and the values its second stage opens on.
type newStoreAsk struct {
	base, defaults map[string]any
}

// newStoreDialog is the question the CLI puts before choosing a passphrase
// (kv's askWhoReads), over the form that would make the store, once its key is
// named. A yes locks it to a key file made for it; a no, the answer focus
// starts on, is the passphrase store a first write has always made, so the
// question changes nothing for someone who does not read it.
func newStoreDialog() dialog {
	return dialog{
		id:    dialogNewStore,
		title: "Lock the new store to a key file?",
		body: "A passphrase is typed each time and nothing recovers it, and an agent's server opens a passphrase " +
			"store only with RTA_KV_PASSPHRASE in its environment. A key file needs no passphrase: rta opens the " +
			"store with it for you and for an agent's server, whose calls still need your grant, and anything " +
			"running as you can read it.",
		confirm: "Use a key file",
		cancel:  "Use a passphrase",
		focus:   focusCancel,
		// Both buttons make a store, so neither is the way out: esc goes back
		// to the key, where leaving the form makes nothing. It took "Use a
		// passphrase" while the bar and the title said it cancelled.
		back: true,
	}
}

// newStoreAnswer opens the second stage the question was asked before, with
// the answer in its generate box: the key is made with the store, when the
// form is sent, and leaving the form makes neither. A passphrase is asked for
// there twice (passphraseTwice).
func (m Model) newStoreAnswer(yes bool) (tea.Model, tea.Cmd) {
	ask := m.newStore
	m.newStore = nil
	if ask == nil || m.mode != modeForm || m.form == nil {
		return m, nil
	}
	defaults := maps.Clone(ask.defaults)
	if defaults == nil {
		defaults = map[string]any{}
	}
	defaults["generate"] = yes
	if yes {
		return m.stageTwo(ask.base, defaults)
	}
	m.current = passphraseTwice(m.current)
	next, cmd := m.stageTwo(ask.base, defaults)
	nm := next.(Model)
	if cf := nm.form; cf != nil {
		withCheck("passphrase", func(s string) error {
			if utf8.RuneCountInString(s) < passkey.MinLength {
				return fmt.Errorf("a new store's passphrase needs at least %d characters", passkey.MinLength)
			}
			return nil
		}).apply(cf)
		withCheck(againInput, func(string) error {
			if *cf.bindings[againInput] != *cf.bindings["passphrase"] {
				return errors.New("this is not the passphrase above — type it again")
			}
			return nil
		}).apply(cf)
	}
	return nm, cmd
}

// againInput is the box a new store's passphrase is typed into a second time.
const againInput = "again"

// passphraseTwice is kv.set for the first write of a store the person chose a
// passphrase for: the passphrase box required and followed by a second one, and
// the boxes for the other lock, which the question already answered, left out.
//
// A terminal asks for a new store's passphrase twice (kv's askPassphrase), since
// a typo in the only answer there was is a store nobody can open, with the first
// secret already inside it. The form asked once, masked, below the value box,
// and made the store from whatever was in it; left empty, the call failed and
// the value had to be typed again. The second box is the form asking again, as a
// web page's "confirm password" does, and not an input of kv.set: it exists here,
// for this form, on no other surface. The run refuses two that differ as well,
// for a path that reached it past the box's own check.
func passphraseTwice(c plugin.Capability) plugin.Capability {
	inputs := make([]plugin.Field, 0, len(c.Inputs)+1)
	for _, f := range c.Inputs {
		switch f.Name {
		case "generate", "identity":
		case "passphrase":
			f.Required = true
			inputs = append(inputs, f, plugin.Field{
				Name: againInput, Type: plugin.Secret, Local: true, Required: true, Group: f.Group,
				Help: "the passphrase again — nothing recovers a store whose passphrase was mistyped",
			})
		default:
			inputs = append(inputs, f)
		}
	}
	c.Inputs = inputs
	run := c.Run
	c.Run = func(ctx context.Context, req plugin.Request) (view.View, error) {
		if req.String("passphrase") != req.String(againInput) {
			return nil, view.Errorf("kv.passphrase.differs",
				"the two passphrases differ, so no store was made").WithInput(againInput)
		}
		return run(ctx, req)
	}
	return c
}

func discardFormDialog() dialog {
	return dialog{
		id:    dialogDiscardForm,
		title: "Discard what you typed?",
		body: "Closing the form forgets what you entered in it, and nothing is run or saved. " +
			"Keep editing returns to the form as you left it.",
		confirm: "Discard",
		cancel:  "Keep editing",
		focus:   focusCancel,
	}
}

// discardFormAnswer is what a yes does to the form; a no leaves it as it was.
//
// The form may be gone when the answer comes: the question is over the form's
// screen and nothing else closes it, but an answer that finds no form has nothing
// to discard and must not close the screen it finds in its place.
func (m Model) discardFormAnswer(yes bool) (tea.Model, tea.Cmd) {
	switch {
	case !yes:
		return m, nil
	case m.mode == modeTheme && m.themeForm != nil:
		return m.leaveThemeEditor()
	case m.mode == modeForm && m.form != nil:
		return m.closeForm()
	}
	return m, nil
}

// discardStepAnswer is what a yes does on the second stage of a form that asks
// in two: back to the first, as esc does where nothing was typed. A form that
// is gone or is no second stage any more has nothing to go back from.
func (m Model) discardStepAnswer(yes bool) (tea.Model, tea.Cmd) {
	if !yes || m.form == nil || m.mode != modeForm || m.form.firstStage == nil {
		return m, nil
	}
	return m.backToStageOne()
}

// lockStoreAnswer is what a yes or a no does to the store.
func (m Model) lockStoreAnswer(yes bool) (tea.Model, tea.Cmd) {
	if !yes {
		m.flash = "store still unlocked"
		return m, nil
	}
	// The sitting can end while the question is open, and a lock that finds
	// nothing to lock says so rather than reporting something it did not do.
	if _, held := kv.SessionUntil(); !held {
		m.flash = "the store had already locked itself"
		return m, nil
	}
	kv.ForgetSession()
	m.flash = "store locked — U unlocks it again"
	// Hoisted so the model is read after the calls that change it, not in the
	// same expression as them: the order of those is the compiler's to choose.
	bind := tea.Batch(m.syncActive(), m.syncTiles())
	return m, bind
}
