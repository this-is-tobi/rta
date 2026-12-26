package cli

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

const packedJSON = `{"name":"orbit-api","replicas":3,"env":{"LOG_LEVEL":"info","REGION":"eu-west-3"},"ports":[80,443]}`

const laidJSON = `{
  "name": "orbit-api",
  "replicas": 3,
  "env": {
    "LOG_LEVEL": "info",
    "REGION": "eu-west-3"
  },
  "ports": [
    80,
    443
  ]
}`

// unindented is what is drawn, each line without the blanks it is set in by.
func unindented(drawn string) string {
	var lines []string
	for line := range strings.Lines(ansi.Strip(drawn)) {
		lines = append(lines, strings.TrimSpace(line))
	}
	return strings.Join(lines, "\n")
}

// shownWhole is value in each place a view shows one whole.
func shownWhole(value, syntax string) map[string]view.View {
	return map[string]view.View{
		"a text": view.Text{Body: value, Syntax: syntax},
		"a line": view.KeyValue{Pairs: []view.Pair{{Key: "value", Value: value, Syntax: syntax}}},
		"a page": view.Sections{Items: []view.Section{{ID: "a", Title: "a", View: view.Text{Body: value, Syntax: syntax}}}},
	}
}

// inspected is value in a row opened by itself, whose table has no way to say that one of
// its cells is a document.
func inspected(t *testing.T, cell string, opts InspectOptions) string {
	t.Helper()
	got, err := Inspect(view.Table{
		Columns: []view.Column{{Name: "ID"}, {Name: "Payload"}},
		Rows:    [][]string{{"7", cell}},
	}, 0, opts)
	if err != nil {
		t.Fatal(err)
	}
	return got.Text
}

func TestADocumentOnOneLineIsDrawnOverLines(t *testing.T) {
	for _, declared := range []string{"json", ""} {
		for where, v := range shownWhole(packedJSON, declared) {
			for _, plain := range []bool{false, true} {
				got := shownAs(t, v, Options{Screen: true, Width: 80, NoColor: plain})
				if !strings.Contains(unindented(got), unindented(laidJSON)) {
					t.Errorf("%s declared %q, without colour %v, is drawn\n%s", where, declared, plain, ansi.Strip(got))
				}
				if painted := strings.Contains(got, theme.AccentTxt.Render(`"orbit-api"`)); painted == plain {
					t.Errorf("%s declared %q, without colour %v: its strings are painted %v", where, declared, plain, painted)
				}
			}
		}
	}
	got := inspected(t, packedJSON, InspectOptions{Width: 60})
	if !strings.Contains(unindented(got), unindented(laidJSON)) || !strings.Contains(got, theme.AccentTxt.Render(`"orbit-api"`)) {
		t.Errorf("a row opened by itself has it drawn\n%s", got)
	}
}

// What it says is what was stored, in colours and over lines: a reader who takes it from
// the screen has the same document.
func TestADocumentDrawnIsTheDocument(t *testing.T) {
	exact := `{"id":12345678901234567890,"a":1,"a":2,"html":"<b>&</b>","deep":[[[[{"x":null}]]]],"spaced":"two  blanks","long":"a string with words enough to be broken over lines"}`
	got := ansi.Strip(shownAs(t, view.Text{Body: exact}, Options{Screen: true, Width: 120}))
	var back strings.Builder
	for line := range strings.Lines(got) {
		back.WriteString(strings.TrimSpace(line))
	}
	if want := strings.ReplaceAll(exact, `":`, `": `); back.String() != want {
		t.Errorf("drawn it says\n%s\nwant\n%s", back.String(), want)
	}
}

func TestADocumentIsLeftOnItsLine(t *testing.T) {
	for name, tc := range map[string]struct {
		opts Options
		body string
	}{
		"it fits on":            {Options{Screen: true, Width: 200}, packedJSON},
		"written to a pipe":     {Options{NoColor: true, Width: 40}, packedJSON},
		"on a dashboard's tile": {Options{Screen: true, Width: 40, Tile: true}, packedJSON},
		"that is no document":   {Options{Screen: true, Width: 40}, `{"cut":"in the middle of a string that goes on and on and on`},
	} {
		got := ansi.Strip(shownAs(t, view.Text{Body: tc.body}, tc.opts))
		if strings.Contains(got, "\n  \"") {
			t.Errorf("a document %s is laid out:\n%s", name, got)
		}
	}
	// A listing is read down its rows, in a grid and in blocks, where its columns do not fit.
	for _, columns := range [][]view.Column{
		{{Name: "ID"}, {Name: "Payload"}},
		{{Name: "ID"}, {Name: "Payload"}, {Name: "Collection"}, {Name: "Created By"}, {Name: "Description"}, {Name: "Shard"}},
	} {
		list := view.Table{Columns: columns}
		for _, id := range []string{"7", "8"} {
			list.Rows = append(list.Rows, append([]string{id, packedJSON}, slices.Repeat([]string{"some-long-name"}, len(columns)-2)...))
		}
		got := ansi.Strip(shownAs(t, list, Options{Screen: true, Width: 40, Wrap: true}))
		if blocks := strings.Contains(got, "description"); blocks != (len(columns) > 2) {
			t.Fatalf("a table of %d columns is drawn in blocks: %v\n%s", len(columns), blocks, got)
		}
		if strings.Contains(got, `"replicas": 3`) {
			t.Errorf("a listing lays a cell out:\n%s", got)
		}
	}
	// Whoever wrote it over lines chose them.
	theirs := "{\n\"" + `a":1, "b":{"c":` + "2}\n}"
	if got := ansi.Strip(shownAs(t, view.Text{Body: theirs}, Options{Screen: true, Width: 12})); !strings.Contains(got, `"a":1`) {
		t.Errorf("a document already on several lines is laid out again:\n%s", got)
	}
}

// What a program reads is the value: the layout is for a screen alone.
func TestADocumentIsWrittenAsItIsToAProgram(t *testing.T) {
	page := view.KeyValue{Pairs: []view.Pair{{Key: "value", Value: packedJSON}}}
	var read view.KeyValue
	if err := json.Unmarshal([]byte(shownAs(t, page, Options{Format: JSON, Screen: true, Width: 40})), &read); err != nil {
		t.Fatal(err)
	}
	if read.Pairs[0].Value != packedJSON {
		t.Errorf("-o json says %q", read.Pairs[0].Value)
	}
}

// A line a producer graded says how the page is, and its colour is that and not the
// language of its words.
func TestAGradedLineIsNotADocument(t *testing.T) {
	kv := view.KeyValue{Pairs: []view.Pair{{Key: "answer", Value: `{"error":"down"}`, Status: "fail"}}}
	if got := shownAs(t, kv, Options{Screen: true, Width: 80}); !strings.Contains(got, theme.Grade(view.GradeFail).Render(`{"error":"down"}`)) {
		t.Errorf("a line that failed is drawn %q", got)
	}
}

func TestADocumentInARowKeepsToItsPane(t *testing.T) {
	for _, width := range []int{24, 40, 60, 100} {
		for i, line := range strings.Split(inspected(t, packedJSON, InspectOptions{Width: width}), "\n") {
			if n := lipgloss.Width(line); n > width {
				t.Errorf("at %d cells line %d takes %d: %q", width, i, n, ansi.Strip(line))
			}
		}
	}
}
