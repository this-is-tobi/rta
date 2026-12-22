package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/recent"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Which runs are kept (recent.RecordRun): the ones a person made from a form
// of a capability they chose by name.
//
// **By name, because the form alone does not say whose values it sends.** A
// row's `u` opens a form too, on an identity a server sent and a connection the
// page was read from, and a tile's action opens one on whatever the shell could
// suggest. Offered again a day later, under a capability nobody remembers
// choosing, those are somebody else's values one key from being sent. A name
// picked in the catalogue, the search bar or the command list has nothing
// behind it but what the person then typed.
//
// So a form is marked when it is opened, and the mark goes where the form goes:
// to the form that takes its place, to the page its run answers on, and to the
// form that page's `e` opens (capForm.byName, Model.byName). Everything else
// that starts a run clears it (startRun, startConfirm, formError), so a way of
// opening one that is added later is not kept until somebody says it is.

// openByName opens c for somebody who chose it by name: as the catalogue opens
// it, or on its form when given states some of its inputs, nil when nothing
// does.
func (m Model) openByName(c plugin.Capability, given map[string]any) (tea.Model, tea.Cmd) {
	var opened tea.Model
	var cmd tea.Cmd
	if given == nil {
		opened, cmd = m.open(c)
	} else {
		m.current, m.formBehind, m.row, m.refreshPending = c, false, 0, false
		opened, cmd = m.startForm(c, given)
	}
	return reached(opened, true), cmd
}

// reached marks what was just opened with whether a name led to it: the form,
// or the page it answered on at once. Never both, since the page under a form
// is still the one `e` was pressed on, and is what esc goes back to.
func reached(opened tea.Model, byName bool) tea.Model {
	m, ok := opened.(Model)
	if !ok {
		return opened
	}
	if m.mode == modeForm && m.form != nil {
		m.form.byName = byName
	} else {
		m.byName = byName
	}
	return m
}

// runAgain runs the capability on screen another time, for the keys that ask
// its page the same thing or a little more of it. Nobody filled anything in, so
// the run is not kept, and the page is still the one it was.
func (m *Model) runAgain(values map[string]any) tea.Cmd {
	byName := m.byName
	cmd := m.startRun(m.current, values, m.lastYes)
	m.byName = byName
	return cmd
}

// startSent runs what form sent, and is the one way a run is kept.
func (m *Model) startSent(form *capForm, values map[string]any, yes bool) tea.Cmd {
	cmd := m.startRunThen(m.current, values, yes, keepRun(form, values))
	m.byName = form.byName
	return cmd
}

// keepRun is what a run sent from form does once it has worked, told which
// connection it went to: nothing, for a form nobody opened by name.
//
// Nor for a connection stated for the occasion, which has no name to be kept
// under. A run is offered again while its profile is the one in force, and
// that one never is: it would be a line in the file nobody is ever shown.
func keepRun(form *capForm, values map[string]any) func(profileName string) {
	if form == nil || !form.byName {
		return nil
	}
	c, answered := form.cap, form.answered(values)
	return func(profileName string) {
		if profileName != profile.AdHocName {
			recent.RecordRun(plugin.SurfaceTUI, c, profileName, answered)
		}
	}
}

// answered is the part of what a form sent that somebody was asked: the values
// of its own boxes, and of its first stage's. What rides along unasked
// (capForm.base) is the session's and not the person's, as the key that opens a
// kv store is.
func (cf *capForm) answered(values map[string]any) map[string]any {
	out := map[string]any{}
	for name, v := range withoutPicker(cf.cap, values) {
		if cf.asks(name) || cf.firstStage != nil && isKeyField(cf.cap, name) {
			out[name] = v
		}
	}
	return out
}
