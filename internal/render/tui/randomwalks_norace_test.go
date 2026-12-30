//go:build !race

// Thousands of keys pressed on one goroutine, which drops the commands they return: the race
// detector finds nothing in that, and takes ten times as long to say so. Every screen here has
// tests that press its keys under the detector.

package tui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/picture"
	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Whatever the answer and whatever is pressed, clicked, refreshed, resized and
// recoloured over it.
func TestAPaneHoldsWhatItsAnswerDrawnWholeDoes(t *testing.T) {
	resetTheme(t)
	keys := []string{
		"down", "down", "down", "up", "up", "pgdown", "pgup", "ctrl+d", "ctrl+u", "home", "end", "space", "tab", "W", "z", "Z", "wheel", "wheel",
		"click", "click", "click", "resize", "sort", "filter", "columns", "recolour", "refresh", "answer",
	}
	const answers, steps = 80, 30
	moved, beside, records, wrapped, nodes := 0, 0, 0, 0, 0
	for seed := range uint64(answers) {
		r, lists := viewtest.Rand(seed), anyTables
		if seed >= answers/2 {
			lists = anyTree
		}
		m := sent(t, onResult(t, lists(r)), anyWindow(r))
		var said []string
		for range steps {
			key, row := keys[r.IntN(len(keys))], m.row
			said = append(said, key)
			m = stepped(t, m, r, lists, key)
			checkDrawn(t, fmt.Sprintf("seed %d after %v at %dx%d", seed, said, m.width, m.height), m)
			if m.row != row {
				moved++
			}
			if shape, _, _ := m.inspectLayout(); shape == inspectSplit {
				beside++
			}
			if m.wrap {
				wrapped++
			}
			if cur, _ := m.cursorIn(m.result.raw); cur.onNode() {
				nodes++
			}
			if marks := m.result.drawn.marksFor(m.result.raw, m.resultOptions()); hasRecords(m.result.raw, marks) {
				records++
			}
		}
	}
	if moved < 250 || beside < 75 || records < 30 || wrapped < 200 || nodes < 200 {
		t.Errorf("the cursor moved %d times, with a record beside the list %d times, over records %d times, wrapped values %d and on a node %d: too few to say much", moved, beside, records, wrapped, nodes)
	}
}

// Whatever the answer, and whatever is pressed, scrolled, clicked, resized, asked and
// opened over it, a picture is over the lines left for it and nothing else.
func TestAPictureIsNeverOverAnythingButItsLines(t *testing.T) {
	keys := []string{
		"down", "down", "up", "pgdown", "pgup", "ctrl+d", "ctrl+u", "home", "end", "space", "tab", "W", "+", "z", "Z", "wheel", "wheel", "click", "click",
		"resize", "sort", "filter", "columns", "?", "ctrl+k", "esc", "cell", "waiting", "flash", "refresh",
	}
	drawn := 0
	for seed := range uint64(40) {
		r := viewtest.Rand(1000 + seed)
		page := view.Sections{Items: []view.Section{
			{Title: "First", View: viewtest.Answer(r, 6)},
			{Title: "Picture", View: view.Image{Data: viewtest.PNG(1+r.IntN(360), 1+r.IntN(360)), Alt: "a picture\nof two lines"}},
			{Title: "Last", View: viewtest.Answer(r, 6)},
		}}
		size := anyWindow(r)
		m := sent(t, onPictures(t, page, size.Width, size.Height), smallCells())
		var said []string
		for range 30 {
			key := keys[r.IntN(len(keys))]
			said = append(said, key)
			switch {
			case key == "cell":
				m = sent(t, m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolSixel, CellWidth: 1 + r.IntN(8), CellHeight: 1 + r.IntN(16)})
			case key == "waiting":
				m.waiting = make([]waitingCall, r.IntN(2))
				m = m.settleBanner().fitToWindow()
			case key == "flash":
				m.flash = strings.Repeat("something to say ", r.IntN(12))
			case key == "refresh":
				m = sent(t, m, resultMsg{cap: m.current, view: page, pictures: picture.ReadAll(page), live: true})
			case key == "esc" && !m.help && m.commands == nil && m.mode == modeResult && !m.recordKeyed():
				continue // off the page, where there is nothing more to see
			default:
				m = stepped(t, m, r, nil, key)
			}
			if m.mode != modeResult {
				break
			}
			drawn += checkPictures(t, fmt.Sprintf("seed %d after %v at %dx%d", seed, said, m.width, m.height), m)
		}
	}
	if drawn < 200 {
		t.Errorf("%d pictures were in sight, too few to say much", drawn)
	}
}

// An entry is its key, pressed from a list: whatever the key does on the
// screen, the entry does, through the same handler, the same gates and the same
// guards, because it is the same press. Held for every key entry of every
// screen the drift test knows.
func TestACommandDoesWhatItsKeyDoes(t *testing.T) {
	screens := advertisedScreens()
	for name, build := range gateScreens() {
		screens[name] = build
	}
	for name, build := range screens {
		if name == "dialog" || name == "running" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			m, _ := build(t)
			entries := openList(t, m).commands.entries
			for i, c := range entries {
				if c.kind != commandKey {
					continue
				}
				direct, _ := build(t)
				want := fingerprint(press(t, direct, c.key))
				listed, _ := build(t)
				got := fingerprint(press(t, highlight(t, openList(t, listed), i), "enter"))
				if got != want {
					t.Errorf("%q %q from the list gave\n  %s\nand the key gave\n  %s", c.key, c.label, got, want)
				}
			}
		})
	}
}

// Whatever shape an answer has, each match is gone to once on the way round, on the pane
// and marked, and the end of the search leaves the page as it was.
func TestEveryMatchOfAnyPageIsGoneToOnce(t *testing.T) {
	searched := 0
	marked, _, _ := strings.Cut(foundStyle(true).Render("e"), "e")
	for seed := range 100 {
		m := readingPage(t, viewtest.Answer(viewtest.Rand(uint64(seed)), 14), 80, 24)
		if m.result.err != nil || !searchable(m.result.returned) {
			continue
		}
		folded, all := foldedPlaces(m), slices.Clone(m.result.drawn.lines)
		if m = press(t, m, "/"); !m.filter.find {
			m = press(t, m, "tab")
		}
		m = press(t, typed(t, m, "e"), "enter")
		_, of := m.foundAt()
		if of == 0 {
			continue
		}
		searched++
		gone, steps := map[matchSpan]bool{}, min(of, 25)
		for range steps {
			at, now := m.foundAt()
			f := m.finds()
			if at < 0 || !m.foundInSight(f, at) || !strings.Contains(m.paneView(), marked) {
				t.Fatalf("seed %d: the match %d of %d is not on the pane:\n%s", seed, at+1, now, strings.Join(paneSays(m), "\n"))
			}
			gone[f.matches[at]] = true
			m = press(t, m, "n")
		}
		if len(folded) == 0 && len(gone) != steps {
			t.Errorf("seed %d: %d steps went to %d matches", seed, steps, len(gone))
		}
		m = press(t, m, "esc")
		if got := foldedPlaces(m); m.finding() || !slices.Equal(got, folded) || !slices.Equal(m.result.drawn.lines, all) {
			t.Errorf("seed %d: the search left folded %v, and there were %v", seed, got, folded)
		}
	}
	if searched < 30 {
		t.Errorf("premise: only %d pages were searched", searched)
	}
}

// Whatever is pressed, typed and pasted and however the terminal is sized
// meanwhile, the answer is drawn at the width its panel has and nothing is drawn
// past the terminal, and the row the cursor is on is the row of the answer it is
// said to be, with the filter finding it.
func TestAStormOfKeysOverTheRecord(t *testing.T) {
	keys := []string{"space", "tab", "shift+tab", "enter", "esc", "up", "down", "left", "right", "home", "end", "pgup", "pgdown",
		"f", "b", "u", "d", "h", "j", "k", "l", "W", "ctrl+d", "ctrl+u", "?", "z", "/", "/", "/", "o", "r", "i", "t", "-", "backspace", "ctrl+w"}
	sizes := [][2]int{{40, 12}, {80, 24}, {119, 9}, {120, 10}, {121, 30}, {200, 50}, {44, 60}, {80, 5}, {30, 6}}
	start := func() Model { return deploysOn(t, 30, 120, 20) }
	filtered, none, typing := 0, 0, 0
	m, said := start(), []tea.Msg{}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 1500 {
		var msg tea.Msg
		switch n := rng.IntN(len(keys) + 14); {
		case n < len(keys):
			msg = pressFor(keys[n])
		case n < len(keys)+3:
			size := sizes[rng.IntN(len(sizes))]
			msg = tea.WindowSizeMsg{Width: size[0], Height: size[1]}
		case n < len(keys)+5:
			msg = tea.MouseWheelMsg{X: rng.IntN(max(m.width, 1)), Y: 4, Button: []tea.MouseButton{tea.MouseWheelUp, tea.MouseWheelDown}[rng.IntN(2)]}
		case n < len(keys)+8:
			msg = tea.MouseClickMsg{X: rng.IntN(max(m.width, 1)), Y: rng.IntN(max(m.height, 1)), Button: tea.MouseLeft}
		case n < len(keys)+10:
			msg = tea.PasteMsg{Content: []string{"prod", " media\n", "\x1b[2J", "nothing like it"}[rng.IntN(4)]}
		case n < len(keys)+11:
			m = m.sortResult([]tableOrder{{}, {column: "ID"}, {column: "Service", desc: true}}[rng.IntN(3)])
			continue
		default:
			msg = resultMsg{cap: m.current, view: relayDeploys(rng.IntN(31)), live: true}
		}
		said = append(said, msg)
		next, _ := m.Update(msg)
		m = next.(Model)
		if m.mode != modeResult {
			m, said = start(), nil
			continue
		}
		_, listW, _ := m.inspectLayout()
		lines := screenLines(m)
		wide := slices.ContainsFunc(lines, func(l string) bool { return lipgloss.Width(l) > m.width })
		if len(lines) != m.height || wide || m.viewport.Width() != listW-4 || m.drawnW != listW-4 {
			t.Fatalf("after %v the list is drawn in %d cells of %d (%d lines on %d, one too wide: %v):\n%s",
				said[max(len(said)-12, 0):], m.drawnW, listW-4, len(lines), m.height, wide, plain(m.View().Content))
		}
		text := m.result.lens.filters[""]
		if m.filter.open {
			typing++
			if got := strings.Join(strings.Fields(m.filter.text), " "); got != text || strings.ContainsRune(m.filter.text, 0x1b) {
				t.Fatalf("after %v the box holds %q and the rows are filtered by %q", said[max(len(said)-12, 0):], m.filter.text, text)
			}
		}
		if text != "" {
			filtered++
		}
		shown, all := m.result.raw.(view.Table), m.result.returned.(view.Table)
		if want := matching(all, text); len(shown.Rows) != len(want) {
			t.Fatalf("after %v %d rows are shown of the %d that %q finds", said[max(len(said)-12, 0):], len(shown.Rows), len(want), text)
		}
		cur, ok := m.cursorIn(m.result.raw)
		if !ok {
			none++
			continue
		}
		if at := m.result.returnedRow("", cur.row); m.row != cur.row || !slices.Equal(shown.Rows[cur.row], all.Rows[at]) {
			t.Fatalf("after %v the cursor is on row %d, %q, and the answer's row %d is %q",
				said[max(len(said)-12, 0):], m.row, shown.Rows[cur.row][0], at, all.Rows[at][0])
		}
	}
	if filtered < 100 || none < 10 || typing < 100 {
		t.Errorf("the storm filtered %d times, to nothing %d times, and typed %d times: too few to say anything of a filter", filtered, none, typing)
	}
}

// Whatever the tiles come to say once each of them has answered, no box gets shorter
// than the cap or than it was under it, none starts further up unless one gave back lines
// it was lent, none changes columns, and one that nobody gave a height is never past the
// most a tile takes, nor, on a canvas that is longer than the screen, past the cap into
// lines that something else would have had. What is selected stays on its line of the
// screen while the ones above it grow, as long as there is canvas left to move the window
// over.
func TestABoxNeverShrinksWhileTheScreenIsUp(t *testing.T) {
	overCanvases(t, func(t *testing.T, name string, m Model) {
		r := rand.New(rand.NewPCG(uint64(len(m.tiles)*m.width), 3))
		for i := 1; i < len(m.tiles); i++ {
			m = answeredBy(t, m, i, linesOf(r.IntN(30)))
		}
		if len(m.tiles) < 2 {
			return
		}
		for range 40 {
			if places := m.places(); r.IntN(3) == 0 {
				m.selectStop(places[r.IntN(len(places))].stop)
				m.clampScroll()
			} else if r.IntN(4) == 0 {
				m = wheeled(t, m, tea.MouseWheelDown)
			}
			before, top, whole := m.places(), m.windowTop(), selectionIsWhole(m)
			held, isOn := m.placeOf(m.currentStop())

			i := 1 + r.IntN(len(m.tiles)-1)
			if r.IntN(8) == 0 {
				m = sent(t, m, tileMsg{asks: m.tiles[i].asks, fired: m.tiles[i].lastFired, err: &view.Error{Code: "alpha.away", Message: "nobody answers", Hint: "wait"}})
			} else {
				m = answeredBy(t, m, i, linesOf(r.IntN(30)))
			}

			after, gaveBack := m.places(), false
			for k, p := range after {
				gaveBack = gaveBack || p.h < before[k].h
			}
			for k, p := range after {
				was := before[k]
				if p.stop != was.stop || p.x != was.x || p.w != was.w || p.track != was.track || p.span != was.span {
					t.Fatalf("%s: tile %d answered and %+v became %+v", name, i, was, p)
				}
				if p.y < was.y && !gaveBack || p.h < min(was.h, m.heightCap()) {
					t.Fatalf("%s: tile %d answered and %+v went up or got shorter: %+v", name, i, was, p)
				}
				if p.stop.header != "" || m.tiles[p.stop.tile].height > 0 {
					continue
				}
				if p.h > tileMostHeight {
					t.Fatalf("%s: %+v is taller than a tile may be: %s", name, p, canvasOf(m))
				}
				if p.h > m.heightCap() && m.canvasHeight() > m.restingRoom() {
					capped := slices.Clone(after)
					capped[k].h = m.heightCap()
					rise(capped)
					for j := range capped {
						if capped[j].y != after[j].y {
							t.Fatalf("%s: %+v is past the cap, and %+v is lower for it: %s", name, p, after[j], canvasOf(m))
						}
					}
				}
			}
			if !isOn || top == 0 || !whole || held.h > m.tilesRoom() || m.windowTop() == m.maxScroll() {
				continue
			}
			if now, _ := m.placeOf(held.stop); now.h == held.h && now.y-m.windowTop() != held.y-top {
				t.Fatalf("%s: tile %d answered and %+v went from line %d of the screen to %d", name, i, held.stop, held.y-top, now.y-m.windowTop())
			}
		}
	})
}
