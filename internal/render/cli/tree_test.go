package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// filesTree is a tree of three levels, one of its labels and one of its details too
// long for a narrow screen.
func filesTree() view.Tree {
	return view.Tree{Roots: []view.Node{
		{Label: "src/", Detail: "~/src", Children: []view.Node{
			{Label: "docs/", Children: []view.Node{
				{Label: "guide.md", Detail: "2 KiB", Ref: "docs/guide.md"},
				{Label: "an-introduction-to-the-whole-of-it.md", Detail: "14 KiB, read by nobody since it was written", Ref: "docs/an-introduction-to-the-whole-of-it.md"},
			}},
			{Label: "main.go", Detail: "1 KiB", Ref: "main.go"},
		}},
		{Label: "etc/"},
	}}
}

// What a terminal and a pipe are given of a tree is what they always were: nothing of
// a cursor's is in it, and its layout is spelled out so that a change to one of the two
// ways a tree is drawn is seen to be a change to this one.
func TestATreeWithNoCursorIsDrawnToItsWidthWithNoRoomForOne(t *testing.T) {
	for name, c := range map[string]struct {
		o    Options
		want []string
	}{
		"natural width": {Options{}, []string{
			"src/ ~/src",
			"├── docs/",
			"│   ├── guide.md 2 KiB",
			"│   └── an-introduction-to-the-whole-of-it.md 14 KiB, read by nobody since it was written",
			"└── main.go 1 KiB",
			"etc/",
		}},
		"forty cells": {Options{Width: 40}, []string{
			"src/ ~/src",
			"├── docs/",
			"│   ├── guide.md 2 KiB",
			"│   └──",
			"│       an-introduction-to-the-whole-of-",
			"│       it.md",
			"│       14 KiB, read by nobody since it",
			"│       was written",
			"└── main.go 1 KiB",
			"etc/",
		}},
	} {
		c.o.Format, c.o.NoColor = Pretty, true
		d, err := Draw(filesTree(), c.o)
		if err != nil {
			t.Fatal(err)
		}
		if want := strings.Join(c.want, "\n") + "\n"; d.Text != want {
			t.Errorf("%s: drawn\n%s\nwant\n%s", name, d.Text, want)
		}
		if len(d.Marks) != 0 {
			t.Errorf("%s: a drawing nothing walks says where its nodes are: %v", name, d.Marks)
		}
	}
}

// Under a cursor every node keeps the two cells its marker goes in, whichever node it
// is on, and each is one mark over all of its lines, numbered down the drawing.
func TestATreeUnderACursorSaysWhereItsNodesAre(t *testing.T) {
	o := Options{Format: Pretty, NoColor: true, Screen: true, Width: 42, Cursor: true, Highlight: RowMark{Row: 4}}
	d, err := Draw(filesTree(), o)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"  src/ ~/src",
		"  ├── docs/",
		"  │   ├── guide.md 2 KiB",
		"▸ │   └──",
		"  │       an-introduction-to-the-whole-of-",
		"  │       it.md",
		"  │       14 KiB, read by nobody since it",
		"  │       was written",
		"  └── main.go 1 KiB",
		"  etc/",
	}, "\n") + "\n"
	if d.Text != want {
		t.Errorf("drawn\n%s\nwant\n%s", d.Text, want)
	}
	marks := []Mark{{Row: 0, Line: 0, Lines: 1}, {Row: 1, Line: 1, Lines: 1}, {Row: 2, Line: 2, Lines: 1},
		{Row: 3, Line: 3, Lines: 5}, {Row: 4, Line: 8, Lines: 1}, {Row: 5, Line: 9, Lines: 1}}
	if len(d.Marks) != len(marks) {
		t.Fatalf("%d marks for %d nodes: %v", len(d.Marks), len(marks), d.Marks)
	}
	for i, m := range marks {
		if d.Marks[i] != m {
			t.Errorf("node %d is marked %+v, want %+v", i, d.Marks[i], m)
		}
	}
}

// The band is as wide as the pane on every line of the node and closed at the end of
// each, and what is coloured without it is coloured in it.
func TestTheNodeUnderTheCursorIsInABandOnEveryLineOfIt(t *testing.T) {
	const width = 42
	d, err := Draw(filesTree(), Options{Format: Pretty, Screen: true, Width: width, Cursor: true, Highlight: RowMark{Row: 4}})
	if err != nil {
		t.Fatal(err)
	}
	lines, m := strings.Split(d.Text, "\n"), d.Marks[3]
	for i, line := range lines[m.Line : m.Line+m.Lines] {
		if ansi.StringWidth(line) != width {
			t.Errorf("line %d of the node is %d cells of %d: %q", i, ansi.StringWidth(line), width, line)
		}
		for _, run := range strings.SplitAfter(line, "\x1b[m") {
			if ansi.Strip(run) != "" && !strings.Contains(run, "48;") {
				t.Errorf("line %d of the node leaves the band at %q", i, run)
			}
		}
	}
	if muted := theme.Subtle.Background(theme.Faint).Render("was written"); !strings.Contains(d.Text, muted) {
		t.Errorf("a detail is not drawn muted in the band:\n%q", d.Text)
	}
	for i, line := range lines {
		if n := strings.Count(line, "\x1b["); n%2 != 0 {
			t.Errorf("line %d ends with a colour on: %q", i, line)
		}
	}
}

// The node a step comes to is drawn alone, over a drawing of the whole tree: put
// together they are the drawing Draw makes, whatever the tree and the pane.
func TestANodeDrawnAgainUnderTheHighlightIsTheNodeDrawWouldDraw(t *testing.T) {
	highlighted := 0
	for seed := range uint64(80) {
		r := viewtest.Rand(seed)
		tree := viewtest.Tree(r)
		o := Options{Format: Pretty, Screen: true, Cursor: true, Width: 20 + r.IntN(80), NoColor: r.IntN(3) == 0, ASCII: r.IntN(3) == 0}
		highlighted += checkSteps(t, "a tree", tree, o)
		highlighted += checkSteps(t, "a tree on a page", view.Sections{Items: []view.Section{
			{ID: "facts", Title: "Facts", View: view.KeyValue{Pairs: []view.Pair{{Key: "a", Value: "b"}}}},
			{ID: "tree", Title: "Tree", View: tree},
			{ID: "rows", Title: "Rows", View: findingsTable()},
		}}, o)
	}
	if highlighted < 500 {
		t.Errorf("%d nodes were drawn again: the trees prove little", highlighted)
	}
}

// A key names one list of a page, the first that is one, as it does where every list is
// a table: a table under the key a tree has already is a list nothing points at, and so
// is a tree under a table's.
func TestAHighlightIsOnTheFirstListOfItsKeyWhateverItIs(t *testing.T) {
	rows := view.Table{Columns: []view.Column{{Name: "Name"}}, Rows: [][]string{{"one"}, {"two"}}}
	for name, c := range map[string]struct {
		first, second view.View
		want          string
	}{
		"a tree, then a table": {filesTree(), rows, "▸ src/ ~/src"},
		"a table, then a tree": {rows, filesTree(), "▸ one"},
	} {
		page := view.Sections{Items: []view.Section{{ID: "list", Title: "One", View: c.first}, {ID: "list", Title: "Two", View: c.second}}}
		d, err := Draw(page, Options{Format: Pretty, NoColor: true, Screen: true, Width: 60, Cursor: true, Highlight: RowMark{Section: "list", Row: 1}})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(d.Text, "▸") != 1 || !strings.Contains(d.Text, c.want+"\n") {
			t.Errorf("%s: drawn\n%s", name, d.Text)
		}
	}
}

// A tile is cut by counting the marks of its tables and facts, and a tree has none
// there, so a drawing that is not walked says nothing of its nodes on a page either.
func TestATreeOnAPageNothingWalksHasNoMarks(t *testing.T) {
	page := view.Sections{Items: []view.Section{{ID: "tree", Title: "Tree", View: filesTree()}}}
	d, err := Draw(page, Options{Format: Pretty, Screen: true, Tile: true, Width: 60})
	if err != nil || slices.ContainsFunc(d.Marks, func(m Mark) bool { return m.Row != TitleRow }) {
		t.Errorf("a tile's tree is marked %v (%v)", d.Marks, err)
	}
}
