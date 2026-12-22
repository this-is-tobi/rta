package tui

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Bubble Tea renders the initial model before it delivers a window size, so
// this is the first frame of every run. It has to be nothing: a dashboard laid
// out at width zero is unframed (panel gives the body back below ten cells),
// unwrapped (cli.Render reads a non-positive width as no limit) and taller than
// any screen (the window is the whole canvas when the height is unknown) —
// and the renderer diffs the next frame against whatever this one left behind.
//
// The tiles are filled first. With every tile still on "loading…" the unsized
// frame is small and innocuous; it is the filled one that carries the text
// that ends up inside a neighbour's border.
func TestUnsizedFrameIsEmpty(t *testing.T) {
	m := New(layoutRegistry(t), config.Dashboard{}, nil)
	for i, ti := range m.tiles {
		next, _ := m.Update(tileCmd(i, ti, statedConfig{}, "", nil, config.Connection{})())
		m = next.(Model)
	}
	if got := m.View().Content; got != "" {
		t.Errorf("painted %d lines before the terminal size was known:\n%s",
			lipgloss.Height(got), got)
	}
}

// A tile taller than the room there is was handed to the renderer at its full
// height, so on a short terminal the footer was what fell off the bottom. It is
// drawn at the room there is, with its last line and its bottom border.
func TestARowTallerThanTheScreenIsDrawnAtTheHeightThatFits(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	m := New(heightRegistry(t), config.Dashboard{Tiles: []config.Tile{{ID: "tall.info"}}}, nil)
	m = filled(t, m, 60, 16)
	content := plain(m.View().Content)
	if got := lipgloss.Height(content); got > 16 {
		t.Errorf("frame is %d lines on a 16-line terminal:\n%s", got, content)
	}
	lines := strings.Split(content, "\n")
	footer := lipgloss.Height(m.dashFooter())
	if above := lines[len(lines)-1-footer]; !strings.Contains(above, "╰") {
		t.Errorf("the line above the footer is not the tile's bottom border: %q", above)
	}
	if !strings.Contains(content, "│ … ") {
		t.Errorf("the clipped tile does not say it was clipped:\n%s", content)
	}
}

// A tile's answer sets its height, and so where the canvas ends. Scrolled to the
// end of six tall tiles, six short answers left the window on the last one alone
// above dead space, the header still saying there was more above, when they all fit.
func TestATileThatShrinksPullsTheWindowBackToFillTheScreen(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	tiles := make([]config.Tile, 6)
	for i := range tiles {
		tiles[i] = config.Tile{ID: "tall.info"}
	}
	m := New(heightRegistry(t), config.Dashboard{Tiles: tiles}, nil)
	// At sixty cells the grid is one column, so one under the other. Eighteen lines
	// under the bar hold three of them at the six of a tile that has not answered, or
	// six at tileMinHeight.
	m = sizedModel(t, m, 60, 30)
	m = sizedModel(t, m, 60, m.gridTop()+lipgloss.Height(m.dashFooter())+18)
	m.selected = 6
	m.clampScroll()
	if m.windowTop() != 3*tileWaitHeight || m.windowTop() != m.maxScroll() {
		t.Fatalf("the window is not on the last three tiles before the answers: %s", canvasOf(m))
	}
	for i := 1; i <= 6; i++ {
		next, _ := m.Update(tileMsg{key: "tall.info", idx: i, v: view.Text{Body: "one line"}})
		m = next.(Model)
	}
	if m.windowTop() != 0 {
		t.Errorf("after every tile shrank the six that fit are not all on the screen: %s", canvasOf(m))
	}
	if got := plain(m.View().Content); strings.Count(got, "╭") != 6 {
		t.Errorf("the frame does not show the six tiles that fit:\n%s", got)
	}
}

// Every frame on the way to a settled dashboard is one the renderer paints as
// a difference against the frame before, and in the alt screen it is allowed
// to move whole lines instead of repainting them. A frame that is a different
// shape from what the model says it drew — a row taller than its content, a
// tile without its border, a frame taller than the terminal — is therefore
// not a cosmetic problem: it is what makes the renderer move the wrong lines.
// So each frame, from the first sized one through every arrival in every
// order, has to agree with the places a click is looked up in.
//
// Not a golden of the frames: the same picture would rewrite itself on every
// header, footer or theme change and prove nothing more than this does.
func TestDashboardFirstFramesAreWholeFrames(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	for _, size := range layoutSizes {
		for _, order := range [][]int{{1, 2, 3, 4, 5}, {5, 4, 3, 2, 1}, {4, 1, 5, 2, 3}} {
			m := New(heightRegistry(t), dashFixture(), nil)
			next, _ := m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
			m = next.(Model)
			assertWholeFrame(t, fmt.Sprintf("%s before any answer", sizeName("dashboard", size.w)), m, size.w, size.h)
			for n, i := range order {
				next, _ = m.Update(tileCmd(i, m.tiles[i], statedConfig{}, "", nil, config.Connection{})())
				m = next.(Model)
				name := fmt.Sprintf("%s after %d of %v", sizeName("dashboard", size.w), n+1, order)
				assertWholeFrame(t, name, m, size.w, size.h)
			}
		}
	}
}

// dashFixture is the arrangement the frame sequence needs: rows that do not
// all end up the same height, so a result landing on one row moves every row
// below it. Across layoutSizes the grid is one, two or three columns, so the
// same five tiles fall into rows of different heights at each width.
func dashFixture() config.Dashboard {
	return config.Dashboard{Tiles: []config.Tile{
		{ID: "short.info"}, {ID: "mid.info"}, {ID: "short.info"},
		{ID: "tall.info"}, {ID: "short.info"},
	}}
}

// assertWholeFrame checks a frame against the places the model says it drew:
// header, strip, search bar, each box of the window, footer, inside the terminal in
// both directions. The places are the ones a click is looked up in, so a frame that
// disagrees with them is a frame whose clicks land on the wrong tile — and a frame
// whose lines the renderer is entitled to shift instead of repaint.
func assertWholeFrame(t *testing.T, name string, m Model, w, h int) {
	t.Helper()
	content := m.View().Content
	assertFits(t, name, content, w)
	if got := lipgloss.Height(content); got > h {
		t.Errorf("%s: %d lines tall, terminal is %d", name, got, h)
	}
	lines := strings.Split(plain(content), "\n")
	want := m.gridTop() + min(m.canvasHeight()-m.windowTop(), m.tilesRoom()) + lipgloss.Height(m.dashFooter())
	if len(lines) != want {
		t.Fatalf("%s: frame is %d lines, the geometry says %d:\n%s", name, len(lines), want, strings.Join(lines, "\n"))
	}
	// The cells of p on the frame's line y, a box being drawn in characters one cell
	// wide.
	cells := func(p place, y int) string {
		line := []rune(lines[m.gridTop()+y])
		return string(line[min(p.x, len(line)):min(p.x+p.w, len(line))])
	}
	opened := 0
	for _, p := range inWindow(m) {
		top, bottom := cells(p, p.y), cells(p, p.bottom()-1)
		if p.stop.header != "" {
			if p.h != 1 || !strings.Contains(top, p.stop.header) {
				t.Errorf("%s: the header of %s is drawn %d lines tall as %q", name, p.stop.header, p.h, top)
			}
			continue
		}
		opened++
		// The title on the border is what says whose frame this is. A tile's
		// body inside a neighbour's box is exactly this assertion failing.
		if id := m.tiles[p.stop.tile].cap.ID; !boxed(top, "╭", "╮") && !boxed(top, "┏", "┓") || !strings.Contains(top, id) {
			t.Errorf("%s: the box of %s does not open where it is: %q", name, id, top)
		}
		if !boxed(bottom, "╰", "╯") && !boxed(bottom, "┗", "┛") {
			t.Errorf("%s: the box of tile %d does not close where it does: %q", name, p.stop.tile, bottom)
		}
	}
	if drawn := strings.Count(strings.Join(lines[m.gridTop():], ""), "╭"); drawn != opened {
		t.Errorf("%s: %d boxes are drawn and the window holds %d:\n%s", name, drawn, opened, strings.Join(lines, "\n"))
	}
}

// boxed is whether a border starts and ends as one box's does.
func boxed(border, left, right string) bool {
	return strings.HasPrefix(border, left) && strings.HasSuffix(border, right) &&
		strings.Count(border, left) == 1 && strings.Count(border, right) == 1
}

// sentinel is wider than a tile's inner width in a three-column grid and
// narrower than the terminal, so a correctly drawn tile always hard-breaks it
// (cli.wrap) or truncates it (panel) and it can never reach the terminal
// whole, while a body rendered without any width — which is what panel hands
// back below ten cells, and what the dashboard asked of it on every unsized
// frame — carries it whole and inside the renderer's own clip. The grid has
// to stay three tiles wide for that: a row's last tile takes the remaining
// width, and a tile alone on its row is as wide as the terminal.
const sentinel = "ZZ0123456789abcdefghij0123456789abcdefghij0123456789abcdefghij"

// answeringRegistry is one previewable capability per name, each answering
// with a token nothing else on the screen renders, beside the sentinel.
func answeringRegistry(t *testing.T, names ...string) *registry.Registry {
	t.Helper()
	reg := registry.New()
	for _, name := range names {
		err := reg.Register(plugin.Plugin{
			Name: name, Summary: name + " fixture",
			Capabilities: []plugin.Capability{{
				ID: name + ".overview", Summary: "what " + name + " sees", Safety: plugin.Read,
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return view.KeyValue{Pairs: []view.Pair{
						{Key: "who", Value: "ANSWER-" + name},
						{Key: "blob", Value: sentinel},
					}}, nil
				},
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return reg
}

// The real program, real renderer, real size: whatever order the answers land
// in, no tile body ever reaches the terminal unclipped. This is the one
// screen-independent property the output stream can prove — where a line
// landed needs a terminal emulator, which is what the frame geometry test is
// for — so it is a guard on the program rather than a picture of it.
//
// One predicate over one read of the stream: teatest's output is consumed by
// whoever reads it first, so the sentinel is checked against every byte the
// program wrote, not against whatever an earlier wait left behind. The wait
// is on the answers, not on the titles, because an unchanged line is not a
// diff and would never be re-emitted.
func TestDashboardTilesArriveWithoutEscapingTheirPanels(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	names := []string{"alpha", "beta", "gamma"} // one full row at 120 cells, see sentinel
	tm := newTestModel(t, New(answeringRegistry(t, names...), config.Dashboard{}, nil),
		teatest.WithInitialTermSize(120, 36))
	var escaped string
	teatest.WaitFor(t, tm.Output(), func(bts []byte) bool {
		if i := bytes.Index(bts, []byte(sentinel)); i >= 0 {
			escaped = plain(string(bts[max(i-300, 0):min(i+len(sentinel)+100, len(bts))]))
			return true
		}
		for _, name := range names {
			if !bytes.Contains(bts, []byte("ANSWER-"+name)) {
				return false
			}
		}
		return true
	}, teatest.WithDuration(framePatience))
	if escaped != "" {
		t.Errorf("a tile body reached the terminal unclipped, around:\n%q", escaped)
	}
	quit(t, tm)
}

// filled sizes a model and delivers every tile's own result, the way the
// program does once the window size is known.
func filled(t *testing.T, m Model, w, h int) Model {
	t.Helper()
	next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m = next.(Model)
	for i, ti := range m.tiles {
		next, _ = m.Update(tileCmd(i, ti, statedConfig{}, "", nil, config.Connection{})())
		m = next.(Model)
	}
	return m
}

// A dashboard with nothing under the search bar says so. It looked like one
// that had failed to load, under a footer offering to select, move and hide
// what was not there; the note is what to press to get tiles back.
func TestAnEmptyDashboardSaysHowToGetTilesBack(t *testing.T) {
	m := New(registry.New(), config.Dashboard{}, nil)
	m = filled(t, m, 80, 24)
	if len(m.tileRows()) != 0 {
		t.Fatal("the fixture has tiles")
	}
	content := plain(m.View().Content)
	if !strings.Contains(content, "no tiles — p brings hidden ones back, + adds one") {
		t.Errorf("an empty dashboard says nothing:\n%s", content)
	}
	if got := lipgloss.Height(content); got > 24 {
		t.Errorf("the frame is %d lines on a 24-line terminal", got)
	}

	// And only where it fits: the frame that is already as tall as the terminal
	// is left alone.
	for _, h := range []int{9, 10, 12} {
		m = filled(t, New(registry.New(), config.Dashboard{}, nil), 40, h)
		if got := lipgloss.Height(plain(m.View().Content)); got > h {
			t.Errorf("the note pushed the frame to %d lines on a %d-line terminal", got, h)
		}
	}
}
