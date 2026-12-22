package cli

import (
	"bytes"
	"slices"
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

// callsTable is a record of calls: a number to open one by, and columns that ask
// for more than eighty cells between them.
func callsTable() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Seq", Kind: view.KindNumber, Role: view.RoleID},
		{Name: "At", Kind: view.KindTimestamp},
		{Name: "Capability", Role: view.RoleTitle},
		{Name: "Agent"},
		{Name: "Record"},
		{Name: "Result", Kind: view.KindStatus},
	}}
	t.Add(view.Count(1041), view.Plain("06:10:13"), view.Plain("kv.get"), view.Plain("claude"),
		view.Plain("app/orbit-api/db-password-for-the-replica"), view.Plain("refused · no grant"))
	t.Add(view.Count(1042), view.Plain("06:10:15"), view.Plain("note.show"), view.Plain("copilot"),
		view.Plain("—"), view.Plain("refused · bad argument"))
	return t
}

// The id is what the next command is given, so it is not what a narrow terminal
// gives up to keep a longer value whole: the long value is cut, as it is for any
// column that declares no priority. Where the columns do not fit side by side
// even so, the table is records, which say the id beside the title.
func TestAnIDIsGivenUpOnlyByAPriorityOfItsOwn(t *testing.T) {
	grids := 0
	for width := 30; width <= 160; width++ {
		o := Options{Width: width, Screen: true}
		p := Fit(callsTable(), o)
		if slices.ContainsFunc(p.Hidden, func(h HiddenColumn) bool { return h.Name == "Seq" }) {
			t.Errorf("%d cells: the number a call is opened by is hidden", width)
		}
		out, _ := renderWidth(t, callsTable(), o)
		for _, seq := range []string{"1041", "1042"} {
			if !strings.Contains(out, seq) {
				t.Errorf("%d cells: %s is not drawn:\n%s", width, seq, out)
			}
		}
		if p.Layout == LayoutGrid && width <= 80 {
			grids++
		}
	}
	if grids == 0 {
		t.Error("the calls are never a grid up to 80 cells, so the ids were kept by the blocks")
	}

	ranked := callsTable()
	ranked.Columns[0].Priority = 1
	if out := prettyAt(t, ranked, 80); !strings.Contains(out, "hidden to fit: Seq") {
		t.Errorf("an id that declares a priority is not given up by it:\n%s", out)
	}
}

// A list whose rows are acted on where they are drawn is not where an id is typed,
// so a long one goes before the reason of a status does. A number is how a row is
// spoken of there too, and stays.
func TestAKeptGridGivesUpALongIDAndKeepsAShortOne(t *testing.T) {
	short := callsTable()
	if got := shownNames(short, Fit(short, keepOpts(76))); !slices.Contains(got, "Seq") {
		t.Errorf("the number of a call is given up: %v", got)
	}
	long := callsTable()
	for i := range long.Rows {
		long.Rows[i][0] = "call_01JFZK3Q8F7M2N4P6R8T0V" + long.Rows[i][0]
	}
	p := Fit(long, keepOpts(100))
	if got := shownNames(long, p); slices.Contains(got, "Seq") || !slices.Contains(got, "Result") {
		t.Errorf("a long id is kept beside what a row is read for: %v", got)
	}
	if !slices.ContainsFunc(p.Hidden, func(h HiddenColumn) bool { return h.Name == "Seq" }) {
		t.Errorf("the id given up is not named: %v", p.Hidden)
	}
}

// An id a person can type is let in whole before a column that declared it can
// be done without is let in at all: cut in its middle it names nothing. One that
// is only ever copied, a digest or a UUID, is cut for them as it was.
func TestAnIDThatIsTypedIsWholeBeforeAnOptionalColumnIsLetIn(t *testing.T) {
	build := func(id string) view.Table {
		tbl := view.Table{Columns: []view.Column{
			{Name: "Run", Role: view.RoleID}, {Name: "Job", Role: view.RoleTitle},
			{Name: "Host", Priority: 2}, {Name: "Team", Priority: 1},
		}}
		tbl.Add(view.Plain(id), view.Plain("nightly-integration-tests-of-the-platform"), view.Plain("runner-eu-west-1-large"), view.Plain("platform-reliability"))
		tbl.Add(view.Plain(strings.Replace(id, "1", "2", 1)), view.Plain("nightly-build"), view.Plain("runner-eu-west-1-small"), view.Plain("platform-reliability"))
		return tbl
	}
	typed, copied := build("run-1048576-attempt-3"), build("6f1d2c3b-9a8e-4f70-b1c2-d3e4f5a6b7c8")
	for width := 50; width <= 160; width++ {
		p := Fit(typed, Options{Width: width})
		if p.Layout != LayoutGrid {
			continue
		}
		if got := widthOf(typed, p, "Run"); got < len("run-1048576-attempt-3") && len(p.Cols) > 2 {
			t.Errorf("%d cells: the id is cut to %d beside %v", width, got, shownNames(typed, p))
		}
	}
	if p := Fit(copied, Options{Width: 80}); !slices.Contains(shownNames(copied, p), "Team") || widthOf(copied, p, "Run") >= 36 {
		t.Errorf("a UUID at its whole width keeps the other columns off: %v, %d cells", shownNames(copied, p), widthOf(copied, p, "Run"))
	}
}

// A short id is whole before the title has more than the least it is read in: the
// next command is given the one, and the other still says which row it is.
func TestAShortIDIsWholeBeforeTheTitleHasHalfTheLine(t *testing.T) {
	const id = "run-1048576-attempt-3"
	tbl := view.Table{Columns: []view.Column{
		{Name: "Run", Role: view.RoleID}, {Name: "Job", Role: view.RoleTitle}, {Name: "Branch"},
	}}
	tbl.Add(view.Plain(id), view.Plain("nightly integration tests of the whole platform in every region"), view.Plain("release-2026"))
	p := Fit(tbl, Options{Width: 60})
	if p.Layout != LayoutGrid || widthOf(tbl, p, "Run") != len(id) {
		t.Errorf("the id is drawn %d cells wide of %d, beside a title of %d", widthOf(tbl, p, "Run"), len(id), widthOf(tbl, p, "Job"))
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
