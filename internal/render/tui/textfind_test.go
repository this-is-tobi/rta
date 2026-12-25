package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// readingText is a page of the text t, as a read that answered it opens it.
func readingText(t *testing.T, body view.Text, w, h int) Model {
	t.Helper()
	return readingPage(t, body, w, h)
}

// lined is n lines of a text, each with its number, and what says says of it.
func lined(n int, says map[int]string) view.Text {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
		if s := says[i+1]; s != "" {
			lines[i] += " " + s
		}
	}
	return view.Text{Body: strings.Join(lines, "\n")}
}

// lookFor is m with query typed into the line `/` opens.
func lookFor(t *testing.T, m Model, query string) Model {
	t.Helper()
	m = press(t, m, "/")
	if !m.filter.open {
		t.Fatal("/ opens no line to type in")
	}
	return typed(t, m, query)
}

// paneSays is what the pane shows, a line each, and findSays the line of the search in it.
func paneSays(m Model) []string { return strings.Split(plain(m.paneView()), "\n") }

func findSays(m Model) string { return strings.TrimSpace(paneSays(m)[1]) }

// foundOn is the line of the pane with the match the search is at, as the pane has it and
// without its colours, and "" where none is on it.
func foundOn(m Model, match string) string {
	for _, line := range strings.Split(m.paneView(), "\n") {
		if strings.Contains(line, foundStyle(true).Render(match)) {
			return strings.TrimSpace(plain(line))
		}
	}
	return ""
}

// A tab is as wide on the pane as the pane draws it, in a text, a field and the row of a
// table, and one space of a query as wide as that.
func TestAMatchAfterATabIsMarkedWhereItIs(t *testing.T) {
	said := "\tport:\tthe harbour"
	for name, v := range map[string]view.View{
		"a text":  view.Text{Body: said},
		"a field": view.KeyValue{Pairs: []view.Pair{{Key: "file", Value: said}, {Key: "size", Value: "3"}}},
		"a page": view.Sections{Items: []view.Section{{ID: "one", Title: "One", View: view.Text{Body: said}},
			{ID: "two", Title: "Two", View: view.Text{Body: "more"}}}},
	} {
		m := readingPage(t, v, 80, 24)
		for _, query := range []string{"harbour", "port:"} {
			if got := foundOn(press(t, lookFor(t, m, query), "enter"), query); got == "" {
				t.Errorf("%s: %q is marked somewhere else:\n%q", name, query, m.paneView())
			}
		}
		if got := findSays(lookFor(t, m, "port: the")); got != "/ port: the▏  1 match" {
			t.Errorf("%s: a phrase with a tab in it: %q", name, got)
		}
	}
}

// A log of ten thousand lines had the pager's keys and nothing else: the line somebody
// came for was found by reading.
func TestSlashSearchesALongText(t *testing.T) {
	m := readingText(t, lined(300, map[int]string{50: "refused", 120: "refused", 250: "refused"}), 80, 24)
	m = lookFor(t, m, "refused")
	if got := findSays(m); got != "/ refused▏  3 matches" {
		t.Errorf("the line being typed in reads %q", got)
	}
	if m.viewport.YOffset() != 0 {
		t.Errorf("typing moved the page to line %d", m.viewport.YOffset())
	}
	for _, step := range []struct{ key, line, says string }{
		{"enter", "line 50 refused", `1 of 3 · "refused"`},
		{"n", "line 120 refused", `2 of 3 · "refused"`},
		{"n", "line 250 refused", `3 of 3 · "refused"`},
		{"n", "line 50 refused", `1 of 3 · from the top again · "refused"`},
		{"n", "line 120 refused", `2 of 3 · "refused"`},
		{"N", "line 50 refused", `1 of 3 · "refused"`},
		{"N", "line 250 refused", `3 of 3 · from the bottom again · "refused"`},
		{"N", "line 120 refused", `2 of 3 · "refused"`},
	} {
		m = press(t, m, step.key)
		if m.filter.open {
			t.Fatalf("after %s the line is still typed in", step.key)
		}
		if got := foundOn(m, "refused"); got != step.line {
			t.Errorf("%s went to %q, want %q:\n%s", step.key, got, step.line, strings.Join(paneSays(m), "\n"))
		}
		if got := findSays(m); got != step.says {
			t.Errorf("after %s the page says %q, want %q", step.key, got, step.says)
		}
	}
	at := m.viewport.YOffset()
	m = press(t, m, "esc")
	if got := findSays(m); m.mode != modeResult || strings.Contains(got, "refused") || foundOn(m, "refused") != "" {
		t.Errorf("esc did not end the search: %q", got)
	}
	if m.viewport.YOffset() != at {
		t.Errorf("esc moved the page from line %d to %d", at, m.viewport.YOffset())
	}
	if m = press(t, m, "esc"); m.mode == modeResult {
		t.Error("esc with no search on does not leave the page")
	}
}

// esc in the line itself ends the search too, as it ends a filter, and leaves the page.
func TestEscInTheSearchLineEndsIt(t *testing.T) {
	m := readingText(t, lined(300, map[int]string{50: "refused"}), 80, 24)
	m = keysOn(t, lookFor(t, m, "refused"), "down", "esc")
	if m.filter.open || m.mode != modeResult || findSays(m) == `1 of 1 · "refused"` {
		t.Fatalf("esc did not end the search: %q", findSays(m))
	}
	if !slices.ContainsFunc(paneSays(m), func(s string) bool { return strings.Contains(s, "line 50 refused") }) {
		t.Error("esc took the page away from the match it was at")
	}
}

// The case of the letters is ignored until the person types a capital, which says that it
// matters.
func TestASearchIgnoresCaseUntilACapitalIsTyped(t *testing.T) {
	body := lined(60, map[int]string{10: "Error", 20: "error", 30: "ERROR", 40: "Éclair", 50: "éclair"})
	for query, want := range map[string]string{
		"error": "3 matches", "Error": "1 match", "ERROR": "1 match", "eRRor": "no match", "éclair": "2 matches", "Éclair": "1 match",
	} {
		if got := findSays(lookFor(t, readingText(t, body, 80, 24), query)); got != "/ "+query+"▏  "+want {
			t.Errorf("searched for %s the page says %q, want %q", query, got, want)
		}
	}
}

// A search that finds nothing says so, in the line and once it is closed, and moves
// nothing.
func TestASearchThatFindsNothingSaysSo(t *testing.T) {
	m := keysOn(t, readingText(t, lined(300, nil), 80, 24), "pgdown")
	at := m.viewport.YOffset()
	m = lookFor(t, m, "nowhere")
	if got := findSays(m); got != "/ nowhere▏  no match" {
		t.Errorf("the line being typed in reads %q", got)
	}
	m = keysOn(t, m, "enter", "n", "N")
	if got := findSays(m); got != `no match · "nowhere"` {
		t.Errorf("the page says %q", got)
	}
	if m.viewport.YOffset() != at {
		t.Errorf("a search with no match moved the page from line %d to %d", at, m.viewport.YOffset())
	}
	if keys := footerLabels(m); keys["match"] != 0 {
		t.Error("the bar offers the next match of none")
	}
}

// What is searched is the text as it is drawn and not the codes that colour it, which part
// a word of a document from the next.
func TestASearchReadsAColouredTextWithoutItsColours(t *testing.T) {
	body := view.Text{Syntax: "json", Body: "{\n" + strings.Repeat("  \"pad\": 1,\n", 80) + "  \"name\": \"harbour\"\n}"}
	m := readingText(t, body, 80, 24)
	if raw := m.result.drawn.lines[81]; !strings.Contains(raw, "\x1b[") || strings.Contains(raw, `"name": "harbour"`) {
		t.Fatalf("premise: the line is in one colour, %q", raw)
	}
	m = press(t, lookFor(t, m, `name": "harb`), "enter")
	if got := foundOn(m, `name": "harb`); got != `"name": "harbour"` {
		t.Errorf("the match is on %q, want the line with the name", got)
	}
	if got := findSays(lookFor(t, readingText(t, body, 80, 24), "38;5")); !strings.Contains(got, "no match") {
		t.Errorf("a search finds the codes of the colours: %q", got)
	}
}

// The line a match is on keeps the colours it had on either side of the match.
func TestALineKeepsItsColoursAroundAMatch(t *testing.T) {
	m := readingText(t, view.Text{Syntax: "json", Body: `{"name": "harbour", "berths": 12}`}, 80, 24)
	was := strings.Split(m.paneView(), "\n")[2]
	is := strings.Split(lookFor(t, m, "arbo").paneView(), "\n")[2]
	if plain(is) != plain(was) {
		t.Fatalf("the search changed the text of a line:\n%q\n%q", plain(was), plain(is))
	}
	before, after, found := strings.Cut(is, foundStyle(false).Render("arbo"))
	if !found {
		t.Fatalf("the match is not marked: %q", is)
	}
	coloured, _, _ := strings.Cut(was, "arbo")
	if !strings.HasPrefix(before, coloured) {
		t.Errorf("the line before the match is drawn otherwise:\n%q\n%q", coloured, before)
	}
	if colour := coloured[strings.LastIndex(coloured, "\x1b["):]; !strings.Contains(after, strings.TrimSuffix(colour, `"h`)+`ur"`) {
		t.Errorf("the end of the word lost its colour: %q in %q", after, was)
	}
}

// A line too long for the pane goes on in the next one, and a phrase the end of the pane
// came in the middle of is still one: a search that said there was no such phrase would be
// believed.
func TestASearchFindsWhatTheEndOfThePaneBroke(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("word ", 12)) + " connection refused by the harbour"
	token := strings.Repeat("0123456789", 6) + "abcdefghijklmnopqrstuvwxyz" + strings.Repeat("0123456789", 3)
	body := view.Text{Body: strings.Repeat("a line\n", 60) + long + "\nthe end\n" + token + "\nnext"}
	m := readingText(t, body, 80, 24)
	broken := slices.IndexFunc(m.result.drawn.lines, func(s string) bool { return strings.HasSuffix(s, "connection") })
	if broken < 0 || !strings.HasPrefix(m.result.drawn.lines[broken+1], "refused") {
		t.Fatal("premise: the pane does not end between the two words")
	}
	for query, want := range map[string]string{
		"connection refused": "1 match", "word connection refused by": "1 match",
		"connectionrefused":          "no match",
		"abcdefghijklmnopqrstuvwxyz": "1 match", "opqrst": "1 match",
		"harbour the":  "no match", // another line, which begins under the end of this one
		"the end 0123": "no match",
		"a line a":     "no match",
	} {
		got := findSays(lookFor(t, m, query))
		if !strings.HasSuffix(got, "  "+want) {
			t.Errorf("searched for %q the page says %q, want %q", query, got, want)
		}
	}
	m = press(t, lookFor(t, m, "connection refused"), "enter")
	pane := m.paneView()
	for _, half := range []string{"connection", "refused"} {
		if !strings.Contains(pane, foundStyle(true).Render(half)) {
			t.Errorf("%q, a half of the match, is not marked:\n%s", half, plain(pane))
		}
	}
}

// The marks are on the characters found, whatever is before them on the line and however
// many cells it takes.
func TestAMatchIsMarkedWhereItIs(t *testing.T) {
	for name, tc := range map[string]struct{ line, query, marked string }{
		"after wide characters":        {"港 港 refused here", "refused", "refused"},
		"after a letter and an accent": {"ve\u0301rite\u0301 refused", "refused", "refused"},
		"on a letter with its accent":  {"cafe\u0301 noir", "cafe", "cafe\u0301"},
		"a letter that has two cases":  {"İstanbul refused", "refused", "refused"},
	} {
		t.Run(name, func(t *testing.T) {
			m := press(t, lookFor(t, readingText(t, view.Text{Body: tc.line}, 80, 24), tc.query), "enter")
			if got := foundOn(m, tc.marked); got != tc.line {
				t.Errorf("%q is not marked in %q: %q", tc.marked, tc.line, strings.Split(m.paneView(), "\n")[2])
			}
		})
	}
	t.Run("two on one line", func(t *testing.T) {
		m := press(t, lookFor(t, readingText(t, view.Text{Body: "tick tock tick"}, 80, 24), "tick"), "enter")
		line := strings.Split(m.paneView(), "\n")[2]
		if !strings.Contains(line, foundStyle(true).Render("tick")) || !strings.Contains(line, foundStyle(false).Render("tick")) {
			t.Errorf("the match the search is at is not told from the other: %q", line)
		}
	})
}

// A step brings the match onto the pane where it can be read, under the lines kept over
// its top, and leaves a page alone that has it already.
func TestAStepBringsTheMatchIntoView(t *testing.T) {
	says := map[int]string{}
	for i := 3; i <= 300; i += 7 {
		says[i] = "refused"
	}
	for _, h := range []int{6, 8, 12, 24, 40} {
		m := press(t, lookFor(t, readingText(t, lined(300, says), 80, h), "refused"), "enter")
		for _, key := range []string{"n", "N"} {
			for range 50 {
				before := m.viewport.YOffset()
				next := press(t, m, key)
				at := next.result.lens.find.at - 1
				want := fmt.Sprintf("line %d refused", 3+7*at)
				if got := foundOn(next, "refused"); got != want {
					t.Fatalf("on a terminal of %d lines %s left %q on the pane, want %q", h, key, got, want)
				}
				if slices.ContainsFunc(paneSays(m), func(s string) bool { return strings.TrimSpace(s) == want }) && next.viewport.YOffset() != before {
					t.Fatalf("on a terminal of %d lines %s scrolled to a match that was on the pane", h, key)
				}
				m = next
			}
		}
	}
}

// Read on past the match a search is at, a step starts from what is on the pane, and enter
// does on a page read halfway down.
func TestAStepStartsFromWhatIsOnThePane(t *testing.T) {
	m := readingText(t, lined(300, map[int]string{50: "refused", 120: "refused", 250: "refused"}), 80, 24)
	m = press(t, lookFor(t, m, "refused"), "enter")
	for m.viewport.YOffset() < 150 {
		m = press(t, m, "pgdown")
	}
	if got := foundOn(press(t, m, "n"), "refused"); got != "line 250 refused" {
		t.Errorf("n went to %q, want the first match after what is on the pane", got)
	}
	if got := foundOn(press(t, m, "N"), "refused"); got != "line 120 refused" {
		t.Errorf("N went to %q, want the last match before what is on the pane", got)
	}
	m = press(t, m, "esc")
	if got := foundOn(press(t, lookFor(t, m, "refused"), "enter"), "refused"); got != "line 250 refused" {
		t.Errorf("enter went to %q, want the first match from where the page is", got)
	}
	m = press(t, m, "end")
	m = press(t, lookFor(t, m, "refused"), "enter")
	if got := findSays(m); got != `1 of 3 · from the top again · "refused"` {
		t.Errorf("with no match below, the page says %q", got)
	}
}

// The line takes every key while it is open, as a filter's does: letters are the text, and
// the arrows go from match to match under it.
func TestTheSearchLineTakesTheKeys(t *testing.T) {
	m := lookFor(t, readingText(t, lined(300, map[int]string{50: "refund", 120: "refused", 250: "refused"}), 80, 24), "refus")
	m = keysOn(t, m, "down", "down")
	if got := findSays(m); got != "/ refus▏  2 of 2" || foundOn(m, "refus") != "line 250 refused" {
		t.Errorf("two steps down the line reads %q, the match being on %q", got, foundOn(m, "refus"))
	}
	m = press(t, m, "backspace")
	if got := findSays(m); got != "/ refu▏  3 matches" {
		t.Errorf("a letter shorter, the line reads %q", got)
	}
	pasted, _ := m.Update(tea.PasteMsg{Content: "sed\n"})
	if got := findSays(pasted.(Model)); got != "/ refused▏  2 matches" {
		t.Errorf("with the rest pasted, the line reads %q", got)
	}
	if m = press(t, m, "ctrl+u"); findSays(m) != "/ ▏" {
		t.Errorf("emptied, the line reads %q", findSays(m))
	}
	if m = press(t, m, "backspace"); m.filter.open || strings.HasPrefix(findSays(m), "/") {
		t.Errorf("backspace in an empty line does not close it: %q", findSays(m))
	}
	// Opened again it holds what it held, to be corrected.
	m = keysOn(t, lookFor(t, m, "refused"), "enter", "/")
	if got := findSays(m); got != "/ refused▏  2 of 2" {
		t.Errorf("opened again, the line reads %q", got)
	}
	if m = press(t, m, "enter"); foundOn(m, "refused") != "line 250 refused" {
		t.Errorf("enter on a search nobody changed went to %q", foundOn(m, "refused"))
	}
}

// The document is drawn and read once: a key typed, and a step, look in what is kept, and
// what changes on the screen is a line of it and the marks.
func TestASearchDoesNotDrawTheTextAgain(t *testing.T) {
	m := readingText(t, lined(5000, map[int]string{50: "refused", 4120: "refused"}), 80, 24)
	drawn := &m.result.drawn.lines[0]
	m = lookFor(t, m, "r")
	read := m.result.drawn.finds.small
	if read == nil {
		t.Fatal("the text was not read")
	}
	m = keysOn(t, typed(t, m, "efused"), "enter", "n", "n", "N")
	if &m.result.drawn.lines[0] != drawn {
		t.Error("the text was drawn again")
	}
	if m.result.drawn.finds.small != read {
		t.Error("the text was read again")
	}
	// Drawn for another width it is another text to look in.
	wide, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	m = press(t, wide.(Model), "n")
	if m.result.drawn.finds.small == read {
		t.Error("the text drawn for another width was looked for in the one before")
	}
	if got := foundOn(m, "refused"); got != "line 50 refused" {
		t.Errorf("on a wider pane n went to %q", got)
	}
}

// The search is the reader's and stays with the page: a run of it again keeps it, and so
// does the way back to it. Another page has none.
func TestASearchStaysWithItsPage(t *testing.T) {
	m := press(t, lookFor(t, readingText(t, lined(300, map[int]string{50: "refused", 120: "refused"}), 80, 24), "refused"), "enter")
	m = play(t, press(t, m, "n"), "r")
	if got := findSays(m); got != `2 of 2 · "refused"` {
		t.Errorf("run again, the page says %q", got)
	}
	if got := foundOn(m, "refused"); got != "line 120 refused" {
		t.Errorf("run again, the page stands on %q", got)
	}
	// Fewer of them in the next answer: the last there is.
	m.result = m.result.cleaned()
	shorter := lined(300, map[int]string{50: "refused"})
	again, _ := m.Update(resultMsg{cap: m.current, view: shorter, seq: m.runSeq})
	if got := findSays(again.(Model)); got != `1 of 1 · "refused"` {
		t.Errorf("with one match left, the page says %q", got)
	}
	other := m.current
	other.ID = "demo.other"
	elsewhere, _ := m.Update(resultMsg{cap: other, view: lined(300, nil), seq: m.runSeq})
	if got := findSays(elsewhere.(Model)); got != "" {
		t.Errorf("another page says %q", got)
	}
}

// n and N are letters a plugin may bind, as grant.list does, and one that does has them:
// the search is stepped through with tab there, which no plugin can bind.
func TestASearchLeavesAnActionItsKey(t *testing.T) {
	acted := 0
	c := plugin.Capability{ID: "ship.log", Summary: "the log", Safety: plugin.Read, Idempotent: true,
		Actions: []plugin.Action{{Key: "n", Label: "note", Target: "ship.note"}},
		Run: func(context.Context, plugin.Request) (view.View, error) {
			return lined(300, map[int]string{50: "refused", 120: "refused"}), nil
		}}
	note := plugin.Capability{ID: "ship.note", Summary: "a note", Safety: plugin.Read, Idempotent: true,
		Run: func(context.Context, plugin.Request) (view.View, error) {
			acted++
			return view.Text{Body: "noted"}, nil
		}}
	m := adHocModel(t, plugin.Plugin{Name: "ship", Summary: "a ship", Capabilities: []plugin.Capability{c, note}})
	sized, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = fromSearch(t, sized.(Model), "ship.log")
	m = press(t, lookFor(t, m, "refused"), "enter")
	if keys := plainFooter(m); !strings.Contains(keys, "tab match") || strings.Contains(keys, "n/N") {
		t.Errorf("the bar offers a step on a key that is the action's:\n%s", keys)
	}
	for _, step := range []struct{ key, want string }{{"tab", "line 120 refused"}, {"shift+tab", "line 50 refused"}} {
		if m = press(t, m, step.key); foundOn(m, "refused") != step.want {
			t.Errorf("%s went to %q, want %q", step.key, foundOn(m, "refused"), step.want)
		}
	}
	if play(t, m, "n"); acted != 1 {
		t.Error("n on the page does not do what the page's action does")
	}
}

// A step is offered while there is something to step through, and the search itself on any
// text and on nothing else.
func TestTheBarOffersASearchOnAText(t *testing.T) {
	long := readingText(t, lined(300, map[int]string{50: "refused"}), 80, 24)
	if keys := plainFooter(long); !strings.Contains(keys, "/ search") || strings.Contains(keys, "n/N") {
		t.Errorf("the bar of a long text:\n%s", keys)
	}
	if keys := plainFooter(press(t, lookFor(t, long, "refused"), "enter")); !strings.Contains(keys, "n/N match") || !strings.Contains(keys, "esc end search") {
		t.Errorf("the bar of a text being searched:\n%s", keys)
	}
	if keys := plainFooter(lookFor(t, long, "refused")); !strings.Contains(keys, "enter go to it") || !strings.Contains(keys, "↑↓ match") || strings.Contains(keys, "? help") {
		t.Errorf("the bar while the search is typed:\n%s", keys)
	}
	empty := readingText(t, view.Text{Empty: "nothing yet"}, 80, 24)
	if m := press(t, empty, "/"); m.filter.open {
		t.Error("/ opens a line on a text with nothing in it")
	}
	m, _ := moreModel(t)
	m = press(t, m, "/")
	if m.filter.find || !m.filter.open {
		t.Error("/ on a table does not filter it")
	}
	if n := press(t, long, "n"); n.viewport.YOffset() != 0 || n.mode != modeResult {
		t.Error("n with no search on does something")
	}
}

// On a line too short for all of it the count stays, and the end of what was typed.
func TestTheSearchLineOnANarrowPane(t *testing.T) {
	long := strings.Repeat("abc", 20)
	m := lookFor(t, readingText(t, view.Text{Body: strings.Repeat("x\n", 40) + long}, 44, 24), long)
	line := paneSays(m)[1]
	if !strings.Contains(line, "1 match") || !strings.Contains(line, "abc▏") || ansi.StringWidth(strings.TrimRight(line, " ")) > 40 {
		t.Errorf("the line being typed in: %q", line)
	}
	line = paneSays(press(t, m, "enter"))[1]
	if !strings.Contains(line, "1 of 1") || !strings.Contains(line, `abc"`) || ansi.StringWidth(strings.TrimRight(line, " ")) > 40 {
		t.Errorf("the line of the search: %q", line)
	}
}
