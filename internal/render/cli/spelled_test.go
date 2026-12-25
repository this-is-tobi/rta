package cli

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

func outsideASCII(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r > 0x7f })
}

// A terminal that reads a byte at a time takes the second byte of a character for a control.
// Nothing outside ASCII is written to one, whatever shape the answer has.
func TestASpelledDrawingHasNothingOutsideASCII(t *testing.T) {
	const clears = "x\u00dbH\u00db2J"
	page := view.Sections{Items: []view.Section{
		{Title: "\u00c9tat", View: view.KeyValue{Pairs: []view.Pair{{Key: "record", Value: clears}, {Key: "since", Value: "\u2014"}}}},
		{Title: "calls", View: view.Table{
			Columns: []view.Column{{Name: "id"}, {Name: "record"}, {Name: "note"}},
			Rows:    [][]string{{"1", clears, "\u2014"}, {"2", "plain", "r\u00e9f"}},
		}},
		{Title: "tree", View: view.Tree{Roots: []view.Node{{Label: "a", Children: []view.Node{{Label: clears}}}}}},
		{Title: "text", View: view.Text{Body: "one \u2014 two\n" + clears}},
	}, Warnings: []view.Error{{Code: "a.b", Message: "what " + clears + " holds"}}}
	for name, o := range map[string]Options{
		"an answer": {}, "a question": {Question: true}, "a tile": {Tile: true}, "a list that is walked": {Cursor: true, KeepGrid: true},
	} {
		o.Width, o.NoColor, o.Screen, o.ASCII, o.Spell = 80, true, true, true, true
		var b strings.Builder
		if err := Render(&b, page, o); err != nil {
			t.Fatal(err)
		}
		if outsideASCII(b.String()) || !strings.Contains(b.String(), `x\u00dbH\u00db2J`) {
			t.Errorf("%s:\n%s", name, b.String())
		}
		// The dash of a cell with nothing in it says nothing, and is not a value to spell.
		if strings.Contains(b.String(), `since   \u2014`) || strings.Contains(b.String(), `J  \u2014`) {
			t.Errorf("%s spells the dash of an empty cell out:\n%s", name, b.String())
		}
	}
	var b strings.Builder
	refused := &view.Error{Code: "grant.from.standing", Message: "claude holds " + clears + " already", Hint: "wait \u2014 or revoke"}
	if err := RenderError(&b, refused, Options{NoColor: true, Width: 80, Spell: true}); err != nil || outsideASCII(b.String()) {
		t.Errorf("a refusal: %v\n%s", err, b.String())
	}
	one, err := Inspect(view.Table{Columns: []view.Column{{Name: "id"}, {Name: "record"}}, Rows: [][]string{{"1", clears}}}, 0,
		InspectOptions{Width: 60, NoColor: true, ASCII: true, Spell: true})
	if err != nil || outsideASCII(one.Text) || !strings.Contains(one.Text, `x\u00dbH\u00db2J`) {
		t.Errorf("a row drawn whole: %v\n%s", err, one.Text)
	}
}

// What a program reads is the bytes it always was, and so is a terminal's that reads UTF-8.
func TestOnlyADrawingIsSpelledOut(t *testing.T) {
	v := view.Text{Body: "r\u00e9f\u00e9rence"}
	for name, o := range map[string]Options{
		"json": {Format: JSON, Spell: true}, "md": {Format: Markdown, Spell: true}, "yaml": {Format: YAML, Spell: true},
		"csv": {Format: CSV, Spell: true}, "a terminal drawn in ASCII": {ASCII: true, Screen: true},
	} {
		var b strings.Builder
		if err := Render(&b, v, o); err != nil || !strings.Contains(b.String(), "r\u00e9f\u00e9rence") {
			t.Errorf("%s: %v %q", name, err, b.String())
		}
	}
}

// A character that is spelled out is six cells and more, and the stop of a tab is counted from
// what is on its line by then.
func TestATabStandsBehindWhatIsSpelledOut(t *testing.T) {
	o := Options{NoColor: true, Screen: true, ASCII: true, Spell: true, Width: 80}
	const line, want = "\u00e9\tb", `\u00e9  b`
	var text, refused strings.Builder
	if err := Render(&text, view.Text{Body: line}, o); err != nil || !strings.Contains(text.String(), want) {
		t.Errorf("a text: %v %q, want %q in it", err, text.String(), want)
	}
	if err := RenderError(&refused, &view.Error{Code: "a.b", Message: line}, o); err != nil || !strings.Contains(refused.String(), want) {
		t.Errorf("a refusal: %v %q, want %q in it", err, refused.String(), want)
	}
}
