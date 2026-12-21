package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const longNote = "a note long enough that no pane holds it on the one line of its row, however wide the terminal it is read in"

func notesListing() view.Table {
	t := view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "Note"}}}
	t.Add(view.Plain("first"), view.Plain(longNote))
	t.Add(view.Plain("second"), view.Plain("short"))
	return t
}

func onResult(t *testing.T, v view.View) Model {
	t.Helper()
	c := plugin.Capability{
		ID: "store.notes", Summary: "list the notes", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return v, nil },
	}
	m := New(registry.New(), config.Dashboard{}, nil)
	sized, _ := m.Update(tea.WindowSizeMsg{Width: 84, Height: 30})
	shown, _ := sized.(Model).Update(resultMsg{cap: c, view: v})
	return shown.(Model)
}

// W wraps the values of a result's table inside their columns and W again cuts
// them back to a line a row; the bar says which way it points, as a toggle
// does, and a result with no table does not offer it.
func TestWWrapsAResultsTableAndTheBarSaysSo(t *testing.T) {
	m := onResult(t, notesListing())
	if bar := plain(m.footerFor(modeResult)); !strings.Contains(bar, "W wrap") || strings.Contains(bar, "✓ wrap") {
		t.Errorf("the bar does not offer W, unchecked: %q", bar)
	}
	if body := plain(m.viewport.View()); strings.Contains(body, longNote) || !strings.Contains(body, "…") {
		t.Errorf("the long note is not cut to its row's line:\n%s", body)
	}

	wrapped := press(t, m, "W")
	if !wrapped.wrap {
		t.Fatal("W did not wrap")
	}
	if bar := plain(wrapped.footerFor(modeResult)); !strings.Contains(bar, "W ✓ wrap") {
		t.Errorf("the bar does not say the values wrap: %q", bar)
	}
	body := plain(wrapped.viewport.View())
	if strings.Contains(body, "…") {
		t.Errorf("a value is still cut:\n%s", body)
	}
	if words := strings.Fields(longNote); !strings.Contains(body, words[len(words)-1]) {
		t.Errorf("the long note's last word is not drawn:\n%s", body)
	}

	back := press(t, wrapped, "W")
	if back.wrap || plain(back.viewport.View()) != plain(m.viewport.View()) {
		t.Errorf("W again did not cut the values back:\n%s", plain(back.viewport.View()))
	}

	text := onResult(t, view.Text{Body: longNote})
	if bar := plain(text.footerFor(modeResult)); strings.Contains(bar, "wrap") {
		t.Errorf("a result with no table offers W: %q", bar)
	}
	if press(t, text, "W").wrap {
		t.Error("W wrapped a result with no table")
	}
}

// What W chose holds for the next result too: it is how this person reads
// tables for now, as a fold is, and not a property of one answer.
func TestWrapHoldsForTheNextResult(t *testing.T) {
	m := press(t, onResult(t, notesListing()), "W")
	next, _ := m.Update(resultMsg{cap: m.current, view: notesListing()})
	if !next.(Model).wrap || !strings.Contains(plain(next.(Model).footerFor(modeResult)), "W ✓ wrap") {
		t.Errorf("the next result is not wrapped: %q", plain(next.(Model).footerFor(modeResult)))
	}
}
