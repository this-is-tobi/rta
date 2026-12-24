package tui

import (
	"cmp"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Where the answer on a page came from, which nothing else on the page says: the header
// that names the environment is the dashboard's.

// callPlace is where a call is made: whose answer it asks for, and what settled that.
type callPlace struct {
	// pick is what the picker of its form named, and picked whether it was answered at
	// all, which "" does not tell (pickOf).
	pick   string
	picked bool
	// on is the environment that was switched on, "" for none and for one that states
	// nothing of the plugin.
	on string
	// of is whose answer it is, by the rule a tile's is told by: a call made where it is
	// another one is not answered by the same.
	of subject
	// forwards says the connection is reached by a forward that is opened for the call.
	forwards bool
}

// callPlaceOf is where a call of c is made with that pick and with the environment on
// switched on, by the config as it stands.
//
// A connection stated for this session alone is in no file, and is stamped as it is held.
func (m *Model) callPlaceOf(c plugin.Capability, pick string, picked bool, on string) callPlace {
	cfg := m.readStated()
	p := callPlace{pick: pick, picked: picked, on: m.subjectOf(c, "", on, cfg).env}
	switch {
	case isAdHocPick(pick):
		conn := m.adHoc[plugin.Namespace(c.ID)]
		p.of, p.forwards = m.subjectOf(c, "", "", cfg), conn.Tunnelled()
		p.of.conn = profile.ConnStamp(profile.AdHocName, conn)
	case picked:
		p.of = m.subjectOf(c, pick, "", cfg)
	default:
		p.of = m.subjectOf(c, "", on, cfg)
	}
	return p
}

// madeAt is where a call of c with a form's values is made, as it is made: name is the
// environment its connection was settled on (resolveProfile), and the file that says
// which one is on may be another a moment later. Nil for a capability that takes nothing
// a connection states, whose answer comes from nowhere in particular.
func (m *Model) madeAt(c plugin.Capability, values map[string]any, name string) *callPlace {
	if !plugin.Profilable(c) {
		return nil
	}
	pick, picked := pickOf(values)
	if picked {
		name = profile.Active()
	}
	p := m.callPlaceOf(c, pick, picked, name)
	return &p
}

// goesNow is where the call made at from would be made if it were sent now.
func (m *Model) goesNow(c plugin.Capability, from *callPlace) callPlace {
	if from == nil {
		return callPlace{}
	}
	return m.callPlaceOf(c, from.pick, from.picked, profile.Active())
}

// madeWith is run with its answer marked by where its call was made.
func madeWith(from *callPlace, run tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		switch msg := run().(type) {
		case resultMsg:
			msg.from = from
			return msg
		case previewMsg:
			msg.from = from
			return msg
		default:
			return msg
		}
	}
}

// name is what the place is called: the profile that was picked, or the environment that
// was on, and "" for the base configuration.
func (p callPlace) name() string {
	if isAdHocPick(p.pick) {
		return profile.AdHocName
	}
	return cmp.Or(p.pick, p.of.env)
}

// apart says the call was aimed past the environment that was on, by a pick that is none
// of its connections. Which one is switched on next is then nothing to its answer.
//
// A pick that is one of them is no sign of that: the form of a run hands back what its
// picker opened on, which is the environment that is on.
func (p callPlace) apart() bool {
	return p.picked && (isAdHocPick(p.pick) || p.on != "" && config.RefName(p.pick) != p.on)
}

// fromSaid is where the answer came from, by what its call was made with, and that a call
// made now would not go there, when it would not.
//
// **Never by what is on as the line is drawn.** A page is still there after `rta use` in
// another terminal, and one that refreshes itself follows it: until the next answer, the
// rows of staging were on a screen where everything else was about prod by then, and
// nothing on it said so. The tiles of the dashboard say whose answer they show by the
// same rule (keptFromAnother).
//
// The environment that is on is said beside it when it is another one, and that the
// connection was edited when it is the same: both in the warning colour, and kept
// whatever the width. Nothing for the base configuration, unless an environment was on
// that the call was aimed past, and nothing for a connection stated for the session,
// which the panel's border names (adHocNote) and a preview's does not.
func (m Model) fromSaid() []metaPart {
	from, now := m.result.from, m.result.now
	if from == nil {
		return nil
	}
	name := nameForms(cmp.Or(from.name(), baseName))
	switch {
	case !from.apart() && now.on != from.on && now.on != config.RefName(from.name()):
		on := nameForms(cmp.Or(now.on, baseName))
		return []metaPart{warns("from "+name[0]+", now "+on[0], "from "+name[1]+", now "+on[1],
			"from "+name[2]+", now "+on[2], "now "+on[2])}
	case now.of != from.of:
		return []metaPart{warns("from "+name[0]+", edited since", "from "+name[1]+", edited since",
			"from "+name[2]+", edited since", "edited since")}
	case from.name() == "" && !from.apart(), m.mode == modeResult && m.adHocNote() != "":
		return nil
	}
	return []metaPart{quiet("from "+name[0], "from "+name[1], "from "+name[2])}
}

// retell brings the line over the answer up to now, for what it says that changes with
// nobody pressing a key.
//
// On the look at the queue (waitingPoll), which wakes the program on every screen already
// and is the only clock there is on most pages: the line has none of its own, and an
// answer is drawn again only when its line says something else.
func (m *Model) retell() {
	if m.mode != modeResult && m.mode != modeConfirm || m.result.err != nil {
		return
	}
	m.result.now = m.goesNow(m.result.cap, m.result.from)
	if m.resultMeta() != m.lineDrawn {
		m.renderResult()
	}
}
