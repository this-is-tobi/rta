package view

import (
	"encoding/json"
	"reflect"
	"testing"
)

// Every kind of answer can say what it could not cover, or what a reader
// should know about it: a detail page and a text had no place for either, so
// a producer with a warning about one had to change the answer's shape to
// say it.
func TestEveryViewKindCarriesWarnings(t *testing.T) {
	w := Error{Code: "demo.note", Message: "something to know", Advisory: true}
	for _, v := range []View{
		Text{Body: "b"},
		KeyValue{Pairs: []Pair{{Key: "k", Value: "v"}}},
		Table{Columns: []Column{{Name: "c"}}},
		Tree{Roots: []Node{{Label: "r"}}},
		Chart{Kind: ChartLine},
		Sections{Items: []Section{{Title: "s"}}},
		Image{Alt: "a"},
	} {
		got := WithWarnings(v, []Error{w})
		if TypeOf(got) != TypeOf(v) {
			t.Errorf("%s with a warning became a %s", TypeOf(v), TypeOf(got))
		}
		if ws := WarningsOf(got); len(ws) != 1 || !reflect.DeepEqual(ws[0], w) {
			t.Errorf("%s carries %v, want the one warning", TypeOf(v), ws)
		}
		if ws := WarningsOf(WithWarnings(got, nil)); len(ws) != 0 {
			t.Errorf("%s still carries %v once its warnings are replaced by none", TypeOf(v), ws)
		}
	}
}

// A page's own warnings are what WarningsOf reads, not its sections': a
// surface walks the sections itself, and one that read both would count a
// nested warning twice.
func TestAPagesWarningsAreItsOwn(t *testing.T) {
	inner := Error{Code: "demo.inner"}
	page := Sections{Items: []Section{{Title: "s", View: Text{Warnings: []Error{inner}}}}}
	if ws := WarningsOf(page); len(ws) != 0 {
		t.Errorf("the page reads %v as its own", ws)
	}
}

// Nothing to show, with something to know, is a text with no body: the one
// kind that draws as nothing and still carries what it is given.
func TestNothingToShowWithAWarningIsATextWithNoBody(t *testing.T) {
	w := Error{Code: "demo.note"}
	got := WithWarnings(nil, []Error{w})
	text, ok := got.(Text)
	if !ok || text.Body != "" || len(text.Warnings) != 1 {
		t.Fatalf("nothing with a warning is %#v, want a text with no body carrying it", got)
	}
	if WithWarnings(nil, nil) != nil {
		t.Error("nothing with no warning is no longer nothing")
	}
}

// An error is a failed call, and a warning sits beside an answer: there is no
// answer to sit beside, so the error is returned as it is.
func TestAnErrorCarriesNoWarning(t *testing.T) {
	e := &Error{Code: "demo.failed"}
	if got := WithWarnings(e, []Error{{Code: "demo.note"}}); got != View(e) {
		t.Errorf("an error with a warning became %#v", got)
	}
	if ws := WarningsOf(e); ws != nil {
		t.Errorf("an error reads %v as warnings", ws)
	}
}

// The slice handed in is the caller's: a view that kept it would change when
// the caller appended to it next.
func TestWithWarningsKeepsNoSliceOfTheCallers(t *testing.T) {
	ws := make([]Error, 1, 4)
	ws[0] = Error{Code: "demo.one"}
	got := WithWarnings(KeyValue{}, ws)
	_ = append(ws, Error{Code: "demo.two"})
	ws[0].Code = "demo.changed"
	if kept := WarningsOf(got); len(kept) != 1 || kept[0].Code != "demo.one" {
		t.Errorf("the view now carries %v", kept)
	}
}

// A tree's cut markers reached a program as warnings before a tree had a field
// for them, written over whatever else the encoding said; a tree's own
// warnings are written first and the cuts after them, in the one field.
func TestATreesOwnWarningsAndItsCutsAreOneList(t *testing.T) {
	tree := Tree{
		Roots:    []Node{{Label: "dir/", Children: []Node{{Label: "a"}, {Label: CutLabel, Detail: "2 more"}}}},
		Warnings: []Error{{Code: "demo.walk", Message: "a folder was not entered"}},
	}
	raw, err := json.Marshal(Envelope{View: tree})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Warnings []Error `json:"warnings"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := []Error{{Code: "demo.walk", Message: "a folder was not entered"}, {Code: CutCode, Message: "dir/: 2 more"}}
	if !reflect.DeepEqual(got.Warnings, want) {
		t.Errorf("the tree encodes warnings %+v, want %+v", got.Warnings, want)
	}
}

// Each kind writes its warnings under the one name a table and a page already
// use, so a program reads them the same way whatever the answer is.
func TestEveryKindEncodesItsWarningsUnderOneName(t *testing.T) {
	w := []Error{{Code: "demo.note", Message: "m"}}
	for _, v := range []View{
		Text{Body: "b", Warnings: w},
		KeyValue{Warnings: w},
		Tree{Warnings: w},
		Chart{Kind: ChartBar, Warnings: w},
	} {
		m, err := ToMap(v)
		if err != nil {
			t.Fatal(err)
		}
		ws, ok := m["warnings"].([]any)
		if !ok || len(ws) != 1 {
			t.Errorf("%s encodes warnings as %#v", TypeOf(v), m["warnings"])
		}
	}
}
