package cli

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A tile is a box a third of a screen wide that is read at a glance, and the
// table in it is the same table a page draws, fitted under rules of its own:
// nothing but the title is held on to, a tile never turns into records, and
// what a glance has no use for goes first.

// tileOpts is how a host draws a tile: pretty, on a screen, to a width.
func tileOpts(width int) Options {
	return Options{Format: Pretty, NoColor: true, Screen: true, Tile: true, Width: width}
}

func drawTile(t *testing.T, v view.View, o Options) []string {
	t.Helper()
	var buf bytes.Buffer
	if err := Render(&buf, v, o); err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
}

// ranked is a list of services with one column of every kind a tile ranks,
// written left to right in an order that is not the ranking: the id before the
// text, the figure and the time after it, the verdict near the end, and the
// declared priority last, so that no column is dropped by its place alone.
func ranked() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Service"},
		{Name: "Build", Role: view.RoleID},
		{Name: "Team"},
		{Name: "Region"},
		{Name: "Runbook"},
		{Name: "Replicas", Kind: view.KindNumber},
		{Name: "Age", Kind: view.KindDuration},
		{Name: "Health", Kind: view.KindStatus},
		{Name: "Pager", Priority: 1},
	}}
	services := []string{"orbit-api", "orbit-worker", "billing-gateway", "search-indexer"}
	teams := []string{"payments", "platform", "growth", "discovery"}
	regions := []string{"eu-west-1", "us-east-2", "ap-south-1", "eu-north-1"}
	health := []string{"ok", "ok", "degraded", "ok"}
	for i, s := range services {
		runbook := ""
		if i == 2 {
			runbook = "wiki/billing-gateway"
		}
		t.Add(view.Plain(s), view.Plain(fmt.Sprintf("bld_%06d", 417200+i*17)), view.Plain(teams[i]), view.Plain(regions[i]),
			view.Plain(runbook), view.Number(fmt.Sprint(2+i), float64(2+i)), view.Plain(fmt.Sprintf("%dh", 1+i*5)),
			view.Plain(health[i]), view.Plain(fmt.Sprintf("pager-%d", i)))
	}
	return t
}

// The order the columns of ranked are given up in, first to go first: the
// declared priority, the id, the one column that is mostly empty, the plain
// text from the right, the figure, the time, and the verdict last of all.
var rankedGoes = []string{"Pager", "Build", "Runbook", "Region", "Team", "Replicas", "Age", "Health"}

func namesOf(t view.Table, p Plan) []string {
	var out []string
	for _, c := range p.Cols {
		out = append(out, t.Columns[c.Index].Name)
	}
	return out
}

// What a tile shows at any width is the front of one ranking: the title, then
// the columns in the reverse of the order they are given up in, as many as
// fit, so a wider box shows what a narrower one did and more. No column is
// kept ahead of one that outranks it, whatever its place in the table.
func TestATileGivesColumnsUpInTheOrderOfTheRanking(t *testing.T) {
	tbl := ranked()
	keep := slices.Clone(rankedGoes)
	slices.Reverse(keep)
	before := 0
	for width := 12; width <= 160; width++ {
		p := Fit(tbl, tileOpts(width))
		if p.Layout != LayoutGrid {
			t.Fatalf("a tile of %d cells is %v, and a tile is never records", width, p.Layout)
		}
		shown := namesOf(tbl, p)
		if !slices.Contains(shown, "Service") {
			t.Fatalf("%d cells: the title is gone: %v", width, shown)
		}
		want := map[string]bool{"Service": true}
		for _, name := range keep[:len(shown)-1] {
			want[name] = true
		}
		for _, name := range shown {
			if !want[name] {
				t.Errorf("%d cells: shows %v, which is not the title and the first %d of %v", width, shown, len(shown)-1, keep)
				break
			}
		}
		if len(shown) < before {
			t.Errorf("%d cells shows %d columns and %d cells showed %d: a wider tile shows fewer", width, len(shown), width-1, before)
		}
		before = len(shown)
	}
	if before != len(tbl.Columns) {
		t.Errorf("160 cells shows %d of %d columns, so the ranking was never walked to its end", before, len(tbl.Columns))
	}
}

// The same ranking at the widths a tile is drawn at, pinned: where the plain
// column on the right goes before the one on its left, the mostly empty
// column before either, and the verdict outlives everything but the title.
func TestATileKeepsTheseColumnsAtTheseWidths(t *testing.T) {
	tbl := ranked()
	for _, tc := range []struct {
		width int
		shown []string
	}{
		{24, []string{"Service", "Health"}},
		{32, []string{"Service", "Age", "Health"}},
		{40, []string{"Service", "Replicas", "Age", "Health"}},
		{60, []string{"Service", "Team", "Replicas", "Age", "Health"}},
		{70, []string{"Service", "Team", "Region", "Replicas", "Age", "Health"}},
		{80, []string{"Service", "Team", "Region", "Runbook", "Replicas", "Age", "Health"}},
		{100, []string{"Service", "Build", "Team", "Region", "Runbook", "Replicas", "Age", "Health"}},
		{110, []string{"Service", "Build", "Team", "Region", "Runbook", "Replicas", "Age", "Health", "Pager"}},
	} {
		got := namesOf(tbl, Fit(tbl, tileOpts(tc.width)))
		if !slices.Equal(got, tc.shown) {
			t.Errorf("%d cells shows %v, want %v", tc.width, got, tc.shown)
		}
	}
}

// A declared title is the title, and with none it is the first column that is
// not an id: the column a row is read by is the one that is kept.
func TestATilesTitleIsTheOneTheTableNames(t *testing.T) {
	deploys := view.Table{Columns: []view.Column{
		{Name: "Deploy", Role: view.RoleID}, {Name: "Service"}, {Name: "Message", Role: view.RoleTitle}, {Name: "Health", Kind: view.KindStatus},
	}}
	deploys.Add(view.Plain("dep_01JFZK3Q8F7M2N4P6R8T0V1000XA"), view.Plain("orbit-api"), view.Plain("retry the upstream token exchange"), view.Plain("ok"))
	deploys.Add(view.Plain("dep_01JFZK3Q8F7M2N4P6R8T0V1037XA"), view.Plain("orbit-worker"), view.Plain("batch the outbound webhooks"), view.Plain("warn"))
	if got := namesOf(deploys, Fit(deploys, tileOpts(14))); !slices.Equal(got, []string{"Message"}) {
		t.Errorf("a declared title is not the column kept: %v", got)
	}
	deploys.Columns[2].Role = view.RoleNone
	if got := namesOf(deploys, Fit(deploys, tileOpts(14))); !slices.Equal(got, []string{"Service"}) {
		t.Errorf("with no declared title the first column that is not an id is not the one kept: %v", got)
	}
}

// The title is never given up. It is the last long column to be cut: while
// anything is drawn beside it it keeps half the line or its whole width, and
// with nothing beside it it takes all that is left of the line, cut with an
// ellipsis and not dropped.
func TestATilesTitleIsKeptAndCutLast(t *testing.T) {
	title := strings.Repeat("a-very-long-name-for-a-tile-", 3)
	tbl := view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "State", Kind: view.KindStatus}, {Name: "Age", Kind: view.KindDuration}}}
	for i := range 3 {
		tbl.Add(view.Plain(fmt.Sprintf("%s%d", title, i)), view.Plain([]string{"ok", "warn", "ok"}[i]), view.Plain(fmt.Sprintf("%dh", i+1)))
	}
	natural := lipgloss.Width(title) + 1
	for width := 8; width <= 120; width++ {
		p := Fit(tbl, tileOpts(width))
		got := widthOf(tbl, p, "Name")
		if got < 0 {
			t.Fatalf("%d cells: the title is gone", width)
		}
		if len(p.Cols) > 1 && got < min(natural, max(minCut, width/2)) {
			t.Errorf("%d cells: the title is %d wide beside %d other columns, under half the line", width, got, len(p.Cols)-1)
		}
		if len(p.Cols) == 1 && got != min(natural, width) {
			t.Errorf("%d cells: the title alone is %d wide, want all the line it has, %d", width, got, min(natural, width))
		}
		lines := drawTile(t, tbl, tileOpts(width))
		if len(lines) != 4 {
			t.Fatalf("%d cells: %d lines for a heading and three rows:\n%s", width, len(lines), strings.Join(lines, "\n"))
		}
		for _, l := range lines {
			if w := lipgloss.Width(l); w > width {
				t.Errorf("%d cells: a line is %d wide: %q", width, w, l)
			}
		}
	}
}

// A tile never turns into records, at any width: a block a row in a box that
// has a handful of lines is what a glance cannot afford, and a table the page
// would draw as records is the title and what fits beside it.
func TestATileIsNeverRecords(t *testing.T) {
	for name, tbl := range map[string]view.Table{
		"findings": findingsTable(), "deploys": deploysTable(12), "ranked deploys": rankedDeploys(),
		"pods": podTable(), "commits": commitsTable(), "ranked": ranked(),
	} {
		for width := 8; width <= 200; width += 3 {
			p := Fit(tbl, tileOpts(width))
			if p.Layout != LayoutGrid || len(p.Cols) == 0 {
				t.Errorf("%s at %d: layout %v with %d columns", name, width, p.Layout, len(p.Cols))
				continue
			}
			lines := drawTile(t, tbl, tileOpts(width))
			if !isGrid(strings.Join(lines, "\n")) {
				t.Errorf("%s at %d is not a grid:\n%s", name, width, strings.Join(lines, "\n"))
			}
			for _, l := range lines {
				if w := lipgloss.Width(l); w > width {
					t.Errorf("%s at %d: a line is %d cells: %q", name, width, w, l)
				}
			}
		}
	}
	if p := Fit(findingsTable(), Options{Format: Pretty, Screen: true, Width: 40}); p.Layout != LayoutRecords {
		t.Fatal("the page draws this table as grid at 40 cells, so a tile has nothing to be different from")
	}
}

// A column its table can do without is on a tile once the row's name is whole
// beside it, and never for some of the name: a note's number is for the next
// command, which nobody types from a dashboard, and the end of its title is what
// the note is about. A column the table did not rank is let in beside half the
// line.
func TestAColumnATileCanDoWithoutTakesNothingFromTheTitle(t *testing.T) {
	build := func(priority int) view.Table {
		tbl := view.Table{Columns: []view.Column{
			{Name: "Due", Kind: view.KindStatus},
			{Name: "ID", Kind: view.KindNumber, Priority: priority},
			{Name: "Note", Role: view.RoleTitle},
		}}
		tbl.Add(view.Plain("OVERDUE 3d"), view.Count(1), view.Plain("rotate the staging key"))
		tbl.Add(view.Plain("today"), view.Count(2), view.Plain("call the dentist"))
		return tbl
	}
	// Ten cells of when, two between, and the twenty-two of the longer title.
	whole := 10 + columnGap + len("rotate the staging key")
	for width := 24; width <= 60; width++ {
		shown := namesOf(build(1), Fit(build(1), tileOpts(width)))
		if want := width >= whole+columnGap+len("ID"); slices.Contains(shown, "ID") != want {
			t.Errorf("%d cells shows %v, want the number there %v", width, shown, want)
		}
		if width >= whole && widthOf(build(1), Fit(build(1), tileOpts(width)), "Note") != len("rotate the staging key") {
			t.Errorf("%d cells: the title is cut beside a column the table can do without", width)
		}
	}
	if shown := namesOf(build(0), Fit(build(0), tileOpts(whole))); !slices.Contains(shown, "ID") {
		t.Errorf("a column nobody ranked is kept off the tile: %v", shown)
	}
}

// The same is true of every column its table cannot do without, whatever a table holds:
// one that declares a priority is on a tile once all the others are whole beside it. Let
// in beside each of them at its least, it had a share of what the line had to spare: two
// columns nobody glances at left nine cells to the one that said where an image out of
// support runs.
//
// But for one that rows are told apart by, which has the cells that tell two of them
// apart before any column has more than its least (allocate).
func TestAColumnATileCanDoWithoutIsShownOnlyBesideTheOthersWhole(t *testing.T) {
	seed := rand.Uint64()
	r, seen := viewtest.Rand(seed), 0
	for n := range 150 {
		tbl := viewtest.Table(r, 4)
		natural, title := Fit(tbl, tileOpts(10_000)), tbl.TitleColumn()
		can := func(c PlacedColumn) bool { return c.Index != title && tbl.Columns[c.Index].Priority > 0 }
		tells := func(c PlacedColumn) bool { return can(c) && tellsRows(tbl.Columns, c.Index, title) }
		for width := 20; width <= 220; width += 20 {
			p := Fit(tbl, tileOpts(width))
			if !slices.ContainsFunc(p.Cols, can) || slices.ContainsFunc(p.Cols, tells) {
				continue
			}
			seen++
			for _, c := range p.Cols {
				// A usage is drawn whole or not at all, and is wider yet where it has a bar.
				if can(c) || tbl.Columns[c.Index].Kind == view.KindUsage {
					continue
				}
				name := tbl.Columns[c.Index].Name
				if whole := widthOf(tbl, natural, name); c.Width < whole {
					t.Errorf("seed %d, table %d on %d cells: %s has %d of its %d beside a column the table can do without: %v",
						seed, n, width, name, c.Width, whole, namesOf(tbl, p))
				}
			}
		}
	}
	if seen < 40 {
		t.Fatalf("seed %d: such a column was on a tile %d times, too few to say anything", seed, seen)
	}

	// What the others leave is its own.
	const image, cites = "image redis:6.2.1", "A03:2025 Software Supply Chain Failures"
	tbl := view.Table{Columns: []view.Column{{Name: "Check"}, {Name: "Reference", Priority: 1}}}
	tbl.Add(view.Plain(image), view.Plain(cites))
	tbl.Add(view.Plain("kubelets"), view.Plain("CWE-1104"))
	if got := widthOf(tbl, Fit(tbl, tileOpts(len(image)+columnGap+len(cites))), "Reference"); got != len(cites) {
		t.Errorf("it has %d cells of the %d there are for it", got, len(cites))
	}
}

// "open" down a list of open notes tells no row from another, so a column that holds
// the same in every row of several is the first thing a tile goes without, unnamed:
// it is on one that has the room for it whole beside every other column whole, and
// takes no cell from any of them. A page keeps it whatever the width, and a lone row
// is not "the same as the others", so it keeps its columns.
func TestAColumnTheSameInEveryRowTakesOnlyTheRoomATileHasToSpare(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "Note"}, {Name: "State"}, {Name: "Owner"}}}
	tbl.Add(view.Plain("call the dentist"), view.Plain("open"), view.Plain("ada"))
	tbl.Add(view.Plain("write the notes"), view.Plain("open"), view.Plain("grace"))
	tbl.Add(view.Plain("file the report"), view.Plain("open"), view.Plain("ada"))
	whole := len("call the dentist") + columnGap + len("State") + columnGap + len("Owner")
	for width := 20; width <= 100; width++ {
		tile := strings.Join(drawTile(t, tbl, tileOpts(width)), "\n")
		if got, want := strings.Contains(tile, "STATE") && strings.Contains(tile, "open"), width >= whole; got != want {
			t.Errorf("%d cells: the column that says the same in every row is on the tile %v, want %v:\n%s", width, got, want, tile)
		}
		if strings.Contains(tile, "hidden") {
			t.Errorf("%d cells: the tile names what it left off:\n%s", width, tile)
		}
		if !strings.Contains(tile, "NOTE") {
			t.Errorf("%d cells: the title is gone:\n%s", width, tile)
		}
		if width >= whole && !strings.Contains(tile, "call the dentist") {
			t.Errorf("%d cells: the column took cells from the title:\n%s", width, tile)
		}
		page := tileOpts(width)
		page.Tile = false
		if out := strings.Join(drawTile(t, tbl, page), "\n"); !strings.Contains(out, "open") {
			t.Errorf("%d cells: a page lost the column for being like its neighbours:\n%s", width, out)
		}
	}
	tbl.Rows = tbl.Rows[:1]
	if out := strings.Join(drawTile(t, tbl, tileOpts(60)), "\n"); !strings.Contains(out, "STATE") {
		t.Errorf("a lone row lost a column for being like its neighbours, which it has none of:\n%s", out)
	}
}

// databases is a list of clusters that are all well: what it is opened for, whether
// they are, is the same word in every row.
func databases() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Namespace"},
		{Name: "Cluster", Role: view.RoleTitle},
		{Name: "Status", Kind: view.KindStatus},
		{Name: "Backup"},
		{Name: "Ready"},
		{Name: "Primary"},
		{Name: "Phase", Priority: 1},
	}}
	for _, name := range []string{"orders", "billing", "search"} {
		t.Add(view.Plain("team-"+name), view.Plain(name+"-db"), view.Plain("ok"), view.Plain("7h ago"),
			view.Plain("2/2"), view.Plain(name+"-db-1"), view.Plain("healthy"))
	}
	return t
}

// A panel of databases that are all well says so where it has the room: with those
// columns off it whatever its width, forty empty cells stood beside three names and
// nothing said that they were backed up. What grades comes back first, the plain ones
// after it in the order a tile keeps them, and the one the table can do without does
// not: it has two reasons to be off.
func TestATileWithRoomSaysThatEveryRowIsWell(t *testing.T) {
	tbl := databases()
	names := len("team-billing") + columnGap + len("billing-db") + columnGap + len("billing-db-1")
	status := names + columnGap + len("Status")
	backup := status + columnGap + len("Backup")
	ready := backup + columnGap + len("Ready")
	for _, tc := range []struct {
		width int
		want  []string
	}{
		{names, []string{"Namespace", "Cluster", "Primary"}},
		{status - 1, []string{"Namespace", "Cluster", "Primary"}},
		{status, []string{"Namespace", "Cluster", "Status", "Primary"}},
		{backup - 1, []string{"Namespace", "Cluster", "Status", "Primary"}},
		{backup, []string{"Namespace", "Cluster", "Status", "Backup", "Primary"}},
		{ready, []string{"Namespace", "Cluster", "Status", "Backup", "Ready", "Primary"}},
		{200, []string{"Namespace", "Cluster", "Status", "Backup", "Ready", "Primary"}},
		{0, []string{"Namespace", "Cluster", "Status", "Backup", "Ready", "Primary"}},
	} {
		plan := Fit(tbl, tileOpts(tc.width))
		if got := namesOf(tbl, plan); !slices.Equal(got, tc.want) {
			t.Errorf("%d cells shows %v, want %v", tc.width, got, tc.want)
		}
		if len(plan.Hidden) > 0 {
			t.Errorf("%d cells names what it left off: %v", tc.width, plan.Hidden)
		}
	}
}

// The bar beside a usage is not given up for a column that says nothing new, and a
// wider tile never shows fewer columns for having drawn the bars.
func TestAColumnTheSameInEveryRowCostsATileNoBar(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "Node"}, {Name: "CPU", Kind: view.KindUsage}, {Name: "OS"}}}
	for i, cpu := range []string{"41%", "72%", "18%"} {
		tbl.Add(view.Plain(fmt.Sprintf("node-%d", i)), view.Plain(cpu), view.Plain("v1"))
	}
	bars, shown := false, 0
	for width := 10; width <= 80; width++ {
		plan := Fit(tbl, tileOpts(width))
		if bars && !plan.Bars {
			t.Errorf("%d cells: the bars a narrower tile has are gone", width)
		}
		if len(plan.Cols) < shown {
			t.Errorf("%d cells shows %v, fewer than a narrower tile", width, namesOf(tbl, plan))
		}
		if slices.Contains(namesOf(tbl, plan), "OS") && !plan.Bars {
			t.Errorf("%d cells: the column is there and the bars are not", width)
		}
		bars, shown = plan.Bars, len(plan.Cols)
	}
	if !bars || shown != 3 {
		t.Errorf("80 cells has bars %v and %d columns, want them and all three", bars, shown)
	}
}

// What a column says in every row is what the table lets go of for it, the
// dash included: a column of nothing is left off a tile as it is a page, and not
// named, since a tile has no key to show it with.
func TestAnEmptyColumnIsLeftOffATileWithoutANote(t *testing.T) {
	tbl := tilesTable()
	tile := strings.Join(drawTile(t, tbl, tileOpts(60)), "\n")
	for _, gone := range []string{"PROFILE", "SECTION", "WITH", "hidden", "empty"} {
		if strings.Contains(tile, gone) {
			t.Errorf("%q is on the tile:\n%s", gone, tile)
		}
	}
	o := tileOpts(24)
	o.HiddenHint = "--wide shows all"
	if out := strings.Join(drawTile(t, ranked(), o), "\n"); strings.Contains(out, "hidden") || strings.Contains(out, "--wide") {
		t.Errorf("a tile names the columns it left off:\n%s", out)
	}
}

// certs is a list of hosts one of which did not answer: its reason is the status
// cell, and it is eighty-odd cells.
func certs() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Target"},
		{Name: "Expires", Kind: view.KindTimestamp},
		{Name: "In", Kind: view.KindDuration},
		{Name: "Status", Kind: view.KindStatus},
	}}
	t.Add(view.Plain("alpha.example.invalid"), view.Plain("2026-10-28"), view.Plain("9d"), view.Plain("WARN <30d"))
	t.Add(view.Plain("bravo.example.invalid"), view.Plain("2027-05-06"), view.Plain("199d"), view.Plain("ok"))
	t.Add(view.Plain("charlie.example.invalid"), view.Plain("-"), view.Plain("-"),
		view.Plain("ERROR: connecting to charlie.example.invalid:8443: dial tcp 192.0.2.7:8443: connect: connection refused"))
	return t
}

// **A long status cell takes the verdict off every row of a tile.** One host
// that did not answer put eighty-five cells in the column that grades, and the
// column was dropped for being wider than the box, which took the verdict of the
// hosts that did answer off the screen with it. A verdict's first word is the
// verdict and the rest is its reason, so the column is cut to the room there
// is, with an ellipsis, before it goes, and the first word stays whole.
func TestAGradingColumnIsSqueezedBeforeItIsDropped(t *testing.T) {
	tbl := certs()
	for _, width := range []int{34, 36, 40, 60} {
		lines := drawTile(t, tbl, tileOpts(width))
		if !strings.Contains(lines[0], "STATUS") {
			t.Errorf("%d cells: the column that grades is gone:\n%s", width, strings.Join(lines, "\n"))
		}
		for i, want := range []string{"WARN <30d", "ok", "ERROR:"} {
			if !strings.Contains(lines[i+1], want) {
				t.Errorf("%d cells: row %d lost its verdict %q: %q", width, i, want, lines[i+1])
			}
		}
		if !strings.Contains(lines[3], "…") {
			t.Errorf("%d cells: the long reason is not cut: %q", width, lines[3])
		}
		for i, want := range []string{"alpha", "bravo", "charlie"} {
			if !strings.HasPrefix(lines[i+1], want) {
				t.Errorf("%d cells: row %d is not named any more, so two hosts read alike: %q", width, i, lines[i+1])
			}
		}
	}
}

// A glance is for a verdict, so a column that grades may take the title's half
// of the line down to the title's floor when its verdict does not fit beside
// more of the title, and nothing else may: a column that cannot be cut, of the
// same width, is kept off the tile and the title keeps its half. The verdict's own floor is not
// cut into, so where the verdict does not fit beside even a title cut to its
// floor the column goes.
func TestAVerdictTakesTheTitlesShareBeforeItIsDropped(t *testing.T) {
	build := func(kind view.ColumnKind) view.Table {
		tbl := view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "Phase", Kind: kind}}}
		for i, name := range []string{"billing-gateway-6b7c8d9e4-j5h2r", "orbit-api-7d9f8b6c5-x2k4q", "search-indexer-1"} {
			tbl.Add(view.Plain(name), view.Plain([]string{"Running", "RetryingForever", "Pending"}[i]))
		}
		return tbl
	}
	graded, figure := build(view.KindStatus), build(view.KindDuration)
	for width, shown := range map[int][]string{36: {"Name", "Phase"}, 32: {"Name", "Phase"}, 28: {"Name", "Phase"}, 24: {"Name"}} {
		p := Fit(graded, tileOpts(width))
		if got := namesOf(graded, p); !slices.Equal(got, shown) {
			t.Errorf("%d cells: a verdict column shows %v, want %v", width, got, shown)
		}
		if got := widthOf(graded, p, "Name"); got < minCut {
			t.Errorf("%d cells: the title is %d wide, under its floor", width, got)
		}
	}
	if got := namesOf(figure, Fit(figure, tileOpts(32))); !slices.Equal(got, []string{"Name"}) {
		t.Errorf("a column that is not a verdict took the title's half of the line: %v", got)
	}
}

// A verdict is still its colour when its reason is cut: the grade is read from
// the whole cell, so a red ERROR stays red, and the cut reason after it is plain.
func TestACutVerdictKeepsItsFirstWordsColour(t *testing.T) {
	tbl := certs()
	o := tileOpts(34)
	o.NoColor = false
	lines := drawTile(t, tbl, o)
	dead := ansi.Strip(lines[3])
	cut := strings.TrimSpace(dead[strings.Index(dead, "ERROR"):])
	if !strings.HasSuffix(cut, "…") {
		t.Fatalf("the reason was not cut, so this proves nothing: %q", cut)
	}
	if want := theme.CellStyle(tbl, 2, 3).Render("ERROR") + strings.TrimPrefix(cut, "ERROR"); !strings.Contains(lines[3], want) {
		t.Errorf("the cut reason %q is not drawn in the colour of its verdict:\n%q", cut, lines[3])
	}
	if theme.CellStyle(tbl, 2, 3).Render("x") == theme.Plain.Render("x") {
		t.Fatal("the fixture's verdict has no colour, so the check says nothing")
	}
}

// The prose goes before the verdict does: a path is what a box gives up when
// it cannot hold the path and the grade, because a glance is for a verdict.
func TestAPlainColumnGoesBeforeTheVerdictDoes(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{
		{Name: "Target"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Where"},
	}}
	tbl.Add(view.Plain("kubectl-cnpg"), view.Plain("info lookup forbidden — the latest-version lookup needs a token"), view.Plain("/Users/ada/.krew/bin/kubectl-cnpg"))
	tbl.Add(view.Plain("stern"), view.Plain("outdated"), view.Plain("/opt/homebrew/bin/stern"))
	narrow := drawTile(t, tbl, tileOpts(30))
	if strings.Contains(narrow[0], "WHERE") || !strings.Contains(narrow[0], "STATUS") {
		t.Errorf("at 30 cells the path outlived the grade:\n%s", strings.Join(narrow, "\n"))
	}
	if !strings.Contains(narrow[1], "info") || !strings.Contains(narrow[2], "outdated") {
		t.Errorf("a row lost its verdict:\n%s", strings.Join(narrow, "\n"))
	}
	wide := drawTile(t, tbl, tileOpts(100))
	for _, want := range []string{"TARGET", "STATUS", "WHERE"} {
		if !strings.Contains(wide[0], want) {
			t.Errorf("at 100 cells %s is gone:\n%s", want, strings.Join(wide, "\n"))
		}
	}
}

// A heading may be cut on a tile, where a page never cuts one: it is a name
// for a column the box has too little room for, and a column that is kept at
// its floor is kept for what is in it.
func TestAHeadingIsCutOnATileButNotOnAPage(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "Service"}, {Name: "Maintenance Window"}}}
	tbl.Add(view.Plain("orbit-api"), view.Plain("sun 03:00"))
	tbl.Add(view.Plain("billing"), view.Plain("sat 23:30"))
	tile := drawTile(t, tbl, tileOpts(24))
	if !strings.Contains(tile[0], "…") || strings.Contains(tile[0], "WINDOW") || !strings.Contains(tile[1], "sun 03:00") {
		t.Errorf("the heading is not cut to the column, or the cells are:\n%s", strings.Join(tile, "\n"))
	}
	// A page with no room for the whole heading draws records, whose label is
	// the name whole, and not a grid with the name cut.
	page := tileOpts(24)
	page.Tile = false
	if out := strings.ToLower(strings.Join(drawTile(t, tbl, page), "\n")); !strings.Contains(out, "maintenance window") || strings.Contains(out, "…") {
		t.Errorf("a page cut a heading:\n%s", out)
	}
}

// pods is n pods, with the last of them named by something much longer than
// the rest.
func pods(n int) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Name"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Restarts", Kind: view.KindNumber},
		{Name: "Node"}, {Name: "Age", Kind: view.KindDuration},
	}, Total: n}
	for i := range n {
		name := fmt.Sprintf("pod-%04d-abcdef", i)
		if i == n-1 {
			name = "a-pod-whose-name-is-much-longer-than-any-other-pod-in-the-list"
		}
		t.Add(view.Plain(name), view.Plain("Running"), view.Number(fmt.Sprint(i%3), float64(i%3)),
			view.Plain(fmt.Sprintf("node-%d", i%5)), view.Plain(fmt.Sprintf("%dd", i%40)))
	}
	return t
}

// Only MaxRows rows are drawn, and the columns are sized from every row: what
// a box shows of a long list is what it showed when the whole list was drawn.
func TestMaxRowsDrawsThatManyRowsAndMeasuresEveryOne(t *testing.T) {
	list := pods(500)
	whole := drawTile(t, list, tileOpts(40))
	if len(whole) != 501 {
		t.Fatalf("the whole list is %d lines, want a heading and its rows", len(whole))
	}
	if !strings.HasPrefix(strings.TrimSpace(whole[500]), "a-pod-whose-") {
		t.Fatalf("the last row is not the long one, so the measure is not tested:\n%s", whole[500])
	}
	o := tileOpts(40)
	o.MaxRows = 9
	cut := drawTile(t, list, o)
	if len(cut) != 10 || !slices.Equal(cut, whole[:10]) {
		t.Errorf("bounded at 9 the tile is %d lines, and what it draws is not the whole list's first ten:\n%s", len(cut), strings.Join(cut, "\n"))
	}
	if p, q := Fit(list, o), Fit(list, tileOpts(40)); !slices.Equal(p.Cols, q.Cols) {
		t.Errorf("a bound changed the columns: %v, and without it %v", p.Cols, q.Cols)
	}

	d, err := Draw(list, o)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Marks) != 10 {
		t.Errorf("%d rows were drawn for a bound of 9, a heading and nine rows being ten marks: %v", len(d.Marks)-1, d.Marks)
	}

	o.MaxRows = 1000
	if all := drawTile(t, list, o); !slices.Equal(all[:501], whole) {
		t.Error("a bound past the last row changed what is drawn")
	}
	o.MaxRows = 0
	if all := drawTile(t, list, o); !slices.Equal(all, whole) {
		t.Error("no bound did not draw every row")
	}
}

// What follows the rows is past the cut with them: the count and the cursor and
// the warnings are what a reader sees at the end of the list, and a reader who
// stopped at the ninth row has not got there. With every row drawn they follow
// the table as they follow a page's.
func TestMaxRowsLeavesTheFooterPastTheCut(t *testing.T) {
	list := pods(12)
	list.Total = 40
	list.Page = &view.Cursor{Next: "c7"}
	list.Warnings = []view.Error{{Code: "demo.partial", Message: "2 unreadable"}}
	o := tileOpts(40)
	o.MaxRows = 5
	if out := strings.Join(drawTile(t, list, o), "\n"); strings.Contains(out, "of 40") || strings.Contains(out, "c7") || strings.Contains(out, "unreadable") {
		t.Errorf("the footer was drawn under rows that were cut:\n%s", out)
	}
	o.MaxRows = 12
	out := strings.Join(drawTile(t, list, o), "\n")
	for _, want := range []string{"12 of 40 rows", "more rows after c7", "2 unreadable"} {
		if !strings.Contains(out, want) {
			t.Errorf("the footer lost %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "12 of 40 rows") != 1 || !strings.Contains(out, "12 of 40 rows · more rows after c7") {
		t.Errorf("the count and the cursor are not one line, as a page's are:\n%s", out)
	}
}

// What the renderer says under a table is the same under a tile as under a
// page, in the same words, at the same width.
func TestATilesFooterIsThePagesFooter(t *testing.T) {
	tbl := ranked()
	tbl.Total = 40
	tbl.Page = &view.Cursor{Next: "c7"}
	tbl.Warnings = []view.Error{{Code: "demo.partial", Message: "2 unreadable", Hint: "run it again"}}
	tail := func(o Options) []string {
		lines := drawTile(t, tbl, o)
		return lines[len(lines)-2:]
	}
	page := tileOpts(60)
	page.Tile = false
	if got, want := tail(tileOpts(60)), tail(page); !slices.Equal(got, want) {
		t.Errorf("a tile's footer is %q, a page's %q", got, want)
	}
}

// A tile drawn in ASCII draws every cut and every separator in ASCII, the
// footer's included.
func TestATileInASCIIIsASCII(t *testing.T) {
	list := deploysTable(5)
	list.Total = 40
	list.Page = &view.Cursor{Next: "c7"}
	cut := false
	for _, width := range []int{24, 32, 40, 60, 100} {
		o := tileOpts(width)
		o.ASCII = true
		out := strings.Join(drawTile(t, list, o), "\n")
		if r := nonASCII(out); r != "" {
			t.Errorf("%d cells: %q is not ASCII:\n%s", width, r, out)
		}
		cut = cut || strings.Contains(out, "...")
	}
	if !cut {
		t.Error("nothing was cut at any width, so the ellipsis was not tested")
	}
}

// Fill is a line chart's: a table in a tile is as wide as its columns say.
func TestFillNeverReachesATable(t *testing.T) {
	for _, width := range []int{24, 40, 100} {
		o := tileOpts(width)
		plain := drawTile(t, ranked(), o)
		o.Fill = true
		if got := drawTile(t, ranked(), o); !slices.Equal(got, plain) {
			t.Errorf("%d cells: Fill changed a tile:\n%s\nfrom\n%s", width, strings.Join(got, "\n"), strings.Join(plain, "\n"))
		}
	}
}

// Usage bars are a table's whole or nothing, a tile's too: drawn where the
// table with them fits, left off where it does not, and never what takes a
// column from the tile.
func TestATileDrawsUsageBarsOnlyWhereTheyFit(t *testing.T) {
	tbl := usageTable(view.KindUsage)
	if p := Fit(tbl, tileOpts(100)); !p.Bars {
		t.Error("no bars at 100 cells")
	}
	if p := Fit(tbl, tileOpts(20)); p.Bars {
		t.Error("bars at 20 cells, where they would take the room a column has")
	}
}

// The shortcut past lipgloss for printable ASCII measures what lipgloss does,
// and leaves what is not that to it.
func TestTextWidthIsWhatTheTerminalDraws(t *testing.T) {
	for _, s := range []string{
		"", " ", "pod-0001-abcdef", "a  b", "~/dev/rta", "naïve", "日本語", "ok ✓", "\x1b[31mred\x1b[0m", "a\tb", "a\nbb", "\x7f",
	} {
		if got, want := textWidth(s), lipgloss.Width(s); got != want {
			t.Errorf("textWidth(%q) = %d, lipgloss.Width = %d", s, got, want)
		}
	}
}

// What a tile of a long list costs: every row measured and nine of them drawn,
// as a dashboard draws it several times a frame.
func BenchmarkATileOfAListOfFiveHundred(b *testing.B) {
	list := pods(500)
	o := tileOpts(60)
	o.MaxRows = 9
	for b.Loop() {
		if err := Render(io.Discard, list, o); err != nil {
			b.Fatal(err)
		}
	}
}
