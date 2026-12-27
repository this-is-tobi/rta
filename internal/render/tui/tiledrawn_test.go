package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// drawnBy is how many answers do draws.
func drawnBy(do func()) int64 {
	before := answersDrawn.Load()
	do()
	return answersDrawn.Load() - before
}

// An answer is drawn when it arrives and not again until another does: a key, a
// click and a paint show what the tiles hold, and change none of it. A held arrow
// key drew every list on the screen several times a repeat.
func TestAnAnswerIsDrawnOnce(t *testing.T) {
	m := largeDashboard(t)
	_ = m.View()
	if drew := drawnBy(func() {
		for _, key := range []tea.KeyPressMsg{{Code: tea.KeyDown}, {Code: tea.KeyRight}, {Code: tea.KeyDown}, {Code: tea.KeyUp}} {
			next, _ := m.Update(key)
			m = next.(Model)
			_ = m.View()
		}
		clicked, _ := m.Update(onATile(t, m))
		_ = clicked.(Model).View()
	}); drew != 0 {
		t.Errorf("four keys, a click and their paints drew %d answers again", drew)
	}
	if drew := drawnBy(func() {
		next, _ := m.Update(tileMsg{asks: m.tiles[1].asks, v: podList(20)})
		m = next.(Model)
		_ = m.View()
		_ = m.View()
	}); drew != 1 {
		t.Errorf("an answer and two paints drew %d answers, want the one that arrived", drew)
	}
}

// A palette that changes redraws what was drawn in the last one.
func TestAPaletteThatChangesRedrawsTheTiles(t *testing.T) {
	t.Cleanup(func() { theme.Apply(nil) })
	m := largeDashboard(t)
	before := m.View().Content
	theme.Apply(map[string]string{"good": "#123456", "muted": "#654321"})
	if m.View().Content == before {
		t.Error("the tiles are drawn in the palette that was replaced")
	}
	kept := m.View().Content
	fresh := largeDashboard(t)
	if fresh.View().Content != kept {
		t.Error("the tiles are not drawn as the new palette draws them")
	}
}

// The connection a tile reads can move under it, and nothing drawn of the one before
// stays with it.
func TestAMovedConnectionDropsWhatWasDrawnOfTheLast(t *testing.T) {
	m, runs := siteOn(t, "prod", siteTiles, nil, timedOut())
	_ = m.View()
	runs.answer = func(string) (view.View, error) { return nil, timedOut() }
	editProfile(t, "prod", moveHost("moved.internal"))
	m = tickedOver(t, m)
	if screen := plain(m.View().Content); strings.Contains(screen, "prod.internal") {
		t.Errorf("the connection before is still drawn:\n%s", screen)
	}
	if r := rawOf(m); r.good != nil || r.read != nil || r.trend != nil {
		t.Errorf("the connection before is still held: %+v", r)
	}
}

// A tile that says two things of one answer, selected and not, keeps both.
func TestSelectingAnEmptyListDrawsItOnceForEachSentence(t *testing.T) {
	m := largeDashboard(t)
	m.tiles[1].cap.Actions = []plugin.Action{{Key: "a"}}
	next, _ := m.Update(tileMsg{asks: m.tiles[1].asks, v: view.Table{Columns: []view.Column{{Name: "Name"}}, Empty: "Nothing yet, press a to add one."}})
	m = next.(Model)
	paints := func() {
		for _, selected := range []int{1, 2, 1, 2} {
			m.selected = selected
			_ = m.View()
		}
	}
	if drew := drawnBy(paints); drew > 2 {
		t.Errorf("four paints of an empty list drew it %d times, want once for each of its two sentences", drew)
	}
	if drew := drawnBy(paints); drew != 0 {
		t.Errorf("four more drew it %d times", drew)
	}
}
