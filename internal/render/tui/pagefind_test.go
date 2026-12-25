package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Searching a page that is not one text: fields, and the sections of a page.

// readingPage is a page of v, as a read that answered it opens it.
func readingPage(t *testing.T, v view.View, w, h int) Model {
	t.Helper()
	m, _ := realModel(t, w, h)
	c := plugin.Capability{ID: "demo.page", Summary: "a page", Safety: plugin.Read, Idempotent: true,
		Run: func(context.Context, plugin.Request) (view.View, error) { return v, nil }}
	m.current, m.mode = c, modeResult
	return sent(t, m, resultMsg{cap: c, view: v})
}

// facts is n fields, each with its number, and what says says of it.
func facts(n int, says map[int]string) view.KeyValue {
	var kv view.KeyValue
	for i := range n {
		value := fmt.Sprintf("value %d", i+1)
		if s := says[i+1]; s != "" {
			value += " " + s
		}
		kv.Pairs = append(kv.Pairs, view.Pair{Key: fmt.Sprintf("fact%d", i+1), Value: value})
	}
	return kv
}

// pageWithNoList is a page with no list on it: fields, a text, a chart and more fields.
func pageWithNoList() view.Sections {
	return view.Sections{Items: []view.Section{
		{ID: "about", Title: "About", View: facts(30, map[int]string{7: "harbour"})},
		{ID: "body", Title: "Body of the harbour", View: lined(40, map[int]string{33: "harbour"})},
		{ID: "load", Title: "Load", View: view.Chart{Kind: view.ChartBar, Series: []view.Series{{Name: "quay", Points: []float64{3}}, {Name: "harbour", Points: []float64{4}}}}},
		{ID: "more", Title: "More", View: facts(30, map[int]string{29: "harbour"})},
	}}
}

// stepsTo is the lines n takes m to, from enter on, each without its indent, as long as
// there are matches.
func stepsTo(t *testing.T, m Model, match string) []string {
	t.Helper()
	m = press(t, m, "enter")
	_, of := m.foundAt()
	var lines []string
	for i := range of {
		if got, want := findSays(m), fmt.Sprintf("%d of %d · ", i+1, of); !strings.HasPrefix(got, want) {
			t.Errorf("at the match %d the page says %q, want %q", i+1, got, want)
		}
		line := cmp.Or(foundOn(m, match), foundOn(m, strings.ToUpper(match)))
		if line == "" {
			t.Fatalf("the match %d is not on the pane:\n%s", i+1, strings.Join(paneSays(m), "\n"))
		}
		lines = append(lines, line)
		m = press(t, m, "n")
	}
	if got, want := findSays(m), fmt.Sprintf("1 of %d · from the top again", of); of > 1 && !strings.HasPrefix(got, want) {
		t.Errorf("past the last match the page says %q, want %q", got, want)
	}
	return lines
}

// A page of a host, of a certificate or of a stored entry is as long as a log and had
// nothing to find a word of it with.
func TestSlashSearchesAPageOfFields(t *testing.T) {
	m := readingPage(t, facts(200, map[int]string{50: "refused", 120: "refused", 190: "refused"}), 80, 24)
	if keys := plainFooter(m); !strings.Contains(keys, "/ search") {
		t.Errorf("the bar of a page of fields:\n%s", keys)
	}
	m = lookFor(t, m, "refused")
	if got := findSays(m); got != "/ refused▏  3 matches" || m.viewport.YOffset() != 0 {
		t.Errorf("the line being typed in reads %q, at line %d", got, m.viewport.YOffset())
	}
	want := []string{"fact50   value 50 refused", "fact120  value 120 refused", "fact190  value 190 refused"}
	if got := stepsTo(t, m, "refused"); !slices.Equal(got, want) {
		t.Errorf("the steps go to %q, want %q", got, want)
	}
	m = keysOn(t, m, "enter", "n")
	at := m.viewport.YOffset()
	if m = press(t, m, "esc"); m.mode != modeResult || m.viewport.YOffset() != at || foundOn(m, "refused") != "" {
		t.Errorf("esc left the search on or moved the page from line %d to %d:\n%s", at, m.viewport.YOffset(), strings.Join(paneSays(m), "\n"))
	}
	if m = press(t, m, "esc"); m.mode == modeResult {
		t.Error("a second esc does not leave the page")
	}
}

// Every section of a page is searched, whatever it holds, and its heading with it, in the
// order of the page.
func TestSlashSearchesAPageOfSections(t *testing.T) {
	m := lookFor(t, readingPage(t, pageWithNoList(), 80, 24), "harbour")
	if got := findSays(m); got != "/ harbour▏  5 matches" {
		t.Errorf("the line being typed in reads %q", got)
	}
	got := stepsTo(t, m, "harbour")
	for i, want := range []string{"fact7   value 7 harbour", "BODY OF THE HARBOUR ─", "line 33 harbour", "harbour  ━", "fact29  value 29 harbour"} {
		if i >= len(got) || !strings.HasPrefix(got[i], want) {
			// The heading is in capitals, which the match is drawn in.
			t.Errorf("the match %d is on %q, want %q", i+1, got[min(i, len(got)-1)], want)
		}
	}
}

// What a mask hides is found by nothing typed: neither the count nor a mark says that a
// value holds it, wherever a page has one. The mask itself is text like any other.
func TestASearchReadsAMaskedValueAsItsMask(t *testing.T) {
	hidden := strings.Join([]string{"hush", "ed", "word"}, "-")
	page := view.Sections{Items: []view.Section{
		{ID: "entry", Title: "Entry", View: view.KeyValue{Redacted: []string{"password", "file"}, Pairs: []view.Pair{
			{Key: "name", Value: "db"}, {Key: "password", Value: hidden},
			{Key: "file", Syntax: "json", Value: "{\n  \"password\": \"" + hidden + "\"\n}"},
		}}},
		{ID: "nested", Title: "Nested", View: view.Sections{Items: []view.Section{{ID: "rows", Title: "Rows", View: view.Table{
			Columns: []view.Column{{Name: "key"}, {Name: "secret"}}, Redacted: []string{"secret"},
			Rows: [][]string{{"one", hidden}, {"two", "plain " + hidden}},
		}}}}},
		{ID: "text", Title: "Text", View: view.Text{Body: "the entry holds " + view.Mask + " and no more"}},
	}}
	for name, v := range map[string]view.View{"fields": page.Items[0].View, "a page": page} {
		m := readingPage(t, v, 80, 40)
		unsearched := plain(m.paneView())
		for n := 1; n <= len(hidden); n++ {
			// Not a letter of the page's own words, which those are found in.
			typed := hidden[len(hidden)-n:]
			if strings.Contains(strings.ToLower(unsearched), typed) {
				continue
			}
			searched := lookFor(t, m, typed)
			if got := findSays(searched); got != "/ "+typed+"▏  no match" {
				t.Errorf("%s: with %q typed the line reads %q", name, typed, got)
			}
			if marked := foundStyle(false).Render("•"); strings.Contains(searched.paneView(), strings.TrimSuffix(marked, "\x1b[m")) {
				t.Errorf("%s: with %q typed a mask is marked", name, typed)
			}
		}
	}
	for v, want := range map[string]view.View{"2 matches": page.Items[0].View, "5 matches": page} {
		if got := findSays(lookFor(t, readingPage(t, want, 80, 40), view.Mask)); got != "/ "+view.Mask+"▏  "+v {
			t.Errorf("searched for the mask the line reads %q, want %s", got, v)
		}
	}
}

// Between a name and its value are the blanks that line the values up, and a person types
// the two words they read. A value the end of the pane broke is one, and two rows of a
// table are two however full the first is.
func TestAPhraseIsFoundAsAPageDrawsIt(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("word ", 12)) + " connection refused by the harbour"
	full := strings.Repeat("x", 60) + " quay"
	page := view.Sections{Items: []view.Section{
		{ID: "host", Title: "Host", View: view.KeyValue{Pairs: []view.Pair{{Key: "os", Value: "darwin (arm64)"}, {Key: "a longer name", Value: long}}}},
		{ID: "nested", Title: "Nested", View: view.Sections{Items: []view.Section{{ID: "rows", Title: "Rows", View: view.Table{
			Columns: []view.Column{{Name: "name"}, {Name: "place"}}, Rows: [][]string{{"first", full}, {"second", full}},
		}}}}},
	}}
	m := readingPage(t, page, 80, 40)
	if lines := paneSays(m); !slices.ContainsFunc(lines, func(s string) bool {
		return ansi.StringWidth(strings.TrimRight(s, " ")) > 72 && strings.HasSuffix(strings.TrimRight(s, " "), "quay")
	}) {
		t.Fatalf("premise: no row fills the pane:\n%s", strings.Join(lines, "\n"))
	}
	for query, want := range map[string]string{
		"os darwin": "1 match", "DARWIN": "no match", "os  darwin": "1 match", "first xxx": "1 match",
		"connection refused by": "1 match", "word connection": "1 match",
		"harbour nested": "no match", "quay second": "no match", "darwin(": "no match", "osdarwin": "no match",
		"(arm64)": "1 match", "os d.rwin": "no match",
	} {
		if got := findSays(lookFor(t, m, query)); !strings.HasSuffix(got, "  "+want) {
			t.Errorf("searched for %q the page says %q, want %q", query, got, want)
		}
	}
}

// The heading the cursor is on is drawn further in than it is kept while its section is
// open, and the words found in it are marked where they are.
func TestAMatchInTheHeadingOfTheCursorIsMarkedWhereItIs(t *testing.T) {
	m := send(t, readingPage(t, pageWithNoList(), 80, 24), "home")
	for m.viewport.YOffset() > 0 {
		m = send(t, m, "up")
	}
	m = keysOn(t, m, "z", "z")
	if cur, on := m.onHeading(); !on || m.result.folded(cur.at) {
		t.Fatalf("premise: the cursor is on no heading of an open section:\n%s", strings.Join(paneSays(m), "\n"))
	}
	if got := foundOn(press(t, lookFor(t, m, "about"), "enter"), "ABOUT"); !strings.HasPrefix(got, "▾ ABOUT ─") {
		t.Errorf("the title is not what is marked in the heading: %q", got)
	}
}

// The heading of a section is a place for the cursor on a page with no rows, and the page
// goes to a match and stays there with the cursor left on it.
func TestAStepLeavesTheCursorOnItsHeading(t *testing.T) {
	m := keysOn(t, readingPage(t, pageWithNoList(), 80, 24), "z", "z")
	if _, on := m.onHeading(); !on {
		t.Fatal("premise: the cursor is on no heading")
	}
	m = keysOn(t, lookFor(t, m, "harbour"), "enter", "n", "n")
	row := m.row
	for _, key := range []string{"n", "n", "N"} {
		m = send(t, m, key)
	}
	if got := foundOn(m, "harbour"); got == "" || m.row != row {
		t.Errorf("the page is on %q with the cursor at %d, want the match and %d:\n%s", got, m.row, row, strings.Join(paneSays(m), "\n"))
	}
	if m = sent(t, m, resultMsg{cap: m.current, view: pageWithNoList(), live: true}); foundOn(m, "harbour") == "" {
		t.Errorf("drawn again, the page left the match:\n%s", strings.Join(paneSays(m), "\n"))
	}
}

// A page of thousands of lines is drawn once and read once, and a key typed or a step
// looks in what is kept.
func TestASearchDoesNotDrawAPageAgain(t *testing.T) {
	page := pageWithNoList()
	page.Items[0].View = facts(2000, map[int]string{50: "refused", 1900: "refused"})
	m := readingPage(t, page, 80, 24)
	drawn := &m.result.drawn.lines[0]
	m = lookFor(t, m, "r")
	read := m.result.drawn.finds.small
	m = keysOn(t, typed(t, m, "efused"), "enter", "n", "n", "N")
	if &m.result.drawn.lines[0] != drawn {
		t.Error("the page was drawn again")
	}
	if m.result.drawn.finds.small != read {
		t.Error("the page was read again")
	}
	if got := foundOn(m, "refused"); got != "fact1900  value 1900 refused" {
		t.Errorf("the steps end on %q", got)
	}
}

// A search stays with a page of sections through a run of it again.
func TestASearchOfAPageStaysThroughARun(t *testing.T) {
	m := keysOn(t, lookFor(t, readingPage(t, pageWithNoList(), 80, 24), "harbour"), "enter", "n", "n")
	at := m.viewport.YOffset()
	m = play(t, m, "r")
	if got := findSays(m); got != `3 of 5 · "harbour"` || m.viewport.YOffset() != at || foundOn(m, "harbour") != "line 33 harbour" {
		t.Errorf("run again, the page says %q at line %d, and was at line %d:\n%s", got, m.viewport.YOffset(), at, strings.Join(paneSays(m), "\n"))
	}
}

// `/` opens no line, and the bar offers none, where there is nothing to look for: a page
// with nothing on it, and a picture.
func TestSlashSearchesNothingWhereThereIsNothingToFind(t *testing.T) {
	for name, v := range map[string]view.View{
		"no fields":    view.KeyValue{},
		"no sections":  view.Sections{Empty: "nothing yet"},
		"no rows":      view.Table{Columns: []view.Column{{Name: "id"}}, Empty: "nothing is locked"},
		"an empty one": view.Sections{Items: []view.Section{{ID: "locks", Title: "Locks", View: view.Table{Columns: []view.Column{{Name: "id"}}}}}},
		"a picture":    view.Image{Data: viewtest.PNG(40, 20), Alt: "a quay"},
	} {
		m := readingPage(t, v, 80, 24)
		if keys := plainFooter(m); strings.Contains(keys, "/ ") {
			t.Errorf("%s: the bar offers %q", name, keys)
		}
		if m = press(t, m, "/"); m.filter.open {
			t.Errorf("%s: / opens a line to type in", name)
		}
	}
}
