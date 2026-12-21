package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A column with nothing in any row is noise on a screen, and it is width a
// narrow terminal needs: `rta dashboard list` drew Profile, Section and With
// empty down all eight of its rows.

func tilesTable() view.Table {
	return view.Table{
		Columns: []view.Column{
			{Name: "Tile"}, {Name: "Profile"}, {Name: "Section", Kind: view.KindName},
			{Name: "Source"}, {Name: "Re-runs"}, {Name: "With"},
		},
		Rows: [][]string{
			{"sys.overview", "", "", "automatic", "every 5s", "—"},
			{"kv.overview", "", "", "automatic", "every 30s", ""},
		},
		Total: 2,
	}
}

func onScreen(t *testing.T, v view.View, opts Options) string {
	t.Helper()
	opts.Screen = true
	out, _ := renderWidth(t, v, opts)
	return out
}

func TestAColumnEmptyInEveryRowIsLeftOffAScreenAndNamed(t *testing.T) {
	for _, width := range []int{0, 80, 200} {
		out := onScreen(t, tilesTable(), Options{Width: width})
		for _, gone := range []string{"PROFILE", "SECTION", "WITH"} {
			if strings.Contains(out, gone) {
				t.Errorf("width %d: %s is empty in every row and was drawn:\n%s", width, gone, out)
			}
		}
		for _, kept := range []string{"TILE", "SOURCE", "RE-RUNS", "every 30s"} {
			if !strings.Contains(out, kept) {
				t.Errorf("width %d: %q was lost:\n%s", width, kept, out)
			}
		}
		if !strings.Contains(out, "3 columns hidden to fit: Profile (empty), Section (empty), With (empty)") {
			t.Errorf("width %d: the empty columns are not named:\n%s", width, out)
		}
	}
}

// One line names every column not drawn and marks the ones that had nothing in
// them, so that what was left out for the width and what was empty are not
// confused: the first is worth widening the terminal for, the second is not.
func TestTheEmptyColumnsAreToldApartFromTheOnesHiddenForWidth(t *testing.T) {
	tbl := tilesTable()
	tbl.Columns[3].Priority = 1
	tbl.Rows[0][3] = "automatic, one of several tiles named after the environment"
	out := onScreen(t, tbl, Options{Width: 34})
	if !strings.Contains(flat(out), "4 columns hidden to fit: Source, Profile (empty), Section (empty), With (empty)") {
		t.Errorf("the hidden columns are not named, or the empty ones not marked:\n%s", out)
	}
}

// The first column is the row's name, and the sorted one is the order the rows
// are in: neither is left out, whatever is in it. A table with no rows has no
// column that is empty for a reason worth saying, and keeps its headings.
func TestTheNameTheSortAndAnEmptyListKeepTheirColumns(t *testing.T) {
	tbl := tilesTable()
	for i := range tbl.Rows {
		tbl.Rows[i][0] = ""
	}
	out := onScreen(t, tbl, Options{Width: 120, Sorted: SortMark{Column: "Profile"}})
	if !strings.Contains(out, "TILE") || !strings.Contains(out, "PROFILE") {
		t.Errorf("the name column or the sorted one was left out:\n%s", out)
	}
	if !strings.Contains(out, "2 columns hidden to fit: Section (empty), With (empty)") {
		t.Errorf("the note names the wrong columns:\n%s", out)
	}

	none := tilesTable()
	none.Rows, none.Total = nil, 0
	if out := onScreen(t, none, Options{Width: 120}); !strings.Contains(out, "PROFILE") || strings.Contains(out, "hidden to fit") {
		t.Errorf("an empty list lost its headings:\n%s", out)
	}
}

// A page draws each table the way it draws one alone.
func TestATableOnAPageLeavesItsEmptyColumnsOff(t *testing.T) {
	page := view.Sections{Items: []view.Section{{Title: "Tiles", View: tilesTable()}}}
	out := onScreen(t, page, Options{Width: 120, Fill: true})
	if strings.Contains(out, "PROFILE") || !strings.Contains(out, "3 columns hidden to fit: Profile (empty), Section (empty), With (empty)") {
		t.Errorf("a page drew its table's empty columns:\n%s", out)
	}
}

// Off a screen nothing is left out: a pipe's grid is the one a script that
// reads columns by position was written against, and every machine format
// carries every column whatever the width.
func TestAPipeAndTheMachineFormatsKeepTheEmptyColumns(t *testing.T) {
	if out, _ := renderWidth(t, tilesTable(), Options{Width: 120}); !strings.Contains(out, "PROFILE") || strings.Contains(out, "hidden to fit") {
		t.Errorf("a pipe lost an empty column:\n%s", out)
	}
	for _, f := range []Format{JSON, YAML, CSV, Markdown} {
		var screen, pipe bytes.Buffer
		if err := Render(&screen, tilesTable(), Options{Format: f, NoColor: true, Width: 80, Screen: true}); err != nil {
			t.Fatal(err)
		}
		if err := Render(&pipe, tilesTable(), Options{Format: f, NoColor: true}); err != nil {
			t.Fatal(err)
		}
		if screen.String() != pipe.String() {
			t.Errorf("%s changed on a screen:\n%s\nwant:\n%s", f, screen.String(), pipe.String())
		}
		for _, want := range []string{"Profile", "Section", "With"} {
			if !strings.Contains(screen.String(), want) {
				t.Errorf("%s lost the %s column:\n%s", f, want, screen.String())
			}
		}
	}
}

func TestNoValueIsBlankOrTheDashForNone(t *testing.T) {
	for cell, want := range map[string]bool{"": true, "  ": true, "—": true, " — ": true, "-": false, "0": false, "none": false} {
		if got := NoValue(cell); got != want {
			t.Errorf("NoValue(%q) = %v, want %v", cell, got, want)
		}
	}
}

// The column a row is read by is kept when it says nothing, as the first one
// was before tables named it: a row whose title is blank is still read there,
// and an id that holds nothing in every row says no more than any other column.
func TestTheTitleColumnIsKeptWhenItIsEmpty(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "ID", Role: view.RoleID}, {Name: "Note", Role: view.RoleTitle}, {Name: "Tags"}},
		Rows:    [][]string{{"", "", "ops"}, {"", "", "home"}},
		Total:   2,
	}
	out := onScreen(t, tbl, Options{Width: 80})
	if !strings.Contains(out, "NOTE") {
		t.Errorf("the title column was left off:\n%s", out)
	}
	if !strings.Contains(out, "1 column hidden to fit: ID (empty)") {
		t.Errorf("the empty id column is not left off and named:\n%s", out)
	}
}
