// Package cli renders views for the terminal and for pipes. It owns all
// styling decisions — views themselves carry only data and semantic hints.
package cli

import (
	"encoding/csv"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/goccy/go-yaml"

	"github.com/this-is-tobi/rta/internal/grading"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/internal/textclean/glyph"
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
// table that is the whole view for "". Of a tree, it is the node drawn at that
// place (Mark). The zero mark marks nothing.
//
// A section and not only a row, because a page of several lists has its
// cursor in one of them: a bare row number reached every table a page drew,
// and lit the same row of each.
//
// Item, 1-based, is a section of the page instead, where the person is on its
// heading and on no row of it (Options.Folds).
type RowMark struct {
	Section string
	Row     int
	Item    int
}

// at is the mark for the table in the section keyed key, and the zero mark
// for any other — SortMark.at's rule.
func (r RowMark) at(key string) RowMark {
	if r.Row <= 0 || r.Section != key {
		return RowMark{}
	}
	return r
}

// inSection is the options the table of the section keyed key is drawn with on
// a page. first says it is the first table of its key, the one a host walks and
// sorts by it, and so the one whose marks (Sorted, Highlight) are its own: they
// name no section then, as those of a table that is the whole view name none.
// Any other table is drawn with no mark. The page's lines are not a section's
// to fill (Height). The columns chosen are narrowed to the key the same way
// (ColumnChoice.inSection). A list is kept a grid (KeepGrid) where its rows are
// a host's to walk, which is the same first table.
func (o Options) inSection(key string, first bool) Options {
	inner := o
	inner.Sorted, inner.Highlight = SortMark{}, RowMark{}
	inner.Height, inner.Folds = 0, nil
	inner.KeepGrid = o.KeepGrid && first
	inner.Columns = o.Columns.inSection(key, first)
	if !first {
		return inner
	}
	if inner.Sorted = o.Sorted.at(key); inner.Sorted.Column != "" {
		inner.Sorted.Section = ""
	}
	if inner.Highlight = o.Highlight.at(key); inner.Highlight.Row > 0 {
		inner.Highlight.Section = ""
	}
	return inner
}

// Options configures rendering.
type Options struct {
	Format  Format
	NoColor bool
	// Width, when > 0, constrains pretty output to that many cells: tables
	// shrink, charts adapt, nothing wraps raggedly. 0 means natural width
	// (the terminal wraps). TUI panes always set it.
	Width int
	// Fill draws a line chart across all of Width, however wide that is.
	//
	// It is a host's decision, not a chart's. A pane in a bordered box is drawn
	// at a fixed size whatever the content does, so a chart that stops short of
	// its edge is wasted room. A command writing to a terminal has no such edge:
	// its chart takes the width too, under headings that do, and stops at
	// chartMaxWidth, past which a few points are drawn so far apart that a line
	// is harder to follow and not easier. A table is not filled: a borderless
	// grid has no right edge for the room it does not use to show against, and
	// stretched across it a row is harder to follow.
	Fill bool
	// Wide draws every table at its natural width whatever Width is: every
	// column, the empty ones too, and every value whole, on as long a line as
	// it takes. The terminal is then the one to wrap it, or `less -S` to
	// scroll it: what `kubectl -o wide` and `ps -ww` give. Everything else is
	// still drawn to Width, and the formats that are never fitted to a width
	// (json, yaml, csv, md) are not changed by it.
	Wide bool
	// Wrap lets a value wider than its column wrap inside it, onto as many
	// lines of its row as it takes, a cell's own line breaks kept: the CLI's
	// --no-trunc and the TUI's W. Without it a row is one line, a value too
	// wide for its column is cut by its shape (Shorten), and the lines of a
	// cell are joined on it (glyphs.join); all but a column's that asks to be
	// read whole (view.Column.Whole), which is drawn as Wrap draws every one.
	//
	// One line a row is the default because a listing is read down its rows:
	// a row that wraps pushes the next one down the screen by however many
	// lines its longest value takes, and twelve files at eighty columns took
	// thirty-six lines, a path's second half on a line of its own under each
	// and a rule between them to say it was not a row. A cut value says it
	// was cut with its ellipsis, and the whole of it is a flag or a key away.
	//
	// Wide wins: at its natural width a value has nothing to wrap, and a row
	// is one line. A pipe with no width has nothing to wrap to either, and is
	// drawn at its natural width; there Wrap keeps a cell's own lines, one
	// under the other as every pipe drew them before a row was a line, since
	// that is what the person asked for, and without it a pipe joins them, a
	// row a line for whatever reads it by position.
	Wrap bool
	// Cursor reserves a lead of two cells before every table a drawing holds,
	// where the highlighted row (Highlight) carries a marker, and draws that
	// row's band to the width. Every table and not only the one with the
	// cursor in it, and on every row whether or not it is marked, so a column
	// does not move as the cursor walks the rows or crosses from one table of
	// a page to the next, nor from a table to a tree, whose nodes keep the same
	// lead. A host that walks rows sets it; one that draws once does not, and has
	// the two cells for its columns.
	Cursor bool
	// HiddenHint follows the line under a table that names the columns it left
	// off, and says how to see them: the CLI's "--wide shows all". Empty says
	// nothing, which is a host with no way to show them.
	HiddenHint string
	// Tile fits every table for a tile of a dashboard: a box a third of a screen
	// wide that is read at a glance, where a page is read. It is the same grid
	// under the same rules (Fit) with the changes a glance needs: a table is
	// never drawn as records, which is a block of lines a row in a box that has
	// a handful of lines; only its title is held on to, and the other columns
	// are kept while they fit, the secondary facts going first; a column that
	// says the same in every row of several is there only with cells no other
	// has a use for; a heading may be cut; and nothing names what was left off,
	// since a tile has no key to show it with. Fill, which a line chart tile
	// asks for, never reaches a table.
	//
	// A tile's height is counted in rows, so its host asks for no Wrap and clears
	// view.Column.Whole from what it hands over: the page a tile opens on is where
	// a column that asks to be read whole is drawn whole.
	Tile bool
	// KeepGrid keeps a list of two rows or more a grid where the columns its
	// table cannot do without do not fit side by side, giving them up by one
	// ranking (giveUpRanking) and naming them under it, where a table is
	// otherwise drawn as records. For a host that shows a row whole a key away:
	// a card of fifteen lines a row is a list nobody can compare the rows of,
	// and what it bought, every field on the screen, is the row's own page then.
	// The CLI has no such key, and keeps records.
	//
	// The title, the column the rows are sorted by and the ones a person asked
	// for (ColumnChoice) are still never given up: where those alone do not fit,
	// the table is records. So is a table of one row, which is a record already,
	// and any table but a page's own (inSection), since no row of it is the
	// host's to show.
	KeepGrid bool
	// MaxRows is the most rows of a table a drawing writes, and 0 writes them
	// all: for a host that shows the first of a long list and draws it more than
	// once a frame. Every row is still measured, so that a column is kept and
	// sized as it would be with the whole table drawn, and the first MaxRows
	// are drawn as they would be in it, but none past them is styled, cut or
	// written. What follows the rows, the count and the warnings, is past the cut
	// with them, as it is for a reader who stopped there.
	MaxRows int
	// Columns narrows tables to the columns a person chose, in the order they
	// chose them (ColumnChoice): the CLI's --columns and the TUI's C. nil draws
	// every table as it came.
	//
	// A pointer for Trends' reason: Options stays comparable.
	Columns *ColumnChoice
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
	// Folds draws the sections of a page it names as their heading alone, with what
	// is in them said on it, and marks the heading of every section of the page
	// (TitleRow): for a host with a key to open one, which the CLI is not. nil folds
	// nothing and marks none.
	//
	// A pointer for Trends' reason: Options stays comparable.
	Folds *Folds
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
	// ASCII draws the structure — rules, bars, markers, tree branches, the
	// separators between parts — with ASCII characters only. It is a host's
	// decision, made once where the options are built from what the terminal
	// can display (charset.ASCIIOnly), and never a per-view one. The text a view carries
	// is not rewritten by it (Spell).
	ASCII bool
	// Spell writes every character outside ASCII as JSON spells one, in the text a view
	// carries too, and leaves none in the drawing: for a terminal that reads something
	// other than UTF-8 (charset.Shown), where a character in a value is not one that is
	// drawn wrongly but bytes the terminal acts on.
	//
	// Pretty output alone, and only for a terminal: what goes to a pipe or a file is read by
	// something else, and the formats a program reads are the bytes they always are.
	Spell bool
	// Question draws what stands over a question that a person answers on the line
	// under it: on the rows of a terminal Width cells wide, by the widest count
	// there is for a character, with a mark on every row that carries a line on
	// (textclean.Rows). A value that stands beside its name goes on in its column
	// instead (textclean.Column).
	//
	// And what says the same before the question or after it, the dry run of an answer
	// and its receipt, and a refusal that repeats what was asked about: a person reads
	// them to the same end, and what somebody else wrote is in them too.
	//
	// An answer is read and this is agreed to, and part of it is often somebody
	// else's: the name of a record, a plugin's own words. A text wrapped as an
	// answer is goes on at the edge of the window, where a value with spaces enough
	// in it writes a line that reads as rta's.
	Question bool
	// Trends are the readings a host kept of a page's figures: a dashboard
	// tile's, kept across the runs it makes. A key/value page on a tile draws
	// the latest of them after the line that names the figure, on a screen and
	// where they fit (figuresOf). nil draws none, which is every host that keeps
	// none: the CLI runs once.
	//
	// A pointer, so that Options stays comparable: a result page keys the
	// drawing it keeps on them (tui's keptDrawing), and a map in this struct is
	// a compile error there, or, behind an interface, a panic at run time.
	Trends *Trends
	// Pictures is how the pictures of an answer are drawn. The zero value says each in
	// words, as a pipe, a terminal with no colour and a host that has not decoded any do.
	Pictures Pictures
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
	if opts.Notes != nil {
		opts.Columns.note(opts.Notes, v)
	}
	switch opts.Format {
	case JSON, YAML, CSV, Markdown:
		return renderData(w, v, opts)
	}
	out := profiled(w, opts)
	opts.Pictures = opts.picturesFor(v, out)
	// Drawn whole and then written, with whatever was drawn before a failure,
	// as a render that wrote as it went would have left it.
	drawn, err := Draw(v, opts)
	if opts.Question {
		drawn.Text = textclean.Rows(drawn.Text, opts.Width, opts.ASCII)
	} else {
		drawn.Text = textclean.Held(drawn.Text, opts.Width, opts.ASCII)
	}
	if _, werr := io.WriteString(out, drawn.Text); err == nil {
		err = werr
	}
	return err
}

// renderData writes v in one of the formats a program reads, none of which is
// drawn to a width.
func renderData(w io.Writer, v view.View, opts Options) error {
	// json is the one byte-exact channel; see sanitize.
	if opts.Format != JSON {
		v = sanitize(v)
	}
	// Narrowed once it is masked, so that what is narrowed is the mask
	// (ColumnChoice): each format masks again on its way out, which changes
	// nothing in a view already masked.
	if opts.Columns != nil {
		v = opts.Columns.Project(view.Redact(v))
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
	default:
		return renderMarkdown(w, v)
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
// A key/value view is its pairs, a text view its body and a picture what it is
// (imageTable), the shapes a person would draw them in. Anything else — a tree,
// a chart, a page of sections — is every value it holds under the path
// `-o json` gives it, sorted: complete, and saying what each value is, which no
// column layout invented for one of those shapes would do for all of them.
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
	case view.Image:
		return imageTable(t), nil
	}
	t := view.Table{Columns: []view.Column{{Name: "path"}, {Name: "value"}}}
	if holdsNothing(v) {
		return t, nil
	}
	// A picture in a page is what it is alone (imageTable), and its bytes no more a cell.
	m, err := view.ToMap(view.WithoutImageData(v))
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

// within is the styles for drawing a section of a page, keyed key, under opts:
// the page's recorder, and the section the tables in it are marked as. first says it is
// the first table of its key (Options.inSection).
func (st styles) within(opts Options, key string, first bool) styles {
	in := stylesFor(opts)
	in.rec, in.steered = st.rec, st.steered && first
	in.section = st.sectionOf(key)
	return in
}

// sectionOf is what the section keyed key of the page being drawn is marked as
// (Mark.Section).
func (st styles) sectionOf(key string) string {
	if st.section == "" {
		return key
	}
	return st.section + "/" + key
}

// stylesFor is the styles one pretty render draws with under opts.
func stylesFor(opts Options) styles {
	st := newStyles(opts.NoColor)
	st.width = opts.Width
	st.fill = opts.Fill
	st.height = opts.Height
	st.screen = opts.Screen
	st.ascii = opts.ASCII
	st.glyphs = glyphsFor(opts.ASCII)
	if opts.Question {
		// A line of a box from edge to edge is two rows by the count a question is laid
		// out with, which allows for a terminal that draws it two cells wide.
		st.glyphs.rule = asciiGlyphs.rule
	}
	st.wide = opts.Wide
	st.cursor = opts.Cursor
	st.hint = opts.HiddenHint
	st.tile = opts.Tile
	st.keepGrid = opts.KeepGrid
	st.maxRows = opts.MaxRows
	st.columns = opts.Columns
	st.question = opts.Question
	st.lines = opts.Wrap && !opts.Wide
	st.wrap = st.lines && opts.Width > 0
	return st
}

// wraps reports whether a value of column c wider than its column wraps inside
// it rather than being cut to it: every column under Options.Wrap, and a column
// that asks to be read whole (view.Column.Whole) wherever a value would be cut
// otherwise, which is at a width and short of Options.Wide.
func (st styles) wraps(c view.Column) bool {
	return st.wrap || c.Whole && st.width > 0 && !st.wide
}

// drawnRows is how many of n rows a grid writes: every one, or the bound the
// host asked for (Options.MaxRows).
func (st styles) drawnRows(n int) int {
	if st.maxRows > 0 {
		return min(n, st.maxRows)
	}
	return n
}

// renderPretty draws v with st, which is opts as stylesFor makes it and the
// recorder and section a drawing carries down to its tables (Draw).
func renderPretty(w io.Writer, v view.View, opts Options, st styles) error {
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
		err = prettyTree(w, t, st, opts.Highlight.at("").Row)
	case view.Chart:
		err = prettyChart(w, t, st)
	case view.Sections:
		return prettySections(w, t, st, opts)
	case view.Image:
		return prettyImage(w, t, st, opts.Pictures)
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
//
// The line breaks a body ends with are the data's too, and are dropped on a screen alone.
func prettyText(w io.Writer, t view.Text, st styles, notes io.Writer) error {
	body := strings.TrimRight(t.Body, "\n")
	ends := t.Body[len(body):]
	switch {
	case body == "":
		// Nothing, not a blank line: an empty text is an answer with
		// nothing in it, and `rta git diff > x.patch` on a clean tree is
		// owed an empty file. What a screen is told instead is the
		// sentence beside it (view.Text.Empty).
		if err := drawEmpty(w, t.Empty, st); err != nil {
			return err
		}
	case t.Markdown && st.laidOut() && !st.question:
		if err := prettyMarkdown(w, t.Body, st); err != nil {
			return err
		}
	default:
		drawn, syntax := st.document(body, t.Syntax, st.width)
		if _, err := fmt.Fprintln(w, st.paintCode(st.flow(drawn), drawn, syntax)); err != nil {
			return err
		}
		ends = strings.TrimPrefix(ends, "\n")
	}
	if !st.screen && !t.Markdown {
		if _, err := io.WriteString(w, ends); err != nil {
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

// laidOut reports whether markdown is drawn, its tables in columns and its marks in
// styles, or written as its source. A body that is the whole answer is data in a pipe,
// for the reason prettyText gives: `rta convert text page.html > page.md` is owed a
// markdown file, and was written the drawing of one, its lists under bullets and its
// tables without their rules. In a page it is a part of what a person reads.
func (st styles) laidOut() bool { return st.screen || st.section != "" }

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

// isList reports whether v is drawn as lines a host's cursor walks one by one: the rows
// of a table, or the nodes of a tree.
func isList(v view.View) bool {
	switch v.(type) {
	case view.Table, view.Tree:
		return true
	}
	return false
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
		title, folded := strings.ToUpper(item.Title), opts.Folds.at(i)
		heading := func(w io.Writer, rec *recorder, here bool) error {
			from := rec.line()
			line, steered := st.sectionHeading(title, folded, here), opts.Folds != nil || st.tile
			// A plugin puts what it read in a title, and a terminal that broke a long one by
			// itself began a row with the end of it. A pane cuts its headings instead.
			if !steered && st.width > 0 && measure.Width(title) > st.width {
				line = textclean.Rows(line, st.width, st.ascii)
			}
			_, err := fmt.Fprintln(w, line)
			if steered {
				rec.mark(st.sectionOf(item.Key()), TitleRow, from)
			}
			return err
		}
		if err := heading(w, st.rec, opts.Highlight.Item == i+1); err != nil {
			return err
		}
		if opts.Folds != nil {
			st.rec.keep(part{item: i + 1, rows: 1, draw: func(rec *recorder, _ int) error { return heading(rec, rec, true) }})
		}
		if item.View == nil || folded != nil {
			continue
		}
		// The mark goes to the one list it names, as that list's own: the
		// first table or tree of the section key it names, which is the one a
		// host walks and sorts by that key. A second table under the same key
		// was lit as well, a highlighted row and a sorted heading on a table
		// nothing pointed at.
		first := isList(item.View) && !marked[item.Key()]
		if first {
			marked[item.Key()] = true
		}
		inner := opts.inSection(item.Key(), first)
		if err := renderPretty(w, item.View, inner, st.within(inner, item.Key(), first)); err != nil {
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
	from := st.rec.line()
	for _, e := range warnings {
		line := st.warn.Render("!") + " " + st.muted.Render(e.Code) + "  " + e.Message
		if e.Hint != "" {
			line += st.muted.Render(st.glyphs.dash + e.Hint)
		}
		if _, err := fmt.Fprintln(w, st.goesOn(line, "  ")); err != nil {
			return err
		}
	}
	if st.tile && len(warnings) > 0 {
		st.rec.mark(st.section, WarningsRow, from)
	}
	return nil
}

func prettyKeyValue(w io.Writer, kv view.KeyValue, st styles, trends map[string][]float64) error {
	width := 0
	for _, p := range kv.Pairs {
		width = max(width, measure.Width(p.Key))
	}
	drawnAt, figures := figuresOf(kv, width+2, st, trends)
	for i, p := range kv.Pairs {
		text, syntax := p.Value, p.Syntax
		// A line with no name and no value is a blank one, which a page parts its lines with.
		if strings.TrimSpace(p.Key) != "" {
			text = orNothingHere(text)
		}
		if syntax != "" || p.Status == "" || p.Status == view.GradePlain {
			text, syntax = st.document(text, syntax, st.width-width-2)
		}
		val, document := text, st.paintsCode(syntax, text)
		if st.color && !document && gradedBesideItsName(kv.Grade(i)) {
			verdict, _ := grading.Split(val)
			val = st.paintVerdict(verdict, val, theme.LineStyle(kv, i))
		}
		if NoValue(val) && val != "" {
			val = st.muted.Render(st.glyphs.nothing)
		}
		key, line := st.fieldName().Render(pad(p.Key, width)), "%s  %s\n"
		drawn, beside := figures[i]
		switch {
		case hangsUnderKey(val, width+2, st.width):
			key, line = st.fieldName().Render(p.Key), "%s\n%s\n"
			if st.question {
				val = st.underItsKey(val)
				break
			}
			val = hangIndent + strings.ReplaceAll(val, "\n", "\n"+hangIndent)
		case hasNoRoomBesideKey(val, width+2, st.width):
			key, line = st.fieldName().Render(p.Key), "%s\n%s\n"
			val = st.underItsKey(val)
		case beside:
			// One line that fits with what is drawn after it, so nothing to
			// wrap: figuresOf measured it.
			val = pad(val, drawnAt-width-2-trendGap) + strings.Repeat(" ", trendGap) + drawn
		default:
			val = st.inItsColumn(val, strings.Repeat(" ", width+2))
		}
		if document && !beside {
			val = st.paintCode(val, text, syntax)
		}
		from := st.rec.line()
		if _, err := fmt.Fprintf(w, line, key, val); err != nil {
			return err
		}
		if st.tile {
			st.rec.mark(st.section, i, from)
		}
	}
	return nil
}

// gradedBesideItsName is whether a value drawn beside its name, on a page's
// line or in a record's field, takes a colour for its grade
// (view.KeyValue.Grade, view.Table.Grade). One that is drawn muted does
// not: the name is muted, and grey beside grey reads as two names. A table's
// cell keeps its grey (cellStyle), where a finished row must not be louder than
// its neighbours.
func gradedBesideItsName(g view.Grade) bool {
	return g == view.GradeOK || g == view.GradeWarn || g == view.GradeFail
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
		if measure.Width(line) > beside {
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
	return hangsUnder(val, max(minWrap, width-keyCol), width-len(hangIndent))
}

// hangsUnder reports whether some line of val is wider than the beside cells a
// value has beside its key, and every one of them fits in the under cells it has
// on the lines under it.
func hangsUnder(val string, beside, under int) bool {
	broken := false
	for _, line := range strings.Split(val, "\n") {
		n := measure.Width(line)
		if n > under {
			return false
		}
		broken = broken || n > beside
	}
	return broken
}

func prettyTable(w io.Writer, t view.Table, st styles, highlight int, sorted SortMark) error {
	t.Rows = rowsAsDrawn(t, st)
	plan := fit(t, st, sorted)
	// The sentence an empty table carries is drawn in its place on a screen:
	// headings over nothing read as a listing that failed. See
	// view.Table.Empty. The footer still follows, since an empty listing can
	// still be a partial one.
	if len(t.Rows) == 0 && t.Empty != "" && st.screen {
		if err := drawEmpty(w, t.Empty, st); err != nil {
			return err
		}
		return tableFooter(w, t, st, plan.Hidden)
	}
	var err error
	if plan.Layout == LayoutRecords {
		err = drawRecords(w, t, plan, st, highlight, sorted)
	} else {
		err = drawGrid(w, t, plan, st, highlight, sorted)
	}
	if err != nil {
		return err
	}
	// What follows the rows is past a cut made in them (Options.MaxRows): the
	// count and the warnings are what a reader sees at the end of a list, and
	// one who stopped at its ninth row has not got there.
	if plan.Layout == LayoutGrid && st.drawnRows(len(t.Rows)) < len(t.Rows) {
		return nil
	}
	return tableFooter(w, t, st, plan.Hidden)
}

// drawRecords draws t as records, of the columns plan places in the order it
// places them: the columns it leaves off left out, and the ones a person chose
// in the order they chose them (ColumnChoice).
//
// A grid needs room to be a grid, and below that room it is the wrong shape for
// the same data. Five columns in sixty cells gave each one ten, so an audit
// finding read "advisories : GHSA- qw6h-vgh9- j6wx" down a ten-cell gutter —
// every value present, none of them legible. Records use the whole width for
// one field at a time, which is what a narrow terminal has to give.
func drawRecords(w io.Writer, t view.Table, plan Plan, st styles, highlight int, sorted SortMark) error {
	placed := make([]int, len(plan.Cols))
	for n, c := range plan.Cols {
		placed[n] = c.Index
	}
	t = pick(t, placed)
	headers := make([]string, len(t.Columns))
	rs := recordStyle{highlight: highlight, status: map[int]bool{}, usage: map[int]bool{}}
	for i, c := range t.Columns {
		headers[i] = heading(c, sorted, st.glyphs)
		rs.status[i] = c.Kind == view.KindStatus
		rs.usage[i] = c.Kind == view.KindUsage
	}
	return prettyRecords(w, t, headers, t.Rows, st, rs)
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

// nothingHere is what a cell or a value with nothing in it is drawn as, for a person: in
// a table, on a page and in a report. A blank there is a question, whether the thing has
// none or the listing forgot it.
//
// Drawn, and never what a capability puts in the cell: whoever does writes it into json,
// yaml and csv too, where "" and null are how a program is told, and this is one more
// spelling it has to know, of one column and not of the next. In ASCII it is glyphs.nothing.
const nothingHere = "—"

// orNothingHere is text, or nothingHere where there is none.
func orNothingHere(text string) string {
	if strings.TrimSpace(text) == "" {
		return nothingHere
	}
	return text
}

// NoValue reports whether a cell holds nothing: empty, or what one is drawn as.
func NoValue(cell string) bool {
	cell = strings.TrimSpace(cell)
	return cell == "" || cell == nothingHere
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

// drawEmpty writes an empty result's sentence, on a screen and nowhere else:
// see Options.Screen. Every shape that carries one draws it here, so the rule
// is one condition rather than one per shape.
func drawEmpty(w io.Writer, say string, st styles) error {
	if say == "" || !st.screen {
		return nil
	}
	_, err := fmt.Fprintln(w, st.flow(say))
	return err
}

// tableFooter writes what is said under a table in either layout: the columns
// it left off, how much of the whole the rows are, where the listing
// continues, and what it could not read.
//
// Shared rather than written by each layout, because the record layout
// returned before any of it and printed only the count. A partial listing
// read as partial on a wide terminal and as complete on a narrow one — a
// split pane, a phone over ssh — which is where it is hardest to notice.
//
// The columns left off are one line, those given up for the width and those
// empty in every row alike, since a reader wants to know of both that the
// column exists and is not on the screen, and the host's word for how to see
// them (Options.HiddenHint) is the same for both. A value cut to fit says so
// itself, with its ellipsis, and gets no line here.
func tableFooter(w io.Writer, t view.Table, st styles, hidden []HiddenColumn) error {
	if len(hidden) > 0 {
		names := make([]string, len(hidden))
		for i, h := range hidden {
			names[i] = h.Name
			if h.Empty {
				names[i] += " (empty)"
			}
		}
		line := format.CountOf(len(hidden), "column") + " hidden to fit: " + strings.Join(names, ", ")
		if st.hint != "" {
			line += st.glyphs.dash + st.hint
		}
		// Wrapped to the width, since a pane clips a line where a terminal
		// would wrap it, and what a clip takes is the hint at the line's end.
		for _, l := range strings.Split(st.flow(line), "\n") {
			if _, err := fmt.Fprintln(w, st.muted.Render(l)); err != nil {
				return err
			}
		}
	}
	var footer []string
	if t.Total > len(t.Rows) {
		footer = append(footer, fmt.Sprintf("%d of %s", len(t.Rows), format.CountOf(t.Total, "row")))
	}
	// Not in a tile, whose lines are few and whose rows are the first of a list: that a
	// history goes on past its newest commits is no news there.
	if more := continues(t); more != "" && (!st.tile || more != uncounted) {
		footer = append(footer, more)
	}
	if len(footer) > 0 {
		from := st.rec.line()
		if _, err := fmt.Fprintln(w, st.muted.Render(strings.Join(footer, st.glyphs.join))); err != nil {
			return err
		}
		if st.tile {
			st.rec.mark(st.section, CountRow, from)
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
// next. Total is a count and needs no action; this is an instruction. A list that
// knows there is more and neither how much nor from where (view.Table.More) says that.
func continues(t view.Table) string {
	switch {
	case t.Page != nil && t.Page.Next != "":
		return "more rows after " + t.Page.Next
	case t.More:
		return uncounted
	}
	return ""
}

// uncounted is what a list says of rows it did not send and did not count.
const uncounted = "more rows, not counted"

// chartWidth/chartHeight size a line chart whose host does not (a pane does:
// Options.Fill and Options.Height), and chartMaxWidth is as wide as one is drawn
// on a terminal wider than that, its axis included; barWidth is a bar's.
const (
	chartWidth    = 64
	chartMaxWidth = 160
	chartHeight   = 8
	barWidth      = 30
	barMinWidth   = 8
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
	case view.ChartHeat:
		return prettyHeat(w, c, st)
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
		if v, ok := barValue(s); ok && c.Max <= 0 && v > scale {
			scale = v
		}
		nameWidth = max(nameWidth, measure.Width(s.Name))
	}
	if scale <= 0 {
		scale = 1
	}
	// Label + two gaps + value ("100.0%") share the row with the bar.
	width := plotWidth(st, barWidth, nameWidth+measure.Width(c.Unit)+10)
	for _, s := range c.Series {
		v, known := barValue(s)
		filled := int(min(max(v/scale, 0), 1) * float64(width))
		bar := st.key.Render(strings.Repeat(st.glyphs.full, filled)) +
			st.faint.Render(strings.Repeat(st.glyphs.empty, width-filled))
		label := pad(s.Name, nameWidth)
		value := st.muted.Render(strings.TrimSpace(st.glyphs.dash))
		if known {
			value = withUnit(figure(v, 1), c.Unit)
		}
		if _, err := fmt.Fprintf(w, "%s  %s  %s\n", st.muted.Render(label), bar, value); err != nil {
			return err
		}
	}
	return nil
}

// barValue is the figure a bar is as long as, and false for a series that has
// none.
func barValue(s view.Series) (float64, bool) {
	if len(s.Points) == 0 || math.IsNaN(s.Points[0]) || math.IsInf(s.Points[0], 0) {
		return 0, false
	}
	return s.Points[0], true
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
	return refusalBlock(w, e, "ERROR", *newStyles(opts.NoColor).errBadge, opts)
}

// RenderWarning writes a coded fault the command goes on in spite of, in the block
// RenderError draws and under a badge that does not say the command failed. Meant for
// stderr, and drawn for a person whatever opts.Format is: a warning is beside the
// answer, which is what a program reads.
func RenderWarning(w io.Writer, e *view.Error, opts Options) error {
	return refusalBlock(w, cleanPtr(e), "WARN", *newStyles(opts.NoColor).hintBadge, opts)
}

func refusalBlock(w io.Writer, e *view.Error, says string, style lipgloss.Style, opts Options) error {
	if opts.Spell {
		e = view.MapErrorStrings(e, glyph.ASCII)
	}
	st := newStyles(opts.NoColor)
	st.width = opts.Width
	st.glyphs = glyphsFor(opts.ASCII)
	if st.width > 0 {
		e = view.MapErrorStrings(e, spread)
	}
	w = profiled(w, opts)
	// The hanging indent is measured, not counted out by hand. Every badge
	// carries Padding(0, 1) when there is colour and nothing when there is not
	// (theme.ErrBadge, theme.HintBadge), so a hardcoded 6 was right in a pipe
	// and two cells short on a terminal — which is the half nobody diffs.
	badge := style.Render(says) + " "
	block := func(badge, line string) error {
		if opts.Question {
			line = textclean.Rows(line, opts.Width, opts.ASCII)
		} else {
			line = textclean.Held(wrap(line, st.width, indent(badge)), st.width, opts.ASCII)
		}
		_, err := fmt.Fprintln(w, line)
		return err
	}
	if err := block(badge, badge+st.muted.Render(e.Code)+" "+e.Message); err != nil {
		return err
	}
	if e.Hint != "" {
		hint := st.hintBadge.Render("HINT") + " "
		return block(hint, hint+e.Hint)
	}
	return nil
}

// indent is a run of spaces as wide as s renders.
func indent(s string) string { return strings.Repeat(" ", measure.Width(s)) }

// pad right-fills s to width display cells.
//
// Deliberately not fmt's "%-*s", which was what these columns used and is two
// wrong units at once: the width they were measured with is len(), which
// counts bytes, and fmt pads strings by *runes*. The three agree only for
// ASCII, so a key column stayed straight until somebody's data had an accent
// in it — and a bar chart's series lost the shared baseline that is the only
// thing a bar chart is for.
func pad(s string, width int) string {
	if n := measure.Width(s); n < width {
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
// width <= 0 means "natural width" and breaks no line of s, as does any width
// under minWrap. A line break s has itself is behind cont all the same: a value
// that a stranger wrote began a line in a pipe where the names of rta's own
// fields begin, and one that read "digest  sha256:…" there was a second digest.
// A text has no cont, so a pipe gets that byte for byte. A pipe is handed 0 unless COLUMNS asked for a width by name
// (termWidth), and that is what keeps piped and redirected output
// byte-identical to what it has always been and diffable across machines.
// Once COLUMNS is set a pipe is shaped exactly as a terminal of that width
// would be, a token longer than the budget broken with the rest: the width
// was asked for, and -o json is the channel whose values are never reshaped.
func wrap(s string, width int, cont string) string {
	if width < minWrap {
		return strings.ReplaceAll(s, "\n", "\n"+cont)
	}
	// The floor keeps a wide key column (or a deep tree) from shrinking the
	// text to a three-cell gutter where every break lands mid-word.
	budget := max(minWrap, width-measure.Width(cont))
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
	lines := hardBreakOverlong(measure.Wordwrap(shield(s), budget, ""), budget)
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

// flow is s wrapped to the width with nothing before the rows that carry a line on, or s
// as it is over a question, whose rows are marked where the whole of it is laid out
// (Options.Question).
func (st styles) flow(s string) string {
	if st.question {
		return s
	}
	return wrap(s, st.width, "")
}

// goesOn is line wrapped to the width with cont before the rows that carry it on, or as it
// is over a question, as flow leaves it.
func (st styles) goesOn(line, cont string) string {
	if st.question {
		return line
	}
	return wrap(line, st.width, cont)
}

// inItsColumn is a value that stands behind indent, wrapped to the width with every row
// under its first, by the widest count there is over a question (Options.Question).
func (st styles) inItsColumn(val, indent string) string {
	if st.question {
		return textclean.Column(val, st.width, indent)
	}
	return wrap(val, st.width, indent)
}

// underItsKey is a value on the lines under its key, wrapped.
func (st styles) underItsKey(val string) string {
	if st.question {
		return hangIndent + textclean.Column(val, st.width, hangIndent)
	}
	return hangIndent + strings.ReplaceAll(wrap(val, st.width-len(hangIndent), ""), "\n", "\n"+hangIndent)
}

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
// line above. It does not apply to a "/" that keeps the segment after it whole
// (separatorCut).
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

// breakToken splits one over-budget token at the separators separatorCut
// picks, and where there is none breaks a budget's worth of it hard, the break
// that has always finished the job. What is left after a hard break is looked
// over for separators again, so that a path whose first segment is longer than
// the line is not broken without regard to its slashes to its last character.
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
		return strings.Split(measure.Hardwrap(line, budget, false), "\n")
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
			// The budget's worth: a character that does not fit is not cut in two,
			// and a token that is nothing but one is left to the hard wrap.
			piece := measure.Truncate(line, budget, "")
			if piece == "" || piece == line {
				return append(out, strings.Split(measure.Hardwrap(line, budget, false), "\n")...)
			}
			out = append(out, piece)
			left -= cellWidth(piece)
			line = line[len(piece):]
			continue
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

// separatorCut reports the byte after the separator a token is broken at, or 0
// when it is broken in the middle of a piece instead.
//
// A path is broken between its segments: at the last "/" that sits inside the
// budget, where the segment the break leaves for the next line — what runs from
// that "/" to the next — fits a line of its own. The segment that does not is
// broken inside, as a token with no "/" in it is: at the last separator inside
// the budget that is no earlier than its floor, or hard where there is none.
//
// The floor alone broke `notifications-dispatcher/values.staging-eu.yaml` as
// "notifications-dispatcher/values.stagin" / "g-eu.yaml", because the "/" that
// would have kept the file name whole sat at cell 25 of 38: a name nobody can
// copy from either line, with the separator that would have mended it on the
// first. The "/" of a scheme is never the one taken, for the reason the floor
// exists: "https://" is a line of eight cells and the host under it.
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
	slash := 0
	width, from := 0, 0
	for i := 0; i < len(line); i++ {
		if !strings.ContainsRune(tokenBreaks, rune(line[i])) {
			continue
		}
		width += cellWidth(line[from : i+1])
		from = i + 1
		if width > budget {
			break
		}
		if width >= floor {
			cut = i + 1
		}
		if line[i] == '/' && !opensScheme(line, i) {
			slash = i + 1
		}
	}
	if slash != 0 {
		segment := line[slash:]
		if next := strings.IndexByte(segment, '/'); next >= 0 {
			segment = segment[:next+1]
		}
		if cellWidth(segment) <= budget {
			return slash
		}
	}
	return cut
}

// opensScheme reports whether the "/" at line[i] is one of the two after the
// colon of a scheme.
func opensScheme(line string, i int) bool {
	return (i > 0 && line[i-1] == ':') || (i > 1 && line[i-1] == '/' && line[i-2] == ':')
}

const ansiEscape = 0x1b

// cellWidth is what the three functions above measure a line with: a variable
// so a test can count what they measure, which holds them to measuring a line
// once over without timing them.
var cellWidth = measure.Width

// styles resolves the theme for one render call; color=false collapses
// everything to plain text (pipes, --no-color).
type styles struct {
	color  bool
	width  int    // 0 = natural
	fill   bool   // see Options.Fill
	height int    // see Options.Height
	screen bool   // see Options.Screen
	ascii  bool   // see Options.ASCII
	wide   bool   // see Options.Wide
	cursor bool   // see Options.Cursor
	hint   string // see Options.HiddenHint
	tile   bool   // see Options.Tile
	// question is Options.Question.
	question bool
	// keepGrid is Options.KeepGrid as it reaches the table drawn.
	keepGrid bool
	// steered says a highlight can be on a row of the table drawn: it is the whole
	// view, or the first of its key on the page a host draws (Options.inSection).
	steered bool
	// maxRows is Options.MaxRows, and 0 where no bound was asked for.
	maxRows int
	// columns is Options.Columns as it reaches the table drawn, keyed for it
	// (ColumnChoice.inSection); asked says, by column of the table drawn once
	// it narrowed it, which ones somebody asked for, each of them drawn
	// whatever the width and even empty (fitChosen).
	columns *ColumnChoice
	asked   []bool
	// rec and section are what a table says where it is by (Draw): the writer
	// that counts lines, nil where nobody asked, and the key of the section the
	// table is drawn in, "" for a table that is the whole view.
	rec     *recorder
	section string
	// wrap says a value wider than its column wraps inside it, and does not
	// cut it to one line (cellLines). Options.Wrap, which also says where it is
	// asked for and not done.
	wrap bool
	// lines says a cell keeps its own line breaks rather than having them
	// joined on its row's line (rowsAsDrawn): Options.Wrap short of Wide, at
	// any width, a pipe's too.
	lines bool
	// asWritten says the table is one somebody wrote into a text (forTable), where a cell
	// left empty stays so: what it means is theirs to say, not a listing's.
	asWritten bool
	glyphs    glyphs
	// key is the primary colour, for what stands out in a body: a bar, a tree's
	// root, a code span, a link and the heading a table is sorted by. header is
	// any other heading. The names of a fact and of a section are not held here
	// (fieldName, paneName).
	//
	// Each is the theme's own, by its address: a styles is copied for every cell of a
	// grid, and seven styles held by value were nine tenths of the copy.
	key       *lipgloss.Style
	header    *lipgloss.Style
	muted     *lipgloss.Style
	faint     *lipgloss.Style
	warn      *lipgloss.Style
	errBadge  *lipgloss.Style
	hintBadge *lipgloss.Style
}

func newStyles(noColor bool) styles {
	if noColor {
		return styles{
			glyphs: unicodeGlyphs,
			key:    &theme.Plain, header: &theme.Plain,
			muted: &theme.Plain, faint: &theme.Plain, warn: &theme.Plain,
			errBadge: &theme.Plain, hintBadge: &theme.Plain,
		}
	}
	return styles{
		color:     true,
		glyphs:    unicodeGlyphs,
		key:       &theme.Key,
		header:    &theme.Header,
		muted:     &theme.Subtle,
		faint:     &theme.Faded,
		warn:      &theme.WarnText,
		errBadge:  &theme.ErrBadge,
		hintBadge: &theme.HintBadge,
	}
}

// fieldName is the style of a fact's name, a label of a page or of a record,
// and paneName of the name of a section, a record or a markdown heading; none
// without colour.
//
// Asked for and not held in styles, which every cell of a grid copies on its
// way to being drawn, whether or not it draws one of these.
func (st *styles) fieldName() lipgloss.Style {
	if !st.color {
		return theme.Plain
	}
	return theme.FieldName
}

func (st *styles) paneName() lipgloss.Style {
	if !st.color {
		return theme.Plain
	}
	return theme.PanelTitle
}

// series is the colour a chart's i-th series is drawn in, and none without
// colour, where the line it is drawn with tells it apart (glyphs.plots).
func (st styles) series(i int) lipgloss.Style {
	if !st.color {
		return theme.Plain
	}
	return theme.Series(i)
}
