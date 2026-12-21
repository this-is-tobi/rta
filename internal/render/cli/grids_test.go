package cli

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A host that scrolls a drawing keeps a grid's headings on screen while its
// rows go under them, and has to know where they are in it to do so.
func TestGridsFindEachGridAndItsHeadingInADrawing(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{Title: "Lead", View: view.Text{Body: "said above\nthe tables"}},
		{Title: "Tree", View: view.Tree{Roots: []view.Node{{Label: "root", Children: []view.Node{{Label: "a"}, {Label: "b"}}}}}},
		{Title: "Short", View: view.Table{Columns: []view.Column{{Name: "id"}, {Name: "task"}}, Rows: [][]string{{"1", "one"}, {"2", "two"}}}},
		{Title: "Tall", View: view.Table{Columns: []view.Column{{Name: "id"}, {Name: "note"}}, Rows: [][]string{{"1", "a\nb"}, {"2", "c"}}}},
	}}
	for _, color := range []bool{false, true} {
		var lines []string
		if color {
			var buf strings.Builder
			if err := Render(&buf, page, Options{Format: Pretty, Width: 60, Screen: true}); err != nil {
				t.Fatal(err)
			}
			lines = strings.Split(buf.String(), "\n")
		} else {
			out, _ := renderWidth(t, page, Options{Width: 60, Screen: true})
			lines = strings.Split(out, "\n")
		}
		grids := Grids(lines, false)
		if len(grids) != 2 {
			t.Fatalf("color %v: found %d grids, want 2: %+v\n%s", color, len(grids), grids, strings.Join(lines, "\n"))
		}
		for n, g := range grids {
			plain := func(i int) string { return stripped(lines[i]) }
			if !strings.HasPrefix(plain(g.Top), "╭") || !strings.Contains(plain(g.Top+1), "ID") ||
				!strings.HasPrefix(plain(g.Body-1), "├") || !strings.HasPrefix(plain(g.Bottom), "╰") {
				t.Errorf("color %v: grid %d is %+v, which is not its top, its body and its bottom:\n%s", color, n, g, strings.Join(lines, "\n"))
			}
			if !strings.Contains(plain(g.Body), "1") {
				t.Errorf("color %v: grid %d's body opens on %q, not its first row", color, n, plain(g.Body))
			}
		}
		if grids[0].Ruled || !grids[1].Ruled {
			t.Errorf("color %v: rules between rows are %v and %v, want only the grid of several lines a row ruled", color, grids[0].Ruled, grids[1].Ruled)
		}
	}

	narrow, _ := renderWidth(t, findingsTable(), Options{Width: 60, Fill: true})
	if got := Grids(strings.Split(narrow, "\n"), false); len(got) != 0 {
		t.Errorf("records were taken for a grid: %+v", got)
	}
	ascii, _ := renderWidth(t, sampleTable, Options{Width: 60, ASCII: true})
	if got := Grids(strings.Split(ascii, "\n"), true); len(got) != 1 {
		t.Errorf("a grid drawn in ASCII was not found: %+v\n%s", got, ascii)
	}
}

func stripped(s string) string { return strings.TrimSpace(ansi.Strip(s)) }
