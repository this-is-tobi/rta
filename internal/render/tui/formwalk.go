package tui

import (
	"reflect"

	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"
)

// Moving over the boxes of a form, and asking them whether what they hold is right.
//
// huh moves the cursor a box at a time, and validates a box as it is left. Both are
// kept: a move is always huh's own, so whatever a widget does as the cursor comes and
// goes still happens. What is added is a destination, which huh has no notion of, and
// the order a person reads in: the form goes to the first box it refuses, where huh
// stays on the last with nothing under the cursor and an error it does not say.

// next is the box asked about after box i, or before it where by is -1, and -1 when
// there is none.
func (l *formLayout) next(i, by int) int {
	for i += by; i >= 0 && i < len(l.boxes); i += by {
		if l.boxes[i].asked() {
			return i
		}
	}
	return -1
}

// check asks every box whether what it holds is right, one the cursor never came to
// included, and is the first that says no, or -1.
//
// Leaving a box is what makes a widget say, and a widget left twice is in the state it
// was in, so the one the cursor is in is given it back.
func (l *formLayout) check(f *huh.Form) int {
	first := -1
	for i, b := range l.boxes {
		if !b.asked() {
			continue
		}
		b.widget.Blur()
		if first < 0 && b.widget.Error() != nil {
			first = i
		}
	}
	f.GetFocusedField().Focus()
	return first
}

// goTo moves the cursor to box to, from either side of it, and says whether it is
// there.
//
// The boxes it passes are not being left by anybody, and are not validated (walking):
// a credential asked again is empty, and every box passed would have said that it is
// required over the reason the form was opened to give. What a box already refuses is
// put aside for the walk, since huh keeps the cursor on a page (hideUnless) until
// every box of it is right, and is asked again after it.
//
// It counts nothing: a page a condition hides is a box a count would have stepped
// past, and a move on from the last box submits the form, which this must never do.
func (l *formLayout) goTo(f *huh.Form, to int) (*huh.Form, bool) {
	if to < 0 || to >= len(l.boxes) || !l.boxes[to].asked() || f.State != huh.StateNormal {
		return f, false
	}
	var refused []huh.Field
	for _, b := range l.boxes {
		if b.widget.Error() != nil {
			refused = append(refused, b.widget)
		}
	}
	l.walking = true
	for _, w := range refused {
		w.Blur()
	}
	for range l.boxes {
		at := l.focused(f)
		by, step := 1, huh.NextField
		if to < at {
			by, step = -1, huh.PrevField
		}
		if at == to || l.next(at, by) < 0 {
			break
		}
		f = settleForm(f, step())
	}
	l.walking = false
	for _, w := range refused {
		w.Blur()
	}
	f.GetFocusedField().Focus()
	return f, l.focused(f) == to
}

// leave answers a move off the box the cursor is in where huh would not make it, and
// says whether it did: from the last box while a box of the form is refused, which is
// finishing it and goes to the first of them, and off a page that holds a box that is
// refused.
func (l *formLayout) leave(f *huh.Form, msg tea.Msg) (*huh.Form, bool) {
	by := 0
	switch reflect.TypeOf(msg) {
	case reflect.TypeOf(huh.NextField()):
		by = 1
	case reflect.TypeOf(huh.PrevField()):
		by = -1
	}
	at := l.focused(f)
	if by == 0 || at < 0 || f.State != huh.StateNormal {
		return f, false
	}
	to := l.next(at, by)
	if to >= 0 || by < 0 {
		l.boxes[at].widget.Blur()
		if len(f.Errors()) == 0 {
			return f, false
		}
	} else if to = l.check(f); to < 0 {
		return f, false
	}
	f, _ = l.goTo(f, to)
	return f, true
}
