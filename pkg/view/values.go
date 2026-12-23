package view

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/textclean/glyph"
	"github.com/this-is-tobi/rta/pkg/format"
)

// Cell is one cell of a table row: Text is what a person reads, and Value is
// what a program reads, in the spelling the column's kind gives it (ValueOK),
// or "" for a cell that has none. See Table.Values.
type Cell struct {
	Text  string
	Value string
}

// Add appends one row to t, its values beside it.
//
// The way to fill a table that carries values, because it keeps the two in
// step: Values is row for row and cell for cell with Rows, and a table that
// appended to one and forgot the other would put every value after the gap on
// the wrong row. A row without any value adds none, so a table built only of
// Plain cells carries no Values at all, and is encoded with only what its
// text already holds (typedValues).
//
// A row appended to Rows by hand before it is a row with no values: they are
// padded up to it first. Appended at the end of Values, the value of every row
// added after a hand-appended one landed on the row before it — 3 GiB beside
// a row that held 5.0 GiB — with nothing to say so.
func (t *Table) Add(cells ...Cell) {
	row := make([]string, len(cells))
	var values []string
	for i, c := range cells {
		row[i] = c.Text
		if c.Value != "" {
			if values == nil {
				values = make([]string, len(cells))
			}
			values[i] = c.Value
		}
	}
	if values != nil || t.Values != nil {
		if gap := len(t.Rows) - len(t.Values); gap > 0 {
			t.Values = append(t.Values, make([][]string, gap)...)
		}
		t.Values = append(t.Values, values)
	}
	t.Rows = append(t.Rows, row)
}

// Plain is a cell with no value of its own: a word, a sentence — or a status
// or a count, which the encoder values from its text (typedValues). A name
// somebody else chose is a Name.
func Plain(text string) Cell { return Cell{Text: text} }

// Name is a name somebody else chose — an object's key, a file, a store's
// entry — drawn as a list of names draws one (glyph.Name, which
// plugin.ListedName is): as it is when it reads as itself, quoted where it
// does not. Valued as the name itself, for a KindName column, so that the key
// a row action takes and the name a program reads are the name and never its
// drawing. A name no value can carry (ValueOK) has none and is drawn all the
// same.
func Name(s string) Cell {
	c := Cell{Text: glyph.Name(s)}
	if ValueOK(KindName, s) {
		c.Value = s
	}
	return c
}

// maxName bounds a name's value: the longest path Linux takes (PATH_MAX), and
// four times the longest key S3 takes. A name past it is drawn and has no
// value, as one that is not UTF-8 has none.
const maxName = 4096

// PlainRow is a row of Plain cells, for a table filled through Add whose row
// is text alone: the row that stands in for the ones a limit left out, or a
// member whose figures could not be read. Three plugins carried this loop.
func PlainRow(texts ...string) []Cell {
	cells := make([]Cell, len(texts))
	for i, text := range texts {
		cells[i] = Plain(text)
	}
	return cells
}

// integer is every type a count turns up in: pkg/format's, which Bytes hands
// its count to.
type integer interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64
}

// Bytes is a byte count, shown as pkg/format writes one (1.3 MiB) and valued
// as the count, for a KindBytes column.
func Bytes[T integer](n T) Cell { return Cell{Text: format.Bytes(n), Value: decimal(n)} }

// Size is a byte count shown as text says and valued as the count, for a
// KindBytes column whose text is somebody else's spelling: docker's `1.6GB`,
// kept so a table of images reads beside `docker images`. Bytes is the one
// for a count whose text is rta's to write.
func Size[T integer](text string, n T) Cell { return Cell{Text: text, Value: decimal(n)} }

// Count is a whole number shown as itself, for a KindNumber column.
func Count[T integer](n T) Cell {
	s := decimal(n)
	return Cell{Text: s, Value: s}
}

// Number is a number shown as text says, for a KindNumber, KindPercent or
// KindUsage column — a percentage valued in percent, 72.5 and not 0.725, as
// its column is read. A number that is not finite has no value.
func Number(text string, n float64) Cell { return Cell{Text: text, Value: float(n)} }

// Duration is a length of time shown as text says, valued in seconds, for a
// KindDuration column.
//
// Divided once and not by d.Seconds, which adds the whole seconds to the rest
// and rounds twice: 3.964173s came out as 3.9641729999999997.
func Duration(text string, d time.Duration) Cell {
	return Cell{Text: text, Value: float(float64(d) / float64(time.Second))}
}

// Time is a moment shown as text says, valued as RFC 3339 in UTC, for a
// KindTimestamp column. The zero time has no value, since it is how a moment
// nobody recorded is spelled.
func Time(text string, t time.Time) Cell {
	if t.IsZero() {
		return Cell{Text: text}
	}
	return Cell{Text: text, Value: t.UTC().Format(time.RFC3339Nano)}
}

// Ago is a moment as a list says it, by how far it is: "6m ago" on a screen, and
// the moment itself wherever the table is read later (Dated), for a
// KindTimestamp column. "never" for the zero time.
//
// The way to fill a column of times that is scanned for what is recent. A column
// whose question is when, the end of a certificate or the day of a release, is a
// Date or a Time worded by its producer.
func Ago(t time.Time) Cell { return Time(format.Ago(t), t) }

// Zoneless is a time whose source gives no zone shown as text says, valued as
// the clock it reads with no offset (2026-10-31T14:02:05), for a
// KindTimestamp column: a database's DATETIME or `timestamp without time
// zone`, which say when on a wall clock and not where. t's location is not
// written: a driver hands such a time back in UTC (pgx) or in this machine's
// zone, and either would be a zone the database never gave. The zero time has
// no value.
func Zoneless(text string, t time.Time) Cell {
	if t.IsZero() {
		return Cell{Text: text}
	}
	return Cell{Text: text, Value: t.Format(zonelessLayout)}
}

// Date is a calendar date shown as text says, valued as the day
// (2026-10-31), for a KindTimestamp column: a day, not the instant its
// midnight is in UTC, which is what Time would make of it. The zero date has
// no value.
func Date(text string, t time.Time) Cell {
	if t.IsZero() {
		return Cell{Text: text}
	}
	return Cell{Text: text, Value: t.Format(dateLayout)}
}

// Status is a status shown as text says, valued as the word it grades by, for
// a KindStatus column whose text does not lead with that word: "did not
// answer", which is three, "Init:CrashLoopBackOff", valued
// "crashloopbackoff", or a source's own word for a state, "timed out", valued
// "fail". A status that leads with its word ("WARN soon · Oct 31") needs no
// Status, since the encoder values it as that word already (leadingWord). A
// word outside ValueOK's grammar for a status has no value.
//
// The word is what every renderer grades the cell by, its colour, its place in a
// sorted list and what a tile says is wrong, and the text is what each of them
// writes (Table.GradeWord). It wins over the text, so a word the theme draws plain
// takes the colour off a text that would have had one, and one that names a safety
// class ("write") is drawn as that class is.
func Status(text, word string) Cell {
	if !statusWord.MatchString(word) {
		return Cell{Text: text}
	}
	return Cell{Text: text, Value: word}
}

// CouldNotRead is how a page says one of its facts could not be read, beside
// the ones it could: "could not be read — " and why, or the words alone when
// there is no why to give. The renderer draws a line that leads with those
// words amber (theme.ClassifyStatus), since the answer is partial and the
// page still worth reading, so the wording is what grades it: spelled any
// other way ("couldn't be read"), the partial answer is drawn plain beside the
// green. Thirty-odd lines across rta's overviews and the plugins' wrote it by
// hand.
func CouldNotRead(why string) string {
	if why = strings.TrimSpace(why); why == "" {
		return "could not be read"
	}
	return "could not be read — " + why
}

// leadingWord is the word text leads with, in lower case — "warn" for "WARN
// >80%", "ok" for "ok — 3 pods" — and "" where it leads with anything that is
// not a word: "—", "1/1", "n/a". What a status with no value of its own is
// valued as: the word it grades by, in the shape every status here is written
// in, which is the shape the renderer reads its grade from
// (theme.ClassifyStatus).
//
// The word ends where the renderer ends it, at a space, at a line break or at
// the punctuation a status line puts after its word, and the whole of it has to
// be a word.
// Cut at the first character that is not a letter, n/a would be valued "n"
// and upstream.example.com "upstream": a value made of a fragment, where the
// renderer reads a name and grades nothing.
//
// The stage kubectl puts in front of a pod stuck in an init container comes
// off first, as the renderer takes it off before it grades: Init:CrashLoop
// BackOff is drawn red for its crash loop, and was valued "init", the word
// the ordinary wait Init:0/1 would have. A copy of theme's initStageOf, which
// pkg cannot import, held to it by a test there.
func leadingWord(text string) string {
	if rest, ok := strings.CutPrefix(strings.ToLower(text), "init:"); ok && rest != "" && rest[0] != ' ' {
		text = text[len("init:"):]
	}
	word := text
	if i := strings.IndexAny(text, " \t\r\n,;:()—·"); i >= 0 {
		word = text[:i]
	}
	if word = strings.ToLower(word); !statusWord.MatchString(word) {
		return ""
	}
	return word
}

func decimal[T integer](n T) string {
	if n < 0 {
		return strconv.FormatInt(int64(n), 10)
	}
	return strconv.FormatUint(uint64(n), 10)
}

func float(n float64) string {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return ""
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// number is the JSON number grammar: what a value of a numeric kind is written
// as, so that it can be written into JSON as a number and read back as one.
var number = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

// statusWord is what a status is valued as: the word it grades by, in lower
// case, as theme.ClassifyStatus reads it. A few words are several ("did not
// answer"), so single spaces are allowed between them.
var statusWord = regexp.MustCompile(`^[a-z][a-z0-9_-]*( [a-z0-9_-]+)*$`)

// The two forms a time with no zone is valued in, ISO 8601's local date-time
// and calendar date, beside RFC 3339 for one that has a zone. Read, the first
// takes a fraction of a second or none; written, it keeps what is not zero.
const (
	zonelessLayout = "2006-01-02T15:04:05.999999999"
	dateLayout     = "2006-01-02"
)

// TimeOf is the time a KindTimestamp value names, for a reader that orders or
// compares them, as the TUI's sort does: an RFC 3339 value's instant, and a
// value with no zone, a wall-clock time or a date, read in UTC. That orders a
// column of them by what they say without placing them anywhere; a column
// holds one kind of time, and a time with no zone beside instants falls
// where its clock would be in UTC. False for anything that is not a value.
func TimeOf(value string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, zonelessLayout, dateLayout} {
		if t, err := time.Parse(layout, value); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// ValueOK reports whether value is a well-formed value for a column of kind:
// a JSON number for a count, a size, a percentage or a duration in seconds; a
// time for a timestamp, in RFC 3339 or, for one whose source gives no zone,
// as a wall-clock time or a date with none (TimeOf); a lower-case word for a
// status; and for a name, the name as it is, so long as it is UTF-8 and at
// most maxName bytes. A text column has no values, so nothing is one.
//
// What a value from a plugin is held to (pkg/sdk/wire), since what is written
// here reaches JSON as a number without being quoted: a value that is not one
// would break the document a program parses, not merely be wrong in it. A
// name is written as a string, and is held to UTF-8 because nothing else
// survives the trip: the plugin wire refuses a string that is not, and JSON
// writes U+FFFD in place of each stray byte, which is another name.
func ValueOK(kind ColumnKind, value string) bool {
	if kind == KindName {
		return value != "" && len(value) <= maxName && utf8.ValidString(value)
	}
	if value == "" || len(value) > 64 {
		return false
	}
	switch {
	case kind.numeric():
		return number.MatchString(value)
	case kind == KindTimestamp:
		_, ok := TimeOf(value)
		return ok
	case kind == KindStatus:
		return statusWord.MatchString(value)
	}
	return false
}

// numeric reports whether a column of this kind holds numbers: the kinds whose
// values are written as JSON numbers, a count, a size, a percentage, a share of
// a ceiling or a length of time.
func (k ColumnKind) numeric() bool {
	switch k {
	case KindNumber, KindBytes, KindPercent, KindUsage, KindDuration:
		return true
	}
	return false
}

// Textual reports whether a column of this kind is drawn as text is: plain
// text, or names. What the renderers ask before they give a column the room
// a table has left, wrap it, or head a record with its cell alone, where a
// number, a time or a status is as wide as it will ever be and says nothing
// on its own. Asked as "is it KindText", a column of names was laid out as a
// column of figures.
func (k ColumnKind) Textual() bool { return k == KindText || k == KindName }

// typedValues is t's values as JSON writes them, row for row with Rows and
// column for column: a number as a number, a time, a status and a name as
// strings, and null where a cell has none or its value is not one its column
// takes. A cell its producer gave no value is valued as its text, where the
// text already is one (textValue). Nil for a table with no column of a kind
// and no values, which encodes as it always did.
//
// Written for every other table, values or none: an empty
// list as [] and a row with nothing in it as nulls. Left out where no cell had
// a value, it was left out of an empty list, and `jq '.values[]'` failed on
// the day the list had nothing in it, where `.rows[]` yielded nothing.
func typedValues(t Table) [][]any {
	if len(t.Values) == 0 && !slices.ContainsFunc(t.Columns, func(c Column) bool { return c.Kind != KindText }) {
		return nil
	}
	out := make([][]any, len(t.Rows))
	for i := range t.Rows {
		row := make([]any, len(t.Columns))
		for j, c := range t.Columns {
			value := t.Value(i, j)
			if value == "" {
				continue
			}
			switch c.Kind {
			case KindTimestamp, KindStatus, KindName:
				row[j] = value
			default:
				row[j] = json.Number(value)
			}
		}
		out[i] = row
	}
	return out
}

// Value is the value of the cell at row and col as a program reads it, the one
// json and yaml write for it: its producer's, where that is one its
// column's kind takes, and otherwise the one its text already is (textValue).
// "" for a cell with none, a malformed value of its producer's among them,
// which is none rather than replaced by its text's.
//
// For a reader beside the encoder that orders or compares cells — the TUI's
// sort — so a size sorts by the bytes a program would read, not by its text.
func (t Table) Value(row, col int) string {
	if row < 0 || row >= len(t.Rows) || col < 0 || col >= len(t.Columns) {
		return ""
	}
	kind := t.Columns[col].Kind
	if row < len(t.Values) && col < len(t.Values[row]) && t.Values[row][col] != "" {
		if v := t.Values[row][col]; ValueOK(kind, v) {
			return v
		}
		return ""
	}
	if cells := t.Rows[row]; col < len(cells) {
		if v := textValue(kind, cells[col]); ValueOK(kind, v) {
			return v
		}
	}
	return ""
}

// GradeWord is what the status at row and col is graded by: the word its producer
// declared for it (Status), where that is one a status is valued as, and otherwise
// the cell's text as it is drawn, which is graded by the word it leads with
// (theme.ClassifyStatus). "" for a cell that is not there.
//
// **A declared word wins, whatever the text says and whatever the word is.** A
// producer declares one because the text does not say it: GitHub's "success" is no
// word of rta's, "untrusted" of a page a call read is the state of a plugin, and
// "failed" of a job allowed to fail is not a failure. So a word the theme has no
// colour for ("touched", "idle") is not a reason to fall back on the text: it says the
// cell grades nothing, and the text read instead would be the misreading it was
// declared against.
//
// Not Value, which is the word a program reads: that one is cut from the text where
// none was declared, and is none at all for a text that leads with no word or a
// declared word that is malformed, where a person still sees the text and its colour.
//
// A masked cell is graded by its mask in a table that has yet to be masked as well
// (Redact), since the colour of a word is as good as the word. One that draws nothing
// is graded by nothing: there would be a tile in red with no word on it to say why.
func (t Table) GradeWord(row, col int) string {
	if row < 0 || row >= len(t.Rows) || col < 0 || col >= min(len(t.Columns), len(t.Rows[row])) {
		return ""
	}
	if t.IsRedacted(t.Columns[col].Name) {
		return Mask
	}
	text := t.Rows[row][col]
	if t.Columns[col].Kind != KindStatus || strings.TrimSpace(text) == "" || row >= len(t.Values) || col >= len(t.Values[row]) {
		return text
	}
	if word := t.Values[row][col]; ValueOK(KindStatus, word) {
		return word
	}
	return text
}

// StatusPlain is the word a line or a cell declares when it says no status at all,
// so that a renderer draws it plain whatever its text begins with: the title of
// somebody's issue, a rate, a sentence. Any word the theme has no colour for does the
// same (Table.GradeWord), so one that says what the thing is may stand in its place;
// this is the one that is promised to stay without a colour, and the one the formats a
// program reads leave out of a line (KeyValue.WithoutLayout).
const StatusPlain = "plain"

// GradeWord is what line i is graded by, under the rule Table.GradeWord gives for a
// cell: the word its producer declared for it (Pair.Status), whatever the text says and
// whatever the word is, and otherwise the text, which is graded by the word it leads
// with. The mask for a line that is masked, or is to be, and "" for one that is not
// there. A line that says nothing is graded by nothing.
func (kv KeyValue) GradeWord(i int) string {
	if i < 0 || i >= len(kv.Pairs) {
		return ""
	}
	p := kv.Pairs[i]
	if kv.IsRedacted(p.Key) {
		return Mask
	}
	if strings.TrimSpace(p.Value) != "" && ValueOK(KindStatus, p.Status) {
		return p.Status
	}
	return p.Value
}

// ValueBeside is the value of the cell at row and col written to stand beside
// its text, with its kind's unit, and whether it says more than the text does:
// `48.2 MiB` over `50541363 bytes`, `4m 12s` over `252 s`, `1h ago` over the
// instant in RFC 3339, in UTC as every instant is valued. "" and false for a
// cell with no value, one the text already gives, and a kind that never shows
// one.
//
// For a reader that draws a row whole, where the second line of a cell is the
// exact figure behind the rounded one. A status is left out because its value
// is the word it is graded by, which its colour already says and its text says in
// its own words; a name because its text is how a list draws it and its value what
// a row's action takes, and a quoted spelling beside the raw one is two names where
// there is one.
//
// A text already gives its value where textValue reads it back, and where the
// figure it begins with is the value: `512 B` over 512, `72.4% of the limit`
// over 72.4. `72%` over 72.4 does not, since the text rounds what the value
// keeps, and neither does `1.2k` over 1234.
func (t Table) ValueBeside(row, col int) (string, bool) {
	value := t.Value(row, col)
	if value == "" {
		return "", false
	}
	kind := t.Columns[col].Kind
	text := ""
	if col < len(t.Rows[row]) {
		text = strings.TrimSpace(t.Rows[row][col])
	}
	if text == value || textValue(kind, text) == value {
		return "", false
	}
	var unit string
	switch kind {
	case KindTimestamp, KindNumber:
	case KindBytes:
		unit = " bytes"
	case KindDuration:
		unit = " s"
	case KindPercent, KindUsage:
		unit = "%"
	default:
		return "", false
	}
	if kind != KindTimestamp && beginsWithFigure(text, value) {
		return "", false
	}
	return value + unit, true
}

// openingFigure is the number a text begins with, as a person writes one: its
// digits, a point and the digits after it, and a sign in front.
var openingFigure = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?`)

// beginsWithFigure reports whether text begins with the number value is.
func beginsWithFigure(text, value string) bool {
	figure, err := strconv.ParseFloat(openingFigure.FindString(text), 64)
	if err != nil {
		return false
	}
	n, err := strconv.ParseFloat(value, 64)
	return err == nil && figure == n
}

// textValue is the value a cell's text already is, for a cell whose producer
// gave it none: a status's leading word, a count written as a number, a
// moment written in RFC 3339, in UTC as every instant is valued, and a time
// or a date written with no zone, valued with none.
//
// **Only these three, because only for these is the text the value.** A
// status is graded by the word it leads with on every surface already, a count
// written as a JSON number is that number, and a time written in full says
// what it is: an RFC 3339 time names its own zone, and `2026-10-31 14:02:05`
// or `2026-10-31`, as a database prints a DATETIME or a DATE, says it has
// none. A space between the day and the time is read as the T, the way both
// RFC 3339 and those databases allow, and nothing shorter or looser is read:
// a time written for a person (`Oct 31 14:02`, `14:02 UTC`) is not one. A
// size shown as `926.4 GiB`, a percentage and a length of time are
// rounded or spelled for a person, and reading one back is the guess the
// values exist to replace: only the producer holds what it was made from. So
// a plugin that fills nothing still hands a program its statuses, its counts
// and its times, and fills the rest through the cell helpers; a value it gives
// always wins, and a malformed one is written as none rather than replaced by
// this. The zero time is none, as Time has it.
//
// Never a name's. A list of names holds rows that are not one — `(no
// folder)` for the keys in none, a total — and read from its text, such a
// row was a folder a program was told the store holds. A quoted name would be
// a guess besides: a table that draws its names raw can hold one that only
// looks quoted. A name is valued by its producer, through Name, or not at all.
func textValue(kind ColumnKind, text string) string {
	switch kind {
	case KindStatus:
		return leadingWord(text)
	case KindNumber:
		if number.MatchString(text) {
			return text
		}
	case KindTimestamp:
		if t, err := time.Parse(time.RFC3339Nano, text); err == nil {
			return Time(text, t).Value
		}
		if t, err := time.Parse(zonelessLayout, strings.Replace(text, " ", "T", 1)); err == nil {
			return Zoneless(text, t).Value
		}
		if t, err := time.Parse(dateLayout, text); err == nil {
			return Date(text, t).Value
		}
	}
	return ""
}
