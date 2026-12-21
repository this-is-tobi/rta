package view

import (
	"strings"
	"testing"
)

// Asking for a column to be read whole is about cutting a value to a width,
// which json, yaml, csv and MCP never do, so a program reading the table never
// sees the ask. It stays on the contract and on the plugin wire.
func TestAColumnsAskToBeReadWholeIsNotEncoded(t *testing.T) {
	tbl := Table{
		Columns: []Column{{Name: "for"}, {Name: "value", Whole: true}},
		Rows:    [][]string{{"api", "k3y"}},
	}
	raw, err := Marshal(Envelope{View: tbl})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "whole") {
		t.Errorf("the encoding carries the ask: %s", raw)
	}
	m, err := ToMap(tbl)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range m["columns"].([]any) {
		if _, ok := c.(map[string]any)["whole"]; ok {
			t.Errorf("ToMap carries the ask: %v", c)
		}
	}
}

func TestAColumnsAskToBeReadWholeIsKeptWhenAViewsStringsAreMapped(t *testing.T) {
	in := Table{Columns: []Column{{Name: "for"}, {Name: "value", Whole: true}}}
	out := MapStrings(in, func(s string) string { return s + "!" }).(Table)
	if out.Columns[0].Whole || !out.Columns[1].Whole {
		t.Errorf("MapStrings made %#v", out.Columns)
	}
}
