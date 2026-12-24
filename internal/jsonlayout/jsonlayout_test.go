package jsonlayout

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestADocumentIsLaidOutAsItIs(t *testing.T) {
	for src, want := range map[string]string{
		`{"b":1,"a":[1,{}],"b":2}`:                          "{\n  \"b\": 1,\n  \"a\": [\n    1,\n    {}\n  ],\n  \"b\": 2\n}",
		`{"id":12345678901234567890,"html":"<a&b>"}` + "\n": "{\n  \"id\": 12345678901234567890,\n  \"html\": \"<a&b>\"\n}",
	} {
		if got, ok := Indent([]byte(src)); !ok || got != want {
			t.Errorf("%s is laid out as %q, %v, want %q", src, got, ok, want)
		}
	}
}

func TestWhatIsNoDocumentIsNotLaidOut(t *testing.T) {
	for name, src := range map[string]string{
		"nothing": "", "a start": `{"a":`, "two of them": `{} {}`, "prose": "hello",
		"not UTF-8": "[\"\x9b31m\"]",
		// It says little and would be gigabytes laid out.
		"nested past any use": strings.Repeat("[", 9000) + strings.Repeat("0,", 5000) + "0" + strings.Repeat("]", 9000),
	} {
		if got, ok := Indent([]byte(src)); ok || got != "" {
			t.Errorf("%s is laid out as %.60q", name, got)
		}
	}
}

// The measure is json.Indent's own count, so the bound is on what would be
// written and not on an estimate of it: for each body it says yes at exactly
// the size Indent writes and no a byte below.
func TestTheMeasureIsWhatIndentWrites(t *testing.T) {
	for _, body := range []string{
		`{}`, `[]`, `0`, `"s"`, `[1,2,3]`, `{"a":{"b":{"c":[1,{"d":[]}]}}}`,
		`{"s":"a\"b,[{:","t":"\\"}`, ` { "x" : [ 1 , { } , [ ] ] , "y":null}`,
		// Whitespace after the value is copied, not dropped: the newline a
		// server ends a body with, and whatever else it sent there.
		"{\"a\":[1]}\n", " [ 1 , { \"x\" : null } ] ", "{} \r\n", "7\t",
		strings.Repeat("[", 50) + strings.Repeat("]", 50),
		strings.Repeat(`{"k":[`, 20) + "1" + strings.Repeat("]}", 20),
	} {
		var out bytes.Buffer
		if err := json.Indent(&out, []byte(body), "", "  "); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if !fits([]byte(body), out.Len()) || fits([]byte(body), out.Len()-1) {
			t.Errorf("%s: json.Indent writes %d bytes, and fits disagrees", body, out.Len())
		}
	}
}
