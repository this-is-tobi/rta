package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/render/picture"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The destructive gate on this surface: what a run would do, shown before it
// is allowed to.
//
// It used to be a Confirm field at the end of the form — "kv.rm is
// destructive — run it? This cannot be undone." — and the second sentence was
// written once for every capability, so it was false for kv.rm, whose own
// summary says the key stays restorable until purged, and for anything else
// with an undo. A confirmation that is sometimes wrong trains people to press
// through it. What a person can actually consent to is what the call will do,
// and every capability that changes something already knows how to say that:
// --dry-run. The consent queue shows an operator the same preview before they
// approve an agent's call (internal/mcp's propose); this is the person at the
// keyboard getting the same courtesy, on every destructive run.
//
// The dry run is trusted exactly as far as propose trusts it. A built-in's is
// rta's own code, held to sdktest's dry-run honesty in CI. A plugin from
// outside this binary makes a claim rta cannot check, and a dry run that lies
// is the one thing that must not happen before anyone has said yes — so an
// external capability is confirmed on its inputs alone, and the screen says
// so rather than showing nothing.

// previewMsg carries a finished dry run back into the update loop.
type previewMsg struct {
	cap     plugin.Capability
	view    view.View
	err     *view.Error
	elapsed time.Duration
	// pictures and from are resultMsg's.
	pictures *picture.Set
	from     *callPlace
	// seq identifies the run this preview belongs to, exactly as
	// resultMsg.seq does: a preview from a run the user walked away from
	// must not become a confirmation screen over whatever they walked to.
	seq int
}

// startConfirm opens the confirmation for running c with values: a dry run
// where one can be trusted, the inputs alone where it cannot.
//
// The run itself waits for enter on the screen this produces; until then
// nothing has been done, whatever the preview shows.
func (m *Model) startConfirm(c plugin.Capability, values map[string]any) tea.Cmd {
	m.submitted, m.byName = nil, false
	m.current = c
	m.lastValues, m.lastYes = values, false
	if c.Run == nil || m.external(c) {
		// A screen of its own, as the dry run's is: what was in flight is
		// cancelled, and its answer belongs to nobody, so that it can neither
		// replace this screen nor be taken for the answer to the form that
		// asked for it.
		if m.cancelRun != nil {
			m.cancelRun()
			m.cancelRun = nil
		}
		m.runSeq++
		m.showConfirm(resultMsg{cap: c, view: inputsOnly(c, values, m.external(c)), seq: m.runSeq,
			from: m.madeAt(c, values, profile.Active())})
		return nil
	}
	if m.cancelRun != nil {
		m.cancelRun()
	}
	// The same resolution the run will get, so what is previewed is what
	// would run. A connection that cannot be resolved is the run's own
	// failure, shown as startRun would show it: there is nothing to confirm
	// about a call that cannot be made.
	name, filled, conn, verr := m.resolveProfile(c, values)
	if verr != nil {
		m.runSeq++
		m.mode = modeResult
		m.refusedInPlace(c, values)
		m.result = resultMsg{cap: c, err: verr, seq: m.runSeq, asked: askedFor(c, values)}
		m.renderResult()
		m.viewport.GotoTop()
		return nil
	}
	// Unbounded on the same reasoning as the run it previews (startRun): a
	// plugin's dry run can have to look at the remote to describe what it
	// would do, and esc is on this screen too. MCP bounds its preview at
	// previewWait and should — nobody is there to press anything.
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelRun = cancel
	m.runSeq++
	m.mode = modeRunning
	m.previewing = true
	return tea.Batch(m.spinner.Tick, madeWith(m.madeAt(c, values, name),
		runCmd(ctx, m.runSeq, c, withoutPicker(c, values), true, m.configFor(c), name, filled, conn, true)))
}

// showConfirm puts the confirmation on screen with r as its body — a dry
// run's view, its error, or the inputs-only page.
func (m *Model) showConfirm(r resultMsg) {
	// Cleaned on the way in, the way a result is (resultMsg.cleaned).
	m.previewing = false
	m.keepOnTrail()
	m.result = r.cleaned()
	m.result.preview = true
	m.result.now = m.goesNow(r.cap, r.from)
	m.mode = modeConfirm
	m.renderResult()
	m.viewport.GotoTop()
}

// pageFallsShort is whether the page that asks about c, a call that destroys something, is
// not enough to say yes to when a key opens it with no form before it (plugin.Action.Bare):
// base is what the record and the row gave the call, along what came with the key from the
// view it was pressed on.
//
// **A dry run says what its author thought to say.** The page of a plugin outside this
// binary lists every input of the call (inputsOnly), and what comes along is read there.
// A built-in's says what would be done to the record, and `would remove web` says nothing of
// the hosts file the list on screen was read from, which nobody typed for the removal. So
// the form has it in its box, as it did, whenever the call goes out with anything but the
// record: words of the dry run's that happen to hold the value would be no proof it was
// meant. The environment is said over the page (resultMeta), and a store's passphrase in
// the header.
//
// And a secret nobody gave, a store's passphrase or the one that signs a call to another
// machine: the dry run would be refused for it, on a page whose enter is the same refusal.
func (m Model) pageFallsShort(c plugin.Capability, base, along map[string]any) bool {
	if c.Safety != plugin.Destructive {
		return false
	}
	values := over(base, along)
	if m.wantsSecret(c, values) {
		return true
	}
	if c.Run == nil || m.external(c) {
		return false
	}
	record := firstPositional(c)
	return slices.ContainsFunc(c.Inputs, func(f plugin.Field) bool {
		isRecord := len(record) > 0 && f.Name == record[0].Name
		return !isRecord && !f.Type.Sensitive() && says(values[f.Name])
	})
}

// says is whether v is more than what a call is without: a box that is empty or a switch
// that is off.
func says(v any) bool {
	list, isList := v.([]string)
	return v != nil && v != "" && v != false && (!isList || len(list) > 0)
}

// external reports whether c came from a plugin outside this binary.
func (m Model) external(c plugin.Capability) bool {
	if m.reg == nil {
		return false
	}
	o, ok := m.reg.Origin(plugin.Namespace(c.ID))
	return ok && o.External()
}

// inputsOnly is the confirmation body when there is no dry run to show: the
// values the call will run with, credentials masked, one in an address with them
// (textclean.Input), and why that is all.
func inputsOnly(c plugin.Capability, values map[string]any, external bool) view.View {
	var kv view.KeyValue
	if p, ok := values[profileInput]; ok && p != nil && p != "" {
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "profile", Value: fmt.Sprint(p)})
	}
	for _, f := range c.Inputs {
		v, ok := values[f.Name]
		if !ok || v == nil || v == "" {
			continue
		}
		kv.Pairs = append(kv.Pairs, view.Pair{Key: f.Name, Value: textclean.Input(fmt.Sprint(v))})
		if f.Type.Sensitive() {
			kv.Redacted = append(kv.Redacted, f.Name)
		}
	}
	why := "No preview: this capability has no run that does nothing, so what it would do is not something rta can show first."
	if external {
		why = fmt.Sprintf("No preview: %s comes from a plugin outside this binary, and rta does not run a "+
			"plugin's dry run before you have confirmed — what it would do is the plugin's own claim, and a "+
			"claim is not something to act on before anyone has said yes. `rta %s --dry-run` asks it at the "+
			"command line, on your say-so.", c.ID, strings.Join(c.Words(), " "))
	}
	note := view.Text{Body: why}
	if len(kv.Pairs) == 0 {
		return note
	}
	return view.Sections{Items: []view.Section{
		{Title: "will run with", View: kv},
		{Title: "preview", View: note},
	}}
}

// confirmKeys is the confirmation screen's own vocabulary: enter runs, e
// reopens the inputs, esc is a cancel that nothing follows. Scrolling is the
// viewport's, as on a result.
func (m Model) confirmKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	switch msg.String() {
	case "enter":
		// The form the preview was of goes on to the run it now starts, so
		// the run's refusal of one of its boxes is answered there too.
		sub := m.submitted
		if sub != nil && sub.seq != m.runSeq {
			sub = nil
		}
		if why := m.goesElsewhere(); why != "" {
			nm, cmd := m.confirmAgain(sub, why)
			return nm, cmd, true
		}
		m.lastYes = true
		m.submitted = nil
		if sub == nil {
			cmd := m.startRun(m.current, m.lastValues, true)
			return m, cmd, true
		}
		cmd := m.startSent(sub.form, m.lastValues, true)
		moved := *sub
		nm, next := m.sent(&moved, cmd)
		return nm, next, true
	case "e":
		if hasInputs(m.current) {
			m.submitted = nil
			nm, cmd := m.startForm(m.current, m.lastValues)
			return reached(nm, m.byName), cmd, true
		}
		return m, nil, true
	case "esc":
		nm, cmd := m.cancelConfirm()
		return nm, cmd, true
	case "q", "ctrl+c":
		return m.quit()
	}
	return m, nil, false
}

// goesElsewhere is why the call would not go where its confirmation says it goes, and ""
// when it would.
//
// A run settles its connection as it is sent, so that `rta use` in another terminal is
// followed, and for a call that destroys something that was the hole in the gate: what
// staging said it would do was on the screen, and enter did it to prod.
func (m *Model) goesElsewhere() string {
	from := m.result.from
	if from == nil {
		return ""
	}
	return m.goesNow(m.current, from).insteadOf(*from, "enter")
}

// confirmAgain puts the confirmation up another time for the place the call goes to by
// now, and says why nothing ran. sub is the form it was sent from, if any.
func (m Model) confirmAgain(sub *submission, why string) (tea.Model, tea.Cmd) {
	byName := m.byName
	cmd := m.startConfirm(m.current, m.lastValues)
	m.byName = byName
	// A connection that cannot be resolved has its refusal on the screen, which says it.
	if m.mode != modeResult {
		m.refuse("nothing ran — " + why)
	}
	if sub == nil {
		return m, cmd
	}
	again := *sub
	return m.sent(&again, cmd)
}

// cancelConfirm leaves without running: back to the list the action came
// from, or to wherever the capability was opened.
func (m Model) cancelConfirm() (tea.Model, tea.Cmd) {
	m.submitted = nil
	m.refreshPending, m.subjectGone = false, false
	m.flash = "cancelled — nothing ran"
	if len(m.trail) > 0 {
		return m.reopenTop()
	}
	return m.closeToOrigin()
}

// confirmFooterItems is what the confirmation screen advertises.
func (m Model) confirmFooterItems() []hintItem {
	items := []hintItem{leads(enterActs("run"))}
	if hasInputs(m.current) {
		items = append(items, leads(item(bindEdit)))
	}
	return append(items, item(bindScroll), labelled(bindBack, "cancel"), item(bindQuit))
}

// confirmView frames the preview the way a result is framed, with the one
// difference stated in the border: nothing has happened yet.
func (m Model) confirmView() string {
	head := capHead(m.current)
	head.Note = "nothing has run yet"
	head.Right = m.result.refusalTook()
	footer := m.footerFor(modeConfirm)
	return panel(head, m.viewport.View(), m.width, m.height-lipgloss.Height(footer), false) + "\n" + footer
}
