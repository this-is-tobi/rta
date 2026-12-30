package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/ownlogin"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Signing in from what was read signed out.
//
// `rta login github` lets a person's own calls act with the login gh already holds. Who
// needs it is looking at an answer that says "anonymous", and was one command, in another
// terminal, away from the other one. I asks the same question here: whose login it is, on
// which server, and what it may do, before anything is written.
//
// **Offered where it would change the answer and nowhere else.** The run says so itself
// (statedConfig.offer): a call that a login on this machine would have filled, had it been
// agreed to. A call with a token of its own, one through a profile and one that acts with
// the login already have no use for the key.
//
// The question is a dialog and starts on Cancel: a yes gives every call of the plugin what
// the login may do, which is as wide as whoever signed in made it.

// signInWait is the time between the key and the question, for as long as the person who
// pressed it is still waiting: anything else they do ends it, and the program with it.
type signInWait struct {
	offer ownlogin.Offer
	stop  context.CancelFunc
}

func (m *Model) stopSigning() {
	if m.signing != nil {
		m.signing.stop()
		m.signing = nil
	}
}

// asksAgain reports whether key asks for the question that is on its way already, as the
// key that is held down does.
func (m Model) asksAgain(key string) bool {
	if m.signing == nil || m.dialog != nil || key != bindSignIn.display {
		return false
	}
	o := m.signInHere()
	return o != nil && *o == m.signing.offer
}

// signIn is what the program said when it was asked whose login it holds, or why it said
// nothing. waits is the wait it belongs to.
type signIn struct {
	waits     *signInWait
	agreement ownlogin.Agreement
	err       *view.Error
}

// offer is the login that would have filled a call made with in, nil for one it would not
// have. It looks for the program on this machine, so it is for the paths off the update
// loop.
func (cfg statedConfig) offer(c plugin.Capability, in plugin.Inputs) *ownlogin.Offer {
	if o, ok := ownlogin.Offered(cfg.pins, c, in); ok {
		return &o
	}
	return nil
}

// signInHere is the login the selected tile or the page on screen could act with, nil for
// none. Not one a plugin's own key of this letter stands in front of, and not one a tile
// keeps from an environment that has been switched from.
func (m Model) signInHere() *ownlogin.Offer {
	switch m.mode {
	case modeDashboard:
		if m.selected < 1 || m.selected >= len(m.tiles) {
			return nil
		}
		t := m.tiles[m.selected]
		if t.from != t.asks.of || teachesKey(actionHints(m.offeredTileActions(m.selected)), bindSignIn.display) {
			return nil
		}
		return t.offer
	case modeResult:
		if teachesKey(m.offeredActions(), bindSignIn.display) {
			return nil
		}
		return m.result.offer
	}
	return nil
}

func actionHints(actions []capAction) []hintItem {
	out := make([]hintItem, len(actions))
	for i, a := range actions {
		out[i] = a.hint()
	}
	return out
}

func signInItem(o *ownlogin.Offer) hintItem {
	it := leads(item(bindSignIn))
	it.detail = "let your calls of " + o.Plugin + " act with the login " + o.Program + " holds for " + o.Server
	return it
}

// startSignIn asks the program whose login it holds, off the update loop: it is started
// for it, and one of its answers comes from the server.
func (m Model) startSignIn(o *ownlogin.Offer) (tea.Model, tea.Cmd) {
	origin, known := m.reg.Origin(o.Plugin)
	if !known {
		return m, nil
	}
	ctx, stop := context.WithCancel(context.Background())
	waits := &signInWait{offer: *o, stop: stop}
	m.signing = waits
	m.guide("asking " + o.Program + " whose login it holds for " + o.Server + " …")
	return m, func() tea.Msg {
		cfg, err := config.Load()
		if err != nil {
			return signIn{waits: waits, err: view.AsError(err, "core.login.config")}
		}
		a, verr := ownlogin.Propose(ctx, cfg, waits.offer.Plugin, origin, waits.offer.Server)
		return signIn{waits: waits, agreement: a, err: verr}
	}
}

// signInAnswered puts the question, or says why there is none.
//
// Only to a person who is still where the key was pressed and has pressed nothing since
// (Model.signing): y answers a dialog, and one that came up under somebody who had gone on
// to type would take a letter meant for a search as a yes.
func (m Model) signInAnswered(said signIn) (tea.Model, tea.Cmd) {
	if m.signing == nil || m.signing != said.waits || m.dialog != nil {
		return m, nil
	}
	m.stopSigning()
	m.flash = ""
	switch {
	case said.err != nil:
		m.refuse(refusalLine(said.err))
		return m, nil
	case said.agreement.Already:
		return m.signedIn(said.agreement)
	}
	m.agreement = &said.agreement
	d := signInDialog(said.agreement)
	d.came = keysClock()
	return m.openDialog(d), nil
}

// signInDialog is the question `rta login` asks, with the same facts in it. They are what is
// agreed to, so all of them have to be on the screen for a yes (dialog.whole).
func signInDialog(a ownlogin.Agreement) dialog {
	held := a.Program + " holds a login for " + a.Server
	if a.Who != "" {
		held = a.Program + " is signed in to " + a.Server + " as " + a.Who
	}
	may := a.Program + " does not say what that login may do"
	if len(a.May) > 0 {
		may = "that login may: " + strings.Join(a.May, ", ")
	}
	return dialog{
		id:    dialogSignIn,
		title: "Act with " + a.Program + "'s login?",
		body: held + ", and " + may + ". Your own calls of " + a.Plugin + " to that server act with it from now on, here " +
			"and on the command line, and an agent's do not. The token is asked of " + a.Program + " at each call and kept nowhere. `rta logout " +
			a.Plugin + "` takes it back.",
		confirm:   "Act with it",
		cancel:    "Cancel",
		focus:     focusCancel,
		whole:     true,
		elsewhere: ", or `rta login " + a.Plugin + "` asks the same",
	}
}

// signInAnswer is what a yes or a no does: the line `rta login` writes, or nothing.
func (m Model) signInAnswer(yes bool) (tea.Model, tea.Cmd) {
	a := m.agreement
	m.agreement = nil
	if a == nil {
		return m, nil
	}
	if !yes {
		m.flash = a.Plugin + " is still read signed out"
		return m, nil
	}
	written, verr := a.Agree()
	if verr != nil {
		m.refuse(refusalLine(verr))
		return m, nil
	}
	return m.signedIn(written)
}

// signedIn asks again what was read signed out: every tile that said it could act with
// this login, and the page on screen.
//
// A page that reads. One of a call that changes something was refused for want of the login,
// and `r` retries that on the yes it had; the yes to the login is none to sending it, and
// the question did not speak of it.
func (m Model) signedIn(a ownlogin.Agreement) (tea.Model, tea.Cmd) {
	m.flash = "your calls of " + a.Plugin + " to " + a.Server + " act with " + a.Program + "'s login — `rta logout " + a.Plugin + "` takes it back"
	for i := range m.tiles {
		if o := m.tiles[i].offer; o != nil && *o == a.Offer {
			m.tiles[i].resume()
		}
	}
	if m.mode == modeResult {
		if m.current.Safety == plugin.Read && m.canRerun() {
			return m, m.runAgain(m.lastValues)
		}
		m.result.offer = nil
		if m.canRerun() {
			m.flash += " — r sends this again"
		}
		return m, nil
	}
	if m.mode != modeDashboard {
		return m, nil
	}
	m.tickGen++
	return m, refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor)
}
