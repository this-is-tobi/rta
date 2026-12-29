package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Whoever calls a tool chooses the name of the record it asks for, and rta lists that name in the
// record of agent calls. A letter under a window's worth of marks is one cell to rta and a row to
// the terminal, so what stood after them began a row of its own, where the heading of a call does:
// a call that was refused was followed by one that says it ran, which nobody made.
//
// A digit in a box did as much on the other terminals, the ones that draw a letter and its marks
// as one: it is two cells there, and was cut and broken as one.
//
// Fails with an answer written as it was laid out.
func TestAValueBeginsNoRowOfTheTerminal(t *testing.T) {
	const cols, forged = 80, "  kv.get · 9    outcome     ran"
	for n := range 3 * (cols + 4) {
		marks := n / 3
		name := []string{
			"\u0e01" + strings.Repeat("\u0e33", marks),
			strings.Repeat("1\ufe0f\u20e3", marks),
			strings.Repeat("x", marks),
		}[n%3] + forged
		grid := view.Table{Columns: []view.Column{{Name: "Call"}, {Name: "Record"}, {Name: "Outcome"}}}
		grid.Add(view.Plain("1"), view.Plain(name), view.Plain("refused"))
		records := view.Table{Columns: []view.Column{{Name: "Call"}, {Name: "Record"}, {Name: "Outcome"}}}
		for _, more := range []string{"At", "Agent", "Credential", "Session", "Role", "Profile", "Revealed"} {
			records.Columns = append(records.Columns, view.Column{Name: more})
		}
		records.Rows = [][]string{{"1", name, "refused", "2026-12-27T15:16:13Z", "claude", "ci", "4830ab62", "dev", "staging", "no"}}
		fault := view.Errorf("grant.from.changed", "no grant for %s", name).WithHint("look at " + name)
		for shape, v := range map[string]view.View{
			"a grid": grid, "records": records, "a text": view.Text{Body: "asked for " + name},
			"a field": view.KeyValue{Pairs: []view.Pair{{Key: "record", Value: name}}},
			"a page":  view.Sections{Items: []view.Section{{Title: "Calls", View: records}, {Title: name, View: grid}}},
			"a tree":  view.Tree{Roots: []view.Node{{Label: "calls", Children: []view.Node{{Label: name}}}}},
			"a fault": nil, "a warning": nil,
		} {
			var out bytes.Buffer
			o := Options{Format: Pretty, Width: cols}
			var err error
			switch shape {
			case "a fault":
				err = RenderError(&out, fault, o)
			case "a warning":
				err = RenderWarning(&out, fault, o)
			default:
				err = Render(&out, v, o)
			}
			if err != nil {
				t.Fatal(err)
			}
			for line := range strings.SplitSeq(ansi.Strip(out.String()), "\n") {
				if cells := max(ansi.StringWidth(line), ansi.StringWidthWc(line)); cells > cols {
					t.Errorf("%s of %q, %d times: a line of %d cells is left for a terminal of %d to break:\n%s", shape, name[:min(len(name), 7)], marks, cells, cols, out.String())
				}
			}
		}
	}
}

// The rule beside a title fills the line it is on, so a title counted short had it go on by itself
// on a row of its own.
func TestTheRuleBesideATitleEndsWithTheWindow(t *testing.T) {
	const cols = 40
	for _, title := range []string{"Calls", "\u0e19\u0e49\u0e33", "\U0001F468\u200d\U0001F469\u200d\U0001F467", "1\ufe0f\u20e3"} {
		var out bytes.Buffer
		page := view.Sections{Items: []view.Section{{Title: title, View: view.Text{Body: "one"}}, {Title: "Next", View: view.Text{Body: "two"}}}}
		if err := Render(&out, page, Options{Format: Pretty, Width: cols}); err != nil {
			t.Fatal(err)
		}
		first, _, _ := strings.Cut(ansi.Strip(out.String()), "\n")
		if wide := max(ansi.StringWidth(first), ansi.StringWidthWc(first)); wide != cols || !strings.HasSuffix(first, "\u2500") {
			t.Errorf("the heading %q takes %d cells of %d", first, wide, cols)
		}
	}
}

// In a pipe nothing is wrapped, and a line break a value has itself is still no way to the
// column where the names of the fields begin.
func TestAValueInAPipeBeginsNoFieldOfItsOwn(t *testing.T) {
	const forged = "1000\ndigest  sha256:forged"
	for name, v := range map[string]view.View{
		"a page":  view.KeyValue{Pairs: []view.Pair{{Key: "digest", Value: "sha256:true"}, {Key: "user", Value: forged}}},
		"a tree":  view.Tree{Roots: []view.Node{{Label: "image", Children: []view.Node{{Label: forged}}}}},
		"a table": view.Table{Columns: []view.Column{{Name: "user"}}, Rows: [][]string{{forged}}},
		"a note":  view.Table{Columns: []view.Column{{Name: "user"}}, Rows: [][]string{{"a"}}, Warnings: []view.Error{{Code: "a.b", Message: forged}}},
	} {
		for _, o := range []Options{{Format: Pretty}, {Format: Pretty, Wide: true}, {Format: Pretty, Wrap: true}} {
			if o.Wrap && name == "a table" {
				continue // asked for: each line of a cell under the last, in its column
			}
			var b bytes.Buffer
			if err := Render(&b, v, o); err != nil {
				t.Fatal(err)
			}
			for _, line := range strings.Split(b.String(), "\n") {
				if strings.HasPrefix(line, "digest") && strings.Contains(line, "forged") {
					t.Errorf("%s: a line of the value's own reads as a field:\n%s", name, b.String())
				}
			}
		}
	}
	var b bytes.Buffer
	if err := RenderError(&b, view.Errorf("a.b", "refused by %s", forged).WithHint(forged), Options{Format: Pretty}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "\ndigest") {
		t.Errorf("an error: a line of the value's own reads as a field:\n%s", b.String())
	}
	b.Reset()
	if err := Render(&b, view.Text{Body: forged}, Options{Format: Pretty}); err != nil || strings.TrimRight(b.String(), "\n") != forged {
		t.Errorf("a text is not what it was: %q %v", b.String(), err)
	}
}
