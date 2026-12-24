package tui

import (
	"reflect"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// maxModel is what a Model may weigh, twice over what it does. Every method of one copies
// it, and the binary holds a map of its pointers for every call made beside a copy: with
// the catalogue's list held by value it was several times this, and the maps megabytes.
const maxModel = 16 << 10

func TestAModelIsCheapToCopy(t *testing.T) {
	m := reflect.TypeFor[Model]()
	if m.Size() <= maxModel {
		return
	}
	for i := range m.NumField() {
		if f := m.Field(i); f.Type.Size() > maxModel/8 {
			t.Logf("%s is %d bytes: hold it behind a pointer that is replaced and not written through", f.Name, f.Type.Size())
		}
	}
	t.Errorf("a Model is %d bytes, want %d at most", m.Size(), maxModel)
}

// A Model is a value: what was copied before a key is as it was after it, whichever way the
// list was changed. The update loop hands out one while it holds another, and a key that
// asks first goes back to the one it had.
func TestACopyOfAModelKeepsItsCatalogue(t *testing.T) {
	type at struct {
		index, width, height int
		filter               list.FilterState
	}
	of := func(m Model) at { return at{m.list.Index(), m.list.Width(), m.list.Height(), m.list.FilterState()} }
	after := func(msgs ...tea.Msg) func(Model) Model {
		return func(m Model) Model {
			for _, msg := range msgs {
				next, _ := m.Update(msg)
				m = next.(Model)
			}
			return m
		}
	}
	was := browsing(t)
	was.changedList().Select(0)
	stood := of(was)
	for name, change := range map[string]func(Model) Model{
		"a key":     after(tea.KeyPressMsg{Code: tea.KeyDown}),
		"the wheel": after(tea.MouseWheelMsg{Button: tea.MouseWheelDown}),
		"a filter":  after(tea.KeyPressMsg{Code: '/', Text: "/"}, tea.KeyPressMsg{Code: 'k', Text: "k"}),
		"a resize":  after(tea.WindowSizeMsg{Width: 60, Height: 20}),
		// Off the name of a plugin and onto a capability.
		"settling the cursor": func(m Model) Model { m.settleCursor(true); return m },
	} {
		if now := of(change(was)); now == stood {
			t.Errorf("%s changed nothing, so it shows nothing", name)
		}
		if now := of(was); now != stood {
			t.Fatalf("%s moved the list of the Model it was given: %+v, was %+v", name, now, stood)
		}
	}
	// A frame sizes the list for the bar it draws, and is drawn of a Model somebody keeps.
	small := was
	small.width, small.height = 60, 20
	if _ = small.browseView(); of(small) != stood {
		t.Errorf("a frame changed the list of the Model it draws: %+v, was %+v", of(small), stood)
	}
}
