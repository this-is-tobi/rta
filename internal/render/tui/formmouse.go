package tui

import (
	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"
	"charm.land/lipgloss/v2"
)

// The mouse on a form: a click puts the cursor in the box it lands on, and the wheel
// moves the window over the boxes.
//
// **A click points and only a key answers**, as on a result (resultclick.go). A box is
// a row here, and the rows of a form shift by a line or two as the cursor moves and
// takes its help with it, so a click that also flipped a yes/no box or took an entry
// of a list would now and then answer the box beside the one it was aimed at.

// boxesOnScreen is the form of boxes the screen shows, nil for a screen without one: a
// picker, and the choice of whose palette is edited.
func (m Model) boxesOnScreen() *formLayout {
	switch {
	case m.mode == modeForm && m.form != nil:
		return m.form.layout
	case m.mode == modeTheme && m.themePick == nil && m.themeForm != nil:
		return m.themeForm.layout
	}
	return nil
}

// boxClicked is the box of l drawn on a row of the terminal, or -1.
func (m Model) boxClicked(l *formLayout, y int) int {
	over := 0
	if m.mode == modeTheme {
		if strip := m.themeStrip(); strip != "" {
			over = lipgloss.Height(strip) + 1
		}
	}
	border := 1
	spare := len(l.over) > 0 && l.over[len(l.over)-1] < 0
	line := y - m.banner - border - m.formLead(over+len(l.over), lipgloss.Height(m.footerFor(m.mode)), spare) - over
	if line < 0 || line >= len(l.over) {
		return -1
	}
	return l.over[line]
}

// formClick puts the cursor in the box that was clicked. It leaves the bar's message
// behind, as a key does.
func (m Model) formClick(l *formLayout, msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	to := m.boxClicked(l, msg.Y)
	m.flash = ""
	if to < 0 {
		return m, nil
	}
	if m.mode == modeTheme {
		m.themeForm.form = l.point(m.themeForm.form, to)
		return m.afterThemeFormUpdate(nil)
	}
	m.form.passEntry(to)
	m.form.form = l.point(m.form.form, to)
	return m.afterFormUpdate(nil)
}

// passEntry puts the environment picker back on the environment the form is built on,
// when it stands on an entry that asks for something and a click takes the cursor to
// another box. Leaving the picker is what chooses such an entry (choseEntry), for a key;
// a click has gone to the box it landed on and says nothing of the one it left.
func (cf *capForm) passEntry(to int) {
	at := cf.layout.focused(cf.form)
	if at < 0 || at == to || cf.fields[at].Name != profileInput || !cf.onEntry() {
		return
	}
	if filterHoldsEsc(cf.form) {
		cf.form = clearFilter(cf.form)
	}
	cf.answerAt(at, cf.builtOn)
}

// point moves the cursor to a box somebody pointed at. The one it was in is left as a
// key leaves it, so it says what is wrong with it; those between are not (goTo).
func (l *formLayout) point(f *huh.Form, to int) *huh.Form {
	l.free = false
	at := l.focused(f)
	if at == to || f.State != huh.StateNormal {
		return f
	}
	if at >= 0 {
		l.boxes[at].widget.Blur()
	}
	f, _ = l.goTo(f, to)
	return f
}

// scroll moves the window by rows, away from the box the cursor is in when it comes to
// that. A form is looked over before it is answered, and a wheel that dragged the
// cursor along would leave a box a notch, and say of each what is wrong with it. The
// next key is for the box the cursor is in, and the window goes back to it (follow).
// Past either end is the end: the screen is drawn after every notch, and the window
// keeps what is asked of it within the form.
func (l *formLayout) scroll(rows int) {
	l.free = true
	l.top += rows
}

// follow has the window show the box the cursor is in again.
func (l *formLayout) follow() { l.free = false }
