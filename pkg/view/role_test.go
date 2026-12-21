package view

import (
	"slices"
	"strings"
	"testing"
)

func TestTheTitleColumnIsTheDeclaredOneElseTheFirstThatIsNotAnID(t *testing.T) {
	for _, tc := range []struct {
		name string
		cols []Column
		want int
	}{
		{"nothing declared names the row by its first column", []Column{{Name: "pod"}, {Name: "ready"}}, 0},
		{"a declared title wins over the first column", []Column{{Name: "id", Role: RoleID}, {Name: "note", Role: RoleTitle}, {Name: "age"}}, 1},
		{"a title in the last place is still the title", []Column{{Name: "a"}, {Name: "b"}, {Name: "c", Role: RoleTitle}}, 2},
		{"an id up front is not the name of the row", []Column{{Name: "id", Role: RoleID}, {Name: "note"}, {Name: "age"}}, 1},
		{"every column an id falls back to the first", []Column{{Name: "a", Role: RoleID}, {Name: "b", Role: RoleID}}, 0},
		{"two titles are the first one", []Column{{Name: "a"}, {Name: "b", Role: RoleTitle}, {Name: "c", Role: RoleTitle}}, 1},
		{"no columns at all is zero", nil, 0},
	} {
		if got := (Table{Columns: tc.cols}).TitleColumn(); got != tc.want {
			t.Errorf("%s: TitleColumn = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// The rule a table written before roles existed was held to: every column with
// a priority is in the order, the highest first and the rightmost among equals,
// and column 0 is not in it. Kept as a copy so a change to DropOrder cannot
// move it along with its own expectations.
func dropOrderBeforeRoles(t Table) []int {
	var order []int
	for i := len(t.Columns) - 1; i > 0; i-- {
		if t.Columns[i].Priority > 0 {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return t.Columns[b].Priority - t.Columns[a].Priority })
	return order
}

func TestATableThatDeclaresNoRolesDropsExactlyAsItAlwaysDid(t *testing.T) {
	for _, cols := range [][]Column{
		nil,
		{{Name: "a"}},
		{{Name: "a", Priority: 7}},
		{{Name: "a"}, {Name: "b", Priority: 1}},
		{{Name: "a", Priority: 2}, {Name: "b", Priority: 2}, {Name: "c", Priority: 2}},
		{{Name: "a"}, {Name: "b", Priority: 3}, {Name: "c"}, {Name: "d", Priority: 3}, {Name: "e", Priority: 1}, {Name: "f", Priority: -2}},
		{{Name: "a", Kind: KindNumber, Priority: 9}, {Name: "b", Kind: KindStatus, Priority: 4}, {Name: "c", Kind: KindBytes, Priority: 4}},
	} {
		tbl := Table{Columns: cols}
		if got, want := tbl.DropOrder(), dropOrderBeforeRoles(tbl); !slices.Equal(got, want) {
			t.Errorf("DropOrder over %v = %v, want %v", cols, got, want)
		}
	}
}

func TestADeclaredTitleIsNeverInTheDropOrderAndColumnZeroIsWhenItIsNotTheTitle(t *testing.T) {
	tbl := Table{Columns: []Column{
		{Name: "when", Priority: 2},
		{Name: "what", Role: RoleTitle, Priority: 5},
		{Name: "who", Priority: 1},
		{Name: "how", Priority: 2},
	}}
	if got, want := tbl.DropOrder(), []int{3, 0, 2}; !slices.Equal(got, want) {
		t.Errorf("DropOrder = %v, want %v: the title is kept even with a priority, and column 0 goes when it is not the title", got, want)
	}
}

func TestAnIDWithNoPriorityStaysOutOfTheDropOrderAndOneWithAPriorityGoesInIt(t *testing.T) {
	tbl := Table{Columns: []Column{
		{Name: "id", Role: RoleID},
		{Name: "note", Role: RoleTitle},
		{Name: "tags", Priority: 2},
	}}
	if got, want := tbl.DropOrder(), []int{2}; !slices.Equal(got, want) {
		t.Errorf("DropOrder = %v, want %v: a declared id with no priority is never given up for width", got, want)
	}
	tbl.Columns[0].Priority = 1
	if got, want := tbl.DropOrder(), []int{2, 0}; !slices.Equal(got, want) {
		t.Errorf("DropOrder = %v, want %v", got, want)
	}
}

// MapStrings rebuilds every column, and a role it forgot to copy would put a
// table back to naming its rows by column 0 on every path that cleans first.
func TestARoleIsKeptWhenAViewsStringsAreMapped(t *testing.T) {
	in := Table{Columns: []Column{{Name: "id", Role: RoleID}, {Name: "note", Role: RoleTitle}}}
	out := MapStrings(in, func(s string) string { return s + "!" }).(Table)
	if out.Columns[0].Role != RoleID || out.Columns[1].Role != RoleTitle {
		t.Errorf("MapStrings made %#v", out.Columns)
	}
}

// A role is about a screen's width and heading, the way Priority is, so a
// program reading the table, json, yaml, csv or an agent over MCP, never sees
// it. It stays on the contract and on the plugin wire.
func TestAColumnsRoleIsNotEncoded(t *testing.T) {
	tbl := Table{
		Columns: []Column{{Name: "id", Role: RoleID}, {Name: "note", Role: RoleTitle}},
		Rows:    [][]string{{"1", "a"}},
	}
	raw, err := Marshal(Envelope{View: tbl})
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"role", `"title"`} {
		if strings.Contains(string(raw), word) {
			t.Errorf("the encoding carries a column's role (%s): %s", word, raw)
		}
	}
	m, err := ToMap(tbl)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range m["columns"].([]any) {
		if _, ok := c.(map[string]any)["role"]; ok {
			t.Errorf("ToMap carries a column's role: %v", c)
		}
	}
}
