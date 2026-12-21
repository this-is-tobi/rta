// Package cli renders views for the terminal and for pipes. It owns all
// styling decisions — views themselves carry only data and semantic hints.
package cli

import (
	"encoding/csv"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/goccy/go-yaml"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Format selects an output encoding.
type Format string

const (
	Pretty Format = "pretty" // human output, styled when attached to a TTY
	JSON   Format = "json"
	YAML   Format = "yaml"
	CSV    Format = "csv"
	// Markdown renders every view type, for reports that leave the terminal:
	// a ticket, a pull request, a hand-off to whoever has to fix it.
	Markdown Format = "md"
)

// Formats is every value --output accepts, with what each is for.
//
// Beside ParseFormat rather than written out at the flag, so the list somebody
// is offered and the list that is accepted are the same list. Tab-separated
// descriptions, the convention Field.Suggest uses.
func Formats() []string {
	return []string{
		string(Pretty) + "\tstyled for a terminal",
		string(JSON) + "\tfor jq and scripts",
		string(YAML) + "\tfor a config file or a diff",
		string(CSV) + "\tfor a spreadsheet",
		string(Markdown) + "\tfor a ticket or a pull request",
	}
}

// ParseFormat validates a --output value.
func ParseFormat(s string) (Format, error) {
	switch Format(s) {
	case Pretty, JSON, YAML, CSV, Markdown:
		return Format(s), nil
	case "markdown":
		// The long spelling is the one people type first.
		return Markdown, nil
	case "":
		return Pretty, nil
	default:
		return "", fmt.Errorf("unknown output format %q (want pretty|json|yaml|csv|md)", s)
	}
}

// SortMark names the column a table is sorted by, and which way
// (Options.Sorted). Section is the key (view.Section.Key) of the section
// whose table it is on a page, and "" for a table that is the whole view. The
// zero mark marks nothing.
type SortMark struct {
	Section, Column string
	Desc            bool
}

// at is the mark for the table in the section keyed key, and the zero mark
// for any other.
func (s SortMark) at(key string) SortMark {
	if s.Column == "" || s.Section != key {
		return SortMark{}
	}
	return s
}

// RowMark names the row a person is steering (Options.Highlight): Row,
// 1-based, of the table in the section keyed Section on a page, or of the
// table that is the whole view for "". The zero mark marks nothing.
//
// A section and not only a row, because a page of several lists has its
// cursor in one of them: a bare row number reached every table a page drew,
// and lit the same row of each.
type RowMark struct {
	Section string
	Row     int
}

// at is the mark for the table in the section keyed key, and the zero mark
// for any other — SortMark.at's rule.
func (r RowMark) at(key string) RowMark {
	if r.Row <= 0 || r.Section != key {
		return RowMark{}
	}
	return r
}

// Options configures rendering.
type Options struct {
	Format  Format
	NoColor bool
	// Width, when > 0, constrains pretty output to that many cells: tables
	// shrink, charts adapt, nothing wraps raggedly. 0 means natural width
	// (the terminal wraps). TUI panes always set it.
	Width int
	// Fill turns Width from a ceiling into a target: a table narrower than
	// the space it was given grows to use it, and a line chart's points are
	// spread across all of it.
	//
	// It is a host's decision, not a table's. A command writing to a pipe or
	// a scrollback wants its natural width — a four-column table stretched
	// across a 200-column terminal is harder to read, not easier. A pane in
	// a bordered box is the opposite: the box is drawn at a fixed size
	// whatever the content does, so a table floating at half its width is
	// just wasted room, and it is exactly the room a task title needs.
	Fill bool
	// Height, when > 0, is how many lines the host shows an answer in at
	// once, and a line chart is drawn to fill them, the legend and the
	// warnings under it included. The chart had eight rows of scale whatever
	// it was drawn in, which was a third of a tall pane with every series
	// squeezed into it and the rest of the pane empty.
	//
	// 0, which is what a command writing to a terminal passes, keeps the eight:
	// its output is read in the scrollback, where a chart the height of the
	// window pushes the command that drew it off the top. A page of sections
	// passes 0 to the views in it, whose lines are the page's and not theirs.
	Height int
	// Highlight accents the row it marks. Interactive hosts use it for row
	// selection; the zero mark renders tables uniformly.
	Highlight RowMark
	// Sorted marks the column a table is sorted by on its heading, an arrow up
	// for an ascending order and down for a descending one, the way a web
	// table marks the column its rows follow. Said only on the line above the
	// table, it was the first part that line gave up below 100 columns, and
	// nothing on the screen said the rows were in any order but their own.
	Sorted SortMark
	// Screen says pretty output is read as it is drawn — a terminal, a TUI
	// pane — rather than written to a pipe or a file. It is what an empty
	// result's sentence (view.Table.Empty) waits for.
	//
	// NoColor cannot say it: --no-color on a terminal is still somebody
	// reading, and it is the pipe that must not get the sentence. Written
	// into a file it is data nobody asked for — a line a script greps as a
	// row, where the empty grid it replaces at least parses as nothing.
	//
	// False unless a host says otherwise, so a host that forgets draws the
	// headings on a screen rather than prose into somebody's file.
	Screen bool
	// ASCII draws the structure — borders, rules, bars, tree branches, the
	// separators between parts — with ASCII characters only. It is a host's
	// decision, made once where the options are built from what the terminal
	// can display (ASCIIOnly), and never a per-view one. The text a view carries
	// is not rewritten.
	ASCII bool
	// Trends are the readings a host kept of a page's figures: a dashboard
	// tile's, kept across the runs it makes. A key/value page draws the latest
	// of them beside the line that names the figure, on a screen and where they
	// fit (trendsOf). nil draws none, which is every host that keeps none: the
	// CLI runs once.
	//
	// A pointer, so that Options stays comparable: a result page keys the
	// drawing it keeps on them (tui's drawnRows), and a map in this struct is
	// a compile error there, or, behind an interface, a panic at run time.
	Trends *Trends
	// Notes is where the renderer reports things that must not pollute the
	// output stream itself. nil discards them, which is the right default
	// for a host that has nowhere sensible to put them (a TUI pane).
	//
	// It exists because csv had no way to say a result was truncated. The
	// count cannot go in the body: a trailing "# 3 of 744 rows" line is a
	// row, and every consumer that does not know the convention parses it as
	// data. So stdout stays pure csv and the count goes here, which the CLI
	// wires to stderr.
	Notes io.Writer
}

// writeJSON writes an envelope the way -o json always has — indented, one
// value and a newline — through view.MarshalIndent, so it carries no HTML
// escaping either.
func writeJSON(w io.Writer, env view.Envelope) error {
	data, err := view.MarshalIndent(env, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(data, '\n'))
	return err
}

// Render writes v to w in the requested format.
func Render(w io.Writer, v view.View, opts Options) error {
	// json is the one byte-exact channel; see sanitize.
	if opts.Format != JSON {
		v = sanitize(v)
	}
	// Records are the two formats a script reads a table in, and no other
	// consumer of the encoding is given them: csv flattens the same map for a
	// page, where a third copy of every row would be paths nobody asked for.
	switch opts.Format {
	case JSON:
		return writeJSON(w, view.Envelope{View: view.Redact(v), Records: true})
	case YAML:
		m, err := view.Envelope{View: view.Redact(v), Records: true}.ToMap()
		if err != nil {
			return err
		}
		// yamlSafe, because the encoder writes a tab into a plain scalar and
		// every parser folds it away — see yamlsafe.go.
		out, err := yaml.Marshal(yamlSafe(m))
		if err != nil {
			return err
		}
		_, err = w.Write(out)
		return err
	case CSV:
		return renderCSV(w, v, opts)
	case Markdown:
		return renderMarkdown(w, v)
	default:
		return renderPretty(profiled(w, opts), v, opts)
	}
}

// profiled wraps terminal writers so truecolor styles downgrade to the
// terminal's actual color profile. Buffers (the TUI render path) pass
// through untouched — bubbletea downsamples its own output.
func profiled(w io.Writer, opts Options) io.Writer {
	if opts.NoColor {
		return w
	}
	if f, ok := w.(*os.File); ok {
		return colorprofile.NewWriter(f, os.Environ())
	}
	return w
}

func renderCSV(w io.Writer, v view.View, opts Options) error {
	// Redact before the shape is read, not after: every path that turns a
	// View into bytes a caller can read runs it, and a format that opts out
	// is a format that leaks the moment a table starts carrying a secret.
	v = view.Redact(v)
	if v == nil {
		return nil // nothing to show, which is an empty file rather than a refusal
	}
	t, err := csvTable(v)
	if err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	header := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		header[i] = csvSafeCell(c.Name + csvUnit(t, i))
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	// A cell's value in place of its text where it has one (view.Table.Values):
	// csv is read by programs alone, and a spreadsheet sums 994662584320 where
	// it cannot sum "926.4 GiB". Not a status's: its value is the word it
	// grades by, and its text says more — `WARN soon · Oct 31` is a due date as
	// well as a grade, and "warn" in its place would drop the date. Nor a
	// name's (view.KindName). csv is cleaned of what a terminal acts on before
	// it is written, and a name holding an escape would reach the file without
	// it, which is another name; its drawing, quoted where it does not read as
	// itself, comes through whole. Drawn even where cleaning would leave the
	// name alone, so that a cell opening with a quotation mark is always a
	// drawing, and a program reads every one back the same way.
	rows := make([][]string, len(t.Rows))
	for i, row := range t.Rows {
		out := make([]string, len(row))
		for j, cell := range row {
			// The value json writes, a value taken from the text among them
			// (view.Table.Value): read from Values alone, a time written with
			// its offset stayed as written here and was UTC in json.
			if j < len(t.Columns) && t.Columns[j].Kind != view.KindStatus && t.Columns[j].Kind != view.KindName {
				if v := t.Value(i, j); v != "" {
					cell = v
				}
			}
			out[j] = csvSafeCell(cell)
		}
		rows[i] = out
	}
	if err := cw.WriteAll(rows); err != nil {
		return err
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return err
	}
	// Pretty output prints "3 of 744 rows" as a footer and json, yaml and
	// mcp all carry `total`; csv used to write the three rows and stop, so a
	// page of a paginated result came out byte-identical to a complete
	// three-row answer. The format whose only reason to exist is being fed to
	// another program was the one that could not tell that program it had
	// been handed a fraction of the data.
	if opts.Notes == nil {
		return nil
	}
	if t.Total > len(t.Rows) {
		csvNote(opts.Notes, fmt.Sprintf("%d of %s", len(t.Rows), format.CountOf(t.Total, "row")))
	}
	if more := continues(t); more != "" {
		csvNote(opts.Notes, more)
	}
	// And what the listing could not read, for the reason the count is there:
	// the other formats all carry Warnings, and a table missing what its
	// credential may not see is otherwise the whole of a smaller one.
	for _, e := range t.Warnings {
		csvNote(opts.Notes, warningNote(e, glyphsFor(opts.ASCII)))
	}
	return nil
}

// csvNote writes one note, every line of it marked "#".
//
// Every line, because a warning's message can run to several — a driver's
// error quoted whole, a list of what could not be read — and marking the
// first alone left whatever reads the stream for "#" lines taking the rest
// for a message with no code, or for data.
//
// A failed note must not fail the render: the rows are already out and
// correct, and a closed stderr is not a reason to report the query as broken.
func csvNote(w io.Writer, note string) {
	for _, line := range strings.Split(note, "\n") {
		_, _ = fmt.Fprintf(w, "# %s\n", line)
	}
}

// csvTable is the table a view is written as under -o csv.
//
// csv refused every view but a table, and refused it after the handler had
// run — so `note add x -o csv` added the note and exited 2, a script that
// retried on failure added it twice, and `RTA_OUTPUT=csv` (or `output: csv` in
// the config) made every write report a failure after it had succeeded. The
// shape of a result is only known once it exists, so the one answer that
// cannot follow a write that landed is a refusal.
//
// A key/value view is its pairs and a text view its body, the shapes a person
// would draw them in. Anything else — a tree, a chart, a page of sections — is
// every value it holds under the path `-o json` gives it, sorted: complete,
// and saying what each value is, which no column layout invented for one of
// those shapes would do for all of them.
//
// A line chart's labels are among them: labels.2 names series.0.points.2 and
// the same point of every other series, by the index their paths end in. A
// table with a row for each label and a column for each series would read
// better, and would leave out the chart's unit, its scale and its warnings,
// which are values of it too.
func csvTable(v view.View) (view.Table, error) {
	switch t := v.(type) {
	case view.Table:
		return t, nil
	case view.KeyValue:
		t = t.WithoutLayout()
		rows := make([][]string, len(t.Pairs))
		for i, p := range t.Pairs {
			rows[i] = []string{p.Key, p.Value}
		}
		return view.Table{Columns: []view.Column{{Name: "key"}, {Name: "value"}}, Rows: rows, Warnings: t.Warnings}, nil
	case view.Text:
		out := view.Table{Columns: []view.Column{{Name: "text"}}, Warnings: t.Warnings}
		// The test pretty output uses for "nothing here": see holdsNothing.
		if strings.TrimRight(t.Body, "\n") != "" {
			out.Rows = [][]string{{t.Body}}
		}
		return out, nil
	}
	t := view.Table{Columns: []view.Column{{Name: "path"}, {Name: "value"}}}
	if holdsNothing(v) {
		return t, nil
	}
	m, err := view.ToMap(v)
	if err != nil {
		return view.Table{}, err
	}
	flatten("", m, func(path, value string) { t.Rows = append(t.Rows, []string{path, value}) })
	return t, nil
}

// holdsNothing reports a result with nothing in it for csv to write, which
// is then its header row alone, the way an empty table always was.
//
// A text with no body wrote a row holding nothing, and a tree with no roots
// wrote its discriminator, `type,tree`: one row under the header either way,
// which a script that skips the header and acts on each row read as one
// result — about a store with nothing in it, or a patch with nothing to
// apply. A chart's kind and unit say how to draw series it does not have,
// and are no more a result than a table's column names are. None of them is
// empty while it carries warnings: what it could not produce, or what a
// person should know about the nothing it found, is then all it has to say.
func holdsNothing(v view.View) bool {
	if len(view.WarningsOf(v)) > 0 {
		return false
	}
	switch t := v.(type) {
	case view.Tree:
		return len(t.Roots) == 0
	case view.Chart:
		return len(t.Series) == 0
	case view.Sections:
		return len(t.Items) == 0
	}
	return false
}

// flatten calls emit with every scalar under v and its dotted path, map keys
// in sorted order so the same view always writes the same file.
func flatten(path string, v any, emit func(path, value string)) {
	join := func(key string) string {
		if path == "" {
			return key
		}
		return path + "." + key
	}
	switch t := v.(type) {
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(t)) {
			flatten(join(k), t[k], emit)
		}
	case []any:
		for i, e := range t {
			flatten(join(strconv.Itoa(i)), e, emit)
		}
	case nil:
		emit(path, "")
	case string:
		emit(path, t)
	case float64:
		emit(path, strconv.FormatFloat(t, 'f', -1, 64))
	default:
		emit(path, fmt.Sprint(t))
	}
}

// csvFormulaTriggers are the leading characters Excel, LibreOffice Calc and
// Google Sheets all read as "this cell is a formula, evaluate it" rather than
// display it as the text it is: CWE-1236. encoding/csv only quotes a field
// for a comma, a quote or a newline — never for a leading character — so a
// cell that opened with one of these went into the file exactly as it was
// handed to renderCSV. -o csv exists to be opened in a spreadsheet, which
// makes that cell a place to run a formula, and on legacy DDE-enabled Excel
// a place to run a command.
const csvFormulaTriggers = "=+-@\t\r"

// csvInertSigned is what may follow a leading + or - for the cell to be left
// as it is. Everything dangerous a formula does needs a character outside it:
// a function call (HYPERLINK, WEBSERVICE) needs a parenthesis, a DDE command
// needs a pipe, another workbook needs a quote or a bang, a string needs a
// quote, a union a comma. What is left is names, cell references and
// arithmetic, which at worst evaluate to a number or #NAME?. That keeps a
// negative number, a lone "-" placeholder and a force-update refspec such as
// +refs/heads/*:refs/remotes/origin/* as they are, which a prefix turned into
// text a script reading the column had to know to strip. = and @ are never
// exempt: they open a formula whatever follows.
const csvInertSigned = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._/*:+-"

// csvSafeCell prefixes a formula-triggering cell with an apostrophe, which
// every mainstream spreadsheet reads as "the rest of this cell is text" and
// writes nowhere in the file itself, so the cell still round-trips as the
// original value everywhere but the one place it would otherwise be run.
func csvSafeCell(s string) string {
	if s == "" || !strings.ContainsRune(csvFormulaTriggers, rune(s[0])) {
		return s
	}
	if (s[0] == '+' || s[0] == '-') && strings.Trim(s[1:], csvInertSigned) == "" {
		return s
	}
	return "'" + s
}

// csvUnit is the unit a column's values are written in, after its name in the
// header: " (bytes)" for a size, " (seconds)" for a length of time and " (%)"
// for a percentage. csv carries no kinds, so 994662584320 under Size could be
// bytes or KiB to whoever reads it, and 690.2 under Age seconds or minutes.
// Only for a column that writes a value at all, and not where its name says
// the unit already ("CPU%"); a time is RFC 3339 and says its zone itself.
func csvUnit(t view.Table, col int) string {
	var unit string
	switch t.Columns[col].Kind {
	case view.KindBytes:
		unit = "bytes"
	case view.KindDuration:
		unit = "seconds"
	case view.KindPercent, view.KindUsage:
		unit = "%"
	default:
		return ""
	}
	if strings.Contains(strings.ToLower(t.Columns[col].Name), unit) {
		return ""
	}
	for i := range t.Rows {
		if t.Value(i, col) != "" {
			return " (" + unit + ")"
		}
	}
	return ""
}

func renderPretty(w io.Writer, v view.View, opts Options) error {
	st := newStyles(opts.NoColor)
	st.width = opts.Width
	st.fill = opts.Fill
	st.height = opts.Height
	st.screen = opts.Screen
	st.glyphs = glyphsFor(opts.ASCII)
	v = view.Redact(v)
	var err error
	switch t := v.(type) {
	case view.Text:
		return prettyText(w, t, st, opts.Notes)
	case view.KeyValue:
		err = prettyKeyValue(w, t, st, opts.Trends.readings())
	case view.Table:
		// The footer draws them, under the count and the cursor.
		return prettyTable(w, t, st, opts.Highlight.at("").Row, opts.Sorted.at(""))
	case view.Tree:
		err = prettyTree(w, t, st)
	case view.Chart:
		err = prettyChart(w, t, st)
	case view.Sections:
		return prettySections(w, t, st, opts)
	case *view.Error:
		return RenderError(w, t, opts)
	default:
		return fmt.Errorf("no pretty renderer for view %q", view.TypeOf(v))
	}
	if err != nil {
		return err
	}
	// Directly under the answer, the way a table's sit under its footer: the
	// pairs, the branches and the bars each end in a shape of their own.
	return prettyWarnings(w, view.WarningsOf(v), st)
}

// prettyText draws a text's body, and its warnings where they cannot end up in
// what the body is written into.
//
// A text is the shape whose body is most often the data itself — a patch, an
// object's content, a stored value — which a pipe is waiting on byte for byte,
// and a warning written under it is written into the file: `rta git diff >
// x.patch` would no longer apply. So on a screen the warnings follow the body,
// parted from it by a blank line the way a page's are parted from its
// sections, since prose has no border to end it; off a screen they go to the
// notes stream, marked "#" as the notes of a value piped alone are
// (PrintPrimary). A host with no notes stream has nowhere to put them that is
// not the file.
func prettyText(w io.Writer, t view.Text, st styles, notes io.Writer) error {
	body := strings.TrimRight(t.Body, "\n")
	switch {
	case body == "":
		// Nothing, not a blank line: an empty text is an answer with
		// nothing in it, and `rta git diff > x.patch` on a clean tree is
		// owed an empty file. What a screen is told instead is the
		// sentence beside it (view.Text.Empty).
		if err := drawEmpty(w, t.Empty, st); err != nil {
			return err
		}
	case t.Markdown:
		if err := prettyMarkdown(w, t.Body, st); err != nil {
			return err
		}
	default:
		if _, err := fmt.Fprintln(w, wrap(body, st.width, "")); err != nil {
			return err
		}
	}
	if len(t.Warnings) == 0 {
		return nil
	}
	if !st.screen {
		if notes != nil {
			for _, e := range t.Warnings {
				csvNote(notes, warningNote(e, st.glyphs))
			}
		}
		return nil
	}
	if body != "" || t.Empty != "" {
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
	}
	return prettyWarnings(w, t.Warnings, st)
}

// warningNote is a warning as the notes stream says it: its code, its message,
// and its hint, which is the part a warning about a call says what to call
// instead with, and was left out of every note once.
func warningNote(e view.Error, g glyphs) string {
	note := e.Code + " " + e.Message
	if e.Hint != "" {
		note += g.dash + e.Hint
	}
	return note
}

// prettySections renders a composite view: each section gets an accented
// heading rule, then its own view rendered by the same pipeline. Sections
// nest, so composites of composites just work.
func prettySections(w io.Writer, s view.Sections, st styles, opts Options) error {
	// A page with no sections says so on a screen, in place of them; see
	// view.Sections.Empty. Its warnings still follow, parted from it the way
	// they are parted from sections.
	said := false
	if len(s.Items) == 0 && s.Empty != "" && st.screen {
		if err := drawEmpty(w, s.Empty, st); err != nil {
			return err
		}
		said = true
	}
	marked := map[string]bool{}
	for i, item := range s.Items {
		if i > 0 {
			if _, err := fmt.Fprintln(w); err != nil {
				return err
			}
		}
		// Title, not Key: the id exists so a script can address a section
		// whose wording is free to change, and printing it here would show
		// the reader "cpu_temp" where the page says "Temperature".
		title := strings.ToUpper(item.Title)
		// A heading rule that stops at the available width, so sections read
		// as bands rather than floating labels.
		rule := ""
		if st.width > 0 {
			if pad := st.width - lipgloss.Width(title) - 1; pad > 0 {
				rule = " " + strings.Repeat(st.glyphs.rule, pad)
			}
		}
		if _, err := fmt.Fprintln(w, st.header.Render(title)+st.faint.Render(rule)); err != nil {
			return err
		}
		if item.View == nil {
			continue
		}
		// The mark goes to the one table it names, as that table's own: the
		// first table of the section key it names, which is the table a host
		// walks and sorts by that key. A second table under the same key was
		// lit as well, a highlighted row and a sorted heading on a table
		// nothing pointed at.
		inner := opts
		inner.Sorted, inner.Highlight = SortMark{}, RowMark{}
		inner.Height = 0
		if _, isTable := item.View.(view.Table); isTable && !marked[item.Key()] {
			marked[item.Key()] = true
			if inner.Sorted = opts.Sorted.at(item.Key()); inner.Sorted.Column != "" {
				inner.Sorted.Section = ""
			}
			if inner.Highlight = opts.Highlight.at(item.Key()); inner.Highlight.Row > 0 {
				inner.Highlight.Section = ""
			}
		}
		if err := renderPretty(w, item.View, inner); err != nil {
			return err
		}
	}
	if len(s.Warnings) == 0 {
		return nil
	}
	// The separating blank line belongs to the sections above it, so a page
	// that is nothing but warnings does not open on an empty line.
	if len(s.Items) > 0 || said {
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
	}
	return prettyWarnings(w, s.Warnings, st)
}

// prettyWarnings lists a page's warnings, under the sections that did
// assemble.
//
// Most say what the page could not produce. A dropped section leaves nothing
// behind: the heading is simply absent, so six sections where there should be
// seven look exactly like a page that only ever had six. Some say something a
// person should know about a page that is whole (view.Error.Advisory) — a
// grant listed but bound to a plugin build that no longer answers. The block
// is deliberately not given a heading rule of its own: a warning is not a
// seventh section, it is the page speaking about what is above it.
//
// **The two kinds are drawn alike here, and apart in the TUI, on purpose.**
// The TUI heads an answer with one line saying "partial" or not
// (tui's warningsHead), because above the fold that line is all a person sees
// of the warnings, and every one of them read "partial" there once, over a
// roster missing nothing. Nothing here heads the block, partial or otherwise:
// each warning is printed whole, and its message is what says whether
// anything is missing. A mark of its own for the advisory kind would be a
// second way of saying what the message already says, and one a reader has
// to learn; json and yaml carry the distinction as a field, for whatever
// reads them instead.
func prettyWarnings(w io.Writer, warnings []view.Error, st styles) error {
	for _, e := range warnings {
		line := st.warn.Render("!") + " " + st.muted.Render(e.Code) + "  " + e.Message
		if e.Hint != "" {
			line += st.muted.Render(st.glyphs.dash + e.Hint)
		}
		if _, err := fmt.Fprintln(w, wrap(line, st.width, "  ")); err != nil {
			return err
		}
	}
	return nil
}

func prettyKeyValue(w io.Writer, kv view.KeyValue, st styles, trends map[string][]float64) error {
	width := 0
	for _, p := range kv.Pairs {
		width = max(width, lipgloss.Width(p.Key))
	}
	trendAt, sparks := trendsOf(kv, width+2, st, trends)
	for i, p := range kv.Pairs {
		val := p.Value
		if st.color && theme.ClassifyStatus(val) != theme.StatusNeutral {
			val = theme.StatusStyle(val).Render(val)
		}
		if hangsUnderKey(val, width+2, st.width) {
			hung := hangIndent + strings.ReplaceAll(val, "\n", "\n"+hangIndent)
			if _, err := fmt.Fprintf(w, "%s\n%s\n", st.key.Render(p.Key), hung); err != nil {
				return err
			}
			continue
		}
		if hasNoRoomBesideKey(val, width+2, st.width) {
			hung := hangIndent + strings.ReplaceAll(wrap(val, st.width-len(hangIndent), ""), "\n", "\n"+hangIndent)
			if _, err := fmt.Fprintf(w, "%s\n%s\n", st.key.Render(p.Key), hung); err != nil {
				return err
			}
			continue
		}
		key := st.key.Render(pad(p.Key, width))
		if spark, ok := sparks[i]; ok {
			// One line that fits with its trend after it, so nothing to wrap:
			// trendsOf measured it.
			val = pad(val, trendAt-width-2-trendGap) + strings.Repeat(" ", trendGap) + st.muted.Render(spark)
		} else {
			val = wrap(val, st.width, strings.Repeat(" ", width+2))
		}
		if _, err := fmt.Fprintf(w, "%s  %s\n", key, val); err != nil {
			return err
		}
	}
	return nil
}

// hasNoRoomBesideKey reports whether val is prose that has to wrap and has
// less than minWrap cells to do it in beside its key (keyCol cells), so that it
// goes under the key instead.
//
// wrap never breaks a line narrower than minWrap, because below that it is one
// short word per line. That floor is measured from the continuation indent and
// not from the width the pane has, so a key column of 24 in a 34-cell dashboard
// tile broke the value at 16 into a space of 10: the tile clipped every line
// with an ellipsis and `connected now  none — no client has an rta server open`
// read "none — no c…". Past the width the caller gave, text is not wrapped but
// lost. Under the key it has the whole line.
//
// A value that fits whole beside its key stays there, whatever the room: a
// narrow tile still reads "waiting on you  0".
func hasNoRoomBesideKey(val string, keyCol, width int) bool {
	beside := width - keyCol
	if width < minWrap || beside >= minWrap {
		return false
	}
	for _, line := range strings.Split(val, "\n") {
		if lipgloss.Width(line) > beside {
			return true
		}
	}
	return false
}

// ValueRoom is the cells a value of one line has when a key/value view is drawn
// at width with keys keyCol cells wide, the gap after them included: beside its
// key, or the line under it where hasNoRoomBesideKey moves it. A caller that
// cuts a value to fit (the TUI's tiles) cuts it to this, so the cut and the
// layout agree on where the value goes.
func ValueRoom(keyCol, width int) int {
	if beside := width - keyCol; width < minWrap || beside >= minWrap {
		return beside
	}
	return width - len(hangIndent)
}

// hangIndent is how far a value drawn under its key sits in from it: enough
// to read as the key's, no more, since the room it leaves is the reason the
// value moved.
const hangIndent = "  "

// hangsUnderKey reports whether val goes on the lines under its key instead
// of beside it: a value of several lines, some line of which the key column
// (keyCol cells) would break, and none of which the room under the key
// would.
//
// A value of several lines was laid out by whoever wrote it — a hex dump's
// columns, JSON's indentation, a PEM block — and wrap is a prose wrapper. A
// break at a space inside such a line moves the rest of it onto a line of its
// own, which for http.get's dump of a binary body put the |.PNG....| gutter
// under the hex it spells rather than beside it, and dropped the padding that
// lines a short last row up with the rest. Beside a 12-cell key a dump row
// needs 92 cells; under it, 80.
//
// Only when moving keeps every line whole. A value broken wherever it sits
// keeps the place beside its key it has always had, rather than trading one
// broken layout for another. A single line is prose or an identifier, which
// wrap is built for, and continues under the value column as before; so does
// everything at natural width, which is what keeps a pipe's bytes unchanged.
func hangsUnderKey(val string, keyCol, width int) bool {
	if width < minWrap || !strings.Contains(val, "\n") {
		return false
	}
	beside, under := max(minWrap, width-keyCol), width-len(hangIndent)
	broken := false
	for _, line := range strings.Split(val, "\n") {
		n := lipgloss.Width(line)
		if n > under {
			return false
		}
		broken = broken || n > beside
	}
	return broken
}

func prettyTable(w io.Writer, t view.Table, st styles, highlight int, sorted SortMark) error {
	t, empty := withoutEmptyColumns(t, st, sorted)
	if barred, ok := fittingBars(t, st, sorted); ok {
		return drawTable(w, t, barred, st, highlight, leftOut{empty: empty}, sorted)
	}
	t, hidden := fitColumns(t, st, sorted)
	return drawTable(w, t, nil, st, highlight, leftOut{hidden: hidden, empty: empty}, sorted)
}

// leftOut names the columns of a table that are not drawn, by why: hidden for
// the width (fitColumns), and empty in every row (withoutEmptyColumns).
type leftOut struct {
	hidden, empty []string
}

// withoutEmptyColumns leaves out of a table drawn on a screen every column that
// holds nothing in any row (EmptyColumn), and names them.
//
// A column that says nothing is noise, and it is width: `rta dashboard list`
// drew Profile, Section and With empty down all eight of its rows, and at 80
// columns that width is what tips a grid into records. Named under the table,
// as a column hidden to fit is, so that the reader knows the column exists and
// had nothing in it rather than wondering whether it was ever there.
//
// On a screen only, the rule Options.Screen gives the empty sentence: a pipe's
// grid is the one a script that reads columns by position was written against,
// and a column that came and went with what was in it would move every column
// after it. Not the title column (Table.TitleColumn), which is what the row is
// read by, nor the one the rows are sorted by (fitColumns), and not in a table
// with no rows, where every column is empty and the headings are what says what
// would be there.
func withoutEmptyColumns(t view.Table, st styles, sorted SortMark) (view.Table, []string) {
	if !st.screen || len(t.Rows) == 0 {
		return t, nil
	}
	dropped := map[int]bool{}
	var names []string
	title := t.TitleColumn()
	for i := range t.Columns {
		if i == title || sorted.Column != "" && t.Columns[i].Name == sorted.Column {
			continue
		}
		if EmptyColumn(t.Rows, i) {
			dropped[i] = true
			names = append(names, t.Columns[i].Name)
		}
	}
	if len(dropped) == 0 {
		return t, nil
	}
	return withoutColumns(t, dropped), names
}

// withoutColumns is t without the columns dropped names, its rows and their
// values cut to match.
func withoutColumns(t view.Table, dropped map[int]bool) view.Table {
	keep := func(cells []string) []string {
		out := make([]string, 0, len(t.Columns)-len(dropped))
		for i := range t.Columns {
			if dropped[i] {
				continue
			}
			if i < len(cells) {
				out = append(out, cells[i])
			} else {
				out = append(out, "")
			}
		}
		return out
	}
	cols := make([]view.Column, 0, len(t.Columns)-len(dropped))
	for i, c := range t.Columns {
		if !dropped[i] {
			cols = append(cols, c)
		}
	}
	rows := make([][]string, len(t.Rows))
	for r, row := range t.Rows {
		rows[r] = keep(row)
	}
	var values [][]string
	if t.Values != nil {
		values = make([][]string, len(t.Values))
		for r, row := range t.Values {
			if row != nil {
				values[r] = keep(row)
			}
		}
	}
	t.Columns, t.Rows, t.Values = cols, rows, values
	return t
}

// heading is a column's heading: its name in capitals, and the arrow of the
// order after it when the table is sorted by it.
func heading(c view.Column, sorted SortMark, g glyphs) string {
	h := strings.ToUpper(c.Name)
	if sorted.Column == "" || c.Name != sorted.Column {
		return h
	}
	if sorted.Desc {
		return h + " " + g.descending
	}
	return h + " " + g.ascending
}

// fitColumns gives up optional columns, as many as it takes for the grid to fit
// the width at its natural size, and names the ones that held something.
//
// The order is view.Table.DropOrder's, after the optional columns that say
// nothing in any row, which go first and are not named since nothing was lost.
// A column once given up does not come back for a narrower table's sake or a
// wider one's: the columns shown are always the front of the same ranking, so
// widening the terminal only ever shows more. Width 0, which is a pipe, and every
// machine format never reach this, and carry every column.
//
// The column the table is sorted by is never given up: the order of the rows
// is the reader's, and a sorted table whose sorted column was cut read as one
// in an order nobody could see.
func fitColumns(t view.Table, st styles, sorted SortMark) (view.Table, []string) {
	if st.width <= 0 || len(t.Columns) < 2 {
		return t, nil
	}
	order := slices.DeleteFunc(t.DropOrder(), func(i int) bool {
		return sorted.Column != "" && t.Columns[i].Name == sorted.Column
	})
	if len(order) == 0 {
		return t, nil
	}
	headers := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		headers[i] = heading(c, sorted, st.glyphs)
	}
	natural := naturalWidths(t, headers)
	total := sum(natural)
	kept := len(t.Columns)
	dropped := map[int]bool{}
	// An optional column with nothing in any row says nothing, and goes first.
	empty := func(i int) bool { return EmptyColumn(t.Rows, i) }
	var ranked []int
	for _, i := range order {
		if empty(i) {
			ranked = append(ranked, i)
		}
	}
	for _, i := range order {
		if !empty(i) {
			ranked = append(ranked, i)
		}
	}
	for _, i := range ranked {
		if total <= st.width-(kept+1) {
			break
		}
		dropped[i] = true
		total -= natural[i]
		kept--
	}
	if len(dropped) == 0 {
		return t, nil
	}
	var hidden []string
	for i, c := range t.Columns {
		if dropped[i] && !empty(i) {
			hidden = append(hidden, c.Name)
		}
	}
	return withoutColumns(t, dropped), hidden
}

// NoValue reports whether a cell holds nothing: empty, or the dash a table
// draws for none.
func NoValue(cell string) bool {
	cell = strings.TrimSpace(cell)
	return cell == "" || cell == "—"
}

// EmptyColumn reports whether no row of rows holds anything in column col.
func EmptyColumn(rows [][]string, col int) bool {
	for _, row := range rows {
		if col < len(row) && !NoValue(row[col]) {
			return false
		}
	}
	return true
}

// drawTable draws t, as a grid when it has the room and as records when it has
// not. barred, when there is one, is t's rows with a bar beside every usage
// number (fittingBars), which the grid draws in place of the rows: the grade,
// and the records layout, still read the rows themselves.
func drawTable(w io.Writer, t view.Table, barred [][]string, st styles, highlight int, left leftOut, sorted SortMark) error {
	// The sentence an empty table carries is drawn in its place on a screen:
	// headings over nothing read as a listing that failed. See
	// view.Table.Empty. The footer still follows, since an empty listing can
	// still be a partial one.
	if len(t.Rows) == 0 && t.Empty != "" && st.screen {
		if err := drawEmpty(w, t.Empty, st); err != nil {
			return err
		}
		return tableFooter(w, t, st, left)
	}
	headers := make([]string, len(t.Columns))
	rightAlign := map[int]bool{}
	statusCol := map[int]bool{}
	usageCol := map[int]bool{}
	for i, c := range t.Columns {
		headers[i] = heading(c, sorted, st.glyphs)
		switch c.Kind {
		case view.KindNumber, view.KindBytes, view.KindPercent, view.KindDuration:
			rightAlign[i] = true
		case view.KindUsage:
			// Both, because it is a number as well as a grade — the one kind
			// that is.
			rightAlign[i] = true
			usageCol[i] = true
		case view.KindStatus:
			statusCol[i] = true
		}
	}
	// Exactly one cell per declared column. view.Redact now truncates a row
	// longer than Columns itself (a cell past the last one has no name to
	// mask it by, and used to reach every renderer in clear regardless), so
	// row here is never longer than t.Columns — this copy's remaining job is
	// padding a row that came back shorter, which view.Redact leaves alone
	// since a missing cell is not a redaction question.
	//
	// Ahead of the layout decision below, so the record layout inherits it: the
	// rule is about what may be drawn, not about how it is arranged.
	rows := make([][]string, len(t.Rows))
	for i, row := range t.Rows {
		cells := make([]string, len(t.Columns))
		copy(cells, row)
		rows[i] = cells
	}

	// A grid needs room to be a grid, and below that room it is the wrong
	// shape for the same data. Five columns in sixty cells gave each one ten,
	// so an audit finding read "advisories : GHSA- qw6h-vgh9- j6wx" down a
	// ten-cell gutter — every value present, none of them legible, and the
	// borders spending a sixth of the line saying where the gutters were.
	// Records use the whole width for one field at a time, which is what a
	// narrow terminal has to give.
	asRecords := func() error {
		if err := prettyRecords(w, t, headers, rows, st, recordStyle{
			highlight: highlight, status: statusCol, usage: usageCol,
		}); err != nil {
			return err
		}
		return tableFooter(w, t, st, left)
	}
	// laid is the table the grid measures and draws: the rows, or the rows
	// with their bars.
	laid := t
	if barred != nil {
		laid.Rows = barred
	}
	if !fitsAsGrid(laid, headers, st) {
		return asRecords()
	}

	// Where the slack goes when there is room to spare. Computed once, from
	// the same headers and rows lipgloss is about to measure.
	grown := grownColumns(laid, headers, st)
	// And how the columns are arranged when there is not. See squeezedWidths.
	squeezed := squeezedWidths(laid, headers, st)

	// A hyphen is not a place to break a line, inside a table cell either.
	//
	// wrap() has shielded them since `rta explain` broke `--endpoint` in half,
	// but a lipgloss table does its own wrapping and never goes through it — so
	// a grid narrow enough to wrap a cell was still producing "GHSA-qw6h-vgh9-"
	// / "j6wx" and "https://osv.dev/vulnerability/" / "GHSA-29mw-wpgm-hmr9",
	// which are an advisory ID and a URL that cannot be copied off the screen.
	// The same substitution answers it: U+2011 is one cell wide, so every width
	// lipgloss measures is the width the real string has, and the restore
	// happens on the finished render.
	//
	// The status lookup below deliberately reads the *unshielded* rows: it
	// classifies a cell by its text, and a vocabulary that ever grows a
	// hyphenated word would silently stop matching.
	shield, restore := hyphenShield(append(slices.Concat(laid.Rows...), headers...)...)
	display := make([][]string, len(laid.Rows))
	for i, row := range laid.Rows {
		display[i] = make([]string, len(row))
		for j, cell := range row {
			display[i][j] = shield(cell)
		}
	}
	shieldedHeaders := make([]string, len(headers))
	for i, h := range headers {
		shieldedHeaders[i] = shield(h)
	}

	// A rule between the rows when any cell has more than one line.
	//
	// A grid draws no line between rows, so the second line of a cell is the
	// first line of nothing else only by the blank cells beside it, and in a
	// listing of descriptions or notes a person reads "thing" under a row's
	// blank key as a row of its own. Rules put the lines inside the row they
	// belong to. The alternative, a mark in place of the break, would turn
	// `rta grant roles`, which lists one grant per line of a role's cell on
	// purpose ("every line of each"), into a run of text wrapped inside it.
	// Left off for a table with none, which keeps the compact grid every
	// listing has.
	multiline := slices.ContainsFunc(rows, func(row []string) bool {
		return slices.ContainsFunc(row, func(cell string) bool { return strings.Contains(cell, "\n") })
	})

	// Tables are rebuilt per attempt: lipgloss tables memoize layout, so a
	// width change on a rendered instance is unreliable.
	build := func(width int) string {
		tbl := table.New().
			Border(st.glyphs.border).
			BorderStyle(st.border).
			BorderRow(multiline).
			Headers(shieldedHeaders...).
			Rows(display...).
			StyleFunc(func(row, col int) lipgloss.Style {
				s := lipgloss.NewStyle().Padding(0, 1)
				// A column told its width keeps it: lipgloss reads that as
				// fixed and leaves the rest to natural measurement.
				if w, ok := grown[col]; ok && width == 0 {
					s = s.Width(w)
				}
				if width > 0 && squeezed != nil {
					s = s.Width(squeezed[col])
				}
				// Before the header short-circuit, so a numeric column's
				// heading sits over its own digits. It used to return first,
				// which left "BYTES" flush left above a column of
				// right-aligned numbers — the one place a heading has a
				// column to line up with, and it did not.
				if rightAlign[col] {
					s = s.Align(lipgloss.Right)
				}
				if row == table.HeaderRow {
					return s.Inherit(st.header)
				}
				// Semantic hint, not decoration: color state where it matters.
				if st.color && row >= 0 && row < len(rows) && col < len(rows[row]) {
					switch {
					case statusCol[col]:
						s = s.Inherit(theme.StatusStyle(rows[row][col]))
					case usageCol[col]:
						s = s.Inherit(theme.UsageStyle(rows[row][col]))
					}
				}
				// Row selection in interactive hosts: a quiet background band.
				if st.color && highlight > 0 && row == highlight-1 {
					s = s.Background(theme.Faint)
				}
				return s
			})
		// Every column told its width is every column fixed, and a table asked
		// for a width on top of that would be stretched to it by the one thing
		// that is not.
		if width > 0 && squeezed == nil {
			tbl = tbl.Width(width)
		}
		return tbl.Render()
	}
	rendered := build(0)
	if squeezed != nil {
		// Made to measure: the widths add up to the terminal's, and there is
		// no second attempt at a few cells less to look for.
		rendered = build(st.width)
		if !drawnWhole(rendered, st.width, st.glyphs.border) {
			return asRecords()
		}
		if _, err := fmt.Fprintln(w, restore(rendered)); err != nil {
			return err
		}
		return tableFooter(w, t, st, left)
	}
	// Constrain only when the natural width overflows: narrow tables keep
	// their tight fit, wide ones shrink columns instead of wrapping raggedly.
	// The shrink iterates because lipgloss tables can exceed the requested
	// width by a border cell or two at their minimum.
	//
	// **And because a table asked for a width can come back cut rather than
	// shrunk.** lipgloss decides whether to shrink by comparing the columns'
	// natural widths *without* their borders to the width asked for, so a
	// table less than its border count over the width is not shrunk at all:
	// it is drawn at its natural width and cut at the edge, the last column's
	// text stopping mid-word and the right border gone. The width check alone
	// passed that, since a cut table is exactly as wide as it was asked to be.
	// Asking for less until the render is whole finds the width where lipgloss
	// shrinks, a few cells short of the terminal at worst.
	for w := st.width; st.width > 0 && w >= 20 && !drawnWhole(rendered, st.width, st.glyphs.border); w -= 2 {
		rendered = build(w)
	}
	if st.width > 0 && !drawnWhole(rendered, st.width, st.glyphs.border) {
		return asRecords()
	}
	if _, err := fmt.Fprintln(w, restore(rendered)); err != nil {
		return err
	}
	return tableFooter(w, t, st, left)
}

// drawEmpty writes an empty result's sentence, on a screen and nowhere else:
// see Options.Screen. Every shape that carries one draws it here, so the rule
// is one condition rather than one per shape.
func drawEmpty(w io.Writer, say string, st styles) error {
	if say == "" || !st.screen {
		return nil
	}
	_, err := fmt.Fprintln(w, wrap(say, st.width, ""))
	return err
}

// drawnWhole reports whether a rendered grid fits the width with nothing cut
// off: every line ends in the table's right border. A line cut at the edge
// ends in whatever cell or rule it was cut through — and the top rule, which
// ends in a corner only when it is whole, gives even a cut that lands on a
// column's border away.
func drawnWhole(rendered string, width int, b lipgloss.Border) bool {
	if lipgloss.Width(rendered) > width {
		return false
	}
	edge := b.TopRight + b.Right + b.MiddleRight + b.BottomRight
	for _, line := range strings.Split(ansi.Strip(rendered), "\n") {
		r, _ := utf8.DecodeLastRuneInString(line)
		if !strings.ContainsRune(edge, r) {
			return false
		}
	}
	return true
}

// Grid is where a grid sits in a pretty drawing, in lines of the drawing: its
// top border, the first line of its body under the rule beneath its headings,
// and its bottom border. Ruled says a rule parts its rows, which a grid draws
// when a cell holds a line break.
type Grid struct {
	Top, Body, Bottom int
	Ruled             bool
}

// Grids finds every grid a pretty drawing holds, by the border it is drawn
// with (ascii is Options.ASCII), styled or not.
//
// For a host that scrolls a drawing and keeps a grid's headings on screen
// while its rows go under them, as a TUI pane does. Read from the drawing
// rather than reported by the render, because the host already holds the
// drawing, and a render counting its own lines would have to count them
// through every shape a table can sit in, pages of pages included. A run of
// lines is a grid only when it is one whole: a top border, headings, the rule
// under them, rows and a bottom border, each line opening and closing on the
// border's own corners and edges — no line of a tree or of a record does.
func Grids(lines []string, ascii bool) []Grid {
	b := glyphsFor(ascii).border
	plain := make([]string, len(lines))
	for i, line := range lines {
		plain[i] = strings.TrimRight(ansi.Strip(line), " ")
	}
	edged := func(i int, left, right string) bool {
		return i < len(plain) && len(plain[i]) > len(left) &&
			strings.HasPrefix(plain[i], left) && strings.HasSuffix(plain[i], right)
	}
	var grids []Grid
	for i := 0; i < len(plain); i++ {
		if !edged(i, b.TopLeft, b.TopRight) {
			continue
		}
		j := i + 1
		for edged(j, b.Left, b.Right) {
			j++
		}
		if j == i+1 || !edged(j, b.MiddleLeft, b.MiddleRight) {
			continue
		}
		g := Grid{Top: i, Body: j + 1, Bottom: -1}
		// In ASCII a bottom border is drawn as a rule is, so the bottom is the
		// one no row follows.
		for j = g.Body; j < len(plain) && g.Bottom < 0; j++ {
			switch {
			case edged(j, b.BottomLeft, b.BottomRight) && !edged(j+1, b.Left, b.Right):
				g.Bottom = j
			case edged(j, b.MiddleLeft, b.MiddleRight):
				g.Ruled = true
			case !edged(j, b.Left, b.Right):
				j = len(plain)
			}
		}
		if g.Bottom < 0 {
			continue
		}
		grids = append(grids, g)
		i = g.Bottom
	}
	return grids
}

// tableFooter writes what is said under a table in either layout: how much of
// the whole the rows are, where the listing continues, and what it could not
// read.
//
// Shared rather than written by each layout, because the record layout
// returned before any of it and printed only the count. A partial listing
// read as partial on a wide terminal and as complete on a narrow one — a
// split pane, a phone over ssh — which is where it is hardest to notice.
func tableFooter(w io.Writer, t view.Table, st styles, left leftOut) error {
	if len(left.hidden) > 0 {
		if _, err := fmt.Fprintln(w, st.muted.Render(format.CountOf(len(left.hidden), "column")+" hidden to fit: "+strings.Join(left.hidden, ", "))); err != nil {
			return err
		}
	}
	if len(left.empty) > 0 {
		if _, err := fmt.Fprintln(w, st.muted.Render(format.CountOf(len(left.empty), "empty column")+": "+strings.Join(left.empty, ", "))); err != nil {
			return err
		}
	}
	var footer []string
	if t.Total > len(t.Rows) {
		footer = append(footer, fmt.Sprintf("%d of %s", len(t.Rows), format.CountOf(t.Total, "row")))
	}
	if more := continues(t); more != "" {
		footer = append(footer, more)
	}
	if len(footer) > 0 {
		if _, err := fmt.Fprintln(w, st.muted.Render(strings.Join(footer, st.glyphs.join))); err != nil {
			return err
		}
	}
	// Under the table, the way a page's warnings sit under its sections and
	// for the same reason: a table missing rows it could not read leaves
	// nothing behind, so what is above has to say it is partial — or, for
	// an advisory warning, what a person should know about rows that are
	// all there (prettyWarnings).
	if len(t.Warnings) > 0 {
		return prettyWarnings(w, t.Warnings, st)
	}
	return nil
}

// continues describes an answer that stops short of the data behind it.
//
// **The cursor was in the contract and rendered nowhere.** view.Table.Page
// crosses the wire and is carried by pkg/sdk/wire, and no surface read it — so
// a listing bounded at its limit came out looking exactly like a complete one,
// which is the same defect the csv branch records for Total. A source of a
// thousand objects answering with two hundred is not wrong; answering with two
// hundred and saying nothing is.
//
// The continuation value is shown because it is the argument somebody types
// next. Total is a count and needs no action; this is an instruction.
func continues(t view.Table) string {
	if t.Page == nil || t.Page.Next == "" {
		return ""
	}
	return "more rows after " + t.Page.Next
}

// grownColumns decides which column absorbs the space a table has been given
// and does not need, keyed by column index and holding the full width to
// render it at (padding included).
//
// The slack goes to the prose and nowhere else. lipgloss expands a table by
// widening its *narrowest* column first, which for a list of tasks means a
// fifteen-cell ID beside a truncated title — the wrong answer given with great
// precision. A column's Kind already says which columns are text: numbers,
// durations, timestamps and statuses are as wide as they will ever be.
//
// **And a text column is prose only when its widest cell is long**, as wide as
// minWrap at least. A column of short labels — a mount of "/", a file system
// of "apfs", a seven-character hash, a git status letter — is never broken by
// wrap() and has no use for room; given its share, `sys overview` padded "/"
// to 65 cells and "apfs" to 64 before the size they name, and a person read
// across 130 empty cells to get from a row's name to its figures. A table with
// no prose in it is left at its natural width, because stretching a row apart
// makes it harder to follow, not easier.
//
// One column takes it all, the widest prose, the way a list of tasks has one
// flexible title column and keeps the narrow ones beside the row's name.
// Shared out, every prose column was stretched apart from its neighbours for
// room none but the title had a use for.
func grownColumns(t view.Table, headers []string, st styles) map[int]int {
	if !st.fill || st.width <= 0 || len(t.Columns) == 0 {
		return nil
	}
	// Natural width, measured the way it will be rendered: the widest cell
	// in the column, plus the cell padding, plus one border cell per column
	// and one to close the table.
	natural := naturalWidths(t, headers)
	slack := st.width - (sum(natural) + len(natural) + 1)
	if slack <= 0 {
		return nil // already at or over the width: the shrink path handles it
	}
	flex, widest := -1, 0
	for i, c := range t.Columns {
		if !c.Kind.Textual() {
			continue
		}
		cells := 0
		for _, row := range t.Rows {
			if i < len(row) {
				cells = max(cells, lipgloss.Width(row[i]))
			}
		}
		if cells >= minWrap && cells > widest {
			flex, widest = i, cells
		}
	}
	if flex < 0 {
		return nil
	}
	return map[int]int{flex: natural[flex] + slack}
}

// minSqueezed is the least a column is squeezed to when a table has to give
// something up, content and heading both, before the columns that still want
// room share what is left.
const minSqueezed = 12

// squeezedWidths decides the width of every column of a table drawn narrower
// than it is, one per column and padding included, or nil when the table fits
// or no arrangement keeps every column at its floor.
//
// lipgloss shrinks a table by the gap between each column's width and the
// median of its cells. The first victim is a short column under a long
// heading — LOCKED over "no" and "yes" is six cells wide with a median of two,
// so `rta keys list` at a hundred cells drew "LO…" and "BA…" and cut
// "ssh-ed25519" in two while the path beside them kept every cell — and a
// column with one long outlier, a pseudo-version or a URL, ends up narrower
// than its own heading and than the ordinary value beside the outlier:
// `rta pkg outdated go` drew INSTALLED as "INSTA…" over "v2.18." and "0". So
// the arrangement is made here and handed over finished.
//
// A column no wider than minSqueezed, than its heading or than its widest word
// (up to maxProtectedToken) keeps its natural width. A wider one starts at
// that floor, and the room left over is shared in equal cells among the columns
// that still want more, until each has what it asked for or the room is gone.
// Equal, not proportional: neither the column with a forty-character outlier
// nor the one with a sentence has a better claim to the last cell.
//
// The widest word is in the floor because a word cut in half is a different
// one: a position or a WAL file name drawn over two lines reads as two values,
// and nothing on the screen says where the cut was. When the floors do not fit
// there is no arrangement, and fitsAsGrid sends the table to records, where a
// value has the whole line.
func squeezedWidths(t view.Table, headers []string, st styles) []int {
	if st.width <= 0 || len(t.Columns) == 0 {
		return nil
	}
	natural := naturalWidths(t, headers)
	// One border cell per column plus one to close the table.
	budget := st.width - (len(natural) + 1)
	if sum(natural) <= budget {
		return nil
	}
	words := unbreakableWidths(t, headers)
	widths := make([]int, len(natural))
	for i, n := range natural {
		heading := 0
		if i < len(headers) {
			heading = lipgloss.Width(headers[i])
		}
		widths[i] = min(n, max(heading, minSqueezed, words[i])+2)
	}
	left := budget - sum(widths)
	if left < 0 {
		return nil
	}
	for left > 0 {
		grew := false
		for i := range widths {
			if left > 0 && widths[i] < natural[i] {
				widths[i]++
				left--
				grew = true
			}
		}
		if !grew {
			break
		}
	}
	return widths
}

func sum(ns []int) int {
	total := 0
	for _, n := range ns {
		total += n
	}
	return total
}

func prettyTree(w io.Writer, t view.Tree, st styles) error {
	if len(t.Roots) == 0 {
		return drawEmpty(w, t.Empty, st)
	}
	var walk func(nodes []view.Node, prefix string) error
	walk = func(nodes []view.Node, prefix string) error {
		for i, n := range nodes {
			connector, childPrefix := st.glyphs.branch, prefix+st.glyphs.trunk
			if i == len(nodes)-1 {
				connector, childPrefix = st.glyphs.last, prefix+st.glyphs.gap
			}
			line := prefix + st.muted.Render(connector) + n.Label
			if n.Detail != "" {
				line += " " + st.muted.Render(n.Detail)
			}
			if _, err := fmt.Fprintln(w, wrap(line, st.width, prefix+"    ")); err != nil {
				return err
			}
			if err := walk(n.Children, childPrefix); err != nil {
				return err
			}
		}
		return nil
	}
	for _, root := range t.Roots {
		label := st.key.Render(root.Label)
		if root.Detail != "" {
			label += " " + st.muted.Render(root.Detail)
		}
		if _, err := fmt.Fprintln(w, wrap(label, st.width, "  ")); err != nil {
			return err
		}
		if err := walk(root.Children, ""); err != nil {
			return err
		}
	}
	return nil
}

// chartWidth/chartHeight bound a line chart whose host does not size it (a
// pane does: Options.Fill and Options.Height); barWidth is a bar's.
const (
	chartWidth  = 64
	chartHeight = 8
	barWidth    = 30
	barMinWidth = 8
)

// plotWidth resolves the chart plot width for the available render width.
func plotWidth(st styles, natural, overhead int) int {
	if st.width <= 0 {
		return natural
	}
	return max(barMinWidth, min(natural, st.width-overhead))
}

func prettyChart(w io.Writer, c view.Chart, st styles) error {
	if len(c.Series) == 0 {
		_, err := fmt.Fprintln(w, st.muted.Render("(no data)"))
		return err
	}
	switch c.Kind {
	case view.ChartBar:
		return prettyBars(w, c, st)
	default:
		return prettyLines(w, c, st)
	}
}

// prettyBars draws one horizontal bar per series (first point is the value).
func prettyBars(w io.Writer, c view.Chart, st styles) error {
	// A declared scale wins outright rather than being a floor the data can
	// raise: "100" on a percentage chart has to keep meaning full width, or a
	// core briefly reporting 101% quietly redraws every other bar shorter.
	// Values past the top are clamped below, which is what over-range should
	// look like. Without a declared scale the bars are relative to the
	// largest value present — the only honest autoscale for a bar chart.
	scale := c.Max
	nameWidth := 0
	for _, s := range c.Series {
		if c.Max <= 0 && len(s.Points) > 0 && s.Points[0] > scale {
			scale = s.Points[0]
		}
		nameWidth = max(nameWidth, lipgloss.Width(s.Name))
	}
	if scale <= 0 {
		scale = 1
	}
	// Label + two gaps + value ("100.0%") share the row with the bar.
	width := plotWidth(st, barWidth, nameWidth+lipgloss.Width(c.Unit)+10)
	for _, s := range c.Series {
		v := 0.0
		if len(s.Points) > 0 {
			v = s.Points[0]
		}
		filled := int(v / scale * float64(width))
		filled = min(max(filled, 0), width)
		bar := st.key.Render(strings.Repeat(st.glyphs.full, filled)) +
			st.faint.Render(strings.Repeat(st.glyphs.empty, width-filled))
		label := pad(s.Name, nameWidth)
		value := withUnit(strconv.FormatFloat(v, 'f', 1, 64), c.Unit)
		if _, err := fmt.Fprintf(w, "%s  %s  %s\n", st.muted.Render(label), bar, value); err != nil {
			return err
		}
	}
	return nil
}

// RenderError writes a coded error with its hint. Meant for stderr.
//
// --output has to keep applying when something goes wrong, which is exactly
// when a script needs a code it can branch on. This special-cased json alone,
// so `-o yaml` answered a failure with a styled "ERROR pg.conn.refused"
// block that no yaml parser accepts: the two machine-readable formats
// disagreed about whether a failure was machine-readable at all.
//
// csv is the deliberate exception, not an oversight left for later. An error
// is one coded fact and a hint, and a one-row code,message,hint table is a
// shape no capability in the catalogue produces, so a consumer piping csv
// into a column-indexed reader would get something that parses and means
// nothing. It falls through to the styled block, which at least says so in
// prose.
func RenderError(w io.Writer, e *view.Error, opts Options) error {
	if opts.Format != JSON {
		e = cleanPtr(e)
	}
	switch opts.Format {
	case Markdown:
		return markdownError(w, e)
	case JSON:
		return writeJSON(w, view.Envelope{View: e})
	case YAML:
		m, err := view.ToMap(e)
		if err != nil {
			return err
		}
		// yamlSafe, as Render's branch does: a message is foreign text often
		// enough — AsError copies a driver's as it is — to hold a tab.
		out, err := yaml.Marshal(yamlSafe(m))
		if err != nil {
			return err
		}
		_, err = w.Write(out)
		return err
	}
	st := newStyles(opts.NoColor)
	st.width = opts.Width
	st.glyphs = glyphsFor(opts.ASCII)
	w = profiled(w, opts)
	// The hanging indent is measured, not counted out by hand. Both badges
	// carry Padding(0, 1) when there is colour and nothing when there is not
	// (theme.ErrBadge, theme.HintBadge), so a hardcoded 6 was right in a pipe
	// and two cells short on a terminal — which is the half nobody diffs.
	badge := st.errBadge.Render("ERROR") + " "
	head := badge + st.muted.Render(e.Code) + " "
	if _, err := fmt.Fprintln(w, wrap(head+e.Message, st.width, indent(badge))); err != nil {
		return err
	}
	if e.Hint != "" {
		hint := st.hintBadge.Render("HINT") + " "
		if _, err := fmt.Fprintln(w, wrap(hint+e.Hint, st.width, indent(hint))); err != nil {
			return err
		}
	}
	return nil
}

// indent is a run of spaces as wide as s renders.
func indent(s string) string { return strings.Repeat(" ", lipgloss.Width(s)) }

// pad right-fills s to width display cells.
//
// Deliberately not fmt's "%-*s", which was what these columns used and is two
// wrong units at once: the width they were measured with is len(), which
// counts bytes, and fmt pads strings by *runes*. The three agree only for
// ASCII, so a key column stayed straight until somebody's data had an accent
// in it — and a bar chart's series lost the shared baseline that is the only
// thing a bar chart is for.
func pad(s string, width int) string {
	if n := lipgloss.Width(s); n < width {
		return s + strings.Repeat(" ", width-n)
	}
	return s
}

// minWrap is the narrowest content column worth wrapping to; below it every
// break lands mid-word and the result is less readable than the overflow.
const minWrap = 16

// wrap reflows a run of text so no line exceeds width display cells, with
// every line after the first prefixed by cont. It is the single wrapping
// mechanism of this renderer: Text, KeyValue values, Tree rows and errors all
// go through it, so they break the same way and there is one place to change.
//
// width <= 0 means "natural width" and returns s untouched, as does any width
// under minWrap. A pipe is handed 0 unless COLUMNS asked for a width by name
// (termWidth), and that is what keeps piped and redirected output
// byte-identical to what it has always been and diffable across machines.
// Once COLUMNS is set a pipe is shaped exactly as a terminal of that width
// would be, a token longer than the budget broken with the rest: the width
// was asked for, and -o json is the channel whose values are never reshaped.
func wrap(s string, width int, cont string) string {
	if width < minWrap {
		return s
	}
	// The floor keeps a wide key column (or a deep tree) from shrinking the
	// text to a three-cell gutter where every break lands mid-word.
	budget := max(minWrap, width-lipgloss.Width(cont))
	// Word boundaries first, then a hard break for the single token that is
	// longer than the budget on its own (a 64-char key, a long URL), so
	// nothing can escape the width.
	//
	// **Hyphens are not word boundaries here**, which is why this is two calls
	// and a substitution rather than one call to ansi.Wrap. x/ansi treats "-"
	// as a breakpoint always — right for prose, wrong for everything this
	// renderer actually shows. `rta explain s3.object.get` wrapped its own
	// command line as "[--" / "endpoint <string>]", which is a line nobody can
	// copy and a flag that reads as two things; `proj1-staging` and
	// `--max-uses` break the same way wherever they land near the margin.
	// Every hyphen in this tool is inside an identifier somebody may be about
	// to paste.
	shield, restore := hyphenShield(s)
	lines := hardBreakOverlong(ansi.Wordwrap(shield(s), budget, ""), budget)
	for i, line := range lines {
		lines[i] = restore(line)
	}
	for i, line := range lines {
		// ansi.Wrap keeps the space it broke on; left in, it shows up as a
		// selection artifact and as noise in a diff.
		lines[i] = strings.TrimRight(line, " ")
		if i > 0 {
			lines[i] = cont + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

// shieldHyphens hides "-" from x/ansi's always-on hyphen breakpoint, and
// restoreHyphens puts it back.
//
// U+2011 NON-BREAKING HYPHEN is the stand-in: one cell wide, so every width
// the wrapper computes is the width the real string has. A blanket
// substitution is safe because nothing this renderer emits carries a hyphen
// inside an escape sequence — SGR is digits, semicolons and a letter, and
// sanitize.go has already removed OSC (the one escape that could hold a URL)
// before anything reaches here.
//
// **Only for text that does not already hold one.** The restore cannot tell a
// stand-in from a U+2011 that was in the data, and turned both into "-", so a
// host or a file name holding the character was drawn as a different string
// — one that names nothing when copied, and a lookalike shown as the name it
// imitates. hyphenShield hands such text the identity instead, and that text
// may break at a hyphen, which is the smaller wrong.
const nonBreakingHyphen = string(rune(0x2011))

func shieldHyphens(s string) string { return strings.ReplaceAll(s, "-", nonBreakingHyphen) }
func restoreHyphens(s string) string {
	return strings.ReplaceAll(s, nonBreakingHyphen, "-")
}

// hyphenShield returns the shield and its restore for a render built from
// texts: the substitution when none of them holds the stand-in, and the
// identity for both when one does. All of them, because the restore runs
// over the finished render, where a table's cells are no longer apart.
func hyphenShield(texts ...string) (shield, restore func(string) string) {
	for _, s := range texts {
		if strings.Contains(s, nonBreakingHyphen) {
			return asIs, asIs
		}
	}
	return shieldHyphens, restoreHyphens
}

func asIs(s string) string { return s }

// tokenBreaks are the characters a mid-token break may land after.
//
// This is the same argument shieldHyphens makes, pointed the other way. A
// hyphen is not a break point because every hyphen in this tool is inside an
// identifier somebody may be about to paste; a colon or a slash inside an
// over-long identifier *is* a place a reader can rejoin the halves, because
// the separator is still on the screen at the end of the first line. An IPv6
// address in a tile broke as "2a01:e0a:b23:68c0:14" / "cd:1a1e:1cea:bc2f",
// where "14" and "cd" read as two groups that do not exist; broken after a
// colon there is nothing to guess.
//
// Deliberately NOT ansi.Wordwrap's breakpoints argument, which is where this
// looks like it belongs. A breakpoint there is a break *opportunity* taken as
// soon as the following word would overflow, so ":" wraps
// "https://example.com/abc" to "https:" / "//example.com/abc" — a six-cell
// line and a scheme severed from its URL, which is the URL defect this
// renderer already fought once. Here it applies only to a token the word wrap
// gave up on, so the worst it can produce is the hard break it replaced.
//
// "." is left out on purpose. The commonest long token in this tool's output
// is a dotted identifier — a capability ID, a config key, a filename — and
// breaking `pg.table.dump` after a dot reads as two identifiers the same way
// `--max-uses` read as two flags.
const tokenBreaks = ":/"

// tokenBreakFloor is how much of the budget a separator break must still
// use. Below it the break wastes more line than the mid-token break costs:
// the last "/" in "https://osv.dev/vulnerability/GHSA-29mw-wpgm-hmr9" sits at
// cell 30 of a 40-cell budget and is worth taking, while the "/" in
// "https://" sits at cell 8 and is not — and taking that one is the six-cell
// line above.
func tokenBreakFloor(budget int) int { return budget - budget/4 }

// hardBreakOverlong splits only the lines a word wrap could not fit — a
// single token longer than the whole budget. Everything else is left exactly
// as the word wrap produced it.
func hardBreakOverlong(wrapped string, budget int) []string {
	lines := strings.Split(wrapped, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if cellWidth(line) <= budget {
			out = append(out, line)
			continue
		}
		out = append(out, breakToken(line, budget)...)
	}
	return out
}

// breakToken splits one over-budget token, preferring a separator late in the
// budget and falling back to the hard break that has always finished the job.
//
// A token carrying an escape sequence keeps the hard break. The search below
// is over bytes, and SGR has an ITU colon-separated form (ESC[38:2:r:g:bm)
// that this renderer does not emit today and cannot promise never to — a ":"
// found inside one would be cut in half. The values that reach here are
// URLs, hashes and addresses; the only styling this renderer puts on a value
// is the status/usage grading (prettyKeyValue, prettyRecords), whose
// vocabulary is short words that never reach this function.
func breakToken(line string, budget int) []string {
	if strings.ContainsRune(line, ansiEscape) {
		return strings.Split(ansi.Hardwrap(line, budget, false), "\n")
	}
	// The width of what is left, kept by subtracting each piece cut off it.
	// Measured afresh on every pass, it made one line cost its length times
	// the number of pieces: a value of a megabyte with a separator every
	// sixty characters, which any server rta reads can send, took a minute
	// and a half of CPU to lay out at a terminal.
	var out []string
	left := cellWidth(line)
	for left > budget {
		cut := separatorCut(line, budget)
		if cut == 0 {
			return append(out, strings.Split(ansi.Hardwrap(line, budget, false), "\n")...)
		}
		out = append(out, line[:cut])
		left -= cellWidth(line[:cut])
		line = line[cut:]
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

// separatorCut reports the byte after the last separator that sits inside the
// budget and no earlier than its floor, or 0 when there is none.
//
// Byte indices against a cell budget: a separator is ASCII, and every
// continuation byte of a multi-byte rune is >= 0x80, so no non-ASCII
// character can be mistaken for one — including the U+2011 shieldHyphens has
// already put in place of every "-". The width is the sum of the pieces
// between one separator and the next, each measured once, so a wide rune
// earlier in the token is charged correctly without the prefix being measured
// again from its start at every separator.
func separatorCut(line string, budget int) int {
	cut, floor := 0, tokenBreakFloor(budget)
	width, from := 0, 0
	for i := 0; i < len(line); i++ {
		if !strings.ContainsRune(tokenBreaks, rune(line[i])) {
			continue
		}
		width += cellWidth(line[from : i+1])
		from = i + 1
		switch {
		case width > budget:
			return cut
		case width >= floor:
			cut = i + 1
		}
	}
	return cut
}

const ansiEscape = 0x1b

// cellWidth is what the three functions above measure a line with: a variable
// so a test can count what they measure, which holds them to measuring a line
// once over without timing them.
var cellWidth = ansi.StringWidth

// styles resolves the theme for one render call; color=false collapses
// everything to plain text (pipes, --no-color).
type styles struct {
	color     bool
	width     int  // 0 = natural
	fill      bool // width is a target, not a ceiling
	height    int  // see Options.Height
	screen    bool // see Options.Screen
	glyphs    glyphs
	key       lipgloss.Style
	header    lipgloss.Style
	border    lipgloss.Style
	muted     lipgloss.Style
	faint     lipgloss.Style
	warn      lipgloss.Style
	errBadge  lipgloss.Style
	hintBadge lipgloss.Style
}

func newStyles(noColor bool) styles {
	if noColor {
		return styles{
			glyphs: unicodeGlyphs,
			key:    theme.Plain, header: theme.Plain, border: theme.Plain,
			muted: theme.Plain, faint: theme.Plain, warn: theme.Plain,
			errBadge: theme.Plain, hintBadge: theme.Plain,
		}
	}
	return styles{
		color:     true,
		glyphs:    unicodeGlyphs,
		key:       theme.Key,
		header:    theme.Header,
		border:    theme.Border,
		muted:     theme.Subtle,
		faint:     theme.Faded,
		warn:      theme.WarnText,
		errBadge:  theme.ErrBadge,
		hintBadge: theme.HintBadge,
	}
}

// series is the colour a chart's i-th series is drawn in, and none without
// colour, where the line it is drawn with tells it apart (glyphs.plots).
func (st styles) series(i int) lipgloss.Style {
	if !st.color {
		return theme.Plain
	}
	return theme.Series(i)
}
