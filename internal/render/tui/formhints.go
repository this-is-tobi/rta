package tui

import (
	"slices"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// fieldHints is what the box under the cursor can do beyond the keys every
// form shares — the half of a form's footer that moves with the cursor.
//
// huh draws a help line of its own for this, and every form used to show
// both: huh's "tab complete • enter next" inside the frame and rta's "enter
// next · ⇧enter submit · esc cancel" under it. Two bars, two separators, two
// words for the same key, and huh's changing per field while rta's did not.
// keys.go's whole argument is one vocabulary in one place, so huh's help is
// off (WithShowHelp) and this carries the part of it worth keeping: the keys
// a field answers to that nobody could guess from another screen — the
// filter on a picker, the editor on a body, completion on a box that offers
// it. The shared keys stay in the footer's fixed tail, where they always
// were.
//
// The first of them is the box's lead, and the only one: the bar has room for
// one beside the keys every form shares, and the rest are in the command list,
// which opens over a form as over any screen. So it is the one nobody could do
// without: space on a list that takes several, where the arrows are a guess
// anybody makes and the column picker says nowhere else what ticks a row.
//
// offers says what a free-text box can be completed from; nil means that no box
// can. A form with no field to focus yields nothing.
func fieldHints(f *huh.Form, fields int, offers func(*huh.Input) offering) []hintItem {
	if f == nil || fields == 0 {
		return nil
	}
	pick := hintItem{display: "↑↓", label: "pick", rank: rankAction, keys: []string{"up", "down", "k", "j"}, group: groupNavigate}
	switch field := bare(f.GetFocusedField()).(type) {
	case *huh.Input:
		if offers == nil {
			return nil
		}
		switch offers(field) {
		case offersOnTab:
			return []hintItem{leads(action("tab", "complete"))}
		case offersList:
			// Tab and the arrows are two ways through one list, and the bar has
			// room for one hint of the box's, so one names both. The arrows walk
			// the offer from an empty box (offerbrowse.go); k and j type letters
			// here, so only the arrows are advertised.
			complete := alias(action("tab", "complete"), "up", "down")
			complete.display = "tab/↑↓"
			return []hintItem{leads(complete)}
		}
	case *huh.Select[string]:
		return []hintItem{leads(pick), inGroup(groupOpen, action("/", "filter"))}
	case *huh.MultiSelect[string]:
		return []hintItem{leads(action("space", "toggle")), pick, inGroup(groupOpen, action("/", "filter"))}
	case *huh.Confirm:
		return []hintItem{leads(hintItem{display: "←→", label: "choose", rank: rankAction, group: groupNavigate,
			keys: []string{"left", "right", "h", "l", "y", "n"}})}
	case *huh.Text:
		// ctrl+e is rta's own binding to $EDITOR (form.go); ctrl+j is huh's
		// newline, and the one worth naming because alt+enter — huh's other
		// newline — is fast submit here and never reaches the field.
		return []hintItem{leads(action("ctrl+e", "$EDITOR")), action("ctrl+j", "new line")}
	}
	return nil
}

// offering is what a free-text box can be completed from.
type offering int

const (
	offersNothing offering = iota
	// offersOnTab is a box a press of tab asks the cluster about, which has
	// nothing to walk until it has answered.
	offersOnTab
	// offersList is a box with a list behind it.
	offersList
)

// onLastField is whether enter on the field under the cursor completes the form
// instead of moving on. It is huh's own knowledge: a field's Submit binding is
// enabled on the last field and its Next binding on every other
// (charm.land/huh/v2, WithPosition), and the form keeps that current as groups
// show and hide, so asking the binding agrees with what the key will do where
// counting fields would drift from it the moment a conditional box (hideUnless)
// appears or goes.
func onLastField(f *huh.Form) bool {
	if f == nil || f.State != huh.StateNormal {
		return false
	}
	for _, b := range f.GetFocusedField().KeyBinds() {
		if b.Enabled() && b.Help().Desc == "submit" {
			return true
		}
	}
	return false
}

// escLabel is what the key bar calls esc on a screen that is a form or a
// picker: "clear" while a filter is in force, since that is what the first
// press does there (clearFilter), and "cancel" otherwise.
func escLabel(f *huh.Form) string {
	if filterHoldsEsc(f) {
		return "clear"
	}
	return "cancel"
}

// filterHoldsEsc is whether the picker under the cursor has a filter in force,
// typed into or already applied, which is when esc is the picker's to answer.
//
// huh's own knowledge again: a Select or MultiSelect binds esc to "set filter"
// while its filter box is open and to "clear filter" once a narrowed list is
// left behind, and enables the binding only in that state. Asking the binding
// agrees with the widget where reading its filter could not, since the filter
// text is not exposed.
func filterHoldsEsc(f *huh.Form) bool {
	if f == nil || f.State != huh.StateNormal {
		return false
	}
	field := bare(f.GetFocusedField())
	switch field.(type) {
	case *huh.Select[string], *huh.MultiSelect[string]:
	default:
		return false
	}
	for _, b := range field.KeyBinds() {
		if b.Enabled() && slices.Contains(b.Keys(), "esc") {
			return true
		}
	}
	return false
}

// onFromNothing is whether msg goes on from a list with nothing in it. huh leaves the key
// without an answer in a list of one answer, which reads as a form that is stuck, and goes
// on from one of several, with what it holds never back on the screen.
func onFromNothing(f *huh.Form, msg tea.Msg) bool {
	k, pressed := msg.(tea.KeyPressMsg)
	if !pressed || f.State != huh.StateNormal {
		return false
	}
	switch keys := formKeyMap(); list := bare(f.GetFocusedField()).(type) {
	case *huh.Select[string]:
		_, on := list.Hovered()
		return !on && key.Matches(k, keys.Select.Next, keys.Select.Submit)
	case *huh.MultiSelect[string]:
		_, on := list.Hovered()
		return !on && key.Matches(k, keys.MultiSelect.Next, keys.MultiSelect.Submit)
	}
	return false
}

// offTheList is whether msg moves the cursor of a list with nothing in it, which is what
// a filter that finds nothing leaves. The form must not see it.
//
// huh counts the cursor down to the last row there is, and in a list of one answer up
// from the first row to it, and of no rows that is the row before the first. It stays
// there when the filter is cleared and the rows are back, and the next space ticks option
// -1, which ends the program. The keys that go to an end are left alone while a filter is
// typed, and a letter that also moves the cursor is one of the filter's.
func offTheList(f *huh.Form, msg tea.Msg) bool {
	k, pressed := msg.(tea.KeyPressMsg)
	if !pressed || k.Text != "" || f.State != huh.StateNormal {
		return false
	}
	var moves []key.Binding
	switch keys := huh.NewDefaultKeyMap(); list := bare(f.GetFocusedField()).(type) {
	case *huh.Select[string]:
		if _, on := list.Hovered(); !on {
			moves = []key.Binding{keys.Select.Up, keys.Select.Down, keys.Select.HalfPageUp, keys.Select.HalfPageDown}
		}
	case *huh.MultiSelect[string]:
		if _, on := list.Hovered(); !on {
			moves = []key.Binding{keys.MultiSelect.Up, keys.MultiSelect.Down, keys.MultiSelect.HalfPageUp, keys.MultiSelect.HalfPageDown}
		}
	}
	return key.Matches(k, moves...)
}

// enterFinishes is whether enter on the box under the cursor finishes the form
// rather than moving on: the box is one the form has to have answered, it holds
// an answer, and so does every other such box the form is asking about.
//
// Enter walked every box, the optional ones too, and finishing early was ctrl+s
// or shift+enter, which a person had to know. A form with one box that mattered
// and a block of connection settings the configuration already filled cost a
// press per box, or a key nobody guessed. A web form finishes on enter, and so
// does this one — from a required box only. Pressing enter down a form to look
// at what it asks is what people do (formEnterWord), so enter on a box the form
// does not need still moves on, and on the last box it still does what
// finishing does. The walk that ends early is the one that has just answered
// the last box the form needs, and the footer says so before the key is
// pressed.
//
// A picker with its filter open keeps enter, which applies the filter there.
func (cf *capForm) enterFinishes() bool {
	if cf == nil || cf.form == nil || cf.form.State != huh.StateNormal || filterHoldsEsc(cf.form) {
		return false
	}
	at := slices.Index(cf.widgets, cf.form.GetFocusedField())
	if at < 0 || at >= len(cf.fields) || !requiredHere(cf.fields[at]) {
		return false
	}
	for _, f := range cf.fields {
		if !requiredHere(f) || cf.hidden(f.Name) {
			continue
		}
		if _, answered := cf.answer(f); !answered {
			return false
		}
	}
	return true
}

// environmentAbove is whether the run form's environment picker is above the box
// under the cursor, which is when the footer says how to reach it.
//
// Not on the picker itself, and not in a form that has none: the picker is rta's
// only where the capability is one a profile can fill (reseedOnPickerMove asks
// the same), since a capability may declare an input of that name for itself.
func (cf *capForm) environmentAbove() bool {
	if cf.form == nil || cf.form.State != huh.StateNormal || !plugin.Profilable(cf.cap) {
		return false
	}
	focused := cf.form.GetFocusedField()
	picker := -1
	for i, f := range cf.fields {
		if f.Name == profileInput && i < len(cf.widgets) {
			picker = i
			break
		}
	}
	if picker < 0 {
		return false
	}
	for i := picker + 1; i < len(cf.widgets); i++ {
		if cf.widgets[i] == focused {
			return true
		}
	}
	return false
}

// formEnterWord names enter by what it does where the cursor is: "next" on every
// field but the last, and on the last the thing that completing the form does,
// which afterFormUpdate decides and this reads in the same order. A required box
// that answers the last of them finishes the form too (enterFinishes), and is
// named the same way.
//
// The footer said "next" on the last field of every form, with the ways to
// submit listed beside it as keys that were not enter — and enter ran the call,
// a write included, or saved a standing grant to an agent. The word has to be
// the one for what the key is about to do, since pressing enter down a form to
// look at its fields is what people do.
func (m Model) formEnterWord() string {
	if !m.enterSubmits() {
		return "next"
	}
	return m.sendWord()
}

// sendWord is what completing the form does.
func (m Model) sendWord() string {
	switch cf := m.form; {
	case cf.adHocFrom != nil:
		return "hold"
	case cf.configTarget != "", cf.allowTarget != "", cf.credentialEditing, cf.connEditing, cf.profileEditing:
		return "save"
	case !cf.final:
		return "next step"
	case m.current.Safety == plugin.Destructive:
		return "preview"
	}
	return "run"
}

// sendingDoes is whether completing the form changes something, and does not lead to a page
// or to more boxes that have a yes of their own.
func (m Model) sendingDoes() bool {
	switch m.sendWord() {
	case "next step", "preview":
		return false
	case "run":
		return m.current.Safety != plugin.Read
	}
	return true
}

// enterSubmits is whether enter completes the form where the cursor is, and does
// not move on to the next box.
func (m Model) enterSubmits() bool {
	return m.form != nil && (onLastField(m.form.form) || m.form.enterFinishes())
}

// offering is what in, one of the open form's boxes, can be completed from: a
// declared list, a path walk or values the operator used before, or the cluster a
// coordinate is in.
func (m Model) offering(in *huh.Input) offering {
	for name, widget := range m.form.inputs {
		if widget == in && m.form.offers[name] != nil {
			return offersList
		}
	}
	if _, _, ok := m.completionTarget(); ok {
		return offersOnTab
	}
	return offersNothing
}
