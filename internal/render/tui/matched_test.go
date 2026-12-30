package tui

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/match"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Why an entry is in the list a query narrowed: the characters the query matched are
// underlined, in the catalogue under its filter, in the search box and in the command
// list, and they are the ones the matcher ranked the entry by.

// drawnRune is one character of a drawn line, and whether it is underlined.
type drawnRune struct {
	r      rune
	marked bool
}

// drawnRunes reads a line as a terminal does: what is written, and under which of the
// two attributes the marks are told by.
func drawnRunes(line string) []drawnRune {
	var out []drawnRune
	under := false
	for len(line) > 0 {
		if rest, ok := strings.CutPrefix(line, "\x1b["); ok {
			end := strings.IndexFunc(rest, func(r rune) bool { return r >= '@' && r <= '~' })
			if rest[end] == 'm' {
				under = underlinedAfter(under, rest[:end])
			}
			line = rest[end+1:]
			continue
		}
		r, size := utf8.DecodeRuneInString(line)
		out = append(out, drawnRune{r: r, marked: under})
		line = line[size:]
	}
	return out
}

func underlinedAfter(under bool, params string) bool {
	codes := strings.Split(params, ";")
	for i := 0; i < len(codes); i++ {
		switch codes[i] {
		case "", "0", "24":
			under = false
		case "4":
			under = true
		case "38", "48", "58":
			// A colour's own numbers follow: 5 and one, or 2 and three.
			if i+1 < len(codes) {
				n, _ := strconv.Atoi(codes[i+1])
				i += map[int]int{5: 2, 2: 4}[n]
			}
		}
	}
	return under
}

// bracketed is a drawn line with its marks written out, as the matcher's own tests have
// them: "gen.[pass]word".
func bracketed(runes []drawnRune) string {
	var b strings.Builder
	under := false
	for _, d := range append(slices.Clone(runes), drawnRune{}) {
		if d.marked != under {
			b.WriteString(map[bool]string{true: "[", false: "]"}[d.marked])
			under = d.marked
		}
		if d.r != 0 {
			b.WriteRune(d.r)
		}
	}
	return b.String()
}

// markedRunes is a text with the marks the matcher gives it.
func markedRunes(text string, marks []match.Mark) []drawnRune {
	var out []drawnRune
	for at, r := range text {
		out = append(out, drawnRune{r: r, marked: slices.ContainsFunc(marks, func(m match.Mark) bool { return m.Start <= at && at < m.End })})
	}
	return out
}

// assertMarked holds a row to the matcher: what the row draws of the text, which is the
// text from its first character on, is marked where the matcher marks it. It is how
// many characters of it the row draws.
func assertMarked(t *testing.T, where string, row []drawnRune, text string, by match.Result) int {
	t.Helper()
	want := markedRunes(text, by.Marks(text))
	from, most := 0, 0
	for i := range row {
		n := 0
		for i+n < len(row) && n < len(want) && row[i+n].r == want[n].r {
			n++
		}
		if n > most {
			from, most = i, n
		}
	}
	if got := row[from : from+most]; !slices.Equal(got, want[:most]) {
		t.Errorf("%s: %s, want %s", where, bracketed(got), bracketed(want[:most]))
	}
	return most
}

// matcherSays is what the matcher finds and how, asked past the TUI.
func matcherSays(query string, items []searchItem) map[int]match.Result {
	all := make([]match.Item, len(items))
	for i, it := range items {
		all[i] = match.Item(it)
	}
	out := map[int]match.Result{}
	for _, r := range match.Find(query, all) {
		out[r.Index] = r
	}
	if len(out) == 0 && len([]rune(strings.TrimSpace(query))) >= minTypoQuery {
		for _, r := range match.Nearest(query, all) {
			if r.Score >= match.Likely {
				out[r.Index] = r
			}
		}
	}
	return out
}

// foundBy is how the matcher finds one capability.
func foundBy(t *testing.T, query string, c plugin.Capability) match.Result {
	t.Helper()
	r, ok := matcherSays(query, []searchItem{itemOf(c)})[0]
	if !ok {
		t.Fatalf("%q does not find %s", query, c.ID)
	}
	return r
}

// markQueries are the ways to ask: a start, capitals, two words, a plural, a typing
// mistake, a synonym, a letter that is everywhere, and what would be an expression or a
// glob to a matcher that knew them.
var markQueries = []string{
	"pass", "PASS", "note a", "ports", "cpuu", "todo", "s", "net.hosts", "^gen.*(ss)?$", "[pass", `pass\`, "*.list", "kv get|",
}

// catalogueLines is the rows on the page in front, as they are drawn, with the
// capability of each.
func catalogueLines(m Model) (caps []plugin.Capability, lines []string) {
	// As the frame is divided, which the model settles after a message and a filter set
	// from here is none.
	rows, _ := m.catalogueRows(m.browseFooter())
	m.list.SetSize(m.width, rows)
	all := strings.Split(m.browseView(), "\n")
	first, last := m.list.Paginator.GetSliceBounds(len(m.list.VisibleItems()))
	body := all[1:]
	for len(body) > 0 && strings.TrimSpace(ansi.Strip(body[0])) == "" {
		body = body[1:]
	}
	for i, it := range m.list.VisibleItems()[first:last] {
		if c, ok := it.(capItem); ok {
			caps, lines = append(caps, c.c), append(lines, body[i])
		}
	}
	return caps, lines
}

func TestTheCatalogueMarksWhatItsFilterMatched(t *testing.T) {
	for _, width := range []int{60, 80, 200} {
		m, _ := catalogueAt(t, width, 40)
		for _, query := range markQueries {
			m.list.SetFilterText(query)
			caps, lines := catalogueLines(m)
			if len(caps) == 0 {
				t.Fatalf("premise: the catalogue lists nothing for %q", query)
			}
			ids, _, _ := m.catalogueColumns().columns(tableWidth(width))
			for i, c := range caps {
				where := fmt.Sprintf("at %d columns, %s on %s", width, query, c.ID)
				row, by := drawnRunes(lines[i]), foundBy(t, query, c)
				// One longer than its column is cut in the middle, and marked as far as that.
				if n := assertMarked(t, where, row, c.ID, by); n != len(c.ID) && len(c.ID) <= ids {
					t.Errorf("%s: premise: the ID is not on its row: %q", where, ansi.Strip(lines[i]))
				}
				assertMarked(t, where, row, c.Summary, by)
			}
		}
	}

	m, _ := catalogueAt(t, 120, 40)
	m.list.SetFilterText("pass")
	_, lines := catalogueLines(m)
	if row := bracketed(drawnRunes(lines[0])); !strings.Contains(row, "gen.[pass]word") || !strings.Contains(row, " random [pass]word") {
		t.Errorf("the first row for pass is\n%s\nwant the word marked in its ID and in its summary", row)
	}
}

// What the row had to cut, the line above the bar has: a summary whose matching word is
// past the edge of its column shows there why the row is listed.
func TestTheLineAboveTheBarMarksWhatTheRowCut(t *testing.T) {
	m := columnsModel(t, 80, 40)
	m.list.SetFilterText("日本語")
	_, lines := catalogueLines(m)
	if row := bracketed(drawnRunes(lines[0])); !strings.Contains(row, "…") || strings.Contains(row, "[") {
		t.Fatalf("premise: the word the filter found is cut from the row, and the row is\n%s", row)
	}
	if line := bracketed(drawnRunes(m.selectedLine(80, m.catalogueColumns()))); !strings.Contains(line, " [日本語]の説明文です") {
		t.Errorf("the line above the bar is\n%s\nwant the word marked", line)
	}
}

func TestAnIDCutInItsMiddleIsMarkedAtBothEnds(t *testing.T) {
	m := columnsModel(t, 80, 40)
	for query, want := range map[string]string{
		"provision":       "….[provision] ",
		"plugin":          "a-[plugin]-som",
		"plugin.provis":   "….[provis]ion ",
		"somebody.provis": "a-plugin-[somebody]-",
		// The word begins before the cut and ends after it.
		"named": "somebody-[nam]…",
	} {
		m.list.SetFilterText(query)
		caps, lines := catalogueLines(m)
		i := slices.IndexFunc(caps, func(c plugin.Capability) bool { return strings.HasSuffix(c.ID, ".provision") })
		if i < 0 {
			t.Fatalf("premise: %q does not list the capability", query)
		}
		row := bracketed(drawnRunes(lines[i]))
		if !strings.Contains(row, strings.TrimPrefix(want, "….")) || !strings.Contains(row, "…") {
			t.Errorf("%q: the row is\n%s\nwant %q", query, row, want)
		}
	}
	m.list.SetFilterText("named.provision")
	if line := bracketed(drawnRunes(m.selectedLine(80, m.catalogueColumns()))); !strings.Contains(line, "somebody-[named]-in-full.workspace.[provision]") {
		t.Errorf("the whole ID on the line above the bar is\n%s\nwant both words marked", line)
	}
}

// Nothing is marked where nothing was asked: no filter, a box that is open and empty,
// and one that was closed while its answer was on the way, which the list still takes.
func TestNothingIsMarkedWithNoQuery(t *testing.T) {
	m, _ := catalogueAt(t, 80, 40)
	opened := press(t, m, "/")
	late := m
	late.list.SetFilterText("pass")
	late.list.SetFilterState(list.Unfiltered)
	if late.list.FilterValue() != "pass" {
		t.Fatal("premise: the list keeps the answer to a filter that was closed")
	}
	for name, m := range map[string]Model{"no filter": m, "an empty box": opened, "a late answer": late} {
		if frame := bracketed(drawnRunes(m.browseView())); strings.Contains(frame, "[") {
			t.Errorf("%s: the catalogue has marks:\n%s", name, frame)
		}
	}
	for _, query := range []string{"", "   "} {
		m.mode, m.selected, m.query, m.searchEditing = modeDashboard, 0, query, true
		if box := bracketed(drawnRunes(m.renderSearchTile(80, true))); strings.Contains(box, "[") {
			t.Errorf("%q: the search box has marks:\n%s", query, box)
		}
		list := typed(t, openList(t, m), query)
		if box := bracketed(drawnRunes(strings.Join(list.commandsGeometry().lines, "\n"))); strings.Contains(box, "[") {
			t.Errorf("%q: the command list has marks:\n%s", query, box)
		}
	}
	m.query, m.searchEditing = "", false
	cleared := press(t, typed(t, openList(t, m), "e"), "ctrl+u")
	if box := bracketed(drawnRunes(strings.Join(cleared.commandsGeometry().lines, "\n"))); strings.Contains(box, "[") {
		t.Errorf("the command list keeps the marks of a query that was cleared:\n%s", box)
	}
}

func TestTheSearchBoxMarksWhatItFound(t *testing.T) {
	for _, width := range []int{60, 80, 200} {
		m, _ := realModel(t, width, 40)
		m.searchEditing = true
		for _, query := range append(slices.Clone(markQueries), "gen.password length=20", "system") {
			m.query, m.searchSel = query, 0
			if len(m.searchResults()) == 0 {
				t.Fatalf("premise: the search finds nothing for %q", query)
			}
			assertSearchMarked(t, m, width)
			// The end of a long answer as well: a row is marked by how it was found, and not
			// by how the first of the box was.
			m.searchSel = len(m.searchResults()) - 1
			assertSearchMarked(t, m, width)
		}
	}

	m, _ := realModel(t, 120, 40)
	m.searchEditing, m.query = true, "system"
	if box := bracketed(drawnRunes(m.renderSearchTile(120, true))); !strings.Contains(box, "sys.overview  [System] · One-screen host") {
		t.Errorf("the title that found the entry is not marked:\n%s", box)
	}
}

// assertSearchMarked holds each row the search box draws to the matcher.
func assertSearchMarked(t *testing.T, m Model, width int) {
	t.Helper()
	find, _ := searchCall(m.query, m.reg.Capability)
	window, _ := m.searchWindow(m.searchResults())
	lines := strings.Split(m.renderSearchTile(width, true), "\n")
	for i, c := range window {
		where := fmt.Sprintf("at %d columns, %s on %s", width, m.query, c.ID)
		row, by := drawnRunes(lines[2+i]), foundBy(t, find, c)
		if n := assertMarked(t, where, row, c.ID, by); n != len(c.ID) {
			t.Errorf("%s: premise: the ID is not on its row: %q", where, ansi.Strip(lines[2+i]))
		}
		assertMarked(t, where, row, c.Summary, by)
		if strings.Contains(ansi.Strip(lines[2+i]), "  "+c.Title+" · ") {
			assertMarked(t, where, row, c.Title+" · ", by)
		}
	}
}

// A row of the box is its ID, what it is for and what an agent needs, and at no width
// does one push another out of the frame: a long ID is cut in its middle, a summary
// after a word, and one that has no room to say anything is left out.
func TestARowOfTheSearchBoxFitsAtEveryWidth(t *testing.T) {
	for width := 44; width <= 200; width++ {
		m := columnsModel(t, width, 40)
		m.mode, m.selected, m.searchEditing = modeDashboard, 0, true
		for _, query := range []string{"workspace", "バックアップ", "unbroken"} {
			m.query = query
			window, _ := m.searchWindow(m.searchResults())
			if len(window) == 0 {
				t.Fatalf("premise: the search finds nothing for %q", query)
			}
			lines := strings.Split(plain(m.renderSearchTile(width, true)), "\n")
			for i, c := range window {
				line := lines[2+i]
				if got := lipgloss.Width(line); got != width {
					t.Errorf("at %d columns the row of %s is %d cells wide", width, c.ID, got)
				}
				if !strings.Contains(line, " "+permissionText(c, m.needOf(c))+" ") {
					t.Errorf("at %d columns the row of %s does not say what an agent needs: %q", width, c.ID, line)
				}
				if width < 60 {
					continue
				}
				_, rest, ok := strings.Cut(line, c.ID[strings.LastIndexByte(c.ID, '.')+1:]+" ")
				if !ok {
					t.Errorf("at %d columns the row of %s does not say what it does: %q", width, c.ID, line)
					continue
				}
				between := rest[:strings.LastIndex(rest, permissionText(c, m.needOf(c)))]
				if summary := strings.TrimSpace(between); summary != "" {
					assertCutAfterAWord(t, fmt.Sprintf("at %d columns, %s", width, c.ID), c.Summary, summary, lipgloss.Width(between)-2)
				}
			}
		}
	}
}

// commandRowsDrawn is the entries the command list draws, and the line of each.
func commandRowsDrawn(m Model) (entries []command, lines []string) {
	l, g := m.commands, m.commandsGeometry()
	for n := range g.rows {
		entries = append(entries, l.entries[l.shown[l.scroll+n]])
		lines = append(lines, g.lines[g.first-g.y+n])
	}
	return entries, lines
}

// The command list cuts as the search box does: an ID in its middle, and what is said of
// it after a word.
func TestARowOfTheCommandListFitsAtEveryWidth(t *testing.T) {
	for width := 60; width <= 200; width += 3 {
		m := columnsModel(t, width, 40)
		m.mode, m.selected = modeDashboard, 1
		m = typed(t, openList(t, m), "workspace")
		entries, lines := commandRowsDrawn(m)
		if len(entries) != 3 {
			t.Fatalf("premise: the command list has %d entries for the workspaces", len(entries))
		}
		g := m.commandsGeometry()
		for i, c := range entries {
			line := plain(lines[i])
			if got := lipgloss.Width(line); got != g.width {
				t.Errorf("at %d columns the row of %s is %d cells wide, want %d", width, c.label, got, g.width)
			}
			if leaf := c.label[strings.LastIndexByte(c.label, '.')+1:] + safetyGlyph(c.safety) + " "; !strings.Contains(line, leaf) {
				t.Errorf("at %d columns the row of %s does not say what it does: %q", width, c.label, line)
			}
			said, _, _ := strings.Cut(cellsFrom(line, lipgloss.Width("│ ▸ ")+g.label), c.source)
			if text := strings.TrimSpace(said); text != "" {
				assertCutAfterAWord(t, fmt.Sprintf("at %d columns, %s", width, c.label), c.detail, text, lipgloss.Width(said)-g.keyWidth-2)
			}
		}
	}
}

func TestTheCommandListMarksWhatItFound(t *testing.T) {
	for _, width := range []int{60, 80, 200} {
		m, _ := realModel(t, width, 40)
		m.selected = 1
		for _, query := range append(slices.Clone(markQueries), "system", "move", "theme") {
			open := typed(t, openList(t, m), query)
			items := make([]searchItem, len(open.commands.entries))
			for i, c := range open.commands.entries {
				items[i] = c.item
			}
			found := matcherSays(query, items)
			entries, lines := commandRowsDrawn(open)
			if len(entries) == 0 {
				t.Fatalf("premise: the command list finds nothing for %q", query)
			}
			for i, c := range entries {
				where := fmt.Sprintf("at %d columns, %s on %s", width, query, c.label)
				row, by := drawnRunes(lines[i]), found[open.commands.shown[open.commands.scroll+i]]
				if n := assertMarked(t, where, row, c.label, by); n == 0 {
					t.Errorf("%s: premise: the entry is not on its row: %q", where, ansi.Strip(lines[i]))
				}
				if c.detail != "" && width >= 80 {
					assertMarked(t, where, row, c.detail, by)
				}
			}
		}
	}

	m, _ := realModel(t, 120, 40)
	m.selected = 1
	for query, want := range map[string]string{
		"pass":   "gen.[pass]word",
		"system": "[System] · One-screen host",
		"theme":  "[theme]",
	} {
		open := typed(t, openList(t, m), query)
		if box := bracketed(drawnRunes(strings.Join(open.commandsGeometry().lines, "\n"))); !strings.Contains(box, want) {
			t.Errorf("%q: want %s in\n%s", query, want, box)
		}
	}
}

// A row that is cut inside the very word that found it is marked as far as it goes: what
// is left of the word is no longer what the query said, and asked of the row alone the
// matcher would find nothing there.
func TestAWordTheRowCutsIsMarkedAsFarAsItGoes(t *testing.T) {
	lists := map[string]func(m Model, query string) ([]plugin.Capability, []string){
		"the catalogue": func(m Model, query string) ([]plugin.Capability, []string) {
			m.list.SetFilterText(query)
			return catalogueLines(m)
		},
		"the search box": func(m Model, query string) ([]plugin.Capability, []string) {
			m.mode, m.selected, m.query, m.searchEditing = modeDashboard, 0, query, true
			return m.searchResults(), strings.Split(m.renderSearchTile(m.width, true), "\n")[2:]
		},
		"the command list": func(m Model, query string) (caps []plugin.Capability, lines []string) {
			m.mode, m.selected = modeDashboard, 1
			entries, lines := commandRowsDrawn(typed(t, openList(t, m), query))
			for _, c := range entries {
				caps = append(caps, c.cap)
			}
			return caps, lines
		},
	}
	for name, rows := range lists {
		for _, query := range []string{"バックアップを作成して保存先", strings.Repeat("unbroken", 5)} {
			inside := false
			for width := 60; width <= 120; width += 2 {
				caps, lines := rows(columnsModel(t, width, 40), query)
				if len(caps) != 1 {
					t.Fatalf("premise: %s has %d entries for %q", name, len(caps), query)
				}
				by := foundBy(t, query, caps[0])
				n := assertMarked(t, fmt.Sprintf("%s at %d columns, %s", name, width, query), drawnRunes(lines[0]), caps[0].Summary, by)
				if whole := markedRunes(caps[0].Summary, by.Marks(caps[0].Summary)); n > 0 && n < len(whole) && whole[n-1].marked && whole[n].marked {
					inside = true
				}
			}
			if !inside {
				t.Errorf("premise: %s cuts no row inside %q at any of these widths", name, query)
			}
		}
	}
}

// An entry that is listed because the query is its key has no word the query matched,
// and what a call typed into the line states is the person's own text.
func TestWhatNoWordOfTheQueryFoundIsNotMarkedInTheCommandList(t *testing.T) {
	m, _ := realModel(t, 120, 40)
	m.selected = 1

	keyed := typed(t, openList(t, m), "?")
	entries, lines := commandRowsDrawn(keyed)
	if len(entries) == 0 || !slices.Contains(entries[0].keys, "?") {
		t.Fatalf("premise: ? finds the entry of its key")
	}
	if row := bracketed(drawnRunes(lines[0])); strings.Contains(row, "[") {
		t.Errorf("an entry found by its key is marked:\n%s", row)
	}

	call := typed(t, openList(t, m), "note add title=note")
	entries, lines = commandRowsDrawn(call)
	if len(entries) == 0 {
		t.Fatal("premise: the call finds note.add")
	}
	if row := bracketed(drawnRunes(lines[0])); !strings.Contains(row, "[note].[add]") || !strings.Contains(row, " title=note ") {
		t.Errorf("the row of a call is\n%s\nwant its ID marked and what was typed for it not", row)
	}

	// `go to` is the list's own, and only the tile's name is what the query looked in.
	problem := command{kind: commandOpen, label: "db: down", detail: "go to go.mod", searched: "go.mod", source: sourceTile}
	problem.item = searchItem{ID: "db: down", Summary: "down go.mod"}
	call.commands = &commandList{entries: []command{problem}, query: "go"}
	call.commands.narrow()
	_, lines = commandRowsDrawn(call)
	if row := bracketed(drawnRunes(lines[0])); !strings.Contains(row, " go to [go].mod ") {
		t.Errorf("the way to a tile is\n%s\nwant the name of the tile marked and nothing else", row)
	}
}

// With no colour the marks are still there: the renderer drops the colours of a frame
// and keeps the underline and the bold, which is what NO_COLOR and --no-color leave.
func TestTheMarksAreThereWithNoColour(t *testing.T) {
	m, _ := catalogueAt(t, 120, 40)
	m.list.SetFilterText("pass")
	_, lines := catalogueLines(m)
	var out bytes.Buffer
	if _, err := (&colorprofile.Writer{Forward: &out, Profile: colorprofile.ASCII}).WriteString(lines[0]); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "38;") {
		t.Fatalf("premise: a colour is left in %q", out.String())
	}
	if row := bracketed(drawnRunes(out.String())); !strings.Contains(row, "gen.[pass]word") || !strings.Contains(row, "random [pass]word") {
		t.Errorf("with no colour the row is\n%s\nwant its marks", row)
	}
	if got := markStyle(); !got.GetUnderline() || !got.GetBold() {
		t.Error("a mark is not both underlined and bold")
	}
}

// The mark is told from what is around it on every row, the one under the cursor
// included, whose ID is bold already.
func TestTheRowUnderTheCursorIsMarkedLikeTheOthers(t *testing.T) {
	m, _ := catalogueAt(t, 80, 40)
	m.list.SetFilterText("pass")
	_, lines := catalogueLines(m)
	if m.list.Index() != 0 || !strings.Contains(plain(lines[0]), "❯ gen.password") {
		t.Fatalf("premise: the cursor is on the first row: %q", plain(lines[0]))
	}
	if !strings.Contains(lines[0], markStyle().Render("pass")) || !strings.Contains(lines[0], theme.Title.Render("gen.")) {
		t.Errorf("the row under the cursor is %q, want its ID in its own style around the mark", lines[0])
	}
}

// The marks are of the text and not of what a row keeps of it: a word that is cut is
// marked up to the cut, and the ellipsis stands for characters and is none.
func TestAMarkStopsWhereTheTextIsCut(t *testing.T) {
	for _, tc := range []struct{ whole, shown, query, want string }{
		{"Generate a password", "Generate a password", "password", "Generate a [password]"},
		{"Generate a password", "Generate a pass…", "password", "Generate a [pass]…"},
		{"Generate a password", "Generate…", "password", "Generate…"},
		{"Generate a password", "…", "password", "…"},
		{"Generate a password", "", "password", ""},
		{"Generate a password", "Generate a password     ", "password", "Generate a [password]     "},
		{"kube.serviceaccount.provision", "kube.servi…provision", "serviceaccount", "kube.[servi]…provision"},
		{"kube.serviceaccount.provision", "kube.servi…provision", "provision", "kube.servi…[provision]"},
		{"kube.serviceaccount.provision", "kube.servi…vision", "provision kube", "[kube].servi…[vision]"},
		{"passport.pass-through", "passp…s-through", "pass", "[pass]p…[s]-through"},
		{"バックアップを作成", "バックア…", "バックアップ", "[バックア]…"},
		// The two begin with the same byte and are not the same character.
		{"Ⱡord Ⰰzu", "Ⱡord …", "Ⰰzu", "Ⱡord …"},
	} {
		by := matcherSays(tc.query, []searchItem{{ID: "x.y", Summary: tc.whole}})[0]
		if got := bracketed(drawnRunes(drawMatched(tc.shown, tc.whole, by.Marks(tc.whole), theme.Subtle))); got != tc.want {
			t.Errorf("%q of %q, for %q: %s, want %s", tc.shown, tc.whole, tc.query, got, tc.want)
		}
	}
}

// A mark never begins or ends inside a character a terminal draws as one, which it would
// draw as two and a cell wider: a syllable written as its letters, a letter and its
// accent.
func TestAMarkIsOfWholeCharacters(t *testing.T) {
	for _, text := range []string{"\u1112\u1161\u11ab\u1100\u116e\u11a8 x", "किताब की सूची", "cafe\u0301 list", "ภาษากำลัง"} {
		runes := []rune(strings.Fields(text)[0])
		for end := 1; end <= len(runes); end++ {
			by, ok := matcherSays(string(runes[:end]), []searchItem{{ID: "x.y", Summary: text}})[0]
			if !ok {
				continue
			}
			line := drawMatched(text, text, by.Marks(text), theme.Subtle)
			if ansi.Strip(line) != text {
				t.Errorf("%q is drawn as %q", text, ansi.Strip(line))
			}
			if got, want := lipgloss.Width(line), lipgloss.Width(text); got != want {
				t.Errorf("%q marked for its first %d letters is %d cells wide, want %d", text, end, got, want)
			}
		}
	}
}
