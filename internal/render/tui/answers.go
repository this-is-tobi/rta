package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Answering: what the keys do where you decide something about an agent.
//
// Three questions an operator is asked, on two screens. Does this parked call
// run; is this grant taken back; are all of them. Each used to open
// a form, because the declarations ask for one — agent.approve stops for its
// ttl, role and passphrase, grant.revoke for nine boxes — and a form for a
// question with a one-word answer is a form somebody walks through on enter
// without reading: the approve form never said which call it was about.
//
// So the answer is one key and one line, and the form is a second key away for
// the person who wants the other inputs.
//
//   - `a` on a parked call says what it would approve, in one line in the footer,
//     and `enter` approves exactly that call, once. Granting access stops for
//     a confirmation, which is the direction that cannot be taken back once a
//     secret has been read; what changed is that the confirmation shows the
//     call and its preview where the form never did. `A` opens the form, for a
//     standing grant (ttl) or a whole role.
//   - `x` on a grant row revokes that grant, at once. Deny is one key for the
//     reason this is: taking access away is the fail-safe direction, and a
//     revoke the operator did not mean is one `grant.allow` away. It runs only
//     when the row names exactly one grant, which is the roster's own `exact`
//     switch; a row whose cells could not be read back opens the form, because
//     without it a revoke would widen to every grant of the same target.
//   - `X` on the roster revokes every grant, behind the capability's own dry
//     run, which says how many and which: that is the confirmation, and it is
//     the one every destructive run already gets.
//
// All of it is keyed by the capability the key leads to, in the shell, the way
// cellReader and rowNamesOne key what a roster's cells mean: the declarations
// say which keys exist and where they lead, and this is the shell's own
// reading of the three it answers differently. A key whose line is its own word
// and the row's record declares that instead (plugin.Action.Confirm). These say
// what no declaration holds: what an approval lets through, which the call's own
// preview tells, and whether a row names one grant or several.

const (
	approveCapability = "agent.approve"
	denyCapability    = "agent.deny"
	revokeCapability  = "grant.revoke"
	rosterCapability  = "grant.list"
	allowCapability   = "grant.allow"
	lockCapability    = "lock.add"
)

// armedAnswer is a one-key answer that has said what it would do and waits for
// the key that confirms it. It holds the record the key was pressed on, and not
// the row: the queue refreshes under the cursor, and the call that gets
// answered has to be the one the line named.
type armedAnswer struct {
	act  capAction
	base map[string]any
	call waitingCall
	// line is the question of a key that was declared to ask one, and nil for the
	// approval of a call, whose question is the call's own (approveLine).
	line *askedLine
}

// answer is the shell's reading of a key that leads to one of the answers
// above: it reports whether it took the key, and the caller carries on with
// the declared behaviour — the form — when it did not.
func (m Model) answer(a capAction, base map[string]any) (tea.Model, tea.Cmd, bool) {
	// The form is what A asks for, and the form is what an answer aimed at a
	// remote server is: that one is signed, and its passphrase is asked. The key of
	// another plugin's list is no answer of the queue's.
	if a.form || a.foreign() || len(m.aimedElsewhere(a.cap)) > 0 {
		return m, nil, false
	}
	switch a.cap.ID {
	case approveCapability:
		id, _ := base["id"].(string)
		call, ok := m.waitingByID(id)
		if !ok {
			m.refuse("that call is not waiting any more — it was answered, or it ran out")
			return m, nil, true
		}
		m.armed = &armedAnswer{act: a, base: base, call: call}
		return m, nil, true
	case denyCapability:
		// Declared bare and run as declared: all this adds is the receipt. The
		// capability's own "agent.deny done" names nothing, and the row leaves the
		// list, so the answer that cannot be taken back was the one with no proof
		// of which call it was. A call that is gone by now has nothing to name, and
		// the deny is the same.
		id, _ := base["id"].(string)
		if call, ok := m.waitingByID(id); ok {
			m.said = call.deniedLine()
		}
		nm, cmd := m.runSeeded(a, base)
		return nm, cmd, true
	case revokeCapability:
		if a.from == rosterCapability && a.src == srcRow && base["exact"] == true {
			a.bare = true
			m.said = revokedLine(base)
			nm, cmd := m.runSeeded(a, base)
			return nm, cmd, true
		}
	}
	return m, nil, false
}

// revokedLine is what the footer says once x on a roster row has run: which
// grant, as deniedLine says which call. The capability's own "grant.revoke
// done" named nothing, and the row had left the list, where the command line's
// receipt for the same act names the grant.
func revokedLine(base map[string]any) string {
	what, _ := base["target"].(string)
	if scope, _ := base["scope"].(string); scope != "" {
		what += " " + textclean.Record(scope)
	}
	if profile, _ := base["profile"].(string); profile != "" {
		what += " on " + profile
	}
	if agent, _ := base["agent"].(string); agent != "" {
		return "revoked " + agent + "'s " + what
	}
	return "revoked " + what
}

// armedKeys is the confirming key's turn. enter answers, A opens the form for
// the same call, ctrl+c quits, and every other key disarms and is spent doing
// so: a cancel that also moved the cursor would make the safe answer do
// something, the reason the profile panes' delete gate works the same way.
//
// A key held down is neither: it is the press that put the question up, or one
// that went on past its answer, sent again. Taken for a key, enter held a moment
// too long answered the line it had just put up.
func (m Model) armedKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	if msg.IsRepeat && msg.String() != "ctrl+c" {
		return m, nil, true
	}
	armed := m.armed
	m.armed = nil
	switch key := msg.String(); key {
	case "ctrl+c":
		return m.quit()
	case "y":
		if armed.line != nil && armed.line.yes == key {
			nm, cmd := m.goAhead(armed)
			return nm, cmd, true
		}
	case "enter":
		if armed.line != nil {
			if armed.line.yes != key {
				break
			}
			nm, cmd := m.goAhead(armed)
			return nm, cmd, true
		}
		// The call is read again before it is approved, so that the line the
		// operator confirmed is the call that gets answered: whatever the file
		// says now has to be what was shown. The decision itself is bound to
		// the call's digest and cannot authorize a different one (internal/
		// consent), so this is about the operator's picture, not about what runs.
		id, _ := armed.base["id"].(string)
		call, ok := m.waitingByID(id)
		switch {
		case !ok:
			m.refuse("that call is not waiting any more — it was answered, or it ran out")
			return m, nil, true
		case call.approveLine() != armed.call.approveLine():
			m.refuse("that call changed after it was shown — look at it again")
			return m, nil, true
		}
		armed.act.bare = true
		// The capability's own "agent.approve done" does not say which call.
		m.said = armed.call.approvedLine()
		nm, cmd := m.runSeeded(armed.act, armed.base)
		return nm, cmd, true
	case "A":
		if armed.line != nil {
			break
		}
		armed.act.bare = false
		nm, cmd := m.runSeeded(armed.act, armed.base)
		return nm, cmd, true
	case "e":
		if armed.line == nil {
			break
		}
		base := armed.base
		// Where the line leaves inputs out, every value it holds goes in a box, the record
		// and those the row answered with it: the form is then where what the call goes
		// out with is read, and a box is shown whole.
		if _, left := m.askedLabel(armed.line); left > 0 {
			armed.act.boxed = armed.line.boxed
			base = maps.Clone(base)
			for name := range armed.line.boxed {
				delete(base, name)
			}
		} else if !armed.line.more {
			break
		}
		armed.act.bare, armed.act.confirm = false, false
		if armed.line.tile != nil {
			m = m.onTile(*armed.line.tile)
		}
		nm, cmd := m.runSeeded(armed.act, base)
		return nm, cmd, true
	}
	m.armed = armed
	return m.disarm(), nil, true
}

// disarm lets go of the armed answer and says that nothing was answered.
func (m Model) disarm() Model {
	said := "nothing ran"
	if m.armed != nil && m.armed.line == nil {
		said = "nothing approved — the call is still waiting"
	}
	m.armed = nil
	m.refuse(said)
	return m
}

// armedItems is the footer while an answer waits for its key. The line is the
// whole of what it says, because a confirmation that does not name the call is
// the form again: whose it is and which it is take the rows they need, and what
// it would do is cut to fit them.
func (m Model) armedItems() []hintItem {
	if m.armed.line != nil {
		return m.askedItems(m.armed.line)
	}
	items := []hintItem{
		m.inRows(hintItem{display: "enter", label: m.armed.call.approveLine(), rank: rankAction, keys: []string{"enter"}, group: groupAct},
			m.armed.call.approves(), m.width-8),
		{display: "A", label: "for a while, or a role", rank: rankAction, keys: []string{"A"}, group: groupAct},
		labelled(bindBack, "cancel"),
	}
	among := m.armed.call.among()
	if among == "" {
		return items
	}
	// Left out where the bar has no room for it beside everything else, and not
	// dropped from it as a hint is: the "…" a bar ends in for what it dropped takes
	// room as well, and took it from a key. The screen the key was pressed on says
	// the number too, and the keys are said nowhere else.
	warn := theme.WarnText
	with := slices.Insert(slices.Clone(items), 1, hintItem{display: "●", label: among, rank: rankAction, style: &warn})
	most := barLines(with)
	if _, lines := layout(with, []bool{true, true, true, true}, m.width, most, false); m.width > 0 && lines > most {
		return items
	}
	return with
}

// answerKeys are the two capitals that answer on the screens that have the
// lower-case key: A for the form of the approve `a` shortcut, X for every grant.
func (m Model) answerKeys(key string, at rowCursor) (tea.Model, tea.Cmd, bool) {
	switch key {
	case "A":
		for _, a := range m.actionsHere() {
			if a.cap.ID == approveCapability && a.key == "a" {
				a.form = true
				nm, cmd := m.runAction(a, at)
				return nm, cmd, true
			}
		}
	case "X":
		if m.current.ID == rosterCapability {
			nm, cmd := m.revokeAll()
			return nm, cmd, true
		}
	}
	return m, nil, false
}

// answerHints are the capitals above, for the footer of a screen that answers
// to them: beside the key they extend, so the pair reads as one idea.
func (m Model) answerHints(a capAction) []hintItem {
	if a.cap.ID == approveCapability && a.key == "a" {
		return []hintItem{a.hintAs("A", "approve for a while")}
	}
	return nil
}

// revokeAll takes back every grant on this machine, after the dry run that
// says how many: the destructive gate's own screen, reached for a capability
// that is a write because a roster emptied is as hard to put back.
func (m Model) revokeAll() (tea.Model, tea.Cmd) {
	c, ok := m.reg.Capability(revokeCapability)
	if !ok {
		return m, nil
	}
	if aim := m.aimedElsewhere(m.current); len(aim) > 0 {
		m.refuse("X revokes this machine's grants, and this roster is another server's")
		return m, nil
	}
	c.Inputs = hereOnly(c.Inputs)
	m.refreshPending = c.Flash
	m.subjectGone = false
	return m, m.startConfirm(c, map[string]any{"all": true})
}

// aboutCall is what the form for c says it is about when that is one parked
// call: the allow form is reached from a queue that may hold several, and
// its title used to be the capability's summary whichever call it was for.
func (m Model) aboutCall(c plugin.Capability, base map[string]any) string {
	if c.ID != approveCapability {
		return ""
	}
	id, _ := base["id"].(string)
	if call, ok := m.waitingByID(id); ok {
		return call.describe()
	}
	return ""
}

// aboutLock is whom the lock form is about, for the form opened on a row that
// already named the principal: `L` on a queue row or an agent's page seeds the
// name, and a form does not ask for what it was given, so nothing on the screen
// said who was about to be locked — the one question a person reaching for the
// instant stop in a hurry can still check before they submit, and the one place
// the `A` form beside it does say (aboutCall).
//
// Read from the form as it stands and not fixed when it opened: the kind is one
// of the boxes, and a title that went on saying "agent" over a credential would
// be a line that lies on the screen it was added to make trustworthy. Empty
// when the name is a box of the form's own, which is on screen already.
func aboutLock(f *capForm) string {
	name, _ := f.base["name"].(string)
	kind, _ := f.base["kind"].(string)
	if bound, ok := f.bindings["kind"]; ok {
		kind = *bound
	}
	if its, ok := f.nameByKind[kind]; ok {
		name = its
	}
	if strings.TrimSpace(name) == "" {
		return ""
	}
	if kind = strings.TrimSpace(kind); kind == "" {
		return "lock " + plugin.ListedName(name)
	}
	return "lock " + kind + " " + plugin.ListedName(name)
}

// aboutGrant is what the form that issues a grant is about, for the form opened on a
// row that already named it: a refusal on the overview's page says which capability,
// which record and which agent, a form does not ask for what it was given, and those
// are what a yes here is a yes to.
//
// How wide the grant is, in the words of the receipt, and not only what it names. An
// agent wrote the record, and two of the things it can write are not one record: a
// name ending in a slash is a folder, and none at all is every record of a
// capability that takes one. The agent, the capability and the connection come
// first, since a title is cut from its end and the record can be any length.
//
// Read from the form as it stands, for aboutLock's reason: a row that names no record
// leaves the box for one, and the title says what the grant covers once it is filled.
func (m Model) aboutGrant(f *capForm) string {
	target, _ := f.base["target"].(string)
	if target == "" {
		return ""
	}
	said := "allow "
	if agent := f.textOf("agent"); agent != "" {
		said += plugin.ListedName(agent) + " "
	}
	c, known := m.reg.Capability(target)
	if known {
		said += textclean.Terminal(target)
	} else {
		said += "everything in " + textclean.Terminal(target)
	}
	if profile := f.textOf("profile"); profile != "" {
		said += " via profile " + plugin.ListedName(profile)
	}
	scope := f.textOf("scope")
	switch {
	case grant.IsFolderScope(scope):
		return said + " on every record under " + textclean.Record(scope)
	case scope != "":
		return said + " on " + grant.ShownRecord(scope, "—")
	case known && c.Scope != "":
		return said + " on any record"
	}
	return said
}

// textOf is what the form holds for the text input name: what its box says now, or
// what the form was given in place of asking.
func (f *capForm) textOf(name string) string {
	if bound, ok := f.bindings[name]; ok {
		return strings.TrimSpace(*bound)
	}
	given, _ := f.base[name].(string)
	return given
}

// callKinds are the kinds of lock a call gives a name for, the one on the client that asked
// first: the credential it came with, on whichever server answers it, and the agent its
// server runs as, which every credential of that server is. A column of the queue and a line
// of a call's page are named after each.
var callKinds = []lockdown.Kind{lockdown.KindCredential, lockdown.KindAgent}

// whoAsked is who the call a acts on came from, on the row at or on the page of the one, by
// the kind of lock that stops them. A name the screen shows escaped or masked, or none, is
// left out.
func (m Model) whoAsked(a capAction, at rowCursor) map[string]string {
	asked := map[string]string{}
	for _, kind := range callKinds {
		var name string
		switch a.src {
		case srcRow:
			r := min(max(at.row, 0), len(at.table.Rows)-1)
			if col := columnNamed(at.table, at.table.Rows[r], string(kind)); !namesNone(at.table, r, col) {
				name, _ = seedCell(at.table, r, col)
			}
		case srcSelf:
			name, _ = pageLine(pageRecord(m.result.raw), string(kind))
		}
		if !cli.NoValue(name) {
			asked[string(kind)] = name
		}
	}
	return asked
}

// lockChoices is the inputs of c for a lock on whoever asked, and puts in base what they
// answer. A lock is a kind and that kind's own name, so the kinds on offer are the ones the
// call gives a name for, and with one alone there is nothing to pick. The box for every
// agent goes: it is refused beside a name, and this form has no box to take the name out of.
func lockChoices(c plugin.Capability, base map[string]any, asked map[string]string) []plugin.Field {
	if len(asked) == 0 {
		return c.Inputs
	}
	var kinds []string
	for _, kind := range callKinds {
		if asked[string(kind)] != "" {
			kinds = append(kinds, string(kind))
		}
	}
	base["name"] = asked[kinds[0]]
	if len(kinds) == 1 {
		base["kind"] = kinds[0]
	}
	out := make([]plugin.Field, 0, len(c.Inputs))
	for _, f := range c.Inputs {
		switch f.Name {
		case "all":
			continue
		case "kind":
			f.Options, f.Default = kinds, kinds[0]
			f.Help = "credential stops " + plugin.ListedName(asked[string(lockdown.KindCredential)]) +
				" on every server that answers it; agent stops every credential " + plugin.ListedName(asked[string(lockdown.KindAgent)]) + " is called with"
		}
		out = append(out, f)
	}
	return out
}

// guardIdle is the inputs of c a form should ask: the same, less the guard's
// passphrase box when the guard is off and so nothing would read it. The box
// is on agent.approve for the one case that needs it — a standing grant under a
// guard — and was drawn for everybody, under a label that named a guard most
// machines do not have.
func guardIdle(c plugin.Capability) []plugin.Field {
	if c.ID != approveCapability || guard.Enabled() {
		return c.Inputs
	}
	out := make([]plugin.Field, 0, len(c.Inputs))
	for _, f := range c.Inputs {
		if f.Name == guard.PassphraseField.Name && f.Help == guard.PassphraseField.Help {
			continue
		}
		out = append(out, f)
	}
	return out
}

// grantNotes is the inputs of c with whom a grant is for said on the boxes that issue one
// from a call that came with a credential. A grant names an agent, and every credential its
// server answers is that one agent, so a yes to one client that stands for a while is a yes
// to all of them, as the question of the command line says. On a copy, for environmentNotes'
// reason: these are the capability's own.
func (m Model) grantNotes(c plugin.Capability, base map[string]any) []plugin.Field {
	if c.ID != approveCapability {
		return c.Inputs
	}
	id, _ := base["id"].(string)
	call, ok := m.waitingByID(id)
	if !ok || call.credential == "" {
		return c.Inputs
	}
	server := call.agent
	if server == "" {
		server = "that server"
	}
	out := slices.Clone(c.Inputs)
	for i, f := range out {
		if f.Name == "ttl" || f.Name == "role" {
			out[i].Help += " — for every credential " + server + " is called with, not only " + call.credential
		}
	}
	return out
}

// suggested is what a form for c opens with when nothing it was pressed on
// supplies it: the one thing a person under pressure should not retype. The
// lock form's name is the agent that is connected — only when that is one
// agent, because a lock on the wrong name, in an incident, looks exactly like
// one on the right one.
func (m Model) suggested(c plugin.Capability) map[string]any {
	if c.ID != lockCapability {
		return nil
	}
	if name, ok := connectedAgent(); ok {
		return map[string]any{"name": name}
	}
	return nil
}

// connectedAgent is the name every open server runs as, when they all run as
// one.
func connectedAgent() (string, bool) {
	open, err := session.List()
	if err != nil {
		return "", false
	}
	name := ""
	for _, s := range open {
		switch {
		case s.Agent == "":
			continue
		case name == "":
			name = s.Agent
		case name != s.Agent:
			return "", false
		}
	}
	return name, name != ""
}

// rowActionOnATile is what a key that acts on a row does on a tile, which has
// none: it opens the page whose rows they are, and says what to do there.
// Opening the form instead meant retyping, from a glance at a tile, what the
// row would have supplied.
//
// A key about the page's own record says so in place of a row: a tile of one cluster has
// none, and "pick a row" sent its reader looking for one.
//
// The page is the one the tile drew, a list with a row to stand on, and not the
// detail page a capability opens on by default: that one is several tables
// and a few paragraphs, and no row of it can be picked. Unless every list the key
// acts on is a section of a page and the tile drew none of them: an overview's tile
// is its facts, its lists are on the detail page, and the page of the tile's own
// shape said "pick a row" over no row at all.
func (m Model) rowActionOnATile(a capAction) (tea.Model, tea.Cmd) {
	t := m.tiles[m.selected]
	values := t.runValues()
	if t.cap.Detailed {
		values = over(values, map[string]any{"detail": !t.drewRowsFor(a.key)})
	}
	m.current = t.cap
	m.lastValues, m.lastYes = values, false
	m.trail = nil
	m.toFirstRow()
	does := a.key + " " + labelsOf(t.actions, a.key)
	if a.src.picks() {
		m.guide(fmt.Sprintf("pick a %s, then %s", a.src.line(), does))
	} else {
		m.guide(does + " acts on what this page is about — press it here")
	}
	return m, m.startRun(t.cap, values, false)
}

// drewRowsFor reports whether what the tile drew has the rows key acts on: a key bound
// on no section acts on the list the tile is, and one bound on sections on those
// among what it drew.
func (t tile) drewRowsFor(key string) bool {
	drawn := walkedLists(t.view)
	return slices.ContainsFunc(t.actions, func(a capAction) bool {
		return a.key == key && (a.section == "" || slices.ContainsFunc(drawn, func(at rowCursor) bool {
			return at.section == a.section && (at.tree != nil) == (a.src == srcNode)
		}))
	})
}

// labelsOf is what key does on a tile, which has no row to say which of the lists it
// is bound on it is for: each label it has there, once.
func labelsOf(actions []capAction, key string) string {
	var labels []string
	for _, a := range actions {
		if a.key == key && !slices.Contains(labels, a.label) {
			labels = append(labels, a.label)
		}
	}
	return strings.Join(labels, "/")
}
