package tui

import (
	"strconv"

	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A picker: one choice between labelled values, asked over the screen it was
// opened from — which of several values to copy (copypick.go), which
// connection a tile being added is about (addpick.go), which order a result's
// table is read in (sort.go), which of a table's columns are shown
// (columnpick.go). What is asked and what
// the answer does belong to the kind. The rest is one screen: the form, its
// keys, its frame, its bar and where cancelling goes back to. The two kinds
// used to be two copies of it, alike line for line, and a third would have
// been a third copy.

// pickKind is what a picker asks, and so what its answer does.
type pickKind int

const (
	// pickCopy asks which of several values goes to the clipboard.
	pickCopy pickKind = iota
	// pickTile asks which connection a tile being added is about.
	pickTile
	// pickSort asks which order a result's table is read in (sort.go).
	pickSort
	// pickColumns asks which of a table's columns are shown (columnpick.go):
	// the one picker of any number of its answers.
	pickColumns
)

// verb is what enter does on the picker, as its bar says it.
func (k pickKind) verb() string {
	switch k {
	case pickTile:
		return "add"
	case pickSort:
		return "sort"
	case pickColumns:
		return "show"
	}
	return "copy"
}

// noun is how the help overlay names the picker.
func (k pickKind) noun() string {
	switch k {
	case pickTile:
		return "add picker"
	case pickSort:
		return "sort picker"
	case pickColumns:
		return "column picker"
	}
	return "copy picker"
}

// pickOption is one answer a picker offers: what its row reads, and the value
// choosing it gives.
type pickOption struct{ label, value string }

// pickForm is a picker open on screen.
type pickForm struct {
	kind  pickKind
	form  *huh.Form
	value string
	// values are the answers of a picker of any number of them
	// (newPickManyForm), and section the key of the section whose table they
	// are the columns of: a result's tables are told apart by it (tablesOf).
	// drawn are the columns the pane drew when the picker opened, which is
	// what a tick is read against (chooseColumns): kept, and not read again
	// at the answer, since a pane resized under the picker draws others.
	values  []string
	section string
	drawn   []string
	// copies are what the rows of a record's copy picker copy (startRecordPick),
	// each answer being the index of one: two fields can hold the same text, and
	// the footer says which was copied. nil on a picker whose answers are the
	// values themselves.
	copies []recordCopy
	// list is the picker of any number of answers, kept to be sized to the
	// pane at every fit (wholeList).
	list *wholeList
	// rows is the height the form was last given (fitForms).
	rows int
	// cap is whose result or tile the choice is about, for the panel head —
	// not read off m.current, which a picker opened over a tile never touched.
	cap plugin.Capability
	// returnTo is where cancelling goes back to: the screen the picker was
	// opened over. Where an answer goes is the kind's — a tile lands on the
	// dashboard, with the new tile selected.
	returnTo mode
}

// newPickForm is a picker asking title of options, highlighted on value.
func newPickForm(kind pickKind, title, value string, options []pickOption, cap plugin.Capability, returnTo mode) *pickForm {
	p := &pickForm{kind: kind, value: value, cap: cap, returnTo: returnTo}
	opts := make([]huh.Option[string], len(options))
	for i, o := range options {
		opts[i] = huh.NewOption(o.label, o.value)
	}
	p.form = huh.NewForm(huh.NewGroup(
		huh.NewSelect[string]().
			Title(title).
			Options(opts...).
			Value(&p.value),
	)).WithTheme(formTheme()).WithShowHelp(false).WithShowErrors(false)
	return p
}

// newPickManyForm is a picker asking title of options, any number of them,
// ticked on values: what a person picks some of, where newPickForm's is one.
func newPickManyForm(kind pickKind, title string, values []string, options []pickOption, cap plugin.Capability, returnTo mode) *pickForm {
	p := &pickForm{kind: kind, values: values, cap: cap, returnTo: returnTo}
	opts := make([]huh.Option[string], len(options))
	for i, o := range options {
		opts[i] = huh.NewOption(o.label, o.value)
	}
	field := huh.NewMultiSelect[string]().
		Title(title).
		Options(opts...).
		Value(&p.values)
	p.list = &wholeList{field: field, title: title, options: len(opts)}
	p.form = huh.NewForm(huh.NewGroup(field)).
		WithTheme(formTheme()).WithShowHelp(false).WithShowErrors(false)
	return p
}

// wholeList is a multi-select and what it was built from, kept to size it:
// huh tells none of it back once the field exists.
type wholeList struct {
	field   *huh.MultiSelect[string]
	title   string
	options int
}

// fit sizes the list to show every option it has at width, under its title.
//
// huh does not: a multi-select given no height is sized as its options less
// what its title takes (updateViewportSize, in charm.land/huh/v2's
// field_multiselect.go), so a list under a title showed all but one of its
// options, one fewer again for every line the title wrapped to, and nothing on
// screen said the list went on. huh.Select sizes itself right and needs none of
// this.
//
// The height huh takes is the whole field's, so the title is measured as huh
// draws it: in the field's style, wrapped at its width less its frame, on the
// characters huh breaks a line at (its wrap.go). No size depends on the
// background. A pane with less room cuts the field to what it has
// (huh.Group.WithHeight), and the list scrolls under the cursor as huh's does.
//
// Measured at every fit and not once when the picker is built: the group only
// ever lowers a field's height, so a list cut on a short pane stayed cut when
// the pane grew back.
func (l wholeList) fit(width int, th huh.Theme) {
	st := th.Theme(false).Focused
	title := st.Title.Render(lipgloss.Wrap(l.title, width-st.Base.GetHorizontalFrameSize(), ",.-; "))
	l.field.Height(l.options + lipgloss.Height(title))
}

// openPick puts p on screen.
func (m Model) openPick(p *pickForm) (tea.Model, tea.Cmd) {
	m.pick = p
	m.mode = modePick
	m.fitPick()
	return m, p.form.Init()
}

// fitPick sizes the embedded huh form to the panel frame, mirroring
// fitForm/fitThemeForm.
func (m *Model) fitPick() {
	if m.pick == nil {
		return
	}
	if m.width > 0 {
		m.pick.form = m.pick.form.WithWidth(formWidth(m.width))
		// Before the height, which cuts a list taller than the pane.
		if m.pick.list != nil {
			m.pick.list.fit(formWidth(m.width), formTheme())
		}
	}
	if m.height > 0 {
		m.pick.rows = m.formRows(modePick)
		m.pick.form = m.pick.form.WithHeight(m.pick.rows)
	}
}

// updatePick drives the embedded huh form and hands off to afterPickUpdate,
// the drive-then-dispatch shape every form-driven mode shares.
func (m Model) updatePick(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.pick == nil {
		m.mode = modeDashboard
		return m, nil
	}
	if offTheList(m.pick.form, msg) {
		return m, nil
	}
	model, cmd := m.pick.form.Update(msg)
	if f, ok := model.(*huh.Form); ok {
		m.pick.form = f
	}
	return m.afterPickUpdate(cmd)
}

// afterPickUpdate dispatches on the form's state after it was driven forward
// by one message — a real keypress from updatePick, or several synthetic ones
// from fastSubmitPick — the same either way. Split out for the same reason
// afterFormUpdate/afterThemeFormUpdate are: a fast path can drive the form
// ahead of the normal per-keypress loop and still land on the one place
// completion is handled.
func (m Model) afterPickUpdate(cmd tea.Cmd) (tea.Model, tea.Cmd) {
	switch m.pick.form.State {
	case huh.StateCompleted:
		return m.confirmPick()
	case huh.StateAborted:
		return m.closePick()
	}
	return m, cmd
}

// fastSubmitPick accepts the highlighted answer: shift+enter means the same as
// enter on a single-field form, wired so the shortcut means one thing on every
// form-shaped screen rather than a set someone has to learn.
func (m Model) fastSubmitPick() (tea.Model, tea.Cmd) {
	if m.pick == nil {
		return m, nil
	}
	m.pick.form = advanceFormBySyntheticEnter(m.pick.form)
	return m.afterPickUpdate(nil)
}

// confirmPick does what the answer is for.
func (m Model) confirmPick() (tea.Model, tea.Cmd) {
	p := *m.pick
	switch p.kind {
	case pickTile:
		m.pick = nil
		return m.addTile(p.cap, p.value)
	case pickSort:
		next, cmd := m.closePick()
		return next.(Model).sortResult(orderOfPick(p.value)), cmd
	case pickColumns:
		next, cmd := m.closePick()
		return next.(Model).chooseColumns(p.section, p.values, p.drawn), cmd
	}
	next, cmd := m.closePick()
	if p.copies != nil {
		i, err := strconv.Atoi(p.value)
		if err != nil || i < 0 || i >= len(p.copies) {
			return next, cmd
		}
		return next, tea.Batch(cmd, p.copies[i].send)
	}
	return next, tea.Batch(cmd, copyInBackground(p.value, copiedValue))
}

// closePick dismisses the picker without doing anything, back to the screen it
// was opened over — restarting tile refresh when that is the dashboard, the
// same way closeToOrigin does for every other screen that can return there.
// Refresh is already paused while a picker is open: the tick handler only
// re-arms itself while m.mode == modeDashboard (tui.go), so a tile's values
// cannot change out from under a choice mid-pick.
func (m Model) closePick() (tea.Model, tea.Cmd) {
	returnTo := m.pick.returnTo
	m.pick = nil
	m.mode = returnTo
	if returnTo == modeDashboard {
		m.tickGen++
		return m, refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor)
	}
	return m, nil
}

// pickKeys are the picker's own keys, ahead of the form: esc clears a filter
// before it cancels, the way a combobox closes its popup before the dialog
// around it.
func (m Model) pickKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	switch msg.String() {
	case "esc":
		if m.pick != nil && filterHoldsEsc(m.pick.form) {
			m.pick.form = clearFilter(m.pick.form)
			return m, nil, true
		}
		nm, cmd := m.closePick()
		return nm, cmd, true
	case "ctrl+c":
		return m.quit()
	case "shift+enter", "alt+enter", "ctrl+s":
		nm, cmd := m.fastSubmitPick()
		return nm, cmd, true
	}
	return m, nil, false
}

// pickView frames the picker under the capability's own head, the way formView
// frames a capForm, so the choice reads as part of the result or the
// capability it is about rather than a screen of its own.
func (m Model) pickView() string {
	if m.pick == nil {
		return ""
	}
	footer := m.footerFor(modePick)
	return m.formPanel(capHead(m.pick.cap), "", m.pick.form.View(), footer)
}
