package cli

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The tables a layout is tuned against: a listing of deploys whose columns are
// every shape a value comes in (an id, a status, an image, a path, a URL, a
// command line, a sentence, a size, a usage, an age), and a listing of files
// whose name is longer than any terminal.

var (
	deployServices = []string{"orbit-api", "orbit-worker", "billing-gateway", "identity-broker", "search-indexer", "notifications-dispatcher"}
	deployRegions  = []string{"eu-west-1", "us-east-2", "ap-southeast-1"}
	deployMessages = []string{
		"fix(api): retry the upstream token exchange when the identity provider answers 503 during key rotation",
		"feat(worker): batch the outbound webhooks per tenant so a slow receiver no longer stalls the whole queue",
		"chore(deps): bump the postgres driver to pick up the fix for prepared statements across a failover",
		"perf(search): cache the analyzer per index instead of rebuilding it on every query",
		"revert: \"feat(billing): prorate seat changes mid-cycle\" — finance asked to hold it until January",
	}
	deployStatus = []string{"ok", "ok", "ok", "warn", "ok", "fail", "ok", "ok"}
)

func deployID(i int) string { return fmt.Sprintf("dep_01JFZK3Q8F7M2N4P6R8T0V%04dXA", 1000+i*37) }

func deploysTable(n int) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "ID", Kind: view.KindName},
		{Name: "Service"},
		{Name: "Status", Kind: view.KindStatus},
		{Name: "Image"},
		{Name: "Config", Kind: view.KindName},
		{Name: "Pipeline"},
		{Name: "Command"},
		{Name: "Message"},
		{Name: "Size", Kind: view.KindBytes},
		{Name: "CPU", Kind: view.KindUsage},
		{Name: "Age", Kind: view.KindDuration},
	}}
	for i := range n {
		svc, reg := deployServices[i%len(deployServices)], deployRegions[i%len(deployRegions)]
		t.Add(
			view.Name(deployID(i)),
			view.Plain(svc),
			view.Plain(deployStatus[i%len(deployStatus)]),
			view.Plain(fmt.Sprintf("registry.example.invalid/platform/%s@sha256:%02x3f2ab7c9d1e0f4a6b8c2d5e7f9a1b3c5d7e9f0a2b4c6d8e%02x91c", svc, i, i*7%256)),
			view.Name(fmt.Sprintf("/srv/releases/2026/12/%s/config/overlays/production/%s/values-%02d.yaml", svc, reg, i)),
			view.Plain(fmt.Sprintf("https://ci.example.invalid/platform/%s/-/pipelines/%d/jobs/%d?ref=main", svc, 184400+i, 998100+i*3)),
			view.Plain(fmt.Sprintf("helm upgrade --install %s ./charts/%s -n prod-%s -f values-%02d.yaml --atomic --timeout 10m", svc, svc, reg, i)),
			view.Plain(deployMessages[i%len(deployMessages)]),
			view.Bytes(int64(1<<20)*int64(37+i*13)),
			view.Number(fmt.Sprintf("%d%%", (i*17)%101), float64((i*17)%101)),
			view.Plain(fmt.Sprintf("%dh", 1+i*3)),
		)
	}
	t.Total = n
	return t
}

// rankedDeploys is the deploys with the columns a narrow terminal can do
// without said so: the image first, the message and the size last.
func rankedDeploys() view.Table {
	t := deploysTable(12)
	rank := map[string]int{"Image": 4, "Pipeline": 3, "Command": 3, "Config": 2, "Size": 1, "Message": 1}
	for i := range t.Columns {
		t.Columns[i].Priority = rank[t.Columns[i].Name]
	}
	return t
}

func pathsTable(n int) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Path", Kind: view.KindName},
		{Name: "Size", Kind: view.KindBytes},
		{Name: "Use%", Kind: view.KindUsage},
		{Name: "Modified", Kind: view.KindDuration},
	}}
	for i := range n {
		svc := deployServices[i%len(deployServices)]
		t.Add(
			view.Name(fmt.Sprintf("/Users/ada/work/platform/services/%s/internal/handlers/v2/%s_handler_%02d_test.go", svc, []string{"session", "token", "webhook", "invoice"}[i%4], i)),
			view.Bytes(int64(4096+i*911)),
			view.Number(fmt.Sprintf("%d%%", (i*13)%100), float64((i*13)%100)),
			view.Plain(fmt.Sprintf("%dd", i%40)),
		)
	}
	return t
}

// commitsTable is a title as long as a line, with an id and two optional
// columns that would take its room if they could.
func commitsTable() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Hash", Role: view.RoleID},
		{Name: "Subject", Role: view.RoleTitle},
		{Name: "Author", Priority: 1},
		{Name: "When", Kind: view.KindTimestamp, Priority: 2},
	}}
	for i, m := range deployMessages {
		t.Add(view.Plain(fmt.Sprintf("%07x", 0x7ede492+i*4099)), view.Plain(m),
			view.Plain([]string{"Ada Lovelace", "Grace Hopper", "Katherine Johnson"}[i%3]),
			view.Plain(fmt.Sprintf("2026-12-%02d 10:2%d", 1+i, i)))
	}
	return t
}

func shownNames(t view.Table, p Plan) []string {
	var out []string
	for _, c := range p.Cols {
		out = append(out, t.Columns[c.Index].Name)
	}
	return out
}

func widthOf(t view.Table, p Plan, name string) int {
	for _, c := range p.Cols {
		if t.Columns[c.Index].Name == name {
			return c.Width
		}
	}
	return -1
}

// The title keeps half the line, pinned on the deploys and the paths at the
// three widths a terminal is most often, values wrapped and values cut: the
// title is what a row is read by, and the optional columns are let in only
// while it keeps that half. Cut, a column's floor is lower, so more of them
// are let in at a width.
func TestTheTitleKeepsHalfTheLine(t *testing.T) {
	everyDeploy := []string{"ID", "Service", "Status", "Image", "Config", "Pipeline", "Command", "Message", "Size", "CPU", "Age"}
	everyCommit := []string{"Hash", "Subject", "Author", "When"}
	every := []string{"Path", "Size", "Use%", "Modified"}
	for _, tc := range []struct {
		wrap   bool
		name   string
		table  view.Table
		width  int
		layout Layout
		shown  []string
		title  string
		titleW int
	}{
		{true, "deploys", deploysTable(12), 80, LayoutRecords, nil, "", 0},
		{true, "deploys", deploysTable(12), 120, LayoutRecords, nil, "", 0},
		{true, "deploys", deploysTable(12), 200, LayoutGrid, everyDeploy, "ID", 31},
		{true, "ranked deploys", rankedDeploys(), 80, LayoutGrid,
			[]string{"ID", "Service", "Status", "CPU", "Age"}, "ID", 32},
		{true, "ranked deploys", rankedDeploys(), 120, LayoutGrid,
			[]string{"ID", "Service", "Status", "Message", "Size", "CPU", "Age"}, "ID", 32},
		{true, "ranked deploys", rankedDeploys(), 200, LayoutGrid,
			[]string{"ID", "Service", "Status", "Config", "Pipeline", "Command", "Message", "Size", "CPU", "Age"}, "ID", 32},
		{true, "paths", pathsTable(12), 80, LayoutGrid, every, "Path", 54},
		{true, "paths", pathsTable(12), 120, LayoutGrid, every, "Path", 94},
		{true, "paths", pathsTable(12), 200, LayoutGrid, every, "Path", 106},
		{true, "commits", commitsTable(), 80, LayoutGrid, []string{"Hash", "Subject", "Author"}, "Subject", 52},
		{true, "commits", commitsTable(), 120, LayoutGrid, everyCommit, "Subject", 74},
		{true, "commits", commitsTable(), 200, LayoutGrid, everyCommit, "Subject", 104},

		{false, "deploys", deploysTable(12), 80, LayoutRecords, nil, "", 0},
		{false, "deploys", deploysTable(12), 120, LayoutRecords, nil, "", 0},
		{false, "deploys", deploysTable(12), 200, LayoutGrid, everyDeploy, "ID", 32},
		{false, "ranked deploys", rankedDeploys(), 80, LayoutGrid,
			[]string{"ID", "Service", "Status", "CPU", "Age"}, "ID", 32},
		{false, "ranked deploys", rankedDeploys(), 120, LayoutGrid,
			[]string{"ID", "Service", "Status", "Config", "Message", "Size", "CPU", "Age"}, "ID", 32},
		{false, "ranked deploys", rankedDeploys(), 200, LayoutGrid,
			[]string{"ID", "Service", "Status", "Image", "Config", "Pipeline", "Command", "Message", "Size", "CPU", "Age"}, "ID", 32},
		{false, "paths", pathsTable(12), 80, LayoutGrid, every, "Path", 54},
		{false, "paths", pathsTable(12), 120, LayoutGrid, every, "Path", 94},
		{false, "paths", pathsTable(12), 200, LayoutGrid, every, "Path", 106},
		{false, "commits", commitsTable(), 80, LayoutGrid, everyCommit, "Subject", 41},
		{false, "commits", commitsTable(), 120, LayoutGrid, everyCommit, "Subject", 76},
		{false, "commits", commitsTable(), 200, LayoutGrid, everyCommit, "Subject", 104},
	} {
		p := Fit(tc.table, Options{Format: Pretty, Width: tc.width, Wrap: tc.wrap})
		if p.Layout != tc.layout {
			t.Errorf("%s at %d, wrap %v: layout %v, want %v", tc.name, tc.width, tc.wrap, p.Layout, tc.layout)
			continue
		}
		if tc.layout == LayoutRecords {
			continue
		}
		if got := shownNames(tc.table, p); !slices.Equal(got, tc.shown) {
			t.Errorf("%s at %d, wrap %v: shows %v, want %v", tc.name, tc.width, tc.wrap, got, tc.shown)
		}
		if got := widthOf(tc.table, p, tc.title); got != tc.titleW {
			t.Errorf("%s at %d, wrap %v: the title %s is %d wide, want %d", tc.name, tc.width, tc.wrap, tc.title, got, tc.titleW)
		}
		if got := widthOf(tc.table, p, tc.title); got < min(tc.titleW, tc.width/2) {
			t.Errorf("%s at %d, wrap %v: the title has %d cells, less than half the line", tc.name, tc.width, tc.wrap, got)
		}
	}
}

// One title of two hundred characters in a listing took every cell of a wide terminal, and
// the labels beside it were drawn at ten, in each row, those of a short title too. Past the
// width a subject line needs, a title and the columns let in beside it grow together, so a
// short value is whole first and a long title still has most of the line.
func TestAVeryLongTitleLeavesRoomForTheColumnsBesideIt(t *testing.T) {
	table := view.Table{Columns: []view.Column{{Name: "#", Kind: view.KindNumber}, {Name: "Title", Role: view.RoleTitle},
		{Name: "Author", Priority: 1}, {Name: "Labels", Priority: 2}}}
	for i, title := range []string{"fix login", strings.Repeat("every word of a very long title ", 7), "bump a dependency"} {
		table.Add(view.Count(100+i), view.Plain(title), view.Plain("Katherine Johnson"),
			view.Plain([]string{"kind/bug", "area/importer, kind/bug, priority/urgent, good first issue, help wanted", "dependencies"}[i]))
	}
	for width := 60; width <= 320; width++ {
		p := Fit(table, Options{Format: Pretty, Width: width})
		title, author, labels := widthOf(table, p, "Title"), widthOf(table, p, "Author"), widthOf(table, p, "Labels")
		if title < min(subjectLine, width/2) {
			t.Errorf("at %d the title has %d cells", width, title)
		}
		if title > subjectLine+7 && title > width/2 && author >= 0 && author < 17 {
			t.Errorf("at %d the title has %d cells and the author, let in beside it, %d of 17", width, title, author)
		}
		if width >= 160 && labels < 28 {
			t.Errorf("at %d the labels have %d cells beside a title of %d", width, labels, title)
		}
	}
}

// What a grid draws never runs past the width it was given.
// A path is cut at its directories, so a column of them can end short of the width it
// was given: what no path reaches goes to the text beside it that is cut too.
func TestWhatACutPathDoesNotFillGoesToTheTextBesideIt(t *testing.T) {
	for _, root := range []string{"/srv/checkouts/orbit/services/", "https://git.example.invalid/orbit/services/"} {
		table := view.Table{Columns: []view.Column{{Name: "File", Kind: view.KindName}, {Name: "What was found"}}}
		for _, dir := range []string{"importer", "exporter", "scheduler"} {
			table.Add(view.Name(root+dir+"-with-a-long-name/configuration/.mcp.json"),
				view.Plain("a server of "+dir+" "+strings.Repeat("is started with a command nobody pinned ", 5)))
		}
		handed := false
		for width := 60; width <= 200; width++ {
			p := Fit(table, Options{Format: Pretty, Width: width})
			file, found := widthOf(table, p, "File"), widthOf(table, p, "What was found")
			if file+columnGap+found != width {
				t.Fatalf("%s at %d: the columns take %d and %d cells", root, width, file, found)
			}
			filled := filledBy(newCuts(table, table.Rows, false), 0, file)
			if filled < file && file > minTitle {
				t.Errorf("%s at %d: the paths have %d cells and fill %d, beside a sentence cut to %d", root, width, file, filled, found)
			}
			handed = handed || file < width/2
		}
		if !handed {
			t.Errorf("%s: the paths fill their half of the line at every width, so this shows nothing", root)
		}
	}
}

// Two columns of paths have no use for the cells of each other: each is a directory
// short of them.
func TestColumnsOfPathsAloneKeepTheirWidths(t *testing.T) {
	table := view.Table{Columns: []view.Column{{Name: "From", Kind: view.KindName}, {Name: "To"}}}
	table.Add(view.Name("/srv/checkouts/orbit/services/importer-with-a-long-name/configuration/.mcp.json"),
		view.Plain("/srv/checkouts/orbit/services/exporter-with-a-long-name/configuration/settings.json"))
	for width := 60; width <= 160; width++ {
		p := Fit(table, Options{Format: Pretty, Width: width})
		if from, to := widthOf(table, p, "From"), widthOf(table, p, "To"); from+columnGap+to != width {
			t.Errorf("at %d the columns take %d and %d cells", width, from, to)
		}
	}
}

// Paths that end on one name are told apart by what is shown beside it, and what that is
// depends on the room: a column that gives cells up still shows what it showed.
func TestAColumnOfPathsGivesUpNoCellThatChangesWhatItShows(t *testing.T) {
	table := view.Table{Columns: []view.Column{{Name: "File", Kind: view.KindName}, {Name: "What was found"}}}
	for _, path := range []string{
		"/configuration/v2/internal/orbit/scheduler-worker", "/scheduler-worker/importer/a/internal/handler_test.go/v2/v2",
		"/configuration/importer/v2/a/v2/services/scheduler-worker", "/importer/services/internal",
	} {
		table.Add(view.Name(path), view.Plain(strings.Repeat("is started with a command nobody pinned ", 5)))
	}
	cells := newCuts(table, table.Rows, false)
	if n := filledBy(cells, 0, 35); n >= 35 || cutsAlike(cells, 0, 35, n) {
		t.Fatalf("the paths fill %d cells of 35 and read the same cut to them: this table shows nothing", n)
	}
	if p := Fit(table, Options{Format: Pretty, Width: 70}); widthOf(table, p, "File") != 35 {
		t.Errorf("the paths have %d cells, want the 35 their cuts were chosen for", widthOf(table, p, "File"))
	}
}

// A heading that fitted its column is not cut to hand the cells under it on: not by a
// tile, which may cut one, nor under the mark of a sort.
func TestAColumnOfPathsKeepsItsHeading(t *testing.T) {
	const name = "Where it is kept on this host"
	table := view.Table{Columns: []view.Column{{Name: name, Kind: view.KindName}, {Name: "Why"}}}
	for _, file := range []string{"one.json", "two.json"} {
		table.Add(view.Name("/configuration-of-the-importer/services-of-the-importer/"+file),
			view.Plain(file+" "+strings.Repeat("is read before anything else ", 4)))
	}
	for _, tc := range []struct {
		what string
		o    Options
		want int
	}{
		{"on a tile", Options{Format: Pretty, Screen: true, Tile: true, Width: 45}, textWidth(name)},
		{"on a page", Options{Format: Pretty, Width: 66}, textWidth(name)},
		{"sorted", Options{Format: Pretty, Width: 66, Sorted: SortMark{Column: name}}, textWidth(name + " ▲")},
	} {
		if got := widthOf(table, Fit(table, tc.o), name); got != tc.want {
			t.Errorf("%s the column has %d cells, want the %d of its heading", tc.what, got, tc.want)
		}
	}
}

func TestAGridIsNeverWiderThanItsWidth(t *testing.T) {
	for _, tbl := range []view.Table{deploysTable(12), rankedDeploys(), pathsTable(12), commitsTable(), podTable(), findingsTable()} {
		for width := 30; width <= 260; width++ {
			p := Fit(tbl, Options{Format: Pretty, Width: width})
			if p.Layout != LayoutGrid {
				continue
			}
			widths := make([]int, len(tbl.Columns))
			var cols []int
			for _, c := range p.Cols {
				widths[c.Index] = c.Width
				cols = append(cols, c.Index)
			}
			if got := spanOf(cols, widths, p.Lead); got > width {
				t.Errorf("%v at %d: the grid is %d wide", shownNames(tbl, p), width, got)
			}
		}
	}
}

// An optional column is let in only beside the required ones at their whole
// width, and beside a title of half the line: it never squeezes either. Where
// values are cut a name or an id whose values a cut would make alike is given
// room before anything else (allocate), so there what the others fall short
// by is never more than the room those columns were given past their floor,
// or the title past its half. The one exception is a short figure beside text on a
// wide line (TestAShortFigureIsKeptBesideTextOnAWideLine), which none of these
// tables gives up last.
func TestAnOptionalColumnNeverSqueezesARequiredOne(t *testing.T) {
	for _, wrap := range []bool{true, false} {
		for _, tbl := range []view.Table{rankedDeploys(), commitsTable(), podTable()} {
			title := tbl.TitleColumn()
			optional := map[int]bool{}
			for _, i := range tbl.DropOrder() {
				optional[i] = true
			}
			for i, c := range tbl.Columns {
				if c.Role == view.RoleID && i != title {
					optional[i] = true
				}
			}
			natural := naturalWidths(evenRows(tbl), headingsOf(tbl))
			for width := 30; width <= 260; width++ {
				o := Options{Format: Pretty, Width: width, Wrap: wrap}
				p := Fit(tbl, o)
				if p.Layout != LayoutGrid || !slices.ContainsFunc(p.Cols, func(c PlacedColumn) bool { return optional[c.Index] }) {
					continue
				}
				floor := floors(tbl, headingsOf(tbl), natural, stylesFor(o), title)
				short, apart := 0, 0
				for _, c := range p.Cols {
					half := min(natural[c.Index], width/2)
					switch {
					case c.Index == title:
						short += max(0, half-c.Width)
						apart += max(0, c.Width-half)
					case !optional[c.Index]:
						short += max(0, natural[c.Index]-c.Width)
					case names(tbl.Columns[c.Index], false):
						apart += c.Width - floor[c.Index]
					}
				}
				if wrap {
					apart = 0
				}
				if short > apart {
					t.Errorf("%v at %d, wrap %v: an optional column took %d cells from the required ones and the title, more than the %d given to tell names apart",
						shownNames(tbl, p), width, wrap, short, apart)
				}
			}
		}
	}
}

// sentencesTable is a listing told by two sentences, which take any line there is, with
// how long is left of each row beside them.
func sentencesTable(left view.Column) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "Call"}, {Name: "Subject"}, {Name: "Would Do"}, left}}
	for i, m := range deployMessages {
		t.Add(view.Plain(deployServices[i]), view.Plain(m), view.Plain(m), view.Plain(fmt.Sprintf("%dm59s", i)))
	}
	return t
}

// A sentence that is cut shorter still says what it is about, and a figure that is
// left off says nothing. So on a line with the room of a wide terminal the last
// column a table gives up is kept beside its text when it is a short figure, which
// costs a sentence a word or two; anything wider, and anything that is itself text,
// still waits for the text to be whole.
func TestAShortFigureIsKeptBesideTextOnAWideLine(t *testing.T) {
	for _, tc := range []struct {
		column view.Column
		width  int
		want   bool
	}{
		{view.Column{Name: "Expires In", Kind: view.KindDuration, Priority: 1}, 200, true},
		{view.Column{Name: "Expires In", Kind: view.KindDuration, Priority: 1}, 100, true},
		{view.Column{Name: "Expires In", Kind: view.KindDuration, Priority: 1}, 96, true},
		{view.Column{Name: "Expires In", Kind: view.KindDuration, Priority: 1}, 95, false},
		{view.Column{Name: "Budget", Kind: view.KindNumber, Priority: 3}, 100, true},
		{view.Column{Name: "Expires In This", Kind: view.KindDuration, Priority: 1}, 100, false},
		{view.Column{Name: "Expires In", Priority: 1}, 100, false},
	} {
		for _, keepGrid := range []bool{true, false} {
			tbl := sentencesTable(tc.column)
			p := Fit(tbl, Options{Format: Pretty, Width: tc.width, KeepGrid: keepGrid})
			if got := widthOf(tbl, p, tc.column.Name) > 0; got != tc.want {
				t.Errorf("%+v at %d: shown %v, want %v: %v", tc.column, tc.width, got, tc.want, shownNames(tbl, p))
			}
		}
	}
}

// Only text gives its room up for one, and only for one: the title keeps half the
// line, a name and the reason of a status all they need, and the next column to be
// let in finds the text owed all of its own again.
func TestAShortFigureTakesNothingButTextsRoom(t *testing.T) {
	left := view.Column{Name: "Left", Kind: view.KindDuration, Priority: 1}
	wide := sentencesTable(left)
	wide.Columns = append(wide.Columns, view.Column{Name: "Age", Kind: view.KindDuration, Priority: 2})
	for i := range wide.Rows {
		wide.Rows[i] = append(wide.Rows[i], "3h")
	}
	if got := shownNames(wide, Fit(wide, Options{Format: Pretty, Width: 120})); !slices.Equal(got, []string{"Call", "Subject", "Would Do", "Left"}) {
		t.Errorf("the columns shown are %v, want the one that is given up last let in and no other", got)
	}
	for _, kind := range []view.Column{
		{Name: "Subject", Role: view.RoleTitle}, {Name: "Subject", Kind: view.KindStatus}, {Name: "Subject", Kind: view.KindName},
	} {
		tbl := sentencesTable(left)
		tbl.Columns[1] = kind
		tbl.Columns[2] = view.Column{Name: "Bytes", Kind: view.KindBytes}
		for i := range tbl.Rows {
			tbl.Rows[i][2] = "1234567890 1234567890 1234567890"
		}
		if p := Fit(tbl, Options{Format: Pretty, Width: 100}); widthOf(tbl, p, "Left") > 0 {
			t.Errorf("a column %+v gave its room up for a figure: %v", kind, shownNames(tbl, p))
		}
	}
}

// Only what still says the same narrower pays for a figure: a sentence, which is read
// from its first word, and a value that wraps. A path, a URL or an id that is cut
// already is as wide with the figure beside it as it would be without, or a terminal a
// column wider would show less of which environment a key is in; and where nothing on
// the row can pay, the figure is what goes.
func TestAShortFigureCutsNoPathShorter(t *testing.T) {
	left := view.Column{Name: "Left", Kind: view.KindDuration, Priority: 1}
	const key = "production/fixtures/postgres/primary/root-password-of-the-billing-database-and-its-replicas"
	for name, tc := range map[string]struct {
		column view.Column
		value  string
		pays   bool
	}{
		"a sentence":       {view.Column{Name: "From"}, "the exports of the billing team, moved there by the job that runs every night at three", true},
		"a key that wraps": {view.Column{Name: "From", Whole: true}, key, true},
		"a key":            {view.Column{Name: "From"}, key, false},
		"a URL":            {view.Column{Name: "From"}, "s3://production-billing-exports/2026/12/customers-of-the-billing-database-and-its-replicas.csv", false},
		"an id":            {view.Column{Name: "From"}, "sha256-9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08-linux-arm64", false},
	} {
		for _, does := range []string{"", deployMessages[0] + ", " + deployMessages[1]} {
			tbl := view.Table{Columns: []view.Column{{Name: "Call"}, tc.column, {Name: "Would Do"}, left}}
			tbl.Add(view.Plain("api"), view.Plain(tc.value), view.Plain(does), view.Plain("9m59s"))
			tbl.Add(view.Plain("web"), view.Plain("—"), view.Plain("—"), view.Plain("9m59s"))
			without := pick(tbl, []int{0, 1, 2})
			for width := 96; width <= 140; width++ {
				with := Fit(tbl, Options{Format: Pretty, Width: width})
				alone := Fit(without, Options{Format: Pretty, Width: width})
				got, had := widthOf(tbl, with, "From"), widthOf(without, alone, "From")
				if !tc.pays && got < had {
					t.Errorf("%s has %d cells at %d beside the figure and %d without it", name, got, width, had)
				}
				if shown := widthOf(tbl, with, "Left") > 0; !shown && (tc.pays || does != "" && width >= 100) {
					t.Errorf("beside %s and %q the figure is not shown at %d", name, does, width)
				}
			}
		}
	}
}

// Nor does a status its table can do without have its reason before the columns no row can
// be read without are whole, which is what lets it in. Text it had to wait for was then cut
// for it, being drawn wider only after what a status says.
func TestAStatusATableCanDoWithoutTakesNothingFromTheOthers(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{
		{Name: "App", Role: view.RoleTitle}, {Name: "Waits For"}, {Name: "Operation", Kind: view.KindStatus, Priority: 1},
	}}
	const waits = "the database, and the schema the job before it writes"
	tbl.Add(view.Plain("billing"), view.Plain(waits), view.Plain("failed: the hook did not finish in the ten minutes it was given"))
	tbl.Add(view.Plain("search"), view.Plain("nothing"), view.Plain("ok"))
	for _, o := range []Options{{Format: Pretty, Screen: true}, {Format: Pretty, Screen: true, Cursor: true, KeepGrid: true}} {
		shown, whole := 0, 0
		for o.Width = 40; o.Width <= 160; o.Width++ {
			p := Fit(tbl, o)
			if p.Layout == LayoutRecords || widthOf(tbl, p, "Operation") < 0 {
				continue
			}
			if shown++; widthOf(tbl, p, "Waits For") < len(waits) {
				t.Errorf("%d cells: %d of %d for the text beside a status the table can do without", o.Width, widthOf(tbl, p, "Waits For"), len(waits))
			}
			if widthOf(tbl, p, "Operation") >= len("failed: the hook did not finish in the ten minutes it was given") {
				whole++
			}
		}
		if shown == 0 || whole == 0 || whole == shown {
			t.Errorf("the status was shown at %d widths and whole at %d of them, so nothing was asked of it", shown, whole)
		}
	}
}

func headingsOf(t view.Table) []string {
	out := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		out[i] = heading(c, SortMark{}, unicodeGlyphs)
	}
	return out
}

// A cell more of width is never a column less: what a wider terminal shows
// is what a narrower one did and more, and a grid never turns back into
// records as the terminal widens.
func TestAWiderTerminalNeverShowsFewerColumns(t *testing.T) {
	for _, tbl := range []view.Table{deploysTable(12), rankedDeploys(), pathsTable(12), commitsTable(), podTable(), findingsTable(), eventsTable(true),
		sentencesTable(view.Column{Name: "Left", Kind: view.KindDuration, Priority: 1})} {
		var before Plan
		for width := 20; width <= 260; width++ {
			p := Fit(tbl, Options{Format: Pretty, Width: width})
			if width > 20 {
				if before.Layout == LayoutGrid && p.Layout == LayoutRecords {
					t.Errorf("%v: a grid at %d is records at %d", shownNames(tbl, before), width-1, width)
				}
				if before.Layout == LayoutGrid {
					for _, c := range before.Cols {
						if !slices.ContainsFunc(p.Cols, func(d PlacedColumn) bool { return d.Index == c.Index }) {
							t.Errorf("%s is shown at %d and not at %d", tbl.Columns[c.Index].Name, width-1, width)
						}
					}
				}
			}
			before = p
		}
	}
}

// The cursor's gutter is charged to the width: the columns fit beside it.
func TestTheCursorsLeadIsChargedToTheWidth(t *testing.T) {
	p := Fit(pathsTable(12), Options{Format: Pretty, Width: 80, Cursor: true})
	if p.Lead != 2 {
		t.Fatalf("lead = %d, want 2", p.Lead)
	}
	if got := widthOf(pathsTable(12), p, "Path"); got != 52 {
		t.Errorf("the path is %d wide beside a lead of 2, want the 54 it has without one less 2", got)
	}
}
