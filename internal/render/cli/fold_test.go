package cli

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// foldablePage is a page of facts, a list, a page of its own that holds a list,
// and a list again.
func foldablePage() view.Sections {
	list := func(ids ...string) view.Table {
		t := view.Table{Columns: []view.Column{{Name: "id"}, {Name: "state", Kind: view.KindStatus}}}
		for _, id := range ids {
			t.Rows = append(t.Rows, []string{id, "ok"})
		}
		return t
	}
	return view.Sections{Items: []view.Section{
		{ID: "facts", Title: "Facts", View: view.KeyValue{Pairs: []view.Pair{{Key: "host", Value: "laptop"}}}},
		{ID: "sensors", Title: "Sensors", View: list("cpu", "gpu")},
		{ID: "more", Title: "More", View: view.Sections{Items: []view.Section{{ID: "disks", Title: "Disks", View: list("sda")}}}},
		{ID: "jobs", Title: "Jobs", View: list("nightly")},
	}}
}

func foldOpts(width int, folds *Folds) Options {
	return Options{Format: Pretty, Width: width, Screen: true, NoColor: true, Cursor: true, Folds: folds}
}

func drawnLines(t *testing.T, v view.View, o Options) []string {
	t.Helper()
	d, err := Draw(v, o)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(ansi.Strip(d.Text), "\n"), "\n")
}

func TestAFoldedSectionIsItsHeadingAndWhatIsInIt(t *testing.T) {
	folds := &Folds{1: {Size: "21 rows", State: "all ok", Grade: theme.StatusGood}, 3: {Size: "1 row"}}
	want := []string{
		"FACTS " + strings.Repeat("─", 44),
		"host  laptop",
		"",
		"+ SENSORS · 21 rows · all ok " + strings.Repeat("─", 21),
		"",
		"MORE " + strings.Repeat("─", 45),
		"DISKS " + strings.Repeat("─", 44),
		"  ID   STATE",
		"  sda  ok",
		"",
		"+ JOBS · 1 row " + strings.Repeat("─", 35),
	}
	if got := drawnLines(t, foldablePage(), foldOpts(50, folds)); !reflect.DeepEqual(got, want) {
		t.Errorf("drawn as\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// What a fold hides is said by its state, so a line too narrow for all of it gives
// up how much there is, then the end of the name, and never what is wrong.
func TestANarrowFoldedHeadingKeepsWhatIsWrong(t *testing.T) {
	page := view.Sections{Items: []view.Section{{Title: "Waiting on your review", View: view.Text{Body: "x"}}}}
	folds := &Folds{0: {Size: "21 rows", State: "● 2 failed", Grade: theme.StatusBad}}
	for width, want := range map[int]string{
		60: "+ WAITING ON YOUR REVIEW · 21 rows · ● 2 failed ────────────",
		47: "+ WAITING ON YOUR REVIEW · 21 rows · ● 2 failed",
		46: "+ WAITING ON YOUR REVIEW · ● 2 failed ────────",
		37: "+ WAITING ON YOUR REVIEW · ● 2 failed",
		30: "+ WAITING ON… · ● 2 failed ───",
		26: "+ WAITING ON… · ● 2 failed",
		20: "+ WAITING ON… · ● 2…",
	} {
		got := drawnLines(t, page, foldOpts(width, folds))
		if len(got) != 1 || got[0] != want {
			t.Errorf("at %d cells it reads\n%q\nwant\n%q", width, strings.Join(got, "\n"), want)
		}
	}
}

func TestAFoldedHeadingIsDrawnInASCIIWhereTheRestIs(t *testing.T) {
	opts := foldOpts(40, &Folds{1: {Size: "21 rows", State: "all ok"}})
	opts.ASCII = true
	for item, want := range map[int]string{
		0: "+ SENSORS - 21 rows - all ok -----------",
		1: "v FACTS --------------------------------",
		2: "> SENSORS - 21 rows - all ok -----------",
	} {
		opts.Highlight = RowMark{Item: item}
		if got := drawnLines(t, foldablePage(), opts); got[0] != want && got[3] != want {
			t.Errorf("on section %d the headings read %q and %q, want %q", item, got[0], got[3], want)
		}
	}
}

// A host finds the heading a click lands on by the marks, one for each section of
// the page in its order, and none of them for a host that folds nothing.
func TestDrawMarksTheHeadingsOfAPageThatFolds(t *testing.T) {
	titles := func(o Options) []Mark {
		d, err := Draw(foldablePage(), o)
		if err != nil {
			t.Fatal(err)
		}
		var out []Mark
		for _, m := range d.Marks {
			if m.Row == TitleRow {
				out = append(out, m)
			}
		}
		return out
	}
	want := []Mark{
		{Section: "facts", Row: TitleRow, Line: 0, Lines: 1},
		{Section: "sensors", Row: TitleRow, Line: 3, Lines: 1},
		{Section: "more", Row: TitleRow, Line: 5, Lines: 1},
		{Section: "jobs", Row: TitleRow, Line: 10, Lines: 1},
	}
	if got := titles(foldOpts(50, &Folds{1: {Size: "2 rows"}})); !reflect.DeepEqual(got, want) {
		t.Errorf("the headings are marked %+v, want %+v", got, want)
	}
	if got := titles(foldOpts(50, nil)); got != nil {
		t.Errorf("a page that folds nothing marks its headings: %+v", got)
	}
}

// A heading a person steers to carries the marker a row does where it is folded, and
// where it is open the sign that says so, and takes no line and moves none.
func TestTheHeadingAPersonIsOnIsMarkedFoldedOrOpen(t *testing.T) {
	folds := &Folds{1: {Size: "2 rows", State: "all ok", Grade: theme.StatusGood}}
	for item, want := range map[int]string{
		1: "▾ FACTS " + strings.Repeat("─", 42),
		2: "▸ SENSORS · 2 rows · all ok " + strings.Repeat("─", 22),
	} {
		plain, err := Draw(foldablePage(), foldOpts(50, folds))
		if err != nil {
			t.Fatal(err)
		}
		opts := foldOpts(50, folds)
		opts.Highlight = RowMark{Item: item}
		marked, err := Draw(foldablePage(), opts)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(plain.Marks, marked.Marks) {
			t.Errorf("section %d: the marks moved from %+v to %+v", item, plain.Marks, marked.Marks)
		}
		was, now := strings.Split(plain.Text, "\n"), strings.Split(marked.Text, "\n")
		for i := range was {
			if changed := was[i] != now[i]; changed != (now[i] == want) {
				t.Errorf("section %d: line %d went from %q to %q", item, i, was[i], now[i])
			}
		}
		opts.NoColor = false
		coloured, err := Draw(foldablePage(), opts)
		if err != nil {
			t.Fatal(err)
		}
		line := strings.Split(coloured.Text, "\n")[marked.Marks[nthTitle(marked.Marks, item)].Line]
		if ansi.Strip(line) != want || !strings.Contains(line, "48;") {
			t.Errorf("section %d is not drawn on a band across the pane: %q", item, line)
		}
	}
}

// nthTitle is where the mark of the nth heading is, counted from 1.
func nthTitle(marks []Mark, nth int) int {
	for i, m := range marks {
		if m.Row == TitleRow {
			if nth--; nth == 0 {
				return i
			}
		}
	}
	return -1
}

// A fold is how a host shows a page, and no part of what the page holds.
func TestAFoldChangesNoFormatButThePrettyOne(t *testing.T) {
	folds := &Folds{1: {Size: "2 rows"}}
	for _, format := range []Format{JSON, YAML, CSV, Markdown} {
		var whole, folded bytes.Buffer
		if err := Render(&whole, foldablePage(), Options{Format: format}); err != nil {
			continue // a format that draws no page draws none folded
		}
		if err := Render(&folded, foldablePage(), Options{Format: format, Folds: folds}); err != nil {
			t.Fatal(err)
		}
		if whole.String() != folded.String() {
			t.Errorf("%s holds\n%s\nand folded\n%s", format, whole.String(), folded.String())
		}
	}
}
