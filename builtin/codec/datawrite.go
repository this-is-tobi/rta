package codec

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/goccy/go-yaml/token"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/internal/yamlguard"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// sink is where a conversion writes. It takes no more than most: what is
// written can be a thousand times what was read, since an alias is written out
// wherever it stands and the lines of a nested value are indented, so it is held
// to its bound as it grows and not once it is whole.
//
// The first thing to go wrong is kept in err, and nothing is written after it.
type sink struct {
	ctx  context.Context
	most int
	full error // the answer once most is reached
	err  error

	n    int // what was written
	keep int // how much of it is held
	b    strings.Builder

	looked *lookups // shared by every text of one conversion
	spare  []*flattened
}

// firstKept is how much of a text is held before it is known to fit.
const firstKept = 1 << 20

// render is what write writes, or why it could not. A long text is written
// twice, and only counted the first time, so that one that is refused costs no
// more than reading it did, and one that is not is held once: a buffer that
// grows to a size has held it several times over by then.
func render(ctx context.Context, most int, full error, looked *lookups, write func(*sink) error) (string, error) {
	s := &sink{ctx: ctx, most: most, full: full, keep: firstKept, looked: looked}
	if err := write(s); err != nil {
		return "", err
	}
	if s.n > s.keep {
		s = &sink{ctx: ctx, most: most, full: full, keep: s.n, looked: looked}
		s.b.Grow(s.keep)
		if err := write(s); err != nil {
			return "", err
		}
	}
	return s.b.String(), nil
}

// mostWritten is the most the answer to req may be, and the refusal of more:
// what codec.data writes, or what the surface that called takes.
func mostWritten(req plugin.Request, to string) (int, error) {
	if limit := req.ResultLimit(); limit > 0 && limit < maxData {
		return limit, plugin.ResultTooLarge("codec.data", 0, limit)
	}
	return maxData, view.Errorf("codec.data.toobig", "the %s is more than %s, the most codec.data writes",
		to, format.Bytes(maxData)).
		WithHint("convert it in parts; an alias in YAML is written out wherever it stands, and each line of a nested value " +
			"is indented").WithInput("value")
}

// takes reports whether n more bytes may be written, and fails the sink if not.
func (s *sink) takes(n int) bool {
	if s.err == nil && n > s.most-s.n {
		s.err = s.full
	}
	return s.err == nil
}

func (s *sink) text(t string) {
	if !s.takes(len(t)) {
		return
	}
	if s.n += len(t); s.n <= s.keep {
		s.b.WriteString(t)
	}
}

func (s *sink) Write(p []byte) (int, error) {
	if !s.takes(len(p)) {
		return 0, s.err
	}
	if s.n += len(p); s.n <= s.keep {
		s.b.Write(p)
	}
	return len(p), nil
}

const spaces = "                                                                "

// line begins a line that far to the right.
func (s *sink) line(indent int) {
	s.text("\n")
	for ; indent > len(spaces); indent -= len(spaces) {
		s.text(spaces)
	}
	s.text(spaces[:indent])
}

// stopped reports whether there is no use in writing more. Each writer asks at
// every value.
func (s *sink) stopped() bool {
	if s.err == nil {
		s.err = stopped(s.ctx)
	}
	return s.err != nil
}

// flattened is a mapping with what it merges written out.
type flattened struct {
	keys []string
	vals []any

	at     map[string]int // where the value of each key is among won
	won    []any
	placed []bool // which of them have their place among keys

	most int // the most keys it has held
}

// entries is what a mapping holds, in the order it is written: what it merges,
// where the merge keys stand, and its own. A key it has itself wins over one it
// was given, and of two it was given the first does. It is the caller's until it
// calls done.
//
// Nothing of it is kept on the mapping: a few kilobytes of entries that merge one
// long base are megabytes with it written out.
func (s *sink) entries(o *ordered) (keys []string, vals []any, scratch *flattened) {
	if len(o.merges) == 0 {
		return o.keys, o.vals, nil
	}
	f := &flattened{at: map[string]int{}}
	if last := len(s.spare) - 1; last >= 0 {
		f, s.spare = s.spare[last], s.spare[:last]
	}
	s.win(f, o)
	s.place(f, o)
	return f.keys, f.vals, f
}

// done gives back what entries was written out in, for the next one, unless it
// has held far more than it did this time: emptying it costs what it has held.
func (s *sink) done(f *flattened) {
	if f == nil {
		return
	}
	if f.most = max(f.most, len(f.won)); f.most > 8*len(f.won) {
		return
	}
	clear(f.at)
	f.keys, f.vals, f.won, f.placed = f.keys[:0], f.vals[:0], f.won[:0], f.placed[:0]
	s.spare = append(s.spare, f)
}

// win finds the value of each key.
func (s *sink) win(f *flattened, o *ordered) {
	if s.stopped() {
		return
	}
	for i, k := range o.keys {
		if s.err = s.looked.spend(k); s.err != nil {
			return
		}
		if _, has := f.at[k]; !has {
			f.at[k] = len(f.won)
			f.won, f.placed = append(f.won, o.vals[i]), append(f.placed, false)
		}
	}
	for _, m := range o.merges {
		s.win(f, m.from)
	}
}

// place puts each key where it is first met.
func (s *sink) place(f *flattened, o *ordered) {
	if s.stopped() {
		return
	}
	merges := o.merges
	for i := range len(o.keys) + 1 {
		for len(merges) > 0 && merges[0].at == i {
			s.place(f, merges[0].from)
			merges = merges[1:]
		}
		if i == len(o.keys) || s.err != nil {
			return
		}
		k := o.keys[i]
		if s.err = s.looked.spend(k); s.err != nil {
			return
		}
		if at := f.at[k]; !f.placed[at] {
			f.placed[at] = true
			f.keys, f.vals = append(f.keys, k), append(f.vals, f.won[at])
		}
	}
}

func writeData(s *sink, v any, to string, compact, keepFormulas bool) error {
	switch to {
	case "json":
		newJSONWriter(s, compact).value(v, 0)
		if !compact {
			s.text("\n")
		}
	case "ndjson":
		items, ok := v.([]any)
		if !ok {
			items = []any{v}
		}
		w := newJSONWriter(s, true)
		for _, item := range items {
			w.value(item, 0)
			s.text("\n")
		}
	case "yaml":
		(&yamlWriter{sink: s, readsBack: map[string]bool{}}).document(v)
	case "csv":
		return writeCSV(s, v, to, ',', keepFormulas)
	case "tsv":
		return writeCSV(s, v, to, '\t', keepFormulas)
	case toText:
		return writeText(s, v)
	default:
		return fmt.Errorf("%q is not one of %s", to, strings.Join(dataFormats, ", "))
	}
	return s.err
}

type jsonWriter struct {
	*sink
	str     bytes.Buffer
	enc     *json.Encoder
	compact bool
}

func newJSONWriter(s *sink, compact bool) *jsonWriter {
	w := &jsonWriter{sink: s, compact: compact}
	w.enc = json.NewEncoder(&w.str)
	w.enc.SetEscapeHTML(false)
	return w
}

func (w *jsonWriter) string(s string) {
	if !w.takes(len(s)) {
		return
	}
	w.str.Reset()
	_ = w.enc.Encode(s)
	_, _ = w.Write(bytes.TrimSuffix(w.str.Bytes(), []byte("\n")))
}

func (w *jsonWriter) newline(depth int) {
	if !w.compact {
		w.line(2 * depth)
	}
}

func (w *jsonWriter) value(v any, depth int) {
	if w.stopped() {
		return
	}
	switch t := v.(type) {
	case *ordered:
		w.object(t, depth)
	case []any:
		if len(t) == 0 {
			w.text("[]")
			return
		}
		w.text("[")
		for i, item := range t {
			if w.err != nil {
				return
			}
			if i > 0 {
				w.text(",")
			}
			w.newline(depth + 1)
			w.value(item, depth+1)
		}
		w.newline(depth)
		w.text("]")
	case string:
		w.string(t)
	case json.Number:
		w.text(string(t))
	case notFinite:
		w.err = view.Errorf("codec.data.number", "%s is a number JSON does not have", string(t)).
			WithHint("write it as yaml, or give that entry a number JSON holds").WithInput("value")
	case bool:
		w.text(strconv.FormatBool(t))
	case nil:
		w.text("null")
	default:
		w.string(fmt.Sprint(t))
	}
}

func (w *jsonWriter) object(o *ordered, depth int) {
	if o.empty() {
		w.text("{}")
		return
	}
	keys, vals, scratch := w.entries(o)
	defer w.done(scratch)
	w.text("{")
	for i, k := range keys {
		if w.err != nil {
			return
		}
		if i > 0 {
			w.text(",")
		}
		w.newline(depth + 1)
		w.string(k)
		w.text(":")
		if !w.compact {
			w.text(" ")
		}
		w.value(vals[i], depth+1)
	}
	w.newline(depth)
	w.text("}")
}

// yamlWriter writes what the library's encoder would, where that reads back as
// what it was given.
//
// The encoder itself is not used. It indents a nested value once more for each
// level it is inside of, copying the whole of it every time, so a few kilobytes
// a thousand levels deep cost it gigabytes; and it writes a string that holds a
// tab in a way that reads back without it.
type yamlWriter struct {
	*sink
	// readsBack is the answer to unquoted for each long string met, which costs
	// several copies of it to work out, and an alias has it written many times.
	readsBack map[string]bool
}

// document writes v and the end of its last line. The encoder indents a list
// that is all there is as it does one under a key.
func (s *yamlWriter) document(v any) {
	indent := 0
	if _, list := v.([]any); list && nested(v) {
		indent = 2
		s.text("  ")
	}
	s.value(v, indent)
	s.text("\n")
}

// value writes v from where the line stands, and its other lines indented.
func (s *yamlWriter) value(v any, indent int) {
	if s.stopped() {
		return
	}
	switch t := v.(type) {
	case *ordered:
		if t.empty() {
			s.text("{}")
		}
		keys, vals, scratch := s.entries(t)
		defer s.done(scratch)
		for i, k := range keys {
			if s.err != nil {
				return
			}
			if i > 0 {
				s.line(indent)
			}
			s.string(k, false, 0)
			s.text(":")
			if nested(vals[i]) {
				s.line(indent + 2)
			} else {
				s.text(" ")
			}
			s.value(vals[i], indent+2)
		}
	case []any:
		if len(t) == 0 {
			s.text("[]")
		}
		for i, item := range t {
			if s.err != nil {
				return
			}
			if i > 0 {
				s.line(indent)
			}
			s.text("- ")
			s.value(item, indent+2)
		}
	case json.Number:
		s.text(yamlguard.Number(string(t)))
	case notFinite:
		s.text(string(t))
	case string:
		s.string(t, true, max(indent, 2))
	case bool:
		s.text(strconv.FormatBool(t))
	default:
		s.text("null")
	}
}

// nested reports whether v is written on lines of its own.
func nested(v any) bool {
	switch t := v.(type) {
	case *ordered:
		return !t.empty()
	case []any:
		return len(t) > 0
	}
	return false
}

// string writes a string: with no quotes where it reads back so, on the line or,
// where block says there may be one, as a block of lines.
func (s *yamlWriter) string(text string, block bool, indent int) {
	if !s.takes(len(text)) {
		return
	}
	if !utf8.ValidString(text) {
		// A CSV of another encoding: no YAML, and a character of its own to
		// each byte that is none, as JSON has it.
		text = string([]rune(text))
	}
	many := strings.Contains(text, "\n")
	if many && !block || !s.unquoted(text) {
		s.text(strconv.Quote(text))
		return
	}
	if !many {
		s.text(text)
		return
	}
	lines, ended := strings.CutSuffix(text, "\n")
	s.text("|")
	switch {
	case !ended:
		s.text("-")
	case strings.HasSuffix(lines, "\n"):
		s.text("+")
	}
	for l := range strings.SplitSeq(lines, "\n") {
		if s.err != nil {
			return
		}
		if l == "" {
			s.text("\n")
			continue
		}
		s.line(indent)
		s.text(l)
	}
}

func (s *yamlWriter) unquoted(text string) bool {
	if len(text) < 1<<10 {
		return unquoted(text)
	}
	yes, known := s.readsBack[text]
	if !known {
		yes = unquoted(text)
		s.readsBack[text] = yes
	}
	return yes
}

// unquoted reports whether text written with no quotes, on a line or as a
// block, is read as the string it is.
func unquoted(text string) bool {
	if token.IsNeedQuoted(text) || yamlguard.NeedsQuotes(text) || yamlguard.TakenForAnother(text) {
		return false
	}
	switch {
	case text == "?", text == "---", strings.HasPrefix(text, "..."), strings.HasSuffix(text, "<<"):
		return false
	// A block is as far to the right as its first line that is not blank.
	case strings.Trim(text, "\n") == "", strings.HasPrefix(strings.TrimLeft(text, "\n"), " "):
		return false
	}
	return !strings.ContainsFunc(text, notYAML)
}

// notYAML reports what may not be in a YAML text as it is, or is a line break to
// some reader of it. What only looks like nothing, a wide space or the mark that
// joins an emoji, is text, and is written as it was given.
func notYAML(r rune) bool {
	switch {
	case r == '\n':
		return false
	case unicode.IsControl(r), r == 0x2028, r == 0x2029, r == 0xfeff, r == 0xfffe, r == 0xffff:
		return true
	}
	return false
}

// writeText writes one value as it is, and a list of them one a line. What a line
// cannot hold is refused and not written as something else: this is what a script
// takes for the value itself.
func writeText(s *sink, v any) error {
	items, list := v.([]any)
	if !list {
		text, err := asItIs(v)
		if err != nil {
			return err
		}
		s.text(text)
		return s.err
	}
	for i, item := range items {
		if s.stopped() {
			break
		}
		text, err := asItIs(item)
		if err == nil && strings.ContainsAny(text, "\r\n") {
			err = view.Errorf("codec.data.shape", "it is a text of several lines, and text has one item a line").
				WithHint(orJSON).WithInput("to")
		}
		if err != nil {
			err.Message = fmt.Sprintf("item [%d] of the list: %s", i, err.Message)
			return err
		}
		s.text(text)
		s.text("\n")
	}
	return s.err
}

const orJSON = "write it as json, or give the path to one value in it"

// asItIs is a single value with nothing around it.
//
// A text the terminal would be given another way than it is, for a control
// character or a character that reorders the line, is refused: what is printed and
// piped has those taken out, and looks like the value.
func asItIs(v any) (string, *view.Error) {
	text := ""
	switch t := v.(type) {
	case string:
		text = t
	case json.Number:
		return string(t), nil
	case notFinite:
		return string(t), nil
	case bool:
		return strconv.FormatBool(t), nil
	default:
		return "", view.Errorf("codec.data.shape", "a %s is no single text, number or truth value, which is all that text holds", kindOf(v)).
			WithHint(orJSON).WithInput("to")
	}
	if shown := strings.ReplaceAll(text, "\r\n", "\n"); textclean.Terminal(shown) != shown {
		return "", view.Errorf("codec.data.shape", "it holds a control character, which does not print as it is").
			WithHint("write it as json, which spells it out").WithInput("to")
	}
	return text, nil
}

func writeCSV(s *sink, v any, to string, comma rune, keepFormulas bool) error {
	rows, ok := v.([]any)
	if !ok {
		if o, isObj := v.(*ordered); isObj {
			rows = []any{o}
		} else {
			return view.Errorf("codec.data.shape", "CSV and TSV are rows, and this is a single %s", kindOf(v)).
				WithHint("a list of objects, or a list of lists, makes rows").WithInput("to")
		}
	}
	w := &csvWriter{sink: s, out: csv.NewWriter(s), keepFormulas: keepFormulas}
	w.out.Comma = comma
	if len(rows) > 0 {
		if _, lists := rows[0].([]any); lists {
			for i, r := range rows {
				items, ok := r.([]any)
				if !ok {
					return mixed(i)
				}
				if !w.row(len(items), func(j int) any { return items[j] }) {
					return s.err
				}
			}
			return w.end()
		}
	}
	named := &columns{sink: s}
	for i, r := range rows {
		o, ok := r.(*ordered)
		if !ok {
			return mixed(i)
		}
		keys, _, scratch := s.entries(o)
		named.of(o, keys)
		if s.done(scratch); s.stopped() {
			return s.err
		}
	}
	head := &named.head
	// Every row has a cell for every column, so objects that share no key are
	// as many cells as the square of how many they are.
	if len(rows)*len(head.keys) > maxValues {
		return view.Errorf("codec.data.toobig", "the %s would be %d rows of %d columns, and %d cells is the most codec.data writes",
			to, len(rows), len(head.keys), maxValues).
			WithHint("a column is written for every key any object has: convert fewer objects at a time, or objects that " +
				"share their keys, or write ndjson").WithInput("value")
	}
	_ = w.out.Write(head.keys)
	cells := make([]any, len(head.keys))
	for _, r := range rows {
		o := r.(*ordered)
		clear(cells)
		keys, vals, scratch := s.entries(o)
		for i, column := range named.of(o, keys) {
			cells[column] = vals[i]
		}
		if s.done(scratch); !w.row(len(cells), func(j int) any { return cells[j] }) {
			return s.err
		}
	}
	return w.end()
}

// columns are the names of a table of objects: every key any of them has, in the
// order first seen.
type columns struct {
	*sink
	head ordered
	last []string
	at   []int
}

// of is the column of each of a row's keys. Rows that share their names, as all
// those of a CSV do, have them looked up once: a survey has a sentence for each
// name and thousands of rows. The names of a row that merges others are put
// together for it alone, where those of the next will be.
func (c *columns) of(o *ordered, keys []string) []int {
	if len(o.merges) == 0 && len(keys) > 0 && len(keys) == len(c.last) && &keys[0] == &c.last[0] {
		return c.at
	}
	c.at, c.last = c.at[:0], nil
	for _, k := range keys {
		if c.err == nil {
			c.err = c.looked.spend(k)
		}
		if c.err != nil {
			return nil
		}
		at := c.head.find(k)
		if at < 0 {
			at = len(c.head.keys)
			c.head.set(k, nil)
		}
		c.at = append(c.at, at)
	}
	c.last = keys
	return c.at
}

type csvWriter struct {
	*sink
	out          *csv.Writer
	keepFormulas bool
	cells        []string
}

// row writes a row of cells and reports whether there is use in writing
// another. A row is held before it is written, so it is what is left of the
// sink that bounds what its cells may be between them.
func (w *csvWriter) row(columns int, at func(int) any) bool {
	w.cells = w.cells[:0]
	held := 0
	for j := range columns {
		if w.stopped() {
			return false
		}
		cell := w.cell(at(j), held)
		held += len(cell)
		w.cells = append(w.cells, cell)
	}
	_ = w.out.Write(w.cells)
	return w.err == nil
}

func (w *csvWriter) end() error {
	w.out.Flush()
	return w.err
}

// cell is the text of a cell, in a row that holds that much already.
func (w *csvWriter) cell(v any, held int) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		if w.keepFormulas || t == "" || !strings.ContainsRune("=+-@\t\r", rune(t[0])) || !w.takes(held+len(t)) {
			return t
		}
		return "'" + t
	case json.Number:
		return string(t)
	case notFinite:
		return string(t)
	case bool:
		return strconv.FormatBool(t)
	}
	text, err := render(w.ctx, w.most-w.n-held, w.full, w.looked, func(s *sink) error {
		newJSONWriter(s, true).value(v, 0)
		return s.err
	})
	w.err = err
	return text
}

func mixed(i int) *view.Error {
	return view.Errorf("codec.data.shape", "row %d is not the same kind as the first", i+1).
		WithHint("CSV and TSV take a list of objects or a list of lists, not both").WithInput("value")
}

func kindOf(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case json.Number, notFinite:
		return "number"
	case bool:
		return "boolean"
	case nil:
		return "null"
	case []any:
		return "list"
	case *ordered:
		return "mapping"
	}
	return "value"
}
