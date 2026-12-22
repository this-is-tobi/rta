package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The columns of the catalogue: the permission is a word or two, the ID is as wide as the
// IDs that are listed, and the summary has everything else, because it is what a row is
// picked by. At eighty columns it had seventeen cells.

// longNamed is a plugin whose name is as long as the reader could make it, beside one of
// the ordinary length: IDs are up to sixty-four characters, and the longest one listed
// must not cost every other row its summary.
const longNamed = "a-plugin-somebody-named-in-full"

func columnsModel(t *testing.T, width, height int) Model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil }
	reg := registry.New()
	for _, p := range []plugin.Plugin{
		{Name: longNamed, Summary: "s", Capabilities: []plugin.Capability{
			{ID: longNamed + ".workspace.provision", Summary: "Make a workspace, ready to be used by a team", Safety: plugin.Write, Run: run},
			{ID: longNamed + ".workspace.remove", Summary: "Take a workspace away", Safety: plugin.Destructive, HumanOnly: true, Run: run},
			{ID: longNamed + ".workspace.list", Summary: "List the workspaces", Safety: plugin.Read, NeedsGrant: true, Run: run},
		}},
		{Name: "wide", Summary: "s", Capabilities: []plugin.Capability{
			{ID: "wide.text", Summary: "データベースのバックアップを作成して保存先に送信する 日本語の説明文です", Safety: plugin.Read, Run: run},
			{ID: "wide.word", Summary: strings.Repeat("unbroken", 12), Safety: plugin.Read, HumanOnly: true, Run: run},
			{ID: "wide.none", Summary: "Short", Safety: plugin.Write, Run: run},
		}},
	} {
		if err := reg.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	m, _ := New(reg, config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: width, Height: height})
	return press(t, m.(Model), "b")
}

// catalogueRow is one row of the catalogue as it is drawn, and the capability it is of.
type catalogueRow struct {
	c    plugin.Capability
	line string
}

// catalogueRowsOf is every row of the catalogue, page after page, with the header over each page.
func catalogueRowsOf(t *testing.T, m Model) (rows []catalogueRow, headers []string) {
	t.Helper()
	for page := range m.list.Paginator.TotalPages {
		m.list.Select(page * m.list.Paginator.PerPage)
		lines := strings.Split(plain(m.browseView()), "\n")
		headers = append(headers, lines[0])
		first, last := m.list.Paginator.GetSliceBounds(len(m.list.VisibleItems()))
		body := lines[len(lines)-lipgloss.Height(m.browseFooter())-m.list.Paginator.PerPage:]
		if _, line := m.catalogueRows(m.browseFooter()); line {
			body = lines[len(lines)-lipgloss.Height(m.browseFooter())-1-m.list.Paginator.PerPage:]
		}
		for i, it := range m.list.VisibleItems()[first:last] {
			if c, ok := it.(capItem); ok {
				rows = append(rows, catalogueRow{c: c.c, line: strings.TrimRight(body[i], " ")})
			}
		}
	}
	return rows, headers
}

// cellsFrom is what a line has from the cell on.
func cellsFrom(line string, cell int) string { return ansi.TruncateLeft(line, cell, "") }

func TestTheSummaryHasTheRoomTheOtherColumnsLeave(t *testing.T) {
	for _, tc := range []struct{ width, atLeast int }{{80, 34}, {100, 49}, {120, 68}, {200, 148}} {
		m, _ := catalogueAt(t, tc.width, 40)
		id, perm, summary := m.catalogueColumns().columns(tc.width - 2)
		if summary < tc.atLeast {
			t.Errorf("at %d columns the summary has %d cells, want %d", tc.width, summary, tc.atLeast)
		}
		if got := marker + id + gutter + perm + gutter + summary; got != tc.width-2 {
			t.Errorf("at %d columns the table is %d cells wide, want all %d", tc.width, got, tc.width-2)
		}
	}
}

// Every row of every page, at each width: inside the table, with the words of its
// permission whole, and with its summary whole or cut after a word.
func TestEveryRowOfTheCatalogueIsReadable(t *testing.T) {
	for _, width := range []int{44, 60, 80, 100, 120, 200} {
		for name, m := range map[string]Model{
			"the real catalogue": func() Model { m, _ := catalogueAt(t, width, 24); return m }(),
			"long names":         columnsModel(t, width, 24),
		} {
			idW, permW, sumW := m.catalogueColumns().columns(width - 2)
			rows, _ := catalogueRowsOf(t, m)
			for _, r := range rows {
				where := fmt.Sprintf("%s at %d columns: %s", name, width, r.c.ID)
				if w := lipgloss.Width(r.line); w > width-2 {
					t.Errorf("%s: the row is %d cells wide: %q", where, w, r.line)
				}
				if lipgloss.Width(r.c.ID) <= idW && !strings.HasPrefix(cellsFrom(r.line, marker), r.c.ID) {
					t.Errorf("%s: the row does not begin with its ID: %q", where, r.line)
				}
				at := marker + idW + gutter
				if permW > 0 {
					words := permissionText(r.c, m.needOf(r.c))
					if !strings.HasPrefix(cellsFrom(r.line, at)+"  ", words+"  ") {
						t.Errorf("%s: the permission is not %q: %q", where, words, r.line)
					}
					at += max(permW, lipgloss.Width(words)) + gutter
				}
				assertCutAfterAWord(t, where, r.c.Summary, cellsFrom(r.line, at), sumW)
			}
			if len(rows) == 0 {
				t.Fatalf("%s: no rows at %d columns", name, width)
			}
		}
	}
}

// assertCutAfterAWord holds what is drawn of a text to the text, whole or up to the end
// of a word with an ellipsis. A word longer than half of the room is cut inside.
func assertCutAfterAWord(t *testing.T, where, text, drawn string, room int) {
	t.Helper()
	if drawn == text {
		return
	}
	kept, cut := strings.CutSuffix(drawn, "…")
	if !cut || !strings.HasPrefix(text, kept) || kept == "" {
		t.Errorf("%s: %q is drawn as %q", where, text, drawn)
		return
	}
	next, _ := utf8.DecodeRuneInString(text[len(kept):])
	last, _ := utf8.DecodeLastRuneInString(kept)
	if unicode.IsLetter(next) && unicode.IsLetter(last) && strings.Contains(kept, " ") &&
		lipgloss.Width(kept[:strings.LastIndexByte(kept, ' ')]) >= room/2 {
		t.Errorf("%s: cut inside a word: %q", where, drawn)
	}
}

// The heading over the summary is there at every width and beside every count: at eighty
// columns the count of the pages stood where it should have been. And it is over the
// summaries, not merely on their line.
func TestTheSummaryHeadingIsNeverLost(t *testing.T) {
	long := strings.Repeat("a word ", 9)
	installed, _ := catalogueAt(t, 80, 24)
	catalogues := map[string]Model{"the real catalogue": installed, "long names": columnsModel(t, 80, 24)}
	for width := 30; width <= 200; width++ {
		for name, m := range catalogues {
			m = sizedModel(t, m, width, 24)
			for _, filter := range []string{"", "e", "kv set", long, "日本語のデータベース"} {
				if filter != "" {
					m.list.SetFilterText(filter)
				}
				head := plain(m.browseHeader(width, m.catalogueColumns()))
				idW, permW, _ := m.catalogueColumns().columns(width - 2)
				at := marker + idW + gutter
				if permW > 0 {
					at += permW + gutter
				}
				if !strings.HasPrefix(cellsFrom(head, at), headSummary) {
					t.Fatalf("%s at %d columns, filter %q: the heading of the summary is not over it: %q", name, width, filter, head)
				}
				if w := lipgloss.Width(head); w > width-2 {
					t.Fatalf("%s at %d columns, filter %q: the header is %d cells wide: %q", name, width, filter, w, head)
				}
			}
		}
	}
}

// What the count gives up as the room goes: the word, the total, and only then the page.
// Which page this is stays, since a list that turns by the page reads as stuck without it.
func TestTheCountGivesWayToTheHeadings(t *testing.T) {
	for width, want := range map[int]string{
		120: "capabilities · page 1/", 84: "capabilities · page 1/", 76: " · page 1/", 66: "page 1/", 44: " 1/",
	} {
		m, _ := catalogueAt(t, width, 24)
		head := strings.TrimRight(plain(m.browseHeader(width, m.catalogueColumns())), " ")
		_, count, _ := strings.Cut(head, headSummary)
		if !strings.Contains(count, want) {
			t.Errorf("at %d columns the count is %q, want it to say %q", width, strings.TrimSpace(count), want)
		}
	}
	m, _ := catalogueAt(t, 80, 24)
	m.list.SetFilterText("grant guard status")
	if head := plain(m.browseHeader(80, m.catalogueColumns())); !strings.Contains(head, "filter: grant") || !strings.Contains(head, " · 1 of ") {
		t.Errorf("at 80 columns the header does not say what the rows are narrowed by: %q", head)
	}

	// The filter is cut to the room before it is left out, whatever the room is: its box is
	// gone once it is applied, and an unqualified number is a catalogue that lost something.
	for width := 60; width <= 120; width++ {
		m := sizedModel(t, m, width, 24)
		for query, term := range map[string]string{"grant guard status": "gran", "note": "note · "} {
			m.list.SetFilterText(query)
			head := strings.TrimRight(plain(m.browseHeader(width, m.catalogueColumns())), " ")
			_, count, _ := strings.Cut(head, headSummary+"  ")
			if !strings.Contains(count, term) || !strings.Contains(count, " · ") {
				t.Errorf("at %d columns the header says %q of the filter %q", width, count, query)
			}
		}
	}
}

// The columns are measured from everything the list holds and not from the page on screen,
// so nothing moves when the page turns; and from what a filter left, so a list of short IDs
// gives the summary what the long ones took.
func TestTheColumnsStayWhereTheyAreFromPageToPage(t *testing.T) {
	m, _ := catalogueAt(t, 80, 14)
	rows, headers := catalogueRowsOf(t, m)
	if len(headers) < 5 {
		t.Fatalf("premise: the catalogue has %d pages", len(headers))
	}
	for i, head := range headers {
		if got, want := strings.Index(head, headSummary), strings.Index(headers[0], headSummary); got != want {
			t.Errorf("on page %d the summaries start at %d, and at %d on the first", i+1, got, want)
		}
	}
	if len(rows) != len(m.reg.Capabilities()) {
		t.Errorf("the pages hold %d rows of %d", len(rows), len(m.reg.Capabilities()))
	}

	_, _, all := m.catalogueColumns().columns(78)
	m.list.SetFilterText("sys")
	if _, _, few := m.catalogueColumns().columns(78); few <= all {
		t.Errorf("a list of the sys capabilities gives the summary %d cells, and the whole catalogue %d", few, all)
	}
}

// An ID longer than the column is cut in its middle: the start says whose it is and the end
// what it does, and three capabilities of one plugin cut at their end were the same row
// three times. It is whole on the line above the bar.
func TestAnIDLongerThanItsColumnKeepsBothEnds(t *testing.T) {
	for _, width := range []int{44, 60, 80, 100} {
		m := columnsModel(t, width, 24)
		drawn := map[string]bool{}
		rows, _ := catalogueRowsOf(t, m)
		for _, r := range rows {
			if !strings.HasPrefix(r.c.ID, longNamed) {
				continue
			}
			id, _, _ := strings.Cut(cellsFrom(r.line, marker), "  ")
			leaf := r.c.ID[strings.LastIndexByte(r.c.ID, '.')+1:]
			if !strings.HasPrefix(id, "a-") || !strings.HasSuffix(id, "…"+leaf) && !strings.HasSuffix(id, "."+leaf) {
				t.Errorf("at %d columns %s is drawn as %q, want its start and %q", width, r.c.ID, id, leaf)
			}
			if drawn[id] {
				t.Errorf("at %d columns two rows are drawn as %q", width, id)
			}
			drawn[id] = true
		}
		if len(drawn) != 3 {
			t.Fatalf("at %d columns %d rows of the plugin are drawn", width, len(drawn))
		}
	}

	m := columnsModel(t, 80, 24)
	if _, perm, summary := m.catalogueColumns().columns(78); perm == 0 || summary < 24 {
		t.Errorf("one plugin with a long name leaves the permission %d cells and the summary %d", perm, summary)
	}
	id := longNamed + ".workspace.list"
	if line := lineAboveTheBar(selecting(t, m, id)); !strings.HasPrefix(line, "    "+id+"  ·  List the workspaces") {
		t.Errorf("the line above the bar does not say the whole ID of a row that is cut: %q", line)
	}
	narrow := columnsModel(t, 44, 28)
	line := strings.TrimRight(lineAboveTheBar(selecting(t, narrow, longNamed+".workspace.provision")), " ")
	if !strings.HasPrefix(line, "    a-plugin-") || !strings.HasSuffix(line, "….provision") && !strings.HasSuffix(line, "…provision") {
		t.Errorf("at 44 columns the line for an ID longer than it is %q", line)
	}
	if line := lineAboveTheBar(selecting(t, m, "wide.none")); !strings.HasPrefix(line, "    Short") {
		t.Errorf("the line above the bar says an ID the row has whole: %q", line)
	}
}

// The band of a plugin is inside the table whatever the plugin is called.
func TestAPluginsBandIsInsideTheTable(t *testing.T) {
	for _, width := range []int{30, 44, 80} {
		m := columnsModel(t, width, 24)
		m.list.SetDelegate(m.catalogueColumns())
		band := frameLineWith(t, plain(m.list.View()), "─ A-")
		if w := lipgloss.Width(strings.TrimRight(band, " ")); w > width-2 {
			t.Errorf("at %d columns the band is %d cells wide: %q", width, w, band)
		}
		if !strings.HasSuffix(strings.TrimRight(band, " "), " 3 ─") {
			t.Errorf("at %d columns the band does not say how many there are: %q", width, band)
		}
	}
}

// The one value longer than the rest, a destructive call that is the person's alone, does
// not set the width of the column where the summaries need the cells: its own summary
// starts later, and none of its words is cut, since "destructive…" says that a grant would
// be enough. Where there is room the column is as wide as it.
func TestTheLongestPermissionCostsItsOwnRowAlone(t *testing.T) {
	longest := "destructive · yours"
	for width, column := range map[int]int{60: maxPermission, 80: maxPermission, 100: lipgloss.Width(longest), 200: lipgloss.Width(longest)} {
		m, _ := catalogueAt(t, width, 24)
		if _, perm, _ := m.catalogueColumns().columns(width - 2); perm != column {
			t.Errorf("at %d columns the permission has %d cells, want %d", width, perm, column)
		}
		rows, _ := catalogueRowsOf(t, m)
		i := slices.IndexFunc(rows, func(r catalogueRow) bool { return permissionText(r.c, m.needOf(r.c)) == longest })
		if i < 0 {
			t.Fatalf("premise: no capability is %q", longest)
		}
		if !strings.Contains(rows[i].line, "  "+longest+"  "+rows[i].c.Summary[:8]) {
			t.Errorf("at %d columns the row is %q", width, rows[i].line)
		}
	}
}
