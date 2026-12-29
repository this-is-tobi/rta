package codec

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/token"

	"github.com/this-is-tobi/rta/internal/yamlguard"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// ordered is a mapping with the order its keys were written in.
//
// A small one is searched, and only a larger one is indexed: a few megabytes
// of text can hold a million of them, and a map in each is many times what the
// text was. One with a long key is indexed from the start, since a search of
// keys that begin alike reads all of them.
type ordered struct {
	keys  []string
	vals  []any
	index map[string]int
	// merges are the mappings it was given by merge keys, which are not among
	// its own keys: a base that a thousand entries merge is held once, and what
	// each of them comes to with it is worked out as it is written (entries).
	merges []merge
}

// merge is a mapping that a merge key names, and stands before the key that is
// at an index of the one it was given to.
type merge struct {
	at   int
	from *ordered
}

const (
	searched = 16
	longKey  = 256
)

func (o *ordered) empty() bool { return len(o.keys) == 0 && len(o.merges) == 0 }

func (o *ordered) find(k string) int {
	if o.index == nil {
		return slices.Index(o.keys, k)
	}
	if i, ok := o.index[k]; ok {
		return i
	}
	return -1
}

func (o *ordered) set(k string, v any) bool {
	if o.find(k) >= 0 {
		return false
	}
	if o.index == nil && (len(o.keys) == searched || len(k) > longKey) {
		o.index = make(map[string]int, 2*searched)
		for i, key := range o.keys {
			o.index[key] = i
		}
	}
	if o.index != nil {
		o.index[k] = len(o.keys)
	}
	o.keys = append(o.keys, k)
	o.vals = append(o.vals, v)
	return true
}

// maxName is how much of a name a sentence repeats. A name is as long as
// whoever wrote it liked, and a refusal is not where it is shown whole.
const maxName = 64

// brief is a name as a sentence repeats it.
func brief(s string) string { return format.Clip(s, maxName) }

// maxLooked is how much of the text of keys one conversion may go through again
// to find them, in bytes. A key is a line of the value once, and named by an
// alias, or merged, it is looked up at every place it is given to.
const maxLooked = 1 << 30

// lookups is how much of maxLooked is left.
type lookups struct{ left int }

func newLookups() *lookups { return &lookups{left: maxLooked} }

func (l *lookups) spend(k string) error {
	if l.left -= len(k); l.left >= 0 {
		return nil
	}
	return view.Errorf("codec.data.toobig", "the value gives the same long keys to so many mappings that finding them is reading "+
		"more than %s, the most codec.data does", format.Bytes(maxLooked)).
		WithHint("shorten the keys, or convert it in parts; an alias (*name) or a merge key (<<) has a mapping's keys looked " +
			"up wherever it stands").WithInput("value")
}

func duplicate(path string) *view.Error {
	return view.Errorf("codec.data.duplicate", "the key %s is given twice", path).
		WithHint("readers disagree about which copy a duplicated key means, so it is refused rather than resolved; " +
			"remove one").WithInput("value")
}

var errTooManyValues = view.Errorf("codec.data.toobig",
	"the value holds more than %d values, the most codec.data converts", maxValues).
	WithHint("convert it in parts; an alias in YAML counts for all it names wherever it stands, so a few lines of them " +
		"can be billions of values").WithInput("value")

func tooDeep(format string) *view.Error {
	return view.Errorf("codec.data.invalid", "the %s nests lists and mappings more than %d deep, the most codec.data reads",
		format, maxDataDepth).
		WithHint("flatten it, or convert the inner part on its own").WithInput("value")
}

// stopped is the answer to a call that was cancelled.
func stopped(ctx context.Context) error {
	if ctx.Err() == nil {
		return nil
	}
	return view.Errorf("codec.data.cancelled", "the conversion was stopped before it was done")
}

// dataReader is one value being read: how many more values it may hold, and the
// way down to where the reader is.
type dataReader struct {
	ctx    context.Context
	values int
	looked *lookups
	at     way
}

// within reads the value at the next step down.
func within[T any](r *dataReader, next step, read func() (T, error)) (T, error) {
	r.at = append(r.at, next)
	v, err := read()
	r.at = r.at[:len(r.at)-1]
	return v, err
}

func (r *dataReader) spend(values int) error {
	if r.values -= values; r.values < 0 {
		return errTooManyValues
	}
	return stopped(r.ctx)
}

var errTrailing = errors.New("more than one JSON value")

// readData reads text as from says, or as what it looks like under auto, and
// returns the format it was read as.
func readData(ctx context.Context, text, from string, yamlTokens int) (any, string, error) {
	text = strings.TrimPrefix(text, "\ufeff")
	read := func(as string) (any, string, error) {
		r := &dataReader{ctx: ctx, values: maxValues, looked: newLookups()}
		var v any
		var err error
		switch as {
		case "json":
			v, err = r.json(text)
		case "ndjson":
			v, err = r.ndjson(text)
		case "csv":
			v, err = r.csv(text, ',')
		case "tsv":
			v, err = r.csv(text, '\t')
		default:
			as = "yaml"
			v, err = r.yaml(text, yamlTokens)
		}
		return v, as, err
	}
	if from != "auto" {
		return read(from)
	}
	if t := strings.TrimSpace(text); strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		v, as, err := read("json")
		// What was refused was read well enough to say why, and reading it as
		// something else would only cost the same again.
		var refused *view.Error
		if err == nil || errors.As(err, &refused) {
			return v, as, err
		}
		if errors.Is(err, errTrailing) {
			if v, as, err := read("ndjson"); err == nil {
				return v, as, nil
			}
		}
		// What starts like JSON and is not is far more often broken JSON
		// than YAML flow style; say what JSON's reader said.
		if v, as, err := read("yaml"); err == nil {
			return v, as, nil
		}
		return nil, as, err
	}
	return read("yaml")
}

func (r *dataReader) json(text string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	v, err := r.jsonValue(dec, 0)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errTrailing
	}
	return v, nil
}

func (r *dataReader) jsonValue(dec *json.Decoder, depth int) (any, error) {
	if err := r.spend(1); err != nil {
		return nil, err
	}
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	open, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	if depth == maxDataDepth {
		return nil, tooDeep("json")
	}
	if open == '{' {
		return r.jsonObject(dec, depth)
	}
	arr := []any{}
	for dec.More() {
		v, err := within(r, step{index: len(arr)}, func() (any, error) { return r.jsonValue(dec, depth+1) })
		if err != nil {
			return nil, err
		}
		arr = append(arr, v)
	}
	_, err = dec.Token()
	return arr, err
}

func (r *dataReader) jsonObject(dec *json.Decoder, depth int) (any, error) {
	o := &ordered{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, _ := tok.(string) // inside an object the decoder yields only string names
		v, err := within(r, step{name: k, index: -1}, func() (any, error) { return r.jsonValue(dec, depth+1) })
		if err != nil {
			return nil, err
		}
		if !o.set(k, v) {
			return nil, duplicate(r.at.path(brief(k)))
		}
	}
	_, err := dec.Token()
	return o, err
}

func (r *dataReader) ndjson(text string) (any, error) {
	arr := []any{}
	number := 0
	for line := range strings.SplitSeq(text, "\n") {
		number++
		if strings.TrimSpace(line) == "" {
			continue
		}
		v, err := r.json(line)
		var refused *view.Error
		if errors.As(err, &refused) {
			return nil, err
		}
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", number, err)
		}
		arr = append(arr, v)
	}
	return arr, nil
}

func (r *dataReader) csv(text string, comma rune) (any, error) {
	in := csv.NewReader(strings.NewReader(text))
	in.Comma = comma
	in.LazyQuotes = comma == '\t'
	names, err := in.Read()
	if errors.Is(err, io.EOF) {
		return []any{}, nil
	}
	if err != nil {
		return nil, err
	}
	head := &ordered{}
	for _, name := range names {
		if !head.set(name, nil) {
			return nil, duplicate(brief(name))
		}
	}
	in.ReuseRecord = true
	rows := []any{}
	for {
		rec, err := in.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, err
		}
		if err := r.spend(len(rec)); err != nil {
			return nil, err
		}
		cells := make([]any, len(rec))
		for i, cell := range rec {
			cells[i] = cell
		}
		// Every row has the names of the first one, and the reader refuses a
		// row that is longer or shorter.
		rows = append(rows, &ordered{keys: head.keys, vals: cells, index: head.index})
	}
}

// yaml reads every document of a stream, as a list when there are several.
//
// From the syntax tree, and not through the library's decoder, which expands
// what it reads before anybody can count it: a merge key (`<<`) copies a
// mapping into another, and one that merges ten of the last, which merged ten
// of the one before, is a billion entries in a dozen lines.
func (r *dataReader) yaml(text string, tokens int) (any, error) {
	file, err := yamlguard.ParseWithAliases([]byte(text), tokens)
	if errors.Is(err, yamlguard.ErrTokens) {
		return nil, view.Errorf("codec.data.toobig", "the yaml %v", err).
			WithHint("convert it in parts, or hand it over as JSON, which takes far less to read").WithInput("value")
	}
	if yamlguard.Refused(err) {
		return nil, view.Errorf("codec.data.invalid", "the yaml %v", err).WithInput("value")
	}
	if err != nil {
		return nil, err
	}
	y := &yamlReader{dataReader: r, anchors: map[string]*expanded{}}
	docs := []any{}
	for _, doc := range file.Docs {
		// A document with nothing in it, not so much as a null, is what a
		// template that rendered to nothing leaves, and no value.
		if _, directive := doc.Body.(*ast.DirectiveNode); doc.Body == nil || directive {
			continue
		}
		v, err := y.value(doc.Body, 0)
		if err != nil {
			return nil, err
		}
		docs = append(docs, v.value)
	}
	switch len(docs) {
	case 0:
		return nil, nil
	case 1:
		return docs[0], nil
	}
	return docs, nil
}

// yamlReader is a YAML document being read. What an anchor names is read once
// and shared by every alias to it, so what is held is no larger than the text;
// each alias is counted for all it names, which is what writing it will cost.
type yamlReader struct {
	*dataReader
	anchors map[string]*expanded // nil for one whose value is being read
}

// expanded is a value, how many values it is with every alias in it written
// out, and how many lists and mappings deep it is.
type expanded struct {
	value         any
	values, depth int
}

func (e *expanded) add(v expanded) {
	e.values += v.values
	e.depth = max(e.depth, v.depth+1)
}

// value reads node, which stands inside depth lists and mappings.
func (y *yamlReader) value(node ast.Node, depth int) (expanded, error) {
	switch n := node.(type) {
	case *ast.AnchorNode:
		return y.anchored(n.Name.GetToken().Value, n.Value, depth)
	case *ast.AliasNode:
		return y.alias(n, depth)
	case *ast.TagNode:
		return y.tagged(n, depth)
	case *ast.MappingKeyNode:
		return y.value(n.Value, depth)
	case *ast.SequenceNode:
		return y.list(n, depth)
	case *ast.MappingNode:
		return y.mapping(n.Values, depth)
	case *ast.MappingValueNode:
		return y.mapping([]*ast.MappingValueNode{n}, depth)
	case *ast.LiteralNode:
		return expanded{value: n.Value.Value, values: 1}, y.spend(1)
	case ast.ScalarNode:
		if number, ok := yamlLiteral(n.GetToken()); ok {
			return expanded{value: number, values: 1}, y.spend(1)
		}
		return expanded{value: yamlScalar(n.GetValue()), values: 1}, y.spend(1)
	}
	return expanded{values: 1}, y.spend(1)
}

func (y *yamlReader) anchored(name string, node ast.Node, depth int) (expanded, error) {
	y.anchors[name] = nil
	v, err := y.value(node, depth)
	y.anchors[name] = &v
	return v, err
}

func (y *yamlReader) alias(n *ast.AliasNode, depth int) (expanded, error) {
	name, line := n.Value.GetToken().Value, n.Value.GetToken().Position.Line
	v, known := y.anchors[name]
	switch {
	case !known:
		return expanded{}, fmt.Errorf("line %d: the alias *%s names an anchor nothing before it has", line, brief(name))
	case v == nil:
		return expanded{}, fmt.Errorf("line %d: the alias *%s is inside the value it names, which would have no end", line, brief(name))
	case depth+v.depth > maxDataDepth:
		return expanded{}, tooDeep("yaml")
	}
	return *v, y.spend(v.values)
}

// tagged reads a value with a tag. A tag that names a type is the library's to
// apply, to a single value; on a list or a mapping it changes nothing.
func (y *yamlReader) tagged(n *ast.TagNode, depth int) (expanded, error) {
	switch inner := n.Value.(type) {
	case *ast.AnchorNode:
		// The anchor names the value with its tag.
		of := *n
		of.Value = inner.Value
		return y.anchored(inner.Name.GetToken().Value, &of, depth)
	case *ast.AliasNode, *ast.TagNode:
		return y.value(inner, depth)
	case ast.ScalarNode:
		v, err := yamlTagged(n, inner)
		if err != nil {
			return expanded{}, err
		}
		return expanded{value: v, values: 1}, y.spend(1)
	}
	return y.value(n.Value, depth)
}

// yamlTagged is a single value as the type its tag names.
//
// The library goes by the value it has made of the text by then, so to it
// `!!str 1.10` is the string 1.1; a number that Go has none for is the nearest one
// that it has; and of base64 it gives what it read up to the first mark that is
// none. These four are read from the text.
func yamlTagged(n *ast.TagNode, inner ast.ScalarNode) (any, error) {
	text, tag := yamlText(inner), token.ReservedTagKeyword(n.Start.Value)
	if n.Directive != nil {
		// `!!` is another's here, and names a type nobody knows.
		tag = ""
	}
	switch tag {
	case token.StringTag:
		return text, nil
	case token.IntegerTag, token.FloatTag:
		number := yamlNumeral(cmp.Or(text, "0"))
		if n, ok := number.(json.Number); number == nil || tag == token.IntegerTag && (!ok || strings.ContainsAny(string(n), ".eE")) {
			return nil, fmt.Errorf("line %d: a value tagged %s is no such number", inner.GetToken().Position.Line, tag)
		}
		return number, nil
	case token.BinaryTag:
		data := strings.Join(strings.Fields(text), "")
		if _, err := base64.StdEncoding.DecodeString(data); err != nil {
			return text, nil //nolint:nilerr // what is no base64 is shown as it is written, and not as the part of it that decodes
		}
		return data, nil
	}
	var v any
	if err := yamlguard.NodeToValue(n, &v, yaml.UseOrderedMap()); err != nil {
		return nil, err
	}
	return yamlScalar(v), nil
}

func (y *yamlReader) list(n *ast.SequenceNode, depth int) (expanded, error) {
	if depth == maxDataDepth {
		return expanded{}, tooDeep("yaml")
	}
	if err := y.spend(1); err != nil {
		return expanded{}, err
	}
	arr := make([]any, 0, len(n.Values))
	of := expanded{values: 1, depth: 1}
	for i, item := range n.Values {
		v, err := within(y.dataReader, step{index: i}, func() (expanded, error) { return y.value(item, depth+1) })
		if err != nil {
			return expanded{}, err
		}
		of.add(v)
		arr = append(arr, v.value)
	}
	of.value = arr
	return of, nil
}

// mapping reads the entries of a mapping. A merge key gives it the entries of
// another, which are counted here and looked at when they are written.
func (y *yamlReader) mapping(entries []*ast.MappingValueNode, depth int) (expanded, error) {
	if depth == maxDataDepth {
		return expanded{}, tooDeep("yaml")
	}
	if err := y.spend(1); err != nil {
		return expanded{}, err
	}
	o := &ordered{}
	of := expanded{value: o, values: 1, depth: 1}
	for _, entry := range entries {
		merge := entry.Key.IsMergeKey()
		k := "<<"
		if !merge {
			var err error
			if k, err = y.key(entry.Key, depth); err != nil {
				return expanded{}, err
			}
		}
		v, err := within(y.dataReader, step{name: k, index: -1}, func() (expanded, error) { return y.value(entry.Value, depth+1) })
		if err != nil {
			return expanded{}, err
		}
		of.add(v)
		if merge {
			if err := y.merge(o, v.value); err != nil {
				return expanded{}, err
			}
			continue
		}
		if err := y.looked.spend(k); err != nil {
			return expanded{}, err
		}
		if !o.set(k, v.value) {
			return expanded{}, duplicate(y.at.path(brief(k)))
		}
	}
	return of, nil
}

// merge gives o what a merge key names: a mapping, or a list of them.
func (y *yamlReader) merge(o *ordered, v any) error {
	from, ok := v.([]any)
	if !ok {
		from = []any{v}
	}
	for _, item := range from {
		m, ok := item.(*ordered)
		if !ok {
			return fmt.Errorf("the merge key %s is given a %s, and takes a mapping or a list of them", y.at.path("<<"), kindOf(item))
		}
		if !m.empty() {
			o.merges = append(o.merges, merge{at: len(o.keys), from: m})
		}
	}
	return nil
}

// key is a YAML key as the string every other format needs: YAML lets a key be
// a number, a boolean or null, and JSON's are strings. It lets one be a list or
// a mapping too, which has no text of its own to go by.
func (y *yamlReader) key(node ast.MapKeyNode, depth int) (string, error) {
	k, err := y.value(node, depth+1)
	if err != nil {
		return "", err
	}
	// The limit is on values, and what a key took of it is given back.
	y.values += k.values
	switch t := k.value.(type) {
	case string:
		return t, nil
	case json.Number:
		return string(t), nil
	case notFinite:
		return string(t), nil
	case bool:
		return strconv.FormatBool(t), nil
	case nil:
		return "null", nil
	}
	return "", view.Errorf("codec.data.shape", "line %d: a %s is used as a key, which only YAML can hold",
		node.GetToken().Position.Line, kindOf(k.value)).
		WithHint("give that entry a plain key").WithInput("value")
}

// notFinite is one of the numbers YAML has beside the decimals, .inf, -.inf and .nan, in its
// spelling. Not a json.Number, whose text every format writes as it stands: JSON has no such
// number, and Go's own spelling of one is a word in all of them.
type notFinite string

// yamlText is the text a single value was made of, and none for one left out.
func yamlText(n ast.ScalarNode) string {
	if n.GetToken().Type == token.ImplicitNullType {
		return ""
	}
	switch n := n.(type) {
	case *ast.LiteralNode:
		return n.Value.Value
	case *ast.StringNode:
		return n.Value
	}
	return n.GetToken().Value
}

// yamlLiteral is the number a text without quotes is, and whether it is one.
func yamlLiteral(tk *token.Token) (any, bool) {
	var number any
	switch tk.Type {
	case token.StringType, token.IntegerType, token.FloatType:
		if number = yamlDecimal(tk.Value); number == nil {
			number = yamlNotFinite(tk.Value)
		}
	}
	return number, number != nil
}

// yamlNumeral is the number text is in any of YAML's ways, or nil.
func yamlNumeral(text string) any {
	if number := yamlDecimal(text); number != nil {
		return number
	}
	if number := yamlNotFinite(text); number != nil {
		return number
	}
	if number := token.ToNumber(text); number != nil {
		return yamlScalar(number.Value)
	}
	return nil
}

func yamlNotFinite(text string) any {
	switch text {
	case ".inf", ".Inf", ".INF", "-.inf", "-.Inf", "-.INF", "+.inf", "+.Inf", "+.INF":
		return notFinite(strings.ToLower(strings.TrimPrefix(text, "+")))
	case ".nan", ".NaN", ".NAN":
		return notFinite(".nan")
	}
	return nil
}

// yamlDecimal is text as the decimal number it is, with the digits it has, or nil.
//
// The library has a float64 for one with a point, which keeps some seventeen
// digits and no zero at the end, so that the version 1.10 became 1.1, as a key too;
// and it has none for a whole number past 64 bits, nor for one with an exponent and
// no point (`1e-4`), which came out as text.
func yamlDecimal(text string) any {
	sign, digits := "", text
	if text != "" && (text[0] == '-' || text[0] == '+') {
		sign, digits = strings.TrimPrefix(text[:1], "+"), text[1:]
	}
	whole, rest := cutDigits(digits)
	part, exponent := "", ""
	point := strings.HasPrefix(rest, ".")
	if point {
		part, rest = cutDigits(rest[1:])
	}
	if whole == "" && part == "" {
		return nil
	}
	if rest != "" {
		if rest[0] != 'e' && rest[0] != 'E' {
			return nil
		}
		exponent = rest
		power := rest[1:]
		if power != "" && (power[0] == '-' || power[0] == '+') {
			power = power[1:]
		}
		if digits, after := cutDigits(power); digits == "" || after != "" {
			return nil
		}
	}
	if !point && exponent == "" && len(whole) > 1 && whole[0] == '0' {
		// The mode of a file, which is octal to whoever reads those.
		return nil
	}
	if whole = strings.TrimLeft(whole, "0"); whole == "" {
		whole = "0"
	}
	if point {
		part = "." + cmp.Or(part, "0")
	}
	return json.Number(sign + whole + part + exponent)
}

// cutDigits is the digits text begins with, and what is after them.
func cutDigits(text string) (digits, after string) {
	after = strings.TrimLeft(text, "0123456789")
	return text[:len(text)-len(after)], after
}

// yamlScalar is a single value the library read, as the readers of the other
// formats give one.
func yamlScalar(v any) any {
	switch t := v.(type) {
	case nil, string, bool:
		return t
	case int:
		return json.Number(strconv.Itoa(t))
	case int64:
		return json.Number(strconv.FormatInt(t, 10))
	case uint64:
		return json.Number(strconv.FormatUint(t, 10))
	case float64:
		switch {
		case math.IsNaN(t):
			return notFinite(".nan")
		case math.IsInf(t, 1):
			return notFinite(".inf")
		case math.IsInf(t, -1):
			return notFinite("-.inf")
		}
		return json.Number(strconv.FormatFloat(t, 'g', -1, 64))
	case []byte:
		return base64.StdEncoding.EncodeToString(t)
	case time.Time:
		return t.Format(time.RFC3339Nano)
	}
	return fmt.Sprint(v)
}
