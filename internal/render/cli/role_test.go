package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A log whose first column is a time and whose second says what happened: the
// shape that heads a block with "15:21:24" when nothing says which column
// names the row.
func eventsTable(roles bool) view.Table {
	t := view.Table{
		Columns: []view.Column{
			{Name: "When", Priority: 3},
			{Name: "What"},
			{Name: "Where", Priority: 2},
			{Name: "Who", Priority: 1},
		},
		Rows: [][]string{
			{"2026-03-14 10:21:44", "restart the ingress controller", "cluster-east", "ada"},
			{"2026-03-14 10:22:09", "drain the node pool", "cluster-west", "grace"},
		},
		Total: 2,
	}
	if roles {
		t.Columns[1].Role = view.RoleTitle
	}
	return t
}

func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

// The title is the column a narrow terminal keeps, and a column 0 that is not
// the title is as droppable as any other: the time went first, not the thing
// that happened.
func TestADeclaredTitleIsKeptAtANarrowWidthAndColumnZeroIsGivenUpInsteadOfIt(t *testing.T) {
	gaveUpTheTime := false
	for width := 30; width <= 120; width++ {
		out := prettyAt(t, eventsTable(true), width)
		if !strings.Contains(out, "WHAT") && !strings.Contains(flat(out), "restart the ingress controller") {
			t.Fatalf("width %d: the title was given up:\n%s", width, out)
		}
		if _, names, found := strings.Cut(out, "hidden to fit: "); found && strings.Contains(strings.SplitN(names, "\n", 2)[0], "When") {
			gaveUpTheTime = true
			if strings.Contains(out, "WHEN") {
				t.Errorf("width %d: a column named as hidden is still drawn:\n%s", width, out)
			}
		}
	}
	if !gaveUpTheTime {
		t.Errorf("column 0 was never given up although it is not the title and has the highest priority")
	}
}

func TestAColumnZeroThatIsTheFirstTitleIsStillNeverGivenUp(t *testing.T) {
	tbl := eventsTable(false)
	for width := 30; width <= 120; width++ {
		out := prettyAt(t, tbl, width)
		if _, names, found := strings.Cut(out, "hidden to fit: "); found && strings.Contains(strings.SplitN(names, "\n", 2)[0], "When") {
			t.Fatalf("width %d: the first column was given up with no title declared:\n%s", width, out)
		}
	}
}

// A table that declares no role is headed by its first column and listed
// exactly as it was.
func TestATableThatDeclaresNoRoleIsHeadedByItsFirstColumn(t *testing.T) {
	out := prettyAt(t, eventsTable(false), 30)
	if isGrid(out) {
		t.Fatalf("still a grid at 30 cells:\n%s", out)
	}
	if !strings.Contains(out, "2026-03-14 10:21:44") || strings.Index(out, "2026-03-14 10:21:44") > strings.Index(out, "restart") {
		t.Errorf("the first column no longer heads the block:\n%s", out)
	}
}

func notesTable() view.Table {
	return view.Table{
		Columns: []view.Column{
			{Name: "ID", Kind: view.KindNumber, Role: view.RoleID},
			{Name: "Note", Role: view.RoleTitle},
			{Name: "Tags"},
			{Name: "Body"},
		},
		Rows: [][]string{
			{"7", "buy oat milk for the week", "home", "the long-life one, two cartons, not the barista edition"},
			{"12", "renew the domain", "ops, money", "it lapses at the end of the month and the registrar sends nothing"},
		},
		Total: 2,
	}
}

// A block is headed by the title and followed by the id, instead of by whatever
// is first: the number comes after the words a person read the note by, and is
// not repeated as a field of its own beneath them.
func TestARecordIsHeadedByItsTitleAndFollowedByItsID(t *testing.T) {
	out := prettyAt(t, notesTable(), 40)
	if isGrid(out) {
		t.Fatalf("still a grid at 40 cells:\n%s", out)
	}
	var heads []string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   ") {
			heads = append(heads, strings.TrimSpace(line))
		}
	}
	want := []string{"buy oat milk for the week · 7", "renew the domain · 12"}
	if len(heads) != len(want) || heads[0] != want[0] || heads[1] != want[1] {
		t.Errorf("block headings = %q, want %q\n%s", heads, want, out)
	}
	for _, label := range []string{"id ", "note "} {
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), label) && strings.HasPrefix(line, "    ") {
				t.Errorf("the title or the id was repeated as a field (%q):\n%s", line, out)
			}
		}
	}
	for _, field := range []string{"tags", "body"} {
		if !strings.Contains(out, "    "+field) {
			t.Errorf("the %s field is missing:\n%s", field, out)
		}
	}
}

// With no title declared, the id still stays off the head of the block: the
// first column that is not an id names the row.
func TestADeclaredIDNeverHeadsABlockEvenWithNoTitle(t *testing.T) {
	tbl := notesTable()
	tbl.Columns[1].Role = view.RoleNone
	out := prettyAt(t, tbl, 40)
	if !strings.Contains(out, "  buy oat milk for the week · 7") {
		t.Errorf("the block was not headed by the first column that is not an id:\n%s", out)
	}
}

func TestARecordsIDIsDrawnMutedAndItsTitleIsNot(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, notesTable(), Options{Format: Pretty, Width: 40}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), theme.Subtle.Render(" · 12")) {
		t.Errorf("the id is not drawn muted:\n%q", buf.String())
	}
	if strings.Contains(buf.String(), theme.Subtle.Render("renew the domain")) {
		t.Errorf("the title was muted too:\n%q", buf.String())
	}
}

// The selected block is marked on the title's line, id and all, and the id
// keeps the band the title has: a heading half in a highlight reads as two.
func TestTheSelectedRecordKeepsItsMarkerAndItsIDOnTheTitlesLine(t *testing.T) {
	out, _ := renderWidth(t, notesTable(), Options{Width: 40, Highlight: RowMark{Row: 2}})
	if !strings.Contains(out, "▸ renew the domain · 12") {
		t.Errorf("the selected block's heading lost its marker or its id:\n%s", out)
	}
	if !strings.Contains(out, "  buy oat milk for the week · 7") || strings.Contains(out, "▸ buy") {
		t.Errorf("the block that is not selected was marked:\n%s", out)
	}

	var buf bytes.Buffer
	if err := Render(&buf, notesTable(), Options{Format: Pretty, Width: 40, Highlight: RowMark{Row: 2}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), theme.Subtle.Background(theme.Faint).Render(" · 12")) {
		t.Errorf("the id is outside the selected block's band:\n%q", buf.String())
	}
}

// An id that does not fit beside its title goes on the line below it, rather
// than pushing the title's wrapped lines about, or cutting the title to less
// than tells it apart; where values are cut, it is cut by its middle there.
func TestAnIDTooWideForTheTitlesLineIsDrawnBelowIt(t *testing.T) {
	tbl := notesTable()
	tbl.Rows[0][0] = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b"
	for wrap, width := range map[bool]int{true: 44, false: 40} {
		out, widest := renderWidth(t, tbl, Options{Width: width, Wrap: wrap})
		if isGrid(out) {
			t.Fatalf("wrap %v: a grid at %d:\n%s", wrap, width, out)
		}
		if widest > width {
			t.Errorf("wrap %v: a line ran to %d cells:\n%s", wrap, widest, out)
		}
		lines := strings.Split(out, "\n")
		below := -1
		for i, line := range lines {
			if strings.TrimSpace(line) == "buy oat milk for the week" {
				below = i + 1
			}
		}
		switch {
		case below < 0:
			t.Errorf("wrap %v: the title is not on a line of its own:\n%s", wrap, out)
		case wrap && !strings.Contains(lines[below], "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b"):
			t.Errorf("wrap %v: the id is not on the line below its title:\n%s", wrap, out)
		case !wrap && (!strings.HasPrefix(strings.TrimSpace(lines[below]), "9f86d08") || !strings.Contains(lines[below], "…") || !strings.HasSuffix(lines[below], "4f1b")):
			t.Errorf("wrap %v: the id is not on the line below its title, cut by its middle:\n%s", wrap, out)
		}
	}
}

// The wide grid is not records, and it draws every column of a table in the
// order it was declared in: a role changes what is kept and what heads a
// block, never where a column sits.
func TestRolesDoNotMoveColumnsInTheGrid(t *testing.T) {
	out := prettyAt(t, notesTable(), 200)
	if !isGrid(out) {
		t.Fatalf("not a grid at 200 cells:\n%s", out)
	}
	head := strings.Split(out, "\n")[1]
	if strings.Index(head, "ID") > strings.Index(head, "NOTE") || strings.Index(head, "NOTE") > strings.Index(head, "TAGS") {
		t.Errorf("columns moved:\n%s", out)
	}
}
