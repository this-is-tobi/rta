package cli

import (
	"bytes"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A table is drawn without a box: its columns are told apart by the two
// cells between them and its heading by its capitals, which is what a box
// spent three cells a column and one more on saying.

// boxGlyphs are what a box is drawn with, a rule across a line aside: the
// corners, the junctions and the upright.
const boxGlyphs = "╭╮╰╯│┬┴┼├┤"

func TestNoTableIsDrawnWithABorder(t *testing.T) {
	tables := []view.Table{sampleTable, findingsTable(), podTable(), deploysTable(6), pathsTable(6), tilesTable(), notesTable()}
	for _, ascii := range []bool{false, true} {
		for _, width := range []int{0, 60, 80, 120, 200} {
			for _, tbl := range tables {
				out, _ := renderWidth(t, tbl, Options{Width: width, ASCII: ascii, Screen: true})
				for _, line := range strings.Split(out, "\n") {
					if !ascii && strings.ContainsAny(line, boxGlyphs) {
						t.Fatalf("width %d: a box glyph in %q:\n%s", width, line, out)
					}
					if ascii && (strings.Contains(line, "|") || strings.Contains(line, "+-")) {
						t.Fatalf("width %d, ASCII: a box in %q:\n%s", width, line, out)
					}
				}
			}
		}
	}
}

// The heading is the column names in capitals over the columns, two cells
// apart, and a figure is set flush right under a heading set flush right.
func TestAGridIsItsHeadingAndItsRowsTwoCellsApart(t *testing.T) {
	out, _ := renderWidth(t, sampleTable, Options{Width: 80})
	want := "NAME    SIZE\nalpha  10 MB\nbeta    2 GB"
	if out != want {
		t.Errorf("drawn as\n%s\nwant\n%s", out, want)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasSuffix(line, " ") {
			t.Errorf("a line ends in a space: %q", line)
		}
	}
}

// A block is headed by its title and then its id, muted, and never by the
// first column for being first.
func TestRecordsAreHeadedByTheTitleThenTheID(t *testing.T) {
	tbl := deploysTable(3)
	tbl.Columns[0].Role = view.RoleID
	tbl.Columns[1].Role = view.RoleTitle
	out, _ := renderWidth(t, tbl, Options{Width: 80, Screen: true})
	if isGrid(out) {
		t.Fatalf("a grid at 80:\n%s", out)
	}
	if !strings.HasPrefix(out, "  orbit-api · dep_01JFZK3Q8F7M2N4P6R8T0V1000XA\n") {
		t.Errorf("the first block is not headed by its title and its id:\n%s", out)
	}

	var buf bytes.Buffer
	if err := Render(&buf, tbl, Options{Format: Pretty, Width: 80, Screen: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), theme.Subtle.Render(" · dep_01JFZK3Q8F7M2N4P6R8T0V1037XA")) {
		t.Errorf("the id is not muted:\n%q", buf.String())
	}
}

// An id in a grid is drawn muted, as it is after a record's title: it is what
// a program keys the row on, and the words beside it are what a person reads.
func TestAnIDInAGridIsMuted(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, notesTable(), Options{Format: Pretty, Width: 200}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), theme.Subtle.Render("12")) {
		t.Errorf("the id is not muted:\n%q", buf.String())
	}
	if strings.Contains(buf.String(), theme.Subtle.Render("renew the domain")) {
		t.Errorf("the title is muted:\n%q", buf.String())
	}
}

// hiddenTable has two columns a narrow terminal can do without and one with
// nothing in it.
func hiddenTable() view.Table {
	return view.Table{
		Columns: []view.Column{
			{Name: "Name"}, {Name: "Status", Kind: view.KindStatus},
			{Name: "Image", Priority: 2}, {Name: "Config", Priority: 1}, {Name: "Profile"},
		},
		Rows: [][]string{
			{"orbit-api", "ok", "registry.example.invalid/platform/orbit-api:1.4.2", "/srv/releases/2026/12/orbit-api/values.yaml", ""},
			{"billing-gateway", "fail", "registry.example.invalid/platform/billing-gateway:0.9.0", "/srv/releases/2026/12/billing-gateway/values.yaml", "—"},
		},
		Total: 2,
	}
}

// One line under the table names every column it left off, for the width or
// for being empty, and says what brings them back.
func TestTheFooterNamesWhatIsHiddenAndWhatShowsIt(t *testing.T) {
	out, widest := renderWidth(t, hiddenTable(), Options{Width: 34, Screen: true, HiddenHint: "--wide shows them"})
	want := "3 columns hidden to fit: Image, Config, Profile (empty) — --wide shows them"
	if !strings.Contains(flat(out), want) {
		t.Errorf("no %q under:\n%s", want, out)
	}
	if widest > 34 {
		t.Errorf("the footer runs past the width, where a pane clips its hint:\n%s", out)
	}
	if strings.Count(out, "hidden") != 1 {
		t.Errorf("the hidden columns are said more than once:\n%s", out)
	}
	ascii, _ := renderWidth(t, hiddenTable(), Options{Width: 34, Screen: true, ASCII: true, HiddenHint: "--wide shows them"})
	if !strings.Contains(flat(ascii), "Profile (empty) - --wide shows them") {
		t.Errorf("the ASCII footer does not part the hint with a dash:\n%s", ascii)
	}
	bare, _ := renderWidth(t, hiddenTable(), Options{Width: 34, Screen: true})
	if !strings.HasSuffix(flat(bare), "3 columns hidden to fit: Image, Config, Profile (empty)") {
		t.Errorf("with no hint the footer says one:\n%s", bare)
	}
}

// --wide draws a table at its natural width whatever the terminal: every
// column, the empty ones too, and every value whole on its row's line.
func TestWideDrawsEveryColumnWhole(t *testing.T) {
	tbl := deploysTable(4)
	tbl.Columns = append(tbl.Columns, view.Column{Name: "Profile"})
	for i := range tbl.Rows {
		tbl.Rows[i] = append(tbl.Rows[i], "")
	}
	out, _ := renderWidth(t, tbl, Options{Width: 80, Screen: true, Wide: true, HiddenHint: "--wide shows them"})
	lines := strings.Split(out, "\n")
	for _, c := range tbl.Columns {
		if !strings.Contains(lines[0], strings.ToUpper(c.Name)) {
			t.Errorf("%s is not on the heading %q", c.Name, lines[0])
		}
	}
	if strings.Contains(out, "hidden") {
		t.Errorf("--wide hid a column:\n%s", out)
	}
	for i, row := range tbl.Rows {
		for _, cell := range row {
			if !strings.Contains(lines[i+1], cell) {
				t.Errorf("row %d does not hold %q whole on its line:\n%s", i, cell, lines[i+1])
			}
		}
	}
}

// The cursor's gutter is drawn on every line of the grid whether or not a
// row is marked, so a column is where it was as the cursor walks the rows.
func TestTheCursorsLeadKeepsEveryColumnInPlace(t *testing.T) {
	var heading string
	for row := 0; row <= 2; row++ {
		out, _ := renderWidth(t, podTable(), Options{Width: 120, Cursor: true, Highlight: RowMark{Row: row}})
		lines := strings.Split(out, "\n")
		if heading == "" {
			heading = lines[0]
		}
		if lines[0] != heading {
			t.Errorf("row %d marked moved the heading:\n%s\nfrom\n%s", row, lines[0], heading)
		}
		if !strings.HasPrefix(lines[0], "  POD") {
			t.Errorf("the heading is not behind the gutter: %q", lines[0])
		}
		for r := 1; r <= 2; r++ {
			prefix := "  "
			if r == row {
				prefix = "▸ "
			}
			if !strings.HasPrefix(lines[r], prefix) {
				t.Errorf("row %d marked: row %d's line is %q, want it to open with %q", row, r, lines[r], prefix)
			}
		}
	}
}

// With no colour the band is nothing, so the marker is what says which row
// the cursor is on: the grid drew no mark at all under NO_COLOR.
func TestTheCursorsRowIsMarkedWithoutColour(t *testing.T) {
	out, _ := renderWidth(t, podTable(), Options{Width: 120, Cursor: true, Highlight: RowMark{Row: 2}})
	if !strings.Contains(out, "\n▸ db-0 ") {
		t.Errorf("the cursor's row is not marked:\n%s", out)
	}
	ascii, _ := renderWidth(t, podTable(), Options{Width: 120, Cursor: true, ASCII: true, Highlight: RowMark{Row: 2}})
	if !strings.Contains(ascii, "\n> db-0 ") {
		t.Errorf("the cursor's row is not marked in ASCII:\n%s", ascii)
	}
}

// The marked row's band runs the width of the screen, so that it reads as one
// row and not as a run of highlighted words.
func TestTheBandRunsTheWidthOfTheScreen(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, podTable(), Options{Format: Pretty, Width: 120, Cursor: true, Highlight: RowMark{Row: 1}}); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, "api-6d9f8-abcde") {
			if got := lipgloss.Width(line); got != 120 {
				t.Errorf("the band is %d cells, want 120: %q", got, line)
			}
		}
	}
}

// agentLog is what `rta agent log` lists on a terminal: when, what, by whom,
// on which record, and what became of it.
func agentLog() view.Table {
	return view.Table{
		Columns: []view.Column{
			{Name: "at", Kind: view.KindTimestamp}, {Name: "capability"}, {Name: "agent"},
			{Name: "record"}, {Name: "result", Kind: view.KindStatus},
		},
		Rows: [][]string{
			{"15:21:24", "note.rm", "claude", "—", "refused · bad argument"},
			{"15:21:24", "kv.get", "claude", "app/db-password", "refused · no grant"},
			{"15:21:24", "kv.get", "claude", "app/api-token", "ran · by grant · revealed"},
			{"15:21:33", "gen.password", "codex", "—", "ran"},
		},
	}
}

// Sixty-six cells of content are a grid at eighty columns: a box spent three
// cells a column on its borders and sent the same log to a block a row.
func TestAnAgentLogIsAGridAtEightyColumns(t *testing.T) {
	out, widest := renderWidth(t, agentLog(), Options{Width: 80, Screen: true})
	if !isGrid(out) {
		t.Fatalf("records at 80:\n%s", out)
	}
	if widest > 80 {
		t.Errorf("drawn %d wide:\n%s", widest, out)
	}
	if !strings.Contains(out, "ran · by grant · revealed") {
		t.Errorf("a result was broken:\n%s", out)
	}
}

// A row that wraps is parted from the next by a faint rule, so that its
// second line is not read as a row of its own; a grid whose rows are a line
// each draws none, and neither does one whose values are cut to a line.
func TestAHairlinePartsTheRowsOnlyWhenOneWraps(t *testing.T) {
	wraps := view.Table{
		Columns: []view.Column{{Name: "ID", Kind: view.KindNumber}, {Name: "Task"}},
		Rows: [][]string{
			{"3", "add the staging users to the audit group before the review on Friday"},
			{"4", "rotate the token"},
		},
	}
	out, _ := renderWidth(t, wraps, Options{Width: 40, Wrap: true})
	lines := strings.Split(out, "\n")
	ruled := 0
	for i, line := range lines {
		if strings.Trim(line, "─ ") == "" && strings.Contains(line, "─") {
			ruled++
			if i == 1 {
				t.Errorf("a rule under the heading:\n%s", out)
			}
		}
	}
	if ruled != 1 {
		t.Errorf("%d rules between two rows, want 1:\n%s", ruled, out)
	}
	for _, opts := range []Options{{Width: 120, Wrap: true}, {Width: 40}} {
		if flat, _ := renderWidth(t, wraps, opts); strings.Contains(flat, "─") {
			t.Errorf("a rule in a grid of one line a row:\n%s", flat)
		}
	}
}

// Cut to one line a row, every row is one line, and a value is cut by its
// shape: a path keeps its root and its name.
func TestACutGridIsOneLineARow(t *testing.T) {
	st := stylesFor(Options{Width: 80, NoColor: true})
	tbl := pathsTable(6)
	tbl.Rows = evenRows(tbl)
	var buf bytes.Buffer
	if err := prettyTable(&buf, tbl, st, 0, SortMark{}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if len(lines) != 7 {
		t.Fatalf("%d lines for 6 rows and a heading:\n%s", len(lines), buf.String())
	}
	if !strings.HasPrefix(lines[1], "/Users/…/") || !strings.Contains(lines[1], "/session_handler_00_test.go ") {
		t.Errorf("the path was not cut by its shape: %q", lines[1])
	}
}
