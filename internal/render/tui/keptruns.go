package tui

import (
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/recent"
	"github.com/this-is-tobi/rta/internal/render/measure"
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
// behind it but what the person then typed, and a tile that asks has what they
// wrote in its entry.
//
// So a form is marked when it is opened, and the mark goes where the form goes:
// to the form that takes its place, to the page its run answers on, and to the
// form that page's `e` opens (capForm.byName, Model.byName). Everything else
// that starts a run clears it (startRun, startConfirm, formError), so a way of
// opening one that is added later is not kept until somebody says it is.
//
// They come back in the command list, each as its capability's form filled in
// (recentCommands).

// openByName opens c for somebody who chose it by name: as the catalogue opens
// it, or on its form when given states some of its inputs, nil when nothing
// does.
func (m Model) openByName(c plugin.Capability, given map[string]any) (tea.Model, tea.Cmd) {
	var opened tea.Model
	var cmd tea.Cmd
	if given == nil {
		opened, cmd = m.open(c)
	} else {
		m.current, m.formBehind, m.refreshPending = c, false, false
		m.toFirstRow()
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
// its page the same thing. Nobody filled anything in, so the run is not kept, and
// the page is still the one it was, with the rows it had.
func (m *Model) runAgain(values map[string]any) tea.Cmd {
	return m.runForRows(values, m.rowsAgain(values))
}

// runForRows is runAgain for a number of rows, which may be more than the page had.
func (m *Model) runForRows(values map[string]any, rows paneRows) tea.Cmd {
	byName := m.byName
	cmd := m.startRunThen(m.current, values, m.lastYes, rows, nil)
	m.byName = byName
	return cmd
}

// startSent runs what form sent, and is the one way a run is kept.
func (m *Model) startSent(form *capForm, values map[string]any, yes bool) tea.Cmd {
	cmd := m.startRunThen(m.current, values, yes, m.rowsFor(m.current, values), keepRun(form, values))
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

// recentShown is how many runs the command list shows before anything is typed:
// the ones somebody is likely back for, in a list that is mostly other things.
const recentShown = 5

// recentCommands are the runs kept that a call could repeat now, newest first.
// Read from the file each time the list opens, so a run forgotten there is gone
// from here, and one made in another terminal is here.
func (m Model) recentCommands() []command {
	var out []command
	for _, r := range recent.Runs(m.reg.Capability) {
		c, ok := m.reg.Capability(r.Capability)
		if !ok || !m.offersRun(c, r.Profile, r.Values) {
			continue
		}
		detail := runText(c, r.Values) + runWhere(r.Profile)
		// Found by what it was given as well as by what finds its capability.
		found := itemOf(c)
		found.Summary = detail + " " + found.Summary
		out = append(out, command{
			kind: commandRecent, label: c.ID, detail: detail, source: sourceRecent, safety: c.Safety,
			place: placeRecent, cap: c, values: r.Values, profile: r.Profile, item: found,
		})
	}
	return out
}

// runText is what a run was given, each as its box holds it and in the order
// the form asks: the call's own inputs, and the connection's after them, where a
// line cut short loses the port and not what was asked for.
func runText(c plugin.Capability, values map[string]any) string {
	fields, _ := blocked(c, c.Inputs)
	var given []typedInput
	for _, f := range fields {
		if v, ok := values[f.Name]; ok {
			given = append(given, typedInput{field: f, text: seedString(v)})
		}
	}
	return inputsText(given)
}

// runWhere is the end of a run's detail, the connection it went to, and nothing
// for the base configuration.
func runWhere(profileName string) string {
	if profileName == "" {
		return ""
	}
	return " · on " + profileName
}

// runDetail is a run's detail in room cells: what it was given is cut, and
// where it went is not, unless there is room for little else.
func runDetail(run command, room int) string {
	where := runWhere(run.profile)
	given := strings.TrimSuffix(run.detail, where)
	if left := room - measure.Width(where); left >= minGiven {
		return measure.Truncate(given, left, "…") + where
	}
	return run.detail
}

// minGiven is the fewest cells of what a run was given that say anything.
const minGiven = 8

// offersRun reports whether a run of c with values, made on profileName, is one
// to offer now: its connection is the one in force, and its form would still
// ask for something it was given. An open kv store answers the boxes that open
// it, and a run given nothing else would be a form with no box.
func (m Model) offersRun(c plugin.Capability, profileName string, values map[string]any) bool {
	asked := withoutSessionUnlock(c, c.Inputs, withStoreSession(c, nil))
	return slices.ContainsFunc(asked, func(f plugin.Field) bool { return values[f.Name] != nil }) &&
		m.inForce(c, profileName)
}

// inForce reports whether profileName is the connection a call of c would go to
// with none named: "" for the base configuration, which is it while nothing is
// switched on and wherever what is on says nothing about the plugin.
//
// **A run is a statement about the connection it was made on.** A schema typed
// under staging, offered while production is on, is one key from being asked of
// production, on a form that looks right because somebody filled it in. So it
// is held to the name, and to the live selection rather than to the one the
// last refresh saw.
//
// An instance is in force with its environment, since the switch names no
// instance and a run through one could otherwise never come back; the form
// opens on that instance and says so. What cannot be read or cannot be used is
// in force for nothing.
func (m Model) inForce(c plugin.Capability, profileName string) bool {
	active := profile.Active()
	if active == "" || !plugin.Profilable(c) {
		return profileName == ""
	}
	cfg, err := config.LoadFile()
	if err != nil {
		return false
	}
	if profileName != "" {
		_, here, _ := m.environmentRefs(cfg, c)
		return slices.Contains(here, profileName)
	}
	covers, _, verr := profile.Ambient(cfg, c, active, m.installed())
	return verr == nil && covers == ""
}

// formOf is what the form of a run opens on: what it was given, on the
// connection it went to.
func formOf(run command) map[string]any {
	values := maps.Clone(run.values)
	if run.profile != "" {
		values[profileInput] = run.profile
	}
	return values
}
