package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/pkg/view"
)

// filterRows is m with / pressed and text typed, the box still open.
func filterRows(t *testing.T, m Model, text string) Model {
	t.Helper()
	m = send(t, m, "/")
	if !m.filter.open {
		t.Fatalf("/ opened no box:\n%s", plain(m.View().Content))
	}
	return typed(t, m, text)
}

// shownDeploys are the names of the deploys the list on screen holds, in its order.
func shownDeploys(t *testing.T, m Model) []string {
	t.Helper()
	tbl, ok := m.result.raw.(view.Table)
	if !ok {
		t.Fatalf("the answer is a %T", m.result.raw)
	}
	out := make([]string, len(tbl.Rows))
	for i, row := range tbl.Rows {
		out[i] = row[1]
	}
	return out
}

// highlighted is the line of the list that carries the cursor.
func highlighted(t *testing.T, m Model) string {
	t.Helper()
	for _, line := range listSide(m) {
		if strings.Contains(line, "▸") {
			return line
		}
	}
	t.Fatalf("no line of the list carries the cursor:\n%s", plain(m.View().Content))
	return ""
}

// onScreen fails t unless the screen says every one of words.
func onScreen(t *testing.T, m Model, words ...string) {
	t.Helper()
	screen := plain(m.View().Content)
	for _, w := range words {
		if !strings.Contains(screen, w) {
			t.Errorf("the screen does not say %q:\n%s", w, screen)
		}
	}
}

// The rows are filtered at every key, every term has to match a cell of the row,
// whichever and in any case, and the box closes on enter with the filter on and
// the page's own keys back.
func TestTypingFiltersTheRowsOfATable(t *testing.T) {
	m := send(t, deploysOn(t, 64, 100, 24), "/")
	onScreen(t, m, "/ ▏", "64 rows")
	for i, step := range []struct {
		key  string
		rows int
	}{{"b", 64}, {"i", 24}, {"l", 8}, {"l", 8}, {" ", 8}, {"P", 8}, {"r", 8}, {"o", 8}, {"d", 8}, {"-", 8}, {"u", 0}, {"backspace", 8}} {
		m = send(t, m, step.key)
		if got := len(shownDeploys(t, m)); got != step.rows {
			t.Fatalf("after key %d (%s) the list holds %d rows, want %d:\n%s", i, step.key, got, step.rows, plain(m.View().Content))
		}
		onScreen(t, m, fmt.Sprintf("%d of 64 rows", step.rows))
	}
	for _, name := range shownDeploys(t, m) {
		if name != "billing-gateway" {
			t.Errorf("%q is not a deploy the filter leaves", name)
		}
	}
	kept := send(t, m, "enter")
	onScreen(t, kept, `8 of 64 rows · "bill Prod-"`)
	if kept.filter.open || strings.Contains(plain(kept.View().Content), "▏") {
		t.Errorf("enter left the box open:\n%s", plain(kept.View().Content))
	}
	if down := send(t, kept, "j"); down.row != 1 {
		t.Errorf("with the box closed j went to row %d, want 1", down.row)
	}
}

// A column nobody drew is still the row's: the commit and the image are hidden
// to fit, and turned off they still find their row.
func TestAFilterReadsTheColumnsThatAreNotDrawn(t *testing.T) {
	m := deploysOn(t, 30, 80, 24)
	if strings.Contains(plain(m.View().Content), "9c41e705") {
		t.Fatal("the commit is drawn, and the test needs a column that is not")
	}
	if got := shownDeploys(t, filterRows(t, m, "9c41e705")); !slices.Equal(got, []string{"search-indexer"}) {
		t.Errorf("a commit finds %v, want its one deploy", got)
	}
	var drained []string
	hosts := toggleColumns(t, hostsOn(t, &drained, 100, 24), hostColumns, "Region")
	hosts = filterRows(t, hosts, "us-east")
	if got := firstColumn(hosts.result.raw.(view.Table)); !slices.Equal(got, []string{"db-01"}) {
		t.Errorf("a region turned off finds %v, want db-01", got)
	}
}

// A filter reads what the screen may show. Matched, a masked value would be
// told a letter at a time by which rows stay.
func TestAFilterNeverFindsAMaskedValue(t *testing.T) {
	var ran []string
	m := relayOn(t, "relay.deploys", &ran, func() view.View { return relayMasked(12, "Commit", "Size") }, 100, 24)
	for _, secret := range []string{"hushed", relaySecret("Commit", 3), "typed-hushed", relaySecret("Size", 0)} {
		if got := shownDeploys(t, filterRows(t, m, secret)); len(got) != 0 {
			t.Errorf("%q finds %d rows, and it is in a masked column alone", secret, len(got))
		}
	}
	if got := shownDeploys(t, filterRows(t, m, "orbit-api")); len(got) != 2 {
		t.Errorf("beside a masked column orbit-api finds %d rows, want 2", len(got))
	}
}

// What finds a row is what the screen says of it: a cell is read as it is drawn,
// without the characters the drawing drops from it.
func TestAFilterReadsACellAsItIsDrawn(t *testing.T) {
	list := relayDeploys(12)
	list.Rows[4][1] = "night" + string(rune(0x07)) + "ly"
	var ran []string
	m := relayOn(t, "relay.deploys", &ran, func() view.View { return list }, 100, 24)
	if m = filterRows(t, m, "nightly"); len(shownDeploys(t, m)) != 1 {
		t.Errorf("the name on screen finds %d rows, want its one", len(shownDeploys(t, m)))
	}
}

// In the box every key that prints is a letter of the filter: the ones that are
// commands of every screen, the row actions', the record's and the answer's to a
// waiting call.
func TestTheKeysOfThePageAreTextInTheBox(t *testing.T) {
	var ran []string
	parkCall(t, "note.rm", "2", "would remove note 2: third note")
	m := relayOn(t, "relay.deploys", &ran, func() view.View { return relayDeploys(12) }, 100, 24)
	m = sent(t, m, waitingMsg{calls: []waitingCall{{agent: "claude", call: "note.rm 2"}}})
	const text = "?q:wpxryeSCWMcgG jkhl/"
	m = filterRows(t, m, text)
	if m.filter.text != text || m.mode != modeResult || m.help || m.commands != nil || m.wrap || m.inspecting() || len(ran) != 0 {
		t.Errorf("typed %q, the box holds %q (mode %v, help %v, list %v, wrap %v, record %v, ran %v)",
			text, m.filter.text, m.mode, m.help, m.commands != nil, m.wrap, m.inspecting(), ran)
	}
	for _, key := range []string{"tab", "home", "end", "pgdown", "ctrl+d", "left", "right", "shift+tab", "alt+q", "ctrl+s"} {
		if after := send(t, m, key); after.filter != m.filter || after.mode != modeResult || after.inspecting() {
			t.Errorf("%s changed the box to %+v (mode %v)", key, after.filter, after.mode)
		}
	}
	_, cmd := m.Update(pressFor("ctrl+c"))
	if cmd == nil {
		t.Error("ctrl+c does not quit from the box")
	}
}

// The line over the screen says how the waiting call is answered from the box,
// where its key is a letter.
func TestTheKeyOfAWaitingCallIsTextInTheBox(t *testing.T) {
	m, _ := realModel(t, 100, 30)
	c, ok := m.reg.Capability("sys.ps")
	if !ok {
		t.Fatal("no sys.ps to be the page of")
	}
	m = learn(t, sent(t, m, resultMsg{cap: c, view: relayDeploys(12)}), oneCall())
	if on := press(t, m, "w"); on.current.ID != queueCapability {
		t.Fatalf("premise: w on the page opened %q", on.current.ID)
	}
	typing := filterRows(t, m, "w")
	if typing.filter.text != "w" || typing.current.ID != "sys.ps" {
		t.Errorf("w left the box holding %q on %q", typing.filter.text, typing.current.ID)
	}
	if line := firstLine(typing.View().Content); !strings.Contains(line, "esc, then w") {
		t.Errorf("the line over the box says %q", line)
	}
}

// The box is corrected as every other box of the shell is.
func TestTheBoxIsCorrectedAsTheOthersAre(t *testing.T) {
	m := filterRows(t, deploysOn(t, 64, 100, 24), "bill prod")
	for _, step := range []struct {
		key, text string
	}{{"alt+backspace", "bill "}, {"backspace", "bill"}, {"ctrl+w", ""}} {
		if m = send(t, m, step.key); m.filter.text != step.text || !m.filter.open {
			t.Fatalf("after %s the box holds %q, open %v, want %q", step.key, m.filter.text, m.filter.open, step.text)
		}
	}
	if m = send(t, typed(t, m, "orbit"), "ctrl+u"); m.filter.text != "" || len(shownDeploys(t, m)) != 64 {
		t.Errorf("ctrl+u leaves %q and %d rows, want none and 64", m.filter.text, len(shownDeploys(t, m)))
	}
	if m = send(t, m, "backspace"); m.filter.open {
		t.Error("backspace in an empty box leaves it open")
	}
}

// esc in the box clears the filter and closes it. On the page the first one
// clears the filter that is on, as its bar says, and only the next one leaves.
func TestEscClearsAFilterBeforeItLeavesThePage(t *testing.T) {
	m := deploysOn(t, 64, 100, 24)
	out := send(t, filterRows(t, m, "bill"), "esc")
	if out.filter.open || out.mode != modeResult || len(shownDeploys(t, out)) != 64 || strings.Contains(plain(out.View().Content), "bill\"") {
		t.Fatalf("esc in the box leaves %d rows (open %v, mode %v)", len(shownDeploys(t, out)), out.filter.open, out.mode)
	}
	kept := send(t, filterRows(t, m, "bill"), "enter")
	onScreen(t, kept, "esc clear filter")
	cleared := send(t, kept, "esc")
	if cleared.mode != modeResult || len(shownDeploys(t, cleared)) != 64 {
		t.Fatalf("the first esc went to mode %v with %d rows, want the page with all of them", cleared.mode, len(shownDeploys(t, cleared)))
	}
	onScreen(t, cleared, "esc back")
	if left := send(t, cleared, "esc"); left.mode == modeResult {
		t.Error("the second esc stayed on the page")
	}
	// An emptied box is no filter, and enter on one leaves none behind.
	if none := send(t, send(t, filterRows(t, m, "b"), "backspace"), "enter"); len(none.result.lens.filters) != 0 {
		t.Errorf("an empty box left the filter %q", none.result.lens.filters)
	}
}

// / on a page with a filter opens the box on it, to be corrected and not typed
// again.
func TestTheBoxOpensOnTheFilterThatIsOn(t *testing.T) {
	m := send(t, filterRows(t, deploysOn(t, 64, 100, 24), "bill nothing"), "enter")
	if len(shownDeploys(t, m)) != 0 {
		t.Fatal("the filter leaves rows, and the test needs none")
	}
	m = send(t, m, "/")
	if !m.filter.open || m.filter.text != "bill nothing" {
		t.Fatalf("/ opened %+v, want the filter that is on", m.filter)
	}
	if m = send(t, m, "ctrl+w"); len(shownDeploys(t, m)) != 8 {
		t.Errorf("corrected to %q the filter leaves %d rows, want 8", m.filter.text, len(shownDeploys(t, m)))
	}
}

// Whatever order the rows are in and however few are left, what a key acts on is
// the row that is highlighted: a row action, its record, its copy and a click.
func TestNoKeyActsOnAnotherRowThanTheOneHighlighted(t *testing.T) {
	var ran []string
	m := relayOn(t, "relay.deploys", &ran, func() view.View { return relayDeploys(40) }, 200, 30)
	m = m.sortResult(tableOrder{column: "ID"})
	m = keysOn(t, filterRows(t, m, "orbit prod"), "enter", "home")
	if n := len(shownDeploys(t, m)); n != 10 {
		t.Fatalf("the filter leaves %d rows, want 10", n)
	}
	asReturned := relayDeploys(40)
	for i := range 10 {
		tbl := m.result.raw.(view.Table)
		id := tbl.Rows[i][0]
		at := slices.IndexFunc(asReturned.Rows, func(row []string) bool { return row[0] == id })
		if line := highlighted(t, m); m.row != i || !strings.Contains(line, id[len(id)-5:]) {
			t.Fatalf("row %d, %s, is not the one highlighted: %q", i, id, line)
		}
		if got := m.result.returnedRow("", i); got != at {
			t.Errorf("row %d is the answer's row %d, want %d", i, got, at)
		}
		if !slices.Equal(tbl.Values[i], asReturned.Values[at]) {
			t.Errorf("row %d has the values %q, want its own %q", i, tbl.Values[i], asReturned.Values[at])
		}
		ran = nil
		next, cmd := m.Update(pressFor("p"))
		drain(t, cmd)
		if !slices.Equal(ran, []string{"promote " + id}) {
			t.Errorf("on row %d p ran %v, want promote %s", i, ran, id)
		}
		_ = next
		if record := send(t, m, "space"); !strings.Contains(flowed(paneOf(t, record)), id) {
			t.Errorf("on row %d the record is another's than %s:\n%s", i, id, paneOf(t, record))
		}
		m = send(t, m, "down")
	}
	clicked := clickAt(t, m, 20, lineOfRow(t, m, 3))
	if clicked.row != 3 || !strings.Contains(highlighted(t, clicked), m.result.raw.(view.Table).Rows[3][0][18:]) {
		t.Errorf("a click on the fourth row shown put the cursor on row %d: %q", clicked.row, highlighted(t, clicked))
	}
}

// The up and down keys walk the rows the filter leaves while it is typed, and
// stay in the table it is typed for.
func TestTheArrowsWalkTheRowsWhileTheFilterIsTyped(t *testing.T) {
	m := filterRows(t, deploysOn(t, 64, 100, 24), "bill")
	m = keysOn(t, m, "down", "down", "up", "down")
	if m.row != 2 || !m.filter.open || m.filter.text != "bill" {
		t.Errorf("the arrows left the cursor on row %d and the box %+v", m.row, m.filter)
	}
	page := send(t, psOn(t, func() view.View { return usagePage() }, 100, 30), "/")
	page = keysOn(t, page, "down", "down", "down", "down", "down")
	if cur, _ := page.cursorIn(page.result.view); cur.section != "entries" || cur.row != 2 {
		t.Errorf("the arrows went to %s row %d, want the last row of the list the filter is typed for", cur.section, cur.row)
	}
}

// The cursor stays on its row for as long as the row is shown, and goes to the
// nearest one shown otherwise: near as the rows are ordered on screen.
func TestTheCursorStaysOnItsRowOrGoesToTheNearest(t *testing.T) {
	m := deploysOn(t, 64, 100, 24)
	for range 20 {
		m = send(t, m, "down")
	}
	stood := func(m Model) int { return m.result.returnedRow("", m.row) }
	if on := filterRows(t, m, "stock"); stood(on) != 20 {
		t.Errorf("row 20 is a stock-sync and the cursor went to row %d", stood(on))
	}
	// The billing rows are 1, 9, 17, 25: 17 is three away and 25 five.
	near := filterRows(t, m, "bill")
	if stood(near) != 17 {
		t.Errorf("from row 20 the cursor went to row %d, want 17, the nearest a billing deploy is", stood(near))
	}
	if back := send(t, near, "esc"); stood(back) != 17 || back.row != 17 {
		t.Errorf("cleared, the cursor is on row %d of the answer, shown at %d, want the row it was on, 17", stood(back), back.row)
	}
	// Turned round, row 20 is at 43, and the nearest is still 17, at 46.
	turned := filterRows(t, m.sortResult(tableOrder{column: "ID"}), "bill")
	if stood(turned) != 17 {
		t.Errorf("in the other order the cursor went to row %d, want 17", stood(turned))
	}
	// With nothing shown there is no row to be on, and the cursor comes back to
	// where it was once there is.
	none := filterRows(t, m, "nowhere")
	if none.walked() {
		t.Fatal("a filter nothing matches leaves a row")
	}
	if back := send(t, none, "esc"); stood(back) != 20 {
		t.Errorf("cleared from no row at all the cursor is on row %d, want 20, where it was", stood(back))
	}
	// And through a refresh of the list meanwhile, on the row and not at its place:
	// one that came in above it moves it down.
	id := m.result.raw.(view.Table).Rows[20][0]
	newer := relayDeploys(64)
	newer.Rows = append([][]string{append([]string{"dep_newest"}, newer.Rows[0][1:]...)}, newer.Rows...)
	c := m.result.cap
	again := sent(t, sent(t, none, resultMsg{cap: c, view: newer, live: true}), resultMsg{cap: c, view: newer, live: true})
	if back := send(t, again, "esc"); stood(back) != 21 || back.result.raw.(view.Table).Rows[back.row][0] != id {
		t.Errorf("refreshed with no row shown and cleared, the cursor is on row %d, %s; want 21, %s", stood(back), back.result.raw.(view.Table).Rows[back.row][0], id)
	}
	// Gone from the list, it is nobody's to go back to.
	left := relayDeploys(64)
	left.Rows = slices.Delete(left.Rows, 20, 21)
	if back := send(t, sent(t, none, resultMsg{cap: c, view: left, live: true}), "esc"); back.row != 0 {
		t.Errorf("the row it was on has left and the cursor is on row %d, want the first", back.row)
	}
}

// A re-run, a live refresh, a toggle, an order and the way back from a row's page
// all come back filtered, and to the same row.
func TestAFilterStaysThroughEverythingThatReadsTheListAgain(t *testing.T) {
	var ran []string
	m := relayOn(t, "relay.deploys", &ran, func() view.View { return relayDeploys(40) }, 100, 24)
	m = keysOn(t, filterRows(t, m, "orbit"), "enter", "down", "down")
	id := m.result.raw.(view.Table).Rows[2][0]
	holds := func(what string, m Model) {
		t.Helper()
		tbl, ok := m.result.raw.(view.Table)
		if m.mode != modeResult || !ok || len(tbl.Rows) != 10 || tbl.Rows[m.row][0] != id {
			t.Fatalf("%s: mode %v, %d rows, the cursor on row %d; want the 10 orbit deploys and %s:\n%s",
				what, m.mode, len(tbl.Rows), m.row, id, plain(m.View().Content))
		}
		onScreen(t, m, `10 of 40 rows · "orbit"`)
	}
	holds("filtered", m)
	holds("run again", pump(t, m, pressFor("r")))
	c, _ := m.reg.Capability("relay.deploys")
	holds("refreshed", sent(t, m, resultMsg{cap: c, view: relayDeploys(40), live: true}))
	holds("sorted", m.sortResult(tableOrder{column: "Service", desc: true}))
	show := pump(t, m, pressFor("enter"))
	if show.current.ID != "relay.show" || len(show.result.lens.filters) != 0 {
		t.Fatalf("enter opened %s with the filter %v", show.current.ID, show.result.lens.filters)
	}
	holds("back from the row's page", pump(t, show, pressFor("esc")))

	// Typed while the list is refreshed under the box, the filter goes on.
	typing := sent(t, filterRows(t, m, " api"), resultMsg{cap: c, view: relayDeploys(48), live: true})
	if typing = typed(t, typing, " prod"); typing.filter.text != "orbit api prod" || len(shownDeploys(t, typing)) != 6 {
		t.Errorf("after a refresh the box holds %+v over %d rows, want orbit api prod and 6", typing.filter, len(shownDeploys(t, typing)))
	}

	var drained []string
	hosts := send(t, filterRows(t, hostsOn(t, &drained, 100, 24), "web"), "enter")
	if hosts = pump(t, hosts, pressFor("K")); len(hosts.result.raw.(view.Table).Columns) != 5 || len(hosts.result.raw.(view.Table).Rows) != 2 {
		t.Errorf("a toggle came back with %v", hosts.result.raw)
	}
}

// A refresh that changes a row so that the filter hides it says so: the row is
// still in the list, and "left the list" is what the page says of one that is
// not.
func TestARowTheFilterStopsMatchingIsSaidToHaveStoppedMatching(t *testing.T) {
	var ran []string
	m := relayOn(t, "relay.deploys", &ran, func() view.View { return relayDeploys(16) }, 160, 24)
	m = keysOn(t, filterRows(t, m, "halted"), "enter")
	c, _ := m.reg.Capability("relay.deploys")
	changed := relayDeploys(16)
	id := m.result.raw.(view.Table).Rows[0][0]
	at := slices.IndexFunc(changed.Rows, func(row []string) bool { return row[0] == id })
	for col, cell := range changed.Rows[at] {
		changed.Rows[at][col] = strings.NewReplacer("halted", "done").Replace(cell)
	}
	after := sent(t, m, resultMsg{cap: c, view: changed, live: true})
	onScreen(t, after, "no longer matches the filter; this is the row now in its place")
	gone := relayDeploys(16)
	gone.Rows, gone.Values = slices.Delete(gone.Rows, at, at+1), slices.Delete(gone.Values, at, at+1)
	left := sent(t, m, resultMsg{cap: c, view: gone, live: true})
	onScreen(t, left, "left the list on refresh")
	// Said of the row now in its place, and not of the one another filter puts
	// there.
	if other := keysOn(t, left, "/", "backspace", "enter"); strings.Contains(plain(other.View().Content), "left the list") {
		t.Errorf("the notice outlived the filter it was said under:\n%s", plain(other.View().Content))
	}
}

// On a page of several tables the filter is the one the cursor is in, named on
// the line, and the others stay whole.
func TestAFilterIsTheCursorsTablesOnAPageOfSeveral(t *testing.T) {
	page := psOn(t, func() view.View { return usagePage() }, 100, 30)
	m := filterRows(t, page, "logs")
	onScreen(t, m, "Biggest entries › logs▏", "1 of 3 rows", "cache/a.bin", "logs/b.log")
	m = keysOn(t, m, "enter", "down")
	if cur, _ := m.cursorIn(m.result.view); cur.section != "files" || cur.row != 0 {
		t.Fatalf("the cursor walked to %s row %d, want the first of the next list", cur.section, cur.row)
	}
	m = send(t, filterRows(t, m, "b.log"), "enter")
	onScreen(t, m, `Biggest entries › 1 of 3 rows · "logs"`, `Largest files › 1 of 2 rows · "b.log"`)
	if screen := plain(m.View().Content); strings.Contains(screen, "a.bin") || strings.Contains(screen, "notes.txt") {
		t.Errorf("a row the filters hide is on screen:\n%s", screen)
	}
	if cur, _ := m.cursorIn(m.result.view); cur.section != "files" {
		t.Errorf("the cursor left its list for %s", cur.section)
	}
	if m = send(t, m, "esc"); m.mode != modeResult || len(m.result.lens.filters) != 0 {
		t.Errorf("esc left the filters %v (mode %v)", m.result.lens.filters, m.mode)
	}
	// With none of its rows shown the cursor is in the next list, which is not
	// the one the box is on.
	none := filterRows(t, page, "nowhere")
	if cur, ok := none.cursorIn(none.result.raw); !ok || cur.section != "files" {
		t.Fatalf("premise: the cursor is in %q", cur.section)
	}
	if down := send(t, none, "down"); down.row != none.row {
		t.Errorf("down in the box of one list walked another to row %d", down.row)
	}
	if bar := plain(none.footerFor(modeResult)); strings.Contains(bar, "row") {
		t.Errorf("the box's bar offers the rows of another list: %q", bar)
	}
}

// y copies what is in view: the rows the filter leaves, in the order they are
// shown, of the columns chosen, every value whole, and the flash says how much of
// the answer that is.
func TestCopyingAFilteredListCopiesTheRowsShown(t *testing.T) {
	stdin := fakeClipboard(t)
	copied := func(m Model) (string, map[string]any) {
		t.Helper()
		next, cmd := m.Update(pressFor("y"))
		flash := settleCopy(t, next.(Model), cmd).flash
		raw, err := os.ReadFile(stdin)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		return flash, got
	}
	m := send(t, filterRows(t, deploysOn(t, 64, 100, 24).sortResult(tableOrder{column: "ID"}), "bill prod"), "enter")
	flash, got := copied(m)
	if flash != "copied 8 of 64 rows as JSON" {
		t.Errorf("the flash says %q", flash)
	}
	rows, _ := got["rows"].([]any)
	if len(rows) != 8 || got["total"] != float64(64) {
		t.Errorf("copied %d rows of a total of %v, want 8 of 64", len(rows), got["total"])
	}
	if first := fmt.Sprint(rows[0]); !strings.Contains(first, relayID(57)) || !strings.Contains(first, "sha256:4f0c9e1d7a39") {
		t.Errorf("the first row copied is %s, want deploy %s whole", first, relayID(57))
	}

	var drained []string
	hosts := toggleColumns(t, hostsOn(t, &drained, 100, 24), hostColumns, "Region")
	if flash, got := copied(send(t, filterRows(t, hosts, "web"), "enter")); flash != "copied 2 of 3 rows, 3 of 4 columns as JSON" || got["total"] != float64(3) {
		t.Errorf("with a column off the flash says %q and the copy is of %v rows", flash, got["total"])
	}
	uncounted := psOn(t, func() view.View { return usagePage().Items[1].View }, 100, 30)
	if flash, got := copied(send(t, filterRows(t, uncounted, "logs"), "enter")); flash != "copied 1 of 3 rows as JSON" || got["total"] != float64(3) {
		t.Errorf("of a list that counted nothing the flash says %q and the copy is of %v rows", flash, got["total"])
	}
	var asked []string
	cut := relayOn(t, "relay.deploys", &asked, func() view.View { return cutDeploys() }, 100, 24)
	if flash, got := copied(send(t, filterRows(t, cut, "bill"), "enter")); flash != "copied 2 of the 15 rows returned as JSON" || got["total"] != float64(425) {
		t.Errorf("of a cut list the flash says %q and the copy is of %v rows", flash, got["total"])
	}
	goesOn := relayDeploys(15)
	goesOn.Total, goesOn.More = 0, true
	part := relayOn(t, "relay.deploys", &asked, func() view.View { return goesOn }, 100, 24)
	part = send(t, filterRows(t, part, "bill"), "enter")
	if screen := plain(part.View().Content); strings.Contains(screen, "more rows, not counted") {
		t.Errorf("the foot of the rows a filter found says there are more of them:\n%s", screen)
	}
	if _, got := copied(part); got["more"] != true {
		t.Errorf("a copy of a part of a list that goes on does not say so: %v", got)
	}
	page := send(t, filterRows(t, psOn(t, func() view.View { return usagePage() }, 100, 30), "logs"), "enter")
	if flash, _ := copied(page); flash != "copied 1 of 3 rows as JSON" {
		t.Errorf("on a page the flash says %q", flash)
	}
	page = send(t, filterRows(t, send(t, page, "down"), "b.log"), "enter")
	if flash, _ := copied(page); flash != "copied the rows shown of 2 tables as JSON" {
		t.Errorf("with two tables filtered the flash says %q", flash)
	}
	var ran []string
	masked := relayOn(t, "relay.deploys", &ran, func() view.View { return relayMasked(12, "Commit") }, 100, 24)
	if _, got := copied(send(t, filterRows(t, masked, "orbit"), "enter")); strings.Contains(fmt.Sprint(got), "hushed") {
		t.Errorf("a masked value went to the clipboard: %v", got)
	}
}

// cutDeploys is fifteen deploys of the 425 there are, as a list cut by its limit
// answers.
func cutDeploys() view.Table {
	t := relayDeploys(15)
	t.Total = 425
	return t
}

// A list cut by its own limit was not searched whole, and nothing on the screen
// may say it was: neither the line, nor the foot of the table, nor the sentence
// where nothing matches.
func TestAFilterOverACutListSaysOnlyTheRowsReturnedWereSearched(t *testing.T) {
	uncounted := relayDeploys(15)
	uncounted.Total = 0
	uncounted.Warnings = []view.Error{{Code: "relay.cut", Message: "stopped at the limit"}}
	goesOn := relayDeploys(15)
	goesOn.Total, goesOn.More = 0, true
	for name, list := range map[string]view.Table{"counted": cutDeploys(), "uncounted": uncounted, "one that says it goes on": goesOn} {
		var ran []string
		m := relayOn(t, "relay.deploys", &ran, func() view.View { return list }, 100, 30)
		m = filterRows(t, m, "bill")
		onScreen(t, m, "2 of the 15 rows returned", "the rest were not searched")
		m = send(t, m, "enter")
		onScreen(t, m, "2 of the 15 rows returned", "the rest were not searched")
		if screen := plain(m.View().Content); strings.Contains(screen, "2 of 425") || strings.Contains(screen, "2 of 15 rows") {
			t.Errorf("%s: the screen reads as if the list had been searched whole:\n%s", name, screen)
		}
		onScreen(t, filterRows(t, m, " nowhere"), "none of the 15 rows returned", "the rest were not searched")
	}
	// What M would ask for is twice what the call returned, whatever is shown.
	m, _ := moreModel(t)
	limit, ok := m.moreRows()
	filtered := send(t, filterRows(t, m, "1"), "enter")
	if got, still := filtered.moreRows(); !ok || !still || got != limit {
		t.Errorf("filtered, M asks for %d rows (offered %v), want %d as unfiltered", got, still, limit)
	}
}

// Nothing matching is said, with the key that clears it, and never in the words
// the page has for a list with nothing in it. No row action is offered, and
// pressed it runs nothing and says why.
func TestAFilterNothingMatchesSaysSoAndOffersNoRowAction(t *testing.T) {
	var ran []string
	list := relayDeploys(12)
	list.Empty = "nothing was ever deployed"
	m := relayOn(t, "relay.deploys", &ran, func() view.View { return list }, 100, 24)
	for _, m := range []Model{filterRows(t, m, "nowhere"), send(t, filterRows(t, m, "nowhere"), "enter")} {
		onScreen(t, m, `no row matches "nowhere"`, "esc clears the filter", "0 of 12 rows")
		if strings.Contains(plain(m.View().Content), "ever deployed") {
			t.Errorf("the page says the list is empty:\n%s", plain(m.View().Content))
		}
	}
	typing := filterRows(t, m, "nowhere")
	if bar := plain(typing.footerFor(modeResult)); strings.Contains(bar, "row") || !strings.Contains(bar, "esc clear") {
		t.Errorf("with no row to walk the box's bar reads %q", bar)
	}
	none := send(t, typing, "enter")
	for _, it := range none.footerItems(modeResult) {
		if it.onRow || slices.Contains(it.keys, "space") && it.label == "inspect" {
			t.Errorf("%s %s is offered with no row on screen", it.display, it.label)
		}
	}
	for _, key := range []string{"p", "x", "enter", "space", "down"} {
		after := send(t, none, key)
		if after.mode != modeResult || after.current.ID != "relay.deploys" || len(ran) != 0 || after.dialog != nil {
			t.Fatalf("%s with no row on screen went to %v and ran %v", key, after.mode, ran)
		}
		if (key == "p" || key == "x") && !strings.Contains(after.flash, "the filter") {
			t.Errorf("%s says %q, want that the filter shows no row", key, after.flash)
		}
	}
	// A list with nothing in it is not one a filter emptied, and has nothing to
	// filter.
	empty := relayOn(t, "relay.deploys", &ran, func() view.View { return view.Table{Columns: list.Columns, Empty: list.Empty} }, 100, 24)
	if after := send(t, empty, "/"); after.filter.open {
		t.Error("/ opened a box over a list with no rows")
	}
	onScreen(t, empty, "ever deployed")
}

// Changing the filter lets go of an answer waiting for its key, as moving the
// cursor does: what enter would approve is a call the list no longer shows.
func TestAFilterLetsGoOfAnArmedAnswer(t *testing.T) {
	m := send(t, deploysOn(t, 12, 100, 24), "/")
	m.armed = &armedAnswer{call: waitingCall{call: "note.rm 2"}}
	m = sent(t, m, tea.PasteMsg{Content: "orbit"})
	if m.armed != nil {
		t.Error("the answer is still armed over another set of rows")
	}
}

// A paste is text of the box, on one line and with nothing in it that a terminal
// acts on. With the box closed there is nothing to paste into.
func TestAPasteGoesIntoTheBoxOnOneLine(t *testing.T) {
	m := deploysOn(t, 64, 100, 24)
	esc := string(rune(0x1b))
	paste := tea.PasteMsg{Content: "bill\r\n" + esc + "[31m\tprod\x00\n"}
	if after := sent(t, m, paste); after.filter.open || len(shownDeploys(t, after)) != 64 {
		t.Errorf("a paste on the page opened %+v", after.filter)
	}
	m = sent(t, send(t, m, "/"), paste)
	if m.filter.text != "bill [31m prod" {
		t.Errorf("the paste went in as %q", m.filter.text)
	}
	m = sent(t, filterRows(t, send(t, m, "esc"), "bill "), tea.PasteMsg{Content: "prod"})
	if m.filter.text != "bill prod" || len(shownDeploys(t, m)) != 8 {
		t.Errorf("typed and pasted the box holds %q over %d rows", m.filter.text, len(shownDeploys(t, m)))
	}
	// A key can carry a control character for its text on a terminal that says so.
	after := sent(t, m, tea.KeyPressMsg{Code: 'a', Text: "a\x07"})
	if after.filter.text != "bill prod" {
		t.Errorf("a key put %q in the box", after.filter.text)
	}
}

// ctrl+k opens the command list from the box, which is as it was left once the
// list closes, and an entry of the list is the box's own key.
func TestTheCommandListOpensFromTheBox(t *testing.T) {
	m := filterRows(t, deploysOn(t, 64, 100, 24), "bill")
	m = openList(t, m)
	if m.commands.query != "" {
		t.Errorf("the list opened on %q", m.commands.query)
	}
	if back := send(t, m, "esc"); back.commands != nil || back.filter.text != "bill" || !back.filter.open {
		t.Errorf("the list closed on the box %+v", back.filter)
	}
	kept := send(t, typed(t, m, "keep"), "enter")
	if kept.commands != nil || kept.filter.open || len(shownDeploys(t, kept)) != 8 {
		t.Errorf("the entry that keeps the filter left the box %+v over %d rows", kept.filter, len(shownDeploys(t, kept)))
	}
}

// A page that is left takes the box with it, and leaves the filter on for the
// way back.
func TestTheBoxClosesWithThePageItIsOn(t *testing.T) {
	m := filterRows(t, deploysOn(t, 64, 100, 24), "bill")
	m = send(t, m, "enter")
	c, _ := m.reg.Capability("relay.show")
	m = filterRows(t, m, " prod")
	shown := sent(t, m, resultMsg{cap: c, view: view.KeyValue{Pairs: []view.Pair{{Key: "deploy", Value: "one"}}}})
	if shown.filter.open {
		t.Errorf("the box is open over a page with no table: %+v", shown.filter)
	}
}

// The line is on the pane however far down the list the cursor is, and no row
// moves under the eye when the box opens or closes, nor when it is emptied.
func TestTheFilterLineStaysOnThePaneAndMovesNoRow(t *testing.T) {
	for _, keys := range [][]string{nil, {"pgdown", "pgdown", "down", "down", "down", "down"}, {"end"}, {"space", "pgdown", "down", "down", "down"}} {
		for _, w := range []int{100, 160} {
			if w < splitFrom && len(keys) > 0 && keys[0] == "space" {
				continue // the record is over the list, which has no row on screen to move
			}
			m := keysOn(t, deploysOn(t, 80, w, 24), keys...)
			before := lineOfRow(t, m, m.row)
			for _, step := range [][]string{{"/"}, {"/", "d", "e", "p"}, {"/", "d", "e", "p", "enter"}, {"/", "esc"}, {"/", "d", "backspace", "enter"}} {
				after := keysOn(t, m, step...)
				if got := lineOfRow(t, after, after.row); got != before {
					t.Errorf("%d cells, after %v: %v moved the cursor's row from line %d to %d", w, keys, step, before, got)
				}
				said, on := listSide(after)[2], len(step) == 1 || slices.Contains(step, "p")
				if on != strings.Contains(said, "80 of 80 rows") {
					t.Errorf("%d cells, after %v and %v the line under the meta line says %q", w, keys, step, said)
				}
			}
		}
	}
}

// Paged with the line over the pane, no row is skipped, as under the headings
// alone.
func TestPagingUnderTheFilterLineSkipsNoRow(t *testing.T) {
	const n = 120
	for _, size := range [][2]int{{100, 20}, {60, 13}, {60, 9}} {
		m := send(t, filterRows(t, tallTable(t, size[0], size[1], n), "task"), "enter")
		seen := map[int]bool{}
		for range n {
			for r := range tasksShown(m) {
				seen[r] = true
			}
			if m.viewport.AtBottom() {
				break
			}
			m = send(t, m, "pgdown")
			if !tasksShown(m)[m.row+1] {
				t.Fatalf("%v: the cursor's row, task %d, is not on the pane:\n%s", size, m.row+1, strings.Join(paneLines(m), "\n"))
			}
		}
		for r := 1; r <= n; r++ {
			if !seen[r] {
				t.Errorf("%v: row %d was never on the pane", size, r)
				break
			}
		}
	}
}

// The orders are of every row the answer has, so a filter that leaves one row, or
// none, still has them to pick from for the rows it hides.
func TestAListIsSortedUnderAFilterThatLeavesOneRow(t *testing.T) {
	m := send(t, filterRows(t, deploysOn(t, 30, 100, 24), "9c41e705"), "enter")
	if len(shownDeploys(t, m)) != 1 || !m.sortable() {
		t.Fatalf("%d rows are shown, sortable %v", len(shownDeploys(t, m)), m.sortable())
	}
	m = send(t, m.sortResult(tableOrder{column: "Service"}), "esc")
	if names := shownDeploys(t, m); len(names) != 30 || !slices.IsSorted(names) {
		t.Errorf("with the filter cleared the list reads %v", names)
	}
}

// With no row shown there is no heading to keep over the pane, and the filter's
// line is there all the same: what else the page holds is paged with none of its
// lines left under it.
func TestPagingAPageWithNoRowShownSkipsNoLine(t *testing.T) {
	page := usagePage()
	page.Items = page.Items[:2]
	const lines = 70
	var body []string
	for i := range lines {
		body = append(body, fmt.Sprintf("advice %02d.", i))
	}
	page.Items = append(page.Items, view.Section{ID: "advice", Title: "Advice", View: view.Text{Body: strings.Join(body, "\n")}})
	m := send(t, filterRows(t, psOn(t, func() view.View { return page }, 100, 16), "nowhere"), "enter")
	if len(m.heads) != 0 || len(m.held) == 0 {
		t.Fatalf("premise: %d headings and %d lines held", len(m.heads), len(m.held))
	}
	for _, key := range []string{"pgdown", "ctrl+d"} {
		seen, on := strings.Join(paneLines(m), "\n"), m
		for range lines {
			on = send(t, on, key)
			seen += "\n" + strings.Join(paneLines(on), "\n")
		}
		for _, line := range body {
			if !strings.Contains(seen, line) {
				t.Errorf("%s never showed %q", key, line)
				break
			}
		}
	}
}

// On a window too short for everything, the line of the box and the row a key
// acts on are what the pane keeps, and at one line the box has it while it is
// typed in and the row has it after.
func TestTheFilterLineOnAShortWindow(t *testing.T) {
	made := deploysOn(t, 64, 80, 24)
	for h := 4; h <= 14; h++ {
		for _, w := range []int{24, 44, 80, 160} {
			m := send(t, sizedModel(t, made, w, h), "end")
			typing := filterRows(t, m, "bill")
			if kept := send(t, typing, "enter"); h-2-max(lipgloss.Height(typing.footerFor(modeResult)), lipgloss.Height(kept.footerFor(modeResult))) < 1 {
				continue // the bar and the borders are all there is room for
			}
			lines := screenLines(typing)
			if len(lines) != h || slices.ContainsFunc(lines, func(l string) bool { return lipgloss.Width(l) > w }) {
				t.Fatalf("%dx%d: the screen is %d lines, or one is too wide:\n%s", w, h, len(lines), strings.Join(lines, "\n"))
			}
			if !strings.Contains(strings.Join(lines, "\n"), "bill▏") {
				t.Errorf("%dx%d: what is typed is not on screen:\n%s", w, h, strings.Join(lines, "\n"))
			}
			row := func(m Model) bool {
				return slices.ContainsFunc(screenLines(m), func(l string) bool { return strings.Contains(l, "▸") })
			}
			if m.viewport.Height() > 1 && !row(typing) {
				t.Errorf("%dx%d: the cursor's row is not on screen while the filter is typed:\n%s", w, h, strings.Join(lines, "\n"))
			}
			if kept := send(t, typing, "enter"); !row(kept) {
				t.Errorf("%dx%d: the cursor's row is not on screen once the filter is kept:\n%s", w, h, plain(kept.View().Content))
			} else if kept.viewport.Height() > 1 && !strings.Contains(plain(kept.View().Content), "8 of 64") {
				t.Errorf("%dx%d: nothing says a filter is on:\n%s", w, h, plain(kept.View().Content))
			}
		}
	}
}

// The count is never what a narrow line gives up, nor the end of a text longer
// than the line, which is what is being typed.
func TestTheFilterLineKeepsItsCountAndTheEndOfItsText(t *testing.T) {
	long := "billing-gateway registry.example.invalid/relay/billing-gateway prod-eu"
	for _, w := range []int{40, 60, 80, 100} {
		m := filterRows(t, deploysOn(t, 64, w, 24), long)
		line := screenLines(m)[lineWith(t, m, 0, "▏")]
		if !strings.Contains(line, "eu▏") || !strings.Contains(line, "8 of 64") {
			t.Errorf("at %d cells the box reads %q", w, line)
		}
		kept := send(t, m, "enter")
		if line := screenLines(kept)[lineWith(t, kept, 0, "8 of 64")]; !strings.Contains(line, `"`) {
			t.Errorf("at %d cells the filter reads %q", w, line)
		}
		var ran []string
		cut := send(t, filterRows(t, relayOn(t, "relay.deploys", &ran, func() view.View { return cutDeploys() }, w, 24), "bill"), "enter")
		onScreen(t, cut, "2 of the 15 rows returned")
	}
}

// The record beside a filtered list is of the highlighted row, / gives the keys
// back to the list from it, and over the list its border says the rows are
// filtered.
func TestTheRecordOfAFilteredList(t *testing.T) {
	split := keysOn(t, deploysOn(t, 64, 160, 30), "space", "tab")
	recordOnScreen(t, split, inspectSplit, true)
	split = filterRows(t, split, "media")
	recordOnScreen(t, split, inspectSplit, false)
	if pane := paneOf(t, split); !strings.Contains(pane, "media-transcoder") {
		t.Errorf("the record beside the box is not of the row under the cursor:\n%s", pane)
	}
	none := typed(t, split, " nowhere")
	if none.inspecting() {
		t.Error("a record is on screen with no row to be of")
	}
	if back := send(t, none, "ctrl+u"); !back.inspecting() {
		t.Error("the record did not come back with the rows")
	}
	kept := send(t, split, "enter")
	if closed := send(t, kept, "esc"); closed.inspecting() || len(shownDeploys(t, closed)) != 8 {
		t.Errorf("esc beside a record left it open or cleared the filter (%d rows)", len(shownDeploys(t, closed)))
	}
	stepped := keysOn(t, kept, "tab", "right")
	if id := kept.result.raw.(view.Table).Rows[1][0]; !strings.Contains(flowed(paneOf(t, stepped)), id) {
		t.Errorf("the next record is not the next row shown, %s:\n%s", id, paneOf(t, stepped))
	}

	sheet := send(t, send(t, filterRows(t, deploysOn(t, 64, 80, 24), "media"), "enter"), "space")
	recordOnScreen(t, sheet, inspectSheet, true)
	if top := screenLines(sheet)[0]; !strings.Contains(top, "1/8, filtered from 64") {
		t.Errorf("the record's border says %q", top)
	}
	if over := send(t, sheet, "/"); over.inspecting() || !over.filter.open {
		t.Errorf("/ over the list left the record there (%v) or opened no box", over.inspecting())
	}
}

// A click while the filter is typed keeps it and lands on the row under the
// pointer, and two of them on one line are one gesture.
func TestAClickWhileTheFilterIsTyped(t *testing.T) {
	m := filterRows(t, deploysOn(t, 64, 160, 24), "bill")
	y := lineOfRow(t, m, 4)
	once := clickAt(t, m, 20, y)
	if once.filter.open || once.row != 4 || len(shownDeploys(t, once)) != 8 || lineOfRow(t, once, 4) != y {
		t.Fatalf("a click left the box %+v and the cursor on row %d of %d", once.filter, once.row, len(shownDeploys(t, once)))
	}
	if twice := clickAt(t, once, 20, y); twice.row != 4 || !twice.inspecting() {
		t.Errorf("the second click is on row %d, record %v", twice.row, twice.inspecting())
	}
	// The line itself is no row's.
	if on := clickAt(t, m, 20, lineWith(t, m, 0, "bill▏")); on.row != m.row {
		t.Errorf("a click on the line went to row %d", on.row)
	}
}
