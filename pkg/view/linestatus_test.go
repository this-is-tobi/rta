package view

import (
	"encoding/json"
	"strings"
	"testing"
)

// A line is graded by the word its producer declared for it, whatever its text
// begins with, and by its text where none was declared, as a cell of a table is.
func TestALineIsGradedByTheWordDeclaredForIt(t *testing.T) {
	kv := KeyValue{
		Pairs: []Pair{
			{Key: "title", Value: "Fail fast when the config is empty", Status: StatusPlain},
			{Key: "replicas", Value: "0 of 3 ready", Status: "fail"},
			{Key: "status", Value: "warn — one member is behind"},
			{Key: "odd", Value: "ok", Status: "Not A Word"},
			{Key: "blank", Value: " ", Status: "fail"},
			{Key: "token", Value: "expired-4f2a", Status: "fail"},
		},
		Redacted: []string{"token"},
	}
	for i, want := range []string{StatusPlain, "fail", "warn — one member is behind", "ok", " ", Mask} {
		if got := kv.GradeWord(i); got != want {
			t.Errorf("line %q is graded by %q, want %q", kv.Pairs[i].Key, got, want)
		}
	}
	for _, i := range []int{-1, len(kv.Pairs)} {
		if got := kv.GradeWord(i); got != "" {
			t.Errorf("line %d, which is not there, is graded by %q", i, got)
		}
	}
}

// The colour of a value is as good as the value, so a masked line takes its word
// with it, and the page it was given is left as it was.
func TestARedactedLineTakesItsStatusWithIt(t *testing.T) {
	kv := KeyValue{
		Pairs:    []Pair{{Key: "token", Value: "s3cr3t", Status: "fail"}, {Key: "keys", Value: "16", Status: "ok"}},
		Redacted: []string{"token"},
	}
	got, ok := Redact(kv).(KeyValue)
	if !ok {
		t.Fatalf("Redact returned %T", Redact(kv))
	}
	if got.Pairs[0].Status != "" {
		t.Errorf("the masked line still says %q", got.Pairs[0].Status)
	}
	if got.Pairs[1].Status != "ok" {
		t.Errorf("an unmasked line lost its status: %+v", got.Pairs[1])
	}
	if kv.Pairs[0].Status != "fail" {
		t.Error("Redact wrote into the page it was given")
	}
}

// A word that a walk would change is another word, so it is dropped, as a value of
// a table is, and the line is graded by its text again.
func TestMapStringsDropsAStatusItWouldChange(t *testing.T) {
	kv := KeyValue{Pairs: []Pair{{Key: "REPLICAS", Value: "0 OF 3", Status: "fail"}}}
	got, ok := MapStrings(kv, strings.ToUpper).(KeyValue)
	if !ok {
		t.Fatalf("MapStrings returned %T", MapStrings(kv, strings.ToUpper))
	}
	if got.Pairs[0].Status != "" {
		t.Errorf("status = %q, want it dropped", got.Pairs[0].Status)
	}
	same, _ := MapStrings(kv, func(s string) string { return s }).(KeyValue)
	if same.Pairs[0].Status != "fail" {
		t.Errorf("a walk that changes nothing dropped the status: %+v", same.Pairs[0])
	}
}

// A program reads the word beside the line, and nothing where none was declared or
// where what was declared is how the line is drawn.
func TestALinesStatusIsInItsJSON(t *testing.T) {
	kv := KeyValue{Pairs: []Pair{
		{Key: "replicas", Value: "0 of 3 ready", Status: "fail"},
		{Key: "host", Value: "a"},
		{Key: "title", Value: "Fail fast", Status: StatusPlain},
	}}
	m, err := ToMap(kv)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(m["pairs"])
	if err != nil {
		t.Fatal(err)
	}
	const want = `[{"key":"replicas","status":"fail","value":"0 of 3 ready"},{"key":"host","value":"a"},{"key":"title","value":"Fail fast"}]`
	if string(raw) != want {
		t.Errorf("lines encode as\n%s, want\n%s", raw, want)
	}
	if kv.Pairs[2].Status != StatusPlain {
		t.Error("encoding a page wrote into it")
	}
}
