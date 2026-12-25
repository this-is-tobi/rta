package cli

import (
	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/pkg/view"
)

func stripped(s string) string { return strings.TrimSpace(ansi.Strip(s)) }

// A host that scrolls a drawing keeps a table's heading on screen while its rows
// go under it, and finds a row's place in it to keep that in view: it has to be
// told where they are, by the drawing that put them there.

// drawnLine is the text of line n of a drawing, as it reads without colour.
func drawnLine(d Drawing, n int) string {
	lines := strings.Split(d.Text, "\n")
	if n < 0 || n >= len(lines) {
		return "<no such line>"
	}
	return stripped(lines[n])
}

func TestDrawMarksTheHeadingAndEachRowOfATable(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "id"}, {Name: "task"}}, Rows: [][]string{{"1", "one"}, {"2", "two"}, {"3", "three"}}}
	for _, color := range []bool{false, true} {
		d, err := Draw(tbl, Options{Format: Pretty, Width: 60, Screen: true, NoColor: !color, Cursor: true})
		if err != nil {
			t.Fatal(err)
		}
		want := []Mark{
			{Section: "", Row: -1, Line: 0, Lines: 1},
			{Section: "", Row: 0, Line: 1, Lines: 1},
			{Section: "", Row: 1, Line: 2, Lines: 1},
			{Section: "", Row: 2, Line: 3, Lines: 1},
		}
		if !reflect.DeepEqual(d.Marks, want) {
			t.Fatalf("color %v: marks %+v, want %+v\n%s", color, d.Marks, want, d.Text)
		}
		if got := drawnLine(d, 0); got != "ID  TASK" {
			t.Errorf("color %v: the heading mark is on %q", color, got)
		}
		for _, m := range d.Marks[1:] {
			if got := drawnLine(d, m.Line); !strings.HasPrefix(got, tbl.Rows[m.Row][0]) {
				t.Errorf("color %v: row %d's mark is on %q", color, m.Row, got)
			}
		}
	}
}

func TestDrawMarksEachListOfAPageByItsSectionKey(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{Title: "Lead", View: view.Text{Body: "said above\nthe tables"}},
		{Title: "Tree", View: view.Tree{Roots: []view.Node{{Label: "root", Children: []view.Node{{Label: "a"}, {Label: "b"}}}}}},
		{ID: "short", Title: "Short", View: view.Table{Columns: []view.Column{{Name: "id"}, {Name: "task"}}, Rows: [][]string{{"1", "one"}, {"2", "two"}}}},
		{Title: "Tall", View: view.Table{Columns: []view.Column{{Name: "id"}, {Name: "note"}}, Rows: [][]string{{"1", "a"}, {"2", "c"}}}},
	}}
	for _, color := range []bool{false, true} {
		d, err := Draw(page, Options{Format: Pretty, Width: 60, Screen: true, NoColor: !color, Cursor: true})
		if err != nil {
			t.Fatal(err)
		}
		// The key a page's table is walked and sorted by: the id where there
		// is one, the title where there is none.
		want := []Mark{
			{Section: "Tree", Row: 0, Line: 5, Lines: 1},
			{Section: "Tree", Row: 1, Line: 6, Lines: 1},
			{Section: "Tree", Row: 2, Line: 7, Lines: 1},
			{Section: "short", Row: -1, Line: 10, Lines: 1},
			{Section: "short", Row: 0, Line: 11, Lines: 1},
			{Section: "short", Row: 1, Line: 12, Lines: 1},
			{Section: "Tall", Row: -1, Line: 15, Lines: 1},
			{Section: "Tall", Row: 0, Line: 16, Lines: 1},
			{Section: "Tall", Row: 1, Line: 17, Lines: 1},
		}
		if !reflect.DeepEqual(d.Marks, want) {
			t.Fatalf("color %v: marks %+v, want %+v\n%s", color, d.Marks, want, d.Text)
		}
		for line, text := range map[int]string{10: "ID  TASK", 12: "2   two", 15: "ID  NOTE", 17: "2   c"} {
			if got := drawnLine(d, line); got != text {
				t.Errorf("color %v: line %d reads %q, want %q", color, line, got, text)
			}
		}
	}
}

// A table is marked by the path of the sections it sits in, so that a page
// holding a table in a page does not name it by a key a table of its own may
// carry: a host reads the first table of a key.
func TestDrawKeysATableInANestedPageByItsPath(t *testing.T) {
	grid := view.Table{Columns: []view.Column{{Name: "id"}}, Rows: [][]string{{"1"}}}
	page := view.Sections{Items: []view.Section{
		{ID: "outer", Title: "Outer", View: view.Sections{Items: []view.Section{{ID: "rows", Title: "Rows", View: grid}}}},
		{ID: "rows", Title: "Rows", View: grid},
	}}
	d, err := Draw(page, Options{Format: Pretty, Width: 60, Screen: true, NoColor: true})
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, m := range d.Marks {
		if m.Row == -1 {
			keys = append(keys, m.Section)
		}
	}
	if !reflect.DeepEqual(keys, []string{"outer/rows", "rows"}) {
		t.Errorf("the tables are keyed %v from %+v\n%s", keys, d.Marks, d.Text)
	}
}

func TestDrawMarksAWrappedRowByAllItsLines(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "id"}, {Name: "note"}}, Rows: [][]string{{"1", "a\nb"}, {"2", "c"}, {"3", "d\ne\nf"}}}
	d, err := Draw(tbl, Options{Format: Pretty, Width: 60, Screen: true, NoColor: true, Cursor: true, Wrap: true})
	if err != nil {
		t.Fatal(err)
	}
	// The rules between the rows are part of no row.
	want := []Mark{
		{Row: -1, Line: 0, Lines: 1},
		{Row: 0, Line: 1, Lines: 2},
		{Row: 1, Line: 4, Lines: 1},
		{Row: 2, Line: 6, Lines: 3},
	}
	if !reflect.DeepEqual(d.Marks, want) {
		t.Fatalf("marks %+v, want %+v\n%s", d.Marks, want, d.Text)
	}
	for line, text := range map[int]string{2: "b", 3: "────────", 4: "2   c", 5: "────────", 8: "f"} {
		if got := drawnLine(d, line); !strings.HasSuffix(got, text) {
			t.Errorf("line %d reads %q, want it to end %q\n%s", line, got, text, d.Text)
		}
	}
}

// The same rows drawn a row to a line are marked by that one line: a cursor
// that stepped over a wrapped row's lines would now land between rows.
func TestDrawMarksARowJoinedToALineByThatLine(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "id"}, {Name: "note"}}, Rows: [][]string{{"1", "a\nb"}, {"2", "c"}, {"3", "d\ne\nf"}}}
	d, err := Draw(tbl, Options{Format: Pretty, Width: 60, Screen: true, NoColor: true, Cursor: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []Mark{
		{Row: -1, Line: 0, Lines: 1},
		{Row: 0, Line: 1, Lines: 1},
		{Row: 1, Line: 2, Lines: 1},
		{Row: 2, Line: 3, Lines: 1},
	}
	if !reflect.DeepEqual(d.Marks, want) {
		t.Fatalf("marks %+v, want %+v\n%s", d.Marks, want, d.Text)
	}
	if got := drawnLine(d, 3); !strings.HasSuffix(got, "d · e · f") {
		t.Errorf("the last row reads %q\n%s", got, d.Text)
	}
}

// A list too narrow for its grid is a block of lines a row, and each block is
// a row's mark: its first line is the record's name, which is what a host
// keeps over the pane while the block's fields, wrapped here, scroll under it.
func TestDrawMarksEachRecordOfATableDrawnAsRecords(t *testing.T) {
	for _, color := range []bool{false, true} {
		d, err := Draw(findingsTable(), Options{Format: Pretty, Width: 60, Screen: true, NoColor: !color, Cursor: true, Wrap: true})
		if err != nil {
			t.Fatal(err)
		}
		want := []Mark{
			{Row: 0, Line: 0, Lines: 8},
			{Row: 1, Line: 9, Lines: 8},
		}
		if !reflect.DeepEqual(d.Marks, want) {
			t.Fatalf("color %v: marks %+v, want %+v\n%s", color, d.Marks, want, d.Text)
		}
		for _, m := range d.Marks {
			name := findingsTable().Rows[m.Row][0]
			if got := drawnLine(d, m.Line); got != name {
				t.Errorf("color %v: record %d's mark is on %q, want its name %q", color, m.Row, got, name)
			}
			if last := drawnLine(d, m.Line+m.Lines-1); !strings.HasPrefix(last, "https://osv.dev/") {
				t.Errorf("color %v: record %d ends on %q, not its last field", color, m.Row, last)
			}
		}
	}
}

// A table with nothing to draw rows of leaves no mark: there is nothing of it
// to keep in view and nothing for its heading to stay over.
func TestDrawMarksNothingForATableWithoutRows(t *testing.T) {
	bare := view.Table{Columns: []view.Column{{Name: "id"}}}
	said := view.Table{Columns: []view.Column{{Name: "id"}}, Empty: "nothing is locked"}
	for name, v := range map[string]view.View{
		"headings over no rows": bare,
		"a sentence in place":   said,
		"on a page":             view.Sections{Items: []view.Section{{ID: "locks", Title: "Locks", View: said}}},
	} {
		d, err := Draw(v, Options{Format: Pretty, Width: 60, Screen: true, NoColor: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Marks) != 0 {
			t.Errorf("%s: marks %+v\n%s", name, d.Marks, d.Text)
		}
	}
}

// Where a row is does not depend on which row is highlighted: the gutter before
// every row is there whether the cursor is on it or not, and neither the band
// nor the marker takes a line. A host that found the cursor's row from the
// drawing with the cursor on it would draw the answer again at every step of it.
func TestWhereTheRowsAreDoesNotDependOnTheHighlightedRow(t *testing.T) {
	wrapped := view.Table{Columns: []view.Column{{Name: "id"}, {Name: "note"}}, Rows: [][]string{{"1", "a\nb"}, {"2", "c"}, {"3", "d\ne\nf"}}}
	pages := map[string]struct {
		v       view.View
		section string
		rows    int
	}{
		"a grid":            {wrapped, "", 3},
		"records":           {findingsTable(), "", 2},
		"records of a word": {longNamed(), "", 2},
		"a grid of a page":  {view.Sections{Items: []view.Section{{Title: "Lead", View: view.Text{Body: "above"}}, {ID: "rows", Title: "Rows", View: wrapped}}}, "rows", 3},
		"records of a page": {view.Sections{Items: []view.Section{{Title: "Lead", View: view.Text{Body: "above"}}, {ID: "rows", Title: "Rows", View: findingsTable()}}}, "rows", 2},
	}
	for name, c := range pages {
		for _, color := range []bool{false, true} {
			base := Options{Format: Pretty, Width: 60, Screen: true, NoColor: !color, Cursor: true}
			plain, err := Draw(c.v, base)
			if err != nil {
				t.Fatal(err)
			}
			for row := 1; row <= c.rows; row++ {
				marked := base
				marked.Highlight = RowMark{Section: c.section, Row: row}
				d, err := Draw(c.v, marked)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(d.Marks, plain.Marks) {
					t.Errorf("%s, color %v: with row %d highlighted the marks are %+v, and with none %+v", name, color, row, d.Marks, plain.Marks)
				}
				if got, want := strings.Count(d.Text, "\n"), strings.Count(plain.Text, "\n"); got != want {
					t.Errorf("%s, color %v: with row %d highlighted the drawing has %d lines, and with none %d", name, color, row, got, want)
				}
				if d.Text == plain.Text {
					t.Errorf("%s, color %v: highlighting row %d changed nothing, so this proves nothing", name, color, row)
				}
			}
		}
	}
}

// longNamed is rows whose names are one word that no line of sixty cells holds.
func longNamed() view.Table {
	t := findingsTable()
	for i := range t.Rows {
		t.Rows[i] = slices.Clone(t.Rows[i])
		t.Rows[i][0] = strings.Repeat("deploy-orbit-api-", 4) + t.Rows[i][0]
	}
	return t
}

// The marker is beside the name of the record it is on, also where the name goes on
// to a line of its own under the marker's: it was drawn twice on a line above it, with
// nothing beside it.
func TestTheMarkerIsBesideANameOfOneLongWord(t *testing.T) {
	for _, color := range []bool{false, true} {
		o := Options{Format: Pretty, Width: 60, Screen: true, NoColor: !color, Cursor: true, Wrap: true, Highlight: RowMark{Row: 2}}
		d, err := Draw(longNamed(), o)
		if err != nil {
			t.Fatal(err)
		}
		if got := drawnLine(d, d.Marks[1].Line); !strings.HasPrefix(got, "▸   deploy-orbit-api-") {
			t.Errorf("color %v: the record under the cursor opens on %q\n%s", color, got, d.Text)
		}
		if n := strings.Count(d.Text, "▸"); n != 1 {
			t.Errorf("color %v: %d markers are drawn\n%s", color, n, d.Text)
		}
	}
}

// Render is Draw and a write: one way of drawing, so that what a host measures
// is what a command prints.
func TestRenderWritesWhatDrawDraws(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "rows", Title: "Rows", View: view.Table{Columns: []view.Column{{Name: "id"}, {Name: "note"}}, Rows: [][]string{{"1", "a\nb"}, {"2", "c"}}}},
	}}
	opts := Options{Format: Pretty, Width: 60, Screen: true, NoColor: true, Cursor: true}
	d, err := Draw(page, opts)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Render(&out, page, opts); err != nil {
		t.Fatal(err)
	}
	if out.String() != d.Text {
		t.Errorf("Render wrote\n%q\nand Draw drew\n%q", out.String(), d.Text)
	}
}

// A host that cuts a tile at the lines its box holds says what is under the cut,
// so a tile's drawing says where each line of a page of facts is and where the
// warnings are, beside the rows of its tables, and where the headings of its parts
// are, which say nothing where nothing is drawn under them. Only a tile's: a page is
// read by the tables in it, and a mark that is no table's would be one more to step
// over.
func TestATilesDrawingMarksItsLinesAndItsWarnings(t *testing.T) {
	facts := view.KeyValue{
		Pairs:    []view.Pair{{Key: "host", Value: "laptop.example"}, {Key: "cert", Value: "-----BEGIN\nabc\nEND-----"}, {Key: "load", Value: "38%"}},
		Warnings: []view.Error{{Code: "x.partial", Message: "one disk was not read"}, {Code: "x.partial", Message: "nor another"}},
	}
	rows := view.Table{Columns: []view.Column{{Name: "id"}}, Rows: [][]string{{"1"}, {"2"}, {"3"}},
		Warnings: []view.Error{{Code: "x.partial", Message: "one row was not read"}}}
	page := view.Sections{
		Items:    []view.Section{{ID: "facts", Title: "Facts", View: facts}, {ID: "note", Title: "Note", View: view.Text{Body: "said"}}, {ID: "rows", Title: "Rows", View: rows}},
		Warnings: []view.Error{{Code: "x.partial", Message: "a section is missing"}},
	}
	opts := tileOpts(60)
	d, err := Draw(page, opts)
	if err != nil {
		t.Fatal(err)
	}
	want := []Mark{
		{Section: "facts", Row: TitleRow, Line: 0, Lines: 1},
		{Section: "facts", Row: 0, Line: 1, Lines: 1},
		{Section: "facts", Row: 1, Line: 2, Lines: 3},
		{Section: "facts", Row: 2, Line: 5, Lines: 1},
		{Section: "facts", Row: WarningsRow, Line: 6, Lines: 2},
		{Section: "note", Row: TitleRow, Line: 9, Lines: 1},
		{Section: "rows", Row: TitleRow, Line: 12, Lines: 1},
		{Section: "rows", Row: HeadingRow, Line: 13, Lines: 1},
		{Section: "rows", Row: 0, Line: 14, Lines: 1},
		{Section: "rows", Row: 1, Line: 15, Lines: 1},
		{Section: "rows", Row: 2, Line: 16, Lines: 1},
		{Section: "rows", Row: WarningsRow, Line: 17, Lines: 1},
		{Section: "", Row: WarningsRow, Line: 19, Lines: 1},
	}
	if !reflect.DeepEqual(d.Marks, want) {
		t.Fatalf("marks %+v, want %+v\n%s", d.Marks, want, d.Text)
	}

	inner := view.Sections{Items: []view.Section{{ID: "note", Title: "Note", View: view.Text{Body: "said"}}}}
	nested, err := Draw(view.Sections{Items: []view.Section{{ID: "page", Title: "Page", View: inner}}}, opts)
	if want := []Mark{{Section: "page", Row: TitleRow, Line: 0, Lines: 1}, {Section: "page/note", Row: TitleRow, Line: 1, Lines: 1}}; err != nil || !reflect.DeepEqual(nested.Marks, want) {
		t.Errorf("a page in a page is marked %+v (%v), want %+v", nested.Marks, err, want)
	}

	// Rows past the bound are not drawn, and neither is what follows them.
	opts.MaxRows = 2
	bounded, err := Draw(rows, opts)
	if err != nil {
		t.Fatal(err)
	}
	if want := want[4:7]; len(bounded.Marks) != len(want) || bounded.Marks[2].Row != 1 {
		t.Errorf("a list bounded at two rows is marked %+v", bounded.Marks)
	}

	opts.Tile, opts.MaxRows = false, 0
	asPage, err := Draw(page, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range asPage.Marks {
		if m.Section != "rows" || m.Row == WarningsRow {
			t.Errorf("a page's drawing holds a mark that is no table's: %+v", m)
		}
	}
}

// How much of a list was sent is said under its rows, and a host that cuts a tile
// says that on its last line: it has to know which line to leave out.
func TestATilesDrawingMarksTheLineThatCountsItsRows(t *testing.T) {
	list := view.Table{Columns: []view.Column{{Name: "id"}}, Rows: [][]string{{"1"}, {"2"}},
		Warnings: []view.Error{{Code: "x.partial", Message: "one row was not read"}}}
	counted, goesOn, both := list, list, list
	counted.Total, both.Total = 40, 40
	goesOn.Page, both.Page = &view.Cursor{Next: "2"}, &view.Cursor{Next: "2"}
	for text, tbl := range map[string]view.Table{"2 of 40 rows": counted, "more rows after 2": goesOn, "2 of 40 rows · more rows after 2": both} {
		page := view.Sections{Items: []view.Section{{ID: "rows", Title: "Rows", View: tbl}}}
		for section, v := range map[string]view.View{"": tbl, "rows": page} {
			opts := tileOpts(60)
			d, err := Draw(v, opts)
			if err != nil {
				t.Fatal(err)
			}
			at := len(d.Marks) - 2
			if at < 0 || d.Marks[at].Row != CountRow || d.Marks[at].Section != section || d.Marks[at].Lines != 1 {
				t.Fatalf("%q in section %q: the marks are %+v, want the count's before the warnings'", text, section, d.Marks)
			}
			if got := drawnLine(d, d.Marks[at].Line); got != text {
				t.Errorf("the count is marked on %q, want it on %q", got, text)
			}
			opts.Tile = false
			if d, err = Draw(v, opts); err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(d.Marks, func(m Mark) bool { return m.Row == CountRow }) {
				t.Errorf("%q: a page's drawing marks the count: %+v", text, d.Marks)
			}
		}
	}
	d, err := Draw(list, tileOpts(60))
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(d.Marks, func(m Mark) bool { return m.Row == CountRow }) {
		t.Errorf("a list that was sent whole has a count: %+v", d.Marks)
	}
}
