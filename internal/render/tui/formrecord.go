package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// formSubject is what a form's title says it is about. In parts, because a title that is too
// long is cut, and where depends on what it says: one that names a record loses the middle
// of the name.
type formSubject struct {
	// said comes first and is cut last: the whole of it for a form that is about a call or
	// a first stage's answer, the word of the key for one that is about a record.
	said string
	// record is the name of that record, and beside what else says which one it is.
	record, beside string
}

// whole is the subject with nothing cut.
func (s formSubject) whole() string { return s.said + s.record + s.beside }

// in is the subject in room cells, where what is beside the name leaves the name half of
// them at least.
//
// The middle of the name goes and not its end, where every other title is cut. The records
// of one list begin alike, being in one folder, and end in what each one is, so the start
// and the end tell them apart and a start alone does not.
func (s formSubject) in(room int) string {
	room -= lipgloss.Width(s.said)
	forName := max(room-lipgloss.Width(s.beside), room/2)
	name := cutMiddle(s.record, forName, forName/2)
	rest := room - lipgloss.Width(name)
	return s.said + name + cutMiddle(s.beside, rest, rest/2)
}

// aboutRecord is what the form a's key opens for c says it is for, given base, which is
// what the row, the node or the page answered: the word of the key, and the record it was
// pressed on. `restart: web-1 (namespace shop)`.
//
// **A form does not draw a box for what it was given**, so without this nothing on the
// screen says which record is about to change: the title was c's summary, the same for
// every row, and somebody who looked away had to leave the form to find out. A box that is
// drawn is not said here, since it can be changed under the title.
//
// The name is what c takes by its place, as on a command line, and the rest is said as the
// confirming step says it (inputsOnly): the name of the input and its value, and no secret,
// which a box would mask and a title does not. A switch is left out: it says how the call
// reads the others (rowNamesOne).
//
// Each value as a record is shown to whoever decides about it (textclean.Record), quoted
// where it holds a space as well as where it would not read as itself. Whoever named the
// record could otherwise write the brackets in the name, and choose what the title says
// the form is for.
//
// Empty where base answers nothing, as for a key that acts on no record: unless its list is
// another machine's, whose name is then all there is to say. Empty on the form of a lock
// too, whose title follows its boxes (aboutLock), and on that of a grant, whose title is
// the call it answers (allowTitle).
func aboutRecord(a capAction, c plugin.Capability, base map[string]any) formSubject {
	if c.ID == lockCapability || c.ID == allowCapability {
		return formSubject{}
	}
	var named, beside []string
	for _, f := range c.Inputs {
		if f.Type.Sensitive() || f.Type == plugin.Bool {
			continue
		}
		value := ""
		if v, held := base[f.Name]; held {
			value = asTyped(v)
		}
		switch {
		case value == "":
		case f.Positional:
			named = append(named, textclean.Record(value))
		default:
			beside = append(beside, f.Name+" "+textclean.Record(value))
		}
	}
	// A key onto another plugin's capability says nothing of its own: its label is the word
	// of whoever drew the list, which could call lifting a lock "show" over the form that
	// lifts it. The head names the capability already, so the record follows it as it
	// follows that name on the line such a key asks (lineFor).
	said := a.label + ": "
	if a.foreign() {
		said = ""
	}
	about := formSubject{said: said, record: strings.Join(named, " "), beside: strings.Join(beside, ", ")}
	switch {
	case about.record == "" && about.beside == "":
		return formSubject{}
	case about.record == "":
		about.record, about.beside = about.beside, ""
	case about.beside != "":
		about.beside = " (" + about.beside + ")"
	}
	return about
}

// startFormOf is startFormWith for the form a's key opens, titled about where the form does
// not say already what it is for (aboutCall).
func (m Model) startFormOf(a capAction, c plugin.Capability, base, prev map[string]any, about formSubject) (tea.Model, tea.Cmd) {
	opened, cmd := m.startFormWith(c, base, prev)
	if form := opened.(Model).form; form != nil {
		form.nameByKind = a.asked
		if form.about == (formSubject{}) {
			form.about = about
		}
	}
	return opened, cmd
}
