package view

import (
	"encoding/json"
	"strings"
	"testing"
)

// A line is graded by what its producer declared for it, whatever its text begins with, and
// by its text where nothing was declared, as a cell of a table is.
func TestALineIsGradedByWhatWasDeclaredForIt(t *testing.T) {
	kv := KeyValue{
		Pairs: []Pair{
			{Key: "title", Value: "Fail fast when the config is empty", Status: GradePlain},
			{Key: "replicas", Value: "0 of 3 ready", Status: GradeFail},
			{Key: "status", Value: "warn — one member is behind"},
			{Key: "odd", Value: "ok", Status: "Not A Grade"},
			{Key: "blank", Value: " ", Status: GradeFail},
			{Key: "token", Value: "expired-4f2a", Status: GradeFail},
			{Key: "host", Value: "pear"},
		},
		Redacted: []string{"token"},
	}
	for i, want := range []Grade{GradePlain, GradeFail, GradeWarn, GradeOK, GradePlain, GradePlain, GradePlain} {
		if got := kv.Grade(i); got != want {
			t.Errorf("line %q is graded %q, want %q", kv.Pairs[i].Key, got, want)
		}
	}
	for _, i := range []int{-1, len(kv.Pairs)} {
		if got := kv.Grade(i); got != GradePlain || kv.Declared(i) != "" {
			t.Errorf("line %d, which is not there, is graded %q", i, got)
		}
	}
}

// The line an overview opens with says its grade twice, for a program and for a person,
// and the two are one.
func TestAVerdictSaysTheGradeItDeclares(t *testing.T) {
	var none, warned, failed, unread Verdict
	warned.Warn("w")
	failed.Fail("f")
	unread.Unread("u")
	for line, want := range map[Pair]Grade{
		none.Line(): GradeOK, warned.Line(): GradeWarn, failed.Line(): GradeFail, unread.Line(): GradeWarn,
	} {
		if line.Status != want || GradeOf(line.Value) != want {
			t.Errorf("%+v: declared %q and read as %q, want %q", line, line.Status, GradeOf(line.Value), want)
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

// A walk that rewrites a page leaves a grade alone, which is no text of anybody's, and
// drops what is none.
func TestMapStringsKeepsAGradeAndDropsWhatIsNone(t *testing.T) {
	kv := KeyValue{Pairs: []Pair{{Key: "REPLICAS", Value: "0 OF 3", Status: GradeFail}, {Key: "ODD", Value: "X", Status: "\x1b[31mfail"}}}
	got, ok := MapStrings(kv, strings.ToLower).(KeyValue)
	if !ok {
		t.Fatalf("MapStrings returned %T", MapStrings(kv, strings.ToLower))
	}
	if got.Pairs[0].Status != GradeFail || got.Pairs[1].Status != "" {
		t.Errorf("statuses = %q and %q, want the grade kept and the rest dropped", got.Pairs[0].Status, got.Pairs[1].Status)
	}
	same, _ := MapStrings(kv, func(s string) string { return s }).(KeyValue)
	if same.Pairs[1].Status != "" {
		t.Errorf("a walk that changes no text kept %q", same.Pairs[1].Status)
	}
}

// A program reads the grade beside the line, and nothing where none was declared or
// where what was declared is how the line is drawn.
func TestALinesStatusIsInItsJSON(t *testing.T) {
	kv := KeyValue{Pairs: []Pair{
		{Key: "replicas", Value: "0 of 3 ready", Status: "fail"},
		{Key: "host", Value: "a"},
		{Key: "title", Value: "Fail fast", Status: GradePlain},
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
	if kv.Pairs[2].Status != GradePlain {
		t.Error("encoding a page wrote into it")
	}
}
