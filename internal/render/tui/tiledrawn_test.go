package tui

import (
	"strings"
	"testing"
	"time"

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

// A drawing kept is the drawing there would be without it, whatever the answer
// is, at every size of the box and in every state the tile is drawn in, and
// whichever of them was asked for first.
func TestAKeptDrawingIsTheOneThereWouldBeWithoutIt(t *testing.T) {
	at := time.Now()
	pods := podList(80)
	pods.Rows[20][2] = "CrashLoopBackOff"
	page := view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "ok"}, {Key: "cpu", Value: "12%", Figure: "cpu"}, {Key: "mem", Value: "failed to read"}}}
	views := map[string]view.View{
		"a long list":  pods,
		"a short list": podList(3),
		"an empty list": view.Table{Columns: []view.Column{{Name: "Name"}},
			Empty: "No notes yet, press a to add one."},
		"a page":        page,
		"several parts": view.Sections{Items: []view.Section{{Title: "Pods", View: pods}, {Title: "Host", View: page}, {Title: "More", View: podList(30)}}},
	}
	for name, v := range views {
		base := tile{
			cap:   plugin.Capability{ID: "kube.pod.list", Summary: "pods", Actions: []plugin.Action{{Key: "a"}}},
			view:  v,
			trend: map[string][]float64{"cpu": {1, 5, 3, 9}},
			read:  gradedFacts(v),
		}
		old, broken := base, base
		old.kept = &keptAnswer{view: v, at: at}
		broken.view, broken.err = nil, refused()
		failed, paused := broken, broken
		failed.kept = &keptAnswer{view: v, at: at, failed: true}
		paused.refused = credentialRefusals
		// One for each answer, as the model keeps them: a good one is drawn fresh or
		// old, and a failure as itself, as paused or as the answer before it.
		good, bad := &tileDrawings{}, &tileDrawings{}
		// A width at a time, so that a height finds what the ones before it kept.
		for _, width := range []int{40, 64, 110} {
			for _, height := range []int{tileHeight, 3, 7, 30, 12, 60} {
				for state, plain := range map[string]tile{"fresh": base, "old": old, "failed": failed, "paused": paused, "broken": broken} {
					for _, selected := range []bool{false, true} {
						keeping := plain
						keeping.drawings, keeping.room = good, 50
						if plain.err != nil {
							keeping.drawings = bad
						}
						if got, want := renderTile(keeping, width, height, selected, false), renderTile(plain, width, height, selected, false); got != want {
							t.Fatalf("%s, %s, at %dx%d, selected %v, is\n%s\nand not\n%s", name, state, width, height, selected, got, want)
						}
						if got, want := min(wholeHeight(keeping, width), tileMostHeight), min(wholeHeight(plain, width), tileMostHeight); got != want {
							t.Fatalf("%s, %s, at a width of %d asks for %d lines, want %d", name, state, width, got, want)
						}
					}
				}
			}
		}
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

// What is kept is a few drawings of each answer, however many sizes the window is
// dragged through, and none of an answer another has replaced.
func TestADraggedWindowDoesNotPileUpDrawings(t *testing.T) {
	m := largeDashboard(t)
	for width := 60; width < 260; width += 9 {
		next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 50})
		m = next.(Model)
		_ = m.View()
	}
	for _, r := range m.tileRaw {
		if n := len(r.drawings.kept); n == 0 || n > drawingsKept {
			t.Errorf("an answer keeps %d drawings, want 1 to %d", n, drawingsKept)
		}
	}
	first := rawOf(m).drawings
	next, _ := m.Update(tileMsg{asks: m.tiles[1].asks, v: podList(2)})
	if rawOf(next.(Model)).drawings == first {
		t.Error("an answer keeps the drawings of the one it replaced")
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
