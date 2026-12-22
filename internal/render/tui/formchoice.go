package tui

import (
	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"
)

// What a list of a form answers.
//
// huh writes the answer of a list of one answer as some keys move its cursor and not as
// others do: the arrows write it, and `end` and a filter being typed leave it as it was
// until enter goes on from the list. The cursor leaves in other ways too, and then a list
// that showed one option answered another: the row it became named the old one, or the
// call was sent with one no row had shown. So the form writes it, after every message,
// and there is one rule for all of them: **the option the cursor is on is the answer.**

// choiceAt is the list of one answer box i is, nil for any other box.
func (cf *capForm) choiceAt(i int) *huh.Select[string] {
	if i < 0 || i >= len(cf.widgets) {
		return nil
	}
	list, _ := bare(cf.widgets[i]).(*huh.Select[string])
	return list
}

// choose makes the option the cursor of each list is on the answer of its box.
//
// The filter is typed in while the cursor is in the list and no longer: a list that is
// left lets it go (letGo), or it would be open on a box nobody is in and take the first
// key of whoever comes back. What the box answered before it was opened is kept
// meanwhile (stood), for the filter that finds nothing or is given up.
func (cf *capForm) choose() {
	focused := cf.layout.focused(cf.form)
	for i, f := range cf.fields {
		if i != focused {
			cf.letGo(i)
		}
		list := cf.choiceAt(i)
		if list == nil {
			continue
		}
		at, on := list.Hovered()
		if !on {
			continue
		}
		if at != *cf.bindings[f.Name] {
			cf.syncs[f.Name].Set(at)
		}
		if !list.GetFiltering() {
			cf.stood[f.Name] = at
		}
	}
}

// letGo closes the filter somebody is typing in list i, and says whether it had found
// nothing. The rows stay the ones it found, as after the list's own key for it, and one
// that found none is given up: the list is whole again, on the answer that stood.
func (cf *capForm) letGo(i int) (nothing bool) {
	var found bool
	switch list := bare(cf.widgets[i]).(type) {
	case *huh.Select[string]:
		if !list.GetFiltering() {
			return false
		}
		_, found = list.Hovered()
	case *huh.MultiSelect[string]:
		if !list.GetFiltering() {
			return false
		}
		_, found = list.Hovered()
	default:
		return false
	}
	bare(cf.widgets[i]).Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !found {
		cf.answerAt(i, cf.stood[cf.fields[i].Name])
	}
	return !found
}

// answerAt puts list i, whole, on one of its options. huh has a list look for its answer
// when it is told where that is kept, and at no other time: a filter that is cleared
// leaves the cursor as many rows down as it was among the rows the filter had found.
func (cf *capForm) answerAt(i int, answer string) {
	if list := cf.choiceAt(i); list != nil {
		cf.syncs[cf.fields[i].Name].Set(answer)
		list.Accessor(cf.syncs[cf.fields[i].Name])
	}
}
