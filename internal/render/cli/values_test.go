package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// csv is read by programs alone, so a cell with a value is written as the
// value: a spreadsheet sums 994662584320 and cannot sum "926.4 GiB". A
// status keeps its text, which says more than the word it is valued as.
// Pretty output keeps the cell; yaml carries both, the value in its type.
func TestCSVWritesACellsValueAndPrettyItsText(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "Mount"}, {Name: "Size", Kind: view.KindBytes}, {Name: "Status", Kind: view.KindStatus}}}
	tbl.Add(view.Plain("/"), view.Bytes(int64(994662584320)), view.Status("WARN >80%", "warn"))
	tbl.Add(view.Plain("/boot"), view.Plain("?"), view.Plain("unknown"))

	if got, want := render(t, tbl, CSV), "Mount,Size (bytes),Status\n/,994662584320,WARN >80%\n/boot,?,unknown\n"; got != want {
		t.Errorf("csv:\n%s\nwant:\n%s", got, want)
	}
	if got := render(t, tbl, Pretty); !strings.Contains(got, "926.4 GiB") || strings.Contains(got, "994662584320") {
		t.Errorf("pretty output does not draw the cell, or draws the value:\n%s", got)
	}
	got := render(t, tbl, YAML)
	if !strings.Contains(got, "- 994662584320") || !strings.Contains(got, "- warn") {
		t.Errorf("yaml does not carry the values:\n%s", got)
	}

	// A masked column's value is masked with it, in csv as everywhere.
	tbl.Redacted = []string{"Size"}
	if got := render(t, tbl, CSV); strings.Contains(got, "994662584320") || !strings.Contains(got, view.Mask) {
		t.Errorf("a redacted size reached csv:\n%s", got)
	}
}

// csv names the unit each column's values are written in, since it carries no
// kinds: a size in bytes, a length of time in seconds, a percentage in
// percent. Not where the name says it already, not for a time, which says its
// zone itself, and not for a column that writes no value.
func TestCSVNamesTheUnitItsValuesAreIn(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{
		{Name: "Name"}, {Name: "Size", Kind: view.KindBytes}, {Name: "Age", Kind: view.KindDuration},
		{Name: "Use%", Kind: view.KindPercent}, {Name: "CPU", Kind: view.KindUsage},
		{Name: "At", Kind: view.KindTimestamp}, {Name: "Raw", Kind: view.KindBytes},
	}}
	tbl.Add(view.Plain("a"), view.Bytes(int64(1024)), view.Duration("1m", time.Minute),
		view.Number("47.6%", 47.6), view.Number("12%", 12),
		view.Time("today", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)), view.Plain("1.5 GiB"))
	got, _, _ := strings.Cut(render(t, tbl, CSV), "\n")
	if want := "Name,Size (bytes),Age (seconds),Use%,CPU (%),At,Raw"; got != want {
		t.Errorf("header %q, want %q", got, want)
	}
}

// A name is written as a person reads it in csv, quoted where it does not read
// as itself, the way a status keeps its text. Every format but json is cleaned
// of what a terminal acts on, and the name itself would reach the file without
// its escape, which is another name; the quoted spelling comes through whole
// and says what the name was. Drawn even where cleaning would leave the name
// alone, so that a cell opening with a quotation mark is always a drawing and
// a program can read every one back the same way. json writes the name
// itself, and yaml writes none where cleaning would have changed it.
func TestANameIsWrittenAsDrawnInCSVAndAsItselfInJSON(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "Key", Kind: view.KindName}}}
	tbl.Add(view.Name("a\x1bb"))
	tbl.Add(view.Name("a b"))
	tbl.Add(view.Name(" padded "))
	if got, want := render(t, tbl, CSV), "Key\n\"\"\"a\\u001bb\"\"\"\na b\n\"\"\" padded \"\"\"\n"; got != want {
		t.Errorf("csv:\n%q\nwant:\n%q", got, want)
	}
	var doc struct {
		Values [][]any `json:"values"`
	}
	if err := json.Unmarshal([]byte(render(t, tbl, JSON)), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Values) != 3 || doc.Values[0][0] != "a\x1bb" || doc.Values[1][0] != "a b" || doc.Values[2][0] != " padded " {
		t.Errorf("json values %q, want the names themselves", doc.Values)
	}
	if got := render(t, tbl, YAML); strings.Contains(got, "- ab") || !strings.Contains(got, "- a b") {
		t.Errorf("yaml values are not the names it can write whole:\n%s", got)
	}
}

// A value taken from the text is the one csv writes, as json does: a time a
// plugin wrote with its offset and gave no value is valued in UTC, and csv
// wrote the text as written while json had it in UTC.
func TestCSVWritesTheValueATextHolds(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "At", Kind: view.KindTimestamp}}, Rows: [][]string{{"2026-10-31T14:02:00+01:00"}}}
	if got, want := render(t, tbl, CSV), "At\n2026-10-31T13:02:00Z\n"; got != want {
		t.Errorf("csv:\n%s\nwant:\n%s", got, want)
	}
}

// A list's `6m ago` is for the screen it is drawn on. Down a pipe and in a
// report it is read later, when the distance is no longer the one written, so
// the cell is the moment itself; `git log | grep 2026-12` has to find December.
func TestADistanceIsDrawnOnAScreenAndTheMomentEverywhereElse(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{{Name: "Hash"}, {Name: "Date", Kind: view.KindTimestamp}}}
	tbl.Add(view.Plain("4f2c1e0"), view.Time("6m ago", time.Date(2026, 12, 21, 14, 20, 5, 0, time.FixedZone("CET", 3600))))
	tbl.Add(view.Plain("90ab3d7"), view.Time("never", time.Time{}))
	page := view.Sections{Items: []view.Section{{Title: "commits", View: tbl}}}
	for _, v := range []view.View{tbl, page} {
		for _, c := range []struct {
			name string
			o    Options
			kept bool
		}{
			{"a screen", Options{Format: Pretty, NoColor: true, Width: 80, Screen: true}, false},
			{"a pipe", Options{Format: Pretty, NoColor: true}, true},
			{"a pipe with COLUMNS set", Options{Format: Pretty, NoColor: true, Width: 80}, true},
			{"a report", Options{Format: Markdown, Screen: true}, true},
		} {
			var b strings.Builder
			if err := Render(&b, v, c.o); err != nil {
				t.Fatal(err)
			}
			distance, moment := strings.Contains(b.String(), "6m ago"), strings.Contains(b.String(), "2026-12-21T13:20:05Z")
			if distance == c.kept || moment != c.kept || !strings.Contains(b.String(), "never") {
				t.Errorf("%s of a %s: the distance %v, the moment %v:\n%s", c.name, view.TypeOf(v), distance, moment, b.String())
			}
		}
	}
}
