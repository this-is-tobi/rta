//go:build !race

// One goroutine draws the same screens at every size here: the race detector finds nothing in
// that, and takes ten times as long to say so. Every screen here has tests that draw it at a
// few sizes under the detector.

package tui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The geometry the idle search line, the capped tiles and the glanced tables
// all lean on has to hold at every size, not at the three the tests above name:
// a frame never taller than the terminal, the footer kept where there is room
// for it, and no tile drawn with a border that does not close or in any other
// place than a click finds it. Answers are taken
// once from the real tiles and delivered to a model at each size, so the sweep
// is of the layout and not of how fast sys.overview reads the machine.
func TestTheLandingDashboardHoldsTogetherAtEverySize(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	_, reg := realModel(t, 100, 40)
	seed := filled(t, New(reg, config.Dashboard{}, nil), 100, 40)
	answers := map[string]tileMsg{}
	for i, tl := range seed.tiles {
		if !tl.search {
			answers[tl.key()] = tileMsg{asks: tl.asks, v: seed.tileReturned(i), err: tl.err}
		}
	}
	made := New(reg, config.Dashboard{}, nil)
	for _, searching := range []bool{false, true} {
		for w := 40; w <= 200; w += 20 {
			for h := 8; h <= 60; h += 4 {
				next, _ := made.Update(tea.WindowSizeMsg{Width: w, Height: h})
				m := next.(Model)
				for _, tl := range m.tiles {
					if msg, ok := answers[tl.key()]; ok {
						next, _ = m.Update(msg)
						m = next.(Model)
					}
				}
				if searching {
					m = press(t, m, "/")
				}
				frame := frameLines(m)
				where := fmt.Sprintf("%dx%d searching=%v", w, h, searching)
				if len(frame) > h {
					t.Errorf("%s: the frame is %d lines", where, len(frame))
				}
				if h >= 9 && !strings.Contains(strings.Join(frame, "\n"), "ctrl+k commands") {
					t.Errorf("%s: the footer is gone", where)
				}
				if m.tilesFit() {
					assertWholeFrame(t, where, m, w, h)
				}
			}
		}
	}
}

// **Nothing moves when a call parks or is answered**: every line of the dashboard but
// the strip and the bar is the one it was, with the selection anywhere and after a page
// has been over it. At every height, since a window that is a row shorter while the page
// is up scrolls only where that row was the last of the selected tile.
func TestNoTileMovesWhenACallParksOrIsAnswered(t *testing.T) {
	sizes := slices.Clone(layoutSizes)
	for h := bannerMinRows; h < 45; h++ {
		sizes = append(sizes, struct{ w, h int }{80, h})
	}
	for _, size := range sizes {
		m := board(t, size.w, size.h, nil, troubled()...)
		for sel := range m.tiles {
			m.selected = sel
			m.clampScroll()
			before := frameLines(m)
			parked := learn(t, m, oneCall())
			opened := press(t, press(t, parked, "p"), "esc")
			for name, now := range map[string]Model{"parked": parked, "back from a pane": opened, "answered": learn(t, opened, nil)} {
				after := frameLines(now)
				if len(after) != len(before) {
					t.Fatalf("%dx%d, tile %d, %s: %d lines, and %d before", size.w, size.h, sel, name, len(after), len(before))
				}
				for i := range len(before) - lipgloss.Height(m.dashFooter()) {
					if i != stripRow && after[i] != before[i] {
						t.Errorf("%dx%d, tile %d, %s: line %d is %q and was %q", size.w, size.h, sel, name, i, after[i], before[i])
					}
				}
			}
		}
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

// At every width the id is as whole as it was before the head had more to say, a
// title is drawn only beside a whole id and a whole profile, and the border is
// the width it was given.
func TestATilesIDIsNeverCutForWhatIsBesideIt(t *testing.T) {
	ids := []string{"time.at", "pg.overview", "relay.deploy.list", "orbit.reconciler.queue.list"}
	profiles := []string{"", "prod", "staging-eu-west-1"}
	for _, id := range ids {
		for _, profile := range profiles {
			fine := pairsOf("status", "ok")
			base := tile{cap: plugin.Capability{ID: id, Title: "Agents of the machine"}, profile: profile}
			graded, waiting, down := base, base, base
			graded.view, waiting.view, down.err = pairsOf("status", "warn — memory pressure"), agentTile.view, timedOut()
			for name, tl := range map[string]tile{
				"warns": graded, "waits": waiting, "is down": down,
				"is old": keptSince(base, fine, false), "failed to refresh": keptSince(base, fine, true),
			} {
				for width := 12; width <= 120; width++ {
					head := topBorder(tl, width)
					if got := lipgloss.Width(head); got != width {
						t.Fatalf("%s %s that %s is %d cells wide at %d: %s", id, profile, name, got, width, head)
					}
					room := width - 7
					if note := oldNote(tl, width); note != "" {
						room -= lipgloss.Width(note) + 2
					}
					whole := strings.Contains(head, id)
					if !whole && lipgloss.Width(id) <= room {
						t.Errorf("%s %s that %s is cut at %d cells, where it was whole: %s", id, profile, name, width, head)
					}
					if strings.Contains(head, "Agents") && (!whole || !strings.Contains(head, profile)) {
						t.Errorf("%s %s that %s gave cells to its title at %d: %s", id, profile, name, width, head)
					}
				}
			}
		}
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
