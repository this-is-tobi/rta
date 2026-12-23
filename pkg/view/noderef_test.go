package view

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// What a node is called is for a key to act on. It is not in an encoded tree: the
// labels there spell the same names, and a tree of a thousand objects would send
// every path twice.
func TestWhatANodeIsCalledIsNotEncoded(t *testing.T) {
	tree := Tree{Roots: []Node{{Label: "docs/", Children: []Node{{Label: "guide.md", Detail: "2 KiB", Ref: "docs/guide.md"}}}}}
	out, err := Marshal(Envelope{View: tree})
	if err != nil {
		t.Fatal(err)
	}
	var back struct {
		Roots []Node `json:"roots"`
	}
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "docs/guide.md") || back.Roots[0].Children[0].Label != "guide.md" {
		t.Errorf("the tree is encoded as %s", out)
	}
}

// A name cleaned is another name (mapValues), and what a node is called is one: it
// goes when the cleaning would change it, and the label is still there to read.
func TestWhatANodeIsCalledIsDroppedAndNeverCleaned(t *testing.T) {
	strip := func(s string) string { return strings.ReplaceAll(s, "\x1b", "") }
	tree := Tree{Roots: []Node{{Label: "a", Children: []Node{
		{Label: "quoted", Ref: "es\x1bcape"},
		{Label: "plain", Ref: "plain"},
	}}}}
	got := MapStrings(tree, strip)
	want := Tree{Roots: []Node{{Label: "a", Children: []Node{{Label: "quoted"}, {Label: "plain", Ref: "plain"}}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("cleaned, the tree is %+v", got)
	}
	if tree.Roots[0].Children[0].Ref != "es\x1bcape" {
		t.Error("the tree that was cleaned was edited")
	}
	labelled := Tree{Roots: []Node{{Label: "es\x1bcape", Ref: "its/name"}}}
	if got := MapStrings(labelled, strip).(Tree); got.Roots[0].Ref != "its/name" || got.Roots[0].Label != "escape" {
		t.Errorf("a label that is cleaned took the name beside it: %+v", got)
	}
}
