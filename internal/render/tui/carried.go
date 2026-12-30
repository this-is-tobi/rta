package tui

import (
	"maps"
	"slices"

	"github.com/this-is-tobi/rta/internal/inputgroup"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What a key that runs at once takes along from the page it was pressed on, beside the
// row's own values and the connection (connectionGiven). The rule is plugin.Action's.
//
// **A form shows everything the page was read with, and a run shows nothing.** The boxes
// of a form are seeded with every input the two capabilities share (continuing), because
// a person reads them before it runs. What goes along here is read by nobody first, so it
// is only what says where the record is: a page of pods read in one namespace opened its
// rows in whichever the configuration names, and the audit of one project asked its
// question of the folder rta was started in, under a page that named the other.

// windowInputs are the names a capability gives the inputs that say how much of a list it
// shows and from where: `limit` and `page`, which the TUI knows already (moreRows,
// pageInput), and the others the catalogue uses for the same two things.
//
// By name because nothing else tells them from an input that says which record: a
// revision is an Int as a limit is, and a branch a word as `since` is.
var windowInputs = []string{"limit", "count", "lines", "depth", "page", "offset", "cursor",
	"after", "before", "since", "until", "all"}

// goesAlong is what the page c, given onScreen, hands to a's target over base, and whether
// the page was given something its key cannot hand over and the call would be another one
// without.
//
// That is a Local input: only a person gives one, so the key opens the form instead, which
// has it in its box. Not one that is part of the connection, which has a rule of its own
// (connectionGiven), nor a secret, which is asked for or supplied by what supplied it to
// the page (quickRunFrom).
//
// A key that reads nothing off the screen is not handed what the page takes by its place,
// which is the record the page is about: it says it needs nobody's identity, and one that
// acts on the page's record says so (plugin.ActionSelf). Handed the folder on screen, the
// key that goes to the first one went nowhere.
//
// A switch goes along to a read and never to a call that changes something: it is what
// makes a call reach past the one record, and nobody read this one before it ran. One that
// reads past another input (plugin.Field.Widens) goes along to neither, since the row is in
// one of the places it read.
func (m Model) goesAlong(a capAction, target, c plugin.Capability, onScreen, base map[string]any) (along map[string]any, asked bool) {
	cursors := cursorInputs(m.result.raw)
	for _, f := range target.Inputs {
		v, given := onScreen[f.Name]
		if _, held := base[f.Name]; !given || held || a.said[f.Name] {
			continue
		}
		on := slices.IndexFunc(c.Inputs, func(o plugin.Field) bool { return o.Name == f.Name && o.Type == f.Type })
		switch {
		case on < 0, f.Type.Sensitive(), inputgroup.Connection(target, f),
			a.src == srcNone && (f.Positional || c.Inputs[on].Positional),
			slices.Contains(windowInputs, f.Name), slices.Contains(cursors, f.Name),
			f.Type == plugin.Bool && (target.Safety != plugin.Read || f.Widens != "" || c.Inputs[on].Widens != ""):
			continue
		case f.Local || c.Inputs[on].Local:
			asked = asked || v != nil && v != "" && v != false
			continue
		}
		if along == nil {
			along = map[string]any{}
		}
		along[f.Name] = v
	}
	return along, asked
}

// saidByRow are the inputs of a's target that the row at speaks for: its key, each one a
// cell may fill that has a column there, with a value or without, and each one the action
// says it leaves alone (plugin.NoColumn).
func (a capAction) saidByRow(at rowCursor) map[string]bool {
	if a.src != srcRow || at.row < 0 || at.row >= len(at.table.Rows) {
		return nil
	}
	said := map[string]bool{}
	for _, f := range a.place() {
		said[f.Name] = true
	}
	for input, column := range a.seed {
		if column == plugin.NoColumn {
			said[input] = true
		}
	}
	for _, f := range a.cap.Inputs {
		if _, col := a.columnFor(f, at.table, at.table.Rows[at.row]); f.Seedable() && col >= 0 {
			said[f.Name] = true
		}
	}
	return said
}

// leftOpen is what of onScreen the boxes of a form may show: every input the row does not
// speak for. A cell that is empty says there is none, and one that is shown escaped that
// nobody knows what it is; what the list was asked for is the answer to neither.
func (a capAction) leftOpen(onScreen map[string]any) map[string]any {
	open := maps.Clone(onScreen)
	maps.DeleteFunc(open, func(name string, _ any) bool { return a.said[name] })
	return open
}

// cursorInputs are the inputs the lists of v name as taking their next page.
func cursorInputs(v view.View) []string {
	switch t := v.(type) {
	case view.Table:
		if t.Page != nil && t.Page.Input != "" {
			return []string{t.Page.Input}
		}
	case view.Sections:
		var out []string
		for _, it := range t.Items {
			out = append(out, cursorInputs(it.View)...)
		}
		return out
	}
	return nil
}

// checkoutGave is what the checkout rta works in gives a run of c with in, by input: the
// repository a page is about when nobody named one (plugin.Field.Checkout).
//
// Kept with the answer, because the next call may not be given it. A read declares that
// the checkout fills its repository and a call that changes something cannot, so a page
// that found one there had keys that found none, or the configuration's: `retry` on a run
// of the clone's own repository went to another.
func checkoutGave(c plugin.Capability, in plugin.Inputs) map[string]any {
	var gave, resolved map[string]any
	for name, from := range plugin.Sources(c, in) {
		if from.Layer != plugin.LayerCheckout {
			continue
		}
		if gave == nil {
			gave, resolved = map[string]any{}, plugin.Resolve(c, in)
		}
		gave[name] = resolved[name]
	}
	return gave
}
