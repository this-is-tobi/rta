package cli

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A host that moves a highlight over a list draws the row it comes to and not the
// list: what it puts together has to be what Draw draws with that highlight, to the
// byte, or the screen says something else than the drawing does.

// steppedTo is d, a drawing with no highlight, with the one on at in it.
func steppedTo(d Drawing, at RowMark) string {
	part, mark, ok := d.Highlighted(at)
	if !ok {
		return d.Text
	}
	lines := strings.SplitAfter(d.Text, "\n")
	return strings.Join(lines[:mark.Line], "") + part.Text + strings.Join(lines[mark.Line+mark.Lines:], "")
}

// checkSteps holds every highlight of v under o, and one past the last row of each
// table, to the drawing Draw makes with it. It says how many of them were drawn.
func checkSteps(t *testing.T, name string, v view.View, o Options) (highlighted int) {
	t.Helper()
	plain, err := Draw(v, o)
	if err != nil {
		t.Fatal(err)
	}
	steps := map[RowMark]bool{}
	headings := 0
	for _, m := range plain.Marks {
		switch {
		case m.Row >= 0:
			steps[RowMark{Section: m.Section, Row: m.Row + 1}], steps[RowMark{Section: m.Section, Row: m.Row + 2}] = true, true
		case m.Row == TitleRow && o.Folds != nil: // a tile marks them too, and nothing walks it
			headings++
			steps[RowMark{Item: headings}] = true
		}
	}
	for at := range steps {
		o.Highlight = at
		whole, err := Draw(v, o)
		if err != nil {
			t.Fatal(err)
		}
		if got := steppedTo(plain, at); got != whole.Text {
			t.Fatalf("%s, highlight %+v: put together\n%s\nand drawn whole\n%s", name, at, got, whole.Text)
		}
		if part, mark, ok := plain.Highlighted(at); ok {
			highlighted++
			if len(part.Marks) != 1 || part.Marks[0].Row != mark.Row || part.Marks[0].Lines != mark.Lines {
				t.Fatalf("%s, highlight %+v: drew %+v for the lines at %+v", name, at, part.Marks, mark)
			}
		} else if whole.Text != plain.Text {
			t.Fatalf("%s: nothing to draw again for %+v, which changes the drawing", name, at)
		}
	}
	return highlighted
}

func TestARowDrawnAgainUnderTheHighlightIsTheRowDrawWouldDraw(t *testing.T) {
	const answers = 150
	highlighted, records, bars, wrapped := 0, 0, 0, 0
	for seed := range uint64(answers) {
		r := viewtest.Rand(seed)
		v := viewtest.Answer(r, 8)
		o := Options{
			Format: Pretty, Screen: true, Cursor: r.IntN(5) > 0, KeepGrid: r.IntN(3) == 0, Width: 20 + r.IntN(40+140*r.IntN(2)),
			NoColor: r.IntN(3) == 0, ASCII: r.IntN(3) == 0, Wrap: r.IntN(3) == 0, Wide: r.IntN(12) == 0,
			Tile: r.IntN(12) == 0, HiddenHint: "C picks columns",
		}
		if r.IntN(12) == 0 {
			o.Width = 0
		}
		if r.IntN(12) == 0 {
			o.MaxRows = 3
		}
		if tbl, ok := v.(view.Table); ok {
			o.Sorted = SortMark{Column: tbl.Columns[0].Name, Desc: r.IntN(2) == 0}
			if plan := Fit(tbl, o); plan.Layout == LayoutRecords {
				records++
			} else if plan.Bars {
				bars++
			}
		} else if r.IntN(2) == 0 {
			o.Folds = &Folds{r.IntN(3): {Size: "12 rows", State: "2 failing"}}
		}
		if o.Wrap {
			wrapped++
		}
		highlighted += checkSteps(t, fmt.Sprintf("seed %d, %+v", seed, o), v, o)
	}
	if highlighted < 4*answers || records < 5 || bars < 3 || wrapped < answers/5 {
		t.Errorf("%d rows highlighted, %d lists of records, %d with bars and %d wrapped: the answers prove little", highlighted, records, bars, wrapped)
	}
}

// What a row alone would not be drawn as: a value is cut beside the ones it is
// alike with, a bar's number is padded to the widest of its column, and the last
// line of a row that ends on a blank one is there once it is highlighted.
func TestARowDrawnAgainIsDrawnBesideTheOthers(t *testing.T) {
	paths := view.Table{Columns: []view.Column{{Name: "Path"}, {Name: "Note"}}}
	for _, service := range []string{"billing", "orbit", "relay", "session"} {
		paths.Rows = append(paths.Rows, []string{"platform/services/" + service + "/internal/v2/session_handler_test.go", "one of four files of a name"})
	}
	pods := view.Table{
		Columns: []view.Column{{Name: "Pod"}, {Name: "CPU", Kind: view.KindUsage}},
		Rows:    [][]string{{"web-0", "7%"}, {"web-1", "100%"}, {"web-2", "-"}},
	}
	notes := view.Table{Columns: []view.Column{{Name: "id"}, {Name: "note"}}, Rows: [][]string{{"1", "a"}, {"2", "b\nc\n"}}}
	for name, c := range map[string]struct {
		v view.View
		o Options
	}{
		"values told apart":     {paths, Options{Width: 60}},
		"bars":                  {pods, Options{Width: 80}},
		"a last line of spaces": {notes, Options{Width: 80, Wrap: true}},
		"records":               {findingsTable(), Options{Width: 60, Wrap: true}},
		"records of a line":     {findingsTable(), Options{Width: 60}},
	} {
		for _, noColor := range []bool{false, true} {
			o := c.o
			o.Format, o.Screen, o.Cursor, o.NoColor = Pretty, true, true, noColor
			if n := checkSteps(t, name, c.v, o); n < 2 {
				t.Errorf("%s, no colour %v: %d rows were drawn again", name, noColor, n)
			}
			page := view.Sections{Items: []view.Section{{ID: "lead", Title: "Lead", View: view.Text{Body: "above"}}, {ID: "rows", Title: "Rows", View: c.v}}}
			checkSteps(t, name+", on a page", page, o)
		}
	}
}

// The table a highlight reaches is the first of its key among the page's own, and
// not one that a page inside it holds under a path spelled the same.
func TestOnlyTheTableAHighlightReachesIsDrawnAgain(t *testing.T) {
	list := func(row string) view.Table {
		return view.Table{Columns: []view.Column{{Name: "name"}}, Rows: [][]string{{row}, {row + " again"}}}
	}
	page := view.Sections{Items: []view.Section{
		{ID: "outer", Title: "Outer", View: view.Sections{Items: []view.Section{{ID: "rows", Title: "Rows", View: list("nested")}}}},
		{ID: "outer/rows", Title: "Own", View: list("own")},
		{ID: "outer/rows", Title: "Second", View: list("second")},
	}}
	o := Options{Format: Pretty, Screen: true, Cursor: true, Width: 60}
	checkSteps(t, "a page", page, o)
	d, err := Draw(page, o)
	if err != nil {
		t.Fatal(err)
	}
	if part, _, ok := d.Highlighted(RowMark{Section: "outer/rows", Row: 1}); !ok || !strings.Contains(stripped(part.Text), "own") {
		t.Errorf("the row drawn again is %q, want the page's own", stripped(part.Text))
	}
}

// A drawing asked for what it does not hold draws nothing, rather than another row.
func TestNothingIsDrawnAgainForAHighlightOnNoRow(t *testing.T) {
	d, err := Draw(findingsTable(), Options{Format: Pretty, Screen: true, Cursor: true, Width: 200})
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []RowMark{{}, {Row: 3}, {Row: -1}, {Section: "elsewhere", Row: 1}, {Item: 1}} {
		if part, mark, ok := d.Highlighted(at); ok || !reflect.DeepEqual(part, Drawing{}) || mark != (Mark{}) {
			t.Errorf("%+v: drew %q at %+v", at, part.Text, mark)
		}
	}
	if _, _, ok := (Drawing{}).Highlighted(RowMark{Row: 1}); ok {
		t.Error("a drawing of nothing drew a row")
	}
}
