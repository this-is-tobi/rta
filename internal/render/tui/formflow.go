package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Driving a capability's form from the model's side: which fields a form
// opens with and what seeds them, the prefill two-stage split, and what
// happens to a form on every message until it completes. The widget itself
// is capForm (form.go); this is the shell around it.

// startForm opens the input form. Prefill-capable capabilities stage it:
// identity fields first, then the remaining fields seeded with the record's
// current values — editing in place, not typing blind.
//
// prev is the last run's values, split here into the two halves that get
// treated differently (see asked/unasked). The carry half holds what no field
// can ask about and must not be dropped: a form rebuilds the value map from
// its own bindings, so `e` used to lose it — pressing `D` to turn detail off
// and then `e` to change a filter came back detailed. The shown half is what
// the boxes open on, which is what makes `e` mean "edit" rather than "type it
// all again". Opening a fresh capability passes nil and starts from its own
// defaults rather than inheriting anything from whatever ran last.
func (m Model) startForm(c plugin.Capability, prev map[string]any) (tea.Model, tea.Cmd) {
	// A Secret field's plaintext must never carry forward into a new form
	// the way an ordinary value does. withoutSecrets already exists for
	// exactly this reason on the profile-resolved seeding path (active.go);
	// this is the other path that feeds newCapForm — the one "edit inputs"
	// (`e`, dispatch.go) actually uses, with prev being m.lastValues, which
	// includes whatever a Secret field was last submitted as. Stripped
	// before carry and shown are derived, so neither this form nor a
	// Prefill-staged second one downstream can reseed it: without this, a
	// credential typed for one target reopened pre-filled — masked as dots,
	// indistinguishable from any other default — and could be silently
	// resubmitted to whatever the operator had just edited the rest of the
	// form to point at instead.
	prev = withoutSecrets(c, prev)
	carry, shown := unasked(c, prev), asked(c, prev)
	// A kv capability typed into the search bar takes its unlock pair from
	// the store session the same way a row action does (result.go), and the
	// two boxes leave the form below rather than being asked with the
	// answer already behind them.
	carry = withStoreSession(c, carry)
	keys, rest := keyFields(c)
	switch {
	case c.Prefill != nil && len(keys) > 0 && len(rest) > 0:
		// Stage one's values become stage two's base, so carrying here is
		// enough for both. No picker: these are the identity fields, and the
		// environment is asked for on the stage that has something to aim.
		// No derived marks either — this form is not final, so a value
		// dropped here would be missing from stage two's base rather than
		// re-derived (displayed's own final gate backstops the same rule).
		seed, _, _ := m.formSeed(c, shown, m.pickedProfile(c, carry))
		m.form = newCapForm(c, keys, seed, false, carry)
	case c.Prefill != nil && len(keys) == 0:
		defaults, err := prefill(c, nil)
		if err != nil {
			return m.formError(c, prev, err)
		}
		m.form = m.runForm(c, withoutSessionUnlock(c, c.Inputs, carry), over(shown, defaults), carry)
	default:
		m.form = m.runForm(c, withoutSessionUnlock(c, c.Inputs, carry), shown, carry)
	}
	m.fitForm()
	m.mode = modeForm
	return m, m.firstFocus()
}

// startFormWith opens a form for the fields base does not cover, seeded by
// Prefill when the capability offers it — the row-action edit experience.
//
// prev is what the view this action was pressed in ran with. Prefill goes on
// top of it: both describe the same form, but Prefill is about the record the
// cursor is on and prev is about the listing it was found in, so where they
// name the same input the record's own value is the more specific answer.
func (m Model) startFormWith(c plugin.Capability, base, prev map[string]any) (tea.Model, tea.Cmd) {
	// Same reason as startForm: prev is a prior run's values verbatim, which
	// includes whatever a Secret field was last submitted as, and it feeds
	// the same newCapForm that would bind it into a reopened, pre-filled box.
	prev = withoutSecrets(c, prev)
	defaults := prev
	if c.Prefill != nil && len(base) > 0 {
		d, err := prefill(c, base)
		if err != nil {
			m.refreshPending = false
			return m.formError(c, over(prev, base), err)
		}
		defaults = over(prev, d)
	}
	m.current = c
	m.form = m.runForm(c, fieldsAfter(c, base), defaults, base)
	m.form.about = formSubject{said: m.aboutCall(c, base)}
	m.fitForm()
	m.mode = modeForm
	return m, m.firstFocus()
}

// firstPositional returns the leading positional input, if there is one.
func firstPositional(c plugin.Capability) []plugin.Field {
	for _, f := range c.Inputs {
		if f.Positional {
			return []plugin.Field{f}
		}
	}
	return nil
}

// keyFields returns the required positional inputs — the identity of the
// record a Prefill-capable capability works on.
func keyFields(c plugin.Capability) (keys, rest []plugin.Field) {
	for _, f := range c.Inputs {
		if f.Positional && f.Required {
			keys = append(keys, f)
		} else {
			rest = append(rest, f)
		}
	}
	return keys, rest
}

// prefill fetches current values for a capability's editable fields.
func prefill(c plugin.Capability, base map[string]any) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.Prefill(ctx, plugin.NewRequest(base, false, false).WithSurface(plugin.SurfaceTUI))
}

// unasked returns the request values no field of c can carry back — the
// reserved inputs, which every surface sets by some means other than asking.
// "detail" is the only one today; the rule is written against the property
// rather than the name, because a second reserved input would otherwise
// reintroduce the same bug silently. The environment picker rides along too:
// it is not one of c's inputs, and startRun needs it to aim the run.
func unasked(c plugin.Capability, values map[string]any) map[string]any {
	return partition(c, values, false)
}

// asked is the other half: the values c does declare fields for, which belong
// in the boxes rather than in the carry.
//
// The two halves are treated differently because they are different things. A
// value no field can carry has to travel in `base` or it is lost outright; a
// value the form *will* ask about belongs where it can be seen and changed.
// Seeding the boxes was the half that was missing, and it cost real work:
// "edit inputs" on `s3 object list --bucket mine` came back with an empty
// bucket, and — worse, because it is silent and destructive — a row action on
// `net hosts list --file ./container/hosts` opened a removal form pointed at
// the *system* hosts file, because the box for `file` was empty and empty
// means the default.
func asked(c plugin.Capability, values map[string]any) map[string]any {
	return partition(c, values, true)
}

func partition(c plugin.Capability, values map[string]any, declared bool) map[string]any {
	if len(values) == 0 {
		return nil
	}
	isInput := make(map[string]bool, len(c.Inputs))
	for _, f := range c.Inputs {
		isInput[f.Name] = true
	}
	var out map[string]any
	for k, v := range values {
		if isInput[k] != declared {
			continue
		}
		if out == nil {
			out = map[string]any{}
		}
		out[k] = v
	}
	return out
}

// continuing is what a form should open showing when it carries on from the
// result already on screen: what that result was produced with, for the inputs
// the capability it is about to run actually declares.
//
// Restricted to one namespace, which is a rule rather than an observation
// about today's action table: a row action reaches another capability of the
// same plugin (`net hosts list` → `net hosts rm`), where an input of the same
// name is the same thing by the convention config resolution already relies
// on. Across plugins it would be a guess, and a guess that pre-fills a
// destructive form is not a guess to make.
//
// Read before m.current moves, so "where this came from" is still the view on
// screen rather than the capability about to replace it.
//
// What the checkout gave the result is part of it (checkoutGave), under what a person
// did. Nothing else that nobody typed is: the configuration and the defaults answer the
// next call as they answered this one, and the checkout does not.
func (m Model) continuing(c plugin.Capability) map[string]any {
	if m.current.ID == "" || plugin.Namespace(c.ID) != plugin.Namespace(m.current.ID) {
		return nil
	}
	producedWith := m.lastValues
	if m.result.cap.ID == m.current.ID {
		producedWith = over(m.result.checkout, producedWith)
	}
	return asked(c, producedWith)
}

// over returns base with top's entries laid on it, without touching either.
func over(base, top map[string]any) map[string]any {
	if len(top) == 0 {
		return base
	}
	out := make(map[string]any, len(base)+len(top))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range top {
		out[k] = v
	}
	return out
}

// fieldsAfter returns the capability inputs not already covered by base.
func fieldsAfter(c plugin.Capability, base map[string]any) []plugin.Field {
	var out []plugin.Field
	for _, f := range c.Inputs {
		if _, ok := base[f.Name]; !ok {
			out = append(out, f)
		}
	}
	return out
}

// fitForm sizes the embedded huh form to the panel frame.
//
// The height is the important half. A form is as tall as the capability has
// inputs — `kv set` asks eight questions — and a terminal is as tall as it
// is; without a bound the last fields render off-screen. Given a height, the
// form scrolls inside it instead (boxRows), so every field stays reachable on a
// laptop with a split terminal.
// formWidth is how wide a form may be in a terminal of the given width.
//
// It used to be `min(width-6, 80)`, with the comment "80 is plenty on wide
// screens". It is not: on a 190-column terminal that left the form using
// under half the pane, and a one-sentence field description — "which Secret
// and key, as <secret>/<key> — tab completes; listing keys reads the Secret
// from the coordinate's namespace" — broke across two lines with the rest of
// the window empty beside it. The wrap read as a layout bug because it was
// one: the text was fitted to a bound that had nothing to do with the space
// available.
//
// **Bounded rather than unbounded, though**, because "use the whole terminal"
// is the other way to get this wrong. Measure is a readability property, not
// a space-filling one: past roughly 120 characters the eye loses its place
// returning to the start of the next line, and a form stretched across a
// 240-column terminal puts a field's label and its input at opposite ends of
// the desk. So this takes the room it is given, up to the point where more
// room stops being an improvement.
//
// The 6 is the panel's border and padding, which the form does not own.
func formWidth(width int) int {
	// The upper end of comfortable measure for technical prose. Wider is
	// harder to read, not easier.
	const maxMeasure = 120
	return min(width-6, maxMeasure)
}

func (m *Model) fitForm() {
	if m.form == nil {
		return
	}
	m.form.noColor = m.noColor
	if m.width > 0 {
		m.form.form = m.form.form.WithWidth(formWidth(m.width))
	}
	if m.height > 0 {
		m.form.layout.rows = m.formRows(modeForm)
	}
}

// formRows is how tall the form of a screen is drawn: what its panel holds, less
// what stands over the boxes (overBoxes). huh draws neither help nor errors of its
// own here, so what it is given is what the fields get.
//
// Six at least: it keeps a very short terminal usable rather than empty.
func (m Model) formRows(screen mode) int {
	rows := m.panelRows(screen)
	if strip := m.overBoxes(screen); strip != "" {
		rows -= lipgloss.Height(strip) + 1
	}
	return max(rows, 6)
}

// panelRows is what the panel of a form holds: the window less its two borders,
// the blank line under the top one, and the bar.
//
// Measured without the flash, as the result's pane is (fitResult): it is gone with
// the next key, and the row it takes is the blank one (formPanel).
func (m Model) panelRows(screen mode) int {
	m.flash = ""
	return m.height - 3 - lipgloss.Height(m.footerFor(screen))
}

// fitForms keeps the form on screen, a picker's and the palette's too, as tall as
// the room its bar leaves. After every message, for fitResult's reason: the bar is
// a line or two, by the box the cursor is in, and a form sized for the taller of the
// two kept a blank row over the shorter.
func (m Model) fitForms() (Model, tea.Cmd) {
	if m.height <= 0 {
		return m, nil
	}
	switch {
	case m.mode == modeForm && m.form != nil && m.form.layout.rows != m.formRows(modeForm):
		m.fitForm()
	case m.mode == modePick && m.pick != nil && m.pick.rows != m.formRows(modePick):
		m.fitPick()
		return m, redraw(m.pick.form)
	case m.mode == modeTheme && m.themePick != nil && m.themePick.rows != m.formRows(modeTheme):
		m.fitThemeForm()
		return m, redraw(m.themePick.form)
	case m.mode == modeTheme && m.themePick == nil && m.themeForm != nil && m.themeForm.layout.rows != m.formRows(modeTheme):
		m.fitThemeForm()
	}
	return m, nil
}

// redraw lays a form out at the height it was just given. huh puts the box the
// cursor is in on its pane as it answers a message, and not as it is given a
// height, so a form that lost a row kept that box under its last one until the
// next key.
func redraw(f *huh.Form) tea.Cmd {
	_, cmd := f.Update(nil)
	return cmd
}

// formError surfaces a staging failure (e.g. unknown id) as a result pane:
// why the form of c on values never opened. Those are what `e` opens it on
// again, where the values of the screen before it, which c was never given,
// named another record.
func (m Model) formError(c plugin.Capability, values map[string]any, err error) (tea.Model, tea.Cmd) {
	m.form, m.byName = nil, false
	m.current = c
	m.refusedInPlace(c, values)
	m.lastValues, m.lastYes = values, false
	m.result = resultMsg{cap: c, err: view.AsError(err, c.ID+".failed"), unsent: true, asked: askedFor(c, values)}
	m.mode = modeResult
	m.renderResult()
	m.viewport.GotoTop()
	return m, nil
}

// updateForm drives the embedded huh form and dispatches on completion.
func (m Model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.form == nil {
		m.mode = modeBrowse
		return m, nil
	}
	if name, ok := m.focusedInput(); ok {
		m.form.retype(name, msg)
		msg = pastedLine(msg)
	}
	if offTheList(m.form.form, msg) {
		return m, nil
	}
	if onFromNothing(m.form.form, msg) {
		m.form.letGo(m.form.layout.focused(m.form.form))
		m.guide("the filter found nothing, and the answer is as it was")
		return m.afterFormUpdate(nil)
	}
	if f, answered := m.form.layout.leave(m.form.form, msg); answered {
		m.form.form = f
		return m.afterFormUpdate(nil)
	}
	model, cmd := m.form.form.Update(msg)
	if f, ok := model.(*huh.Form); ok {
		m.form.form = f
	}
	return m.afterFormUpdate(cmd)
}

// afterFormUpdate dispatches on the form's state after it was driven
// forward by one message — a real keypress from updateForm, or several
// synthetic ones from fastSubmitForm. Split out so both land on the same
// completion logic rather than the fast path needing its own copy of it.
func (m Model) afterFormUpdate(cmd tea.Cmd) (tea.Model, tea.Cmd) {
	m.form.choose()
	m.form.stillRefused()
	// Before the completion dispatch: a picker that moved re-seeds the form
	// on the environment it now names (reseedOnPickerMove), and the old
	// form's pending commands die with it.
	if nm, c, rebuilt := m.reseedOnPickerMove(); rebuilt {
		return nm, c
	}
	// And the connection editor on the plugin it is about, which decides the
	// `set:` boxes below it exactly as the picker decides the run form's.
	if nm, c, rebuilt := m.reseedOnConnPluginChange(); rebuilt {
		return nm, c
	}
	switch m.form.form.State {
	case huh.StateCompleted:
		if m.form.adHocFrom != nil {
			return m.saveAdHocForm()
		}
		if m.form.configTarget != "" {
			return m.saveConfigForm()
		}
		if m.form.allowTarget != "" {
			return m.saveAllowForm()
		}
		if m.form.credentialEditing {
			return m.saveCredentialForm()
		}
		if m.form.connEditing {
			return m.saveConnForm()
		}
		if m.form.profileEditing {
			return m.saveProfileForm()
		}
		if !m.form.final {
			// Identity collected: fetch current values and open the edit
			// stage seeded with them. A fast-submitted first stage stops
			// here rather than driving the second stage too — its fields
			// are not on screen yet to have current values worth accepting.
			base := m.form.values()
			defaults, err := prefill(m.current, base)
			if err != nil {
				if nm, cmd, ok := m.refusedAtStageOne(err, base); ok {
					return nm, cmd
				}
				byName := m.form.byName
				nm, cmd := m.formError(m.current, base, err)
				return reached(nm, byName), cmd
			}
			// The first write makes the store, and when nothing has chosen its
			// lock it is asked here, after the key and before the value, where
			// a terminal asks it (newStoreDialog).
			if m.current.ID == kvSet && kv.LockUnchosen() {
				m.newStore = &newStoreAsk{base: base, defaults: defaults}
				return m.openDialog(newStoreDialog()), nil
			}
			return m.stageTwo(base, defaults)
		}
		// Kept until the run answers, so that its refusal of one of these
		// boxes is answered on them (reopenOn). Each start is a statement of
		// its own: it changes m, and the order in which one expression reads m
		// and calls what changes it is not Go's to promise.
		sub := m.submitting()
		values, verr := sub.form.lastsAWhile(sub.values)
		if verr != nil {
			if nm, cmd, ok := m.reopenOn(sub, m.current, verr); ok {
				return nm, cmd
			}
			return m.formError(m.current, values, verr)
		}
		if nm, cmd, held := m.outOfView(values); held {
			return nm, cmd
		}
		if nm, cmd, opened := m.showsFirst(values); opened {
			return nm, cmd
		}
		m.form = nil
		if m.current.Safety == plugin.Destructive {
			// The form collected the inputs; the confirmation screen shows
			// what the call would do with them and takes the consent. Fast
			// submit lands there too — racing through a form is a way to
			// accept its defaults, never a way past the gate.
			cmd := m.startConfirm(m.current, values)
			m.byName = sub.form.byName
			return m.sent(sub, cmd)
		}
		m.lastValues, m.lastYes = values, false
		cmd := m.startSent(sub.form, values, false)
		return m.sent(sub, cmd)
	case huh.StateAborted:
		return m.closeForm()
	}
	return m, cmd
}

// fastSubmitForm accepts whatever is currently bound across every
// remaining field, exactly as pressing enter on each in turn would, or goes to
// the first field of the form that is not acceptable, wherever the cursor is.
func (m Model) fastSubmitForm() (tea.Model, tea.Cmd) {
	if m.form == nil {
		return m, nil
	}
	// A filter being typed is let go first, and the answer it leaves is on the screen
	// before it is sent: a filter that found nothing hid the one that stands, and one
	// that found another environment has yet to put it in the boxes.
	if m.form.letGo(m.form.layout.focused(m.form.form)) {
		m.guide("the filter found nothing, and the answer is as it was — ctrl+s sends it")
		return m.afterFormUpdate(nil)
	}
	m.form.choose()
	if next, cmd, rebuilt := m.reseedOnPickerMove(); rebuilt {
		if nm, ok := next.(Model); ok && nm.form != nil {
			nm.guide("on " + strings.Trim(nm.form.builtOn, "— ") + " now — look over the boxes, then ctrl+s sends them")
			next = nm
		}
		return next, cmd
	}
	if first := m.form.layout.check(m.form.form); first >= 0 {
		m.form.form, _ = m.form.layout.goTo(m.form.form, first)
	} else {
		m.form.form = advanceFormBySyntheticEnter(m.form.form)
	}
	return m.afterFormUpdate(nil)
}

// stageTwo opens the second stage of the form on screen, the one its first
// stage's answers (base) chose, seeded with the record's current values
// (defaults) under whatever a refusal of the key carried back.
func (m Model) stageTwo(base, defaults map[string]any) (tea.Model, tea.Cmd) {
	keys, rest := keyFields(m.current)
	next := m.runForm(m.current, rest, over(defaults, m.form.secondAnswers), base)
	next.inherit(m.form)
	next.about = formSubject{said: aboutStage(keys, base)}
	next.firstStage = &firstStage{carry: m.form.base, answers: base, about: m.form.about, touched: m.form.touched()}
	// Answers carried back from a refusal of the key are this step's
	// own, so going back from it asks before they are lost.
	next.stepEdited = len(m.form.secondAnswers) > 0
	m.form = next
	m.fitForm()
	return m, m.form.form.Init()
}

// backToStageOne is esc on the second stage of a form that asks in two (the
// record's identity, then its contents seeded with what it holds): the first
// stage again, with its answer in its box, instead of the whole form closing on
// somebody who typed the wrong key and wanted another. The second stage's boxes
// are forgotten, which discardFormDialog's step variant asks about first when
// something was typed in them.
//
// A secret answered on the first stage is not put back: it is the one value
// that never reseeds a form (startForm), and it is asked again.
func (m Model) backToStageOne() (tea.Model, tea.Cmd) {
	m.form = m.stageOne(m.form, m.form.firstStage)
	m.fitForm()
	return m, m.firstFocus()
}

// stageOne is the first stage of was's two, built again from back: its answer in
// its box, and the screen it was on.
func (m Model) stageOne(was *capForm, back *firstStage) *capForm {
	c := was.cap
	keys, _ := keyFields(c)
	answered := withoutSecrets(c, asked(c, back.answers))
	seed, _, _ := m.formSeed(c, answered, m.pickedProfile(c, back.carry))
	first := newCapForm(c, keys, seed, false, back.carry)
	first.fromResult, first.byName = was.fromResult, was.byName
	first.about = back.about
	first.edited = back.touched
	return first
}

// clearPickerFilter answers esc for a picker of a form whose filter is in
// force (clearFilter), and the form stays where it is. So does the answer: of a filter
// being typed the one it was opened on, and of one that was kept the one it left.
func (m Model) clearPickerFilter() (tea.Model, tea.Cmd) {
	at := m.form.layout.focused(m.form.form)
	m.form.form = clearFilter(m.form.form)
	m.form.answerAt(at, m.form.stood[m.form.fields[at].Name])
	return m.afterFormUpdate(nil)
}

// clearFilter answers esc for a picker whose filter is in force: the filter
// goes and the list is whole again. Every screen that is a picker asks it
// before it closes on esc — a form's boxes, and the add, copy and theme-owner
// pickers — the way a combobox closes its popup before the dialog around it.
//
// huh takes two presses for that, one to close the filter box and keep what it
// narrowed to and a second to drop the narrowing. The first only matters to
// somebody who wants to walk a short list with j and k, and the arrows work
// while the box is open, so esc here means what the footer says it means in one
// press (clear filter) and the key after it is the one that cancels.
func clearFilter(f *huh.Form) *huh.Form {
	esc := tea.KeyPressMsg{Code: tea.KeyEscape}
	for range 2 {
		f = settleForm(f, esc)
		if !filterHoldsEsc(f) {
			break
		}
	}
	return f
}

// formView frames the input form in an accent panel.
func (m Model) formView() string {
	if m.form == nil {
		return ""
	}
	footer := m.footerFor(modeForm)
	// The panel takes the whole screen minus the footer, so the frame is a
	// guarantee and not an estimate: the form scrolls inside it, and nothing
	// can render past the last row whatever the field mix turns out to cost.
	head := capHead(m.current)
	head.Right = m.formRight()
	if about := m.formAbout(); about != "" {
		head.Note = about
	}
	form := m.form.form.View()
	if strip := m.shownStrip(); strip != "" {
		form = strip + "\n\n" + form
		head.Widest = true
	}
	head.Foot = m.form.layout.legend(footRoom(m.width))
	return m.formPanel(head, m.recordCut(), form, footer)
}

// recordCut is the record the form is about where the title has room for a part of it, and
// "" where it holds the whole. The two ends the title keeps tell the records of a list
// apart, and do not say which one the call is about to change.
//
// "" on a form that says all of it over its boxes (shown) as well, which is laid out by the
// widest count of a letter: a record cut by any other is several rows here on some terminal.
func (m Model) recordCut() string {
	whole := m.form.about.whole()
	if whole == "" || len(m.form.shown) > 0 || m.formAbout() == whole {
		return ""
	}
	return theme.Subtle.Render(m.form.about.in(m.width - 4))
}

// formPanel frames a form over its bar, under a line where there is room for one: over,
// or a blank one. A flash that takes the bar to a second line takes a blank row at the
// form's foot, so that no box moves for it, and the one over the form where there is none:
// never the form's last box, which is the one it can be about.
func (m Model) formPanel(head panelHead, over, form, footer string) string {
	bar := lipgloss.Height(footer)
	rows := lipgloss.Height(form)
	if m.formLead(rows, bar, strings.HasSuffix(form, "\n")) > 0 {
		form = over + "\n" + form
	}
	return panel(head, form, m.width, m.height-bar, true) + "\n" + footer
}

// formLead is how many rows formPanel puts over a form of rows on a bar of bar.
// spare says that the form's last row is a blank one, which the panel leaves out when
// it is a row too many.
func (m Model) formLead(rows, bar int, spare bool) int {
	if m.height <= 0 || spare || rows+3 <= m.height-bar {
		return 1
	}
	return 0
}

// formRight is the right of the form's head: what class of call this is when it
// is above a read, in the word the permission column and the result's meta line
// use, and how far down the form the cursor is.
//
// The title carries only a glyph for a write, which says nothing to somebody who
// has not learned it, and a form of a dozen boxes scrolls inside its frame with
// no mark of where it ends. Both are the form's to say before the last box, since
// that is when the call runs.
func (m Model) formRight() string {
	var parts []string
	if s := m.current.Safety; s != plugin.Read && s != "" {
		parts = append(parts, string(s))
	}
	if at := m.form.layout.position(m.form.form); at != "" {
		parts = append(parts, at)
	}
	return strings.Join(parts, " · ")
}

// aboutStage is what the second stage of a form says the first chose: each
// identity box and its answer, `key mykey`. The page the value is typed into
// otherwise names nothing of the record it is for, and the only way to find out
// was to cancel and begin again.
//
// A secret is left out. Its box was masked so it would not be on screen, and a
// title is the one line that is always drawn. A name that does not read as itself is
// quoted: a box can be answered by a paste, and one with a line break in it was cut there
// and read as another's.
func aboutStage(keys []plugin.Field, answers map[string]any) string {
	var parts []string
	for _, f := range keys {
		if f.Type == plugin.Secret || f.Type == plugin.SecretSlice {
			continue
		}
		if v, ok := answers[f.Name]; ok {
			parts = append(parts, fieldTitle(f.Name)+" "+textclean.Name(seedString(v)))
		}
	}
	return strings.Join(parts, " · ")
}

// formAbout is what the panel's title says in place of the capability's
// summary: the parked call an allow form answers or the record a key was pressed on
// (set when it opened, since neither changes under it), or whom a lock form is about,
// which follows its boxes (aboutLock).
//
// In the cells the title has for it, beside the name of the capability and what is on the
// right of the head.
func (m Model) formAbout() string {
	if m.form.about != (formSubject{}) {
		room, _ := nameRoom(m.width, m.formRight())
		room -= measure.Width(capHead(m.current).Title) + 2
		if len(m.form.shown) > 0 {
			return textclean.CutCells(terminalText(m.form.about.said), room)
		}
		return m.form.about.in(room)
	}
	if m.current.ID == lockCapability {
		return aboutLock(m.form)
	}
	return ""
}

// liveTick arms the refresh of a live result, which stops being re-run in place
// while another screen is up (the tick that finds the mode changed ends its
// chain), and that of the catalogue. A new chain, so the one left running is the
// only one in force.
func (m *Model) liveTick() tea.Cmd {
	return m.tickIn(tileRefreshInterval)
}

// tickIn is that chain with its first tick after d.
func (m *Model) tickIn(d time.Duration) tea.Cmd {
	m.tickGen++
	gen := m.tickGen
	return tea.Tick(d, func(time.Time) tea.Msg { return tickMsg{gen: gen} })
}

// closeForm dismisses the current form: back to the result it was opened from
// by `e`, the actionable view it was opened from, or the origin.
func (m Model) closeForm() (tea.Model, tea.Cmd) {
	// The form that asks for an ad hoc connection was opened from a run form,
	// and leaving it is going back to that one, not out of the run.
	if m.form != nil && m.form.adHocFrom != nil {
		return m.leaveAdHocForm()
	}
	resume := m.form != nil && m.form.fromResult && (m.result.view != nil || m.result.err != nil)
	m.form = nil
	m.refreshPending, m.subjectGone = false, false
	// The result `e` was pressed on, still held: shown again as it was, the error
	// of a run that failed included, rather than re-run (reopenTop) or left for
	// the dashboard.
	if resume {
		m.mode = modeResult
		m.renderResult()
		if m.current.Live {
			return m, m.liveTick()
		}
		return m, nil
	}
	if len(m.trail) > 0 {
		return m.reopenTop()
	}
	return m.closeToOrigin()
}
