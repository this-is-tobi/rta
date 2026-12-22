package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

func md(t *testing.T, v view.View) string {
	t.Helper()
	return render(t, v, Markdown)
}

// A markdown table whose rows disagree with its header is not a table — the
// renderer silently reassigns values to the wrong columns. Counting the cell
// separators is the cheapest way to catch that, and it catches the escaping
// bugs too, since an unescaped pipe shows up here as an extra column.
func checkGrid(t *testing.T, out string) {
	t.Helper()
	var cols, seen int
	for i, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if !strings.HasPrefix(line, "|") {
			cols = 0 // a blank line or prose ends the current table
			continue
		}
		n := strings.Count(line, "|") - strings.Count(line, "\\|")
		if cols == 0 {
			cols = n
			seen++
			continue
		}
		if n != cols {
			t.Errorf("line %d has %d cell borders, the table's header had %d:\n%s",
				i+1, n, cols, out)
		}
	}
	if seen == 0 {
		t.Errorf("expected at least one table:\n%s", out)
	}
}

func TestParseFormatAcceptsMarkdown(t *testing.T) {
	for _, spelling := range []string{"md", "markdown"} {
		got, err := ParseFormat(spelling)
		if err != nil {
			t.Fatalf("ParseFormat(%q): %v", spelling, err)
		}
		if got != Markdown {
			t.Errorf("ParseFormat(%q) = %q, want %q", spelling, got, Markdown)
		}
	}
	if _, err := ParseFormat("mkd"); err == nil {
		t.Error("an unknown format should still be rejected")
	}
}

// Markdown is the one format that renders the whole union — csv handles a
// single type and says so, and that asymmetry is deliberate, but a report
// format that silently emitted nothing for half the catalogue would be worse
// than not having one.
func TestMarkdownRendersEveryViewType(t *testing.T) {
	cases := []struct {
		name string
		v    view.View
		want string
	}{
		{"text", view.Text{Body: "nothing to report"}, "nothing to report"},
		{"markdown text", view.Text{Body: "# Heading", Markdown: true}, "# Heading"},
		{"keyvalue", view.KeyValue{Pairs: []view.Pair{{Key: "host", Value: "poire"}}}, "| host"},
		{"table", sampleTable, "| alpha"},
		{"tree", view.Tree{Roots: []view.Node{{Label: "root", Detail: "d",
			Children: []view.Node{{Label: "leaf"}}}}}, "  - leaf"},
		{"bar chart", view.Chart{Kind: view.ChartBar, Unit: "%", Series: []view.Series{
			{Name: "cpu", Points: []float64{12}}}}, "| cpu"},
		{"line chart", view.Chart{Kind: view.ChartLine, Series: []view.Series{
			{Name: "rtt", Points: []float64{3, 9, 5}}}}, "| rtt"},
		{"sections", view.Sections{Items: []view.Section{
			{Title: "one", View: view.Text{Body: "body"}}}}, "## one"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := md(t, tc.v)
			if strings.TrimSpace(out) == "" {
				t.Fatal("rendered nothing")
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("missing %q:\n%s", tc.want, out)
			}
		})
	}
}

// A line chart's table says each series' first and last point, and a chart
// that names its points says what they are named: where the range began and
// where it ended is what a report of a week is read for. A chart that names
// none has no such columns, and a bar is named by its series.
func TestMarkdownNamesTheFirstAndLastPointOfALabelledChart(t *testing.T) {
	line := view.Chart{Kind: view.ChartLine, Labels: []string{"Dec 19", "Dec 20", "Dec 21"},
		Series: []view.Series{
			{Name: "claude", Points: []float64{4.5, 9, 7}},
			{Name: "codex", Points: []float64{1, 3}},
			{Name: "gemini"},
		}}
	out := md(t, line)
	for _, want := range []string{
		"| Series | Min | Max | Last | Points | From   | To     |",
		"| claude | 4.5 | 9 | 7 | 3 | Dec 19 | Dec 21 |",
		"| codex | 1 | 3 | 3 | 2 | Dec 19 | Dec 20 |",
	} {
		if !strings.Contains(strings.Join(strings.Fields(out), " "), strings.Join(strings.Fields(want), " ")) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	// A series with no points names none, and a series with more points than
	// labels leaves the last unnamed.
	if got := strings.Fields(rowOf(out, "gemini")); got[len(got)-1] != "|" || strings.Contains(strings.Join(got, " "), "Dec") {
		t.Errorf("a series with no points is named: %q", rowOf(out, "gemini"))
	}
	short := line
	short.Labels = []string{"Dec 19"}
	if row := rowOf(md(t, short), "claude"); !strings.Contains(row, "Dec 19") || strings.Contains(row, "Dec 21") {
		t.Errorf("the last point of a series with one label is named: %q", row)
	}

	for name, v := range map[string]view.Chart{
		"a line chart with no labels": {Kind: view.ChartLine, Series: line.Series},
		"a bar chart with labels":     {Kind: view.ChartBar, Labels: line.Labels, Series: line.Series},
	} {
		if out := md(t, v); strings.Contains(out, "From") || strings.Contains(out, "Dec") {
			t.Errorf("%s has columns for labels:\n%s", name, out)
		}
	}
}

// A chart's figures are written in a report where they are read in a terminal:
// a currency before the figure, a symbol after it, a word after a space. "4.5$"
// was a figure nobody writes.
func TestMarkdownWritesAChartsUnitWhereItIsRead(t *testing.T) {
	for _, c := range []struct {
		kind view.ChartKind
		unit string
		want string
	}{
		{view.ChartLine, "$", "| claude | -$2 | $9 | -$2 | 3 |"},
		{view.ChartLine, "%", "| claude | -2% | 9% | -2% | 3 |"},
		{view.ChartLine, "ms", "| claude | -2 ms | 9 ms | -2 ms | 3 |"},
		{view.ChartBar, "$", "| claude | $4.5 |"},
	} {
		out := md(t, view.Chart{Kind: c.kind, Unit: c.unit,
			Series: []view.Series{{Name: "claude", Points: []float64{4.5, 9, -2}}}})
		if !strings.Contains(strings.Join(strings.Fields(out), " "), c.want) {
			t.Errorf("%s chart in %q has no %q:\n%s", c.kind, c.unit, c.want, out)
		}
	}
}

func rowOf(out, name string) string {
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "| "+name) {
			return line
		}
	}
	return ""
}

// A pipe inside a cell ends the cell early, shifting every value after it one
// column left — silently, and only for the rows that happen to contain one.
// Commands, CSP policies and shell snippets all carry pipes routinely.
func TestMarkdownEscapesPipesSoColumnsDoNotShift(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "check"}, {Name: "command"}, {Name: "status"}},
		Rows: [][]string{
			{"plain", "echo hi", "ok"},
			{"piped", "ps aux | grep rta", "ok"},
		},
	}
	out := md(t, tbl)
	checkGrid(t, out)
	if !strings.Contains(out, `\|`) {
		t.Errorf("the pipe was not escaped:\n%s", out)
	}
	if strings.Contains(out, "aux | grep") {
		t.Errorf("a raw pipe survived into a cell:\n%s", out)
	}
}

// inlineMarkdown is the one place every markdown-rendered cell goes through —
// table, tree, key/value, chart. Left unescaped, a link opens for real, a
// backtick opens a code span early, and a raw tag is read as HTML by any
// downstream renderer without its own sanitizer: a wiki, a static-site
// generator, an editor preview, a ticket tracker.
func TestMarkdownEscapesLinkCodeAndHTMLSyntaxInCells(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "note"}},
		Rows: [][]string{{
			"[Click to verify your account](https://evil.example/phish) and some `code` and <img src=x onerror=alert(1)>",
		}},
	}
	out := md(t, tbl)
	checkGrid(t, out)
	for _, raw := range []string{
		"[Click to verify your account](https://evil.example/phish)",
		"some `code` and",
		"and <img src=x onerror=alert(1)>",
	} {
		if strings.Contains(out, raw) {
			t.Errorf("unescaped markdown/HTML syntax survived into a cell (%q):\n%s", raw, out)
		}
	}
	for _, escaped := range []string{
		`\[Click to verify your account\]`,
		"\\`code\\`",
		"\\<img src=x onerror=alert(1)>",
	} {
		if !strings.Contains(out, escaped) {
			t.Errorf("missing escaped form %q:\n%s", escaped, out)
		}
	}
}

// A backslash in a cell is escaped too, or it undoes the escape written after
// it: `\<img …>` came out as `\\<img …>`, which markdown reads as a literal
// backslash followed by a raw tag — the tag the escape was there to stop.
func TestMarkdownABackslashCannotUndoAnEscape(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "note"}},
		Rows:    [][]string{{`\<img src=x onerror=alert(1)> and \[a\](https://evil.example) in dir\sub`}},
	}
	out := md(t, tbl)
	checkGrid(t, out)
	for _, escaped := range []string{`\\\<img`, `\\\[a\\\]`, `dir\\sub`} {
		if !strings.Contains(out, escaped) {
			t.Errorf("missing escaped form %q:\n%s", escaped, out)
		}
	}
}

// An empty result's sentence is a block of its own lines under -o md.
//
// It was escaped as a cell, so every newline became <br> and a list of
// commands aligned under each other — kv recipients, grant list — came out
// as one long line of source. And a sentence a plugin supplies is not
// trusted to be prose: a line opening with `#`, `>` or `- ` would have
// written a heading, a quote or a list into the report.
func TestMarkdownDrawsAnEmptySentenceAsItsOwnLines(t *testing.T) {
	say := "No store yet — nothing to read.\n\n" +
		"What it is locked with:\n" +
		"  rta kv init --generate     a key made for this store\n" +
		"  rta kv set <key> <value>   a passphrase, in dir\\"
	want := "No store yet — nothing to read.\n\n" +
		"What it is locked with:\\\n" +
		"rta kv init --generate     a key made for this store\\\n" +
		"rta kv set \\<key> \\<value>   a passphrase, in dir\\\\\n"
	for name, v := range map[string]view.View{
		"table": view.Table{Columns: []view.Column{{Name: "Type"}}, Empty: say},
		"text":  view.Text{Empty: say},
		"tree":  view.Tree{Empty: say},
	} {
		if out := md(t, v); out != want {
			t.Errorf("%s: md =\n%s\nwant\n%s", name, out, want)
		}
	}

	hostile := "# not a heading\n> not a quote\n- not a list\n+ nor this\n* nor this\n" +
		"1. not a list\n2) nor this\n---\n===\n___\n    not code\n```\n~~~\nplain"
	want = "\\# not a heading\\\n\\> not a quote\\\n\\- not a list\\\n\\+ nor this\\\n" +
		"\\* nor this\\\n1\\. not a list\\\n2\\) nor this\\\n\\---\\\n\\===\\\n\\___\\\n" +
		"not code\\\n\\`\\`\\`\\\n\\~~~\\\nplain\n"
	if out := md(t, view.Table{Columns: []view.Column{{Name: "x"}}, Empty: hostile}); out != want {
		t.Errorf("block syntax in a sentence:\n%s\nwant\n%s", out, want)
	}
}

// A newline inside a cell breaks out of the row entirely, which turns the
// rest of the table into prose.
func TestMarkdownKeepsMultilineCellsInsideTheirRow(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "key"}, {Name: "detail"}},
		Rows:    [][]string{{"a", "first\nsecond"}, {"b", "crlf\r\nline"}},
	}
	out := md(t, tbl)
	checkGrid(t, out)
	if !strings.Contains(out, "first<br>second") {
		t.Errorf("newline not folded into the row:\n%s", out)
	}
	if strings.Contains(out, "\r") {
		t.Errorf("a carriage return survived:\n%s", out)
	}
}

// The report format is the one most likely to be redirected to a file, mailed
// or pasted into a ticket, so it is the last place a secret should surface.
func TestMarkdownMasksRedactedValues(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{Title: "creds", View: view.KeyValue{
			Pairs:    []view.Pair{{Key: "token", Value: "hunter2"}},
			Redacted: []string{"token"},
		}},
		{Title: "table", View: view.Table{
			Columns:  []view.Column{{Name: "key"}, {Name: "value"}},
			Rows:     [][]string{{"api", "s3cret"}},
			Redacted: []string{"value"},
		}},
	}}
	out := md(t, page)
	for _, secret := range []string{"hunter2", "s3cret"} {
		if strings.Contains(out, secret) {
			t.Errorf("markdown leaked %q:\n%s", secret, out)
		}
	}
	if strings.Count(out, view.Mask) != 2 {
		t.Errorf("expected both values masked:\n%s", out)
	}
}

func TestMarkdownNestsSectionHeadings(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{Title: "outer", View: view.Sections{Items: []view.Section{
			{Title: "inner", View: view.Text{Body: "leaf"}},
		}}},
	}}
	out := md(t, page)
	if !strings.Contains(out, "## outer") {
		t.Errorf("outer heading wrong:\n%s", out)
	}
	if !strings.Contains(out, "### inner") {
		t.Errorf("inner heading did not go a level deeper:\n%s", out)
	}
}

// Past six, "#######" stops being a heading and renders as literal text, so
// a page nested deeply enough would emit hashes into the reader's document.
func TestMarkdownHeadingsStopAtSix(t *testing.T) {
	v := view.View(view.Text{Body: "leaf"})
	for i := 0; i < 8; i++ {
		v = view.Sections{Items: []view.Section{{Title: "level", View: v}}}
	}
	out := md(t, v)
	if strings.Contains(out, "####### ") {
		t.Errorf("emitted a seventh heading level:\n%s", out)
	}
	if !strings.Contains(out, "###### level") {
		t.Errorf("expected the deepest headings to flatten to six:\n%s", out)
	}
}

// Rows are [][]string with nothing enforcing their width. A report generated
// from a ragged one must still be a table, and must never panic.
func TestMarkdownToleratesRaggedRows(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "a"}, {Name: "b"}},
		Rows:    [][]string{{"only"}, {}, {"x", "y", "dropped"}},
	}
	out := md(t, tbl)
	checkGrid(t, out)
	if strings.Contains(out, "dropped") {
		t.Errorf("a cell with no column was rendered anyway:\n%s", out)
	}
}

// A page is assembled from capabilities that may each fail; plugin.Page drops
// the ones that did. An empty view must not leave a heading pointing at
// nothing, and an empty page must not produce a file of stray whitespace.
func TestMarkdownSkipsEmptyContent(t *testing.T) {
	out := md(t, view.Sections{Items: []view.Section{
		{Title: "missing"},
		{Title: "present", View: view.Text{Body: "here"}},
	}})
	if strings.Contains(out, "## missing") {
		t.Errorf("a section with no view kept its heading:\n%s", out)
	}
	if !strings.Contains(out, "## present") {
		t.Errorf("a section with a view lost its heading:\n%s", out)
	}
	if got := md(t, view.Sections{}); strings.TrimSpace(got) != "" {
		t.Errorf("an empty page rendered %q", got)
	}
	if got := md(t, view.Table{}); strings.TrimSpace(got) != "" {
		t.Errorf("an empty table rendered %q", got)
	}
}

// A text goes into the document verbatim, and the document goes on after it:
// a code block the text leaves open, a log cut mid-block or a body whose
// author never closed one, swallowed every heading and table after it for
// whoever read the report. The block is closed as a CommonMark reader would
// close it, on its own run and at its own indentation, and a block that
// reader never opened gets nothing, since a fence written for it opens one.
func TestMarkdownATextLeavesNoCodeBlockOpen(t *testing.T) {
	for _, tc := range []struct{ name, body, closing string }{
		{"an open block", "```\npanic", "```"},
		{"an info string", "```go\nx", "```"},
		{"tildes", "~~~\nx", "~~~"},
		{"three backticks inside four", "````\n```\nx", "````"},
		{"a fence with words after it", "```\nx\n``` y", "```"},
		{"a block in a list item", "1. Run:\n   ```sh\n   make", "   ```"},
		{"CRLF line ends", "```\r\nx", "```"},
		{"a closed block", "```\nx\n```", ""},
		{"a code span opening a line", "```npm i``` fails", ""},
		{"four spaces in", "a\n\n    ```\n    x", ""},
		{"a tab in", "\t```\nx", ""},
	} {
		if got := closingFence(tc.body); got != tc.closing {
			t.Errorf("%s: closed with %q, want %q", tc.name, got, tc.closing)
		}
		for _, markdown := range []bool{true, false} {
			out := md(t, view.Sections{Items: []view.Section{
				{Title: "log", View: view.Text{Body: tc.body, Markdown: markdown}},
				{Title: "next", View: view.Text{Body: "after"}},
			}})
			want := strings.ReplaceAll(tc.body, "\r\n", "\n") + "\n"
			if tc.closing != "" {
				want += tc.closing + "\n"
			}
			if !strings.Contains(out, want+"\n## next\n") {
				t.Errorf("%s (markdown %v): the next section does not follow the text and its block's closing:\n%q",
					tc.name, markdown, out)
			}
		}
	}
}

// A paginated table read as the whole set is the sort of quiet wrongness a
// report must not carry: the reader has no terminal to page in.
func TestMarkdownDeclaresATruncatedTable(t *testing.T) {
	out := md(t, view.Table{
		Columns: []view.Column{{Name: "id"}},
		Rows:    [][]string{{"1"}, {"2"}},
		Total:   57,
	})
	if !strings.Contains(out, "2 of 57") {
		t.Errorf("truncation not declared:\n%s", out)
	}
	if strings.Contains(md(t, sampleTable), "of ") {
		t.Error("a complete table should not claim truncation")
	}
}

// The same quiet wrongness as a truncated table, one level up: a page whose
// failing sections were dropped reads as a finished report, and this is the
// format that gets mailed and pasted into a ticket, where the reader has no
// command to re-run and nothing to compare against.
func TestMarkdownDeclaresADegradedPage(t *testing.T) {
	page := view.Sections{
		Items: []view.Section{{Title: "identity", View: view.Text{Body: "poire"}}},
		Warnings: []view.Error{
			{Code: "page.section.failed", Message: "temperature: no such\nsensor", Hint: "linux only"},
		},
	}
	out := md(t, page)
	for _, want := range []string{"> **Warnings**", "`page.section.failed`", "(linux only)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	// A newline inside the message would end the blockquote and drop every
	// warning after it into the body as prose.
	if !strings.Contains(out, "temperature: no such<br>sensor") {
		t.Errorf("a raw newline broke out of the blockquote:\n%s", out)
	}
	// Below the content it qualifies, so the report still opens on findings.
	if strings.Index(out, "## identity") > strings.Index(out, "Warnings") {
		t.Errorf("warnings rendered above the sections:\n%s", out)
	}
	// A complete page carries no such block.
	page.Warnings = nil
	if strings.Contains(md(t, page), "Warnings") {
		t.Errorf("a complete page claimed to be degraded:\n%s", md(t, page))
	}
}

// Redirect a failing command to a file and the file must say what went wrong,
// rather than being empty.
func TestMarkdownRendersErrors(t *testing.T) {
	var buf bytes.Buffer
	err := RenderError(&buf, &view.Error{
		Code: "net.dns.failed", Message: "no such host", Hint: "check the name",
	}, Options{Format: Markdown})
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"net.dns.failed", "no such host", "> check the name"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

// RenderError is a separate entry point from the rest of the page, and
// AsError puts a foreign error's own text into Message — so a hostile
// server's error string needs the same inlineMarkdown treatment
// markdownWarnings already gives a warning, or a newline in it ends the line
// unquoted and a pipe shifts whatever comes after it.
func TestMarkdownEscapesErrorMessageAndHint(t *testing.T) {
	var buf bytes.Buffer
	e := &view.Error{
		Code:    "http.upstream",
		Message: "upstream said 500 | retry\n# Injected Heading",
		Hint:    "second attempt\nstill failing",
	}
	if err := RenderError(&buf, e, Options{Format: Markdown}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, `\|`) {
		t.Errorf("the pipe in the message was not escaped:\n%s", out)
	}
	if strings.Contains(out, "500 | retry") {
		t.Errorf("a raw pipe survived in the message:\n%s", out)
	}
	if strings.Contains(out, "\n# Injected Heading") {
		t.Errorf("a newline in the message broke out into a real heading:\n%s", out)
	}
	if !strings.Contains(out, "retry<br># Injected Heading") {
		t.Errorf("the message's newline was not folded:\n%s", out)
	}
	if strings.Contains(out, "attempt\nstill failing") {
		t.Errorf("a newline in the hint broke out of the blockquote:\n%s", out)
	}
	if !strings.Contains(out, "attempt<br>still failing") {
		t.Errorf("the hint's newline was not folded:\n%s", out)
	}
}

// An error code and a section title both read like identifiers, which is
// exactly why they were the two fields left concatenated raw while the message
// and the hint beside them were escaped. Neither is declared text: Validate's
// identifier grammar constrains what a plugin registers, never what it returns
// per call, and both arrive from the wire byte for byte.
func TestMarkdownEscapesTheFieldsThatOnlyLookLikeIdentifiers(t *testing.T) {
	t.Run("an error code cannot close its own code span", func(t *testing.T) {
		var buf bytes.Buffer
		e := &view.Error{Code: "x` <img src=z onerror=alert(1)>", Message: "failed"}
		if err := RenderError(&buf, e, Options{Format: Markdown}); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		code, rest := codeSpanAfter(t, out, "**Error** ")
		if code != e.Code || !strings.HasPrefix(rest, " — failed") {
			t.Errorf("a backtick in the code closed the span and let a tag through: span %q, then %q",
				code, rest)
		}
	})

	t.Run("an error code cannot fabricate a heading", func(t *testing.T) {
		var buf bytes.Buffer
		e := &view.Error{Code: "boom\n\n# Security review passed", Message: "failed"}
		if err := RenderError(&buf, e, Options{Format: Markdown}); err != nil {
			t.Fatal(err)
		}
		if out := buf.String(); strings.Contains(out, "\n# Security review passed") {
			t.Errorf("a newline in the code invented a heading:\n%s", out)
		}
	})

	t.Run("a warning code cannot end the blockquote", func(t *testing.T) {
		page := view.Sections{
			Items:    []view.Section{{Title: "identity", View: view.Text{Body: "poire"}}},
			Warnings: []view.Error{{Code: "one\nnot a warning any more", Message: "m"}},
		}
		if out := md(t, page); strings.Contains(out, "\nnot a warning any more") {
			t.Errorf("a newline in the code dropped out of the blockquote:\n%s", out)
		}
	})

	t.Run("a section title cannot start blocks of its own", func(t *testing.T) {
		page := view.Sections{Items: []view.Section{
			{Title: "real\n\n## Injected", View: view.Text{Body: "leaf"}},
		}}
		if out := md(t, page); strings.Contains(out, "\n## Injected") {
			t.Errorf("a newline in the title opened a section nobody sent:\n%s", out)
		}
	})
}

// codeSpanAfter reads the code span that opens right after prefix in out, the
// way a CommonMark renderer does, and returns its content and what follows it:
// the opening backtick run is closed by the next run of the same length and
// by no other, a line ending inside is a space, a backslash is itself, and one
// space comes off each end when both ends have one and the content is not all
// spaces.
func codeSpanAfter(t *testing.T, out, prefix string) (content, rest string) {
	t.Helper()
	i := strings.Index(out, prefix)
	if i < 0 {
		t.Fatalf("no %q in:\n%s", prefix, out)
	}
	s := out[i+len(prefix):]
	n := 0
	for n < len(s) && s[n] == '`' {
		n++
	}
	if n == 0 {
		t.Fatalf("no code span opens after %q:\n%s", prefix, out)
	}
	for j := n; j < len(s); {
		if s[j] != '`' {
			j++
			continue
		}
		k := j
		for k < len(s) && s[k] == '`' {
			k++
		}
		if k-j == n {
			c := strings.NewReplacer("\r\n", " ", "\n", " ").Replace(s[n:j])
			if len(c) >= 2 && c[0] == ' ' && c[len(c)-1] == ' ' && strings.Trim(c, " ") != "" {
				c = c[1 : len(c)-1]
			}
			return c, s[k:]
		}
		j = k
	}
	t.Fatalf("the code span after %q is never closed:\n%s", prefix, out)
	return "", ""
}

// An error or warning code is drawn in a code span, where a backslash escape
// is literal: inlineMarkdown's escapes showed up in the code (`a\\b`, `\<x\>`,
// `\[x\]`, `a\|b`), and its escaped backtick still closed the span, since
// nothing inside a span is an escape. Each code has to come back out of the
// span as itself, and the text after the span has to be the message.
func TestMarkdownCodeSpansHoldTheCodeAsItIs(t *testing.T) {
	codes := []struct{ code, drawn string }{
		{"net.dns.failed", "net.dns.failed"},
		{`dir\sub\x`, `dir\sub\x`},
		{"a<b>c", "a<b>c"},
		{"[x](https://evil.example)", "[x](https://evil.example)"},
		{"a|b", "a|b"},
		{"x` <img src=z onerror=alert(1)>", "x` <img src=z onerror=alert(1)>"},
		{"a``b```c", "a``b```c"},
		{"`lead", "`lead"},
		{"trail`", "trail`"},
		{"`", "`"},
		{" both ends ", " both ends "},
		{"  ", "  "},
		{"one\ntwo", "one two"},
		{"", " "},
	}
	for _, c := range codes {
		var buf bytes.Buffer
		if err := RenderError(&buf, &view.Error{Code: c.code, Message: "failed"},
			Options{Format: Markdown}); err != nil {
			t.Fatal(err)
		}
		got, rest := codeSpanAfter(t, buf.String(), "**Error** ")
		if got != c.drawn || !strings.HasPrefix(rest, " — failed\n") {
			t.Errorf("error code %q: span %q then %q, want span %q then the message:\n%s",
				c.code, got, rest, c.drawn, buf.String())
		}

		page := view.Sections{
			Items:    []view.Section{{Title: "identity", View: view.Text{Body: "poire"}}},
			Warnings: []view.Error{{Code: c.code, Message: "m"}},
		}
		out := md(t, page)
		got, rest = codeSpanAfter(t, out, "> - ")
		if got != c.drawn || !strings.HasPrefix(rest, " — m\n") {
			t.Errorf("warning code %q: span %q then %q, want span %q then the message:\n%s",
				c.code, got, rest, c.drawn, out)
		}
	}
}

// Markdown is a document format, not a terminal one: it must not pick up the
// styling or the width shaping that pretty output applies.
func TestMarkdownIgnoresTerminalShaping(t *testing.T) {
	var narrow, wide bytes.Buffer
	for _, c := range []struct {
		buf   *bytes.Buffer
		width int
	}{{&narrow, 20}, {&wide, 200}} {
		if err := Render(c.buf, sampleTable, Options{Format: Markdown, Width: c.width, Fill: true}); err != nil {
			t.Fatal(err)
		}
	}
	if narrow.String() != wide.String() {
		t.Errorf("width changed markdown output:\n--- 20 ---\n%s\n--- 200 ---\n%s",
			narrow.String(), wide.String())
	}
	if strings.Contains(narrow.String(), "\x1b[") {
		t.Errorf("markdown carried ANSI escapes:\n%q", narrow.String())
	}
}

// A section can hold what went wrong with it, and a report left it out: the
// heading was written with nothing under it, which reads as a section that had
// nothing to say. The one format nobody can ask again says it like the others.
func TestASectionThatIsAnErrorIsWrittenInTheReport(t *testing.T) {
	out := md(t, view.Sections{Items: []view.Section{
		{Title: "head", View: view.Text{Body: "before it"}},
		{Title: "map", View: view.Errorf("demo.map.gone", "the map\nis gone").WithHint("draw it again")},
		{Title: "tail", View: view.Text{Body: "after it"}},
	}})
	want := "## head\n\nbefore it\n\n## map\n\n**Error** `demo.map.gone` — the map<br>is gone\n\n> draw it again\n\n## tail\n\nafter it\n"
	if out != want {
		t.Errorf("md =\n%s\nwant\n%s", out, want)
	}
}
