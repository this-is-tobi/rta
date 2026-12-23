package codec

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

func convert(t *testing.T, value string, in map[string]any) (string, error) {
	t.Helper()
	values := map[string]any{"value": value, "from": "auto", "to": "json"}
	for k, v := range in {
		values[k] = v
	}
	out, err := runData(context.Background(), req(values))
	if err != nil {
		return "", err
	}
	return out.(view.Text).Body, nil
}

func dataCode(err error) string {
	if verr, ok := err.(*view.Error); ok {
		return verr.Code
	}
	return ""
}

// Key order and number literals survive a conversion and its way back.
func TestDataKeepsKeyOrderAndNumbers(t *testing.T) {
	src := "zeta: 1\nalpha:\n  id: 9007199254740993\n  ratio: 0.5\n  tags: [b, a]\nmid: true\n"
	j, err := convert(t, src, map[string]any{"to": "json", "compact": true})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"zeta":1,"alpha":{"id":9007199254740993,"ratio":0.5,"tags":["b","a"]},"mid":true}`
	if j != want {
		t.Errorf("json = %s\nwant   %s", j, want)
	}
	back, err := convert(t, j, map[string]any{"to": "yaml"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(back, "zeta: 1\nalpha:\n  id: 9007199254740993\n") {
		t.Errorf("yaml = %q", back)
	}
}

// Strings that would read as another type are quoted on the way to YAML,
// so a round trip does not turn "true" into true or "007" into 7.
func TestDataStringsStayStringsInYAML(t *testing.T) {
	j := `{"a":"true","b":"007","c":"null","d":"","e":"1.0","f":"a: b"}`
	y, err := convert(t, j, map[string]any{"to": "yaml"})
	if err != nil {
		t.Fatal(err)
	}
	back, err := convert(t, y, map[string]any{"from": "yaml", "compact": true})
	if err != nil {
		t.Fatal(err)
	}
	if back != j {
		t.Errorf("round trip = %s\nyaml:\n%s", back, y)
	}
}

func TestDataRefusesADuplicateKey(t *testing.T) {
	for name, c := range map[string]struct{ value, from string }{
		"json": {`{"a":{"b":1,"b":2}}`, "json"},
		"yaml": {"a: 1\na: 2\n", "yaml"},
		"csv":  {"id,id\n1,2\n", "csv"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := convert(t, c.value, map[string]any{"from": c.from})
			if err == nil {
				t.Fatal("a duplicated key was converted")
			}
			if c.from == "json" && !strings.Contains(err.Error(), "a.b") {
				t.Errorf("the path is not named: %v", err)
			}
		})
	}
}

// A few lines of aliases name billions of values; the conversion stops at
// the bound instead of building them.
func TestDataRefusesAnAliasBomb(t *testing.T) {
	doc := "a: &a [x,x,x,x,x,x,x,x,x]\n"
	prev := "a"
	for _, n := range []string{"b", "c", "d", "e", "f", "g", "h", "i"} {
		refs := strings.TrimSuffix(strings.Repeat("*"+prev+",", 9), ",")
		doc += n + ": &" + n + " [" + refs + "]\n"
		prev = n
	}
	_, err := convert(t, doc, map[string]any{"from": "yaml"})
	if dataCode(err) != "codec.data.toobig" {
		t.Errorf("err = %v", err)
	}
}

func TestDataCSVRoundTripsAndDefusesFormulas(t *testing.T) {
	j := `[{"id":1,"name":"=HYPERLINK(\"http://x\")","n":-5},{"id":2,"extra":{"k":"v"},"name":"plain"}]`
	c, err := convert(t, j, map[string]any{"to": "csv"})
	if err != nil {
		t.Fatal(err)
	}
	want := "id,name,n,extra\n1,\"'=HYPERLINK(\"\"http://x\"\")\",-5,\n2,plain,,\"{\"\"k\"\":\"\"v\"\"}\"\n"
	if c != want {
		t.Errorf("csv = %q\nwant  %q", c, want)
	}
	kept, err := convert(t, j, map[string]any{"to": "csv", "keep-formulas": true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(kept, "\n1,\"=HYPERLINK") {
		t.Errorf("keep-formulas = %q", kept)
	}
	back, err := convert(t, "id,name\n1,a\n2,b\n", map[string]any{"from": "csv", "compact": true})
	if err != nil {
		t.Fatal(err)
	}
	if back != `[{"id":"1","name":"a"},{"id":"2","name":"b"}]` {
		t.Errorf("from csv = %s", back)
	}
}

func TestDataAutoTellsJSONNDJSONAndYAMLApart(t *testing.T) {
	for value, want := range map[string]string{
		`{"a":1}`:                `{"a":1}`,
		"{\"a\":1}\n{\"a\":2}\n": `[{"a":1},{"a":2}]`,
		"a: 1\n":                 `{"a":1}`,
		"--- 1\n--- 2\n":         `[1,2]`,
	} {
		got, err := convert(t, value, map[string]any{"compact": true})
		if err != nil {
			t.Errorf("%q: %v", value, err)
			continue
		}
		if got != want {
			t.Errorf("%q = %s, want %s", value, got, want)
		}
	}
	// Broken as JSON and as YAML alike: what JSON's reader said is what is
	// reported, since text that opens with a brace was meant as JSON.
	if _, err := convert(t, `{"a": [1, 2}`, nil); dataCode(err) != "codec.data.invalid" || !strings.Contains(err.Error(), "json") {
		t.Errorf("broken JSON: %v", err)
	}
}

func TestDataNDJSONWritesOneValueALine(t *testing.T) {
	out, err := convert(t, `[{"a":1},[2],"three"]`, map[string]any{"to": "ndjson"})
	if err != nil {
		t.Fatal(err)
	}
	if out != "{\"a\":1}\n[2]\n\"three\"\n" {
		t.Errorf("ndjson = %q", out)
	}
}

func TestDataCSVOfAScalarIsRefused(t *testing.T) {
	if _, err := convert(t, `"just text"`, map[string]any{"to": "csv"}); dataCode(err) != "codec.data.shape" {
		t.Errorf("err = %v", err)
	}
}

func TestDataHTMLCharactersAreNotEscaped(t *testing.T) {
	out, err := convert(t, "a: \"<b>&</b>\"\n", map[string]any{"compact": true})
	if err != nil {
		t.Fatal(err)
	}
	if out != `{"a":"<b>&</b>"}` {
		t.Errorf("json = %s", out)
	}
}

// What a document nests is judged before its parser runs, which keeps a path at
// every level: kilobytes of brackets were gigabytes of them.
func TestDataRefusesYAMLThatNestsTooDeep(t *testing.T) {
	for _, value := range []string{strings.Repeat("- ", 20_000), "a: " + strings.Repeat("[", 20_000)} {
		var err error
		got := allocated(func() { _, err = convert(t, value, map[string]any{"from": "yaml"}) })
		if dataCode(err) != "codec.data.invalid" || !strings.Contains(err.Error(), "more than 1000 deep") {
			t.Errorf("%.10q over and over: %v", value, err)
		}
		if got > 64<<20 {
			t.Errorf("%.10q over and over: %d MiB allocated for %d KiB", value, got>>20, len(value)>>10)
		}
	}
}

// A document of a stream that renders to nothing is not the end of the stream.
func TestDataReadsPastAnEmptyDocument(t *testing.T) {
	got, err := convert(t, "a: 1\n---\n---\nb: 2\n", map[string]any{"from": "yaml", "compact": true})
	if err != nil || got != `[{"a":1},{"b":2}]` {
		t.Errorf("got %s, %v", got, err)
	}
}

// Bytes have no form of their own in any of the formats, and base64 is how YAML
// itself writes them: as numbers in brackets they were text that nothing reads.
func TestDataWritesYAMLBinaryAsTheBase64ItIs(t *testing.T) {
	for _, value := range []string{"a: !!binary aGVsbG8=\n", "a: !!binary |\n  aGVs\n  bG8=\n"} {
		got, err := convert(t, value, map[string]any{"from": "yaml", "compact": true})
		if err != nil || got != `{"a":"aGVsbG8="}` {
			t.Errorf("%q = %s, %v", value, got, err)
		}
	}
}

// Whoever draws the answer is told what it is written in, and a CSV is in nothing.
func TestDataSaysWhatItWrote(t *testing.T) {
	for to, want := range map[string]string{"json": "json", "ndjson": "json", "yaml": "yaml", "csv": "", "tsv": ""} {
		v, err := runData(t.Context(), req(map[string]any{"value": `[{"a":1}]`, "from": "json", "to": to}))
		if err != nil {
			t.Fatal(err)
		}
		if got := v.(view.Text).Syntax; got != want {
			t.Errorf("%s is said to be in %q, want %q", to, got, want)
		}
	}
}
