package cli

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A host that scrolls a drawing keeps a grid's headings on screen while its
// rows go under them, and has to know where they are in it to do so.
func TestRenderGridsSaysWhereEachGridAndItsHeadingAre(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{Title: "Lead", View: view.Text{Body: "said above\nthe tables"}},
		{Title: "Tree", View: view.Tree{Roots: []view.Node{{Label: "root", Children: []view.Node{{Label: "a"}, {Label: "b"}}}}}},
		{Title: "Short", View: view.Table{Columns: []view.Column{{Name: "id"}, {Name: "task"}}, Rows: [][]string{{"1", "one"}, {"2", "two"}}}},
		{Title: "Tall", View: view.Table{Columns: []view.Column{{Name: "id"}, {Name: "note"}}, Rows: [][]string{{"1", "a\nb"}, {"2", "c"}}}},
	}}
	for _, color := range []bool{false, true} {
		var buf strings.Builder
		grids, err := RenderGrids(&buf, page, Options{Format: Pretty, Width: 60, Screen: true, NoColor: !color, Cursor: true})
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(buf.String(), "\n")
		if len(grids) != 2 {
			t.Fatalf("color %v: found %d grids, want 2: %+v\n%s", color, len(grids), grids, buf.String())
		}
		plain := func(i int) string { return stripped(lines[i]) }
		for n, g := range grids {
			if plain(g.Heading) != "ID  TASK" && plain(g.Heading) != "ID  NOTE" {
				t.Errorf("color %v: grid %d's heading is %q", color, n, plain(g.Heading))
			}
			if g.Body != g.Heading+1 || !strings.HasPrefix(plain(g.Body), "1") {
				t.Errorf("color %v: grid %d's rows open on %q, not its first row", color, n, plain(g.Body))
			}
		}
		if plain(grids[0].End) != "2   two" {
			t.Errorf("color %v: the first grid ends on %q, not its last row", color, plain(grids[0].End))
		}
		// The second grid's rows take a line each and a rule between them.
		if grids[1].End-grids[1].Body != 3 || plain(grids[1].End) != "2   c" {
			t.Errorf("color %v: the second grid's rows are lines %d to %d, ending on %q", color, grids[1].Body, grids[1].End, plain(grids[1].End))
		}
	}

	var narrow strings.Builder
	if got, _ := RenderGrids(&narrow, findingsTable(), Options{Format: Pretty, NoColor: true, Width: 60}); len(got) != 0 {
		t.Errorf("records were taken for a grid: %+v\n%s", got, narrow.String())
	}
}

func stripped(s string) string { return strings.TrimSpace(ansi.Strip(s)) }
