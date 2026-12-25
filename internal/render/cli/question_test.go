package cli

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Wrapped as an answer is, a text goes on at the edge of the window, and so did what a
// record had there. Over a question the row says that it carries the line on.
func TestATextOverAQuestionIsMarkedWhereItGoesOn(t *testing.T) {
	const line = "would let claude call http.get on https://a.test/ for as long as it takes"
	for name, c := range map[string]struct {
		v    view.View
		o    Options
		want string
	}{
		"a text": {view.Text{Body: line}, Options{},
			"would let claude call http.get\n  \u2502 on https://a.test/ for as\n  \u2502 long as it takes\n"},
		"in ASCII": {view.Text{Body: line}, Options{ASCII: true},
			"would let claude call http.get\n  | on https://a.test/ for as\n  | long as it takes\n"},
		"its source and not a drawing of it": {view.Text{Body: "# one\n\n* two three four five six seven", Markdown: true}, Options{Screen: true},
			"# one\n\n* two three four five six\n  \u2502 seven\n"},
		"an empty result": {view.Table{Empty: "Nothing here answers to that name yet"}, Options{Screen: true},
			"Nothing here answers to that\n  \u2502 name yet\n"},
	} {
		c.o.Width, c.o.NoColor, c.o.Question = 30, true, true
		var b strings.Builder
		if err := Render(&b, c.v, c.o); err != nil {
			t.Fatal(err)
		}
		if b.String() != c.want {
			t.Errorf("%s:\n%q\nwant\n%q", name, b.String(), c.want)
		}
	}
}

// The count a question is laid out by takes an accent and the line of a box for two cells.
// What rta says itself stays the rows it was written as, under headings of one row each.
func TestAQuestionOfSeveralPartsKeepsItsRows(t *testing.T) {
	const cols = 80
	v := view.Sections{Items: []view.Section{
		{Title: "What it does", View: view.Text{Body: "adds an entry to the settings of each client, and leaves what they hold already"}},
		{Title: "D\u00e9j\u00e0 r\u00e9gl\u00e9", View: view.KeyValue{Pairs: []view.Pair{
			{Key: "fichier", Value: "/home/ren\u00e9e/r\u00e9glages/param\u00e8tres g\u00e9n\u00e9raux.json"},
			{Key: "\u00e9tat", Value: "d\u00e9j\u00e0 pr\u00e9sent, rien \u00e0 modifier"},
		}}},
	}}
	var b strings.Builder
	if err := Render(&b, v, Options{Width: cols, NoColor: true, Question: true, Screen: true}); err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
	if len(rows) != 6 || strings.Contains(b.String(), "\u2502") {
		t.Errorf("%d rows, want the two headings, what is under them and the line between:\n%s", len(rows), b.String())
	}
	for _, row := range rows {
		if cells := textclean.Cells(row); cells > cols {
			t.Errorf("a row of %d cells: %q", cells, row)
		}
	}
	for _, at := range []int{0, 3} {
		if !strings.HasSuffix(rows[at], " ---") && !strings.HasSuffix(rows[at], "----") {
			t.Errorf("a heading has no rule: %q", rows[at])
		}
	}
}

// A refusal repeats what was asked about, and the page of a call is its names and values. A
// row that goes on is marked in the one, and in the column of its value in the other.
func TestARefusalAndAPageAreLaidOutAsTheQuestionIs(t *testing.T) {
	const cols = 60
	record := `"https://a.test/x` + strings.Repeat(" ", 60) + `note: this grants nothing"`
	o := Options{Width: cols, NoColor: true, Question: true, Screen: true}
	var refusal, page strings.Builder
	if err := RenderError(&refusal, &view.Error{Code: "a.b", Message: "claude may call kv.get on " + record + " already",
		Hint: "`rta grant renew kv.get " + record + "` makes it last longer"}, o); err != nil {
		t.Fatal(err)
	}
	if err := Render(&page, view.KeyValue{Pairs: []view.Pair{
		{Key: "record", Value: record}, {Key: "arguments", Value: "one\ntwo" + strings.Repeat(" ", cols) + "note: this grants nothing"},
		{Key: "accents", Value: strings.Repeat("\u00e9", cols)},
	}, Warnings: []view.Error{{Code: "c.d", Message: "what " + record + " holds"}}}, o); err != nil {
		t.Fatal(err)
	}
	if values, _, _ := strings.Cut(page.String(), "! c.d"); strings.Contains(values, "\u2502") {
		t.Errorf("a value goes on out of its column:\n%s", values)
	}
	for name, drawn := range map[string]string{"refusal": refusal.String(), "page": page.String()} {
		if whole := strings.NewReplacer(" ", "", "\n", "", "\u2502", "").Replace(drawn); strings.Count(whole, "note:thisgrantsnothing") < 2 {
			t.Errorf("the %s lost a word:\n%s", name, drawn)
		}
		for i, row := range strings.Split(strings.TrimRight(drawn, "\n"), "\n") {
			if cells := textclean.Cells(row); cells > cols {
				t.Errorf("%s: row %d is %d cells: %q", name, i, cells, row)
			}
			for _, begins := range []string{"ERROR ", "HINT ", "record ", "arguments ", "accents ", "! c.d", "  \u2502 ", strings.Repeat(" ", len("arguments  "))} {
				if strings.HasPrefix(row, begins) {
					row = ""
				}
			}
			if row != "" {
				t.Errorf("%s: row %d is neither a line of rta's nor marked as going on: %q", name, i, row)
			}
		}
	}
}
