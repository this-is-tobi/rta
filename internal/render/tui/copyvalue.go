package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/clipboard"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// copySpecFor is the one field of a capability's result meant to be copied
// to the clipboard verbatim — a generated password, a token, a UUID — as
// opposed to the whole view `y` copies as indented JSON. It is the
// declaration's Copy, read as a column when the result is a Table and as a
// key when it is a KeyValue.
//
// There is no generic way to guess which cell of an arbitrary table or
// which pair of an arbitrary KeyValue is "the value": kv.list's own first
// column is a key *name*, never the secret, which is exactly why kv reaches
// its value a different way — kv.copy, a row action that re-reads the value
// from the store by key. gen has no store to re-read: a generated password
// exists only in the result already on screen, so its capabilities declare
// Copy instead, against the value already in memory rather than by
// re-running anything. Validate refuses Copy beside an action bound to "c":
// the action is checked first and would claim every press, leaving the copy
// dead with a hint that never fires.
func copySpecFor(c plugin.Capability) (copySpec, bool) {
	if c.Copy == "" {
		return copySpec{}, false
	}
	return copySpec{column: c.Copy, pair: c.Copy}, true
}

type copySpec struct {
	column string // view.Table: header name of the cell to copy
	pair   string // view.KeyValue: Key of the pair to copy
}

// copyValue extracts the value spec names from v — the raw string, never
// whatever a renderer chose to display for it. ok is false when v is not
// the shape spec expects, the named column/pair is absent, or the field is
// one every renderer must mask (Redacted): copying it whole would undo
// exactly the protection that marking gives it on screen.
//
// A Table only qualifies with exactly one row. A multi-row result (e.g.
// gen.password --count 5) has no row-selection UI to choose among: that
// requires a capability with row actions declared in capActionSpecs, which
// a stateless generator has none of by construction — there is nothing to
// act on a generated value *with*. Without this restriction "copy" would
// silently always mean "copy the first row", with no way to reach the
// rest — that is what copyChoices and copypick.go's picker are for
// instead: asking, rather than guessing. One row has no such ambiguity: it
// is unambiguously the value the screen is showing.
func copyValue(spec copySpec, v view.View) (value string, ok bool) {
	switch vv := v.(type) {
	case view.Table:
		if spec.column == "" || len(vv.Rows) != 1 || vv.IsRedacted(spec.column) {
			return "", false
		}
		for i, c := range vv.Columns {
			if c.Name == spec.column && i < len(vv.Rows[0]) {
				return vv.Rows[0][i], true
			}
		}
	case view.KeyValue:
		if spec.pair == "" || vv.IsRedacted(spec.pair) {
			return "", false
		}
		for _, p := range vv.Pairs {
			if p.Key == spec.pair {
				return p.Value, true
			}
		}
	}
	return "", false
}

// copyChoices lists the values spec names across every row of v, in row
// order — for copypick.go's picker, which exists for exactly the case
// copyValue declines: more than one row, and so no single value to copy
// without asking which. ok is false under the same conditions copyValue
// refuses (not a Table, the column absent, or Redacted) — a spec that
// cannot name a value unambiguously with one row cannot name one
// per-row either, for the same reason.
//
// Unlike copyValue there is no row-count restriction here — a table with
// exactly one row would already have been handled by copyValue, so this is
// only ever reached with zero rows (values comes back empty, ok false) or
// several (every one of them offered).
func copyChoices(spec copySpec, v view.View) (values []string, ok bool) {
	tbl, isTable := v.(view.Table)
	if !isTable || spec.column == "" || tbl.IsRedacted(spec.column) {
		return nil, false
	}
	col := -1
	for i, c := range tbl.Columns {
		if c.Name == spec.column {
			col = i
			break
		}
	}
	if col == -1 {
		return nil, false
	}
	for _, row := range tbl.Rows {
		// Rows are allowed to be shorter than the column list (view.Table's
		// own contract); one that has nothing under this column offers
		// nothing to choose, rather than aborting every other row's chance.
		if col < len(row) {
			values = append(values, row[col])
		}
	}
	return values, len(values) > 0
}

// copyHint returns the footer hint a capability's Copy offers for v, if any
// — shared between resultView (a result on screen) and dashFooter (a tile's
// own, without opening it): "copy value" when exactly one value is
// addressable, "copy which value?" when there is more than one and the
// picker is what "c" opens instead, and ok false when there is nothing to
// copy at all.
func copyHint(c plugin.Capability, v view.View) (hintItem, bool) {
	spec, ok := copySpecFor(c)
	if !ok {
		return hintItem{}, false
	}
	if _, has := copyValue(spec, v); has {
		return action("c", "copy value"), true
	}
	if _, has := copyChoices(spec, v); has {
		return action("c", "copy which value?"), true
	}
	return hintItem{}, false
}

// copyOrPick is what "c" does against v: copy the one addressable value
// immediately, or open the picker when spec names more than one. Shared by
// modeResult's "c" (a result on screen) and the dashboard's tile "c" (a
// tile's own view, without opening it) — the two places a copySpecs-named
// capability's output can be looked at. cap is threaded through only for
// the picker's own panel head — copyValue's direct-copy path needs
// nothing about identity beyond spec, which already named the field.
// returnTo is where the picker closes back to; it means nothing when
// copyValue resolves directly, since no mode change happens in that case.
func (m Model) copyOrPick(spec copySpec, cap plugin.Capability, v view.View, returnTo mode) (tea.Model, tea.Cmd) {
	if val, ok := copyValue(spec, v); ok {
		return m, copyInBackground(val, copiedValue)
	}
	if _, found := copyChoices(spec, v); found {
		return m.startCopyPick(spec, cap, v, returnTo)
	}
	return m, nil
}

// copyValueToClipboard puts value on the system clipboard directly, through
// internal/clipboard — the same stdin-only subprocess mechanism kv.copy
// uses, never tea.SetClipboard's OSC 52 escape sequence.
//
// OSC 52 is what `y` (copy the whole view as JSON) sends beside this one, and
// that is the right tool there: a person pasting a data blob into an editor
// expects structure, and over ssh only OSC 52 reaches the local machine. It is
// the wrong tool here. json.MarshalIndent inserts a real
// newline between every field, and most places a generated secret gets
// pasted — a password field, a shell prompt, `kubectl create secret
// --from-literal` — read a newline as Enter: the paste submits, or the
// command runs, after whatever text preceded the break, and the rest of the
// value is silently gone. The same subprocess kv already proved out — value
// on stdin, never argv — sidesteps that entirely, along with OSC 52's own
// payload-length limits in tmux and older terminals: what lands on the
// clipboard is the exact bytes generated, one unbroken value, whatever its
// length or alphabet.
func copyValueToClipboard(value string) *view.Error {
	ok, failed, tried := clipboard.Copy([]byte(value))
	if ok {
		return nil
	}
	if len(failed) > 0 {
		return view.Errorf("tui.clipboard.failed",
			"no clipboard program would take the value: %s", strings.Join(failed, ", "))
	}
	return view.Errorf("tui.clipboard.missing",
		"no clipboard program on this machine — install one of: %s", strings.Join(tried, ", "))
}

// copiedMsg is what a copy says when it is done: a flash for the footer, or a
// refusal when the copy failed and nothing was put anywhere.
//
// The copy waits on a program outside this one (internal/clipboard bounds each
// at five seconds), and the program's loop is what draws the screen and reads
// the keys. Run inside the key's own handler, a slow compositor or a wrapper
// waiting on a lock stopped everything — the spinner, every tile's refresh,
// the next key — until it answered, and the footer said nothing while it did.
// The key now returns at once and the copy reports back through here.
type copiedMsg struct {
	flash   string
	refusal string
}

// copyInBackground copies value on a command of its own and reports the
// outcome through outcome, which turns the result into what the screen says.
// The value is handed over by value: nothing of the model is read off the
// loop.
func copyInBackground(value string, outcome func(*view.Error) copiedMsg) tea.Cmd {
	return func() tea.Msg { return outcome(copyValueToClipboard(value)) }
}

// copiedValue is the outcome of copying one generated or chosen value: said as
// a refusal when it failed, since nothing was copied and the value is still
// only on the screen.
func copiedValue(err *view.Error) copiedMsg {
	if err != nil {
		return copiedMsg{refusal: "not copied: " + err.Error()}
	}
	return copiedMsg{flash: "copied value"}
}

// textShown is the text an answer is, where it is one, and what `y` copies of it: a
// patch or a manifest is copied to be put in a file, and as the JSON of a view it is a
// string with its line breaks spelled out. As the screen has it, which is as a pipe is
// handed it.
func (m Model) textShown() (string, bool) {
	t, ok := m.result.view.(view.Text)
	return t.Body, ok && t.Body != ""
}

// copiedText is the outcome of `y` on a text, sent both ways as the JSON of any other
// answer is (copiedJSONOf).
func copiedText(err *view.Error) copiedMsg {
	if err != nil {
		return copiedMsg{flash: "sent the text to the terminal — it pastes only where the terminal accepts that"}
	}
	return copiedMsg{flash: "copied the text"}
}

// copiedJSONOf is the outcome of `y` on anything else, which sends the view to the system
// clipboard and to the terminal at once. OSC 52 alone is silent when the
// terminal does not take it, so the flash says which of the two is certain:
// a failed system copy is a flash and not a refusal, because the terminal was
// still sent the value and may have kept it. what is how much of the answer
// went where it is not all of it (copyInView), "" where it is: "copied 64
// rows, 5 columns as JSON" against "copied as JSON".
func copiedJSONOf(what string) func(*view.Error) copiedMsg {
	if what != "" {
		what = " " + what
	}
	return func(err *view.Error) copiedMsg {
		if err != nil {
			return copiedMsg{flash: "sent" + what + " to the terminal as JSON — it pastes only where the terminal accepts that"}
		}
		return copiedMsg{flash: "copied" + what + " as JSON"}
	}
}
