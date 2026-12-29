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

// **A YAML number has the digits it was written with.** The version 1.10 came out
// as 1.1, also where it was a key, a rate of 1e-4 and a number past 64 bits as
// text, and a price lost the digits a float has no room for.
func TestDataKeepsTheNumbersOfYAML(t *testing.T) {
	for number, want := range map[string]string{
		"1.10": "1.10", "0": "0", "-0": "-0", "0.0": "0.0", "123456789012345678.55": "123456789012345678.55",
		"18446744073709551616": "18446744073709551616", "-9223372036854775809": "-9223372036854775809",
		"1e3": "1e3", "1e-4": "1e-4", "-1E+5": "-1E+5", "1.5e3": "1.5e3", "1e400": "1e400",
		// JSON has no such spelling of these.
		"+1.50": "1.50", "+7": "7", ".5": "0.5", "-.5": "-0.5", "1.": "1.0", "1.e3": "1.0e3", "01.5": "1.5", "00.5": "0.5",
		"0x1F": "31", "0o17": "15", "0b11": "3", "0644": "420", "1_000": "1000", "1_0.5": "10.5",
		// And these are text.
		"1e": `"1e"`, "1e+": `"1e+"`, "e3": `"e3"`, "1.2.3": `"1.2.3"`, "+": `"+"`, ".": `"."`, "+.": `"+."`, "12:30:45": `"12:30:45"`, "008": `"008"`, "1e3x": `"1e3x"`,
		`"1.10"`: `"1.10"`, "'1e3'": `"1e3"`, "!mine 1.10": `"1.10"`,
		// A tag is asked of the text and not of what was made of it.
		"!!str 1.10": `"1.10"`, "!!str 0644": `"0644"`, "!!str true": `"true"`, `!!int "12"`: "12", "!!int 0x1F": "31", "!!float 1.10": "1.10", "!!float 1": "1",
		"!!int 18446744073709551616": "18446744073709551616", "!!bool true": "true", "!!null ''": "null", "!!str &x 1.10": `"1.10"`, "&x !!float 1e3": "1e3",
	} {
		for text, want := range map[string]string{"v: " + number + "\n": `{"v":` + want + `}`, "- " + number + "\n- 1\n": "[" + want + ",1]"} {
			got, err := convert(t, text, map[string]any{"from": "yaml", "compact": true})
			if err != nil || strings.TrimSpace(got) != want {
				t.Errorf("%q = %s, %v, want %s", text, got, err, want)
			}
		}
	}
	for text, want := range map[string]string{
		"- !!str\n- !!int\n- !!float\n- !!null\n- 1\n": `["",0,0,null,1]`,
		"- 1\n- !!str\n": `[1,""]`, "- 1\n- !!int\n": `[1,0]`, `[!!int "", !!str , 1]`: `[0,"",1]`,
		"%TAG !! tag:example.com,2000:app/\n---\n!!int 1 - 3\n": `"1 - 3"`,
		// With nothing after the marks, in brackets and at the end of a document too.
		"[!!str , &a , !x &b , 1, !!int ]": `["",null,null,1,0]`, "{a: !!str , b: {c: !!bool }}": `{"a":"","b":{"c":false}}`,
		"a: !!bool\n": `{"a":false}`, "a: !!str": `{"a":""}`, "a: !!int &a": `{"a":0}`,
		"a: !!str &a\nb: *a\nc: !x &d\ne: *d\n":   `{"a":"","b":"","c":null,"e":null}`,
		"a: &a\n---\nb: !!bool &b\n---\n&c !!str": `[{"a":null},{"b":false},""]`,
	} {
		if got, err := convert(t, text, map[string]any{"from": "yaml", "compact": true}); err != nil || strings.TrimSpace(got) != want {
			t.Errorf("%q = %s, %v, want %s", text, got, err, want)
		}
	}
	got, err := convert(t, "1.10: a\n1.1: b\n1e3: c\n", map[string]any{"from": "yaml", "compact": true})
	if want := `{"1.10":"a","1.1":"b","1e3":"c"}`; err != nil || strings.TrimSpace(got) != want {
		t.Errorf("as keys: %s, %v, want %s", got, err, want)
	}
	for _, number := range []string{".inf", "-.INF", "+.Inf", ".NaN", "!!float .inf"} {
		if _, err := convert(t, "v: "+number+"\n", map[string]any{"from": "yaml"}); dataCode(err) != "codec.data.number" {
			t.Errorf("%s: %v", number, err)
		}
	}
	// The library's answers to these are 0, 1, 9223372036854775807 and 0.
	for _, number := range []string{"!!int 1e3", "!!int 1.5", "!!int x", "!!float x", "!!int .inf"} {
		if got, err := convert(t, "v: "+number+"\n", map[string]any{"from": "yaml"}); dataCode(err) != "codec.data.invalid" || !strings.Contains(err.Error(), "line 1") {
			t.Errorf("%s = %s, %v", number, got, err)
		}
	}
}

// What is tagged as base64 and is none is given as it is, where the library gave
// what stands before the first mark that is not.
func TestDataLosesNothingOfABinaryValue(t *testing.T) {
	for value, want := range map[string]string{
		"!!binary aGk=": "aGk=", "!!binary |\n  aGk\n  h\n": "aGkh", `!!binary "/w==$1"`: "/w==$1", "!!binary nope!": "nope!", "!!binary not a key": "not a key", `!!binary "a"`: "a", "!!binary": "",
	} {
		got, err := convert(t, "v: "+value+"\nw: 1\n", map[string]any{"from": "yaml", "compact": true})
		if want := `{"v":"` + want + `","w":1}`; err != nil || strings.TrimSpace(got) != want {
			t.Errorf("%q = %s, %v, want %s", value, got, err, want)
		}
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
