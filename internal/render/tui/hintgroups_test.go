package tui

import (
	"context"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// formStates are the screens that hand every key to a field, which
// advertisedScreens leaves out: their hints are no less a part of the
// keyboard, and the overlay will list them as soon as a form offers it.
func formStates() map[string]func(*testing.T) (Model, mode) {
	field := func(f plugin.Field) func(*testing.T) (Model, mode) {
		return func(t *testing.T) (Model, mode) {
			noHistory(t)
			run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil }
			c := plugin.Capability{ID: "demo.thing", Summary: "s", Safety: plugin.Write,
				Inputs: []plugin.Field{f, {Name: "other", Type: plugin.String}}, Run: run}
			m := New(fastFormRegistry(t, c), config.Dashboard{}, nil)
			sized, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
			opened, _ := sized.(Model).open(c)
			fm := opened.(Model)
			if fm.mode != modeForm {
				t.Fatalf("mode = %v, want a form", fm.mode)
			}
			return fm, modeForm
		}
	}
	return map[string]func(*testing.T) (Model, mode){
		"a form on a plain box": field(plugin.Field{Name: "name", Type: plugin.String}),
		"a form on a box that completes": field(plugin.Field{Name: "tag", Type: plugin.String,
			Suggest: func(context.Context, plugin.Request) []string { return []string{"x"} }}),
		"a form on a picker":       field(plugin.Field{Name: "kind", Type: plugin.String, Options: []string{"a", "b"}}),
		"a form on a multi-picker": field(plugin.Field{Name: "kinds", Type: plugin.StringSlice, Options: []string{"a", "b"}}),
		"a form on a yes or no":    field(plugin.Field{Name: "force", Type: plugin.Bool}),
		"a form on a body":         field(plugin.Field{Name: "body", Type: plugin.Text}),
		"the theme editor": func(t *testing.T) (Model, mode) {
			m, _ := realModel(t, 100, 40)
			m.selected = 1
			m = press(t, m, "t")
			if m.mode != modeTheme {
				t.Fatalf("t opened %v, want the theme editor", m.mode)
			}
			return m, modeTheme
		},
		"a connection picker": func(t *testing.T) (Model, mode) {
			m := inCatalogue(t, addModel(t, twoInstanceConfig(), config.Dashboard{}), "db.slow")
			m, _ = plus(m)
			if m.mode != modePick {
				t.Fatalf("+ opened %v, want the picker", m.mode)
			}
			return m, modePick
		},
	}
}

// hintStates is every state whose hints are read back as a keyboard: the
// screens the footer is held to, the states those leave out, and the forms.
func hintStates() map[string]func(*testing.T) (Model, mode) {
	states := advertisedScreens()
	for name, build := range formStates() {
		states[name] = build
	}
	states["the dashboard while a call waits"] = func(t *testing.T) (Model, mode) {
		m, _ := realModel(t, 120, 40)
		m.selected = 1
		return learn(t, m, oneCall()), modeDashboard
	}
	states["the search box open"] = func(t *testing.T) (Model, mode) {
		m, _ := realModel(t, 120, 40)
		return press(t, m, "/"), modeDashboard
	}
	states["the catalogue while a filter is typed"] = func(t *testing.T) (Model, mode) {
		return filterFor(t, browsing(t), "demo"), modeBrowse
	}
	states["a list while a filter is typed"] = func(t *testing.T) (Model, mode) {
		return filterRows(t, deploysOn(t, 60, 100, 14), "orbit"), modeResult
	}
	states["a list of a page while a filter is typed"] = func(t *testing.T) (Model, mode) {
		return filterRows(t, machineOn(t, machinePage(), 100, 24), "disk"), modeResult
	}
	states["a page with a list while a search is typed"] = func(t *testing.T) (Model, mode) {
		return searchFor(t, machineOn(t, machinePage(), 100, 24), "core1"), modeResult
	}
	states["note.list with its toggle"] = func(t *testing.T) (Model, mode) {
		return screenOf(t, "note.list", nil), modeResult
	}
	return states
}

// ungrouped says the hint is in none of the groups the overlay draws: it has no
// group, or one the overlay has no header for.
func ungrouped(it hintItem) bool { return !slices.Contains(groups, it.group) }

// A key the overlay cannot sort is a key it sorts wrongly: every hint says which
// part of the keyboard it belongs to. The states are the ones the footer is held
// to, so a key added to a screen later is caught on that screen the day it lands.
func TestEveryHintHasAGroup(t *testing.T) {
	for name, build := range hintStates() {
		t.Run(name, func(t *testing.T) {
			m, screen := build(t)
			items := m.footerItems(screen)
			if len(items) == 0 {
				t.Fatalf("%s advertises nothing", name)
			}
			for _, it := range items {
				if ungrouped(it) {
					t.Errorf("%s: %q %q has no group", name, it.display, plain(it.label))
				}
			}
		})
	}
}

// The armed answer and the dialog build their own bars, and neither goes through
// footerItems the way a screen does.
func TestTheBarsOfTheGatesHaveGroupsToo(t *testing.T) {
	parkCall(t, "note.rm", "2", "would remove note 2")
	armed := press(t, screenOf(t, "agent.pending", nil), "a")
	if armed.armed == nil {
		t.Fatal("a did not arm an answer")
	}
	for _, it := range armed.armedItems() {
		if ungrouped(it) {
			t.Errorf("the armed answer's %q %q has no group", it.display, plain(it.label))
		}
	}
	for _, it := range filteringItems() {
		if ungrouped(it) {
			t.Errorf("the catalogue's filter box has %q %q with no group", it.display, it.label)
		}
	}
	for _, it := range searchEditingItems() {
		if ungrouped(it) {
			t.Errorf("the search box has %q %q with no group", it.display, it.label)
		}
	}
}

// An action a plugin declares is an act and a view toggle arranges the view, and
// that is derived where the declaration becomes a hint, so a plugin has nothing
// to say and nothing on the wire changes.
func TestADeclaredActionIsActAndAToggleIsArrange(t *testing.T) {
	reg := realRegistry(t)
	actions, toggles := 0, 0
	for _, c := range reg.Capabilities() {
		for _, a := range capActions(reg, c.ID) {
			actions++
			if got := a.hint().group; got != groupAct {
				t.Errorf("%s declares %q (%s) and it is listed under %q, want Act", c.ID, a.key, a.label, got)
			}
		}
		for _, tg := range (Model{current: c}).toggles() {
			toggles++
			if got := tg.hint(tg.label).group; got != groupArrange {
				t.Errorf("%s declares the toggle %q (%s) and it is listed under %q, want Arrange", c.ID, tg.key, tg.label, got)
			}
		}
	}
	if actions == 0 || toggles == 0 {
		t.Fatalf("the built-ins declare %d actions and %d toggles, and the test reads neither", actions, toggles)
	}

	notes := screenOf(t, "note.list", nil)
	for _, it := range notes.footerItems(modeResult) {
		if it.display == "A" && it.group != groupArrange {
			t.Errorf("note.list's toggle %q is listed under %q on the page, want Arrange", it.label, it.group)
		}
	}
}

// The way out is part of moving around, wherever a screen puts it.
func TestTheWayOutIsNavigate(t *testing.T) {
	for name, build := range hintStates() {
		m, screen := build(t)
		for _, it := range m.footerItems(screen) {
			if (it.display == "esc" || it.display == "q" || it.display == "ctrl+c") && it.group != groupNavigate {
				t.Errorf("%s: %q %q is the way out and is listed under %q", name, it.display, it.label, it.group)
			}
		}
	}
}
