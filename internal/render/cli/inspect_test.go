package cli

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/render/theme/themetest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A row is read in a pane that is forty-odd cells wide in a split, and in a
// sheet that takes a terminal's width, so each of these is held to three
// widths, in the three ways the renderer draws: with Unicode, with ASCII
// alone, and without colour.
var inspectWidths = []int{44, 60, 76}

var inspectModes = []struct {
	name           string
	noColor, ascii bool
}{
	{"unicode", false, false},
	{"ascii", false, true},
	{"no color", true, false},
}

func eachInspection(t *testing.T, f func(t *testing.T, o InspectOptions)) {
	t.Helper()
	for _, width := range inspectWidths {
		for _, m := range inspectModes {
			t.Run(fmt.Sprintf("%d cells, %s", width, m.name), func(t *testing.T) {
				f(t, InspectOptions{Width: width, NoColor: m.noColor, ASCII: m.ascii, Cursor: true, Field: -1})
			})
		}
	}
}

func inspect(t *testing.T, tbl view.Table, row int, o InspectOptions) Inspection {
	t.Helper()
	got, err := Inspect(tbl, row, o)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// screen is an inspection's lines as a terminal shows them.
func screen(in Inspection) []string { return strings.Split(ansi.Strip(in.Text), "\n") }

// squashed is s with every run of white space gone: what a value is when it is
// read through the places a drawing broke it.
func squashed(s string) string { return strings.Join(strings.Fields(s), "") }

func column(t view.Table, name string) int {
	return slices.IndexFunc(t.Columns, func(c view.Column) bool { return c.Name == name })
}

// fieldLines is the lines the span of column took.
func fieldLines(t *testing.T, in Inspection, col int) []string {
	t.Helper()
	lines := screen(in)
	for _, s := range in.Fields {
		if s.Column == col {
			return lines[s.Line : s.Line+s.Lines]
		}
	}
	t.Fatalf("column %d has no field in\n%s", col, in.Text)
	return nil
}

// ellipsis is the mark a list ends a cut value with, which a row drawn whole
// never does.
func ellipsis(o InspectOptions) string {
	if o.ASCII {
		return "..."
	}
	return "…"
}

// Every field that holds something is drawn whole, however long: the image
// and the link and the path, none of which fits beside a label, and the
// message that wraps, in the table's own order, at every width, with the cells
// a field cursor has and without them.
func TestInspectDrawsEveryFieldWhole(t *testing.T) {
	tbl := deploys()
	for _, cursor := range []bool{true, false} {
		t.Run(fmt.Sprintf("cursor %v", cursor), func(t *testing.T) {
			eachInspection(t, func(t *testing.T, o InspectOptions) {
				o.Cursor = cursor
				inspectsEveryFieldWhole(t, tbl, o)
			})
		})
	}
}

func inspectsEveryFieldWhole(t *testing.T, tbl view.Table, o InspectOptions) {
	t.Helper()
	got := inspect(t, tbl, 0, o)
	lines := screen(got)
	text := squashed(strings.Join(lines, "\n"))
	for col, c := range tbl.Columns {
		cell := tbl.Rows[0][col]
		if strings.TrimSpace(cell) == "" || c.Name == "ID" || c.Name == "Service" {
			continue
		}
		if !strings.Contains(text, squashed(cell)) {
			t.Errorf("%s is not drawn whole, %q:\n%s", c.Name, cell, got.Text)
		}
	}
	// The bar's empty cells are dots in ASCII, and are not a cut.
	if strings.Contains(strings.ReplaceAll(text, usageBar(72.4, glyphsFor(o.ASCII)), ""), ellipsis(o)) {
		t.Errorf("something was cut:\n%s", got.Text)
	}
	for _, line := range lines {
		if w := ansi.StringWidth(line); w > o.Width {
			t.Errorf("a line of %d cells in %d: %q", w, o.Width, line)
		}
	}
	// In the table's order: the position of each field's label in the
	// drawing follows the position of its column.
	last := -1
	for _, s := range got.Fields {
		if s.Column <= last {
			t.Errorf("column %d is drawn after column %d", s.Column, last)
		}
		last = s.Column
	}
}

// The heading is the title, flush at the margin since the pane holds one row,
// and the id after it on the same line where it fits and the line below where
// it does not.
func TestInspectHeadsTheRowWithItsTitleAndItsID(t *testing.T) {
	tbl := deploys()
	eachInspection(t, func(t *testing.T, o InspectOptions) {
		lines := screen(inspect(t, tbl, 0, o))
		const title, id = "notifications-dispatcher", "dep_01JG4T8M2X9K7P9WQC"
		if !strings.HasPrefix(lines[0], title) {
			t.Fatalf("the heading is %q, want the title at the margin", lines[0])
		}
		sep := " · "
		if o.ASCII {
			sep = " - "
		}
		if len(title)+len(sep)+len(id) <= o.Width {
			if lines[0] != title+sep+id {
				t.Errorf("the heading is %q, want the id beside the title", lines[0])
			}
		} else if strings.TrimSpace(lines[1]) != id || strings.Contains(lines[0], id) {
			t.Errorf("the id is not under the title:\n%q\n%q", lines[0], lines[1])
		}
		if lines[len(lines)-1] == "" {
			t.Error("the record ends in a blank line")
		}
	})
}

// A row with no title is named by its place, and a title that is not words is
// told what it is, as records tell them.
func TestInspectNamesARowThatHasNoTitle(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "Name"}, {Name: "Role"}},
		Rows:    [][]string{{"ada", "admin"}, {"grace", "dev"}, {"", "ops"}},
	}
	if got := screen(inspect(t, tbl, 2, InspectOptions{Width: 60, NoColor: true}))[0]; got != "(row 3)" {
		t.Errorf("the heading of the third row is %q", got)
	}
	numbered := view.Table{
		Columns: []view.Column{{Name: "ID", Kind: view.KindNumber}, {Name: "Note"}},
		Rows:    [][]string{{"7", "buy milk"}},
	}
	if got := screen(inspect(t, numbered, 0, InspectOptions{Width: 60, NoColor: true}))[0]; got != "id 7" {
		t.Errorf("the heading of a numbered row is %q", got)
	}
}

// What the list did with a field is a mark before it: + where the list left
// its column off, a mark of its own where it cut the value, nothing where it
// drew it whole. Read from the plan of a list drawn at a width that does both,
// and held to it by column: the marks are the plan's, whatever the mode.
func TestInspectMarksWhatTheListDidWithEachField(t *testing.T) {
	page := deployPage()
	plan, table, ok := PlanFor(page, "deploys", Options{Width: 100, Screen: true})
	if !ok {
		t.Fatal("no table found")
	}
	fates := make([]Fate, len(table.Columns))
	seen := map[Fate]bool{}
	for col := range fates {
		fates[col] = plan.Fate(table, 0, col)
		if c := table.Columns[col].Name; c != "ID" && c != "Service" && c != "Approver" {
			seen[fates[col]] = true
		}
	}
	for _, f := range []Fate{FateWhole, FateCut, FateHidden} {
		if !seen[f] {
			t.Fatalf("a list at 100 cells gives no field the fate %d: %v", f, fates)
		}
	}

	eachInspection(t, func(t *testing.T, o InspectOptions) {
		o.Fates = fates
		got := inspect(t, table, 0, o)
		lines := screen(got)
		marks := map[Fate]string{FateWhole: " ", FateCut: "…", FateHidden: "+"}
		if o.ASCII {
			marks[FateCut] = "~"
		}
		for _, s := range got.Fields {
			line := []rune(lines[s.Line])
			label := strings.ToLower(table.Columns[s.Column].Name)
			if got, want := string(line[2]), marks[fates[s.Column]]; got != want {
				t.Errorf("%s: the mark is %q, want %q for the fate %d", label, got, want, fates[s.Column])
			}
			if !strings.HasPrefix(strings.TrimSpace(string(line[3:])), label) {
				t.Errorf("%s: the line is %q", label, string(line))
			}
		}
		key := lines[len(lines)-1]
		if !strings.Contains(key, marks[FateHidden]+" not in the list") || !strings.Contains(key, marks[FateCut]+" cut there") {
			t.Errorf("the record ends in %q, want a legend for both marks", key)
		}
		if lines[len(lines)-2] != "" {
			t.Errorf("the legend is not parted from the fields: %q", lines[len(lines)-2])
		}
	})
}

// A legend names the marks the record draws and no others, and a record with
// none has none, which is also what a host with no list beside it gets.
func TestInspectSaysWhatEachMarkMeansOnlyWhereItIsDrawn(t *testing.T) {
	tbl := deploys()
	o := InspectOptions{Width: 76, NoColor: true, Cursor: true, Field: -1}
	status, env := column(tbl, "Status"), column(tbl, "Env")
	fates := make([]Fate, len(tbl.Columns))

	if lines := screen(inspect(t, tbl, 0, o)); strings.Contains(lines[len(lines)-1], "list") {
		t.Errorf("no list is beside the record and its last line is %q", lines[len(lines)-1])
	}
	o.Fates = fates
	if lines := screen(inspect(t, tbl, 0, o)); strings.Contains(lines[len(lines)-1], "list") {
		t.Errorf("every field is whole and the last line is %q", lines[len(lines)-1])
	}
	fates[status] = FateCut
	if lines := screen(inspect(t, tbl, 0, o)); lines[len(lines)-1] != "  … cut there" {
		t.Errorf("one field cut and the legend is %q", lines[len(lines)-1])
	}
	fates[status], fates[env] = FateWhole, FateHidden
	if lines := screen(inspect(t, tbl, 0, o)); lines[len(lines)-1] != "  + not in the list" {
		t.Errorf("one field not shown and the legend is %q", lines[len(lines)-1])
	}
	// A mark is for a field that is drawn: a column the list left off and that
	// holds nothing in this row is folded in with the rest that are empty, with
	// no mark to point at.
	fates[column(tbl, "Approver")] = FateHidden
	fates[env] = FateWhole
	if lines := screen(inspect(t, tbl, 0, o)); strings.Contains(lines[len(lines)-1], "list") {
		t.Errorf("an empty field was marked: %q", lines[len(lines)-1])
	}
}

// A typed value follows its text, muted, where it says more than the text:
// the bytes behind a size, the seconds behind a duration, a figure the text
// rounds. Not where the text already says it, and never beside a status or a
// name, whose values are not what a person reads.
func TestInspectShowsATypedValueOnlyWhereItSaysMore(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{
		{Name: "Job"},
		{Name: "Size", Kind: view.KindBytes},
		{Name: "Took", Kind: view.KindDuration},
		{Name: "Load", Kind: view.KindPercent},
		{Name: "Count", Kind: view.KindNumber},
		{Name: "Tiny", Kind: view.KindBytes},
		{Name: "State", Kind: view.KindStatus},
		{Name: "Key", Kind: view.KindName},
	}}
	tbl.Add(view.Plain("build"), view.Size("48.2 MiB", int64(50541363)), view.Duration("4m 12s", 252*time.Second),
		view.Number("72%", 72.4), view.Count(1234), view.Bytes(int64(512)),
		view.Status("did not answer", "unreachable"), view.Name("a\nb"))

	eachInspection(t, func(t *testing.T, o InspectOptions) {
		got := inspect(t, tbl, 0, o)
		join := " · "
		if o.ASCII {
			join = " - "
		}
		for col, want := range map[string]string{
			"Size": "48.2 MiB" + join + "50541363 bytes",
			"Took": "4m 12s" + join + "252 s",
			"Load": "72%" + join + "72.4%",
		} {
			lines := fieldLines(t, got, column(tbl, col))
			if !strings.Contains(strings.Join(lines, " "), want) {
				t.Errorf("%s reads %q, want it to say %q", col, lines, want)
			}
		}
		for _, col := range []string{"Count", "Tiny", "State", "Key"} {
			lines := fieldLines(t, got, column(tbl, col))
			if len(lines) != 1 || strings.Contains(lines[0], join) {
				t.Errorf("%s reads %q, want its text alone", col, lines)
			}
		}
		if strings.Contains(ansi.Strip(got.Text), "unreachable") {
			t.Errorf("the value of a status is drawn:\n%s", got.Text)
		}
	})
}

// A time is said both ways in the record, whichever way its list says it: when
// it was on this machine's clock beside a distance, and how far it is beside a
// moment. A list has room for one of the two, and the record is where a person
// comes for the other.
func TestInspectSaysWhenAndHowLongAgo(t *testing.T) {
	at := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	wall := time.Date(2026, 12, 21, 13, 2, 5, 0, time.UTC)
	tbl := view.Table{Columns: []view.Column{
		{Name: "Job"},
		{Name: "Distance", Kind: view.KindTimestamp},
		{Name: "Clock", Kind: view.KindTimestamp},
		{Name: "Moment", Kind: view.KindTimestamp},
		{Name: "Exact", Kind: view.KindTimestamp},
		{Name: "Wall", Kind: view.KindTimestamp},
		{Name: "Day", Kind: view.KindTimestamp},
		{Name: "Unset", Kind: view.KindTimestamp},
	}}
	tbl.Add(view.Plain("build"), view.Time("3h ago", at), view.Time("14:02", at),
		view.Time(at.Local().Format("2006-01-02 15:04"), at), view.Time(at.UTC().Format(time.RFC3339), at),
		view.Zoneless("13:02", wall), view.Date("2026-12-21", wall), view.Time("never", time.Time{}))

	eachInspection(t, func(t *testing.T, o InspectOptions) {
		got := inspect(t, tbl, 0, o)
		join := " · "
		if o.ASCII {
			join = " - "
		}
		local := at.Local().Format("2006-01-02 15:04:05")
		for col, want := range map[string]string{
			"Distance": "3h ago" + join + local,
			"Clock":    "14:02" + join + local,
			"Moment":   at.Local().Format("2006-01-02 15:04") + join + "3h ago",
			"Exact":    at.UTC().Format(time.RFC3339) + join + "3h ago",
			// No zone, no distance: nobody said where that clock was.
			"Wall": "13:02" + join + "2026-12-21T13:02:05",
		} {
			lines := fieldLines(t, got, column(tbl, col))
			if !strings.Contains(strings.Join(lines, " "), want) {
				t.Errorf("%s reads %q, want it to say %q", col, lines, want)
			}
		}
		for _, col := range []string{"Day", "Unset"} {
			if lines := fieldLines(t, got, column(tbl, col)); len(lines) != 1 || strings.Contains(lines[0], join) {
				t.Errorf("%s reads %q, want its text alone", col, lines)
			}
		}
	})
}

// The value follows the text on its line where it fits there, and takes the
// next line otherwise, under the value's own indent.
func TestInspectPutsATypedValueOnTheNextLineWhereItDoesNotFit(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "Job"}, {Name: "Took", Kind: view.KindDuration}}}
	tbl.Add(view.Plain("build"), view.Duration("about four minutes and 12 secs", 252*time.Second))
	tbl.Add(view.Plain("test"), view.Duration("4m 12s", 252*time.Second))
	eachInspection(t, func(t *testing.T, o InspectOptions) {
		if o.Width != 44 {
			return
		}
		long := fieldLines(t, inspect(t, tbl, 0, o), 1)
		if len(long) != 2 || !strings.HasSuffix(long[0], "about four minutes and 12 secs") || strings.TrimSpace(long[1]) != "252 s" {
			t.Fatalf("a value that does not fit beside its text reads %q", long)
		}
		if indent := len(long[1]) - len(strings.TrimLeft(long[1], " ")); indent != len(long[0])-len("about four minutes and 12 secs") {
			t.Errorf("the value is indented %d cells under a text that starts at %d", indent, len(long[0])-len("about four minutes and 12 secs"))
		}
		if short := fieldLines(t, inspect(t, tbl, 1, o), 1); len(short) != 1 {
			t.Errorf("a value that fits beside its text takes %d lines: %q", len(short), short)
		}
	})
}

// A value of several lines keeps them, each as the producer wrote it and each
// starting a line, hanging from the same cell.
func TestInspectKeepsTheLinesOfAMultiLineValue(t *testing.T) {
	tbl := deploys()
	rollout := column(tbl, "Rollout")
	want := strings.Split(tbl.Rows[0][rollout], "\n")
	eachInspection(t, func(t *testing.T, o InspectOptions) {
		lines := slices.Clone(fieldLines(t, inspect(t, tbl, 0, o), rollout))
		lines[0] = "      " + strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[0]), "rollout"))
		starts := 0
		for _, line := range lines {
			if starts < len(want) && strings.HasPrefix(strings.TrimSpace(line), strings.Fields(want[starts])[0]) {
				starts++
			}
		}
		if starts != len(want) {
			t.Errorf("the %d lines of the value do not each start a line:\n%s", len(want), strings.Join(lines, "\n"))
		}
		if !strings.Contains(squashed(strings.Join(lines, "\n")), squashed(tbl.Rows[0][rollout])) {
			t.Errorf("the value is not whole:\n%s", strings.Join(lines, "\n"))
		}
		var indents []int
		for _, line := range lines[1:] {
			indents = append(indents, len(line)-len(strings.TrimLeft(line, " ")))
		}
		if first := indents[0]; slices.ContainsFunc(indents, func(n int) bool { return n != first }) {
			t.Errorf("the lines of the value hang from different cells: %v\n%s", indents, strings.Join(lines, "\n"))
		}
	})
}

// Where a value's lines do not fit beside its label and do under it, they go
// under it, so that none of them is broken in two.
func TestInspectHangsAMultiLineValueUnderItsLabelWhereThatKeepsEveryLineWhole(t *testing.T) {
	dump := "7f 45 4c 46 02 01 01 00  |.ELF....|\n03 00 3e 00 01 00 00 00  |..>.....|"
	tbl := view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "Dump"}}, Rows: [][]string{{"core", dump}}}
	eachInspection(t, func(t *testing.T, o InspectOptions) {
		if o.Width != 44 {
			return
		}
		lines := fieldLines(t, inspect(t, tbl, 0, o), 1)
		want := []string{"      " + strings.Split(dump, "\n")[0], "      " + strings.Split(dump, "\n")[1]}
		if len(lines) != 3 || strings.TrimSpace(lines[0]) != "dump" || lines[1] != want[0] || lines[2] != want[1] {
			t.Errorf("the dump is drawn as\n%s\nwant its lines whole under the label", strings.Join(lines, "\n"))
		}
	})
}

// A value that cannot be broken and does not fit beside its label takes lines
// of its own under it, in as few as it takes and broken after a separator.
func TestInspectGivesAURLItsOwnLines(t *testing.T) {
	tbl := deploys()
	for _, name := range []string{"Pipeline", "Image", "Config"} {
		col := column(tbl, name)
		eachInspection(t, func(t *testing.T, o InspectOptions) {
			lines := fieldLines(t, inspect(t, tbl, 0, o), col)
			if len(lines) < 2 || strings.TrimSpace(string([]rune(lines[0])[3:])) != strings.ToLower(name) {
				t.Fatalf("%s: the label is not alone on its line:\n%s", name, strings.Join(lines, "\n"))
			}
			for _, line := range lines[1:] {
				if !strings.HasPrefix(line, "      ") || strings.HasPrefix(line, "       ") {
					t.Errorf("%s: a line of the value is not indented by six: %q", name, line)
				}
			}
			if got := squashed(strings.Join(lines[1:], "")); got != squashed(tbl.Rows[0][col]) {
				t.Errorf("%s: the lines read %q, want %q", name, got, tbl.Rows[0][col])
			}
		})
	}
}

// A path or a link is broken between its segments, at a "/", and inside a
// segment only where that segment alone is longer than the line: a file name
// cut in two is a name nobody can copy from either line. The config path at
// forty-four cells was cut in `values.stagin` and `g-eu.yaml` with the "/"
// that would have kept it whole on the line above.
func TestInspectBreaksAPathBetweenItsSegments(t *testing.T) {
	tbl := deploys()
	valueLines := func(t *testing.T, name string, o InspectOptions) []string {
		t.Helper()
		lines := fieldLines(t, inspect(t, tbl, 0, o), column(tbl, name))
		var pieces []string
		for i, line := range lines {
			line = strings.TrimSpace(line)
			if i == 0 {
				line = strings.TrimSpace(strings.TrimPrefix(line, strings.ToLower(name)))
			}
			if line != "" {
				pieces = append(pieces, line)
			}
		}
		return pieces
	}

	want := []string{"/srv/relay/releases/2026-12-21/", "notifications-dispatcher/", "values.staging-eu.yaml"}
	if got := valueLines(t, "Config", InspectOptions{Width: 44, NoColor: true}); !slices.Equal(got, want) {
		t.Errorf("the config path at 44 cells is drawn as %q, want %q", got, want)
	}

	for _, name := range []string{"Pipeline", "Image", "Config"} {
		value := tbl.Rows[0][column(tbl, name)]
		for width := 24; width <= 110; width++ {
			pieces := valueLines(t, name, InspectOptions{Width: width, NoColor: true})
			if got := strings.Join(pieces, ""); got != value {
				t.Fatalf("%s at %d cells reads %q, want %q", name, width, got, value)
			}
			budget := width - 4
			for i := 0; i+1 < len(pieces); i++ {
				head, tail := pieces[i], pieces[i+1]
				if head == "https://" {
					t.Errorf("%s at %d cells: the scheme is a line of its own", name, width)
				}
				next := tail
				if k := strings.IndexByte(next, '/'); k >= 0 {
					next = next[:k+1]
				}
				// The host that opens a link is broken inside where "https://" and it
				// do not fit together, and not left under a line of eight cells.
				if strings.HasPrefix(head, "https://") && !strings.Contains(head[len("https://"):], "/") {
					continue
				}
				if strings.HasSuffix(head, "/") {
					if ansi.StringWidth(head+next) <= budget {
						t.Errorf("%s at %d cells: %q leaves %q, which fits on its line", name, width, head, next)
					}
					continue
				}
				segment := head[strings.LastIndexByte(head, '/')+1:] + next
				if ansi.StringWidth(segment) <= budget {
					t.Errorf("%s at %d cells: %q is cut inside %q, which fits a line of %d", name, width, head, segment, budget)
				}
			}
		}
	}
}

// A usage is drawn with its bar and its number, a status in the colour its
// first word grades it by, under each way of drawing status. The bar is in
// every mode, plain or not: Unicode blocks, or hashes and dots in ASCII.
func TestInspectDrawsTheBarAndTheStatusColour(t *testing.T) {
	tbl := deploys()
	for _, m := range inspectModes {
		o := InspectOptions{Width: 76, NoColor: m.noColor, ASCII: m.ascii, Cursor: true, Field: -1}
		bar := usageBar(72.4, glyphsFor(m.ascii)) + " 72%"
		if text := ansi.Strip(inspect(t, tbl, 0, o).Text); !strings.Contains(text, bar) {
			t.Errorf("%s: no bar %q beside the figure:\n%s", m.name, bar, text)
		}
		if m.noColor && strings.ContainsRune(inspect(t, tbl, 0, o).Text, 0x1b) {
			t.Errorf("%s: colour in a record drawn without any", m.name)
		}
	}

	themetest.Each(t, func(t *testing.T, mode theme.Grades) {
		out := inspect(t, tbl, 0, InspectOptions{Width: 76, Cursor: true, Field: -1}).Text
		if got, want := themetest.ColourBefore(t, out, "failed"), themetest.Drawn(mode, theme.StatusBad); got != want {
			t.Errorf("the status is drawn in %q under status: %s, want %q", got, mode, want)
		}
		if got, want := themetest.ColourBefore(t, out, "━━━━━━━───"), themetest.Drawn(mode, theme.StatusGood); got != want {
			t.Errorf("the usage is drawn in %q under status: %s, want %q", got, mode, want)
		}
	})
}

// A field that holds nothing is not given a line of its own: all of them are
// named in one, after the others, whether they are blank or a dash, and a
// record with none has no such line.
func TestInspectFoldsTheEmptyFieldsIntoOneLine(t *testing.T) {
	tbl := deploys()
	tbl.Columns = append(tbl.Columns, view.Column{Name: "Reviewer"}, view.Column{Name: "Ticket"})
	for i := range tbl.Rows {
		tbl.Rows[i] = append(tbl.Rows[i], "—", "OPS-114")
	}
	eachInspection(t, func(t *testing.T, o InspectOptions) {
		got := inspect(t, tbl, 0, o)
		lines := screen(got)
		var folds []string
		for _, line := range lines {
			if strings.HasPrefix(strings.TrimSpace(line), "empty:") {
				folds = append(folds, line)
			}
		}
		if !slices.Equal(folds, []string{"    empty: approver, reviewer"}) {
			t.Fatalf("the empty fields are folded as %q:\n%s", folds, got.Text)
		}
		for _, s := range got.Fields {
			if name := tbl.Columns[s.Column].Name; name == "Approver" || name == "Reviewer" {
				t.Errorf("%s holds nothing and has a field of %d lines", name, s.Lines)
			}
		}
		if text := ansi.Strip(got.Text); strings.Count(text, "approver") != 1 {
			t.Errorf("the empty field is named more than once:\n%s", text)
		}
	})

	full := inspect(t, deploysWithoutGaps(), 0, InspectOptions{Width: 60, NoColor: true, Cursor: true, Field: -1})
	if strings.Contains(full.Text, "empty:") {
		t.Errorf("a record with no empty field says so:\n%s", full.Text)
	}
}

func deploysWithoutGaps() view.Table {
	tbl := deploys()
	last := len(tbl.Columns) - 1
	tbl.Columns = tbl.Columns[:last]
	for i := range tbl.Rows {
		tbl.Rows[i] = tbl.Rows[i][:last]
	}
	return tbl
}

// The spans say which lines are a field's: the first is the field's label
// with the mark before it, the rest are its value, and the next field begins
// where one ends, over the fields that hold something and no others. The
// field cursor is a marker before the first line of the field it is on, and
// nowhere else, and without a cursor there are no cells for one.
func TestInspectSaysWhereEachFieldIs(t *testing.T) {
	tbl := deploys()
	want := []int{}
	for col, c := range tbl.Columns {
		if strings.TrimSpace(tbl.Rows[0][col]) != "" && c.Name != "ID" && c.Name != "Service" {
			want = append(want, col)
		}
	}
	for _, at := range []string{"no cursor", "no field", "Message", "Rollout"} {
		eachInspection(t, func(t *testing.T, o InspectOptions) {
			lead := 4
			switch at {
			case "no cursor":
				o.Cursor, o.Field, lead = false, 0, 2
			case "no field":
				o.Field = -1
			default:
				o.Field = column(tbl, at)
			}
			got := inspect(t, tbl, 0, o)
			lines := screen(got)
			var cols []int
			for _, s := range got.Fields {
				cols = append(cols, s.Column)
			}
			if !slices.Equal(cols, want) {
				t.Fatalf("the fields are %v, want %v", cols, want)
			}
			end := got.Fields[0].Line
			if end < 2 {
				t.Errorf("the first field starts on line %d, inside the heading", end)
			}
			marker := map[bool]string{false: "▸ ", true: "> "}[o.ASCII]
			for _, s := range got.Fields {
				if s.Line != end {
					t.Errorf("column %d starts on line %d, the one before it ends at %d", s.Column, s.Line, end)
				}
				end = s.Line + s.Lines
				label := strings.ToLower(tbl.Columns[s.Column].Name)
				first := lines[s.Line]
				if !strings.HasPrefix(strings.TrimSpace(first[lead-1:]), label) {
					t.Errorf("column %d starts on %q, want its label %q", s.Column, first, label)
				}
				for _, rest := range lines[s.Line+1 : s.Line+s.Lines] {
					if !strings.HasPrefix(rest, strings.Repeat(" ", lead+2)) {
						t.Errorf("a line of %s starts at the margin: %q", label, rest)
					}
				}
				if got, want := strings.HasPrefix(first, marker), o.Cursor && s.Column == o.Field; got != want {
					t.Errorf("%s: the field cursor is drawn: %v, want %v", label, got, want)
				}
			}
			for _, line := range lines[:got.Fields[0].Line] {
				if strings.HasPrefix(line, marker) {
					t.Errorf("the cursor's marker is drawn on the heading: %q", line)
				}
			}
			if rest := lines[end:]; len(rest) > 1 && !strings.HasPrefix(strings.TrimSpace(rest[0]), "empty:") {
				t.Errorf("after the last field comes %q", rest)
			}
		})
	}
}

// A table whose first column is a field of its own, so that the zero value of
// a column index is a field a cursor could be drawn on.
func settings() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Scope"},
		{Name: "Name", Role: view.RoleTitle},
		{Name: "Mode"},
	}}
	t.Add(view.Plain("cluster"), view.Plain("retention"), view.Plain("keep 30 days"))
	return t
}

// A host that asks for nothing gets no field cursor, and the two cells a cursor
// would have taken for its marker are the fields' own. Field is not read where
// Cursor is not set: its zero value is the first column, and a host that left
// both alone must not find one of its fields marked.
func TestInspectDrawsNoFieldCursorUnlessAskedFor(t *testing.T) {
	tbl := settings()
	for _, o := range []InspectOptions{
		{Width: 60, NoColor: true},
		{Width: 60, NoColor: true, ASCII: true},
		{Width: 60, NoColor: true, Field: 2},
	} {
		got := inspect(t, tbl, 0, o)
		lines := screen(got)
		for _, s := range got.Fields {
			first := lines[s.Line]
			label := strings.ToLower(tbl.Columns[s.Column].Name)
			if !strings.HasPrefix(first, "  "+label+" ") {
				t.Errorf("%+v: the line of %s is %q, want its label after the two cells a mark takes", o, label, first)
			}
		}
		for _, marker := range []string{"▸", ">"} {
			if strings.Contains(got.Text, marker) {
				t.Errorf("%+v: a field cursor is drawn:\n%s", o, got.Text)
			}
		}
	}
}

// Asked for, the cursor is a marker in the two cells before the field it is on,
// and the two cells are there for every field, the cursor on one of them or not.
func TestInspectDrawsTheFieldCursorWhereAskedFor(t *testing.T) {
	tbl := settings()
	for _, tc := range []struct {
		name   string
		o      InspectOptions
		marked string
	}{
		{"on the first column", InspectOptions{Cursor: true}, "scope"},
		{"on a later one", InspectOptions{Cursor: true, Field: 2}, "mode"},
		{"on no field", InspectOptions{Cursor: true, Field: -1}, ""},
		{"on a column that is not a field", InspectOptions{Cursor: true, Field: 1}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.o.Width, tc.o.NoColor = 60, true
			got := inspect(t, tbl, 0, tc.o)
			lines := screen(got)
			for _, s := range got.Fields {
				label := strings.ToLower(tbl.Columns[s.Column].Name)
				lead := "    "
				if label == tc.marked {
					lead = "▸   "
				}
				if !strings.HasPrefix(lines[s.Line], lead+label+" ") {
					t.Errorf("the line of %s is %q, want %q before its label", label, lines[s.Line], lead)
				}
			}
			if drawn := strings.Contains(got.Text, "▸"); drawn != (tc.marked != "") {
				t.Errorf("a cursor is drawn: %v, want %v\n%s", drawn, tc.marked != "", got.Text)
			}
		})
	}
}

// The legend stands under the marks it explains, where a cursor's two cells
// put them and where there are none.
func TestInspectLinesTheLegendUpWithTheMarks(t *testing.T) {
	tbl := deploys()
	env := column(tbl, "Env")
	fates := make([]Fate, len(tbl.Columns))
	fates[env] = FateHidden
	for _, cursor := range []bool{false, true} {
		got := inspect(t, tbl, 0, InspectOptions{Width: 60, NoColor: true, Cursor: cursor, Field: -1, Fates: fates})
		lines := screen(got)
		var mark int
		for _, s := range got.Fields {
			if s.Column == env {
				mark = strings.Index(lines[s.Line], "+")
			}
		}
		if key := lines[len(lines)-1]; mark < 0 || strings.Index(key, "+") != mark {
			t.Errorf("cursor %v: the legend %q is not under the mark of column %d in\n%s", cursor, key, mark, got.Text)
		}
	}
}

// What a list masks, a record masks. The mask is drawn where the value would
// be, with the word that says so, and nothing of the value is: not its text,
// not the bytes or the instant behind it, whichever the mode.
func TestInspectDrawsAMaskedFieldAsTheMask(t *testing.T) {
	tbl := deploys()
	tbl.Redacted = []string{"Size", "Config", "Started"}
	eachInspection(t, func(t *testing.T, o InspectOptions) {
		got := inspect(t, tbl, 0, o)
		text := ansi.Strip(got.Text)
		for _, leak := range []string{"48.2", "MiB", "50541363", "bytes", "/srv/relay", "values.staging-eu", "2026-12-21", "1h ago", "T13:02"} {
			if strings.Contains(text, leak) {
				t.Errorf("a masked field leaks %q:\n%s", leak, got.Text)
			}
		}
		for _, name := range tbl.Redacted {
			lines := strings.Join(fieldLines(t, got, column(tbl, name)), " ")
			if !strings.Contains(lines, view.Mask) || !strings.Contains(lines, "masked") {
				t.Errorf("%s is drawn as %q, want the mask and the word", name, lines)
			}
		}
		if _, ok := tbl.ValueBeside(0, column(tbl, "Size")); !ok {
			t.Fatal("the unmasked size carries no value for the mask to take")
		}
	})
}

// The table is the caller's and is not changed: Inspect cleans and masks a copy
// of its one row.
func TestInspectLeavesTheTableAsItWasHanded(t *testing.T) {
	tbl := deploys()
	tbl.Redacted = []string{"Size"}
	tbl.Rows[0][column(tbl, "Env")] = "stag\x1b[31ming\x07"
	before := cloneTable(tbl)
	inspect(t, tbl, 0, InspectOptions{Width: 60})
	if !reflect.DeepEqual(tbl, before) {
		t.Error("Inspect changed the table it was handed")
	}
}

func cloneTable(t view.Table) view.Table {
	c := t
	c.Columns = slices.Clone(t.Columns)
	c.Redacted = slices.Clone(t.Redacted)
	c.Rows = make([][]string, len(t.Rows))
	for i, row := range t.Rows {
		c.Rows[i] = slices.Clone(row)
	}
	c.Values = make([][]string, len(t.Values))
	for i, row := range t.Values {
		c.Values[i] = slices.Clone(row)
	}
	return c
}

// A cell past the last column has no name to be masked by, so it is not drawn,
// masked columns or none.
func TestInspectNeverDrawsACellPastTheLastColumn(t *testing.T) {
	for _, redacted := range [][]string{nil, {"Note"}} {
		tbl := view.Table{
			Columns:  []view.Column{{Name: "Name"}, {Name: "Note"}},
			Rows:     [][]string{{"web", "fine", "extra-cell-secret"}},
			Redacted: redacted,
		}
		eachInspection(t, func(t *testing.T, o InspectOptions) {
			got := inspect(t, tbl, 0, o)
			if strings.Contains(got.Text, "extra-cell-secret") {
				t.Errorf("a cell past the last column is drawn (masking %v):\n%s", redacted, got.Text)
			}
			for _, s := range got.Fields {
				if s.Column >= len(tbl.Columns) {
					t.Errorf("a field of column %d, past the table's %d", s.Column, len(tbl.Columns))
				}
			}
		})
	}
}

// What a view carries is data, and a terminal acts on some of it: the
// sequences that write to the clipboard, retitle the window and erase the
// screen. They are cleaned out of every string drawn, the column names and the
// heading among them, as Render cleans every cell of a list.
func TestInspectDrawsACellHoldingAnEscapeSequenceCleaned(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "Na\x1b]0;pwned\x07me"}, {Name: "Note"}, {Name: "Link"}},
		Rows: [][]string{{
			"web\x1b]52;c;aGk=\x07",
			"line\x1b[2J\x1b[31mone\x07\rtwo",
			"https://example.invalid/\u202eevil",
		}},
	}
	eachInspection(t, func(t *testing.T, o InspectOptions) {
		got := inspect(t, tbl, 0, o)
		for _, bad := range []string{"\x1b]", "\x07", "\r", "\x1b[2J", "\u202e"} {
			if strings.Contains(got.Text, bad) {
				t.Errorf("a %q reaches the screen:\n%q", bad, got.Text)
			}
		}
		if o.NoColor && strings.ContainsRune(got.Text, 0x1b) {
			t.Errorf("an escape sequence reaches a record drawn without colour:\n%q", got.Text)
		}
		text := ansi.Strip(got.Text)
		for _, want := range []string{"web", "lineone", "example.invalid"} {
			if !strings.Contains(squashed(text), want) {
				t.Errorf("%q is not drawn:\n%s", want, text)
			}
		}
	})
}

// A row that is not in the table is a mistake of the caller's, said as one.
func TestInspectRefusesARowThatIsNotThere(t *testing.T) {
	tbl := deploys()
	for _, row := range []int{-1, 3, 40} {
		_, err := Inspect(tbl, row, InspectOptions{Width: 60})
		var e *view.Error
		if !errors.As(err, &e) || e.Code != "render.inspect.row" {
			t.Errorf("row %d: err = %v, want render.inspect.row", row, err)
		}
	}
}

// With no width a value is not wrapped, which is what a pipe is: one line to
// each line the value has.
func TestInspectAtNoWidthWrapsNothing(t *testing.T) {
	tbl := deploys()
	got := inspect(t, tbl, 0, InspectOptions{NoColor: true})
	for _, name := range []string{"Message", "Image", "Pipeline"} {
		lines := fieldLines(t, got, column(tbl, name))
		if len(lines) != 1 || !strings.HasSuffix(lines[0], tbl.Rows[0][column(tbl, name)]) {
			t.Errorf("%s at no width is drawn as %q", name, lines)
		}
	}
}

// A row that came back shorter than its columns has nothing in the cells it
// lacks, which is what the list draws them as, and so what a record names with
// the rest that are empty.
func TestInspectTreatsAMissingCellAsEmpty(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "Name"}, {Name: "Role"}, {Name: "Team"}},
		Rows:    [][]string{{"ada", "admin"}},
	}
	got := screen(inspect(t, tbl, 0, InspectOptions{Width: 60, NoColor: true}))
	if last := got[len(got)-1]; last != "  empty: team" {
		t.Errorf("the record of a short row ends in %q, want the missing cell named as empty", last)
	}
}

// Whatever the width, a record is drawn and its spans are lines of it: the
// widths below what wrapping can use among them, where a label has no room
// beside its value and a value none of its own.
func TestInspectHoldsAtEveryWidth(t *testing.T) {
	page := deployPage()
	plan, table, _ := PlanFor(page, "deploys", Options{Width: 100, Screen: true})
	for width := 0; width <= 130; width++ {
		for _, m := range inspectModes {
			for row := range table.Rows {
				fates := make([]Fate, len(table.Columns))
				for col := range fates {
					fates[col] = plan.Fate(table, row, col)
				}
				o := InspectOptions{Width: width, NoColor: m.noColor, ASCII: m.ascii, Fates: fates, Field: row + 2}
				got := inspect(t, table, row, o)
				lines := screen(got)
				end := 0
				for _, s := range got.Fields {
					if s.Line < end || s.Lines < 1 || s.Line+s.Lines > len(lines) {
						t.Fatalf("width %d, row %d: the field of column %d is lines %d to %d of %d", width, row, s.Column, s.Line, s.Line+s.Lines, len(lines))
					}
					end = s.Line + s.Lines
				}
			}
		}
	}
}
