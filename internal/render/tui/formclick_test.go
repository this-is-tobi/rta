package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A form takes the mouse as every screen with rows does: a click puts the cursor in
// the box it lands on, and the wheel moves the window over the boxes and nothing else.

// cursorBox is the name of the box the cursor is in.
func cursorBox(m Model) string {
	at := m.form.layout.focused(m.form.form)
	if at < 0 {
		return ""
	}
	return m.form.layout.boxes[at].name
}

// clickOn is m after a left click on the screen's row that begins with a box's name,
// x cells in.
func clickOn(t *testing.T, m Model, name string, x int) Model {
	t.Helper()
	rows := screenLines(m)
	for i, row := range rows {
		if inner, ok := strings.CutPrefix(row, "│"); ok {
			if _, at := rowNamed([]string{strings.TrimSuffix(inner, "│")}, name); at == 0 {
				return pump(t, m, tea.MouseClickMsg{X: x, Y: i, Button: tea.MouseLeft})
			}
		}
	}
	t.Fatalf("%s is not on the screen:\n%s", name, strings.Join(rows, "\n"))
	return m
}

func TestAClickPutsTheCursorInTheBoxItLandsOn(t *testing.T) {
	m := rowsForm(t, 80, 24)
	if mode := m.View().MouseMode; mode != tea.MouseModeCellMotion {
		t.Fatalf("a form asks for mouse mode %v, so no click reaches it", mode)
	}
	names := make([]string, 0, len(rowsCap().Inputs))
	for _, f := range rowsCap().Inputs {
		names = append(names, f.Name)
	}
	// Up and down the form, on the name and on the answer.
	for i, name := range slices.Concat(names, []string{"target", "note", "subject", "note", "kinds"}) {
		if m = clickOn(t, m, name, 4+30*(i%2)); cursorBox(m) != name {
			t.Fatalf("a click on %s left the cursor in %s", name, cursorBox(m))
		}
	}
	m = clickOn(t, m, "subject", 40)
	if m = typed(t, m, "ab"); boxText(m, "subject") != "ab" {
		t.Errorf("the box clicked holds %q, want what was typed in it", boxText(m, "subject"))
	}

	// What stands under a box is the box's.
	rows := screenLines(m)
	help := slices.IndexFunc(rows, func(row string) bool { return strings.Contains(row, "the help of subject") })
	if m = pump(t, m, tea.MouseClickMsg{X: 30, Y: help, Button: tea.MouseLeft}); cursorBox(m) != "subject" {
		t.Errorf("a click on a box's own help moved the cursor to %s", cursorBox(m))
	}
	// And what is no box's is nobody's: the borders, the row under the head, the bar,
	// and any button but the left.
	last := len(rows) - 1
	for _, at := range []tea.MouseClickMsg{
		{X: 5, Y: 0, Button: tea.MouseLeft}, {X: 5, Y: 1, Button: tea.MouseLeft}, {X: 5, Y: last, Button: tea.MouseLeft},
		{X: 5, Y: last - 1, Button: tea.MouseLeft}, {X: 5, Y: 2, Button: tea.MouseRight},
	} {
		if got := pump(t, m, at); got.mode != modeForm || cursorBox(got) != "subject" {
			t.Errorf("a %v click on row %d moved the cursor to %s", at.Button, at.Y, cursorBox(got))
		}
	}
}

// A window is a part of the form, drawn with a waiting call's line above it or
// without the blank row under its head, and the click is on the box that is seen.
func TestAClickIsOnTheBoxThatIsDrawnThere(t *testing.T) {
	for _, h := range []int{24, 15, 10, 9} {
		for _, waits := range []bool{false, true} {
			m := refusedForm(t, 12, h)
			if waits {
				m = sent(t, m, waitingMsg{calls: []waitingCall{{agent: "claude", call: "note.rm 2"}}})
				m.fitForm()
			}
			for cursorBox(m) != "more07" {
				m = pump(t, m, pressFor("tab"))
			}
			for _, name := range []string{"more06", "more07"} {
				if got := clickOn(t, m, name, 20); cursorBox(got) != name {
					t.Errorf("height %d, a call waiting %v: a click on %s left the cursor in %s", h, waits, name, cursorBox(got))
				}
			}
		}
	}
}

// Leaving a box by a click is leaving it: what it refuses is said under it, and the
// cursor goes where it was sent, a page a condition shows included.
func TestAClickAwayFromARefusedBoxLeavesItRefused(t *testing.T) {
	m := rowsForm(t, 80, 24)
	m = clickOn(t, m, "note", 30)
	if cursorBox(m) != "note" {
		t.Fatalf("the cursor is in %s", cursorBox(m))
	}
	if got := under(t, m, "target"); !strings.HasPrefix(got, "✗ target is required") {
		t.Errorf("the box left empty says %q", got)
	}

	c := positionCap(plugin.Write, "kind", "extra", "last")
	c.Inputs[0].Required = true
	cf := newCapForm(c, c.Inputs, nil, true, nil, hideUnless("extra", func(*capForm) bool { return true }))
	m = formModel(t, cf)
	m.current, m.width, m.height = c, 80, 24
	m.fitForm()
	for _, name := range []string{"last", "extra", "kind", "extra"} {
		if m = clickOn(t, m, name, 30); cursorBox(m) != name {
			t.Errorf("a click on %s left the cursor in %s", name, cursorBox(m))
		}
	}
}

// The wheel looks at the rest of a form that does not fit without answering any of
// it, and the next key is for the box the cursor is in, which comes back with it.
func TestTheWheelScrollsAFormAndLeavesTheCursor(t *testing.T) {
	m := refusedForm(t, 12, 14)
	first, _ := rowNamed(formLines(m), "name")
	if first == "" {
		t.Fatal("premise: the form opens on its first box")
	}
	notch := func(m Model, b tea.MouseButton) Model { return pump(t, m, tea.MouseWheelMsg{X: 20, Y: 6, Button: b}) }

	down := notch(m, tea.MouseWheelDown)
	rows := formLines(down)
	if _, at := rowNamed(rows, "name"); at >= 0 {
		t.Errorf("a notch down did not scroll the form:\n%s", strings.Join(rows, "\n"))
	}
	if cursorBox(down) != "name" || down.form.refused(0) != "" {
		t.Errorf("a notch moved the cursor to %s, or left its box: %q", cursorBox(down), down.form.refused(0))
	}
	for range 9 {
		down = notch(down, tea.MouseWheelDown)
	}
	rows = formLines(down)
	if _, at := rowNamed(rows, "last"); at < 0 {
		t.Errorf("the wheel does not reach the last box:\n%s", strings.Join(rows, "\n"))
	}
	// As many notches past the end cost none on the way back.
	m = notch(down, tea.MouseWheelUp)
	if slices.Equal(formLines(m), rows) {
		t.Errorf("a notch up after the end did nothing:\n%s", strings.Join(rows, "\n"))
	}

	m = typed(t, m, "x")
	if row, _ := rowNamed(formLines(m), "name"); !strings.Contains(row, "> x") {
		t.Errorf("a key did not bring its box back:\n%s", strings.Join(formLines(m), "\n"))
	}
	m = pump(t, notch(m, tea.MouseWheelDown), tea.PasteMsg{Content: "yz"})
	if row, _ := rowNamed(formLines(m), "name"); !strings.Contains(row, "xyz") {
		t.Errorf("a paste did not bring its box back:\n%s", strings.Join(formLines(m), "\n"))
	}
	if m = clickOn(t, notch(m, tea.MouseWheelDown), "more08", 20); cursorBox(m) != "more08" {
		t.Errorf("a click on a scrolled form left the cursor in %s", cursorBox(m))
	}
	if _, at := rowNamed(formLines(m), "more08"); at < 0 {
		t.Errorf("the box clicked is not on the screen:\n%s", strings.Join(formLines(m), "\n"))
	}
}

// The palette's editor is the same form, under its preview.
func TestThePalettesFormTakesTheMouse(t *testing.T) {
	m := paletteForm(t, nil, 80, 24)
	if mode := m.View().MouseMode; mode != tea.MouseModeCellMotion {
		t.Fatalf("the editor asks for mouse mode %v", mode)
	}
	for _, name := range []string{"faint", "accent"} {
		if m = clickOn(t, m, name, 20); focusedPaletteBox(m) != name {
			t.Errorf("a click on %s left the cursor in %s", name, focusedPaletteBox(m))
		}
	}
	if m = typed(t, m, "red"); *m.themeForm.bindings["accent"] != "red" {
		t.Errorf("accent holds %q", *m.themeForm.bindings["accent"])
	}
	if m = clickOn(t, m, "ink", 20); m.themeForm.layout.boxes[1].refused() == "" {
		t.Error("a click away from a refused colour did not say so")
	}

	m = paletteForm(t, nil, 60, 13)
	if _, at := rowNamed(framed(plain(m.themeView())), "primary"); at < 0 {
		t.Fatalf("premise: the editor opens on its first box:\n%s", plain(m.themeView()))
	}
	m = pump(t, m, tea.MouseWheelMsg{X: 20, Y: 6, Button: tea.MouseWheelDown})
	if _, at := rowNamed(framed(plain(m.themeView())), "primary"); at >= 0 || focusedPaletteBox(m) != "primary" {
		t.Errorf("the wheel did not scroll the editor, or moved its cursor to %s:\n%s", focusedPaletteBox(m), plain(m.themeView()))
	}
}
