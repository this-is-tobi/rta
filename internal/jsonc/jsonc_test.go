package jsonc

import (
	"encoding/json"
	"testing"
)

// A "//" inside a string is a URL. Stripping it as a comment would truncate
// the line and make the whole document unparseable.
func TestStripLeavesStringsAlone(t *testing.T) {
	src := `{"url": "https://example.com/x", "note": "a /* b */ c", "quote": "\"//\""}`
	if got := string(Strip([]byte(src))); got != src {
		t.Errorf("rewrote a document that had no comments in it:\n%s", got)
	}
}

func TestStripMakesJSONOfJSONC(t *testing.T) {
	src := "{\n  // a line\n  \"a\": [1, 2,],\n  /* a block\n  */ \"b\": {\"c\": true,},\n}\n"
	var doc struct {
		A []int
		B struct{ C bool }
	}
	if err := json.Unmarshal(Strip([]byte(src)), &doc); err != nil {
		t.Fatalf("%v:\n%s", err, Strip([]byte(src)))
	}
	if len(doc.A) != 2 || !doc.B.C {
		t.Errorf("read %+v", doc)
	}
}

// Somebody who annotates the last setting of a block writes the comma, then the
// comment, then the brace.
func TestAnExtraCommaIsDroppedAcrossTheCommentAfterIt(t *testing.T) {
	for src, want := range map[string]string{
		"{\"a\": 1, // the last one\n}":            `{"a":1}`,
		"[1, /* two */ /* and three */ ]":          `[1]`,
		"{\"a\": [1, // one\n // more\n], /* */ }": `{"a":[1]}`,
		"[1, // one\n 2]":                          `[1,2]`,
		"[\"a,\", /* ] */ \"b\"]":                  `["a,","b"]`,
		"[1, \"]\"]":                               `[1,"]"]`,
	} {
		var doc any
		if err := json.Unmarshal(Strip([]byte(src)), &doc); err != nil {
			t.Errorf("%q: %v: %s", src, err, Strip([]byte(src)))
			continue
		}
		if got, _ := json.Marshal(doc); string(got) != want {
			t.Errorf("%q read as %s, want %s", src, got, want)
		}
	}
	for _, src := range []string{"[1,,]", "{\"a\": 1,", "[1 2]"} {
		if json.Valid(Strip([]byte(src))) {
			t.Errorf("%q was made JSON: %s", src, Strip([]byte(src)))
		}
	}
}
