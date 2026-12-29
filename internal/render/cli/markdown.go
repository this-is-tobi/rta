package cli

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Markdown output exists because a finding is only worth as much as the
// hand-off it enables: an audit that a person has to re-type into a ticket
// gets re-typed wrong, or not at all.
//
// It is a *format*, not an audit feature, which is the whole point. Every one
// of the catalogue's capabilities gets it for free — `sys overview` into an
// incident write-up, `kv status` into a runbook, `note list` into a stand-up
// note — and no capability has to grow a --markdown flag of its own or learn
// what a table looks like in a second syntax.
//
// Unlike csv, which draws a table as itself and flattens every other shape
// into rows, markdown renders each shape of the union as what it is. Every
// shape a capability can return has an obvious markdown equivalent, which is
// a decent sign the view contract is carrying its weight.

// renderMarkdown writes v as a self-contained markdown document, its times the
// moments they name and not how far they are (view.Dated): a report is kept.
func renderMarkdown(w io.Writer, v view.View) error {
	var b strings.Builder
	markdownView(&b, view.Dated(view.Redact(v)), 2)
	_, err := io.WriteString(w, strings.TrimLeft(b.String(), "\n"))
	return err
}

// markdownView appends v, with any nested section titles starting at the
// given heading level.
func markdownView(b *strings.Builder, v view.View, level int) {
	switch t := v.(type) {
	case view.Text:
		markdownText(b, t)
	case view.KeyValue:
		markdownPairs(b, t)
	case view.Table:
		markdownTable(b, t)
		return // after its footer
	case view.Tree:
		// Its cuts, said under it: the marker a branch ends in is a line for
		// the screen, and a report says what was left out under the tree, as
		// a table's does, and not as an entry pasted into a ticket.
		t = t.WithoutCuts()
		markdownTree(b, t)
		v = t
	case view.Chart:
		markdownChart(b, t)
	case view.Sections:
		markdownSections(b, t, level)
		return // after the sections, which carry their own
	case view.Image:
		markdownImage(b, t)
		return // with what is wrong with its bytes
	case *view.Error:
		b.WriteString("\n" + markdownFailure(t))
	}
	markdownWarnings(b, view.WarningsOf(v))
}

// A text in a language goes out in a code block under that language's word, as whoever
// pastes it would write it: as it stands, a patch is a list with its lines run together,
// and a comment in a file is a heading.
//
// Every other goes out verbatim. A Markdown body already is markdown, and
// a plain one is prose we wrote — fencing it to preserve its line breaks would
// turn every "no notes yet" into a code sample, which reads far worse than a
// reflowed sentence does.
//
// Verbatim but for one line: the closing of a code block the body leaves open,
// which closingFence says.
func markdownText(b *strings.Builder, t view.Text) {
	body := strings.TrimRight(t.Body, "\n")
	if body == "" {
		markdownEmpty(b, t.Empty)
		return
	}
	if t.Syntax != "" && !t.Markdown {
		fence := fenceAround(body)
		b.WriteString("\n" + fence + t.Syntax + "\n" + body + "\n" + fence + "\n")
		return
	}
	b.WriteString("\n" + body + "\n")
	if fence := closingFence(body); fence != "" {
		b.WriteString(fence + "\n")
	}
}

// fenceAround is the fence a code block holding text opens and closes with: longer than
// every run of backticks in it, so none of them ends the block.
func fenceAround(text string) string { return strings.Repeat("`", max(3, backticks(text)+1)) }

// backticks is the longest run of backticks in s.
func backticks(s string) int {
	longest, run := 0, 0
	for i := range len(s) {
		if s[i] != '`' {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	return longest
}

// closingFence is the line that closes the fenced code block text leaves open,
// or "" when it leaves none.
//
// The document goes on after a text — the next section's heading, its table,
// the warnings — and a block left open swallowed all of it for every reader of
// the report: a pasted log cut mid-block, a description whose author never
// closed one. Blocks are read as CommonMark reads a document's own, a fence
// indented three spaces at most, since four or a tab make indented code. The
// line is indented as the one that opened the block: a block opened in a list
// item closes among the item's lines, where a fence at the margin would end the
// item, which closes its block anyway, and open a block of its own.
func closingFence(text string) string {
	indent, run := "", ""
	for _, line := range strings.Split(text, "\n") {
		rest := strings.TrimLeft(line, " ")
		lead := line[:len(line)-len(rest)]
		if len(lead) > 3 {
			continue
		}
		switch {
		case run == "":
			if r := fenceOpens(rest); r != "" {
				indent, run = lead, r
			}
		case fenceCloses(rest, run):
			indent, run = "", ""
		}
	}
	if run == "" {
		return ""
	}
	return indent + run
}

func markdownPairs(b *strings.Builder, kv view.KeyValue) {
	if len(kv.Pairs) == 0 {
		return
	}
	kv = kv.WithoutLayout()
	rows := make([][]string, 0, len(kv.Pairs))
	for _, p := range kv.Pairs {
		rows = append(rows, []string{p.Key, orNothingHere(p.Value)})
	}
	writeMarkdownGrid(b, []string{"Field", "Value"}, rows)
}

func markdownTable(b *strings.Builder, t view.Table) {
	if len(t.Columns) == 0 {
		return
	}
	// The sentence an empty table carries, in place of a heading row over
	// nothing, as a screen draws it: a report is read by a person, and in a
	// ticket an empty grid reads as a query that failed. See view.Table.Empty.
	if len(t.Rows) == 0 && t.Empty != "" {
		markdownEmpty(b, t.Empty)
	} else {
		head := make([]string, len(t.Columns))
		for i, c := range t.Columns {
			head[i] = c.Name
		}
		rows := evenRows(t)
		for _, row := range rows {
			for i := range row {
				row[i] = orNothingHere(row[i])
			}
		}
		writeMarkdownGrid(b, head, rows)
	}

	// A paginated table that did not say so would be read as the whole set,
	// which is the kind of quiet wrongness a report must not carry.
	switch {
	case t.Total > len(t.Rows):
		fmt.Fprintf(b, "\n_Showing %d of %s._\n", len(t.Rows), format.CountOf(t.Total, "row"))
	case continues(t) != "":
		// Where the list left off is for whoever asks for the rest of it, which is
		// nobody who reads a report.
		fmt.Fprintf(b, "\n_Showing %s; there are more, not counted._\n", format.CountOf(len(t.Rows), "row"))
	}
	// And the rows it could not read at all, which is the same wrongness
	// with less to notice: a short page at least shows a heading missing.
	markdownWarnings(b, t.Warnings)
}

// markdownEmpty writes an empty result's sentence as a block of its own, its
// lines kept and each one escaped.
//
// Escaped rather than written out verbatim like a Text body. The sentences
// put placeholders in angle brackets — `--tag <name>` — which a markdown
// renderer reads as an HTML tag and draws as nothing, and a sentence comes
// from wherever its view did, a plugin included, the way a cell does.
//
// Not escaped as a cell, though, which is what it was: a cell folds every
// newline into <br>, and several sentences are a list of commands aligned
// under each other (kv recipients, grant list) that came out as one long
// line of source. And a cell sits inside a row, where a line cannot start a
// block, while this starts one: a sentence opening with `#` was written into
// the report as a heading. So each line is escaped inline, then at its start
// (markdownLineStart), and ends in a hard break — a backslash, which no
// editor strips the way it strips two trailing spaces. A blank line still
// parts two paragraphs. Leading space is dropped: a renderer collapses it
// anyway, and four of it after a blank line is a code block.
func markdownEmpty(b *strings.Builder, say string) {
	var paras [][]string
	para := []string{}
	for _, line := range strings.Split(strings.ReplaceAll(say, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			if len(para) > 0 {
				paras, para = append(paras, para), []string{}
			}
			continue
		}
		para = append(para, markdownLineStart(inlineMarkdown(line)))
	}
	if len(para) > 0 {
		paras = append(paras, para)
	}
	for _, p := range paras {
		b.WriteString("\n" + strings.Join(p, "\\\n") + "\n")
	}
}

// markdownLineStart escapes what a line of an already inline-escaped block
// would start: a heading (#), a quote (>), a list item (-, +, *, or a number
// and a . or a )), a thematic break or a setext underline (-, *, _, =), or a
// fence (~; a backtick one is escaped inline already). One backslash before
// the first character is enough for all of them: each needs its marker to
// open the line, and an escaped one no longer does.
func markdownLineStart(line string) string {
	if line == "" {
		return line
	}
	if strings.ContainsRune("#>-+*_=~", rune(line[0])) {
		return "\\" + line
	}
	digits := 0
	for digits < len(line) && digits < 9 && line[digits] >= '0' && line[digits] <= '9' {
		digits++
	}
	if digits > 0 && digits < len(line) && (line[digits] == '.' || line[digits] == ')') {
		return line[:digits] + "\\" + line[digits:]
	}
	return line
}

func markdownTree(b *strings.Builder, t view.Tree) {
	if len(t.Roots) == 0 {
		markdownEmpty(b, t.Empty)
		return
	}
	b.WriteString("\n")
	var walk func(nodes []view.Node, depth int)
	walk = func(nodes []view.Node, depth int) {
		for _, n := range nodes {
			line := strings.Repeat("  ", depth) + "- " + inlineMarkdown(n.Label)
			if n.Detail != "" {
				line += " — " + inlineMarkdown(n.Detail)
			}
			b.WriteString(line + "\n")
			walk(n.Children, depth+1)
		}
	}
	walk(t.Roots, 0)
}

// Markdown has no chart, and pretending otherwise with block characters would
// produce something that renders as garbage everywhere it is pasted. The
// numbers behind the picture are what a reader can act on anyway.
func markdownChart(b *strings.Builder, c view.Chart) {
	if len(c.Series) == 0 {
		return
	}
	unit := func(f float64) string { return withUnit(strconv.FormatFloat(f, 'f', -1, 64), c.Unit) }
	if c.Kind == view.ChartBar {
		rows := make([][]string, 0, len(c.Series))
		for _, s := range c.Series {
			cell := ""
			if v, ok := barValue(s); ok {
				cell = unit(v)
			}
			rows = append(rows, []string{s.Name, cell})
		}
		writeMarkdownGrid(b, []string{"Series", "Value"}, rows)
		return
	}
	if c.Kind == view.ChartHeat {
		markdownHeat(b, c, unit)
		return
	}
	// A line series is a sequence, and a report wants its shape, not its
	// every sample: the range it covered and where it ended up. A chart that
	// names its points says where that was too, the labels of the first and
	// the last, which are the two a report is read for ("Dec 15 to Dec 21")
	// and which a table can hold where every label could not.
	named := slices.ContainsFunc(c.Labels, func(l string) bool { return axisLabel(l) != "" })
	header := []string{"Series", "Min", "Max", "Last", "Points"}
	if named {
		header = append(header, "From", "To")
	}
	rows := make([][]string, 0, len(c.Series))
	for _, s := range c.Series {
		row := []string{s.Name, "", "", "", strconv.Itoa(len(s.Points))}
		if low, high, ok := extent(s.Points); ok {
			row[1], row[2], row[3] = unit(low), unit(high), unit(last(s.Points))
		}
		switch {
		case named && len(s.Points) > 0:
			row = append(row, pointLabel(c.Labels, 0), pointLabel(c.Labels, len(s.Points)-1))
		case named:
			row = append(row, "", "")
		}
		rows = append(rows, row)
	}
	writeMarkdownGrid(b, header, rows)
}

// markdownHeat is a heat chart as the grid it is: a row for each series, headed
// by nothing, and a column for each position, headed by its label or, where it
// has none, by its number, which is where a reader looks a cell up. Every
// figure is in it and none is summarised, since a shade is what a report cannot
// draw and the figures are what it can; a cell the row does not have, or that
// is not a number, is empty.
func markdownHeat(b *strings.Builder, c view.Chart, unit func(float64) string) {
	columns := 0
	for _, s := range c.Series {
		columns = max(columns, len(s.Points))
	}
	header := make([]string, 1+columns)
	for i := range columns {
		header[1+i] = cmp.Or(pointLabel(c.Labels, i), strconv.Itoa(i+1))
	}
	rows := make([][]string, 0, len(c.Series))
	for _, s := range c.Series {
		row := make([]string, 1+columns)
		row[0] = axisLabel(s.Name)
		for i := range columns {
			if v, ok := heatCell(s, i); ok {
				row[1+i] = unit(v)
			}
		}
		rows = append(rows, row)
	}
	writeMarkdownGrid(b, header, rows)
}

func markdownSections(b *strings.Builder, s view.Sections, level int) {
	if len(s.Items) == 0 {
		markdownEmpty(b, s.Empty)
	}
	for _, item := range s.Items {
		if item.View == nil {
			continue
		}
		// Title, not Key: the id is what a script addresses the section by,
		// and a report that printed "cpu_temp" where the page says
		// "Temperature" would be a worse document for the sake of a handle
		// no reader has any use for.
		// Escaped for the same reason Code just below is made safe: a
		// section title arrives from the wire verbatim, and a newline in one
		// ends the heading and starts writing blocks of its own.
		if item.Title != "" {
			b.WriteString("\n" + strings.Repeat("#", clampLevel(level)) + " " + inlineMarkdown(item.Title) + "\n")
		}
		markdownView(b, item.View, level+1)
	}
	markdownWarnings(b, s.Warnings)
}

// A section that failed is dropped from the page, so a report missing half
// its content still reads as a finished one — and this is the format that
// gets mailed and pasted into a ticket, where nobody can re-run the command
// to find out. A blockquote is the subordinate form markdown already has,
// the same one markdownError uses for a hint: impossible to miss beside the
// headings, impossible to mistake for content.
func markdownWarnings(b *strings.Builder, warnings []view.Error) {
	if len(warnings) == 0 {
		return
	}
	b.WriteString("\n> **Warnings**\n>\n")
	for _, e := range warnings {
		// inlineMarkdown, because a newline in the message would end the
		// blockquote and leave the rest of the warnings as body prose.
		//
		// Code is made safe too, and the reason it looks like it should not
		// need it is the trap: an error code reads as an identifier, but it
		// is per-call output a plugin writes, not declared text. Validate's
		// identifier grammar constrains what a plugin registers — capability
		// ids, field names, config keys — and never sees this,
		// wire.ErrorFromProto copies it off the wire byte for byte, and
		// sdktest's code conventions are a conformance test an author opts
		// into rather than a gate anything passes through. pkg/view/strings.go
		// made exactly this call once already when it stopped exempting Code
		// from cleaning; this is the same ruling at the renderer, where a
		// backtick closes the span early. It goes through codeSpan rather than
		// inlineMarkdown, though: see there for why an escape is the wrong tool
		// inside a span.
		line := "> - " + codeSpan(e.Code) + " — " + inlineMarkdown(e.Message)
		if e.Hint != "" {
			line += " (" + inlineMarkdown(e.Hint) + ")"
		}
		b.WriteString(line + "\n")
	}
}

// Markdown stops at six levels; past that a heading silently stops being one.
// Deeply nested pages flatten into the last real level rather than emitting
// text that looks like a heading and is not.
func clampLevel(level int) int {
	if level < 1 {
		return 1
	}
	if level > 6 {
		return 6
	}
	return level
}

// writeMarkdownGrid emits a GitHub-flavoured table. Cells are padded to an
// even width: the rendered result is identical either way, but the source is
// what a person reads in the pull request that carries the report.
func writeMarkdownGrid(b *strings.Builder, header []string, rows [][]string) {
	head := make([]string, len(header))
	widths := make([]int, len(header))
	for i, h := range header {
		head[i] = inlineMarkdown(h)
		widths[i] = measure.Width(head[i])
	}
	cells := make([][]string, 0, len(rows))
	for _, row := range rows {
		out := make([]string, len(header))
		for i := range out {
			// Rows are not guaranteed to match the column list, the same
			// tolerance view.Redact applies. A missing cell is empty; an
			// extra one has no column to sit under and is dropped.
			if i < len(row) {
				out[i] = inlineMarkdown(row[i])
			}
			if n := measure.Width(out[i]); n > widths[i] {
				widths[i] = n
			}
		}
		cells = append(cells, out)
	}

	line := func(vals []string) {
		b.WriteString("|")
		for i, v := range vals {
			b.WriteString(" " + v + strings.Repeat(" ", widths[i]-measure.Width(v)) + " |")
		}
		b.WriteString("\n")
	}

	b.WriteString("\n")
	line(head)
	b.WriteString("|")
	for _, w := range widths {
		b.WriteString(strings.Repeat("-", w+2) + "|")
	}
	b.WriteString("\n")
	for _, row := range cells {
		line(row)
	}
}

// inlineMarkdown makes a cell safe to sit inline in a document assembled
// around data from somewhere else — an HTTP body, a plugin's own error text,
// a database row. A pipe would end a table cell early and shift every value
// after it into the wrong column, silently, and only for the rows that
// happen to contain one; [ ] and a backtick can open a live link or a code
// span the source never intended; and < can be read as raw HTML by whatever
// renders the document next (a wiki, a static-site generator, a ticket
// tracker without its own sanitizer). Each gets the same treatment GFM uses
// for its own inline escaping: a leading backslash, so the character prints
// instead of taking on its syntactic meaning.
//
// The backslash itself first, and before the others: a backslash already in
// the text escapes whatever follows it, the escape this adds included, so
// `\<img …>` came out as `\\<img …>` — a literal backslash and a raw tag.
func inlineMarkdown(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "[", "\\[")
	s = strings.ReplaceAll(s, "]", "\\]")
	s = strings.ReplaceAll(s, "`", "\\`")
	s = strings.ReplaceAll(s, "<", "\\<")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\n", "<br>")
	return s
}

// codeSpan writes s as a code span a CommonMark renderer reads back as s.
//
// Not inlineMarkdown between two backticks, which is what it was: a backslash
// escape is literal inside a code span — the span is the one place markdown
// escapes nothing — so a code holding \, <, [ or | was drawn with the
// backslash inlineMarkdown put before it, and a backtick in it closed the span
// anyway, since the renderer never read "\`" as an escape either. A span can
// only be closed by a backtick run as long as the one that opened it, so the
// fence is one longer than the longest run in s and nothing inside can end it.
// The rest is the spec's own rules run backwards. A space goes on each side
// when s starts or ends with a backtick, or it would join the fence; and when
// s starts and ends with a space, since a renderer strips one space from each
// end of such a span, the padding is what it strips. An empty s is written as
// one space, which a renderer leaves alone in a span of nothing but spaces:
// two backticks with nothing between them are literal text, not a span. A
// line ending in a span is drawn as a space, so writing it as one changes
// nothing a reader sees and keeps the span on its line — the blockquote a
// warning sits in ends at a line that does not open with ">".
func codeSpan(s string) string {
	s = lineEndings.Replace(s)
	fence := strings.Repeat("`", backticks(s)+1)
	switch {
	case s == "":
		s = " "
	case strings.HasPrefix(s, "`"), strings.HasSuffix(s, "`"),
		strings.HasPrefix(s, " ") && strings.HasSuffix(s, " ") && strings.Trim(s, " ") != "":
		s = " " + s + " "
	}
	return fence + s + fence
}

// lineEndings are written as the spaces a code span shows them as.
var lineEndings = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

// markdownError writes an error as markdown, so that a redirected report
// carries its failure instead of an empty file.
func markdownError(w io.Writer, e *view.Error) error {
	_, err := io.WriteString(w, markdownFailure(e))
	return err
}

// markdownFailure is an error as markdown, whether it is the whole report or
// stands in a section's place.
func markdownFailure(e *view.Error) string {
	var b strings.Builder
	// inlineMarkdown, same as markdownWarnings just above: AsError puts a
	// foreign error's own text into Message, so a hostile server's response
	// is as much a display channel here as it is in the body of a report —
	// and this one lands unquoted, not behind a blockquote, the moment a
	// newline in that text ends the line it started on.
	b.WriteString("**Error** " + codeSpan(e.Code) + " — " + inlineMarkdown(e.Message) + "\n")
	if e.Hint != "" {
		b.WriteString("\n> " + inlineMarkdown(e.Hint) + "\n")
	}
	return b.String()
}
