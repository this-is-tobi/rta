package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A box that takes several of a closed set lists every option it has where the
// pane has room for them all, over its help however many lines that takes. huh
// sizes such a list as its options less what its title and description take, so
// five tags under a title and a line of help drew three and hid two below a fold
// nothing marked.

var tagOptions = []string{"alpha", "bravo", "charlie", "delta", "echo"}

// tagsForm opens a form of one such box on a pane of width by height, in the
// order a form is opened: fitted, then started.
func tagsForm(t *testing.T, width, height int) Model {
	t.Helper()
	c := plugin.Capability{ID: "x.y", Summary: "s", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "tags", Type: plugin.StringSlice, Options: tagOptions,
			Help: "the tags to keep on every record the call writes back, picked from the ones the store already knows"}}}
	m := New(registry.New(), config.Dashboard{}, nil)
	m.width, m.height = width, height
	m.mode, m.form, m.current = modeForm, newCapForm(c, c.Inputs, nil, true, nil), c
	m.fitForm()
	m.form.form = startedForm(m.form)
	return m
}

func tagsShown(view string) []string {
	var shown []string
	for _, tag := range tagOptions {
		if strings.Contains(view, tag) {
			shown = append(shown, tag)
		}
	}
	return shown
}

func TestAFormsMultiSelectShowsEveryOptionItHas(t *testing.T) {
	view := plain(tagsForm(t, 80, 30).form.form.View())
	for _, row := range strings.Split(view, "\n") {
		if strings.Contains(row, "the tags to keep") && strings.Contains(row, "already knows") {
			t.Fatalf("the help is not wrapped at eighty columns, so this tests nothing:\n%s", view)
		}
	}
	if got := tagsShown(view); len(got) != len(tagOptions) {
		t.Errorf("the list shows %v of %v at 80x30:\n%s", got, tagOptions, view)
	}
}

func TestAFormsMultiSelectIsCutToAShortPaneAndScrolls(t *testing.T) {
	m := tagsForm(t, 80, 10)
	room := max(10-5, 6)
	view := plain(m.form.form.View())
	if rows := strings.Count(view, "\n") + 1; rows > room {
		t.Errorf("the form is %d rows tall where the pane has %d:\n%s", rows, room, view)
	}
	if got := tagsShown(view); len(got) == 0 || len(got) == len(tagOptions) {
		t.Errorf("a pane of %d rows shows %v, want some of the options and not all:\n%s", room, got, view)
	}

	// What the cut hides is reached by walking down to it, as huh scrolls.
	for range len(tagOptions) - 1 {
		m = press(t, m, "down")
	}
	if view := plain(m.form.form.View()); !strings.Contains(view, "echo") {
		t.Errorf("walking down the cut list does not reach its last option:\n%s", view)
	}
}

// The pane growing back makes room for the whole list again: a list cut to a short
// one is measured again and does not stay cut.
func TestAFormsMultiSelectCutOnAShortPaneGrowsBackWithIt(t *testing.T) {
	m := tagsForm(t, 80, 10)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	view := plain(next.(Model).form.form.View())
	if got := tagsShown(view); len(got) != len(tagOptions) {
		t.Errorf("grown back to 80x30 the list shows %v:\n%s", got, view)
	}
}
