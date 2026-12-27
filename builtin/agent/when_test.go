package agent

import (
	"bytes"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/timefmt"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/usage"
	"github.com/this-is-tobi/rta/pkg/view"
)

// callsIn is a row of the tally with n model calls in the hour starting at, and
// invented names.
func callsIn(cli string, at time.Time, n int64) usage.Row {
	return usage.Row{Hour: at, Key: usage.Key{CLI: cli, Model: "demo-model"}, Counts: usage.Counts{Calls: n, Input: 100}}
}

// whenNow is the moment the grids here are drawn at, a Wednesday.
var whenNow = time.Date(2026, 12, 23, 15, 40, 0, 0, time.UTC)

// whenGrid is the grid of a When section, by weekday and hour.
func whenGrid(t *testing.T, rows []usage.Row, zone *time.Location) view.Chart {
	t.Helper()
	section, ok := whenSection(rows, whenNow, zone)
	if !ok {
		t.Fatal("no When section")
	}
	grid, isChart := section.View.(view.Chart)
	if !isChart {
		t.Fatalf("the section holds a %T", section.View)
	}
	return grid
}

// The cell of a weekday and an hour, by the names the grid gives them.
func whenCell(t *testing.T, grid view.Chart, day string, hour int) float64 {
	t.Helper()
	for _, s := range grid.Series {
		if s.Name == day {
			return s.Points[hour]
		}
	}
	t.Fatalf("no row %q", day)
	return 0
}

// The When section is a grid of seven rows, Monday first, and one column for
// each hour of the day, named by the hour, whatever the window holds: a column
// is the same hour from one page to the next, and a week that never ran at
// night still has the night.
func TestWhenIsAGridOfSevenWeekdaysAndTwentyFourHours(t *testing.T) {
	rows := []usage.Row{callsIn("claude", time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC), 2)}
	section, ok := whenSection(rows, whenNow, time.UTC)
	if !ok {
		t.Fatal("no When section")
	}
	if section.ID != "when" || section.Title != "When — model calls by weekday and hour" {
		t.Errorf("the section is %q %q", section.ID, section.Title)
	}
	grid := section.View.(view.Chart)
	if grid.Kind != view.ChartHeat || grid.Unit != "calls" {
		t.Errorf("the chart is %q in %q, want a heat chart of calls", grid.Kind, grid.Unit)
	}
	var days []string
	for _, s := range grid.Series {
		days = append(days, s.Name)
		if len(s.Points) != 24 {
			t.Errorf("%s has %d cells, want 24", s.Name, len(s.Points))
		}
	}
	if want := []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}; !slices.Equal(days, want) {
		t.Errorf("rows %v, want %v", days, want)
	}
	if len(grid.Labels) != 24 {
		t.Fatalf("%d column labels, want 24", len(grid.Labels))
	}
	for h, label := range grid.Labels {
		if label != strconv.Itoa(h) {
			t.Errorf("column %d is labelled %q", h, label)
		}
	}
}

// A call is counted in the hour it was made in the zone the page cuts its days
// in, so one at 23:30 on a Sunday is Monday's first hour for somebody an hour
// east of UTC, and the same call is Sunday's last for somebody on UTC. Every
// CLI's calls are in one cell: the page asks when the work happens, not whose.
func TestWhenCountsCallsInTheZoneTheDaysAreCutIn(t *testing.T) {
	sunday := time.Date(2026, 12, 20, 23, 0, 0, 0, time.UTC)
	wednesday := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	rows := []usage.Row{
		callsIn("claude", sunday, 3),
		callsIn("claude", wednesday, 2),
		callsIn("codex", wednesday, 4),
		{Hour: wednesday, Key: usage.Key{CLI: "copilot", Provider: usage.ProviderPlan}, Counts: usage.Counts{NanoAIU: 5_000_000_000}},
	}
	east := whenGrid(t, rows, time.FixedZone("east", 3600))
	for _, c := range []struct {
		day  string
		hour int
		want float64
	}{{"Mon", 0, 3}, {"Sun", 23, 0}, {"Wed", 15, 6}, {"Wed", 14, 0}} {
		if got := whenCell(t, east, c.day, c.hour); got != c.want {
			t.Errorf("an hour east of UTC: %s %d holds %v, want %v", c.day, c.hour, got, c.want)
		}
	}
	utc := whenGrid(t, rows, time.UTC)
	for _, c := range []struct {
		day  string
		hour int
		want float64
	}{{"Sun", 23, 3}, {"Mon", 0, 0}, {"Wed", 14, 6}} {
		if got := whenCell(t, utc, c.day, c.hour); got != c.want {
			t.Errorf("UTC: %s %d holds %v, want %v", c.day, c.hour, got, c.want)
		}
	}
}

// The grid points at the cell of the hour it is, in the zone the calls are
// counted in, so that a reader sees where in the week they are and does not count
// to it: at a quarter to midnight on a Sunday in UTC, it is already Monday for
// somebody an hour east of it.
func TestWhenPointsAtTheHourItIsNow(t *testing.T) {
	rows := []usage.Row{callsIn("claude", time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC), 2)}
	for _, c := range []struct {
		now  time.Time
		zone *time.Location
		day  string
		hour string
	}{
		{whenNow, time.UTC, "Wed", "15"},
		{time.Date(2026, 12, 20, 23, 45, 0, 0, time.UTC), time.UTC, "Sun", "23"},
		{time.Date(2026, 12, 20, 23, 45, 0, 0, time.UTC), time.FixedZone("east", 3600), "Mon", "0"},
		{time.Date(2026, 12, 21, 0, 10, 0, 0, time.UTC), time.UTC, "Mon", "0"},
	} {
		section, ok := whenSection(rows, c.now, c.zone)
		if !ok {
			t.Fatal("no When section")
		}
		grid := section.View.(view.Chart)
		if grid.Mark == nil || grid.Mark.Label != "now" {
			t.Fatalf("at %s the mark is %+v", c.now, grid.Mark)
		}
		if day, hour := grid.Series[grid.Mark.Series].Name, grid.Labels[grid.Mark.Point]; day != c.day || hour != c.hour {
			t.Errorf("at %s in %s the grid points at %s %s, want %s %s", c.now, c.zone, day, hour, c.day, c.hour)
		}
	}
}

// A tally holds hours, and a zone that is not a whole number of hours from UTC
// has half of each of two of its hours in one of the tally's. The call is put
// in the hour its bucket starts in there: 18:00 UTC is 23:30 in India, and its
// calls are drawn at 23, and the next bucket's at 0 the day after.
func TestWhenPutsAnHourOfAZoneOffByAHalfHourWhereItStarts(t *testing.T) {
	india := time.FixedZone("india", 5*3600+1800)
	rows := []usage.Row{
		callsIn("claude", time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC), 5),
		callsIn("claude", time.Date(2026, 12, 21, 19, 0, 0, 0, time.UTC), 7),
	}
	grid := whenGrid(t, rows, india)
	if got := whenCell(t, grid, "Mon", 23); got != 5 {
		t.Errorf("Mon 23 holds %v, want 5", got)
	}
	if got := whenCell(t, grid, "Tue", 0); got != 7 {
		t.Errorf("Tue 0 holds %v, want 7", got)
	}
}

// With no calls there is no When: a grid of dots says nothing a missing section
// does not, and a window of only Copilot's credit rows, which count no model
// call, is such a window.
func TestWhenIsLeftOutWhenThereAreNoCalls(t *testing.T) {
	hour := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	for name, rows := range map[string][]usage.Row{
		"no rows": nil,
		"credits only": {{Hour: hour, Key: usage.Key{CLI: "copilot", Provider: usage.ProviderPlan},
			Counts: usage.Counts{NanoAIU: 1_000_000_000}}},
		"rows that count nothing": {{Hour: hour, Key: usage.Key{CLI: "claude"}}},
	} {
		if _, ok := whenSection(rows, whenNow, time.UTC); ok {
			t.Errorf("%s: a When section", name)
		}
	}
}

// A working week of calls across two CLIs, as the tally holds it, in hours of
// UTC: Monday to Friday from nine to five with a busier Tuesday afternoon, a
// quiet Wednesday and Thursday for the second CLI, and one call on a Saturday.
func workingWeek() []usage.Row {
	var rows []usage.Row
	for day := range 5 {
		for hour := 9; hour <= 17; hour++ {
			at := time.Date(2026, 12, 14+day, hour, 0, 0, 0, time.UTC)
			rows = append(rows, callsIn("claude", at, int64(3+(day+hour)%4)))
		}
	}
	for _, hour := range []int{14, 15, 16} {
		rows = append(rows, callsIn("codex", time.Date(2026, 12, 15, hour, 0, 0, 0, time.UTC), 5))
		rows = append(rows, callsIn("codex", time.Date(2026, 12, 17, hour, 0, 0, 0, time.UTC), 2))
	}
	return append(rows, callsIn("claude", time.Date(2026, 12, 19, 11, 0, 0, 0, time.UTC), 1))
}

// The section as it is read on an 80-column terminal, and in one that draws
// ASCII only: the weekday and the hour of each cell are written where it is
// looked up, the peak is said in calls, the hour it is now is marked and named,
// and a Sunday nobody worked is dots. The
// title is text the page was given, which ASCII does not rewrite.
func TestWhenIsDrawnAsAGridOverTheHoursOfTheWeek(t *testing.T) {
	section, ok := whenSection(workingWeek(), whenNow, time.UTC)
	if !ok {
		t.Fatal("no When section")
	}
	for name, c := range map[string]struct {
		opts  cli.Options
		frame string
	}{
		"unicode": {cli.Options{Format: cli.Pretty, NoColor: true, Width: 80, Screen: true}, `WHEN — MODEL CALLS BY WEEKDAY AND HOUR ─────────────────────────────────────────
    0   2   4   6   8   10  12  14  16  18  20  22
Mon ··················▒▒▒▒▓▓▒▒▒▒▒▒▓▓▒▒▒▒············
Tue ··················▒▒▓▓▒▒▒▒▒▒██▓▓██▒▒············
Wed ··················▓▓▒▒▒▒▒▒▓▓▒▒▒◆▒▒▓▓············
Thu ··················▒▒▒▒▒▒▓▓▒▒▓▓▓▓▓▓▒▒············
Fri ··················▒▒▒▒▓▓▒▒▒▒▒▒▓▓▒▒▒▒············
Sat ······················░░························
Sun ················································
    less · ░ ▒ ▓ █ more · peak 11 calls (Tue 14) · ◆ now (Wed 15)
`},
		"ascii": {cli.Options{Format: cli.Pretty, NoColor: true, ASCII: true, Width: 80, Screen: true}, `WHEN — MODEL CALLS BY WEEKDAY AND HOUR -----------------------------------------
    0   2   4   6   8   10  12  14  16  18  20  22
Mon ..................++++**++++++**++++............
Tue ..................++**++++++##**##++............
Wed ..................**++++++**+++@++**............
Thu ..................++++++**++******++............
Fri ..................++++**++++++**++++............
Sat ......................--........................
Sun ................................................
    less . - + * # more - peak 11 calls (Tue 14) - @ now (Wed 15)
`},
	} {
		var out bytes.Buffer
		if err := cli.Render(&out, view.Sections{Items: []view.Section{section}}, c.opts); err != nil {
			t.Fatal(err)
		}
		if out.String() != c.frame {
			t.Errorf("%s:\n%s\nwant\n%s", name, out.String(), c.frame)
		}
	}
}

// When is on the page whether or not it is detailed, as By day is: detail adds
// the project and the prices to the Spend table, and neither changes when the
// calls were. It follows By day, and is there where By day is not, as a window
// of calls nobody could price is.
func TestWhenFollowsByDayOnEveryUsagePage(t *testing.T) {
	was := timefmt.Zone
	timefmt.Zone = func() *time.Location { return time.UTC }
	t.Cleanup(func() { timefmt.Zone = was })
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	since := now.AddDate(0, 0, -3)
	priced := []usage.Row{
		{Hour: now.Add(-48 * time.Hour), Key: usage.Key{CLI: "claude", Model: "claude-opus-5-5"}, Counts: usage.Counts{Calls: 2, Input: 100_000}},
		{Hour: now.Add(-24 * time.Hour), Key: usage.Key{CLI: "claude", Model: "claude-opus-5-5"}, Counts: usage.Counts{Calls: 1, Input: 100_000}},
	}
	unpriced := []usage.Row{callsIn("claude", now.Add(-time.Hour), 1)}
	for _, c := range []struct {
		name string
		rows []usage.Row
		want []string
	}{
		{"priced calls", priced, []string{"spend", "split", "byday", "when"}},
		{"calls no price is known for", unpriced, []string{"spend", "when"}},
		{"nothing", nil, []string{"spend"}},
	} {
		for _, detail := range []bool{false, true} {
			var ids []string
			for _, s := range spendPage(spendFigures{tally: usage.New(), prices: usage.NewPrices(nil)}, nil, c.rows, since, "", detail, now) {
				ids = append(ids, s.ID)
			}
			if !slices.Equal(ids, c.want) {
				t.Errorf("%s, detail %v: sections %v, want %v", c.name, detail, ids, c.want)
			}
		}
	}
}
