package cli

import (
	"fmt"
	"slices"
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
		{false, "commits", commitsTable(), 120, LayoutGrid, everyCommit, "Subject", 81},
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

// What a grid draws never runs past the width it was given.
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
// or the title past its half.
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
	for _, tbl := range []view.Table{deploysTable(12), rankedDeploys(), pathsTable(12), commitsTable(), podTable(), findingsTable(), eventsTable(true)} {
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
