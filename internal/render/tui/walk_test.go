package tui

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

func rowsOf(n int) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "ID"}, {Name: "Name"}}}
	for i := range n {
		t.Rows = append(t.Rows, []string{string(rune('1' + i)), "x"})
	}
	t.Total = n
	return t
}

func sectionKeys(tables []rowCursor) []string {
	var out []string
	for _, t := range tables {
		out = append(out, t.section)
	}
	return out
}

func TestAResultTableIsWalkedAsToday(t *testing.T) {
	got := walkedTables(rowsOf(2), nil)
	if len(got) != 1 || got[0].at != -1 || got[0].section != "" || len(got[0].table.Rows) != 2 {
		t.Fatalf("a table result walked as %+v, want itself at -1", got)
	}
}

// A page with one table is the grant roster's shape, walked before any action
// named a section, and it stays walked whatever its actions name.
func TestAPageWithOneTableIsWalkedWhateverIsNamed(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "summary", Title: "Summary", View: view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "ok"}}}},
		{ID: "list", Title: "List", View: rowsOf(2)},
	}}
	got := walkedTables(page, nil)
	if len(got) != 1 || got[0].section != "list" || got[0].title != "List" || got[0].at != 1 {
		t.Fatalf("a page of one table walked as %+v, want its list at 1", got)
	}
}

func TestAPageOfSeveralTablesWalksOnlyTheNamedOnesInPageOrder(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "a", Title: "A", View: rowsOf(1)},
		{ID: "b", Title: "B", View: rowsOf(1)},
		{ID: "c", Title: "C", View: rowsOf(1)},
	}}
	got := sectionKeys(walkedTables(page, map[string]bool{"c": true, "a": true}))
	if len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Fatalf("walked %v, want [a c]", got)
	}
}

// fs.usage's detail page is two tables and names neither: it was not walked
// before a section could be named, and it is not now.
func TestAPageOfSeveralTablesNamingNoneIsNotWalked(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "a", Title: "A", View: rowsOf(1)},
		{ID: "b", Title: "B", View: rowsOf(1)},
	}}
	if got := walkedTables(page, nil); len(got) != 0 {
		t.Fatalf("walked %v, want none", sectionKeys(got))
	}
}

func TestTheFlatIndexCrossesTables(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "a", Title: "A", View: rowsOf(2)},
		{ID: "gap", Title: "Gap", View: rowsOf(0)},
		{ID: "c", Title: "C", View: rowsOf(3)},
	}}
	tables := walkedTables(page, map[string]bool{"a": true, "gap": true, "c": true})
	if n := walkedRowCount(tables); n != 5 {
		t.Fatalf("walkedRowCount = %d, want 5", n)
	}
	if at, ok := cursorAt(tables, 2); !ok || at.section != "c" || at.row != 0 {
		t.Errorf("cursorAt(2) = %+v %v, want c's row 0", at, ok)
	}
	if at, ok := cursorAt(tables, 1); !ok || at.section != "a" || at.row != 1 {
		t.Errorf("cursorAt(1) = %+v %v, want a's row 1", at, ok)
	}
	if _, ok := cursorAt(tables, 5); ok {
		t.Error("cursorAt(5) found a row past the last")
	}
	if i := flatIndex(tables, "c", 1); i != 3 {
		t.Errorf("flatIndex(c, 1) = %d, want 3", i)
	}
}
