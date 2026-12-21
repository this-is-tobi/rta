package cli

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/goccy/go-yaml"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

var sampleTable = view.Table{
	Columns: []view.Column{
		{Name: "Name"},
		{Name: "Size", Kind: view.KindBytes},
	},
	Rows: [][]string{
		{"alpha", "10 MB"},
		{"beta", "2 GB"},
	},
	Total: 2,
}

func render(t *testing.T, v view.View, f Format) string {
	t.Helper()
	var buf bytes.Buffer
	if err := Render(&buf, v, Options{Format: f, NoColor: true}); err != nil {
		t.Fatalf("render %s: %v", f, err)
	}
	return buf.String()
}

func TestParseFormat(t *testing.T) {
	for _, ok := range []string{"", "pretty", "json", "yaml", "csv"} {
		if _, err := ParseFormat(ok); err != nil {
			t.Errorf("ParseFormat(%q) unexpected error: %v", ok, err)
		}
	}
	if _, err := ParseFormat("xml"); err == nil {
		t.Error("ParseFormat(xml) should fail")
	}
}

func TestJSONEnvelope(t *testing.T) {
	out := render(t, sampleTable, JSON)
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if m["type"] != "table" {
		t.Errorf("type = %v", m["type"])
	}
}

func TestYAML(t *testing.T) {
	out := render(t, view.Text{Body: "hello"}, YAML)
	if !strings.Contains(out, "type: text") || !strings.Contains(out, "body: hello") {
		t.Errorf("yaml output missing fields:\n%s", out)
	}
}

func TestCSV(t *testing.T) {
	out := render(t, sampleTable, CSV)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || lines[0] != "Name,Size" || lines[1] != "alpha,10 MB" {
		t.Errorf("csv output wrong:\n%s", out)
	}
}

// -o csv answers every view with a csv of its own.
//
// It refused anything but a table, and it refused after the handler had run:
// `note add x -o csv` added the note and exited 2, so a script that retried
// added it twice, and with RTA_OUTPUT=csv every write reported a failure after
// it had succeeded. A key/value view is its pairs and a text view its body,
// the shapes a person would draw; anything else is every value under the path
// -o json would give it, which is complete and says what it is.
func TestCSVAnswersEveryViewShape(t *testing.T) {
	cases := map[string]struct {
		v    view.View
		want [][]string
	}{
		"keyvalue": {
			view.KeyValue{Pairs: []view.Pair{{Key: "host", Value: "poire"}, {Key: "token", Value: "s3cret"}},
				Redacted: []string{"token"}},
			[][]string{{"key", "value"}, {"host", "poire"}, {"token", view.Mask}},
		},
		"text": {
			view.Text{Body: "added note 1: =x\nand a second line"},
			[][]string{{"text"}, {"added note 1: =x\nand a second line"}},
		},
		"tree": {
			view.Tree{Roots: []view.Node{{Label: "a", Children: []view.Node{{Label: "b", Detail: "c"}}}}},
			[][]string{{"path", "value"}, {"roots.0.children.0.detail", "c"},
				{"roots.0.children.0.label", "b"}, {"roots.0.label", "a"}, {"type", "tree"}},
		},
		"chart": {
			view.Chart{Kind: view.ChartBar, Series: []view.Series{{Name: "cpu0", Points: []float64{42.5}}}, Unit: "%"},
			[][]string{{"path", "value"}, {"kind", "bar"}, {"series.0.name", "cpu0"},
				{"series.0.points.0", "42.5"}, {"type", "chart"}, {"unit", "%"}},
		},
		"formula": {
			view.KeyValue{Pairs: []view.Pair{{Key: "=cmd", Value: "@SUM(A1)"}}},
			[][]string{{"key", "value"}, {"'=cmd", "'@SUM(A1)"}},
		},
	}
	for name, c := range cases {
		var out bytes.Buffer
		if err := Render(&out, c.v, Options{Format: CSV}); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		rows, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
		if err != nil {
			t.Errorf("%s: not csv (%v):\n%s", name, err, out.String())
			continue
		}
		if !slices.EqualFunc(rows, c.want, slices.Equal) {
			t.Errorf("%s:\n got %q\nwant %q", name, rows, c.want)
		}
	}

	// Sections nest any of the others, and a nil view is nothing to show.
	page := view.Sections{Items: []view.Section{{ID: "cpu", Title: "CPU", View: sampleTable}}}
	for name, v := range map[string]view.View{"sections": page, "nil": nil} {
		var out bytes.Buffer
		if err := Render(&out, v, Options{Format: CSV}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := csv.NewReader(strings.NewReader(out.String())).ReadAll(); err != nil {
			t.Errorf("%s: not csv (%v):\n%s", name, err, out.String())
		}
	}
}

// An empty result is its header row alone under -o csv, as an empty table
// always was.
//
// A text with no body wrote a row holding nothing, and a tree with no roots
// wrote `type,tree`: either way one row under the header, which a script
// that skips the header and acts on each row read as one result.
func TestAnEmptyResultIsItsHeaderRowInCSV(t *testing.T) {
	for name, c := range map[string]struct {
		v    view.View
		want string
	}{
		"text":             {view.Text{}, "text\n"},
		"text with a note": {view.Text{Body: "\n", Empty: "no uncommitted changes"}, "text\n"},
		"tree":             {view.Tree{Roots: []view.Node{}, Empty: "no keys yet"}, "path,value\n"},
		"chart":            {view.Chart{Kind: view.ChartLine, Unit: "%"}, "path,value\n"},
		"sections":         {view.Sections{}, "path,value\n"},
		"keyvalue":         {view.KeyValue{}, "key,value\n"},
		"table":            {view.Table{Columns: []view.Column{{Name: "ID"}}}, "ID\n"},
	} {
		var out bytes.Buffer
		if err := Render(&out, c.v, Options{Format: CSV}); err != nil || out.String() != c.want {
			t.Errorf("%s: csv = %q (%v), want %q", name, out.String(), err, c.want)
		}
	}
	// A page with nothing but warnings still has something to say: what it
	// could not produce is what csv writes of it.
	var out bytes.Buffer
	partial := view.Sections{Warnings: []view.Error{{Code: "sys.temp.unreadable", Message: "no sensor"}}}
	if err := Render(&out, partial, Options{Format: CSV}); err != nil || !strings.Contains(out.String(), "sys.temp.unreadable") {
		t.Errorf("a page of warnings = %q (%v), want its warnings", out.String(), err)
	}
}

// csv is the format whose only reason to exist is being fed to another
// program, and it was the one renderer that dropped Table.Total: three rows
// of a 744-row result came out byte-identical to a complete three-row
// answer, so nothing downstream could tell a page from the whole set.
func TestCSVReportsTruncationOnTheNotesChannel(t *testing.T) {
	page := view.Table{
		Columns: []view.Column{{Name: "pid"}},
		Rows:    [][]string{{"1"}, {"2"}, {"3"}},
		Total:   744,
	}
	var out, notes bytes.Buffer
	if err := Render(&out, page, Options{Format: CSV, Notes: &notes}); err != nil {
		t.Fatal(err)
	}
	if got := notes.String(); got != "# 3 of 744 rows\n" {
		t.Errorf("notes = %q, want the truncation reported", got)
	}
	// And the body stays pure csv: a consumer that has never heard of the
	// note still parses every byte it is handed as data.
	if strings.Contains(out.String(), "#") {
		t.Errorf("the note leaked into the csv body:\n%s", out.String())
	}
	rows, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
	if err != nil {
		t.Fatalf("body is not csv: %v\n%s", err, out.String())
	}
	if len(rows) != 4 {
		t.Errorf("csv rows = %d, want the header and three rows: %v", len(rows), rows)
	}

	// A complete table says nothing. A note printed on every run is a note
	// nobody reads on the run that matters.
	out.Reset()
	notes.Reset()
	if err := Render(&out, sampleTable, Options{Format: CSV, Notes: &notes}); err != nil {
		t.Fatal(err)
	}
	if notes.Len() != 0 {
		t.Errorf("a complete table wrote a note: %q", notes.String())
	}

	// nil Notes is the documented default, and a host with nowhere to put
	// them must not pay for that with a panic.
	if err := Render(io.Discard, page, Options{Format: CSV}); err != nil {
		t.Fatalf("csv with no notes channel: %v", err)
	}
}

// -o csv says it feeds a spreadsheet, and Excel, LibreOffice Calc and Google
// Sheets all read a cell opening with =, +, - or @ as a formula to evaluate
// rather than text to display (CWE-1236). encoding/csv quotes a field for a
// comma, a quote or a newline — never for a leading character like this —
// so nothing between a capability's own data and the file on disk was
// neutralizing it.
func TestCSVNeutralizesFormulaTriggerCells(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "=cmd"}, {Name: "note"}},
		Rows: [][]string{
			{"=cmd|' /C calc'!A0", "ok"},
			{"+HYPERLINK(\"http://x\",\"y\")", "ok"},
			{"-2+cmd|' /C calc'!A0", "ok"},
			{"\t=1+1", "ok"},
			{"@SUM(A1:A2)", "ok"},
			{"alpha", "hello, world"},
		},
	}
	out := render(t, tbl, CSV)
	rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		t.Fatalf("body is not csv: %v\n%s", err, out)
	}
	want := [][]string{
		{"'=cmd", "note"},
		{"'=cmd|' /C calc'!A0", "ok"},
		{"'+HYPERLINK(\"http://x\",\"y\")", "ok"},
		{"'-2+cmd|' /C calc'!A0", "ok"},
		{"'\t=1+1", "ok"},
		{"'@SUM(A1:A2)", "ok"},
		// An ordinary cell, including one whose standard CSV quoting (the
		// comma) has nothing to do with formula triggers, must round-trip
		// untouched.
		{"alpha", "hello, world"},
	}
	if len(rows) != len(want) {
		t.Fatalf("got %d rows, want %d:\n%v", len(rows), len(want), rows)
	}
	for i := range want {
		for j := range want[i] {
			if rows[i][j] != want[i][j] {
				t.Errorf("row %d col %d = %q, want %q", i, j, rows[i][j], want[i][j])
			}
		}
	}
}

// The guard stops at what can run. A lone "-" placeholder, a negative number
// and a force-update refspec cannot call a function, reach another file or
// run a command, so a prefix on them only turned a value a script reads into
// text it had to strip.
func TestCSVLeavesInertSignedCellsAlone(t *testing.T) {
	for cell, want := range map[string]string{
		"-":                                   "-",
		"-12":                                 "-12",
		"+3.5":                                "+3.5",
		"-1.5e-3":                             "-1.5e-3",
		"+refs/heads/*:refs/remotes/origin/*": "+refs/heads/*:refs/remotes/origin/*",
		"-5 MB":                               "'-5 MB",
		"-SUM(A1:A2)":                         "'-SUM(A1:A2)",
		"+A1|B1":                              "'+A1|B1",
		"+'x.xlsx'!A1":                        "'+'x.xlsx'!A1",
		"=1":                                  "'=1",
		"=-":                                  "'=-",
		"@A1":                                 "'@A1",
	} {
		if got := csvSafeCell(cell); got != want {
			t.Errorf("csvSafeCell(%q) = %q, want %q", cell, got, want)
		}
	}
}

func TestPrettyTable(t *testing.T) {
	out := render(t, sampleTable, Pretty)
	for _, want := range []string{"NAME", "SIZE", "alpha", "2 GB"} {
		if !strings.Contains(out, want) {
			t.Errorf("pretty table missing %q:\n%s", want, out)
		}
	}
}

// A cell with a line break in it is one cell. The grid draws nothing between
// rows, so "thing" under a blank key read as a row of its own: a rule between the
// rows puts the second line in the row it belongs to. A table with no line break
// in any cell keeps the compact grid, which is every listing there is.
func TestAMultiLineCellIsBoundedByRowRules(t *testing.T) {
	cells := view.Table{
		Columns: []view.Column{{Name: "Key"}, {Name: "Description"}},
		Rows:    [][]string{{"k1", "does a\nthing"}, {"k2", "plain"}},
	}
	rule := func(out string) int {
		n := 0
		for _, line := range strings.Split(strings.TrimRight(ansi.Strip(out), "\n"), "\n") {
			if strings.HasPrefix(line, "├") {
				n++
			}
		}
		return n
	}
	out := render(t, cells, Pretty)
	if got := rule(out); got != 2 {
		t.Errorf("a table with a multi-line cell has %d inner rules, want one under the header and one between its rows:\n%s", got, out)
	}
	lines := strings.Split(strings.TrimRight(ansi.Strip(out), "\n"), "\n")
	if i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "thing") }); i < 0 ||
		!strings.HasPrefix(lines[i+1], "├") {
		t.Errorf("the second line of the cell is not closed by the rule under its row:\n%s", out)
	}

	cells.Rows[0][1] = "does a thing"
	if out := render(t, cells, Pretty); rule(out) != 1 {
		t.Errorf("a table with no line break in a cell gained rules between its rows:\n%s", out)
	}
}

func TestPrettyKeyValueRedaction(t *testing.T) {
	kv := view.KeyValue{
		Pairs:    []view.Pair{{Key: "user", Value: "tobi"}, {Key: "password", Value: "hunter2"}},
		Redacted: []string{"password"},
	}
	for _, f := range []Format{Pretty, JSON, YAML} {
		out := render(t, kv, f)
		if strings.Contains(out, "hunter2") {
			t.Errorf("%s output leaks secret:\n%s", f, out)
		}
		if !strings.Contains(out, view.Mask) {
			t.Errorf("%s output missing mask:\n%s", f, out)
		}
	}
}

// Every format that turns a view into bytes a caller can read has to mask,
// and csv is the one that could not: it asserted straight to view.Table and
// wrote the rows, so the redaction promise held in three formats out of four.
// It was harmless only because no view could declare a secret in a table yet.
func TestEveryFormatMasksARedactedTable(t *testing.T) {
	tbl := view.Table{
		Columns:  []view.Column{{Name: "key"}, {Name: "value"}},
		Rows:     [][]string{{"api-token", "hunter2"}},
		Redacted: []string{"value"},
	}
	for _, f := range []Format{Pretty, JSON, YAML, CSV} {
		out := render(t, tbl, f)
		if strings.Contains(out, "hunter2") {
			t.Errorf("%s output leaks the secret:\n%s", f, out)
		}
		if !strings.Contains(out, view.Mask) {
			t.Errorf("%s output is missing the mask:\n%s", f, out)
		}
		if !strings.Contains(out, "api-token") {
			t.Errorf("%s output dropped the non-secret column:\n%s", f, out)
		}
	}
}

func TestPrettyTree(t *testing.T) {
	tree := view.Tree{Roots: []view.Node{{
		Label: "public",
		Children: []view.Node{
			{Label: "users", Detail: "12 rows"},
			{Label: "orders"},
		},
	}}}
	out := render(t, tree, Pretty)
	for _, want := range []string{"public", "├── users", "12 rows", "└── orders"} {
		if !strings.Contains(out, want) {
			t.Errorf("tree missing %q:\n%s", want, out)
		}
	}
}

func TestPrettyChartBar(t *testing.T) {
	chart := view.Chart{
		Kind: view.ChartBar,
		Unit: "%",
		Max:  100,
		Series: []view.Series{
			{Name: "core0", Points: []float64{50}},
			{Name: "core1", Points: []float64{100}},
		},
	}
	out := render(t, chart, Pretty)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("bar lines = %d:\n%s", len(lines), out)
	}
	if !strings.Contains(lines[0], "core0") || !strings.Contains(lines[0], "50.0%") {
		t.Errorf("bar row missing label/value: %q", lines[0])
	}
	// 100% fills the whole bar; 50% fills half.
	if strings.Count(lines[1], "█") != strings.Count(lines[0], "█")*2 {
		t.Errorf("bar scaling wrong:\n%s", out)
	}
}

func TestPrettyChartLine(t *testing.T) {
	chart := view.Chart{
		Kind:   view.ChartLine,
		Unit:   "ms",
		Series: []view.Series{{Name: "rtt", Points: []float64{1, 5, 3, 8, 2}}},
	}
	out := render(t, chart, Pretty)
	if !strings.Contains(out, "── rtt  1.00  8.00  2.00") || !regexp.MustCompile(`ms +min +max +last`).MatchString(out) {
		t.Errorf("legend missing:\n%s", out)
	}
	if !strings.Contains(out, "┤") {
		t.Errorf("no plot axis drawn:\n%s", out)
	}
}

func TestChartEnvelope(t *testing.T) {
	chart := view.Chart{Kind: view.ChartBar, Series: []view.Series{{Name: "x", Points: []float64{1}}}}
	out := render(t, chart, JSON)
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err)
	}
	if m["type"] != "chart" || m["kind"] != "bar" {
		t.Errorf("chart envelope wrong: %v", m)
	}
}

func TestEmptyChart(t *testing.T) {
	out := render(t, view.Chart{Kind: view.ChartLine}, Pretty)
	if !strings.Contains(out, "no data") {
		t.Errorf("empty chart should say so: %q", out)
	}
}

func TestRenderError(t *testing.T) {
	e := view.Errorf("pg.conn.refused", "connection refused").WithHint("run rta doctor")
	var buf bytes.Buffer
	if err := RenderError(&buf, e, Options{NoColor: true}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"ERROR", "pg.conn.refused", "connection refused", "HINT", "run rta doctor"} {
		if !strings.Contains(out, want) {
			t.Errorf("error output missing %q:\n%s", want, out)
		}
	}
	// JSON form is structured.
	buf.Reset()
	if err := RenderError(&buf, e, Options{Format: JSON}); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		t.Fatalf("error json invalid: %v", err)
	}
	if m["type"] != "error" || m["code"] != "pg.conn.refused" {
		t.Errorf("error json wrong: %v", m)
	}
}

// --output has to keep applying when something goes wrong, which is exactly
// when a script needs a code it can branch on. RenderError special-cased json
// alone, so `-o json` gave a structured envelope and `-o yaml` gave a styled
// "ERROR pg.conn.refused" block no parser accepts: the CLI's two
// machine-readable formats disagreed about whether a failure was machine
// readable at all.
func TestErrorsHonourEveryMachineReadableFormat(t *testing.T) {
	e := view.Errorf("pg.conn.refused", "connection refused").WithHint("run rta doctor")

	decode := map[Format]func([]byte, any) error{
		JSON: json.Unmarshal,
		YAML: yaml.Unmarshal,
	}
	for _, f := range []Format{JSON, YAML} {
		var buf bytes.Buffer
		if err := RenderError(&buf, e, Options{Format: f}); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		var m map[string]any
		if err := decode[f](buf.Bytes(), &m); err != nil {
			t.Fatalf("%s error output does not parse as %s: %v\n%s", f, f, err, buf.String())
		}
		if m["type"] != "error" || m["code"] != "pg.conn.refused" {
			t.Errorf("%s error envelope wrong: %v", f, m)
		}
		if m["message"] != "connection refused" || m["hint"] != "run rta doctor" {
			t.Errorf("%s dropped the message or the hint: %v", f, m)
		}
	}
}

// csv is the deliberate exception and this pins it, so that the next reader
// finds a decision rather than an oversight. An error is one coded fact and a
// hint; a one-row code,message,hint table is a shape no capability produces,
// so a consumer piping csv into a column-indexed reader would get something
// that parses and means nothing.
func TestCSVErrorsFallBackToProseOnPurpose(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderError(&buf, view.Errorf("kv.locked", "store is locked"), Options{Format: CSV, NoColor: true}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "ERROR") || !strings.Contains(out, "store is locked") {
		t.Errorf("csv errors should render the human block:\n%s", out)
	}
	if strings.Contains(out, "kv.locked,") {
		t.Errorf("csv grew an error table shape:\n%s", out)
	}
}

// TestMarkdownTextIsRendered: on styled output a markdown Text view is drawn
// by prettyMarkdown (heading markers give way to the heading style); without
// color the markers stay — honest, grep-able pipe output. Plain Text stays
// verbatim everywhere, and structured formats always carry the raw body.
func TestMarkdownTextIsRendered(t *testing.T) {
	md := view.Text{Body: "# Title\n\nsome *emphasis* here", Markdown: true}
	var buf bytes.Buffer
	if err := Render(&buf, md, Options{Format: Pretty}); err != nil { // color on
		t.Fatal(err)
	}
	styled := buf.String()
	if strings.Contains(styled, "# Title") {
		t.Errorf("markdown not rendered, raw heading survives: %q", styled)
	}
	if !strings.Contains(styled, "Title") || !strings.Contains(styled, "emphasis") {
		t.Errorf("rendered markdown lost content: %q", styled)
	}

	piped := render(t, md, Pretty) // NoColor: markdown source preserved
	if !strings.Contains(piped, "# Title") {
		t.Errorf("no-color markdown must keep the source: %q", piped)
	}

	plain := render(t, view.Text{Body: "# Title"}, Pretty)
	if !strings.Contains(plain, "# Title") {
		t.Errorf("plain text must stay verbatim: %q", plain)
	}

	// Structured formats always carry the raw body: agents get the source.
	raw := render(t, md, JSON)
	if !strings.Contains(raw, "# Title") {
		t.Errorf("json body must keep raw markdown: %q", raw)
	}
}

// TestMarkdownWrapsToWidth: word-wrap follows Options.Width so TUI panes and
// tiles reflow like every other view.
func TestMarkdownWrapsToWidth(t *testing.T) {
	long := view.Text{Body: strings.Repeat("word ", 40), Markdown: true}
	var buf bytes.Buffer
	if err := Render(&buf, long, Options{Format: Pretty, NoColor: true, Width: 40}); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(buf.String(), "\n") {
		if len(line) > 45 { // a small margin over the width
			t.Fatalf("line exceeds width: %q", line)
		}
	}
}

// TestPrettySectionsComposes: a composite renders each child through the same
// pipeline, under its own heading — the component model end to end.
func TestPrettySectionsComposes(t *testing.T) {
	v := view.Sections{Items: []view.Section{
		{Title: "identity", View: view.KeyValue{Pairs: []view.Pair{{Key: "host", Value: "poire"}}}},
		{Title: "storage", View: sampleTable},
	}}
	out := render(t, v, Pretty)
	for _, want := range []string{"IDENTITY", "host", "poire", "STORAGE", "alpha", "10 MB"} {
		if !strings.Contains(out, want) {
			t.Errorf("sections output missing %q:\n%s", want, out)
		}
	}
	// Headings order follows the composition.
	if strings.Index(out, "IDENTITY") > strings.Index(out, "STORAGE") {
		t.Error("sections rendered out of order")
	}
}

// A section whose handler failed is dropped from the page, which is the
// right default — one dead sensor should not cost the reader the six that
// answered — but it used to leave nothing behind at all: six sections where
// there should be seven looked exactly like a page that only ever had six,
// to a person and to a monitoring check alike.
func TestPrettySectionsShowsWhatThePageCouldNotProduce(t *testing.T) {
	page := view.Sections{
		Items: []view.Section{
			{Title: "identity", View: view.KeyValue{Pairs: []view.Pair{{Key: "host", Value: "poire"}}}},
		},
		Warnings: []view.Error{
			{Code: "page.section.failed", Message: "temperature: no such sensor", Hint: "linux only"},
		},
	}
	out := render(t, page, Pretty)
	for _, want := range []string{"page.section.failed", "temperature: no such sensor", "linux only"} {
		if !strings.Contains(out, want) {
			t.Errorf("the degraded page does not say so, missing %q:\n%s", want, out)
		}
	}
	// Under the sections, not among them: a warning is not a seventh section.
	if strings.Index(out, "IDENTITY") > strings.Index(out, "page.section.failed") {
		t.Errorf("warnings rendered above the content:\n%s", out)
	}
	// A complete page stays exactly as quiet as it was.
	page.Warnings = nil
	if quiet := render(t, page, Pretty); strings.Contains(quiet, "!") {
		t.Errorf("a complete page grew a warning marker:\n%s", quiet)
	}
}

// Section.ID is the handle a script addresses a section by; Title is what a
// reader sees, and is free to be reworded. A renderer that printed Key would
// show "cpu_temp" where the page says "Temperature" the moment a producer
// started declaring ids.
func TestRenderersShowTheSectionTitleNotItsID(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "cpu_temp", Title: "Temperature", View: view.Text{Body: "48C"}},
	}}
	for _, f := range []Format{Pretty, Markdown} {
		out := render(t, page, f)
		if !strings.Contains(strings.ToLower(out), "temperature") {
			t.Errorf("%s dropped the title:\n%s", f, out)
		}
		if strings.Contains(strings.ToLower(out), "cpu_temp") {
			t.Errorf("%s showed the section id to the reader:\n%s", f, out)
		}
	}
}

func TestSectionsJSONRoundTrip(t *testing.T) {
	v := view.Sections{Items: []view.Section{
		{Title: "one", View: view.Text{Body: "hello"}},
	}}
	out := render(t, v, JSON)
	if !strings.Contains(out, `"sections"`) || !strings.Contains(out, `"text"`) || !strings.Contains(out, "hello") {
		t.Errorf("sections json wrong:\n%s", out)
	}
}

// --- Filling ------------------------------------------------------------
//
// A bordered pane is drawn at its own size whatever the content does, so a
// table that stops halfway across it is a gap, not restraint.

func renderWidth(t *testing.T, v view.View, opts Options) (string, int) {
	t.Helper()
	var buf bytes.Buffer
	opts.Format = Pretty
	opts.NoColor = true
	if err := Render(&buf, v, opts); err != nil {
		t.Fatal(err)
	}
	out := strings.TrimRight(buf.String(), "\n")
	widest := 0
	for _, line := range strings.Split(out, "\n") {
		widest = max(widest, lipgloss.Width(line))
	}
	return out, widest
}

var taskTable = view.Table{
	Columns: []view.Column{
		{Name: "ID", Kind: view.KindNumber},
		{Name: "Age", Kind: view.KindDuration},
		{Name: "Task"},
	},
	Rows: [][]string{{"3", "16h", "add the staging users to the audit group"}},
}

func TestFillUsesTheWholeWidth(t *testing.T) {
	_, got := renderWidth(t, taskTable, Options{Width: 80, Fill: true})
	if got != 80 {
		t.Errorf("table width = %d, want the 80 it was given", got)
	}
}

// columnWidths reads the rendered column widths off the top border, which is
// the only measurement that cannot disagree with what is on screen.
func columnWidths(out string) []int {
	top := strings.Split(out, "\n")[0]
	top = strings.TrimPrefix(strings.TrimSuffix(top, "╮"), "╭")
	var widths []int
	for _, seg := range strings.Split(top, "┬") {
		widths = append(widths, lipgloss.Width(seg))
	}
	return widths
}

// …and the space goes to the prose, not to the ID column. lipgloss's own
// expansion widens the *narrowest* column first, which is the wrong answer
// given with great precision.
func TestFillWidensTheTextColumn(t *testing.T) {
	out, _ := renderWidth(t, taskTable, Options{Width: 80, Fill: true})
	w := columnWidths(out)
	if len(w) != 3 {
		t.Fatalf("columns = %v", w)
	}
	if w[0] > 4 || w[1] > 5 {
		t.Errorf("the ID and Age columns grew (%v):\n%s", w, out)
	}
	if w[2] < 60 {
		t.Errorf("the task column got %d cells of the 80:\n%s", w[2], out)
	}
}

// A column with one long outlier keeps its heading and its ordinary values.
// lipgloss shrank INSTALLED to the median of its cells, which a pseudo-version
// in one row left no wider than "v2.18.", so `rta pkg outdated go` at a hundred
// cells drew the heading as "INSTA…" and cut "v2.18.0" in two lines. The outlier
// wraps; the rest do not.
func TestAColumnWithOneLongOutlierKeepsItsHeadingAndItsOrdinaryValues(t *testing.T) {
	outdated := view.Table{
		Columns: []view.Column{{Name: "target"}, {Name: "package"}, {Name: "installed"}, {Name: "latest"}, {Name: "status"}, {Name: "upgrade"}},
		Rows: [][]string{
			{"go", "goreleaser", "v2.18.0", "v2.18.2", "outdated", "go install github.com/goreleaser/goreleaser/v2@latest"},
			{"go", "govulncheck", "v1.7.0", "v1.8.0", "outdated", "go install golang.org/x/vuln/cmd/govulncheck@latest"},
			{"go", "rta", "v0.31.1-0.20260928215756-14f7fa9d1c3e", "v0.33.0", "outdated", "go install github.com/this-is-tobi/rta/cmd/rta@latest"},
		},
	}
	const width = 100
	out, widest := renderWidth(t, outdated, Options{Width: width})
	if widest > width {
		t.Errorf("drawn %d wide in %d:\n%s", widest, width, out)
	}
	for _, want := range []string{"INSTALLED", "LATEST", "STATUS", "v2.18.0 ", "v1.7.0 ", "v2.18.2 ", "v1.8.0 ", "v0.33.0 "} {
		if !strings.Contains(out, want) {
			t.Errorf("%q was cut:\n%s", want, out)
		}
	}
}

// A value that cannot wrap beside its key goes under it rather than past the
// edge. wrap's floor of minWrap cells is measured from the continuation indent,
// so with a key column of 24 and a width of 34 it broke the prose at 16 into
// ten cells of room, and a dashboard tile clipped each line with an ellipsis:
// `connected now  none — no client has an rta server open` read "none — no c…",
// and everything the clip took was gone.
func TestAValueWithNoRoomBesideItsKeyHangsUnderIt(t *testing.T) {
	kv := view.KeyValue{Pairs: []view.Pair{
		{Key: "waiting on you", Value: "0"},
		{Key: "connected now", Value: "none — no client has an rta server open; `rta mcp install claude`, then restart the client"},
		{Key: "calls in the last hour", Value: "0"},
	}}
	const width = 34
	out, widest := renderWidth(t, kv, Options{Width: width})
	if widest > width {
		t.Errorf("drawn %d wide in %d:\n%s", widest, width, out)
	}
	for _, word := range strings.Fields("none — no client has an rta server open; `rta mcp install claude`, then restart the client") {
		if !strings.Contains(out, word) {
			t.Errorf("%q is missing from:\n%s", word, out)
		}
	}
	// The short ones keep their place beside the key.
	for _, want := range []string{"waiting on you          0", "calls in the last hour  0"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q was moved off its line:\n%s", want, out)
		}
	}
	// And a terminal wide enough for the value beside its key is untouched.
	wide, _ := renderWidth(t, kv, Options{Width: 100})
	if !strings.Contains(wide, "connected now           none — no client has an rta server open;") {
		t.Errorf("a wide terminal lost the layout beside the key:\n%s", wide)
	}
}

// A table wider than its terminal gives up the long columns, not the short
// ones. lipgloss shrinks by the gap between a column's width and the median of
// its cells, and a short column under a long heading is the widest gap there
// is: `rta keys list` at a hundred cells drew LOCKED and BACKUP as "LO…" and
// "BA…", cut "ssh-ed25519" in two, and left the path whole.
func TestAShortColumnIsNotTheFirstThingASqueezeTakesFrom(t *testing.T) {
	keys := view.Table{
		Columns: []view.Column{{Name: "key"}, {Name: "type"}, {Name: "locked"}, {Name: "backup"}, {Name: "fingerprint"}},
		Rows: [][]string{
			{"/Users/tobi/.ssh/id_ed25519", "ssh-ed25519", "no", "yes", "SHA256:48Vy19lnO44KDdmzTvhLurOgRnZx6D+UJ3hBvuubWQc"},
			{"/Users/tobi/.ssh/id_rsa_work", "ssh-rsa", "yes", "no", "SHA256:SG2HLdK9EVs96v35Jp8URpRmdMj5lkA/b7OHVnsyvc0"},
		},
	}
	for _, width := range []int{110, 100, 90} {
		out, got := renderWidth(t, keys, Options{Width: width})
		if got > width {
			t.Errorf("width %d: drawn %d wide:\n%s", width, got, out)
		}
		for _, want := range []string{"LOCKED", "BACKUP", "ssh-ed25519", "ssh-rsa"} {
			if !strings.Contains(out, want) {
				t.Errorf("width %d: %q was cut:\n%s", width, want, out)
			}
		}
	}
}

// Without Fill nothing changes: a command writing to a pipe or a scrollback
// wants its natural width.
func TestWidthAloneIsStillACeiling(t *testing.T) {
	_, natural := renderWidth(t, taskTable, Options{})
	_, got := renderWidth(t, taskTable, Options{Width: 80})
	if got != natural {
		t.Errorf("width without fill changed the table: %d, natural %d", got, natural)
	}
}

// A table of numbers gains nothing from being stretched: pulling columns
// apart makes a row harder to follow, not easier.
func TestFillLeavesATableWithNoProseAlone(t *testing.T) {
	numbers := view.Table{
		Columns: []view.Column{{Name: "ID", Kind: view.KindNumber}, {Name: "Age", Kind: view.KindDuration}},
		Rows:    [][]string{{"3", "16h"}},
	}
	_, natural := renderWidth(t, numbers, Options{})
	_, got := renderWidth(t, numbers, Options{Width: 80, Fill: true})
	if got != natural {
		t.Errorf("numeric table stretched to %d, natural %d", got, natural)
	}
}

// Of two prose columns, the widest takes what is going spare and the other
// keeps its width: one column flexes, and the rest stay beside the row's name.
func TestFillGivesTheSlackToTheWidestProseColumn(t *testing.T) {
	two := view.Table{
		Columns: []view.Column{{Name: "ID", Kind: view.KindNumber}, {Name: "Task"}, {Name: "Note"}},
		Rows:    [][]string{{"3", "add the staging users to the audit group", "after the review"}},
	}
	out, got := renderWidth(t, two, Options{Width: 100, Fill: true})
	if got != 100 {
		t.Fatalf("table width = %d, want 100", got)
	}
	w := columnWidths(out)
	if w[2] != len("after the review")+2 {
		t.Errorf("the narrower prose column grew to %d (%v):\n%s", w[2], w, out)
	}
}

// A column of names is text too, and is given the slack as text is: a path
// beside its size stretched nothing, as if it were a table of figures.
func TestFillGivesAColumnOfNamesTheSlack(t *testing.T) {
	keys := view.Table{
		Columns: []view.Column{{Name: "Key", Kind: view.KindName}, {Name: "Size", Kind: view.KindBytes}},
		Rows:    [][]string{{"staging/app/db-password", "16 B"}},
	}
	if _, got := renderWidth(t, keys, Options{Width: 80, Fill: true}); got != 80 {
		t.Errorf("table width = %d, want the names stretched to 80", got)
	}
}

// A column of short labels is not prose, and room given to it is distance:
// `sys overview` padded a mount of "/" to 65 cells and a file system of "apfs"
// to 64 before the size they name, and `git log` drew a seven-character hash
// 23 cells wide. A table with nothing that wraps keeps its natural width.
func TestFillLeavesShortLabelsAtTheirWidth(t *testing.T) {
	disks := view.Table{
		Columns: []view.Column{{Name: "Mount"}, {Name: "FS"}, {Name: "Size", Kind: view.KindBytes}, {Name: "Use%", Kind: view.KindUsage}},
		Rows:    [][]string{{"/", "apfs", "926.4 GiB", "45%"}, {"/boot", "ext4", "1.0 GiB", "12%"}},
	}
	_, natural := renderWidth(t, disks, Options{})
	if out, got := renderWidth(t, disks, Options{Width: 200, Fill: true}); got != natural {
		t.Errorf("a table of labels stretched to %d, natural %d:\n%s", got, natural, out)
	}

	log := view.Table{
		Columns: []view.Column{{Name: "Hash"}, {Name: "Author"}, {Name: "Subject"}, {Name: "When", Kind: view.KindTimestamp}},
		Rows:    [][]string{{"7ede492", "Ada", "docs: add a guide to the release", "22m"}},
	}
	out, got := renderWidth(t, log, Options{Width: 120, Fill: true})
	if got != 120 {
		t.Fatalf("table width = %d, want the subject stretched to 120:\n%s", got, out)
	}
	if w := columnWidths(out); w[0] != len("HASH")+5 || w[1] != len("AUTHOR")+2 {
		t.Errorf("the hash and author columns grew (%v):\n%s", w, out)
	}
}

// Too wide is still too wide: filling must not disable shrinking.
func TestFillStillShrinksAnOverwideTable(t *testing.T) {
	long := view.Table{
		Columns: []view.Column{{Name: "Task"}, {Name: "Detail"}},
		Rows:    [][]string{{strings.Repeat("a", 60), strings.Repeat("b", 60)}},
	}
	_, got := renderWidth(t, long, Options{Width: 40, Fill: true})
	if got > 40 {
		t.Errorf("table width = %d, want it shrunk to 40", got)
	}
}

// A hyphen is not a place to break a line.
//
// x/ansi treats "-" as a breakpoint always, which is right for prose and wrong
// for everything this renderer shows: `rta explain s3.object.get` wrapped its
// own command line as "[--" / "endpoint <string>]", which is a line nobody can
// copy and a flag that reads as two things. Every hyphen in this tool is
// inside an identifier somebody may be about to paste.
func TestAFlagIsNeverBrokenInHalf(t *testing.T) {
	v := view.KeyValue{Pairs: []view.Pair{{
		Key:   "cli",
		Value: "rta s3 object get <bucket> <key> [--out <path>] [--endpoint <string>] [--access-key <string>]",
	}}}
	var buf bytes.Buffer
	if err := Render(&buf, v, Options{Format: Pretty, NoColor: true, Width: 60}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Count(out, "\n") < 2 {
		t.Fatalf("nothing wrapped, so nothing is under test:\n%s", out)
	}
	for _, whole := range []string{"--out", "--endpoint", "--access-key"} {
		if !strings.Contains(out, whole) {
			t.Errorf("%q was broken across lines:\n%s", whole, out)
		}
	}
}

// And a single token longer than the whole budget still cannot escape it: the
// word wrap leaves it alone, so a hard break has to finish the job.
func TestATokenLongerThanTheWidthIsStillBroken(t *testing.T) {
	v := view.Text{Body: "see https://example.com/" + strings.Repeat("a-very-long-path-segment/", 6)}
	var buf bytes.Buffer
	if err := Render(&buf, v, Options{Format: Pretty, NoColor: true, Width: 40}); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		if w := lipgloss.Width(line); w > 40 {
			t.Errorf("line is %d cells wide, want at most 40: %q", w, line)
		}
	}
}

// renderLines is the Pretty rendering of v at width, one entry per line.
func renderLines(t *testing.T, v view.View, width int) []string {
	t.Helper()
	var buf bytes.Buffer
	if err := Render(&buf, v, Options{Format: Pretty, NoColor: true, Width: width}); err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
}

// An over-long token is finished after a separator when one sits late enough
// in the budget, not at the exact cell the budget ran out. An IPv6 address in
// a 36-cell tile used to render as "2a01:e0a:b23:68c0:14cd:1" / "a1e:1cea:bc2f"
// — "1" and "a1e" read as hextets that do not exist, and nothing on the screen
// says whether a ":" was consumed at the join. Broken after a colon the
// separator is still there at the end of the first line and there is nothing
// to guess.
func TestAnIPv6AddressBreaksAfterAGroupSeparator(t *testing.T) {
	const addr = "2a01:e0a:b23:68c0:14cd:1a1e:1cea:bc2f"
	for _, width := range []int{20, 24} {
		lines := renderLines(t, view.Text{Body: addr}, width)
		if len(lines) < 2 {
			t.Fatalf("width %d: nothing wrapped, so nothing is under test: %q", width, lines)
		}
		for i, line := range lines {
			if w := lipgloss.Width(line); w > width {
				t.Errorf("width %d: line is %d cells wide: %q", width, w, line)
			}
			if i < len(lines)-1 && !strings.HasSuffix(line, ":") {
				t.Errorf("width %d: line %d breaks mid-group rather than after a ':': %q", width, i, line)
			}
		}
		if got := strings.Join(lines, ""); got != addr {
			t.Errorf("width %d: the halves do not rejoin to the address: %q", width, got)
		}
	}
	// The tile shape the defect was found in: a KeyValue whose key column
	// leaves the value the 24-cell budget above.
	lines := renderLines(t, view.KeyValue{Pairs: []view.Pair{{Key: "addresses", Value: addr}}}, 35)
	if len(lines) != 2 || !strings.HasSuffix(lines[0], ":") {
		t.Errorf("KeyValue at 35 did not break after a group separator:\n%s", strings.Join(lines, "\n"))
	}
}

// The break must apply only to a token the word wrap already gave up on.
// ansi.Wordwrap's breakpoints argument looks like the place for ":", and is
// not: a breakpoint there is a break opportunity taken as soon as the next
// word would overflow, so it wraps "https://example.com/abc" to "https:" /
// "//example.com/abc" — a six-cell line and a scheme severed from its URL,
// the defect this renderer already fought once. Stated as a test so the
// one-line version of this fix cannot come back.
func TestASchemeIsNeverSeveredFromItsURL(t *testing.T) {
	lines := renderLines(t, view.Text{Body: "https://example.com/abc"}, 20)
	for _, line := range lines {
		if line == "https:" || line == "http:" {
			t.Fatalf("the scheme was severed from its URL:\n%s", strings.Join(lines, "\n"))
		}
	}
	if want := []string{"https://example.com/", "abc"}; strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

// A value laid out in lines is drawn under its key when the key column would
// break those lines and the room under it keeps every one whole.
//
// The value is http.get's answer for a binary body. Each row of its dump is 78
// cells, 92 beside a 12-cell key, so an 80-column terminal broke every row at
// a space: the |.PNG........IHDR| gutter landed on a line of its own, away
// from the bytes it spells, and the short last row lost the padding that
// lines its gutter up with the others.
func TestALaidOutValueIsDrawnUnderItsKeyRatherThanBroken(t *testing.T) {
	body := format.Dump([]byte{
		0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R',
		0, 0, 0, 1, 0, 0, 0, 1,
	}, 256)
	kv := view.KeyValue{Pairs: []view.Pair{
		{Key: "status", Value: "200 OK"},
		{Key: "content-type", Value: "image/png"},
		{Key: "size", Value: "24 B"},
		{Key: "body", Value: body},
	}}
	besideTheKey := func(lines []string) bool {
		return slices.ContainsFunc(lines, func(l string) bool {
			return strings.HasPrefix(l, "body ") && strings.HasSuffix(l, "not plain text:")
		})
	}

	lines := renderLines(t, kv, 80)
	out := strings.Join(lines, "\n")
	if !slices.Contains(lines, "body") {
		t.Errorf("the key does not stand on a line of its own:\n%s", out)
	}
	for _, line := range strings.Split(body, "\n") {
		if !slices.Contains(lines, "  "+line) {
			t.Errorf("%q is not drawn whole under its key:\n%s", line, out)
		}
	}
	for _, line := range lines {
		if w := lipgloss.Width(line); w > 80 {
			t.Errorf("line is %d cells wide, want at most 80: %q", w, line)
		}
	}
	if !slices.Contains(lines, "status        200 OK") {
		t.Errorf("a one-line value moved away from its key:\n%s", out)
	}

	// Where the rows fit beside the key they stay there, and where they
	// would be broken under it as well nothing is gained by moving them:
	// the value keeps the place it has always had.
	for _, width := range []int{0, 120, 60} {
		if lines := renderLines(t, kv, width); !besideTheKey(lines) {
			t.Errorf("width %d: the value left its key:\n%s", width, strings.Join(lines, "\n"))
		}
	}
}

// The floor is what keeps the separator break from wasting more line than
// the mid-token break costs. Two anchors pin it, so a future change to the
// fraction has to argue with both: the last "/" of an advisory URL sits at
// cell 30 of a 40-cell budget and is worth taking; a path whose only
// separators sit before the floor keeps the hard break, byte for byte.
func TestASeparatorBreakIsTakenOnlyLateInTheBudget(t *testing.T) {
	cases := []struct {
		name  string
		body  string
		first string
	}{
		{"advisory URL", "https://osv.dev/vulnerability/GHSA-29mw-wpgm-hmr9",
			"https://osv.dev/vulnerability/"},
		{"no separator late enough", "https://example.com/" + strings.Repeat("a-very-long-path-segment/", 6),
			"https://example.com/a-very-long-path-seg"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lines := renderLines(t, view.Text{Body: tc.body}, 40)
			if lines[0] != tc.first {
				t.Errorf("first line = %q, want %q", lines[0], tc.first)
			}
			for _, line := range lines {
				if w := lipgloss.Width(line); w > 40 {
					t.Errorf("line is %d cells wide: %q", w, line)
				}
			}
			if got := strings.Join(lines, ""); got != tc.body {
				t.Errorf("the pieces do not rejoin to the token: %q", got)
			}
		})
	}
}
