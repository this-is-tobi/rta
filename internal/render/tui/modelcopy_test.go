package tui

import (
	"reflect"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// maxModel is what a Model may weigh, a sixth over what it does. Every method of one copies
// it, and the binary holds a map of its pointers for every call made beside a copy: with
// the catalogue's list held by value it was several times this, and the maps megabytes. Held
// so, the viewport or the spinner puts it over this again.
const maxModel = 3584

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

// Every way to change a pane is tried on a copy of one, which leaves the one it was copied
// from as it was: a viewport changed through the pointer both have would turn them both.
func TestACopyOfAPaneIsChangedAlone(t *testing.T) {
	type at struct {
		width, height, line, of int
		drawn                   string
	}
	of := func(p pane) at { return at{p.Width(), p.Height(), p.YOffset(), p.TotalLineCount(), p.View()} }
	was := newPane()
	was.SetWidth(20)
	was.SetHeight(5)
	was.SetContentLines(strings.Split(strings.Repeat("a line of it\n", 40), "\n"))
	was.SetYOffset(7)
	stood := of(was)
	ways := map[string]func(*pane){
		"SetWidth":        func(p *pane) { p.SetWidth(9) },
		"SetHeight":       func(p *pane) { p.SetHeight(3) },
		"SetYOffset":      func(p *pane) { p.SetYOffset(12) },
		"SetContentLines": func(p *pane) { p.SetContentLines([]string{"another"}) },
		"ScrollUp":        func(p *pane) { p.ScrollUp(2) },
		"ScrollDown":      func(p *pane) { p.ScrollDown(2) },
		"GotoTop":         func(p *pane) { p.GotoTop() },
		"GotoBottom":      func(p *pane) { p.GotoBottom() },
		"Update":          func(p *pane) { *p, _ = p.Update(tea.KeyPressMsg{Code: tea.KeyDown}) },
	}
	for name, change := range ways {
		changed := was
		if change(&changed); of(changed) == stood {
			t.Errorf("%s changed nothing, so it shows nothing", name)
		}
		if now := of(was); now != stood {
			t.Fatalf("%s changed the pane it was copied from: %+v, was %+v", name, now, stood)
		}
	}
	var none pane
	if none.SetWidth(4); none.Width() != 4 || new(pane).View() != "" {
		t.Error("the zero pane is not an empty one")
	}
	// What only a pointer to a pane has is what can change one.
	reads := reflect.TypeFor[pane]()
	for m := range reflect.TypeFor[*pane]().Methods() {
		if _, reads := reads.MethodByName(m.Name); !reads && ways[m.Name] == nil {
			t.Errorf("%s can change a pane and is not tried here", m.Name)
		}
	}
}

// The spinner turns and takes the palette's colour in the Model that is handed on, and the
// one it was copied from keeps the frame it was on.
func TestACopyOfAModelKeepsItsSpinner(t *testing.T) {
	was := browsing(t)
	was.mode = modeRunning
	frame := was.spinner.View()
	next, _ := was.Update(was.spinner.Tick())
	if now := next.(Model).spinner.View(); now == frame {
		t.Error("a tick turned nothing, so it shows nothing")
	}
	if now := was.spinner.View(); now != frame {
		t.Errorf("a tick turned the spinner of the Model it was given: %q, was %q", now, frame)
	}
	held := was.spinner
	repainted := was
	repainted.repaint()
	if repainted.spinner == held || was.spinner != held {
		t.Error("a new palette wrote through the spinner two Models have")
	}
}
