package cli

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// choose is a choice of names for every table, the CLI's.
func choose(names ...string) *ColumnChoice {
	return &ColumnChoice{Only: map[string][]string{AllTables: names}}
}

// The columns chosen are drawn in the order they were named, not the order the
// table declares them: the person asked for that order.
func TestAChoiceDrawsItsColumnsInTheOrderNamed(t *testing.T) {
	tbl := deploysTable(6)
	plan := Fit(tbl, Options{Width: 200, Screen: true, Columns: choose("Age", "Service", "ID")})
	if got, want := shownNames(tbl, plan), []string{"Age", "Service", "ID"}; !slices.Equal(got, want) {
		t.Errorf("drawn %v, want %v", got, want)
	}
	var b bytes.Buffer
	if err := Render(&b, tbl, Options{Format: Pretty, NoColor: true, Width: 200, Screen: true, Columns: choose("Age", "Service", "ID")}); err != nil {
		t.Fatal(err)
	}
	head := strings.Fields(strings.SplitN(b.String(), "\n", 2)[0])
	if want := []string{"AGE", "SERVICE", "ID"}; !slices.Equal(head, want) {
		t.Errorf("the heading reads %v, want %v", head, want)
	}
}

// A name is matched without regard to case, and a space, a hyphen and an
// underscore match each other: a person types expires-in for "Expires In".
func TestANameMatchesWithoutRegardToCaseOrSeparators(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "Expires In"}, {Name: "last_seen"}, {Name: "Owner"}},
		Rows: [][]string{{"alpha", "3d", "1h", "ada"}}}
	for _, names := range [][]string{
		{"expires-in", "LAST-SEEN"},
		{"EXPIRES_IN", "last seen"},
		{" expires in ", "Last_Seen"},
	} {
		plan := Fit(tbl, Options{Width: 120, Screen: true, Columns: choose(names...)})
		if got, want := shownNames(tbl, plan), []string{"Expires In", "last_seen"}; !slices.Equal(got, want) {
			t.Errorf("%q drew %v, want %v", names, got, want)
		}
	}
}

// A name the table does not have is skipped, and the ones it has are drawn.
func TestANameTheTableLacksIsSkipped(t *testing.T) {
	tbl := deploysTable(4)
	plan := Fit(tbl, Options{Width: 200, Screen: true, Columns: choose("Region", "Service", "Owner", "Status")})
	if got, want := shownNames(tbl, plan), []string{"Service", "Status"}; !slices.Equal(got, want) {
		t.Errorf("drawn %v, want %v", got, want)
	}
}

// A table none of whose columns is named is drawn whole, as it is with no
// choice: narrowed to nothing it would be a heading over blank rows.
func TestATableNoNameMatchesIsDrawnWhole(t *testing.T) {
	tbl := deploysTable(4)
	for _, width := range []int{0, 80, 200} {
		o := Options{Width: width, Screen: true}
		want := Fit(tbl, o)
		o.Columns = choose("Region", "Owner")
		if got := Fit(tbl, o); !slices.Equal(got.Cols, want.Cols) || !slices.Equal(got.Hidden, want.Hidden) || got.Layout != want.Layout {
			t.Errorf("at %d the table no name matches is drawn %+v, want %+v", width, got, want)
		}
	}
}

// A chosen column is never given up for the width, the least wanted of the
// table's included, and never left off as empty: the person asked for it.
func TestAChosenColumnIsKeptAtANarrowWidthAndWhenEmpty(t *testing.T) {
	tbl := rankedDeploys()
	for i := range tbl.Rows {
		tbl.Rows[i][7] = "—"
	}
	want := []string{"Image", "ID", "Message", "Status"}
	for _, width := range []int{60, 80, 120} {
		plan := Fit(tbl, Options{Width: width, Screen: true, Columns: choose(want...)})
		if got := shownNames(tbl, plan); !slices.Equal(got, want) {
			t.Errorf("at %d drawn %v (%v), want every column chosen: %v", width, got, plan.Layout, want)
		}
		if len(plan.Hidden) > 0 {
			t.Errorf("at %d the plan hides %v", width, plan.Hidden)
		}
	}
}

// Narrowed, a table's values stay beside the cells they are the values of: the
// size a program reads is the size of the row it reads it on.
func TestAChoiceKeepsTheValuesInStepWithTheirCells(t *testing.T) {
	tbl := deploysTable(5)
	got, ok := choose("Size", "ID").Project(tbl).(view.Table)
	if !ok {
		t.Fatal("a table narrowed is no longer a table")
	}
	if len(got.Values) != len(got.Rows) {
		t.Fatalf("%d rows and %d rows of values", len(got.Rows), len(got.Values))
	}
	for i := range got.Rows {
		if got.Rows[i][1] != tbl.Rows[i][0] || got.Rows[i][0] != tbl.Rows[i][8] {
			t.Errorf("row %d is %q, want its Size and its ID", i, got.Rows[i])
		}
		if got.Values[i][0] != tbl.Values[i][8] || got.Values[i][1] != tbl.Values[i][0] {
			t.Errorf("row %d's values are %q, want its Size's and its ID's: %q", i, got.Values[i], tbl.Values[i])
		}
	}
	if tbl.Columns[0].Name != "ID" || len(tbl.Rows[0]) != len(tbl.Columns) {
		t.Error("narrowing changed the table it was handed")
	}
}

// A plan's columns index the table as it was handed to Fit, never the copy a
// choice narrowed: a reader of the plan maps a column back to the table it has.
func TestAPlanIndexesTheTableAsHandedIn(t *testing.T) {
	tbl := deploysTable(6)
	for _, width := range []int{0, 60, 200} {
		plan := Fit(tbl, Options{Width: width, Screen: true, Columns: choose("Age", "ID", "Status")})
		var got []int
		for _, c := range plan.Cols {
			got = append(got, c.Index)
		}
		if want := []int{10, 0, 2}; !slices.Equal(got, want) {
			t.Errorf("at %d the plan's columns are %v, want %v: Age, ID and Status where the table has them", width, got, want)
		}
	}
}

// A column the choice leaves out was not hidden to fit: the person left it out,
// and the line under the table that names what a narrow terminal gave up does
// not name it.
func TestAColumnTheChoiceLeftOutIsNotSaidHidden(t *testing.T) {
	tbl := rankedDeploys()
	o := Options{Format: Pretty, NoColor: true, Width: 80, Screen: true, HiddenHint: "--wide shows them"}
	o.Columns = choose("ID", "Service", "Status")
	if plan := Fit(tbl, o); len(plan.Hidden) > 0 {
		t.Errorf("the plan hides %v", plan.Hidden)
	}
	var b bytes.Buffer
	if err := Render(&b, tbl, o); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "hidden to fit") {
		t.Errorf("the columns left out are said to be hidden:\n%s", b.String())
	}
}

// Too narrow for the columns chosen side by side, the table is records, each
// headed by the first of them that is not an id and the rest under it in the
// order named.
func TestRecordsFollowTheOrderNamed(t *testing.T) {
	tbl := deploysTable(2)
	var b bytes.Buffer
	o := Options{Format: Pretty, NoColor: true, Width: 30, Screen: true, Columns: choose("Message", "Age", "Service")}
	if err := Render(&b, tbl, o); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(b.String(), "\n")
	if len(lines) < 3 || !strings.HasPrefix(strings.TrimSpace(lines[0]), "fix(api)") ||
		!strings.HasPrefix(strings.TrimSpace(lines[1]), "age") || !strings.HasPrefix(strings.TrimSpace(lines[2]), "service") {
		t.Errorf("the record is not headed by its Message with Age and Service under it:\n%s", b.String())
	}
	if strings.Contains(b.String(), "dep_") {
		t.Errorf("a column left out is drawn:\n%s", b.String())
	}
}

// secrets is a table with a masked column, its cells and their values the
// secret, and a column holding none.
func secrets() view.Table {
	t := view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "Token"}, {Name: "Size", Kind: view.KindBytes}},
		Redacted: []string{"Token"}}
	t.Add(view.Plain("alpha"), view.Number("tok-alpha-s3cr3t", 4242), view.Bytes(int64(2048)))
	t.Add(view.Plain("beta"), view.Number("tok-beta-s3cr3t", 4343), view.Bytes(int64(4096)))
	return t
}

// A choice can never unmask. Naming a masked column — in any spelling, first or
// last — draws its mask in every format, and neither its cell nor its value
// reaches the output.
func TestAChoiceNeverUnmasks(t *testing.T) {
	page := view.Sections{Items: []view.Section{{ID: "tokens", Title: "tokens", View: secrets()}}}
	for _, v := range []view.View{secrets(), page} {
		for _, names := range [][]string{{"token", "Name"}, {"Name", "TOKEN"}, {"Token"}} {
			for _, f := range []Format{Pretty, JSON, YAML, CSV, Markdown} {
				var b bytes.Buffer
				if err := Render(&b, v, Options{Format: f, NoColor: true, Width: 80, Screen: true, Columns: choose(names...)}); err != nil {
					t.Fatalf("%s: %v", f, err)
				}
				out := b.String()
				if strings.Contains(out, "s3cr3t") || strings.Contains(out, "4242") || strings.Contains(out, "4343") {
					t.Errorf("%s with %q drew the secret:\n%s", f, names, out)
				}
				if !strings.Contains(out, view.Mask) {
					t.Errorf("%s with %q drew no mask:\n%s", f, names, out)
				}
			}
		}
	}
}

// Every format but pretty is narrowed too, json and yaml records included:
// the flag asks for these columns whatever the answer is written as.
func TestAChoiceNarrowsEveryFormat(t *testing.T) {
	for _, f := range []Format{JSON, YAML, CSV, Markdown} {
		var b bytes.Buffer
		if err := Render(&b, deploysTable(3), Options{Format: f, Columns: choose("Status", "ID")}); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		out := b.String()
		for _, gone := range []string{"Service", "orbit-api", "registry.example.invalid", "Message"} {
			if strings.Contains(out, gone) {
				t.Errorf("%s holds %q, which the choice left out:\n%s", f, gone, out)
			}
		}
		status, id := strings.Index(out, "Status"), strings.Index(out, "ID")
		if status < 0 || id < 0 || status > id {
			t.Errorf("%s does not hold Status and then ID:\n%s", f, out)
		}
	}
}

// A name no table of the answer has is said on the notes stream, all of them on
// one line with the columns the answer's tables do have, and the answer is
// written as it would have been without them: the call has run, a write
// perhaps, and a refusal now would say it had not. Every name found, or an
// answer with no table to narrow, says nothing.
func TestANameNoTableHasIsSaidInTheNotes(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "hosts", Title: "hosts", View: view.Table{Columns: []view.Column{{Name: "Host"}, {Name: "Status"}}, Rows: [][]string{{"a", "ok"}}}},
		{ID: "disks", Title: "disks", View: view.Table{Columns: []view.Column{{Name: "Host"}, {Name: "Disk\x1b[2J"}}, Rows: [][]string{{"a", "sda"}}}},
	}}
	for _, f := range []Format{Pretty, JSON, CSV} {
		var out, notes bytes.Buffer
		if err := Render(&out, page, Options{Format: f, Notes: &notes, Columns: choose("status", "Region", "owner")}); err != nil {
			t.Fatal(err)
		}
		want := `# --columns: no column "Region" or "owner" (columns: Host, Status, Disk)` + "\n"
		if notes.String() != want {
			t.Errorf("%s notes %q, want %q", f, notes.String(), want)
		}
		var plain bytes.Buffer
		if err := Render(&plain, page, Options{Format: f, Columns: choose("status")}); err != nil {
			t.Fatal(err)
		}
		if out.String() != plain.String() {
			t.Errorf("%s: the names nobody has changed the answer:\n%s\nwant\n%s", f, out.String(), plain.String())
		}
	}
	for _, v := range []view.View{page, view.Text{Body: "no table here"}} {
		var notes bytes.Buffer
		if err := Render(&bytes.Buffer{}, v, Options{Format: Pretty, Notes: &notes, Columns: choose("host")}); err != nil {
			t.Fatal(err)
		}
		if notes.Len() > 0 {
			t.Errorf("%T notes %q, want none", v, notes.String())
		}
	}
}

// A choice asks for a table of the columns chosen, so an answer that declares a
// Primary is drawn as that table, narrowed, where a pipe would have been
// handed the one value alone: the flag would otherwise do nothing there.
func TestAChoiceDrawsATableWhereAPipeTakesTheValueAlone(t *testing.T) {
	if !PrimaryAlone("Token", Options{Format: Pretty}) {
		t.Fatal("a pipe does not take a Primary alone, so there is nothing to test")
	}
	if PrimaryAlone("Token", Options{Format: Pretty, Columns: choose("Name", "Token")}) {
		t.Error("with a choice of columns the pipe is still handed the value alone")
	}
}

// A page's tables are named by their section's key: a choice for a key narrows
// the first table under it, as a sort and the cursor reach that one, and a
// choice for every table reaches every one, those of a page nested in the page
// included.
func TestAChoiceNamesItsTableByItsSection(t *testing.T) {
	inner := view.Sections{Items: []view.Section{{ID: "deep", Title: "deep", View: deploysTable(2)}}}
	page := view.Sections{Items: []view.Section{
		{ID: "a", Title: "a", View: deploysTable(2)},
		{ID: "b", Title: "b", View: deploysTable(2)},
		{ID: "b", Title: "b again", View: deploysTable(2)},
		{ID: "nested", Title: "nested", View: inner},
	}}
	columns := func(v view.View) [][]string {
		var out [][]string
		var walk func(view.View)
		walk = func(v view.View) {
			switch t := v.(type) {
			case view.Table:
				var names []string
				for _, c := range t.Columns {
					names = append(names, c.Name)
				}
				out = append(out, names)
			case view.Sections:
				for _, it := range t.Items {
					walk(it.View)
				}
			}
		}
		walk(v)
		return out
	}
	all := columns(deploysTable(1))[0]
	keyed := &ColumnChoice{Only: map[string][]string{"b": {"Status", "ID"}}}
	if got := columns(keyed.Project(page)); !slices.Equal(got[1], []string{"Status", "ID"}) ||
		!slices.Equal(got[0], all) || !slices.Equal(got[2], all) || !slices.Equal(got[3], all) {
		t.Errorf("a choice for b narrowed %v", got)
	}
	for i, got := range columns(choose("Age").Project(page)) {
		if !slices.Equal(got, []string{"Age"}) {
			t.Errorf("table %d under a choice for every table is %v", i, got)
		}
	}
	var b bytes.Buffer
	if err := Render(&b, page, Options{Format: Pretty, NoColor: true, Width: 200, Screen: true, Columns: keyed}); err != nil {
		t.Fatal(err)
	}
	if heads := strings.Count(b.String(), "STATUS  ID\n"); heads != 1 {
		t.Errorf("%d tables drawn narrowed by the choice for b, want 1:\n%s", heads, b.String())
	}
}

// The plan a page's list is drawn with (PlanFor) is made under the choice for
// its section, as the page draws it: a column the choice left out reads as
// hidden from it (Plan.Fate), and the columns placed still index the table as
// returned. Another section's list is planned whole.
func TestThePlanOfAListOnAPageFollowsTheChoiceForItsSection(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "a", Title: "a", View: deploysTable(2)},
		{ID: "b", Title: "b", View: deploysTable(2)},
	}}
	o := Options{Format: Pretty, Width: 200, Screen: true,
		Columns: &ColumnChoice{Only: map[string][]string{"b": {"Status", "ID"}}}}
	plan, tbl, ok := PlanFor(page, "b", o)
	if !ok {
		t.Fatal("no plan for b")
	}
	var placed []int
	for _, c := range plan.Cols {
		placed = append(placed, c.Index)
	}
	if !slices.Equal(placed, []int{2, 0}) {
		t.Errorf("b's plan places columns %v, want Status and ID where the table has them, 2 and 0", placed)
	}
	if got := plan.Fate(tbl, 0, 1); got != FateHidden {
		t.Errorf("Service, left out of b, is %v, want hidden", got)
	}
	if got := plan.Fate(tbl, 0, 2); got != FateWhole {
		t.Errorf("Status, chosen for b, is %v, want whole", got)
	}
	other, _, _ := PlanFor(page, "a", o)
	if got := other.Fate(tbl, 0, 1); got == FateHidden {
		t.Error("Service in a, which nothing chose for, is hidden")
	}
}

// keep is a choice of the columns of a view that is one table, of which only
// those named required must be drawn: the TUI's, whose columns a person turned
// off or asked for, where the CLI's requires every one it names.
func keep(names, required []string) *ColumnChoice {
	return &ColumnChoice{Only: map[string][]string{"": names}, Require: map[string][]string{"": required}}
}

// allBut is the names of t's columns, in its order, but the one named.
func allBut(t view.Table, name string) []string {
	var out []string
	for _, c := range t.Columns {
		if c.Name != name {
			out = append(out, c.Name)
		}
	}
	return out
}

// A choice that requires only some of the columns it keeps leaves the others to
// the fit: leaving one column out of a grid still draws a grid, the columns the
// width cannot hold hidden and named as they are with no choice, and a column
// required is drawn whatever the width. Leaving a column out frees room; it
// never makes the table records where it was a grid.
func TestAChoiceRequiresOnlyTheColumnsItSaysItDoes(t *testing.T) {
	tbl := rankedDeploys()
	whole := Fit(tbl, Options{Width: 80, Screen: true})
	if whole.Layout != LayoutGrid || len(whole.Hidden) < 2 {
		t.Fatalf("with no choice at 80 the table is %v hiding %v, want a grid hiding some", whole.Layout, whole.Hidden)
	}
	plan := Fit(tbl, Options{Width: 80, Screen: true, Columns: keep(allBut(tbl, "Message"), nil)})
	if plan.Layout != LayoutGrid {
		t.Errorf("one column left out of a grid made it %v", plan.Layout)
	}
	if slices.Contains(shownNames(tbl, plan), "Message") || slices.ContainsFunc(plan.Hidden, func(h HiddenColumn) bool { return h.Name == "Message" }) {
		t.Errorf("the column left out is drawn or said hidden: %v, hidden %v", shownNames(tbl, plan), plan.Hidden)
	}
	if len(plan.Hidden) == 0 {
		t.Errorf("nothing is hidden to fit at 80: %v", shownNames(tbl, plan))
	}
	var asked string
	for _, h := range whole.Hidden {
		if h.Name != "Message" && !h.Empty {
			asked = h.Name
			break
		}
	}
	plan = Fit(tbl, Options{Width: 80, Screen: true, Columns: keep(allBut(tbl, "Message"), []string{asked})})
	if !slices.Contains(shownNames(tbl, plan), asked) {
		t.Errorf("%s, required, is not drawn: %v (%v)", asked, shownNames(tbl, plan), plan.Layout)
	}
	wide := Fit(tbl, Options{Width: 400, Screen: true, Columns: keep(allBut(tbl, "Message"), nil)})
	if got := shownNames(tbl, wide); !slices.Equal(got, allBut(tbl, "Message")) {
		t.Errorf("at 400 the columns kept are drawn %v, want every one", got)
	}
}

// A column a choice keeps but does not require is left off when it is empty in
// every row, as it would be with no choice; one it requires is drawn empty.
func TestAnEmptyColumnIsDrawnOnlyWhereItIsRequired(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "Owner"}, {Name: "Note"}, {Name: "Rack"}},
		Rows: [][]string{{"alpha", "", "first", "r1"}, {"beta", "", "second", "r2"}}}
	all := allBut(tbl, "")
	plan := Fit(tbl, Options{Width: 80, Screen: true, Columns: keep(all, nil)})
	if slices.Contains(shownNames(tbl, plan), "Owner") || !slices.ContainsFunc(plan.Hidden, func(h HiddenColumn) bool { return h.Name == "Owner" && h.Empty }) {
		t.Errorf("Owner, kept and empty, is drawn %v, hidden %v", shownNames(tbl, plan), plan.Hidden)
	}
	plan = Fit(tbl, Options{Width: 80, Screen: true, Columns: keep(all, []string{"owner"})})
	if !slices.Contains(shownNames(tbl, plan), "Owner") || len(plan.Hidden) > 0 {
		t.Errorf("Owner, required and empty, is drawn %v, hidden %v", shownNames(tbl, plan), plan.Hidden)
	}
}

// What a choice requires is keyed as what it keeps, a page's list by its
// section: required for one section, a column is drawn there and left to the
// fit in the other.
func TestWhatIsRequiredIsKeyedAsWhatIsKept(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "a", Title: "a", View: rankedDeploys()},
		{ID: "b", Title: "b", View: rankedDeploys()},
	}}
	tbl := rankedDeploys()
	whole := Fit(tbl, Options{Width: 80, Screen: true})
	asked := whole.Hidden[0].Name
	o := Options{Format: Pretty, Width: 80, Screen: true, Columns: &ColumnChoice{
		Only:    map[string][]string{"a": allBut(tbl, ""), "b": allBut(tbl, "")},
		Require: map[string][]string{"b": {asked}},
	}}
	a, _, _ := PlanFor(page, "a", o)
	b, _, _ := PlanFor(page, "b", o)
	if slices.Contains(shownNames(tbl, a), asked) || !slices.Contains(shownNames(tbl, b), asked) {
		t.Errorf("%s, required in b alone, is drawn in a: %v, and in b: %v", asked, shownNames(tbl, a), shownNames(tbl, b))
	}
}
