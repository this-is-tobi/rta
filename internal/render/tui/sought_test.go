package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Where the page of a tile opens for somebody the attention line brought to it.

// appsOf is a list of n deploys that are ok, "app-1" to "app-n", but for the ones
// that says names.
func appsOf(n int, says map[int]string) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "Name", Role: view.RoleTitle}, {Name: "Status", Kind: view.KindStatus}}, Total: n}
	for i := range n {
		status := "ok"
		if s := says[i+1]; s != "" {
			status = s
		}
		t.Rows = append(t.Rows, []string{fmt.Sprintf("app-%d", i+1), status})
	}
	return t
}

// fleet is a page of a relay: what sums it up, taller than a pane, its builds and its
// deploys.
func fleet(builds, deploys view.Table) view.Sections {
	return view.Sections{Items: []view.Section{
		{ID: "about", Title: "About", View: factsOf(30)},
		{ID: "builds", Title: "Builds", View: builds},
		{ID: "deploys", Title: "Deploys", View: deploys},
	}}
}

// relayBoard is a dashboard of a quiet tile and one of the relay, which answered said.
func relayBoard(t *testing.T, said view.View) Model {
	t.Helper()
	m := board(t, 100, 30, nil,
		boardTile{id: "net.overview", title: "Network", v: pairsOf("status", "ok", "route", "via 192.0.2.1 on en0")},
		boardTile{id: "relay.overview", installed: true, v: said})
	// The file states no dashboard, and has not changed since this one was arranged.
	m.selected, m.dashOnDisk = 1, dashStamp("", config.Dashboard{})
	return m
}

// opens is the page of the selected tile, opened by enter and answered with v.
func opens(t *testing.T, m Model, v view.View) Model {
	t.Helper()
	m = press(t, m, "enter")
	if m.mode != modeRunning {
		t.Fatalf("enter on tile %d started no run: mode %v, %q", m.selected, m.mode, m.flash)
	}
	return sent(t, m, resultMsg{cap: m.current, view: v, seq: m.runSeq})
}

// opensAtItsTop fails t unless m is a page read from its top, its cursor on its first row.
func opensAtItsTop(t *testing.T, m Model, when string) {
	t.Helper()
	atItsTop(t, m, when)
	if want := firstRow(m.result.stopsIn(m.result.view)); m.row != want {
		t.Errorf("%s the cursor is on place %d, want the first row, %d", when, m.row, want)
	}
}

func TestTheProblemKeyOpensAPageOnTheRowItNamed(t *testing.T) {
	// The tile's own list, and one before it that says as bad a thing of a row of the
	// same name.
	said := fleet(appsOf(3, nil), appsOf(20, map[int]string{17: "failed", 19: "failed"}))
	m := press(t, relayBoard(t, said), "!")
	if got := stripSays(t, m); !strings.Contains(got, "2 failed") {
		t.Fatalf("the line says %q", got)
	}
	page := fleet(appsOf(20, map[int]string{2: "failed", 17: "failed"}), appsOf(40, map[int]string{5: "failed", 17: "failed", 19: "failed"}))
	got := opens(t, m, page)
	standsOn(t, got, "deploys", 0, "app-17")
	rowOnPane(t, got, "opened from the line,")

	// Two of a name, as the deploys of one service are: the one where it was.
	twice := fleet(appsOf(3, nil), appsOf(40, map[int]string{4: "failed", 17: "failed"}))
	twice.Items[2].View.(view.Table).Rows[3][0] = "app-17"
	if got = opens(t, m, twice); got.row != 3+16 {
		t.Errorf("of two rows of that name the cursor is on place %d, want the one where it was", got.row)
	}

	// The page of a tile is often its list beside others, under a key of its own.
	whole := press(t, relayBoard(t, appsOf(20, map[int]string{17: "failed"})), "!")
	got = opens(t, whole, page)
	standsOn(t, got, "builds", 0, "app-17")
	rowOnPane(t, got, "opened from the line of a list,")
	got = opens(t, whole, appsOf(60, map[int]string{4: "pending", 17: "failed"}))
	standsOn(t, got, "", 0, "app-17")
}

// A row is found by the number the line's words keep of it, through whatever of an
// answer is before it: the lines of a page, a warning, a page inside the page.
func TestTheRowOfWhatALineSaysIsTheOneItIsAbout(t *testing.T) {
	one := func(name string, at int) view.Table {
		says := appsOf(5, map[int]string{at: "failed"})
		for i := range says.Rows {
			says.Rows[i][0] = fmt.Sprintf("%s-%d", name, i+1)
		}
		return says
	}
	warned := one("api", 2)
	warned.Warnings = []view.Error{{Code: "x.old", Message: "read an hour ago", Advisory: true}}
	about := pairsOf("status", "ok", "host", "relay", "region", "north")
	about.Warnings = []view.Error{{Code: "x.partial", Message: "one region was not read"}, {Code: "x.partial", Message: "nor another"}}
	m := relayBoard(t, view.Sections{Items: []view.Section{
		{ID: "about", Title: "About", View: about},
		{ID: "gone", Title: "Gone"},
		{ID: "apis", Title: "APIs", View: warned},
		{ID: "text", Title: "Text", View: view.Text{Body: "read me"}},
		{ID: "more", Title: "More", View: view.Sections{Items: []view.Section{{ID: "webs", Title: "Webs", View: one("web", 4)}}}},
		{ID: "jobs", Title: "Jobs", View: one("job", 1)},
		{ID: "crons", Title: "Crons", View: one("cron", 5)},
	}})
	_, phrases := m.tilePhrases(2)
	want := []string{"apis api-2", "more web-4", "jobs job-1", "crons cron-5"}
	if len(phrases) != len(want) {
		t.Fatalf("the tile says %v", phrases)
	}
	for nth := range want {
		h := m.rowSaid(2, nth)
		if got := h.section + " " + h.cell; !h.held || got != want[nth] {
			t.Errorf("%q is held as the row %q, want %q", phrases[nth].cut(40), got, want[nth])
		}
	}
	if h := m.rowSaid(1, 0); h.held {
		t.Errorf("a tile that says nothing holds %v", h)
	}
}

func TestARowThatIsGoneOrFineGivesWayToTheFirstThatIsNot(t *testing.T) {
	m := press(t, relayBoard(t, fleet(appsOf(3, nil), appsOf(20, map[int]string{17: "failed"}))), "!")
	got := opens(t, m, fleet(appsOf(9, nil), appsOf(40, map[int]string{9: "pending", 30: "failed"})))
	standsOn(t, got, "deploys", 0, "app-9")
	rowOnPane(t, got, "with the row fine now,")
	got = opens(t, m, fleet(appsOf(9, map[int]string{6: "pending"}), appsOf(10, map[int]string{9: "pending"})))
	standsOn(t, got, "builds", 0, "app-6")
	rowOnPane(t, got, "with the row gone,")

	opensAtItsTop(t, opens(t, m, fleet(appsOf(3, nil), appsOf(20, nil))), "with nothing wrong any more,")
	opensAtItsTop(t, opens(t, m, view.Sections{Items: []view.Section{{ID: "about", Title: "About", View: factsOf(60)}}}), "with no row at all,")
}

// Reached by the arrows a tile is opened to be read, and a page is read from its top.
func TestAPageOpensAtItsTopForSomebodyTheLineDidNotBring(t *testing.T) {
	page := fleet(appsOf(3, nil), appsOf(20, map[int]string{17: "failed"}))
	m := relayBoard(t, page)
	for m.selected != 2 {
		m = press(t, m, "right")
	}
	opensAtItsTop(t, opens(t, m, page), "from the arrows,")

	// Brought there, and gone from it and back since.
	m = press(t, m, "!")
	standsOn(t, opens(t, m, page), "deploys", 0, "app-17")
	m = press(t, press(t, m, "left"), "right")
	if m.selected != 2 {
		t.Fatalf("the selection is on tile %d", m.selected)
	}
	opensAtItsTop(t, opens(t, m, page), "with the selection moved since,")

	// Another tile in that place: the dashboard was arranged again under the selection.
	m = press(t, m, "!")
	m.tiles = []tile{m.tiles[0], m.tiles[2], m.tiles[1]}
	opensAtItsTop(t, opens(t, m, page), "with another tile in its place,")

	// What the line says of a line of a page is of no row, and the page leads with it.
	facts := press(t, relayBoard(t, pairsOf("status", "warn — memory pressure", "mem", "warn — 29.8/32.0 GiB")), "!")
	if got := stripSays(t, facts); !strings.Contains(got, "memory pressure") {
		t.Fatalf("the line says %q", got)
	}
	opensAtItsTop(t, opens(t, facts, page), "for a line of a page,")
}

// Each way the line leads to a tile leads to the row of what was pointed at.
func TestEveryWayAlongTheLineLeadsToItsRow(t *testing.T) {
	page := fleet(appsOf(20, map[int]string{12: "failed"}), appsOf(20, map[int]string{17: "pending"}))
	m := relayBoard(t, page)
	standsOn(t, opens(t, sent(t, m, at(t, m, "app-17")), page), "deploys", 0, "app-17")

	list := m.attentionCommands()
	i := slices.IndexFunc(list, func(c command) bool { return strings.Contains(c.label, "app-17") })
	if i < 0 {
		t.Fatalf("the command list has no entry for it: %v", list)
	}
	next, _ := list[i].open(m)
	standsOn(t, opens(t, next.(Model), page), "deploys", 0, "app-17")

	// `!` goes to the worst of a tile, and says so where the tile is selected already.
	m = press(t, press(t, m, "!"), "!")
	if !strings.Contains(m.flash, "enter opens this tile") {
		t.Fatalf("a second ! says %q", m.flash)
	}
	standsOn(t, opens(t, m, page), "builds", 0, "app-12")
}

// The same key opens the same place: closed and opened again, wherever the page was
// left, and whatever of it was folded or filtered away.
func TestAPageOpenedAgainFromTheLineIsOnTheRowAgain(t *testing.T) {
	page := fleet(appsOf(9, map[int]string{2: "pending"}), appsOf(20, map[int]string{17: "failed"}))
	m := opens(t, press(t, relayBoard(t, page), "!"), page)
	standsOn(t, m, "deploys", 0, "app-17")
	for name, leave := range map[string]func(Model) Model{
		"elsewhere on it":  func(m Model) Model { return send(t, m, "home") },
		"its list folded":  func(m Model) Model { return send(t, send(t, m, "z"), "home") },
		"its list sorted":  func(m Model) Model { return m.sortResult(tableOrder{section: "deploys", column: "Name", desc: true}) },
		"its row filtered": func(m Model) Model { return send(t, filterRows(t, m, "app-3"), "enter") },
	} {
		left := leave(m)
		closed, _ := left.closeToOrigin()
		again := opens(t, closed.(Model), page)
		on, _ := again.cursorIn(again.result.view)
		if on.heading || on.section != "deploys" || on.table.Rows[on.row][0] != "app-17" {
			t.Errorf("left with %s, it opens again on %s row %d:\n%s", name, on.section, on.row, plain(again.resultView()))
			continue
		}
		rowOnPane(t, again, "left with "+name+", opened again")
	}
	// A filter that shows the row is left on.
	kept := send(t, filterRows(t, m, "app-1"), "enter")
	closed, _ := kept.closeToOrigin()
	if again := opens(t, closed.(Model), page); again.result.lens.filters["deploys"] != "app-1" {
		t.Errorf("the filter that shows the row went: %v", again.result.lens.filters)
	}
}

// It is where the page opens and nothing after that: a refresh keeps the row the reader
// went to, and a run of something else opens as it would.
func TestTheRowOfTheLineIsWhereAPageOpensOnce(t *testing.T) {
	page := fleet(appsOf(9, map[int]string{2: "pending"}), appsOf(20, map[int]string{17: "failed"}))
	m := opens(t, press(t, relayBoard(t, page), "!"), page)
	m = send(t, m, "end")
	standsOn(t, sent(t, m, resultMsg{cap: m.current, view: page, seq: m.runSeq}), "deploys", 0, "app-20")
	c, _ := m.reg.Capability("net.overview")
	opensAtItsTop(t, sent(t, m, resultMsg{cap: c, view: page, seq: m.runSeq}), "another capability's page")

	failed := press(t, press(t, relayBoard(t, page), "!"), "enter")
	failed = sent(t, failed, resultMsg{cap: failed.current, err: view.Errorf("x.down", "no answer"), seq: failed.runSeq})
	if failed.mode != modeResult || failed.result.err == nil {
		t.Errorf("a run that failed is not on screen: mode %v", failed.mode)
	}
}

// A log opens on its newest row, and on the row of the line for somebody who asked for
// that one.
func TestALogOpensOnTheRowOfTheLine(t *testing.T) {
	log := appsOf(60, map[int]string{17: "failed"})
	log.Tail = true
	m := relayBoard(t, log)
	m.selectStop(stop{tile: 2})
	standsOn(t, opens(t, m, log), "", 0, "app-60")
	got := opens(t, press(t, press(t, m, "left"), "!"), log)
	standsOn(t, got, "", 0, "app-17")
	rowOnPane(t, got, "a log opened from the line,")
}

// The row a page opens on is the first its producer declared not good, and never one
// that only reads as if it were.
func TestAPageOpensOnTheRowDeclaredNotGood(t *testing.T) {
	jobs := func(late int) view.Table {
		all := appsOf(20, map[int]string{4: "failed", late: "timed out"})
		return declaring(declaring(all, 4, "failed", view.GradePlain), late, "timed out", "fail")
	}
	m := press(t, relayBoard(t, fleet(appsOf(3, nil), jobs(17))), "!")
	if got := stripSays(t, m); !strings.Contains(got, "app-17 timed out") {
		t.Fatalf("the line says %q", got)
	}
	got := opens(t, m, fleet(appsOf(3, nil), jobs(17)))
	standsOn(t, got, "deploys", 0, "app-17")
	got = opens(t, m, fleet(appsOf(3, nil), jobs(12)))
	standsOn(t, got, "deploys", 0, "app-12")
}

// A cursor that goes to a row for what its masked cell holds says what it holds.
func TestAMaskedRowIsNoPlaceToOpenOn(t *testing.T) {
	page := fleet(appsOf(3, nil), appsOf(20, map[int]string{17: "failed"}))
	hidden := appsOf(20, map[int]string{17: "failed"})
	hidden.Redacted = []string{"Status"}
	m := press(t, relayBoard(t, page), "!")
	opensAtItsTop(t, opens(t, m, fleet(appsOf(3, nil), hidden)), "with the status masked,")

	// A row whose name is masked is found by it all the same, and shown masked.
	named := appsOf(20, map[int]string{9: "pending", 17: "failed"})
	named.Redacted = []string{"Name"}
	m = press(t, relayBoard(t, fleet(appsOf(3, nil), named)), "!")
	got := opens(t, m, fleet(appsOf(3, nil), named))
	if on, _ := got.cursorIn(got.result.raw); on.section != "deploys" || on.row != 16 {
		t.Errorf("the cursor is on %s row %d", on.section, on.row)
	}
	if strings.Contains(plain(got.resultView()), "app-17") {
		t.Error("the masked name is on screen")
	}
}
