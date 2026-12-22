package cli

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/pkg/view"
)

// deploys is a listing of deployments, every string invented: the title is the
// service, the id follows it on a heading, and the rest are the facts a person
// opens a row for. The last column is empty in every row, and the ones before
// it give way to a narrow terminal in the order their priorities say. The
// first row is the long one.
func deploys() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "ID", Role: view.RoleID},
		{Name: "Service", Role: view.RoleTitle},
		{Name: "Status", Kind: view.KindStatus},
		{Name: "Env", Priority: 2},
		{Name: "Image", Priority: 3},
		{Name: "Commit", Priority: 3},
		{Name: "Message", Priority: 1},
		{Name: "Pipeline", Priority: 4},
		{Name: "Config", Priority: 4},
		{Name: "Size", Kind: view.KindBytes, Priority: 2},
		{Name: "Load", Kind: view.KindUsage, Priority: 2},
		{Name: "Started", Kind: view.KindTimestamp},
		{Name: "Took", Kind: view.KindDuration, Priority: 3},
		{Name: "Rollout", Priority: 4},
		{Name: "Approver", Priority: 4},
	}}
	started := time.Date(2026, 12, 21, 13, 2, 5, 0, time.UTC)
	t.Add(view.Plain("dep_01JG4T8M2X9K7P9WQC"), view.Plain("notifications-dispatcher"),
		view.Status("failed · health check timed out after 90s on 3 of 6 pods", "failed"),
		view.Plain("staging-eu"),
		view.Plain("registry.example.invalid/relay/notifications-dispatcher@sha256:4f0c9e1d7a2b"),
		view.Plain("9c41e7b2"),
		view.Plain("feat(dispatch): batch outbound webhooks per tenant and retry 429s with backoff"),
		view.Plain("https://ci.example.invalid/relay/notifications-dispatcher/-/pipelines/48213"),
		view.Plain("/srv/relay/releases/2026-12-21/notifications-dispatcher/values.staging-eu.yaml"),
		view.Bytes(int64(50541363)), view.Number("72%", 72.4),
		view.Time("1h ago", started), view.Duration("4m 12s", 252*time.Second),
		view.Plain("canary 10%   ok\ncanary 50%   failed: 3 of 6 pods not ready\nhalted       at 50%, previous release serving"),
		view.Plain(""))
	t.Add(view.Plain("dep_01JG4T8M2X9K7Q2MXA"), view.Plain("orbit-api"),
		view.Status("ok", "ok"),
		view.Plain("prod-eu"),
		view.Plain("registry.example.invalid/relay/orbit-api@sha256:7a1b2c3d4e5f"),
		view.Plain("1f2e3d4c"),
		view.Plain("fix(api): retry the token refresh once"),
		view.Plain("https://ci.example.invalid/relay/orbit-api/-/pipelines/48199"),
		view.Plain("/srv/relay/releases/2026-12-21/orbit-api/values.prod-eu.yaml"),
		view.Bytes(int64(1073741824)), view.Number("9%", 9),
		view.Time("12m ago", started.Add(50*time.Minute)), view.Duration("1m 3s", 63*time.Second),
		view.Plain("canary 10%   ok"),
		view.Plain(""))
	t.Add(view.Plain("dep_01JG4T8M2X9K7P1KZB"), view.Plain("billing-gateway"),
		view.Status("ok", "ok"),
		view.Plain("prod-eu"),
		view.Plain("registry.example.invalid/relay/billing-gateway@sha256:0a9b8c7d6e5f"),
		view.Plain("5d6e7f80"),
		view.Plain("chore(deps): bump the pg driver"),
		view.Plain("https://ci.example.invalid/relay/billing-gateway/-/pipelines/48150"),
		view.Plain("/srv/relay/releases/2026-12-21/billing-gateway/values.prod-eu.yaml"),
		view.Bytes(int64(2048)), view.Number("31%", 31),
		view.Time("41m ago", started.Add(21*time.Minute)), view.Duration("2m 1s", 121*time.Second),
		view.Plain("canary 10%   ok"),
		view.Plain(""))
	return t
}

// deployPage is deploys under a section keyed "deploys", after a text of the
// same key and before a second table of it, which a host never walks.
func deployPage() view.Sections {
	other := view.Table{Columns: []view.Column{{Name: "Region"}}, Rows: [][]string{{"eu-west"}}}
	return view.Sections{Items: []view.Section{
		{ID: "deploys", Title: "Notes", View: view.Text{Body: "read me first"}},
		{ID: "deploys", Title: "Deployments", View: deploys()},
		{ID: "deploys", Title: "Again", View: other},
	}}
}

// placed is the width of each column a plan draws, by column, and -1 for one it
// leaves off.
func placed(p Plan, columns int) []int {
	out := slices.Repeat([]int{-1}, columns)
	for _, c := range p.Cols {
		out[c.Index] = c.Width
	}
	return out
}

// PlanFor is the plan the list was drawn with: the first table of the section
// a key names, and not a text or a later table of the same key, drawn at the
// options narrowed for it, the sort mark of its own section among them.
func TestPlanForFindsTheTableTheListIsDrawnFrom(t *testing.T) {
	page := deployPage()
	plan, table, ok := PlanFor(page, "deploys", Options{Width: 100})
	if !ok {
		t.Fatal("no table found under the key deploys")
	}
	if len(table.Columns) != len(deploys().Columns) || table.Rows[0][1] != "notifications-dispatcher" {
		t.Errorf("found the table with columns %v, want the deployments", table.Columns)
	}
	if want := Fit(deploys(), Options{Width: 100}); !slices.Equal(placed(plan, 15), placed(want, 15)) {
		t.Errorf("PlanFor placed %v, Fit places %v", placed(plan, 15), placed(want, 15))
	}

	// The sorted column is one a narrow page never gives up, which is how the
	// sort mark of its own section is told from another's: the pipeline, the
	// first column to go, stays where the page is sorted by it.
	pipeline := slices.IndexFunc(table.Columns, func(c view.Column) bool { return c.Name == "Pipeline" })
	for width := 60; ; width++ {
		if width > 200 {
			t.Fatal("the pipeline is drawn at every width, so it says nothing of the sort mark")
		}
		unmarked, _, _ := PlanFor(page, "deploys", Options{Width: width})
		if placed(unmarked, 15)[pipeline] >= 0 {
			continue
		}
		for _, tc := range []struct {
			name   string
			sorted SortMark
			drawn  bool
		}{
			{"another section's", SortMark{Section: "elsewhere", Column: "Pipeline"}, false},
			{"its own", SortMark{Section: "deploys", Column: "Pipeline"}, true},
		} {
			plan, _, _ := PlanFor(page, "deploys", Options{Width: width, Sorted: tc.sorted})
			if got := placed(plan, 15)[pipeline] >= 0; got != tc.drawn {
				t.Errorf("width %d, %s sort mark: the pipeline is drawn: %v, want %v", width, tc.name, got, tc.drawn)
			}
		}
		return
	}
}

func TestPlanForSaysWhenThereIsNoTableToFind(t *testing.T) {
	nested := view.Sections{Items: []view.Section{{ID: "outer", View: view.Sections{Items: []view.Section{
		{ID: "inner", View: deploys()},
	}}}}}
	for _, tc := range []struct {
		name    string
		v       view.View
		section string
	}{
		{"a key no section has", deployPage(), "elsewhere"},
		{"a text", view.Text{Body: "nothing here"}, ""},
		{"a table asked for by a key", deploys(), "deploys"},
		{"a table nested in a page's section", nested, "inner"},
		{"a page's table asked for as the whole view", deployPage(), ""},
	} {
		if plan, table, ok := PlanFor(tc.v, tc.section, Options{Width: 100}); ok || len(plan.Cols) != 0 || len(table.Columns) != 0 {
			t.Errorf("%s: PlanFor = %v, %v, %v, want none", tc.name, plan, table, ok)
		}
	}
	if _, _, ok := PlanFor(deploys(), "", Options{Width: 100}); !ok {
		t.Error("a table that is the whole view is found under no key")
	}
}

// The key is read as it is drawn: a page is cleaned of terminal controls before
// it is, and its sections' keys with it, which is the key a host walks by.
func TestPlanForReadsASectionsKeyAsItIsDrawn(t *testing.T) {
	page := view.Sections{Items: []view.Section{{ID: "dep\x07loys", View: deploys()}}}
	if _, _, ok := PlanFor(page, "deploys", Options{Width: 100}); !ok {
		t.Error("the key as it is drawn names no table")
	}
}

// What the plan hands back is what a record may be drawn from: cleaned of
// terminal controls, and masked where the table masks, since the table it was
// found in is the caller's own.
func TestPlanForHandsBackTheTableCleanedAndMasked(t *testing.T) {
	tbl := view.Table{
		Columns:  []view.Column{{Name: "Name"}, {Name: "Token"}},
		Rows:     [][]string{{"web\x1b]52;c;aGk=\x07", "tok-1234"}},
		Redacted: []string{"Token"},
	}
	_, got, ok := PlanFor(tbl, "", Options{Width: 80})
	if !ok {
		t.Fatal("no table found")
	}
	if got.Rows[0][0] != "web" || got.Rows[0][1] != view.Mask {
		t.Errorf("the table handed back holds %q, want it cleaned and masked", got.Rows[0])
	}
}

// A field is whole where the list drew it as the row has it, cut where the
// list cut it to a line, and hidden where its column is not in the list at
// all. Read off the drawing itself: a cell is cut when the cell the list
// drew ends in an ellipsis, in the columns the plan says, and hidden when its
// heading is not there. Swept across widths, with a precondition that each of
// the three happens, so that a fixture that stopped cutting would fail here
// and not pass.
func TestAFieldsFateIsWhatTheListDrew(t *testing.T) {
	page := deployPage()
	seen := map[Fate]bool{}
	// From the narrowest that the title, the id, the status and the time fit in
	// side by side, under which the list is records.
	for width := 58; width <= 200; width += 2 {
		opts := Options{Width: width, NoColor: true, Screen: true, Cursor: true}
		plan, table, ok := PlanFor(page, "deploys", opts)
		if !ok {
			t.Fatal("no table found")
		}
		drawn, err := Draw(page, opts)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(drawn.Text, "\n")
		head, rows := -1, map[int]int{}
		for _, m := range drawn.Marks {
			if m.Section != "deploys" {
				continue
			}
			if m.Row == HeadingRow && head >= 0 {
				break // the second table of the key
			}
			if m.Row == HeadingRow {
				head = m.Line
			} else {
				rows[m.Row] = m.Line
			}
		}
		if head < 0 || len(rows) != 3 {
			t.Fatalf("width %d: the drawing marks the heading at %d and rows %v:\n%s", width, head, rows, drawn.Text)
		}

		x := plan.Lead
		for _, c := range plan.Cols {
			name := strings.ToUpper(table.Columns[c.Index].Name)
			at := x
			if c.Right {
				at = x + c.Width - len(name)
			}
			if got := ansi.Cut(lines[head], at, at+len(name)); got != name {
				t.Fatalf("width %d: the plan puts %s at cell %d and the drawing has %q there:\n%s", width, name, at, got, drawn.Text)
			}
			x += c.Width + columnGap
		}

		for row := range rows {
			x := plan.Lead
			cell := map[int]string{}
			for _, c := range plan.Cols {
				cell[c.Index] = ansi.Cut(lines[rows[row]], x, x+c.Width)
				x += c.Width + columnGap
			}
			for col := range table.Columns {
				fate := plan.Fate(table, row, col)
				seen[fate] = true
				switch fate {
				case FateHidden:
					if _, drew := cell[col]; drew {
						t.Errorf("width %d, row %d: %s is hidden and drawn", width, row, table.Columns[col].Name)
					}
				case FateCut:
					if !strings.Contains(cell[col], "…") {
						t.Errorf("width %d, row %d: %s is cut and the list drew %q", width, row, table.Columns[col].Name, cell[col])
					}
				case FateWhole:
					if strings.Contains(cell[col], "…") {
						t.Errorf("width %d, row %d: %s is whole and the list drew %q", width, row, table.Columns[col].Name, cell[col])
					}
				}
			}
		}
	}
	for _, fate := range []Fate{FateWhole, FateCut, FateHidden} {
		if !seen[fate] {
			t.Errorf("no width of the sweep gave a field the fate %d", fate)
		}
	}
}

// A column that is empty in every row is not drawn, and says so by being
// hidden, which is what an empty field is not worth a mark for: a record folds
// it into a line of its own.
func TestAnEmptyColumnIsHidden(t *testing.T) {
	plan, table, _ := PlanFor(deploys(), "", Options{Width: 300, Screen: true})
	approver := slices.IndexFunc(table.Columns, func(c view.Column) bool { return c.Name == "Approver" })
	if got := plan.Fate(table, 0, approver); got != FateHidden {
		t.Errorf("the empty column's fate is %d, want hidden", got)
	}
}

// Wrapped, a value is drawn on as many lines as it takes and nothing is cut,
// so no field is, whatever the width; a column asking to be read whole is
// wrapped where the others are cut.
func TestWrappedValuesAreNeverCut(t *testing.T) {
	tbl := deploys()
	for width := 50; width <= 120; width += 10 {
		plan, table, _ := PlanFor(tbl, "", Options{Width: width, Screen: true, Wrap: true})
		for row := range table.Rows {
			for col := range table.Columns {
				if plan.Fate(table, row, col) == FateCut {
					t.Fatalf("width %d, wrapped: %s of row %d is cut", width, table.Columns[col].Name, row)
				}
			}
		}
	}

	status := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == "Status" })
	plan, table, _ := PlanFor(tbl, "", Options{Width: 60, Screen: true})
	if plan.Fate(table, 0, status) != FateCut {
		t.Fatalf("the long status is not cut at 60 cells: %v", placed(plan, len(tbl.Columns)))
	}
	tbl.Columns[status].Whole = true
	plan, table, _ = PlanFor(tbl, "", Options{Width: 60, Screen: true})
	if got := plan.Fate(table, 0, status); got != FateWhole {
		t.Errorf("a column that asks to be read whole has the fate %d, want whole", got)
	}
}

// The lines of a cell are joined on its row's line where the list draws one, so
// a cell of three short lines is cut where the three of them together are wider
// than the column, though none of them is.
func TestACellOfSeveralLinesIsMeasuredJoined(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "Name"}, {Name: "Notes"}},
		Rows:    [][]string{{"alpha", "one\ntwo\nthree"}, {"beta", "one"}},
	}
	plan, table, _ := PlanFor(tbl, "", Options{Width: 20, Screen: true})
	if got := placed(plan, 2)[1]; got < len("three") || got >= len("one · two · three") {
		t.Fatalf("the notes are %d cells, want room for each line and none for the three of them", got)
	}
	if got := plan.Fate(table, 0, 1); got != FateCut {
		t.Errorf("three lines joined are wider than their column, and the fate is %d", got)
	}
	if got := plan.Fate(table, 1, 1); got != FateWhole {
		t.Errorf("one line that fits has the fate %d", got)
	}
}

// A plan of records names no width to cut a value to, since a block lays a
// value out by its own room, so none of its fields is cut; a column it did not
// draw, or one the table does not have, is still not in it.
func TestAPlanOfRecordsCutsNothing(t *testing.T) {
	plan, table, _ := PlanFor(deploys(), "", Options{Width: 30, Screen: true})
	if plan.Layout != LayoutRecords {
		t.Fatalf("a list at 30 cells is drawn as layout %d, want records", plan.Layout)
	}
	for col := range table.Columns {
		if got := plan.Fate(table, 0, col); got == FateCut {
			t.Errorf("%s is cut in records", table.Columns[col].Name)
		}
	}
	approver := slices.IndexFunc(table.Columns, func(c view.Column) bool { return c.Name == "Approver" })
	if got := plan.Fate(table, 0, approver); got != FateHidden {
		t.Errorf("the empty column's fate in records is %d, want hidden", got)
	}
	for _, col := range []int{-1, len(table.Columns)} {
		if got := plan.Fate(table, 0, col); got != FateHidden {
			t.Errorf("column %d, which the table does not have, has the fate %d", col, got)
		}
	}
}
