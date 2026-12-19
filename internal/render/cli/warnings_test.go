package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

var warned = []view.Error{{Code: "demo.look.alike", Message: "another name is drawn the same", Advisory: true}}

// Every kind of answer draws its warnings, and draws them after what it holds:
// a warning is the answer speaking about what is above it, as a table's and a
// page's always were. A key/value list, a tree and a chart carried none, so a
// read that had something to say beside its value had to become a page of one
// section to say it.
func TestEveryKindDrawsItsWarningsAfterItself(t *testing.T) {
	for name, c := range map[string]struct {
		v     view.View
		first string
	}{
		"keyvalue": {view.KeyValue{Pairs: []view.Pair{{Key: "size", Value: "12"}}, Warnings: warned}, "size"},
		"tree":     {view.Tree{Roots: []view.Node{{Label: "root"}}, Warnings: warned}, "root"},
		"chart":    {view.Chart{Kind: view.ChartBar, Series: []view.Series{{Name: "cpu", Points: []float64{3}}}, Warnings: warned}, "cpu"},
		"text":     {view.Text{Body: "the value", Warnings: warned}, "the value"},
	} {
		for _, screen := range []bool{true, false} {
			if name == "text" && !screen {
				continue // TestATextsWarningsStayOutOfAPipe
			}
			var out bytes.Buffer
			if err := Render(&out, c.v, Options{Format: Pretty, NoColor: true, Screen: screen}); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			got := out.String()
			at := strings.Index(got, "demo.look.alike")
			if at < 0 || !strings.Contains(got, "another name is drawn the same") {
				t.Errorf("%s (screen %v): the warning is not drawn:\n%s", name, screen, got)
				continue
			}
			if before := strings.Index(got, c.first); before < 0 || before > at {
				t.Errorf("%s (screen %v): the warning is not after the answer:\n%s", name, screen, got)
			}
		}
	}
}

// A text's body is what a pipe is waiting for — a patch, an object, a value —
// and a warning written under it would be written into the file. Off a screen
// the body goes alone and the warning to the notes stream, marked as the
// primary value's notes are.
func TestATextsWarningsStayOutOfAPipe(t *testing.T) {
	var out, notes bytes.Buffer
	v := view.Text{Body: "diff --git a b\n", Warnings: warned}
	if err := Render(&out, v, Options{Format: Pretty, NoColor: true, Notes: &notes}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "diff --git a b\n" {
		t.Errorf("stdout = %q, want the body alone", out.String())
	}
	if !strings.Contains(notes.String(), "# demo.look.alike another name is drawn the same") {
		t.Errorf("notes = %q, want the warning", notes.String())
	}
}

// An answer that is nothing but a warning — a read that found nothing to
// return and has something to say about it — says it on a screen without a
// blank line over it, and writes nothing into a pipe.
func TestATextOfNothingButWarnings(t *testing.T) {
	v := view.Text{Warnings: warned}
	var out bytes.Buffer
	if err := Render(&out, v, Options{Format: Pretty, NoColor: true, Screen: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "! demo.look.alike") {
		t.Errorf("screen = %q, want the warning on the first line", out.String())
	}
	var piped, notes bytes.Buffer
	if err := Render(&piped, v, Options{Format: Pretty, NoColor: true, Notes: &notes}); err != nil {
		t.Fatal(err)
	}
	if piped.Len() != 0 || !strings.Contains(notes.String(), "demo.look.alike") {
		t.Errorf("piped = %q, notes = %q: want nothing written and the warning noted", piped.String(), notes.String())
	}
}

// csv writes a key/value list and a text as tables of their own making, and
// those were made without the warnings: the notes stream said nothing of them.
func TestCSVNotesTheWarningsOfEveryKind(t *testing.T) {
	for name, v := range map[string]view.View{
		"keyvalue": view.KeyValue{Pairs: []view.Pair{{Key: "size", Value: "12"}}, Warnings: warned},
		"text":     view.Text{Body: "x", Warnings: warned},
	} {
		var out, notes bytes.Buffer
		if err := Render(&out, v, Options{Format: CSV, Notes: &notes}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(notes.String(), "# demo.look.alike") {
			t.Errorf("%s: notes = %q, want the warning", name, notes.String())
		}
		if strings.Contains(out.String(), "demo.look.alike") {
			t.Errorf("%s: the warning leaked into the csv body:\n%s", name, out.String())
		}
	}
	// A tree or a chart with nothing in it but a warning has the warning to
	// say, as a page of nothing but warnings does.
	for name, v := range map[string]view.View{
		"tree":  view.Tree{Warnings: warned},
		"chart": view.Chart{Kind: view.ChartBar, Warnings: warned},
	} {
		var out bytes.Buffer
		if err := Render(&out, v, Options{Format: CSV}); err != nil || !strings.Contains(out.String(), "demo.look.alike") {
			t.Errorf("%s of nothing but a warning = %q (%v), want the warning", name, out.String(), err)
		}
	}
}

// A report says every kind's warnings under it, and an empty one still says
// them: a tree with no roots returned before it reached its warnings.
func TestMarkdownSaysTheWarningsOfEveryKind(t *testing.T) {
	for name, v := range map[string]view.View{
		"text":        view.Text{Body: "the value", Warnings: warned},
		"empty text":  view.Text{Warnings: warned},
		"keyvalue":    view.KeyValue{Pairs: []view.Pair{{Key: "size", Value: "12"}}, Warnings: warned},
		"tree":        view.Tree{Roots: []view.Node{{Label: "root"}}, Warnings: warned},
		"empty tree":  view.Tree{Warnings: warned},
		"chart":       view.Chart{Kind: view.ChartBar, Series: []view.Series{{Name: "cpu", Points: []float64{3}}}, Warnings: warned},
		"empty chart": view.Chart{Kind: view.ChartBar, Warnings: warned},
	} {
		out := md(t, v)
		if !strings.Contains(out, "> **Warnings**") || !strings.Contains(out, "`demo.look.alike`") {
			t.Errorf("%s: no warnings in\n%s", name, out)
		}
	}
}

// A cut tree's report says its own warnings and then where it was cut, in one
// block: the cuts once took the place of the tree's own.
func TestMarkdownSaysATreesOwnWarningsAndItsCuts(t *testing.T) {
	tree := view.Tree{
		Roots: []view.Node{{Label: "dir/", Children: []view.Node{
			{Label: "a"},
			{Label: view.CutLabel, Detail: "2 more"},
		}}},
		Warnings: warned,
	}
	out := md(t, tree)
	own, cut := strings.Index(out, "demo.look.alike"), strings.Index(out, "dir/: 2 more")
	if own < 0 || cut < 0 || own > cut {
		t.Errorf("want the tree's own warning, then its cut, in\n%s", out)
	}
	if strings.Count(out, "> **Warnings**") != 1 {
		t.Errorf("want one block of warnings in\n%s", out)
	}
}

// The value piped alone carries its warnings to the notes, as a table's always
// did: a key/value answer's were dropped with the rest of what was not the
// value.
func TestAPipedPrimaryNotesTheWarningsOfAKeyValue(t *testing.T) {
	kv := view.KeyValue{Pairs: []view.Pair{{Key: "body", Value: "ok"}}, Warnings: warned}
	out, notes, did := primaryOut(t, kv, "body", Options{Format: Pretty})
	if !did || out != "ok\n" {
		t.Fatalf("primary = %q (handled %v)", out, did)
	}
	if !strings.Contains(notes, "# demo.look.alike another name is drawn the same") {
		t.Errorf("notes = %q, want the warning", notes)
	}
}
