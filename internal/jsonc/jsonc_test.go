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
