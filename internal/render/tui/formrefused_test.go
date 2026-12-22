package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What a form refuses is about one of its boxes, and it is read where that box is:
// under it, naming it, for as long as the box holds what was refused. In the bar the
// sentence was as far from the box as the screen is tall, and it said nothing of
// which of a dozen boxes it meant.

// refusedForm is refusedCap's form on a window of 80 by h, with nothing to offer that
// another test's run left behind.
func refusedForm(t *testing.T, between, h int) Model {
	t.Helper()
	noHistory(t)
	return sizedForm(t, refusedCap(between), 80, h)
}

// refusedCap asks for a name, a count and a last box, with as many between them as a
// short window does not hold.
func refusedCap(between int) plugin.Capability {
	c := plugin.Capability{ID: "demo.refused", Summary: "s", Safety: plugin.Write,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
		Inputs: []plugin.Field{
			{Name: "name", Type: plugin.String, Required: true, Help: "the help of name"},
			{Name: "count", Type: plugin.Int, Help: "the help of count"},
		}}
	for i := range between {
		c.Inputs = append(c.Inputs, plugin.Field{Name: fmt.Sprintf("more%02d", i), Type: plugin.String})
	}
	c.Inputs = append(c.Inputs, plugin.Field{Name: "last", Type: plugin.String, Help: "the help of last"})
	return c
}

// under is the lines a form draws between a box's row and the next box's, joined. A
// model nobody gave a window is given one that holds the whole form.
func under(t *testing.T, m Model, name string) string {
	t.Helper()
	if m.width == 0 {
		m.width, m.height = 80, 60
		m.fitForm()
	}
	rows := formLines(m)
	_, at := rowNamed(rows, name)
	if at < 0 {
		t.Fatalf("%s is not on the screen:\n%s", name, strings.Join(rows, "\n"))
	}
	var said []string
	for _, row := range rows[at+1:] {
		row = strings.TrimLeft(row, " ┃")
		if named := boxTitle(row); row == "" || strings.HasPrefix(row, "── ") || m.form.names(named) {
			break
		}
		said = append(said, row)
	}
	return strings.Join(said, " ")
}

// names is whether the form asks for something called name.
func (cf *capForm) names(name string) bool {
	for _, f := range cf.fields {
		if fieldTitle(f.Name) == name {
			return true
		}
	}
	return false
}

func TestWhatABoxRefusesIsSaidUnderItAndNamesIt(t *testing.T) {
	m := refusedForm(t, 0, 24)
	m = pump(t, m, pressFor("ctrl+s"))
	if m.mode != modeForm {
		t.Fatalf("premise: an empty required box keeps the form open, mode %v", m.mode)
	}
	if got := under(t, m, "name"); got != "✗ name is required the help of name" {
		t.Errorf("under the empty box the form says %q, want why it is refused and then what it is for", got)
	}
	if bar := plain(m.footerFor(modeForm)); strings.Contains(bar, "✗") {
		t.Errorf("the refusal is in the bar as well:\n%s", bar)
	}

	// A message that does not name the box is given its name.
	m = pump(t, typed(t, m, "a"), pressFor("tab"))
	m = pump(t, typed(t, m, "many"), pressFor("enter"))
	if got := under(t, m, "count"); !strings.HasPrefix(got, "✗ count: must be an integer") {
		t.Errorf("under the count the form says %q, want the box named", got)
	}
	// It goes with the first key that changes the answer.
	if m = pump(t, m, pressFor("backspace")); strings.Contains(under(t, m, "count"), "✗") {
		t.Errorf("under a box being corrected the form still says %q", under(t, m, "count"))
	}
}

// Tab leaves a box whatever it holds, so the box left behind says it is refused, and
// the ways of finishing a form go to the first of them and not to the last box.
func TestFinishingAFormGoesToTheFirstBoxItRefuses(t *testing.T) {
	for _, finish := range []string{"ctrl+s", "enter", "tab"} {
		m := refusedForm(t, 12, 14)
		m = pump(t, m, pressFor("tab"))
		m = pump(t, typed(t, m, "many"), pressFor("tab"))
		for focusedNameOf(m) != "last" {
			m = pump(t, m, pressFor("tab"))
		}
		m = pump(t, m, pressFor(finish))
		if m.mode != modeForm {
			t.Fatalf("%s sent a form with two boxes it refuses", finish)
		}
		if at := focusedNameOf(m); at != "name" {
			t.Errorf("%s on the last box went to %s, want the first box the form refuses", finish, at)
		}
		if got := under(t, m, "name"); !strings.HasPrefix(got, "✗ name is required") {
			t.Errorf("after %s the form says %q under the name", finish, got)
		}
		if got := under(t, m, "count"); !strings.HasPrefix(got, "✗ count: must be an integer") {
			t.Errorf("after %s the form says %q under the count, want what the cursor is not on kept", finish, got)
		}
		// And the box takes what is typed: a cursor drawn in a box that is not
		// listening is a form that has stopped.
		if m = typed(t, m, "ok"); boxText(m, "name") != "ok" {
			t.Errorf("after %s the box holds %q, want what was typed in it", finish, boxText(m, "name"))
		}
	}
}

// A box a condition shows is a page of its own to the form library, which keeps the
// cursor on a page until every box of it is right. Tab moves on here as everywhere.
func TestTabLeavesARefusedBoxForOneAConditionShows(t *testing.T) {
	c := positionCap(plugin.Write, "kind", "extra", "last")
	c.Inputs[0].Required = true
	cf := newCapForm(c, c.Inputs, nil, true, nil, hideUnless("extra", func(*capForm) bool { return true }))
	m := formModel(t, cf)
	m.current = c
	m.fitForm()
	m = pump(t, m, pressFor("tab"))
	if at := focusedNameOf(m); at != "extra" {
		t.Fatalf("tab from the empty box went to %s, want the next box", at)
	}
	if m = typed(t, m, "x"); boxText(m, "extra") != "x" {
		t.Errorf("the box the cursor went to holds %q, want what was typed", boxText(m, "extra"))
	}
	if got := under(t, m, "kind"); !strings.HasPrefix(got, "✗ kind is required") {
		t.Errorf("the box left behind says %q", got)
	}
	m = pump(t, m, pressFor("shift+tab"))
	if at := focusedNameOf(m); at != "kind" {
		t.Errorf("shift+tab went to %s, want back to kind", at)
	}
	if m = typed(t, pump(t, m, pressFor("shift+tab")), "y"); boxText(m, "kind") != "y" {
		t.Errorf("after shift+tab on the first box it holds %q, want what was typed", boxText(m, "kind"))
	}
}

// What a call was refused for is answered on the form that sent it, and is said
// under the box it names until the box is changed.
func TestWhatACallIsRefusedForIsSaidUnderItsBox(t *testing.T) {
	c := makeCap()
	m := sentWith(t, demoModel(t, c), c, "widget", "7", "s3cret", "hello")
	_, m = refusedWith(t, m, view.Errorf("demo.item.short", "a widget is longer than 7").
		WithHint("give it 10 or more").WithInput("length"))
	m.width, m.height = 80, 24
	m.fitForm()
	if got := under(t, m, "length"); !strings.HasPrefix(got, "✗ length: a widget is longer than 7 — give it 10 or more") {
		t.Errorf("under the refused box the form says %q", got)
	}
	if got := under(t, m, "token"); got != "✗ token was cleared when the form came back — give it again" {
		t.Errorf("under the credential the form came back without it says %q", got)
	}
	if m.flash != "" {
		t.Errorf("the bar repeats it: %q", m.flash)
	}
	m = pump(t, m, pressFor("1"))
	if got := under(t, m, "length"); strings.Contains(got, "✗") {
		t.Errorf("the box was changed and the form still says %q", got)
	}
	if got := under(t, m, "token"); !strings.HasPrefix(got, "✗") {
		t.Error("changing one box took the refusal off another")
	}
}

// A refusal the window does not show is counted with the boxes it does not show.
func TestARefusalOutOfSightIsOnTheBorder(t *testing.T) {
	m := refusedForm(t, 12, 14)
	m = pump(t, m, pressFor("tab"))
	for focusedNameOf(m) != "last" {
		m = pump(t, m, pressFor("tab"))
	}
	frame := strings.Split(plain(m.formView()), "\n")
	border := ""
	for _, row := range frame {
		if strings.HasPrefix(row, "╰") {
			border = row
		}
	}
	if !strings.Contains(border, "more, 1 ✗ ") {
		t.Errorf("the border says %q, want the refused box above counted as one", border)
	}
}

// Nothing else on the screen says that a box out of sight is refused, so a border with
// no room for everything gives up the rest of it first.
func TestTheBorderGivesUpTheRefusalsLast(t *testing.T) {
	boxes := []formBox{{name: "a", required: true}}
	for _, tc := range []struct {
		of    formLayout
		wants []string
	}{
		{formLayout{boxes: boxes, above: 4, refusedAbove: 1, below: 4}, []string{
			"↑ 4 more, 1 ✗ · ↓ 4 more · * required", "↑ 4 more, 1 ✗ · ↓ 4 more", "↑ 1 ✗ · ↓ 4 more", "↑ 1 ✗", "",
		}},
		{formLayout{boxes: boxes, above: 12, refusedAbove: 1, below: 4, refusedBelow: 2}, []string{
			"↑ 12 more, 1 ✗ · ↓ 4 more, 2 ✗ · * required", "↑ 12 more, 1 ✗ · ↓ 4 more, 2 ✗", "↑ 1 ✗ · ↓ 2 ✗", "",
		}},
		{formLayout{boxes: boxes, below: 4}, []string{"↓ 4 more · * required", "↓ 4 more", ""}},
	} {
		wants := tc.wants
		for room := 60; room >= 0; room-- {
			if lipgloss.Width(wants[0]) > room {
				wants = wants[1:]
			}
			if got := tc.of.legend(room); got != wants[0] {
				t.Errorf("in %d cells the border says %q, want %q", room, got, wants[0])
			}
		}
	}

	m := refusedForm(t, 12, 12)
	for focusedNameOf(m) != "more07" {
		m = pump(t, m, pressFor("tab"))
	}
	for _, w := range []int{60, 42, 36, 30} {
		if got := borderUnder(m, w); !strings.HasPrefix(got, "↑") || !strings.Contains(got, "1 ✗") {
			t.Errorf("%d columns: the border says %q, and nothing of the box refused above", w, got)
		}
	}
}

// And at every size a terminal is used at, in colour and without: the frame is the
// window, the first box refused is on it with the whole reason, and any other is on it
// or counted.
func TestARefusalReadsAtEverySize(t *testing.T) {
	for _, w := range []int{60, 80, 120, 200} {
		for _, h := range []int{15, 24, 40} {
			for _, mono := range []bool{false, true} {
				m := rowsForm(t, w, h)
				m.noColor = mono
				m.fitForm()
				m.form.focusField("max-uses")
				m = pump(t, typed(t, m, "many"), pressFor("tab"))
				m = pump(t, m, pressFor("ctrl+s"))
				frame := strings.Split(plain(m.formView()), "\n")
				if len(frame) != h {
					t.Errorf("%dx%d: the screen is %d rows", w, h, len(frame))
				}
				for _, row := range frame {
					if lipgloss.Width(row) > w {
						t.Errorf("%dx%d: a row is %d cells: %q", w, h, lipgloss.Width(row), row)
					}
				}
				if got := under(t, m, "target"); !strings.HasPrefix(got, "✗ target is required") {
					t.Errorf("%dx%d mono=%v: under the first box refused the form says %q", w, h, mono, got)
				}
				screen := strings.Join(frame, "\n")
				if !strings.Contains(screen, "✗ max-uses: must be an integer") && !strings.Contains(screen, "more, 1 ✗") {
					t.Errorf("%dx%d mono=%v: the other box refused is neither shown nor counted:\n%s", w, h, mono, screen)
				}
			}
		}
	}
}

// An editor's own rule for a box is said under it as a declared one is, by the name
// that is on the row and not by the one the form keeps it under.
func TestAnEditorsRefusalNamesTheBoxAsItIsDrawn(t *testing.T) {
	c := positionCap(plugin.Write, profileNameField, "b")
	c.Inputs[0].Required = true
	cf := newCapForm(c, c.Inputs, nil, true, nil,
		withCheck(profileNameField, func(string) error { return errors.New("letters only") }))
	m := formModel(t, cf)
	m.current = c
	m.fitForm()
	m = pump(t, m, pressFor("ctrl+s"))
	if got := under(t, m, "name"); !strings.HasPrefix(got, "✗ name is required") {
		t.Errorf("under the empty name the form says %q", got)
	}
	m = pump(t, typed(t, m, "x"), pressFor("enter"))
	if got := under(t, m, "name"); !strings.HasPrefix(got, "✗ name: letters only") {
		t.Errorf("under the refused name the form says %q", got)
	}
}
