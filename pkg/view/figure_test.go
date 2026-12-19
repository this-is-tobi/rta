package view

import (
	"strings"
	"testing"
)

// A figure ties a line to the number it is the sentence of, so a line that is
// masked takes its number with it: the number is the value in another form,
// and Numbers' own rule only caught a number that happened to share the key's
// name.
func TestARedactedLineTakesTheNumberItsFigureNames(t *testing.T) {
	kv := KeyValue{
		Pairs:    []Pair{{Key: "token", Value: "s3cr3t", Figure: "token_length"}, {Key: "keys", Value: "16", Figure: "keys"}},
		Redacted: []string{"token"},
		Numbers:  map[string]float64{"token_length": 6, "keys": 16},
	}
	got, ok := Redact(kv).(KeyValue)
	if !ok {
		t.Fatalf("Redact returned %T", Redact(kv))
	}
	if _, kept := got.Numbers["token_length"]; kept {
		t.Error("the masked line's number survived its figure")
	}
	if got.Pairs[0].Figure != "" {
		t.Errorf("the masked line still names %q", got.Pairs[0].Figure)
	}
	if got.Numbers["keys"] != 16 || got.Pairs[1].Figure != "keys" {
		t.Errorf("an unmasked line lost its figure: %+v %v", got.Pairs[1], got.Numbers)
	}
	if kv.Numbers["token_length"] != 6 || kv.Pairs[0].Figure != "token_length" {
		t.Error("Redact wrote into the page it was given")
	}
}

// A figure is a name in Numbers, and a number whose name the walk would change
// is dropped, not renamed (MapStrings): a figure is visited the same way, so
// the two never disagree about which number a line names.
func TestMapStringsDropsAFigureItWouldChange(t *testing.T) {
	kv := KeyValue{
		Pairs:   []Pair{{Key: "mem", Value: "79%", Figure: "mem_percent"}},
		Numbers: map[string]float64{"mem_percent": 79},
	}
	got, ok := MapStrings(kv, strings.ToUpper).(KeyValue)
	if !ok {
		t.Fatalf("MapStrings returned %T", MapStrings(kv, strings.ToUpper))
	}
	if got.Pairs[0].Figure != "" {
		t.Errorf("figure = %q, want it dropped", got.Pairs[0].Figure)
	}
	same, _ := MapStrings(kv, func(s string) string { return s }).(KeyValue)
	if same.Pairs[0].Figure != "mem_percent" {
		t.Errorf("a walk that changes nothing dropped the figure: %+v", same.Pairs[0])
	}
}
