package tui

import (
	"fmt"
	"strings"
	"testing"

	huh "charm.land/huh/v2"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A box is drawn once, by the layout. huh draws the page after every message for a view
// a form with a layout never shows, so what it is given of a box that can be long draws
// nothing, before a key has come to it and after.
func TestHuhIsGivenNoPictureOfALongBox(t *testing.T) {
	m := rowsForm(t, 80, 24)
	for i, f := range rowsCap().Inputs {
		long := f.Type == plugin.Text || len(f.Options) > 0
		if !long {
			continue
		}
		m.form.focusField(f.Name)
		m = pump(t, m, pressFor("down"))
		at := m.form.form.GetFocusedField()
		if at != m.form.widgets[i] {
			t.Fatalf("a key in %s took its box off the form", f.Name)
		}
		if drawn := at.View(); drawn != "" {
			t.Errorf("huh draws %s for itself:\n%s", f.Name, plain(drawn))
		}
		if bare(at).View() == "" {
			t.Errorf("%s has no picture for the layout either", f.Name)
		}
	}
	if _, input := m.form.widgets[0].(*huh.Input); !input {
		t.Errorf("a box of one line is a %T to huh, want the input the rest of the form asks for", m.form.widgets[0])
	}
}

// How tall a text stands is asked for each time the form is drawn, and a text of
// thousands of lines is as tall as its first screenful says.
func TestALongTextIsMeasuredNoFurtherThanItIsDrawn(t *testing.T) {
	const line = "a line of it\n"
	measuring := func(lines int) (rows int, allocs float64) {
		m := rowsForm(t, 80, 24)
		at := 4
		m.form.syncs["body"].Set(strings.Repeat(line, lines))
		l, cols := m.form.layout, m.form.layout.columns()
		return l.textRows(at, cols), testing.AllocsPerRun(3, func() { l.textRows(at, cols) })
	}
	_, screenful := measuring(2 * tallestText)
	rows, all := measuring(200 * tallestText)
	if rows != tallestText {
		t.Errorf("a long text is %d rows, want the %d a text area draws", rows, tallestText)
	}
	if all > 2*screenful {
		t.Errorf("measuring a hundred times the text took %.0f allocations, want about the %.0f of a screenful", all, screenful)
	}
}

// A key in the box above a list costs the same whatever the list holds.
func TestAListNobodyIsInIsNotDrawnForAKeyInAnotherBox(t *testing.T) {
	typing := func(options int) float64 {
		many := make([]string, options)
		for i := range many {
			many[i] = fmt.Sprintf("option-%03d", i)
		}
		c := rowsCap()
		c.Inputs, c.Examples = []plugin.Field{
			{Name: "before", Type: plugin.String}, {Name: "one", Type: plugin.String, Options: many},
		}, nil
		m := sizedForm(t, c, 80, 24)
		_ = m.formView()
		return testing.AllocsPerRun(3, func() { m = pump(t, m, pressFor("x")) })
	}
	few, all := typing(3), typing(200)
	if all > 2*few {
		t.Errorf("above two hundred options a key took %.0f allocations, and %.0f above three", all, few)
	}
}

// A list opens on its answer, wherever down it that is: the first picture of it as well,
// which nothing was drawn before. And no further down than it takes, so the options above
// the answer are there where there is room for them.
func TestAListOpensOnItsAnswerTheFirstTimeItIsDrawn(t *testing.T) {
	opened := func(options, answer int) string {
		many := make([]string, options)
		for i := range many {
			many[i] = fmt.Sprintf("option-%02d", i)
		}
		c := rowsCap()
		c.Inputs, c.Examples = []plugin.Field{
			{Name: "one", Type: plugin.String, Options: many, Default: many[answer]},
			{Name: "after", Type: plugin.String},
		}, nil
		return strings.Join(formLines(sizedForm(t, c, 80, 15)), "\n")
	}
	if rows := opened(60, 41); strings.Count(rows, "option-41") != 2 || !strings.Contains(rows, "option-40") {
		t.Errorf("a long list opens somewhere else than on its answer:\n%s", rows)
	}
	if rows := opened(4, 3); !strings.Contains(rows, "option-00") || strings.Count(rows, "option-03") != 2 {
		t.Errorf("a list there is room for does not open whole:\n%s", rows)
	}
}
