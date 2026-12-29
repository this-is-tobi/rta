package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/render/picture"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// shipOpened is the harbour's list with the cursor on its third ship and what key opens on it
// beside, at w by 30.
func shipOpened(t *testing.T, key string, w int) (*harbour, Model) {
	t.Helper()
	port, m := inHarbour(t, "ship.list", 14, w, 30)
	return port, onKeys(t, m, "down", "down", key)
}

// shipSized is m once its terminal is w by h.
func shipSized(t *testing.T, m Model, w, h int) Model {
	t.Helper()
	return settled(t, m, tea.WindowSizeMsg{Width: w, Height: h})
}

// What a key of a row opens stands beside the list from the width a record does, whatever
// kind of answer it is, and takes the screen under it, where the way back reads the list
// again. What a key of the list opens for no row of it takes the screen on any terminal.
func TestWhatAKeyOfARowOpensStandsBesideItsList(t *testing.T) {
	for key, says := range map[string]string{"enter": "52,000 t", "o": "nothing to report", "v": "key  of " + shipID(2)} {
		port, m := shipOpened(t, key, 120)
		besideOn(t, m, shipID(2), says, "page")
		if _, right := sides(t, m); !strings.Contains(strings.SplitN(right, "\n", 2)[0], shipID(2)) {
			t.Errorf("the border of what %s opened does not say of which ship it is:\n%s", key, right)
		}
		port.ran = nil
		back := onKeys(t, m, "esc")
		aloneOn(t, back, "ship.list", "▸ "+shipID(2))
		port.ranOnly(t)

		port, m = shipOpened(t, key, 119)
		if aloneOn(t, m, m.current.ID, says); m.beside != nil {
			t.Errorf("at 119 the list is kept under what %s opened", key)
		}
		port.ran = nil
		aloneOn(t, onKeys(t, m, "esc"), "ship.list", "▸ "+shipID(2))
		port.ranOnly(t, "list")
	}

	_, m := shipOpened(t, "f", 160)
	aloneOn(t, m, "ship.tides", "tides")

	// Through a form, whose answer is one like another; the form has the screen.
	_, m = shipOpened(t, "w", 120)
	if m.mode != modeForm {
		t.Fatalf("w left the screen %v, want its form", m.mode)
	}
	besideOn(t, settled(t, typeIn(t, m, "tons"), pressFor("ctrl+s")), shipID(2), "weight  of "+shipID(2), "page")

	// What the command list opens is of no row, over a page beside its list and after the form
	// of a row that was left.
	for _, keys := range [][]string{{"enter"}, {"w", "esc"}} {
		_, m = shipOpened(t, keys[0], 120)
		listed := onKeys(t, onKeys(t, m, keys[1:]...), "ctrl+k")
		if m = onKeys(t, typeIn(t, listed, "ship.tides"), "enter"); m.beside != nil {
			t.Errorf("a list is kept under what the command list opened after %q", keys)
		}
		aloneOn(t, m, "ship.tides", "tides")
	}

	// The page of a tile has no list beside it.
	port := &harbour{ships: []string{shipID(0)}}
	reg := port.registry(t)
	home, _ := New(reg, config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	dash := home.(Model)
	at := slices.IndexFunc(dash.tiles, func(tl tile) bool { return tl.cap.ID == "ship.list" })
	if at < 0 {
		t.Fatal("premise: the list has no tile")
	}
	next, _ := dash.openTile(at)
	aloneOn(t, landsOn(t, next.(Model)), "ship.list", shipID(0))
}

// The page has three fifths of the width, and the list no less than it can be walked in and
// no more than it uses; a record keeps the widths it has.
func TestThePagesShareOfTheWidth(t *testing.T) {
	_, m := shipOpened(t, "enter", 120)
	for _, tc := range []struct{ w, list int }{{120, 48}, {140, 56}, {160, 64}, {200, 80}, {260, 80}} {
		at := shipSized(t, m, tc.w, 30)
		left, right := sides(t, at)
		if got := lipgloss.Width(strings.SplitN(left, "\n", 2)[0]); got != tc.list || lipgloss.Width(strings.SplitN(right, "\n", 2)[0]) != tc.w-tc.list {
			t.Errorf("at %d the list has %d cells, want %d and the page the rest", tc.w, got, tc.list)
		}
		if at.viewport.Width() != tc.w-tc.list-4 || at.beside.viewport.Width() != tc.list-4 {
			t.Errorf("at %d the page is drawn in %d cells and the list in %d", tc.w, at.viewport.Width(), at.beside.viewport.Width())
		}
	}
}

// Tab and shift+tab hand the keys over, and each side's keys do on it what they do when it
// is alone: the arrows walk its rows, and its actions act on its own. Nothing runs for it.
func TestEachSideHasItsOwnKeys(t *testing.T) {
	port, m := shipOpened(t, "enter", 140)
	port.ran = nil
	for _, key := range []string{"tab", "shift+tab"} {
		list := quietly(t, m, pressFor(key))
		besideOn(t, list, shipID(2), "tonnage", "list")
		besideOn(t, quietly(t, list, pressFor(key)), shipID(2), "tonnage", "page")
	}
	page := quietly(t, m, pressFor("down"))
	if _, right := sides(t, page); !strings.Contains(marked(right), "Brook") {
		t.Errorf("down in the page walked something else:\n%s", right)
	}
	besideOn(t, page, shipID(2), "tonnage", "page")
	walked := page
	for i, key := range []string{"tab", "down", "down", "down"} {
		walked = quietly(t, walked, pressFor(key))
		besideOn(t, walked, shipID(2+i), "tonnage  52", "list")
		if _, right := sides(t, walked); !strings.Contains(marked(right), "Brook") || !strings.Contains(right, "ship.show  "+shipID(2)) {
			t.Fatalf("walking the list changed the page beside it:\n%s", right)
		}
	}
	port.ranOnly(t)
	towed := onKeys(t, walked, "t")
	port.ranOnly(t, "tow "+shipID(5), "list")
	besideOn(t, towed, shipID(5), "tonnage", "list")
	onKeys(t, towed, "tab", "t")
	port.ranOnly(t, "tow "+shipID(2), "show "+shipID(2))
}

// Enter on another row opens that one's page in the place of the first, with the keys, and
// from the cursor's first place in it.
func TestAnotherRowsPageTakesThePlace(t *testing.T) {
	port, m := shipOpened(t, "enter", 140)
	m = onKeys(t, m, "down", "tab", "down")
	port.ran = nil
	next := onKeys(t, m, "enter")
	port.ranOnly(t, "show "+shipID(3))
	besideOn(t, next, shipID(3), "ship.show  "+shipID(3), "page")
	if _, right := sides(t, next); !strings.Contains(marked(right), "Ada") {
		t.Errorf("another ship's page opens where the first one's was left:\n%s", right)
	}
	port.ran = nil
	aloneOn(t, onKeys(t, next, "esc"), "ship.list", "▸ "+shipID(3))
	port.ranOnly(t)
}

// While a page is on its way the list stays, and the pane the page lands in says what is
// asked; a call that is stopped leaves both sides as they were, and the list read again as
// after any call that is stopped.
func TestTheListStaysWhileAPageIsOnItsWay(t *testing.T) {
	port, m := inHarbour(t, "ship.list", 14, 140, 30)
	next, _ := m.Update(pressFor("enter"))
	onItsWay := next.(Model)
	lines := screenLines(onItsWay)
	at, _ := onItsWay.sideWidths()
	if left := string([]rune(strings.Join(lines[:1], ""))[:at]); onItsWay.mode != modeRunning || !strings.Contains(left, "ship.list") ||
		!strings.Contains(marked(strings.Join(lines, "\n")), shipID(0)) || !strings.Contains(strings.Join(lines, "\n"), "running ship.show") {
		t.Fatalf("while the page is on its way the screen is:\n%s", strings.Join(lines, "\n"))
	}
	port.ran = nil
	aloneOn(t, settled(t, onItsWay, pressFor("esc")), "ship.list", "▸ "+shipID(0))
	port.ranOnly(t, "list")

	// With a page beside already: the next one stopped, and the page itself asked again.
	m = landsOn(t, onItsWay)
	next, _ = onKeys(t, m, "tab", "down").Update(pressFor("enter"))
	besideOn(t, settled(t, next.(Model), pressFor("esc")), shipID(1), "ship.show  "+shipID(0), "list")
	leaf := onKeys(t, m, "esc", "o")
	again, _ := leaf.Update(pressFor("r"))
	if left := screenLines(again.(Model))[0]; again.(Model).mode != modeRunning || !strings.Contains(left, "ship.list") {
		t.Fatalf("a page asked again takes the list away: %s", left)
	}
	port.ran = nil
	besideOn(t, settled(t, again.(Model), pressFor("esc")), shipID(0), "nothing to report", "page")
	port.ranOnly(t)
}

// `|` gives the page the whole screen and puts it back, from either side, and so for a
// record. It holds for what is opened next, and does nothing where there is one side.
func TestTheFullScreenOfWhatStandsBeside(t *testing.T) {
	port, m := shipOpened(t, "enter", 140)
	port.ran = nil
	for _, from := range []Model{m, onKeys(t, m, "tab")} {
		full := quietly(t, from, pressFor("|"))
		aloneOn(t, full, "ship.show", "tonnage")
		besideOn(t, quietly(t, full, pressFor("|")), shipID(2), "tonnage", "page")
		if got := quietly(t, full, pressFor("tab")); got.current.ID != "ship.show" {
			t.Error("tab on the full screen hands the keys to a list nobody sees")
		}
	}
	list := quietly(t, quietly(t, m, pressFor("|")), pressFor("esc"))
	aloneOn(t, list, "ship.list", "▸ "+shipID(2))
	port.ranOnly(t)
	next := onKeys(t, list, "down", "enter")
	aloneOn(t, next, "ship.show", shipID(3))
	besideOn(t, onKeys(t, next, "|"), shipID(3), "tonnage", "page")

	// A record: from the list and from in it, and the next one opens as the last was left.
	record := quietly(t, onKeys(t, m, "esc"), pressFor("space"))
	recordOnScreen(t, record, inspectSplit, false)
	sheet := quietly(t, record, pressFor("|"))
	recordOnScreen(t, sheet, inspectSheet, true)
	recordOnScreen(t, quietly(t, sheet, pressFor("|")), inspectSplit, true)
	closed := quietly(t, sheet, pressFor("esc"))
	recordOnScreen(t, closed, inspectClosed, false)
	recordOnScreen(t, quietly(t, closed, pressFor("space")), inspectSheet, true)

	for name, alone := range map[string]Model{"a list alone": onKeys(t, m, "esc"), "a narrow page": shipSized(t, m, 100, 30)} {
		if got := quietly(t, alone, pressFor("|")); got.full {
			t.Errorf("| is taken on %s, where nothing stands beside", name)
		}
	}
}

// esc closes the page from either side, with no call, and the list has the width again and
// the cursor where it was; the next one leaves.
func TestEscClosesThePageFromEitherSide(t *testing.T) {
	port, m := shipOpened(t, "enter", 140)
	port.ran = nil
	for name, from := range map[string]Model{"the page": m, "the list": onKeys(t, m, "tab")} {
		closed := quietly(t, from, pressFor("esc"))
		if aloneOn(t, closed, "ship.list", "▸ "+shipID(2)); closed.viewport.Width() != 136 || closed.beside != nil {
			t.Errorf("closed from %s the list is drawn in %d cells, want 136", name, closed.viewport.Width())
		}
		if left := settled(t, closed, pressFor("esc")); left.mode == modeResult || left.beside != nil {
			t.Errorf("the second esc from %s does not leave the list", name)
		}
	}
	port.ranOnly(t)
	if away := onKeys(t, typeIn(t, onKeys(t, m, "ctrl+k"), "browse"), "enter"); away.mode != modeBrowse || away.beside != nil {
		t.Errorf("the catalogue is mode %v, and a list is kept under it (%v)", away.mode, away.beside != nil)
	}
	// Flows that begin elsewhere take neither side along.
	tides, _ := m.reg.Capability("ship.tides")
	next, _ := onKeys(t, m, "tab").open(tides)
	if other := landsOn(t, next.(Model)).settleBeside(); other.beside != nil {
		t.Error("a capability opened by name still has the last flow's page beside it")
	}
}

// A terminal that gets narrower shows the side that has the keys, and both again once it
// is wide enough; closed meanwhile, the page gives way to the list as it was.
func TestAResizeWithTwoSides(t *testing.T) {
	port, m := shipOpened(t, "enter", 160)
	port.ran = nil
	page := shipSized(t, m, 100, 30)
	aloneOn(t, page, "ship.show", "tonnage")
	besideOn(t, shipSized(t, page, 160, 30), shipID(2), "tonnage", "page")
	aloneOn(t, onKeys(t, page, "esc"), "ship.list", "▸ "+shipID(2))

	list := shipSized(t, onKeys(t, m, "tab", "down"), 100, 30)
	aloneOn(t, list, "ship.list", "▸ "+shipID(3))
	besideOn(t, shipSized(t, onKeys(t, list, "down"), 160, 30), shipID(4), "tonnage", "list")
	if left := settled(t, list, pressFor("esc")); left.mode == modeResult || left.beside != nil {
		t.Errorf("esc on a list alone on a narrow screen leaves mode %v and the page nobody sees (%v)", left.mode, left.beside != nil)
	}
	port.ranOnly(t)
	// Each side is laid out for its new room, and each is as tall as the other.
	for _, size := range [][2]int{{120, 12}, {200, 50}, {121, 7}} {
		at := shipSized(t, m, size[0], size[1])
		for i, line := range screenLines(at) {
			if lipgloss.Width(line) > size[0] {
				t.Errorf("%v: line %d is %d cells", size, i, lipgloss.Width(line))
			}
		}
		if got := len(screenLines(at)); got != size[1] || at.beside.viewport.Height() != at.viewport.Height() {
			t.Errorf("%v: the screen is %d lines, the page %d and the list %d", size, got, at.viewport.Height(), at.beside.viewport.Height())
		}
	}
}

// The pointer works on the side it is over: a click gives it the keys and puts the cursor
// on what was clicked, and the wheel scrolls it and leaves the keys.
func TestThePointerIsOverASide(t *testing.T) {
	port, m := inHarbour(t, "ship.list", 60, 140, 20)
	m = onKeys(t, m, "o")
	port.ran = nil
	list := clickAt(t, m, 6, 7)
	besideOn(t, list, shipID(3), "nothing to report", "list")
	// On the row it is on already, which opens a record on a list alone, nothing closes.
	besideOn(t, clickAt(t, list, 6, 7), shipID(3), "nothing to report", "list")
	besideOn(t, clickAt(t, list, 100, 7), shipID(3), "nothing to report", "page")

	wheel := func(m Model, x int) Model {
		return quietly(t, m, tea.MouseWheelMsg{X: x, Y: 6, Button: tea.MouseWheelDown})
	}
	over := wheel(m, 6)
	if over.beside.row != wheelStep || over.viewport.YOffset() != 0 || sideWithKeys(over) != "page" {
		t.Errorf("over the list the wheel left its row %d and the page at line %d", over.beside.row, over.viewport.YOffset())
	}
	besideOn(t, over, shipID(wheelStep), "nothing to report", "page")
	over = wheel(m, 100)
	if over.beside.row != 0 || over.viewport.YOffset() != wheelStep {
		t.Errorf("over the page the wheel left the list on row %d and the page at line %d", over.beside.row, over.viewport.YOffset())
	}
	over = wheel(onKeys(t, m, "tab"), 100)
	if over.row != 0 || over.beside.viewport.YOffset() != wheelStep || sideWithKeys(over) != "list" {
		t.Errorf("with the keys in the list, the wheel over the page left row %d and line %d", over.row, over.beside.viewport.YOffset())
	}
	port.ranOnly(t)
}

// Each side is read again by itself, while it has the keys, and the cursor stays on its
// row on both: rows that came above it move the mark and not what the next key acts on.
func TestASideIsReadAgainWithTheKeys(t *testing.T) {
	port, m := shipOpened(t, "enter", 140)
	port.ran = nil
	again := onKeys(t, m, "down", "r")
	port.ranOnly(t, "show "+shipID(2))
	besideOn(t, again, shipID(2), "tonnage", "page")
	if _, right := sides(t, again); !strings.Contains(marked(right), "Brook") {
		t.Errorf("read again, the page's cursor is elsewhere:\n%s", right)
	}
	port.ships = append([]string{shipID(90), shipID(91)}, port.ships...)
	list := onKeys(t, again, "tab", "r")
	port.ranOnly(t, "list")
	besideOn(t, list, shipID(2), "tonnage", "list")
	besideOn(t, onKeys(t, list, "tab"), shipID(2), "tonnage", "page")
	// The page's rows went on being its own through all of that.
	onKeys(t, list, "tab", "enter")
	port.ranOnly(t, "sailor "+shipID(2)+"-1")
	onKeys(t, list, "t")
	port.ranOnly(t, "tow "+shipID(2), "list")

	// A row that went by itself says so, and its page stays: it is what was read of it.
	port.ships = slices.DeleteFunc(port.ships, func(id string) bool { return id == shipID(2) })
	left := onKeys(t, list, "r")
	besideOn(t, left, shipID(3), "ship.show  "+shipID(2), "list")
	if left.left.text == "" {
		t.Error("the row under the cursor left and nothing says so")
	}
}

// A list that reads itself again does it with the keys and not without them, says it is
// live only then, and an answer that was on its way when they left lands on neither side:
// the two can be the same capability.
func TestALiveListBesideAPage(t *testing.T) {
	port, m := inHarbour(t, "ship.watch", 14, 140, 30)
	ticked := func(m Model) (Model, bool) {
		m.runs = newRunsOut() // the run of the tick before is never answered here
		seq := m.runSeq
		next, _ := m.Update(tickMsg{gen: m.tickGen})
		return next.(Model), next.(Model).runSeq != seq
	}
	if _, read := ticked(m); !read {
		t.Fatal("premise: a tick does not read the live list")
	}
	m = onKeys(t, m, "enter")
	left, _ := sides(t, m)
	if _, read := ticked(m); read || strings.Contains(left, "live") {
		t.Errorf("without the keys the list is read by its clock (%v), or says it is live:\n%s", read, left)
	}
	list := onKeys(t, m, "tab")
	reading, read := ticked(list)
	if left, _ = sides(t, list); !read || !strings.Contains(left, "live") {
		t.Errorf("with the keys back the list is not live (read %v):\n%s", read, left)
	}
	onItsWay := reading.runSeq
	page := onKeys(t, reading, "tab")
	watch, _ := m.reg.Capability("ship.watch")
	port.ships = port.ships[:2]
	for _, live := range []bool{true, false} {
		late, _ := page.Update(resultMsg{cap: watch, view: port.list(), live: live, seq: onItsWay})
		besideOn(t, late.(Model), shipID(0), "tonnage", "page")
		if left, _ := sides(t, late.(Model)); !strings.Contains(left, shipID(5)) {
			t.Errorf("an answer to the side that lost the keys has landed (live %v):\n%s", live, left)
		}
	}
	for _, key := range []string{"tab", "esc"} {
		if _, clock := page.Update(pressFor(key)); clock == nil {
			t.Errorf("%s gives the keys to the live list, and no clock reads it on", key)
		}
	}
	if _, read := ticked(onKeys(t, page, "esc")); !read {
		t.Error("the live list is not live again once the page is closed")
	}
}

// A page opened from a page stands beside it where it has a list to walk, and has the
// screen where it has none; and esc goes back to what was on the screen before it.
func TestAPageOpenedFromAPage(t *testing.T) {
	port, m := shipOpened(t, "enter", 140)
	port.ran = nil
	sailor := onKeys(t, m, "down", "enter")
	port.ranOnly(t, "sailor "+shipID(2)+"-1")
	besideOn(t, sailor, "Brook", "sailor  of "+shipID(2)+"-1", "page")
	back := quietly(t, sailor, pressFor("esc"))
	besideOn(t, back, shipID(2), "tonnage", "page")
	aloneOn(t, quietly(t, back, pressFor("esc")), "ship.list", "▸ "+shipID(2))
	// And from the list side of the second two.
	besideOn(t, quietly(t, onKeys(t, sailor, "tab"), pressFor("esc")), shipID(2), "tonnage", "page")

	// The page of a ship its owner's list opens is the page the way came by, and takes its
	// place beside the first list: that is a way back, and one list more would be kept for each.
	fleet := onKeys(t, m, "n")
	besideOn(t, fleet, "Ada", "Golden Hind", "page")
	other := onKeys(t, fleet, "end", "enter")
	besideOn(t, other, shipID(2), "ship.show  "+shipID(13), "page")
	aloneOn(t, quietly(t, other, pressFor("esc")), "ship.list", "▸ "+shipID(2))

	// What has the screen to itself is beside neither, and the two are there after it.
	tides := onKeys(t, m, "tab", "f")
	aloneOn(t, tides, "ship.tides", "tides")
	besideOn(t, onKeys(t, tides, "esc"), shipID(2), "tonnage", "list")

	// A filter that shows no sailor leaves the page none to walk.
	bare := onKeys(t, m, "/", "z", "z", "enter")
	log := onKeys(t, bare, "o")
	aloneOn(t, log, "ship.log", "nothing to report")
	besideOn(t, onKeys(t, log, "esc"), shipID(2), "tonnage", "page")
}

// What failed and what was refused is a result as another is: beside the list, saying of
// which row, and closed the same way.
func TestAFailureStandsBesideTheList(t *testing.T) {
	port, m := inHarbour(t, "ship.list", 14, 140, 30)
	port.down = true
	failed := onKeys(t, m, "down", "enter")
	besideOn(t, failed, shipID(1), "the harbour does not answer", "page")
	port.down = false
	besideOn(t, onKeys(t, failed, "r"), shipID(1), "tonnage", "page")
	aloneOn(t, quietly(t, failed, pressFor("esc")), "ship.list", "▸ "+shipID(1))

	// One refused before it is sent, as when the connection cannot be read or the form
	// cannot open.
	show, _ := m.reg.Capability("ship.show")
	pressed := onKeys(t, m, "down")
	pressed.opening = true
	next, _ := pressed.formError(show, map[string]any{"id": shipID(1)}, view.Errorf("ship.refused", "no such berth"))
	refused := settled(t, next.(Model), nil)
	besideOn(t, refused, shipID(1), "no such berth", "page")
	port.ran = nil
	aloneOn(t, quietly(t, refused, pressFor("esc")), "ship.list", "▸ "+shipID(1))
	port.ranOnly(t)
}

// A question has the screen, and after its no both sides are as they were. After its yes the
// page of a ship that is gone goes with it, and another ship's page stays.
func TestAQuestionAskedFromEitherSide(t *testing.T) {
	port, m := shipOpened(t, "enter", 140)
	port.ran = nil
	for _, from := range []struct {
		m    Model
		keys string
	}{{m, "page"}, {onKeys(t, m, "tab"), "list"}} {
		tried, _ := from.m.Update(pressFor("x"))
		if m := tried.(Model); m.mode != modeRunning || !m.previewing || m.split() || m.aside != nil {
			t.Errorf("the dry run x starts from the %s has two sides, and its answer the screen", from.keys)
		}
		asked := onKeys(t, from.m, "x")
		if asked.mode != modeConfirm || asked.viewport.Width() != 136 {
			t.Fatalf("x from the %s left the screen %v, the answer drawn in %d cells", from.keys, asked.mode, asked.viewport.Width())
		}
		besideOn(t, onKeys(t, asked, "esc"), shipID(2), "tonnage", from.keys)
	}

	// Nor does a list make room for what comes back to it, or for a question.
	list := onKeys(t, m, "esc")
	for _, key := range []string{"t", "x", "B"} {
		if next, _ := list.Update(pressFor(key)); next.(Model).mode != modeRunning || next.(Model).aside != nil {
			t.Errorf("while %s runs from the list, the list is laid out for a page beside it", key)
		}
	}
	broken := onKeys(t, list, "B", "enter")
	aloneOn(t, broken, "ship.break", "scrap  of "+shipID(2))
	aloneOn(t, onKeys(t, broken, "esc"), "ship.list", "▸ "+shipID(2))

	gone := func() { port.ships = slices.DeleteFunc(port.ships, func(id string) bool { return id == shipID(2) }) }
	asked := onKeys(t, m, "x")
	gone()
	aloneOn(t, onKeys(t, asked, "enter"), "ship.list", "▸ "+shipID(3))

	port, m = shipOpened(t, "enter", 140)
	asked = onKeys(t, m, "tab", "x")
	gone()
	aloneOn(t, onKeys(t, asked, "enter"), "ship.list", "▸ "+shipID(3))

	port, m = shipOpened(t, "enter", 140)
	asked = onKeys(t, m, "tab", "down", "x")
	port.ships = slices.DeleteFunc(port.ships, func(id string) bool { return id == shipID(3) })
	besideOn(t, onKeys(t, asked, "enter"), shipID(4), "ship.show  "+shipID(2), "list")
}

// A write is followed by what followed it before: the page it was pressed on is read again,
// and the list on the way back to it. Until then the other side says it is older than the
// write, and is not read behind the one that has the keys.
func TestAWriteLeavesTheOtherSideOutOfDate(t *testing.T) {
	const old = "before the last write"
	port, m := shipOpened(t, "enter", 140)
	port.ran = nil
	towed := onKeys(t, m, "t")
	port.ranOnly(t, "tow "+shipID(2), "show "+shipID(2))
	besideOn(t, towed, shipID(2), "tonnage", "page")
	if left, right := sides(t, towed); !strings.Contains(left, old) || strings.Contains(right, old) || !strings.Contains(towed.flash, "towed") {
		t.Errorf("after a write from the page the screen is:\n%s", plain(towed.View().Content))
	}
	back := onKeys(t, towed, "esc")
	port.ranOnly(t, "list")
	if aloneOn(t, back, "ship.list", "▸ "+shipID(2)); strings.Contains(plain(back.View().Content), old) {
		t.Error("the list that was read again says it is older than the write")
	}

	towed = onKeys(t, m, "tab", "t")
	port.ranOnly(t, "tow "+shipID(2), "list")
	if left, right := sides(t, towed); strings.Contains(left, old) || !strings.Contains(right, old) {
		t.Errorf("after a write from the list the screen is:\n%s", plain(towed.View().Content))
	}
	// What only reveals has written nothing.
	if left, _ := sides(t, onKeys(t, m, "esc", "v")); strings.Contains(left, old) {
		t.Error("a list is out of date for a value that was read")
	}
	// A write that failed may have done some of it.
	port.down = true
	failed := onKeys(t, m, "tab", "t")
	besideOn(t, failed, shipID(2), "the harbour does not answer", "page")
	port.down, port.ran = false, nil
	onKeys(t, failed, "esc")
	port.ranOnly(t, "list")
}

// The list is as the person has it through everything the page does: its filter, its order
// and its columns, with the row under the cursor.
func TestTheListKeepsItsLensBesideAPage(t *testing.T) {
	port, m := inHarbour(t, "ship.list", 14, 140, 30)
	m = onKeys(t, m, "/", "d", "a", "y", "enter").sortResult(tableOrder{column: "ID", desc: true})
	l := m.result.lens
	l.off = map[string][]string{"": {"Flag"}}
	m = m.viewedIn(l)
	as := func(m Model, when string) {
		t.Helper()
		content := plain(m.View().Content)
		if left, _ := sides(t, m); strings.Contains(left, "Aurora") || strings.Contains(left, "FLAG") ||
			strings.Index(left, shipID(8)) > strings.Index(left, shipID(2)) || !strings.Contains(marked(left), shipID(2)) {
			t.Fatalf("%s the list is not as it was:\n%s", when, content)
		}
	}
	as(m, "premise:")
	page := onKeys(t, m, "enter")
	as(page, "beside its page")
	as(onKeys(t, page, "r", "t"), "after the page was read again and written from")
	as(onKeys(t, page, "/", "a", "d", "a", "enter", "esc", "tab"), "after a filter of the page's own")
	as(onKeys(t, page, "tab", "r"), "read again beside its page")
	as(onKeys(t, page, "esc"), "alone again")
	port.ran = nil
	onKeys(t, page, "tab", "o")
	port.ranOnly(t, "log "+shipID(2))
	// The filter of the page is its own to clear, before the page closes.
	filtered := onKeys(t, page, "/", "a", "d", "a", "enter")
	besideOn(t, onKeys(t, filtered, "esc"), shipID(2), "Brook", "page")
	// On the list side esc closes the page first, and the filter stays.
	as(onKeys(t, page, "tab", "esc"), "closed from the list side")
}

// Space in the list shows the record of the row in the place of the page, and enter the
// page in the place of a record, which is back once the page is closed. A page with rows
// shows theirs beside itself, and its list comes back after.
func TestARecordAndAPageTakeTurns(t *testing.T) {
	port, m := shipOpened(t, "enter", 140)
	port.ran = nil
	record := quietly(t, onKeys(t, m, "tab"), pressFor("space"))
	if recordOnScreen(t, record, inspectSplit, false); record.beside != nil || !strings.Contains(paneOf(t, record), "Daybreak") {
		t.Fatalf("space beside a page does not show the record:\n%s", plain(record.View().Content))
	}
	port.ranOnly(t)
	page := onKeys(t, record, "enter")
	besideOn(t, page, shipID(2), "tonnage", "page")
	recordOnScreen(t, quietly(t, page, pressFor("esc")), inspectSplit, false)
	recordOnScreen(t, quietly(t, onKeys(t, page, "tab"), pressFor("esc")), inspectSplit, false)
	// From in the record, with the keys: they are there again on the way back, but not when
	// the list was given them since.
	page = onKeys(t, record, "tab", "enter")
	recordOnScreen(t, quietly(t, page, pressFor("esc")), inspectSplit, true)
	recordOnScreen(t, quietly(t, onKeys(t, page, "tab"), pressFor("esc")), inspectSplit, false)

	sailor := quietly(t, m, pressFor("space"))
	if recordOnScreen(t, sailor, inspectSplit, false); !strings.Contains(paneOf(t, sailor), "Ada") {
		t.Fatalf("space in the page does not show its row:\n%s", plain(sailor.View().Content))
	}
	besideOn(t, quietly(t, sailor, pressFor("esc")), shipID(2), "tonnage", "page")
}

// The side with the keys is the one whose border is lit, and drawn heavy where there is no
// colour to light it.
func TestTheSideWithTheKeysIsTheOneLit(t *testing.T) {
	_, m := shipOpened(t, "enter", 140)
	m.noColor = true
	for _, tc := range []struct {
		m          Model
		list, page string
	}{{m, "╭", "┏"}, {onKeys(t, m, "tab"), "┏", "╭"}} {
		left, right := sides(t, tc.m)
		if !strings.HasPrefix(left, tc.list) || !strings.HasPrefix(right, tc.page) {
			t.Errorf("with the keys in the %s the borders are wrong:\n%s", sideWithKeys(tc.m), plain(tc.m.View().Content))
		}
	}
	next, _ := onKeys(t, m, "tab").Update(pressFor("enter"))
	if line := screenLines(next.(Model))[0]; !strings.HasPrefix(line, "╭") || !strings.Contains(line, "┏") {
		t.Errorf("while a page is on its way the borders are %s", line)
	}
}

// A value that was revealed is on the screen or nowhere: it is dropped once it has no place
// beside the list, and so is a list that reveals once the page over it hides it, which is
// run again on the way back.
func TestWhatRevealsIsNotKeptOffTheScreen(t *testing.T) {
	_, m := shipOpened(t, "v", 140)
	list := onKeys(t, m, "tab")
	besideOn(t, list, shipID(2), "key  of", "list")
	besideOn(t, shipSized(t, shipSized(t, m, 100, 30), 140, 30), shipID(2), "key  of", "page")
	for name, hidden := range map[string]Model{
		"narrowed":      shipSized(t, list, 100, 30),
		"another row's": onKeys(t, list, "down", "o"),
		"a record's":    onKeys(t, list, "space"),
	} {
		for o := hidden.beside; o != nil; o = o.under {
			if o.current.ID == "ship.key" {
				t.Errorf("%s place taken, the value is still held", name)
			}
		}
	}
	aloneOn(t, shipSized(t, shipSized(t, list, 100, 30), 140, 30), "ship.list", shipID(2))

	// The same of the side at the left.
	port, m := inHarbour(t, "ship.codes", 14, 140, 30)
	page := onKeys(t, m, "down", "enter")
	besideOn(t, page, shipID(1), "tonnage", "page")
	port.ran = nil
	for name, hides := range map[string]Model{
		"the full screen": onKeys(t, page, "|"), "a narrow one": shipSized(t, page, 100, 30), "a record": onKeys(t, page, "space"),
	} {
		if hides.beside != nil {
			t.Fatalf("%s holds the list that reveals under it", name)
		}
	}
	back := onKeys(t, page, "tab", "down", "tab", "|", "esc")
	port.ranOnly(t, "list")
	aloneOn(t, back, "ship.codes", "▸ "+shipID(2))
	sailor := onKeys(t, page, "enter")
	if sailor.beside == nil || sailor.beside.under != nil {
		t.Error("the list that reveals is held under the two sides that took its place")
	}
	port.ran = nil
	onKeys(t, sailor, "esc", "esc")
	port.ranOnly(t, "list")
}

// A connection stated anew under another name is the one both sides are read through from
// then on, and the answers under them.
func TestAConnectionStatedAnewIsBothSides(t *testing.T) {
	_, m := shipOpened(t, "enter", 140)
	m = onKeys(t, m, "enter")
	through := func(a *answerState) {
		a.lastValues = map[string]any{profileInput: "old"}
		a.trail = slices.Clone(a.trail)
		for i := range a.trail {
			a.trail[i].values = map[string]any{profileInput: "old"}
		}
	}
	through(&m.answerState)
	m.beside = m.beside.each(through)
	m.holdAdHoc("ship", &config.Connection{}, "old", "new")
	answers := []answerState{m.answerState, m.beside.answerState, m.beside.under.answerState}
	for i, a := range answers {
		if a.lastValues[profileInput] != "new" || slices.ContainsFunc(a.trail, func(r runRef) bool { return r.values[profileInput] != "new" }) {
			t.Errorf("answer %d would still be read through the connection there was", i)
		}
	}
}

// The bar, the overlay and the command list name the keys of the side that has them, and
// the two that are about sides among them.
func TestTheKeysOfTwoSidesAreNamed(t *testing.T) {
	_, page := shipOpened(t, "enter", 140)
	_, leaf := shipOpened(t, "o", 140)
	list := onKeys(t, leaf, "tab")
	for _, tc := range []struct {
		name string
		m    Model
		want []string
	}{
		{"a page with keys of its own", page, []string{"tab list", "t tow", "esc close", "ctrl+k commands", "? help"}},
		{"a page with none", leaf, []string{"tab list", "| full screen", "esc close", "ctrl+k commands", "? help"}},
		{"the list", list, []string{"tab page", "o log", "esc close page", "ctrl+k commands", "? help"}},
		{"the full screen", onKeys(t, page, "|"), []string{"| ✓ full screen", "t tow", "esc close", "ctrl+k commands", "? help"}},
	} {
		if got := hintsOn(barAt(tc.m, modeResult, 140)); !slices.Equal(got, tc.want) {
			t.Errorf("on %s the bar is %v, want %v", tc.name, got, tc.want)
		}
	}
	for name, m := range map[string]Model{"the page": page, "the list": list} {
		help := plain(send(t, m, "?").View().Content)
		if !strings.Contains(help, "full screen") || !strings.Contains(help, "tab") {
			t.Errorf("? over %s does not name the keys of two sides:\n%s", name, help)
		}
		var full, tab *command
		for _, c := range m.commandEntries() {
			switch c.key {
			case "|":
				full = &c
			case "tab":
				tab = &c
			}
		}
		if full == nil || tab == nil {
			t.Fatalf("the command list over %s has neither key", name)
		}
		if next, _ := m.runCommand(*tab); sideWithKeys(next.(Model)) == sideWithKeys(m) {
			t.Errorf("tab chosen from the command list over %s does nothing", name)
		}
	}
	// Steps of a search leave tab to the sides.
	found := onKeys(t, leaf, "/", "4", "enter")
	if hints := hintsOn(barAt(found, modeResult, 140)); !slices.ContainsFunc(hints, func(h string) bool { return strings.HasPrefix(h, "n/N") }) {
		t.Errorf("a search of the page is stepped by %v", hints)
	}
	if sideWithKeys(onKeys(t, found, "tab")) != "list" {
		t.Error("tab with a search on does not go to the list")
	}
	sought := onKeys(t, page, "/", "tab", "d", "a", "y", "enter")
	if _, of := sought.foundAt(); of == 0 {
		t.Fatal("premise: the search of the page found nothing")
	}
	if hints := hintsOn(barAt(sought, modeResult, 140)); slices.ContainsFunc(hints, func(h string) bool { return strings.HasSuffix(h, " match") }) {
		t.Errorf("n is the page's own, and a search of it is stepped by %v", hints)
	}
	recordKeys := onKeys(t, page, "space", "tab")
	if !strings.Contains(plainFooter(recordKeys), "full screen") {
		t.Errorf("a record does not say it can have the screen: %s", plainFooter(recordKeys))
	}
	if got := plugin.ReservedActionKeys()["|"]; got != bindFull.label {
		t.Errorf("a plugin is told | is %q, and the screen says %q", got, bindFull.label)
	}
}

// A picture stands over the lines left for it on the side it is on, whichever has the keys.
func TestAPictureIsOnItsOwnSide(t *testing.T) {
	_, m := inHarbour(t, "ship.list", 14, 160, 30)
	m = sent(t, sent(t, m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor}), smallCells())
	asked, _ := onKeys(t, m, "down").Update(pressFor("enter"))
	page := asked.(Model)
	drawn := ship(shipID(1)).(view.Sections)
	drawn.Items = append([]view.Section{{Title: "Photograph", ID: "photo", View: pagePicture()}}, drawn.Items...)
	m = sent(t, page, resultMsg{cap: page.current, view: drawn, seq: page.runSeq, pictures: picture.ReadAll(drawn)})
	list, _ := m.sideWidths()
	for keys, m := range map[string]Model{"page": m, "list": onKeys(t, m, "tab")} {
		if at := checkPictures(t, "with the keys in the "+keys, m); at != 1 || sideWithKeys(m) != keys {
			t.Fatalf("with the keys in the %s, want them in the %s, %d pictures are in sight, want 1", sideWithKeys(m), keys, at)
		}
		if cells := seen(m.View().Images[0]); cells.Min.X != list+paneLeft {
			t.Errorf("with the keys in the %s the picture is at %v, and the page's pane at column %d", keys, cells, list+paneLeft)
		}
	}
}

// What the session has tables drawn as is so on both sides at once.
func TestWrappingReachesBothSides(t *testing.T) {
	_, m := inHarbour(t, "ship.list", 14, 140, 30)
	shipNames[2] += " of the northern line, as she is called in full by those who sail on her"
	t.Cleanup(func() { shipNames[2] = "Daybreak" })
	m = onKeys(t, m, "r", "enter")
	left, _ := sides(t, m)
	if strings.Contains(left, "sail on") {
		t.Fatal("premise: the name is whole in the list")
	}
	if left, _ = sides(t, onKeys(t, m, "W")); !strings.Contains(strings.Join(strings.Fields(strings.ReplaceAll(left, "│", " ")), " "), "sail") {
		t.Errorf("W in the page leaves the list as it was drawn:\n%s", left)
	}
}

// However it is walked, the screen is the size of the terminal, both sides are as tall, the
// list beside a page is at the level under it, and a key that only moves runs nothing.
func TestNoWalkBreaksTheTwoSides(t *testing.T) {
	port, m := shipOpened(t, "enter", 132)
	port.ran = nil
	keys := []string{"tab", "down", "|", "enter", "space", "tab", "esc", "up", "enter", "shift+tab", "end", "space", "|", "tab", "|", "esc", "o", "tab", "enter", "pgdown", "W", "|", "S", "esc", "z", "Z", "esc", "tab", "home"}
	runs := []string{"enter", "o"}
	for i := range 3 * len(keys) {
		key := keys[(i*7+i/len(keys))%len(keys)]
		was := len(port.ran)
		m = onKeys(t, m, key)
		if m.mode != modeResult && m.mode != modePick {
			_, m = shipOpened(t, "enter", 132)
			continue
		}
		if len(port.ran) != was && !slices.Contains(runs, key) && key != "esc" {
			t.Fatalf("step %d: %s ran %v", i, key, port.ran[was:])
		}
		lines := screenLines(m)
		if len(lines) != 30 {
			t.Fatalf("step %d, %s: the screen is %d lines", i, key, len(lines))
		}
		if m.split() && (m.beside.viewport.Height() != m.viewport.Height() || m.beside.level != m.depth() && m.beside.level != m.depth()-1) {
			t.Fatalf("step %d, %s: %s", i, key, fmt.Sprint(m.beside.level, m.depth()))
		}
	}
}
