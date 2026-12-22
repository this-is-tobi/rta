package tui

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A page whose one list is a log opened at the end of the page, which is under the log
// by whatever the page says after it.

// logPage is a page of a log of n rows between lines of text.
func logPage(before, n, after int) view.Sections {
	log := rowsOf(n)
	log.Tail = true
	return view.Sections{Items: []view.Section{
		{ID: "lead", Title: "Lead", View: factsOf(before)},
		{ID: "log", Title: "Log", View: log},
		{ID: "notes", Title: "Notes", View: proseOf("notes", after)},
	}}
}

func onNewest(t *testing.T, m Model, when string) {
	t.Helper()
	rowOnPane(t, m, when)
	if last := m.lastWalkedRow(m.result.raw); m.row != last {
		t.Fatalf("%s the cursor is on row %d of the log, not on its newest, %d", when, m.row, last)
	}
}

func TestALogOnAPageOpensOnItsNewestRow(t *testing.T) {
	for _, before := range []int{1, 60} {
		for _, rows := range []int{1, 8, 90} {
			for _, after := range []int{1, 15, 20, 60} {
				page := logPage(before, rows, after)
				m := openedAt(t, homeRegistry(t, func() view.View { return page }, &ran{}), "demo.home", page, 80, 24)
				onNewest(t, m, "opened,")
				// To the end where the row and all that is under it fit the pane, and
				// with the rows that led to it over it where they do not.
				if rows == 90 && !m.viewport.AtBottom() && !m.shows(rowSpanAt(t, m, m.row-8)) {
					t.Errorf("%d facts, %d rows and %d lines: opened at line %d, the rows before the newest are not on the pane",
						before, rows, after, m.viewport.YOffset())
				}
			}
		}
	}
}

// rowSpanAt is the lines the walked row at i is drawn on.
func rowSpanAt(t *testing.T, m Model, i int) lineSpan {
	t.Helper()
	m.row = i
	span, ok := m.rowSpan(m.resultOptions())
	if !ok {
		t.Fatalf("row %d is not drawn", i)
	}
	return span
}

func TestATickOfALiveLogGoesToItsNewestRowOnlyFromTheNewest(t *testing.T) {
	log := func(n int) view.View {
		l := rowsOf(n)
		l.Tail = true
		return l
	}
	pages := map[string]func(n int) view.View{
		"a log":           log,
		"a log on a page": func(n int) view.View { return logPage(3, n, 60) },
	}
	for name, of := range pages {
		m := openedAt(t, homeRegistry(t, func() view.View { return of(40) }, &ran{}), "demo.home", of(40), 80, 24)
		read := func(m Model, live bool) Model {
			return sent(t, m, resultMsg{cap: m.current, view: of(42), live: live})
		}
		onNewest(t, read(m, true), name+", a tick from the newest row,")

		older := send(t, send(t, send(t, m, "up"), "up"), "up")
		if got := read(older, true); got.row != older.row {
			t.Errorf("%s: a tick took the cursor from row %d to row %d", name, older.row, got.row)
		}
		onNewest(t, read(older, false), name+", asked again from an older row,")
	}

	m := openedAt(t, homeRegistry(t, func() view.View { return logPage(3, 40, 60) }, &ran{}), "demo.home", logPage(3, 40, 60), 80, 24)
	for m.rowShown() {
		m = send(t, m, "pgdown")
	}
	at := m.viewport.YOffset()
	if got := sent(t, m, resultMsg{cap: m.current, view: logPage(3, 40, 60), live: true}); got.viewport.YOffset() != at {
		t.Errorf("a tick moved the pane from line %d, under the log, to %d", at, got.viewport.YOffset())
	}

	empty := openedAt(t, homeRegistry(t, func() view.View { return log(0) }, &ran{}), "demo.home", log(0), 80, 24)
	onNewest(t, sent(t, empty, resultMsg{cap: empty.current, view: log(5), live: true}), "with its first rows,")
}
