package cli

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/pkg/view"
)

// keepOpts is a pane width cells wide that lists rows and can show one whole.
func keepOpts(width int) Options {
	return Options{Format: Pretty, NoColor: true, Screen: true, Width: width, Cursor: true, KeepGrid: true}
}

// What a list that stays a list shows at any width is the title and the front
// of one ranking, so a wider pane shows what a narrower one did and more, and
// it names what it left off.
func TestAKeptGridGivesColumnsUpInTheOrderOfTheRanking(t *testing.T) {
	tbl := ranked()
	keep := slices.Clone(rankedGoes)
	slices.Reverse(keep)
	before, fewest := 0, len(tbl.Columns)
	for width := 26; width <= 160; width++ {
		p := Fit(tbl, keepOpts(width))
		if p.Layout != LayoutGrid {
			t.Fatalf("%d cells: the list is drawn as records", width)
		}
		shown := namesOf(tbl, p)
		if !slices.Contains(shown, "Service") {
			t.Fatalf("%d cells: the title is gone: %v", width, shown)
		}
		for _, name := range shown {
			if name != "Service" && !slices.Contains(keep[:len(shown)-1], name) {
				t.Errorf("%d cells: shows %v, which is not the title and the first %d of %v", width, shown, len(shown)-1, keep)
				break
			}
		}
		for _, c := range tbl.Columns {
			hidden := slices.ContainsFunc(p.Hidden, func(h HiddenColumn) bool { return h.Name == c.Name })
			if hidden == slices.Contains(shown, c.Name) {
				t.Errorf("%d cells: %s is drawn %v and said hidden %v", width, c.Name, !hidden, hidden)
			}
		}
		if len(shown) < before {
			t.Errorf("%d cells shows %d columns and %d cells showed %d", width, len(shown), width-1, before)
		}
		before, fewest = len(shown), min(fewest, len(shown))
	}
	if before != len(tbl.Columns) || fewest > 2 {
		t.Errorf("from %d columns to %d of %d: the ranking was never walked to its end", fewest, before, len(tbl.Columns))
	}
}

// Every table a page turns into records at some width is a grid there when it
// is kept one, no wider than the pane, and no column of it is lost by a cell
// more of width.
func TestAListIsKeptAGridWhereAPageIsRecords(t *testing.T) {
	records := 0
	for name, tbl := range map[string]view.Table{
		"findings": findingsTable(), "deploys": deploysTable(12), "ranked deploys": rankedDeploys(),
		"pods": podTable(), "commits": commitsTable(), "ranked": ranked(),
	} {
		var before Plan
		for width := 30; width <= 200; width++ {
			o := keepOpts(width)
			p := Fit(tbl, o)
			if p.Layout != LayoutGrid {
				t.Fatalf("%s at %d is records", name, width)
			}
			if spread := spanOfPlan(p); spread > width {
				t.Errorf("%s at %d is %d wide", name, width, spread)
			}
			for _, c := range before.Cols {
				if !slices.ContainsFunc(p.Cols, func(d PlacedColumn) bool { return d.Index == c.Index }) {
					t.Errorf("%s: %s is shown at %d and not at %d", name, tbl.Columns[c.Index].Name, width-1, width)
				}
			}
			before = p
			if o.KeepGrid = false; Fit(tbl, o).Layout == LayoutRecords {
				records++
			}
		}
	}
	if records == 0 {
		t.Error("no table here is records at any width, so the grids prove nothing")
	}
}

func spanOfPlan(p Plan) int {
	span := p.Lead
	for n, c := range p.Cols {
		if n > 0 {
			span += columnGap
		}
		span += c.Width
	}
	return span
}

// The title cut to its floor is what a page allows beside the columns it
// requires, so a kept grid gives up no more than it must: a column goes only
// where its floor does not fit beside the title's and those that outrank it.
func TestAKeptGridGivesUpNoMoreThanItMust(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "Owner"}, {Name: "Place"}, {Name: "Health", Kind: view.KindStatus}}}
	for _, s := range []string{"one", "two"} {
		tbl.Add(view.Plain(strings.Repeat("a-long-name-", 6)+s), view.Plain("somebody called "+s), view.Plain("somewhere near "+s), view.Plain("ok"))
	}
	// The lead, the title at its floor, and the health and the owner at theirs.
	just := cursorLead + minTitle + columnGap + len("HEALTH") + columnGap + minCut
	if got := namesOf(tbl, Fit(tbl, keepOpts(just))); !slices.Equal(got, []string{"Name", "Owner", "Health"}) {
		t.Errorf("at %d cells the list shows %v", just, got)
	}
	if got := namesOf(tbl, Fit(tbl, keepOpts(just-1))); !slices.Equal(got, []string{"Name", "Health"}) {
		t.Errorf("at %d cells the list shows %v", just-1, got)
	}
	// What is left over goes to the title up to half the line and then to the
	// owner, a column the table requires still, before the rest of the title.
	wider := Fit(tbl, keepOpts(just+11))
	if name, owner := widthOf(tbl, wider, "Name"), widthOf(tbl, wider, "Owner"); name != (just+11)/2 || owner <= minCut {
		t.Errorf("at %d cells the name has %d and the owner %d", just+11, name, owner)
	}
}

// A table of one row is a record already: there is no list to keep.
func TestOneRowIsStillARecord(t *testing.T) {
	tbl := findingsTable()
	o := keepOpts(40)
	if Fit(tbl, o).Layout != LayoutGrid {
		t.Fatal("premise: the list is not kept a grid at 40")
	}
	tbl.Rows, tbl.Values = tbl.Rows[:1], nil
	if Fit(tbl, o).Layout != LayoutRecords {
		t.Error("a table of one row was cut to a grid, where a block has every field of it")
	}
}

// What a person asked for is never given up: the column the rows are sorted by,
// and the ones they chose, for which the rest make room. Where those alone do
// not fit, the table is records, which keep every one of them.
func TestAKeptGridNeverGivesUpWhatWasAskedFor(t *testing.T) {
	tbl := ranked()
	o := keepOpts(48)
	if got := namesOf(tbl, Fit(tbl, o)); slices.Contains(got, "Region") || slices.Contains(got, "Runbook") {
		t.Fatalf("premise: at 48 the list shows %v", got)
	}
	o.Sorted = SortMark{Column: "Region"}
	if p := Fit(tbl, o); p.Layout != LayoutGrid || !slices.Contains(namesOf(tbl, p), "Region") {
		t.Errorf("sorted by Region the list is %v of %v", p.Layout, namesOf(tbl, p))
	}
	o.Sorted = SortMark{}
	all := make([]string, len(tbl.Columns))
	for i, c := range tbl.Columns {
		all[i] = c.Name
	}
	choose := func(asked ...string) Options {
		chosen := o
		chosen.Columns = &ColumnChoice{Only: map[string][]string{"": all}, Require: map[string][]string{"": asked}}
		return chosen
	}
	if p := Fit(tbl, choose("Region")); p.Layout != LayoutGrid || !slices.Contains(namesOf(tbl, p), "Region") {
		t.Errorf("with Region asked for the list is %v of %v", p.Layout, namesOf(tbl, p))
	}
	if p := Fit(tbl, choose("Region", "Runbook", "Team")); p.Layout != LayoutRecords || len(p.Cols) != len(all) {
		t.Errorf("with more asked for than fits the list is %v of %v, want records of every column", p.Layout, namesOf(tbl, p))
	}
}

// Only the lists of a page itself are kept: one nested in a section is another
// answer composed into this one, which nothing walks, and so is a second table
// under a section's key.
func TestOnlyAPagesOwnListsAreKeptGrids(t *testing.T) {
	list := findingsTable()
	page := func(items ...view.Section) string {
		t.Helper()
		var b strings.Builder
		if err := Render(&b, view.Sections{Items: items}, keepOpts(40)); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	heading := strings.ToUpper(list.Columns[list.TitleColumn()].Name)
	own := page(view.Section{ID: "own", Title: "Own", View: list})
	if !strings.Contains(own, heading) {
		t.Errorf("a page's own list is not a grid at 40:\n%s", own)
	}
	nested := page(view.Section{ID: "in", Title: "In", View: view.Sections{Items: []view.Section{{ID: "own", Title: "Own", View: list}}}})
	if strings.Contains(nested, heading) {
		t.Errorf("a list nested in a section is a grid at 40:\n%s", nested)
	}
	twice := page(view.Section{ID: "own", Title: "Own", View: list}, view.Section{ID: "own", Title: "Own", View: list})
	if strings.Count(twice, heading) != 1 {
		t.Errorf("a second list under the same key is kept a grid too:\n%s", twice)
	}
}

// The line under the list says which columns are missing and how to see them,
// which is what makes giving them up safe.
func TestAKeptGridNamesWhatItGaveUp(t *testing.T) {
	o := keepOpts(48)
	o.HiddenHint = "space shows the row whole"
	var b strings.Builder
	if err := Render(&b, ranked(), o); err != nil {
		t.Fatal(err)
	}
	said := strings.Join(strings.Fields(b.String()), " ")
	for _, want := range []string{"hidden to fit: ", "Region", "Runbook", "— space shows the row whole"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q is not under the list:\n%s", want, b.String())
		}
	}
	for _, line := range strings.Split(b.String(), "\n") {
		if w := lipgloss.Width(line); w > 48 {
			t.Errorf("a line is %d cells: %q", w, line)
		}
	}
}
