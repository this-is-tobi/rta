package codec

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"

	"github.com/this-is-tobi/rta/builtin/internal/pipein"
	"github.com/this-is-tobi/rta/internal/yamlguard"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// codec.data converts structured data between the text formats it is passed
// around in. It holds to codec's own line: it reads what the caller hands it,
// an argument or a pipe, and nothing else — no file, no URL — so it stays the
// free read the rest of codec is. A file reaches it through a pipe, which is
// the caller reading it.
//
// What a converter does that a person does not expect is the bug class here,
// so each of these is a refusal or a rule rather than a guess:
//
//   - Key order is kept. Turning a config into JSON and back should not sort
//     it, and a diff of the two should show only the conversion.
//   - Numbers keep their literal: 9007199254740993 stays that, not the float
//     next to it, which is the mistake codec.jwt's reader exists to avoid.
//   - A key given twice is refused, not resolved: two parsers that keep
//     different copies read one document as two, the parser differential
//     codec.jwt names in tokens.
//   - YAML aliases are shared by the parser, so a few hundred bytes can name
//     billions of values ("billion laughs"). Every value is counted as it is
//     converted, against maxValues, and the conversion stops there.
//   - A CSV cell a spreadsheet would run as a formula — one starting with =,
//     +, -, @, a tab or a carriage return — is written with a leading ' unless
//     the caller keeps formulas, which is the usual defence against CSV
//     injection: data that passed through a converter should not execute
//     when someone opens it.

const (
	// maxData is the most a pipe may hand codec.data: a data file, where
	// maxPiped is sized for a token.
	maxData = 64 << 20
	// maxValues bounds the values a conversion visits, aliases expanded.
	maxValues = 2_000_000
	// maxYAMLTokens bounds the words and marks of a YAML value, each of which is
	// hundreds of bytes while it is read.
	maxYAMLTokens = 4_000_000
	// maxDataDepth bounds nesting, where a recursive reader would otherwise be
	// as deep as the document asks: the same for every format as for YAML.
	maxDataDepth = yamlguard.MaxNesting
)

var dataFormats = []string{"json", "yaml", "ndjson", "csv", "tsv"}

func dataCapability(valueField plugin.Field) plugin.Capability {
	return plugin.Capability{
		ID:       "codec.data",
		Summary:  "Convert data between JSON, YAML, NDJSON, CSV and TSV, keeping key order",
		Keywords: []string{"convert", "jsonl"},
		Examples: []plugin.Example{
			{Title: "YAML to JSON", Inputs: map[string]any{"value": "replicas: 3", "to": "json"}},
			{Title: "a JSON array to CSV", Inputs: map[string]any{"value": `[{"id":1,"name":"a"},{"id":2,"name":"b"}]`, "to": "csv"}},
		},
		Description: "Reads JSON, YAML (every document of a stream, as a list when there are several), NDJSON " +
			"(one JSON value a line), CSV or TSV (the first row names the columns, and every cell is text), and " +
			"writes any of them. `from` is told apart between JSON, NDJSON and YAML when left at auto; CSV and " +
			"TSV are named, since almost any text is a CSV.\n\n" +
			"Key order and number literals are kept as written. A key given twice is refused rather than " +
			"resolved, since two readers that keep different copies disagree about what the document says. " +
			"YAML aliases are counted as they expand, so a few lines that name billions of values are refused. " +
			"CSV and TSV take a list of objects (the columns are every key, in the order first seen) or a list " +
			"of lists; a nested value is written as JSON in its cell, and a cell a spreadsheet would run as a " +
			"formula is written with a leading ' unless `keep-formulas` is set.",
		Agent: "`from` auto reads json, ndjson or yaml; name csv or tsv. Refuses duplicate keys and alias bombs; " +
			"formula-like CSV cells get a leading '.",
		Safety: plugin.Read, Idempotent: true,
		NoPreview: true, // a pipe can supply the value, as codec.jwt says
		Inputs: []plugin.Field{valueField,
			{Name: "from", Type: plugin.String, Default: "auto", Options: append([]string{"auto"}, dataFormats...),
				Help: "what the value is"},
			{Name: "to", Type: plugin.String, Default: "json", Options: dataFormats, Help: "the format to write"},
			{Name: "compact", Type: plugin.Bool, Help: "JSON on one line"},
			{Name: "keep-formulas", Type: plugin.Bool,
				Help: "leave CSV cells starting with = + - @ as they are"},
		},
		Run: runData,
	}
}

// ordered is a mapping with the order its keys were written in.
type ordered struct {
	keys []string
	vals map[string]any
}

func newOrdered() *ordered { return &ordered{vals: map[string]any{}} }

func (o *ordered) set(k string, v any) bool {
	if _, dup := o.vals[k]; dup {
		return false
	}
	o.keys = append(o.keys, k)
	o.vals[k] = v
	return true
}

var errTrailing = errors.New("more than one JSON value")

func runData(_ context.Context, req plugin.Request) (view.View, error) {
	text, verr := dataValue(req)
	if verr != nil {
		return nil, verr
	}
	from, to := req.String("from"), req.String("to")
	v, used, err := parseData(text, from)
	if err != nil {
		var verr *view.Error
		if errors.As(err, &verr) {
			return nil, verr
		}
		return nil, view.Errorf("codec.data.invalid", "not valid %s: %v", used, err).WithInput("value")
	}
	out, err := writeData(v, to, req.Bool("compact"), req.Bool("keep-formulas"))
	if err != nil {
		var verr *view.Error
		if errors.As(err, &verr) {
			return nil, verr
		}
		return nil, view.Errorf("codec.data.unwritable", "%v", err).WithInput("to")
	}
	if len(out) > maxData {
		return nil, view.Errorf("codec.data.toobig", "the %s is more than %s", to, format.Bytes(maxData))
	}
	return view.Text{Body: out}, nil
}

// dataValue is the argument, or the pipe read up to maxData.
func dataValue(req plugin.Request) (string, *view.Error) {
	if raw := req.String("value"); raw != "" {
		return raw, nil
	}
	piped, err := pipein.Read(req, maxData)
	switch {
	case errors.Is(err, pipein.ErrTooLarge):
		return "", view.Errorf("codec.data.stdin", "stdin holds more than the %s codec.data reads", format.Bytes(maxData)).
			WithInput("value")
	case err != nil:
		return "", view.Errorf("codec.data.stdin", "reading stdin: %v", err)
	case piped == "":
		hint := "pass it as an argument, or pipe it: `rta codec data --to json < file.yaml`"
		if s := req.Surface(); s == plugin.SurfaceTUI || s == plugin.SurfaceMCP {
			hint = "give it in " + s.InputName("value")
		}
		return "", view.Errorf("codec.data.empty", "no value to convert").WithHint(hint).WithInput("value")
	}
	return piped, nil
}

// parseData reads text as from says, or as what it looks like under auto,
// and returns the format it was read as.
func parseData(text, from string) (any, string, error) {
	text = strings.TrimPrefix(text, "\ufeff")
	switch from {
	case "json":
		v, err := parseJSON(text)
		return v, from, err
	case "ndjson":
		v, err := parseNDJSON(text)
		return v, from, err
	case "yaml":
		v, err := parseYAML(text)
		return v, from, err
	case "csv":
		v, err := parseCSV(text, ',')
		return v, from, err
	case "tsv":
		v, err := parseCSV(text, '\t')
		return v, from, err
	}
	if t := strings.TrimSpace(text); strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		v, err := parseJSON(t)
		if err == nil {
			return v, "json", nil
		}
		if errors.Is(err, errTrailing) {
			if v, nerr := parseNDJSON(t); nerr == nil {
				return v, "ndjson", nil
			}
		}
		// What starts like JSON and is not is far more often broken JSON
		// than YAML flow style; say what JSON's reader said.
		if _, yerr := parseYAML(text); yerr != nil {
			return nil, "json", err
		}
	}
	v, err := parseYAML(text)
	return v, "yaml", err
}

func parseJSON(text string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	v, err := readJSON(dec, 0, "")
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errTrailing
	}
	return v, nil
}

func readJSON(dec *json.Decoder, depth int, at string) (any, error) {
	if depth > maxDataDepth {
		return nil, fmt.Errorf("nested deeper than %d", maxDataDepth)
	}
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			o := newOrdered()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				v, err := readJSON(dec, depth+1, at+"."+k)
				if err != nil {
					return nil, err
				}
				if !o.set(k, v) {
					return nil, duplicate(at + "." + k)
				}
			}
			_, err := dec.Token()
			return o, err
		case '[':
			arr := []any{}
			for dec.More() {
				v, err := readJSON(dec, depth+1, at+"["+strconv.Itoa(len(arr))+"]")
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			_, err := dec.Token()
			return arr, err
		}
	}
	return tok, nil
}

func duplicate(path string) *view.Error {
	return view.Errorf("codec.data.duplicate", "the key %s is given twice", strings.TrimPrefix(path, ".")).
		WithHint("readers disagree about which copy a duplicated key means, so it is refused rather than resolved; " +
			"remove one").WithInput("value")
}

func parseNDJSON(text string) (any, error) {
	arr := []any{}
	for i, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		v, err := parseJSON(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		arr = append(arr, v)
	}
	return arr, nil
}

func parseYAML(text string) (any, error) {
	file, err := yamlguard.ParseWithAliases([]byte(text), maxYAMLTokens)
	if yamlguard.Refused(err) {
		return nil, view.Errorf("codec.data.invalid", "the yaml %v", err).WithInput("value")
	}
	if err != nil {
		return nil, errors.New(yaml.FormatError(err, false, false))
	}
	docs := []any{}
	for _, parsed := range file.Docs {
		// A document with nothing in it, not so much as a null, is what a
		// template that rendered to nothing leaves, and no value.
		if _, directive := parsed.Body.(*ast.DirectiveNode); parsed.Body == nil || directive {
			continue
		}
		var doc any
		if err := yamlguard.NodeToValue(parsed.Body, &doc, yaml.UseOrderedMap()); err != nil {
			return nil, errors.New(yaml.FormatError(err, false, false))
		}
		docs = append(docs, doc)
	}
	budget := maxValues
	var v any
	switch len(docs) {
	case 0:
		return nil, nil
	case 1:
		v = docs[0]
	default:
		v = any(docs)
	}
	return fromYAML(v, &budget, 0)
}

var errTooManyValues = view.Errorf("codec.data.toobig", "the document expands to more than %d values", maxValues).
	WithHint("YAML aliases repeat what they name wherever they appear; a few lines of them can name billions of values")

// fromYAML is a decoded YAML value as the ordered tree every writer takes,
// each value counted against budget as it is visited: aliases are shared by
// the parser and expanded here, which is where a bomb would go off.
func fromYAML(v any, budget *int, depth int) (any, error) {
	*budget--
	if *budget < 0 {
		return nil, errTooManyValues
	}
	if depth > maxDataDepth {
		return nil, fmt.Errorf("nested deeper than %d", maxDataDepth)
	}
	switch t := v.(type) {
	case yaml.MapSlice:
		o := newOrdered()
		for _, item := range t {
			k := yamlKey(item.Key)
			val, err := fromYAML(item.Value, budget, depth+1)
			if err != nil {
				return nil, err
			}
			if !o.set(k, val) {
				return nil, duplicate(k)
			}
		}
		return o, nil
	case []any:
		arr := make([]any, 0, len(t))
		for _, item := range t {
			val, err := fromYAML(item, budget, depth+1)
			if err != nil {
				return nil, err
			}
			arr = append(arr, val)
		}
		return arr, nil
	case nil, string, bool:
		return t, nil
	case int:
		return json.Number(strconv.Itoa(t)), nil
	case int64:
		return json.Number(strconv.FormatInt(t, 10)), nil
	case uint64:
		return json.Number(strconv.FormatUint(t, 10)), nil
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return strconv.FormatFloat(t, 'g', -1, 64), nil
		}
		return json.Number(strconv.FormatFloat(t, 'g', -1, 64)), nil
	case time.Time:
		return t.Format(time.RFC3339Nano), nil
	}
	return fmt.Sprint(v), nil
}

// yamlKey is a YAML key as the string every other format needs: YAML lets
// a key be a number, a boolean or null, and JSON's are strings.
func yamlKey(k any) string {
	switch t := k.(type) {
	case string:
		return t
	case nil:
		return "null"
	}
	return fmt.Sprint(k)
}

func parseCSV(text string, comma rune) (any, error) {
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = comma
	if comma == '\t' {
		r.LazyQuotes = true
	}
	head, err := r.Read()
	if errors.Is(err, io.EOF) {
		return []any{}, nil
	}
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, h := range head {
		if seen[h] {
			return nil, duplicate(h)
		}
		seen[h] = true
	}
	rows := []any{}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, err
		}
		if len(rows) >= maxValues/max(len(head), 1) {
			return nil, errTooManyValues
		}
		o := newOrdered()
		for i, cell := range rec {
			o.set(head[i], cell)
		}
		rows = append(rows, o)
	}
}

// --- writing ---------------------------------------------------------------

func writeData(v any, to string, compact, keepFormulas bool) (string, error) {
	switch to {
	case "json":
		w := newJSONWriter(compact)
		w.value(v, 0)
		if !compact {
			w.buf.WriteByte('\n')
		}
		return w.buf.String(), nil
	case "ndjson":
		var b strings.Builder
		items, ok := v.([]any)
		if !ok {
			items = []any{v}
		}
		for _, item := range items {
			w := newJSONWriter(true)
			w.value(item, 0)
			b.Write(w.buf.Bytes())
			b.WriteByte('\n')
		}
		return b.String(), nil
	case "yaml":
		out, err := yaml.MarshalWithOptions(toYAML(v), yaml.Indent(2), yaml.IndentSequence(true))
		return string(out), err
	case "csv":
		return writeCSV(v, ',', keepFormulas)
	case "tsv":
		return writeCSV(v, '\t', keepFormulas)
	}
	return "", fmt.Errorf("%q is not one of %s", to, strings.Join(dataFormats, ", "))
}

type jsonWriter struct {
	buf     bytes.Buffer
	str     bytes.Buffer
	enc     *json.Encoder
	compact bool
}

func newJSONWriter(compact bool) *jsonWriter {
	w := &jsonWriter{compact: compact}
	w.enc = json.NewEncoder(&w.str)
	w.enc.SetEscapeHTML(false)
	return w
}

func (w *jsonWriter) string(s string) {
	w.str.Reset()
	_ = w.enc.Encode(s)
	w.buf.Write(bytes.TrimSuffix(w.str.Bytes(), []byte("\n")))
}

func (w *jsonWriter) newline(depth int) {
	if w.compact {
		return
	}
	w.buf.WriteByte('\n')
	for range depth {
		w.buf.WriteString("  ")
	}
}

func (w *jsonWriter) value(v any, depth int) {
	switch t := v.(type) {
	case *ordered:
		if len(t.keys) == 0 {
			w.buf.WriteString("{}")
			return
		}
		w.buf.WriteByte('{')
		for i, k := range t.keys {
			if i > 0 {
				w.buf.WriteByte(',')
			}
			w.newline(depth + 1)
			w.string(k)
			w.buf.WriteByte(':')
			if !w.compact {
				w.buf.WriteByte(' ')
			}
			w.value(t.vals[k], depth+1)
		}
		w.newline(depth)
		w.buf.WriteByte('}')
	case []any:
		if len(t) == 0 {
			w.buf.WriteString("[]")
			return
		}
		w.buf.WriteByte('[')
		for i, item := range t {
			if i > 0 {
				w.buf.WriteByte(',')
			}
			w.newline(depth + 1)
			w.value(item, depth+1)
		}
		w.newline(depth)
		w.buf.WriteByte(']')
	case string:
		w.string(t)
	case json.Number:
		w.buf.WriteString(string(t))
	case bool:
		w.buf.WriteString(strconv.FormatBool(t))
	case nil:
		w.buf.WriteString("null")
	default:
		w.string(fmt.Sprint(t))
	}
}

// toYAML is the ordered tree as goccy writes it in order: a MapSlice for each
// mapping, and a number as a number rather than the string json.Number is.
func toYAML(v any) any {
	switch t := v.(type) {
	case *ordered:
		ms := make(yaml.MapSlice, 0, len(t.keys))
		for _, k := range t.keys {
			ms = append(ms, yaml.MapItem{Key: k, Value: toYAML(t.vals[k])})
		}
		return ms
	case []any:
		arr := make([]any, len(t))
		for i, item := range t {
			arr[i] = toYAML(item)
		}
		return arr
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return n
		}
		if n, err := strconv.ParseUint(string(t), 10, 64); err == nil {
			return n
		}
		if f, err := t.Float64(); err == nil {
			return f
		}
		return string(t)
	}
	return v
}

func writeCSV(v any, comma rune, keepFormulas bool) (string, error) {
	rows, ok := v.([]any)
	if !ok {
		if o, isObj := v.(*ordered); isObj {
			rows = []any{o}
		} else {
			return "", view.Errorf("codec.data.shape", "CSV and TSV are rows, and this is a single %s", kindOf(v)).
				WithHint("a list of objects, or a list of lists, makes rows").WithInput("to")
		}
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	w.Comma = comma
	cell := func(x any) string {
		var s string
		switch t := x.(type) {
		case nil:
			return ""
		case string:
			s = t
			if !keepFormulas && s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
				s = "'" + s
			}
			return s
		case json.Number:
			return string(t)
		case bool:
			return strconv.FormatBool(t)
		}
		jw := newJSONWriter(true)
		jw.value(x, 0)
		return jw.buf.String()
	}
	if len(rows) > 0 {
		if _, lists := rows[0].([]any); lists {
			for i, r := range rows {
				items, ok := r.([]any)
				if !ok {
					return "", mixed(i)
				}
				rec := make([]string, len(items))
				for j, item := range items {
					rec[j] = cell(item)
				}
				_ = w.Write(rec)
			}
			w.Flush()
			return b.String(), w.Error()
		}
	}
	var head []string
	index := map[string]bool{}
	for i, r := range rows {
		o, ok := r.(*ordered)
		if !ok {
			return "", mixed(i)
		}
		for _, k := range o.keys {
			if !index[k] {
				index[k] = true
				head = append(head, k)
			}
		}
	}
	_ = w.Write(head)
	for _, r := range rows {
		o := r.(*ordered)
		rec := make([]string, len(head))
		for j, k := range head {
			rec[j] = cell(o.vals[k])
		}
		_ = w.Write(rec)
	}
	w.Flush()
	return b.String(), w.Error()
}

func mixed(i int) *view.Error {
	return view.Errorf("codec.data.shape", "row %d is not the same kind as the first", i+1).
		WithHint("CSV and TSV take a list of objects or a list of lists, not both").WithInput("value")
}

func kindOf(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case json.Number:
		return "number"
	case bool:
		return "boolean"
	case nil:
		return "null"
	}
	return "value"
}
