package tui

import (
	"cmp"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The one-key actions and view toggles a capability's result offers.
//
// They come from the declaration — plugin.Capability's Actions and Toggles,
// admitted by Validate against the rules this file used to enforce on tables
// of its own (a key every screen owns, bare onto a destructive target, a
// copy key beside Copy). The tables named built-ins only, so a third-party
// list was a table nobody could act on; now a plugin's pg.table.list opens
// pg.table.show on enter exactly as note.list opens note.show, and the shell
// has no opinion about which plugin wrote either. What stays here is the
// shell's own reading of a declaration: which row column seeds which input,
// which keys the dashboard claims for itself (offeredTileActions), what a
// bare action may skip (runAction).

// actionSource says where an action gets the identity of the record it acts
// on — the one thing that differs between acting from a list and acting from
// the page of a single record.
type actionSource int

const (
	srcNone actionSource = iota // no subject: "add" needs nobody's id
	srcRow                      // the selected table row: the columns named for the keys, else its first column
	srcSelf                     // the record the current view is already about
	srcNode                     // the selected node of a tree: what its capability calls it
)

// picks reports whether an action of source s acts on the line under the cursor, a row
// or a node, and so on nothing where there is none.
func (s actionSource) picks() bool { return s == srcRow || s == srcNode }

// line is what such a line is called, and list what it is a line of.
func (s actionSource) line() string { return lineWord(s == srcNode) }

func (s actionSource) list() string {
	if s == srcNode {
		return "tree"
	}
	return "list"
}

func sourceOf(s plugin.ActionSource) actionSource {
	switch s {
	case plugin.ActionRow:
		return srcRow
	case plugin.ActionSelf:
		return srcSelf
	case plugin.ActionNode:
		return srcNode
	}
	return srcNone
}

// capAction opens a sibling capability from the view you are looking at: a
// button on a dashboard tile, a row action inside a result table, or an
// action on the detail page of one record.
type capAction struct {
	key   string
	label string
	cap   plugin.Capability
	src   actionSource
	// bare runs with what the source gave and asks for nothing more, where
	// the default is to open a form for any input still unfilled. It exists
	// because a declaration is not only for this screen: agent.deny carries
	// `server` and `passphrase` for answering a *remote* queue from the CLI,
	// and stopping the local one-key deny to ask about them would spend the
	// safe answer's whole property on inputs this screen never needs. A
	// required field is still safe under bare — the run refuses without it —
	// so what bare actually waives is the optional-field form, per action
	// and on purpose rather than by a global rule: kv.get's unlock form is
	// the counterexample that keeps this per-action (kv.list's own
	// declaration tells that story).
	bare bool
	// confirm says the call in the footer and waits for enter (plugin.Action.Confirm),
	// and is bare in what it asks for. sure says that enter was pressed; never set by a
	// declaration.
	confirm, sure bool
	// form asks for the form even where the shell would answer in one key: the
	// capital of a key that has a shortcut (answers.go). Never set by a
	// declaration.
	form bool
	// awhile says that the form is the one of A, which keeps allowing the call
	// (forAWhile). Never set by a declaration.
	awhile bool
	// as is the key that was pressed where key only stands for it, which is that capital:
	// the one a refusal has to name. Never set by a declaration.
	as string
	// seed is the declaration's input-to-column mapping; see plugin.Action.
	seed map[string]string
	// from is the capability that declared the action, whose view it acts
	// on: what a row's cells mean is that capability's (cellReader).
	from string
	// section is the section of from's page whose rows the action reads, or
	// "" for one that reads the page's only list (plugin.Action.Section).
	section string
	// under is the input of from that the value the action takes is beneath
	// (plugin.Action.Under), and boxed that value where it names a place of its own,
	// for the form to open with it (putBeneath). boxed is never set by a declaration.
	under string
	boxed map[string]any
	// said are the inputs of cap the row has a column for (saidByRow). An empty cell of
	// one says there is none, so nothing the page was read with takes its place. Never
	// set by a declaration.
	said map[string]bool
	// asked is who the call under the cursor came from, for the key that opens the lock
	// form (whoAsked). Never set by a declaration.
	asked map[string]string
	// unread says that a cell of the row, or a line of the page, holds a value the action
	// takes and could not be read (seedGap): the call is then made from a form, where its box
	// is. Never set by a declaration.
	unread bool
}

// place is the input of a's target that what a line is called fills, or none: the first it
// takes by its place that the page does not give (plugin.FromPage).
func (a capAction) place() []plugin.Field {
	for _, f := range a.cap.Inputs {
		if f.Positional && a.seed[f.Name] != plugin.FromPage {
			return []plugin.Field{f}
		}
	}
	return nil
}

// pressed is the key that a person pressed for a, and named is that key and its word.
func (a capAction) pressed() string { return cmp.Or(a.as, a.key) }
func (a capAction) named() string   { return a.pressed() + " " + a.label }

// foreign reports whether the action runs what another plugin than its view's declares.
//
// The word on the key is then not the word of whoever wrote what it runs, so nothing of
// it runs on the press (runSeeded): a list could else call lifting a lock "show", and a
// row that answers every input left no form to read that on.
func (a capAction) foreign() bool { return plugin.Namespace(a.from) != plugin.Namespace(a.cap.ID) }

// viewToggle flips one boolean input of the view you are already looking at.
//
// It is not an action: nothing else runs and nowhere else opens. It is the
// filter on the list in front of you, which is a different thing and needs a
// different mechanism — `note.list` hides checked-off to-dos, so without this
// the re-open action could never find a row to act on. A capability that
// hides part of its own data by default owes the surface a way to ask for
// the rest, and declares it as a plugin.Toggle.
type viewToggle struct {
	key, label, field string
}

// hint is how the footer and the overlay teach a declared action, an act under
// whatever words the plugin gave it. The group is derived here, from what the
// declaration is, and nothing about it is on the wire: a plugin written before
// groups existed is sorted the same as one written after.
func (a capAction) hint() hintItem { return a.hintAs(a.key, a.label) }

// hintAs is the action under another key and word, the capital that answers it
// without a form (answers.go), and still the action's: the command list says
// what it opens, and whether on the row.
func (a capAction) hintAs(key, label string) hintItem {
	it := action(key, label)
	it.target, it.safety, it.onRow = a.cap.ID, a.cap.Safety, a.src.picks()
	return it
}

// hint is a toggle's entry, in the words the view gives it (which say which way it
// is pointing). It arranges what the view shows, so it is listed with the
// other keys that do.
func (t viewToggle) hint(label string) hintItem {
	return inGroup(groupArrange, action(t.key, label))
}

// toggles are the current view's declared toggles, in the shell's shape.
func (m Model) toggles() []viewToggle {
	out := make([]viewToggle, 0, len(m.current.Toggles))
	for _, t := range m.current.Toggles {
		out = append(out, viewToggle{key: t.Key, label: t.Label, field: t.Input})
	}
	return out
}

// toggleFor resolves a key to a toggle the current view declares.
func (m Model) toggleFor(key string) (viewToggle, bool) {
	for _, t := range m.toggles() {
		if t.key == key {
			return t, true
		}
	}
	return viewToggle{}, false
}

// capActions resolves a capability's declared actions against the registry.
//
// Validate admits a target only when the same plugin declares it, so a
// target the registry cannot find is a capability the host refused after
// the declaration was read — its action simply does not appear.
func capActions(reg *registry.Registry, capID string) []capAction {
	c, ok := reg.Capability(capID)
	if !ok {
		return nil
	}
	var out []capAction
	for _, a := range c.Actions {
		target, ok := reg.Capability(a.Target)
		if !ok {
			continue
		}
		out = append(out, capAction{
			key: a.Key, label: a.Label, cap: target,
			src: sourceOf(a.Source), bare: a.Bare || a.Confirm, confirm: a.Confirm, seed: a.Seed, from: capID, section: a.Section, under: a.Under,
		})
	}
	return out
}
