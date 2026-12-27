package tui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A row of a list is read whole beside the list where the terminal has the room
// for both, and over it where it has not. Beside it the list keeps the keys, so
// the record follows the arrows; over it the record has them, being all there
// is to see.
func TestSpaceOpensTheRowWholeBesideTheListOrOverIt(t *testing.T) {
	const image = "registry.example.invalid/relay/"
	for _, tc := range []struct {
		w, h  int
		shape inspectShape
		focus bool
	}{{160, 40, inspectSplit, false}, {120, 30, inspectSplit, false}, {119, 30, inspectSheet, true}, {80, 24, inspectSheet, true}} {
		t.Run(fmt.Sprintf("%dx%d", tc.w, tc.h), func(t *testing.T) {
			m := keysOn(t, deploysOn(t, 12, tc.w, tc.h), "down", "down")
			if strings.Contains(plain(m.View().Content), image) {
				t.Fatal("premise: the list shows the image, so the record has nothing to add")
			}
			opened := quietly(t, m, pressFor("space"))
			recordOnScreen(t, opened, tc.shape, tc.focus)
			pane := paneOf(t, opened)
			if first, _, _ := strings.Cut(pane, "\n"); !strings.Contains(first, "notifications-dispatcher") {
				t.Errorf("the record does not say which row it is in its border:\n%s", pane)
			}
			for _, want := range []string{relayID(2), "failed · health check timed out after 90s", image} {
				if !strings.Contains(flowed(pane), want) {
					t.Errorf("the record does not hold %q whole:\n%s", want, pane)
				}
			}
			closed := quietly(t, opened, pressFor("space"))
			recordOnScreen(t, closed, inspectClosed, false)
			if closed.row != m.row || plain(closed.View().Content) != plain(m.View().Content) {
				t.Errorf("space twice does not come back to the list as it was:\n%s", plain(closed.View().Content))
			}
		})
	}
}

// The pane takes two fifths of the width, never less than a record needs to be
// read in nor more than one uses, and the list has the rest.
func TestTheRecordsShareOfTheWidth(t *testing.T) {
	for _, tc := range []struct{ w, list, pane int }{{120, 72, 48}, {140, 84, 56}, {160, 96, 64}, {200, 120, 80}, {240, 160, 80}} {
		m := keysOn(t, deploysOn(t, 12, tc.w, 30), "space")
		if _, list, pane := m.inspectLayout(); list != tc.list || pane != tc.pane {
			t.Errorf("at %d the list has %d cells and the record %d, want %d and %d", tc.w, list, pane, tc.list, tc.pane)
		}
		if got := m.viewport.Width(); got != tc.list-4 {
			t.Errorf("at %d the list is drawn in %d cells, want the %d inside its panel", tc.w, got, tc.list-4)
		}
	}
}

// Enter opens the row: the plugin's own page of it where the list declares one,
// and the record where it does not, which is every list until a plugin writes a
// page for its rows.
func TestEnterOpensTheRecordWhereTheListDeclaresNoEnter(t *testing.T) {
	var ran []string
	list := func() view.View { return relayDeploys(12) }
	for _, tc := range []struct {
		w     int
		shape inspectShape
	}{{160, inspectSplit}, {80, inspectSheet}} {
		m := relayOn(t, "relay.events", &ran, list, tc.w, 30)
		opened := quietly(t, m, pressFor("enter"))
		recordOnScreen(t, opened, tc.shape, true)
		if again := quietly(t, opened, pressFor("enter")); plain(again.View().Content) != plain(opened.View().Content) {
			t.Errorf("enter in the record of a list that declares none did something:\n%s", plain(again.View().Content))
		}
	}
	// Beside the list, it hands the record the keys.
	recordOnScreen(t, quietly(t, keysOn(t, relayOn(t, "relay.events", &ran, list, 160, 30), "space"), pressFor("enter")), inspectSplit, true)

	// The declared one runs, wherever the keys are.
	for _, keys := range [][]string{nil, {"space"}, {"space", "tab"}} {
		m := keysOn(t, relayOn(t, "relay.deploys", &ran, list, 160, 30), append([]string{"down"}, keys...)...)
		pressRun(t, m, keyEnter)
		if want := []string{"show " + relayID(1)}; !slices.Equal(ran, want) {
			t.Errorf("enter after %v ran %v, want %v", keys, ran, want)
		}
	}
}

// Tab and shift+tab hand the keys from one side of the split to the other, and
// a sheet, with one side, ignores them; esc closes from anywhere, and only then
// leaves the page.
func TestTheKeysThatMoveBetweenTheListAndTheRecord(t *testing.T) {
	split := keysOn(t, deploysOn(t, 12, 160, 40), "space")
	for _, key := range []string{"tab", "shift+tab"} {
		in := quietly(t, split, pressFor(key))
		recordOnScreen(t, in, inspectSplit, true)
		recordOnScreen(t, quietly(t, in, pressFor(key)), inspectSplit, false)
	}
	sheet := keysOn(t, deploysOn(t, 12, 80, 24), "space")
	recordOnScreen(t, quietly(t, sheet, pressFor("tab")), inspectSheet, true)
	for name, m := range map[string]Model{"the list": split, "the record": keysOn(t, split, "tab"), "the sheet": sheet} {
		for _, key := range []string{"esc", "space"} {
			closed := quietly(t, m, pressFor(key))
			if recordOnScreen(t, closed, inspectClosed, false); closed.inspect.open {
				t.Errorf("%s with the keys in %s left the inspector open for the next list", key, name)
			}
		}
	}
	// Closed, tab is no key of the list.
	closed := deploysOn(t, 12, 160, 40)
	if got := send(t, closed, "tab"); fingerprint(got) != fingerprint(closed) {
		t.Error("tab does something on a list with no record beside it")
	}
}

// Which side has the keys is the border that is lit, and drawn heavy where there
// is no colour to light it, as the dashboard's selected tile is.
func TestTheSideWithTheKeysIsTheOneFramed(t *testing.T) {
	m := keysOn(t, deploysOn(t, 12, 160, 40), "space")
	m.noColor = true
	border := func(m Model) (list, pane string) {
		top := []rune(screenLines(m)[0])
		_, listW, _ := m.inspectLayout()
		return string(top[0]), string(top[listW])
	}
	if list, pane := border(m); list != "┏" || pane != "╭" {
		t.Errorf("with the keys in the list the borders open %s and %s", list, pane)
	}
	if list, pane := border(keysOn(t, m, "tab")); list != "╭" || pane != "┏" {
		t.Errorf("with the keys in the record the borders open %s and %s", list, pane)
	}
	closed := keysOn(t, m, "space")
	if top := screenLines(closed)[0]; !strings.HasPrefix(top, "╭") {
		t.Errorf("a list on its own is framed as if it were one of two: %s", top)
	}
}

// From the record, left and right are the rows on either side, so that rows are
// compared field by field without going back to the list; the field stays the
// one being compared, and the ends of the list stop.
func TestLeftAndRightStepRowsFromTheRecord(t *testing.T) {
	for _, w := range []int{160, 80} {
		m := keysOn(t, deploysOn(t, 4, w, 30), "space")
		if w == 160 {
			m = keysOn(t, m, "tab")
		}
		m = keysOn(t, m, "down", "down", "down")
		field := fieldUnder(t, m)
		for _, step := range []struct {
			key string
			row int
		}{{"left", 0}, {"right", 1}, {"l", 2}, {"right", 3}, {"right", 3}, {"h", 2}} {
			m = quietly(t, m, pressFor(step.key))
			if m.row != step.row || !m.inspect.focus {
				t.Fatalf("at %d, %s stands on row %d (keys in the record %v), want %d", w, step.key, m.row, m.inspect.focus, step.row)
			}
			if got := fieldUnder(t, m); got != field {
				t.Errorf("at %d, %s moved the field cursor from %s to %s", w, step.key, field, got)
			}
			if pane := paneOf(t, m); !strings.Contains(pane, relayID(step.row)) {
				t.Errorf("at %d, the record after %s is not row %d's:\n%s", w, step.key, step.row, pane)
			}
		}
	}
	// With the keys in the list they are no keys, as on a list on its own.
	list := keysOn(t, deploysOn(t, 4, 160, 30), "space")
	if got := send(t, list, "right"); got.row != 0 {
		t.Errorf("right with the keys in the list moved the cursor to row %d", got.row)
	}
}

// The field cursor opens on the first field the list hid or cut, which is what
// the record was opened for, and starts there again each time the record is
// given the keys. Up and down walk the fields, home and end their ends.
func TestTheFieldCursorStartsOnTheFirstFieldTheListLeftOut(t *testing.T) {
	m := keysOn(t, deploysOn(t, 12, 80, 40), "down", "down", "space")
	plan, tbl, ok := cli.PlanFor(m.result.raw, "", m.resultOptions())
	if !ok {
		t.Fatal("no plan for the list")
	}
	// The fields, less the title and the id that head the record and the
	// approver nobody filled in, and the marked ones among them.
	var fields, marked []string
	for i := 2; i < len(tbl.Columns)-1; i++ {
		name := strings.ToLower(tbl.Columns[i].Name)
		fields = append(fields, name)
		if plan.Fate(tbl, 2, i) != cli.FateWhole {
			marked = append(marked, name)
		}
	}
	if len(marked) == 0 || marked[0] == fields[len(fields)-1] {
		t.Fatalf("premise: the list leaves out %v", marked)
	}
	under := func(m Model) string { return strings.ToLower(fieldUnder(t, m)) }
	if got := under(m); got != marked[0] {
		t.Errorf("the field cursor starts on %q, want the first the list left out, %q:\n%s", got, marked[0], paneOf(t, m))
	}
	at := slices.Index(fields, marked[0])
	m = keysOn(t, m, "down")
	if got := under(m); got != fields[at+1] {
		t.Errorf("down is on %q, want %q", got, fields[at+1])
	}
	m = keysOn(t, m, "end")
	if got := under(m); got != fields[len(fields)-1] {
		t.Errorf("end is on %q, want the last field, %q", got, fields[len(fields)-1])
	}
	m = keysOn(t, m, "home")
	if got := under(m); got != fields[0] {
		t.Errorf("home is on %q, want the first field, %q", got, fields[0])
	}
	if m.row != 2 {
		t.Errorf("walking the fields moved the row to %d", m.row)
	}
	if got := under(keysOn(t, m, "space", "space")); got != marked[0] {
		t.Errorf("opened again the field cursor is on %q, want %q", got, marked[0])
	}
}

// Every line of a record taller than its pane is reached, by the arrows alone
// and by the page keys, and the field under the cursor is whole on screen where
// the pane can hold it.
func TestEveryLineOfALongRecordIsReached(t *testing.T) {
	for _, way := range []string{"down", "pgdown", "f", "ctrl+d"} {
		t.Run(way, func(t *testing.T) {
			m := keysOn(t, deploysOn(t, 12, 60, 16), "down", "down", "space")
			words := func(line string) string { return strings.Trim(line, " │┃▸+…") }
			seen := map[string]bool{}
			for range 60 {
				for line := range strings.SplitSeq(paneOf(t, m), "\n") {
					seen[words(line)] = true
				}
				before := fingerprint(m)
				if m = quietly(t, m, pressFor(way)); fingerprint(m) == before {
					break // the end of the record
				}
			}
			for _, want := range []string{"halted       at 50%, previous release serving", "empty: approver"} {
				found := false
				for line := range seen {
					found = found || strings.Contains(strings.ToLower(line), want)
				}
				if !found {
					t.Errorf("%q never showed %q; at the end the record reads:\n%s", way, want, paneOf(t, m))
				}
			}
			for i, line := range m.record().lines {
				if line = words(plain(line)); !seen[line] {
					t.Errorf("%q went past line %d without showing it: %q", way, i, line)
				}
			}
		})
	}
	m := keysOn(t, deploysOn(t, 12, 60, 16), "down", "down", "space")
	for range 14 {
		if fieldUnder(t, m) == "" {
			t.Fatalf("the field under the cursor is not on screen:\n%s", paneOf(t, m))
		}
		m = keysOn(t, m, "down")
	}
	for range 14 {
		m = keysOn(t, m, "up")
	}
	if pane := paneOf(t, m); !strings.Contains(pane, relayID(2)) {
		t.Errorf("up from the last field never came back to the record's heading:\n%s", pane)
	}
}

// A page turned in the record leaves the field cursor on the first field on
// screen, so what is copied next is something being looked at.
func TestAPageOfTheRecordTakesTheFieldCursorWithIt(t *testing.T) {
	m := keysOn(t, deploysOn(t, 12, 60, 16), "down", "down", "space", "home")
	was := fieldUnder(t, m)
	m = keysOn(t, m, "pgdown")
	under := fieldUnder(t, m)
	if under == "" || under == was {
		t.Errorf("a page down left the field cursor on %q, which was %q:\n%s", under, was, paneOf(t, m))
	}
	if m.row != 2 {
		t.Errorf("a page of the record moved the row to %d", m.row)
	}
}

// A record taller than its pane says so twice: how far down it is in the border,
// and on its last line the fields that are still below.
func TestARecordTallerThanItsPaneNamesWhatIsBelow(t *testing.T) {
	m := keysOn(t, deploysOn(t, 12, 80, 20), "down", "down", "space")
	top, last := screenLines(m)[0], screenLines(m)[m.viewport.Height()]
	if !strings.Contains(top, "3/12 · 0%") {
		t.Errorf("the border does not say which row it is and how far down: %s", top)
	}
	if !strings.Contains(last, "↓") || !strings.Contains(last, "below") || !strings.Contains(strings.ToLower(last), "rollout") {
		t.Errorf("the last line does not name the fields below: %s", last)
	}
	end := keysOn(t, m, "end")
	if pane := paneOf(t, end); strings.Contains(pane, "below") || !strings.Contains(screenLines(end)[0], "100%") {
		t.Errorf("at its end the record still says there is more:\n%s", pane)
	}
	tall := keysOn(t, deploysOn(t, 12, 80, 60), "space")
	if pane := paneOf(t, tall); strings.Contains(pane, "below") || strings.Contains(screenLines(tall)[0], "%") {
		t.Errorf("a record that fits says there is more:\n%s", pane)
	}
}

// The keys at the top of the record are the ones the footer offers on the row,
// from one list (offeredActions), a list aimed at another server included: there
// the two writes would act on this machine, and neither offers them.
func TestTheRecordOffersTheActionsTheFooterOffers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		aim    map[string]any
		want   []string
		wanted string
	}{
		{"this machine's", nil, []string{"enter", "p", "x"}, "enter show · p promote ✎ · x roll back ⚠"},
		{"a server's", map[string]any{"server": "lab"}, []string{"enter"}, "enter show"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			closed := deploysOn(t, 12, 160, 40)
			closed.lastValues = tc.aim
			var offered []string
			for _, it := range closed.resultFooterItems() {
				if it.target != "" {
					offered = append(offered, it.keys...)
				}
			}
			if !slices.Equal(offered, tc.want) {
				t.Fatalf("premise: the footer offers %v, want %v", offered, tc.want)
			}
			for _, w := range []int{160, 80} {
				m := closed
				if w != 160 {
					m = sent(t, m, tea.WindowSizeMsg{Width: w, Height: 40})
				}
				m = keysOn(t, m, "space")
				line := strings.Trim(strings.Split(paneOf(t, m), "\n")[1], " │┃")
				if line != tc.wanted {
					t.Errorf("at %d the record offers %q, want %q", w, line, tc.wanted)
				}
				var inPane []string
				for _, it := range m.resultFooterItems() {
					if it.target != "" {
						inPane = append(inPane, it.keys...)
						if !it.inPane {
							t.Errorf("at %d the bar draws %s %s, which the record above it teaches", w, it.display, it.label)
						}
					}
				}
				if !slices.Equal(inPane, tc.want) {
					t.Errorf("at %d the keys the footer teaches are %v, want %v", w, inPane, tc.want)
				}
				if bar := barOf(m); strings.Contains(bar, "promote") || strings.Contains(bar, "roll back") {
					t.Errorf("at %d the bar repeats the record's actions:\n%s", w, bar)
				}
			}
		})
	}
	var ran []string
	leaf := keysOn(t, relayOn(t, "relay.events", &ran, func() view.View { return relayDeploys(3) }, 160, 40), "space")
	if line := strings.Trim(strings.Split(paneOf(t, leaf), "\n")[1], " │┃"); !strings.Contains(line, relayServices[0].name) {
		t.Errorf("a list with no action holds a line for them: %q", line)
	}
}

// The actions are wrapped and never cut mid-word, and past the lines they are
// allowed the line ends in an ellipsis: `?` lists every key.
func TestTheRecordsActionsWrapAndSayWhenSomeAreLeftOut(t *testing.T) {
	m := keysOn(t, deploysOn(t, 12, 120, 40), "space")
	rows := m.actionLines(18, 3)
	if len(rows) != 3 || plain(rows[0]) != "enter show" || plain(rows[1]) != "p promote ✎" || plain(rows[2]) != "x roll back ⚠" {
		t.Errorf("in 18 cells the actions are %q", rows)
	}
	rows = m.actionLines(18, 2)
	if len(rows) > 2 || !strings.HasSuffix(plain(rows[len(rows)-1]), "…") {
		t.Errorf("with two lines for three the actions are %q, want them to end in an ellipsis", rows)
	}
	if help := plain(send(t, m, "?").View().Content); !strings.Contains(help, "roll back") {
		t.Errorf("? over the record does not list an action the record teaches:\n%s", help)
	}
}

// The row the record shows is one a person can see, wherever the list under it
// is scrolled to, so an action pressed on it acts in one press. Over the list,
// the row's line in the list is behind the sheet.
func TestAnActionFromTheRecordActsInOnePress(t *testing.T) {
	var ran []string
	notes := func() view.View { return withNotes(relayDeploys(3), 60) }
	for _, w := range []int{80, 160} {
		m := relayOn(t, "relay.deploys", &ran, notes, w, 24)
		for range 20 {
			m = keysOn(t, m, "pgdown")
		}
		if m.rowShown() {
			t.Fatalf("premise: at %d the cursor's row is still on screen", w)
		}
		m.inspect.open, m.inspect.focus = true, w < splitFrom
		m = pressRun(t, m, pressFor("p"))
		if want := []string{"promote " + relayID(2)}; !slices.Equal(ran, want) {
			t.Errorf("at %d, p on the record ran %v and said %q, want %v", w, ran, m.flash, want)
		}
		ran = nil
	}
	// And a destructive one still asks first.
	m := keysOn(t, relayOn(t, "relay.deploys", &ran, notes, 80, 24), "space")
	m = pressRun(t, m, pressFor("x"))
	if m.mode != modeRunning || !m.previewing || !slices.Equal(ran, []string{"rollback dry " + relayID(0)}) {
		t.Errorf("x on the record ran %v (mode %v, previewing %v), want its dry run alone", ran, m.mode, m.previewing)
	}
}

// A refresh is the same record read again: the keys, the field under the cursor
// and the lines scrolled past stay, and so they do through a live view's tick,
// which no key asked for.
func TestARefreshKeepsThePlaceInTheRecord(t *testing.T) {
	m := keysOn(t, deploysOn(t, 12, 80, 20), "down", "down", "space", "down", "down", "down", "down", "down", "down", "down")
	top, under := m.inspect.top, fieldUnder(t, m)
	if top == 0 {
		t.Fatal("premise: the record is not scrolled")
	}
	shifted := relayDeploys(13)
	shifted.Rows[0][0] = "dep_01JG4T8M2X9K7PNEWQC"
	shifted.Rows = slices.Insert(shifted.Rows, 0, shifted.Rows[12])[:13]
	shifted.Values = slices.Insert(shifted.Values, 0, shifted.Values[12])[:13]
	for name, msg := range map[string]resultMsg{
		"a refresh":                        {cap: m.current, view: relayDeploys(12)},
		"a live tick":                      {cap: m.current, view: relayDeploys(12), live: true},
		"a refresh with a deploy above it": {cap: m.current, view: shifted},
	} {
		after := quietly(t, m, msg)
		if !after.inspect.focus || after.inspect.top != top || fieldUnder(t, after) != under {
			t.Errorf("%s left the keys in the record %v, line %d and field %q; want true, %d and %q",
				name, after.inspect.focus, after.inspect.top, fieldUnder(t, after), top, under)
		}
		if !strings.Contains(after.recordTitle(), "notifications-dispatcher") {
			t.Errorf("%s moved the record to %s", name, after.recordTitle())
		}
	}
	// With the keys in the list a tick does not take them either.
	list := keysOn(t, deploysOn(t, 12, 160, 20), "space")
	if after := quietly(t, list, resultMsg{cap: list.current, view: relayDeploys(12), live: true}); after.inspect.focus {
		t.Error("a live tick gave the record the keys")
	}
}

// Beside the list, a step to another row shows that row from its top: what was
// scrolled to was a place in the last one.
func TestAnotherRowIsShownFromItsTop(t *testing.T) {
	m := keysOn(t, deploysOn(t, 12, 160, 20), "space")
	m = quietly(t, m, tea.MouseWheelMsg{X: 150, Y: 5, Button: tea.MouseWheelDown})
	if m.inspect.top == 0 {
		t.Fatal("premise: the wheel did not scroll the record")
	}
	if got := keysOn(t, m, "down"); got.inspect.top != 0 || !strings.Contains(paneOf(t, got), relayID(1)) {
		t.Errorf("the next row is shown from line %d:\n%s", got.inspect.top, paneOf(t, got))
	}
}

// Another capability's answer is another list: the inspector stays open for it,
// as a person who reads rows beside their list reads the next list so, and the
// list has the keys. An answer with no row leaves nothing to hold them.
func TestAnotherListIsOpenedWithTheKeys(t *testing.T) {
	split := keysOn(t, deploysOn(t, 12, 160, 40), "space", "tab", "down", "down")
	next := answer(t, split, "relay.events", relayDeploys(5))
	recordOnScreen(t, next, inspectSplit, false)
	if next.inspect.top != 0 || next.inspect.field != (fieldRef{}) {
		t.Errorf("the next list's record opens at line %d on field %+v", next.inspect.top, next.inspect.field)
	}
	sheet := keysOn(t, deploysOn(t, 12, 80, 24), "space")
	recordOnScreen(t, answer(t, sheet, "relay.events", relayDeploys(5)), inspectClosed, false)

	emptied := answer(t, split, "relay.deploys", relayDeploys(0))
	recordOnScreen(t, emptied, inspectClosed, false)
	recordOnScreen(t, answer(t, emptied, "relay.deploys", relayDeploys(4)), inspectSplit, false)
}

// A row a refresh no longer lists is said over the record that took its place,
// in the warning colour, and not a second time in the bar under it; until the
// cursor moves, and through a tick, which finds the row the cursor is on now.
func TestTheRecordSaysTheRowUnderItLeft(t *testing.T) {
	without := func(t view.Table, i int) view.Table {
		t.Rows = slices.Delete(slices.Clone(t.Rows), i, i+1)
		t.Values = slices.Delete(slices.Clone(t.Values), i, i+1)
		t.Total = len(t.Rows)
		return t
	}
	for _, w := range []int{160, 80} {
		m := keysOn(t, deploysOn(t, 6, w, 30), "down", "down", "space")
		left := without(relayDeploys(6), 2)
		m = answer(t, m, "relay.deploys", left)
		pane := flowed(paneOf(t, m))
		// Named by both its ends where the notice has no room for all of it.
		id := relayID(2)
		if want := id[len(id)-6:] + " " + leftSaid; !strings.Contains(pane, "⚠ dep_") || !strings.Contains(pane, want) {
			t.Fatalf("at %d the record does not say the row left:\n%s", w, paneOf(t, m))
		}
		if !strings.Contains(pane, relayID(3)) {
			t.Errorf("at %d the record is not of the row now in its place:\n%s", w, pane)
		}
		if got, warn := fgBefore(t, m.View().Content, "⚠ dep"), colourOf(t, theme.WarnText); got != warn {
			t.Errorf("at %d the notice is drawn in %s, want the warning colour %s", w, got, warn)
		}
		if bar := barOf(m); strings.Contains(bar, "left the list") {
			t.Errorf("at %d the bar says it again:\n%s", w, bar)
		}
		m = answer(t, m, "relay.deploys", left)
		if !strings.Contains(paneOf(t, m), "⚠") {
			t.Errorf("at %d the next refresh took the notice away", w)
		}
		// Closed, the notice is still about the row the cursor is on.
		if bar := barOf(keysOn(t, m, "esc")); !strings.Contains(bar, leftSaid) {
			t.Errorf("at %d closing the record lost the notice:\n%s", w, bar)
		}
		step := "down"
		if w == 80 {
			step = "right"
		}
		if m = keysOn(t, m, step); strings.Contains(plain(m.View().Content), "left the list") {
			t.Errorf("at %d the notice outlived the cursor's move", w)
		}
	}
}

// Opening the record, moving in it, stepping rows, turning it, resizing it and
// closing it run nothing: a row's actions can reveal what the row only names,
// and a run for each row passed would be a call a keystroke, on whatever server
// the list was aimed at.
func TestReadingARecordRunsNothing(t *testing.T) {
	for _, w := range []int{160, 80} {
		var ran []string
		m := relayOn(t, "relay.deploys", &ran, func() view.View { return relayDeploys(12) }, w, 20)
		for _, key := range []string{"space", "tab", "down", "right", "end", "pgup", "pgdown", "f", "b", "ctrl+u", "ctrl+d",
			"home", "left", "up", "j", "k", "h", "l", "tab", "down", "up", "W", "W", "esc", "space", "space"} {
			m = quietly(t, m, pressFor(key))
		}
		m = keysOn(t, m, "space")
		for _, msg := range []tea.Msg{
			tea.WindowSizeMsg{Width: 200, Height: 50}, tea.WindowSizeMsg{Width: 70, Height: 18}, tea.WindowSizeMsg{Width: w, Height: 20},
			tea.MouseWheelMsg{X: w - 4, Y: 5, Button: tea.MouseWheelDown}, tea.MouseWheelMsg{X: 2, Y: 5, Button: tea.MouseWheelDown},
			resultMsg{cap: m.current, view: relayDeploys(11)},
		} {
			m = quietly(t, m, msg)
		}
		if len(ran) > 0 {
			t.Errorf("at %d reading the record ran %v", w, ran)
		}
	}
}

// A masked column is the mask in the record as in the list, its value nowhere on
// screen: not in a field nor as its typed value, in the border where a masked
// name would head it, in the bar, nor in the notice of the row that left.
func TestTheRecordMasksWhatTheListMasks(t *testing.T) {
	columns := []string{"ID", "Service", "Commit", "Size", "Rollout"}
	for _, w := range []int{160, 80} {
		var ran []string
		m := relayOn(t, "relay.deploys", &ran, func() view.View { return relayMasked(6, columns...) }, w, 60)
		// Any piece of one, since a value can be cut or wrapped.
		hold := func(m Model, when string) {
			if screen := plain(m.View().Content); strings.Contains(screen, "hush") || strings.Contains(screen, "typed-") {
				t.Errorf("at %d, %s shows a masked value:\n%s", w, when, screen)
			}
		}
		m = keysOn(t, m, "space")
		hold(m, "the record")
		pane := paneOf(t, m)
		if first, _, _ := strings.Cut(pane, "\n"); !strings.Contains(first, view.Mask) {
			t.Errorf("at %d a masked name does not head the record as its mask: %s", w, first)
		}
		for _, c := range []string{"commit", "size", "rollout"} {
			if want := c + " " + view.Mask + " · masked"; !strings.Contains(flowed(pane), want) {
				t.Errorf("at %d the record does not say %q:\n%s", w, want, pane)
			}
		}
		left := relayMasked(6, columns...)
		left.Rows, left.Values = left.Rows[1:], left.Values[1:]
		m = answer(t, m, "relay.deploys", left)
		if !strings.Contains(plain(m.View().Content), "left the list") {
			t.Fatalf("at %d the row that left is not said", w)
		}
		hold(m, "the notice of a masked row")
		hold(keysOn(t, m, "esc"), "the bar's notice of a masked row")
		hold(keysOn(t, m, "ctrl+k"), "the command list over the record")
	}
}

// A record's bar leads with what the keys do on the side that has them, and all
// five of its hints fit a pane as narrow as 44 columns.
func TestTheInspectorsBarsKeepTheirFiveHints(t *testing.T) {
	split := keysOn(t, deploysOn(t, 12, 120, 30), "space")
	for _, tc := range []struct {
		name string
		m    Model
		want []string
	}{
		{"split, the list has the keys", split, []string{"↑↓ row", "tab fields", "space close", "ctrl+k commands", "? help"}},
		{"split, the record has them", keysOn(t, split, "tab"), []string{"←→ row", "c copy", "esc close", "ctrl+k commands", "? help"}},
		{"sheet", keysOn(t, deploysOn(t, 12, 80, 24), "space"), []string{"←→ row", "c copy", "esc close", "ctrl+k commands", "? help"}},
	} {
		for _, w := range []int{80, 60, 44} {
			if got := hintsOn(barAt(tc.m, modeResult, w)); !slices.Equal(got, tc.want) {
				t.Errorf("%s: at %d the bar is %v, want %v", tc.name, w, got, tc.want)
			}
		}
	}
	// And on the list itself, the way in: on the bar of one whose rows have no
	// verbs of their own to come first.
	for name, m := range map[string]Model{
		"a list with an enter": deploysOn(t, 12, 80, 24),
		"a leaf":               psOn(t, func() view.View { return procs(12) }, 80, 24),
	} {
		if keys := plainFooter(m); !strings.Contains(keys, "space inspect") {
			t.Errorf("%s does not offer the inspector:\n%s", name, keys)
		}
		if bar := barOf(m); name == "a leaf" && !strings.Contains(bar, "space inspect") {
			t.Errorf("the bar of %s does not lead with the inspector:\n%s", name, bar)
		}
		alias := false
		for _, it := range m.footerItems(modeResult) {
			alias = alias || it.label == "inspect" && slices.Contains(it.keys, "enter")
		}
		if want := name == "a leaf"; alias != want {
			t.Errorf("on %s enter opens the inspector according to its keys: %v, want %v", name, alias, want)
		}
	}
}

// Under a list the columns left out are said, and how to see them: the row whole
// while no record is open, and the picker once one is, since the record already
// shows them. Where there is no row to open it is the picker, as it was.
func TestTheHiddenNoteSaysHowToReadWhatIsHidden(t *testing.T) {
	m := deploysOn(t, 12, 160, 30)
	note := func(m Model) string { return plain(m.viewport.GetContent()) }
	if got := note(m); !strings.Contains(got, "space shows the row whole") || strings.Contains(got, "C picks columns") {
		t.Errorf("with no record open the note under the list is not the inspector's:\n%s", got)
	}
	if got := note(keysOn(t, m, "space")); !strings.Contains(got, "C picks columns") || strings.Contains(got, "space shows") {
		t.Errorf("beside the record the note under the list is not the picker's:\n%s", got)
	}
	if got := note(keysOn(t, m, "space", "space")); !strings.Contains(got, "space shows the row whole") {
		t.Errorf("closed again, the note is:\n%s", got)
	}
	m.mode = modeConfirm
	if got := m.resultOptions().HiddenHint; got != "C picks columns" {
		t.Errorf("a table no row of which can be opened says %q", got)
	}
}

// Space is the inspector where a row is walked and a pager's key where none is:
// the bar and the overlay teach it once on either.
func TestSpacePagesOnlyWhereThereIsNoRow(t *testing.T) {
	text := longModel(t, 100, 24, 200)
	if got := send(t, text, "space"); got.viewport.YOffset() == 0 {
		t.Error("space no longer pages a text")
	}
	for name, m := range map[string]Model{"a text": text, "a list": longList(t, 100, 20, 80)} {
		var labels []string
		for _, it := range m.footerItems(modeResult) {
			if slices.Contains(it.keys, "space") {
				labels = append(labels, it.label)
			}
		}
		want := []string{"page"}
		if name == "a list" {
			want = []string{"inspect"}
		}
		if !slices.Equal(labels, want) {
			t.Errorf("on %s space is taught as %v, want %v", name, labels, want)
		}
	}
}

// A list whose every column was asked for is drawn as records where they do not
// fit, and beside a record it has two fifths less: the row is inspected over the
// one as over the other.
func TestTheRecordOfAListDrawnAsRecords(t *testing.T) {
	facts := func() view.View {
		t := view.Table{Columns: []view.Column{{Name: "Name", Role: view.RoleTitle}}}
		for i := range 12 {
			t.Columns = append(t.Columns, view.Column{Name: fmt.Sprintf("Fact%02d", i), Kind: view.KindNumber})
		}
		for r := range 5 {
			row := []string{fmt.Sprintf("host-%d", r)}
			for i := range 12 {
				row = append(row, fmt.Sprintf("%d", 1000000+100*r+i))
			}
			t.Rows = append(t.Rows, row)
		}
		t.Total = 5
		return t
	}
	var ran []string
	m := asRecords(t, relayOn(t, "relay.events", &ran, facts, 160, 40), "")
	layoutOf := func(m Model) cli.Layout {
		plan, _, ok := cli.PlanFor(m.result.raw, "", m.resultOptions())
		if !ok {
			t.Fatal("no plan for the list")
		}
		return plan.Layout
	}
	if layoutOf(m) != cli.LayoutGrid {
		t.Fatal("premise: the list is not a grid on its own")
	}
	m = quietly(t, m, pressFor("space"))
	if layoutOf(m) != cli.LayoutRecords {
		t.Fatal("premise: beside the record the list is not drawn as records")
	}
	recordOnScreen(t, m, inspectSplit, false)
	m = keysOn(t, m, "down", "down")
	if pane := paneOf(t, m); !strings.Contains(pane, "host-2") || !strings.Contains(pane, "1000211") {
		t.Errorf("the record is not the third row's:\n%s", pane)
	}
	m = keysOn(t, m, "tab", "down")
	if m.row != 2 || fieldUnder(t, m) == "" {
		t.Errorf("the fields are not walked (row %d):\n%s", m.row, paneOf(t, m))
	}
	narrow := keysOn(t, asRecords(t, relayOn(t, "relay.events", &ran, facts, 60, 30), ""), "down", "space")
	recordOnScreen(t, narrow, inspectSheet, true)
	if pane := paneOf(t, narrow); !strings.Contains(pane, "host-1") {
		t.Errorf("the sheet is not the second row's:\n%s", pane)
	}
}

// C from the record picks the columns of the list the row came from, and the
// record's marks say what the list does now.
func TestTheColumnsAreChosenFromTheRecordToo(t *testing.T) {
	for _, w := range []int{160, 80} {
		m := keysOn(t, deploysOn(t, 12, w, 60), "space")
		if w == 160 {
			m = keysOn(t, m, "tab")
		}
		if marked := markBefore(t, m, "started"); marked != " " {
			t.Fatalf("premise: at %d the list leaves out when a deploy started (%q)", w, marked)
		}
		picking := pump(t, m, pressFor("C"))
		if picking.mode != modePick || picking.pick.kind != pickColumns {
			t.Fatalf("at %d C on the record opened mode %v", w, picking.mode)
		}
		var names []string
		for _, c := range relayDeploys(1).Columns {
			names = append(names, c.Name)
		}
		m = toggleColumns(t, m, names, "Started")
		if shape, _, _ := m.inspectLayout(); shape == inspectClosed || !m.inspect.focus {
			t.Fatalf("at %d choosing columns closed the record or took its keys", w)
		}
		if marked := markBefore(t, m, "started"); marked != "+" {
			t.Errorf("at %d with Started turned off its mark is %q, want +:\n%s", w, marked, paneOf(t, m))
		}
	}
}

// markBefore is the mark the record draws before the field label.
func markBefore(t *testing.T, m Model, label string) string {
	t.Helper()
	for line := range strings.SplitSeq(paneOf(t, m), "\n") {
		before, _, found := strings.Cut(strings.ToLower(line), " "+label+" ")
		if !found {
			continue
		}
		if before = strings.TrimRight(before, " "); before != "" {
			if last := []rune(before)[len([]rune(before))-1]; last == '+' || last == '…' {
				return string(last)
			}
		}
		return " "
	}
	t.Fatalf("no field %q in the record:\n%s", label, paneOf(t, m))
	return ""
}

// A terminal that gets narrower or wider keeps what the person was in: a list
// with the keys hides its record and shows it again, a record with the keys
// becomes the sheet and comes back beside its list.
func TestAResizeAcrossTheSplit(t *testing.T) {
	at := func(m Model, w int) Model { return quietly(t, m, tea.WindowSizeMsg{Width: w, Height: 30}) }
	list := keysOn(t, deploysOn(t, 12, 160, 30), "space", "down")
	narrow := at(list, 100)
	recordOnScreen(t, narrow, inspectClosed, false)
	if got := narrow.viewport.Width(); got != 96 {
		t.Errorf("the list with its record hidden is drawn in %d cells, want 96", got)
	}
	recordOnScreen(t, at(narrow, 160), inspectSplit, false)
	recordOnScreen(t, keysOn(t, narrow, "space"), inspectSheet, true)

	record := keysOn(t, list, "tab", "down", "down")
	under := fieldUnder(t, record)
	sheet := at(record, 100)
	recordOnScreen(t, sheet, inspectSheet, true)
	if got := fieldUnder(t, sheet); got != under {
		t.Errorf("the sheet has the field cursor on %q, want %q as beside the list", got, under)
	}
	back := at(sheet, 160)
	recordOnScreen(t, back, inspectSplit, true)
	if got := fieldUnder(t, back); got != under {
		t.Errorf("beside the list again the field cursor is on %q, want %q", got, under)
	}
	if got := back.viewport.Width(); got != 92 {
		t.Errorf("the list beside the record is drawn in %d cells, want 92", got)
	}
}

// A resize under a picker or a form reaches the list when it comes back: the
// answer is drawn at the width there is now.
func TestAResizeUnderAPickerReachesTheResult(t *testing.T) {
	m := pump(t, keysOn(t, deploysOn(t, 12, 160, 30), "space"), pressFor("C"))
	m = sent(t, m, tea.WindowSizeMsg{Width: 124, Height: 30})
	m = pump(t, m, pressFor("esc"))
	recordOnScreen(t, m, inspectSplit, false)
	for i, line := range screenLines(m) {
		if got := lipgloss.Width(line); got > 124 {
			t.Fatalf("line %d is %d cells wide on 124:\n%s", i, got, line)
		}
	}
	if want := deploysAt(t, 124, 30); plain(m.viewport.GetContent()) != plain(want.viewport.GetContent()) {
		t.Errorf("the list is not drawn at the width it has now:\n%s", plain(m.viewport.GetContent()))
	}
}

// deploysAt is relay.deploys at w by h with its record open.
func deploysAt(t *testing.T, w, h int) Model {
	t.Helper()
	return keysOn(t, deploysOn(t, 12, w, h), "space")
}

// On a page of several lists the record says which one its row is of, beside
// the row's name, and left and right cross from one list to the next as the
// cursor does.
func TestTheRecordNamesTheListItsRowIsOf(t *testing.T) {
	for _, w := range []int{140, 80} {
		m := keysOn(t, psOn(t, func() view.View { return usagePage() }, w, 30), "space")
		if w == 140 {
			m = keysOn(t, m, "tab")
		}
		if top := strings.Split(paneOf(t, m), "\n")[0]; !strings.Contains(top, "cache/") || !strings.Contains(top, "Biggest entries") {
			t.Errorf("at %d the record's border names neither its row nor its list: %s", w, top)
		}
		m = keysOn(t, m, "right", "right", "right")
		if top := strings.Split(paneOf(t, m), "\n")[0]; !strings.Contains(top, "cache/a.bin") || !strings.Contains(top, "Largest files") {
			t.Errorf("at %d the next list's first row is headed: %s", w, top)
		}
	}
	one := keysOn(t, deploysOn(t, 3, 160, 30), "space")
	if top := strings.Split(paneOf(t, one), "\n")[0]; strings.Contains(top, "Deployments") {
		t.Errorf("the record of an answer that is one list names it: %s", top)
	}
}

// Over the record the wheel scrolls the record, and over the list it does what
// it does on a list alone: rolled over what is being read, it walked the list
// and put another row under the reader's eyes.
func TestTheWheelScrollsWhatIsUnderIt(t *testing.T) {
	m := keysOn(t, deploysOn(t, 60, 160, 20), "space")
	_, listW, _ := m.inspectLayout()
	wheel := func(m Model, x int, b tea.MouseButton) Model {
		return quietly(t, m, tea.MouseWheelMsg{X: x, Y: 6, Button: b})
	}
	over := wheel(m, listW, tea.MouseWheelDown)
	if over.row != 0 || over.viewport.YOffset() != 0 || over.inspect.top != wheelStep {
		t.Errorf("over the record the wheel left row %d, the list at %d and the record at %d; want 0, 0 and %d",
			over.row, over.viewport.YOffset(), over.inspect.top, wheelStep)
	}
	if up := wheel(over, 159, tea.MouseWheelUp); up.inspect.top != 0 {
		t.Errorf("the wheel up left the record at line %d", up.inspect.top)
	}
	list := wheel(m, listW-1, tea.MouseWheelDown)
	if list.row != wheelStep || list.inspect.top != 0 {
		t.Errorf("over the list the wheel left row %d and the record at %d, want %d and 0", list.row, list.inspect.top, wheelStep)
	}
	// With the keys in the record, the field cursor stays among what is shown.
	in := keysOn(t, m, "tab", "home")
	for range 12 {
		in = wheel(in, 150, tea.MouseWheelDown)
		if fieldUnder(t, in) == "" {
			t.Fatalf("the wheel left the field cursor off the record:\n%s", paneOf(t, in))
		}
	}
	if in.inspect.top == 0 || in.row != 0 {
		t.Errorf("the wheel over a record with the keys left it at line %d and the cursor on row %d", in.inspect.top, in.row)
	}
	sheet := keysOn(t, deploysOn(t, 60, 80, 20), "space")
	if got := wheel(sheet, 2, tea.MouseWheelDown); got.row != 0 || got.inspect.top != wheelStep {
		t.Errorf("over a sheet the wheel left row %d and the record at %d, want 0 and %d", got.row, got.inspect.top, wheelStep)
	}
}

// No size overflows its terminal, by a row or a cell, in any state, and each
// bar still says how to close what is open.
func TestTheInspectorFitsAnyTerminal(t *testing.T) {
	left := relayDeploys(12)
	left.Rows, left.Values = left.Rows[1:], left.Values[1:]
	for _, size := range [][2]int{{40, 12}, {120, 10}, {44, 14}, {80, 24}, {119, 9}, {120, 7}, {160, 40}, {200, 50}, {30, 6}} {
		w, h := size[0], size[1]
		made := deploysOn(t, 12, w, h)
		for name, keys := range map[string][]string{
			"opened": {"space"}, "in the fields": {"space", "tab"}, "at the end": {"space", "tab", "end"}, "next row": {"space", "tab", "right"},
		} {
			for _, gone := range []bool{false, true} {
				m := keysOn(t, made, keys...)
				if gone {
					m = answer(t, m, "relay.deploys", left)
				}
				m.noColor = true
				lines := screenLines(m)
				if len(lines) != h {
					t.Errorf("%dx%d %s (a row left: %v) is %d lines tall", w, h, name, gone, len(lines))
				}
				for i, line := range lines {
					if got := lipgloss.Width(line); got > w {
						t.Errorf("%dx%d %s (a row left: %v): line %d is %d cells: %q", w, h, name, gone, i, got, line)
					}
				}
				if bar := barOf(m); !strings.Contains(bar, "esc close") && !strings.Contains(bar, "space close") {
					t.Errorf("%dx%d %s (a row left: %v): the bar does not say how to close:\n%s", w, h, name, gone, bar)
				}
			}
		}
	}
}

// The command list opens over the record as over the list and holds the keys of
// what has them, each doing from there what it does pressed.
func TestTheCommandListHoldsTheRecordsKeys(t *testing.T) {
	split := keysOn(t, deploysOn(t, 12, 160, 40), "down", "space")
	labels := func(m Model) []string {
		var out []string
		for _, key := range []string{"ctrl+k", ":"} {
			open := send(t, m, key)
			if open.commands == nil {
				t.Fatalf("%s does not open the command list", key)
			}
			out = nil
			for _, c := range open.commands.entries {
				if c.kind == commandKey {
					out = append(out, c.display+" "+c.label)
				}
			}
		}
		return out
	}
	for _, tc := range []struct {
		name       string
		m          Model
		has, hasnt []string
	}{
		{"a list on its own", deploysOn(t, 12, 160, 40), []string{"space inspect", "enter show", "x roll back"}, []string{"tab fields", "← previous row"}},
		{"the list beside a record", split, []string{"tab fields", "space close", "enter show", "p promote"}, []string{"space inspect", "← previous row"}},
		{"the record", keysOn(t, split, "tab"), []string{"← previous row", "→ next row", "tab list", "esc close", "x roll back"}, []string{"space inspect", "tab fields"}},
		{"a sheet", keysOn(t, deploysOn(t, 12, 80, 24), "space"), []string{"← previous row", "→ next row", "esc close"}, []string{"tab list"}},
	} {
		got := labels(tc.m)
		for _, want := range tc.has {
			if !slices.Contains(got, want) {
				t.Errorf("over %s the command list has no %q: %v", tc.name, want, got)
			}
		}
		for _, not := range tc.hasnt {
			if slices.Contains(got, not) {
				t.Errorf("over %s the command list has %q", tc.name, not)
			}
		}
	}
	run := func(m Model, words string) Model {
		m = send(t, m, "ctrl+k")
		for _, r := range words {
			m = send(t, m, string(r))
		}
		return send(t, m, "enter")
	}
	if got := run(keysOn(t, split, "tab"), "next row"); got.row != 2 || !got.inspect.focus || got.flashBad != "" {
		t.Errorf("next row from the list stands on row %d with the keys in the record %v (%s)", got.row, got.inspect.focus, got.flashBad)
	}
	recordOnScreen(t, run(deploysOn(t, 12, 160, 40), "inspect"), inspectSplit, false)
	recordOnScreen(t, run(split, "fields"), inspectSplit, true)
}

// An answer previewed before a destructive run is read and not walked, and it
// has the whole width whatever was open over the list it was asked from.
func TestAConfirmationHasNoRecordBesideIt(t *testing.T) {
	m := keysOn(t, deploysOn(t, 12, 160, 40), "space", "tab")
	asked := send(t, m, "x")
	shown, _ := asked.Update(previewMsg{cap: asked.current, view: procs(3), seq: asked.runSeq})
	conf := shown.(Model)
	if conf.mode != modeConfirm {
		t.Fatalf("the preview left the screen %v, want the confirmation", conf.mode)
	}
	if shape, _, _ := conf.inspectLayout(); shape != inspectClosed || conf.viewport.Width() != 156 {
		t.Errorf("the confirmation is drawn with the record %v in %d cells, want none and 156", shape, conf.viewport.Width())
	}
	// Cancelled, the list comes back with its record beside it and the keys where
	// they were; answered with a page of rows, that page is walked first.
	recordOnScreen(t, answer(t, send(t, conf, "esc"), "relay.deploys", relayDeploys(12)), inspectSplit, true)
	next, _ := conf.Update(resultMsg{cap: conf.current, view: warned(procs(3))})
	recordOnScreen(t, next.(Model), inspectSplit, false)
}

// The way back from a page a row's key opened is the record it was opened from,
// with the keys and the field where they were: over the list, going back would
// otherwise close what was being read.
func TestThePageOfARowComesBackToItsRecord(t *testing.T) {
	for _, w := range []int{160, 80} {
		m := keysOn(t, deploysOn(t, 12, w, 30), "down", "space")
		if w == 160 {
			m = keysOn(t, m, "tab")
		}
		m = keysOn(t, m, "down", "down")
		under := fieldUnder(t, m)
		page := answer(t, keysOn(t, m, "enter"), "relay.show", view.KeyValue{Pairs: []view.Pair{{Key: "deploy", Value: "one"}}})
		if page.inspecting() {
			t.Fatalf("at %d the row's page is drawn with a record", w)
		}
		// Nor does a page refused, asked for again, open with the keys in one.
		show, _ := m.reg.Capability("relay.show")
		refused, _ := m.formError(show, nil, view.Errorf("relay.refused", "no such deploy"))
		if again := answer(t, refused.(Model), "relay.show", procs(3)); again.mode != modeResult || again.inspect.focus {
			t.Errorf("at %d a page nobody has stood in has the keys in a record", w)
		}
		back := answer(t, keysOn(t, page, "esc"), "relay.deploys", relayDeploys(12))
		if !back.recordKeyed() || back.row != 1 || fieldUnder(t, back) != under {
			t.Errorf("at %d the way back has the keys in the record %v, on row %d and field %q; want true, 1 and %q:\n%s",
				w, back.recordKeyed(), back.row, fieldUnder(t, back), under, plain(back.View().Content))
		}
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
