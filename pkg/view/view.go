// Package view defines the renderer-agnostic result types returned by
// capabilities. Views carry data and semantic hints only — never ANSI codes,
// colors, or layout. Rendering decisions belong to the host (CLI, TUI, MCP,
// web), which is what lets one capability serve every surface.
//
// Contract rules:
//   - Every View must be expressible as plain text, JSON, and an MCP result.
//   - Tables are paginated at the contract level.
//   - Secrets are marked Redacted by the producer and masked by the host.
package view

import (
	"encoding/json"
	"math"
	"slices"
	"sort"
)

// View is the closed union of result types a capability can return.
//
// A nil View is legal everywhere one is accepted: a handler may return
// (nil, nil) to mean "nothing to show", a Section may carry a title and no
// view, and every renderer skips it rather than treating it as an error. It
// encodes as {"type":"unknown"}, except as the whole answer over MCP, where a
// model is sent an empty text instead.
type View interface{ isView() }

// Text is free-form text, optionally markdown to be rendered by the host.
type Text struct {
	Body     string `json:"body"`
	Markdown bool   `json:"markdown,omitempty"`
	// Syntax names the language Body is written in, by the word a fenced code block
	// is labelled with: "json", "yaml", "diff", "shell". "" for prose, and for
	// anything nobody would label.
	//
	// It says what the text is and not how to draw it. A terminal colours the
	// languages it knows and draws any other as it draws a text with no word, a
	// report fences the text under its label, and a pipe is written the body alone.
	// The word is one lower-case word (SyntaxOK); one that is not does not cross the
	// wire and is a finding of sdktest's.
	//
	// Not beside Markdown, which says the body is prose to lay out: a page about a
	// format is markdown, and a file in it has a syntax.
	Syntax string `json:"syntax,omitempty"`
	// Empty is what a person is told when Body is empty: that a working tree
	// has no uncommitted changes, where the answer is a patch. The rule is
	// Table.Empty's. A text that is the answer — a patch, a PEM block, lines
	// to eval — cannot also carry a sentence about it: `rta git diff >
	// x.patch` on a clean tree wrote "no uncommitted changes" into the file,
	// and -o json handed a script that sentence as the diff.
	Empty string `json:"-"`
	// Warnings is what a reader should know beside the text, as a table
	// carries it (Table.Warnings): a part the text could not include, or,
	// marked Advisory, something about a text that is whole. Never in the
	// body, for Empty's reason: the body is what a pipe writes to a file, so
	// a terminal draws the warnings under it and a pipe is told them apart.
	Warnings []Error `json:"warnings,omitempty"`
}

// Pair is a single key/value entry.
type Pair struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	// Figure names the number in KeyValue.Numbers this line is the sentence
	// of: "mem_percent" beside "79% of 16 GiB". "" for a line that is no one
	// number's. It is how a reader that keeps a page's numbers over time — a
	// dashboard tile drawing how it moved beside the line — knows which line a
	// number belongs to, and how a program reading `-o json` knows which
	// number to read for the line it found; the value is written for a person
	// and says neither.
	//
	// A number's name, so held to its grammar, and dropped with its number:
	// a line that is masked takes the number its figure names with it
	// (Redact), and a figure a plugin sends outside the grammar does not cross
	// the wire. A figure naming no number of the page draws nothing, and
	// sdktest says so.
	Figure string `json:"figure,omitempty"`
	// Status is how the line stands, where the word its text leads with does not say it
	// or says it wrong: GradeFail beside "0 of 3 ready", and GradePlain beside a title that
	// begins with "Fail fast". "" for a line graded by its text (KeyValue.Grade).
	//
	// What a table's cell declares (Status), under the same rule: it wins over the text
	// and is dropped with a value that is masked. Declare it on every line whose text
	// somebody else wrote, since a stranger's title is otherwise graded by the word it
	// opens with.
	Status Grade `json:"status,omitempty"`
	// Syntax names the language Value is written in, where it is a document and not a
	// fact: the body of a response. Text.Syntax's word, under its rule, and dropped
	// with a value that is masked.
	Syntax string `json:"syntax,omitempty"`
}

// KeyValue is a flat set of labelled values (host info, cert summary, ...).
type KeyValue struct {
	Pairs []Pair `json:"pairs"`
	// Redacted lists keys whose values must be masked by every renderer.
	Redacted []string `json:"redacted,omitempty"`
	// Numbers are the page's counts and sizes as numbers, by name, for the two
	// formats a program reads (`-o json`, `-o yaml`) and for an agent over MCP.
	//
	// A pair's value is a sentence written for a person ("16 keys, 11 folders,
	// 2.8 KiB of values") and a script reading it has to take it apart; the
	// numbers are what the sentence was made from, `{"keys": 16, "folders": 11,
	// "value_bytes": 2891}`, so `jq .numbers.keys` is the whole of the work. Every
	// other renderer ignores them: they are a second way to read the page and
	// never a second page, so a name here is a fact the pairs already say.
	//
	// A name is lower case with underscores and says its unit when it has one
	// (`value_bytes`, `file_bytes`): a lower-case letter, then lower-case
	// letters, digits and underscores, at most 64 bytes. Never a number that is
	// masked: a name in Redacted drops its number (Redact), but a number for a
	// value the page does not show at all is the producer's to leave out. A
	// non-finite number cannot be written in JSON, and a name outside that
	// grammar is not a name; both are dropped on the way in from a plugin.
	Numbers map[string]float64 `json:"numbers,omitempty"`
	// Warnings is what the page could not read, or, marked Advisory, what a
	// reader should know about a page that is whole: Table.Warnings, on a
	// record's own page. A page of one record had no place for either, so a
	// value read from a record whose name another record is listed as came
	// back as plainly as any other.
	Warnings []Error `json:"warnings,omitempty"`
}

// ColumnKind is a semantic hint about what a column holds. It selects
// alignment, and for KindStatus and KindUsage the vocabulary a renderer
// grades by.
//
// It never formats a cell. A view carries pre-formatted strings, so a column
// declaring KindBytes still receives whatever its producer put there —
// `1392640` if that is what the producer wrote. pkg/format is the shared
// vocabulary for writing it as `1.3 MiB` instead, and it is the producer's
// job to call it. The first version of this comment said "formatted/aligned",
// which read as a promise the renderer does not keep.
type ColumnKind string

const (
	KindText      ColumnKind = ""
	KindNumber    ColumnKind = "number"
	KindBytes     ColumnKind = "bytes"
	KindPercent   ColumnKind = "percent"
	KindDuration  ColumnKind = "duration"
	KindTimestamp ColumnKind = "timestamp"
	// KindStatus is how each row stands: a cell with the grade its producer declared for
	// it (Status), or the one of the word its text leads with where none was
	// (Table.Grade).
	KindStatus ColumnKind = "status"
	// KindUsage is how much of a capacity is taken, as a percentage, where
	// approaching 100 is approaching a limit: a disk filling, a quota running
	// out, a container nearing the memory ceiling it will be killed at.
	//
	// Separate from KindPercent, rather than a grading rule applied to it,
	// because a percentage does not on its own say which end is the bad one —
	// and most of the ones in this codebase have no bad end at all.
	// fs.usage's Share is a directory's proportion of a total, and one entry
	// holding 95% of a disk is a finding about the shape of the tree, not a
	// problem. sys ps's CPU% passes 100 on a second core. And
	// kube.metrics.pressure's columns are PSI stall time, where a node is in
	// real trouble an order of magnitude below where a disk gets interesting,
	// so grading it against a disk's thresholds would paint a sick node green.
	// A hint that graded every percentage would be wrong about more columns
	// than it was right about, which makes this the one to opt into.
	KindUsage ColumnKind = "usage"
	// KindName is a column of names somebody else chose — an object's key, a
	// file, a store's entry — each drawn as a list of names draws one and
	// valued as the name itself (Name).
	//
	// **Because a drawing is not the name.** A name that does not read as
	// itself is drawn quoted, `"a\nb"` for one holding a line break, so that a
	// person can tell it from the names around it. Read back as the key a row
	// action takes, that spelling named another object or none, and anyone who
	// can write a name can make one spelled that way, for a destructive key on
	// the row to act on. The value is what a row's key and a program read; the
	// text stays the person's.
	KindName ColumnKind = "name"
)

// UsageWarn and UsageBad are the bands a KindUsage column is graded in: below
// warn is comfortable, at or above bad is out of room. Renderers still choose
// what a band looks like — the contract states only where the boundaries are.
//
// They live here, in the contract, rather than in a renderer because two
// unrelated things need them and only one of them renders: `sys disk` says
// "WARN >80%" in a Status column beside its Use%, which is the half of the
// signal that survives a pipe, a --no-color terminal and --output json. Those
// two must agree about the same disk, and the way this codebase has already
// been bitten by that is x509check — a package that exists because `cert` and
// `audit` once disagreed about the same certificate's expiry window.
const (
	UsageWarn = 80.0
	UsageBad  = 90.0
)

// Column describes one table column.
type Column struct {
	Name string     `json:"name"`
	Kind ColumnKind `json:"kind,omitempty"`
	// Priority is how willingly a renderer gives this column up when the table
	// does not fit the width it has. Zero, which is every table written before
	// the field existed, is a column the row cannot be read without; a higher
	// number goes sooner.
	//
	// A renderer with one drawing of a row never gives a zero up: the CLI draws
	// the table a block a row first, every column in it. One that shows a row
	// whole a key away keeps the list a line a row instead, and gives the zeros
	// up too, after every column that declares a number: the TUI's list, whose
	// inspector has every field of the row.
	//
	// The last to go, where it is a short figure, is kept on a wide line beside
	// sentences that are cut for it. They are never owed all of a wide line: one
	// says what it is about cut shorter, and how long is left says nothing once
	// it is off. A column of paths, URLs or ids is not cut for it, and one that is
	// Whole wraps for it.
	//
	// On a tile of a dashboard, a box a third of a screen wide, one that declares a
	// number is let in once every zero is whole beside it, the title with them, and
	// takes nothing from any: the end of a name says more there than a column its table
	// can do without.
	//
	// Never encoded, as Table.Empty is not: it is a hint about a screen's
	// width, and json, yaml, csv and MCP have no width to fit. It was encoded,
	// and every agent read `"priority":2` beside a column's name and kind. It
	// crosses the plugin wire, where a renderer on this side of it uses it.
	Priority int `json:"-"`
	// Role is what this column is to its row, where Kind is what it holds: the
	// one a person reads the row by, or the one a program keys it on. Zero,
	// which is every table written before the field existed, is neither, and
	// the first column names the row exactly as it always did.
	//
	// RoleTitle is the column a row is read by. A renderer fitting a width
	// never gives it up and cuts it last among the long ones, and a row drawn
	// as a block is headed by it. At most one column carries it.
	//
	// RoleID is the cell a program keys a row on, a number, a hash, a ULID. It
	// is drawn muted, shortened in the middle where it must be cut, and it never
	// heads a block: the name is what a person came for and the id follows it.
	// It is given up only by a Priority of its own, so declaring one never makes
	// a column disappear that was there before. A host whose keys act on the row
	// under its cursor may give up a long one sooner: nobody types it there.
	//
	// Not a Kind, because a Kind is encoded and a note's id has to stay a
	// number to sort and align as one; not a negative Priority, because that is
	// a uint32 on the wire and cannot say "id". Never encoded, as Priority is
	// not: json, yaml, csv and MCP have no width to fit and no heading to give,
	// and a role beside every column's name and kind is the clutter that took
	// Priority out of the encodings. It crosses the plugin wire, where a
	// renderer on this side of it uses it.
	Role ColumnRole `json:"-"`
	// Whole asks a renderer never to cut this column's values. Where a table
	// is drawn a row to a line and a value is longer than the width leaves it,
	// the value takes more lines inside its cell, as every value does when a
	// person asks for a table wrapped; the rest of the row stays on its line.
	// Wrapped, or drawn wide, the column is drawn as every other column is.
	//
	// It exists because a value cut with an ellipsis still looks like a value.
	// A generated key with its middle gone reads as a key and copies as a
	// wrong one. A list whose every line is the point, a role's grants, reads
	// as its first item, and the rest are not missing to whoever reads it, they
	// were never there. A sentence whose last word turns its meaning, "tells in
	// rta's views only", reads cut as a rule that tells. Most long values lose
	// detail to a cut while the row still says what it said; these lose what
	// the row says. Declare it there and nowhere else: each Whole column makes
	// a row taller wherever the width is short, which is the cost a row to a
	// line was drawn to avoid.
	//
	// Not a Kind, because a Kind is encoded and says what a value is, and a
	// key, a list and a sentence are all text that sorts and copies as text;
	// not a Role, because a Role is what a column is to its row, a column has
	// one, and the column a row is read by can as well be a sentence that has
	// to be read to its end. A tile ignores it: a tile is a glance, the page it
	// stands for is one key away, and there the column is drawn whole. Never
	// encoded, as Priority and Role are not: json, yaml, csv and MCP never cut
	// a value. It crosses the plugin wire, where a renderer on this side of it
	// uses it.
	Whole bool `json:"-"`
}

// ColumnRole is what a column is to its row. See Column.Role.
type ColumnRole string

const (
	RoleNone  ColumnRole = ""
	RoleTitle ColumnRole = "title"
	RoleID    ColumnRole = "id"
)

// TitleColumn is the column that names a row: the one declared RoleTitle, else
// the first not declared RoleID, else the first. For a table that declares no
// role it is column 0, which is what the row's name has always been.
func (t Table) TitleColumn() int {
	for i, c := range t.Columns {
		if c.Role == RoleTitle {
			return i
		}
	}
	for i, c := range t.Columns {
		if c.Role != RoleID {
			return i
		}
	}
	return 0
}

// DropOrder is the columns a renderer may give up for width, in the order it
// gives them up: the highest Priority first, and among equals the rightmost.
// The title column is never in it, since it is the row's name: column 0 for a
// table that declares no role, and a column 0 that is not the title is as
// droppable as any other.
func (t Table) DropOrder() []int {
	title := t.TitleColumn()
	var order []int
	for i := len(t.Columns) - 1; i >= 0; i-- {
		if i != title && t.Columns[i].Priority > 0 {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(a, b int) bool {
		return t.Columns[order[a]].Priority > t.Columns[order[b]].Priority
	})
	return order
}

// Cursor carries contract-level pagination state.
type Cursor struct {
	Next string `json:"next,omitempty"`
	// Input names the input of the capability that returned this table which
	// takes Next, so whoever is reading the table can be told how to ask for
	// the following page — to pass `after` the value in Next — without
	// knowing the plugin. Empty means the producer did not say, which is every
	// table written before the field existed; a reader then has the cursor
	// and no name for it, as it always had.
	Input string `json:"input,omitempty"`
}

// Table is tabular data. Rows hold pre-formatted cell values; Total reports
// how many rows exist overall (>= len(Rows) when paginated).
//
// A cell with nothing to hold is empty, and so is such a value of a KeyValue.
// What a person sees there is the renderer's, which draws a dash; json, yaml,
// csv and an agent are given it empty.
type Table struct {
	Columns []Column   `json:"columns"`
	Rows    [][]string `json:"rows"`
	// Values are the rows again as a program reads them: row for row and cell
	// for cell with Rows, each cell's value in the spelling its column's kind
	// gives (ValueOK) — a byte count as its digits, a percentage as a number
	// of percent, a duration in seconds, a time in RFC 3339, a status as its
	// Grade — and "" for a cell that has none. A row may have none
	// at all, and so may the table.
	//
	// **Because a cell is written for a person.** `926.4 GiB` and `WARN soon ·
	// Oct 31` are what a screen should say and what no script can compare:
	// `jq 'select(.used > ...)'` had nothing to compare. The kind says what a
	// column is; this is what it holds. Rows stay the cells every surface
	// draws — the TUI, pretty, md — and json and yaml carry these beside them
	// as "values", a number as a number and null for a cell with none
	// (typedValues), while csv writes a cell's value in its place, since csv is
	// read by programs alone — except a status's, whose text says more than its
	// grade. An MCP answer leaves them out: a model reads the cell,
	// and to one they are the table a second time. A producer that never fills
	// them is drawn exactly as before, and encoded with the values its text
	// already is: a status as the grade of the word it leads with, a count written as a
	// number and a time written in RFC 3339 (textValue), so a plugin that fills
	// nothing still hands a program those three.
	//
	// Filled through Add, never by hand: Add keeps them in step with Rows, and
	// a value out of step is a value on the wrong row. Never encoded under its
	// own name; the envelope writes the typed form.
	Values [][]string `json:"-"`
	Total  int        `json:"total,omitempty"`
	// More says the list goes on past its rows and that nobody counted how far:
	// a git log stopped at its limit has seen one commit too many and would
	// have to walk every one to say of how many it is a part. Leave Total at
	// zero beside it, or at what was counted where that is more than the rows
	// sent; a Total of the rows themselves says they are all there are.
	//
	// **A field, because the warning beside such a list is a sentence.** A
	// person reads there that there is more, and nothing else can: a warning
	// is as often about a folder that could not be read, so the surface that
	// asks for more of a list that counted (the TUI's M) had no way to know
	// that this one had any. Set it whenever a list stopped at its limit and
	// Total cannot say so, and keep the warning for what it says besides, which
	// input asks for more. A list that knows where it stopped sets Page as well.
	More bool    `json:"more,omitempty"`
	Page *Cursor `json:"page,omitempty"`
	// Redacted names columns whose cells must be masked by every renderer.
	// Column names rather than indices, so that reordering the columns cannot
	// silently move the protection to the wrong one — and the same spelling
	// KeyValue already uses, because it is the same idea.
	Redacted []string `json:"redacted,omitempty"`
	// Tail says the rows are in time order with the newest last. Every
	// surface prints them in that order — a log ends where things are now
	// and is walked backwards — and a surface that scrolls opens on the last
	// row rather than the first, which for a record is the oldest thing in
	// it. Declared by the view, not inferred from a timestamp column, so a
	// table of expiries in ascending order is not mistaken for a log.
	Tail bool `json:"tail,omitempty"`
	// Warnings carries what the listing could not cover, so that a partial
	// table says it is partial.
	//
	// The same field Sections carries, for the same reason — and it was on
	// Sections alone for long enough that the gap became a class of bug.
	// A page that drops a section at least drops a heading; a table that
	// drops rows leaves nothing behind at all. A directory the walk could
	// not enter, a namespace the credential may not list, a process this
	// user may not read, a schema the grants hide: each one came back as a
	// shorter list, and a shorter list is indistinguishable from the whole
	// of a smaller thing. That is the shape a caller cannot defend against,
	// because there is no error to check and no row to notice missing.
	//
	// Not for a row that is merely absent — a filter matching nothing is an
	// answer. This is for what the reader asked about and the writer could
	// not see.
	//
	// Or, marked Advisory (Error.Advisory), for something a person should
	// know about rows that are all there — a grant listed but bound to a
	// plugin build that no longer answers. A surface heads a table carrying
	// only those as warned about, never as partial.
	Warnings []Error `json:"warnings,omitempty"`
	// Empty is what a person is told in place of the table when it has no
	// rows: that nothing is stored yet and how to add something, that nothing
	// is waiting. Headings with nothing under them read, on a screen, like a
	// listing that failed.
	//
	// Drawn only where the reader is known to be a person: pretty output on
	// a terminal, -o md, and the TUI. Never encoded — json, yaml, csv and MCP
	// see the table alone — and never in pretty output written to a pipe or
	// a file, which is a program's as surely as json is: the sentence
	// redirected into a file is a line somebody's script reads as a row. A
	// listing used to answer "empty" with a Text view instead, which every
	// format carried: `-o json | jq '.rows[]'` met a view with no rows to
	// iterate, and -o csv a shape it refused. A program reads the empty
	// table; the sentence is presentation, the way a column's kind is.
	//
	// Carried across the plugin wire, as a column's kind is, so a plugin's
	// empty table says what would fill it the way a built-in's does. It is
	// not carried by `--server`: the operator channel answers with grants,
	// locks and parked calls, and the reading machine builds the table and
	// its sentence from them with the code its own listing uses.
	Empty string `json:"-"`
}

// ChartKind selects how series are drawn: as lines over a shared axis, as one
// bar each, or as the rows of a grid of shaded cells.
type ChartKind string

const (
	ChartLine ChartKind = "line" // each series is a sequence of points
	ChartBar  ChartKind = "bar"  // each series is one labelled value
	ChartHeat ChartKind = "heat" // each series is a row of cells, shaded by how large each is
)

// Series is one named data series.
//
// For ChartBar, Points holds the single value the bar's length encodes; a
// bar is one labelled quantity by definition, so any further points are
// ignored rather than silently averaged or summed.
//
// For ChartHeat a series is a row: Name is the row's label and Points are its
// cells, left to right, each one shaded by how large it is beside the rest of
// the chart's. A cell at zero or below is a cell of nothing, and one that is not a
// number is blank, as a cell the row does not have is.
//
// For ChartLine a point that is not a number is a gap, which is how a sample that
// was not taken is said: the line stops and starts again after it, and the
// points on either side keep their places and their labels. In json it is null.
type Series struct {
	Name   string    `json:"name"`
	Points []float64 `json:"points"`
}

// MarshalJSON writes a point json has no number for, NaN or an infinity, as
// null. One of them failed the whole answer it was part of.
func (s Series) MarshalJSON() ([]byte, error) {
	points := make([]any, len(s.Points))
	for i, p := range s.Points {
		if !math.IsNaN(p) && !math.IsInf(p, 0) {
			points[i] = p
		}
	}
	return json.Marshal(struct {
		Name   string `json:"name"`
		Points []any  `json:"points"`
	}{s.Name, points})
}

// Chart is numeric data with a drawing hint. Like every view it stays pure
// data: renderers decide glyphs, colors and size.
type Chart struct {
	Kind   ChartKind `json:"kind"`
	Series []Series  `json:"series"`
	// Unit annotates values, e.g. "ms" or "%".
	Unit string `json:"unit,omitempty"`
	// Max, when > 0, fixes the top of the scale — 100 for percentages — so
	// that four idle cores are not drawn at full height, and so two renders
	// of the same metric can be compared to each other. A ChartHeat without
	// one is shaded to its largest cell, so its darkest cell is always the
	// peak, and the same grid of counts looks the same however large they are.
	//
	// It belongs to the chart rather than to each series because that is the
	// only place it can mean anything: the series share one axis. Declared
	// per-series it read as a promise no renderer could keep. The one that
	// existed took the maximum across every series and applied it to all of
	// them, so "this series is a percentage, that one is milliseconds" was
	// expressible, accepted, and silently wrong — and the line path ignored
	// it outright, making the documented guarantee false for half of
	// ChartKind.
	Max float64 `json:"max,omitempty"`
	// Labels names the positions of a ChartLine along its x-axis: Labels[i]
	// names Points[i] of every series, and a line chart with none has no axis
	// along the bottom, because a series is points in order and a count of
	// them looks like time and is not. A day, an hour, a revision: whatever the
	// points were taken at, written the way a person reads it.
	//
	// It belongs to the chart rather than to each series for the reason Max
	// does: the series share one axis, so a name per series would be a promise
	// two of them could break by naming the same column differently, which no
	// renderer could draw. Fewer labels than points leaves the points past the
	// last label unnamed, and a label with no point is ignored. A ChartBar
	// ignores them all, since a bar is named by its series.
	//
	// On a ChartHeat they name the columns, since a cell is at a row and a
	// column: Labels[i] heads Points[i] of every series, and each is written
	// over its column. Labels are the only thing that says which hour or which
	// weekday a cell is, so a heat chart without them is a shade with no
	// address. A row shorter than the longest leaves the rest of its cells
	// blank, and a label past the longest row names nothing and is not drawn.
	Labels []string `json:"labels,omitempty"`
	// Mark points at one cell of a ChartHeat, and nil at none: the hour it is
	// now on a grid of weekdays and hours, which a reader otherwise counts
	// rows and columns to find. The other kinds draw none.
	Mark *Mark `json:"mark,omitempty"`
	// Warnings is what the chart could not plot — a series whose source did
	// not answer — or, marked Advisory, what a reader should know about one
	// that is whole (Table.Warnings).
	Warnings []Error `json:"warnings,omitempty"`
}

// Mark is a cell of a chart and what to call it: Points[Point] of
// Series[Series], both counted from 0, and Label the word its legend gives it,
// "now". One that names no cell the chart has points at nothing.
type Mark struct {
	Series int    `json:"series"`
	Point  int    `json:"point"`
	Label  string `json:"label"`
}

// Node is one node of a Tree.
type Node struct {
	Label    string `json:"label"`
	Detail   string `json:"detail,omitempty"`
	Children []Node `json:"children,omitempty"`
	// Ref is what the node is called by the capability a key opens on it
	// (plugin.ActionNode): a key's whole name, a file's path beneath the tree's
	// root. Empty for a node with nothing to open, such as a folder whose
	// contents are drawn or the line that says what was left out, and a key on
	// a node is offered only where there is one.
	//
	// **Never read back from Label**, which is a drawing: one segment of a path,
	// with a slash after it, quoted where the name would not read as itself. Ref
	// is the name as it is, held to what a KindName column's value is (ValueOK),
	// and dropped by what would clean it (MapStrings) as that value is.
	//
	// Not encoded: the labels down to a node already spell what it is called, and
	// a tree of a thousand objects would send every path twice, to a program or an
	// agent that has no key to press.
	Ref string `json:"-"`
}

// Tree is hierarchical data (schemas, key prefixes, cert chains, ...).
//
// A branch that does not list everything ends in a leaf labelled CutLabel,
// whose Detail says what it left out. That is a line for a screen: json, yaml,
// csv, md and MCP carry it as a warning instead, after the tree's own
// (WithoutCuts).
type Tree struct {
	Roots []Node `json:"roots"`
	// Empty is what a person is told in place of a tree with no roots. The
	// rule is Table.Empty's, for the same reason: a store with nothing in it
	// is a tree with nothing in it to `jq '.roots[]'`, and only a person
	// needs telling in words.
	Empty string `json:"-"`
	// Warnings is what the walk could not cover — a folder it could not
	// enter, a prefix the credential may not list — or, marked Advisory, what
	// a reader should know about a tree that is whole (Table.Warnings). A
	// branch cut short for length says so with its CutLabel leaf instead.
	Warnings []Error `json:"warnings,omitempty"`
}

// Section is one titled part of a composite view.
//
// Title is what a reader sees, and is therefore free to change: rewording a
// heading is UX work, not an API break. ID is what everything else addresses
// the section by — a script pulling one section out of a page, an agent
// citing which section a fact came from. With Title doing both jobs, every
// wording improvement was a silent breaking change for whoever had scripted
// against the old one, and the tension resolved by never improving wording.
//
// ID is optional and Key falls back to Title, so a section pays for
// stability only when it wants it.
type Section struct {
	ID    string `json:"id,omitempty"`
	Title string `json:"title"`
	View  View   `json:"view"`
}

// Key is the stable handle for this section: ID when the producer set one,
// otherwise Title. Machine consumers address sections by Key; renderers
// display Title.
func (s Section) Key() string {
	if s.ID != "" {
		return s.ID
	}
	return s.Title
}

// Sections composes other views into one structured page — the component
// model of this system. A rich detail page is not a bespoke rendering: it is
// an arrangement of the very views individual capabilities already return,
// so `sys overview --detail` is literally sys.host + sys.cpu + sys.mem + …
// assembled. Composites nest, and every renderer walks them recursively.
//
// This is also the shape a component-driven surface consumes: each Section
// maps to one component with a typed payload, which is the seam a future
// component-driven surface plugs into.
type Sections struct {
	Items []Section `json:"items"`
	// Warnings carries what the page could not produce, so that a partial
	// report says it is partial.
	//
	// Dropping a section whose handler failed is the right default — one
	// absent sensor should not cost the reader the six that answered — but
	// it left "this platform has no such sensor" and "this sensor errored"
	// looking identical from outside: both are simply a heading that is not
	// there. Neither a person nor a machine consumer could tell a complete
	// page from a degraded one, and a degraded page that looks complete is
	// how a monitoring check comes back green.
	//
	// A warning about a page that is whole — something a person should know
	// about what it shows rather than a part it could not produce — is
	// marked Advisory (Error.Advisory), and a surface heads the page as
	// warned about rather than as partial.
	Warnings []Error `json:"warnings,omitempty"`
	// Empty is what a person is told in place of a page with no sections:
	// that nothing on this machine has a fix to paste, where the page is the
	// fixes. The rule is Table.Empty's, and so is the reason: a page that
	// answered "nothing here" with a Text view instead changed shape with the
	// state, so `rta audit clients --fix > fix.txt` wrote that sentence into
	// the file, and `jq '.items[]'` met a view with no items to iterate.
	Empty string `json:"-"`
}

func (Text) isView()     {}
func (KeyValue) isView() {}
func (Table) isView()    {}
func (Tree) isView()     {}
func (Chart) isView()    {}
func (Sections) isView() {}

// Mask is the placeholder every renderer substitutes for redacted values.
const Mask = "••••••"

// RevealKey is the key of the pair a view uses to say how to read what it
// masks.
//
// A view that marks a field Redacted withholds a value on purpose, and a
// mask with nothing beside it is a dead end: nobody reading the page can
// tell whether the value is out of reach by design or only out of this
// page. The capability whose answer is that value declares Reveals
// (plugin.Capability.Reveals), and the masked view points at it with a pair
// under this key, worded as the caller on the surface makes the call
// (plugin.Surface.Call): `reveal: rta kv get db-password` at a terminal, the
// kv_get tool and its arguments to an agent. A mask that is permanent — the
// credentials rta itself connects with, which the operator already holds —
// has no such capability, and says so with a reason where it is declared
// (sdktest.Skip).
//
// A pointer, never a switch: nothing here lifts a mask, and the capability it
// names is gated by its own grant like any other.
const RevealKey = "reveal"

// IsRedacted reports whether the given key is marked redacted.
func (kv KeyValue) IsRedacted(key string) bool { return slices.Contains(kv.Redacted, key) }

// IsRedacted reports whether the named column is marked redacted.
func (t Table) IsRedacted(column string) bool { return slices.Contains(t.Redacted, column) }

// Redact returns a copy of v with redacted values masked. It is the single
// enforcement point for the contract's redaction promise — the host masks
// redacted values in TUI, CLI, logs and MCP output alike, so every renderer
// that turns a View into bytes a caller can read must run it first,
// including the MCP bridge, which callers can reach without a human present.
//
// It recurses through Sections. A composite page is assembled from the very
// views other capabilities return, so a KeyValue that masks a field on its
// own must keep masking it once some detail page embeds it — otherwise
// composing a view would quietly strip its protection, and the safest thing
// a producer can do (mark a field Redacted) would be undone by the safest
// thing a consumer can do (reuse an existing view).
//
// KeyValue and Table are the two shapes that can declare a secret, because
// they are the two with a stable name to hang the declaration on: a key, or a
// column. The others deliberately cannot, and the reason is worth stating so
// that "add Redacted to it" is not the reflex when one of them next carries
// something sensitive:
//
//   - Text is a body, not fields. Marking a substring secret would mean the
//     contract carrying offsets or patterns into free prose — the producer is
//     the only party that knows what it wrote, so the producer masks it.
//   - Tree is labelled structure whose node names are paths, hosts and
//     certificate subjects. If a value ever needs masking there, it belongs in
//     a KeyValue or a Table instead; a secret is a field, and a field in a
//     tree is a modelling mistake, not a redaction gap.
//   - Chart is numbers. A number that must not be seen is not a chart.
//   - Image is pixels, and nothing here can say which of them spell a secret.
//     Whoever draws the picture leaves it out, as whoever writes a text does.
func Redact(v View) View {
	switch t := v.(type) {
	case KeyValue:
		if len(t.Redacted) == 0 {
			return v
		}
		pairs := make([]Pair, len(t.Pairs))
		copy(pairs, t.Pairs)
		// A number named for a masked key, or by a masked line's figure, is
		// the value in another form.
		hidden := map[string]bool{}
		for i, p := range pairs {
			if t.IsRedacted(p.Key) {
				pairs[i].Value = Mask
				// The colour of a value is as good as the value (KeyValue.Grade).
				pairs[i].Status, pairs[i].Syntax = "", ""
				if p.Figure != "" {
					hidden[p.Figure] = true
					pairs[i].Figure = ""
				}
			}
		}
		t.Pairs = pairs
		if len(t.Numbers) > 0 {
			numbers := make(map[string]float64, len(t.Numbers))
			for name, n := range t.Numbers {
				if !t.IsRedacted(name) && !hidden[name] {
					numbers[name] = n
				}
			}
			t.Numbers = numbers
		}
		return t
	case Table:
		mask := make([]bool, len(t.Columns))
		for i, c := range t.Columns {
			mask[i] = t.IsRedacted(c.Name)
		}
		rows := make([][]string, len(t.Rows))
		for i, row := range t.Rows {
			// Truncated to the column list here, unconditionally — not left
			// for each renderer to decide on its own. A row longer than
			// Columns is a shape the contract tolerates (a third-party
			// plugin's own row, arriving over pkg/sdk/wire), and a cell past
			// the last column has no name to mask it by — but "cannot be
			// masked" used to mean "written in clear": pretty and md
			// silently dropped the extra cell while csv, json and yaml
			// emitted it verbatim, so whether a redacted value survived
			// depended on which renderer happened to run. Every renderer
			// reads Redact's output, so deciding it once here is the only
			// version of this rule that actually holds everywhere,
			// including MCP.
			n := len(row)
			if n > len(mask) {
				n = len(mask)
			}
			cells := make([]string, n)
			copy(cells, row[:n])
			for j := range cells {
				if mask[j] {
					cells[j] = Mask
				}
			}
			rows[i] = cells
		}
		t.Rows = rows
		// A masked cell's value goes with it: the size of a secret, the time a
		// token was minted, are the secret's to keep as much as its text is.
		// Cut to the columns as the cells are, and to the rows, so a value
		// cannot outlive the cell it stands beside.
		if t.Values != nil {
			values := make([][]string, len(rows))
			for i := range rows {
				if i >= len(t.Values) || t.Values[i] == nil {
					continue
				}
				n := min(len(t.Values[i]), len(rows[i]))
				kept := make([]string, n)
				for j := range kept {
					if !mask[j] {
						kept[j] = t.Values[i][j]
					}
				}
				values[i] = kept
			}
			t.Values = values
		}
		return t
	case Sections:
		items := make([]Section, len(t.Items))
		for i, s := range t.Items {
			if s.View != nil {
				s.View = Redact(s.View)
			}
			items[i] = s
		}
		t.Items = items
		return t
	}
	return v
}
