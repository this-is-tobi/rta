package codec

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/goccy/go-yaml"
)

// ordinary are pieces of the text people put in data, with what means something
// to a reader of YAML among them; odd are those few files hold.
var (
	ordinary = []string{"a", "b", "word", " ", " ", "\n", "\n", ":", ": ", "- ", "-", "#", " #", "'", `"`, "\\", "[", "]", "{", "}", ",",
		"&", "*", "!", "|", ">", "%", "@", "`", "0", "1", "7", ".", "_", "+", "e", "x", "~", "=", "true", "no", "null", "2001-12-14", "12:30:45",
		"0x1F", "0o7", "1e3", "é", "日本", "\U0001F600", "\u3000", "\u00a0", "\u200d", "\u00ad", "\u2003"}
	odd = append([]string{"?", "? ", "\t", "\r", "<<", "---", "...", ".nan", "-.inf", "\u00a0", "\u2028", "\u0085", "\ufeff", "\x00", "\x1b", "\x7f"},
		ordinary...)
)

type randomData struct {
	*rand.Rand
	pieces []string
}

func (r randomData) text() string {
	var b strings.Builder
	for range r.IntN(6) {
		b.WriteString(r.pieces[r.IntN(len(r.pieces))])
	}
	return b.String()
}

func (r randomData) value(depth int) any {
	if depth > 0 && r.IntN(3) > 0 {
		if r.IntN(2) == 0 {
			arr := []any{}
			for range r.IntN(4) {
				arr = append(arr, r.value(depth-1))
			}
			return arr
		}
		o := &ordered{}
		for range r.IntN(4) {
			o.set(r.text(), r.value(depth-1))
		}
		return o
	}
	switch r.IntN(8) {
	case 0:
		return nil
	case 1:
		return r.IntN(2) == 0
	case 2:
		return json.Number([]string{"0", "-7", "12", "9007199254740993", "18446744073709551615", "0.5", "-1.25"}[r.IntN(7)])
	}
	return r.text()
}

func write(t *testing.T, v any, to string) string {
	t.Helper()
	out, err := render(context.Background(), maxData, nil, newLookups(), func(s *sink) error { return writeData(s, v, to, true, false) })
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func same(a, b any) bool {
	x, y := a, b
	if o, ok := a.(*ordered); ok {
		p, ok := b.(*ordered)
		if !ok || !reflect.DeepEqual(append([]string{}, o.keys...), append([]string{}, p.keys...)) {
			return false
		}
		x, y = o.vals, p.vals
	}
	l, ok := x.([]any)
	if !ok {
		return x == y
	}
	m, ok := y.([]any)
	if !ok || len(l) != len(m) {
		return false
	}
	for i := range l {
		if !same(l[i], m[i]) {
			return false
		}
	}
	return true
}

func readBack(text string) (any, error) {
	v, _, err := readData(context.Background(), text, "yaml", maxYAMLTokens)
	return v, err
}

// forEncoder is v as the library's encoder takes it in order.
func forEncoder(v any) any {
	switch t := v.(type) {
	case *ordered:
		ms := make(yaml.MapSlice, 0, len(t.keys))
		for i, k := range t.keys {
			ms = append(ms, yaml.MapItem{Key: k, Value: forEncoder(t.vals[i])})
		}
		return ms
	case []any:
		arr := make([]any, len(t))
		for i, item := range t {
			arr[i] = forEncoder(item)
		}
		return arr
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return n
		}
		if n, err := strconv.ParseUint(string(t), 10, 64); err == nil {
			return n
		}
		f, _ := t.Float64()
		return f
	}
	return v
}

// **What is written as YAML reads back as what it was**, whatever is in its
// strings.
func TestYAMLWrittenReadsBack(t *testing.T) {
	for seed := range uint64(10_000) {
		v := randomData{rand.New(rand.NewPCG(seed, 3)), odd}.value(4)
		out := write(t, v, "yaml")
		if back, err := readBack(out); err != nil || !same(back, v) {
			t.Fatalf("seed %d: %s\nis written\n%s\nand reads back as %v, %v", seed, write(t, v, "json"), out, back, err)
		}
	}
}

// blank are the spaces the encoder leaves on the blank lines of a block, and
// quoted what is quoted though it might do without: three dots at the start of
// a text, which end the document where nothing is before them, and a text of
// nothing but line breaks.
var (
	blank  = regexp.MustCompile(`(?m)^ +$`)
	quoted = regexp.MustCompile(`"(\.\.\.|(\\n)+")`)
)

// Ordinary data is written as the library's encoder writes it, wherever that
// reads back, so that a file is laid out as other tools lay it out.
func TestYAMLIsWrittenAsTheEncoderWritesIt(t *testing.T) {
	alike := 0
	for seed := range uint64(10_000) {
		v := randomData{rand.New(rand.NewPCG(seed, 5)), ordinary}.value(4)
		encoded, err := yaml.MarshalWithOptions(forEncoder(v), yaml.Indent(2), yaml.IndentSequence(true))
		if err != nil {
			t.Fatal(err)
		}
		out := write(t, v, "yaml")
		if blank.ReplaceAllString(out, "") == blank.ReplaceAllString(string(encoded), "") || quoted.MatchString(out) {
			alike++
		} else if back, err := readBack(string(encoded)); err == nil && same(back, v) {
			t.Fatalf("seed %d: written\n%s\nand by the encoder, which reads back too,\n%s", seed, out, encoded)
		}
	}
	if alike < 9_000 {
		t.Fatalf("only %d were written alike", alike)
	}
}

// What looks like nothing is text like any other: the wide space between two
// words, the mark that makes one picture of three, a space that a line is not
// broken at. A tool that quotes them turns a page of them into escapes.
func TestYAMLTextOfAnyScriptIsWrittenAsItIs(t *testing.T) {
	note := "10\u00a0000 EUR\nfor two\n"
	for text, want := range map[string]string{
		"東京\u3000大阪":                                 "a: 東京\u3000大阪\n",
		"\U0001F468\u200d\U0001F469\u200d\U0001F467": "a: \U0001F468\u200d\U0001F469\u200d\U0001F467\n",
		note:             "a: |\n  10\u00a0000 EUR\n  for two\n",
		"line\u2028end":  "a: \"line\\u2028end\"\n",
		"next\u0085line": "a: \"next\\u0085line\"\n",
		"\ufeffa":        "a: \"\\ufeffa\"\n",
		"no\uffffchar":   "a: \"no\\uffffchar\"\n",
		"bad\xffbyte":    "a: bad\ufffdbyte\n",
	} {
		v := &ordered{keys: []string{"a"}, vals: []any{text}}
		out := write(t, v, "yaml")
		if out != want {
			t.Errorf("%q is written %q, want %q", text, out, want)
		}
		if back, err := readBack(out); utf8.ValidString(text) && (err != nil || !same(back, v)) {
			t.Errorf("%q reads back as %v, %v", out, back, err)
		}
	}
}

// copied is a mapping as it is with what each merge key names copied into it, a
// key it has itself replacing one it was given.
func copied(o *ordered) *ordered {
	whole, given, merges := &ordered{}, map[string]bool{}, o.merges
	for i := range len(o.keys) + 1 {
		for ; len(merges) > 0 && merges[0].at == i; merges = merges[1:] {
			from := copied(merges[0].from)
			for j, k := range from.keys {
				if whole.set(k, from.vals[j]) {
					given[k] = true
				}
			}
		}
		if i == len(o.keys) {
			break
		}
		if k := o.keys[i]; given[k] {
			whole.vals[whole.find(k)] = o.vals[i]
			given[k] = false
		} else {
			whole.set(k, o.vals[i])
		}
	}
	return whole
}

// What merge keys give a mapping is written as if it had been copied into it,
// however many there are, wherever they stand and whatever those merge.
func TestMergesAreWrittenAsIfCopied(t *testing.T) {
	merged := 0
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 17))
		var all []*ordered
		for i := range 6 {
			o := &ordered{}
			for j := range r.IntN(12) {
				if i > 0 && r.IntN(3) == 0 {
					if from := all[r.IntN(i)]; !from.empty() {
						o.merges = append(o.merges, merge{at: len(o.keys), from: from})
						merged++
					}
				}
				o.set(fmt.Sprintf("k%d", r.IntN(20)), json.Number(fmt.Sprint(100*i+j)))
			}
			all = append(all, o)
		}
		rows, want := []any{}, []any{}
		for _, o := range all {
			rows, want = append(rows, o), append(want, copied(o))
		}
		for _, to := range dataFormats {
			if got, want := write(t, rows, to), write(t, want, to); got != want {
				t.Fatalf("seed %d, to %s:\n%s\nwant\n%s", seed, to, got, want)
			}
		}
	}
	if merged < 3000 {
		t.Fatalf("only %d merges, so little was compared", merged)
	}
}

// Text the encoder writes so that it is read as something else, or not at all.
func TestYAMLStringsTheEncoderGetsWrong(t *testing.T) {
	for _, text := range []string{"col\tcol", "? why", "a\tb\n", "---", "...", "<<", "\ufeffa"} {
		for _, v := range []any{text, []any{text}, &ordered{keys: []string{text}, vals: []any{text}}} {
			out := write(t, v, "yaml")
			if back, err := readBack(out); err != nil || !same(back, v) {
				t.Errorf("%q is written %q and reads back as %v, %v", text, out, back, err)
			}
		}
	}
}

// A number is written with the digits it was given, in every format.
func TestDataNumbersKeepTheirDigits(t *testing.T) {
	const numbers = `[1.10,0.1234567890123456789,123456789012345678901234567890,-0,1.50e3]`
	for to, want := range map[string]string{
		"json": numbers + "\n",
		"yaml": "  - 1.10\n  - 0.1234567890123456789\n  - 123456789012345678901234567890\n  - -0\n  - 1500.0\n",
		"csv":  "1.10,0.1234567890123456789,123456789012345678901234567890,-0,1.50e3\n",
	} {
		value := numbers
		if to == "csv" {
			value = "[" + numbers + "]"
		}
		out, err := convert(t, value, map[string]any{"from": "json", "to": to, "compact": true})
		if err != nil || strings.TrimSpace(out) != strings.TrimSpace(want) {
			t.Errorf("to %s: %s, %v\nwant %s", to, out, err, want)
		}
	}
}

// A long text is written twice, the first time to be measured: both have to
// agree, or what comes back is cut or is not what was measured.
func TestALongTextIsWhole(t *testing.T) {
	const items = 80_000
	for _, to := range []string{"json", "ndjson", "yaml", "csv", "tsv"} {
		t.Run(to, func(t *testing.T) {
			var b strings.Builder
			for i := range items {
				fmt.Fprintf(&b, `{"id":%d,"of":[%d]}`+"\n", i, i)
			}
			out, err := convert(t, b.String(), map[string]any{"from": "ndjson", "to": to})
			if err != nil {
				t.Fatal(err)
			}
			if len(out) <= firstKept {
				t.Fatalf("%d bytes, which one pass writes", len(out))
			}
			back, err := convert(t, out, map[string]any{"from": to, "to": "json"})
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(back, `"id"`); got != items || !strings.Contains(back, strconv.Itoa(items-1)) {
				t.Errorf("%d of %d items", got, items)
			}
		})
	}
}
