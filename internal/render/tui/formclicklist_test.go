package tui

import (
	"math/rand/v2"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// A click points and only a key answers, and a list the cursor leaves by one is the hard
// case of it: where its cursor stands is its answer, and it stands there still.

func TestAClickAwayFromAListLeavesItAsItReads(t *testing.T) {
	for _, path := range [][]string{
		{"end"}, {"G"}, {"/", "h"}, {"/", "o"}, {"/", "o", "enter", "shift+tab"}, {"/", "o", "down"},
	} {
		for _, to := range []string{"target", "note"} {
			m := choiceForm(t)
			m = pump(t, m, pressFor("tab"))
			for _, key := range path {
				m = pump(t, m, pressFor(key))
			}
			how := strings.Join(path, " ") + ", a click on " + to
			before := listsSay(m)
			if m = clickOn(t, m, to, 30); cursorBox(m) != to {
				t.Fatalf("%s: the cursor is in %s", how, cursorBox(m))
			}
			after := listsSay(m)
			if before["mode"] == "" || after["mode"] != before["mode"] {
				t.Errorf("%s: mode read %q and now %q", how, before["mode"], after["mode"])
			}
			asSaid(t, how, after, pump(t, m, pressFor("ctrl+s")).lastValues)
		}
	}
}

// A filter nobody finished typing is not open on a list nobody is in, and one that found
// nothing took the answer off the screen, not away.
func TestAClickAwayFromAFilterThatFindsNothingKeepsTheAnswer(t *testing.T) {
	m := choiceForm(t)
	for _, key := range []string{"tab", "end", "/", "q"} {
		m = pump(t, m, pressFor(key))
	}
	m = clickOn(t, m, "note", 30)
	if got := listsSay(m)["mode"]; got != "hard" {
		t.Errorf("mode reads %q, want the hard it was on", got)
	}
	if m = clickOn(t, m, "mode", 30); filterHoldsEsc(m.form.form) {
		t.Error("the list came back with the filter still on it")
	}
}

// The entries of the environment picker that ask for something are taken by a key. A
// click that leaves the picker on one has gone to another box and nowhere else, and the
// form is on the environment its boxes are filled from.
func TestAClickTakesNoEntryOfTheEnvironmentPicker(t *testing.T) {
	for _, entry := range []struct {
		name string
		all  bool
		is   func(string) bool
		find string
	}{
		{"ad hoc", false, func(s string) bool { return s == adHocPickLabel }, "/hoc"},
		{"other environments", false, isScopePick, "/other"},
		{"only this one", true, isScopePick, "/only"},
	} {
		open := func() Model {
			m := environmentForm(t)
			m.allEnvironments = entry.all
			m = openedOn(t, m, "db.list")
			m.form.focusField(profileInput)
			return m
		}
		reach := map[string]func(Model) Model{
			"the arrows": func(m Model) Model {
				for range 8 {
					if !entry.is(boxText(m, profileInput)) {
						m = pump(t, m, pressFor("down"))
					}
				}
				return m
			},
			"a filter": func(m Model) Model { return typed(t, m, entry.find) },
		}
		for how, to := range reach {
			how = entry.name + " by " + how
			m := to(open())
			if !entry.is(boxText(m, profileInput)) {
				t.Fatalf("premise: %s: the picker is on %q", how, boxText(m, profileInput))
			}
			// The boxes below say which environment the arrows came by last.
			filled := boxText(m, "host")
			m = clickOn(t, m, "host", 30)
			if cursorBox(m) != "host" || boxText(m, "host") != filled {
				t.Errorf("%s: the cursor is in %s, and host reads %q and not %q", how, cursorBox(m), boxText(m, "host"), filled)
			}
			same := func(when string) {
				t.Helper()
				if m.mode != modeForm || m.form.adHocFrom != nil || m.allEnvironments != entry.all {
					t.Fatalf("%s: %s took the entry", how, when)
				}
				if got := boxText(m, profileInput); got+".internal" != filled {
					t.Errorf("%s: after %s the form is on %s, filled from %s", how, when, got, filled)
				}
			}
			same("the click")
			m = typed(t, m, "x")
			same("the key after it")
			m = clickOn(t, m, profileInput, 30)
			if same("a click back on the picker"); filterHoldsEsc(m.form.form) {
				t.Errorf("%s: the picker came back filtered", how)
			}
		}

		m := pump(t, reach["the arrows"](open()), pressFor("tab"))
		if m.form.adHocFrom == nil && m.allEnvironments == entry.all {
			t.Errorf("%s: a key left the picker on the entry and it was not taken", entry.name)
		}
	}
}

// A click away from the picker while an environment is being looked for leaves it on the
// one that was found, the form filled from that one, and the cursor where it was sent.
func TestAClickAwayFromAnotherEnvironmentGoesWhereItWasSent(t *testing.T) {
	m := clickOn(t, typed(t, environmentForm(t), "/pro"), "host", 30)
	if got := on(m); got != "prod with prod.internal" {
		t.Errorf("the form is on %s", got)
	}
	if cursorBox(m) != "host" {
		t.Errorf("the cursor is in %s, want the box that was clicked", cursorBox(m))
	}
	if m = pump(t, m, pressFor("ctrl+s")); m.lastValues[profileInput] != "prod" {
		t.Errorf("sent %v, want the call on prod", m.lastValues)
	}
}

func TestEveryWayThroughAFormOfListsWithTheMouseSendsWhatItShows(t *testing.T) {
	click := func(m Model, r *rand.Rand) Model {
		return pump(t, m, tea.MouseClickMsg{X: 1 + r.IntN(78), Y: r.IntN(m.height), Button: tea.MouseLeft})
	}
	wheel := func(m Model, r *rand.Rand) Model {
		button := tea.MouseWheelDown
		if r.IntN(2) == 0 {
			button = tea.MouseWheelUp
		}
		return pump(t, m, tea.MouseWheelMsg{X: 20, Y: 6, Button: button})
	}
	for seed := range uint64(2) {
		walkLists(t, seed, map[string]func(Model, *rand.Rand) Model{"click": click, "wheel": wheel})
	}
}
