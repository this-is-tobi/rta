package cli

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A producer leaves a cell with nothing in it empty, and what that is drawn as is said
// here once: a dash for whoever reads the answer, and "" or null for a program.

func emptyCells() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Note", Role: view.RoleTitle}, {Name: "Due", Kind: view.KindTimestamp}, {Name: "Use", Kind: view.KindUsage}, {Name: "Tags"},
	}}
	t.Add(view.Plain("water the plants"), view.Plain("2026-10-31"), view.Number("12%", 12), view.Plain("home"))
	t.Add(view.Plain("call the bank"), view.Plain(""), view.Plain(""), view.Plain(" "))
	t.Total = len(t.Rows)
	return t
}

func TestAnEmptyCellIsDrawnAsADash(t *testing.T) {
	for _, o := range []Options{{}, {Width: 100, Screen: true}, {Width: 100, Screen: true, Fill: true, Wrap: true}} {
		out, _ := renderWidth(t, emptyCells(), o)
		if row := strings.Join(strings.Fields(lineWith(t, out, "call the bank")), " "); row != "call the bank — — —" {
			t.Errorf("%+v draws the row as %q, want a dash in each of its three empty cells:\n%s", o, row, out)
		}
	}
	// On a page too.
	page := view.Sections{Items: []view.Section{{ID: "notes", Title: "Notes", View: emptyCells()}}}
	if out, _ := renderWidth(t, page, Options{Width: 100}); strings.Count(lineWith(t, out, "call the bank"), "—") != 3 {
		t.Errorf("a page's table leaves its empty cells blank:\n%s", out)
	}
}

// The mark is a drawing, as a frame is, and ASCII is what a locale without UTF-8 is given.
func TestTheDashOfAnEmptyCellIsOneOfASCII(t *testing.T) {
	kv := view.KeyValue{Pairs: []view.Pair{{Key: "agent"}}}
	for want, v := range map[string]view.View{"call the bank - - -": emptyCells(), "agent -": kv} {
		out := renderASCII(t, v, 100)
		if got := strings.Join(strings.Fields(lineWith(t, out, strings.Split(want, " -")[0])), " "); got != want {
			t.Errorf("drawn %q, want %q", got, want)
		}
	}
}

// A mark beside values of a colour is the quietest thing in its column.
func TestTheDashOfAnEmptyCellIsMuted(t *testing.T) {
	out := renderColoured(t, emptyCells(), 100)
	if row := lineWith(t, out, "call the bank"); strings.Count(row, theme.Subtle.Render("—")) < 2 {
		t.Errorf("the dashes are not muted: %q", row)
	}
}

func TestAnEmptyValueOnAPageIsDrawnAsADash(t *testing.T) {
	kv := view.KeyValue{Pairs: []view.Pair{{Key: "agent", Value: ""}, {Key: "  ", Value: ""}, {Key: "guard", Value: "on"}}}
	out, _ := renderWidth(t, kv, Options{Width: 80})
	if got := strings.Fields(lineWith(t, out, "agent")); len(got) != 2 || got[1] != "—" {
		t.Errorf("a line with no value is drawn %q, want a dash:\n%s", got, out)
	}
	// A line with no name either is the blank one a page parts its lines with.
	if n := strings.Count(out, "—"); n != 1 {
		t.Errorf("%d dashes for one empty value:\n%s", n, out)
	}
	if got := md(t, kv); !strings.Contains(got, "| agent | — ") {
		t.Errorf("the report leaves the value blank:\n%s", got)
	}
}

// **A program is told with "" and null, whatever the column.** Written into the cell by the
// capability, the dash was in every format: `-o csv` gave a sheet a column of numbers with
// text in it, and `jq 'select(.agent == "")'` found the rows of one table and not of the next.
func TestAnEmptyCellIsEmptyToAProgram(t *testing.T) {
	for _, f := range []Format{JSON, YAML, CSV} {
		if out := render(t, emptyCells(), f); strings.Contains(out, "—") {
			t.Errorf("-o %s has the mark a person is drawn:\n%s", f, out)
		}
	}
	var got struct {
		Rows    [][]string       `json:"rows"`
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal([]byte(render(t, emptyCells(), JSON)), &got); err != nil {
		t.Fatal(err)
	}
	if got.Rows[1][1] != "" || got.Records[1]["Use"] != nil {
		t.Errorf("the empty cells are %q in the rows and %v in the records, want \"\" and null", got.Rows[1], got.Records[1])
	}
	rows, err := csv.NewReader(strings.NewReader(render(t, emptyCells(), CSV))).ReadAll()
	if err != nil || len(rows) != 3 || rows[2][1] != "" || rows[2][2] != "" {
		t.Errorf("csv = %q, %v, want its empty cells empty", rows, err)
	}
	if out := md(t, emptyCells()); strings.Count(lineWith(t, out, "call the bank"), "| — ") != 3 {
		t.Errorf("the report leaves the cells blank:\n%s", out)
	}
}

// What a cell left empty means in a table somebody wrote into a text is theirs to say.
func TestATableWrittenInMarkdownKeepsItsEmptyCells(t *testing.T) {
	text := view.Text{Body: "| Name | Due |\n|---|---|\n| bank |  |\n", Syntax: "markdown"}
	var out bytes.Buffer
	if err := Render(&out, text, Options{NoColor: true, Width: 80, Screen: true}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "—") || !strings.Contains(out.String(), "bank") {
		t.Errorf("the author's table is drawn with a mark they did not write:\n%s", out.String())
	}
}

// Drawn as a block, a row says the fields it has: a line for each it has not would be most
// of a narrow screen.
func TestARecordHasNoLineForAnEmptyField(t *testing.T) {
	tbl := findingsTable()
	tbl.Rows[1][3], tbl.Rows[1][4] = "", ""
	out, _ := renderWidth(t, tbl, Options{Width: 60, Fill: true, Wrap: true})
	if _, second, ok := strings.Cut(out, "express"); !ok || strings.Contains(second, "Link") || strings.Contains(second, "  —") {
		t.Errorf("an empty field has a line of its own:\n%s", out)
	}
}

func lineWith(t *testing.T, out, want string) string {
	t.Helper()
	for line := range strings.Lines(out) {
		if strings.Contains(line, want) {
			return strings.TrimRight(line, "\n")
		}
	}
	t.Fatalf("no line holds %q:\n%s", want, out)
	return ""
}
